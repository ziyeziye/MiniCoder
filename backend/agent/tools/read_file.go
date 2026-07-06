package tools

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/cloudwego/eino/schema"
)

const defaultReadLimit = 2000

// ReadFileTool 按行读取文本文件，并返回带行号的内容，方便模型做精确编辑。
type ReadFileTool struct {
	BaseTool
}

type readFileArgs struct {
	Path   string `json:"path"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
}

// NewReadFileTool 创建只读文件工具。
func NewReadFileTool(workspace *Workspace) *ReadFileTool {
	return &ReadFileTool{BaseTool: BaseTool{Workspace: workspace}}
}

// NewReadFileToolWithTracker 创建带变更追踪引用的读文件工具，保持工具集构造方式一致。
func NewReadFileToolWithTracker(workspace *Workspace, tracker *ChangeTracker) *ReadFileTool {
	return &ReadFileTool{BaseTool: BaseTool{Workspace: workspace, Tracker: tracker}}
}

func (t *ReadFileTool) Info() *schema.ToolInfo {
	return &schema.ToolInfo{
		Name: "read_file",
		Desc: "Read a text file from the workspace. Returns numbered lines. Use offset and limit for large files.",
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"path":   stringParam("Workspace-relative file path to read.", true),
			"offset": integerParam("1-based start line. Defaults to 1.", false),
			"limit":  integerParam("Maximum lines to return. Defaults to 2000.", false),
		}),
	}
}

func (t *ReadFileTool) Execute(ctx context.Context, raw string) string {
	args, err := DecodeArgs[readFileArgs](raw)
	if err != nil {
		return ErrorResult("%v", err)
	}
	if strings.TrimSpace(args.Path) == "" {
		return ErrorResult("path is required")
	}
	path, err := t.Workspace.Resolve(args.Path)
	if err != nil {
		return ErrorResult("%v", err)
	}
	file, err := os.Open(path)
	if err != nil {
		return ErrorResult("open file: %v", err)
	}
	defer file.Close()

	// offset 使用 1-based 行号，和 CLI 展示、编辑定位习惯保持一致。
	offset := args.Offset
	if offset <= 0 {
		offset = 1
	}
	limit := args.Limit
	if limit <= 0 || limit > defaultReadLimit {
		// 默认限制读取行数，避免一次把大文件塞进模型上下文。
		limit = defaultReadLimit
	}

	var lines []string
	scanner := bufio.NewScanner(file)
	lineNo := 0
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return ErrorResult("read interrupted: %v", err)
		}
		lineNo++
		if lineNo < offset {
			continue
		}
		if len(lines) >= limit {
			break
		}
		// 固定宽度行号让模型引用代码片段时更容易定位，也让终端输出更易扫读。
		lines = append(lines, fmt.Sprintf("%6d\t%s", lineNo, scanner.Text()))
	}
	if err := scanner.Err(); err != nil {
		return ErrorResult("read file: %v", err)
	}
	if len(lines) == 0 {
		return "(no lines returned)"
	}
	return TruncateOutput(strings.Join(lines, "\n"), t.outputLimit())
}

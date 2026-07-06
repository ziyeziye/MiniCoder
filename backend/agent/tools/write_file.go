package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/cloudwego/eino/schema"
)

// WriteFileTool 新建或覆盖工作区内文件，并记录成功写入的路径。
type WriteFileTool struct {
	BaseTool
}

type writeFileArgs struct {
	FilePath string `json:"file_path"`
	Content  string `json:"content"`
}

// NewWriteFileTool 创建写文件工具。
func NewWriteFileTool(workspace *Workspace, tracker *ChangeTracker) *WriteFileTool {
	return &WriteFileTool{BaseTool: BaseTool{Workspace: workspace, Tracker: tracker}}
}

// Info 明确提示模型：小改动优先 edit_file，write_file 只适合新建或整体覆盖。
func (t *WriteFileTool) Info() *schema.ToolInfo {
	return &schema.ToolInfo{
		Name: "write_file",
		Desc: "Create a new file or completely overwrite an existing file. For small edits to existing files, prefer edit_file.",
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"file_path": stringParam("Workspace-relative path for the file.", true),
			"content":   stringParam("Full file content to write.", true),
		}),
	}
}

func (t *WriteFileTool) Execute(ctx context.Context, raw string) string {
	args, err := DecodeArgs[writeFileArgs](raw)
	if err != nil {
		return ErrorResult("%v", err)
	}
	if strings.TrimSpace(args.FilePath) == "" {
		return ErrorResult("file_path is required")
	}
	if err := ctx.Err(); err != nil {
		return ErrorResult("write interrupted: %v", err)
	}
	path, err := t.Workspace.Resolve(args.FilePath)
	if err != nil {
		return ErrorResult("%v", err)
	}
	// write_file 允许创建新路径，因此先创建父目录；路径本身仍然受 workspace.Resolve 约束。
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return ErrorResult("create parent directory: %v", err)
	}
	if err := os.WriteFile(path, []byte(args.Content), 0o644); err != nil {
		return ErrorResult("write file: %v", err)
	}
	// 写入成功后再记录变更，避免 /diff 展示未实际落盘的文件。
	t.Tracker.Add(path)
	lines := strings.Count(args.Content, "\n")
	if args.Content != "" && !strings.HasSuffix(args.Content, "\n") {
		lines++
	}
	return fmt.Sprintf("Wrote %d lines to %s", lines, t.Workspace.Relative(path))
}

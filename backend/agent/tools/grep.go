package tools

import (
	"bufio"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/cloudwego/eino/schema"
)

const maxGrepMatches = 200

// GrepTool 用正则搜索工作区文本文件，输出路径、行号和命中行。
type GrepTool struct {
	BaseTool
}

type grepArgs struct {
	Pattern string `json:"pattern"`
	Path    string `json:"path"`
	Glob    string `json:"glob"`
}

// NewGrepTool 创建正则搜索工具。
func NewGrepTool(workspace *Workspace) *GrepTool {
	return &GrepTool{BaseTool: BaseTool{Workspace: workspace}}
}

// NewGrepToolWithTracker 创建带共享依赖的正则搜索工具。
func NewGrepToolWithTracker(workspace *Workspace, tracker *ChangeTracker) *GrepTool {
	return &GrepTool{BaseTool: BaseTool{Workspace: workspace, Tracker: tracker}}
}

func (t *GrepTool) Info() *schema.ToolInfo {
	return &schema.ToolInfo{
		Name: "grep",
		Desc: "Search workspace text files with a regular expression. Returns file path, line number, and matching line.",
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"pattern": stringParam("Regular expression to search for.", true),
			"path":    stringParam("Workspace-relative file or directory to search. Defaults to current workspace.", false),
			"glob":    stringParam("Optional filepath.Match pattern applied to base file names, for example *.go.", false),
		}),
	}
}

func (t *GrepTool) Execute(ctx context.Context, raw string) string {
	args, err := DecodeArgs[grepArgs](raw)
	if err != nil {
		return ErrorResult("%v", err)
	}
	if strings.TrimSpace(args.Pattern) == "" {
		return ErrorResult("pattern is required")
	}
	// pattern 使用 regexp.Compile 提前校验，正则错误会直接反馈给模型，方便它修正查询。
	re, err := regexp.Compile(args.Pattern)
	if err != nil {
		return ErrorResult("compile pattern: %v", err)
	}
	root, err := t.Workspace.Resolve(args.Path)
	if err != nil {
		return ErrorResult("%v", err)
	}

	info, err := os.Stat(root)
	if err != nil {
		return ErrorResult("stat path: %v", err)
	}

	var matches []string
	visit := func(path string) error {
		// glob 参数只匹配文件名，适合快速限定 *.go、*.md 这类常见范围。
		if args.Glob != "" {
			ok, matchErr := filepath.Match(args.Glob, filepath.Base(path))
			if matchErr != nil {
				return matchErr
			}
			if !ok {
				return nil
			}
		}
		file, openErr := os.Open(path)
		if openErr != nil {
			// 搜索工具遇到单个不可读文件时跳过，避免一个权限问题中断整个代码库搜索。
			return nil
		}
		defer file.Close()
		scanner := bufio.NewScanner(file)
		lineNo := 0
		for scanner.Scan() {
			if err := ctx.Err(); err != nil {
				return err
			}
			lineNo++
			line := scanner.Text()
			if re.MatchString(line) {
				matches = append(matches, fmt.Sprintf("%s:%d:%s", t.Workspace.Relative(path), lineNo, line))
				if len(matches) >= maxGrepMatches {
					// 命中足够多时停止遍历，避免搜索结果反而淹没真正有用的上下文。
					return fs.SkipAll
				}
			}
		}
		return nil
	}

	if !info.IsDir() {
		// path 指向文件时只搜索这个文件；指向目录时递归遍历并跳过常见生成目录。
		if err := visit(root); err != nil && err != fs.SkipAll {
			return ErrorResult("grep file: %v", err)
		}
	} else {
		err = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			if d.IsDir() && shouldSkipDir(d.Name()) {
				return filepath.SkipDir
			}
			if d.IsDir() {
				return nil
			}
			return visit(path)
		})
		if err != nil && err != fs.SkipAll {
			return ErrorResult("grep: %v", err)
		}
	}

	if len(matches) == 0 {
		return "(no matches)"
	}
	result := strings.Join(matches, "\n")
	if len(matches) >= maxGrepMatches {
		result += fmt.Sprintf("\n... limited to first %d matches ...", maxGrepMatches)
	}
	return TruncateOutput(result, t.outputLimit())
}

package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/cloudwego/eino/schema"
)

type WriteFileTool struct {
	BaseTool
}

type writeFileArgs struct {
	FilePath string `json:"file_path"`
	Content  string `json:"content"`
}

func NewWriteFileTool(workspace *Workspace, tracker *ChangeTracker) *WriteFileTool {
	return &WriteFileTool{BaseTool: BaseTool{Workspace: workspace, Tracker: tracker}}
}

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
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return ErrorResult("create parent directory: %v", err)
	}
	if err := os.WriteFile(path, []byte(args.Content), 0o644); err != nil {
		return ErrorResult("write file: %v", err)
	}
	t.Tracker.Add(path)
	lines := strings.Count(args.Content, "\n")
	if args.Content != "" && !strings.HasSuffix(args.Content, "\n") {
		lines++
	}
	return fmt.Sprintf("Wrote %d lines to %s", lines, t.Workspace.Relative(path))
}

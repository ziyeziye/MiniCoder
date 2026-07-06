package tools

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"

	"github.com/cloudwego/eino/schema"
)

const maxListedFiles = 300

// ListFilesTool 枚举工作区文件，适合在未知项目结构时先建立目录认知。
type ListFilesTool struct {
	BaseTool
}

type listFilesArgs struct {
	Path    string `json:"path"`
	Pattern string `json:"pattern"`
}

// NewListFilesTool 创建文件列表工具。
func NewListFilesTool(workspace *Workspace) *ListFilesTool {
	return &ListFilesTool{BaseTool: BaseTool{Workspace: workspace}}
}

// NewListFilesToolWithTracker 创建带共享依赖的文件列表工具。
func NewListFilesToolWithTracker(workspace *Workspace, tracker *ChangeTracker) *ListFilesTool {
	return &ListFilesTool{BaseTool: BaseTool{Workspace: workspace, Tracker: tracker}}
}

func (t *ListFilesTool) Info() *schema.ToolInfo {
	return &schema.ToolInfo{
		Name: "list_files",
		Desc: "List files under a workspace path. Use this before reading when you need to discover project structure.",
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"path":    stringParam("Workspace-relative directory to list. Defaults to current workspace.", false),
			"pattern": stringParam("Optional filepath.Match pattern applied to base file names, for example *.go.", false),
		}),
	}
}

func (t *ListFilesTool) Execute(ctx context.Context, raw string) string {
	args, err := DecodeArgs[listFilesArgs](raw)
	if err != nil {
		return ErrorResult("%v", err)
	}
	root, err := t.Workspace.Resolve(args.Path)
	if err != nil {
		return ErrorResult("%v", err)
	}

	var out []string
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == root {
			return nil
		}
		name := d.Name()
		if d.IsDir() && shouldSkipDir(name) {
			return filepath.SkipDir
		}
		if d.IsDir() {
			return nil
		}
		if args.Pattern != "" {
			matched, matchErr := filepath.Match(args.Pattern, name)
			if matchErr != nil {
				return matchErr
			}
			if !matched {
				return nil
			}
		}
		out = append(out, t.Workspace.Relative(path))
		if len(out) >= maxListedFiles {
			return fs.SkipAll
		}
		return nil
	})
	if err != nil && err != fs.SkipAll {
		return ErrorResult("list files: %v", err)
	}
	sort.Strings(out)
	if len(out) == 0 {
		return "(no files found)"
	}
	result := strings.Join(out, "\n")
	if len(out) >= maxListedFiles {
		result += fmt.Sprintf("\n... limited to first %d files ...", maxListedFiles)
	}
	return TruncateOutput(result, t.outputLimit())
}

// shouldSkipDir 跳过依赖、构建产物和 IDE 缓存目录，提升搜索速度并降低上下文噪音。
func shouldSkipDir(name string) bool {
	switch name {
	case ".git", "node_modules", "vendor", ".idea", ".vscode", "dist", "build", "tmp", ".cache":
		return true
	default:
		return false
	}
}

package tools

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/cloudwego/eino/schema"
)

const maxGlobMatches = 100

// GlobTool 在工作区内按 glob 模式找文件，适合先缩小阅读范围。
type GlobTool struct {
	BaseTool
}

type globArgs struct {
	Pattern string `json:"pattern"`
	Path    string `json:"path"`
}

// NewGlobTool 创建 glob 文件搜索工具。
func NewGlobTool(workspace *Workspace, tracker *ChangeTracker) *GlobTool {
	return &GlobTool{BaseTool: BaseTool{Workspace: workspace, Tracker: tracker}}
}

func (t *GlobTool) Info() *schema.ToolInfo {
	return &schema.ToolInfo{
		Name: "glob",
		Desc: "Find files matching a glob pattern within the workspace. Supports patterns like **/*.go.",
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"pattern": stringParam("Glob pattern, for example **/*.go or backend/**/*.go.", true),
			"path":    stringParam("Workspace-relative directory to search. Defaults to workspace.", false),
		}),
	}
}

func (t *GlobTool) Execute(ctx context.Context, raw string) string {
	args, err := DecodeArgs[globArgs](raw)
	if err != nil {
		return ErrorResult("%v", err)
	}
	if strings.TrimSpace(args.Pattern) == "" {
		return ErrorResult("pattern is required")
	}
	// path 允许把搜索范围缩小到某个目录；为空时 Resolve 会回到 workspace 根目录。
	base, err := t.Workspace.Resolve(args.Path)
	if err != nil {
		return ErrorResult("%v", err)
	}

	matches, err := recursiveGlob(ctx, base, args.Pattern, t.Workspace)
	if err != nil {
		return ErrorResult("glob: %v", err)
	}
	var out []string
	for _, match := range matches {
		if err := ctx.Err(); err != nil {
			return ErrorResult("glob interrupted: %v", err)
		}
		out = append(out, t.Workspace.Relative(match))
		if len(out) >= maxGlobMatches {
			break
		}
	}
	if len(out) == 0 {
		return "No files matched."
	}
	result := strings.Join(out, "\n")
	if len(matches) > maxGlobMatches {
		result += fmt.Sprintf("\n... (%d matches, showing first %d)", len(matches), maxGlobMatches)
	}
	return TruncateOutput(result, t.outputLimit())
}

// recursiveGlob 手动遍历目录以支持 ** 风格模式，并跳过常见的大型生成目录。
func recursiveGlob(ctx context.Context, base, pattern string, workspace *Workspace) ([]string, error) {
	var matches []string
	err := filepath.WalkDir(base, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			// 遍历中遇到单个不可读路径时跳过，搜索工具应尽量返回已有结果，而不是整体失败。
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() && shouldSkipDir(d.Name()) {
			return filepath.SkipDir
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(base, path)
		if err != nil {
			return nil
		}
		ok, err := matchGlob(pattern, rel)
		if err != nil {
			return err
		}
		if ok {
			matches = append(matches, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// 最近修改的文件通常更相关；时间相同再按路径排序，保证结果稳定。
	sort.Slice(matches, func(i, j int) bool {
		left, leftErr := os.Stat(matches[i])
		right, rightErr := os.Stat(matches[j])
		if leftErr == nil && rightErr == nil && !left.ModTime().Equal(right.ModTime()) {
			return left.ModTime().After(right.ModTime())
		}
		return workspace.Relative(matches[i]) < workspace.Relative(matches[j])
	})
	return matches, nil
}

// matchGlob 将 ** 做兼容转换，弥补 filepath.Match 不直接支持递归通配的限制。
func matchGlob(pattern, rel string) (bool, error) {
	rel = filepath.ToSlash(rel)
	pattern = filepath.ToSlash(pattern)
	if strings.HasPrefix(pattern, "**/") {
		tail := strings.TrimPrefix(pattern, "**/")
		if ok, err := filepath.Match(tail, filepath.Base(rel)); err != nil || ok {
			return ok, err
		}
		return filepath.Match(patternToSingleStar(pattern), rel)
	}
	return filepath.Match(patternToSingleStar(pattern), rel)
}

func patternToSingleStar(pattern string) string {
	return strings.ReplaceAll(pattern, "**", "*")
}

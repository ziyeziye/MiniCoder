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

type GrepTool struct {
	BaseTool
}

type grepArgs struct {
	Pattern string `json:"pattern"`
	Path    string `json:"path"`
	Glob    string `json:"glob"`
}

func NewGrepTool(workspace *Workspace) *GrepTool {
	return &GrepTool{BaseTool: BaseTool{Workspace: workspace}}
}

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
					return fs.SkipAll
				}
			}
		}
		return nil
	}

	if !info.IsDir() {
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

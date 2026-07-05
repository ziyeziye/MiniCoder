package tools

import (
	"context"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/cloudwego/eino/schema"
)

type EditFileTool struct {
	BaseTool
}

type editFileArgs struct {
	FilePath  string `json:"file_path"`
	OldString string `json:"old_string"`
	NewString string `json:"new_string"`
}

func NewEditFileTool(workspace *Workspace, tracker *ChangeTracker) *EditFileTool {
	return &EditFileTool{BaseTool: BaseTool{Workspace: workspace, Tracker: tracker}}
}

func (t *EditFileTool) Info() *schema.ToolInfo {
	return &schema.ToolInfo{
		Name: "edit_file",
		Desc: "Edit a file by replacing an exact string match. old_string must appear exactly once. Include enough surrounding context to make the match unique.",
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"file_path":  stringParam("Workspace-relative file path to edit.", true),
			"old_string": stringParam("Exact text to find. Must appear exactly once.", true),
			"new_string": stringParam("Replacement text.", true),
		}),
	}
}

func (t *EditFileTool) Execute(ctx context.Context, raw string) string {
	args, err := DecodeArgs[editFileArgs](raw)
	if err != nil {
		return ErrorResult("%v", err)
	}
	if strings.TrimSpace(args.FilePath) == "" {
		return ErrorResult("file_path is required")
	}
	if args.OldString == "" {
		return ErrorResult("old_string is required")
	}
	if err := ctx.Err(); err != nil {
		return ErrorResult("edit interrupted: %v", err)
	}
	path, err := t.Workspace.Resolve(args.FilePath)
	if err != nil {
		return ErrorResult("%v", err)
	}
	contentBytes, err := os.ReadFile(path)
	if err != nil {
		return ErrorResult("read file: %v", err)
	}
	if !utf8.Valid(contentBytes) {
		return ErrorResult("%s is not a UTF-8 text file (edit_file only edits text files)", t.Workspace.Relative(path))
	}
	content := string(contentBytes)
	count := strings.Count(content, args.OldString)
	if count == 0 {
		preview := content
		if len(preview) > 500 {
			preview = preview[:500] + "..."
		}
		return ErrorResult("old_string not found in %s\nFile starts with:\n%s", t.Workspace.Relative(path), preview)
	}
	if count > 1 {
		return ErrorResult("old_string appears %d times in %s. Include more surrounding lines to make it unique.", count, t.Workspace.Relative(path))
	}
	next := strings.Replace(content, args.OldString, args.NewString, 1)
	if err := os.WriteFile(path, []byte(next), 0o644); err != nil {
		return ErrorResult("write file: %v", err)
	}
	t.Tracker.Add(path)
	diff := UnifiedDiff(content, next, t.Workspace.Relative(path), 3)
	return fmt.Sprintf("Edited %s\n%s", t.Workspace.Relative(path), diff)
}

func UnifiedDiff(oldText, newText, filename string, contextLines int) string {
	oldLines := strings.Split(oldText, "\n")
	newLines := strings.Split(newText, "\n")
	var out []string
	out = append(out, "--- a/"+filename)
	out = append(out, "+++ b/"+filename)
	max := len(oldLines)
	if len(newLines) > max {
		max = len(newLines)
	}
	emitted := make([]bool, max)
	for i := 0; i < max; i++ {
		var oldLine, newLine string
		oldOK := i < len(oldLines)
		newOK := i < len(newLines)
		if oldOK {
			oldLine = oldLines[i]
		}
		if newOK {
			newLine = newLines[i]
		}
		if oldOK && newOK && oldLine == newLine {
			continue
		}
		start := i - contextLines
		if start < 0 {
			start = 0
		}
		end := i + contextLines + 1
		if end > max {
			end = max
		}
		for start > 0 && emitted[start-1] {
			start--
		}
		already := true
		for j := start; j < end; j++ {
			if !emitted[j] {
				already = false
				break
			}
		}
		if already {
			continue
		}
		out = append(out, fmt.Sprintf("@@ lines %d-%d @@", start+1, end))
		for j := start; j < end; j++ {
			if emitted[j] {
				continue
			}
			emitted[j] = true
			if j < len(oldLines) && j < len(newLines) && oldLines[j] == newLines[j] {
				out = append(out, " "+oldLines[j])
				continue
			}
			if j < len(oldLines) {
				out = append(out, "-"+oldLines[j])
			}
			if j < len(newLines) {
				out = append(out, "+"+newLines[j])
			}
		}
	}
	result := strings.Join(out, "\n")
	return TruncateOutput(result, 3000)
}

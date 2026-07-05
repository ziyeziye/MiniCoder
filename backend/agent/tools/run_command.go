package tools

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/cloudwego/eino/schema"
)

const defaultCommandTimeout = 120 * time.Second

type RunCommandTool struct {
	BaseTool
	cwd string
}

type runCommandArgs struct {
	Command       string `json:"command"`
	TimeoutSecond int    `json:"timeout_seconds"`
}

func NewRunCommandTool(workspace *Workspace) *RunCommandTool {
	return &RunCommandTool{BaseTool: BaseTool{Workspace: workspace}, cwd: workspace.Root}
}

func NewRunCommandToolWithTracker(workspace *Workspace, tracker *ChangeTracker) *RunCommandTool {
	return &RunCommandTool{BaseTool: BaseTool{Workspace: workspace, Tracker: tracker}, cwd: workspace.Root}
}

func (t *RunCommandTool) Info() *schema.ToolInfo {
	return &schema.ToolInfo{
		Name: "bash",
		Desc: "Execute a shell command in the workspace. Use for tests, builds, git inspection, and package commands. Dangerous destructive commands are blocked.",
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"command":         stringParam("Shell command to run in the workspace.", true),
			"timeout_seconds": integerParam("Timeout in seconds. Defaults to 120, maximum 120.", false),
		}),
	}
}

func (t *RunCommandTool) Execute(ctx context.Context, raw string) string {
	args, err := DecodeArgs[runCommandArgs](raw)
	if err != nil {
		return ErrorResult("%v", err)
	}
	if strings.TrimSpace(args.Command) == "" {
		return ErrorResult("command is required")
	}
	if warning := checkDangerousCommand(args.Command); warning != "" {
		return ErrorResult("blocked dangerous command: %s\nCommand: %s", warning, args.Command)
	}
	timeout := defaultCommandTimeout
	if args.TimeoutSecond > 0 {
		if args.TimeoutSecond > 120 {
			args.TimeoutSecond = 120
		}
		timeout = time.Duration(args.TimeoutSecond) * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	shell, flag := shellCommand()
	cmd := exec.CommandContext(runCtx, shell, flag, args.Command)
	cmd.Dir = t.cwd
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output

	err = cmd.Run()
	if err == nil {
		t.updateCWD(args.Command)
	}
	result := output.String()
	if runCtx.Err() == context.DeadlineExceeded {
		return TruncateOutput(fmt.Sprintf("Error: command timed out after %s\n%s", timeout, result), t.outputLimit())
	}
	if err != nil {
		return TruncateOutput(fmt.Sprintf("Error: command failed: %v\n%s", err, result), t.outputLimit())
	}
	if strings.TrimSpace(result) == "" {
		return "(command completed with no output)"
	}
	return TruncateOutput(result, t.outputLimit())
}

func shellCommand() (string, string) {
	if runtime.GOOS == "windows" {
		return "cmd", "/C"
	}
	return "/bin/sh", "-c"
}

func (t *RunCommandTool) updateCWD(command string) {
	parts := strings.Split(command, "&&")
	cwd := t.cwd
	changed := false
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if !strings.HasPrefix(part, "cd ") {
			continue
		}
		target := strings.Trim(strings.TrimSpace(strings.TrimPrefix(part, "cd ")), `"'`)
		if target == "" {
			continue
		}
		next, err := t.Workspace.Resolve(target)
		if err != nil {
			continue
		}
		if !filepathIsDir(next) {
			continue
		}
		cwd = next
		changed = true
	}
	if changed {
		t.cwd = cwd
	}
}

func filepathIsDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func checkDangerousCommand(command string) string {
	if regexp.MustCompile(`\brm\b`).MatchString(command) {
		if regexp.MustCompile(`-\w*[rR]`).MatchString(command) && regexp.MustCompile(`-\w*f`).MatchString(command) {
			return "force recursive delete"
		}
	}
	checks := []struct {
		pattern string
		reason  string
	}{
		{`\brm\s+(-\w*)?-r\w*\s+(/|~|\$HOME)`, "recursive delete on home/root"},
		{`\brm\b.*--recursive\b.*--force\b|\brm\b.*--force\b.*--recursive\b`, "force recursive delete"},
		{`\bmkfs\b`, "format filesystem"},
		{`\bdd\s+.*of=/dev/`, "raw disk write"},
		{`>\s*/dev/sd[a-z]`, "overwrite block device"},
		{`\bchmod\s+(-R\s+)?777\s+/`, "chmod 777 on root"},
		{`:\(\)\s*\{.*:\|:.*\}`, "fork bomb"},
		{`\bcurl\b.*\|\s*(sudo\s+)?(ba)?sh\b`, "pipe curl to shell"},
		{`\bwget\b.*\|\s*(sudo\s+)?(ba)?sh\b`, "pipe wget to shell"},
	}
	for _, check := range checks {
		if regexp.MustCompile(check.pattern).MatchString(command) {
			return check.reason
		}
	}
	return ""
}

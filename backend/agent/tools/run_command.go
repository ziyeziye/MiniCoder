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

// RunCommandTool 在工作区内执行 shell 命令，并对超时、危险命令和输出长度做保护。
type RunCommandTool struct {
	BaseTool
	cwd string
}

type runCommandArgs struct {
	Command       string `json:"command"`
	TimeoutSecond int    `json:"timeout_seconds"`
}

// NewRunCommandTool 创建 bash 工具，并把初始工作目录设为 workspace 根目录。
func NewRunCommandTool(workspace *Workspace) *RunCommandTool {
	return &RunCommandTool{BaseTool: BaseTool{Workspace: workspace}, cwd: workspace.Root}
}

// NewRunCommandToolWithTracker 创建带共享变更追踪器的 bash 工具。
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
	// bash 工具能力很强，先拦截高风险破坏性命令，再交给 shell 执行。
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
	// 用 CommandContext 绑定超时和用户取消。外层 agent 取消时，正在跑的命令也会收到终止信号。
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	shell, flag := shellCommand()
	cmd := exec.CommandContext(runCtx, shell, flag, args.Command)
	cmd.Dir = t.cwd
	// stdout 和 stderr 合并返回，模型才能同时看到正常输出和失败原因。
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output

	err = cmd.Run()
	if err == nil {
		// 只有命令成功才更新 cwd，避免 "cd missing && ..." 失败后污染后续命令目录。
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

// updateCWD 只识别简单的 "cd dir && ..." 链式命令，让连续命令具备符合直觉的工作目录。
func (t *RunCommandTool) updateCWD(command string) {
	// 这里有意不实现完整 shell parser。只支持最常见的 cd 链式场景，复杂命令仍按 shell 实际输出判断。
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

// checkDangerousCommand 是轻量保护网，不替代权限系统，只拦截常见不可逆操作。
func checkDangerousCommand(command string) string {
	// 第一段单独处理 rm -rf 组合，因为它既常见又危险，且短选项可能以 -fr/-Rf 等形式出现。
	if regexp.MustCompile(`\brm\b`).MatchString(command) {
		if regexp.MustCompile(`-\w*[rR]`).MatchString(command) && regexp.MustCompile(`-\w*f`).MatchString(command) {
			return "force recursive delete"
		}
	}
	// 后续规则覆盖更具体的高风险模式。它们偏保守：宁可让用户手动执行危险操作，
	// 也不要让模型在自动工具调用中做不可逆破坏。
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

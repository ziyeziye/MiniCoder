package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/schema"
)

type SubAgentRunner interface {
	RunSubAgent(ctx context.Context, task string) (string, error)
}

type AgentTool struct {
	BaseTool
	Runner SubAgentRunner
}

type agentArgs struct {
	Task string `json:"task"`
}

func NewAgentTool(workspace *Workspace, tracker *ChangeTracker, runner SubAgentRunner) *AgentTool {
	return &AgentTool{BaseTool: BaseTool{Workspace: workspace, Tracker: tracker}, Runner: runner}
}

func (t *AgentTool) Info() *schema.ToolInfo {
	return &schema.ToolInfo{
		Name: "agent",
		Desc: "Spawn a sub-agent for a complex sub-task with fresh context. Use for codebase research or multi-step investigation.",
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"task": stringParam("What the sub-agent should accomplish.", true),
		}),
	}
}

func (t *AgentTool) Execute(ctx context.Context, raw string) string {
	args, err := DecodeArgs[agentArgs](raw)
	if err != nil {
		return ErrorResult("%v", err)
	}
	if strings.TrimSpace(args.Task) == "" {
		return ErrorResult("task is required")
	}
	if t.Runner == nil {
		return ErrorResult("agent tool not initialized")
	}
	result, err := t.Runner.RunSubAgent(ctx, args.Task)
	if err != nil {
		return ErrorResult("sub-agent error: %v", err)
	}
	return "[Sub-agent completed]\n" + TruncateOutput(fmt.Sprint(result), 5000)
}

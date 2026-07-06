package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/schema"
)

type SubAgentRunner interface {
	// RunSubAgent 使用新的短上下文执行独立子任务。
	RunSubAgent(ctx context.Context, task string) (string, error)
}

// AgentTool 把复杂调查任务交给子 agent，减少主会话上下文被细节污染。
type AgentTool struct {
	BaseTool
	Runner SubAgentRunner
}

type agentArgs struct {
	Task string `json:"task"`
}

// NewAgentTool 创建子 agent 工具，runner 通常由主 Agent 自身提供。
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
	// 子 agent 的完整过程不进入主上下文，只把最终结果压缩回传。
	result, err := t.Runner.RunSubAgent(ctx, args.Task)
	if err != nil {
		return ErrorResult("sub-agent error: %v", err)
	}
	return "[Sub-agent completed]\n" + TruncateOutput(fmt.Sprint(result), 5000)
}

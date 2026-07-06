package agent

import (
	"context"
	"fmt"
	"sync"

	"mini-coder/agent/tools"

	"github.com/cloudwego/eino/schema"
)

type Options struct {
	// OnTool 在工具调用前触发，用于 CLI 及时展示 agent 正在做什么。
	OnTool func(name, arguments string)
	// OnToken 在流式响应收到文本片段时触发，用于边生成边输出。
	OnToken func(token string)
}

// Agent 维护一次对话的完整运行状态：消息历史、模型、工具集和上下文压缩策略。
type Agent struct {
	cfg       Config
	model     ChatModel
	tools     []tools.Tool
	tracker   *tools.ChangeTracker
	context   ContextManager
	toolByKey map[string]tools.Tool
	messages  []*schema.Message
	system    string
}

// New 用已有模型和工具集构造 agent，主要用于测试或子 agent 复用父级资源。
func New(cfg Config, model ChatModel, toolSet []tools.Tool) *Agent {
	byName := make(map[string]tools.Tool, len(toolSet))
	for _, tool := range toolSet {
		byName[tool.Info().Name] = tool
	}
	return &Agent{
		cfg:       cfg,
		model:     model,
		tools:     toolSet,
		tracker:   findTracker(toolSet),
		context:   NewContextManager(cfg.MaxContextTokens),
		toolByKey: byName,
		system:    SystemPrompt(cfg.Workspace, toolSet),
	}
}

// NewDefault 构造默认 CLI agent，并把 agent 工具反向注入自身以支持子任务拆分。
func NewDefault(ctx context.Context, cfg Config) (*Agent, error) {
	workspace, err := tools.NewWorkspace(cfg.Workspace)
	if err != nil {
		return nil, err
	}
	model, err := NewEinoChatModel(ctx, cfg)
	if err != nil {
		return nil, err
	}
	tracker := tools.NewChangeTracker()
	agent := &Agent{
		cfg:     cfg,
		model:   model,
		tracker: tracker,
		context: NewContextManager(cfg.MaxContextTokens),
	}
	// agent 工具需要调用主 agent 的 RunSubAgent，因此先创建空 agent，再把完整工具集挂回去。
	// 这样可以让工具共享同一套 workspace 和变更追踪器，同时避免在构造阶段出现循环依赖。
	toolSet := []tools.Tool{
		tools.NewRunCommandToolWithTracker(workspace, tracker),
		tools.NewReadFileToolWithTracker(workspace, tracker),
		tools.NewWriteFileTool(workspace, tracker),
		tools.NewEditFileTool(workspace, tracker),
		tools.NewGlobTool(workspace, tracker),
		tools.NewGrepToolWithTracker(workspace, tracker),
		tools.NewAgentTool(workspace, tracker, agent),
	}
	agent.tools = toolSet
	agent.toolByKey = make(map[string]tools.Tool, len(toolSet))
	for _, tool := range toolSet {
		agent.toolByKey[tool.Info().Name] = tool
	}
	agent.system = SystemPrompt(cfg.Workspace, toolSet)
	return agent, nil
}

// Chat 执行一次用户输入：模型流式生成、必要时调用工具，并持续循环到得到最终回答。
func (a *Agent) Chat(ctx context.Context, input string, opts Options) (string, error) {
	// 用户输入是本轮推理的起点。先写入历史，再压缩，是为了让压缩器能看到最新需求；
	// 如果长会话已经接近窗口上限，后续发给模型的就是压缩后的可用上下文。
	a.messages = append(a.messages, schema.UserMessage(input))
	a.context.MaybeCompress(ctx, &a.messages, a.model)
	toolInfos := a.toolInfos()

	for round := 0; round < a.maxRounds(); round++ {
		// 每一轮都发送完整系统提示词 + 当前历史消息。模型可能直接给最终回答，
		// 也可能返回 tool_calls；两种结果都统一写回历史，保证会话可保存和恢复。
		resp, err := a.model.Stream(ctx, a.fullMessages(), toolInfos, opts.OnToken)
		if err != nil {
			return "", err
		}
		if resp == nil {
			return "", fmt.Errorf("model returned nil response")
		}
		a.messages = append(a.messages, resp)

		if len(resp.ToolCalls) == 0 {
			return resp.Content, nil
		}

		// 同一轮里的多个工具调用互不依赖时并发执行，减少用户等待时间。
		results, interrupted := a.executeToolCalls(ctx, resp.ToolCalls, opts)
		// OpenAI 工具调用协议要求 assistant 的每个 tool_call 都必须跟随一个对应的 tool 消息。
		// 即使工具执行期间被取消，也要写入占位结果，避免下一轮恢复历史时协议不完整。
		for i, call := range resp.ToolCalls {
			a.messages = append(a.messages, schema.ToolMessage(results[i], call.ID, schema.WithToolName(call.Function.Name)))
		}
		if interrupted {
			return "", ctx.Err()
		}
		// 工具结果通常比普通对话更长，所以每轮工具回写后再压缩一次。
		// 这样长命令输出不会在下一轮模型调用前把上下文撑爆。
		a.context.MaybeCompress(ctx, &a.messages, a.model)
	}

	return "", fmt.Errorf("reached maximum tool-call rounds (%d)", a.maxRounds())
}

// Reset 清空当前会话消息和本轮文件变更记录。
func (a *Agent) Reset() {
	a.messages = nil
	if a.tracker != nil {
		a.tracker.Reset()
	}
}

// Messages 返回消息历史副本，避免调用方直接改写 agent 内部切片。
func (a *Agent) Messages() []*schema.Message {
	out := make([]*schema.Message, len(a.messages))
	copy(out, a.messages)
	return out
}

// SetMessages 用于恢复已保存会话，同样复制切片以隔离外部修改。
func (a *Agent) SetMessages(messages []*schema.Message) {
	a.messages = make([]*schema.Message, len(messages))
	copy(a.messages, messages)
}

// ChangedFiles 返回本会话内写工具记录过的文件路径，用于 /diff 等命令。
func (a *Agent) ChangedFiles() []string {
	if a.tracker == nil {
		return nil
	}
	return a.tracker.List()
}

// Compact 主动触发一次上下文压缩，给长会话提供手动整理入口。
func (a *Agent) Compact() bool {
	return a.context.MaybeCompress(context.Background(), &a.messages, a.model)
}

// TokenUsage 汇总模型返回的 token 用量；部分服务商不返回 usage，此时 ok=false。
func (a *Agent) TokenUsage() (prompt, completion int, ok bool) {
	for _, msg := range a.messages {
		if msg == nil || msg.ResponseMeta == nil || msg.ResponseMeta.Usage == nil {
			continue
		}
		ok = true
		prompt += msg.ResponseMeta.Usage.PromptTokens
		completion += msg.ResponseMeta.Usage.CompletionTokens
	}
	return prompt, completion, ok
}

func (a *Agent) executeTool(ctx context.Context, name, args string) string {
	tool := a.toolByKey[name]
	if tool == nil {
		return tools.ErrorResult("unknown tool %q", name)
	}
	return tool.Execute(ctx, args)
}

func (a *Agent) executeToolCalls(ctx context.Context, calls []schema.ToolCall, opts Options) ([]string, bool) {
	type result struct {
		index   int
		content string
	}

	// results 必须按原始 tool_calls 顺序返回，因为 ToolMessage 需要用同一个下标找到 call.ID。
	// 这里不按完成顺序追加，避免并发执行时打乱模型期望的工具响应对应关系。
	results := make([]string, len(calls))
	for i := range results {
		// 先占位，确保用户中断时也能给每个 tool_call 追加合法的 tool 消息。
		results[i] = "[interrupted]"
	}
	for _, call := range calls {
		if opts.OnTool != nil {
			opts.OnTool(call.Function.Name, call.Function.Arguments)
		}
	}

	ch := make(chan result, len(calls))
	var wg sync.WaitGroup
	for i, call := range calls {
		wg.Add(1)
		go func(index int, tc schema.ToolCall) {
			defer wg.Done()
			// 每个工具自己负责解析参数和返回可读错误。agent 层只做分发、截断和顺序归并，
			// 这样新增工具时不会改动主循环。
			content := a.executeTool(ctx, tc.Function.Name, tc.Function.Arguments)
			ch <- result{index: index, content: TrimToolOutput(content, tools.DefaultMaxOutputBytes)}
		}(i, call)
	}
	go func() {
		wg.Wait()
		close(ch)
	}()

	remaining := len(calls)
	for remaining > 0 {
		select {
		case res, ok := <-ch:
			if !ok {
				return results, false
			}
			results[res.index] = res.content
			remaining--
		case <-ctx.Done():
			// 不等待剩余工具全部退出，先把控制权还给上层；未完成项保持 [interrupted]。
			// 具体命令或文件操作能否及时停止，交给各工具内部的 ctx 检查和 exec.CommandContext。
			return results, true
		}
	}
	return results, false
}

func (a *Agent) fullMessages() []*schema.Message {
	out := make([]*schema.Message, 0, len(a.messages)+1)
	// 系统提示词不存入 messages，避免保存会话时固化旧工具说明；每次调用按当前工具集动态注入。
	out = append(out, schema.SystemMessage(a.system))
	out = append(out, a.messages...)
	return out
}

func (a *Agent) ToolInfos() []*schema.ToolInfo {
	out := make([]*schema.ToolInfo, 0, len(a.tools))
	for _, tool := range a.tools {
		out = append(out, tool.Info())
	}
	return out
}

func (a *Agent) toolInfos() []*schema.ToolInfo {
	return a.ToolInfos()
}

func (a *Agent) maxRounds() int {
	if a.cfg.MaxRounds <= 0 {
		return 50
	}
	return a.cfg.MaxRounds
}

// RunSubAgent 用同一个模型启动轻量子 agent，但移除 agent 工具以避免递归派生失控。
func (a *Agent) RunSubAgent(ctx context.Context, task string) (string, error) {
	// 子 agent 复用模型和基础工具，但使用新的消息历史。主会话只接收最终摘要，
	// 避免把探索过程中的大量中间结果塞进主上下文。
	sub := New(a.cfg, a.model, subAgentTools(a.tools))
	sub.cfg.MaxRounds = 20
	return sub.Chat(ctx, task, Options{})
}

// subAgentTools 过滤掉 agent 工具，子 agent 只负责研究和执行基础工具。
func subAgentTools(toolSet []tools.Tool) []tools.Tool {
	out := make([]tools.Tool, 0, len(toolSet))
	for _, tool := range toolSet {
		if tool.Info().Name == "agent" {
			continue
		}
		out = append(out, tool)
	}
	return out
}

// findTracker 从工具集中取出共享变更追踪器，让 agent 能汇总所有写操作。
func findTracker(toolSet []tools.Tool) *tools.ChangeTracker {
	for _, tool := range toolSet {
		switch t := tool.(type) {
		case interface{ TrackerRef() *tools.ChangeTracker }:
			return t.TrackerRef()
		}
	}
	return nil
}

package agent

import (
	"context"
	"fmt"
	"sync"

	"mini-coder/agent/tools"

	"github.com/cloudwego/eino/schema"
)

type Options struct {
	OnTool  func(name, arguments string)
	OnToken func(token string)
}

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

func (a *Agent) Chat(ctx context.Context, input string, opts Options) (string, error) {
	a.messages = append(a.messages, schema.UserMessage(input))
	a.context.MaybeCompress(ctx, &a.messages, a.model)
	toolInfos := a.toolInfos()

	for round := 0; round < a.maxRounds(); round++ {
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

		results, interrupted := a.executeToolCalls(ctx, resp.ToolCalls, opts)
		for i, call := range resp.ToolCalls {
			a.messages = append(a.messages, schema.ToolMessage(results[i], call.ID, schema.WithToolName(call.Function.Name)))
		}
		if interrupted {
			return "", ctx.Err()
		}
		a.context.MaybeCompress(ctx, &a.messages, a.model)
	}

	return "", fmt.Errorf("reached maximum tool-call rounds (%d)", a.maxRounds())
}

func (a *Agent) Reset() {
	a.messages = nil
	if a.tracker != nil {
		a.tracker.Reset()
	}
}

func (a *Agent) Messages() []*schema.Message {
	out := make([]*schema.Message, len(a.messages))
	copy(out, a.messages)
	return out
}

func (a *Agent) SetMessages(messages []*schema.Message) {
	a.messages = make([]*schema.Message, len(messages))
	copy(a.messages, messages)
}

func (a *Agent) ChangedFiles() []string {
	if a.tracker == nil {
		return nil
	}
	return a.tracker.List()
}

func (a *Agent) Compact() bool {
	return a.context.MaybeCompress(context.Background(), &a.messages, a.model)
}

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

	results := make([]string, len(calls))
	for i := range results {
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
			return results, true
		}
	}
	return results, false
}

func (a *Agent) fullMessages() []*schema.Message {
	out := make([]*schema.Message, 0, len(a.messages)+1)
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

func (a *Agent) RunSubAgent(ctx context.Context, task string) (string, error) {
	sub := New(a.cfg, a.model, subAgentTools(a.tools))
	sub.cfg.MaxRounds = 20
	return sub.Chat(ctx, task, Options{})
}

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

func findTracker(toolSet []tools.Tool) *tools.ChangeTracker {
	for _, tool := range toolSet {
		switch t := tool.(type) {
		case interface{ TrackerRef() *tools.ChangeTracker }:
			return t.TrackerRef()
		}
	}
	return nil
}

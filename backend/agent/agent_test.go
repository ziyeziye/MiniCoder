package agent

import (
	"context"
	"strings"
	"testing"

	"mini-coder/agent/tools"

	"github.com/cloudwego/eino/schema"
)

type fakeModel struct {
	responses []*schema.Message
	calls     int
}

func (m *fakeModel) Generate(ctx context.Context, messages []*schema.Message, toolInfos []*schema.ToolInfo) (*schema.Message, error) {
	if m.calls >= len(m.responses) {
		return schema.AssistantMessage("done", nil), nil
	}
	resp := m.responses[m.calls]
	m.calls++
	return resp, nil
}

func (m *fakeModel) Stream(ctx context.Context, messages []*schema.Message, toolInfos []*schema.ToolInfo, onToken func(string)) (*schema.Message, error) {
	resp, err := m.Generate(ctx, messages, toolInfos)
	if err != nil {
		return nil, err
	}
	if onToken != nil && resp != nil && resp.Content != "" && len(resp.ToolCalls) == 0 {
		onToken(resp.Content)
	}
	return resp, nil
}

type fakeTool struct{}

func (fakeTool) Info() *schema.ToolInfo {
	return &schema.ToolInfo{Name: "fake", Desc: "fake tool"}
}

func (fakeTool) Execute(ctx context.Context, arguments string) string {
	return "fake result"
}

type blockingTool struct{}

func (blockingTool) Info() *schema.ToolInfo {
	return &schema.ToolInfo{Name: "block", Desc: "blocking tool"}
}

func (blockingTool) Execute(ctx context.Context, arguments string) string {
	<-ctx.Done()
	return "should not complete"
}

func TestAgentReturnsFinalText(t *testing.T) {
	model := &fakeModel{responses: []*schema.Message{schema.AssistantMessage("hello", nil)}}
	a := New(Config{Workspace: ".", MaxRounds: 3}, model, nil)
	var streamed string
	out, err := a.Chat(context.Background(), "hi", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if out != "hello" {
		t.Fatalf("out = %q", out)
	}

	out, err = a.Chat(context.Background(), "hi again", Options{OnToken: func(token string) {
		streamed += token
	}})
	if err != nil {
		t.Fatal(err)
	}
	if streamed != out {
		t.Fatalf("streamed %q, out %q", streamed, out)
	}
}

func TestAgentExecutesToolThenReturnsFinalText(t *testing.T) {
	model := &fakeModel{responses: []*schema.Message{
		schema.AssistantMessage("", []schema.ToolCall{{
			ID: "call_1",
			Function: schema.FunctionCall{
				Name:      "fake",
				Arguments: `{}`,
			},
		}}),
		schema.AssistantMessage("finished", nil),
	}}
	a := New(Config{Workspace: ".", MaxRounds: 3}, model, []tools.Tool{fakeTool{}})
	out, err := a.Chat(context.Background(), "use tool", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if out != "finished" {
		t.Fatalf("out = %q", out)
	}
	if len(a.Messages()) != 4 {
		t.Fatalf("expected user, assistant tool call, tool result, assistant final; got %d messages", len(a.Messages()))
	}
}

func TestAgentExecutesMultipleToolCalls(t *testing.T) {
	model := &fakeModel{responses: []*schema.Message{
		schema.AssistantMessage("", []schema.ToolCall{
			{
				ID:       "call_1",
				Function: schema.FunctionCall{Name: "fake", Arguments: `{}`},
			},
			{
				ID:       "call_2",
				Function: schema.FunctionCall{Name: "fake", Arguments: `{}`},
			},
		}),
		schema.AssistantMessage("finished", nil),
	}}
	a := New(Config{Workspace: ".", MaxRounds: 3}, model, []tools.Tool{fakeTool{}})
	out, err := a.Chat(context.Background(), "use tools", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if out != "finished" {
		t.Fatalf("out = %q", out)
	}
	toolResults := 0
	for _, msg := range a.Messages() {
		if msg.Role == schema.Tool {
			toolResults++
		}
	}
	if toolResults != 2 {
		t.Fatalf("tool results = %d", toolResults)
	}
}

func TestAgentBackfillsInterruptedToolCalls(t *testing.T) {
	model := &fakeModel{responses: []*schema.Message{
		schema.AssistantMessage("", []schema.ToolCall{{
			ID:       "call_1",
			Function: schema.FunctionCall{Name: "block", Arguments: `{}`},
		}}),
	}}
	a := New(Config{Workspace: ".", MaxRounds: 3}, model, []tools.Tool{blockingTool{}})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := a.Chat(ctx, "cancel", Options{})
	if err == nil {
		t.Fatal("expected cancellation error")
	}
	messages := a.Messages()
	if got := messages[len(messages)-1].Content; !strings.Contains(got, "[interrupted]") {
		t.Fatalf("expected interrupted tool result, got %q", got)
	}
}

func TestAgentMaxRounds(t *testing.T) {
	model := &fakeModel{responses: []*schema.Message{
		schema.AssistantMessage("", []schema.ToolCall{{
			ID: "call_1",
			Function: schema.FunctionCall{
				Name:      "missing",
				Arguments: `{}`,
			},
		}}),
	}}
	a := New(Config{Workspace: ".", MaxRounds: 1}, model, nil)
	_, err := a.Chat(context.Background(), "loop", Options{})
	if err == nil {
		t.Fatal("expected max rounds error")
	}
}

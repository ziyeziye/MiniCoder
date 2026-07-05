package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"
)

func TestTrimToolOutput(t *testing.T) {
	out := TrimToolOutput(strings.Repeat("x", 100), 20)
	if !strings.Contains(out, "tool output truncated") {
		t.Fatalf("expected truncation marker, got %q", out)
	}
}

func TestContextManagerUsesSummarizer(t *testing.T) {
	model := &fakeModel{responses: []*schema.Message{schema.AssistantMessage("model summary", nil)}}
	manager := NewContextManager(200)
	messages := []*schema.Message{}
	for i := 0; i < 12; i++ {
		messages = append(messages, schema.UserMessage(strings.Repeat("x", 45)))
	}
	changed := manager.MaybeCompress(context.Background(), &messages, model)
	if !changed {
		t.Fatal("expected compression")
	}
	if !strings.Contains(messages[0].Content, "model summary") {
		t.Fatalf("expected model summary, got %q", messages[0].Content)
	}
}

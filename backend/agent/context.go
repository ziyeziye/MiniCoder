package agent

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/schema"
)

func EstimateTokens(messages []*schema.Message) int {
	total := 0
	for _, msg := range messages {
		if msg == nil {
			continue
		}
		total += len(msg.Content) / 3
		for _, call := range msg.ToolCalls {
			total += len(call.Function.Arguments) / 3
		}
	}
	return total
}

func TrimToolOutput(content string, maxBytes int) string {
	if maxBytes <= 0 || len(content) <= maxBytes {
		return content
	}
	head := maxBytes / 2
	tail := maxBytes - head
	return content[:head] + fmt.Sprintf("\n... tool output truncated, %d bytes omitted ...\n", len(content)-maxBytes) + content[len(content)-tail:]
}

type ContextManager struct {
	MaxTokens   int
	SnipAt      int
	SummarizeAt int
	CollapseAt  int
}

func NewContextManager(maxTokens int) ContextManager {
	if maxTokens <= 0 {
		maxTokens = 128000
	}
	return ContextManager{
		MaxTokens:   maxTokens,
		SnipAt:      int(float64(maxTokens) * 0.50),
		SummarizeAt: int(float64(maxTokens) * 0.70),
		CollapseAt:  int(float64(maxTokens) * 0.90),
	}
}

func (m ContextManager) MaybeCompress(ctx context.Context, messages *[]*schema.Message, summarizer ChatModel) bool {
	if messages == nil {
		return false
	}
	current := EstimateTokens(*messages)
	changed := false
	if current > m.SnipAt && snipToolOutputs(*messages) {
		changed = true
		current = EstimateTokens(*messages)
	}
	if current > m.SummarizeAt && len(*messages) > 10 {
		*messages = summarizeOld(ctx, *messages, summarizer, 8, false)
		changed = true
		current = EstimateTokens(*messages)
	}
	if current > m.CollapseAt && len(*messages) > 4 {
		*messages = summarizeOld(ctx, *messages, summarizer, 4, true)
		changed = true
	}
	return changed
}

func snipToolOutputs(messages []*schema.Message) bool {
	changed := false
	for _, msg := range messages {
		if msg == nil || msg.Role != schema.Tool || len(msg.Content) <= 1500 {
			continue
		}
		msg.Content = TrimToolOutput(msg.Content, 1500)
		changed = true
	}
	return changed
}

func summarizeOld(ctx context.Context, messages []*schema.Message, summarizer ChatModel, keepRecent int, hard bool) []*schema.Message {
	if len(messages) <= keepRecent {
		return messages
	}
	split := safeSplit(messages, keepRecent)
	old := messages[:split]
	tail := messages[split:]
	summary := getSummary(ctx, old, summarizer)
	userPrefix := "[Context compressed - conversation summary]\n"
	assistantReply := "Got it, I have the context from our earlier conversation."
	if hard {
		userPrefix = "[Hard context reset]\n"
		assistantReply = "Context restored. Continuing from where we left off."
	}
	out := []*schema.Message{
		schema.UserMessage(userPrefix + summary),
		schema.AssistantMessage(assistantReply, nil),
	}
	out = append(out, tail...)
	return out
}

func getSummary(ctx context.Context, messages []*schema.Message, summarizer ChatModel) string {
	if summarizer != nil {
		resp, err := summarizer.Generate(ctx, []*schema.Message{
			schema.SystemMessage("Compress this conversation into a brief summary. Preserve file paths edited, key decisions made, errors encountered, and current task state. Drop verbose command output, code listings, and redundant back-and-forth."),
			schema.UserMessage(flattenMessages(messages, 15000)),
		}, nil)
		if err == nil && resp != nil && strings.TrimSpace(resp.Content) != "" {
			return resp.Content
		}
	}
	return extractSummary(messages)
}

func flattenMessages(messages []*schema.Message, maxChars int) string {
	var parts []string
	total := 0
	for _, msg := range messages {
		if msg == nil || msg.Content == "" {
			continue
		}
		part := fmt.Sprintf("[%s] %s", msg.Role, msg.Content)
		if len(part) > 400 {
			part = part[:400]
		}
		if total+len(part) > maxChars {
			break
		}
		parts = append(parts, part)
		total += len(part)
	}
	return strings.Join(parts, "\n")
}

func safeSplit(messages []*schema.Message, keepRecent int) int {
	split := len(messages) - keepRecent
	if split < 0 {
		return 0
	}
	for split > 0 && messages[split] != nil && messages[split].Role == schema.Tool {
		split--
	}
	return split
}

func extractSummary(messages []*schema.Message) string {
	var files []string
	var errors []string
	for _, msg := range messages {
		if msg == nil {
			continue
		}
		for _, line := range strings.Split(msg.Content, "\n") {
			lower := strings.ToLower(line)
			if strings.Contains(lower, "error") {
				errors = append(errors, strings.TrimSpace(line))
			}
			for _, field := range strings.Fields(line) {
				if strings.Contains(field, "/") && strings.Contains(field, ".") {
					files = append(files, strings.Trim(field, "`:,;()[]"))
				}
			}
		}
	}
	var parts []string
	if len(files) > 0 {
		parts = append(parts, "Files mentioned: "+strings.Join(limitStrings(files, 20), ", "))
	}
	if len(errors) > 0 {
		parts = append(parts, "Errors seen: "+strings.Join(limitStrings(errors, 5), "; "))
	}
	if len(parts) == 0 {
		return "(no extractable context)"
	}
	return strings.Join(parts, "\n")
}

func limitStrings(values []string, max int) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, max)
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
		if len(out) >= max {
			break
		}
	}
	return out
}

package agent

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/schema"
)

// EstimateTokens 用粗略字符比例估算上下文体量，作为压缩触发依据。
func EstimateTokens(messages []*schema.Message) int {
	// 这里不追求精确 tokenizer。压缩触发只需要一个稳定、便宜的近似值；
	// 内容和 tool arguments 都计入预算，因为两者都会进入模型请求。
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

// TrimToolOutput 保留输出头尾，中间截断；这样既能看到命令开头，也能看到最终错误。
func TrimToolOutput(content string, maxBytes int) string {
	if maxBytes <= 0 || len(content) <= maxBytes {
		return content
	}
	// 命令输出的开头通常包含执行环境，结尾通常包含错误或汇总；保留两端比只保留前半段更有用。
	head := maxBytes / 2
	tail := maxBytes - head
	return content[:head] + fmt.Sprintf("\n... tool output truncated, %d bytes omitted ...\n", len(content)-maxBytes) + content[len(content)-tail:]
}

// ContextManager 用三档阈值控制上下文治理：先裁工具输出，再总结旧消息，最后硬压缩。
type ContextManager struct {
	MaxTokens   int
	SnipAt      int
	SummarizeAt int
	CollapseAt  int
}

// NewContextManager 按最大上下文窗口生成压缩阈值，调用方只需要配置总体预算。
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

// MaybeCompress 根据当前消息体量渐进压缩，尽量先做低损操作，只有接近上限才强压缩。
func (m ContextManager) MaybeCompress(ctx context.Context, messages *[]*schema.Message, summarizer ChatModel) bool {
	if messages == nil {
		return false
	}
	current := EstimateTokens(*messages)
	changed := false
	// 第一层只裁剪 tool 输出。这是最低损的处理：用户需求、模型决策和工具调用结构都不变。
	if current > m.SnipAt && snipToolOutputs(*messages) {
		changed = true
		current = EstimateTokens(*messages)
	}
	// 第二层把较早历史总结成一组短消息，并保留最近 8 条原始消息，兼顾连续性和窗口预算。
	if current > m.SummarizeAt && len(*messages) > 10 {
		*messages = summarizeOld(ctx, *messages, summarizer, 8, false)
		changed = true
		current = EstimateTokens(*messages)
	}
	// 第三层是接近窗口上限时的硬压缩，只保留更短的最近窗口，优先保证下一轮请求能发出去。
	if current > m.CollapseAt && len(*messages) > 4 {
		*messages = summarizeOld(ctx, *messages, summarizer, 4, true)
		changed = true
	}
	return changed
}

// snipToolOutputs 只裁剪工具消息，避免误删用户需求和模型决策。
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

// summarizeOld 把较早历史折叠为一组 user/assistant 消息，保留最近上下文继续推理。
func summarizeOld(ctx context.Context, messages []*schema.Message, summarizer ChatModel, keepRecent int, hard bool) []*schema.Message {
	if len(messages) <= keepRecent {
		return messages
	}
	// 不能直接按 len-keepRecent 切开：如果 tail 第一条是 tool 消息，会变成没有对应
	// assistant tool_call 的孤立 tool result，下一次模型请求可能被服务端拒绝。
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
	// 用 user + assistant 两条消息承载压缩结果，是为了让模型把摘要理解为已发生的对话上下文，
	// 同时保持后续 tail 消息的角色序列自然衔接。
	out := []*schema.Message{
		schema.UserMessage(userPrefix + summary),
		schema.AssistantMessage(assistantReply, nil),
	}
	out = append(out, tail...)
	return out
}

// getSummary 优先让模型总结；模型不可用时退化为确定性摘要，保证压缩流程不中断。
func getSummary(ctx context.Context, messages []*schema.Message, summarizer ChatModel) string {
	if summarizer != nil {
		// 总结提示词明确保留文件、决策、错误和当前状态；这些信息最影响后续编码正确性。
		// 命令长输出和代码清单在压缩后价值低，优先丢弃。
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

// flattenMessages 给总结模型准备受限长度输入，避免总结本身再次撑爆上下文。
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
		// 每条消息只取前 400 字，避免某一条工具输出独占整个总结输入。
		parts = append(parts, part)
		total += len(part)
	}
	return strings.Join(parts, "\n")
}

// safeSplit 避开以 tool 消息开头的尾部窗口，防止压缩后出现孤立 tool 结果。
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

// extractSummary 是无模型兜底摘要，重点保留文件路径和错误线索。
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
			// 兜底摘要没有语义理解能力，只提取“像路径的字段”和错误行；
			// 这比完全丢失旧上下文更可控，也不会引入新的模型调用失败点。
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

// limitStrings 去重并限制摘要条目数量，避免兜底摘要继续膨胀。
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

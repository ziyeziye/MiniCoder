package agent

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/cloudwego/eino-ext/components/model/openai"
	einomodel "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// ChatModel 抽象 agent 对模型的依赖，便于测试时替换为 fake model。
type ChatModel interface {
	// Generate 返回完整模型响应，适合上下文总结等不需要边输出的内部任务。
	Generate(ctx context.Context, messages []*schema.Message, tools []*schema.ToolInfo) (*schema.Message, error)
	// Stream 返回聚合后的完整响应，同时通过 onToken 把文本片段实时交给上层。
	Stream(ctx context.Context, messages []*schema.Message, tools []*schema.ToolInfo, onToken func(string)) (*schema.Message, error)
}

// EinoChatModel 是对 Eino ToolCallingChatModel 的薄封装，隐藏工具绑定和重试细节。
type EinoChatModel struct {
	base einomodel.ToolCallingChatModel
}

// NewEinoChatModel 使用 OpenAI 兼容配置创建 Eino 模型实例。
func NewEinoChatModel(ctx context.Context, cfg Config) (*EinoChatModel, error) {
	maxTokens := cfg.MaxTokens
	temperature := cfg.Temperature
	// Eino 的 OpenAI 扩展支持 OpenAI-compatible endpoint，因此这里不绑定具体服务商。
	// 上层统一从 OPENAI_* 读取 APIKey、BaseURL 和 Model，agent 只关心运行参数。
	openaiCfg := &openai.ChatModelConfig{
		APIKey:      cfg.APIKey,
		BaseURL:     cfg.BaseURL,
		Model:       cfg.Model,
		MaxTokens:   &maxTokens,
		Temperature: &temperature,
		HTTPClient:  &http.Client{Timeout: 120 * time.Second},
	}
	model, err := openai.NewChatModel(ctx, openaiCfg)
	if err != nil {
		return nil, err
	}
	return &EinoChatModel{base: model}, nil
}

// Generate 对非流式模型调用增加短重试，降低临时网络或限流错误对会话的影响。
func (m *EinoChatModel) Generate(ctx context.Context, messages []*schema.Message, toolInfos []*schema.ToolInfo) (*schema.Message, error) {
	var resp *schema.Message
	err := withRetry(ctx, func() error {
		var err error
		resp, err = m.generateOnce(ctx, messages, toolInfos)
		return err
	})
	return resp, err
}

func (m *EinoChatModel) generateOnce(ctx context.Context, messages []*schema.Message, toolInfos []*schema.ToolInfo) (*schema.Message, error) {
	model := m.base
	if len(toolInfos) > 0 {
		// Eino 的工具绑定返回新的模型视图，避免污染无工具调用路径。
		withTools, err := m.base.WithTools(toolInfos)
		if err != nil {
			return nil, err
		}
		model = withTools
	}
	return model.Generate(ctx, messages)
}

// Stream 保留 CLI 的流式体验，同时把所有 chunk 合并成可写入历史的 assistant 消息。
func (m *EinoChatModel) Stream(ctx context.Context, messages []*schema.Message, toolInfos []*schema.ToolInfo, onToken func(string)) (*schema.Message, error) {
	var resp *schema.Message
	err := withRetry(ctx, func() error {
		var err error
		resp, err = m.streamOnce(ctx, messages, toolInfos, onToken)
		return err
	})
	return resp, err
}

func (m *EinoChatModel) streamOnce(ctx context.Context, messages []*schema.Message, toolInfos []*schema.ToolInfo, onToken func(string)) (*schema.Message, error) {
	model := m.base
	if len(toolInfos) > 0 {
		// 流式路径和非流式路径都要绑定同一份工具 schema，否则模型可能不会返回 tool_calls。
		withTools, err := m.base.WithTools(toolInfos)
		if err != nil {
			return nil, err
		}
		model = withTools
	}
	reader, err := model.Stream(ctx, messages)
	if err != nil {
		return nil, err
	}
	defer reader.Close()

	var chunks []*schema.Message
	for {
		chunk, err := reader.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if chunk == nil {
			continue
		}
		if onToken != nil && chunk.Content != "" {
			// 只把文本内容实时输出给用户；工具调用信息仍保留在 chunk 中，稍后统一合并。
			onToken(chunk.Content)
		}
		chunks = append(chunks, chunk)
	}
	// Eino 的流式返回是多个 Message chunk。合并后才能拿到完整 content、tool_calls 和 usage，
	// agent 主循环也只处理完整的 assistant message。
	return schema.ConcatMessages(chunks)
}

// withRetry 只重试明显的临时错误；配置错误、参数错误会直接返回，避免掩盖根因。
func withRetry(ctx context.Context, fn func() error) error {
	var last error
	for attempt := 0; attempt < 3; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := fn()
		if err == nil {
			return nil
		}
		last = err
		if !isTransientModelError(err) || attempt == 2 {
			return err
		}
		// 指数退避足够处理短暂网络抖动和限流；重试次数保持很小，避免 CLI 长时间无反馈。
		wait := time.Duration(1<<attempt) * time.Second
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return last
}

// isTransientModelError 用字符串特征兼容不同 OpenAI 兼容服务商的错误格式。
func isTransientModelError(err error) bool {
	if err == nil {
		return false
	}
	text := strings.ToLower(err.Error())
	for _, marker := range []string{"timeout", "temporarily", "rate limit", "429", "500", "502", "503", "504", "connection reset", "connection refused"} {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

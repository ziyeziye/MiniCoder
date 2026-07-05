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

type ChatModel interface {
	Generate(ctx context.Context, messages []*schema.Message, tools []*schema.ToolInfo) (*schema.Message, error)
	Stream(ctx context.Context, messages []*schema.Message, tools []*schema.ToolInfo, onToken func(string)) (*schema.Message, error)
}

type EinoChatModel struct {
	base einomodel.ToolCallingChatModel
}

func NewEinoChatModel(ctx context.Context, cfg Config) (*EinoChatModel, error) {
	maxTokens := cfg.MaxTokens
	temperature := cfg.Temperature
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
		withTools, err := m.base.WithTools(toolInfos)
		if err != nil {
			return nil, err
		}
		model = withTools
	}
	return model.Generate(ctx, messages)
}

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
			onToken(chunk.Content)
		}
		chunks = append(chunks, chunk)
	}
	return schema.ConcatMessages(chunks)
}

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

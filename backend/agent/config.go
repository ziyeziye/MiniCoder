package agent

import (
	"fmt"
	"strings"

	appconfig "mini-coder/config"
)

// Config 是 agent 内核运行所需的最小配置集合。
type Config struct {
	Workspace        string
	Model            string
	APIKey           string
	BaseURL          string
	MaxTokens        int
	Temperature      float32
	MaxContextTokens int
	MaxRounds        int
}

// ConfigFromAppConfig 把项目级配置转换为 agent 运行配置。
// LLM 服务商信息沿用 OPENAI_*，MiniCoder 只保留运行时预算类参数。
func ConfigFromAppConfig(workspace string, appCfg *appconfig.Config) Config {
	if appCfg == nil {
		appCfg = &appconfig.Config{}
	}
	// 模型服务商字段不在 agent 包里直接读环境变量，避免配置入口分散。
	// 这里仅做默认值兜底和类型转换，具体环境变量映射交给 config 包负责。
	return Config{
		Workspace:        workspace,
		Model:            firstNonEmpty(appCfg.OpenAIModel, "gpt-4.1-mini"),
		APIKey:           appCfg.OpenAIApiKey,
		BaseURL:          appCfg.OpenAIBaseUrl,
		MaxTokens:        firstPositive(appCfg.MiniCoderMaxTokens, 4096),
		Temperature:      appCfg.MiniCoderTemperature,
		MaxContextTokens: firstPositive(appCfg.MiniCoderMaxContext, 128000),
		MaxRounds:        firstPositive(appCfg.MiniCoderMaxRounds, 50),
	}
}

// Validate 只校验启动 agent 必需的配置，让错误信息直接指向可修复的环境变量。
func (c Config) Validate() error {
	// BaseURL 可以为空：部分 SDK 或服务商可能使用默认地址；API key 和 model 则必须明确。
	if strings.TrimSpace(c.APIKey) == "" {
		return fmt.Errorf("missing API key: set OPENAI_API_KEY")
	}
	if strings.TrimSpace(c.Model) == "" {
		return fmt.Errorf("missing model: set OPENAI_MODEL")
	}
	if c.MaxRounds <= 0 {
		return fmt.Errorf("max rounds must be greater than 0")
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func firstPositive(value, fallback int) int {
	if value > 0 {
		return value
	}
	return fallback
}

package agent

import (
	"fmt"
	"strings"

	appconfig "mini-coder/config"
)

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

func ConfigFromAppConfig(workspace string, appCfg *appconfig.Config) Config {
	if appCfg == nil {
		appCfg = &appconfig.Config{}
	}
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

func (c Config) Validate() error {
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

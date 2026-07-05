package agent

import (
	"testing"

	appconfig "mini-coder/config"
)

func TestConfigFromAppConfigUsesOpenAIConfig(t *testing.T) {
	cfg := ConfigFromAppConfig("/tmp/work", &appconfig.Config{
		OpenAIApiKey:         "openai-key",
		OpenAIBaseUrl:        "https://openai.example/v1",
		OpenAIModel:          "openai-model",
		MiniCoderMaxTokens:   1234,
		MiniCoderMaxContext:  5678,
		MiniCoderMaxRounds:   9,
		MiniCoderTemperature: 0.3,
	})
	if cfg.Model != "openai-model" {
		t.Fatalf("model = %q", cfg.Model)
	}
	if cfg.APIKey != "openai-key" {
		t.Fatalf("api key = %q", cfg.APIKey)
	}
	if cfg.BaseURL != "https://openai.example/v1" {
		t.Fatalf("base url = %q", cfg.BaseURL)
	}
	if cfg.MaxTokens != 1234 || cfg.MaxContextTokens != 5678 || cfg.MaxRounds != 9 {
		t.Fatalf("agent runtime config not mapped: %+v", cfg)
	}
	if cfg.Temperature != 0.3 {
		t.Fatalf("temperature = %f", cfg.Temperature)
	}
}

func TestConfigFromAppConfigDefaults(t *testing.T) {
	cfg := ConfigFromAppConfig("/tmp/work", &appconfig.Config{OpenAIApiKey: "openai-key"})
	if cfg.Model != "gpt-4.1-mini" {
		t.Fatalf("model = %q", cfg.Model)
	}
	if cfg.MaxTokens != 4096 || cfg.MaxContextTokens != 128000 || cfg.MaxRounds != 50 {
		t.Fatalf("defaults not applied: %+v", cfg)
	}
	if cfg.Temperature != 0 {
		t.Fatalf("temperature = %f", cfg.Temperature)
	}
}

func TestConfigValidateMissingAPIKey(t *testing.T) {
	cfg := ConfigFromAppConfig("/tmp/work", &appconfig.Config{})
	cfg.APIKey = ""
	if err := cfg.Validate(); err == nil {
		t.Fatalf("expected missing key error")
	}
}

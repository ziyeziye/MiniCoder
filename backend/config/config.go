package config

import (
	"fmt"
	"sync"

	"github.com/spf13/viper"
)

type Config struct {
	Port                 int     `mapstructure:"PORT"`
	OpenAIApiKey         string  `mapstructure:"OPENAI_API_KEY"`
	OpenAIBaseUrl        string  `mapstructure:"OPENAI_BASE_URL"`
	OpenAIEmbedding      string  `mapstructure:"OPENAI_EMBEDDING"`
	OpenAIReranker       string  `mapstructure:"OPENAI_RERANKER"`
	OpenAIModel          string  `mapstructure:"OPENAI_MODEL"`
	MiniCoderMaxTokens   int     `mapstructure:"MINICODER_MAX_TOKENS"`
	MiniCoderTemperature float32 `mapstructure:"MINICODER_TEMPERATURE"`
	MiniCoderMaxContext  int     `mapstructure:"MINICODER_MAX_CONTEXT"`
	MiniCoderMaxRounds   int     `mapstructure:"MINICODER_MAX_ROUNDS"`
}

var (
	cfg  *Config
	once sync.Once
)

func Load() (*Config, error) {
	var err error
	once.Do(func() {
		cfg = &Config{}
		viper.SetDefault("PORT", 8080)
		viper.SetDefault("MINICODER_MAX_TOKENS", 4096)
		viper.SetDefault("MINICODER_TEMPERATURE", 0)
		viper.SetDefault("MINICODER_MAX_CONTEXT", 128000)
		viper.SetDefault("MINICODER_MAX_ROUNDS", 50)

		if err = viper.Unmarshal(cfg); err != nil {
			err = fmt.Errorf("unmarshal config: %w", err)
			return
		}
		if viper.IsSet("APP_PORT") {
			cfg.Port = viper.GetInt("APP_PORT")
		}

		if err = cfg.validate(); err != nil {
			err = fmt.Errorf("validate config: %w", err)
		}
	})
	return cfg, err
}

func (c *Config) validate() error {
	if c.Port == 0 {
		return fmt.Errorf("Port is required")
	}
	return nil
}

func Get() *Config {
	return cfg
}

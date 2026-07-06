package agent

var pricingPerMillionTokens = map[string][2]float64{
	"gpt-4.1":           {2, 8},
	"gpt-4.1-mini":      {0.4, 1.6},
	"gpt-4.1-nano":      {0.1, 0.4},
	"gpt-4o":            {2.5, 10},
	"gpt-4o-mini":       {0.15, 0.6},
	"o4-mini":           {1.1, 4.4},
	"deepseek-chat":     {0.27, 1.10},
	"deepseek-reasoner": {0.55, 2.19},
	"qwen-max":          {0.78, 3.9},
}

// EstimateCostUSD 用静态价格表粗略估算费用；未知模型返回 ok=false，由 CLI 决定展示方式。
func EstimateCostUSD(model string, promptTokens, completionTokens int) (float64, bool) {
	rates, ok := pricingPerMillionTokens[model]
	if !ok {
		return 0, false
	}
	return float64(promptTokens)*rates[0]/1_000_000 + float64(completionTokens)*rates[1]/1_000_000, true
}

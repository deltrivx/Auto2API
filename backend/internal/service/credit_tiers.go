package service

// 统一积分档位表。
//
// Auto2API 的计价单位是「积分」，而 WorkBuddy 有一套官方积分计费体系，
// 因此以它为锚：同一个模型在各平台应当落到相近的积分档位，否则会出现
// 「同样跑 deepseek-v4-flash，WorkBuddy 扣 112、别家只扣 1」的荒谬差距。
//
// 档位值取自 WorkBuddy 线上真实计价的统计中位数（USD/1M token 口径的积分值），
// 不是凭空拍的：
//   glm-5.3       ≈ 687
//   deepseek-v4-pro ≈ 507
//   kimi-k2.5     ≈ 129
//   deepseek-v4-flash ≈ 112
//   hy4free / hy3 ≈ 100
//   wb-lite       ≈ 29
//
// 匹配顺序自上而下，先命中先生效，越具体的模型放在越前面。

import "strings"

// creditTier 是一个积分档位。
type creditTier struct {
	name string
	// prefixes 是该档位覆盖的模型名前缀（小写）。
	prefixes []string
	// inputPer1M / outputPer1M 是每百万 token 的积分消耗。
	inputPer1M  float64
	outputPer1M float64
	// contextLimit 是上下文上限，只用于展示。
	contextLimit int64
}

// creditTiers 是全局档位表，顺序即优先级。
var creditTiers = []creditTier{
	{
		name:         "旗舰",
		prefixes:     []string{"glm-5.3", "glm-5.2", "glm-5"},
		inputPer1M:   687,
		outputPer1M:  642,
		contextLimit: 200_000,
	},
	{
		name:         "高级",
		prefixes:     []string{"deepseek-v4-pro", "deepseek-v4.1-pro", "doubao-seed-2.1-pro", "kimi-k3.1-pro", "kimi-k3"},
		inputPer1M:   507,
		outputPer1M:  494,
		contextLimit: 200_000,
	},
	{
		name:         "标准",
		prefixes:     []string{"kimi-k2.5", "kimi-k2.8", "doubao-seed-2.1-turbo", "minimax-m3", "qwen4-max", "qwen3.8-max"},
		inputPer1M:   129,
		outputPer1M:  130,
		contextLimit: 200_000,
	},
	{
		name:         "高速",
		prefixes:     []string{"deepseek-v4.1-flash", "deepseek-v4-1-flash", "deepseek-v4-flash", "mimo-v2.6-flash", "glm-5.3-flash", "doubao-seed-code", "qwen3.8-flash", "minimax-m3.1-flash", "dola-seed"},
		inputPer1M:   112,
		outputPer1M:  90,
		contextLimit: 200_000,
	},
	{
		name: "轻量",
		prefixes: []string{"hy3", "hy4", "step-", "doubao", "qwen", "minimax", "kimi-k2",
			// WorkBuddy 私有路由模型：上游 /v3/config 不给 credits，价格表也没有条目。
			"balanced-model", "default-model", "codewise-"},
		inputPer1M:   100,
		outputPer1M:  97,
		contextLimit: 128_000,
	},
	{
		name:         "迷你",
		prefixes:     []string{"wb-lite", "lite", "mini", "nano"},
		inputPer1M:   29,
		outputPer1M:  29,
		contextLimit: 128_000,
	},
}

// creditTierFor 按模型名找档位。返回的是每百万 token 的积分值。
//
// 未命中任何档位时返回 false，由调用方决定是否使用通用兜底。
func creditTierFor(model string) (inputPer1M, outputPer1M float64, contextLimit int64, matched bool) {
	lower := strings.ToLower(strings.TrimSpace(model))
	for _, tier := range creditTiers {
		for _, p := range tier.prefixes {
			if strings.HasPrefix(lower, p) {
				return tier.inputPer1M, tier.outputPer1M, tier.contextLimit, true
			}
		}
	}
	// 上游常在模型名后追加版本或日期后缀（如 deepseek-v4-1-flash-261017、
	// kimi-k2.8-preview），前缀匹配不到时去掉这些尾段再试一次。
	trimmed := trimModelSuffix(lower)
	if trimmed != lower {
		for _, tier := range creditTiers {
			for _, p := range tier.prefixes {
				if strings.HasPrefix(trimmed, p) || strings.HasPrefix(p, trimmed) {
					return tier.inputPer1M, tier.outputPer1M, tier.contextLimit, true
				}
			}
		}
	}
	return 0, 0, 0, false
}

// trimModelSuffix 去掉模型名末尾的版本/日期段。
//
// "deepseek-v4-1-flash-261017" -> "deepseek-v4-1-flash"
// "kimi-k2.8-preview"          -> "kimi-k2.8"
// 只从后往前剥掉「全是数字」或「纯字母的已知修饰词」的段，避免误伤模型主体。
func trimModelSuffix(model string) string {
	modifiers := map[string]bool{
		"preview": true, "official": true, "latest": true, "exp": true,
		"beta": true, "alpha": true, "auto": true, "high": true, "low": true,
		"turbo": false, "pro": false, "flash": false, // 这几个属于模型名主体，不剥
	}
	parts := strings.Split(model, "-")
	for len(parts) > 1 {
		last := parts[len(parts)-1]
		allDigits := true
		for _, r := range last {
			if r < '0' || r > '9' {
				allDigits = false
				break
			}
		}
		if allDigits || modifiers[last] {
			parts = parts[:len(parts)-1]
			continue
		}
		break
	}
	return strings.Join(parts, "-")
}

// creditsPerUSD 是上游积分与美元的换算比率：1 美元 = 100 积分。
//
// WorkBuddy 与 Trae 双站点的积分体系都以此为准（国内站本身就是积分，
// 国际站按原生美元 × 100 折算），因此上游扣 100 积分等价于 1 美元成本。
const creditsPerUSD = 100.0

// creditTierUSD 把一次请求的上游积分成本折算成美元。
//
// Auto2API 只做网关、不赚差价：客户实扣必须等于上游真实扣掉的积分成本。
func creditTierUSD(model string, tokens UsageTokens) float64 {
	credits := creditTierCost(model, tokens)
	if credits <= 0 {
		return 0
	}
	return credits / creditsPerUSD
}

// creditTierCost 按档位算一次请求的积分成本。
//
// 缓存读取按输入档的 10% 计（与 WorkBuddy 口径一致）。
func creditTierCost(model string, tokens UsageTokens) float64 {
	inPer1M, outPer1M, _, matched := creditTierFor(model)
	if !matched {
		// 未命中档位的模型按「标准」档兜底，宁可略高也不要静默免费。
		inPer1M, outPer1M = 129, 130
	}
	input := tokens.InputTokens + tokens.ImageInputTokens + tokens.CacheCreationTokens
	cached := tokens.CacheReadTokens
	const perM = 1_000_000
	cost := float64(input)/perM*inPer1M +
		float64(cached)/perM*inPer1M*0.1 +
		float64(tokens.OutputTokens)/perM*outPer1M
	return cost
}

// isOwnedCreditPlatform 判断平台是否属于自有平台（WorkBuddy / Trae）。
//
// 这些平台的模型目录来自上游、型号变动频繁，不可能全部进价格表，
// 因此它们的计费都允许用积分档位表兜底。
func isOwnedCreditPlatform(platform string) bool {
	switch platform {
	case PlatformWorkBuddyCN, PlatformWorkBuddyIntl,
		PlatformTraeCN, PlatformTraeIntl:
		return true
	}
	return false
}

// isTraePlatformName 判断平台常量是否属于 Trae。
//
// 模型广场的 lookupOfficialPricing 只拿得到平台字符串，这里单独提供一个
// 不依赖 *Account 的判断，避免为了一个布尔值构造账号对象。
func isTraePlatformName(platform string) bool {
	switch platform {
	case PlatformTraeCN, PlatformTraeIntl:
		return true
	}
	return false
}

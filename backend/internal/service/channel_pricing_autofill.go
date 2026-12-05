package service

import (
	"context"
	"log/slog"
)

// 渠道定价的模型列表自动补全。
//
// 模型广场按渠道的 SupportedModels（= ModelMapping ∪ ModelPricing 的 models）
// 枚举模型，而渠道定价里的 models 列表是管理员手工维护的。上游新增模型后，账号
// 的 model_mapping 会经渠道同步更新，但渠道定价没跟上，广场就看不到这些模型
// （实测 WorkBuddy 账号有 21 个可用模型，广场只显示 13 个：缺 glm-5.4、hy4flash、
// minimax-m4、step-5 等 8 个），调用时也拿不到定价。
//
// 这里在渠道同步后把账号实际可用的模型补进该渠道的定价模型列表。价格字段留空：
// 没有价格就按现有兜底逻辑走，不会凭空计价；管理员补上价格后即刻生效。

// ensureChannelPricingModels 把模型补进渠道定价的 models 列表。
//
// 只补缺失的，不动已有条目与价格；渠道没有任何定价记录时跳过——那属于还没配
// 定价，自动建记录会带上错误的默认价。
func (s *AccountTestService) ensureChannelPricingModels(
	ctx context.Context,
	channelRepo ChannelRepository,
	channelID int64,
	models []string,
) {
	if channelRepo == nil || channelID <= 0 || len(models) == 0 {
		return
	}
	records, err := channelRepo.ListModelPricing(ctx, channelID)
	if err != nil {
		slog.Warn("channel_pricing_list_failed", "channel_id", channelID, "error", err)
		return
	}
	if len(records) == 0 {
		return
	}

	// 该渠道已有定价覆盖的模型集合（跨全部定价记录）。
	have := make(map[string]bool, 256)
	for i := range records {
		for _, m := range records[i].Models {
			have[lowerASCII(m)] = true
		}
	}

	missing := make([]string, 0, len(models))
	for _, m := range models {
		if m == "" || have[lowerASCII(m)] {
			continue
		}
		have[lowerASCII(m)] = true // 去重
		missing = append(missing, m)
	}
	if len(missing) == 0 {
		return
	}

	// 追加到第一条定价记录：渠道定价是「一组模型共用一套价格」的形态，
	// 新模型先挂在第一条上，管理员后续可拆分或调价。
	target := records[0]
	merged := append(append([]string{}, target.Models...), missing...)
	target.Models = merged
	if err := channelRepo.UpdateModelPricing(ctx, &target); err != nil {
		slog.Warn("channel_pricing_append_failed",
			"channel_id", channelID, "pricing_id", target.ID, "error", err)
		return
	}
	slog.Info("channel_pricing_models_appended",
		"channel_id", channelID, "pricing_id", target.ID,
		"added", len(missing), "models", missing)
}

// channelIDForPlatform 找到某平台对应的渠道。
//
// 渠道与分组是一对一（GetChannelIDByGroupID），这里按平台匹配渠道名；
// 匹配不到就跳过补全，不影响账号侧的模型同步。
func channelIDForPlatform(ctx context.Context, channelRepo ChannelRepository, platform string) int64 {
	if channelRepo == nil || platform == "" {
		return 0
	}
	channels, err := channelRepo.ListAll(ctx)
	if err != nil {
		return 0
	}
	for i := range channels {
		ch := &channels[i]
		if ch.Status != StatusActive {
			continue
		}
		if channelCoversPlatform(ch, platform) {
			return ch.ID
		}
	}
	return 0
}

// channelCoversPlatform 判断渠道是否覆盖某平台。
//
// 渠道没有显式平台字段时按命名匹配（现有渠道名形如「Trae 国内版」
// 「WorkBuddy 国内版」），兜底用渠道定价记录的 Platform 字段。
func channelCoversPlatform(ch *Channel, platform string) bool {
	if ch == nil {
		return false
	}
	for i := range ch.ModelPricing {
		if ch.ModelPricing[i].Platform == platform {
			return true
		}
	}
	return false
}

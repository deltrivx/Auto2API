package service

import (
	"context"
	"log/slog"
	"time"
)

// 渠道模型目录的定时同步服务。
//
// 上游随时上下线模型，而账号的 model_mapping 此前只能靠管理员逐个账号手动同步。
// 账号一多就会长期处于「模型不全」的状态：模型广场按 model_mapping 过滤，渠道
// 定价按目录取，缺模型还会连带缺价格（minimax-m4 定价缺失即如此）。
//
// 这里每隔 CatalogSyncInterval 把每个渠道下的账号对齐到上游最新目录，并在模型
// 集合真的变化时发一条公告，让用户知道哪些渠道的模型更新了。

// CatalogSyncInterval 是渠道级目录同步的间隔。
const CatalogSyncInterval = 6 * time.Hour

// channelSyncPlatforms 是参与同步的渠道。
var channelSyncPlatforms = []string{
	PlatformTraeCN,
	PlatformTraeIntl,
	PlatformWorkBuddyCN,
	PlatformWorkBuddyIntl,
}

// ChannelCatalogSyncService 持有同步与公告所需的依赖。
type ChannelCatalogSyncService struct {
	accountRepo AccountRepository
	test        *AccountTestService
	announce    *AnnouncementService
	// channelRepo 用于把上游新增的模型补进渠道定价，否则模型广场按渠道的
	// SupportedModels 枚举时看不到这些模型（实测 WorkBuddy 账号有 21 个可用
	// 模型，广场只显示 13 个）。
	channelRepo ChannelRepository
}

// NewChannelCatalogSyncService 创建渠道目录同步服务。
func NewChannelCatalogSyncService(
	accountRepo AccountRepository,
	test *AccountTestService,
	announce *AnnouncementService,
	channelRepo ChannelRepository,
) *ChannelCatalogSyncService {
	return &ChannelCatalogSyncService{
		accountRepo: accountRepo,
		test:        test,
		announce:    announce,
		channelRepo: channelRepo,
	}
}

// Start 启动定时同步循环。ctx 取消时退出。
func (s *ChannelCatalogSyncService) Start(ctx context.Context) {
	if s == nil || s.test == nil || s.accountRepo == nil {
		return
	}
	StartCatalogSync(ctx, CatalogSyncInterval, s.SyncAll, s.Notify)
}

// SyncAll 同步全部渠道并返回各渠道的变化集。
func (s *ChannelCatalogSyncService) SyncAll(ctx context.Context) []*traeCatalogChange {
	if s == nil || s.test == nil || s.accountRepo == nil {
		return nil
	}
	out := make([]*traeCatalogChange, 0, len(channelSyncPlatforms))
	for _, platform := range channelSyncPlatforms {
		select {
		case <-ctx.Done():
			return out
		default:
		}
		accounts, err := s.accountRepo.ListSchedulableByPlatform(ctx, platform)
		if err != nil {
			slog.Warn("channel_catalog_list_accounts_failed", "platform", platform, "error", err)
			continue
		}
		if len(accounts) == 0 {
			continue
		}
		var change *traeCatalogChange
		if IsTraePlatform(platform) {
			change = s.test.SyncTraeChannelModels(ctx, 0, platform, accounts)
		} else {
			change = s.test.SyncWorkBuddyChannelModels(ctx, 0, platform, accounts)
		}
		if change != nil {
			out = append(out, change)
		}
		// 把该渠道账号实际可用的模型补进渠道定价，让模型广场能看到它们。
		s.syncChannelPricing(ctx, platform, accounts)
	}
	return out
}

// syncChannelPricing 把渠道下账号实际可用的模型补进渠道定价列表。
//
// 只补缺失的模型名，价格字段留空——没有价格就按现有兜底逻辑走，不会凭空计价；
// 管理员补上价格后即刻生效。
func (s *ChannelCatalogSyncService) syncChannelPricing(ctx context.Context, platform string, accounts []Account) {
	if s == nil || s.channelRepo == nil || len(accounts) == 0 {
		return
	}
	channelID := channelIDForPlatform(ctx, s.channelRepo, platform)
	if channelID <= 0 {
		return
	}
	// 账号实际可用的模型并集（model_mapping 已由渠道同步对齐到上游）。
	union := make(map[string]bool, 128)
	for i := range accounts {
		acc := &accounts[i]
		if acc.Status != StatusActive || !acc.Schedulable {
			continue
		}
		for name := range traeMappingKeySet(acc.Credentials) {
			union[name] = true
		}
	}
	if len(union) == 0 {
		return
	}
	models := make([]string, 0, len(union))
	for m := range union {
		models = append(models, m)
	}
	s.test.ensureChannelPricingModels(ctx, s.channelRepo, channelID, models)
}

// Notify 把一次渠道变化发成公告。
func (s *ChannelCatalogSyncService) Notify(ctx context.Context, change *traeCatalogChange) {
	if s == nil || s.announce == nil || change == nil || !change.HasChange() {
		return
	}
	title, content := CatalogAnnouncement(change)
	if title == "" || content == "" {
		return
	}
	_, err := s.announce.Create(ctx, &CreateAnnouncementInput{
		Title:      title,
		Content:    content,
		Status:     AnnouncementStatusActive,
		NotifyMode: AnnouncementNotifyModeSilent,
	})
	if err != nil {
		slog.Warn("channel_catalog_announce_failed", "platform", change.Platform, "error", err)
	}
}


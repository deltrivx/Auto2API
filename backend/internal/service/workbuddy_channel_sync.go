package service

import (
	"context"
	"log/slog"
	"sync"
)

// WorkBuddy 渠道级批量同步「最新支持模型」。
//
// 与 Trae 同构：WorkBuddy 的 /v3/config 也是「该账号当前可用的全部模型」，
// 随套餐与灰度实时下发。账号一多就得逐个手动同步，模型不全会连带缺渠道定价。
//
// 与 Trae 的差别：WorkBuddy 上游**本身就只返回可用模型**，不需要额外探测；
// 这里直接取各账号目录的并集写回，保证同渠道账号能力一致。

// syncWorkBuddyChannelCatalog 把某渠道下所有账号的模型目录对齐到上游最新。
func (s *AccountTestService) syncWorkBuddyChannelCatalog(ctx context.Context, channelID int64, platform string, accounts []Account) *traeCatalogChange {
	change := &traeCatalogChange{ChannelID: channelID, Platform: platform, Total: len(accounts)}
	if len(accounts) == 0 {
		return change
	}

	const maxParallel = 4
	sem := make(chan struct{}, maxParallel)
	var mu sync.Mutex
	union := make(map[string]struct{}, 128)
	perAccount := make(map[int64]bool, len(accounts))

	var wg sync.WaitGroup
	for i := range accounts {
		acc := accounts[i]
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()

			models, err := s.fetchWorkBuddyUpstreamModels(ctx, &acc)
			if err != nil || len(models) == 0 {
				mu.Lock()
				change.Failed++
				mu.Unlock()
				return
			}
			mu.Lock()
			perAccount[acc.ID] = true
			for _, m := range models {
				union[m] = struct{}{}
			}
			mu.Unlock()
		}()
	}
	wg.Wait()

	if len(union) == 0 {
		// 一个账号都没拉到（全部凭据失效）：不动现有映射，避免把账号清空。
		slog.Warn("workbuddy_channel_catalog_sync_empty",
			"channel_id", channelID, "platform", platform, "failed", change.Failed)
		return change
	}

	latest := make([]string, 0, len(union))
	for m := range union {
		latest = append(latest, m)
	}
	sortStrings(latest)

	// 先探测一次实际可用性：/v3/config 给的是「上游支持哪些」，账号能不能真正
	// 调通还要看凭据（实测 token 签发方与站点不匹配时网关直接回 401，模型列表
	// 却照样拉得到）。本次同步落库的必须是当前实际能用的集合。
	s.ProbeWorkBuddyChannelModels(ctx, platform, accounts, latest)

	var baseline map[string]bool
	for i := range accounts {
		acc := &accounts[i]
		if !perAccount[acc.ID] {
			continue
		}
		old := traeMappingKeySet(acc.Credentials)
		if baseline == nil {
			baseline = old
		}
		if err := s.applyWorkBuddyLatestModels(ctx, acc, latest); err != nil {
			mu.Lock()
			change.Failed++
			mu.Unlock()
			continue
		}
	}

	if baseline == nil {
		return change
	}
	inLatest := make(map[string]bool, len(latest))
	for _, m := range latest {
		inLatest[m] = true
	}
	for _, m := range latest {
		if !baseline[lowerASCII(m)] {
			change.Added = append(change.Added, m)
		}
	}
	for id := range baseline {
		if !inLatest[id] {
			change.Removed = append(change.Removed, id)
		}
	}
	return change
}

// applyWorkBuddyLatestModels 把上游最新模型写回账号凭据并落库。
//
// WorkBuddy 的 model_mapping 值为模型 id（与既有账号写法一致），上游 /v3/config
// 已保证返回的是可用模型，不需要像 Trae 那样探测。
func (s *AccountTestService) applyWorkBuddyLatestModels(ctx context.Context, account *Account, latest []string) error {
	if account == nil || s.accountRepo == nil {
		return nil
	}
	if account.Credentials == nil {
		account.Credentials = map[string]any{}
	}
	// 只写「当前实际能用」的模型：上游目录是「支持哪些」，能不能调通靠探测。
	usable := make([]string, 0, len(latest))
	for _, m := range latest {
		if !TraeModelProbed(account.Platform, m) || TraeModelAvailable(account.Platform, m) {
			usable = append(usable, m)
		}
	}
	mapping := make(map[string]any, len(usable))
	for _, m := range usable {
		mapping[m] = m
	}
	account.Credentials["model_mapping"] = mapping

	// extra 里的目录缓存保留**上游支持的全部模型**——「同步上游支持的模型」要的
	// 就是这个全集；「同步最新支持模型」与模型广场读的是探测后的可用集合。
	if err := s.persistWorkBuddyModels(ctx, account, latest); err != nil {
		slog.Warn("workbuddy_models_cache_persist_failed", "account_id", account.ID, "error", err)
	}
	return s.accountRepo.Update(ctx, account)
}

// SyncWorkBuddyChannelModels 同步一个渠道下全部账号的最新支持模型。
func (s *AccountTestService) SyncWorkBuddyChannelModels(ctx context.Context, channelID int64, platform string, accounts []Account) *traeCatalogChange {
	change := s.syncWorkBuddyChannelCatalog(ctx, channelID, platform, accounts)
	// 把账号实际可用的模型补进渠道定价，否则模型广场按渠道的 SupportedModels
	// 枚举时看不到它们（实测 WorkBuddy 账号 21 个可用模型，广场只显示 13 个）。
	// 放在这里而不是批量入口，是因为 HTTP 接口直接调本函数。
	s.syncChannelPricingModels(ctx, platform, accounts)
	return change
}



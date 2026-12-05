package service

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"
)

// 按渠道批量同步「最新支持模型」。
//
// 背景：Trae 把一次会话的模型目录放在上游，平台此前只在账号编辑页提供单账号
// 同步，且 `persistTraeModels` 明确「只缓存目录，不改 model_mapping——那是用户的
// 选择」。结果是上游上下线模型后，账号的 model_mapping 不会跟着变：模型广场按
// model_mapping 过滤，渠道定价按目录取，账号一多就得逐个手动点，模型不全、价格
// 缺失的问题会反复出现（本次 minimax-m4 定价缺失、custom_model_* 混入即源于此）。
//
// 这里补上渠道级的自动同步：以渠道为单位，取该渠道下全部账号的上游目录并集，
// 写回每个账号的 model_mapping / model_dev_names / model_functions，同时把新增
// 与下线的模型记进变更集，供公告与模型广场使用。

// traeCatalogChange 记录一次渠道级同步发现的模型变化。
type traeCatalogChange struct {
	ChannelID int64
	Platform  string
	Added     []string
	Removed   []string
	// Failed 是同步失败的账号数（凭据失效等），用于提示而非阻断。
	Failed int
	Total  int
}

// HasChange 判断这次同步是否真的改变了模型集合。
func (c *traeCatalogChange) HasChange() bool {
	return c != nil && (len(c.Added) > 0 || len(c.Removed) > 0)
}

// syncTraeChannelCatalog 把某渠道下所有账号的模型目录对齐到上游最新。
//
// 做法：并发向每个账号拉一次上游目录，取并集作为该渠道的「最新支持模型」，再把
// 并集写回每个账号——这样同一渠道的账号能力一致，不会因为某个账号的目录旧而
// 缺模型。custom_model_* 占位符已在解析层过滤，不会进来。
func (s *AccountTestService) syncTraeChannelCatalog(ctx context.Context, channelID int64, platform string, accounts []Account) *traeCatalogChange {
	change := &traeCatalogChange{ChannelID: channelID, Platform: platform, Total: len(accounts)}
	if len(accounts) == 0 {
		return change
	}

	site := traeSiteForPlatform(platform)
	if site == nil {
		return change
	}

	// 并发拉取，账号多时不至于串行卡住；上限 6 避免打爆上游。
	const maxParallel = 6
	sem := make(chan struct{}, maxParallel)
	var mu sync.Mutex
	union := make(map[string]traeModel, 128)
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

			token := traeTokenOf(acc.Credentials)
			if token.Access == "" {
				mu.Lock()
				change.Failed++
				mu.Unlock()
				return
			}
			models, err := fetchTraeModels(ctx, site, token)
			if err != nil || len(models) == 0 {
				mu.Lock()
				change.Failed++
				mu.Unlock()
				return
			}
			mu.Lock()
			perAccount[acc.ID] = true
			for _, m := range models {
				union[m.ID] = m
			}
			mu.Unlock()
		}()
	}
	wg.Wait()

	if len(union) == 0 {
		// 一个账号都没拉到（全部凭据失效）：不动现有映射，避免把账号清空。
		slog.Warn("trae_channel_catalog_sync_empty", "channel_id", channelID, "platform", platform, "failed", change.Failed)
		return change
	}

	// 上游目录的 ID 集合，即该渠道的最新支持模型。
	latest := make(map[string]traeModel, len(union))
	for id, m := range union {
		latest[id] = m
	}

	// 逐账号对齐，并统计相对原有映射的变化（以第一个成功账号为基准代表该渠道）。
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
		if err := s.applyTraeLatestModels(ctx, acc, latest); err != nil {
			mu.Lock()
			change.Failed++
			mu.Unlock()
			continue
		}
	}

	if baseline == nil {
		return change
	}
	for id := range latest {
		if !baseline[id] {
			change.Added = append(change.Added, id)
		}
	}
	for id := range baseline {
		if _, ok := latest[id]; !ok {
			change.Removed = append(change.Removed, id)
		}
	}
	return change
}

// traeMappingKeySet 取账号 model_mapping 的键集合（小写）。
func traeMappingKeySet(creds map[string]any) map[string]bool {
	out := make(map[string]bool)
	m, ok := creds["model_mapping"].(map[string]any)
	if !ok {
		return out
	}
	for k := range m {
		k = strings.TrimSpace(k)
		if k != "" {
			out[strings.ToLower(k)] = true
		}
	}
	return out
}

// applyTraeLatestModels 把上游最新目录写回账号凭据并落库。
//
// model_mapping 的值是上游真实模型名（与现有账号的写法一致）；派生的
// model_dev_names / model_functions 按最新目录重建，缺了就发不出去。
func (s *AccountTestService) applyTraeLatestModels(ctx context.Context, account *Account, latest map[string]traeModel) error {
	if account == nil || s.accountRepo == nil {
		return nil
	}
	if account.Credentials == nil {
		account.Credentials = map[string]any{}
	}

	mapping := make(map[string]any, len(latest))
	devNames := make(map[string]any, len(latest))
	functions := make(map[string]any, len(latest))
	for id, m := range latest {
		mapping[id] = id
		if m.DevModel != "" {
			devNames[id] = m.DevModel
		}
		if m.Function != "" {
			functions[id] = m.Function
		}
	}
	account.Credentials["model_mapping"] = mapping
	account.Credentials["model_dev_names"] = devNames
	account.Credentials["model_functions"] = functions

	// 同步刷新 extra 里的目录缓存，让「同步最新支持模型」读到的也是最新。
	models := make([]traeModel, 0, len(latest))
	for _, m := range latest {
		models = append(models, m)
	}
	if err := s.persistTraeModels(ctx, account, models); err != nil {
		slog.Warn("trae_models_cache_persist_failed", "account_id", account.ID, "error", err)
	}

	return s.accountRepo.Update(ctx, account)
}

// SyncTraeChannelModels 同步一个渠道下全部账号的最新支持模型，返回变化集。
func (s *AccountTestService) SyncTraeChannelModels(ctx context.Context, channelID int64, platform string, accounts []Account) *traeCatalogChange {
	return s.syncTraeChannelCatalog(ctx, channelID, platform, accounts)
}

// traeCatalogSyncInterval 是渠道级自动同步的间隔。
const traeCatalogSyncInterval = 6 * time.Hour

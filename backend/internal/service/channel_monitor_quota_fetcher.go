package service

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/DeltrivX/Auto2API/internal/domain"
)

// 渠道监控配额数据源。
//
// 只做「读上游 + 归一成 MonitorQuotaSnapshot」，不参与任何本地计费或估算：
// Auto2API 只做网关，额度一律以上游官方返回为准，并与账号页的积分展示共用
// 同一份口径（WorkBuddy 按积分包求和，Trae 按 usage_summary 的 total/used）。
type ChannelMonitorQuotaFetcher interface {
	// ValidateQuotaAccount 校验账号能充当该 provider 的配额数据源。
	ValidateQuotaAccount(ctx context.Context, accountID int64, provider string) error
	// FetchMonitorQuota 抓取一次额度快照；失败时返回 Success=false 的快照。
	FetchMonitorQuota(ctx context.Context, accountID int64, provider string) *domain.MonitorQuotaSnapshot
}

// OAuthMonitorQuotaFetcher 覆盖 OAuth 直连平台（WorkBuddy / Trae 各两个站点）。
//
// 这些平台没有 API key 形态，监控只能读关联账号的上游额度，所以按账号 ID 取快照。
type OAuthMonitorQuotaFetcher struct {
	accounts AccountRepository

	mu    sync.Mutex
	cache map[int64]oauthMonitorQuotaCacheEntry
	now   func() time.Time
}

type oauthMonitorQuotaCacheEntry struct {
	snapshot *domain.MonitorQuotaSnapshot
	expireAt time.Time
}

// NewOAuthMonitorQuotaFetcher 创建 OAuth 平台配额数据源。
func NewOAuthMonitorQuotaFetcher(accounts AccountRepository) *OAuthMonitorQuotaFetcher {
	return &OAuthMonitorQuotaFetcher{
		accounts: accounts,
		cache:    make(map[int64]oauthMonitorQuotaCacheEntry),
		now:      time.Now,
	}
}

// ValidateQuotaAccount 校验账号存在、平台与监控 provider 一致、且能读额度。
func (f *OAuthMonitorQuotaFetcher) ValidateQuotaAccount(ctx context.Context, accountID int64, provider string) error {
	account, err := f.loadAccount(ctx, accountID)
	if err != nil {
		return err
	}
	if provider != "" && account.Platform != provider {
		return ErrChannelMonitorProviderIncompatible
	}
	if !monitorOAuthQuotaPlatform(account.Platform) {
		return ErrChannelMonitorAccountNotSupportable
	}
	if account.Type != AccountTypeOAuth {
		return ErrChannelMonitorAccountNotSupportable
	}
	return nil
}

// FetchMonitorQuota 抓取额度快照。成功结果缓存 5 分钟、失败缓存 1 分钟，
// 避免同账号被多个监控条目重复打上游。
func (f *OAuthMonitorQuotaFetcher) FetchMonitorQuota(ctx context.Context, accountID int64, provider string) *domain.MonitorQuotaSnapshot {
	now := f.now()
	if cached, ok := f.loadCache(accountID, now); ok {
		return cached
	}
	account, err := f.loadAccount(ctx, accountID)
	if err != nil {
		return f.storeCache(accountID, quotaErrorSnapshot("oauth", err.Error(), now), now)
	}
	platform := account.Platform
	if provider != "" {
		platform = provider
	}
	var snapshot *domain.MonitorQuotaSnapshot
	switch platform {
	case PlatformWorkBuddyCN, PlatformWorkBuddyIntl:
		snapshot = workBuddyMonitorQuotaSnapshot(ctx, account, now)
	case PlatformTraeCN, PlatformTraeIntl:
		snapshot = traeMonitorQuotaSnapshot(ctx, account, now)
	default:
		snapshot = quotaErrorSnapshot("oauth", "platform does not support quota monitor", now)
	}
	return f.storeCache(accountID, snapshot, now)
}

func (f *OAuthMonitorQuotaFetcher) loadAccount(ctx context.Context, accountID int64) (*Account, error) {
	if f == nil || f.accounts == nil {
		return nil, ErrChannelMonitorAccountNotSupportable
	}
	if accountID <= 0 {
		return nil, ErrChannelMonitorAccountRequired
	}
	account, err := f.accounts.GetByID(ctx, accountID)
	if err != nil || account == nil {
		return nil, ErrChannelMonitorAccountRequired
	}
	return account, nil
}

func (f *OAuthMonitorQuotaFetcher) loadCache(accountID int64, now time.Time) (*domain.MonitorQuotaSnapshot, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	entry, ok := f.cache[accountID]
	if !ok || now.After(entry.expireAt) {
		return nil, false
	}
	return entry.snapshot, true
}

func (f *OAuthMonitorQuotaFetcher) storeCache(accountID int64, snapshot *domain.MonitorQuotaSnapshot, now time.Time) *domain.MonitorQuotaSnapshot {
	if snapshot == nil {
		return nil
	}
	ttl := monitorQuotaFetchCacheTTL
	if !snapshot.Success {
		ttl = monitorQuotaErrorCacheTTL
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cache == nil {
		f.cache = make(map[int64]oauthMonitorQuotaCacheEntry)
	}
	f.cache[accountID] = oauthMonitorQuotaCacheEntry{snapshot: snapshot, expireAt: now.Add(ttl)}
	return snapshot
}

// monitorOAuthQuotaPlatform 该平台是否走 OAuth 额度读取。
func monitorOAuthQuotaPlatform(platform string) bool {
	switch platform {
	case PlatformWorkBuddyCN, PlatformWorkBuddyIntl, PlatformTraeCN, PlatformTraeIntl:
		return true
	default:
		return false
	}
}

// workBuddyMonitorQuotaSnapshot 把 WorkBuddy 积分包归一成配额快照。
//
// 口径与账号页一致：总量 = 各积分包 Total 之和，剩余 = 各包 Remain 之和。
func workBuddyMonitorQuotaSnapshot(ctx context.Context, account *Account, now time.Time) *domain.MonitorQuotaSnapshot {
	credits, err := WorkBuddyCreditsOf(ctx, account)
	if err != nil {
		return quotaErrorSnapshot("workbuddy", err.Error(), now)
	}
	if credits == nil {
		return quotaErrorSnapshot("workbuddy", "empty credits response", now)
	}
	var total, remain float64
	for _, group := range credits.Groups {
		total += group.Total
		remain += group.Remain
	}
	if total <= 0 {
		return quotaErrorSnapshot("workbuddy", "credits unavailable", now)
	}
	used := total - remain
	if used < 0 {
		used = 0
	}
	label := strings.TrimSpace(credits.PackageName)
	if label == "" {
		label = "积分"
	}
	balance := remain
	return &domain.MonitorQuotaSnapshot{
		Source:    "workbuddy",
		Success:   true,
		Balance:   &balance,
		PlanLevel: credits.PackageName,
		Tiers: []domain.MonitorQuotaTier{{
			Window:      "total",
			Label:       label,
			Used:        used,
			Limit:       total,
			UsedPercent: percentOf(used, total),
		}},
		FetchedAt: now,
	}
}

// traeMonitorQuotaSnapshot 把 Trae 额度归一成配额快照。
//
// 直接复用 fetchTraeCredits（已按上游 usage_summary 的 total/used 取数），
// 国际站按展示折算率转积分，保证监控页与账号页展示一致。
func traeMonitorQuotaSnapshot(ctx context.Context, account *Account, now time.Time) *domain.MonitorQuotaSnapshot {
	site, token, err := traeAccountContext(account)
	if err != nil {
		return quotaErrorSnapshot("trae", err.Error(), now)
	}
	credits, err := fetchTraeCredits(ctx, site, token)
	if err != nil {
		return quotaErrorSnapshot("trae", err.Error(), now)
	}
	if credits == nil {
		return quotaErrorSnapshot("trae", "empty credits response", now)
	}
	limit, used := TraeCreditsAsPoints(credits)
	if credits.Unlimited {
		return &domain.MonitorQuotaSnapshot{
			Source:    "trae",
			Success:   true,
			PlanLevel: credits.Plan,
			Tiers: []domain.MonitorQuotaTier{{
				Window: "total",
				Label:  "不限量",
			}},
			FetchedAt: now,
		}
	}
	if limit <= 0 {
		return quotaErrorSnapshot("trae", "credits unavailable", now)
	}
	remaining := limit - used
	if remaining < 0 {
		remaining = 0
	}
	return &domain.MonitorQuotaSnapshot{
		Source:    "trae",
		Success:   true,
		Balance:   &remaining,
		PlanLevel: credits.Plan,
		Tiers: []domain.MonitorQuotaTier{{
			Window:      "total",
			Label:       "积分",
			Used:        used,
			Limit:       limit,
			UsedPercent: percentOf(used, limit),
		}},
		FetchedAt: now,
	}
}

// percentOf 计算已用百分比，limit<=0 时返回 0。
func percentOf(used, limit float64) float64 {
	if limit <= 0 {
		return 0
	}
	return used / limit * 100
}

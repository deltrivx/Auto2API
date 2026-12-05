package service

import (
	"context"
	"errors"
	"strings"
	"time"
)

// WorkBuddyTokenRefresher 处理 WorkBuddy OAuth token 刷新。
//
// WorkBuddy 的 access_token 短期有效，到期必须用 refresh_token 换新；
// 一次刷新会同时轮换 access 与 refresh，旧 refresh 立即作废，
// 因此后台刷新必须走 TokenRefreshService 的分布式锁串行化。
type WorkBuddyTokenRefresher struct {
	oauthService *WorkBuddyOAuthService
}

// NewWorkBuddyTokenRefresher 创建 WorkBuddy token 刷新器
func NewWorkBuddyTokenRefresher(oauthService *WorkBuddyOAuthService) *WorkBuddyTokenRefresher {
	return &WorkBuddyTokenRefresher{oauthService: oauthService}
}

// CacheKey 返回用于分布式锁的缓存键
func (r *WorkBuddyTokenRefresher) CacheKey(account *Account) string {
	return WorkBuddyTokenCacheKey(account)
}

// CanRefresh 检查是否能处理此账号
func (r *WorkBuddyTokenRefresher) CanRefresh(account *Account) bool {
	if account == nil || r.oauthService == nil {
		return false
	}
	if account.Platform != PlatformWorkBuddyCN && account.Platform != PlatformWorkBuddyIntl {
		return false
	}
	if account.Type != AccountTypeOAuth {
		return false
	}
	// 没有 refresh_token 的账号（例如只拿到 access 的企业账号）无法续期。
	return strings.TrimSpace(workBuddyStringField(account.Credentials, workBuddyFieldRefresh)) != ""
}

// NeedsRefresh 基于 expires_at 判断是否进入刷新窗口。
//
// 凭据里的 expires_at 是 epoch 秒字符串（见 workBuddyCredentials）；
// 缺失时无法判断过期，不做后台刷新，避免每次轮询都打上游。
func (r *WorkBuddyTokenRefresher) NeedsRefresh(account *Account, refreshWindow time.Duration) bool {
	expires := workBuddyIntField(account.Credentials, workBuddyFieldExpires)
	if expires <= 0 {
		return false
	}
	return time.Until(time.Unix(expires, 0)) < refreshWindow
}

// Refresh 执行 token 刷新，保留原有凭据中的其它字段。
func (r *WorkBuddyTokenRefresher) Refresh(ctx context.Context, account *Account) (map[string]any, error) {
	refreshToken := strings.TrimSpace(workBuddyStringField(account.Credentials, workBuddyFieldRefresh))
	if refreshToken == "" {
		return nil, errors.New("workbuddy: 账号缺少 refresh_token，无法续期")
	}

	result, err := r.oauthService.Refresh(ctx, account.Platform, refreshToken)
	if err != nil {
		return nil, err
	}

	current := workBuddyTokenFromCredentials(account.Credentials)
	next := workBuddyToken{
		Access:         result.AccessToken,
		Refresh:        result.RefreshToken,
		Expires:        result.ExpiresAt,
		RefreshExpires: result.RefreshExpires,
		Domain:         result.Domain,
		TokenType:      result.TokenType,
	}
	// 上游可能只轮换 access（refresh 留空），此时保留原 refresh，避免把凭据清空。
	if next.Refresh == "" {
		next.Refresh = current.Refresh
	}
	if next.Domain == "" {
		next.Domain = current.Domain
	}
	if next.TokenType == "" {
		next.TokenType = current.TokenType
	}

	return next.workBuddyCredentials(account.Credentials), nil
}

// TraeTokenRefresher 处理 Trae OAuth token 刷新。
//
// Trae 的 access_token 短期有效（Cloud-IDE-JWT），到期后上游直接返回
// 「登录态已失效，请重新授权」；此前没有后台刷新，账号会在过期后静默失效。
type TraeTokenRefresher struct {
	oauthService *TraeOAuthService
}

// NewTraeTokenRefresher 创建 Trae token 刷新器
func NewTraeTokenRefresher(oauthService *TraeOAuthService) *TraeTokenRefresher {
	return &TraeTokenRefresher{oauthService: oauthService}
}

// CacheKey 返回用于分布式锁的缓存键
func (r *TraeTokenRefresher) CacheKey(account *Account) string {
	return TraeTokenCacheKey(account)
}

// CanRefresh 检查是否能处理此账号
func (r *TraeTokenRefresher) CanRefresh(account *Account) bool {
	if account == nil || r.oauthService == nil {
		return false
	}
	if account.Platform != PlatformTraeCN && account.Platform != PlatformTraeIntl {
		return false
	}
	if account.Type != AccountTypeOAuth {
		return false
	}
	return strings.TrimSpace(traeTokenOf(account.Credentials).Refresh) != ""
}

// NeedsRefresh 基于 expires_at 判断是否进入刷新窗口。
//
// traeTokenOf 解析的是 expires_at / expiresAt（ISO 字符串）；
// 两者都缺失时不做后台刷新。
func (r *TraeTokenRefresher) NeedsRefresh(account *Account, refreshWindow time.Duration) bool {
	expiresAt := account.GetCredentialAsTime("expires_at")
	if expiresAt == nil {
		expiresAt = account.GetCredentialAsTime("expiresAt")
	}
	if expiresAt == nil {
		return false
	}
	return time.Until(*expiresAt) < refreshWindow
}

// Refresh 执行 token 刷新，保留原有凭据中的其它字段。
func (r *TraeTokenRefresher) Refresh(ctx context.Context, account *Account) (map[string]any, error) {
	return r.oauthService.Refresh(ctx, account)
}

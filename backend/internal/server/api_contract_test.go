//go:build unit

package server_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"
	"time"

	"github.com/DeltrivX/Auto2API/internal/config"
	"github.com/DeltrivX/Auto2API/internal/handler"
	adminhandler "github.com/DeltrivX/Auto2API/internal/handler/admin"
	"github.com/DeltrivX/Auto2API/internal/pkg/pagination"
	"github.com/DeltrivX/Auto2API/internal/pkg/usagestats"
	"github.com/DeltrivX/Auto2API/internal/server/middleware"
	"github.com/DeltrivX/Auto2API/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAPIContracts(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tests := []struct {
		name       string
		setup      func(t *testing.T, deps *contractDeps)
		method     string
		path       string
		body       string
		headers    map[string]string
		wantStatus int
		wantJSON   string
	}{
		{
			name:       "GET /api/v1/auth/me",
			method:     http.MethodGet,
			path:       "/api/v1/auth/me",
			wantStatus: http.StatusOK,
			wantJSON: `{
				"code": 0,
				"message": "success",
				"data": {
					"id": 1,
					"email": "alice@example.com",
					"email_bound": true,
					"username": "alice",
						"role": "user",
						"balance": 12.5,
						"frozen_balance": 0,
						"concurrency": 5,
					"rpm_limit": 0,
					"status": "active",
					"allowed_groups": null,
					"created_at": "2025-01-02T03:04:05Z",
					"updated_at": "2025-01-02T03:04:05Z",
					"balance_notify_enabled": false,
					"balance_notify_threshold_type": "",
					"balance_notify_threshold": null,
					"balance_notify_extra_emails": null,
					"total_recharged": 0,
					"linuxdo_bound": false,
					"oidc_bound": false,
					"wechat_bound": false,
					"dingtalk_bound": false,
					"identities": {
						"email": {
							"provider": "email",
							"provider_key": "email",
							"bound": true,
							"bound_count": 1,
							"can_bind": false,
							"can_unbind": false,
							"display_name": "alice@example.com",
							"subject_hint": "a***e@example.com",
							"note_key": "profile.authBindings.notes.emailManagedFromProfile",
							"note": "Primary account email is managed from the profile form."
						},
						"linuxdo": {
							"provider": "linuxdo",
							"bound": false,
							"bound_count": 0,
							"can_bind": true,
							"can_unbind": false,
							"bind_start_path": "/api/v1/auth/oauth/linuxdo/bind/start?intent=bind_current_user&redirect=%2Fsettings%2Fprofile"
						},
						"oidc": {
							"provider": "oidc",
							"bound": false,
							"bound_count": 0,
							"can_bind": true,
							"can_unbind": false,
							"bind_start_path": "/api/v1/auth/oauth/oidc/bind/start?intent=bind_current_user&redirect=%2Fsettings%2Fprofile"
						},
						"wechat": {
							"provider": "wechat",
							"bound": false,
							"bound_count": 0,
							"can_bind": true,
							"can_unbind": false,
							"bind_start_path": "/api/v1/auth/oauth/wechat/bind/start?intent=bind_current_user&redirect=%2Fsettings%2Fprofile"
						},
						"dingtalk": {
							"provider": "dingtalk",
							"bound": false,
							"bound_count": 0,
							"can_bind": true,
							"can_unbind": false,
							"bind_start_path": "/api/v1/auth/oauth/dingtalk/bind/start?intent=bind_current_user&redirect=%2Fsettings%2Fprofile"
						}
					},
					"identity_bindings": {
						"email": {
							"provider": "email",
							"provider_key": "email",
							"bound": true,
							"bound_count": 1,
							"can_bind": false,
							"can_unbind": false,
							"display_name": "alice@example.com",
							"subject_hint": "a***e@example.com",
							"note_key": "profile.authBindings.notes.emailManagedFromProfile",
							"note": "Primary account email is managed from the profile form."
						},
						"linuxdo": {
							"provider": "linuxdo",
							"bound": false,
							"bound_count": 0,
							"can_bind": true,
							"can_unbind": false,
							"bind_start_path": "/api/v1/auth/oauth/linuxdo/bind/start?intent=bind_current_user&redirect=%2Fsettings%2Fprofile"
						},
						"oidc": {
							"provider": "oidc",
							"bound": false,
							"bound_count": 0,
							"can_bind": true,
							"can_unbind": false,
							"bind_start_path": "/api/v1/auth/oauth/oidc/bind/start?intent=bind_current_user&redirect=%2Fsettings%2Fprofile"
						},
						"wechat": {
							"provider": "wechat",
							"bound": false,
							"bound_count": 0,
							"can_bind": true,
							"can_unbind": false,
							"bind_start_path": "/api/v1/auth/oauth/wechat/bind/start?intent=bind_current_user&redirect=%2Fsettings%2Fprofile"
						},
						"dingtalk": {
							"provider": "dingtalk",
							"bound": false,
							"bound_count": 0,
							"can_bind": true,
							"can_unbind": false,
							"bind_start_path": "/api/v1/auth/oauth/dingtalk/bind/start?intent=bind_current_user&redirect=%2Fsettings%2Fprofile"
						}
					},
					"auth_bindings": {
						"email": {
							"provider": "email",
							"provider_key": "email",
							"bound": true,
							"bound_count": 1,
							"can_bind": false,
							"can_unbind": false,
							"display_name": "alice@example.com",
							"subject_hint": "a***e@example.com",
							"note_key": "profile.authBindings.notes.emailManagedFromProfile",
							"note": "Primary account email is managed from the profile form."
						},
						"linuxdo": {
							"provider": "linuxdo",
							"bound": false,
							"bound_count": 0,
							"can_bind": true,
							"can_unbind": false,
							"bind_start_path": "/api/v1/auth/oauth/linuxdo/bind/start?intent=bind_current_user&redirect=%2Fsettings%2Fprofile"
						},
						"oidc": {
							"provider": "oidc",
							"bound": false,
							"bound_count": 0,
							"can_bind": true,
							"can_unbind": false,
							"bind_start_path": "/api/v1/auth/oauth/oidc/bind/start?intent=bind_current_user&redirect=%2Fsettings%2Fprofile"
						},
						"wechat": {
							"provider": "wechat",
							"bound": false,
							"bound_count": 0,
							"can_bind": true,
							"can_unbind": false,
							"bind_start_path": "/api/v1/auth/oauth/wechat/bind/start?intent=bind_current_user&redirect=%2Fsettings%2Fprofile"
						},
						"dingtalk": {
							"provider": "dingtalk",
							"bound": false,
							"bound_count": 0,
							"can_bind": true,
							"can_unbind": false,
							"bind_start_path": "/api/v1/auth/oauth/dingtalk/bind/start?intent=bind_current_user&redirect=%2Fsettings%2Fprofile"
						}
					},
					"run_mode": "standard"
				}
			}`,
		},
		{
			name:   "POST /api/v1/keys",
			method: http.MethodPost,
			path:   "/api/v1/keys",
			body:   `{"name":"Key One","custom_key":"sk_custom_1234567890"}`,
			headers: map[string]string{
				"Content-Type": "application/json",
			},
			wantStatus: http.StatusOK,
			wantJSON: `{
				"code": 0,
				"message": "success",
				"data": {
					"id": 100,
					"user_id": 1,
					"key": "sk_custom_1234567890",
					"name": "Key One",
					"group_id": null,
					"status": "active",
					"ip_whitelist": null,
					"ip_blacklist": null,
					"last_used_at": null,
					"last_used_ip": null,
					"current_concurrency": 0,
					"quota": 0,
					"quota_used": 0,
					"rate_limit_5h": 0,
					"rate_limit_1d": 0,
					"rate_limit_7d": 0,
					"usage_5h": 0,
					"usage_1d": 0,
					"usage_7d": 0,
					"window_5h_start": null,
					"window_1d_start": null,
					"window_7d_start": null,
					"expires_at": null,
					"created_at": "2025-01-02T03:04:05Z",
					"updated_at": "2025-01-02T03:04:05Z"
				}
			}`,
		},
		{
			name: "GET /api/v1/keys (paginated)",
			setup: func(t *testing.T, deps *contractDeps) {
				t.Helper()
				deps.apiKeyRepo.MustSeed(&service.APIKey{
					ID:        100,
					UserID:    1,
					Key:       "sk_custom_1234567890",
					Name:      "Key One",
					Status:    service.StatusActive,
					CreatedAt: deps.now,
					UpdatedAt: deps.now,
				})
			},
			method:     http.MethodGet,
			path:       "/api/v1/keys?page=1&page_size=10",
			wantStatus: http.StatusOK,
			wantJSON: `{
				"code": 0,
				"message": "success",
				"data": {
					"items": [
						{
							"id": 100,
							"user_id": 1,
							"key": "sk_custom_1234567890",
							"name": "Key One",
							"group_id": null,
							"status": "active",
							"ip_whitelist": null,
							"ip_blacklist": null,
							"last_used_at": null,
							"last_used_ip": null,
							"current_concurrency": 0,
							"quota": 0,
							"quota_used": 0,
							"rate_limit_5h": 0,
							"rate_limit_1d": 0,
							"rate_limit_7d": 0,
							"usage_5h": 0,
							"usage_1d": 0,
							"usage_7d": 0,
							"window_5h_start": null,
							"window_1d_start": null,
							"window_7d_start": null,
							"expires_at": null,
							"created_at": "2025-01-02T03:04:05Z",
							"updated_at": "2025-01-02T03:04:05Z"
						}
					],
					"total": 1,
					"page": 1,
					"page_size": 10,
					"pages": 1
				}
			}`,
		},
		{
			name: "GET /api/v1/groups/available",
			setup: func(t *testing.T, deps *contractDeps) {
				t.Helper()
				// 普通用户可见的分组列表不应包含内部字段（如 model_routing/account_count），
				// 也不得包含利润控制配置——它与同响应的 rate_multiplier 相乘即可反推上游成本上限。
				deps.groupRepo.SetActive([]service.Group{
					{
						ID:                   10,
						Name:                 "Group One",
						Description:          "desc",
						Platform:             service.PlatformAnthropic,
						RateMultiplier:       1.5,
						PeakRateMultiplier:   1.0,
						IsExclusive:          false,
						Status:               service.StatusActive,
						SubscriptionType:     service.SubscriptionTypeStandard,
						ProfitControlEnabled: true,
						ProfitMinMargin:      0.3,
						ProfitSafetyBuffer:   0.05,
						ModelRoutingEnabled:  true,
						ModelRouting: map[string][]int64{
							"claude-3-*": []int64{101, 102},
						},
						AccountCount: 2,
						CreatedAt:    deps.now,
						UpdatedAt:    deps.now,
					},
				})
				deps.userSubRepo.SetActiveByUserID(1, nil)
			},
			method:     http.MethodGet,
			path:       "/api/v1/groups/available",
			wantStatus: http.StatusOK,
			wantJSON: `{
				"code": 0,
				"message": "success",
				"data": [
					{
						"id": 10,
						"name": "Group One",
						"description": "desc",
						"platform": "anthropic",
						"rate_multiplier": 1.5,
						"peak_rate_enabled": false,
						"peak_start": "",
						"peak_end": "",
						"peak_rate_multiplier": 1,
						"is_exclusive": false,
						"status": "active",
						"subscription_type": "standard",
						"daily_limit_credits": null,
						"weekly_limit_credits": null,
						"monthly_limit_credits": null,
						"long_context_pricing_enabled": false,
						"image_price_1k": null,
						"image_price_2k": null,
						"image_price_4k": null,
						"video_price_480p": null,
						"video_price_720p": null,
						"video_price_1080p": null,
						"web_search_price_per_call": null,
						"search_price_per_1k": null,
						"audio_tts_price_per_million_chars": null,
						"audio_stt_price_per_hour": null,
						"audio_realtime_price_per_min": null,
						"allow_image_generation": false,
						"allow_batch_image_generation": false,
						"image_count_billing": false,
						"batch_image_discount_multiplier": 0,
						"batch_image_hold_multiplier": 0,
						"image_rate_independent": false,
						"image_rate_multiplier": 0,
						"video_rate_independent": false,
						"video_rate_multiplier": 0,
						"claude_code_only": false,
						"allow_messages_dispatch": false,
						"allow_live": false,
						"fallback_group_id": null,
						"fallback_group_id_on_invalid_request": null,
						"require_oauth_only": false,
						"require_privacy_set": false,
						"max_reasoning_effort": "",
						"max_reasoning_effort_over_limit": "",
						"reasoning_effort_mappings": null,
						"rpm_limit": 0,
						"created_at": "2025-01-02T03:04:05Z",
						"updated_at": "2025-01-02T03:04:05Z"
					}
				]
			}`,
		},
		{
			name: "GET /api/v1/usage/stats",
			setup: func(t *testing.T, deps *contractDeps) {
				t.Helper()
				deps.usageRepo.SetUserLogs(1, []service.UsageLog{
					{
						ID:                  1,
						UserID:              1,
						APIKeyID:            100,
						AccountID:           200,
						Model:               "claude-3",
						InputTokens:         10,
						OutputTokens:        20,
						CacheCreationTokens: 1,
						CacheReadTokens:     2,
						TotalCost:           0.5,
						ActualCost:          0.5,
						DurationMs:          ptr(100),
						CreatedAt:           deps.now,
					},
					{
						ID:           2,
						UserID:       1,
						APIKeyID:     100,
						AccountID:    200,
						Model:        "claude-3",
						InputTokens:  5,
						OutputTokens: 15,
						TotalCost:    0.25,
						ActualCost:   0.25,
						DurationMs:   ptr(300),
						CreatedAt:    deps.now,
					},
				})
			},
			method:     http.MethodGet,
			path:       "/api/v1/usage/stats?start_date=2025-01-01&end_date=2025-01-02",
			wantStatus: http.StatusOK,
			wantJSON: `{
				"code": 0,
				"message": "success",
				"data": {
					"total_requests": 2,
					"total_input_tokens": 15,
					"total_output_tokens": 35,
					"total_cache_tokens": 3,
					"total_cache_creation_tokens": 1,
					"total_cache_read_tokens": 2,
					"total_tokens": 53,
					"total_cost": 0.75,
					"total_actual_cost": 0.75,
					"average_duration_ms": 200
				}
			}`,
		},
		{
			name: "GET /api/v1/usage (paginated)",
			setup: func(t *testing.T, deps *contractDeps) {
				t.Helper()
				deps.usageRepo.SetUserLogs(1, []service.UsageLog{
					{
						ID:                    1,
						UserID:                1,
						APIKeyID:              100,
						AccountID:             200,
						AccountRateMultiplier: ptr(0.5),
						RequestID:             "req_123",
						Model:                 "claude-3",
						InputTokens:           10,
						OutputTokens:          20,
						CacheCreationTokens:   1,
						CacheReadTokens:       2,
						TotalCost:             0.5,
						ActualCost:            0.5,
						RateMultiplier:        1,
						BillingType:           service.BillingTypeBalance,
						Stream:                true,
						DurationMs:            ptr(100),
						FirstTokenMs:          ptr(50),
						CreatedAt:             deps.now,
					},
				})
			},
			method:     http.MethodGet,
			path:       "/api/v1/usage?page=1&page_size=10",
			wantStatus: http.StatusOK,
			wantJSON: `{
				"code": 0,
				"message": "success",
				"data": {
					"items": [
						{
							"id": 1,
							"user_id": 1,
							"api_key_id": 100,
							"account_id": 200,
								"request_id": "req_123",
								"model": "claude-3",
								"request_type": "stream",
								"native_compaction_v2": false,
								"openai_ws_mode": false,
								"group_id": null,
								"subscription_id": null,
							"input_tokens": 10,
							"output_tokens": 20,
							"cache_creation_tokens": 1,
							"cache_read_tokens": 2,
							"cache_creation_5m_tokens": 0,
							"cache_creation_1h_tokens": 0,
							"cache_creation_30m_tokens": 0,
							"cache_creation_12h_tokens": 0,
							"input_cost": 0,
							"output_cost": 0,
							"cache_creation_cost": 0,
							"cache_read_cost": 0,
						"total_cost": 0.5,
						"actual_cost": 0.5,
						"rate_multiplier": 1,
						"long_context_billing_applied": false,
						"billing_type": 0,
							"stream": true,
							"duration_ms": 100,
							"first_token_ms": 50,
							"image_count": 0,
							"image_size": null,
							"image_input_size": null,
							"image_output_size": null,
							"image_input_tokens": 0,
							"image_input_cost": 0,
							"image_output_tokens": 0,
							"image_output_cost": 0,
							"image_size_source": null,
							"image_size_breakdown": null,
							"media_type": null,
							"cache_ttl_overridden": false,
							"created_at": "2025-01-02T03:04:05Z",
							"user_agent": null
						}
					],
					"total": 1,
					"page": 1,
					"page_size": 10,
					"pages": 1
				}
			}`,
		},
		{
			name: "GET /api/v1/admin/settings",
			setup: func(t *testing.T, deps *contractDeps) {
				t.Helper()
				deps.settingRepo.SetAll(map[string]string{
					service.SettingKeyRegistrationEnabled:              "true",
					service.SettingKeyEmailVerifyEnabled:               "false",
					service.SettingKeyRegistrationEmailSuffixWhitelist: "[]",
					service.SettingKeyPromoCodeEnabled:                 "true",

					service.SettingKeySMTPHost:     "smtp.example.com",
					service.SettingKeySMTPPort:     "587",
					service.SettingKeySMTPUsername: "user",
					service.SettingKeySMTPPassword: "secret",
					service.SettingKeySMTPFrom:     "no-reply@example.com",
					service.SettingKeySMTPFromName: "Auto2API",
					service.SettingKeySMTPUseTLS:   "true",

					service.SettingKeyTurnstileEnabled:   "true",
					service.SettingKeyTurnstileSiteKey:   "site-key",
					service.SettingKeyTurnstileSecretKey: "secret-key",

					service.SettingKeyOIDCConnectEnabled:              "false",
					service.SettingKeyOIDCConnectProviderName:         "OIDC",
					service.SettingKeyOIDCConnectClientID:             "",
					service.SettingKeyOIDCConnectIssuerURL:            "",
					service.SettingKeyOIDCConnectDiscoveryURL:         "",
					service.SettingKeyOIDCConnectAuthorizeURL:         "",
					service.SettingKeyOIDCConnectTokenURL:             "",
					service.SettingKeyOIDCConnectUserInfoURL:          "",
					service.SettingKeyOIDCConnectJWKSURL:              "",
					service.SettingKeyOIDCConnectScopes:               "openid email profile",
					service.SettingKeyOIDCConnectRedirectURL:          "",
					service.SettingKeyOIDCConnectFrontendRedirectURL:  "/auth/oidc/callback",
					service.SettingKeyOIDCConnectTokenAuthMethod:      "client_secret_post",
					service.SettingKeyOIDCConnectUsePKCE:              "true",
					service.SettingKeyOIDCConnectValidateIDToken:      "true",
					service.SettingKeyOIDCConnectAllowedSigningAlgs:   "RS256,ES256,PS256",
					service.SettingKeyOIDCConnectClockSkewSeconds:     "120",
					service.SettingKeyOIDCConnectRequireEmailVerified: "false",
					service.SettingKeyOIDCConnectUserInfoEmailPath:    "",
					service.SettingKeyOIDCConnectUserInfoIDPath:       "",
					service.SettingKeyOIDCConnectUserInfoUsernamePath: "",

					service.SettingKeySiteName:     "Auto2API",
					service.SettingKeySiteLogo:     "",
					service.SettingKeySiteSubtitle: "Subtitle",
					service.SettingKeyAPIBaseURL:   "https://api.example.com",
					service.SettingKeyContactInfo:  "support",
					service.SettingKeyDocURL:       "https://docs.example.com",

					service.SettingKeyDefaultConcurrency:   "5",
					service.SettingKeyDefaultBalance:       "1.25",
					service.SettingKeyTableDefaultPageSize: "20",
					service.SettingKeyTablePageSizeOptions: "[10,20,50,100]",

					service.SettingKeyOpsMonitoringEnabled:                               "false",
					service.SettingKeyOpsRealtimeMonitoringEnabled:                       "true",
					service.SettingKeyOpsQueryModeDefault:                                "auto",
					service.SettingKeyOpsMetricsIntervalSeconds:                          "60",
					service.SettingPaymentVisibleMethodAlipaySource:                      service.VisibleMethodSourceEasyPayAlipay,
					service.SettingPaymentVisibleMethodWxpaySource:                       service.VisibleMethodSourceOfficialWechat,
					service.SettingPaymentVisibleMethodAlipayEnabled:                     "true",
					service.SettingPaymentVisibleMethodWxpayEnabled:                      "false",
					service.SettingKeyOpenAILowUpstreamRatePriorityEnabled:               "true",
					service.SettingKeyOpenAIOAuthSchedulingRateMultiplier:                "0.05",
					"openai_advanced_scheduler_enabled":                                  "true",
					service.SettingKeyOpenAIAdvancedSchedulerStickyWeightedEnabled:       "false",
					service.SettingKeyOpenAIAdvancedSchedulerSubscriptionPriorityEnabled: "false",
				})
			},
			method:     http.MethodGet,
			path:       "/api/v1/admin/settings",
			wantStatus: http.StatusOK,
			wantJSON: `{
				"code": 0,
				"message": "success",
				"data": {
					"registration_enabled": true,
					"email_verify_enabled": false,
					"registration_email_suffix_whitelist": [],
					"registration_email_domain_quota_enabled": false,
					"promo_code_enabled": true,
					"password_reset_enabled": false,
						"frontend_url": "",
						"totp_enabled": false,
						"totp_encryption_key_configured": false,
						"passkey_enabled": false,
						"passkey_configured": false,
						"passkey_rp_id": "",
						"passkey_rp_origins": [],
						"session_binding_enabled": false,
						"step_up_enabled": false,
						"audit_log_retention_days": 180,
						"login_agreement_enabled": false,
						"login_agreement_mode": "modal",
						"login_agreement_updated_at": "2026-03-31",
						"login_agreement_documents": [
							{"id": "terms", "title": "服务条款", "content_md": ""},
							{"id": "usage-policy", "title": "使用政策", "content_md": ""},
							{"id": "supported-regions", "title": "支持的国家和地区", "content_md": ""},
							{"id": "service-specific-terms", "title": "服务特定条款", "content_md": ""}
						],
						"smtp_host": "smtp.example.com",
						"smtp_port": 587,
						"smtp_username": "user",
					"smtp_password_configured": true,
					"smtp_from_email": "no-reply@example.com",
					"smtp_from_name": "Auto2API",
					"smtp_use_tls": true,
					"turnstile_enabled": true,
					"turnstile_site_key": "site-key",
					"turnstile_secret_key_configured": true,
					"tencent_captcha_enabled": false,
					"tencent_captcha_app_id": "",
					"tencent_captcha_app_secret_key_configured": false,
					"tencent_captcha_cloud_secret_id_configured": false,
					"tencent_captcha_cloud_secret_key_configured": false,
					"tencent_captcha_region": "cn",
					"aliyun_captcha_enabled": false,
					"aliyun_captcha_access_key_id": "",
					"aliyun_captcha_access_key_secret_configured": false,
					"aliyun_captcha_scene_id": "",
					"aliyun_captcha_prefix": "",
					"aliyun_captcha_region": "cn",
						"linuxdo_connect_enabled": false,
						"linuxdo_connect_client_id": "",
						"linuxdo_connect_client_secret_configured": false,
						"linuxdo_connect_redirect_url": "",
						"dingtalk_connect_enabled": false,
						"dingtalk_connect_bypass_registration": false,
						"dingtalk_connect_client_id": "",
						"dingtalk_connect_client_secret_configured": false,
						"dingtalk_connect_redirect_url": "",
						"dingtalk_connect_internal_corp_id": "",
						"dingtalk_connect_corp_restriction_policy": "",
						"dingtalk_connect_sync_corp_email": false,
						"dingtalk_connect_sync_corp_email_attr_key": "dingtalk_email",
						"dingtalk_connect_sync_corp_email_attr_name": "钉钉企业邮箱",
						"dingtalk_connect_sync_dept": false,
						"dingtalk_connect_sync_dept_attr_key": "dingtalk_department",
						"dingtalk_connect_sync_dept_attr_name": "钉钉部门",
						"dingtalk_connect_sync_display_name": false,
						"dingtalk_connect_sync_display_name_attr_key": "dingtalk_name",
						"dingtalk_connect_sync_display_name_attr_name": "钉钉姓名",
						"oidc_connect_enabled": false,
						"oidc_connect_provider_name": "OIDC",
						"oidc_connect_client_id": "",
						"oidc_connect_client_secret_configured": false,
						"oidc_connect_issuer_url": "",
						"oidc_connect_discovery_url": "",
						"oidc_connect_authorize_url": "",
						"oidc_connect_token_url": "",
						"oidc_connect_userinfo_url": "",
						"oidc_connect_jwks_url": "",
						"oidc_connect_scopes": "openid email profile",
						"oidc_connect_redirect_url": "",
						"oidc_connect_frontend_redirect_url": "/auth/oidc/callback",
						"oidc_connect_token_auth_method": "client_secret_post",
						"oidc_connect_use_pkce": true,
						"oidc_connect_validate_id_token": true,
						"oidc_connect_allowed_signing_algs": "RS256,ES256,PS256",
						"oidc_connect_clock_skew_seconds": 120,
						"oidc_connect_require_email_verified": false,
						"oidc_connect_userinfo_email_path": "",
						"oidc_connect_userinfo_id_path": "",
						"oidc_connect_userinfo_username_path": "",
						"github_oauth_enabled": false,
						"github_oauth_client_id": "",
						"github_oauth_client_secret_configured": false,
						"github_oauth_redirect_url": "",
						"github_oauth_frontend_redirect_url": "/auth/oauth/callback",
						"google_oauth_enabled": false,
						"google_oauth_client_id": "",
						"google_oauth_client_secret_configured": false,
						"google_oauth_redirect_url": "",
						"google_oauth_frontend_redirect_url": "/auth/oauth/callback",
						"ops_monitoring_enabled": false,
						"ops_realtime_monitoring_enabled": true,
						"ops_query_mode_default": "auto",
						"ops_metrics_interval_seconds": 60,
						"site_name": "Auto2API",
						"site_logo": "",
						"site_subtitle": "Subtitle",
						"api_base_url": "https://api.example.com",
						"api_key_acl_trust_forwarded_ip": false,
					"forwarded_client_ip_headers": [],
					"contact_info": "support",
					"doc_url": "https://docs.example.com",
					"auth_source_default_email_balance": 0,
					"auth_source_default_email_concurrency": 5,
					"auth_source_default_email_subscriptions": [],
					"auth_source_default_email_grant_on_signup": false,
					"auth_source_default_email_grant_on_first_bind": false,
					"auth_source_default_github_balance": 0,
					"auth_source_default_github_concurrency": 5,
					"auth_source_default_github_subscriptions": [],
					"auth_source_default_github_grant_on_signup": false,
					"auth_source_default_github_grant_on_first_bind": false,
					"auth_source_default_google_balance": 0,
					"auth_source_default_google_concurrency": 5,
					"auth_source_default_google_subscriptions": [],
					"auth_source_default_google_grant_on_signup": false,
					"auth_source_default_google_grant_on_first_bind": false,
					"auth_source_default_linuxdo_balance": 0,
					"auth_source_default_linuxdo_concurrency": 5,
					"auth_source_default_linuxdo_subscriptions": [],
					"auth_source_default_linuxdo_grant_on_signup": false,
					"auth_source_default_linuxdo_grant_on_first_bind": false,
					"auth_source_default_oidc_balance": 0,
					"auth_source_default_oidc_concurrency": 5,
					"auth_source_default_oidc_subscriptions": [],
					"auth_source_default_oidc_grant_on_signup": false,
					"auth_source_default_oidc_grant_on_first_bind": false,
					"auth_source_default_wechat_balance": 0,
					"auth_source_default_wechat_concurrency": 5,
					"auth_source_default_wechat_subscriptions": [],
					"auth_source_default_wechat_grant_on_signup": false,
					"auth_source_default_wechat_grant_on_first_bind": false,
					"auth_source_default_dingtalk_balance": 0,
					"auth_source_default_dingtalk_concurrency": 5,
					"auth_source_default_dingtalk_subscriptions": [],
					"auth_source_default_dingtalk_grant_on_signup": false,
					"auth_source_default_dingtalk_grant_on_first_bind": false,
					"force_email_on_third_party_signup": false,
					"default_concurrency": 5,
					"default_balance": 1.25,
					"default_platform_quotas": {"anthropic":{"daily":null,"weekly":null,"monthly":null},"antigravity":{"daily":null,"weekly":null,"monthly":null},"cline":{"daily":null,"weekly":null,"monthly":null},"command_code":{"daily":null,"weekly":null,"monthly":null},"deepseek":{"daily":null,"weekly":null,"monthly":null},"gemini":{"daily":null,"weekly":null,"monthly":null},"grok":{"daily":null,"weekly":null,"monthly":null},"kimi":{"daily":null,"weekly":null,"monthly":null},"minimax":{"daily":null,"weekly":null,"monthly":null},"openai":{"daily":null,"weekly":null,"monthly":null},"opencode_go":{"daily":null,"weekly":null,"monthly":null},"typesafe":{"daily":null,"weekly":null,"monthly":null},"zhipu":{"daily":null,"weekly":null,"monthly":null}},
					"auth_source_default_email_platform_quotas": null,
					"auth_source_default_github_platform_quotas": null,
					"auth_source_default_google_platform_quotas": null,
					"auth_source_default_linuxdo_platform_quotas": null,
					"auth_source_default_oidc_platform_quotas": null,
					"auth_source_default_wechat_platform_quotas": null,
					"auth_source_default_dingtalk_platform_quotas": null,
					"affiliate_rebate_rate": 20,
					"affiliate_rebate_freeze_hours": 0,
					"affiliate_rebate_duration_days": 0,
					"affiliate_rebate_per_invitee_cap": 0,
					"affiliate_admin_recharge_enabled": false,
					"default_user_rpm_limit": 0,
					"default_subscriptions": [],
					"enable_model_fallback": false,
					"fallback_model_anthropic": "claude-3-5-sonnet-20241022",
					"fallback_model_antigravity": "gemini-2.5-pro",
					"fallback_model_gemini": "gemini-2.5-pro",
						"fallback_model_openai": "gpt-4o",
						"enable_identity_patch": true,
						"identity_patch_prompt": "",
						"invitation_code_enabled": false,
						"home_content": "",
					"hide_ccs_import_button": false,
					"grok_default_text_model": "grok-4.6",
					"grok_default_base_url_mode": "cli",
					"grok_cross_client_model_map_enabled": true,
					"purchase_subscription_enabled": false,
					"purchase_subscription_url": "",
					"table_default_page_size": 20,
						"table_page_size_options": [10, 20, 50, 100],
					"min_claude_code_version": "",
					"max_claude_code_version": "",
					"min_codex_version": "",
					"max_codex_version": "",
					"codex_cli_only_blacklist": "",
					"codex_cli_only_whitelist": "",
					"compact_home_enabled": false,
					"codex_cli_only_allow_app_server_clients": false,
					"codex_cli_only_engine_fingerprint_signals": "[{\"type\":\"header_prefix\",\"match\":[\"x-codex-\"],\"required\":true},{\"type\":\"header_exact\",\"match\":[\"session-id\",\"session_id\"],\"required\":false},{\"type\":\"header_exact\",\"match\":[\"thread-id\",\"thread_id\"],\"required\":false},{\"type\":\"body_path\",\"match\":[\"client_metadata.x-codex-window-id\",\"client_metadata.x-codex-installation-id\"],\"required\":false}]",
					"allow_ungrouped_key_scheduling": false,
					"backend_mode_enabled": false,
					"enable_cch_signing": false,
					"enable_claude_oauth_system_prompt_injection": true,
					"claude_oauth_system_prompt": "",
					"claude_oauth_system_prompt_blocks": "",
					"enable_anthropic_cache_ttl_1h_injection": false,
					"rewrite_message_cache_control": false,
					"enable_client_dateline_normalization": true,
					"antigravity_user_agent_version": "",
					"enable_fingerprint_unification": true,
					"enable_metadata_passthrough": false,
					"web_search_emulation_enabled": false,
					"payment_visible_method_alipay_source": "easypay_alipay",
					"payment_visible_method_wxpay_source": "official_wxpay",
					"payment_visible_method_alipay_enabled": true,
					"payment_visible_method_wxpay_enabled": false,
					"openai_low_upstream_rate_priority_enabled": true,
					"openai_oauth_scheduling_rate_multiplier": 0.05,
					"openai_ttft_mode": "semantic",
					"openai_advanced_scheduler_enabled": true,
					"openai_advanced_scheduler_sticky_weighted_enabled": false,
					"openai_advanced_scheduler_subscription_priority_enabled": false,
					"openai_advanced_scheduler_lb_top_k": "",
					"openai_advanced_scheduler_weight_priority": "",
					"openai_advanced_scheduler_weight_load": "",
					"openai_advanced_scheduler_weight_queue": "",
					"openai_advanced_scheduler_weight_error_rate": "",
					"openai_advanced_scheduler_weight_ttft": "",
					"openai_advanced_scheduler_weight_reset": "",
					"openai_advanced_scheduler_weight_quota_headroom": "",
					"openai_advanced_scheduler_weight_upstream_cost": "",
					"openai_advanced_scheduler_weight_previous_response": "",
					"openai_advanced_scheduler_weight_session_sticky": "",
					"openai_advanced_scheduler_effective_lb_top_k": "7",
					"openai_advanced_scheduler_effective_weight_priority": "1",
					"openai_advanced_scheduler_effective_weight_load": "1",
					"openai_advanced_scheduler_effective_weight_queue": "0.7",
					"openai_advanced_scheduler_effective_weight_error_rate": "0.8",
					"openai_advanced_scheduler_effective_weight_ttft": "0.5",
					"openai_advanced_scheduler_effective_weight_reset": "0",
					"openai_advanced_scheduler_effective_weight_quota_headroom": "0",
					"openai_advanced_scheduler_effective_weight_upstream_cost": "0",
					"openai_advanced_scheduler_effective_weight_previous_response": "5",
					"openai_advanced_scheduler_effective_weight_session_sticky": "3",
					"openai_codex_user_agent":           "",
					"openai_codex_client_version":       "",
					"openai_codex_client_version_synced": "",
					"openai_codex_version_auto_sync_enabled": true,
					"claude_code_client_version": "",
					"claude_code_client_version_synced": "",
					"claude_code_version_auto_sync_enabled": true,
					"openai_fast_policy_settings": {
						"rules": []
					},
					"custom_menu_items": [],
					"custom_endpoints": [],
					"payment_enabled": false,
					"payment_min_amount": 0,
					"payment_max_amount": 0,
					"payment_daily_limit": 0,
					"payment_order_timeout_minutes": 0,
					"payment_max_pending_orders": 0,
					"payment_balance_disabled": false,
					"payment_balance_recharge_multiplier": 0,
					"payment_subscription_usd_to_cny_rate": 0,
					"payment_recharge_fee_rate": 0,
					"payment_recharge_bonus_tiers": [],
					"payment_recharge_bonus_mode": "bonus",
					"payment_recharge_bonus_notice": "",
					"payment_load_balance_strategy": "",
					"payment_product_name_prefix": "",
					"payment_product_name_suffix": "",
					"payment_help_image_url": "",
					"payment_help_text": "",
					"payment_enabled_types": null,
					"payment_cancel_rate_limit_enabled": false,
					"payment_cancel_rate_limit_max": 0,
					"payment_cancel_rate_limit_window": 0,
					"payment_cancel_rate_limit_unit": "",
					"payment_cancel_rate_limit_window_mode": "",
					"payment_alipay_force_qrcode": false,
					"payment_alipay_mobile_precreate_deep_link": false,
					"balance_low_notify_enabled": false,
					"account_quota_notify_enabled": false,
					"account_scheduling_thresholds": {"anthropic":100,"grok":100,"openai":100},
					"subscription_expiry_notify_enabled": true,
					"balance_low_notify_threshold": 0,
					"balance_low_notify_recharge_url": "",
					"account_quota_notify_emails": [],
					"channel_monitor_enabled": true,
					"channel_monitor_mode": "v1",
					"channel_monitor_hide_throughput": true,
					"channel_monitor_show_quota": false,
					"channel_monitor_hide_user_ranking": false,
					"channel_monitor_default_interval_seconds": 60,
					"available_channels_enabled": false,
					"subscription_enabled": true,
					"model_plaza_enabled": false,
					"model_plaza_require_auth": false,
					"model_plaza_description": "",
					"risk_control_enabled": false,
					"cyber_policy_user_allowlist": "",
					"cyber_session_block_enabled": false,
					"cyber_session_block_ttl_seconds": 3600,
					"affiliate_enabled": false,
					"wechat_connect_enabled": false,
					"wechat_connect_app_id": "",
					"wechat_connect_app_secret_configured": false,
					"wechat_connect_mode": "open",
					"wechat_connect_open_enabled": false,
					"wechat_connect_open_app_id": "",
					"wechat_connect_open_app_secret_configured": false,
					"wechat_connect_mp_enabled": false,
					"wechat_connect_mp_app_id": "",
					"wechat_connect_mp_app_secret_configured": false,
					"wechat_connect_mobile_enabled": false,
					"wechat_connect_mobile_app_id": "",
					"wechat_connect_mobile_app_secret_configured": false,
					"wechat_connect_redirect_url": "",
					"wechat_connect_frontend_redirect_url": "/auth/wechat/callback",
					"wechat_connect_scopes": "snsapi_login",
					"allow_user_view_error_requests": false
				}
			}`,
		},
		{
			name: "GET /api/v1/admin/settings falls back to config oauth defaults",
			setup: func(t *testing.T, deps *contractDeps) {
				t.Helper()
				deps.cfg.OIDC = config.OIDCConnectConfig{
					Enabled:             true,
					ProviderName:        "ConfigOIDC",
					ClientID:            "oidc-config-client",
					ClientSecret:        "oidc-config-secret",
					IssuerURL:           "https://issuer.example.com",
					RedirectURL:         "https://api.example.com/api/v1/auth/oauth/oidc/callback",
					FrontendRedirectURL: "/auth/oidc/callback",
					Scopes:              "openid email profile",
					TokenAuthMethod:     "client_secret_post",
					UsePKCE:             true,
					ValidateIDToken:     true,
					AllowedSigningAlgs:  "RS256,ES256,PS256",
					ClockSkewSeconds:    120,
				}
				deps.cfg.WeChat = config.WeChatConnectConfig{
					Enabled:             true,
					OpenEnabled:         true,
					OpenAppID:           "wx-open-config",
					OpenAppSecret:       "wx-open-secret",
					Mode:                "open",
					Scopes:              "snsapi_login",
					FrontendRedirectURL: "/auth/wechat/callback",
				}
				deps.settingRepo.SetAll(map[string]string{
					service.SettingKeyRegistrationEnabled:              "true",
					service.SettingKeyEmailVerifyEnabled:               "false",
					service.SettingKeyRegistrationEmailSuffixWhitelist: "[]",
				})
			},
			method:     http.MethodGet,
			path:       "/api/v1/admin/settings",
			wantStatus: http.StatusOK,
			wantJSON: `{
				"code": 0,
				"message": "success",
				"data": {
					"registration_enabled": true,
					"email_verify_enabled": false,
					"registration_email_suffix_whitelist": [],
					"registration_email_domain_quota_enabled": false,
					"promo_code_enabled": true,
					"password_reset_enabled": false,
					"frontend_url": "",
						"invitation_code_enabled": false,
						"totp_enabled": false,
						"totp_encryption_key_configured": false,
						"passkey_enabled": false,
						"passkey_configured": false,
						"passkey_rp_id": "",
						"passkey_rp_origins": [],
						"session_binding_enabled": false,
						"step_up_enabled": false,
						"audit_log_retention_days": 180,
						"login_agreement_enabled": false,
						"login_agreement_mode": "modal",
						"login_agreement_updated_at": "2026-03-31",
						"login_agreement_documents": [
							{"id": "terms", "title": "服务条款", "content_md": ""},
							{"id": "usage-policy", "title": "使用政策", "content_md": ""},
							{"id": "supported-regions", "title": "支持的国家和地区", "content_md": ""},
							{"id": "service-specific-terms", "title": "服务特定条款", "content_md": ""}
						],
						"smtp_host": "",
						"smtp_port": 587,
						"smtp_username": "",
					"smtp_password_configured": false,
					"smtp_from_email": "",
					"smtp_from_name": "",
					"smtp_use_tls": false,
					"turnstile_enabled": false,
					"turnstile_site_key": "",
					"turnstile_secret_key_configured": false,
					"tencent_captcha_enabled": false,
					"tencent_captcha_app_id": "",
					"tencent_captcha_app_secret_key_configured": false,
					"tencent_captcha_cloud_secret_id_configured": false,
					"tencent_captcha_cloud_secret_key_configured": false,
					"tencent_captcha_region": "cn",
					"aliyun_captcha_enabled": false,
					"aliyun_captcha_access_key_id": "",
					"aliyun_captcha_access_key_secret_configured": false,
					"aliyun_captcha_scene_id": "",
					"aliyun_captcha_prefix": "",
					"aliyun_captcha_region": "cn",
					"linuxdo_connect_enabled": false,
					"linuxdo_connect_client_id": "",
					"linuxdo_connect_client_secret_configured": false,
					"linuxdo_connect_redirect_url": "",
					"dingtalk_connect_enabled": false,
					"dingtalk_connect_bypass_registration": false,
					"dingtalk_connect_client_id": "",
					"dingtalk_connect_client_secret_configured": false,
					"dingtalk_connect_redirect_url": "",
					"dingtalk_connect_internal_corp_id": "",
					"dingtalk_connect_corp_restriction_policy": "",
					"dingtalk_connect_sync_corp_email": false,
					"dingtalk_connect_sync_corp_email_attr_key": "dingtalk_email",
					"dingtalk_connect_sync_corp_email_attr_name": "钉钉企业邮箱",
					"dingtalk_connect_sync_dept": false,
					"dingtalk_connect_sync_dept_attr_key": "dingtalk_department",
					"dingtalk_connect_sync_dept_attr_name": "钉钉部门",
					"dingtalk_connect_sync_display_name": false,
					"dingtalk_connect_sync_display_name_attr_key": "dingtalk_name",
					"dingtalk_connect_sync_display_name_attr_name": "钉钉姓名",
					"oidc_connect_enabled": true,
					"oidc_connect_provider_name": "ConfigOIDC",
					"oidc_connect_client_id": "oidc-config-client",
					"oidc_connect_client_secret_configured": true,
					"oidc_connect_issuer_url": "https://issuer.example.com",
					"oidc_connect_discovery_url": "",
					"oidc_connect_authorize_url": "",
					"oidc_connect_token_url": "",
					"oidc_connect_userinfo_url": "",
					"oidc_connect_jwks_url": "",
					"oidc_connect_scopes": "openid email profile",
					"oidc_connect_redirect_url": "https://api.example.com/api/v1/auth/oauth/oidc/callback",
					"oidc_connect_frontend_redirect_url": "/auth/oidc/callback",
					"oidc_connect_token_auth_method": "client_secret_post",
					"oidc_connect_use_pkce": true,
					"oidc_connect_validate_id_token": true,
					"oidc_connect_allowed_signing_algs": "RS256,ES256,PS256",
					"oidc_connect_clock_skew_seconds": 120,
					"oidc_connect_require_email_verified": false,
					"oidc_connect_userinfo_email_path": "",
					"oidc_connect_userinfo_id_path": "",
					"oidc_connect_userinfo_username_path": "",
					"github_oauth_enabled": false,
					"github_oauth_client_id": "",
					"github_oauth_client_secret_configured": false,
					"github_oauth_redirect_url": "",
					"github_oauth_frontend_redirect_url": "/auth/oauth/callback",
					"google_oauth_enabled": false,
					"google_oauth_client_id": "",
					"google_oauth_client_secret_configured": false,
					"google_oauth_redirect_url": "",
					"google_oauth_frontend_redirect_url": "/auth/oauth/callback",
					"site_name": "Auto2API",
					"site_logo": "",
					"site_subtitle": "Subscription to API Conversion Platform",
					"api_base_url": "",
					"api_key_acl_trust_forwarded_ip": false,
					"forwarded_client_ip_headers": [],
					"contact_info": "",
					"doc_url": "",
					"home_content": "",
					"hide_ccs_import_button": false,
					"grok_default_text_model": "grok-4.6",
					"grok_default_base_url_mode": "cli",
					"grok_cross_client_model_map_enabled": true,
					"purchase_subscription_enabled": false,
					"purchase_subscription_url": "",
					"table_default_page_size": 20,
					"table_page_size_options": [10, 20, 50],
					"default_platform_quotas": {"anthropic":{"daily":null,"weekly":null,"monthly":null},"antigravity":{"daily":null,"weekly":null,"monthly":null},"cline":{"daily":null,"weekly":null,"monthly":null},"command_code":{"daily":null,"weekly":null,"monthly":null},"deepseek":{"daily":null,"weekly":null,"monthly":null},"gemini":{"daily":null,"weekly":null,"monthly":null},"grok":{"daily":null,"weekly":null,"monthly":null},"kimi":{"daily":null,"weekly":null,"monthly":null},"minimax":{"daily":null,"weekly":null,"monthly":null},"openai":{"daily":null,"weekly":null,"monthly":null},"opencode_go":{"daily":null,"weekly":null,"monthly":null},"typesafe":{"daily":null,"weekly":null,"monthly":null},"zhipu":{"daily":null,"weekly":null,"monthly":null}},
					"auth_source_default_email_platform_quotas": null,
					"auth_source_default_github_platform_quotas": null,
					"auth_source_default_google_platform_quotas": null,
					"auth_source_default_linuxdo_platform_quotas": null,
					"auth_source_default_oidc_platform_quotas": null,
					"auth_source_default_wechat_platform_quotas": null,
					"auth_source_default_dingtalk_platform_quotas": null,
					"custom_menu_items": [],
					"custom_endpoints": [],
					"default_concurrency": 0,
					"default_balance": 0,
					"affiliate_rebate_rate": 20,
					"affiliate_rebate_freeze_hours": 0,
					"affiliate_rebate_duration_days": 0,
					"affiliate_rebate_per_invitee_cap": 0,
					"affiliate_admin_recharge_enabled": false,
					"default_user_rpm_limit": 0,
					"default_subscriptions": [],
					"enable_model_fallback": false,
					"fallback_model_anthropic": "claude-3-5-sonnet-20241022",
					"fallback_model_openai": "gpt-4o",
					"fallback_model_gemini": "gemini-2.5-pro",
					"fallback_model_antigravity": "gemini-2.5-pro",
					"enable_identity_patch": true,
					"identity_patch_prompt": "",
					"ops_monitoring_enabled": false,
					"ops_realtime_monitoring_enabled": true,
					"ops_query_mode_default": "auto",
					"ops_metrics_interval_seconds": 60,
					"min_claude_code_version": "",
					"max_claude_code_version": "",
					"allow_ungrouped_key_scheduling": false,
					"backend_mode_enabled": false,
					"enable_fingerprint_unification": true,
					"enable_metadata_passthrough": false,
					"enable_cch_signing": false,
					"enable_claude_oauth_system_prompt_injection": true,
					"claude_oauth_system_prompt": "",
					"claude_oauth_system_prompt_blocks": "",
					"enable_anthropic_cache_ttl_1h_injection": false,
					"rewrite_message_cache_control": false,
					"enable_client_dateline_normalization": true,
					"antigravity_user_agent_version": "",
					"min_codex_version": "",
					"max_codex_version": "",
					"codex_cli_only_blacklist": "",
					"codex_cli_only_whitelist": "",
					"compact_home_enabled": false,
					"codex_cli_only_allow_app_server_clients": false,
					"codex_cli_only_engine_fingerprint_signals": "[{\"type\":\"header_prefix\",\"match\":[\"x-codex-\"],\"required\":true},{\"type\":\"header_exact\",\"match\":[\"session-id\",\"session_id\"],\"required\":false},{\"type\":\"header_exact\",\"match\":[\"thread-id\",\"thread_id\"],\"required\":false},{\"type\":\"body_path\",\"match\":[\"client_metadata.x-codex-window-id\",\"client_metadata.x-codex-installation-id\"],\"required\":false}]",
					"web_search_emulation_enabled": false,
					"payment_visible_method_alipay_source": "",
					"payment_visible_method_wxpay_source": "",
					"payment_visible_method_alipay_enabled": false,
					"payment_visible_method_wxpay_enabled": false,
					"openai_low_upstream_rate_priority_enabled": false,
					"openai_oauth_scheduling_rate_multiplier": 1,
					"openai_ttft_mode": "semantic",
					"openai_advanced_scheduler_enabled": false,
					"openai_advanced_scheduler_sticky_weighted_enabled": false,
					"openai_advanced_scheduler_subscription_priority_enabled": false,
					"openai_advanced_scheduler_lb_top_k": "",
					"openai_advanced_scheduler_weight_priority": "",
					"openai_advanced_scheduler_weight_load": "",
					"openai_advanced_scheduler_weight_queue": "",
					"openai_advanced_scheduler_weight_error_rate": "",
					"openai_advanced_scheduler_weight_ttft": "",
					"openai_advanced_scheduler_weight_reset": "",
					"openai_advanced_scheduler_weight_quota_headroom": "",
					"openai_advanced_scheduler_weight_upstream_cost": "",
					"openai_advanced_scheduler_weight_previous_response": "",
					"openai_advanced_scheduler_weight_session_sticky": "",
					"openai_advanced_scheduler_effective_lb_top_k": "7",
					"openai_advanced_scheduler_effective_weight_priority": "1",
					"openai_advanced_scheduler_effective_weight_load": "1",
					"openai_advanced_scheduler_effective_weight_queue": "0.7",
					"openai_advanced_scheduler_effective_weight_error_rate": "0.8",
					"openai_advanced_scheduler_effective_weight_ttft": "0.5",
					"openai_advanced_scheduler_effective_weight_reset": "0",
					"openai_advanced_scheduler_effective_weight_quota_headroom": "0",
					"openai_advanced_scheduler_effective_weight_upstream_cost": "0",
					"openai_advanced_scheduler_effective_weight_previous_response": "5",
					"openai_advanced_scheduler_effective_weight_session_sticky": "3",
					"openai_codex_user_agent":           "",
					"openai_codex_client_version":       "",
					"openai_codex_client_version_synced": "",
					"openai_codex_version_auto_sync_enabled": true,
					"claude_code_client_version": "",
					"claude_code_client_version_synced": "",
					"claude_code_version_auto_sync_enabled": true,
					"openai_fast_policy_settings": {
						"rules": []
					},
					"payment_enabled": false,
					"payment_min_amount": 0,
					"payment_max_amount": 0,
					"payment_daily_limit": 0,
					"payment_order_timeout_minutes": 0,
					"payment_max_pending_orders": 0,
					"payment_enabled_types": null,
					"payment_balance_disabled": false,
					"payment_balance_recharge_multiplier": 0,
					"payment_subscription_usd_to_cny_rate": 0,
					"payment_recharge_fee_rate": 0,
					"payment_recharge_bonus_tiers": [],
					"payment_recharge_bonus_mode": "bonus",
					"payment_recharge_bonus_notice": "",
					"payment_load_balance_strategy": "",
					"payment_product_name_prefix": "",
					"payment_product_name_suffix": "",
					"payment_help_image_url": "",
					"payment_help_text": "",
					"payment_cancel_rate_limit_enabled": false,
					"payment_cancel_rate_limit_max": 0,
					"payment_cancel_rate_limit_window": 0,
					"payment_cancel_rate_limit_unit": "",
					"payment_cancel_rate_limit_window_mode": "",
					"payment_alipay_force_qrcode": false,
					"payment_alipay_mobile_precreate_deep_link": false,
					"balance_low_notify_enabled": false,
					"account_quota_notify_enabled": false,
					"account_scheduling_thresholds": {"anthropic":100,"grok":100,"openai":100},
					"subscription_expiry_notify_enabled": true,
					"balance_low_notify_threshold": 0,
					"balance_low_notify_recharge_url": "",
					"account_quota_notify_emails": [],
					"channel_monitor_enabled": true,
					"channel_monitor_mode": "v1",
					"channel_monitor_hide_throughput": true,
					"channel_monitor_show_quota": false,
					"channel_monitor_hide_user_ranking": false,
					"channel_monitor_default_interval_seconds": 60,
					"available_channels_enabled": false,
					"subscription_enabled": true,
					"model_plaza_enabled": false,
					"model_plaza_require_auth": false,
					"model_plaza_description": "",
					"risk_control_enabled": false,
					"cyber_policy_user_allowlist": "",
					"cyber_session_block_enabled": false,
					"cyber_session_block_ttl_seconds": 3600,
					"affiliate_enabled": false,
					"wechat_connect_enabled": true,
					"wechat_connect_app_id": "wx-open-config",
					"wechat_connect_app_secret_configured": true,
					"wechat_connect_mode": "open",
					"wechat_connect_open_enabled": true,
					"wechat_connect_open_app_id": "wx-open-config",
					"wechat_connect_open_app_secret_configured": true,
					"wechat_connect_mp_enabled": false,
					"wechat_connect_mp_app_id": "wx-open-config",
					"wechat_connect_mp_app_secret_configured": true,
					"wechat_connect_mobile_enabled": false,
					"wechat_connect_mobile_app_id": "wx-open-config",
					"wechat_connect_mobile_app_secret_configured": true,
					"wechat_connect_redirect_url": "",
					"wechat_connect_frontend_redirect_url": "/auth/wechat/callback",
					"wechat_connect_scopes": "snsapi_login",
					"auth_source_default_email_balance": 0,
					"auth_source_default_email_concurrency": 5,
					"auth_source_default_email_subscriptions": [],
					"auth_source_default_email_grant_on_signup": false,
					"auth_source_default_email_grant_on_first_bind": false,
					"auth_source_default_github_balance": 0,
					"auth_source_default_github_concurrency": 5,
					"auth_source_default_github_subscriptions": [],
					"auth_source_default_github_grant_on_signup": false,
					"auth_source_default_github_grant_on_first_bind": false,
					"auth_source_default_google_balance": 0,
					"auth_source_default_google_concurrency": 5,
					"auth_source_default_google_subscriptions": [],
					"auth_source_default_google_grant_on_signup": false,
					"auth_source_default_google_grant_on_first_bind": false,
					"auth_source_default_linuxdo_balance": 0,
					"auth_source_default_linuxdo_concurrency": 5,
					"auth_source_default_linuxdo_subscriptions": [],
					"auth_source_default_linuxdo_grant_on_signup": false,
					"auth_source_default_linuxdo_grant_on_first_bind": false,
					"auth_source_default_oidc_balance": 0,
					"auth_source_default_oidc_concurrency": 5,
					"auth_source_default_oidc_subscriptions": [],
					"auth_source_default_oidc_grant_on_signup": false,
					"auth_source_default_oidc_grant_on_first_bind": false,
					"auth_source_default_wechat_balance": 0,
					"auth_source_default_wechat_concurrency": 5,
					"auth_source_default_wechat_subscriptions": [],
					"auth_source_default_wechat_grant_on_signup": false,
					"auth_source_default_wechat_grant_on_first_bind": false,
					"auth_source_default_dingtalk_balance": 0,
					"auth_source_default_dingtalk_concurrency": 5,
					"auth_source_default_dingtalk_subscriptions": [],
					"auth_source_default_dingtalk_grant_on_signup": false,
					"auth_source_default_dingtalk_grant_on_first_bind": false,
					"force_email_on_third_party_signup": false,
					"allow_user_view_error_requests": false
				}
			}`,
		},
		{
			name:   "POST /api/v1/admin/accounts/bulk-update",
			method: http.MethodPost,
			path:   "/api/v1/admin/accounts/bulk-update",
			body:   `{"account_ids":[101,102],"schedulable":false}`,
			headers: map[string]string{
				"Content-Type": "application/json",
			},
			wantStatus: http.StatusOK,
			wantJSON: `{
				"code": 0,
				"message": "success",
				"data": {
					"success": 2,
					"failed": 0,
					"success_ids": [101, 102],
					"failed_ids": [],
					"results": [
						{"account_id": 101, "success": true},
						{"account_id": 102, "success": true}
					]
				}
			}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deps := newContractDeps(t)
			if tt.setup != nil {
				tt.setup(t, deps)
			}

			status, body := doRequest(t, deps.router, tt.method, tt.path, tt.body, tt.headers)
			require.Equal(t, tt.wantStatus, status)
			require.JSONEq(t, tt.wantJSON, body)
		})
	}
}

type contractDeps struct {
	now         time.Time
	router      http.Handler
	cfg         *config.Config
	apiKeyRepo  *stubApiKeyRepo
	groupRepo   *stubGroupRepo
	userSubRepo *stubUserSubscriptionRepo
	usageRepo   *stubUsageLogRepo
	settingRepo *stubSettingRepo
	redeemRepo  *stubRedeemCodeRepo
}

func newContractDeps(t *testing.T) *contractDeps {
	t.Helper()

	now := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)

	userRepo := &stubUserRepo{
		users: map[int64]*service.User{
			1: {
				ID:            1,
				Email:         "alice@example.com",
				Username:      "alice",
				Notes:         "hello",
				Role:          service.RoleUser,
				Balance:       12.5,
				Concurrency:   5,
				Status:        service.StatusActive,
				AllowedGroups: nil,
				CreatedAt:     now,
				UpdatedAt:     now,
			},
		},
	}

	apiKeyRepo := newStubApiKeyRepo(now)
	apiKeyCache := stubApiKeyCache{}
	groupRepo := &stubGroupRepo{}
	userSubRepo := &stubUserSubscriptionRepo{}
	accountRepo := stubAccountRepo{}
	proxyRepo := stubProxyRepo{}
	redeemRepo := &stubRedeemCodeRepo{}

	cfg := &config.Config{
		Default: config.DefaultConfig{
			APIKeyPrefix: "sk-",
		},
		RunMode: config.RunModeStandard,
	}

	userService := service.NewUserService(userRepo, nil, nil, nil)
	apiKeyService := service.NewAPIKeyService(apiKeyRepo, userRepo, groupRepo, userSubRepo, nil, apiKeyCache, cfg)

	usageRepo := newStubUsageLogRepo()
	usageService := service.NewUsageService(usageRepo, userRepo, nil, nil)

	subscriptionService := service.NewSubscriptionService(groupRepo, userSubRepo, nil, nil, cfg)
	subscriptionHandler := handler.NewSubscriptionHandler(subscriptionService)

	redeemService := service.NewRedeemService(redeemRepo, userRepo, subscriptionService, nil, nil, nil, nil, nil)
	redeemHandler := handler.NewRedeemHandler(redeemService)

	settingRepo := newStubSettingRepo()
	settingService := service.NewSettingService(settingRepo, cfg)

	adminService := service.NewAdminService(nil, userRepo, groupRepo, &accountRepo, proxyRepo, apiKeyRepo, redeemRepo, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	authHandler := handler.NewAuthHandler(cfg, nil, userService, settingService, nil, redeemService, nil, nil)
	apiKeyHandler := handler.NewAPIKeyHandler(apiKeyService)
	usageHandler := handler.NewUsageHandler(usageService, apiKeyService, nil, nil)
	adminSettingHandler := adminhandler.NewSettingHandler(settingService, nil, nil, nil, nil, nil, nil)
	adminAccountHandler := adminhandler.NewAccountHandler(adminService, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)

	jwtAuth := func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{
			UserID:      1,
			Concurrency: 5,
		})
		c.Set(string(middleware.ContextKeyUserRole), service.RoleUser)
		c.Next()
	}
	adminAuth := func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{
			UserID:      1,
			Concurrency: 5,
		})
		c.Set(string(middleware.ContextKeyUserRole), service.RoleAdmin)
		c.Next()
	}

	r := gin.New()

	v1 := r.Group("/api/v1")

	v1Auth := v1.Group("")
	v1Auth.Use(jwtAuth)
	v1Auth.GET("/auth/me", authHandler.GetCurrentUser)

	v1Keys := v1.Group("")
	v1Keys.Use(jwtAuth)
	v1Keys.GET("/keys", apiKeyHandler.List)
	v1Keys.POST("/keys", apiKeyHandler.Create)
	v1Keys.GET("/groups/available", apiKeyHandler.GetAvailableGroups)

	v1Usage := v1.Group("")
	v1Usage.Use(jwtAuth)
	v1Usage.GET("/usage", usageHandler.List)
	v1Usage.GET("/usage/stats", usageHandler.Stats)

	v1Subs := v1.Group("")
	v1Subs.Use(jwtAuth)
	v1Subs.GET("/subscriptions", subscriptionHandler.List)

	v1Redeem := v1.Group("")
	v1Redeem.Use(jwtAuth)
	v1Redeem.GET("/redeem/history", redeemHandler.GetHistory)

	v1Admin := v1.Group("/admin")
	v1Admin.Use(adminAuth)
	v1Admin.GET("/settings", adminSettingHandler.GetSettings)
	v1Admin.POST("/accounts/bulk-update", adminAccountHandler.BulkUpdate)

	return &contractDeps{
		now:         now,
		router:      r,
		cfg:         cfg,
		apiKeyRepo:  apiKeyRepo,
		groupRepo:   groupRepo,
		userSubRepo: userSubRepo,
		usageRepo:   usageRepo,
		settingRepo: settingRepo,
		redeemRepo:  redeemRepo,
	}
}

func (stubProxyRepo) CountExpiringSoon(ctx context.Context, now time.Time) (int64, error) {
	return 0, nil
}

type stubRedeemCodeRepo struct {
	byUser map[int64][]service.RedeemCode
}

func (r *stubRedeemCodeRepo) SetByUser(userID int64, codes []service.RedeemCode) {
	if r.byUser == nil {
		r.byUser = make(map[int64][]service.RedeemCode)
	}
	r.byUser[userID] = append([]service.RedeemCode(nil), codes...)
}

func (stubRedeemCodeRepo) Create(ctx context.Context, code *service.RedeemCode) error {
	return errors.New("not implemented")
}

func (stubRedeemCodeRepo) CreateBatch(ctx context.Context, codes []service.RedeemCode) error {
	return errors.New("not implemented")
}

func (stubRedeemCodeRepo) GetByID(ctx context.Context, id int64) (*service.RedeemCode, error) {
	return nil, service.ErrRedeemCodeNotFound
}

func (stubRedeemCodeRepo) GetByCode(ctx context.Context, code string) (*service.RedeemCode, error) {
	return nil, service.ErrRedeemCodeNotFound
}

func (stubRedeemCodeRepo) Update(ctx context.Context, code *service.RedeemCode) error {
	return errors.New("not implemented")
}

func (stubRedeemCodeRepo) BatchUpdate(ctx context.Context, ids []int64, fields service.RedeemCodeBatchUpdateFields) (int64, error) {
	return int64(len(ids)), nil
}

func (stubRedeemCodeRepo) List(ctx context.Context, params pagination.PaginationParams) ([]service.RedeemCode, *pagination.PaginationResult, error) {
	return nil, nil, errors.New("not implemented")
}

func (stubRedeemCodeRepo) ListWithFilters(ctx context.Context, params pagination.PaginationParams, codeType, status, search string) ([]service.RedeemCode, *pagination.PaginationResult, error) {
	return nil, nil, errors.New("not implemented")
}

func (r *stubRedeemCodeRepo) ListByUser(ctx context.Context, userID int64, limit int) ([]service.RedeemCode, error) {
	if r.byUser == nil {
		return nil, nil
	}
	codes := r.byUser[userID]
	if limit > 0 && len(codes) > limit {
		codes = codes[:limit]
	}
	return append([]service.RedeemCode(nil), codes...), nil
}

func (stubRedeemCodeRepo) ListByUserPaginated(ctx context.Context, userID int64, params pagination.PaginationParams, codeType string) ([]service.RedeemCode, *pagination.PaginationResult, error) {
	return nil, nil, errors.New("not implemented")
}

func (stubRedeemCodeRepo) SumPositiveBalanceByUser(ctx context.Context, userID int64) (float64, error) {
	return 0, errors.New("not implemented")
}

type stubUserSubscriptionRepo struct {
	byUser       map[int64][]service.UserSubscription
	activeByUser map[int64][]service.UserSubscription
}

func (r *stubUserSubscriptionRepo) SetByUserID(userID int64, subs []service.UserSubscription) {
	if r.byUser == nil {
		r.byUser = make(map[int64][]service.UserSubscription)
	}
	r.byUser[userID] = append([]service.UserSubscription(nil), subs...)
}

func (r *stubUserSubscriptionRepo) SetActiveByUserID(userID int64, subs []service.UserSubscription) {
	if r.activeByUser == nil {
		r.activeByUser = make(map[int64][]service.UserSubscription)
	}
	r.activeByUser[userID] = append([]service.UserSubscription(nil), subs...)
}

func (stubUserSubscriptionRepo) Create(ctx context.Context, sub *service.UserSubscription) error {
	return errors.New("not implemented")
}
func (stubUserSubscriptionRepo) GetByID(ctx context.Context, id int64) (*service.UserSubscription, error) {
	return nil, errors.New("not implemented")
}
func (stubUserSubscriptionRepo) GetByIDForUpdate(ctx context.Context, id int64) (*service.UserSubscription, error) {
	return nil, errors.New("not implemented")
}
func (stubUserSubscriptionRepo) GetByIDIncludeDeleted(ctx context.Context, id int64) (*service.UserSubscription, error) {
	return nil, errors.New("not implemented")
}
func (stubUserSubscriptionRepo) GetByUserIDAndGroupID(ctx context.Context, userID, groupID int64) (*service.UserSubscription, error) {
	return nil, errors.New("not implemented")
}
func (stubUserSubscriptionRepo) GetActiveByUserIDAndGroupID(ctx context.Context, userID, groupID int64) (*service.UserSubscription, error) {
	return nil, errors.New("not implemented")
}
func (stubUserSubscriptionRepo) Update(ctx context.Context, sub *service.UserSubscription) error {
	return errors.New("not implemented")
}
func (stubUserSubscriptionRepo) Restore(ctx context.Context, subscriptionID int64, restoredStatus string) (*service.UserSubscription, error) {
	return nil, errors.New("not implemented")
}
func (r *stubUserSubscriptionRepo) ListByUserID(ctx context.Context, userID int64) ([]service.UserSubscription, error) {
	if r.byUser == nil {
		return nil, nil
	}
	return append([]service.UserSubscription(nil), r.byUser[userID]...), nil
}
func (r *stubUserSubscriptionRepo) ListActiveByUserID(ctx context.Context, userID int64) ([]service.UserSubscription, error) {
	if r.activeByUser == nil {
		return nil, nil
	}
	return append([]service.UserSubscription(nil), r.activeByUser[userID]...), nil
}
func (stubUserSubscriptionRepo) ListByGroupID(ctx context.Context, groupID int64, params pagination.PaginationParams) ([]service.UserSubscription, *pagination.PaginationResult, error) {
	return nil, nil, errors.New("not implemented")
}
func (stubUserSubscriptionRepo) List(ctx context.Context, params pagination.PaginationParams, userID, groupID *int64, status, platform, sortBy, sortOrder string) ([]service.UserSubscription, *pagination.PaginationResult, error) {
	return nil, nil, errors.New("not implemented")
}
func paginationResult(total int64, params pagination.PaginationParams) *pagination.PaginationResult {
	pageSize := params.Limit()
	pages := int(math.Ceil(float64(total) / float64(pageSize)))
	if pages < 1 {
		pages = 1
	}
	return &pagination.PaginationResult{
		Total:    total,
		Page:     params.Page,
		PageSize: pageSize,
		Pages:    pages,
	}
}

// Ensure compile-time interface compliance.
var (
	_ service.UserRepository             = (*stubUserRepo)(nil)
	_ service.APIKeyRepository           = (*stubApiKeyRepo)(nil)
	_ service.APIKeyCache                = (*stubApiKeyCache)(nil)
	_ service.AdminGroupRepository       = (*stubGroupRepo)(nil)
	_ service.UserSubscriptionRepository = (*stubUserSubscriptionRepo)(nil)
	_ service.UsageLogRepository         = (*stubUsageLogRepo)(nil)
	_ service.SettingRepository          = (*stubSettingRepo)(nil)
)

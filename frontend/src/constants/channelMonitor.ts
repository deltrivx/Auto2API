/**
 * Channel monitor shared constants.
 *
 * Single source of truth for provider/status string values used by both the
 * admin (`views/admin/ChannelMonitorView.vue`) and user-facing
 * (`views/user/ChannelStatusView.vue`) screens, plus the shared composable
 * `useChannelMonitorFormat`.
 */

import type { APIMode, CheckMode, Provider, MonitorStatus } from '@/api/admin/channelMonitor'

export const PROVIDER_OPENAI: Provider = 'openai'
export const PROVIDER_ANTHROPIC: Provider = 'anthropic'
export const PROVIDER_GEMINI: Provider = 'gemini'
export const PROVIDER_GROK: Provider = 'grok'
export const PROVIDER_ANTIGRAVITY: Provider = 'antigravity'
export const PROVIDER_KIMI: Provider = 'kimi'
export const PROVIDER_ZHIPU: Provider = 'zhipu'
export const PROVIDER_DEEPSEEK: Provider = 'deepseek'
export const PROVIDER_MINIMAX: Provider = 'minimax'
export const PROVIDER_OPENCODE_GO: Provider = 'opencode_go'
export const PROVIDER_WORKBUDDY_CN: Provider = 'workbuddy_cn'
export const PROVIDER_WORKBUDDY_INTL: Provider = 'workbuddy_intl'
export const PROVIDER_TRAE_CN: Provider = 'trae_cn'
export const PROVIDER_TRAE_INTL: Provider = 'trae_intl'

export const DEFAULT_GROK_ENDPOINT = 'https://api.x.ai'
export const DEFAULT_GROK_MODEL = 'grok-4.5'

/** 国产 provider 的官方 endpoint（探活模式预填；配额模式可留空）。 */
export const DEFAULT_KIMI_ENDPOINT = 'https://api.moonshot.cn'
export const DEFAULT_ZHIPU_ENDPOINT = 'https://open.bigmodel.cn'
export const DEFAULT_DEEPSEEK_ENDPOINT = 'https://api.deepseek.com'
export const DEFAULT_MINIMAX_ENDPOINT = 'https://api.minimaxi.com'
export const DEFAULT_OPENCODE_GO_ENDPOINT = 'https://opencode.ai/zen/go/v1'

export const CHECK_MODE_PROBE: CheckMode = 'probe'
export const CHECK_MODE_QUOTA: CheckMode = 'quota'
export const CHECK_MODE_QUOTA_PROBE: CheckMode = 'quota_probe'

export const API_MODE_CHAT_COMPLETIONS: APIMode = 'chat_completions'
export const API_MODE_RESPONSES: APIMode = 'responses'

export const PROVIDERS: readonly Provider[] = [
  PROVIDER_OPENAI,
  PROVIDER_ANTHROPIC,
  PROVIDER_GEMINI,
  PROVIDER_GROK,
  PROVIDER_ANTIGRAVITY,
  PROVIDER_KIMI,
  PROVIDER_ZHIPU,
  PROVIDER_DEEPSEEK,
  PROVIDER_MINIMAX,
  PROVIDER_OPENCODE_GO,
  PROVIDER_WORKBUDDY_CN,
  PROVIDER_WORKBUDDY_INTL,
  PROVIDER_TRAE_CN,
  PROVIDER_TRAE_INTL,
]

/**
 * 仅支持配额模式（无探活 adapter）的 provider。
 *
 * OAuth 直连平台（WorkBuddy / Trae）没有 API key 也没有独立探活 adapter，
 * 监控只能读关联账号的上游额度，因此一并归入本组。
 */
export const QUOTA_ONLY_PROVIDERS: readonly Provider[] = [
  PROVIDER_ANTIGRAVITY,
  PROVIDER_WORKBUDDY_CN,
  PROVIDER_WORKBUDDY_INTL,
  PROVIDER_TRAE_CN,
  PROVIDER_TRAE_INTL,
]

/** 该 provider 是否只支持配额模式。 */
export function isQuotaOnlyProvider(provider: Provider): boolean {
  return QUOTA_ONLY_PROVIDERS.includes(provider)
}

/** OAuth 直连平台：监控必须关联账号（无 endpoint / api_key）。 */
export const OAUTH_ONLY_PROVIDERS: readonly Provider[] = [
  PROVIDER_WORKBUDDY_CN,
  PROVIDER_WORKBUDDY_INTL,
  PROVIDER_TRAE_CN,
  PROVIDER_TRAE_INTL,
]

/** 该 provider 是否是 OAuth 直连平台。 */
export function isOAuthOnlyProvider(provider: Provider): boolean {
  return OAUTH_ONLY_PROVIDERS.includes(provider)
}

/**
 * 可在「新增渠道监控」里选择的平台。
 *
 * Auto2API 现在只有 OAuth 直连账号（WorkBuddy / Trae 双站点），没有可手工建渠道
 * 的 API Key 平台；旧平台（openai/anthropic/gemini/grok/antigravity/kimi/zhipu/
 * deepseek/minimax/opencode_go）已下线，不再出现在新建入口，只在历史数据渲染时
 * 通过 PROVIDERS / useChannelMonitorFormat 保持可读。
 */
export const MONITOR_PROVIDERS: readonly Provider[] = [...OAUTH_ONLY_PROVIDERS]

export const CHECK_MODES: readonly CheckMode[] = [
  CHECK_MODE_PROBE,
  CHECK_MODE_QUOTA,
  CHECK_MODE_QUOTA_PROBE,
]

export const API_MODES: readonly APIMode[] = [
  API_MODE_CHAT_COMPLETIONS,
  API_MODE_RESPONSES,
]

export const STATUS_OPERATIONAL: MonitorStatus = 'operational'
export const STATUS_DEGRADED: MonitorStatus = 'degraded'
export const STATUS_FAILED: MonitorStatus = 'failed'
export const STATUS_ERROR: MonitorStatus = 'error'

export const MONITOR_STATUSES: readonly MonitorStatus[] = [
  STATUS_OPERATIONAL,
  STATUS_DEGRADED,
  STATUS_FAILED,
  STATUS_ERROR,
]

/** Default polling interval (seconds) for new monitors. */
export const DEFAULT_INTERVAL_SECONDS = 60

-- 渠道监控放开到 OAuth 直连平台（WorkBuddy / Trae 双站点）：
--   1. channel_monitors.provider CHECK
--   2. channel_monitor_request_templates.provider CHECK
--
-- 与 226/237 同型：DROP IF EXISTS 后重建超集约束，存量行瞬时校验通过。
-- OAuth 平台没有 API Key、也没有独立探活 adapter，监控固定走 quota 模式，
-- 配额数据由关联账号的上游额度接口提供（见 channel_monitor_quota_fetcher.go）。

ALTER TABLE channel_monitors
    DROP CONSTRAINT IF EXISTS channel_monitors_provider_check;

ALTER TABLE channel_monitors
    ADD CONSTRAINT channel_monitors_provider_check
    CHECK (provider IN ('openai', 'anthropic', 'gemini', 'grok',
                        'antigravity', 'kimi', 'zhipu', 'deepseek', 'minimax',
                        'opencode_go', 'workbuddy_cn', 'workbuddy_intl',
                        'trae_cn', 'trae_intl'));

ALTER TABLE channel_monitor_request_templates
    DROP CONSTRAINT IF EXISTS channel_monitor_request_templates_provider_check;

ALTER TABLE channel_monitor_request_templates
    ADD CONSTRAINT channel_monitor_request_templates_provider_check
    CHECK (provider IN ('openai', 'anthropic', 'gemini', 'grok',
                        'antigravity', 'kimi', 'zhipu', 'deepseek', 'minimax',
                        'opencode_go', 'workbuddy_cn', 'workbuddy_intl',
                        'trae_cn', 'trae_intl'));

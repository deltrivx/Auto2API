package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

// Trae / WorkBuddy 的「临时用量限制」识别与短时避让。
//
// 上游对触发用量限制的账号回 `{"code":4008,"message":"Your requests have
// exceeded the quota."}`，对 Trae CN 的 llm_utils_chat 还会回
// `{"code":4011,"message":"We're sorry, your requests have exceeded the rate
// limit..."}`（HTTP 200 的 SSE 顶层帧）。这**不是额度耗尽**：实测账号的
// available 仍有余额（如 2700/5400），只是上游按时间窗限流，凌晨自动恢复。
//
// 因此这里只做「短时避让」——把这个账号临时移出调度池一小段时间，让其他账号
// 先服务，到点自动恢复。账号本身保持 active，也不写错误状态：把限流当成账号
// 故障会误导运维（实测曾把 3 个正常账号误标为额度耗尽）。
//
// 避让时长按业务码分级（见 traeRateLimitedCooldownFor）：4011 是滑动窗口
// 限流，几分钟就过；4008/1005 才是需要等结算或等套餐变更的长期状态。

// traeRateLimitedCooldown 是配额类（4008/1005）限制后的避让时长。
const traeRateLimitedCooldown = 30 * time.Minute

// traeRateLimitCooldown 是 4011 滑动窗口限流的避让时长。
//
// 4011 表示「这一小段时间请求太多」，窗口过去即恢复。按 30 分钟避让会让早就
// 可用的账号长期闲置，运维看到的就是「账号标记限流了但额度根本没用完」。
const traeRateLimitCooldown = 3 * time.Minute

// traeRateLimitedCooldownFor 按业务码给出避让时长。
//
// 三类码的恢复速度不同，必须分开：4008 额度用尽等结算、1005 套餐不允许不会
// 短时变化，均按 30 分钟；4011 滑动窗口按 3 分钟；只有文本没有码时按 5 分钟。
func traeRateLimitedCooldownFor(code int) time.Duration {
	switch code {
	case 4011:
		return traeRateLimitCooldown
	case 4008, 1005:
		return traeRateLimitedCooldown
	case 0:
		return 5 * time.Minute
	default:
		return traeRateLimitedCooldown
	}
}

// traeRateLimitedError 判定上游响应是否为用量限制 / 限流。
//
// 必须同时认 4008 与 4011：只认 4008 时，4011 的账号不会被移出调度池，
// 于是每一轮请求都会把它重新打一遍，反过来把限流窗口续上。
func traeRateLimitedError(body string) bool {
	s := strings.ToLower(body)
	if s == "" {
		return false
	}
	// 上游的措辞：code 4008 + "exceeded the quota"。
	if strings.Contains(s, "exceeded the quota") ||
		strings.Contains(s, "quota exceeded") ||
		strings.Contains(s, "请求超出配额") ||
		strings.Contains(s, "用量限制") {
		return true
	}
	// 4011 的措辞：exceeded the rate limit（与 4008 不同，容易被漏掉）。
	if strings.Contains(s, "exceeded the rate limit") ||
		strings.Contains(s, "rate limit") ||
		strings.Contains(s, "too many requests") ||
		strings.Contains(s, "限流") {
		return true
	}
	// 业务码只认结构化字段，不做裸子串匹配：早先的 strings.Contains(body,"1005")
	// 会把正文里任何含这串数字的正常回包都判成限流，进而误把账号踢出调度池。
	if code := traeUpstreamCode([]byte(body)); code != 0 && traeQuotaCode(code) {
		return true
	}
	return false
}

// markTraeRateLimited 把账号标记为「触发用量限制」，短时移出调度池。
//
// 只写 temp_unschedulable（到点自动失效），不动 status 与 error_message：
// 这是限流不是故障，账号重新可用后不该留任何错误痕迹。code 与上游原文一并
// 写进避让原因，运维在账号列表里就能看到是 4008 还是 4011、上游怎么说的。
func markTraeRateLimited(ctx context.Context, repo AccountRepository, account *Account, code int, upstreamMsg string) {
	if repo == nil || account == nil || account.ID <= 0 {
		return
	}
	until := time.Now().Add(traeRateLimitedCooldownFor(code))
	reason := "触发上游用量限制，短时避让，到点自动恢复"
	if code != 0 {
		reason = fmt.Sprintf("触发上游限流（code=%d），短时避让，到点自动恢复", code)
	}
	if detail := strings.TrimSpace(upstreamMsg); detail != "" {
		if len(detail) > 160 {
			detail = detail[:160] + "…"
		}
		reason = fmt.Sprintf("%s：%s", reason, detail)
	}
	if err := repo.SetTempUnschedulable(ctx, account.ID, until, reason); err != nil {
		slog.Warn("trae_rate_limited_mark_failed", "account_id", account.ID, "error", err)
		return
	}
	slog.Info("trae_rate_limited_marked",
		"account_id", account.ID, "name", account.Name,
		"platform", account.Platform, "code", code,
		"until", until.Format(time.RFC3339))
}

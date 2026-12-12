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
// 避让时长取 30 分钟：足以让限流窗口过去，又不会像「等到次日 0 点」那样把
// 凌晨就该恢复的账号白白闲置一整天。

// traeRateLimitedCooldown 是触发用量限制后的避让时长。
const traeRateLimitedCooldown = 30 * time.Minute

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
		strings.Contains(s, "too many requests") {
		return true
	}
	for _, code := range traeQuotaCodes {
		if strings.Contains(s, fmt.Sprintf("%d", code)) {
			return true
		}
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
	until := time.Now().Add(traeRateLimitedCooldown)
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

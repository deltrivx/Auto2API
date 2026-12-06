package service

import (
	"context"
	"log/slog"
	"strings"
	"time"
)

// Trae / WorkBuddy 额度耗尽的识别与账号隔离。
//
// 上游对额度用完的账号回 `{"code":4008,"message":"Your requests have exceeded
// the quota."}`。平台此前只把它当成普通上游错误做 failover 换号，既没有把该
// 账号移出调度池，也没有提示——结果是额度耗尽的账号仍在池里被反复选中，白白
// 消耗 failover 次数并拖慢响应（实测 3 个账号额度为 0 仍 status=active 且
// schedulable=true）。
//
// 这里识别额度耗尽，把账号标记为临时不可调度直到额度重置（Trae 国内站按北京时间
// 每日 0 点重置），让调度器优先用还有额度的账号。

// traeQuotaExhaustedCooldown 是额度耗尽后的隔离时长。
//
// Trae 国内站的积分按北京时间每日 0 点重置，隔离到下一个 0 点最贴合上游语义；
// 超过 24 小时的隔离没有意义（额度早已重置），所以封顶 24 小时。
const traeQuotaExhaustedMaxCooldown = 24 * time.Hour

// traeQuotaExhaustedError 判定上游响应是否为额度耗尽。
func traeQuotaExhaustedError(body string) bool {
	s := strings.ToLower(body)
	if s == "" {
		return false
	}
	// 上游的措辞：code 4008 + "exceeded the quota"。
	if strings.Contains(s, "exceeded the quota") ||
		strings.Contains(s, "quota exceeded") ||
		strings.Contains(s, "额度已用完") ||
		strings.Contains(s, "额度耗尽") {
		return true
	}
	if strings.Contains(s, `"code":4008`) || strings.Contains(s, `"code": 4008`) {
		return true
	}
	return false
}

// traeQuotaResetAt 返回额度恢复的时间点（下一个北京时间 0 点）。
func traeQuotaResetAt(now time.Time) time.Time {
	loc := time.FixedZone("CST", 8*3600)
	local := now.In(loc)
	next := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, 1)
	until := next
	if d := until.Sub(now); d > traeQuotaExhaustedMaxCooldown || d <= 0 {
		until = now.Add(traeQuotaExhaustedMaxCooldown)
	}
	return until
}

// markTraeQuotaExhausted 把账号标记为额度耗尽、临时不可调度。
//
// 标记后调度器不再选它，直到额度重置。账号本身保持 active——这不是账号坏了，
// 只是这一周期没额度了。
func markTraeQuotaExhausted(ctx context.Context, repo AccountRepository, account *Account) {
	if repo == nil || account == nil || account.ID <= 0 {
		return
	}
	until := traeQuotaResetAt(time.Now())
	if err := repo.SetTempUnschedulable(ctx, account.ID, until,
		"额度已耗尽（上游 4008），等待额度重置"); err != nil {
		slog.Warn("trae_quota_exhausted_mark_failed", "account_id", account.ID, "error", err)
		return
	}
	slog.Info("trae_quota_exhausted_marked",
		"account_id", account.ID, "name", account.Name,
		"platform", account.Platform, "until", until.Format(time.RFC3339))
}

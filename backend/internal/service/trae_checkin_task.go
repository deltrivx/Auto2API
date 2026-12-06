package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Trae 国内版的每日签到任务。
//
// 上游端点（与 Magpie 一致）：
//   - POST https://api.trae.cn/trae/api/v2/ug/checkin_credits/status  查询今日是否已签
//   - POST https://api.trae.cn/trae/api/v2/ug/checkin_credits/claim   领取今日积分
//
// 两个端点都用账号自己的 Cloud-IDE-JWT 鉴权，请求体为空对象。
// status 返回 `{"checked_in":bool,"enable":bool,"credits":number}`：
// 已签到直接算完成；未启用则该账号没有签到资格；否则调 claim 领取。
//
// 签到与积分直接相关：额度耗尽的账号只要签到就能拿到积分恢复可用（上游按
// 北京时间每日 0 点重置并发放签到积分），所以这个任务对平台有实际价值。

// traeCheckinTaskCode 是签到任务在看板里的固定 code。
const traeCheckinTaskCode = "trae_checkin"

// traeCheckinStatusPath / traeCheckinClaimPath 是上游签到端点。
const (
	traeCheckinStatusPath = "/trae/api/v2/ug/checkin_credits/status"
	traeCheckinClaimPath  = "/trae/api/v2/ug/checkin_credits/claim"
)

// traeCheckinTimeout 是单次签到请求的超时。
const traeCheckinTimeout = 25 * time.Second

// traeCheckinResult 是一次签到的结果。
type traeCheckinResult struct {
	// Done 表示今日已签到（含本次刚签成功）。
	Done bool
	// Inactive 表示该账号没有签到资格（enable=false）。
	Inactive bool
	// Credit 是本次或今日已获得的积分数。
	Credit float64
	// Message 是失败原因。
	Message string
}

// traeCheckinPost 向签到端点发一次 POST（空 JSON 体）。
func traeCheckinPost(ctx context.Context, host, path, token string) (int, map[string]any, error) {
	reqCtx, cancel := context.WithTimeout(ctx, traeCheckinTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost,
		strings.TrimRight(host, "/")+path, bytes.NewReader([]byte("{}")))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Cloud-IDE-JWT "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	var body map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&body)
	return resp.StatusCode, body, nil
}

// traeCheckinOf 对一个账号执行签到。
func traeCheckinOf(ctx context.Context, account *Account) traeCheckinResult {
	if account == nil {
		return traeCheckinResult{Message: "账号为空"}
	}
	site := traeSiteForPlatform(account.Platform)
	if site == nil {
		return traeCheckinResult{Message: "不支持的平台"}
	}
	token := traeTokenOf(account.Credentials)
	if token.Access == "" {
		return traeCheckinResult{Message: "缺少登录态"}
	}
	host := strings.TrimRight(site.traeHostsFor(token.Region).AuthHost, "/")

	// 先查状态：已签到就不必再领。
	code, body, err := traeCheckinPost(ctx, host, traeCheckinStatusPath, token.Access)
	if err != nil {
		return traeCheckinResult{Message: err.Error()}
	}
	if code == http.StatusUnauthorized || code == http.StatusForbidden {
		return traeCheckinResult{Message: "登录态已失效"}
	}
	if code != http.StatusOK {
		return traeCheckinResult{Message: fmt.Sprintf("签到状态 HTTP %d", code)}
	}
	if msg := traeUpstreamErrMessage(body); msg != "" {
		return traeCheckinResult{Message: msg}
	}
	if checked, _ := body["checked_in"].(bool); checked {
		credit := traeNumberOf(body, "credits")
		return traeCheckinResult{Done: true, Credit: credit}
	}
	if enable, ok := body["enable"].(bool); ok && !enable {
		return traeCheckinResult{Inactive: true}
	}

	// 未签到：领取今日积分。
	code, body, err = traeCheckinPost(ctx, host, traeCheckinClaimPath, token.Access)
	if err != nil {
		return traeCheckinResult{Message: err.Error()}
	}
	if code == http.StatusUnauthorized || code == http.StatusForbidden {
		return traeCheckinResult{Message: "登录态已失效"}
	}
	if code != http.StatusOK {
		return traeCheckinResult{Message: fmt.Sprintf("领取 HTTP %d", code)}
	}
	if msg := traeUpstreamErrMessage(body); msg != "" {
		return traeCheckinResult{Message: msg}
	}
	credit := traeNumberOf(body, "credits")
	return traeCheckinResult{Done: true, Credit: credit}
}

// traeUpstreamErrMessage 取上游业务错误信息（code 非 0 时）。
func traeUpstreamErrMessage(body map[string]any) string {
	if body == nil {
		return ""
	}
	code := traeNumberOf(body, "code")
	if code == 0 {
		return ""
	}
	if msg, ok := body["message"].(string); ok && msg != "" {
		return msg
	}
	return fmt.Sprintf("上游错误 code=%d", int(code))
}

// traeNumberOf 取 JSON 里的数值字段。
func traeNumberOf(m map[string]any, key string) float64 {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case float64:
		return v
	case json.Number:
		f, _ := v.Float64()
		return f
	case string:
		var f float64
		_, _ = fmt.Sscanf(strings.TrimSpace(v), "%g", &f)
		return f
	}
	return 0
}

// TraeCheckinTaskOf 把签到状态转成与 WorkBuddy 同构的任务条目。
//
// 读上游状态接口，不做领取——领取由「执行任务」触发，避免看板展示时就把
// 今日积分领掉。
func TraeCheckinTaskOf(ctx context.Context, account *Account) WorkBuddyTask {
	task := WorkBuddyTask{
		Code:     traeCheckinTaskCode,
		Title:    "每日签到",
		TaskDesc: "每日签到领取 Trae 积分",
		TaskType: "daily",
		Tag:      "Trae",
	}
	if account == nil {
		task.Status = "locked"
		return task
	}
	site := traeSiteForPlatform(account.Platform)
	if site == nil {
		task.Status = "locked"
		return task
	}
	token := traeTokenOf(account.Credentials)
	if token.Access == "" {
		task.Status = "locked"
		return task
	}
	host := strings.TrimRight(site.traeHostsFor(token.Region).AuthHost, "/")
	code, body, err := traeCheckinPost(ctx, host, traeCheckinStatusPath, token.Access)
	if err != nil || code != http.StatusOK {
		task.Status = "locked"
		return task
	}
	if msg := traeUpstreamErrMessage(body); msg != "" {
		task.Status = "locked"
		return task
	}
	if enable, ok := body["enable"].(bool); ok && !enable {
		task.Status = "locked"
		return task
	}
	task.RewardCredit = traeNumberOf(body, "credits")
	if checked, _ := body["checked_in"].(bool); checked {
		task.Status = "done"
		task.HasReward = true
		return task
	}
	task.Status = "available"
	return task
}

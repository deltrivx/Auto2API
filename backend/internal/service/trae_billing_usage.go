package service

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Trae 的真实计费读取。
//
// Trae 的对话 SSE 只给 token_usage，且这个计数常常为 0；它把一次对话的
// 结算金额与真实 token 计数放在独立的计费端点里。平台原先用本地估算兜底
// （traeEstimatePromptTokens），会把整段请求体算进输入，凭空放大用量，
// 与上游实际扣的 credits 严重不符。
//
// 这里按 Magpie 的做法，在一次对话结束后用 session_id 向计费端点查询已结算
// 的用量，拿不到就重试几次（记录是异步落库的），始终拿不到才回退估算。

const (
	// traeBillingPath 是结算查询端点，挂在商业用量主机上。
	traeBillingPath = "/api/v1/commercial/get_session_usage"
	// traeBillingHostCN 是 Trae 国内版的商业用量主机。
	traeBillingHostCN = "https://api5-normal.mchost.guru"
	// traeBillingAttempts 是查询次数：记录异步落库，需要重试。
	traeBillingAttempts = 4
	// traeBillingInterval 是两次查询之间的间隔。
	traeBillingInterval = 400 * time.Millisecond
	// traeBillingTimeout 是单次查询超时。
	traeBillingTimeout = 3 * time.Second
)

// traeBillingHostFor 返回该区域计费端点的主机；国际版没有结算接口，返回空。
func traeBillingHostFor(region string) string {
	if strings.EqualFold(strings.TrimSpace(region), "intl") {
		return ""
	}
	return traeBillingHostCN
}

// traeSettledUsage 是一次对话在上游已结算的用量。
type traeSettledUsage struct {
	// Credits 是上游实际扣减的积分。
	Credits float64
	// InputTokens / OutputTokens / CacheReadTokens 是上游的真实 token 计数。
	InputTokens     int
	OutputTokens    int
	CacheReadTokens int
}

// usable 判断这次读数是否包含实际内容（空记录说明还在落库）。
func (u *traeSettledUsage) usable() bool {
	if u == nil {
		return false
	}
	return u.Credits > 0 || u.InputTokens > 0 || u.OutputTokens > 0 || u.CacheReadTokens > 0
}

// traeNumber 取出第一个可解析为数值的字段。
func traeNumber(m map[string]any, keys ...string) (float64, bool) {
	for _, k := range keys {
		v, ok := m[k]
		if !ok {
			continue
		}
		switch t := v.(type) {
		case float64:
			return t, true
		case json.Number:
			f, err := t.Float64()
			if err == nil {
				return f, true
			}
		case string:
			if f, err := strconv.ParseFloat(strings.TrimSpace(t), 64); err == nil {
				return f, true
			}
		}
	}
	return 0, false
}

// traeObject 取出第一个是对象的字段。
func traeObject(m map[string]any, keys ...string) map[string]any {
	for _, k := range keys {
		if v, ok := m[k].(map[string]any); ok {
			return v
		}
	}
	return nil
}

// parseTraeSettledUsage 解析计费端点的响应。
func parseTraeSettledUsage(payload map[string]any) *traeSettledUsage {
	if payload == nil {
		return nil
	}
	data := traeObject(payload, "data")
	if data == nil {
		data = payload
	}
	// code 非 0 表示这条记录不会被结算。
	if code, ok := traeNumber(data, "code"); ok && code != 0 {
		return nil
	}
	bill := traeObject(data, "user_usage_group_by_session", "userUsageGroupBySession")
	if bill == nil {
		bill = data
	}
	info := traeObject(bill, "extra_info", "extraInfo")
	if info == nil {
		info = map[string]any{}
	}

	out := &traeSettledUsage{}
	// credits 优先按来源分组求和，退回单字段。
	if bySource := traeObject(bill, "credits_by_source", "creditsBySource"); bySource != nil {
		sum := 0.0
		for _, v := range bySource {
			if f, ok := toFloat(v); ok {
				sum += f
			}
		}
		out.Credits = sum
	}
	if out.Credits == 0 {
		if f, ok := traeNumber(bill, "credits", "credits_amount", "creditsAmount"); ok {
			out.Credits = f
		}
	}
	if f, ok := traeNumber(info, "input_token", "inputToken"); ok {
		out.InputTokens = int(f)
	}
	if f, ok := traeNumber(info, "output_token", "outputToken"); ok {
		out.OutputTokens = int(f)
	}
	if f, ok := traeNumber(info, "cache_read_token", "cacheReadToken"); ok {
		out.CacheReadTokens = int(f)
	}
	return out
}

// toFloat 把任意 JSON 值转成 float64。
func toFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		return f, err == nil
	}
	return 0, false
}

// traeBillingBaseline 记住一次会话上一次读到的累计值。
//
// Trae 把一次会话的多个轮次记在同一条记录里，读数是累计值。本轮用量取本次读数
// 与上次读数之差，否则每轮都会把整个会话的历史用量重复记一遍。
var traeBillingBaseline = struct {
	sync.Mutex
	readings map[string]traeSettledUsage
}{readings: map[string]traeSettledUsage{}}

// traeBillingTotal 是读数的可比较总量：任何一项前进都算前进。
func traeBillingTotal(u traeSettledUsage) float64 {
	return u.Credits + float64(u.InputTokens) + float64(u.OutputTokens) + float64(u.CacheReadTokens)
}

// traeTurnShare 返回这一轮在会话累计里占的份额。
//
// 没有基线时（插件首次读到该会话）：只有当记录里恰好只有本轮自己的用量时才返回，
// 否则把它当作基线，本轮不报——避免把整段历史当成这一轮的消耗。
// 有基线时：取差值；读数回退说明换了周期，重置基线后本轮不报。
func traeTurnShare(key string, now traeSettledUsage, askedPrompt, wroteCompletion int) *traeSettledUsage {
	traeBillingBaseline.Lock()
	defer traeBillingBaseline.Unlock()
	before, had := traeBillingBaseline.readings[key]
	traeBillingBaseline.readings[key] = now

	if !had {
		// 只有本轮自己的 prompt 与 reply 时，这条记录就是本轮的。
		if askedPrompt > 0 && now.InputTokens > 0 {
			diff := now.InputTokens - askedPrompt
			if diff < 0 {
				diff = -diff
			}
			allow := askedPrompt / 50 // 2% 容差，且不少于 64 token
			if allow < 64 {
				allow = 64
			}
			if diff <= allow && (now.OutputTokens == 0 || now.OutputTokens <= wroteCompletion+64) {
				out := now
				return &out
			}
		}
		return nil
	}

	nowTotal := traeBillingTotal(now)
	beforeTotal := traeBillingTotal(before)
	if nowTotal < beforeTotal {
		// 读数回退：新的周期或重置，不是本轮的份额。
		return nil
	}
	if nowTotal == beforeTotal {
		// 记录还没写进这一轮。
		return nil
	}
	out := traeSettledUsage{
		Credits:        now.Credits - before.Credits,
		InputTokens:    now.InputTokens - before.InputTokens,
		OutputTokens:   now.OutputTokens - before.OutputTokens,
		CacheReadTokens: now.CacheReadTokens - before.CacheReadTokens,
	}
	if out.Credits < 0 {
		out.Credits = 0
	}
	if out.InputTokens < 0 {
		out.InputTokens = 0
	}
	if out.OutputTokens < 0 {
		out.OutputTokens = 0
	}
	if out.CacheReadTokens < 0 {
		out.CacheReadTokens = 0
	}
	if !out.usable() {
		return nil
	}
	return &out
}

// fetchTraeSettledUsage 向计费端点查询一次已结算用量。
func fetchTraeSettledUsage(ctx context.Context, host, token, sessionID string) (*traeSettledUsage, error) {
	if host == "" || token == "" || sessionID == "" {
		return nil, nil
	}
	endpoint := strings.TrimRight(host, "/") + traeBillingPath
	raw, err := json.Marshal(map[string]any{"session_id": sessionID})
	if err != nil {
		return nil, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, traeBillingTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Cloud-IDE-JWT "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	// 4xx 是这条记录拿不到，再问也不会结算；429/5xx 可能稍后落库。
	if resp.StatusCode >= 400 {
		if resp.StatusCode == 429 || resp.StatusCode >= 500 {
			return nil, nil
		}
		return nil, nil
	}
	var payload map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}
	return parseTraeSettledUsage(payload), nil
}

// traeSettledUsageFor 重试查询一次对话的结算用量。
//
// 记录是异步落库的，头几次可能拿到空信封；全部拿不到返回 nil，由调用方回退估算。
func traeSettledUsageFor(ctx context.Context, region, token, sessionID, baselineKey string, askedPrompt, wroteCompletion int) *traeSettledUsage {
	host := traeBillingHostFor(region)
	if host == "" {
		log.Printf("[trae-billing] region=%q 无结算端点，跳过", region)
		return nil
	}
	if token == "" || sessionID == "" {
		log.Printf("[trae-billing] 缺少参数 token=%d session=%q", len(token), sessionID)
		return nil
	}
	var last *traeSettledUsage
	for i := 0; i < traeBillingAttempts; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(traeBillingInterval):
			}
		}
		usage, err := fetchTraeSettledUsage(ctx, host, token, sessionID)
		if err != nil {
			log.Printf("[trae-billing] 第 %d 次查询失败: %v", i+1, err)
			continue
		}
		if !usage.usable() {
			log.Printf("[trae-billing] 第 %d 次记录为空，继续等待", i+1)
			continue
		}
		last = usage
		if share := traeTurnShare(baselineKey, *usage, askedPrompt, wroteCompletion); share != nil {
			log.Printf("[trae-billing] 第 %d 次命中本轮份额 credits=%.4f in=%d out=%d cache=%d（累计 credits=%.4f in=%d）",
				i+1, share.Credits, share.InputTokens, share.OutputTokens, share.CacheReadTokens,
				usage.Credits, usage.InputTokens)
			return share
		}
		log.Printf("[trae-billing] 第 %d 次读数未前进或需作基线（累计 credits=%.4f in=%d out=%d）",
			i+1, usage.Credits, usage.InputTokens, usage.OutputTokens)
	}
	if last != nil {
		log.Printf("[trae-billing] %d 次均未取得本轮份额，沿用 SSE 计量", traeBillingAttempts)
	}
	return nil
}



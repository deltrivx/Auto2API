package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// Trae 的「配额 / 限流」识别与出参。
//
// 对齐 magpie（internal/provider/trae 插件的 QUOTA = [4008, 1005, 4011]）：
// 上游把这三类归为「暂时不让用」，对 agent 一律出 429 rate_limit_error，
// 并把 Trae 的原话原样带出去（magpie 的 failure() 里 `errorResponse(429,
// site.realm+": "+message)`）。magpie 的注释还记了一条关键事实：4011 的
// 措辞虽然是 rate limit，但同一个账号、同一个 token、同一份请求头，在
// 2026-12-11 之后的 llm_utils_chat 上被 4011，而 Trae CN 客户端自己仍然
// 能用——所以它更像是「拒绝这次请求」，不是真的打满了速率。
//
// Auto2API 之前把 4011 当普通 502 failover 抛出去，客户端只看得到一个
// 「upstream error: 502」，既看不到 4011，也看不到上游原话，无法判断
// 该等额度、换出口还是停用账号。这里补成 429 + 原文 + 成因。

// traeQuotaCodes 是上游的「配额/限流」业务码，处置方式一致：短时避让。
var traeQuotaCodes = []int{4008, 1005, 4011}

// traeQuotaCode 判定业务码是否属于配额/限流。
func traeQuotaCode(code int) bool {
	for _, c := range traeQuotaCodes {
		if c == code {
			return true
		}
	}
	return false
}

// traeQuotaRealm 是错误文案里的站点前缀，与 magpie 的 site.realm 对齐。
func traeQuotaRealm(site *traeSite) string {
	if site == nil {
		return "Trae"
	}
	switch site.ID {
	case PlatformTraeCN:
		return "Trae CN"
	case PlatformTraeIntl:
		return "Trae"
	}
	if site.Name != "" {
		return site.Name
	}
	return "Trae"
}

// traeQuotaMessage 组装限流错误文案：站点 + 上游原文 + 业务码 + 成因。
//
// 上游原文必须保留（它是唯一能区分「额度用尽 / 出口被占用 / 时段风控」
// 的证据），业务码必须保留（4008 与 4011 的处置不同），成因说明让调用方
// 知道下一步该做什么。
func traeQuotaMessage(site *traeSite, code int, upstreamMsg string, host string) string {
	realm := traeQuotaRealm(site)
	detail := strings.TrimSpace(upstreamMsg)
	if detail == "" {
		detail = "上游未给出原因"
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("%s: %s", realm, detail))
	if code != 0 {
		b.WriteString(fmt.Sprintf("（code=%d", code))
		switch code {
		case traeRateLimitCode:
			b.WriteString("，上游限流：同一账号/token/请求头在同出口下被拒，账号凭据与额度通常仍然正常")
		case 4008:
			b.WriteString("，本轮配额已用尽")
		case 1005:
			b.WriteString("，当前套餐不允许这次请求")
		}
		b.WriteString("）")
	}
	if host != "" {
		b.WriteString(fmt.Sprintf("；请求 %s%s", host, traeChatPath))
	}
	b.WriteString("；可稍后重试，或换用其它账号")
	return b.String()
}

// traeQuotaFailure 把配额/限流包成可换号的 429。
//
// 与 magpie 的 errorResponse(429, ...) 对齐：状态码 429、错误类型
// rate_limit_error、消息保留上游原文。Scope 仍是账号级：换到别的账号
// 往往就能继续，所以 NextAccountAction 保持 NextAccountRetry。
func traeQuotaFailure(site *traeSite, code int, upstreamMsg, host string) error {
	msg := traeQuotaMessage(site, code, upstreamMsg, host)
	raw, _ := json.Marshal(map[string]any{
		"error": map[string]any{
			"message": msg,
			"type":    "rate_limit_error",
			"code":    "trae_quota_limited",
		},
	})
	return &UpstreamFailoverError{
		StatusCode:        http.StatusTooManyRequests,
		ClientStatusCode:  http.StatusTooManyRequests,
		ResponseBody:      raw,
		Scope:             GatewayFailureScopeAccount,
		NextAccountAction: NextAccountRetry,
		ClientMessage:     msg,
	}
}

// traeBusinessCodeFailure 处理 SSE 顶层的业务错误帧（{"code":4011,...}）。
//
// 分流规则：
//   - 配额/限流（4008/1005/4011）：标记账号短时避让，回 429。
//   - 登录态失效（1001/401/20101）：回登录失效，让上层重新授权。
//   - 其它：按账号级 failover 处理，文案带 code 与原文。
func (s *OpenAIGatewayService) traeBusinessCodeFailure(
	ctx context.Context,
	site *traeSite,
	account *Account,
	code int,
	msg string,
) error {
	host := ""
	if site != nil {
		host = strings.TrimRight(site.ModelHost, "/")
	}
	if traeQuotaCode(code) {
		markTraeRateLimited(ctx, s.accountRepo, account, code, msg)
		return traeQuotaFailure(site, code, msg, host)
	}
	if code == 1001 || code == 20101 || code == 401 {
		return errTraeSignInLapsed
	}
	return traeFailoverError(traeQuotaMessage(site, code, msg, host))
}

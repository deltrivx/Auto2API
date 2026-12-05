package service

import (
	"encoding/json"
	"net/http"
	"strings"
)

// Trae 的「模型不可用」识别。
//
// 上游对某个账号不给某个模型时，会回「the model X is not available to this
// account」这类文案。这不是账号级故障：换号也拿不到这个模型，把它包成
// failover 会让网关把池子里每个账号都试一遍，最后回一个含糊的 502。
// 这里识别出来，交给网关直接回 model_not_found。

// traeModelUnavailableError 判定上游报错是否「这个账号拿不到这个模型」。
func traeModelUnavailableError(msg string) bool {
	s := strings.ToLower(strings.TrimSpace(msg))
	if s == "" {
		return false
	}
	// 上游的措辞：the model xxx is not available to this account /
	// model xxx is not available / 该模型不可用 / 模型不可用。
	if strings.Contains(s, "not available") && strings.Contains(s, "model") {
		return true
	}
	if strings.Contains(s, "model") && (strings.Contains(s, "不可用") || strings.Contains(s, "无权限")) {
		return true
	}
	if strings.Contains(s, "模型") && (strings.Contains(s, "不可用") || strings.Contains(s, "无权限")) {
		return true
	}
	return false
}

// traeModelUnavailableFailure 把「模型不可用」包成不换号的错误。
//
// 作用域设为请求级、动作设为终止，让网关直接把 404 model_not_found 回给
// 客户端，而不是把池子里的账号逐个重试一遍。
func traeModelUnavailableFailure(msg string) error {
	raw, _ := json.Marshal(map[string]any{
		"error": map[string]any{
			"message": msg,
			"type":    "model_not_found",
			"code":    "model_not_available",
		},
	})
	return &UpstreamFailoverError{
		StatusCode:        http.StatusNotFound,
		ResponseBody:      raw,
		Scope:             GatewayFailureScopeRequest,
		NextAccountAction: NextAccountStop,
		ClientMessage:     msg,
	}
}

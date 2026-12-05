package service

import (
	"bufio"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// WorkBuddy「实际能用」的探测。
//
// 与 Trae 同构：WorkBuddy 的 /v3/config 给的是「该账号当前可用的全部模型」，
// 但账号能不能真正调通还要看凭据——实测 token 签发方与站点不匹配时（CodeBuddy
// 签发的 token 当 WorkBuddy 用），APISIX 网关会在到达业务前直接回 401，模型
// 列表却照样拉得到。这类模型放进模型广场只会让用户点到必然失败的模型。
//
// 因此这里对 WorkBuddy 也做真实调用探测，连续失败达阈值才隐藏。

const (
	// workBuddyProbeTimeout 是单个模型探测的超时。
	workBuddyProbeTimeout = 25 * time.Second
	// workBuddyProbeMaxModels 是单轮探测的模型数上限，避免把额度打光。
	workBuddyProbeMaxModels = 60
)

// workBuddyProbeResult 是一次探测的结论。
type workBuddyProbeResult struct {
	OK      bool
	Reason  string
	// CredentialIssue 为 true 表示这是凭据问题（401/403），不是模型不可用。
	CredentialIssue bool
}

// probeWorkBuddyModel 对一个模型发一次最小请求，判断当前能否调用。
func (s *AccountTestService) probeWorkBuddyModel(ctx context.Context, account *Account, model string) workBuddyProbeResult {
	if account == nil {
		return workBuddyProbeResult{Reason: "账号为空"}
	}
	site := workBuddySiteForPlatform(account.Platform)
	if site == nil {
		return workBuddyProbeResult{Reason: "不支持的平台"}
	}
	token := account.workBuddyTokenOf()
	if token.Access == "" {
		return workBuddyProbeResult{Reason: "缺少登录态", CredentialIssue: true}
	}

	body, err := json.Marshal(map[string]any{
		"model":    model,
		"messages": []map[string]any{{"role": "user", "content": "hi"}},
		"stream":   true,
		"max_tokens": 1,
	})
	if err != nil {
		return workBuddyProbeResult{Reason: err.Error()}
	}

	probeCtx, cancel := context.WithTimeout(ctx, workBuddyProbeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodPost,
		site.workBuddyAPIBase()+"/chat/completions", strings.NewReader(string(body)))
	if err != nil {
		return workBuddyProbeResult{Reason: err.Error()}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	workBuddySign(req.Header, site, token, account.workBuddyUIDOf(), account.workBuddyEnterpriseIDOf())
	workBuddyChatHeaders(req.Header, site)
	applyWorkBuddyFingerprintHeaders(account, req.Header)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return workBuddyProbeResult{Reason: err.Error()}
	}
	defer func() { _ = resp.Body.Close() }()

	// 401/403 是凭据问题：token 签发方与站点不匹配、token 失效等。
	// 这类问题与模型无关，但账号整体不可用，同样不该把模型留在广场上。
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return workBuddyProbeResult{
			Reason:          "登录态异常",
			CredentialIssue: true,
		}
	}
	if resp.StatusCode != http.StatusOK {
		buf := make([]byte, 512)
		n, _ := resp.Body.Read(buf)
		return workBuddyProbeResult{Reason: strings.TrimSpace(string(buf[:n]))}
	}

	// 200 是 SSE：读到出现正文才算真能出内容。上游对拿不到模型的账号也会回 200
	// 但正文为空。
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		raw := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if raw == "" || raw == "[DONE]" {
			continue
		}
		var ev map[string]any
		if json.Unmarshal([]byte(raw), &ev) != nil {
			continue
		}
		if errObj, ok := ev["error"].(map[string]any); ok {
			msg, _ := errObj["message"].(string)
			return workBuddyProbeResult{Reason: msg}
		}
		if choices, ok := ev["choices"].([]any); ok && len(choices) > 0 {
			return workBuddyProbeResult{OK: true}
		}
	}
	return workBuddyProbeResult{Reason: "上游未返回任何内容"}
}

// ProbeWorkBuddyChannelModels 探测某渠道下每个模型的实际可用性。
//
// 判定口径与 Trae 一致：任一账号探测成功即视为渠道可用；连续失败达阈值才隐藏。
// 凭据问题（401/403）会让该账号所有模型都探测失败，此时换账号继续尝试。
func (s *AccountTestService) ProbeWorkBuddyChannelModels(ctx context.Context, platform string, accounts []Account, models []string) {
	if len(accounts) == 0 || len(models) == 0 {
		return
	}
	usable := make([]Account, 0, len(accounts))
	for i := range accounts {
		if accounts[i].Status == StatusActive && accounts[i].Schedulable {
			usable = append(usable, accounts[i])
		}
	}
	if len(usable) == 0 {
		return
	}
	if len(models) > workBuddyProbeMaxModels {
		models = models[:workBuddyProbeMaxModels]
	}

	for _, m := range models {
		select {
		case <-ctx.Done():
			return
		default:
		}
		ok := false
		lastErr := ""
		credOnly := true
		for i := range usable {
			r := s.probeWorkBuddyModel(ctx, &usable[i], m)
			if r.OK {
				ok = true
				break
			}
			lastErr = r.Reason
			if !r.CredentialIssue {
				credOnly = false
			}
		}
		if ok {
			recordTraeProbeSuccess(platform, m)
			continue
		}
		if lastErr == "" {
			lastErr = "无可用账号"
		}
		// 全部账号都因凭据失败（401/403）时，这是**账号问题**不是模型问题：
		// 账号重新授权后模型就恢复可用。此时不把模型标记为不可用，否则一个渠道
		// 的账号集体掉线会让该渠道的模型从广场上全部消失（实测 25 个账号的
		// model_mapping 被清空）。凭据问题由账号健康检查与刷新机制处理。
		if credOnly {
			slog.Info("workbuddy_probe_all_credentials_failed",
				"platform", platform, "model", m, "reason", lastErr)
			continue
		}
		if !recordTraeProbeFailure(platform, m, lastErr) {
			slog.Info("workbuddy_model_marked_unavailable",
				"platform", platform, "model", m, "reason", lastErr)
		}
	}
}

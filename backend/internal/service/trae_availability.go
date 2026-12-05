package service

import (
	"bufio"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"time"
)

// Trae「实际能用」的探测与可用性判定。
//
// 上游目录（batch_get_detail_param）只说明「支持哪些模型」，不带可用性标记：
// 实测 `is_invisible_to_user` 与实际能否调用并不对应——glm-5.4 在目录里
// invisible=false 却一律 502，DeepSeek-V4-Flash invisible=true 却能正常返回。
// 所以「当前实际能用」只能靠真实调用探测。
//
// 三个概念在这里分开：
//   · 上游支持的全部模型 —— 目录原样返回（「同步上游支持的模型」）
//   · 当前实际能用的模型 —— 探测通过的集合（「同步最新支持模型」、模型广场）
//   · 连续失败才隐藏 —— 避免上游瞬时抖动让模型在广场上反复出现/消失

const (
	// traeProbeFailThreshold 是判定不可用需要连续失败的次数。
	traeProbeFailThreshold = 2
	// traeProbeTimeout 是单个模型探测的超时。
	traeProbeTimeout = 25 * time.Second
	// traeProbeMaxModels 是单轮探测的模型数上限，避免把额度打光。
	traeProbeMaxModels = 120
)

// TraeModelAvailability 是一个模型在某渠道上的可用性状态。
type TraeModelAvailability struct {
	Model           string
	Available       bool
	ConsecutiveFails int
	LastProbedAt    time.Time
	LastError       string
}

// traeAvailabilityStore 记录各渠道模型的实际可用性。
//
// 可用性按 platform+model 存：同一渠道的账号能力应当一致，渠道级状态即可。
var traeAvailability = struct {
	mu    sync.RWMutex
	items map[string]*TraeModelAvailability
}{items: make(map[string]*TraeModelAvailability, 128)}

func traeAvailKey(platform, model string) string {
	return lowerASCII(platform) + "|" + lowerASCII(model)
}

// recordSuccess 记一次探测成功：可用性置真，连续失败清零。
func recordTraeProbeSuccess(platform, model string) {
	traeAvailability.mu.Lock()
	defer traeAvailability.mu.Unlock()
	k := traeAvailKey(platform, model)
	it := traeAvailability.items[k]
	if it == nil {
		it = &TraeModelAvailability{Model: model}
		traeAvailability.items[k] = it
	}
	it.Available = true
	it.ConsecutiveFails = 0
	it.LastProbedAt = time.Now()
	it.LastError = ""
}

// recordFailure 记一次探测失败：连续失败达到阈值才置为不可用。
//
// 单次失败可能只是上游瞬时抖动，直接隐藏会让模型在广场上反复出现/消失。
// 但从未成功过的模型（首次探测就失败）立即不可用——没有「曾经可用」的前提。
func recordTraeProbeFailure(platform, model, errMsg string) bool {
	traeAvailability.mu.Lock()
	defer traeAvailability.mu.Unlock()
	k := traeAvailKey(platform, model)
	it := traeAvailability.items[k]
	if it == nil {
		it = &TraeModelAvailability{Model: model}
		traeAvailability.items[k] = it
	}
	it.ConsecutiveFails++
	it.LastProbedAt = time.Now()
	it.LastError = errMsg
	if it.ConsecutiveFails >= traeProbeFailThreshold || !it.Available {
		it.Available = false
	}
	return it.Available
}

// TraeModelAvailabilityOf 返回某渠道的可用性快照（键为小写模型名）。
//
// 只返回探测过的模型；调用方据此判断「未探测过」与「探测过且可用」。
func TraeModelAvailabilityOf(account *Account) map[string]bool {
	if account == nil {
		return nil
	}
	platform := lowerASCII(account.Platform)
	traeAvailability.mu.RLock()
	defer traeAvailability.mu.RUnlock()
	out := make(map[string]bool, len(traeAvailability.items))
	for k, it := range traeAvailability.items {
		if i := indexByte(k, '|'); i >= 0 && k[:i] == platform {
			out[k[i+1:]] = it.Available
		}
	}
	return out
}

// TraeModelAvailable 查询某模型当前是否可用。未知（未探测过）视为可用。
func TraeModelAvailable(platform, model string) bool {
	traeAvailability.mu.RLock()
	defer traeAvailability.mu.RUnlock()
	it, ok := traeAvailability.items[traeAvailKey(platform, model)]
	if !ok {
		return true
	}
	return it.Available
}

// TraeModelProbed 判断某模型是否探测过。
func TraeModelProbed(platform, model string) bool {
	traeAvailability.mu.RLock()
	defer traeAvailability.mu.RUnlock()
	_, ok := traeAvailability.items[traeAvailKey(platform, model)]
	return ok
}

// indexByte 与 strings.IndexByte 等价，避免为一个小工具引入额外依赖。
func indexByte(s string, c byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == c {
			return i
		}
	}
	return -1
}

// lowerASCII 是 strings.ToLower 的简化版，模型名与平台名都是 ASCII。
func lowerASCII(s string) string {
	b := []byte(s)
	for i := range b {
		if b[i] >= 'A' && b[i] <= 'Z' {
			b[i] += 'a' - 'A'
		}
	}
	return string(b)
}

// probeTraeModel 对一个模型发一次最小请求，判断它当前能否调用。
//
// 用 max_tokens=1 把探测自身的额度消耗压到最低。只要上游回 200 就算可用；
// 401/403 属于凭据问题，不计入模型不可用（调用方会换账号再试）。
func (s *AccountTestService) probeTraeModel(ctx context.Context, account *Account, model string) (bool, string) {
	if account == nil {
		return false, "账号为空"
	}
	site := traeSiteForPlatform(account.Platform)
	if site == nil {
		return false, "不支持的平台"
	}
	token := traeTokenOf(account.Credentials)
	if token.Access == "" {
		return false, "缺少登录态"
	}
	function := traeFunctionOf(account.Credentials, model)
	if function == "" {
		function = traeChatFunctions[0]
	}
	// 复用转发链路的 payload 构造：messages 必须经 convertTraeMessages 转换
	// （上游要 []*LLMRawMessageContent，传字符串会回 4001），字段名是 model_name
	// 而非 model_dev_name，且 stream 必须为 true（llm_utils_chat 只有 SSE 形态）。
	// 手写 payload 会让所有模型都被上游拒掉，误判成不可用。
	body := []byte(`{"messages":[{"role":"user","content":"hi"}],"max_tokens":1}`)
	payload, err := buildTraeChatPayload(account, body, model, traeDevModelNameOf(account.Credentials, model), function)
	if err != nil {
		return false, err.Error()
	}
	probeCtx, cancel := context.WithTimeout(ctx, traeProbeTimeout)
	defer cancel()
	resp, err := traeChatUpstream(probeCtx, site, token, payload)
	if err != nil {
		return false, err.Error()
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return false, "登录态异常"
	}
	if resp.StatusCode != 200 {
		buf := make([]byte, 512)
		n, _ := resp.Body.Read(buf)
		snippet := string(buf[:n])
		if traeModelUnavailableError(snippet) {
			return false, "模型不可用"
		}
		return false, snippet
	}
	// 200 是 SSE 流：读到出现正文事件才算真能出内容。上游对拿不到模型的账号
	// 也会回 200，但正文为空（实测「上游未返回任何内容」）。
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || !strings.HasPrefix(line, "data:") {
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
		// 出现错误事件：区分「模型不可用」与其他错误。
		if errMsg := traeEventError(ev); errMsg != "" {
			if traeModelUnavailableError(errMsg) {
				return false, "模型不可用"
			}
			return false, errMsg
		}
		// 有正文或推理内容即视为可用。
		if traeDeltaText(ev) != "" {
			return true, ""
		}
	}
	return false, "上游未返回任何内容"
}

// ProbeTraeChannelModels 探测某渠道下每个模型的实际可用性。
//
// 判定口径：**任一账号探测成功即视为该渠道可用**——渠道内账号能力应当一致，
// 单个账号凭据失效不该让模型从广场上消失。连续失败达到阈值才隐藏。
func (s *AccountTestService) ProbeTraeChannelModels(ctx context.Context, platform string, accounts []Account, models []string) {
	if len(accounts) == 0 || len(models) == 0 {
		return
	}
	// 挑出可调度的账号，探测只在这些账号上做。
	usable := make([]Account, 0, len(accounts))
	for i := range accounts {
		if accounts[i].Status == StatusActive && accounts[i].Schedulable {
			usable = append(usable, accounts[i])
		}
	}
	if len(usable) == 0 {
		return
	}
	if len(models) > traeProbeMaxModels {
		models = models[:traeProbeMaxModels]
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
			success, errMsg := s.probeTraeModel(ctx, &usable[i], m)
			if success {
				ok = true
				break
			}
			lastErr = errMsg
			// 登录态异常属于账号问题，不是模型不可用。
			if errMsg != "登录态异常" && errMsg != "缺少登录态" {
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
		// 全部账号都因凭据失败时，这是账号问题不是模型问题：账号重新授权后模型
		// 就恢复可用。此时不标记模型不可用，否则渠道账号集体掉线会让模型从广场
		// 上全部消失。凭据问题由账号健康检查与刷新机制处理。
		if credOnly {
			slog.Info("trae_probe_all_credentials_failed",
				"platform", platform, "model", m, "reason", lastErr)
			continue
		}
		if !recordTraeProbeFailure(platform, m, lastErr) {
			slog.Info("trae_model_marked_unavailable",
				"platform", platform, "model", m, "reason", lastErr)
		}
	}
}

// TraeAvailableModels 在目录范围内过滤出当前实际可用的模型。
func TraeAvailableModels(platform string, catalog []string) []string {
	out := make([]string, 0, len(catalog))
	for _, m := range catalog {
		// 未探测过的模型保留：避免新模型上线后要等一轮探测才可见。
		if !TraeModelProbed(platform, m) || TraeModelAvailable(platform, m) {
			out = append(out, m)
		}
	}
	return out
}


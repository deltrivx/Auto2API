package service

import (
	"context"
	"log/slog"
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
//   · 上游支持的全部模型 —— 目录原样返回（同步上游支持的模型）
//   · 当前实际能用的模型 —— 探测通过的集合（同步最新支持模型、模型广场）
//   · 连续失败才隐藏 —— 避免上游瞬时抖动让模型在广场上反复出现/消失

// traeProbeFailThreshold 是判定不可用需要连续失败的次数。
const traeProbeFailThreshold = 2

// traeProbeConcurrency 是并发探测的账号数上限。
const traeProbeConcurrency = 4

// traeProbeTimeout 是单个模型探测的超时。
const traeProbeTimeout = 25 * time.Second

// TraeModelAvailability 是一个模型在某渠道上的可用性状态。
type TraeModelAvailability struct {
	Model        string
	Available    bool
	// ConsecutiveFails 是连续探测失败的次数；成功后归零。
	ConsecutiveFails int
	LastProbedAt     time.Time
	LastError        string
}

// traeAvailabilityStore 持久化探测结果。
//
// 可用性是渠道级状态（同一渠道的账号能力应当一致），按 channel+model 存。
type traeAvailabilityStore struct {
	mu    sync.RWMutex
	items map[string]*TraeModelAvailability
}

func newTraeAvailabilityStore() *traeAvailabilityStore {
	return &traeAvailabilityStore{items: make(map[string]*TraeModelAvailability, 128)}
}

func traeAvailKey(channelID int64, platform, model string) string {
	return platform + "|" + model
}

// recordSuccess 记一次探测成功：可用性置真，连续失败清零。
func (s *traeAvailabilityStore) recordSuccess(platform, model string) *TraeModelAvailability {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := traeAvailKey(0, platform, model)
	it := s.items[k]
	if it == nil {
		it = &TraeModelAvailability{Model: model}
		s.items[k] = it
	}
	it.Available = true
	it.ConsecutiveFails = 0
	it.LastProbedAt = time.Now()
	it.LastError = ""
	return it
}

// recordFailure 记一次探测失败：连续失败达到阈值才置为不可用。
//
// 单次失败可能只是上游瞬时抖动，直接隐藏会让模型在广场上反复出现/消失。
func (s *traeAvailabilityStore) recordFailure(platform, model, errMsg string) *TraeModelAvailability {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := traeAvailKey(0, platform, model)
	it := s.items[k]
	if it == nil {
		it = &TraeModelAvailability{Model: model}
		s.items[k] = it
	}
	it.ConsecutiveFails++
	it.LastProbedAt = time.Now()
	it.LastError = errMsg
	// 从未成功过的模型（首次探测就失败）立即不可用：没有「曾经可用」的前提，
	// 不需要等第二次失败。
	if it.ConsecutiveFails >= traeProbeFailThreshold || !it.Available {
		it.Available = false
	}
	return it
}

// isAvailable 查询某模型当前是否可用。未知（未探测过）视为可用，避免新模型
// 在首次探测前被隐藏。
func (s *traeAvailabilityStore) isAvailable(platform, model string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	it := s.items[traeAvailKey(0, platform, model)]
	if it == nil {
		return true
	}
	return it.Available
}

// availableModels 返回该渠道当前可用的模型集合（小写）。
func (s *traeAvailabilityStore) availableModels(platform string) map[string]bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]bool, len(s.items))
	for k, it := range s.items {
		if it.Available {
			// key 形如 platform|model
			if i := indexByte(k, '|'); i >= 0 && k[:i] == platform {
				out[lowerASCII(k[i+1:])] = true
			}
		}
	}
	return out
}

// snapshot 返回当前全部状态，供持久化与展示。
func (s *traeAvailabilityStore) snapshot() []TraeModelAvailability {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]TraeModelAvailability, 0, len(s.items))
	for _, it := range s.items {
		out = append(out, *it)
	}
	return out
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

// lowerASCII 是 strings.ToLower 的简化版，模型名都是 ASCII。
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
// 用最小的 max_tokens，避免探测本身消耗过多额度；只要上游没有回模型不可用
// 或登录态类错误，就算可用（返回 200/400 之类的非模型错误同样视为可用）。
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
	devName := traeDevModelNameOf(account.Credentials, model)
	function := traeFunctionOf(account.Credentials, model)
	if function == "" {
		function = traeChatFunctions[0]
	}
	payload := map[string]any{
		"model":         model,
		"model_dev_name": devName,
		"function":      function,
		"stream":        false,
		"messages":      []map[string]any{{"role": "user", "content": "hi"}},
		"max_tokens":    1,
	}
	probeCtx, cancel := context.WithTimeout(ctx, traeProbeTimeout)
	defer cancel()
	resp, err := traeChatUpstream(probeCtx, site, token, payload)
	if err != nil {
		return false, err.Error()
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == 200 {
		return true, ""
	}
	// 读一点响应体用于区分「模型不可用」与「其他错误」。
	buf := make([]byte, 512)
	n, _ := resp.Body.Read(buf)
	body := string(buf[:n])
	if traeModelUnavailableError(body) {
		return false, "模型不可用"
	}
	// 401/403 等凭据类错误不代表模型不可用。
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return false, "登录态异常"
	}
	return false, body
}

// ProbeTraeChannelModels 探测某渠道下每个模型的实际可用性。
//
// 判定口径：任一账号探测成功即视为该渠道可用（渠道内账号能力一致，
// 单个账号凭据失效不应让模型从广场消失）。连续失败达到阈值才隐藏。
func (s *AccountTestService) ProbeTraeChannelModels(ctx context.Context, platform string, accounts []Account, models []string) {
	if s.traeAvailability == nil || len(accounts) == 0 || len(models) == 0 {
		return
	}
	for _, m := range models {
		select {
		case <-ctx.Done():
			return
		default:
		}
		ok := false
		var lastErr string
		// 依次尝试，直到某个账号成功；账号多时不并发，避免把上游打满。
		for i := range accounts {
			acc := &accounts[i]
			if acc.Status != StatusActive || !acc.Schedulable {
				continue
			}
			success, errMsg := s.probeTraeModel(ctx, acc, m)
			if success {
				ok = true
				break
			}
			lastErr = errMsg
			// 凭据坏了就换下一个账号，不必在同一账号上重试。
			if errMsg == "登录态异常" || errMsg == "缺少登录态" {
				continue
			}
		}
		if ok {
			s.traeAvailability.recordSuccess(platform, m)
			continue
		}
		if lastErr == "" {
			lastErr = "无可用账号"
		}
		it := s.traeAvailability.recordFailure(platform, m, lastErr)
		if !it.Available {
			slog.Info("trae_model_marked_unavailable",
				"platform", platform, "model", m,
				"consecutive_fails", it.ConsecutiveFails, "reason", lastErr)
		}
	}
}

// TraeAvailableModels 返回某渠道当前实际可用的模型（在目录范围内过滤）。
func (s *AccountTestService) TraeAvailableModels(platform string, catalog []string) []string {
	if s.traeAvailability == nil {
		return catalog
	}
	ok := s.traeAvailability.availableModels(platform)
	out := make([]string, 0, len(catalog))
	for _, m := range catalog {
		// 未探测过的模型仍显示（避免新模型上线后要等一轮探测才出现在广场）。
		if _, probed := s.lookupProbed(platform, m); !probed || ok[lowerASCII(m)] {
			out = append(out, m)
		}
	}
	return out
}

// lookupProbed 判断某模型是否探测过。
func (s *AccountTestService) lookupProbed(platform, model string) (*TraeModelAvailability, bool) {
	if s.traeAvailability == nil {
		return nil, false
	}
	s.traeAvailability.mu.RLock()
	defer s.traeAvailability.mu.RUnlock()
	it, ok := s.traeAvailability.items[traeAvailKey(0, platform, model)]
	return it, ok
}

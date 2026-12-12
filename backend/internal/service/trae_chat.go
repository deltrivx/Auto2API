package service

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"log"
	"os"
	"sort"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// Trae 的对话转发。
//
// Trae 不用 OpenAI 协议：请求发到 IDE 的 /api/agent/v3/llm_utils_chat，回答是
// 它自己的 SSE 事件（output / token_usage / done / error）。这里做两件事：
//  1. 把 OpenAI 的 messages 组装成 Trae 的请求体（含 function 选择与回退）；
//  2. 把 Trae 的 SSE 翻回 OpenAI 的 delta 流，并在结束时给出 usage。
//
// function 回退：Trae 的每个 function 只服务一部分模型（chat_v3 是经典 IDE 的，
// solo_* 是 SOLO 的）。上游回 4001 / 4023 / 1005 时按顺序换下一个，直到有一个
// 接住；全都不行才把最后一次的错误交出去。

const traeChatPath = "/api/agent/v3/llm_utils_chat"

// traeChatFunctionFallbackCodes 是「换一个 function 再试」的业务码。
var traeChatFunctionFallbackCodes = map[int]bool{4001: true, 4023: true, 1005: true}

// buildTraeChatPayload 组装一次对话请求。
//
// session_id 以账号设备为盐、按对话首条用户消息派生：同一会话的后续轮次
// （工具结果回传、重试）保持同一个 id，不同账号之间不会撞。
func buildTraeChatPayload(account *Account, body []byte, model, modelName, function string) (map[string]any, error) {
	if account == nil {
		return nil, fmt.Errorf("trae: 账号为空")
	}
	messages := gjson.GetBytes(body, "messages").Value()
	if messages == nil {
		return nil, fmt.Errorf("trae: 请求缺少 messages")
	}
	payload := map[string]any{
		"messages":    convertTraeMessages(messages),
		"config_name": model,
		"model":       model,
		"function":    function,
		// stream 必须显式为 true：Trae 的 llm_utils_chat 只有 SSE 形态，
		// 缺这个字段时上游仍返回 SSE，但正文事件为空（实测 content 恒为空）。
		// magpie 的 chatBody 同样固定写 true。
		"stream":     true,
		"request_id": traeSessionID(account, string(body)+"|"+fmt.Sprintf("%d", time.Now().UnixNano())),
		"session_id": traeSessionID(account, string(body)),
	}
	// model_name 必须是 model_detail_list 里的 __dev 型号，否则上游报
	// 「failed to get app config: record not found」并返回空正文。
	if modelName != "" {
		payload["model_name"] = modelName
	}
	if effort := strings.TrimSpace(gjson.GetBytes(body, "reasoning_effort").String()); effort != "" {
		payload["reasoning_effort"] = traeReasoningEffort(effort)
	}
	if v := gjson.GetBytes(body, "max_tokens"); v.Exists() {
		payload["max_tokens"] = v.Int()
	}
	applyTraeTools(body, payload)
	return payload, nil
}

// applyTraeTools 把 OpenAI 的 tools 转成 Trae 的写法。
//
// Trae 认的是 {type:function, function:{name, description, parameters}}
// 且 parameters 必须是「JSON 字符串」而不是对象（照插件实测）。
// tool_choice 只接受 auto/none/required 或具体函数名。
func applyTraeTools(body []byte, payload map[string]any) {
	tools := gjson.GetBytes(body, "tools")
	if !tools.Exists() || !tools.IsArray() || len(tools.Array()) == 0 {
		return
	}
	choice := strings.TrimSpace(gjson.GetBytes(body, "tool_choice").String())
	if choice == "none" {
		return
	}
	list := make([]map[string]any, 0, len(tools.Array()))
	for _, t := range tools.Array() {
		fn := t.Get("function")
		name := strings.TrimSpace(fn.Get("name").String())
		if name == "" {
			continue
		}
		params := fn.Get("parameters")
		raw := "{}"
		if params.Exists() && params.Raw != "" {
			raw = params.Raw
		}
		list = append(list, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        name,
				"description": fn.Get("description").String(),
				"parameters":  raw,
			},
		})
	}
	if len(list) == 0 {
		return
	}
	payload["tools"] = list

	tc := gjson.GetBytes(body, "tool_choice")
	if tc.Exists() {
		switch tc.Type {
		case gjson.String:
			payload["tool_choice"] = tc.String()
		case gjson.JSON:
			if name := strings.TrimSpace(tc.Get("function.name").String()); name != "" {
				payload["tool_choice"] = name
			}
		}
	}
	if v := gjson.GetBytes(body, "parallel_tool_calls"); v.Exists() {
		payload["parallel_tool_calls"] = v.Bool()
	}
}

// convertTraeMessages 把 OpenAI 的 content 转成 Trae 的 [{type:text,text}] 形状。
func convertTraeMessages(raw any) []map[string]any {
	items, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		msg, ok := item.(map[string]any)
		if !ok {
			continue
		}
		role, _ := msg["role"].(string)
		if role == "" {
			role = "user"
		}
		text := ""
		switch content := msg["content"].(type) {
		case string:
			text = content
		case []any:
			var b strings.Builder
			for _, part := range content {
				if pm, ok := part.(map[string]any); ok {
					if t, ok := pm["text"].(string); ok {
						b.WriteString(t)
					}
				}
			}
			text = b.String()
		}
		// 回放历史里的工具调用：Trae 认它自己的轮次形状
		// （assistant 带 tool_calls，function_call 里 name + arguments 字符串）。
		// 丢掉这些会让多轮工具对话在第二轮断掉。
		if role == "assistant" {
			if calls := traeAssistantCalls(msg); len(calls) > 0 {
				turn := map[string]any{"role": "assistant", "tool_calls": calls}
				if text != "" {
					turn["content"] = []map[string]any{{"type": "text", "text": text}}
				}
				out = append(out, turn)
				continue
			}
		}
		if role == "tool" {
			id := strings.TrimSpace(traeAnyString(msg["tool_call_id"]))
			if id == "" {
				id = strings.TrimSpace(traeAnyString(msg["tool_use_id"]))
			}
			if id != "" {
				if text == "" {
					// Trae 拒绝空结果的工具轮次（4027：调用读作未应答）
					text = "(no output)"
				}
				out = append(out, map[string]any{
					"role":         "tool",
					"tool_call_id": id,
					"content":      []map[string]any{{"type": "text", "text": text}},
				})
				continue
			}
		}
		out = append(out, map[string]any{
			"role":    role,
			"content": []map[string]any{{"type": "text", "text": text}},
		})
	}
	return out
}



// traeAnyString 把任意值宽松转成字符串（数字/字符串都接受）。
func traeAnyString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case json.Number:
		return t.String()
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return fmt.Sprint(t)
	}
}


// traeToolCall 是上游事件里的一条工具调用（增量）。
type traeToolCall struct {
	ID        string
	Index     int
	Name      string
	Arguments string
}

// traeToolCallFromAny 从多种可能的形状里读出一条调用。
//
// Trae 的事件没有稳定 schema：有的放在 tool_calls 数组里（OpenAI 形状，
// function 或 function_call 两种键），有的直接给 tool_name / params。
// 与插件 nativeCall 一样逐项兜底，避免换一版上游就静默丢掉工具调用。
func traeToolCallFromAny(raw any, fallbackIndex int) (traeToolCall, bool) {
	item, ok := raw.(map[string]any)
	if !ok {
		return traeToolCall{}, false
	}
	id := strings.TrimSpace(traeAnyString(item["id"]))
	if id == "" {
		id = strings.TrimSpace(traeAnyString(item["tool_call_id"]))
	}
	index := fallbackIndex
	if v, ok := item["index"].(float64); ok {
		index = int(v)
	}
	var fn map[string]any
	for _, key := range []string{"function", "function_call"} {
		if m, ok := item[key].(map[string]any); ok {
			fn = m
			break
		}
	}
	name := ""
	if fn != nil {
		name = strings.TrimSpace(traeAnyString(fn["name"]))
	}
	if name == "" {
		name = strings.TrimSpace(traeAnyString(item["tool_name"]))
	}
	args := ""
	for _, src := range []map[string]any{fn, item} {
		if src == nil {
			continue
		}
		for _, key := range []string{"arguments", "args", "params", "input", "parameters"} {
			if v, ok := src[key]; ok && v != nil {
				if str, ok := v.(string); ok {
					args = str
				} else if b, err := json.Marshal(v); err == nil {
					args = string(b)
				}
				if args != "" {
					break
				}
			}
		}
		if args != "" {
			break
		}
	}
	if name == "" && id == "" && args == "" {
		return traeToolCall{}, false
	}
	// 不要在这里补 "{}"：参数可能分多帧到达，先塞默认值会被拼进真实参数前面
	// （实测得到 {"city":"成都"} 之前多了个 {}）。空参数在 list() 里统一补。
	return traeToolCall{ID: id, Index: index, Name: name, Arguments: args}, true
}

// traeToolCallsFromEvent 从一帧事件里取出工具调用。
func traeToolCallsFromEvent(event map[string]any) []traeToolCall {
	containers := []map[string]any{event}
	for _, key := range []string{"delta", "data", "message", "output"} {
		if m, ok := event[key].(map[string]any); ok {
			containers = append(containers, m)
		}
	}
	out := make([]traeToolCall, 0, 2)
	for _, c := range containers {
		raw, ok := c["tool_calls"]
		if !ok {
			// 单条形式：function_call 直接挂在容器上
			if _, has := c["function_call"]; has {
				raw = []any{c}
			} else if _, has := c["tool_name"]; has {
				raw = []any{c}
			} else {
				continue
			}
		}
		list, ok := raw.([]any)
		if !ok {
			list = []any{raw}
		}
		for i, item := range list {
			if call, ok := traeToolCallFromAny(item, i); ok {
				out = append(out, call)
			}
		}
	}
	return out
}

// traeToolCallState 是一条工具调用在累积中的状态。
type traeToolCallState struct {
	ID        string
	Index     int
	Name      string
	Arguments string
	// realID 表示 ID 来自上游，而不是本地合成的 call_N。
	realID bool
	// nameEmitted 表示 function.name 已经下发给流式客户端。
	// 名字可能在参数之后的帧才到达，不能只按 emitted 计数判断。
	nameEmitted bool
	emitted     int
}

// traeToolCallSet 按 id/index 归并同一个调用的多次增量。
type traeToolCallSet struct {
	calls map[string]*traeToolCallState
	order []string
	seq   int
}

func (s *traeToolCallSet) seen(id string) bool {
	_, ok := s.calls[id]
	return ok
}

// merge 把一个事件里的增量并入，并返回需要下发给客户端的 delta 片段。
//
// 归并键不能只用 id：Trae 的首帧带 id+name，后续参数帧往往不带 id，
// 只按 id 归并会拆成两个调用（有名字的无参数、有参数的无名字），
// 非流式响应因此把 arguments 丢成 "{}"，流式客户端也拿不到完整调用。
// 这里先按 id 匹配，再按 index 匹配，最后才新建。
func (s *traeToolCallSet) merge(in []traeToolCall) []map[string]any {
	parts := make([]map[string]any, 0, len(in))
	for _, c := range in {
		st := s.find(c)
		if st == nil {
			key := ""
			switch {
			case c.ID != "":
				key = "id-" + c.ID
			default:
				key = fmt.Sprintf("idx-%d", c.Index)
			}
			if _, exists := s.calls[key]; exists {
				// 同 id 但尚无状态时不应发生；兜底用序号避免覆盖。
				key = fmt.Sprintf("%s#%d", key, len(s.order))
			}
			st = &traeToolCallState{ID: c.ID, Index: c.Index, realID: c.ID != ""}
			if st.ID == "" {
				s.seq++
				st.ID = fmt.Sprintf("call_%d", s.seq)
			}
			s.calls[key] = st
			s.order = append(s.order, key)
		}
		if c.ID != "" && !st.realID {
			st.ID = c.ID
			st.realID = true
		}
		if c.Name != "" && st.Name == "" {
			st.Name = c.Name
		}
		// 参数有两种上游形态：整段重发（新一轮以已累积内容为前缀）和
		// 纯增量分片（每帧只带新增片段，与已累积内容无前缀关系）。
		// 后者不能当成“参数被替换”，否则每来一片就把前面的内容清空，
		// 最终只剩最后一帧（实测 Trae 国际版得到 "}"）。
		delta := ""
		switch {
		case c.Arguments == "":
		case st.Arguments == "":
			delta = c.Arguments
		case strings.HasPrefix(c.Arguments, st.Arguments):
			delta = c.Arguments[len(st.Arguments):]
		default:
			delta = c.Arguments
		}
		st.Arguments += delta
		if st.Name == "" && delta == "" {
			continue
		}
		fn := map[string]any{"arguments": delta}
		if st.Name != "" && !st.nameEmitted {
			fn["name"] = st.Name
			st.nameEmitted = true
		}
		item := map[string]any{
			"index":    st.Index,
			"function": fn,
		}
		if st.emitted == 0 {
			item["id"] = st.ID
			item["type"] = "function"
		}
		st.emitted++
		parts = append(parts, item)
	}
	return parts
}

// find 按 id 或 index 找到已存在的调用状态。
func (s *traeToolCallSet) find(c traeToolCall) *traeToolCallState {
	if c.ID != "" {
		for _, key := range s.order {
			if st := s.calls[key]; st != nil && st.ID == c.ID && st.realID {
				return st
			}
		}
	}
	for _, key := range s.order {
		if st := s.calls[key]; st != nil && st.Index == c.Index {
			return st
		}
	}
	return nil
}

// list 返回累积完成的完整调用列表（非流式响应使用）。
func (s *traeToolCallSet) list() []map[string]any {
	out := make([]map[string]any, 0, len(s.order))
	for _, key := range s.order {
		st := s.calls[key]
		if st == nil || st.Name == "" {
			continue
		}
		args := st.Arguments
		if strings.TrimSpace(args) == "" {
			args = "{}"
		}
		out = append(out, map[string]any{
			"id":   st.ID,
			"type": "function",
			"function": map[string]any{
				"name":      st.Name,
				"arguments": args,
			},
		})
	}
	return out
}

// traeAssistantCalls 取出一条 assistant 消息里的工具调用，转成 Trae 的形状。
func traeAssistantCalls(msg map[string]any) []map[string]any {
	raw, ok := msg["tool_calls"].([]any)
	if !ok || len(raw) == 0 {
		return nil
	}
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		call, ok := item.(map[string]any)
		if !ok {
			continue
		}
		fn, _ := call["function"].(map[string]any)
		name := strings.TrimSpace(traeAnyString(fn["name"]))
		if name == "" {
			continue
		}
		args := traeAnyString(fn["arguments"])
		if strings.TrimSpace(args) == "" {
			args = "{}"
		}
		id := strings.TrimSpace(traeAnyString(call["id"]))
		if id == "" {
			id = fmt.Sprintf("call_%d", len(out)+1)
		}
		out = append(out, map[string]any{
			"id":   id,
			"type": "function",
			"function_call": map[string]any{
				"name":      name,
				"arguments": args,
			},
		})
	}
	return out
}

// traeReasoningEffort 把网关档位映射成 Trae 的档位名。
func traeReasoningEffort(effort string) string {
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "low":
		return "light"
	case "medium":
		return "medium"
	case "high":
		return "high"
	case "xhigh", "max":
		return "extra_high"
	default:
		return effort
	}
}

// traeSessionID 派生稳定的会话 id（账号盐 + 内容哈希）。
func traeSessionID(account *Account, seed string) string {
	salt := ""
	if account != nil {
		salt = traeStringValue(account.Credentials, "machine_id")
	}
	sum := sha256.Sum256([]byte(salt + "|" + seed))
	return hex.EncodeToString(sum[:16])
}

// traeChatUpstream 发一次对话请求，返回原始响应。
func traeChatUpstream(ctx context.Context, site *traeSite, token traeToken, payload map[string]any) (*http.Response, error) {
	hosts := site.traeHostsFor(token.Region)
	endpoint := strings.TrimRight(hosts.ModelHost, "/") + traeChatPath
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	applyTraeHeaders(req.Header, site, token)
	req.Header.Set("Accept", "text/event-stream")
	client := &http.Client{Timeout: 0}
	return client.Do(req)
}

// forwardTraeChatCompletions 是 Trae 的转发入口：组装、回退、翻译、回写客户端。
func (s *OpenAIGatewayService) forwardTraeChatCompletions(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	body []byte,
	originalModel, billingModel, upstreamModel string,
	clientStream bool,
	startTime time.Time,
) (*OpenAIForwardResult, error) {
	site := traeSiteForPlatform(account.Platform)
	if site == nil {
		return nil, fmt.Errorf("trae: 不支持的平台 %q", account.Platform)
	}
	token := traeTokenOf(account.Credentials)
	if token.Access == "" {
		return nil, fmt.Errorf("trae: 账号缺少登录态，请重新授权")
	}

	var (
		resp     *http.Response
		lastErr  error
		function string
	)
	// 模型归属的 function 优先：上游对「只在 solo_agent 下存在的模型」
	// 用 chat_v3 发会直接回 400（param is invalid），而该码不在回退列表里。
	candidates := traeChatFunctions
	if own := traeFunctionOf(account.Credentials, upstreamModel); own != "" {
		ordered := make([]string, 0, len(traeChatFunctions)+1)
		ordered = append(ordered, own)
		for _, fn := range traeChatFunctions {
			if fn != own {
				ordered = append(ordered, fn)
			}
		}
		candidates = ordered
	}
	devName := traeDevModelNameOf(account.Credentials, upstreamModel)
	for _, candidate := range candidates {
		payload, err := buildTraeChatPayload(account, body, upstreamModel, devName, candidate)
		if err != nil {
			return nil, err
		}
		upstream, err := traeChatUpstream(ctx, site, token, payload)
		if err != nil {
			return nil, err
		}
		if upstream.StatusCode == http.StatusOK {
			resp, function = upstream, candidate
			break
		}
		rawErr, _ := io.ReadAll(io.LimitReader(upstream.Body, 8<<10))
		_ = upstream.Body.Close()
		code := traeUpstreamCode(rawErr)
		if traeChatFunctionFallbackCodes[code] {
			lastErr = fmt.Errorf("trae: function %s 拒绝(%d): %s", candidate, code, traeTrimBody(rawErr))
			continue
		}
		if code == 1001 || code == 20101 || upstream.StatusCode == http.StatusUnauthorized {
			return nil, errTraeSignInLapsed
		}
		if msg := traeTrimBody(rawErr); traeModelUnavailableError(msg) {
			return nil, traeModelUnavailableFailure(msg)
		}
		// 上游也会用 HTTP 429 / 403 + rate limit 文案表达限流（magpie 的
		// failure() 正是这么兜的）。这类是账号级现象：标短时避让、回 429，
		// 并把上游原话带出去，而不是抛一个看不出原因的 502。
		detail := traeTrimBody(rawErr)
		if upstream.StatusCode == http.StatusTooManyRequests ||
			traeQuotaCode(code) ||
			(upstream.StatusCode == http.StatusForbidden && traeRateLimitedError(detail)) {
			markTraeRateLimited(ctx, s.accountRepo, account, code, detail)
			return nil, traeQuotaFailure(site, code, detail, strings.TrimRight(site.ModelHost, "/"))
		}
		return nil, fmt.Errorf("trae: 上游 HTTP %d（模型 %s，function %s，%s%s）: %s",
			upstream.StatusCode, upstreamModel, candidate, site.ModelHost, traeChatPath, detail)
	}
	if resp == nil {
		if lastErr == nil {
			lastErr = fmt.Errorf("trae: 上游拒绝了这次请求（模型 %s，function %s，%s%s）",
				upstreamModel, function, site.ModelHost, traeChatPath)
		}
		return nil, lastErr
	}
	defer func() { _ = resp.Body.Close() }()

	usage := &OpenAIUsage{}
	finishReason := "stop"

	if clientStream {
		c.Writer.Header().Set("Content-Type", "text/event-stream")
		c.Writer.Header().Set("Cache-Control", "no-cache")
		c.Writer.Header().Set("Connection", "keep-alive")
		c.Writer.WriteHeader(http.StatusOK)
	}

	var content strings.Builder
	var reasoning strings.Builder
	toolCalls := &traeToolCallSet{calls: map[string]*traeToolCallState{}}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64<<10), 4<<20)
	// SSE 的 event 名是独立一行（`event: error`），不在 data 的 JSON 里。
	// 不读它就无法识别上游的错误事件，失败会被当成"空回复"静默跳过。
	currentEvent := ""
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			currentEvent = ""
			continue
		}
		if strings.HasPrefix(line, "event:") {
			currentEvent = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		}
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var event map[string]any
		if err := json.Unmarshal([]byte(payload), &event); err != nil {
			continue
		}
		// 把 SSE 的 event 名注入事件对象，供 traeEventError / traeUsageFromEvent 判定。
		if currentEvent != "" {
			if _, has := event["event"]; !has {
				event["event"] = currentEvent
			}
		}
		// TEMP-DEBUG: 抓上游事件原始结构，定位 content 为空的原因。
		if os.Getenv("TRAE_DEBUG_EVENTS") == "1" {
			if b, err := json.Marshal(event); err == nil {
				log.Printf("[trae-debug] %s", string(b[:min(len(b), 600)]))
			}
		}
		// 工具调用帧不一定属于「正文事件」，必须在正文过滤之前取，
		// 否则它们会被当成无关事件跳过，客户端永远拿不到 tool_calls。
		if calls := traeToolCallsFromEvent(event); len(calls) > 0 {
			if clientStream {
				for _, delta := range toolCalls.merge(calls) {
					writeTraeChunk(c, originalModel, map[string]any{"tool_calls": []map[string]any{delta}}, nil, "")
				}
			} else {
				toolCalls.merge(calls)
			}
			if finishReason == "stop" || finishReason == "" {
				finishReason = "tool_calls"
			}
		}

		// 只处理正文类事件，与 magpie 的 ANSWER 集合一致。
		// 不加这层过滤会把 error / usage / done 等事件里的同名字段当正文取出来。
		if !traeIsAnswerEvent(event) {
			// 仍要读取 usage 与结束原因，只是不产正文。
			if used := traeUsageFromEvent(event); used != nil {
				usage = used
			}
			if reason := traeFinishReason(event); reason != "" {
				finishReason = reason
			}
			// 配额/限流写在 SSE 顶层的业务码里（4008/1005/4011），必须先按码分流：
			// 4011 若走到下面的通用 failover，客户端只会看到一个 502，既没有码也没有
			// 上游原话。magpie 对这三个码统一出 429 rate_limit_error 并保留原文。
			if code, msg := traeStreamBusinessError(event); code != 0 {
				return nil, s.traeBusinessCodeFailure(ctx, site, account, code, msg)
			}
			if errMsg := traeEventError(event); errMsg != "" {
				// 这个账号拿不到这个模型：换号也拿不到，直接回 model_not_found。
				if traeModelUnavailableError(errMsg) {
					return nil, traeModelUnavailableFailure(errMsg)
				}
				// 触发用量限制：短时避让，让其他账号先服务，到点自动恢复。
				// 这不是额度耗尽——账号 available 仍有余额，凌晨就恢复。
				if traeRateLimitedError(errMsg) {
					markTraeRateLimited(ctx, s.accountRepo, account, 0, errMsg)
					return nil, traeQuotaFailure(site, 0, errMsg, strings.TrimRight(site.ModelHost, "/"))
				}
				// 额度耗尽 / 风控 / 登录态失效都是账号级问题，换号通常能继续；
				// 交给网关 failover，避免把 502 直接抛给客户端。
				return nil, traeFailoverError(errMsg)
			}
			continue
		}
		if txt := traeDeltaText(event); txt != "" {
			content.WriteString(txt)
			if clientStream {
				writeTraeChunk(c, originalModel, map[string]any{"content": txt}, nil, "")
			}
		}
		if txt := traeDeltaReasoning(event); txt != "" {
			reasoning.WriteString(txt)
			if clientStream {
				writeTraeChunk(c, originalModel, map[string]any{"reasoning_content": txt}, nil, "")
			}
		}
		if used := traeUsageFromEvent(event); used != nil {
			usage = used
		}
		if reason := traeFinishReason(event); reason != "" {
			finishReason = reason
		}
		// 正文事件里也可能夹带业务错误帧，同样按码分流（4008/1005/4011 → 429）。
		if code, msg := traeStreamBusinessError(event); code != 0 {
			return nil, s.traeBusinessCodeFailure(ctx, site, account, code, msg)
		}
		if errMsg := traeEventError(event); errMsg != "" {
			if traeRateLimitedError(errMsg) {
				markTraeRateLimited(ctx, s.accountRepo, account, 0, errMsg)
				return nil, traeQuotaFailure(site, 0, errMsg, strings.TrimRight(site.ModelHost, "/"))
			}
			// 额度耗尽 / 风控 / 登录态失效都是账号级问题，换号通常能继续；
			// 交给网关 failover，避免把 502 直接抛给客户端。
			return nil, traeFailoverError(errMsg)
		}
	}

	// Trae 把一次会话的多个轮次记在同一条记录里：SSE 的 token_usage 与计费端点的
	// 读数都是会话累计值，直接采信会把整段历史每轮重复记一遍（单次请求被记成
	// 24 万 token）。这里改向计费端点按 session_id 读取累计读数，再减去上一次
	// 读数得到本轮份额；拿不到份额时才沿用 SSE 计量，SSE 也是 0 才回退本地估算。
	{
		sid := traeSessionID(account, string(body))
		asked := usage.InputTokens
		wrote := usage.OutputTokens
		if asked == 0 {
			asked = traeEstimatePromptTokens(body)
		}
		if wrote == 0 {
			wrote = traeEstimateTokens(content.String()) + traeEstimateTokens(reasoning.String())
		}
		if settled := traeSettledUsageFor(ctx, token.Region, token.Access, sid,
			traeStringValue(account.Credentials, "uid")+"|"+sid, asked, wrote); settled != nil {
			usage.InputTokens = settled.InputTokens
			usage.OutputTokens = settled.OutputTokens
			usage.CacheReadInputTokens = settled.CacheReadTokens
			// 上游本轮真实扣减的积分，直接作为出账依据。
			usage.UpstreamCredits = settled.Credits
			// 缓存读取不重复计入输入，与 OpenAI 口径一致。
			if usage.InputTokens > usage.CacheReadInputTokens {
				usage.InputTokens -= usage.CacheReadInputTokens
			} else {
				usage.InputTokens = 0
			}
		} else if usage.InputTokens == 0 && usage.OutputTokens == 0 {
			usage.InputTokens = asked
			usage.OutputTokens = wrote
		}
	}

	if content.Len() == 0 && reasoning.Len() == 0 && len(toolCalls.list()) == 0 {
		// 上游 200 但没有任何正文/推理/工具调用，多为 free 额度耗尽或账号被限；
		// 换号重试，全部失败再由 handler 统一回错误。
		return nil, traeFailoverError("上游未返回任何内容（账号额度可能已耗尽）")
	}

	if !clientStream {
		if calls := toolCalls.list(); len(calls) > 0 {
			finishReason = "tool_calls"
			c.JSON(http.StatusOK, gin.H{
				"id":      "chatcmpl-trae",
				"object":  "chat.completion",
				"created": time.Now().Unix(),
				"model":   originalModel,
				"choices": []any{gin.H{
					"index":         0,
					"finish_reason": finishReason,
					"message": gin.H{
						"role":              "assistant",
						"content":           strings.TrimSpace(content.String()),
						"reasoning_content": strings.TrimSpace(reasoning.String()),
						"tool_calls":        calls,
					},
				}},
				"usage": gin.H{
					"prompt_tokens":     usage.InputTokens,
					"completion_tokens": usage.OutputTokens,
					"total_tokens":      usage.InputTokens + usage.OutputTokens,
				},
			})
			return &OpenAIForwardResult{
				RequestID:       "trae-" + function,
				ResponseID:      "chatcmpl-trae",
				UpstreamHeaders: resp.Header,
				Usage:           *usage,
				Model:           originalModel,
				BillingModel:    billingModel,
				UpstreamModel:   upstreamModel,
			}, nil
		}
	}

	if clientStream {
		writeTraeChunk(c, originalModel, map[string]any{}, nil, finishReason)
		final := gin.H{
			"id":      "chatcmpl-trae",
			"object":  "chat.completion.chunk",
			"created": time.Now().Unix(),
			"model":   originalModel,
			"choices": []any{},
			"usage": gin.H{
				"prompt_tokens":     usage.InputTokens,
				"completion_tokens": usage.OutputTokens,
				"total_tokens":      usage.InputTokens + usage.OutputTokens,
			},
		}
		if raw, err := json.Marshal(final); err == nil {
			fmt.Fprintf(c.Writer, "data: %s\n\n", raw)
		}
		fmt.Fprint(c.Writer, "data: [DONE]\n\n")
		if flusher, ok := c.Writer.(http.Flusher); ok {
			flusher.Flush()
		}
	} else {
		c.JSON(http.StatusOK, gin.H{
			"id":      "chatcmpl-trae",
			"object":  "chat.completion",
			"created": time.Now().Unix(),
			"model":   originalModel,
			"choices": []any{gin.H{
				"index":         0,
				"finish_reason": finishReason,
				"message": gin.H{
					"role":              "assistant",
					"content":           content.String(),
					"reasoning_content": strings.TrimSpace(reasoning.String()),
				},
			}},
			"usage": gin.H{
				"prompt_tokens":     usage.InputTokens,
				"completion_tokens": usage.OutputTokens,
				"total_tokens":      usage.InputTokens + usage.OutputTokens,
			},
		})
	}

	return &OpenAIForwardResult{
		RequestID:       "trae-" + function,
		ResponseID:      "chatcmpl-trae",
		UpstreamHeaders: resp.Header,
		Usage:           *usage,
		Model:           originalModel,
		BillingModel:    billingModel,
		UpstreamModel:   upstreamModel,
	}, nil
}

// writeTraeChunk 写一个 OpenAI SSE chunk。
func writeTraeChunk(c *gin.Context, model string, delta map[string]any, _ any, finishReason string) {
	choice := gin.H{"index": 0, "delta": delta, "finish_reason": nil}
	if finishReason != "" {
		choice["finish_reason"] = finishReason
	}
	chunk := gin.H{
		"id":      "chatcmpl-trae",
		"object":  "chat.completion.chunk",
		"created": time.Now().Unix(),
		"model":   model,
		"choices": []any{choice},
	}
	if raw, err := json.Marshal(chunk); err == nil {
		fmt.Fprintf(c.Writer, "data: %s\n\n", raw)
		if flusher, ok := c.Writer.(http.Flusher); ok {
			flusher.Flush()
		}
	}
}

// ---------- Trae SSE 事件解析 ----------

// traeAnswerEvents 是会产生正文的事件名集合，与 magpie 的 ANSWER 完全一致。
//
// 事件名为空也算正文事件：部分上游版本不发 type 字段，正文直接放在顶层。
var traeAnswerEvents = map[string]struct{}{
	"": {}, "output": {}, "message": {}, "delta": {}, "content": {},
	"text": {}, "answer": {}, "chunk": {}, "output_delta": {}, "message_delta": {},
}

// traeIsAnswerEvent 判断事件是否属于正文类。
func traeIsAnswerEvent(event map[string]any) bool {
	name := traeEventName(event)
	_, ok := traeAnswerEvents[name]
	return ok
}

// traeEventName 归一化事件名，对齐 magpie 的 eventName()：
// 驼峰转下划线、非字母数字转下划线、转小写、去首尾下划线。
func traeEventName(event map[string]any) string {
	raw, _ := event["type"].(string)
	if raw == "" {
		raw, _ = event["event"].(string)
	}
	if raw == "" {
		return ""
	}
	var b strings.Builder
	prevLowerOrDigit := false
	for _, r := range raw {
		switch {
		case r >= 'a' && r <= 'z':
			b.WriteRune(r)
			prevLowerOrDigit = true
		case r >= 'A' && r <= 'Z':
			if prevLowerOrDigit {
				b.WriteRune('_')
			}
			b.WriteRune(r - 'A' + 'a')
			prevLowerOrDigit = false
		case r >= '0' && r <= '9':
			b.WriteRune(r)
			prevLowerOrDigit = true
		default:
			b.WriteRune('_')
			prevLowerOrDigit = false
		}
	}
	return strings.Trim(b.String(), "_")
}

// traeDeltaText 取事件里的正文增量。
// traeDeltaText 取事件里的正文增量。
//
// 取值顺序严格对齐 magpie trae_index.mjs 的 parts()：
//
//	d.response (string)
//	> d.content (string)
//	> d.delta.content (string)
//	> d.delta (string 本身)
//
// 最后一条最容易漏：上游在某些事件里把 delta 直接发成字符串，
// 而结构体断言会把它挡掉，表现就是"回复为空"。
func traeDeltaText(event map[string]any) string {
	if v, ok := event["response"].(string); ok && v != "" {
		return v
	}
	if v, ok := event["content"].(string); ok && v != "" {
		return v
	}
	if delta, ok := event["delta"].(map[string]any); ok {
		if v, ok := delta["content"].(string); ok {
			return v
		}
	}
	// delta 本身是字符串的情况。
	if v, ok := event["delta"].(string); ok && v != "" {
		return v
	}
	// 兼容 message 包裹（magpie 没有，但部分上游版本会这样发）。
	if message, ok := event["message"].(map[string]any); ok {
		if v, ok := message["content"].(string); ok {
			return v
		}
	}
	return ""
}

// traeDeltaReasoning 取事件里的思考增量。
// traeDeltaReasoning 取事件里的思考增量。
//
// 对齐 magpie：按 reasoning_content > reasoning > delta.reasoning_content > delta.reasoning
// 的顺序取第一个非空值——空串不算答案，要继续往后找。
func traeDeltaReasoning(event map[string]any) string {
	candidates := []any{event["reasoning_content"], event["reasoning"]}
	if delta, ok := event["delta"].(map[string]any); ok {
		candidates = append(candidates, delta["reasoning_content"], delta["reasoning"])
	}
	for _, c := range candidates {
		if v, ok := c.(string); ok && v != "" {
			return v
		}
	}
	return ""
}

// traeUsageFromEvent 把 token_usage 事件转成网关的 usage。
func traeUsageFromEvent(event map[string]any) *OpenAIUsage {
	kind := firstNonEmpty(
		traeStringValue(event, "type", "event"),
	)
	if kind != "token_usage" && event["token_usage"] == nil && event["usage"] == nil {
		return nil
	}
	source, ok := event["token_usage"].(map[string]any)
	if !ok {
		source, ok = event["usage"].(map[string]any)
	}
	if !ok {
		source = event
	}
	usage := &OpenAIUsage{
		InputTokens:              int(traeNumberValue(source, "input_tokens", "prompt_tokens")),
		OutputTokens:             int(traeNumberValue(source, "output_tokens", "completion_tokens")),
		CacheReadInputTokens:     int(traeNumberValue(source, "cache_read_input_tokens", "prompt_cache_hit_tokens", "cached_tokens")),
		CacheCreationInputTokens: int(traeNumberValue(source, "cache_creation_input_tokens")),
	}
	if usage.InputTokens == 0 && usage.OutputTokens == 0 {
		return nil
	}
	return usage
}

// traeFinishReason 取结束原因。
func traeFinishReason(event map[string]any) string {
	kind := traeStringValue(event, "type", "event")
	if kind != "done" && event["finish_reason"] == nil {
		return ""
	}
	reason := traeStringValue(event, "finish_reason")
	switch reason {
	case "", "stop":
		return "stop"
	case "length", "max_tokens":
		return "length"
	default:
		return reason
	}
}

// traeRateLimitCode 是 Trae 上游的限流业务码。
//
// 上游把限流写在 HTTP 200 的 SSE 流里：{"code":4011,"message":"...rate limit..."}，
// 既没有 error 字段也不是正文事件。只按正文过滤会把它当成「未返回内容」，
// 从而把凭据与额度都正常的账号误判成不可用。
const traeRateLimitCode = 4011

// traeRateLimitError 统一构造限流错误，保留上游原文。
//
// 4011 至少有三种成因：账号本轮额度用尽、出口 IP 被同机其它客户端占用、
// 以及上游对该账号的时段性风控。三者处置方式不同（等额度 / 换出口 / 停用账号），
// 只报一个 4011 无法区分，所以原文必须带出来。
// traeStreamBusinessError 识别 SSE 顶层业务错误帧，返回 (code, message)。
// 非错误帧返回 (0, "")。
func traeStreamBusinessError(event map[string]any) (int, string) {
	if event == nil {
		return 0, ""
	}
	code := 0
	switch v := event["code"].(type) {
	case float64:
		code = int(v)
	case int:
		code = v
	case int64:
		code = int(v)
	case json.Number:
		if n, err := v.Int64(); err == nil {
			code = int(n)
		}
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			code = n
		}
	}
	if code == 0 || code == 200 {
		return 0, ""
	}
	msg := traeStringValue(event, "message", "msg")
	if msg == "" {
		msg = fmt.Sprintf("上游业务错误 code=%d", code)
	}
	return code, msg
}

// traeEventError 取错误事件。
func traeEventError(event map[string]any) string {
	// 上游把限流/风控写在 HTTP 200 流的顶层 code 里（如 {"code":4011}），
	// 这类帧没有 error 字段。不在这里识别，转发链路会当成「无内容」静默返回空答复，
	// 测试连接会误报「额度已耗尽」。识别后按账号级错误处理，网关可换账号重试。
	if code, msg := traeStreamBusinessError(event); code != 0 {
		return fmt.Sprintf("%s（code=%d）", msg, code)
	}
	kind := traeStringValue(event, "type", "event")
	if kind != "error" && event["error"] == nil {
		return ""
	}
	if msg, ok := event["error"].(string); ok {
		return msg
	}
	if m, ok := event["error"].(map[string]any); ok {
		if msg := traeStringValue(m, "message", "msg"); msg != "" {
			return msg
		}
	}
	return firstNonEmpty(traeStringValue(event, "message", "msg"), "未知错误")
}

// traeFailoverError 把 Trae 上游错误包成可切换账号的 failover 错误。
// Trae 的报错（额度耗尽、请求被限制、登录态异常）都属账号级问题，
// 返回普通 error 会让网关在第一个账号上就终止，错误率被放大。
func traeFailoverError(msg string) error {
	body, _ := json.Marshal(map[string]string{"error": msg})
	return &UpstreamFailoverError{
		StatusCode:        http.StatusBadGateway,
		ResponseBody:      body,
		Scope:             GatewayFailureScopeAccount,
		NextAccountAction: NextAccountRetry,
		ClientMessage:     msg,
	}
}

// testTraeAccountConnection 是账号「连接测试」的 Trae 实现。
//
// 走真实对话链路（llm_utils_chat + function 回退），把上游回答作为测试内容回显；
// 不复用 OpenAI 兼容测试，那条路径会索要 API Key（Trae 是 OAuth 账号）。
func (s *AccountTestService) testTraeAccountConnection(c *gin.Context, account *Account, modelID, prompt string) error {
	site := traeSiteForPlatform(account.Platform)
	if site == nil {
		return s.sendErrorAndEnd(c, "Trae 平台配置缺失")
	}
	token := traeTokenOf(account.Credentials)
	if token.Access == "" {
		return s.sendErrorAndEnd(c, "账号缺少登录态，请重新授权")
	}
	if strings.TrimSpace(prompt) == "" {
		prompt = "hi"
	}
	model := strings.TrimSpace(modelID)
	if model == "" {
		model = firstTraeModelID(account)
	}
	if model == "" {
		return s.sendErrorAndEnd(c, "没有可用模型，请先同步模型目录")
	}

	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Accel-Buffering", "no")
	c.Writer.Flush()

	// 先跑一轮真实对话。上游 4011 限流是账号级/时段性的（同机其它客户端占用
	// 限流额度时也会出现），此时账号本身正常，等一会儿再试一次往往就能出正文，
	// 直接判失败会把可用账号误标成不可用。
	rateLimited, err := s.traeTestChatOnce(c, account, site, token, model, prompt)
	if rateLimited {
		time.Sleep(1500 * time.Millisecond)
		rateLimited, err = s.traeTestChatOnce(c, account, site, token, model, prompt)
	}
	if rateLimited {
		// 与 magpie 对齐：限流不是账号故障，只做短时避让，不写错误状态。
		// 文案必须保留上游原话与业务码，否则运维无法区分「配额用尽（4008）」
		// 「套餐不允许（1005）」和「同一出口被限流（4011）」。
		detail := "上游限流：本次请求被上游拒绝"
		if err != nil && strings.TrimSpace(err.Error()) != "" {
			detail = err.Error()
		}
		markTraeRateLimited(c.Request.Context(), s.accountRepo, account, 0, detail)
		return s.sendErrorAndEnd(c, detail+"；账号凭据与额度完好，本次仅被上游限流，已短时移出调度池，稍后自动恢复")
	}
	if err != nil {
		return s.sendErrorAndEnd(c, err.Error())
	}
	return nil
}

// traeTestChatOnce 跑一轮测试对话：按候选模型回退，任一候选产出正文即成功。
// rateLimited 表示本轮因上游限流失败，调用方可据此重试。
func (s *AccountTestService) traeTestChatOnce(c *gin.Context, account *Account, site *traeSite, token traeToken, model, prompt string) (bool, error) {
	var lastErr error
	rateLimited := false
	// 映射里的第一个模型经常是 auto / 自动路由模型（如 Doubao-Seed-Evolving-auto），
	// IDE 协议下上游只返回 reasoning 或空正文。只测这一个模型会把额度正常的账号
	// 误判成「额度耗尽」，因此按候选序列回退。
	for _, candidate := range traeTestModelCandidates(account, model) {
		body, err := json.Marshal(map[string]any{
			"messages": []map[string]any{{"role": "user", "content": prompt}},
			"model":    candidate,
		})
		if err != nil {
			return false, fmt.Errorf("构造测试请求失败: %w", err)
		}
		s.sendEvent(c, TestEvent{Type: "test_start", Model: candidate})
		abortModel := ""
		for _, function := range traeChatFunctions {
			devName := traeDevModelNameOf(account.Credentials, candidate)
			payload, buildErr := buildTraeChatPayload(account, body, candidate, devName, function)
			if buildErr != nil {
				return false, buildErr
			}
			resp, callErr := traeChatUpstream(c.Request.Context(), site, token, payload)
			if callErr != nil {
				return false, callErr
			}
			if resp.StatusCode != http.StatusOK {
				raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
				_ = resp.Body.Close()
				code := traeUpstreamCode(raw)
				detail := traeTrimBody(raw)
				// 上游也会用 HTTP 429 / 403 + rate limit 文案表达同一件事
				// （magpie 的 failure() 正是这么兜的）。这类必须按限流处置，
				// 否则会被当成账号故障，测试结论与真实可用性相反。
				if resp.StatusCode == http.StatusTooManyRequests ||
					traeQuotaCode(code) ||
					(resp.StatusCode == http.StatusForbidden && traeRateLimitedError(detail)) {
					return true, fmt.Errorf("%s", traeQuotaMessage(
						site, code, detail, strings.TrimRight(site.ModelHost, "/")))
				}
				lastErr = fmt.Errorf("上游 HTTP %d: %s（模型 %s，function %s，%s%s）",
					resp.StatusCode, detail, candidate, function, site.ModelHost, traeChatPath)
				if traeChatFunctionFallbackCodes[code] {
					continue
				}
				return false, lastErr
			}

			var content strings.Builder
			limited := false
			scanner := bufio.NewScanner(resp.Body)
			scanner.Buffer(make([]byte, 0, 64<<10), 4<<20)
			for scanner.Scan() {
				line := strings.TrimSpace(scanner.Text())
				if !strings.HasPrefix(line, "data:") {
					continue
				}
				payloadText := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
				if payloadText == "" || payloadText == "[DONE]" {
					continue
				}
				var event map[string]any
				if err := json.Unmarshal([]byte(payloadText), &event); err != nil {
					continue
				}
				// 限流/业务错误写在顶层 code 里，既不是 error 字段也不是正文事件；
				// 不单独识别就会落到「未返回正文」的误判文案上。
				if code, msg := traeStreamBusinessError(event); code != 0 {
					// 配额/限流与模型、function 都无关，换候选没有意义：
					// 直接标记短时避让，并把码与上游原话原样带出去（对齐 magpie）。
					if traeQuotaCode(code) {
						limited = true
						rateLimited = true
						lastErr = fmt.Errorf("%s", traeQuotaMessage(
							site, code, msg, strings.TrimRight(site.ModelHost, "/")))
						break
					}
					_ = resp.Body.Close()
					if code == 1001 || code == 20101 || code == 401 {
						return false, errTraeSignInLapsed
					}
					return false, fmt.Errorf("上游业务错误 code=%d: %s", code, msg)
				}
				if msg := traeEventError(event); msg != "" {
					_ = resp.Body.Close()
					// 带上模型与 function：同一句上游文案在不同模型上的处置不同
					// （模型不可用 → 换模型；账号被限 → 换账号），不标出来就没法判断。
					return false, fmt.Errorf("%s（模型 %s，function %s，%s%s）",
						msg, candidate, function, site.ModelHost, traeChatPath)
				}
				// 与转发链路一致：先判是否为正文事件。不加这层过滤会把 error /
				// usage / done 等事件里的同名字段当正文取出来，导致账号明明可用
				// （网关调用 200）却被判成「上游未返回文本内容」。
				if !traeIsAnswerEvent(event) {
					continue
				}
				if text := traeDeltaText(event); text != "" {
					content.WriteString(text)
					s.sendEvent(c, TestEvent{Type: "content", Text: text})
				}
			}
			_ = resp.Body.Close()
			if limited {
				abortModel = "rate_limited"
				break
			}
			if strings.TrimSpace(content.String()) == "" {
				// 该模型在 IDE 协议下没有正文：auto/路由模型常常如此，也可能额度真的
				// 耗尽。记录原因后换下一个候选模型，全部候选都空才判定不可用。
				lastErr = fmt.Errorf("模型 %s 未返回正文（可能不支持该协议或额度已耗尽）", candidate)
				abortModel = "no_content"
				break
			}
			s.sendEvent(c, TestEvent{Type: "test_complete", Success: true})
			return false, nil
		}
		if abortModel == "rate_limited" {
			// 限流与模型无关，换模型没有意义，交给调用方等一会儿重试。
			break
		}
	}
	if lastErr == nil {
		// 走到这里说明候选模型与 function 全部没给出正文，也没给出具体错误：
		// 把尝试范围标出来，否则这句兜底文案无法定位问题。
		lastErr = fmt.Errorf("上游拒绝了这次请求（已试模型 %s，function %s，%s%s）",
			strings.Join(traeTestModelCandidates(account, model), "/"),
			strings.Join(traeChatFunctions, "/"), site.ModelHost, traeChatPath)
	}
	return rateLimited, lastErr
}

// traeTestModelCandidates 返回测试连接依次尝试的模型序列：优先非 auto / 路由模型，
// 再退回首选模型与其它的 auto 模型，最多 3 个，保证顺序稳定。
func traeTestModelCandidates(account *Account, preferred string) []string {
    preferred = strings.TrimSpace(preferred)
    candidates := make([]string, 0, 3)
    seen := make(map[string]struct{}, 4)
    add := func(id string) {
        id = strings.TrimSpace(id)
        if id == "" || len(candidates) >= 3 {
            return
        }
        if _, ok := seen[id]; ok {
            return
        }
        seen[id] = struct{}{}
        candidates = append(candidates, id)
    }
    keys := make([]string, 0, 8)
    if account != nil {
        for k := range account.GetModelMapping() {
            keys = append(keys, k)
        }
    }
    sort.Strings(keys)
    isAutoModel := func(id string) bool {
        lower := strings.ToLower(id)
        return strings.Contains(lower, "auto") || strings.Contains(lower, "evolving") || strings.Contains(lower, "router")
    }
    if preferred != "" && !isAutoModel(preferred) {
        add(preferred)
    }
    for _, k := range keys {
        if !isAutoModel(k) {
            add(k)
        }
    }
    add(preferred)
    for _, k := range keys {
        add(k)
    }
    return candidates
}

// firstTraeModelID 取账号映射里的第一个模型（无映射时返回空）。
func firstTraeModelID(account *Account) string {
	if account == nil {
		return ""
	}
	for id := range account.GetModelMapping() {
		if strings.TrimSpace(id) != "" {
			return id
		}
	}
	return ""
}









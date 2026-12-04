package service

import "testing"

// Trae 的首帧带 id + name，参数帧不带 id。归并必须按 index 续上，
// 否则非流式响应只剩 name、arguments 退化成 "{}"。
func TestTraeToolCallSetMergeByIndex(t *testing.T) {
	set := &traeToolCallSet{calls: map[string]*traeToolCallState{}}
	set.merge([]traeToolCall{{ID: "call_upstream", Index: 0, Name: "search_movie"}})
	set.merge([]traeToolCall{{Index: 0, Arguments: `{"keyword":"流浪地球","year":2023}`}})

	calls := set.list()
	if len(calls) != 1 {
		t.Fatalf("want 1 merged call, got %d: %#v", len(calls), calls)
	}
	fn, _ := calls[0]["function"].(map[string]any)
	if fn["name"] != "search_movie" {
		t.Fatalf("name lost: %#v", calls[0])
	}
	if fn["arguments"] != `{"keyword":"流浪地球","year":2023}` {
		t.Fatalf("arguments lost: %#v", calls[0])
	}
	if calls[0]["id"] != "call_upstream" {
		t.Fatalf("upstream id lost: %#v", calls[0])
	}
}

// name 可能在参数之后的帧才到，流式 delta 也必须补发 name，
// 且同一 index 不能拆成两条调用。
func TestTraeToolCallSetLateName(t *testing.T) {
	set := &traeToolCallSet{calls: map[string]*traeToolCallState{}}
	first := set.merge([]traeToolCall{{Index: 3, Arguments: `{"city":"北京"}`}})
	second := set.merge([]traeToolCall{{ID: "call_late", Index: 3, Name: "get_weather"}})

	if len(first) != 1 || len(second) != 1 {
		t.Fatalf("unexpected delta counts: %d %d", len(first), len(second))
	}
	fn, _ := second[0]["function"].(map[string]any)
	if fn["name"] != "get_weather" {
		t.Fatalf("late name not emitted: %#v", second[0])
	}
	calls := set.list()
	if len(calls) != 1 {
		t.Fatalf("want 1 call, got %d", len(calls))
	}
	if calls[0]["id"] != "call_late" {
		t.Fatalf("id not upgraded from synthetic: %#v", calls[0])
	}
}

// Trae 国际版按纯增量分片下发参数，每片与已累积内容无前缀关系，
// 必须逐片追加，不能当成参数替换而清空。
func TestTraeToolCallSetIncrementalArguments(t *testing.T) {
	set := &traeToolCallSet{calls: map[string]*traeToolCallState{}}
	set.merge([]traeToolCall{{ID: "call_intl", Index: 0, Name: "search_movie"}})
	for _, frag := range []string{`{"keyword": "`, `流浪`, `地球`, `"`, `, "year": `, `2`, `0`, `2`, `3`, `}`} {
		set.merge([]traeToolCall{{Index: 0, Arguments: frag}})
	}
	calls := set.list()
	if len(calls) != 1 {
		t.Fatalf("want 1 call, got %d", len(calls))
	}
	fn, _ := calls[0]["function"].(map[string]any)
	if fn["arguments"] != `{"keyword": "流浪地球", "year": 2023}` {
		t.Fatalf("incremental arguments broken: %#v", fn["arguments"])
	}
}


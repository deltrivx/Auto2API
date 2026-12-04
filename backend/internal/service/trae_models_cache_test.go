package service

import (
	"context"
	"testing"
	"time"
)

// 缓存存在时，TraeAccountModels 必须直接读缓存，不能再打上游。
// account 用一个不存在的站点/空 token，若走了实时拉取会返回空列表。
func TestTraeAccountModelsPrefersCache(t *testing.T) {
	account := &Account{
		Platform: "trae_cn",
		Extra: map[string]any{
			traeModelsCacheExtraKey: TraeModelsCacheExtra([]traeModel{
				{ID: "gpt-5.5", Name: "GPT-5.5", Context: 200000, MaxOutput: 8192},
				{ID: "claude-sonnet-4.5", Name: "Claude Sonnet 4.5"},
			}, time.Now()),
		},
	}
	models := TraeAccountModels(context.Background(), account)
	if len(models) != 2 {
		t.Fatalf("want 2 cached models, got %d: %#v", len(models), models)
	}
	if models[0].ID != "gpt-5.5" || models[0].DisplayName != "GPT-5.5" {
		t.Fatalf("unexpected first model: %#v", models[0])
	}
	if models[0].ContextWindow != 200000 || models[0].MaxOutputTokens != 8192 {
		t.Fatalf("metadata lost: %#v", models[0])
	}
	if models[1].DisplayName != "Claude Sonnet 4.5" {
		t.Fatalf("unexpected second model: %#v", models[1])
	}
}

// 无缓存时返回空，交给 handler 触发一次实时同步并写回缓存。
func TestTraeAccountModelsEmptyWithoutCache(t *testing.T) {
	account := &Account{Platform: "trae_cn", Extra: map[string]any{}}
	if models := TraeAccountModels(context.Background(), account); len(models) != 0 {
		t.Fatalf("want no models without cache, got %#v", models)
	}
}

// 缓存结构要能兼容 JSONB 反序列化后的 float64 数值。
func TestTraeCachedModelsFromJSONBRoundTrip(t *testing.T) {
	account := &Account{Extra: map[string]any{
		traeModelsCacheExtraKey: map[string]any{
			"models": []any{
				map[string]any{
					"id":                "kimi-k2",
					"display_name":      "Kimi K2",
					"context_window":    float64(131072),
					"max_output_tokens": float64(4096),
				},
				"invalid-entry",
				map[string]any{"display_name": "no id"},
			},
		},
	}}
	models := TraeCachedModels(account)
	if len(models) != 1 {
		t.Fatalf("want 1 valid model, got %#v", models)
	}
	if models[0].ID != "kimi-k2" || models[0].ContextWindow != 131072 || models[0].MaxOutputTokens != 4096 {
		t.Fatalf("unexpected model: %#v", models[0])
	}
}

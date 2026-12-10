//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DeltrivX/Auto2API/internal/handler/quotaview"
	"github.com/DeltrivX/Auto2API/internal/pkg/timezone"
	middleware2 "github.com/DeltrivX/Auto2API/internal/server/middleware"
	"github.com/DeltrivX/Auto2API/internal/service"
	"github.com/gin-gonic/gin"
)

// fakeQuotaRepoForUserHandler 实现 service.UserPlatformQuotaRepository 最小子集
type fakeQuotaRepoForUserHandler struct {
	service.UserPlatformQuotaRepository
	records []service.UserPlatformQuotaRecord
}

func (f *fakeQuotaRepoForUserHandler) ListByUser(_ context.Context, _ int64) ([]service.UserPlatformQuotaRecord, error) {
	return f.records, nil
}

func TestGetMyPlatformQuotas_D14_LazyZeroForExpiredWindow(t *testing.T) {
	pastStart := time.Now().UTC().AddDate(0, 0, -2)
	daily := 5.0
	repo := &fakeQuotaRepoForUserHandler{records: []service.UserPlatformQuotaRecord{{
		UserID:            42,
		Platform:          "anthropic",
		DailyLimitCredits: &daily,
		DailyUsageCredits: 3.0,
		DailyWindowStart:  &pastStart,
	}}}
	h := &UserHandler{userPlatformQuotaRepo: repo}
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/user/platform-quotas", nil)
	c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: 42})
	h.GetMyPlatformQuotas(c)

	if w.Code != 200 {
		t.Fatalf("expected 200, got %d. body: %s", w.Code, w.Body.String())
	}

	// 解析 response，验证过期 daily 的 usage_usd=0 且 window_resets_at=null
	body := w.Body.String()
	if !strings.Contains(body, `"daily_usage_credits":0`) {
		t.Errorf("expected daily_usage_credits:0 in body, got: %s", body)
	}
	if !strings.Contains(body, `"daily_window_resets_at":null`) {
		t.Errorf("expected daily_window_resets_at:null in body, got: %s", body)
	}
}

func TestLazyZeroQuotaForResponse_UserViewStripsWindowStart(t *testing.T) {
	start := time.Now().UTC().Add(-1 * time.Hour)
	r := service.UserPlatformQuotaRecord{
		Platform:          "anthropic",
		DailyUsageCredits: 1.0,
		DailyWindowStart:  &start,
	}
	out := quotaview.LazyZeroQuotaForResponse(r, time.Now().UTC(), false)
	if _, ok := out["daily_window_start"]; ok {
		t.Error("user view should not include daily_window_start")
	}
}

func TestLazyZeroQuotaForResponse_AdminViewIncludesWindowStart(t *testing.T) {
	start := time.Now().UTC().Add(-1 * time.Hour)
	r := service.UserPlatformQuotaRecord{
		Platform:         "anthropic",
		DailyWindowStart: &start,
	}
	out := quotaview.LazyZeroQuotaForResponse(r, time.Now().UTC(), true)
	if _, ok := out["daily_window_start"]; !ok {
		t.Error("admin view should include daily_window_start")
	}
}

func TestLazyZeroQuotaForResponse_ActiveWindowPreservesUsage(t *testing.T) {
	// 今天的窗口起始时间（不过期）：按全局时区取当天 0 点，与 view 层同口径
	now := time.Now()
	today := timezone.StartOfDay(now)
	usage := 2.5
	r := service.UserPlatformQuotaRecord{
		Platform:          "openai",
		DailyUsageCredits: usage,
		DailyWindowStart:  &today,
	}
	out := quotaview.LazyZeroQuotaForResponse(r, now, false)
	if out["daily_usage_credits"] != usage {
		t.Errorf("expected daily_usage_credits=%v, got %v", usage, out["daily_usage_credits"])
	}
	// 活跃窗口应有 resets_at（非 nil）
	if out["daily_window_resets_at"] == nil {
		t.Error("active window should have daily_window_resets_at set")
	}
}

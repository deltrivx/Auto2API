package quotaview

import (
	"testing"
	"time"

	"github.com/DeltrivX/Auto2API/internal/pkg/timezone"
)

// TestNextMonthlyResetTimeFrom_FromStart 验证：start 已知时返回 start+30d，不随 now 漂移。
func TestNextMonthlyResetTimeFrom_FromStart(t *testing.T) {
	t0 := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	now := t0.Add(15 * 24 * time.Hour)  // t0 + 15d
	want := t0.Add(30 * 24 * time.Hour) // t0 + 30d

	got := NextMonthlyResetTimeFrom(&t0, now)
	if !got.Equal(want) {
		t.Errorf("NextMonthlyResetTimeFrom: want %v, got %v", want, got)
	}
}

// TestNextMonthlyResetTimeFrom_NilStart 验证：start=nil 时退化为 now+30d（不 panic）。
func TestNextMonthlyResetTimeFrom_NilStart(t *testing.T) {
	now := time.Date(2024, 3, 15, 12, 0, 0, 0, time.UTC)
	want := now.Add(30 * 24 * time.Hour)

	got := NextMonthlyResetTimeFrom(nil, now)
	if !got.Equal(want) {
		t.Errorf("NextMonthlyResetTimeFrom(nil): want %v, got %v", want, got)
	}
}

// TestNeedsDailyReset_FollowsServerTimezone 验证日窗口过期判断按全局时区（北京 0 点）而非 UTC。
func TestNeedsDailyReset_FollowsServerTimezone(t *testing.T) {
	if err := timezone.Init("Asia/Shanghai"); err != nil {
		t.Fatalf("Init: %v", err)
	}
	t.Cleanup(func() { _ = timezone.Init("UTC") })

	// now = 2026-05-25 23:00 UTC = 2026-05-26 07:00 +08（北京 5/26）
	now := time.Date(2026, 5, 25, 23, 0, 0, 0, time.UTC)

	// start = 2026-05-25 10:00 UTC = 2026-05-25 18:00 +08（北京 5/25）→ 应判定为过期
	startPrevBeijingDay := time.Date(2026, 5, 25, 10, 0, 0, 0, time.UTC)
	if !NeedsDailyReset(&startPrevBeijingDay, now) {
		t.Error("上一个北京日的窗口应判定为过期")
	}

	// start = 2026-05-25 20:00 UTC = 2026-05-26 04:00 +08（北京 5/26 同日）→ 不应过期
	startSameBeijingDay := time.Date(2026, 5, 25, 20, 0, 0, 0, time.UTC)
	if NeedsDailyReset(&startSameBeijingDay, now) {
		t.Error("同一北京日的窗口不应判定为过期")
	}
}

// TestNextDailyResetTime_FollowsServerTimezone 验证下次日重置 = 次日北京 0 点。
func TestNextDailyResetTime_FollowsServerTimezone(t *testing.T) {
	if err := timezone.Init("Asia/Shanghai"); err != nil {
		t.Fatalf("Init: %v", err)
	}
	t.Cleanup(func() { _ = timezone.Init("UTC") })

	now := time.Date(2026, 5, 25, 23, 0, 0, 0, time.UTC)            // 北京 5/26 07:00
	want := time.Date(2026, 5, 27, 0, 0, 0, 0, timezone.Location()) // 北京 5/27 00:00
	if got := nextDailyResetTime(now); !got.Equal(want) {
		t.Errorf("nextDailyResetTime = %v, want %v", got, want)
	}
}

// TestNextWeeklyResetTime_FollowsServerTimezone 验证下次周重置 = 下周一北京 0 点。
func TestNextWeeklyResetTime_FollowsServerTimezone(t *testing.T) {
	if err := timezone.Init("Asia/Shanghai"); err != nil {
		t.Fatalf("Init: %v", err)
	}
	t.Cleanup(func() { _ = timezone.Init("UTC") })

	// 北京 2026-05-26（周二）→ 下周一是 2026-06-01
	now := time.Date(2026, 5, 25, 23, 0, 0, 0, time.UTC) // 北京 5/26 07:00 周二
	want := time.Date(2026, 6, 1, 0, 0, 0, 0, timezone.Location())
	if got := nextWeeklyResetTime(now); !got.Equal(want) {
		t.Errorf("nextWeeklyResetTime = %v, want %v", got, want)
	}
}

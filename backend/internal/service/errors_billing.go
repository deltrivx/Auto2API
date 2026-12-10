package service

import infraerrors "github.com/DeltrivX/Auto2API/internal/pkg/errors"

// 计费/在途预留链路仍需要的错误哨兵。
// 兑换码、订阅、平台配额相关的错误已随对应能力物理删除，不再保留。
var (
	ErrInsufficientBalance = infraerrors.BadRequest("INSUFFICIENT_BALANCE", "insufficient balance")
)

// API Key 日/周/月限额错误（保留原有语义，订阅能力下线后仍被中间件引用）
var (
	ErrDailyLimitExceeded   = infraerrors.TooManyRequests("DAILY_LIMIT_EXCEEDED", "daily usage limit exceeded")
	ErrWeeklyLimitExceeded  = infraerrors.TooManyRequests("WEEKLY_LIMIT_EXCEEDED", "weekly usage limit exceeded")
	ErrMonthlyLimitExceeded = infraerrors.TooManyRequests("MONTHLY_LIMIT_EXCEEDED", "monthly usage limit exceeded")
)

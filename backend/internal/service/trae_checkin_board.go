package service

import (
	"context"
	"sync"
	"time"
)

// Trae 签到任务的看板与执行。
//
// 与 WorkBuddy 任务看板同构，但独立一套：WorkBuddy 的任务走 /v2/activity
// 系列接口，Trae 的签到走 /trae/api/v2/ug/checkin_credits，两者上游不同、
// 账号类型也不同，混在一个看板里会让「按平台筛选」与「批量执行」都变复杂。

// TraeCheckinBoardItem 是看板上的一个任务条目（跨账号聚合）。
type TraeCheckinBoardItem struct {
	Code         string  `json:"code"`
	Title        string  `json:"title"`
	Description  string  `json:"description"`
	Tag          string  `json:"tag"`
	Status       string  `json:"status"`
	RewardCredit float64 `json:"reward_credit"`
	// AccountCount 是参与该任务的账号数。
	AccountCount int `json:"account_count"`
	// DoneCount 是今日已签到的账号数。
	DoneCount int `json:"done_count"`
	// AvailableCount 是今日还能签到的账号数。
	AvailableCount int `json:"available_count"`
	// LockedCount 是没有签到资格的账号数。
	LockedCount int `json:"locked_count"`
}

// TraeCheckinBoard 是 Trae 签到看板。
type TraeCheckinBoard struct {
	Items       []TraeCheckinBoardItem `json:"items"`
	RefreshedAt time.Time              `json:"refreshed_at"`
	Accounts    []TraeTaskAccountRow   `json:"accounts"`
}

// TraeTaskAccountRow 是单个账号的签到状态。
type TraeTaskAccountRow struct {
	AccountID   int64   `json:"account_id"`
	AccountName string  `json:"account_name"`
	Platform    string  `json:"platform"`
	Status      string  `json:"status"`
	RewardCredit float64 `json:"reward_credit"`
	Detail      string  `json:"detail"`
}

// traeCheckinBoardConcurrency 是并发查询签到状态的账号数上限。
const traeCheckinBoardConcurrency = 4

// TraeCheckinBoardOf 聚合 Trae 账号的签到状态。
func TraeCheckinBoardOf(ctx context.Context, accounts []*Account) *TraeCheckinBoard {
	board := &TraeCheckinBoard{
		RefreshedAt: time.Now(),
		Items:       []TraeCheckinBoardItem{},
		Accounts:    []TraeTaskAccountRow{},
	}
	if len(accounts) == 0 {
		return board
	}

	rows := make([]TraeTaskAccountRow, len(accounts))
	sem := make(chan struct{}, traeCheckinBoardConcurrency)
	var wg sync.WaitGroup
	for i, acc := range accounts {
		wg.Add(1)
		go func(i int, acc *Account) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			task := TraeCheckinTaskOf(ctx, acc)
			rows[i] = TraeTaskAccountRow{
				AccountID:    acc.ID,
				AccountName:  acc.Name,
				Platform:     acc.Platform,
				Status:       task.Status,
				RewardCredit: task.RewardCredit,
			}
		}(i, acc)
	}
	wg.Wait()

	item := TraeCheckinBoardItem{
		Code:         traeCheckinTaskCode,
		Title:        "每日签到",
		Description:  "每日签到领取 Trae 积分",
		Tag:          "Trae",
		AccountCount: len(rows),
	}
	for _, r := range rows {
		switch r.Status {
		case "done":
			item.DoneCount++
			item.RewardCredit += r.RewardCredit
		case "available":
			item.AvailableCount++
		default:
			item.LockedCount++
		}
	}
	// 看板状态：有可签的账号就标 available，否则看是否全部完成。
	switch {
	case item.AvailableCount > 0:
		item.Status = "available"
	case item.DoneCount > 0:
		item.Status = "done"
	default:
		item.Status = "locked"
	}

	board.Items = append(board.Items, item)
	board.Accounts = rows
	return board
}

// TraeCheckinRunSummary 是一次批量签到的结果汇总。
type TraeCheckinRunSummary struct {
	Code    string                `json:"code"`
	Items   []TraeTaskAccountRow  `json:"items"`
	Success int                   `json:"success"`
	Failed  int                   `json:"failed"`
	Skipped int                   `json:"skipped"`
	Credits float64               `json:"credits"`
}

// TraeRunCheckinOnAccounts 在多个账号上执行签到。
//
// 串行执行并留间隔：上游对同 IP 的并发请求敏感，这类非模型接口尤其如此。
func TraeRunCheckinOnAccounts(ctx context.Context, accounts []*Account) *TraeCheckinRunSummary {
	out := &TraeCheckinRunSummary{
		Code:  traeCheckinTaskCode,
		Items: make([]TraeTaskAccountRow, 0, len(accounts)),
	}
	for _, acc := range accounts {
		if ctx.Err() != nil {
			break
		}
		row := TraeTaskAccountRow{
			AccountID:   acc.ID,
			AccountName: acc.Name,
			Platform:    acc.Platform,
		}
		res := traeCheckinOf(ctx, acc)
		switch {
		case res.Inactive:
			row.Status = "skipped"
			row.Detail = "该账号没有签到资格"
			out.Skipped++
		case res.Done:
			row.Status = "success"
			row.RewardCredit = res.Credit
			row.Detail = "已签到"
			out.Success++
			out.Credits += res.Credit
		default:
			row.Status = "failed"
			row.Detail = res.Message
			out.Failed++
		}
		out.Items = append(out.Items, row)
		// 同一 IP 上连续签到留一点间隔，避免被判为异常行为。
		select {
		case <-ctx.Done():
			return out
		case <-time.After(600 * time.Millisecond):
		}
	}
	return out
}

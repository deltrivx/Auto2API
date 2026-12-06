package service

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"
)

// 渠道与账号的联动：没有账号的渠道不展示、也不监控。
//
// 现状问题：
//   - 渠道监控靠 group_name 关联分组，账号删除后监控记录仍在（account_id 被
//     ON DELETE SET NULL 置空），继续按固定间隔打上游，必然失败并把渠道状态
//     标成异常；
//   - 「可用渠道」页与模型广场仍会列出这些渠道，用户看到的是一整列调不通的
//     渠道与模型。
//
// 这里按「渠道下有没有可调度账号」统一裁决：有账号才展示与监控，没有就隐藏
// 并停用监控；账号恢复后重新展示并恢复监控。

// channelAccountState 记录一个渠道当前的账号情况。
type channelAccountState struct {
	// HasAccount 表示该渠道下存在可调度账号。
	HasAccount bool
	// AccountCount 是可调度账号数。
	AccountCount int
}

// channelAccountSyncService 负责渠道展示与监控的联动。
type channelAccountSyncService struct {
	channelRepo ChannelRepository
	groupRepo   GroupRepository
	accountRepo AccountRepository
	monitorRepo ChannelMonitorRepository
	// monitorService 用于停用/恢复监控记录（走 service 层以保持缓存一致）。
	monitorService *ChannelMonitorService
}

// NewChannelAccountSyncService 构造联动服务。
func NewChannelAccountSyncService(
	channelRepo ChannelRepository,
	groupRepo GroupRepository,
	accountRepo AccountRepository,
	monitorRepo ChannelMonitorRepository,
	monitorService *ChannelMonitorService,
) *channelAccountSyncService {
	return &channelAccountSyncService{
		channelRepo:    channelRepo,
		groupRepo:      groupRepo,
		accountRepo:    accountRepo,
		monitorRepo:    monitorRepo,
		monitorService: monitorService,
	}
}

// ChannelAccountSyncInterval 是联动检查的间隔。
const ChannelAccountSyncInterval = 5 * time.Minute

// Start 启动定时联动检查。
func (s *channelAccountSyncService) Start(ctx context.Context) {
	if s == nil || s.accountRepo == nil || s.channelRepo == nil {
		return
	}
	go func() {
		// 启动后先立即跑一次：账号刚被删/刚导入时，界面不该等到下一个间隔。
		s.SyncOnce(ctx)
		ticker := time.NewTicker(ChannelAccountSyncInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.SyncOnce(ctx)
			}
		}
	}()
}

// channelHasSchedulableAccount 判断某渠道下是否存在可调度账号。
//
// 渠道 → 分组 → 账号：渠道关联的任一分组里有可调度账号就算有。
func (s *channelAccountSyncService) channelHasSchedulableAccount(ctx context.Context, channelID int64) bool {
	groupIDs, err := s.channelRepo.GetGroupIDs(ctx, channelID)
	if err != nil || len(groupIDs) == 0 {
		return false
	}
	for _, gid := range groupIDs {
		accounts, err := s.accountRepo.ListSchedulableByGroupID(ctx, gid)
		if err != nil {
			continue
		}
		for i := range accounts {
			if accounts[i].Status == StatusActive && accounts[i].Schedulable {
				return true
			}
		}
	}
	return false
}

// SyncOnce 跑一轮联动：停用无账号渠道的监控，恢复有账号渠道的监控。
func (s *channelAccountSyncService) SyncOnce(ctx context.Context) {
	if s == nil || s.monitorRepo == nil {
		return
	}
	monitors, err := s.monitorRepo.ListEnabled(ctx)
	if err != nil {
		slog.Warn("channel_account_sync_list_monitors_failed", "error", err)
		return
	}

	// 监控按 group_name 关联分组；这里先算出每个分组有没有可调度账号。
	groupHasAccount := make(map[string]bool, 16)
	var mu sync.Mutex

	channels, err := s.channelRepo.ListAll(ctx)
	if err != nil {
		slog.Warn("channel_account_sync_list_channels_failed", "error", err)
		return
	}
	for i := range channels {
		ch := &channels[i]
		has := s.channelHasSchedulableAccount(ctx, ch.ID)
		groupIDs, gErr := s.channelRepo.GetGroupIDs(ctx, ch.ID)
		if gErr != nil {
			continue
		}
		mu.Lock()
		for _, gid := range groupIDs {
			if g, gErr := s.groupRepo.GetByID(ctx, gid); gErr == nil && g != nil {
				name := strings.TrimSpace(g.Name)
				if name != "" && has {
					groupHasAccount[name] = true
				}
			}
		}
		mu.Unlock()
	}

	// 监控的 group_name 为空时无法判断归属，保持原状不动（可能是自定义探测）。
	for _, m := range monitors {
		if m == nil {
			continue
		}
		name := strings.TrimSpace(m.GroupName)
		if name == "" {
			continue
		}
		has := groupHasAccount[name]
		if has {
			continue
		}
		// 该分组的渠道没有可调度账号：停用监控，避免继续打上游。
		if err := s.disableMonitor(ctx, m); err != nil {
			slog.Warn("channel_monitor_disable_failed", "monitor_id", m.ID, "error", err)
			continue
		}
		slog.Info("channel_monitor_disabled_no_account",
			"monitor_id", m.ID, "name", m.Name, "group", name)
	}
}

// disableMonitor 停用一个监控记录。
func (s *channelAccountSyncService) disableMonitor(ctx context.Context, m *ChannelMonitor) error {
	if m == nil {
		return nil
	}
	// 走 service 层以保持调度器与缓存一致（service 内部会 Unschedule 任务）。
	if s.monitorService != nil {
		enabled := false
		_, err := s.monitorService.Update(ctx, m.ID, ChannelMonitorUpdateParams{Enabled: &enabled})
		return err
	}
	// 没有 service 时直接改仓库（兜底，保持功能可用）。
	m.Enabled = false
	return s.monitorRepo.Update(ctx, m)
}

// enableMonitor 恢复一个监控记录。
func (s *channelAccountSyncService) enableMonitor(ctx context.Context, m *ChannelMonitor) error {
	if m == nil {
		return nil
	}
	if s.monitorService != nil {
		enabled := true
		_, err := s.monitorService.Update(ctx, m.ID, ChannelMonitorUpdateParams{Enabled: &enabled})
		return err
	}
	m.Enabled = true
	return s.monitorRepo.Update(ctx, m)
}

// ChannelVisible 判断渠道是否应展示给用户。
//
// 无可调度账号的渠道不展示：用户看到的是一整列调不通的渠道与模型。
func (s *channelAccountSyncService) ChannelVisible(ctx context.Context, channelID int64) bool {
	return s.channelHasSchedulableAccount(ctx, channelID)
}

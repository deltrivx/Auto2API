package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

// 渠道级模型目录的定时同步。
//
// 上游随时上下线模型，而账号的 model_mapping 此前只能靠管理员逐个账号手动同步。
// 账号一多就会长期处于「模型不全」的状态：模型广场按 model_mapping 过滤，渠道
// 定价按目录取，缺模型还会连带缺价格（本次 minimax-m4 定价缺失即如此）。
//
// 这里每隔 traeCatalogSyncInterval 把每个 Trae 渠道下的账号对齐到上游最新目录，
// 并在模型集合真的变化时发一条公告，让用户知道哪些渠道的模型更新了。

// traeCatalogSyncService 持有定时同步所需的依赖。
type traeCatalogSyncService struct {
	test   *AccountTestService
	notify func(ctx context.Context, change *traeCatalogChange)
}

// StartTraeCatalogSync 启动渠道级模型目录同步循环。
//
// syncNow 负责一次全量同步并返回各渠道的变化集；抽成函数是为了让手动触发
// 与定时触发走同一条路径。
func StartTraeCatalogSync(
	ctx context.Context,
	interval time.Duration,
	syncNow func(ctx context.Context) []*traeCatalogChange,
	notify func(ctx context.Context, change *traeCatalogChange),
) {
	if syncNow == nil || interval <= 0 {
		return
	}
	go func() {
		// 启动后先等一个间隔再首次同步：进程刚起时上游目录可能还在预热，
		// 且避免与启动期的其他初始化抢资源。
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				runTraeCatalogSync(ctx, syncNow, notify)
			}
		}
	}()
}

// runTraeCatalogSync 跑一次同步并对有变化的渠道发公告。
func runTraeCatalogSync(
	ctx context.Context,
	syncNow func(ctx context.Context) []*traeCatalogChange,
	notify func(ctx context.Context, change *traeCatalogChange),
) {
	changes := syncNow(ctx)
	for _, ch := range changes {
		if ch == nil || !ch.HasChange() {
			continue
		}
		slog.Info("trae_channel_catalog_changed",
			"channel_id", ch.ChannelID,
			"platform", ch.Platform,
			"added", len(ch.Added),
			"removed", len(ch.Removed),
			"accounts", ch.Total,
			"failed", ch.Failed)
		if notify != nil {
			notify(ctx, ch)
		}
	}
}

// traeCatalogAnnouncement 把一次变化集渲染成公告标题与正文。
func traeCatalogAnnouncement(change *traeCatalogChange, channelName string) (title, content string) {
	if change == nil || !change.HasChange() {
		return "", ""
	}
	name := strings.TrimSpace(channelName)
	if name == "" {
		name = change.Platform
	}
	var b strings.Builder
	if len(change.Added) > 0 {
		fmt.Fprintf(&b, "新增 %d 个模型：%s\n\n", len(change.Added), strings.Join(change.Added, "、"))
	}
	if len(change.Removed) > 0 {
		fmt.Fprintf(&b, "下线 %d 个模型：%s\n\n", len(change.Removed), strings.Join(change.Removed, "、"))
	}
	fmt.Fprintf(&b, "已自动同步该渠道下 %d 个账号的模型列表", change.Total)
	if change.Failed > 0 {
		fmt.Fprintf(&b, "；其中 %d 个账号同步失败（登录态可能已失效）", change.Failed)
	}
	b.WriteString("。模型广场与定价已同步更新。")

	title = fmt.Sprintf("【模型更新】%s 模型目录已变更", name)
	return title, b.String()
}

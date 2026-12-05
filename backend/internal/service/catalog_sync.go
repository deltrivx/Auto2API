package service

import (
	"context"
	"log/slog"
	"strings"
	"time"
)

// 渠道模型目录的定时同步与变更公告。
//
// 上游随时上下线模型，而账号的 model_mapping 此前只能靠管理员逐个账号手动同步。
// 账号一多就会长期处于「模型不全」的状态：模型广场按 model_mapping 过滤，渠道
// 定价按目录取，缺模型还会连带缺价格（minimax-m4 定价缺失即如此）。
//
// 这里每隔 traeCatalogSyncInterval 把每个渠道下的账号对齐到上游最新目录，并在
// 模型集合真的变化时发一条公告，让用户知道哪些渠道的模型更新了。

// CatalogSyncRunner 是一次全量同步：返回各渠道的变化集。
type CatalogSyncRunner func(ctx context.Context) []*traeCatalogChange

// CatalogChangeNotifier 收到一次渠道变化后发公告。
type CatalogChangeNotifier func(ctx context.Context, change *traeCatalogChange)

// StartCatalogSync 启动渠道级模型目录同步循环。
//
// 启动后先等一个间隔再首次同步：进程刚起时上游目录可能还在预热，
// 且避免与启动期的其他初始化抢资源。
func StartCatalogSync(ctx context.Context, interval time.Duration, run CatalogSyncRunner, notify CatalogChangeNotifier) {
	if run == nil || interval <= 0 {
		return
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				RunCatalogSyncOnce(ctx, run, notify)
			}
		}
	}()
}

// RunCatalogSyncOnce 跑一次同步并对有变化的渠道发公告。
func RunCatalogSyncOnce(ctx context.Context, run CatalogSyncRunner, notify CatalogChangeNotifier) {
	if run == nil {
		return
	}
	changes := run(ctx)
	for _, ch := range changes {
		if ch == nil || !ch.HasChange() {
			continue
		}
		slog.Info("channel_catalog_changed",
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

// CatalogAnnouncement 把一次变化集渲染成公告标题与正文。
func CatalogAnnouncement(change *traeCatalogChange) (title, content string) {
	if change == nil || !change.HasChange() {
		return "", ""
	}
	name := channelDisplayName(change.Platform)

	var b strings.Builder
	if len(change.Added) > 0 {
		b.WriteString("新增 " + itoa(len(change.Added)) + " 个模型：" + strings.Join(change.Added, "、") + "\n\n")
	}
	if len(change.Removed) > 0 {
		b.WriteString("下线 " + itoa(len(change.Removed)) + " 个模型：" + strings.Join(change.Removed, "、") + "\n\n")
	}
	b.WriteString("已自动同步该渠道下 " + itoa(change.Total) + " 个账号的模型列表")
	if change.Failed > 0 {
		b.WriteString("；其中 " + itoa(change.Failed) + " 个账号同步失败（登录态可能已失效）")
	}
	b.WriteString("。模型广场与定价已同步更新。")

	return "【模型更新】" + name + " 模型目录已变更", b.String()
}

// channelDisplayName 把平台标识转成展示名。
func channelDisplayName(platform string) string {
	switch platform {
	case PlatformTraeCN:
		return "Trae 国内版"
	case PlatformTraeIntl:
		return "Trae 国际版"
	case PlatformWorkBuddyCN:
		return "WorkBuddy 国内版"
	case PlatformWorkBuddyIntl:
		return "WorkBuddy 国际版"
	}
	if platform == "" {
		return "未知渠道"
	}
	return platform
}

// itoa 避免为一个小转换引入 strconv。
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

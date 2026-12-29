package service

import (
	"context"
	"log/slog"
	"time"

	"monitoring/backend/internal/domain"
)

// LiveJanitorStore 会话回收端口（实现见 repo.SessionRepo）。
type LiveJanitorStore interface {
	ReapIdleLiveSessions(ctx context.Context, cutoff, at time.Time) (int64, error)
	ReapOverdueLiveSessions(ctx context.Context, startedBefore, at time.Time) (int64, error)
}

// StartLiveJanitor 起一个后台回收循环：无心跳超时 + 单次超时长，直到 ctx 结束。
//
// 之前只有「开流时顺手回收」，没有常驻任务：客户端异常断线（浏览器崩溃、断网）的会话会一直
// 挂在 ended_at IS NULL，并发上限与月流量统计都会被拖住。
func StartLiveJanitor(
	ctx context.Context, store LiveJanitorStore, log *slog.Logger, interval, idle, maxDur time.Duration,
) {
	if interval <= 0 {
		interval = time.Minute
	}
	if idle <= 0 {
		idle = domain.LiveHeartbeatTimeout
	}
	if maxDur <= 0 {
		maxDur = time.Duration(domain.DefaultLiveSessionMaxMin) * time.Minute
	}
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			reapOnce(ctx, store, log, now, idle, maxDur)
		}
	}
}

// reapOnce 跑一轮回收；两条规则互不依赖，任一失败只记日志不中断另一条。
func reapOnce(
	ctx context.Context, store LiveJanitorStore, log *slog.Logger, now time.Time, idle, maxDur time.Duration,
) {
	runCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if n, err := store.ReapIdleLiveSessions(runCtx, now.Add(-idle), now); err != nil {
		log.Warn("回收无心跳实时会话失败", "err", err.Error())
	} else if n > 0 {
		log.Info("回收无心跳实时会话", "count", n, "reason", domain.LiveEndTimeout)
	}
	if n, err := store.ReapOverdueLiveSessions(runCtx, now.Add(-maxDur), now); err != nil {
		log.Warn("回收超时长实时会话失败", "err", err.Error())
	} else if n > 0 {
		log.Info("回收超时长实时会话", "count", n, "reason", domain.LiveEndMaxDur)
	}
}

// ReapOnceForTest 仅供测试触发一轮回收（等价于 ticker 的一次触发）。
func ReapOnceForTest(
	ctx context.Context, store LiveJanitorStore, log *slog.Logger, now time.Time, idle, maxDur time.Duration,
) {
	reapOnce(ctx, store, log, now, idle, maxDur)
}

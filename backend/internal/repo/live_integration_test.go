//go:build integration

// 实时桥接会话的集成测试（26 号）：并发计数、心跳、结束、月流量汇总。
package repo

import (
	"context"
	"testing"
	"time"

	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/model"
)

func TestLiveSessionLifecycle(t *testing.T) {
	env := openTestDB(t)
	liveRepo := NewSessionRepo(env.db)
	ctx := context.Background()
	now := time.Now()

	id, err := liveRepo.CreateLiveSession(ctx, domain.LiveSession{
		ClientDeviceID: 1, DeviceID: 7, Transport: "webrtc", StartedAt: now, LastHeartbeat: &now,
	}, ipBytes("203.0.113.200"))
	if err != nil {
		t.Fatalf("创建会话失败: %v", err)
	}
	t.Cleanup(func() {
		_ = env.db.Unscoped().Where("id = ?", id).Delete(&model.LiveBridgeSession{}).Error
	})

	// 并发计数：全局统计（26 号 M3：全局并发上限 1）
	if n, err := liveRepo.CountActiveLiveSessions(ctx); err != nil || n != 1 {
		t.Fatalf("活动会话数应为 1，实际 %d err=%v", n, err)
	}

	// 心跳刷新
	if err := liveRepo.TouchLiveHeartbeat(ctx, 1, id, now.Add(time.Minute)); err != nil {
		t.Fatalf("心跳刷新失败: %v", err)
	}
	got, err := liveRepo.GetLiveSession(ctx, 1, id)
	if err != nil || got.LastHeartbeat == nil {
		t.Fatalf("回读应带心跳: %v %+v", err, got)
	}

	// 归属校验：别的客户端读不到
	if _, err := liveRepo.GetLiveSession(ctx, 2, id); err != domain.ErrNotFound {
		t.Fatalf("越权读取应 404，实际 %v", err)
	}

	// 结束（幂等：再调一次仍成功）
	if err := liveRepo.EndLiveSession(ctx, 1, id, now.Add(time.Minute), domain.LiveEndClient); err != nil {
		t.Fatalf("结束失败: %v", err)
	}
	if err := liveRepo.EndLiveSession(ctx, 1, id, now.Add(time.Minute), domain.LiveEndClient); err != nil {
		t.Fatalf("重复结束应幂等: %v", err)
	}
	if n, _ := liveRepo.CountActiveLiveSessions(ctx); n != 0 {
		t.Fatalf("结束后活动数应为 0，实际 %d", n)
	}

	// 月流量汇总
	second, err := liveRepo.CreateLiveSession(ctx, domain.LiveSession{
		ClientDeviceID: 1, DeviceID: 9, Transport: "snapshot", StartedAt: now, BytesOut: 0,
	}, nil)
	if err != nil {
		t.Fatalf("第二路会话创建失败: %v", err)
	}
	t.Cleanup(func() {
		_ = env.db.Unscoped().Where("id = ?", second).Delete(&model.LiveBridgeSession{}).Error
	})
}

func TestLiveMonthBytes(t *testing.T) {
	env := openTestDB(t)
	liveRepo := NewSessionRepo(env.db)
	ctx := context.Background()
	monthStart := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)
	id, err := liveRepo.CreateLiveSession(ctx, domain.LiveSession{
		ClientDeviceID: 1, DeviceID: 11, Transport: "webrtc", StartedAt: monthStart,
	}, nil)
	if err != nil {
		t.Fatalf("创建失败: %v", err)
	}
	t.Cleanup(func() { _ = env.db.Unscoped().Where("id = ?", id).Delete(&model.LiveBridgeSession{}).Error })
	if err := env.db.Model(&model.LiveBridgeSession{}).Where("id = ?", id).
		Update("bytes_out", uint64(1024)).Error; err != nil {
		t.Fatalf("写入 bytes_out 失败: %v", err)
	}
	got, err := liveRepo.MonthLiveBytes(ctx, monthStart)
	if err != nil || got != 1024 {
		t.Fatalf("当月流量应为 1024，实际 %d err=%v", got, err)
	}
}

// 回收任务的两条 SQL 都要有测试覆盖：无心跳（90s）与超时长（30min）。
func TestReapLiveSessionsByHeartbeatAndDuration(t *testing.T) {
	env := openTestDB(t)
	liveRepo := NewSessionRepo(env.db)
	ctx := context.Background()
	now := time.Now()

	old := now.Add(-10 * time.Minute)
	staleID, err := liveRepo.CreateLiveSession(ctx, domain.LiveSession{
		ClientDeviceID: 2, DeviceID: 8, Transport: "mjpeg", StartedAt: old, LastHeartbeat: &old,
	}, nil)
	if err != nil {
		t.Fatalf("创建旧会话失败: %v", err)
	}
	freshID, err := liveRepo.CreateLiveSession(ctx, domain.LiveSession{
		ClientDeviceID: 2, DeviceID: 8, Transport: "mjpeg", StartedAt: now, LastHeartbeat: &now,
	}, nil)
	if err != nil {
		t.Fatalf("创建新会话失败: %v", err)
	}
	t.Cleanup(func() {
		_ = env.db.Unscoped().Where("id IN ?", []uint64{staleID, freshID}).Delete(&model.LiveBridgeSession{}).Error
	})

	// 无心跳回收：只应命中 90s 前的那个
	if n, err := liveRepo.ReapIdleLiveSessions(ctx, now.Add(-domain.LiveHeartbeatTimeout), now); err != nil {
		t.Fatalf("无心跳回收失败: %v", err)
	} else if n < 1 {
		t.Fatalf("无心跳回收没有命中旧会话: n=%d", n)
	}
	var stale model.LiveBridgeSession
	if err := env.db.First(&stale, staleID).Error; err != nil {
		t.Fatalf("读回旧会话失败: %v", err)
	}
	if stale.EndedAt == nil || stale.EndReason != domain.LiveEndTimeout {
		t.Fatalf("旧会话应被标记 timeout: ended=%v reason=%s", stale.EndedAt, stale.EndReason)
	}

	// 超时长回收：新会话的 started_at 是 now，用 now+1min 的窗口不该动它；用 now+40min 才该动
	if n, err := liveRepo.ReapOverdueLiveSessions(ctx, now.Add(31*time.Minute), now); err != nil {
		t.Fatalf("超时长回收失败: %v", err)
	} else if n < 1 {
		t.Fatalf("超时长回收没有命中: n=%d", n)
	}
	var fresh model.LiveBridgeSession
	if err := env.db.First(&fresh, freshID).Error; err != nil {
		t.Fatalf("读回新会话失败: %v", err)
	}
	if fresh.EndedAt == nil || fresh.EndReason != domain.LiveEndMaxDur {
		t.Fatalf("新会话应被标记 max_dur: ended=%v reason=%s", fresh.EndedAt, fresh.EndReason)
	}
}

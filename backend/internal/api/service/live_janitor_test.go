package service_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"testing"
	"time"

	"monitoring/backend/internal/api/service"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
}

type fakeReaper struct {
	idleCalls    int
	overdueCalls int
	idleErr      error
	overdueErr   error
	idleCutoff   time.Time
	overdueStart time.Time
}

func (f *fakeReaper) ReapIdleLiveSessions(_ context.Context, cutoff, _ time.Time) (int64, error) {
	f.idleCalls++
	f.idleCutoff = cutoff
	return 0, f.idleErr
}

func (f *fakeReaper) ReapOverdueLiveSessions(_ context.Context, startedBefore, _ time.Time) (int64, error) {
	f.overdueCalls++
	f.overdueStart = startedBefore
	return 0, f.overdueErr
}

// 一轮回收要同时跑「无心跳」与「超时长」两条规则。
func TestReapOnceRunsBothRules(t *testing.T) {
	store := &fakeReaper{}
	service.ReapOnceForTest(context.Background(), store, testLogger(), time.Now(), time.Minute, time.Hour)
	if store.idleCalls != 1 || store.overdueCalls != 1 {
		t.Fatalf("两条规则都应执行: idle=%d overdue=%d", store.idleCalls, store.overdueCalls)
	}
}

// 两条规则的截止时间必须分别是 now-idle 与 now-maxDur（抓「改成立即回收/永不回收」的变异）。
func TestReapOnceCutoffs(t *testing.T) {
	store := &fakeReaper{}
	now := time.Date(2026, 12, 25, 5, 0, 0, 0, time.UTC)
	idle, maxDur := 90*time.Second, 30*time.Minute
	service.ReapOnceForTest(context.Background(), store, testLogger(), now, idle, maxDur)
	if !store.idleCutoff.Equal(now.Add(-idle)) {
		t.Fatalf("无心跳 cutoff 不对: %v", store.idleCutoff)
	}
	if !store.overdueStart.Equal(now.Add(-maxDur)) {
		t.Fatalf("超时长 cutoff 不对: %v", store.overdueStart)
	}
}

// 一条规则失败不能挡住另一条。
func TestReapOnceContinuesOnError(t *testing.T) {
	store := &fakeReaper{idleErr: errors.New("boom")}
	service.ReapOnceForTest(context.Background(), store, testLogger(), time.Now(), time.Minute, time.Hour)
	if store.overdueCalls != 1 {
		t.Fatal("空闲回收失败时超时长回收仍须执行")
	}
}

// 循环在 ctx 结束时退出（用很短间隔验证能返回）。
func TestStartLiveJanitorStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	store := &fakeReaper{}
	go func() {
		service.StartLiveJanitor(ctx, store, testLogger(), 10*time.Millisecond, time.Minute, time.Hour)
		close(done)
	}()
	time.Sleep(35 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("ctx 取消后回收循环没有退出")
	}
	if store.idleCalls == 0 {
		t.Fatal("循环没有真正跑过回收")
	}
}

package service

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"monitoring/backend/internal/domain"
)

// N4：设备未授权/停用/无实时能力 → 拒绝开流。
func TestLiveStartDeviceChecks(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	disabled := domain.Device{ID: 7, Status: domain.DeviceStatusDisabled,
		Capabilities: domain.CapLive, LiveBridge: true}
	noLive := domain.Device{ID: 7, Status: domain.DeviceStatusEnabled,
		Capabilities: domain.CapPlayback, LiveBridge: true}
	noBridge := domain.Device{ID: 7, Status: domain.DeviceStatusEnabled,
		Capabilities: domain.CapLive, LiveBridge: false}
	cases := []struct {
		name   string
		device domain.Device
	}{
		{"停用", disabled}, {"无实时能力", noLive}, {"未开桥接", noBridge},
	}
	for _, c := range cases {
		store := newFakeLiveStore()
		svc := NewLiveService(store).
			WithConfig(fakeLiveCfg{val: domain.DefaultLiveSettings()}).
			WithDevices(fakeDeviceLookup{device: c.device})
		svc.now = func() time.Time { return now }
		if _, err := svc.Start(context.Background(), 1, 7, "127.0.0.1", ""); !errors.Is(err, domain.ErrForbidden) {
			t.Fatalf("%s 应 ErrForbidden，实际 %v", c.name, err)
		}
	}
}

// N2：并发调用 Start，只允许一路成功（mutex 串行化）。
func TestLiveStartConcurrentOnlyOne(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	store := newFakeLiveStore()
	svc := NewLiveService(store).
		WithConfig(fakeLiveCfg{val: domain.DefaultLiveSettings()}).
		WithDevices(fakeDeviceLookup{device: usableDevice()})
	svc.now = func() time.Time { return now }

	const n = 8
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(id uint64) {
			defer wg.Done()
			_, err := svc.Start(context.Background(), id, 7, "127.0.0.1", "")
			errs <- err
		}(uint64(i + 1))
	}
	wg.Wait()
	close(errs)
	ok, conflict := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, domain.ErrConflict):
			conflict++
		default:
			t.Fatalf("意外错误：%v", err)
		}
	}
	if ok != 1 || conflict != n-1 {
		t.Fatalf("应恰好 1 路成功、其余冲突：ok=%d conflict=%d", ok, conflict)
	}
}

// N5：Start 计数前会调用回收（避免死会话永久占位）。
func TestLiveStartReapsBeforeCount(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	store := newFakeLiveStore()
	store.active[7] = 1 // 模拟库里还有一条「过期」会话占着并发位
	store.reaped = 1
	svc := NewLiveService(store).
		WithConfig(fakeLiveCfg{val: domain.DefaultLiveSettings()}).
		WithDevices(fakeDeviceLookup{device: usableDevice()})
	svc.now = func() time.Time { return now }
	if _, err := svc.Start(context.Background(), 1, 7, "127.0.0.1", ""); err != nil {
		t.Fatalf("回收后应能成功开流：%v", err)
	}
}

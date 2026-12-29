package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"monitoring/backend/internal/domain"
)

type fakeLiveStore struct {
	active  map[uint64]int
	created []domain.LiveSession
	ended   map[uint64]string
	month   uint64
	reaped  int64
	hb      map[uint64]time.Time
	err     error
}

func newFakeLiveStore() *fakeLiveStore {
	return &fakeLiveStore{active: map[uint64]int{}, ended: map[uint64]string{}, hb: map[uint64]time.Time{}}
}

func (f *fakeLiveStore) CreateLiveSession(_ context.Context, s domain.LiveSession, _ []byte) (uint64, error) {
	if f.err != nil {
		return 0, f.err
	}
	id := uint64(len(f.created) + 1)
	s.ID = id
	f.created = append(f.created, s)
	f.active[s.DeviceID]++ // 建会话即占用一路并发（与真实库一致，且受服务 mutex 保护）
	return id, nil
}
func (f *fakeLiveStore) CountActiveLiveSessions(_ context.Context) (int64, error) {
	total := 0
	for _, n := range f.active {
		total += n
	}
	return int64(total), f.err
}

func (f *fakeLiveStore) ReapIdleLiveSessions(context.Context, time.Time, time.Time) (int64, error) {
	if f.err != nil {
		return 0, f.err
	}
	// 只有真的回收到了过期会话才释放并发位（reaped 是测试注入的回收条数）
	if f.reaped > 0 {
		for k := range f.active {
			f.active[k] = 0
		}
		n := f.reaped
		f.reaped = 0
		return n, nil
	}
	return 0, nil
}
func (f *fakeLiveStore) GetLiveSession(_ context.Context, _, id uint64) (domain.LiveSession, error) {
	if len(f.created) == 0 || f.created[id-1].ID != id {
		return domain.LiveSession{}, domain.ErrNotFound
	}
	return f.created[id-1], nil
}
func (f *fakeLiveStore) TouchLiveHeartbeat(_ context.Context, _, id uint64, at time.Time) error {
	if f.err != nil {
		return f.err
	}
	if len(f.created) == 0 || f.created[id-1].ID != id {
		return domain.ErrNotFound
	}
	f.hb[id] = at
	return nil
}
func (f *fakeLiveStore) EndLiveSession(_ context.Context, _, id uint64, _ time.Time, reason string) error {
	if f.err != nil {
		return f.err
	}
	if _, ok := f.ended[id]; !ok && len(f.created) > 0 && f.created[id-1].ID == id {
		f.ended[id] = reason
		return nil
	}
	if len(f.created) == 0 || f.created[id-1].ID != id {
		return domain.ErrNotFound
	}
	return nil
}
func (f *fakeLiveStore) MonthLiveBytes(_ context.Context, _ time.Time) (uint64, error) {
	return f.month, f.err
}

// fakeDeviceLookup 设备归属查询；返回值决定设备是否可用（26 号 N4）。
type fakeDeviceLookup struct {
	device domain.Device
	err    error
}

func (f fakeDeviceLookup) Get(context.Context, uint64, uint64) (domain.Device, error) {
	return f.device, f.err
}

type fakeLiveCfg struct {
	val domain.LiveSettings
}

func (f fakeLiveCfg) LiveSettings(context.Context) (domain.LiveSettings, error) { return f.val, nil }

// usableDevice 一个满足「启用 + 支持实时 + 允许桥接」的设备。
func usableDevice() domain.Device {
	return domain.Device{
		ID: 7, Status: domain.DeviceStatusEnabled,
		Capabilities: domain.CapLive | domain.CapPlayback, LiveBridge: true,
	}
}

// testLiveSettings 测试用的实时取流设置。
func testLiveSettings() domain.LiveSettings {
	return domain.LiveSettings{
		MaxConcurrent: 1, DefaultProfile: "sub", MonthlyBudgetGB: 500, SessionMaxMin: 30,
	}
}

// 并发上限 1：第 2 路请求必须冲突。
func TestLiveStartConcurrentLimit(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	store := newFakeLiveStore()
	svc := NewLiveService(store).
		WithConfig(fakeLiveCfg{val: domain.DefaultLiveSettings()}).
		WithDevices(fakeDeviceLookup{device: usableDevice()})
	svc.now = func() time.Time { return now }

	if _, err := svc.Start(context.Background(), 1, 7, "127.0.0.1", "webrtc"); err != nil {
		t.Fatalf("首次开始应成功：%v", err)
	}
	store.active[7] = 1
	if _, err := svc.Start(context.Background(), 2, 7, "127.0.0.1", "webrtc"); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("并发上限应返回 ErrConflict，实际 %v", err)
	}
}

// 月流量护栏：超配额 70% 时返回降级原因，且不阻断开始。
func TestLiveStartMonthGuard(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	store := newFakeLiveStore()
	store.month = uint64(400) * 1024 * 1024 * 1024 // 400GB / 500GB = 80%
	svc := NewLiveService(store).
		WithConfig(fakeLiveCfg{val: testLiveSettings()}).
		WithDevices(fakeDeviceLookup{device: usableDevice()})
	svc.now = func() time.Time { return now }
	res, err := svc.Start(context.Background(), 1, 7, "127.0.0.1", "webrtc")
	if err != nil {
		t.Fatalf("开始应成功：%v", err)
	}
	if !res.Degraded || res.DegradeReason == "" {
		t.Fatalf("超过 70%% 应降级并给出原因：%+v", res)
	}
}

// 心跳：未超时长上限时只刷新；超限时回收并结束会话。
func TestLiveHeartbeat(t *testing.T) {
	start := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	store := newFakeLiveStore()
	store.created = append(store.created, domain.LiveSession{
		ID: 1, ClientDeviceID: 1, DeviceID: 7, Transport: "webrtc",
		StartedAt: start, LastHeartbeat: &start,
	})
	svc := NewLiveService(store).
		WithConfig(fakeLiveCfg{val: testLiveSettings()}).
		WithDevices(fakeDeviceLookup{device: usableDevice()})
	// 距开始 31 分钟 → 超过上限，心跳时应被回收
	svc.now = func() time.Time { return start.Add(31 * time.Minute) }
	got, err := svc.Heartbeat(context.Background(), 1, 1)
	if err != nil {
		t.Fatalf("心跳应成功：%v", err)
	}
	if got.EndReason != domain.LiveEndMaxDur || got.EndedAt == nil {
		t.Fatalf("超限时应被回收：%+v", got)
	}
	if store.ended[1] != domain.LiveEndMaxDur {
		t.Fatalf("结束原因应为 max_dur，实际 %q", store.ended[1])
	}
}

func TestLiveStop(t *testing.T) {
	store := newFakeLiveStore()
	store.created = append(store.created, domain.LiveSession{ID: 1, ClientDeviceID: 1, DeviceID: 7})
	svc := NewLiveService(store).
		WithConfig(fakeLiveCfg{val: domain.DefaultLiveSettings()}).
		WithDevices(fakeDeviceLookup{device: usableDevice()})
	if err := svc.Stop(context.Background(), 1, 1); err != nil {
		t.Fatalf("停止应成功：%v", err)
	}
	if store.ended[1] != domain.LiveEndClient {
		t.Fatalf("结束原因应为 client，实际 %q", store.ended[1])
	}
}

// 参数校验：clientID/deviceID 为 0 必须报参数错误。
func TestLiveValidation(t *testing.T) {
	svc := NewLiveService(newFakeLiveStore()).WithDevices(fakeDeviceLookup{device: usableDevice()})
	if _, err := svc.Start(context.Background(), 0, 7, "127.0.0.1", ""); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("clientID=0 应报参数错误，实际 %v", err)
	}
	if err := svc.Stop(context.Background(), 1, 0); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("id=0 应报参数错误，实际 %v", err)
	}
}

// transport 缺省为 webrtc。
func TestLiveStartDefaultTransport(t *testing.T) {
	store := newFakeLiveStore()
	svc := NewLiveService(store).
		WithConfig(fakeLiveCfg{val: domain.DefaultLiveSettings()}).
		WithDevices(fakeDeviceLookup{device: usableDevice()})
	svc.now = func() time.Time { return time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC) }
	res, err := svc.Start(context.Background(), 1, 7, "127.0.0.1", "")
	if err != nil {
		t.Fatalf("开始应成功：%v", err)
	}
	if res.Session.Transport != domain.LiveTransportWebRTC {
		t.Fatalf("transport 缺省应为 webrtc，实际 %q", res.Session.Transport)
	}
}

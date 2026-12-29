package service_test

import (
	"context"
	"testing"
	"time"

	"monitoring/backend/internal/admin/service"
	"monitoring/backend/internal/domain"
)

type fakeOverview struct {
	devices map[int8]int64
	clients map[int8]int64
	active  int64
	bytes   uint64
}

func (f fakeOverview) DeviceCountByStatus(context.Context) (map[int8]int64, error) {
	return f.devices, nil
}

func (f fakeOverview) ClientCountByStatus(context.Context) (map[int8]int64, error) {
	return f.clients, nil
}

func (f fakeOverview) CountActiveLiveSessions(context.Context) (int64, error) { return f.active, nil }

func (f fakeOverview) MonthLiveBytes(context.Context, time.Time) (uint64, error) { return f.bytes, nil }

// 概览要带出实时会话数与本月出流量（P2 可观测指标）。
func TestOverviewIncludesLiveMetrics(t *testing.T) {
	store := fakeOverview{
		devices: map[int8]int64{domain.DeviceStatusEnabled: 2},
		clients: map[int8]int64{domain.ClientStatusPending: 1},
		active:  3, bytes: 4096,
	}
	out, err := service.NewOverviewService(store, nil).Load(context.Background())
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if out.LiveActive != 3 || out.LiveBytesMonth != 4096 {
		t.Fatalf("实时指标没带出来: %+v", out)
	}
	if out.DevicesTotal != 2 || out.ClientsPending != 1 {
		t.Fatalf("原有计数不对: %+v", out)
	}
}

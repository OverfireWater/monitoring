package service

import (
	"context"
	"time"

	"monitoring/backend/internal/domain"
)

// OverviewStore 概览数据端口。
type OverviewStore interface {
	DeviceCountByStatus(ctx context.Context) (map[int8]int64, error)
	ClientCountByStatus(ctx context.Context) (map[int8]int64, error)
	CountActiveLiveSessions(ctx context.Context) (int64, error)
	MonthLiveBytes(ctx context.Context, monthStart time.Time) (uint64, error)
}

// Overview 概览数据（15 号菜单「概览」）。
type Overview struct {
	DevicesTotal   int64
	DevicesEnabled int64
	ClientsPending int64
	ClientsTotal   int64
	// LiveActive 当前未结束的媒体会话数；LiveBytesMonth 本月累计出流量（字节）。
	LiveActive     int64
	LiveBytesMonth uint64
	RecentAudits   []domain.AuditLog
}

// OverviewService 概览用例。
type OverviewService struct {
	store  OverviewStore
	audits AuditStore // 可为 nil：只返回计数
}

// NewOverviewService 构造概览服务。
func NewOverviewService(store OverviewStore, audits AuditStore) *OverviewService {
	return &OverviewService{store: store, audits: audits}
}

// Load 汇总设备与客户端数量。
func (s *OverviewService) Load(ctx context.Context) (Overview, error) {
	devices, err := s.store.DeviceCountByStatus(ctx)
	if err != nil {
		return Overview{}, err
	}
	clients, err := s.store.ClientCountByStatus(ctx)
	if err != nil {
		return Overview{}, err
	}
	var out Overview
	now := time.Now()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	active, err := s.store.CountActiveLiveSessions(ctx)
	if err != nil {
		return Overview{}, err
	}
	liveBytes, err := s.store.MonthLiveBytes(ctx, monthStart)
	if err != nil {
		return Overview{}, err
	}
	out.LiveActive, out.LiveBytesMonth = active, liveBytes
	for status, n := range devices {
		out.DevicesTotal += n
		if status == domain.DeviceStatusEnabled {
			out.DevicesEnabled += n
		}
	}
	for status, n := range clients {
		out.ClientsTotal += n
		if status == domain.ClientStatusPending {
			out.ClientsPending += n
		}
	}
	if s.audits != nil {
		logs, _, err := s.audits.List(ctx, domain.AuditFilter{Limit: 5})
		if err != nil {
			return Overview{}, err
		}
		out.RecentAudits = logs
	}
	return out, nil
}

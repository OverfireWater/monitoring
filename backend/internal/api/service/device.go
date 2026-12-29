package service

import (
	"context"

	"monitoring/backend/internal/domain"
)

// DeviceReader 设备读取端口（consumer-side interface，由 repo 实现，见 21 号 R3）。
type DeviceReader interface {
	List(ctx context.Context, q domain.DeviceListQuery) ([]domain.Device, int64, error)
	Get(ctx context.Context, id uint64) (domain.Device, error)
	GetForClient(ctx context.Context, clientID, id uint64) (domain.Device, error)
	HasEnabledCapability(ctx context.Context, clientID uint64, bit uint32) (bool, error)
}

// DeviceService 设备用例：只做业务校验与编排，不碰 HTTP 与 SQL。
type DeviceService struct{ reader DeviceReader }

// NewDeviceService 构建设备服务。
func NewDeviceService(reader DeviceReader) *DeviceService {
	return &DeviceService{reader: reader}
}

// List 列设备：负数分页一律判为参数错误，其余交给 repo 的白名单与上限。
func (s *DeviceService) List(ctx context.Context, q domain.DeviceListQuery) ([]domain.Device, int64, error) {
	if q.ClientID == 0 {
		return nil, 0, domain.ErrForbidden
	}
	if q.Offset < 0 || q.Limit < 0 {
		return nil, 0, domain.ErrValidation
	}
	return s.reader.List(ctx, q)
}

// Get 取单个设备：只允许访问已授权给该客户端的设备（13 号 M8 #4）。
func (s *DeviceService) Get(ctx context.Context, clientID, id uint64) (domain.Device, error) {
	if clientID == 0 {
		return domain.Device{}, domain.ErrForbidden
	}
	if id == 0 {
		return domain.Device{}, domain.ErrValidation
	}
	return s.reader.GetForClient(ctx, clientID, id)
}

// HasEnabledCapability 该客户端名下是否有启用且具备指定能力的设备（供告警等按能力分流的入口使用）。
func (s *DeviceService) HasEnabledCapability(ctx context.Context, clientID uint64, bit uint32) (bool, error) {
	if clientID == 0 {
		return false, domain.ErrForbidden
	}
	return s.reader.HasEnabledCapability(ctx, clientID, bit)
}

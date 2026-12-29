package handler

import (
	"context"

	"monitoring/backend/internal/domain"
)

// DeviceService 设备用例端口（handler 只依赖接口，见 21 号 R3）。
type DeviceService interface {
	List(ctx context.Context, q domain.DeviceListQuery) ([]domain.Device, int64, error)
	Get(ctx context.Context, clientID, id uint64) (domain.Device, error)
	HasEnabledCapability(ctx context.Context, clientID uint64, bit uint32) (bool, error)
}

// CredentialService 设备凭据下发端口（25 日 4 号 M2）。
type CredentialService interface {
	Get(ctx context.Context, clientID, id uint64) (domain.Device, string, error)
}

// HealthService 健康检查端口。
type HealthService interface {
	Check(ctx context.Context) error
}

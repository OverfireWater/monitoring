package handler

import (
	"context"

	"monitoring/backend/internal/admin/service"
	"monitoring/backend/internal/domain"
)

// DeviceService 管理端设备用例端口（依赖倒置，见 21 号 R3）。
type DeviceService interface {
	List(ctx context.Context, q domain.DeviceListQuery) ([]domain.Device, int64, error)
	Get(ctx context.Context, id uint64) (domain.Device, error)
	Update(ctx context.Context, id, adminID uint64, ip string, u domain.DeviceUpdate) error
}

// SessionService 管理端会话端口。
type SessionService interface {
	Login(ctx context.Context, username, password, ip, ua string) (service.LoginResult, error)
	Logout(ctx context.Context, adminID uint64, token, ip string) error
	Me(ctx context.Context, adminID uint64) (domain.Admin, error)
	UpdateProfile(ctx context.Context, adminID uint64, displayName, ip string) (domain.Admin, error)
	ChangePassword(ctx context.Context, adminID uint64, currentPassword, newPassword, token, ip string) error
}

// ClientService 客户端准入端口。
type ClientService interface {
	List(ctx context.Context, status *int8, limit, offset int) ([]domain.ClientDevice, int64, error)
	Approve(ctx context.Context, id, adminID uint64, ip string) error
	Disable(ctx context.Context, id, adminID uint64, ip, reason string) error
	Reset(ctx context.Context, id, adminID uint64, ip string) error
	ListDeviceAccess(ctx context.Context, clientID uint64) ([]domain.DeviceAccess, error)
	AuthorizeDevice(ctx context.Context, clientID, deviceID, adminID uint64, ip string) error
	RevokeDevice(ctx context.Context, clientID, deviceID, adminID uint64, ip string) error
}

// AuditService 审计查询端口。
type AuditService interface {
	List(ctx context.Context, q service.AuditQuery) ([]domain.AuditLog, int64, error)
}

// OverviewService 概览端口。
type OverviewService interface {
	Load(ctx context.Context) (service.Overview, error)
}

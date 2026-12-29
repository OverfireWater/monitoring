package httpapi

import "context"

// 客户端票据与管理端会话的 Header/Cookie 名（20 号 M7-1：两套名不能相同）。
const (
	AdminCookieName  = "mn_admin"
	CSRFCookieName   = "mn_csrf"
	CSRFHeaderName   = "X-CSRF-Token"
	DeviceAuthScheme = "Device"
)

// TicketVerifier 客户端票据校验端口（实现见 14 号，落地于 `internal/repo` 的会话仓储）。
type TicketVerifier interface {
	VerifyTicket(ctx context.Context, ticket string) (clientDeviceID uint64, err error)
}

// AdminAuthenticator 管理端会话校验端口（实现见 13 号）。
type AdminAuthenticator interface {
	VerifySession(ctx context.Context, token string) (adminID uint64, err error)
}

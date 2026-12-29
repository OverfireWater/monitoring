package service

import "context"

// Pinger 数据库可用性探测端口。
type Pinger interface {
	Ping(ctx context.Context) error
}

// HealthService 健康检查用例。
type HealthService struct{ pinger Pinger }

// NewHealthService 构造健康检查服务。
func NewHealthService(p Pinger) *HealthService { return &HealthService{pinger: p} }

// Check 探测依赖是否可用。
func (s *HealthService) Check(ctx context.Context) error { return s.pinger.Ping(ctx) }

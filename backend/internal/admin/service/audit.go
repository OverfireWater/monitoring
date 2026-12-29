package service

import (
	"context"
	"time"

	"monitoring/backend/internal/domain"
)

// AuditStore 审计查询端口。
type AuditStore interface {
	List(ctx context.Context, f domain.AuditFilter) ([]domain.AuditLog, int64, error)
}

// AuditService 审计查询用例。
type AuditService struct{ store AuditStore }

// NewAuditService 构造审计服务。
func NewAuditService(store AuditStore) *AuditService { return &AuditService{store: store} }

// AuditQuery 审计查询参数（时间范围含起止）。
type AuditQuery struct {
	Action     string
	TargetType string
	TargetID   string
	From       *time.Time
	To         *time.Time
	Limit      int
	Offset     int
}

// List 查询审计日志。
func (s *AuditService) List(ctx context.Context, q AuditQuery) ([]domain.AuditLog, int64, error) {
	if q.Offset < 0 || q.Limit < 0 {
		return nil, 0, domain.ErrValidation
	}
	if q.From != nil && q.To != nil && q.To.Before(*q.From) {
		return nil, 0, domain.ErrValidation
	}
	return s.store.List(ctx, domain.AuditFilter{
		Action: q.Action, TargetType: q.TargetType, TargetID: q.TargetID,
		From: q.From, To: q.To, Limit: q.Limit, Offset: q.Offset,
	})
}

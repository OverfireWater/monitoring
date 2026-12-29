package service_test

import (
	"context"

	"monitoring/backend/internal/domain"
)

// fakeAudit 记录准入服务写入的审计事件（14 号 M7）。
type fakeAudit struct {
	events []domain.AuditLog
	err    error
}

func (f *fakeAudit) Write(_ context.Context, e domain.AuditLog) error {
	if f.err != nil {
		return f.err
	}
	f.events = append(f.events, e)
	return nil
}

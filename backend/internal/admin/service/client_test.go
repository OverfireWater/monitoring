package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	adminservice "monitoring/backend/internal/admin/service"
	"monitoring/backend/internal/domain"
)

type fakeClientStore struct {
	items   map[uint64]domain.ClientDevice
	setArgs []int8
}

func newClientStore() *fakeClientStore {
	return &fakeClientStore{items: map[uint64]domain.ClientDevice{
		1: {ID: 1, FPHash: "a", Status: domain.ClientStatusPending},
		2: {ID: 2, FPHash: "b", Status: domain.ClientStatusApproved},
	}}
}

func (f *fakeClientStore) RevokeSessions(_ context.Context, _ uint64, _ time.Time) error { return nil }

func (f *fakeClientStore) ResetToPending(_ context.Context, id uint64, _ time.Time) error {
	c, ok := f.items[id]
	if !ok {
		return domain.ErrNotFound
	}
	c.Status = domain.ClientStatusPending
	c.DisabledReason = ""
	f.items[id] = c
	return nil
}

func (f *fakeClientStore) List(_ context.Context, _ *int8, _, _ int) ([]domain.ClientDevice, int64, error) {
	return nil, 0, nil
}

func (f *fakeClientStore) GetByID(_ context.Context, id uint64) (domain.ClientDevice, error) {
	c, ok := f.items[id]
	if !ok {
		return domain.ClientDevice{}, domain.ErrNotFound
	}
	return c, nil
}

func (f *fakeClientStore) ListDeviceAccess(_ context.Context, _ uint64) ([]domain.DeviceAccess, error) {
	return nil, nil
}

func (f *fakeClientStore) SetStatus(
	_ context.Context, id uint64, expect *int8, status int8, reason string, _ uint64, _ time.Time,
) error {
	c, ok := f.items[id]
	if !ok {
		return domain.ErrNotFound
	}
	if expect != nil && c.Status != *expect {
		return domain.ErrConflict
	}
	c.Status = status
	c.DisabledReason = reason
	f.items[id] = c
	f.setArgs = append(f.setArgs, status)
	return nil
}

type fakeTx struct {
	calls int
	fail  error
}

func (f *fakeTx) Transaction(ctx context.Context, fn func(ctx context.Context) error) error {
	f.calls++
	if err := fn(ctx); err != nil {
		return err
	}
	return f.fail
}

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

func TestApproveWritesStatusAndAudit(t *testing.T) {
	store, tx, audit := newClientStore(), &fakeTx{}, &fakeAudit{}
	svc := adminservice.NewClientService(store, tx, audit, nil)
	if err := svc.Approve(context.Background(), 1, 9, "10.0.0.1"); err != nil {
		t.Fatalf("放行失败: %v", err)
	}
	if store.items[1].Status != domain.ClientStatusApproved || tx.calls != 1 {
		t.Fatalf("状态=%d tx=%d", store.items[1].Status, tx.calls)
	}
	if len(audit.events) != 1 || audit.events[0].Action != "client.approve" || audit.events[0].ActorID != 9 {
		t.Fatalf("审计不符: %+v", audit.events)
	}
}

func TestApproveConflict(t *testing.T) {
	store, tx, audit := newClientStore(), &fakeTx{}, &fakeAudit{}
	svc := adminservice.NewClientService(store, tx, audit, nil)
	if err := svc.Approve(context.Background(), 2, 9, "ip"); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("已放行再放行 err=%v，应 ErrConflict", err)
	}
	if len(audit.events) != 0 {
		t.Fatalf("冲突不应写审计")
	}
}

func TestDisableRequiresReason(t *testing.T) {
	store, tx, audit := newClientStore(), &fakeTx{}, &fakeAudit{}
	svc := adminservice.NewClientService(store, tx, audit, nil)
	if err := svc.Disable(context.Background(), 2, 9, "ip", "  "); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("空原因 err=%v，应 ErrValidation", err)
	}
	if err := svc.Disable(context.Background(), 2, 9, "ip", "违规使用"); err != nil {
		t.Fatalf("禁用失败: %v", err)
	}
	if store.items[2].Status != domain.ClientStatusDisabled || store.items[2].DisabledReason != "违规使用" {
		t.Fatalf("禁用结果不符: %+v", store.items[2])
	}
	if len(audit.events) != 1 || audit.events[0].Action != "client.disable" {
		t.Fatalf("审计不符: %+v", audit.events)
	}
}

func TestAuditFailureFailsUseCase(t *testing.T) {
	store, tx, audit := newClientStore(), &fakeTx{}, &fakeAudit{err: errors.New("audit down")}
	svc := adminservice.NewClientService(store, tx, audit, nil)
	if err := svc.Approve(context.Background(), 1, 9, "ip"); err == nil {
		t.Fatalf("审计失败时用例必须失败")
	}
}

// 解绑：禁用/已放行 → pending，并写 client.reset 审计；已 pending 时冲突。
func TestReset(t *testing.T) {
	store, tx, audit := newClientStore(), &fakeTx{}, &fakeAudit{}
	store.items[3] = domain.ClientDevice{ID: 3, Status: domain.ClientStatusDisabled, DisabledReason: "违规"}
	svc := adminservice.NewClientService(store, tx, audit, nil)
	if err := svc.Reset(context.Background(), 3, 9, "ip"); err != nil {
		t.Fatalf("解绑失败: %v", err)
	}
	if store.items[3].Status != domain.ClientStatusPending || store.items[3].DisabledReason != "" {
		t.Fatalf("解绑结果不符: %+v", store.items[3])
	}
	if len(audit.events) != 1 || audit.events[0].Action != "client.reset" {
		t.Fatalf("审计不符: %+v", audit.events)
	}
	if err := svc.Reset(context.Background(), 1, 9, "ip"); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("pending 再解绑 err=%v，应 ErrConflict", err)
	}
}

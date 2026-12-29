package service_test

import (
	"context"
	"errors"
	"testing"

	adminservice "monitoring/backend/internal/admin/service"
	"monitoring/backend/internal/domain"
)

type fakeUpdater struct {
	items   map[uint64]domain.Device
	updated []domain.DeviceUpdate
	err     error
}

func (f *fakeUpdater) List(_ context.Context, _ domain.DeviceListQuery) ([]domain.Device, int64, error) {
	return nil, 0, nil
}

func (f *fakeUpdater) Get(_ context.Context, id uint64) (domain.Device, error) {
	d, ok := f.items[id]
	if !ok {
		return domain.Device{}, domain.ErrNotFound
	}
	return d, nil
}

func (f *fakeUpdater) Update(_ context.Context, _ uint64, u domain.DeviceUpdate) error {
	if f.err != nil {
		return f.err
	}
	f.updated = append(f.updated, u)
	return nil
}

func ptrStr(v string) *string { return &v }

func TestDeviceUpdateAlias(t *testing.T) {
	up := &fakeUpdater{items: map[uint64]domain.Device{1: {ID: 1, Alias: "旧名"}}}
	audit := &fakeAudit{}
	svc := adminservice.NewDeviceService(up, up, &fakeTx{}, audit)
	if err := svc.Update(context.Background(), 1, 9, "ip", domain.DeviceUpdate{Alias: ptrStr("  客厅  ")}); err != nil {
		t.Fatalf("更新失败: %v", err)
	}
	if len(up.updated) != 1 || up.updated[0].Alias == nil || *up.updated[0].Alias != "客厅" {
		t.Fatalf("别名未 trim: %+v", up.updated)
	}
	if len(audit.events) != 1 || audit.events[0].Action != "device.alias.update" {
		t.Fatalf("别名更新审计动作应为 device.alias.update: %+v", audit.events)
	}
	// 同时改别名与状态时仍记为 device.update（避免按动作过滤时漏掉状态变更）
	up2, audit2 := &fakeUpdater{items: map[uint64]domain.Device{1: {ID: 1}}}, &fakeAudit{}
	svc2 := adminservice.NewDeviceService(up2, up2, &fakeTx{}, audit2)
	status := domain.DeviceStatusDisabled
	mixed := domain.DeviceUpdate{Alias: ptrStr("新名"), Status: &status}
	if err := svc2.Update(context.Background(), 1, 9, "ip", mixed); err != nil {
		t.Fatalf("混合更新失败: %v", err)
	}
	if len(audit2.events) != 1 || audit2.events[0].Action != "device.update" {
		t.Fatalf("混合字段审计动作应为 device.update: %+v", audit2.events)
	}
}

func TestDeviceUpdateValidation(t *testing.T) {
	up := &fakeUpdater{items: map[uint64]domain.Device{1: {ID: 1}}}
	svc := adminservice.NewDeviceService(up, up, &fakeTx{}, &fakeAudit{})
	if err := svc.Update(context.Background(), 1, 9, "ip", domain.DeviceUpdate{}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("空更新 err=%v，应 ErrValidation", err)
	}
	blank := domain.DeviceUpdate{Alias: ptrStr("  ")}
	if err := svc.Update(context.Background(), 1, 9, "ip", blank); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("空别名 err=%v，应 ErrValidation", err)
	}
	badStatus := int8(9)
	badUpdate := domain.DeviceUpdate{Status: &badStatus}
	if err := svc.Update(context.Background(), 1, 9, "ip", badUpdate); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("非法状态 err=%v，应 ErrValidation", err)
	}
	missing := domain.DeviceUpdate{Alias: ptrStr("x")}
	if err := svc.Update(context.Background(), 2, 9, "ip", missing); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("不存在 err=%v，应 ErrNotFound", err)
	}
}

func TestDeviceUpdateAuditFailure(t *testing.T) {
	up := &fakeUpdater{items: map[uint64]domain.Device{1: {ID: 1}}}
	svc := adminservice.NewDeviceService(up, up, &fakeTx{}, &fakeAudit{err: errors.New("audit down")})
	if err := svc.Update(context.Background(), 1, 9, "ip", domain.DeviceUpdate{Alias: ptrStr("客厅")}); err == nil {
		t.Fatalf("审计失败时更新必须失败")
	}
}

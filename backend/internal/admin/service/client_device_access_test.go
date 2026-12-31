package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	adminservice "monitoring/backend/internal/admin/service"
	"monitoring/backend/internal/domain"
)

// fakeDeviceAccess 实现 DeviceGranter 端口（D4 按设备授权/撤销）。
type fakeDeviceAccess struct {
	devices map[uint64]domain.Device
	access  map[uint64]map[uint64]bool
}

func newFakeDeviceAccess(deviceIDs ...uint64) *fakeDeviceAccess {
	f := &fakeDeviceAccess{devices: map[uint64]domain.Device{}, access: map[uint64]map[uint64]bool{}}
	for _, id := range deviceIDs {
		f.devices[id] = domain.Device{ID: id, Alias: "cam", Status: domain.DeviceStatusEnabled}
	}
	return f
}

func (f *fakeDeviceAccess) GrantAllDevices(_ context.Context, _, _ uint64) error { return nil }

func (f *fakeDeviceAccess) Get(_ context.Context, id uint64) (domain.Device, error) {
	d, ok := f.devices[id]
	if !ok {
		return domain.Device{}, domain.ErrNotFound
	}
	return d, nil
}

func (f *fakeDeviceAccess) GrantDevice(
	_ context.Context, clientID, deviceID, _ uint64, _ time.Time,
) error {
	if f.access[clientID] == nil {
		f.access[clientID] = map[uint64]bool{}
	}
	f.access[clientID][deviceID] = true
	return nil
}

func (f *fakeDeviceAccess) RevokeDevice(_ context.Context, clientID, deviceID uint64) error {
	delete(f.access[clientID], deviceID)
	return nil
}

func (f *fakeDeviceAccess) RevokeAllDevices(_ context.Context, clientID uint64) error {
	delete(f.access, clientID)
	return nil
}

func accessSvc(store *fakeClientStore, dev *fakeDeviceAccess, audit *fakeAudit) *adminservice.ClientService {
	return adminservice.NewClientService(store, &fakeTx{}, audit, dev)
}

// 已放行客户端授权设备：写入授权并写 client.device.grant 审计（detail 只有 deviceId）。
func TestAuthorizeDeviceWritesAccessAndAudit(t *testing.T) {
	store, dev, audit := newClientStore(), newFakeDeviceAccess(10), &fakeAudit{}
	if err := accessSvc(store, dev, audit).AuthorizeDevice(context.Background(), 2, 10, 9, "10.0.0.1"); err != nil {
		t.Fatalf("授权失败: %v", err)
	}
	if !dev.access[2][10] {
		t.Fatalf("未写入授权: %+v", dev.access)
	}
	if len(audit.events) != 1 {
		t.Fatalf("审计条数=%d，应 1", len(audit.events))
	}
	ev := audit.events[0]
	if ev.Action != "client.device.grant" || ev.TargetType != "client" || ev.TargetID != "2" || ev.ActorID != 9 {
		t.Fatalf("审计字段不符: %+v", ev)
	}
	var detail map[string]uint64
	if err := json.Unmarshal([]byte(ev.Detail), &detail); err != nil || detail["deviceId"] != 10 {
		t.Fatalf("审计 detail 应含 deviceId=10：%q err=%v", ev.Detail, err)
	}
}

// 重复授权幂等：不报错、不重复写授权。
func TestAuthorizeDeviceIdempotent(t *testing.T) {
	store, dev, audit := newClientStore(), newFakeDeviceAccess(10), &fakeAudit{}
	svc := accessSvc(store, dev, audit)
	for i := 0; i < 2; i++ {
		if err := svc.AuthorizeDevice(context.Background(), 2, 10, 9, "ip"); err != nil {
			t.Fatalf("第 %d 次授权失败: %v", i+1, err)
		}
	}
	if !dev.access[2][10] || len(audit.events) != 2 {
		t.Fatalf("重复授权结果不符: access=%+v audits=%d", dev.access, len(audit.events))
	}
}

// 待审核/已禁用客户端也可授权：先申请后授权的顺序不再报状态冲突（2026-12-31 修复）。
func TestAuthorizeDeviceAllowsAnyStatus(t *testing.T) {
	store, dev, audit := newClientStore(), newFakeDeviceAccess(10), &fakeAudit{}
	store.items[3] = domain.ClientDevice{ID: 3, Status: domain.ClientStatusDisabled}
	svc := accessSvc(store, dev, audit)
	for _, id := range []uint64{1, 3} {
		if err := svc.AuthorizeDevice(context.Background(), id, 10, 9, "ip"); err != nil {
			t.Fatalf("客户端 %d 授权失败: %v", id, err)
		}
		if !dev.access[id][10] {
			t.Fatalf("客户端 %d 未写入授权: %+v", id, dev.access)
		}
	}
	if len(audit.events) != 2 {
		t.Fatalf("审计条数=%d，应 2", len(audit.events))
	}
}

// 客户端或设备不存在 → ErrNotFound；非法参数 → ErrValidation。
func TestAuthorizeDeviceNotFound(t *testing.T) {
	store, dev, audit := newClientStore(), newFakeDeviceAccess(10), &fakeAudit{}
	svc := accessSvc(store, dev, audit)
	if err := svc.AuthorizeDevice(context.Background(), 404, 10, 9, "ip"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("客户端不存在 err=%v，应 ErrNotFound", err)
	}
	if err := svc.AuthorizeDevice(context.Background(), 2, 999, 9, "ip"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("设备不存在 err=%v，应 ErrNotFound", err)
	}
	if err := svc.AuthorizeDevice(context.Background(), 0, 10, 9, "ip"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("非法 clientId err=%v，应 ErrValidation", err)
	}
	if err := svc.AuthorizeDevice(context.Background(), 2, 0, 9, "ip"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("非法 deviceId err=%v，应 ErrValidation", err)
	}
}

// 撤销：已放行/已禁用客户端均可撤销；重复撤销幂等；写 client.device.revoke 审计。
func TestRevokeDevice(t *testing.T) {
	store, dev, audit := newClientStore(), newFakeDeviceAccess(10), &fakeAudit{}
	dev.access[2] = map[uint64]bool{10: true}
	store.items[3] = domain.ClientDevice{ID: 3, Status: domain.ClientStatusDisabled}
	dev.access[3] = map[uint64]bool{10: true}
	svc := accessSvc(store, dev, audit)
	for _, id := range []uint64{2, 3} {
		for i := 0; i < 2; i++ {
			if err := svc.RevokeDevice(context.Background(), id, 10, 9, "ip"); err != nil {
				t.Fatalf("客户端 %d 第 %d 次撤销失败: %v", id, i+1, err)
			}
		}
		if dev.access[id][10] {
			t.Fatalf("客户端 %d 授权未撤销", id)
		}
	}
	if len(audit.events) != 4 || audit.events[0].Action != "client.device.revoke" ||
		audit.events[0].TargetID != "2" {
		t.Fatalf("撤销审计不符: %+v", audit.events)
	}
}

// 待审核客户端也可撤销（解绑后遗留的授权必须能改回未授权）；设备不存在 → ErrNotFound。
func TestRevokeDeviceAllowsPendingAndRejectsMissingDevice(t *testing.T) {
	store, dev, audit := newClientStore(), newFakeDeviceAccess(10), &fakeAudit{}
	dev.access[1] = map[uint64]bool{10: true}
	svc := accessSvc(store, dev, audit)
	if err := svc.RevokeDevice(context.Background(), 1, 10, 9, "ip"); err != nil {
		t.Fatalf("pending 撤销失败: %v", err)
	}
	if dev.access[1][10] {
		t.Fatalf("pending 客户端授权未撤销")
	}
	if err := svc.RevokeDevice(context.Background(), 2, 999, 9, "ip"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("设备不存在 err=%v，应 ErrNotFound", err)
	}
	if len(audit.events) != 1 {
		t.Fatalf("审计条数=%d，应 1", len(audit.events))
	}
}

// 列表：客户端不存在 → ErrNotFound；存在时透传 repo 结果。
func TestListDeviceAccess(t *testing.T) {
	store, dev, audit := newClientStore(), newFakeDeviceAccess(10), &fakeAudit{}
	svc := accessSvc(store, dev, audit)
	if _, err := svc.ListDeviceAccess(context.Background(), 404); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("客户端不存在 err=%v，应 ErrNotFound", err)
	}
	if _, err := svc.ListDeviceAccess(context.Background(), 0); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("非法 id err=%v，应 ErrValidation", err)
	}
	if items, err := svc.ListDeviceAccess(context.Background(), 2); err != nil || items != nil {
		t.Fatalf("列表透传不符: items=%v err=%v", items, err)
	}
}

// 审计失败时授权用例失败（同一事务回滚）。
func TestAuthorizeDeviceAuditFailure(t *testing.T) {
	store, dev := newClientStore(), newFakeDeviceAccess(10)
	audit := &fakeAudit{err: errors.New("audit down")}
	if err := accessSvc(store, dev, audit).AuthorizeDevice(context.Background(), 2, 10, 9, "ip"); err == nil {
		t.Fatalf("审计失败时用例必须失败")
	}
}

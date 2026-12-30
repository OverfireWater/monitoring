//go:build integration

// D4：按设备授权/撤销——列表状态、幂等授予、撤销后客户端不可见。
package repo

import (
	"context"
	"fmt"
	"testing"
	"time"

	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/model"
)

func accessByDevice(t *testing.T, items []domain.DeviceAccess) map[uint64]domain.DeviceAccess {
	t.Helper()
	out := make(map[uint64]domain.DeviceAccess, len(items))
	for _, item := range items {
		out[item.DeviceID] = item
	}
	return out
}

// listAccess 列授权状态并按 deviceId 建索引。
func listAccess(t *testing.T, clients *ClientRepo, clientID uint64) map[uint64]domain.DeviceAccess {
	t.Helper()
	items, err := clients.ListDeviceAccess(context.Background(), clientID)
	if err != nil {
		t.Fatalf("列设备授权失败: %v", err)
	}
	return accessByDevice(t, items)
}

func TestDeviceAccessListAndGrant(t *testing.T) {
	env := openTestDB(t)
	ids, clientID := isoFixture(t, env)
	ctx := context.Background()
	devices, clients := NewDeviceRepo(env.db), NewClientRepo(env.db)

	byID := listAccess(t, clients, clientID)
	for _, id := range ids {
		item, ok := byID[id]
		if !ok || item.Authorized || item.GrantedAt != nil {
			t.Fatalf("设备 %d 初始状态不符: %+v", id, item)
		}
	}

	// 授予第一台两次：幂等
	for i := 0; i < 2; i++ {
		if err := devices.GrantDevice(ctx, clientID, ids[0], 7, time.Now()); err != nil {
			t.Fatalf("第 %d 次授权失败: %v", i+1, err)
		}
	}
	byID = listAccess(t, clients, clientID)
	if item := byID[ids[0]]; !item.Authorized || item.GrantedAt == nil {
		t.Fatalf("设备 %d 应已授权: %+v", ids[0], item)
	}
	if item := byID[ids[1]]; item.Authorized {
		t.Fatalf("设备 %d 不应被授权: %+v", ids[1], item)
	}
	if _, err := devices.GetForClient(ctx, clientID, ids[0]); err != nil {
		t.Fatalf("授权后客户端应可取设备: %v", err)
	}
}

func TestDeviceAccessRevoke(t *testing.T) {
	env := openTestDB(t)
	ids, clientID := isoFixture(t, env)
	ctx := context.Background()
	devices, clients := NewDeviceRepo(env.db), NewClientRepo(env.db)
	if err := devices.GrantDevice(ctx, clientID, ids[0], 7, time.Now()); err != nil {
		t.Fatalf("授权失败: %v", err)
	}

	// 撤销两次：幂等；客户端列表/凭据路径不再可见该设备
	for i := 0; i < 2; i++ {
		if err := devices.RevokeDevice(ctx, clientID, ids[0]); err != nil {
			t.Fatalf("第 %d 次撤销失败: %v", i+1, err)
		}
	}
	if item := listAccess(t, clients, clientID)[ids[0]]; item.Authorized || item.GrantedAt != nil {
		t.Fatalf("设备 %d 撤销后状态不符: %+v", ids[0], item)
	}
	if _, err := devices.GetForClient(ctx, clientID, ids[0]); err != domain.ErrNotFound {
		t.Fatalf("撤销后 GetForClient err=%v，应 ErrNotFound", err)
	}
	if _, err := devices.GetPwdEnc(ctx, clientID, ids[0]); err != domain.ErrNotFound {
		t.Fatalf("撤销后 GetPwdEnc err=%v，应 ErrNotFound", err)
	}
	rows, total, err := devices.List(ctx, domain.DeviceListQuery{ClientID: clientID, Limit: 200})
	if err != nil || total != 0 || len(rows) != 0 {
		t.Fatalf("撤销后列表应不含该设备：total=%d len=%d err=%v", total, len(rows), err)
	}
}

func TestDeviceCreateGrantsApprovedClients(t *testing.T) {
	env := openTestDB(t)
	ctx := context.Background()
	devices, clients := NewDeviceRepo(env.db), NewClientRepo(env.db)
	now := time.Now()
	approvedID, err := clients.Create(ctx, domain.ClientDevice{
		FPHash: fmt.Sprintf("%064x", now.UnixNano()+21),
	}, nil)
	if err != nil {
		t.Fatalf("造已放行客户端失败: %v", err)
	}
	expectPending := domain.ClientStatusPending
	if err := clients.SetStatus(ctx, approvedID, &expectPending, domain.ClientStatusApproved, "", 1, now); err != nil {
		t.Fatalf("放行失败: %v", err)
	}
	pendingID, err := clients.Create(ctx, domain.ClientDevice{
		FPHash: fmt.Sprintf("%064x", now.UnixNano()+22),
	}, nil)
	if err != nil {
		t.Fatalf("造待审核客户端失败: %v", err)
	}
	deviceID, err := devices.Create(ctx, domain.Device{
		Brand: "it-auto", UID: fmt.Sprintf("auto-%d", now.UnixNano()), Status: 1,
	})
	if err != nil {
		t.Fatalf("造设备失败: %v", err)
	}
	t.Cleanup(func() {
		env.db.Unscoped().Where("device_id = ?", deviceID).Delete(&model.ClientDeviceAccess{})
		env.db.Unscoped().Where("id = ?", deviceID).Delete(&model.Device{})
		env.db.Unscoped().Where("id IN ?", []uint64{approvedID, pendingID}).Delete(&model.ClientDevice{})
	})
	if item := listAccess(t, clients, approvedID)[deviceID]; !item.Authorized {
		t.Fatalf("已放行客户端应自动获得新设备授权: %+v", item)
	}
	if item := listAccess(t, clients, pendingID)[deviceID]; item.Authorized {
		t.Fatalf("待审核客户端不应自动获得授权: %+v", item)
	}
}

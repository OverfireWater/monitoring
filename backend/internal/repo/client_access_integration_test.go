//go:build integration

// 13 号 M8 #4：客户端设备归属隔离、禁用即失效、条件状态更新。
package repo

import (
	"context"
	"fmt"
	"testing"
	"time"

	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/model"
)

// isoFixture 造两个设备 + 一个已放行客户端，返回 (devices, clientID)。
func isoFixture(t *testing.T, env *testEnv) ([]uint64, uint64) {
	t.Helper()
	ctx := context.Background()
	devices, clients := NewDeviceRepo(env.db), NewClientRepo(env.db)
	var ids []uint64
	for i := 0; i < 2; i++ {
		id, err := devices.Create(ctx, domain.Device{
			Brand: "it-iso", UID: fmt.Sprintf("d%d-%d", i, time.Now().UnixNano()), Status: 1,
		})
		if err != nil {
			t.Fatalf("造设备失败: %v", err)
		}
		ids = append(ids, id)
	}
	fp := fmt.Sprintf("%064x", time.Now().UnixNano())
	clientID, err := clients.Create(ctx, domain.ClientDevice{FPHash: fp}, nil)
	if err != nil {
		t.Fatalf("造客户端失败: %v", err)
	}
	expectPending := domain.ClientStatusPending
	if err := clients.SetStatus(ctx, clientID, &expectPending, domain.ClientStatusApproved, "", 1, time.Now()); err != nil {
		t.Fatalf("放行失败: %v", err)
	}
	t.Cleanup(func() {
		env.db.Unscoped().Where("id IN ?", ids).Delete(&model.Device{})
		env.db.Unscoped().Where("id = ?", clientID).Delete(&model.ClientDevice{})
		env.db.Unscoped().Where("client_device_id = ?", clientID).Delete(&model.ClientDeviceAccess{})
		env.db.Unscoped().Where("client_device_id = ?", clientID).Delete(&model.ClientSession{})
	})
	return ids, clientID
}

func TestClientDeviceIsolation(t *testing.T) {
	env := openTestDB(t)
	ids, clientID := isoFixture(t, env)
	ctx := context.Background()
	devices := NewDeviceRepo(env.db)

	// 未授权：列表为空、按 id 取不到
	rows, total, err := devices.List(ctx, domain.DeviceListQuery{ClientID: clientID, Limit: 50})
	if err != nil || total != 0 || len(rows) != 0 {
		t.Fatalf("未授权应看不到设备：total=%d len=%d err=%v", total, len(rows), err)
	}
	if _, err := devices.GetForClient(ctx, clientID, ids[0]); err != domain.ErrNotFound {
		t.Fatalf("未授权按 id 取 err=%v，应 ErrNotFound", err)
	}

	// 只授权第一个设备
	if err := env.db.Create(&model.ClientDeviceAccess{
		ClientDeviceID: clientID, DeviceID: ids[0], GrantedAt: time.Now(),
	}).Error; err != nil {
		t.Fatalf("授权失败: %v", err)
	}
	if _, err := devices.GetForClient(ctx, clientID, ids[0]); err != nil {
		t.Fatalf("已授权应可取: %v", err)
	}
	if _, err := devices.GetForClient(ctx, clientID, ids[1]); err != domain.ErrNotFound {
		t.Fatalf("未授权设备仍可读: err=%v", err)
	}
	rows, total, _ = devices.List(ctx, domain.DeviceListQuery{ClientID: clientID, Limit: 50})
	if total != 1 || len(rows) != 1 || rows[0].ID != ids[0] {
		t.Fatalf("列表应只含已授权设备：total=%d rows=%+v", total, rows)
	}
}

func TestDisableRevokesTicket(t *testing.T) {
	env := openTestDB(t)
	ids, clientID := isoFixture(t, env)
	ctx := context.Background()
	clients := NewClientRepo(env.db)
	_ = ids

	token := fmt.Sprintf("tk-%d", time.Now().UnixNano())
	if err := clients.CreateSession(ctx, clientID, domain.HashToken(token), nil, time.Now().Add(15*time.Minute)); err != nil {
		t.Fatalf("签票失败: %v", err)
	}
	sessions := NewSessionRepo(env.db)
	if id, err := sessions.VerifyTicket(ctx, token); err != nil || id != clientID {
		t.Fatalf("有效票据应通过：id=%d err=%v", id, err)
	}
	expectApproved := domain.ClientStatusApproved
	if err := clients.SetStatus(ctx, clientID, &expectApproved, domain.ClientStatusDisabled, "测试禁用", 1, time.Now()); err != nil {
		t.Fatalf("禁用失败: %v", err)
	}
	if _, err := sessions.VerifyTicket(ctx, token); err != domain.ErrNotFound {
		t.Fatalf("禁用后票据仍可用：err=%v", err)
	}
	// 条件更新：非 pending 再放行 → ErrConflict
	expectPending := domain.ClientStatusPending
	if err := clients.SetStatus(ctx, clientID, &expectPending, domain.ClientStatusApproved, "", 1, time.Now()); err != domain.ErrConflict {
		t.Fatalf("条件更新冲突 err=%v，应 ErrConflict", err)
	}
}

//go:build integration

// 客户端准入细节：IP 变化记录与稳定安装身份绑定。
package repo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"testing"
	"time"

	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/model"
)

func TestClientRecordSeen(t *testing.T) {
	env := openTestDB(t)
	clients := NewClientRepo(env.db)
	now := time.Now()
	fp := fmt.Sprintf("%064x", now.UnixNano()+11)
	ip := func(s string) []byte { return net.ParseIP(s).To16() }

	id, err := clients.Create(context.Background(), domain.ClientDevice{FPHash: fp}, nil)
	if err != nil {
		t.Fatalf("造客户端失败: %v", err)
	}
	t.Cleanup(func() {
		env.db.Unscoped().Where("client_device_id = ?", id).Delete(&model.ClientIPLog{})
		env.db.Unscoped().Where("id = ?", id).Delete(&model.ClientDevice{})
	})

	changed, err := clients.RecordSeen(context.Background(), id, ip("192.168.1.10"), now)
	if err != nil || !changed {
		t.Fatalf("首次记录 IP 应判定变化 changed=%v err=%v", changed, err)
	}
	changed, err = clients.RecordSeen(context.Background(), id, ip("192.168.1.10"), now.Add(time.Minute))
	if err != nil || changed {
		t.Fatalf("同 IP 再次访问不应判定变化 changed=%v err=%v", changed, err)
	}
	changed, err = clients.RecordSeen(context.Background(), id, ip("10.0.0.7"), now.Add(2*time.Minute))
	if err != nil || !changed {
		t.Fatalf("换 IP 应判定变化 changed=%v err=%v", changed, err)
	}

	var logs int64
	if err := env.db.Model(&model.ClientIPLog{}).Where("client_device_id = ?", id).Count(&logs).Error; err != nil {
		t.Fatalf("统计 IP 记录失败: %v", err)
	}
	if logs != 2 {
		t.Fatalf("IP 变化应写 2 条记录，实际 %d", logs)
	}

	got, err := clients.GetByID(context.Background(), id)
	if err != nil {
		t.Fatalf("回读失败: %v", err)
	}
	if got.LastSeenAt == nil || got.LastSeenAt.Before(now) {
		t.Fatalf("last_seen_at 未刷新: %+v", got.LastSeenAt)
	}
}

func TestClientBindInstallHash(t *testing.T) {
	env := openTestDB(t)
	clients := NewClientRepo(env.db)
	now := time.Now()
	fp := fmt.Sprintf("%064x", now.UnixNano()+13)
	install := fmt.Sprintf("%064x", now.UnixNano()+14)
	id, err := clients.Create(context.Background(), domain.ClientDevice{FPHash: fp}, nil)
	if err != nil {
		t.Fatalf("造客户端失败: %v", err)
	}
	t.Cleanup(func() { env.db.Unscoped().Where("id = ?", id).Delete(&model.ClientDevice{}) })

	if err := clients.BindInstallHash(context.Background(), id, install); err != nil {
		t.Fatalf("绑定安装身份失败: %v", err)
	}
	got, err := clients.GetByInstallHash(context.Background(), install)
	if err != nil {
		t.Fatalf("按安装身份回读失败: %v", err)
	}
	if got.ID != id || got.InstallHash == nil || *got.InstallHash != install {
		t.Fatalf("安装身份不符: %+v", got)
	}
	if err := clients.BindInstallHash(context.Background(), id, install); err != nil {
		t.Fatalf("重复绑定同一值应幂等: %v", err)
	}
	other := fmt.Sprintf("%064x", now.UnixNano()+15)
	if err := clients.BindInstallHash(context.Background(), id, other); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("绑定不同值 err=%v，应 ErrConflict", err)
	}
}

// Create 带非空 firstIP 时，设备行与首条 IP 记录必须同时落库（review-15e P8）。
func TestClientCreateWritesFirstIPLog(t *testing.T) {
	env := openTestDB(t)
	clients := NewClientRepo(env.db)
	now := time.Now()
	fp := fmt.Sprintf("%064x", now.UnixNano()+17)
	ip := net.ParseIP("198.51.100.9").To16()

	id, err := clients.Create(context.Background(), domain.ClientDevice{FPHash: fp}, ip)
	if err != nil {
		t.Fatalf("创建失败: %v", err)
	}
	t.Cleanup(func() {
		env.db.Unscoped().Where("client_device_id = ?", id).Delete(&model.ClientIPLog{})
		env.db.Unscoped().Where("id = ?", id).Delete(&model.ClientDevice{})
	})

	var logs []model.ClientIPLog
	if err := env.db.Where("client_device_id = ?", id).Find(&logs).Error; err != nil {
		t.Fatalf("读 ip_log 失败: %v", err)
	}
	if len(logs) != 1 {
		t.Fatalf("首条 IP 记录应为 1 行，实际 %d", len(logs))
	}
	if !bytes.Equal(logs[0].IP, ip) {
		t.Fatalf("IP 记录不符: %x", logs[0].IP)
	}
}

//go:build integration

// 客户端准入细节（14 号 D14-3 / M3）：IP 变化记录、不同 IP 计数、票据续期链起点。
package repo

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"testing"
	"time"

	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/model"
)

func TestClientRecordSeenAndDistinctIPs(t *testing.T) {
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

	n, err := clients.CountDistinctIPsSince(context.Background(), id, now.Add(-24*time.Hour))
	if err != nil || n != 2 {
		t.Fatalf("24h 内不同出口 IP 应为 2，实际 %d err=%v", n, err)
	}
	n, err = clients.CountDistinctIPsSince(context.Background(), id, now.Add(time.Hour))
	if err != nil || n != 0 {
		t.Fatalf("窗口外应为 0，实际 %d err=%v", n, err)
	}

	got, err := clients.GetByID(context.Background(), id)
	if err != nil {
		t.Fatalf("回读失败: %v", err)
	}
	if got.LastSeenAt == nil || got.LastSeenAt.Before(now) {
		t.Fatalf("last_seen_at 未刷新: %+v", got.LastSeenAt)
	}
}

func TestClientTicketChain(t *testing.T) {
	env := openTestDB(t)
	clients := NewClientRepo(env.db)
	now := time.Now()
	fp := fmt.Sprintf("%064x", now.UnixNano()+13)
	id, err := clients.Create(context.Background(), domain.ClientDevice{FPHash: fp}, nil)
	if err != nil {
		t.Fatalf("造客户端失败: %v", err)
	}
	t.Cleanup(func() { env.db.Unscoped().Where("id = ?", id).Delete(&model.ClientDevice{}) })

	chainAt := now.Add(-time.Hour).Truncate(time.Second)
	if err := clients.SetTicketChain(context.Background(), id, chainAt); err != nil {
		t.Fatalf("写续期链起点失败: %v", err)
	}
	got, err := clients.GetByID(context.Background(), id)
	if err != nil {
		t.Fatalf("回读失败: %v", err)
	}
	if got.TicketChainAt == nil || got.TicketChainAt.Sub(chainAt).Abs() > 2*time.Second {
		t.Fatalf("ticket_chain_at 不符: %+v（期望 %v）", got.TicketChainAt, chainAt)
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
	n, err := clients.CountDistinctIPsSince(context.Background(), id, now.Add(-time.Minute))
	if err != nil || n != 1 {
		t.Fatalf("distinct IP 应为 1，实际 %d err=%v", n, err)
	}
}

// DemoteToPending 单事务：状态回 pending + 票据全部吊销 + 清 approved_at/ticket_chain_at（review-14b 3）。
func TestClientDemoteToPending(t *testing.T) {
	env := openTestDB(t)
	clients := NewClientRepo(env.db)
	now := time.Now()
	fp := fmt.Sprintf("%064x", now.UnixNano()+19)
	id, err := clients.Create(context.Background(), domain.ClientDevice{FPHash: fp}, net.ParseIP("198.51.100.31").To16())
	if err != nil {
		t.Fatalf("造客户端失败: %v", err)
	}
	t.Cleanup(func() {
		env.db.Unscoped().Where("client_device_id = ?", id).Delete(&model.ClientIPLog{})
		env.db.Unscoped().Where("client_device_id = ?", id).Delete(&model.ClientSession{})
		env.db.Unscoped().Where("id = ?", id).Delete(&model.ClientDevice{})
	})
	expectPending := domain.ClientStatusPending
	if err := clients.SetStatus(context.Background(), id, &expectPending, domain.ClientStatusApproved, "", 1, now); err != nil {
		t.Fatalf("放行失败: %v", err)
	}
	if err := clients.SetTicketChain(context.Background(), id, now.Add(-time.Hour)); err != nil {
		t.Fatalf("写链起点失败: %v", err)
	}
	for i := 0; i < 2; i++ {
		token := fmt.Sprintf("demote-tk-%d-%d", now.UnixNano(), i)
		if err := clients.CreateSession(context.Background(), id, domain.HashToken(token), nil, now.Add(time.Hour)); err != nil {
			t.Fatalf("造会话失败: %v", err)
		}
	}

	if err := clients.DemoteToPending(context.Background(), id, now.Add(time.Minute)); err != nil {
		t.Fatalf("降级失败: %v", err)
	}

	got, err := clients.GetByID(context.Background(), id)
	if err != nil {
		t.Fatalf("回读失败: %v", err)
	}
	if got.Status != domain.ClientStatusPending {
		t.Fatalf("状态应 pending，实际 %d", got.Status)
	}
	if got.ApprovedAt != nil || got.TicketChainAt != nil {
		t.Fatalf("应清空 approved_at/ticket_chain_at：%+v / %+v", got.ApprovedAt, got.TicketChainAt)
	}
	var total, revoked int64
	row := env.db.Model(&model.ClientSession{}).Where("client_device_id = ?", id)
	if err := row.Count(&total).Error; err != nil {
		t.Fatalf("统计会话失败: %v", err)
	}
	if err := env.db.Model(&model.ClientSession{}).
		Where("client_device_id = ? AND revoked_at IS NOT NULL", id).Count(&revoked).Error; err != nil {
		t.Fatalf("统计吊销失败: %v", err)
	}
	if total != 2 || revoked != 2 {
		t.Fatalf("两条会话都应吊销：total=%d revoked=%d", total, revoked)
	}
}

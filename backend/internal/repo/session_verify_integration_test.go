//go:build integration

// 会话校验（13 号 M4/M5）：有效 / 过期 / 吊销 / 空令牌 / 不存在。
package repo

import (
	"context"
	"fmt"
	"testing"
	"time"

	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/model"
)

// approvedClient 造一个已放行客户端，供票据校验使用。
func approvedClient(t *testing.T, env *testEnv, now time.Time) uint64 {
	t.Helper()
	clients := NewClientRepo(env.db)
	fp := fmt.Sprintf("%064x", now.UnixNano()+7)
	clientID, err := clients.Create(context.Background(), domain.ClientDevice{FPHash: fp}, nil)
	if err != nil {
		t.Fatalf("造客户端失败: %v", err)
	}
	expectPending := domain.ClientStatusPending
	if err := clients.SetStatus(context.Background(), clientID, &expectPending, domain.ClientStatusApproved, "", 1, now); err != nil {
		t.Fatalf("放行失败: %v", err)
	}
	t.Cleanup(func() {
		env.db.Unscoped().Where("id = ?", clientID).Delete(&model.ClientDevice{})
		env.db.Unscoped().Where("client_device_id = ?", clientID).Delete(&model.ClientSession{})
	})
	return clientID
}

// createSession 造一条客户端会话记录。
func createSession(t *testing.T, env *testEnv, clientID uint64, token, prefix string, issued, expires time.Time, revoked *time.Time) {
	t.Helper()
	row := model.ClientSession{
		ClientDeviceID: clientID, TokenHash: domain.HashToken(token),
		IssuedAt: issued, ExpiresAt: expires, LastSeenAt: issued, RevokedAt: revoked,
	}
	if err := env.db.Create(&row).Error; err != nil {
		t.Fatalf("造会话(%s)失败: %v", prefix, err)
	}
	t.Cleanup(func() { env.db.Unscoped().Where("id = ?", row.ID).Delete(&model.ClientSession{}) })
}

func TestSessionVerifyValid(t *testing.T) {
	env := openTestDB(t)
	now := time.Now()
	clientID := approvedClient(t, env, now)
	token := fmt.Sprintf("tk-%d", now.UnixNano())
	createSession(t, env, clientID, token, "valid", now, now.Add(15*time.Minute), nil)
	if id, err := NewSessionRepo(env.db).VerifyTicket(context.Background(), token); err != nil || id != clientID {
		t.Fatalf("有效票据 id=%d err=%v", id, err)
	}
}

func TestSessionVerifyEmptyAndUnknown(t *testing.T) {
	env := openTestDB(t)
	sessions := NewSessionRepo(env.db)
	if _, err := sessions.VerifyTicket(context.Background(), ""); err != domain.ErrValidation {
		t.Fatalf("空令牌 err=%v，应 ErrValidation", err)
	}
	if _, err := sessions.VerifyTicket(context.Background(), "nope"); err != domain.ErrNotFound {
		t.Fatalf("不存在 err=%v，应 ErrNotFound", err)
	}
}

func TestSessionVerifyExpiredAndRevoked(t *testing.T) {
	env := openTestDB(t)
	now := time.Now()
	clientID := approvedClient(t, env, now)
	sessions := NewSessionRepo(env.db)

	expired := fmt.Sprintf("tk-exp-%d", now.UnixNano())
	createSession(t, env, clientID, expired, "expired", now.Add(-time.Hour), now.Add(-time.Minute), nil)
	if _, err := sessions.VerifyTicket(context.Background(), expired); err != domain.ErrNotFound {
		t.Fatalf("过期票据 err=%v，应 ErrNotFound", err)
	}

	revoked := fmt.Sprintf("tk-rev-%d", now.UnixNano())
	revokedAt := now.Add(-time.Second)
	createSession(t, env, clientID, revoked, "revoked", now, now.Add(15*time.Minute), &revokedAt)
	if _, err := sessions.VerifyTicket(context.Background(), revoked); err != domain.ErrNotFound {
		t.Fatalf("吊销票据 err=%v，应 ErrNotFound", err)
	}
}

// 管理员被禁用后旧会话失效；恢复启用后恢复可用（13 号 M4）。
func TestAdminSessionRequiresEnabledAdmin(t *testing.T) {
	env := openTestDB(t)
	now := time.Now()
	repoAdmin := NewAdminRepo(env.db)
	username := fmt.Sprintf("it-admin-%d", now.UnixNano())
	if err := repoAdmin.UpsertPassword(context.Background(), username, "测试", "$2a$12$abcdefghijklmnopqrstuv"); err != nil {
		t.Fatalf("造管理员失败: %v", err)
	}
	admin, err := repoAdmin.GetByUsername(context.Background(), username)
	if err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	token := fmt.Sprintf("adm-tk-%d", now.UnixNano())
	if err := repoAdmin.CreateSession(context.Background(), admin.ID, domain.HashToken(token), nil, "ua", now.Add(time.Hour)); err != nil {
		t.Fatalf("造会话失败: %v", err)
	}
	t.Cleanup(func() {
		env.db.Unscoped().Where("id = ?", admin.ID).Delete(&model.Admin{})
		env.db.Unscoped().Where("admin_id = ?", admin.ID).Delete(&model.AdminSession{})
	})

	sessions := NewSessionRepo(env.db)
	if _, err := sessions.VerifySession(context.Background(), token); err != nil {
		t.Fatalf("启用状态应通过: %v", err)
	}
	// 禁用管理员
	if err := env.db.Model(&model.Admin{}).Where("id = ?", admin.ID).Update("status", domain.AdminStatusDisabled).Error; err != nil {
		t.Fatalf("禁用失败: %v", err)
	}
	if _, err := sessions.VerifySession(context.Background(), token); err != domain.ErrNotFound {
		t.Fatalf("禁用后会话应失效，err=%v", err)
	}
	// 恢复启用
	if err := env.db.Model(&model.Admin{}).Where("id = ?", admin.ID).Update("status", domain.AdminStatusEnabled).Error; err != nil {
		t.Fatalf("启用失败: %v", err)
	}
	if _, err := sessions.VerifySession(context.Background(), token); err != nil {
		t.Fatalf("恢复启用后应通过: %v", err)
	}
}

// 登出即撤销：RevokeSession 后 VerifySession 失效且 revoked_at 非空（15 号 V9）。
func TestRevokeSession(t *testing.T) {
	env := openTestDB(t)
	now := time.Now()
	repoAdmin := NewAdminRepo(env.db)
	uname := fmt.Sprintf("it-revoke-%d", now.UnixNano())
	if err := repoAdmin.UpsertPassword(context.Background(), uname, "测试", "$2a$12$abcdefghijklmnopqrstuv"); err != nil {
		t.Fatalf("造管理员失败: %v", err)
	}
	admin, err := repoAdmin.GetByUsername(context.Background(), uname)
	if err != nil {
		t.Fatalf("读取管理员失败: %v", err)
	}
	token := fmt.Sprintf("revoke-tk-%d", now.UnixNano())
	hash := domain.HashToken(token)
	if err := repoAdmin.CreateSession(context.Background(), admin.ID, hash, nil, "ua", now.Add(time.Hour)); err != nil {
		t.Fatalf("造会话失败: %v", err)
	}
	t.Cleanup(func() {
		env.db.Unscoped().Where("id = ?", admin.ID).Delete(&model.Admin{})
		env.db.Unscoped().Where("admin_id = ?", admin.ID).Delete(&model.AdminSession{})
	})
	sessions := NewSessionRepo(env.db)
	if _, err := sessions.VerifySession(context.Background(), token); err != nil {
		t.Fatalf("撤销前应有效: %v", err)
	}
	if err := repoAdmin.RevokeSession(context.Background(), hash, now); err != nil {
		t.Fatalf("撤销失败: %v", err)
	}
	if _, err := sessions.VerifySession(context.Background(), token); err != domain.ErrNotFound {
		t.Fatalf("撤销后应无效，err=%v", err)
	}
	var row model.AdminSession
	if err := env.db.Where("token_hash = ?", hash).Take(&row).Error; err != nil {
		t.Fatalf("读取会话失败: %v", err)
	}
	if row.RevokedAt == nil {
		t.Fatalf("revoked_at 应非空")
	}
}

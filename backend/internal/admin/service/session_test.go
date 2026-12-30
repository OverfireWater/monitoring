package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	adminservice "monitoring/backend/internal/admin/service"
	"monitoring/backend/internal/crypto"
	"monitoring/backend/internal/domain"
)

type fakeAdminStore struct {
	admin       domain.Admin
	updatedFail uint32
	lockedUntil *time.Time
	sessions    int
	revoked     int
	touched     int
	revokedHash map[string]bool
	pwdChanges  int
}

func (f *fakeAdminStore) GetByUsername(_ context.Context, username string) (domain.Admin, error) {
	if username != f.admin.Username {
		return domain.Admin{}, domain.ErrNotFound
	}
	return f.admin, nil
}

func (f *fakeAdminStore) GetByID(_ context.Context, id uint64) (domain.Admin, error) {
	if id != f.admin.ID {
		return domain.Admin{}, domain.ErrNotFound
	}
	return f.admin, nil
}

func (f *fakeAdminStore) UpdateLoginSuccess(_ context.Context, _ uint64, _ []byte, _ time.Time) error {
	f.admin.FailedAttempts = 0
	f.admin.LockedUntil = nil
	return nil
}

func (f *fakeAdminStore) RecordLoginFailure(_ context.Context, _ uint64, now time.Time) (uint32, *time.Time, error) {
	if f.admin.LockedUntil != nil && !f.admin.LockedUntil.After(now) {
		f.admin.FailedAttempts = 0
	}
	f.updatedFail = f.admin.FailedAttempts + 1
	f.admin.FailedAttempts = f.updatedFail
	if f.updatedFail >= uint32(domain.MaxFailedAttempts) {
		until := now.Add(domain.LockDuration)
		f.lockedUntil = &until
	}
	return f.updatedFail, f.lockedUntil, nil
}

func (f *fakeAdminStore) GetAdminSession(_ context.Context, hash string) (domain.AdminSession, error) {
	if f.revokedHash[hash] {
		return domain.AdminSession{}, domain.ErrNotFound
	}
	now := time.Now()
	return domain.AdminSession{
		AdminID: f.admin.ID, IssuedAt: now.Add(-time.Hour), ExpiresAt: now.Add(time.Hour), LastSeenAt: now,
	}, nil
}

func (f *fakeAdminStore) TouchAdminSession(_ context.Context, _ string, _, _ time.Time) error {
	f.touched++
	return nil
}

func (f *fakeAdminStore) CreateSession(_ context.Context, _ uint64, _ string, _ []byte, _ string, _ time.Time) error {
	f.sessions++
	return nil
}

func (f *fakeAdminStore) RevokeSession(_ context.Context, hash string, _ time.Time) error {
	f.revoked++
	if f.revokedHash == nil {
		f.revokedHash = map[string]bool{}
	}
	f.revokedHash[hash] = true
	return nil
}

func (f *fakeAdminStore) UpdateDisplayName(_ context.Context, _ uint64, displayName string) error {
	f.admin.DisplayName = displayName
	return nil
}

func (f *fakeAdminStore) ChangePassword(_ context.Context, _ uint64, pwdHash, _ string, _ time.Time) error {
	f.admin.PwdHash = pwdHash
	f.pwdChanges++
	return nil
}

func newAdmin(t *testing.T, pwd string) fakeAdminStore {
	t.Helper()
	hash, err := crypto.HashPassword(pwd)
	if err != nil {
		t.Fatalf("哈希口令失败: %v", err)
	}
	return fakeAdminStore{admin: domain.Admin{
		ID: 1, Username: "admin", PwdHash: hash, Status: domain.AdminStatusEnabled,
	}}
}

func TestLoginSuccess(t *testing.T) {
	store := newAdmin(t, "password")
	svc := adminservice.NewSessionService(&store, &fakeAudit{}, nil)
	res, err := svc.Login(context.Background(), "admin", "password", "127.0.0.1", "ua")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	if res.Token == "" || res.CSRFToken == "" || res.Admin.ID != 1 || store.sessions != 1 {
		t.Fatalf("登录结果不符: %+v sessions=%d", res, store.sessions)
	}
	if !res.ExpiresAt.After(time.Now().Add(11 * time.Hour)) {
		t.Fatalf("会话有效期过短: %v", res.ExpiresAt)
	}
}

func TestLoginWrongPasswordIncrementsAndLocks(t *testing.T) {
	store := newAdmin(t, "password")
	store.admin.FailedAttempts = 4
	svc := adminservice.NewSessionService(&store, &fakeAudit{}, nil)
	_, err := svc.Login(context.Background(), "admin", "wrong-pass", "127.0.0.1", "ua")
	if !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("err=%v，应 ErrForbidden", err)
	}
	if store.updatedFail != 5 || store.lockedUntil == nil {
		t.Fatalf("第 5 次失败应锁定：attempts=%d locked=%v", store.updatedFail, store.lockedUntil)
	}
}

func TestLoginLockedRejects(t *testing.T) {
	store := newAdmin(t, "password")
	until := time.Now().Add(5 * time.Minute)
	store.admin.LockedUntil = &until
	svc := adminservice.NewSessionService(&store, &fakeAudit{}, nil)
	_, err := svc.Login(context.Background(), "admin", "password", "127.0.0.1", "ua")
	if !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("锁定期应拒绝，err=%v", err)
	}
	if store.sessions != 0 {
		t.Fatalf("锁定期不应签发会话")
	}
}

func TestLoginUnknownUserAndDisabled(t *testing.T) {
	store := newAdmin(t, "password")
	svc := adminservice.NewSessionService(&store, &fakeAudit{}, nil)
	if _, err := svc.Login(context.Background(), "nobody", "password", "ip", "ua"); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("未知用户 err=%v，应 ErrForbidden（不暴露账号是否存在）", err)
	}
	store.admin.Status = domain.AdminStatusDisabled
	if _, err := svc.Login(context.Background(), "admin", "password", "ip", "ua"); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("禁用账号 err=%v，应 ErrForbidden", err)
	}
}

func TestLogoutAndRenew(t *testing.T) {
	store := newAdmin(t, "password")
	svc := adminservice.NewSessionService(&store, &fakeAudit{}, nil)
	if err := svc.Logout(context.Background(), 1, "tok", "ip"); err != nil || store.revoked != 1 {
		t.Fatalf("登出 err=%v revoked=%d", err, store.revoked)
	}
	// 撤销后的会话不能被续期（V9：登出即失效）
	if _, _, err := svc.Renew(context.Background(), "tok"); err == nil {
		t.Fatalf("已登出的会话不应能续期")
	}
	// 另一条会话未登出时仍可续期
	renewed2, remaining2, err := svc.Renew(context.Background(), "tok2")
	if err != nil || !renewed2 || remaining2 <= 0 {
		t.Fatalf("未登出会话续期 renewed=%v remaining=%v err=%v", renewed2, remaining2, err)
	}
	if err := svc.Logout(context.Background(), 1, "tok2", "ip"); err != nil {
		t.Fatalf("登出 tok2 失败: %v", err)
	}
	if err := svc.Logout(context.Background(), 1, "", "ip"); err != nil {
		t.Fatalf("空令牌登出应忽略: %v", err)
	}
}

func TestUpdateProfile(t *testing.T) {
	store := newAdmin(t, "old-pass-1")
	svc := adminservice.NewSessionService(&store, &fakeAudit{}, nil)
	admin, err := svc.UpdateProfile(context.Background(), 1, "  新名字  ", "127.0.0.1")
	if err != nil {
		t.Fatalf("修改显示名称失败: %v", err)
	}
	if admin.DisplayName != "新名字" || store.admin.DisplayName != "新名字" {
		t.Fatalf("显示名称未更新: %q", admin.DisplayName)
	}
	if _, err := svc.UpdateProfile(context.Background(), 1, "   ", "ip"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("空显示名称应校验失败, err=%v", err)
	}
}

func TestChangePassword(t *testing.T) {
	store := newAdmin(t, "old-pass-1")
	svc := adminservice.NewSessionService(&store, &fakeAudit{}, nil)
	if err := svc.ChangePassword(context.Background(), 1, "wrong-old", "new-pass-2", "tok", "ip"); !errors.Is(err, domain.ErrPasswordIncorrect) {
		t.Fatalf("错误当前口令应拒绝, err=%v", err)
	}
	if store.pwdChanges != 0 {
		t.Fatalf("错误当前口令不应改密")
	}
	if err := svc.ChangePassword(context.Background(), 1, "old-pass-1", "short", "tok", "ip"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("过短新口令应校验失败, err=%v", err)
	}
	if err := svc.ChangePassword(context.Background(), 1, "old-pass-1", "old-pass-1", "tok", "ip"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("与当前相同的新口令应校验失败, err=%v", err)
	}
	if err := svc.ChangePassword(context.Background(), 1, "old-pass-1", "new-pass-2", "tok", "ip"); err != nil {
		t.Fatalf("修改口令失败: %v", err)
	}
	if store.pwdChanges != 1 || !crypto.CheckPassword(store.admin.PwdHash, "new-pass-2") {
		t.Fatalf("口令哈希未生效")
	}
}

package service

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"monitoring/backend/internal/crypto"
	"monitoring/backend/internal/domain"
)

// AdminStore 管理员与管理员会话端口（由 repo 实现）。
type AdminStore interface {
	GetByUsername(ctx context.Context, username string) (domain.Admin, error)
	GetByID(ctx context.Context, id uint64) (domain.Admin, error)
	UpdateLoginSuccess(ctx context.Context, id uint64, ip []byte, at time.Time) error
	RecordLoginFailure(ctx context.Context, id uint64, now time.Time) (uint32, *time.Time, error)
	CreateSession(ctx context.Context, adminID uint64, tokenHash string, ip []byte, ua string, expiresAt time.Time) error
	RevokeSession(ctx context.Context, tokenHash string, at time.Time) error
	GetAdminSession(ctx context.Context, tokenHash string) (domain.AdminSession, error)
	TouchAdminSession(ctx context.Context, tokenHash string, expiresAt, now time.Time) error
	UpdateDisplayName(ctx context.Context, id uint64, displayName string) error
	ChangePassword(ctx context.Context, adminID uint64, pwdHash, keepTokenHash string, at time.Time) error
}

// 会话策略（13 号 M4）。
const (
	SessionTTL    = 12 * time.Hour
	SessionMaxTTL = 7 * 24 * time.Hour
)

// SessionService 管理端登录 / 登出 / 会话续期。
type SessionService struct {
	admins AdminStore
	audit  AuditWriter
	log    *slog.Logger
	now    func() time.Time
}

// NewSessionService 构造会话服务；log 用于审计写入失败的告警（可为 nil）。
func NewSessionService(admins AdminStore, audit AuditWriter, log *slog.Logger) *SessionService {
	return &SessionService{admins: admins, audit: audit, log: log, now: time.Now}
}

// LoginResult 登录成功返回的令牌与主体。
type LoginResult struct {
	Token     string
	CSRFToken string
	Admin     domain.Admin
	ExpiresAt time.Time
}

// Login 校验口令并签发会话；失败按连续 5 次锁定 15 分钟（13 号 M4）。
func (s *SessionService) Login(ctx context.Context, username, password, ip, ua string) (LoginResult, error) {
	admin, err := s.admins.GetByUsername(ctx, username)
	if err != nil {
		if err == domain.ErrNotFound {
			return LoginResult{}, domain.ErrForbidden
		}
		return LoginResult{}, err
	}
	if admin.Status != domain.AdminStatusEnabled {
		return LoginResult{}, domain.ErrForbidden
	}
	now := s.now()
	if admin.IsLocked(now) {
		return LoginResult{}, domain.ErrForbidden
	}
	if !crypto.CheckPassword(admin.PwdHash, password) {
		if _, _, err := s.admins.RecordLoginFailure(ctx, admin.ID, now); err != nil {
			return LoginResult{}, err
		}
		s.writeAudit(ctx, admin.ID, "admin.login.fail", ip, domain.AuditFail)
		return LoginResult{}, domain.ErrForbidden
	}
	token, err := crypto.NewToken()
	if err != nil {
		return LoginResult{}, err
	}
	csrf, err := crypto.NewToken()
	if err != nil {
		return LoginResult{}, err
	}
	expires := now.Add(SessionTTL)
	if err := s.admins.CreateSession(ctx, admin.ID, domain.HashToken(token), ipBytes(ip), ua, expires); err != nil {
		return LoginResult{}, err
	}
	if err := s.admins.UpdateLoginSuccess(ctx, admin.ID, ipBytes(ip), now); err != nil {
		return LoginResult{}, err
	}
	admin.FailedAttempts = 0
	admin.LockedUntil = nil
	admin.LastLoginAt = &now
	s.writeAudit(ctx, admin.ID, "admin.login", ip, domain.AuditOK)
	return LoginResult{Token: token, CSRFToken: csrf, Admin: admin, ExpiresAt: expires}, nil
}

// Logout 撤销会话（置 revoked_at）并写审计（13 号 M7 / 15 号 V9）。
func (s *SessionService) Logout(ctx context.Context, adminID uint64, token, ip string) error {
	if token == "" {
		return nil
	}
	if err := s.admins.RevokeSession(ctx, domain.HashToken(token), s.now()); err != nil {
		return err
	}
	s.writeAudit(ctx, adminID, "admin.logout", ip, domain.AuditOK)
	return nil
}

// Me 返回当前管理员。
func (s *SessionService) Me(ctx context.Context, adminID uint64) (domain.Admin, error) {
	return s.admins.GetByID(ctx, adminID)
}

// UpdateProfile 修改当前管理员显示名称；写审计 admin.profile.update。
func (s *SessionService) UpdateProfile(ctx context.Context, adminID uint64, displayName, ip string) (domain.Admin, error) {
	displayName = strings.TrimSpace(displayName)
	if adminID == 0 || displayName == "" || utf8.RuneCountInString(displayName) > 64 {
		return domain.Admin{}, domain.ErrValidation
	}
	if _, err := s.admins.GetByID(ctx, adminID); err != nil {
		return domain.Admin{}, err
	}
	if err := s.admins.UpdateDisplayName(ctx, adminID, displayName); err != nil {
		return domain.Admin{}, err
	}
	s.writeAudit(ctx, adminID, "admin.profile.update", ip, domain.AuditOK)
	return s.admins.GetByID(ctx, adminID)
}

// ChangePassword 校验当前口令后修改；保留当前会话，吊销该管理员的其他会话。
func (s *SessionService) ChangePassword(
	ctx context.Context, adminID uint64, currentPassword, newPassword, token, ip string,
) error {
	if adminID == 0 || currentPassword == "" || len(newPassword) < 8 || len(newPassword) > 72 {
		return domain.ErrValidation
	}
	admin, err := s.admins.GetByID(ctx, adminID)
	if err != nil {
		return err
	}
	if !crypto.CheckPassword(admin.PwdHash, currentPassword) {
		s.writeAudit(ctx, adminID, "admin.password.change", ip, domain.AuditFail)
		return domain.ErrPasswordIncorrect
	}
	if crypto.CheckPassword(admin.PwdHash, newPassword) {
		return domain.ErrValidation
	}
	hash, err := crypto.HashPassword(newPassword)
	if err != nil {
		return err
	}
	if err := s.admins.ChangePassword(ctx, adminID, hash, domain.HashToken(token), s.now()); err != nil {
		return err
	}
	s.writeAudit(ctx, adminID, "admin.password.change", ip, domain.AuditOK)
	return nil
}

// Renew 滑动续期：每次续 12 小时，但不超过首次签发后 7 天（13 号 M4）。
// 过期或已吊销的会话不会被续期（repo 条件更新保证）。
func (s *SessionService) Renew(ctx context.Context, token string) (bool, time.Duration, error) {
	if token == "" {
		return false, 0, nil
	}
	hash := domain.HashToken(token)
	now := s.now()
	session, err := s.admins.GetAdminSession(ctx, hash)
	if err != nil {
		return false, 0, err
	}
	// 剩余有效期足够长时不写库（避免每个请求都 UPDATE）
	if remaining := session.ExpiresAt.Sub(now); remaining > SessionTTL/2 {
		return false, remaining, nil
	}
	next := now.Add(SessionTTL)
	if capAt := session.IssuedAt.Add(SessionMaxTTL); next.After(capAt) {
		next = capAt
	}
	if !next.After(session.ExpiresAt) {
		return false, session.ExpiresAt.Sub(now), nil
	}
	if err := s.admins.TouchAdminSession(ctx, hash, next, now); err != nil {
		return false, 0, err
	}
	return true, next.Sub(now), nil
}

func (s *SessionService) writeAudit(ctx context.Context, adminID uint64, action, ip string, result int8) {
	if s.audit == nil {
		return
	}
	err := s.audit.Write(ctx, domain.AuditLog{
		ActorType: domain.ActorAdmin, ActorID: adminID, Action: action,
		TargetType: "admin", TargetID: strconv.FormatUint(adminID, 10), Result: result, IP: ip, CreatedAt: s.now(),
	})
	if err != nil && s.log != nil {
		s.log.Error("审计写入失败", "action", action, "actor_id", adminID, "err", err)
	}
}

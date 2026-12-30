package repo

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/model"
)

// AdminRepo 管理员与管理员会话仓储。
type AdminRepo struct{ db *gorm.DB }

// NewAdminRepo 构造管理员仓储。
func NewAdminRepo(db *gorm.DB) *AdminRepo { return &AdminRepo{db: db} }

// GetByUsername 按用户名取管理员。
func (r *AdminRepo) GetByUsername(ctx context.Context, username string) (domain.Admin, error) {
	var row model.Admin
	if err := conn(ctx, r.db).Where("username = ?", username).Take(&row).Error; err != nil {
		return domain.Admin{}, mapErr(err)
	}
	return toAdmin(row), nil
}

// UpsertPassword 设置管理员口令哈希：存在则更新，不存在则新建（部署时一次性执行）。
func (r *AdminRepo) UpsertPassword(ctx context.Context, username, displayName, pwdHash string) error {
	var row model.Admin
	err := conn(ctx, r.db).Where("username = ?", username).Take(&row).Error
	if err == gorm.ErrRecordNotFound {
		return conn(ctx, r.db).Create(&model.Admin{
			Username: username, DisplayName: displayName, PwdHash: pwdHash,
			Status: domain.AdminStatusEnabled,
		}).Error
	}
	if err != nil {
		return err
	}
	return conn(ctx, r.db).Model(&model.Admin{}).Where("id = ?", row.ID).Updates(map[string]any{
		"pwd_hash": pwdHash, "display_name": displayName, "failed_attempts": 0, "locked_until": nil,
	}).Error
}

// GetByID 按主键取管理员。
func (r *AdminRepo) GetByID(ctx context.Context, id uint64) (domain.Admin, error) {
	var row model.Admin
	if err := conn(ctx, r.db).Where("id = ?", id).Take(&row).Error; err != nil {
		return domain.Admin{}, mapErr(err)
	}
	return toAdmin(row), nil
}

// UpdateDisplayName 修改管理员显示名称。
func (r *AdminRepo) UpdateDisplayName(ctx context.Context, id uint64, displayName string) error {
	res := conn(ctx, r.db).Model(&model.Admin{}).Where("id = ?", id).Update("display_name", displayName)
	if res.Error != nil {
		return mapErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// ChangePassword 更新口令哈希并吊销该管理员的其他会话（保留当前会话）。
func (r *AdminRepo) ChangePassword(ctx context.Context, adminID uint64, pwdHash, keepTokenHash string, at time.Time) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&model.Admin{}).Where("id = ?", adminID).Update("pwd_hash", pwdHash)
		if res.Error != nil {
			return mapErr(res.Error)
		}
		if res.RowsAffected == 0 {
			return domain.ErrNotFound
		}
		q := tx.Model(&model.AdminSession{}).Where("admin_id = ?", adminID).Where("revoked_at IS NULL")
		if keepTokenHash != "" {
			q = q.Where("token_hash <> ?", keepTokenHash)
		}
		if err := q.Updates(map[string]any{"revoked_at": at}).Error; err != nil {
			return mapErr(err)
		}
		return nil
	})
}

// UpdateLoginSuccess 登录成功：清零失败计数、写登录时间与 IP。
func (r *AdminRepo) UpdateLoginSuccess(ctx context.Context, id uint64, ip []byte, at time.Time) error {
	return conn(ctx, r.db).Model(&model.Admin{}).Where("id = ?", id).Updates(map[string]any{
		"failed_attempts": 0,
		"locked_until":    nil,
		"last_login_at":   at,
		"last_login_ip":   ip,
	}).Error
}

// RecordLoginFailure 原子记录一次登录失败（事务 + 行锁）：
// 若上次锁定已过期则计数从 0 重来（“连续 5 次”语义），达到阈值写锁定截止时间。
// 返回 (本次累计失败次数, 锁定截止时间)。
func (r *AdminRepo) RecordLoginFailure(ctx context.Context, id uint64, now time.Time) (uint32, *time.Time, error) {
	var attempts uint32
	var lockedUntil *time.Time
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row model.Admin
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ?", id).Take(&row).Error; err != nil {
			return mapErr(err)
		}
		if row.LockedUntil != nil && !row.LockedUntil.After(now) {
			row.FailedAttempts = 0 // 上一轮锁定已过期，重新计数
			row.LockedUntil = nil
		}
		attempts = row.FailedAttempts + 1
		if attempts >= uint32(domain.MaxFailedAttempts) {
			until := now.Add(domain.LockDuration)
			lockedUntil = &until
		}
		if err := tx.Model(&model.Admin{}).Where("id = ?", id).Updates(map[string]any{
			"failed_attempts": attempts,
			"locked_until":    lockedUntil,
		}).Error; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return 0, nil, err
	}
	return attempts, lockedUntil, nil
}

// CreateSession 写管理员会话（只存 token 哈希）。
func (r *AdminRepo) CreateSession(
	ctx context.Context, adminID uint64, tokenHash string, ip []byte, ua string, expiresAt time.Time,
) error {
	row := model.AdminSession{
		AdminID: adminID, TokenHash: tokenHash, IP: ip, UserAgent: ua,
		IssuedAt: time.Now(), ExpiresAt: expiresAt, LastSeenAt: time.Now(),
	}
	return conn(ctx, r.db).Create(&row).Error
}

// RevokeSession 登出：把会话标记为已撤销（revoked_at 非空；15 号 V9 / 13 号 M4「会话可撤销」）。
func (r *AdminRepo) RevokeSession(ctx context.Context, tokenHash string, at time.Time) error {
	return conn(ctx, r.db).Model(&model.AdminSession{}).
		Where("token_hash = ?", tokenHash).
		Where("revoked_at IS NULL").
		Updates(map[string]any{"revoked_at": at}).Error
}

// GetAdminSession 取管理员会话（未吊销、未过期），用于滑动续期计算。
func (r *AdminRepo) GetAdminSession(ctx context.Context, tokenHash string) (domain.AdminSession, error) {
	var row model.AdminSession
	err := conn(ctx, r.db).
		Where("token_hash = ?", tokenHash).
		Where("revoked_at IS NULL").
		Where("expires_at > ?", time.Now()).
		Take(&row).Error
	if err != nil {
		return domain.AdminSession{}, mapErr(err)
	}
	return domain.AdminSession{
		ID: row.ID, AdminID: row.AdminID, IssuedAt: row.IssuedAt,
		ExpiresAt: row.ExpiresAt, LastSeenAt: row.LastSeenAt, RevokedAt: row.RevokedAt,
	}, nil
}

// TouchAdminSession 续期：只在会话仍未吊销/未过期时更新（不会复活过期会话）。
func (r *AdminRepo) TouchAdminSession(ctx context.Context, tokenHash string, expiresAt, now time.Time) error {
	res := conn(ctx, r.db).Model(&model.AdminSession{}).
		Where("token_hash = ?", tokenHash).
		Where("revoked_at IS NULL").
		Where("expires_at > ?", now).
		Updates(map[string]any{"expires_at": expiresAt, "last_seen_at": now})
	if res.Error != nil {
		return mapErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// TouchSession 滑动续期：更新 last_seen_at 与过期时间（上限由 service 控制）。
func (r *AdminRepo) TouchSession(ctx context.Context, tokenHash string, expiresAt time.Time) error {
	return conn(ctx, r.db).Model(&model.AdminSession{}).Where("token_hash = ?", tokenHash).
		Updates(map[string]any{"last_seen_at": time.Now(), "expires_at": expiresAt}).Error
}

func toAdmin(row model.Admin) domain.Admin {
	return domain.Admin{
		ID: row.ID, Username: row.Username, DisplayName: row.DisplayName, PwdHash: row.PwdHash,
		Status: row.Status, FailedAttempts: row.FailedAttempts, LockedUntil: row.LockedUntil,
		LastLoginAt: row.LastLoginAt,
	}
}

package domain

import "time"

// 管理员状态。
const (
	AdminStatusDisabled int8 = 0
	AdminStatusEnabled  int8 = 1
)

// Admin 超级管理员（13 号 M4：只保留一种角色）。
type Admin struct {
	ID             uint64
	Username       string
	DisplayName    string
	PwdHash        string
	Status         int8
	FailedAttempts uint32
	LockedUntil    *time.Time
	LastLoginAt    *time.Time
}

// 登录失败锁定策略（13 号 M4）。
const (
	MaxFailedAttempts = 5
	LockDuration      = 15 * time.Minute
)

// IsLocked 判断管理员是否处于锁定期。
func (a Admin) IsLocked(now time.Time) bool {
	return a.LockedUntil != nil && a.LockedUntil.After(now)
}

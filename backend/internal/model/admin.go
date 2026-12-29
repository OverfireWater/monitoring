package model

import "time"

// Admin 对应 admins 表。
type Admin struct {
	ID             uint64     `gorm:"column:id;primaryKey;autoIncrement"`
	Username       string     `gorm:"column:username;type:varchar(64)"`
	DisplayName    string     `gorm:"column:display_name;type:varchar(64)"`
	PwdHash        string     `gorm:"column:pwd_hash;type:varchar(255)"`
	TOTPSecretEnc  []byte     `gorm:"column:totp_secret_enc;type:varbinary(255)"`
	Status         int8       `gorm:"column:status;type:tinyint"`
	FailedAttempts uint32     `gorm:"column:failed_attempts"`
	LockedUntil    *time.Time `gorm:"column:locked_until"`
	LastLoginAt    *time.Time `gorm:"column:last_login_at"`
	LastLoginIP    []byte     `gorm:"column:last_login_ip;type:varbinary(16)"`
	CreatedAt      time.Time  `gorm:"column:created_at"`
	UpdatedAt      time.Time  `gorm:"column:updated_at"`
}

// TableName 固定表名。
func (Admin) TableName() string { return "admins" }

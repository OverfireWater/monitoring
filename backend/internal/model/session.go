package model

import "time"

// ClientSession 对应 client_sessions 表（客户端短期票据，见 14 号）。
type ClientSession struct {
	ID             uint64     `gorm:"column:id;primaryKey;autoIncrement"`
	ClientDeviceID uint64     `gorm:"column:client_device_id"`
	TokenHash      string     `gorm:"column:token_hash;type:char(64)"`
	IP             []byte     `gorm:"column:ip;type:varbinary(16)"`
	IssuedAt       time.Time  `gorm:"column:issued_at"`
	ExpiresAt      time.Time  `gorm:"column:expires_at"`
	LastSeenAt     time.Time  `gorm:"column:last_seen_at"`
	RevokedAt      *time.Time `gorm:"column:revoked_at"`
}

// TableName 固定表名。
func (ClientSession) TableName() string { return "client_sessions" }

// ClientIPLog 对应 client_ip_log 表（客户端出口 IP 变化，14 号 D14-3）。
type ClientIPLog struct {
	ID             uint64    `gorm:"column:id;primaryKey;autoIncrement"`
	ClientDeviceID uint64    `gorm:"column:client_device_id"`
	IP             []byte    `gorm:"column:ip;type:varbinary(16)"`
	SeenAt         time.Time `gorm:"column:seen_at"`
}

// TableName 固定表名。
func (ClientIPLog) TableName() string { return "client_ip_log" }

// AdminSession 对应 admin_sessions 表（管理端会话，见 13 号）。
type AdminSession struct {
	ID         uint64     `gorm:"column:id;primaryKey;autoIncrement"`
	AdminID    uint64     `gorm:"column:admin_id"`
	TokenHash  string     `gorm:"column:token_hash;type:char(64)"`
	IP         []byte     `gorm:"column:ip;type:varbinary(16)"`
	UserAgent  string     `gorm:"column:user_agent;type:varchar(255)"`
	IssuedAt   time.Time  `gorm:"column:issued_at"`
	ExpiresAt  time.Time  `gorm:"column:expires_at"`
	LastSeenAt time.Time  `gorm:"column:last_seen_at"`
	RevokedAt  *time.Time `gorm:"column:revoked_at"`
}

// TableName 固定表名。
func (AdminSession) TableName() string { return "admin_sessions" }

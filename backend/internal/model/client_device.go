package model

import "time"

// ClientDevice 对应 client_devices 表。
type ClientDevice struct {
	ID             uint64     `gorm:"column:id;primaryKey;autoIncrement"`
	FPHash         string     `gorm:"column:fp_hash;type:char(64)"`
	InstallHash    *string    `gorm:"column:install_hash;type:char(64)"`
	Model          string     `gorm:"column:model;type:varchar(64)"`
	OSVersion      string     `gorm:"column:os_version;type:varchar(32)"`
	AppVersion     string     `gorm:"column:app_version;type:varchar(32)"`
	MACMasked      string     `gorm:"column:mac_masked;type:varchar(32)"`
	FirstIP        []byte     `gorm:"column:first_ip;type:varbinary(16)"`
	LastIP         []byte     `gorm:"column:last_ip;type:varbinary(16)"`
	Status         int8       `gorm:"column:status;type:tinyint"`
	DisabledReason string     `gorm:"column:disabled_reason;type:varchar(255)"`
	Note           string     `gorm:"column:note;type:varchar(255)"`
	ApprovedBy     *uint64    `gorm:"column:approved_by"`
	ApprovedAt     *time.Time `gorm:"column:approved_at"`
	TicketChainAt  *time.Time `gorm:"column:ticket_chain_at"`
	LastSeenAt     *time.Time `gorm:"column:last_seen_at"`
	CreatedAt      time.Time  `gorm:"column:created_at"`
	UpdatedAt      time.Time  `gorm:"column:updated_at"`
}

// TableName 固定表名。
func (ClientDevice) TableName() string { return "client_devices" }

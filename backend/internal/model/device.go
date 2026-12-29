// Package model 表结构声明（GORM 模型，字段与 backend/database/migrations 保持一致）。
package model

import "time"

// Device 对应 devices 表。
type Device struct {
	ID                uint64     `gorm:"column:id;primaryKey;autoIncrement"`
	Brand             string     `gorm:"column:brand;type:varchar(32);uniqueIndex:uk_devices_brand_uid,priority:1"`
	UID               string     `gorm:"column:uid;type:varchar(128);uniqueIndex:uk_devices_brand_uid,priority:2"`
	Serial            string     `gorm:"column:serial;type:varchar(64)"`
	Alias             string     `gorm:"column:alias;type:varchar(64)"`
	DevType           string     `gorm:"column:dev_type;type:varchar(16)"`
	ConnectMode       string     `gorm:"column:connect_mode;type:varchar(8)"`
	Capabilities      uint32     `gorm:"column:capabilities;type:int unsigned"`
	ChannelCount      uint8      `gorm:"column:channel_count;type:tinyint unsigned"`
	PTZEnabled        *int8      `gorm:"column:ptz_enabled;type:tinyint;not null;default:1;comment:云台开关"`
	LiveBridgeEnabled *int8      `gorm:"column:live_bridge_enabled;type:tinyint;default:1"`
	Status            *int8      `gorm:"column:status;type:tinyint;default:1;index:idx_devices_status"`
	PwdEnc            []byte     `gorm:"column:pwd_enc;type:varbinary(255)"`
	LastSeenAt        *time.Time `gorm:"column:last_seen_at"`
	LastIP            []byte     `gorm:"column:last_ip;type:varbinary(16)"`
	CreatedAt         time.Time  `gorm:"column:created_at"`
	UpdatedAt         time.Time  `gorm:"column:updated_at"`
}

// TableName 固定表名（禁止动态表名，见 19 号 M2）。
func (Device) TableName() string { return "devices" }

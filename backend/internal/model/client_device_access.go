package model

import "time"

// ClientDeviceAccess 对应 client_device_access 表（客户端 ↔ 设备授权）。
type ClientDeviceAccess struct {
	ID             uint64    `gorm:"column:id;primaryKey;autoIncrement"`
	ClientDeviceID uint64    `gorm:"column:client_device_id"`
	DeviceID       uint64    `gorm:"column:device_id"`
	GrantedBy      *uint64   `gorm:"column:granted_by"`
	GrantedAt      time.Time `gorm:"column:granted_at"`
}

// TableName 固定表名。
func (ClientDeviceAccess) TableName() string { return "client_device_access" }

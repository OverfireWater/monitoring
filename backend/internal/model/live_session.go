package model

import "time"

// LiveBridgeSession 实时桥接会话（26 号；表由 20261223175000 建立，本包只做映射）。
type LiveBridgeSession struct {
	ID             uint64     `gorm:"column:id;primaryKey"`
	ClientDeviceID uint64     `gorm:"column:client_device_id"`
	DeviceID       uint64     `gorm:"column:device_id"`
	Transport      string     `gorm:"column:transport"`
	StartedAt      time.Time  `gorm:"column:started_at"`
	EndedAt        *time.Time `gorm:"column:ended_at"`
	LastHeartbeat  *time.Time `gorm:"column:last_heartbeat_at"`
	BytesOut       uint64     `gorm:"column:bytes_out"`
	FramesDropped  uint64     `gorm:"column:frames_dropped"`
	EndReason      string     `gorm:"column:end_reason"`
	IP             []byte     `gorm:"column:ip"`
}

// TableName 表名。
func (LiveBridgeSession) TableName() string { return "live_bridge_sessions" }

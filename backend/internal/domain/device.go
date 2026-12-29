// Package domain 领域模型与领域错误（不依赖本项目其它层，见 21 号 M2）。
package domain

import "time"

// 设备状态取值（与 devices.status 一致）。
const (
	DeviceStatusDisabled int8 = 0
	DeviceStatusEnabled  int8 = 1
)

// Device 设备领域模型：只保留业务需要的字段，密文列（pwd_enc）与原始 IP 不进入领域层。
type Device struct {
	ID           uint64
	Brand        string
	UID          string
	Serial       string
	Alias        string
	DevType      string
	ConnectMode  string
	Capabilities uint32
	ChannelCount uint8
	PTZEnabled   bool
	LiveBridge   bool
	Status       int8
	LastSeenAt   *time.Time
	CreatedAt    time.Time
}

// DeviceUpdate 管理端可修改的设备字段（nil 表示不改，13 号 M6）。
type DeviceUpdate struct {
	Alias        *string
	Status       *int8
	PTZEnabled   *bool
	LiveBridge   *bool
	Capabilities *uint32
	ChannelCount *uint8
}

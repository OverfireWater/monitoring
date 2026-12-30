package domain

import (
	"fmt"
	"time"
)

// 客户端准入状态（14 号：全端人工审核）。
const (
	ClientStatusPending  int8 = 0
	ClientStatusApproved int8 = 1
	ClientStatusDisabled int8 = 2
)

// ClientNo 对外展示的 6 位设备编号（由自增 ID 派生，客户端与管理端共用同一口径）。
func ClientNo(id uint64) string { return fmt.Sprintf("%06d", id) }

// ClientDevice 客户端设备（指纹哈希 + 准入状态）。
type ClientDevice struct {
	ID             uint64
	FPHash         string
	InstallHash    *string
	Model          string
	OSVersion      string
	AppVersion     string
	MACMasked      string
	Status         int8
	DisabledReason string
	Note           string
	ApprovedBy     *uint64
	ApprovedAt     *time.Time
	TicketChainAt  *time.Time
	LastSeenAt     *time.Time
	CreatedAt      time.Time
}

// DeviceAccess 某客户端对一台设备的授权状态（管理端按设备授权/撤销用，D4）。
type DeviceAccess struct {
	DeviceID   uint64
	Alias      string
	Status     int8
	Authorized bool
	GrantedAt  *time.Time
}

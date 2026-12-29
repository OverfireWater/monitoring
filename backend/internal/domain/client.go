package domain

import "time"

// 客户端准入状态（14 号：全端人工审核）。
const (
	ClientStatusPending  int8 = 0
	ClientStatusApproved int8 = 1
	ClientStatusDisabled int8 = 2
)

// ClientDevice 客户端设备（指纹哈希 + 准入状态）。
type ClientDevice struct {
	ID             uint64
	FPHash         string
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

// TicketChainMaxTTL 票据续期链的绝对上限（14 号 M3：滑动续期最长 7 天）。
const TicketChainMaxTTL = 7 * 24 * time.Hour

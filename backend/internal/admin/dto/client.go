package dto

import "time"

// ClientListRequest 客户端列表查询参数。
type ClientListRequest struct {
	Status *int8 `form:"status" binding:"omitempty,oneof=0 1 2"`
	Page   int   `form:"page" binding:"omitempty,min=0,max=10000"`
	Size   int   `form:"size" binding:"omitempty,min=1,max=200"`
}

// SizeOrDefault 每页条数。
func (r ClientListRequest) SizeOrDefault() int {
	if r.Size < 1 {
		return 20
	}
	return r.Size
}

// Offset 偏移。
func (r ClientListRequest) Offset() int {
	page := r.Page
	if page < 1 {
		page = 1
	}
	return (page - 1) * r.SizeOrDefault()
}

// ClientItem 客户端展示字段（指纹只出前 8 位，见 21 号 M4）。
type ClientItem struct {
	ID             uint64     `json:"id"`
	ClientNo       string     `json:"clientNo"`
	FPShort        string     `json:"fpShort"`
	Model          string     `json:"model"`
	OSVersion      string     `json:"osVersion"`
	AppVersion     string     `json:"appVersion"`
	MACMasked      string     `json:"macMasked"`
	Status         int8       `json:"status"`
	DisabledReason string     `json:"disabledReason,omitempty"`
	ApprovedAt     *time.Time `json:"approvedAt,omitempty"`
	LastSeenAt     *time.Time `json:"lastSeenAt,omitempty"`
	CreatedAt      time.Time  `json:"createdAt"`
}

// ClientListResponse 列表响应。
type ClientListResponse struct {
	Items []ClientItem `json:"items"`
	Total int64        `json:"total"`
	Page  int          `json:"page"`
	Size  int          `json:"size"`
}

// DisableRequest 禁用原因。
type DisableRequest struct {
	Reason string `json:"reason" binding:"required,max=255"`
}

// ClientDeviceAccessItem 某客户端对一台设备的授权状态（D4）。
type ClientDeviceAccessItem struct {
	DeviceID   uint64     `json:"deviceId"`
	Alias      string     `json:"alias"`
	Status     int8       `json:"status"`
	Authorized bool       `json:"authorized"`
	GrantedAt  *time.Time `json:"grantedAt,omitempty"`
}

// ClientDeviceAccessResponse 设备授权状态列表响应。
type ClientDeviceAccessResponse struct {
	Items []ClientDeviceAccessItem `json:"items"`
}

package dto

// DevicePatchRequest 设备可改字段（缺省表示不改）。
type DevicePatchRequest struct {
	Alias             *string `json:"alias" binding:"omitempty,max=64"`
	Status            *int8   `json:"status" binding:"omitempty,oneof=0 1"`
	PTZEnabled        *bool   `json:"ptzEnabled"`
	LiveBridgeEnabled *bool   `json:"liveBridgeEnabled"`
	Capabilities      *uint32 `json:"capabilities"`
	ChannelCount      *uint8  `json:"channelCount" binding:"omitempty,min=1,max=255"`
}

// AuditListRequest 审计查询参数。
type AuditListRequest struct {
	Action     string `form:"action" binding:"omitempty,max=64"`
	TargetType string `form:"targetType" binding:"omitempty,max=32"`
	TargetID   string `form:"targetId" binding:"omitempty,max=64"`
	From       string `form:"from" binding:"omitempty,max=32"`
	To         string `form:"to" binding:"omitempty,max=32"`
	Page       int    `form:"page" binding:"omitempty,min=0,max=10000"`
	Size       int    `form:"size" binding:"omitempty,min=1,max=200"`
}

// SizeOrDefault 每页条数。
func (r AuditListRequest) SizeOrDefault() int {
	if r.Size < 1 {
		return 20
	}
	return r.Size
}

// Offset 偏移。
func (r AuditListRequest) Offset() int {
	page := r.Page
	if page < 1 {
		page = 1
	}
	return (page - 1) * r.SizeOrDefault()
}

// AuditItem 审计展示字段。
type AuditItem struct {
	ID         uint64 `json:"id"`
	ActorType  int8   `json:"actorType"`
	ActorID    uint64 `json:"actorId"`
	Action     string `json:"action"`
	TargetType string `json:"targetType"`
	TargetID   string `json:"targetId"`
	Result     int8   `json:"result"`
	Detail     string `json:"detail,omitempty"`
	IP         string `json:"ip,omitempty"`
	CreatedAt  string `json:"createdAt"`
}

// AuditListResponse 列表响应。
type AuditListResponse struct {
	Items []AuditItem `json:"items"`
	Total int64       `json:"total"`
	Page  int         `json:"page"`
	Size  int         `json:"size"`
}

// OverviewResponse 概览响应。
type OverviewResponse struct {
	DevicesTotal   int64       `json:"devicesTotal"`
	DevicesEnabled int64       `json:"devicesEnabled"`
	ClientsPending int64       `json:"clientsPending"`
	ClientsTotal   int64       `json:"clientsTotal"`
	LiveActive     int64       `json:"liveActive"`
	LiveBytesMonth uint64      `json:"liveBytesMonth"`
	RecentAudits   []AuditItem `json:"recentAudits"`
}

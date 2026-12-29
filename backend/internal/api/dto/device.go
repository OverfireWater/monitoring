// Package dto 客户端接口的请求/响应结构（字段白名单，见 21 号 M4）。
package dto

import "time"

// DeviceListRequest 设备列表查询参数。
type DeviceListRequest struct {
	Alias  string `form:"alias" binding:"omitempty,max=64"`
	Status *int8  `form:"status" binding:"omitempty,oneof=0 1"`
	Order  string `form:"order" binding:"omitempty,max=32"`
	Page   int    `form:"page" binding:"omitempty,min=0,max=10000"`
	Size   int    `form:"size" binding:"omitempty,min=1,max=200"`
}

// Offset 由页码换算偏移；缺省第 1 页、每页 20 条。
func (r DeviceListRequest) Offset() int {
	page := r.Page
	if page < 1 {
		page = 1
	}
	return (page - 1) * r.SizeOrDefault()
}

// SizeOrDefault 返回生效的每页条数。
func (r DeviceListRequest) SizeOrDefault() int {
	if r.Size < 1 {
		return 20
	}
	return r.Size
}

// DeviceItem 客户端可见字段：不含品牌密文、设备验证码、原始 IP、指纹原文。
// 注意语义：supports* 与 has* 都是「可用性」——已同时乘上后台启停位（status=0 时全 false），
// 不是「硬件不具备」。若将来要区分「设备有这能力但被停用」，需另加 *Capable 字段。
// Capabilities 保留原始位图，同时展开为布尔字段，客户端只读展开后的字段（12 号 M1/M2）。
type DeviceItem struct {
	ID            uint64     `json:"id"`
	Alias         string     `json:"alias"`
	Status        int8       `json:"status"`
	Capabilities  uint32     `json:"capabilities"`
	DevType       string     `json:"devType"`
	ConnectMode   string     `json:"connectMode"`
	SupportsLive  bool       `json:"supportsLive"`
	SupportsPtz   bool       `json:"supportsPtz"`
	SupportsCloud bool       `json:"supportsCloud"`
	HasSdCard     bool       `json:"hasSdCard"`
	HasAlert      bool       `json:"hasAlert"`
	SupportsTalk  bool       `json:"supportsTalk"`
	PTZEnabled    bool       `json:"ptzEnabled"`
	ChannelCount  uint8      `json:"channelCount"`
	PlaybackTypes []string   `json:"playbackTypes"`
	LastSeenAt    *time.Time `json:"lastSeenAt,omitempty"`
}

// DeviceListResponse 列表响应。
type DeviceListResponse struct {
	Items []DeviceItem `json:"items"`
	Total int64        `json:"total"`
	Page  int          `json:"page"`
	Size  int          `json:"size"`
}

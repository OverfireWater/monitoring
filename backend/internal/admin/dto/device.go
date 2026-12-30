// Package dto 管理端接口的请求/响应结构（21 号 M4：密文列一律不出现在响应里）。
package dto

import (
	"errors"
	"strconv"
	"strings"
	"time"
)

// DeviceListRequest 管理端设备列表查询参数。
type DeviceListRequest struct {
	Alias       string `form:"alias" binding:"omitempty,max=64"`
	Status      *int8  `form:"status" binding:"omitempty,oneof=0 1"`
	IDs         string `form:"ids" binding:"omitempty,max=1024"`
	CreatedFrom string `form:"createdFrom" binding:"omitempty,max=32"`
	CreatedTo   string `form:"createdTo" binding:"omitempty,max=32"`
	Order       string `form:"order" binding:"omitempty,max=32"`
	Page        int    `form:"page" binding:"omitempty,min=1,max=10000"`
	Size        int    `form:"size" binding:"omitempty,min=1,max=200"`
}

// ParseIDs 解析逗号分隔的设备 id 列表；只接受纯数字，其余一律报错。
func (r DeviceListRequest) ParseIDs() ([]uint64, error) {
	if strings.TrimSpace(r.IDs) == "" {
		return nil, nil
	}
	parts := strings.Split(r.IDs, ",")
	ids := make([]uint64, 0, len(parts))
	for _, part := range parts {
		id, err := strconv.ParseUint(strings.TrimSpace(part), 10, 64)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// ParseCreatedRange 解析创建时间范围（yyyy-MM-dd）：from 含当日 00:00，to 取次日 00:00（配合 '<' 使用）。
func (r DeviceListRequest) ParseCreatedRange() (from, to *time.Time, err error) {
	from, err = parseDay(r.CreatedFrom)
	if err != nil {
		return nil, nil, err
	}
	to, err = parseDay(r.CreatedTo)
	if err != nil {
		return nil, nil, err
	}
	if from != nil && to != nil {
		if to.Before(*from) {
			return nil, nil, errors.New("createdTo 不能早于 createdFrom")
		}
		next := to.AddDate(0, 0, 1)
		to = &next
	} else if to != nil {
		next := to.AddDate(0, 0, 1)
		to = &next
	}
	return from, to, nil
}

func parseDay(v string) (*time.Time, error) {
	if strings.TrimSpace(v) == "" {
		return nil, nil
	}
	t, err := time.ParseInLocation("2006-01-02", v, time.Local)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// SizeOrDefault 返回生效的每页条数。
func (r DeviceListRequest) SizeOrDefault() int {
	if r.Size < 1 {
		return 20
	}
	return r.Size
}

// Offset 由页码换算偏移。
func (r DeviceListRequest) Offset() int {
	page := r.Page
	if page < 1 {
		page = 1
	}
	return (page - 1) * r.SizeOrDefault()
}

// PageOrDefault 返回生效页码。
func (r DeviceListRequest) PageOrDefault() int {
	if r.Page < 1 {
		return 1
	}
	return r.Page
}

// DeviceItem 管理端可见字段：含品牌与序列号，**不含**设备验证码密文与品牌 token。
type DeviceItem struct {
	ID                uint64     `json:"id"`
	Brand             string     `json:"brand"`
	UID               string     `json:"uid"`
	Serial            string     `json:"serial"`
	Alias             string     `json:"alias"`
	DevType           string     `json:"devType"`
	ConnectMode       string     `json:"connectMode"`
	Capabilities      uint32     `json:"capabilities"`
	CapabilityNames   []string   `json:"capabilityNames"`
	ChannelCount      uint8      `json:"channelCount"`
	PTZEnabled        bool       `json:"ptzEnabled"`
	LiveBridgeEnabled bool       `json:"liveBridgeEnabled"`
	Status            int8       `json:"status"`
	LastSeenAt        *time.Time `json:"lastSeenAt,omitempty"`
	CreatedAt         time.Time  `json:"createdAt"`
}

// DeviceListResponse 列表响应。
type DeviceListResponse struct {
	Items []DeviceItem `json:"items"`
	Total int64        `json:"total"`
	Page  int          `json:"page"`
	Size  int          `json:"size"`
}

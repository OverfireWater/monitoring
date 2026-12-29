package domain

import "time"

// DeviceListQuery 列表查询条件（领域层定义，repo 实现、service 使用，见 21 号 M3）。
type DeviceListQuery struct {
	ClientID    uint64 // 非 0 时只返回该客户端被授权的设备（13 号 M8 #4）
	Alias       string
	Status      *int8
	IDs         []uint64
	CreatedFrom *time.Time
	CreatedTo   *time.Time
	Order       string
	Limit       int
	Offset      int
}

package handler

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/api/dto"
	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/httpapi"
)

// DeviceHandler 客户端设备接口：只做绑定、调 service、映射 DTO（21 号 M2）。
type DeviceHandler struct{ svc DeviceService }

// NewDeviceHandler 构建设备接口处理器。
func NewDeviceHandler(svc DeviceService) *DeviceHandler { return &DeviceHandler{svc: svc} }

// List 列出当前可访问的设备。
func (h *DeviceHandler) List(c *gin.Context) {
	var req dto.DeviceListRequest
	if err := c.ShouldBindQuery(&req); err != nil {
		httpapi.BadRequest(c, "参数不合法")
		return
	}
	devices, total, err := h.svc.List(c.Request.Context(), domain.DeviceListQuery{
		ClientID: c.GetUint64("clientDeviceID"),
		Alias:    req.Alias,
		Status:   req.Status,
		Order:    req.Order,
		Limit:    req.SizeOrDefault(),
		Offset:   req.Offset(),
	})
	if err != nil {
		httpapi.FromError(c, httpapi.ScopeClient, err)
		return
	}
	items := make([]dto.DeviceItem, 0, len(devices))
	for _, device := range devices {
		items = append(items, toDeviceItem(device))
	}
	httpapi.OK(c, dto.DeviceListResponse{Items: items, Total: total, Page: pageOf(req), Size: req.SizeOrDefault()})
}

// Get 取单个设备详情。
func (h *DeviceHandler) Get(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		httpapi.BadRequest(c, "设备 id 不合法")
		return
	}
	device, err := h.svc.Get(c.Request.Context(), c.GetUint64("clientDeviceID"), id)
	if err != nil {
		httpapi.FromError(c, httpapi.ScopeClient, err)
		return
	}
	httpapi.OK(c, toDeviceItem(device))
}

// toDeviceItem 字段白名单映射：模型/领域对象不得直接序列化输出（21 号 M4）。
// 能力位在此展开成布尔字段与可播类型列表，客户端不再自己解析位图（12 号 M1/M2）。
func toDeviceItem(d domain.Device) dto.DeviceItem {
	has := func(bit uint32) bool { return d.Capabilities&bit != 0 }
	enabled := d.Status == domain.DeviceStatusEnabled
	ptz := enabled && has(domain.CapPTZ) && d.PTZEnabled
	return dto.DeviceItem{
		ID:            d.ID,
		Alias:         d.Alias,
		Status:        d.Status,
		Capabilities:  d.Capabilities,
		DevType:       d.DevType,
		ConnectMode:   d.ConnectMode,
		SupportsLive:  enabled && has(domain.CapLive),
		SupportsPtz:   ptz,
		SupportsCloud: enabled && has(domain.CapCloud),
		HasSdCard:     enabled && has(domain.CapSdCard),
		HasAlert:      enabled && has(domain.CapAlert),
		SupportsTalk:  enabled && has(domain.CapTalk),
		PTZEnabled:    d.PTZEnabled,
		ChannelCount:  d.ChannelCount,
		PlaybackTypes: playbackTypes(d),
		LastSeenAt:    d.LastSeenAt,
	}
}

// playbackTypes 按能力位与启停位给出「本设备当前可播类型」的机器可读键：
// live / cloud / alert（客户端负责映射中文名，API 不放展示文案）。
// SD 卡回放按 12 号 D12-3 本期不实现，即使设备有 SD 位也不出现在列表里；
// 已停用设备（status=0）一律为空——后台停用是「禁止被看」的唯一闸门（13 号 M6）。
func playbackTypes(d domain.Device) []string {
	out := make([]string, 0, 3)
	if d.Status != domain.DeviceStatusEnabled {
		return out
	}
	if d.Capabilities&domain.CapLive != 0 {
		out = append(out, domain.PlaybackKeyLive)
	}
	if d.Capabilities&domain.CapCloud != 0 {
		out = append(out, domain.PlaybackKeyCloud)
	}
	if d.Capabilities&domain.CapAlert != 0 {
		out = append(out, domain.PlaybackKeyAlert)
	}
	return out
}

func pageOf(req dto.DeviceListRequest) int {
	if req.Page < 1 {
		return 1
	}
	return req.Page
}

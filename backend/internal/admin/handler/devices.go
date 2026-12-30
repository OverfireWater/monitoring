package handler

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/admin/dto"
	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/httpapi"
)

// DeviceHandler 管理端设备接口。
type DeviceHandler struct{ svc DeviceService }

// NewDeviceHandler 构建设备接口处理器。
func NewDeviceHandler(svc DeviceService) *DeviceHandler { return &DeviceHandler{svc: svc} }

// List 列出全部设备（管理端含禁用设备）。
func (h *DeviceHandler) List(c *gin.Context) {
	var req dto.DeviceListRequest
	if err := c.ShouldBindQuery(&req); err != nil {
		httpapi.BadRequest(c, "参数不合法")
		return
	}
	ids, err := req.ParseIDs()
	if err != nil {
		httpapi.BadRequest(c, "ids 不合法")
		return
	}
	from, to, err := req.ParseCreatedRange()
	if err != nil {
		httpapi.BadRequest(c, "createdFrom/createdTo 需为 yyyy-MM-dd")
		return
	}
	devices, total, err := h.svc.List(c.Request.Context(), domain.DeviceListQuery{
		Alias:       req.Alias,
		Status:      req.Status,
		IDs:         ids,
		CreatedFrom: from,
		CreatedTo:   to,
		Order:       req.Order,
		Limit:       req.SizeOrDefault(),
		Offset:      req.Offset(),
	})
	if err != nil {
		httpapi.FromError(c, httpapi.ScopeAdmin, err)
		return
	}
	items := make([]dto.DeviceItem, 0, len(devices))
	for _, device := range devices {
		items = append(items, toDeviceItem(device))
	}
	httpapi.OK(c, dto.DeviceListResponse{Items: items, Total: total, Page: req.PageOrDefault(), Size: req.SizeOrDefault()})
}

// Get 取单个设备详情。
func (h *DeviceHandler) Get(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		httpapi.BadRequest(c, "设备 id 不合法")
		return
	}
	device, err := h.svc.Get(c.Request.Context(), id)
	if err != nil {
		httpapi.FromError(c, httpapi.ScopeAdmin, err)
		return
	}
	httpapi.OK(c, toDeviceItem(device))
}

// toDeviceItem 显式字段白名单映射（禁止直接序列化模型）。
func toDeviceItem(d domain.Device) dto.DeviceItem {
	return dto.DeviceItem{
		ID:                d.ID,
		Brand:             d.Brand,
		UID:               d.UID,
		Serial:            d.Serial,
		Alias:             d.Alias,
		DevType:           d.DevType,
		ConnectMode:       d.ConnectMode,
		Capabilities:      d.Capabilities,
		CapabilityNames:   domain.CapabilityNames(d.Capabilities),
		ChannelCount:      d.ChannelCount,
		PTZEnabled:        d.PTZEnabled,
		LiveBridgeEnabled: d.LiveBridge,
		Status:            d.Status,
		LastSeenAt:        d.LastSeenAt,
		CreatedAt:         d.CreatedAt,
	}
}

// Update 修改设备字段（PATCH）：别名、启停、PTZ、能力位，审计同事务。
func (h *DeviceHandler) Update(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		httpapi.BadRequest(c, "设备 id 不合法")
		return
	}
	var req dto.DevicePatchRequest
	if err := httpapi.BindJSON(c, &req); err != nil {
		httpapi.BadRequest(c, "参数不合法")
		return
	}
	update := domain.DeviceUpdate{
		Alias: req.Alias, Status: req.Status, PTZEnabled: req.PTZEnabled,
		LiveBridge: req.LiveBridgeEnabled, Capabilities: req.Capabilities,
		ChannelCount: req.ChannelCount,
	}
	if err := h.svc.Update(c.Request.Context(), id, c.GetUint64("adminID"), c.ClientIP(), update); err != nil {
		httpapi.FromError(c, httpapi.ScopeAdmin, err)
		return
	}
	httpapi.MarkAudited(c)
	httpapi.OK(c, gin.H{"id": id})
}

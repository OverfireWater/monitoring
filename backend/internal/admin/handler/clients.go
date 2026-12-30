package handler

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/admin/dto"
	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/httpapi"
)

// ClientHandler 管理端客户端准入接口。
type ClientHandler struct{ svc ClientService }

// NewClientHandler 构造客户端准入处理器。
func NewClientHandler(svc ClientService) *ClientHandler { return &ClientHandler{svc: svc} }

// List 列客户端（可按状态过滤）。
func (h *ClientHandler) List(c *gin.Context) {
	var req dto.ClientListRequest
	if err := c.ShouldBindQuery(&req); err != nil {
		httpapi.BadRequest(c, "参数不合法")
		return
	}
	items, total, err := h.svc.List(c.Request.Context(), req.Status, req.SizeOrDefault(), req.Offset())
	if err != nil {
		httpapi.FromError(c, httpapi.ScopeAdmin, err)
		return
	}
	out := make([]dto.ClientItem, 0, len(items))
	for _, item := range items {
		out = append(out, toClientItem(item))
	}
	httpapi.OK(c, dto.ClientListResponse{
		Items: out, Total: total, Page: pageOrDefault(req.Page), Size: req.SizeOrDefault(),
	})
}

// Approve 人工放行。
func (h *ClientHandler) Approve(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	if err := h.svc.Approve(c.Request.Context(), id, c.GetUint64("adminID"), c.ClientIP()); err != nil {
		httpapi.FromError(c, httpapi.ScopeAdmin, err)
		return
	}
	httpapi.MarkAudited(c)
	httpapi.OK(c, gin.H{"id": id, "status": "approved"})
}

// Disable 禁用（必须给原因）。
func (h *ClientHandler) Disable(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	var req dto.DisableRequest
	if err := httpapi.BindJSON(c, &req); err != nil {
		httpapi.BadRequest(c, "参数不合法")
		return
	}
	if err := h.svc.Disable(c.Request.Context(), id, c.GetUint64("adminID"), c.ClientIP(), req.Reason); err != nil {
		httpapi.FromError(c, httpapi.ScopeAdmin, err)
		return
	}
	httpapi.MarkAudited(c)
	httpapi.OK(c, gin.H{"id": id, "status": "disabled"})
}

func parseID(c *gin.Context) (uint64, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		httpapi.BadRequest(c, "id 不合法")
		return 0, false
	}
	return id, true
}

func parseDeviceID(c *gin.Context) (uint64, bool) {
	id, err := strconv.ParseUint(c.Param("deviceId"), 10, 64)
	if err != nil || id == 0 {
		httpapi.BadRequest(c, "deviceId 不合法")
		return 0, false
	}
	return id, true
}

// toClientItem 字段白名单：指纹只输出前 8 位（21 号 M4）。
func toClientItem(c domain.ClientDevice) dto.ClientItem {
	fp := c.FPHash
	if len(fp) > 8 {
		fp = fp[:8]
	}
	return dto.ClientItem{
		ID: c.ID, ClientNo: domain.ClientNo(c.ID), FPShort: fp,
		Model: c.Model, OSVersion: c.OSVersion, AppVersion: c.AppVersion,
		MACMasked: c.MACMasked, Status: c.Status, DisabledReason: c.DisabledReason,
		ApprovedAt: c.ApprovedAt, LastSeenAt: c.LastSeenAt, CreatedAt: c.CreatedAt,
	}
}

func pageOrDefault(page int) int {
	if page < 1 {
		return 1
	}
	return page
}

// Reset 解绑：状态回到待审核，清放行信息并吊销票据。
func (h *ClientHandler) Reset(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	if err := h.svc.Reset(c.Request.Context(), id, c.GetUint64("adminID"), c.ClientIP()); err != nil {
		httpapi.FromError(c, httpapi.ScopeAdmin, err)
		return
	}
	httpapi.MarkAudited(c)
	httpapi.OK(c, gin.H{"id": id, "status": "pending"})
}

// ListDeviceAccess 列某客户端对全部设备的授权状态（D4）。
func (h *ClientHandler) ListDeviceAccess(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	items, err := h.svc.ListDeviceAccess(c.Request.Context(), id)
	if err != nil {
		httpapi.FromError(c, httpapi.ScopeAdmin, err)
		return
	}
	out := make([]dto.ClientDeviceAccessItem, 0, len(items))
	for _, item := range items {
		out = append(out, dto.ClientDeviceAccessItem{
			DeviceID: item.DeviceID, Alias: item.Alias, Status: item.Status,
			Authorized: item.Authorized, GrantedAt: item.GrantedAt,
		})
	}
	httpapi.OK(c, dto.ClientDeviceAccessResponse{Items: out})
}

// AuthorizeDevice 按设备授权（幂等，写 client.device.grant 审计）。
func (h *ClientHandler) AuthorizeDevice(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	deviceID, ok := parseDeviceID(c)
	if !ok {
		return
	}
	err := h.svc.AuthorizeDevice(c.Request.Context(), id, deviceID, c.GetUint64("adminID"), c.ClientIP())
	if err != nil {
		httpapi.FromError(c, httpapi.ScopeAdmin, err)
		return
	}
	httpapi.MarkAudited(c)
	httpapi.OK(c, gin.H{"clientId": id, "deviceId": deviceID, "authorized": true})
}

// RevokeDevice 按设备撤销授权（幂等，写 client.device.revoke 审计）。
func (h *ClientHandler) RevokeDevice(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	deviceID, ok := parseDeviceID(c)
	if !ok {
		return
	}
	err := h.svc.RevokeDevice(c.Request.Context(), id, deviceID, c.GetUint64("adminID"), c.ClientIP())
	if err != nil {
		httpapi.FromError(c, httpapi.ScopeAdmin, err)
		return
	}
	httpapi.MarkAudited(c)
	httpapi.OK(c, gin.H{"clientId": id, "deviceId": deviceID, "authorized": false})
}

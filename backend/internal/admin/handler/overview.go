package handler

import (
	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/admin/dto"
	"monitoring/backend/internal/httpapi"
)

// OverviewHandler 管理端概览接口。
type OverviewHandler struct{ svc OverviewService }

// NewOverviewHandler 构造概览处理器。
func NewOverviewHandler(svc OverviewService) *OverviewHandler { return &OverviewHandler{svc: svc} }

// Load 返回设备与客户端统计。
func (h *OverviewHandler) Load(c *gin.Context) {
	data, err := h.svc.Load(c.Request.Context())
	if err != nil {
		httpapi.FromError(c, httpapi.ScopeAdmin, err)
		return
	}
	recent := make([]dto.AuditItem, 0, len(data.RecentAudits))
	for _, item := range data.RecentAudits {
		recent = append(recent, toAuditItem(item))
	}
	httpapi.OK(c, dto.OverviewResponse{
		DevicesTotal: data.DevicesTotal, DevicesEnabled: data.DevicesEnabled,
		ClientsPending: data.ClientsPending, ClientsTotal: data.ClientsTotal,
		LiveActive: data.LiveActive, LiveBytesMonth: data.LiveBytesMonth,
		RecentAudits: recent,
	})
}

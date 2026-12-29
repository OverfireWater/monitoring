package handler

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/admin/dto"
	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/httpapi"
)

// SettingService 设置端口。
type SettingService interface {
	List(ctx context.Context) ([]domain.Setting, error)
	Update(ctx context.Context, values map[string]string, adminID uint64, ip string) error
}

// SettingHandler 管理端设置接口。
type SettingHandler struct{ svc SettingService }

// NewSettingHandler 构造设置处理器。
func NewSettingHandler(svc SettingService) *SettingHandler { return &SettingHandler{svc: svc} }

// List 读取设置。
func (h *SettingHandler) List(c *gin.Context) {
	items, err := h.svc.List(c.Request.Context())
	if err != nil {
		httpapi.FromError(c, httpapi.ScopeAdmin, err)
		return
	}
	out := make([]dto.SettingItem, 0, len(items))
	for _, it := range items {
		out = append(out, dto.SettingItem{Key: it.Key, Value: it.Value, UpdatedAt: it.UpdatedAt.Format(time.RFC3339)})
	}
	httpapi.OK(c, dto.SettingListResponse{Items: out})
}

// Update 更新设置（只写传入的键）。
func (h *SettingHandler) Update(c *gin.Context) {
	var req dto.SettingUpdateRequest
	if err := httpapi.BindJSON(c, &req); err != nil {
		httpapi.BadRequest(c, "参数不合法")
		return
	}
	if err := h.svc.Update(c.Request.Context(), req.Values, c.GetUint64("adminID"), c.ClientIP()); err != nil {
		httpapi.FromError(c, httpapi.ScopeAdmin, err)
		return
	}
	httpapi.MarkAudited(c)
	httpapi.OK(c, gin.H{"updated": true})
}

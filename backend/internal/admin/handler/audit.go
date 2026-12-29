package handler

import (
	"errors"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/admin/dto"
	"monitoring/backend/internal/admin/service"
	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/httpapi"
)

var errInvalidRange = errors.New("时间范围不合法")

// AuditHandler 管理端审计查询接口。
type AuditHandler struct{ svc AuditService }

// NewAuditHandler 构造审计处理器。
func NewAuditHandler(svc AuditService) *AuditHandler { return &AuditHandler{svc: svc} }

// List 按时间倒序查询审计，可按动作/目标/日期过滤。
func (h *AuditHandler) List(c *gin.Context) {
	var req dto.AuditListRequest
	if err := c.ShouldBindQuery(&req); err != nil {
		httpapi.BadRequest(c, "参数不合法")
		return
	}
	from, to, err := parseDayRange(req.From, req.To)
	if err != nil {
		httpapi.BadRequest(c, "from/to 需为 yyyy-MM-dd 且 from 不晚于 to")
		return
	}
	items, total, err := h.svc.List(c.Request.Context(), service.AuditQuery{
		Action: req.Action, TargetType: req.TargetType, TargetID: req.TargetID,
		From: from, To: to, Limit: req.SizeOrDefault(), Offset: req.Offset(),
	})
	if err != nil {
		httpapi.FromError(c, httpapi.ScopeAdmin, err)
		return
	}
	out := make([]dto.AuditItem, 0, len(items))
	for _, item := range items {
		out = append(out, toAuditItem(item))
	}
	httpapi.OK(c, dto.AuditListResponse{
		Items: out, Total: total, Page: pageOrDefault(req.Page), Size: req.SizeOrDefault(),
	})
}

// toAuditItem 审计记录 → DTO（15 号概览与审计页共用）。
func toAuditItem(item domain.AuditLog) dto.AuditItem {
	return dto.AuditItem{
		ID: item.ID, ActorType: item.ActorType, ActorID: item.ActorID, Action: item.Action,
		TargetType: item.TargetType, TargetID: item.TargetID, Result: item.Result,
		Detail: item.Detail, IP: item.IP, CreatedAt: item.CreatedAt.Format(time.RFC3339),
	}
}

// parseDayRange 解析 yyyy-MM-dd 的起止日期；to 次日 00:00（配合 '<' 使用）。
func parseDayRange(fromRaw, toRaw string) (from, to *time.Time, err error) {
	if strings.TrimSpace(fromRaw) != "" {
		t, err := time.ParseInLocation("2006-01-02", fromRaw, time.Local)
		if err != nil {
			return nil, nil, err
		}
		from = &t
	}
	if strings.TrimSpace(toRaw) != "" {
		t, err := time.ParseInLocation("2006-01-02", toRaw, time.Local)
		if err != nil {
			return nil, nil, err
		}
		next := t.AddDate(0, 0, 1)
		to = &next
	}
	if from != nil && to != nil && !to.After(*from) {
		return nil, nil, errInvalidRange
	}
	return from, to, nil
}

package handler

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/api/dto"
	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/httpapi"
)

// LiveService 实时取流用例端口（26 号）。
type LiveService interface {
	Start(ctx context.Context, clientID, deviceID uint64, ip, transport string) (domain.LiveStartResult, error)
	Heartbeat(ctx context.Context, clientID, id uint64) (domain.LiveSession, error)
	Stop(ctx context.Context, clientID, id uint64) error
}

// LiveHandler 实时取流接口：开始 / 心跳 / 结束。
type LiveHandler struct{ svc LiveService }

// NewLiveHandler 构造实时取流处理器。
func NewLiveHandler(svc LiveService) *LiveHandler { return &LiveHandler{svc: svc} }

// Start 开始实时取流；并发上限 1 时返回 429 并说明原因。
func (h *LiveHandler) Start(c *gin.Context) {
	var req dto.LiveStartRequest
	if err := httpapi.BindJSON(c, &req); err != nil {
		httpapi.BadRequest(c, "参数不合法")
		return
	}
	res, err := h.svc.Start(c.Request.Context(), c.GetUint64("clientDeviceID"),
		req.DeviceID, c.ClientIP(), req.Transport)
	if err != nil {
		switch {
		case err == domain.ErrConflict:
			httpapi.Fail(c, http.StatusTooManyRequests, httpapi.CodeTooManyRequest,
				"当前已有实时会话在播放，同时只允许 1 路")
		case errors.Is(err, domain.ErrForbidden):
			httpapi.Fail(c, http.StatusForbidden, httpapi.CodeClientForbidden,
				"该设备不可用或当前账号未授权，无法开始取流")
		default:
			httpapi.FromError(c, httpapi.ScopeClient, err)
		}
		return
	}
	httpapi.MarkAudited(c) // 服务已写 live.start（降级时还有 live.degrade），不再记中间件 api:POST
	httpapi.OK(c, toLiveItem(res.Session, res.Degraded, res.DegradeReason))
}

// Heartbeat 刷新会话心跳；超时/超长会由服务层回收。
func (h *LiveHandler) Heartbeat(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		httpapi.BadRequest(c, "会话 id 不合法")
		return
	}
	s, err := h.svc.Heartbeat(c.Request.Context(), c.GetUint64("clientDeviceID"), id)
	if err != nil {
		httpapi.FromError(c, httpapi.ScopeClient, err)
		return
	}
	httpapi.OK(c, toLiveItem(s, false, ""))
}

// Stop 主动结束会话。
func (h *LiveHandler) Stop(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		httpapi.BadRequest(c, "会话 id 不合法")
		return
	}
	if err := h.svc.Stop(c.Request.Context(), c.GetUint64("clientDeviceID"), id); err != nil {
		httpapi.FromError(c, httpapi.ScopeClient, err)
		return
	}
	httpapi.OK(c, gin.H{"id": id, "ended": true})
}

func toLiveItem(s domain.LiveSession, degraded bool, why string) dto.LiveSessionItem {
	item := dto.LiveSessionItem{
		ID: s.ID, DeviceID: s.DeviceID, Transport: s.Transport,
		StartedAt: s.StartedAt.Format(time.RFC3339), BytesOut: s.BytesOut,
		EndReason: s.EndReason, Degraded: degraded, DegradeWhy: why,
	}
	if s.EndedAt != nil {
		item.EndedAt = s.EndedAt.Format(time.RFC3339)
	}
	return item
}

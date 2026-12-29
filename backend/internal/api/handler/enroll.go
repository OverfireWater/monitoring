package handler

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/api/dto"
	"monitoring/backend/internal/api/service"
	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/httpapi"
)

// EnrollService 准入用例端口。
type EnrollService interface {
	Enroll(ctx context.Context, in service.EnrollInput) (service.EnrollResult, error)
	Ticket(ctx context.Context, fpHash, ip string) (service.TicketResult, error)
	RequestRebind(ctx context.Context, in service.RebindInput) error
}

// EnrollHandler 客户端准入与取票接口。
type EnrollHandler struct{ svc EnrollService }

// NewEnrollHandler 构造准入处理器。
func NewEnrollHandler(svc EnrollService) *EnrollHandler { return &EnrollHandler{svc: svc} }

// Enroll 上报设备指纹，返回当前准入状态；已放行时同响应带票据（14 号 M3）。
func (h *EnrollHandler) Enroll(c *gin.Context) {
	var req dto.EnrollRequest
	if err := httpapi.BindJSON(c, &req); err != nil {
		httpapi.BadRequest(c, "参数不合法")
		return
	}
	if !httpapi.ValidForwardedFor(c.GetHeader("X-Forwarded-For")) {
		httpapi.BadRequest(c, "X-Forwarded-For 含非法 IP")
		return
	}
	res, err := h.svc.Enroll(c.Request.Context(), service.EnrollInput{
		FPHash: req.FPHash, Model: req.Model, OSVersion: req.OSVersion,
		AppVersion: req.AppVersion, MACMasked: req.MACMasked, IP: c.ClientIP(),
	})
	if err != nil {
		httpapi.FromError(c, httpapi.ScopeClient, err)
		return
	}
	if res.Audited {
		// 服务已写过审计，抑制中间件那条；没写（如待审核设备同 IP 重复轮询）则保留 api:POST 留痕
		httpapi.MarkAudited(c)
	}
	httpapi.OK(c, dto.EnrollResponse{
		Status: statusText(res.Status), Reason: res.DisabledReason,
		ClientNo: clientNo(res.ClientID), CreatedAt: timeText(res.CreatedAt),
		Token: res.Token, ExpiresIn: res.ExpiresIn,
	})
}

// Ticket 用指纹换短期票据（仅 approved；续期链超 7 天需重新注册）。
func (h *EnrollHandler) Ticket(c *gin.Context) {
	var req dto.TicketRequest
	if err := httpapi.BindJSON(c, &req); err != nil {
		httpapi.BadRequest(c, "参数不合法")
		return
	}
	res, err := h.svc.Ticket(c.Request.Context(), req.FPHash, c.ClientIP())
	if err != nil {
		if err == domain.ErrForbidden {
			httpapi.Fail(c, http.StatusForbidden, httpapi.CodeClientForbidden, reasonText(res.Status))
			return
		}
		httpapi.FromError(c, httpapi.ScopeClient, err)
		return
	}
	if res.NeedsReenroll {
		httpapi.Fail(c, http.StatusForbidden, httpapi.CodeClientForbidden, "票据续期已达上限，请重新注册")
		return
	}
	httpapi.MarkAudited(c)
	httpapi.OK(c, dto.TicketResponse{Token: res.Token, ExpiresIn: res.ExpiresIn})
}

// Rebind 换绑申请：记录 6 位码供管理员定位记录（14 号 M7）。
func (h *EnrollHandler) Rebind(c *gin.Context) {
	var req dto.RebindRequest
	if err := httpapi.BindJSON(c, &req); err != nil {
		httpapi.BadRequest(c, "参数不合法")
		return
	}
	rebind := service.RebindInput{FPHash: req.FPHash, Code: req.Code}
	if err := h.svc.RequestRebind(c.Request.Context(), rebind); err != nil {
		httpapi.FromError(c, httpapi.ScopeClient, err)
		return
	}
	httpapi.MarkAudited(c)
	httpapi.OK(c, gin.H{"submitted": true})
}

func statusText(status int8) string {
	switch status {
	case domain.ClientStatusApproved:
		return "approved"
	case domain.ClientStatusDisabled:
		return "disabled"
	default:
		return "pending"
	}
}

func reasonText(status int8) string {
	switch status {
	case domain.ClientStatusDisabled:
		return "客户端已禁用"
	case domain.ClientStatusApproved:
		return "票据已失效"
	default:
		return "客户端待审核"
	}
}

// clientNo 对外展示的 6 位设备编号（由自增 ID 派生，便于用户口头报出）。
func clientNo(id uint64) string { return fmt.Sprintf("%06d", id) }

// timeText 把时间格式化成 RFC3339（零值返回空串，前端显示占位符）。
func timeText(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}

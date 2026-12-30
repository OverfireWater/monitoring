package handler

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/admin/dto"
	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/httpapi"
)

// SessionHandler 管理端登录 / 登出 / 当前用户。
type SessionHandler struct {
	svc    SessionService
	secure bool // 生产环境 Cookie 加 Secure
}

// NewSessionHandler 构造会话处理器。
func NewSessionHandler(svc SessionService, secure bool) *SessionHandler {
	return &SessionHandler{svc: svc, secure: secure}
}

// Login 校验口令，签发会话 Cookie 与 CSRF Cookie（13 号 M4）。
func (h *SessionHandler) Login(c *gin.Context) {
	var req dto.LoginRequest
	if err := httpapi.BindJSON(c, &req); err != nil {
		httpapi.BadRequest(c, "参数不合法")
		return
	}
	res, err := h.svc.Login(c.Request.Context(), req.Username, req.Password, c.ClientIP(), c.Request.UserAgent())
	if err != nil {
		httpapi.MarkAudited(c) // 失败已写 admin.login.fail，避免中间件再记一条 admin:POST
		httpapi.FromError(c, httpapi.ScopeAdmin, err)
		return
	}
	httpapi.MarkAudited(c) // 成功已写 admin.login
	maxAge := int(time.Until(res.ExpiresAt).Seconds())
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(httpapi.AdminCookieName, res.Token, maxAge, "/admin", "", h.secure, true)
	c.SetCookie(httpapi.CSRFCookieName, res.CSRFToken, maxAge, "/", "", h.secure, false)
	httpapi.OK(c, dto.LoginResponse{
		AdminID: res.Admin.ID, Username: res.Admin.Username, DisplayName: res.Admin.DisplayName,
		CSRFToken: res.CSRFToken, ExpiresAt: res.ExpiresAt.Format(time.RFC3339),
	})
}

// Logout 撤销会话并清 Cookie。
func (h *SessionHandler) Logout(c *gin.Context) {
	token, _ := c.Cookie(httpapi.AdminCookieName)
	if err := h.svc.Logout(c.Request.Context(), c.GetUint64("adminID"), token, c.ClientIP()); err != nil {
		httpapi.FromError(c, httpapi.ScopeAdmin, err)
		return
	}
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(httpapi.AdminCookieName, "", -1, "/admin", "", h.secure, true)
	c.SetCookie(httpapi.CSRFCookieName, "", -1, "/", "", h.secure, false)
	httpapi.MarkAudited(c)
	httpapi.OK(c, gin.H{"loggedOut": true})
}

// Me 返回当前管理员信息。
func (h *SessionHandler) Me(c *gin.Context) {
	adminID := c.GetUint64("adminID")
	admin, err := h.svc.Me(c.Request.Context(), adminID)
	if err != nil {
		httpapi.FromError(c, httpapi.ScopeAdmin, err)
		return
	}
	httpapi.OK(c, dto.MeResponse{AdminID: admin.ID, Username: admin.Username, DisplayName: admin.DisplayName})
}

// UpdateProfile 修改当前管理员显示名称。
func (h *SessionHandler) UpdateProfile(c *gin.Context) {
	var req dto.ProfileUpdateRequest
	if err := httpapi.BindJSON(c, &req); err != nil {
		httpapi.BadRequest(c, "参数不合法")
		return
	}
	admin, err := h.svc.UpdateProfile(c.Request.Context(), c.GetUint64("adminID"), req.DisplayName, c.ClientIP())
	if err != nil {
		httpapi.FromError(c, httpapi.ScopeAdmin, err)
		return
	}
	httpapi.MarkAudited(c)
	httpapi.OK(c, dto.MeResponse{AdminID: admin.ID, Username: admin.Username, DisplayName: admin.DisplayName})
}

// ChangePassword 修改当前管理员口令；成功后保留当前会话、吊销其他会话。
func (h *SessionHandler) ChangePassword(c *gin.Context) {
	var req dto.PasswordChangeRequest
	if err := httpapi.BindJSON(c, &req); err != nil {
		httpapi.BadRequest(c, "参数不合法")
		return
	}
	token, _ := c.Cookie(httpapi.AdminCookieName)
	err := h.svc.ChangePassword(
		c.Request.Context(), c.GetUint64("adminID"), req.CurrentPassword, req.NewPassword, token, c.ClientIP(),
	)
	if err != nil {
		if errors.Is(err, domain.ErrPasswordIncorrect) {
			httpapi.MarkAudited(c) // 服务已写失败审计
		}
		httpapi.FromError(c, httpapi.ScopeAdmin, err)
		return
	}
	httpapi.MarkAudited(c)
	httpapi.OK(c, gin.H{"changed": true})
}

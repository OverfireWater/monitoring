package handler

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/api/dto"
	"monitoring/backend/internal/httpapi"
)

// CredentialHandler 设备取流凭据接口（25 日 4 号 M2）。
type CredentialHandler struct{ svc CredentialService }

// NewCredentialHandler 构造凭据处理器。
func NewCredentialHandler(svc CredentialService) *CredentialHandler {
	return &CredentialHandler{svc: svc}
}

// Credentials 返回设备 DID 与设备口令；响应禁止缓存，成功读取由服务写审计。
func (h *CredentialHandler) Credentials(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		httpapi.BadRequest(c, "设备 id 不合法")
		return
	}
	device, pwd, err := h.svc.Get(c.Request.Context(), c.GetUint64("clientDeviceID"), id)
	if err != nil {
		httpapi.FromError(c, httpapi.ScopeClient, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	httpapi.MarkAudited(c) // 服务已写 device.credential.read，不再记中间件 api:GET
	httpapi.OK(c, dto.CredentialResponse{UID: device.UID, Pwd: pwd})
}

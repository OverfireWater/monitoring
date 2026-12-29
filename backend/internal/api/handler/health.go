package handler

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/api/dto"
	"monitoring/backend/internal/httpapi"
)

// Version 构建版本（ldflags 注入，见 docker/Dockerfile）。
var Version = "dev"

// HealthHandler 健康检查接口。
type HealthHandler struct{ svc HealthService }

// NewHealthHandler 构建健康检查处理器。
func NewHealthHandler(svc HealthService) *HealthHandler { return &HealthHandler{svc: svc} }

// Check 探测数据库依赖，返回业务信封。
func (h *HealthHandler) Check(c *gin.Context) {
	if err := h.svc.Check(c.Request.Context()); err != nil {
		httpapi.Fail(c, http.StatusServiceUnavailable, httpapi.CodeUnavailable, "数据库不可用")
		return
	}
	httpapi.OK(c, dto.HealthResponse{App: "ok", DB: "ok"})
}

// Checkz 公共探测：保持裸 JSON（供反代/容器探针），只反映连通性。
func (h *HealthHandler) Checkz(c *gin.Context) {
	if err := h.svc.Check(c.Request.Context()); err != nil {
		c.JSON(http.StatusServiceUnavailable, dto.HealthzResponse{OK: false, DB: "down", Version: Version})
		return
	}
	c.JSON(http.StatusOK, dto.HealthzResponse{OK: true, DB: "ok", Version: Version})
}

// Ping 存活探测（不查库）。
func Ping(c *gin.Context) {
	httpapi.OK(c, dto.PingResponse{Pong: true, Time: time.Now().Format(time.RFC3339)})
}

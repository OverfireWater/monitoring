package handler

import (
	"context"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/httpapi"
)

// UpdateServicePort 更新检查代理用例端口。
type UpdateServicePort interface {
	RepoAllowed(owner, repo string) bool
	Releases(ctx context.Context, page, perPage int) ([]byte, string, error)
	AttachFiles(ctx context.Context, id int64) ([]byte, string, error)
}

// UpdateHandler 代理 Gitee 发布仓查询（客户端更新检查），token 与缓存都在服务端。
type UpdateHandler struct{ svc UpdateServicePort }

// NewUpdateHandler 构造更新检查代理处理器。
func NewUpdateHandler(svc UpdateServicePort) *UpdateHandler { return &UpdateHandler{svc: svc} }

// Releases GET /api/v1/gitee/repos/:owner/:repo/releases。
func (h *UpdateHandler) Releases(c *gin.Context) {
	if h.svc == nil || !h.svc.RepoAllowed(c.Param("owner"), c.Param("repo")) {
		httpapi.Fail(c, http.StatusNotFound, httpapi.CodeNotFound, "发布仓不存在")
		return
	}
	page, ok := queryInt(c, "page", 1, 1, 10000)
	if !ok {
		return
	}
	perPage, ok := queryInt(c, "per_page", 20, 1, 50)
	if !ok {
		return
	}
	body, state, err := h.svc.Releases(c.Request.Context(), page, perPage)
	if err != nil {
		httpapi.Fail(c, http.StatusBadGateway, httpapi.CodeUnavailable, "更新服务暂不可用")
		return
	}
	writeUpstreamJSON(c, body, state)
}

// AttachFiles GET /api/v1/gitee/repos/:owner/:repo/releases/:id/attach_files。
func (h *UpdateHandler) AttachFiles(c *gin.Context) {
	if h.svc == nil || !h.svc.RepoAllowed(c.Param("owner"), c.Param("repo")) {
		httpapi.Fail(c, http.StatusNotFound, httpapi.CodeNotFound, "发布仓不存在")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		httpapi.BadRequest(c, "Release id 不合法")
		return
	}
	body, state, err := h.svc.AttachFiles(c.Request.Context(), id)
	if err != nil {
		httpapi.Fail(c, http.StatusBadGateway, httpapi.CodeUnavailable, "更新服务暂不可用")
		return
	}
	writeUpstreamJSON(c, body, state)
}

func queryInt(c *gin.Context, key string, def, min, max int) (int, bool) {
	raw := c.Query(key)
	if raw == "" {
		return def, true
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < min || v > max {
		httpapi.BadRequest(c, key+" 不合法")
		return 0, false
	}
	return v, true
}

func writeUpstreamJSON(c *gin.Context, body []byte, cacheState string) {
	c.Header("X-Update-Cache", cacheState)
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, "application/json; charset=utf-8", body)
}

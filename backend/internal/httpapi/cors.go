package httpapi

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// CORS 允许的跨源方法与请求头（3 号 M1）：客户端用 Authorization 传票据，不用 Cookie。
const (
	corsAllowMethods = "GET, POST, DELETE"
	corsAllowHeaders = "Authorization, Content-Type, Accept"
)

// CORS 按来源白名单放行跨源请求（3 号 M1）。
// 只对 /api/v1 与 /healthz 生效；白名单为空时不加任何头。
// 头在 c.Next() 之前写，401/429 等错误响应也能被前端读到；OPTIONS 直接 204 并中止。
func CORS(origins []string, maxAge time.Duration) gin.HandlerFunc {
	allowed := make(map[string]bool, len(origins))
	for _, origin := range origins {
		if origin != "" {
			allowed[origin] = true
		}
	}
	age := strconv.FormatInt(int64(maxAge/time.Second), 10)
	return func(c *gin.Context) {
		if !corsPath(c.Request.URL.Path) {
			c.Next()
			return
		}
		origin := c.GetHeader("Origin")
		// Origin: null 永远不放行（3 号决策项 4），按普通不命中处理。
		if origin == "" || origin == "null" || !allowed[origin] {
			c.Next()
			return
		}
		c.Header("Access-Control-Allow-Origin", origin)
		c.Header("Access-Control-Allow-Methods", corsAllowMethods)
		c.Header("Access-Control-Allow-Headers", corsAllowHeaders)
		c.Header("Access-Control-Max-Age", age)
		c.Header("Vary", "Origin")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

// corsPath 只放行客户端前缀与公共探测；/admin/v1 不加 CORS 头（3 号 M1）。
func corsPath(path string) bool {
	if path == "/healthz" || path == "/api/v1" {
		return true
	}
	return strings.HasPrefix(path, "/healthz/") || strings.HasPrefix(path, "/api/v1/")
}

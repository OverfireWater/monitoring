package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/httpapi"
)

// RateLimitKey 按指定 key（如设备号）限流，而不是按来源 IP（26 号 M4 的「每设备 3 次/分钟」）。
func TestRateLimitKeyUsesCustomKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("who", c.GetHeader("X-Who"))
	})
	r.GET("/x", httpapi.RateLimitKey("k", 2, 60_000_000_000, func(c *gin.Context) string {
		return c.GetString("who")
	}), func(c *gin.Context) { c.Status(http.StatusOK) })

	do := func(who string) int {
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		req.Header.Set("X-Who", who)
		req.Header.Set("X-Forwarded-For", "203.0.113.10") // 同一个 IP
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code
	}
	// 同一个 key 第 3 次被限（逐次断言，避免 staticcheck 认为同表达式）
	if got := do("a"); got != 200 {
		t.Fatalf("第 1 次应 200，实际 %d", got)
	}
	if got := do("a"); got != 200 {
		t.Fatalf("第 2 次应 200，实际 %d", got)
	}
	if got := do("a"); got != http.StatusTooManyRequests {
		t.Fatalf("第 3 次应 429，实际 %d", got)
	}
	// 同一 IP 但另一个 key 不受影响
	if do("b") != 200 {
		t.Fatalf("key=b 应放行（按 key 而非 IP 计数）")
	}
}

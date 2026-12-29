package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/httpapi"
)

type fakeTicket struct{}

func (fakeTicket) VerifyTicket(_ context.Context, ticket string) (uint64, error) {
	switch ticket {
	case "good-ticket":
		return 42, nil
	case "db-down":
		return 0, errors.New("driver: bad connection")
	}
	return 0, domain.ErrNotFound
}

type fakeAdmin struct{}

func (fakeAdmin) VerifySession(_ context.Context, token string) (uint64, error) {
	if token == "good-session" {
		return 7, nil
	}
	return 0, domain.ErrNotFound
}

func codeOf(t *testing.T, w *httptest.ResponseRecorder) int {
	t.Helper()
	var resp struct {
		Code int `json:"code"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("响应不是合法 JSON: %s", w.Body.String())
	}
	return resp.Code
}

func mustNets(t *testing.T, cidrs ...string) []*net.IPNet {
	t.Helper()
	nets, err := httpapi.ParseCIDRs(join(cidrs))
	if err != nil {
		t.Fatalf("解析 CIDR 失败: %v", err)
	}
	return nets
}

func join(items []string) string {
	out := ""
	for i, item := range items {
		if i > 0 {
			out += ","
		}
		out += item
	}
	return out
}

// 客户端票据：缺失 / 无效 / 有效 / DB 故障（503，不是 401）。
func TestDeviceTicket(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/x", httpapi.DeviceTicket(fakeTicket{}), dummy)

	cases := []struct {
		name   string
		header string
		status int
		code   int
	}{
		{"缺失", "", http.StatusUnauthorized, 10001},
		{"scheme 不匹配", "Bearer abc", http.StatusUnauthorized, 10001},
		{"空令牌", "Device ", http.StatusUnauthorized, 10001},
		{"无效", "Device bad", http.StatusUnauthorized, 10002},
		{"有效（大小写不敏感）", "device good-ticket", http.StatusOK, 0},
		{"DB 故障不伪装成票据无效", "Device db-down", http.StatusServiceUnavailable, 102},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/x", nil)
			if c.header != "" {
				req.Header.Set("Authorization", c.header)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != c.status {
				t.Fatalf("状态码=%d，应 %d", w.Code, c.status)
			}
			if c.status != http.StatusOK && codeOf(t, w) != c.code {
				t.Fatalf("业务码=%d，应 %d", codeOf(t, w), c.code)
			}
		})
	}
}

// 管理端会话：无 Cookie 直接 401 + 2xxxx。
func TestAdminSessionMissingCookie(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/y", httpapi.AdminSession(fakeAdmin{}), dummy)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/y", nil))
	if w.Code != http.StatusUnauthorized || codeOf(t, w) != 20002 {
		t.Fatalf("状态码=%d 业务码=%d，应 401/20002", w.Code, codeOf(t, w))
	}
}

// CSRF 双提交：写接口无头 → 403 + 20003；一致 → 放行；GET 不校验；PATCH 也要校验。
func TestCSRF(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/w", httpapi.CSRF(), dummy)
	r.PATCH("/w", httpapi.CSRF(), dummy)
	r.GET("/w", httpapi.CSRF(), dummy)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/w", nil))
	if w.Code != http.StatusForbidden || codeOf(t, w) != 20003 {
		t.Fatalf("无 CSRF 头：状态码=%d 业务码=%d，应 403/20003", w.Code, codeOf(t, w))
	}

	req := httptest.NewRequest(http.MethodPatch, "/w", nil)
	req.Header.Set(httpapi.CSRFHeaderName, "token-1")
	req.AddCookie(&http.Cookie{Name: httpapi.CSRFCookieName, Value: "token-1"})
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req)
	if w2.Code != http.StatusOK {
		t.Fatalf("PATCH 双提交一致时状态码=%d，应 200", w2.Code)
	}

	w3 := httptest.NewRecorder()
	r.ServeHTTP(w3, httptest.NewRequest(http.MethodGet, "/w", nil))
	if w3.Code != http.StatusOK {
		t.Fatalf("GET 状态码=%d，应 200", w3.Code)
	}
}

// 来源白名单：非白名单 403 + 20004；白名单放行；转发头不能伪造来源。
func TestSourceAllow(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	// 与生产一致：未配置 TRUSTED_PROXIES 时不信任任何转发头（见 cmd/api newEngine）
	if err := r.SetTrustedProxies(nil); err != nil {
		t.Fatalf("设置可信代理解析失败: %v", err)
	}
	r.GET("/deny", httpapi.SourceAllow(mustNets(t, "10.0.0.0/8")), dummy)
	r.GET("/allow", httpapi.SourceAllow(mustNets(t, "192.0.2.0/24")), dummy)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/deny", nil))
	if w.Code != http.StatusForbidden || codeOf(t, w) != 20004 {
		t.Fatalf("非白名单：状态码=%d 业务码=%d，应 403/20004", w.Code, codeOf(t, w))
	}

	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, httptest.NewRequest(http.MethodGet, "/allow", nil))
	if w2.Code != http.StatusOK {
		t.Fatalf("白名单放行失败：%d", w2.Code)
	}

	for _, header := range []string{"X-Forwarded-For", "X-Real-IP"} {
		req := httptest.NewRequest(http.MethodGet, "/deny", nil)
		req.RemoteAddr = "192.0.2.10:1234"
		req.Header.Set(header, "10.9.9.9")
		w3 := httptest.NewRecorder()
		r.ServeHTTP(w3, req)
		if w3.Code != http.StatusForbidden {
			t.Fatalf("%s 伪造后仍应 403，实际 %d", header, w3.Code)
		}
	}
}

// 非法 CIDR 与空配置必须报错（禁止静默兜底）。
func TestParseCIDRsStrict(t *testing.T) {
	for _, raw := range []string{"", " , ", "10.0.0.0/33", "abc"} {
		if _, err := httpapi.ParseCIDRs(raw); err == nil {
			t.Fatalf("配置 %q 应报错", raw)
		}
	}
	nets, err := httpapi.ParseCIDRs("127.0.0.1/32, 10.0.0.0/8")
	if err != nil || len(nets) != 2 {
		t.Fatalf("合法配置解析失败：nets=%d err=%v", len(nets), err)
	}
}

// MJPEG 流式端点允许 ?ticket= 兜底（<img src> 带不了请求头），但只能用于 .mjpg GET。
func TestDeviceTicketQueryOnlyForMJPEG(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/devices/:id/live.mjpg", httpapi.DeviceTicket(fakeTicket{}), dummy)
	r.GET("/devices/:id", httpapi.DeviceTicket(fakeTicket{}), dummy)
	r.POST("/devices/:id/live.mjpg", httpapi.DeviceTicket(fakeTicket{}), dummy)

	cases := []struct {
		name   string
		method string
		path   string
		status int
	}{
		{"MJPEG 用 query 票据可过", http.MethodGet, "/devices/1/live.mjpg?ticket=good-ticket", http.StatusOK},
		{"MJPEG 无效 query 票据", http.MethodGet, "/devices/1/live.mjpg?ticket=bad", http.StatusUnauthorized},
		{"普通接口不接受 query 票据", http.MethodGet, "/devices/1?ticket=good-ticket", http.StatusUnauthorized},
		{"非 GET 不接受 query 票据", http.MethodPost, "/devices/1/live.mjpg?ticket=good-ticket", http.StatusUnauthorized},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(c.method, c.path, nil))
			if w.Code != c.status {
				t.Fatalf("状态码=%d，应 %d", w.Code, c.status)
			}
		})
	}
}

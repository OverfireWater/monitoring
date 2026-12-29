package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/httpapi"
)

var corsOrigins = []string{"tauri://localhost", "http://tauri.localhost", "http://localhost"}

// newCORSEngine 复现线上形态：engine 级 CORS、只有 POST /enroll 而没有 OPTIONS 路由。
func newCORSEngine(origins []string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(httpapi.CORS(origins, 600*time.Second), func(c *gin.Context) {
		c.Header("X-After-CORS", "1")
		c.Next()
	})
	engine.POST("/api/v1/enroll", dummy)
	engine.GET("/api/v1/ping", dummy)
	engine.GET("/api/v1/devices", func(c *gin.Context) {
		httpapi.Fail(c, http.StatusUnauthorized, httpapi.CodeClientTicketMissing, "缺少客户端票据")
	})
	engine.GET("/admin/v1/sessions", dummy)
	engine.GET("/healthz", dummy)
	return engine
}

func corsRequest(engine *gin.Engine, method, path, origin string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if method == http.MethodOptions {
		req.Header.Set("Access-Control-Request-Method", "POST")
		req.Header.Set("Access-Control-Request-Headers", "authorization,content-type")
	}
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	return w
}

func assertNoCORS(t *testing.T, w *httptest.ResponseRecorder, label string) {
	t.Helper()
	for key, values := range w.Header() {
		if strings.HasPrefix(key, "Access-Control-") {
			t.Fatalf("%s：不应有跨源头，实际 %s=%q", label, key, values)
		}
	}
}

func TestCORSPreflight(t *testing.T) {
	engine := newCORSEngine(corsOrigins)
	w := corsRequest(engine, http.MethodOptions, "/api/v1/enroll", "http://localhost")
	if w.Code != http.StatusNoContent {
		t.Fatalf("预检状态码=%d，应 204", w.Code)
	}
	want := map[string]string{
		"Access-Control-Allow-Origin":  "http://localhost",
		"Access-Control-Allow-Methods": "GET, POST, DELETE",
		"Access-Control-Allow-Headers": "Authorization, Content-Type, Accept",
		"Access-Control-Max-Age":       "600",
		"Vary":                         "Origin",
	}
	for key, value := range want {
		if got := w.Header().Get(key); got != value {
			t.Fatalf("预检响应头 %s=%q，应 %q", key, got, value)
		}
	}
	if w.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Fatalf("不应输出 Access-Control-Allow-Credentials")
	}
	if w.Header().Get("X-After-CORS") != "" {
		t.Fatalf("预检不应进入后续中间件")
	}
}

func TestCORSAllowed(t *testing.T) {
	engine := newCORSEngine(corsOrigins)
	w := corsRequest(engine, http.MethodGet, "/api/v1/ping", "tauri://localhost")
	if w.Code != http.StatusOK {
		t.Fatalf("GET ping 状态码=%d，应 200", w.Code)
	}
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "tauri://localhost" {
		t.Fatalf("ACAO=%q，应回显 origin", got)
	}
	if got := w.Header().Get("Vary"); got != "Origin" {
		t.Fatalf("Vary=%q，应 Origin", got)
	}
	if w.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Fatalf("不应输出 Access-Control-Allow-Credentials")
	}

	w401 := corsRequest(engine, http.MethodGet, "/api/v1/devices", "http://localhost")
	if w401.Code != http.StatusUnauthorized {
		t.Fatalf("无票据状态码=%d，应 401", w401.Code)
	}
	if got := w401.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost" {
		t.Fatalf("401 响应 ACAO=%q，应仍回显 origin", got)
	}

	wh := corsRequest(engine, http.MethodGet, "/healthz", "http://tauri.localhost")
	if wh.Code != http.StatusOK || wh.Header().Get("Access-Control-Allow-Origin") != "http://tauri.localhost" {
		t.Fatalf("/healthz 状态码=%d ACAO=%q，应 200 且带 ACAO", wh.Code, wh.Header().Get("Access-Control-Allow-Origin"))
	}
}

func TestCORSNotAllowed(t *testing.T) {
	cases := []struct {
		name    string
		origins []string
		method  string
		path    string
		origin  string
		status  int
	}{
		{"来源不在白名单", corsOrigins, http.MethodGet, "/api/v1/ping", "http://evil.invalid", http.StatusOK},
		{"Origin: null", corsOrigins, http.MethodGet, "/api/v1/ping", "null", http.StatusOK},
		{"白名单为空", nil, http.MethodGet, "/api/v1/ping", "tauri://localhost", http.StatusOK},
		{"白名单为空也不放行 /healthz", nil, http.MethodGet, "/healthz", "http://localhost", http.StatusOK},
		{"管理端不放行", corsOrigins, http.MethodGet, "/admin/v1/sessions", "tauri://localhost", http.StatusOK},
		{"管理端预检不放行", corsOrigins, http.MethodOptions, "/admin/v1/sessions", "http://localhost", http.StatusNotFound},
		{"非白名单预检落 NoRoute", corsOrigins, http.MethodOptions, "/api/v1/enroll", "http://evil.invalid", http.StatusNotFound},
	}
	for _, c := range cases {
		engine := newCORSEngine(c.origins)
		w := corsRequest(engine, c.method, c.path, c.origin)
		if w.Code != c.status {
			t.Fatalf("%s：状态码=%d，应 %d", c.name, w.Code, c.status)
		}
		assertNoCORS(t, w, c.name)
	}
}

package httpapi_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/admin"
	adminhandler "monitoring/backend/internal/admin/handler"
	"monitoring/backend/internal/api"
	apihandler "monitoring/backend/internal/api/handler"
	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/httpapi"
)

// 错误码分段：0xxx 公共 / 1xxxx 客户端 / 2xxxx 管理端（FromError 带作用域）。
func TestErrorCodes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/c/:kind", func(c *gin.Context) { httpapi.FromError(c, httpapi.ScopeClient, errFor(c.Param("kind"))) })
	r.GET("/a/:kind", func(c *gin.Context) { httpapi.FromError(c, httpapi.ScopeAdmin, errFor(c.Param("kind"))) })

	cases := []struct {
		path   string
		status int
		code   int
	}{
		{"/c/validation", http.StatusBadRequest, 100},
		{"/c/forbidden", http.StatusForbidden, 10003},
		{"/c/notfound", http.StatusNotFound, 104},
		{"/c/conflict", http.StatusConflict, 105},
		{"/c/internal", http.StatusInternalServerError, 101},
		{"/a/forbidden", http.StatusForbidden, 20001},
		{"/a/notfound", http.StatusNotFound, 104},
	}
	for _, c := range cases {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, c.path, nil))
		if w.Code != c.status || codeOf(t, w) != c.code {
			t.Fatalf("%s：状态码=%d 业务码=%d，应 %d/%d", c.path, w.Code, codeOf(t, w), c.status, c.code)
		}
	}
}

func errFor(kind string) error {
	switch kind {
	case "validation":
		return domain.ErrValidation
	case "forbidden":
		return domain.ErrForbidden
	case "notfound":
		return domain.ErrNotFound
	case "conflict":
		return domain.ErrConflict
	}
	return errors.New("boom")
}

// 越权：客户端票据不能进 /admin/v1，管理员 Cookie 不能进 /api/v1（20 号 V3）。
func TestCrossPrefixRejected(t *testing.T) {
	gin.SetMode(gin.TestMode)
	log := testLogger()
	engine := gin.New()
	deps := api.Deps{
		Devices: apihandler.NewDeviceHandler(nil),
		Health:  apihandler.NewHealthHandler(nil),
		Ticket:  fakeTicket{},
		Log:     log,
	}
	api.Register(engine, deps)
	admin.Register(engine, admin.Deps{
		Devices:    adminhandler.NewDeviceHandler(nil),
		Auth:       fakeAdmin{},
		AllowCIDRs: mustNets(t, "192.0.2.0/24"),
		Log:        log,
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/v1/devices", nil)
	req.Header.Set("Authorization", "Device good-ticket")
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized || codeOf(t, w) != 20002 {
		t.Fatalf("客户端票据进管理端：状态码=%d 业务码=%d，应 401/20002", w.Code, codeOf(t, w))
	}

	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/devices", nil)
	req2.AddCookie(&http.Cookie{Name: httpapi.AdminCookieName, Value: "good-session"})
	w2 := httptest.NewRecorder()
	engine.ServeHTTP(w2, req2)
	if w2.Code != http.StatusUnauthorized || codeOf(t, w2) != 10001 {
		t.Fatalf("管理员 Cookie 进客户端：状态码=%d 业务码=%d，应 401/10001", w2.Code, codeOf(t, w2))
	}
}

// 限流：每窗口放行数 == limit（不 off-by-one），且超限返回 429/106。
func TestRateLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/l", httpapi.RateLimit("api", 2, 100*time.Millisecond), dummy)
	for i := 0; i < 2; i++ {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/l", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("第 %d 次应 200，实际 %d", i+1, w.Code)
		}
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/l", nil))
	if w.Code != http.StatusTooManyRequests || codeOf(t, w) != 106 {
		t.Fatalf("超限：状态码=%d 业务码=%d，应 429/106", w.Code, codeOf(t, w))
	}

	time.Sleep(150 * time.Millisecond)
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, httptest.NewRequest(http.MethodGet, "/l", nil))
	if w2.Code != http.StatusOK {
		t.Fatalf("新窗口应重新放行，实际 %d", w2.Code)
	}
}

// 访问日志：一条请求一条 INFO，带 route_group 与路由模板，不含 query。
func TestAccessLog(t *testing.T) {
	gin.SetMode(gin.TestMode)
	buf := &bytes.Buffer{}
	log := slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	r := gin.New()
	r.Use(httpapi.RouteGroup("admin"), httpapi.AccessLog(log))
	r.GET("/devices", dummy)
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/devices?token=secret", nil))
	out := buf.String()
	if !bytes.Contains(buf.Bytes(), []byte("route_group=admin")) || !bytes.Contains(buf.Bytes(), []byte("path=/devices")) {
		t.Fatalf("访问日志缺字段：%s", out)
	}
	if bytes.Contains(buf.Bytes(), []byte("secret")) {
		t.Fatalf("访问日志不应包含查询串：%s", out)
	}
}

type recordingSink struct{ events []httpapi.AuditEvent }

func (s *recordingSink) Write(_ context.Context, e httpapi.AuditEvent) error {
	s.events = append(s.events, e)
	return nil
}

// 审计：GET 不写，写方法写；主体 ID 从上下文取；sink 报错不改响应；nil sink 不 panic。
func TestAudit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	sink := &recordingSink{}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("routeGroup", "admin")
		c.Set("adminID", uint64(9))
	}, httpapi.Audit(sink, "admin", nil))
	r.GET("/g", dummy)
	r.POST("/p", dummy)

	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/g", nil))
	if len(sink.events) != 0 {
		t.Fatalf("GET 不应写审计，实际 %d 条", len(sink.events))
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/p", nil))
	if len(sink.events) != 1 || sink.events[0].ActorID != 9 || sink.events[0].ActorType != "admin" {
		t.Fatalf("写审计不符合预期：%+v", sink.events)
	}
	if w.Code != http.StatusOK {
		t.Fatalf("审计不影响业务响应，状态码=%d", w.Code)
	}

	nilSink := gin.New()
	nilSink.Use(httpapi.Audit(nil, "client", nil))
	nilSink.POST("/x", dummy)
	nilSink.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/x", nil))
}

// 业务代码已写审计（MarkAudited）时，中间件不重复记录。
func TestAuditSkippedWhenMarked(t *testing.T) {
	gin.SetMode(gin.TestMode)
	sink := &recordingSink{}
	r := gin.New()
	r.Use(httpapi.Audit(sink, "admin", nil))
	r.POST("/marked", func(c *gin.Context) {
		httpapi.MarkAudited(c)
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/marked", nil))
	if len(sink.events) != 0 {
		t.Fatalf("已标记审计的请求不应重复写，实际 %d 条", len(sink.events))
	}
}

type fakeRenewer struct {
	calls   int
	renewed bool
}

func (f *fakeRenewer) Renew(context.Context, string) (bool, time.Duration, error) {
	f.calls++
	return f.renewed, 12 * time.Hour, nil
}

// 续期成功时刷新 mn_admin Cookie，保证浏览器端不早于服务端过期。
func TestRenewSessionRefreshesCookie(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Next()
	})
	renewer := &fakeRenewer{renewed: true}
	h := gin.HandlerFunc(func(c *gin.Context) { c.Status(http.StatusOK) })
	r.GET("/x", httpapi.RenewSession(renewer, testLogger(), false), h)

	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.AddCookie(&http.Cookie{Name: httpapi.AdminCookieName, Value: "tok-1"})
	req.AddCookie(&http.Cookie{Name: httpapi.CSRFCookieName, Value: "csrf-1"})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if renewer.calls != 1 {
		t.Fatalf("应调用续期 1 次，实际 %d", renewer.calls)
	}
	var gotAdmin, gotCSRF *http.Cookie
	for _, c := range w.Result().Cookies() {
		switch c.Name {
		case httpapi.AdminCookieName:
			gotAdmin = c
		case httpapi.CSRFCookieName:
			gotCSRF = c
		}
	}
	if gotAdmin == nil || gotAdmin.Value != "tok-1" || gotAdmin.MaxAge <= 0 || gotAdmin.Path != "/admin" {
		t.Fatalf("未刷新 mn_admin Cookie: %+v", gotAdmin)
	}
	if gotCSRF == nil || gotCSRF.Value != "csrf-1" || gotCSRF.MaxAge != gotAdmin.MaxAge {
		t.Fatalf("未同步刷新 mn_csrf Cookie: %+v", gotCSRF)
	}
}

// 未实际续期时不重设 Cookie（避免无意义 Set-Cookie 与登出抢先续期）。
func TestRenewSessionSkipsCookieWhenNotRenewed(t *testing.T) {
	gin.SetMode(gin.TestMode)
	renewer := &fakeRenewer{renewed: false}
	r := gin.New()
	r.GET("/x", httpapi.RenewSession(renewer, testLogger(), false), func(c *gin.Context) { c.Status(http.StatusOK) })
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.AddCookie(&http.Cookie{Name: httpapi.AdminCookieName, Value: "tok-1"})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if len(w.Result().Cookies()) != 0 {
		t.Fatalf("未续期不应下发 Set-Cookie: %v", w.Result().Cookies())
	}
}

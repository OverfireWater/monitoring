package handler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/admin"
	adminhandler "monitoring/backend/internal/admin/handler"
	"monitoring/backend/internal/admin/service"
	"monitoring/backend/internal/domain"
)

type fakeSettingSvc struct {
	items []domain.Setting
	err   error
}

func (f *fakeSettingSvc) List(context.Context) ([]domain.Setting, error) { return f.items, f.err }
func (f *fakeSettingSvc) Update(context.Context, map[string]string, uint64, string) error {
	return f.err
}

type fakeOverviewSvc struct{ data service.Overview }

func (f fakeOverviewSvc) Load(context.Context) (service.Overview, error) { return f.data, nil }

func adminJSONRouter(register func(*gin.Engine)) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("adminID", uint64(1)) })
	register(r)
	return r
}

func TestSettingGetAndPut(t *testing.T) {
	svc := &fakeSettingSvc{items: []domain.Setting{{Key: "client.ticket.ttl_seconds", Value: "900"}}}
	h := adminhandler.NewSettingHandler(svc)
	r := adminJSONRouter(func(r *gin.Engine) {
		r.GET("/settings", h.List)
		r.PUT("/settings", h.Update)
	})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/settings", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"client.ticket.ttl_seconds"`) {
		t.Fatalf("GET 状态码=%d body=%s", w.Code, w.Body.String())
	}

	payload := `{"values":{"client.ticket.ttl_seconds":"1200"}}`
	req := httptest.NewRequest(http.MethodPut, "/settings", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req)
	if w2.Code != http.StatusOK {
		t.Fatalf("PUT 状态码=%d body=%s", w2.Code, w2.Body.String())
	}

	empty := httptest.NewRequest(http.MethodPut, "/settings", strings.NewReader(`{"values":{}}`))
	empty.Header.Set("Content-Type", "application/json")
	w3 := httptest.NewRecorder()
	r.ServeHTTP(w3, empty)
	if w3.Code != http.StatusBadRequest {
		t.Fatalf("空 values 应 400，实际 %d", w3.Code)
	}
}

func TestOverviewRecentAudits(t *testing.T) {
	h := adminhandler.NewOverviewHandler(fakeOverviewSvc{data: service.Overview{
		DevicesTotal: 2, DevicesEnabled: 1, ClientsPending: 1, ClientsTotal: 3,
		RecentAudits: []domain.AuditLog{{ID: 1, Action: "admin.login", Result: 1}},
	}})
	r := adminJSONRouter(func(r *gin.Engine) { r.GET("/overview", h.Load) })
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/overview", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("状态码=%d", w.Code)
	}
	for _, want := range []string{`"devicesTotal":2`, `"clientsPending":1`, `"recentAudits"`, `"admin.login"`} {
		if !strings.Contains(w.Body.String(), want) {
			t.Fatalf("响应缺 %s：%s", want, w.Body.String())
		}
	}
}

// 审计接口只读：真实路由表里不存在任何 DELETE /audit（V7）。
func TestAuditHasNoDeleteRoute(t *testing.T) {
	for _, rt := range admin.Routes(admin.Deps{}) {
		if rt.Method == http.MethodDelete && rt.Path == "/audit" {
			t.Fatalf("审计路由不应支持 DELETE：%+v", rt)
		}
	}
}

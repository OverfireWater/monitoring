package httpapi_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/httpapi"
	"monitoring/backend/internal/sqlstats"
)

// SQLBudget：预算内不触发 hook；超预算触发 hook；panic 路径仍统计；log=nil 不 panic。
func TestSQLBudget(t *testing.T) {
	gin.SetMode(gin.TestMode)
	log := slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelDebug}))

	var gotCount, gotBudget int
	httpapi.SetBudgetHook(func(_ *gin.Context, count, budget int) {
		gotCount, gotBudget = count, budget
	})
	t.Cleanup(func() { httpapi.SetBudgetHook(nil) })

	// 1) 预算内
	okEngine := gin.New()
	okEngine.Use(httpapi.RouteGroup("api"), httpapi.SQLBudget(1, log))
	okEngine.GET("/ok", func(c *gin.Context) {
		emitSQL(c, 1)
		c.Status(http.StatusOK)
	})
	okEngine.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/ok", nil))
	if gotCount != 0 {
		t.Fatalf("预算内不应触发 hook，count=%d", gotCount)
	}

	// 2) 超预算
	overEngine := gin.New()
	overEngine.Use(httpapi.RouteGroup("api"), httpapi.SQLBudget(1, log))
	overEngine.GET("/over", func(c *gin.Context) {
		emitSQL(c, 2)
		c.Status(http.StatusOK)
	})
	overEngine.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/over", nil))
	if gotCount != 2 || gotBudget != 1 {
		t.Fatalf("超预算未触发 hook：count=%d budget=%d", gotCount, gotBudget)
	}

	// 3) panic 路径：defer 保证统计仍执行
	gotCount = 0
	panicky := gin.New()
	panicky.Use(gin.Recovery(), httpapi.RouteGroup("api"), httpapi.SQLBudget(1, log))
	panicky.GET("/boom", func(c *gin.Context) {
		emitSQL(c, 3)
		panic("boom")
	})
	w := httptest.NewRecorder()
	panicky.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/boom", nil))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("panic 状态码=%d，应 500", w.Code)
	}
	if gotCount != 3 {
		t.Fatalf("panic 路径未统计：count=%d", gotCount)
	}

	// 4) log=nil 不 panic
	nilLog := gin.New()
	nilLog.Use(httpapi.SQLBudget(0, nil))
	nilLog.GET("/nilog", func(c *gin.Context) { c.Status(http.StatusOK) })
	nilLog.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/nilog", nil))
}

// emitSQL 通过 context 里的计量器模拟 handler 发 n 条 SQL。
func emitSQL(c *gin.Context, n int) {
	counter := sqlstats.FromContext(c.Request.Context())
	for i := 0; i < n; i++ {
		counter.Inc(time.Millisecond, false)
	}
}

// SQLBudgetFor 的覆盖只作用于本路由：跑过一次覆盖路由后，默认预算路由不应被污染（review-15g N1）。
func TestSQLBudgetOverrideNotLeaked(t *testing.T) {
	gin.SetMode(gin.TestMode)
	log := slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelDebug}))

	var fired []int
	httpapi.SetBudgetHook(func(_ *gin.Context, count, _ int) { fired = append(fired, count) })
	t.Cleanup(func() { httpapi.SetBudgetHook(nil) })

	engine := gin.New()
	engine.Use(httpapi.RouteGroup("api"), httpapi.SQLBudget(1, log))
	// 覆盖路由：预算 5，跑 3 条 SQL，不应触发
	engine.GET("/wide", httpapi.SQLBudgetFor(5), func(c *gin.Context) {
		emitSQL(c, 3)
		c.Status(http.StatusOK)
	})
	// 默认路由：预算 1，跑 2 条 SQL，应触发
	engine.GET("/narrow", func(c *gin.Context) {
		emitSQL(c, 2)
		c.Status(http.StatusOK)
	})

	engine.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/wide", nil))
	if len(fired) != 0 {
		t.Fatalf("覆盖路由（3 条 < 预算 5）不应触发，fired=%v", fired)
	}
	engine.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/narrow", nil))
	if len(fired) != 1 || fired[0] != 2 {
		t.Fatalf("默认预算路由应仍按 1 触发一次，fired=%v（覆盖值泄漏则不会触发）", fired)
	}
	// 再跑一次默认路由，确认预算没被改写成 5
	engine.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/narrow", nil))
	if len(fired) != 2 {
		t.Fatalf("第二次请求仍应按预算 1 触发，fired=%v", fired)
	}
}

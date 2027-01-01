// cmd/routes 导出路由清单并做前缀/中间件断言（20 号 M6）。
// 用法：go run ./cmd/routes          （清单 + 断言）
//
//	go run ./cmd/routes -assert     （只断言，失败 exit 1）
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"reflect"
	"runtime"
	"strings"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/admin"
	adminhandler "monitoring/backend/internal/admin/handler"
	"monitoring/backend/internal/api"
	apihandler "monitoring/backend/internal/api/handler"
	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/httpapi"
)

func main() {
	assertOnly := flag.Bool("assert", false, "只做断言，不打印清单")
	flag.Parse()

	gin.SetMode(gin.ReleaseMode)
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	allowNets, err := httpapi.ParseCIDRs("127.0.0.1/32")
	if err != nil {
		fmt.Fprintln(os.Stderr, "解析白名单失败:", err)
		os.Exit(1)
	}
	engine := gin.New()
	apiDeps := api.Deps{
		Devices:     apihandler.NewDeviceHandler(routesStubDeviceService{}),
		Playback:    apihandler.NewPlaybackHandler(routesStubDeviceService{}),
		Credentials: apihandler.NewCredentialHandler(routesStubCredentialService{}),
		Live:        apihandler.NewLiveHandler(routesStubLiveService{}),
		Health:      apihandler.NewHealthHandler(nil),
		Enroll:      apihandler.NewEnrollHandler(nil),
		Update:      apihandler.NewUpdateHandler(nil),
		Ticket:      nil,
		Log:         log,
	}
	adminDeps := admin.Deps{
		Session:    adminhandler.NewSessionHandler(nil, false),
		Devices:    adminhandler.NewDeviceHandler(routesStubAdminDeviceService{}),
		Clients:    adminhandler.NewClientHandler(nil),
		AuditH:     adminhandler.NewAuditHandler(nil),
		Overview:   adminhandler.NewOverviewHandler(nil),
		Settings:   adminhandler.NewSettingHandler(nil),
		Auth:       nil,
		Renewer:    nil,
		AllowCIDRs: allowNets,
		Log:        log,
	}
	api.RegisterPublic(engine, apiDeps)
	api.Register(engine, apiDeps)
	admin.Register(engine, adminDeps)

	failures := 0
	if !*assertOnly {
		fmt.Printf("%-6s %-28s %-34s %s\n", "方法", "完整路径", "handler", "中间件")
	}
	failures += printGroup(api.PublicPrefix, publicChain(), toRows(api.PublicRoutes(apiDeps)), *assertOnly)
	failures += printGroup(api.Prefix, api.Chain(), toRows(api.Routes(apiDeps)), *assertOnly)
	failures += printGroup(admin.Prefix, admin.Chain(), adminRows(admin.Routes(adminDeps)), *assertOnly)
	if failures > 0 {
		fmt.Fprintf(os.Stderr, "路由断言失败 %d 条\n", failures)
		os.Exit(1)
	}
	if !*assertOnly {
		fmt.Println("\n断言通过：前缀、中间件矩阵、票据豁免表符合 20 号 M2/M3/M6")
	}
}

// publicChain 公共探测路由的中间件标签（与 api.RegisterPublic 一致）。
func publicChain() []string {
	return []string{httpapi.MwRouteGroup, httpapi.MwRequestID, httpapi.MwAccessLog, httpapi.MwRecover}
}

// row 统一三组路由定义，便于同一份清单打印与断言。
type row struct {
	Method string
	Path   string
	Chain  []string
	// ExtraNames 是该路由 Extra 中间件的函数名（不含 Handle），用于断言「标签 ≠ 实际中间件」这类缺陷。
	ExtraNames []string
	Handle     gin.HandlerFunc
}

func toRows(routes []api.Route) []row {
	out := make([]row, 0, len(routes))
	for _, rt := range routes {
		names := make([]string, 0, len(rt.Extra))
		for _, fn := range rt.Extra {
			names = append(names, shortFuncName(fn))
		}
		out = append(out, row{Method: rt.Method, Path: rt.Path, Chain: rt.Chain, ExtraNames: names, Handle: rt.Handle})
	}
	return out
}

func adminRows(routes []admin.Route) []row {
	out := make([]row, 0, len(routes))
	for _, rt := range routes {
		names := make([]string, 0, len(rt.Extra))
		for _, fn := range rt.Extra {
			names = append(names, shortFuncName(fn))
		}
		out = append(out, row{Method: rt.Method, Path: rt.Path, Chain: rt.Chain, ExtraNames: names, Handle: rt.Handle})
	}
	return out
}

func printGroup(prefix string, chain []string, routes []row, assertOnly bool) int {
	failures := 0
	if len(routes) == 0 {
		fmt.Fprintf(os.Stderr, "%s 下没有任何路由\n", prefix)
		return 1
	}
	for _, rt := range routes {
		mw := append(append([]string{}, chain...), rt.Chain...)
		if !assertOnly {
			fmt.Printf("%-6s %-28s %-34s %s\n", rt.Method, prefix+rt.Path, funcName(rt.Handle), strings.Join(mw, " > "))
		}
		failures += assertRoute(prefix, rt.Method+" "+rt.Path, mw)
		failures += assertExtra(prefix, rt.Method+" "+rt.Path, rt.Chain, rt.ExtraNames)
	}
	return failures
}

// assertRoute 校验中间件矩阵：管理端三件套齐全；客户端除豁免表外必须有票据、且不得含会话。
func assertRoute(prefix, key string, mw []string) int {
	has := func(target string) bool {
		for _, name := range mw {
			if name == target {
				return true
			}
		}
		return false
	}
	switch prefix {
	case admin.Prefix:
		if !has(httpapi.MwSourceAllow) {
			fmt.Fprintf(os.Stderr, "%s %s：缺少来源白名单\n", prefix, key)
			return 1
		}
		if admin.SessionExempt[key] {
			if has(httpapi.MwAdminSession) || has(httpapi.MwCSRF) {
				fmt.Fprintf(os.Stderr, "%s %s：豁免路由不应带会话/CSRF\n", prefix, key)
				return 1
			}
			return 0
		}
		for _, need := range []string{httpapi.MwAdminSession, httpapi.MwCSRF, httpapi.MwAudit} {
			if !has(need) {
				fmt.Fprintf(os.Stderr, "%s %s：缺少中间件「%s」\n", prefix, key, need)
				return 1
			}
		}
		return 0
	case api.Prefix:
		if has(httpapi.MwAdminSession) || has(httpapi.MwCSRF) {
			fmt.Fprintf(os.Stderr, "%s %s：客户端路由不得含会话/CSRF\n", prefix, key)
			return 1
		}
		if !has(httpapi.MwDeviceTicket) && !api.TicketExempt[key] {
			fmt.Fprintf(os.Stderr, "%s %s：客户端路由缺少票据校验且不在豁免表\n", prefix, key)
			return 1
		}
		return 0
	}
	return 0
}

// assertExtra 校验「Chain 标签」与「Extra 实际中间件」一致——Chain 只是标签，不驱动执行。
// 26 号 review-26 的实测缺陷就是 Chain 写了 DeviceTicket 但 Extra 忘了挂（标签绿、行为 400）。
func assertExtra(prefix, key string, chain, extra []string) int {
	need := map[string]string{
		httpapi.MwDeviceTicket:    "DeviceTicket",
		httpapi.MwEnrollRateLimit: "RateLimit",
		httpapi.MwRateLimit:       "RateLimit",
		httpapi.MwSQLBudget:       "SQLBudget",
	}
	hasExtra := func(target string) bool {
		for _, name := range extra {
			if strings.Contains(name, target) {
				return true
			}
		}
		return false
	}
	for _, tag := range chain {
		want, ok := need[tag]
		if !ok {
			continue
		}
		if !hasExtra(want) {
			fmt.Fprintf(os.Stderr, "%s %s：Chain 标签「%s」在 Extra 里没有对应的 %s（标签不驱动执行）\n",
				prefix, key, tag, want)
			return 1
		}
	}
	return 0
}

// shortFuncName 取中间件函数名的最后一段（如 DeviceTicket.func1 → DeviceTicket）。
func shortFuncName(fn gin.HandlerFunc) string {
	if fn == nil {
		return "nil"
	}
	full := runtime.FuncForPC(reflect.ValueOf(fn).Pointer()).Name()
	return full
}

// funcName 保留包路径，避免两端同名 handler 在清单里无法区分。
func funcName(fn gin.HandlerFunc) string {
	if fn == nil {
		return "nil"
	}
	full := runtime.FuncForPC(reflect.ValueOf(fn).Pointer()).Name()
	full = strings.ReplaceAll(full, "monitoring/backend/internal/", "")
	return strings.TrimSuffix(full, "-fm")
}

// routesStubDeviceService 只服务 cmd/routes 的路由清单打印：任何调用都返回未实现，
// 避免用 nil 依赖装配出「可以 nil」的错觉（review-12 N12）。
type routesStubDeviceService struct{}

func (routesStubDeviceService) List(context.Context, domain.DeviceListQuery) ([]domain.Device, int64, error) {
	return nil, 0, domain.ErrNotImplemented
}

func (routesStubDeviceService) Get(context.Context, uint64, uint64) (domain.Device, error) {
	return domain.Device{}, domain.ErrNotImplemented
}

func (routesStubDeviceService) HasEnabledCapability(context.Context, uint64, uint32) (bool, error) {
	return false, domain.ErrNotImplemented
}

// routesStubCredentialService 只服务 cmd/routes 的路由清单打印。
type routesStubCredentialService struct{}

func (routesStubCredentialService) Get(context.Context, uint64, uint64) (domain.Device, string, error) {
	return domain.Device{}, "", domain.ErrNotImplemented
}

// routesStubAdminDeviceService 同 routesStubDeviceService，仅服务管理端路由清单打印。
type routesStubAdminDeviceService struct{}

func (routesStubAdminDeviceService) List(context.Context, domain.DeviceListQuery) ([]domain.Device, int64, error) {
	return nil, 0, domain.ErrNotImplemented
}

func (routesStubAdminDeviceService) Get(context.Context, uint64) (domain.Device, error) {
	return domain.Device{}, domain.ErrNotImplemented
}

func (routesStubAdminDeviceService) Update(context.Context, uint64, uint64, string, domain.DeviceUpdate) error {
	return domain.ErrNotImplemented
}

// routesStubLiveService 只服务路由清单打印，任何调用返回未实现。
type routesStubLiveService struct{}

func (routesStubLiveService) Start(context.Context, uint64, uint64, string, string) (domain.LiveStartResult, error) {
	return domain.LiveStartResult{}, domain.ErrNotImplemented
}

func (routesStubLiveService) Heartbeat(context.Context, uint64, uint64) (domain.LiveSession, error) {
	return domain.LiveSession{}, domain.ErrNotImplemented
}

func (routesStubLiveService) Stop(context.Context, uint64, uint64) error {
	return domain.ErrNotImplemented
}

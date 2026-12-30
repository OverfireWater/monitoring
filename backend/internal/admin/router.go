// Package admin 管理端接口（前缀 /admin/v1，见 20 号 M2）。
package admin

import (
	"log/slog"
	"net"
	"time"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/admin/handler"
	"monitoring/backend/internal/httpapi"
)

// Prefix 管理端接口前缀。
const Prefix = "/admin/v1"

// Deps 管理端分组依赖（由 cmd/api 装配）。
type Deps struct {
	Session    *handler.SessionHandler
	Devices    *handler.DeviceHandler
	Clients    *handler.ClientHandler
	AuditH     *handler.AuditHandler
	Overview   *handler.OverviewHandler
	Settings   *handler.SettingHandler
	Auth       httpapi.AdminAuthenticator
	Renewer    httpapi.SessionRenewer
	Secure     bool // 生产环境 Cookie 加 Secure
	SQLBudget  int  // 0 = 默认 8（见 groupMiddleware 注释）
	AllowCIDRs []*net.IPNet
	Audit      httpapi.AuditSink
	Log        *slog.Logger
}

// Route 一条路由定义：注册与路由清单共用同一份（20 号 M6）。
type Route struct {
	Method string
	Path   string
	Chain  []string
	Extra  []gin.HandlerFunc
	Handle gin.HandlerFunc
}

// chainTags 基础链标签（所有管理端路由都带：来源白名单 + 限流）。
var chainTags = []string{
	httpapi.MwRouteGroup, httpapi.MwRequestID, httpapi.MwAccessLog, httpapi.MwSQLBudget,
	httpapi.MwAudit, httpapi.MwSourceAllow, httpapi.MwRateLimit, httpapi.MwRecover,
}

// protectedTags 受保护路由额外挂的链（会话 + 续期 + CSRF + 审计）。
var protectedTags = []string{httpapi.MwAdminSession, httpapi.MwSessionRenew, httpapi.MwCSRF}

// Chain 基础链标签。
func Chain() []string { return append([]string{}, chainTags...) }

// ProtectedChain 受保护路由的额外标签。
func ProtectedChain() []string { return append([]string{}, protectedTags...) }

// SessionExempt 不需要会话与 CSRF 的管理端路由（登录）。
var SessionExempt = map[string]bool{"POST /sessions": true}

func baseMiddleware(d Deps) []gin.HandlerFunc {
	budget := d.SQLBudget
	if budget == 0 {
		budget = 8
	}
	fns := []gin.HandlerFunc{
		httpapi.RouteGroup("admin"),
		httpapi.RequestID(),
		httpapi.AccessLog(d.Log),
		// 预算 8：管理端受保护接口 = 会话校验 + 续期查询 + 业务查询 + 业务审计 + 中间件审计（见 19 号 M5 的例外登记）
		httpapi.SQLBudget(budget, d.Log),       // 放在审计外层：审计写入的 SQL 也计入预算
		httpapi.Audit(d.Audit, "admin", d.Log), // 放在来源/限流之前：被拒绝的请求也要留痕
		httpapi.SourceAllow(d.AllowCIDRs),
		httpapi.RateLimit("admin", 120, time.Minute),
		httpapi.Recover(),
	}
	if len(fns) != len(chainTags) {
		panic("admin：基础中间件标签与实现数量不一致（20 号 M6 单一来源）")
	}
	return fns
}

func protectedMiddleware(d Deps) []gin.HandlerFunc {
	fns := []gin.HandlerFunc{
		httpapi.AdminSession(d.Auth),
		httpapi.RenewSession(d.Renewer, d.Log, d.Secure),
		httpapi.CSRF(),
	}
	if len(fns) != len(protectedTags) {
		panic("admin：受保护中间件标签与实现数量不一致（20 号 M6 单一来源）")
	}
	return fns
}

// Routes 本分组全部路由。
func Routes(d Deps) []Route {
	protected := func(method, path string, h gin.HandlerFunc) Route {
		return Route{Method: method, Path: path, Chain: ProtectedChain(), Extra: protectedMiddleware(d), Handle: h}
	}
	return []Route{
		{
			Method: "POST", Path: "/sessions",
			Chain:  []string{httpapi.MwLoginRateLimit},
			Extra:  []gin.HandlerFunc{httpapi.RateLimit("admin-login", 10, 10*time.Minute)},
			Handle: d.Session.Login,
		},
		protected("POST", "/sessions/logout", d.Session.Logout),
		protected("GET", "/me", d.Session.Me),
		protected("PATCH", "/me", d.Session.UpdateProfile),
		{
			Method: "PUT", Path: "/me/password",
			Chain: append(ProtectedChain(), httpapi.MwRateLimit),
			Extra: append(protectedMiddleware(d),
				httpapi.RateLimit("admin-password-change", 5, 10*time.Minute)),
			Handle: d.Session.ChangePassword,
		},
		protected("GET", "/overview", d.Overview.Load),
		protected("GET", "/devices", d.Devices.List),
		protected("GET", "/devices/:id", d.Devices.Get),
		protected("PATCH", "/devices/:id", d.Devices.Update),
		protected("GET", "/clients", d.Clients.List),
		protected("POST", "/clients/:id/approve", d.Clients.Approve),
		protected("POST", "/clients/:id/disable", d.Clients.Disable),
		protected("GET", "/clients/:id/devices", d.Clients.ListDeviceAccess),
		protected("POST", "/clients/:id/devices/:deviceId/authorize", d.Clients.AuthorizeDevice),
		protected("DELETE", "/clients/:id/devices/:deviceId", d.Clients.RevokeDevice),
		protected("GET", "/audit", d.AuditH.List),
		protected("POST", "/clients/:id/reset", d.Clients.Reset),
		protected("GET", "/settings", d.Settings.List),
		protected("PUT", "/settings", d.Settings.Update),
	}
}

// Register 挂载 /admin/v1 分组。
func Register(r *gin.Engine, d Deps) {
	g := r.Group(Prefix)
	g.Use(baseMiddleware(d)...)
	for _, rt := range Routes(d) {
		handlers := append(append([]gin.HandlerFunc{}, rt.Extra...), rt.Handle)
		g.Handle(rt.Method, rt.Path, handlers...)
	}
}

// Package api 客户端接口（前缀 /api/v1，见 20 号 M2）。
package api

import (
	"log/slog"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/api/handler"
	"monitoring/backend/internal/httpapi"
)

// Prefix 客户端接口前缀。
const Prefix = "/api/v1"

// PublicPrefix 公共探测路由（不进业务前缀）。
const PublicPrefix = ""

// Deps 客户端分组依赖（由 cmd/api 装配）。
type Deps struct {
	Devices     *handler.DeviceHandler
	Playback    *handler.PlaybackHandler
	Credentials *handler.CredentialHandler
	Live        *handler.LiveHandler
	Stream      *handler.StreamHandler
	Health      *handler.HealthHandler
	Enroll      *handler.EnrollHandler
	Update      *handler.UpdateHandler
	Ticket      httpapi.TicketVerifier
	Audit       httpapi.AuditSink
	Log         *slog.Logger
}

// Route 一条路由定义：注册与路由清单共用同一份（20 号 M6）。
type Route struct {
	Method string
	Path   string
	Chain  []string          // 子分组额外中间件标签
	Extra  []gin.HandlerFunc // 与 Chain 一一对应
	Handle gin.HandlerFunc
}

// chainTags 分组级中间件标签，顺序与 groupMiddleware 必须一致（Register 里断言）。
var chainTags = []string{
	httpapi.MwRouteGroup, httpapi.MwRequestID, httpapi.MwAccessLog, httpapi.MwSQLBudget,
	httpapi.MwAudit, httpapi.MwRateLimit, httpapi.MwRecover,
}

// Chain 分组级中间件标签。
func Chain() []string { return append([]string{}, chainTags...) }

func groupMiddleware(d Deps) []gin.HandlerFunc {
	fns := []gin.HandlerFunc{
		httpapi.RouteGroup("api"),
		httpapi.RequestID(),
		httpapi.AccessLog(d.Log),
		httpapi.SQLBudget(5, d.Log),             // 放在审计外层：审计写入的 SQL 也计入预算
		httpapi.Audit(d.Audit, "client", d.Log), // 在限流/票据之前：429 与 401 也留痕
		httpapi.RateLimit("api", 600, time.Minute),
		httpapi.Recover(),
	}
	if len(fns) != len(chainTags) {
		panic("api：中间件标签与实现数量不一致（20 号 M6 单一来源）")
	}
	return fns
}

// enrollBudget 准入/取票路由的 SQL 预算。默认 5 不够：最重路径（旧记录绑定 + 出口 IP 变化）约 9 条：
//
//	GetByInstallHash 1 + GetByFP 1 + BindInstallHash 1 + RecordSeen(SELECT+UPDATE) 2 +
//	ip_log INSERT 1 + 读 settings 的票据 TTL 1 + CreateSession 1 +
//	审计 client.ip.change 1 + 审计 client.ticket.issue 1 = 10
//
// （中间件通用审计已由 handler 的 MarkAudited 抑制，不再计入。）
// 实测其余路径：新指纹 4 条、同 IP 5 条、/tickets 3 条；改后超预算 WARN 归零。
const enrollBudget = 10

// credentialsBudget 凭据下发路由的 SQL 预算。成功路径实测 4 条：
//
//	票据校验 1 + 设备归属 1（GetForClient）+ 密文凭据 1（GetPwdEnc）+
//	审计 device.credential.read 1
//
// （GET 不写中间件通用审计；失败路径更少：未授权 2、未配置凭据 3。）
const credentialsBudget = 4

// Routes 本分组全部路由。
func Routes(d Deps) []Route {
	list := append(enrollRoutes(d), deviceRoutes(d)...)
	list = append(list, updateRoutes(d)...)
	return append(list, streamRoutes(d, []gin.HandlerFunc{httpapi.DeviceTicket(d.Ticket)})...)
}

// updateRoutes 更新检查代理：公开路由（准入前也要能检查更新），token 与缓存都在服务端。
func updateRoutes(d Deps) []Route {
	return []Route{
		{
			Method: "GET", Path: "/gitee/repos/:owner/:repo/releases",
			Handle: d.Update.Releases,
		},
		{
			Method: "GET", Path: "/gitee/repos/:owner/:repo/releases/:id/attach_files",
			Handle: d.Update.AttachFiles,
		},
	}
}

// streamRoutes 实时画面与云台：MJPEG 给浏览器/WebView 直接显示，云台走命令通道。
func streamRoutes(d Deps, ticket []gin.HandlerFunc) []Route {
	return []Route{
		{
			Method: "GET", Path: "/devices/:id/live.mjpg",
			Chain: []string{httpapi.MwDeviceTicket}, Extra: ticket,
			Handle: d.Stream.Live,
		},
		{
			Method: "GET", Path: "/devices/:id/playback.mjpg",
			Chain: []string{httpapi.MwDeviceTicket}, Extra: ticket,
			Handle: d.Stream.PlaybackStream,
		},
		{
			Method: "POST", Path: "/devices/:id/ptz",
			Chain: []string{httpapi.MwDeviceTicket}, Extra: ticket,
			Handle: d.Stream.PTZ,
		},
	}
}

// enrollRoutes 准入与取票：限流 + 路由级 SQL 预算。
func enrollRoutes(d Deps) []Route {
	return []Route{
		{Method: "GET", Path: "/ping", Handle: handler.Ping},
		{Method: "GET", Path: "/health", Handle: d.Health.Check},
		{
			Method: "POST", Path: "/enroll",
			Chain: []string{httpapi.MwEnrollRateLimit},
			Extra: []gin.HandlerFunc{
				httpapi.RateLimit("enroll", 30, time.Minute),
				// 预算 enrollBudget=10，逐条构成见常量注释
				httpapi.SQLBudgetFor(enrollBudget),
			},
			Handle: d.Enroll.Enroll,
		},
		{
			Method: "POST", Path: "/tickets",
			Chain: []string{httpapi.MwEnrollRateLimit},
			Extra: []gin.HandlerFunc{
				httpapi.RateLimit("tickets", 60, time.Minute),
				httpapi.SQLBudgetFor(enrollBudget),
			},
			Handle: d.Enroll.Ticket,
		},
		{
			Method: "POST", Path: "/enroll/rebind",
			Chain:  []string{httpapi.MwEnrollRateLimit},
			Extra:  []gin.HandlerFunc{httpapi.RateLimit("rebind", 20, time.Minute)},
			Handle: d.Enroll.Rebind,
		},
	}
}

// deviceRoutes 设备、回放、告警与实时会话：都要求客户端票据。
func deviceRoutes(d Deps) []Route {
	ticket := []gin.HandlerFunc{httpapi.DeviceTicket(d.Ticket)}
	return []Route{
		{
			Method: "GET", Path: "/devices",
			Chain: []string{httpapi.MwDeviceTicket}, Extra: ticket,
			Handle: d.Devices.List,
		},
		{
			Method: "GET", Path: "/devices/:id",
			Chain: []string{httpapi.MwDeviceTicket}, Extra: ticket,
			Handle: d.Devices.Get,
		},
		credentialRoute(d),
		{
			Method: "GET", Path: "/devices/:id/playback",
			Chain: []string{httpapi.MwDeviceTicket}, Extra: ticket,
			Handle: d.Playback.Playback,
		},
		{
			Method: "GET", Path: "/alerts",
			Chain: []string{httpapi.MwDeviceTicket}, Extra: ticket,
			Handle: d.Playback.Alerts,
		},
		{
			Method: "POST", Path: "/live-sessions",
			Chain: []string{httpapi.MwDeviceTicket},
			Extra: []gin.HandlerFunc{
				// 必须真的挂上票据中间件（Chain 只是标签，不驱动执行）
				httpapi.DeviceTicket(d.Ticket),
				// 26 号 M4：每设备 3 次/分钟（key 用客户端设备号，不是来源 IP）
				httpapi.RateLimitKey("live-sessions", 3, time.Minute,
					func(c *gin.Context) string { return strconv.FormatUint(c.GetUint64("clientDeviceID"), 10) }),
				// 实测 SQL 构成（成功路径 8 条）：
				// 票据校验 1 + 回收过期 1 + 并发计数 1 + 设备校验 1 + 建会话 1 +
				// 月流量汇总 1 + 审计 live.start 1（中间件 api:POST 由 MarkAudited 抑制）+ 设置读 1（缓存未命中）
				// 降级分支再加 live.degrade 1 → 最坏 9；取 10 留余量。
				httpapi.SQLBudgetFor(10),
			},
			Handle: d.Live.Start,
		},
		{
			Method: "POST", Path: "/live-sessions/:id/heartbeat",
			Chain: []string{httpapi.MwDeviceTicket}, Extra: ticket,
			Handle: d.Live.Heartbeat,
		},
		{
			Method: "DELETE", Path: "/live-sessions/:id",
			Chain: []string{httpapi.MwDeviceTicket}, Extra: ticket,
			Handle: d.Live.Stop,
		},
	}
}

// credentialRoute 设备凭据下发：票据 + 每客户端限流 + 路由级 SQL 预算。
func credentialRoute(d Deps) Route {
	return Route{
		Method: "GET", Path: "/devices/:id/credentials",
		Chain: []string{httpapi.MwDeviceTicket},
		Extra: []gin.HandlerFunc{
			httpapi.DeviceTicket(d.Ticket),
			// 每客户端 30 次/分钟：key 用客户端设备号，不按来源 IP
			httpapi.RateLimitKey("credentials", 30, time.Minute,
				func(c *gin.Context) string { return strconv.FormatUint(c.GetUint64("clientDeviceID"), 10) }),
			// 预算 credentialsBudget=4，逐条构成见常量注释
			httpapi.SQLBudgetFor(credentialsBudget),
		},
		Handle: d.Credentials.Credentials,
	}
}

// TicketExempt 不需要票据的客户端路由（存活探测），用于路由清单断言（20 号 M6）。
var TicketExempt = map[string]bool{
	"GET /ping": true, "GET /health": true,
	"POST /enroll": true, "POST /tickets": true, "POST /enroll/rebind": true,
	"GET /gitee/repos/:owner/:repo/releases":                  true,
	"GET /gitee/repos/:owner/:repo/releases/:id/attach_files": true,
}

// Register 挂载 /api/v1 分组。
func Register(r *gin.Engine, d Deps) {
	g := r.Group(Prefix)
	g.Use(groupMiddleware(d)...)
	for _, rt := range Routes(d) {
		handlers := append(append([]gin.HandlerFunc{}, rt.Extra...), rt.Handle)
		g.Handle(rt.Method, rt.Path, handlers...)
	}
}

// RegisterPublic 挂载公共探测路由（/healthz），同样带请求 ID 与访问日志。
func RegisterPublic(r *gin.Engine, d Deps) {
	g := r.Group(PublicPrefix)
	g.Use(httpapi.RouteGroup("public"), httpapi.RequestID(), httpapi.AccessLog(d.Log), httpapi.Recover())
	r.GET("/healthz", d.Health.Checkz)
}

// PublicRoutes 公共探测路由清单（供 cmd/routes 输出）。
func PublicRoutes(d Deps) []Route {
	return []Route{{Method: "GET", Path: "/healthz", Handle: d.Health.Checkz}}
}

package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/domain"
)

// 中间件名（路由清单里展示，见 20 号 M6）。
const (
	MwRouteGroup      = "分组"
	MwRequestID       = "请求ID"
	MwAccessLog       = "访问日志"
	MwDeviceTicket    = "客户端票据"
	MwLoginRateLimit  = "登录限流"
	MwEnrollRateLimit = "注册限流"
	MwSessionRenew    = "会话续期"
	MwSourceAllow     = "来源白名单"
	MwAdminSession    = "会话"
	MwCSRF            = "CSRF"
	MwRateLimit       = "限流"
	MwAudit           = "审计"
	MwRecover         = "恢复panic"
	MwSQLBudget       = "SQL预算"
	MwCORS            = "跨源"
)

// RouteGroup 标记前缀分组（api|admin|public），供日志与路由清单使用。
func RouteGroup(name string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Set("routeGroup", name)
		c.Next()
	}
}

// AccessLog 结构化访问日志：output 只有路由模板，不含查询串与请求体（20 号 M3）。
func AccessLog(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		if log == nil {
			return
		}
		log.Info("http",
			"route_group", c.GetString("routeGroup"),
			"method", c.Request.Method,
			"path", c.FullPath(),
			"status", c.Writer.Status(),
			"ms", time.Since(start).Milliseconds(),
			"ip", MaskIP(c.ClientIP()),
			"request_id", c.GetString("requestId"),
		)
	}
}

// SourceAllow 只放行白名单网段（管理端，20 号 M7-2）。
// 用 ClientIP 判定：gin 只采信「可信代理（SetTrustedProxies）」设置的转发头，
// 因此无反代时等价于 RemoteIP，有反代时拿到真实客户端 IP。
func SourceAllow(nets []*net.IPNet) gin.HandlerFunc {
	return func(c *gin.Context) {
		ip := net.ParseIP(c.ClientIP())
		for _, block := range nets {
			if ip != nil && block.Contains(ip) {
				c.Next()
				return
			}
		}
		Fail(c, http.StatusForbidden, CodeAdminSourceDenied, "来源不在白名单")
	}
}

// ParseCIDRs 解析来源白名单：非法项直接报错，空配置也报错（管理端不能无白名单运行）。
func ParseCIDRs(raw string) ([]*net.IPNet, error) {
	out := make([]*net.IPNet, 0, 4)
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		_, block, err := net.ParseCIDR(part)
		if err != nil {
			return nil, errors.New("ADMIN_ALLOW_CIDRS 非法项 " + part + "：" + err.Error())
		}
		out = append(out, block)
	}
	if len(out) == 0 {
		return nil, errors.New("ADMIN_ALLOW_CIDRS 未配置：拒绝启动（管理端不可无来源白名单运行）")
	}
	return out, nil
}

// DeviceTicket 校验客户端票据：Authorization: Device <ticket>（20 号 M7-1）。
// DB 故障与「票据无效」必须区分：前者 503，后者 401，否则根因会被掩盖。
func DeviceTicket(v TicketVerifier) gin.HandlerFunc {
	return func(c *gin.Context) {
		raw := c.GetHeader("Authorization")
		scheme, rest, found := strings.Cut(raw, " ")
		ticket := ""
		if found && strings.EqualFold(scheme, strings.TrimSpace(DeviceAuthScheme)) {
			ticket = strings.TrimSpace(rest)
		}
		// 兜底：<img src> / WebView 的 MJPEG 请求无法带自定义头，只在这两条流式端点接受 ?ticket=
		if ticket == "" && allowTicketQuery(c) {
			ticket = strings.TrimSpace(c.Query("ticket"))
		}
		if ticket == "" {
			Fail(c, http.StatusUnauthorized, CodeClientTicketMissing, "缺少客户端票据")
			return
		}
		clientID, err := v.VerifyTicket(c.Request.Context(), ticket)
		switch {
		case err == nil:
			c.Set("clientDeviceID", clientID)
			c.Next()
		case errors.Is(err, domain.ErrNotFound), errors.Is(err, domain.ErrValidation):
			Fail(c, http.StatusUnauthorized, CodeClientTicketInvalid, "票据无效或已过期")
		default:
			Fail(c, http.StatusServiceUnavailable, CodeUnavailable, "服务暂不可用")
		}
	}
}

// allowTicketQuery 只允许 GET 的 .mjpg 流式端点用 query 传票据（票据会进 URL/日志，范围必须收紧）。
func allowTicketQuery(c *gin.Context) bool {
	if c.Request.Method != http.MethodGet {
		return false
	}
	return strings.HasSuffix(c.FullPath(), ".mjpg")
}

// AdminSession 校验管理员会话 Cookie；客户端票据不能用于此处（20 号 M3/M7）。
func AdminSession(a AdminAuthenticator) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, err := c.Cookie(AdminCookieName)
		if err != nil || token == "" {
			Fail(c, http.StatusUnauthorized, CodeAdminSessionInvalid, "未登录")
			return
		}
		adminID, err := a.VerifySession(c.Request.Context(), token)
		switch {
		case err == nil:
			c.Set("adminID", adminID)
			c.Next()
		case errors.Is(err, domain.ErrNotFound), errors.Is(err, domain.ErrValidation):
			Fail(c, http.StatusUnauthorized, CodeAdminSessionInvalid, "会话无效或已过期")
		default:
			Fail(c, http.StatusServiceUnavailable, CodeUnavailable, "服务暂不可用")
		}
	}
}

// CSRF 双提交校验：写接口必须带 X-CSRF-Token 且与 Cookie 值一致（20 号 M3）。
func CSRF() gin.HandlerFunc {
	return func(c *gin.Context) {
		switch c.Request.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			c.Next()
			return
		}
		header := c.GetHeader(CSRFHeaderName)
		cookie, err := c.Cookie(CSRFCookieName)
		if err != nil || header == "" || header != cookie {
			Fail(c, http.StatusForbidden, CodeAdminCSRFInvalid, "CSRF 校验失败")
			return
		}
		c.Next()
	}
}

// RateLimit 固定窗口限流：group 显式传入，key 用 ClientIP（仅可信代理的转发头被采信，见 SourceAllow 注释）。
func RateLimit(group string, limit int, window time.Duration) gin.HandlerFunc {
	return RateLimitKey(group, limit, window, nil)
}

// RateLimitKey 同 RateLimit，但可指定 key 派生函数；传 nil 时退回按 ClientIP。
// 26 号 M4 要求「每设备 3 次/分钟」，所以用设备号做 key，而不是来源 IP（review-26 N7）。
func RateLimitKey(group string, limit int, window time.Duration, keyFn func(c *gin.Context) string) gin.HandlerFunc {
	type bucket struct {
		slot  int64
		count int
	}
	var mu sync.Mutex
	buckets := map[string]bucket{}
	lastGC := time.Now()
	return func(c *gin.Context) {
		slot := time.Now().UnixNano() / int64(window) // 纳秒级窗口，避免 Unix() 截断到秒
		key := group + "|" + c.ClientIP()
		if keyFn != nil {
			key = group + "|" + keyFn(c)
		}
		mu.Lock()
		b := buckets[key]
		if b.slot != slot {
			b = bucket{slot: slot}
		}
		b.count++
		buckets[key] = b
		if time.Since(lastGC) > 10*time.Minute {
			for k, v := range buckets {
				if v.slot != slot {
					delete(buckets, k)
				}
			}
			lastGC = time.Now()
		}
		mu.Unlock()
		if b.count > limit {
			Fail(c, http.StatusTooManyRequests, CodeTooManyRequest, "请求过于频繁")
			return
		}
		c.Next()
	}
}

// SessionRenewer 会话滑动续期端口（13 号 M4：12 小时滑动、7 天上限）。
// 返回 (是否实际续期, 续期后的剩余有效期, 错误)，中间件据此决定是否重设 Cookie。
type SessionRenewer interface {
	Renew(ctx context.Context, token string) (bool, time.Duration, error)
}

// RenewSession 在会话校验之后滑动续期，并同步刷新 Cookie 有效期（13 号 M4）。
// 续期上限（7 天）由服务端控制；Cookie 只是跟随最近一次成功的续期。
func RenewSession(r SessionRenewer, log *slog.Logger, secure bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if r != nil {
			if token, err := c.Cookie(AdminCookieName); err == nil && token != "" {
				renewed, remaining, err := r.Renew(c.Request.Context(), token)
				switch {
				case err != nil && !errors.Is(err, domain.ErrNotFound):
					if log != nil {
						log.Warn("会话续期失败", "err", err, "request_id", c.GetString("requestId"))
					}
				case renewed:
					// 只在实际续期时顺延浏览器 Cookie（与 mn_admin 同步刷新 mn_csrf，否则 12h 后写接口全 403）
					maxAge := int(remaining.Seconds())
					if maxAge <= 0 {
						maxAge = sessionCookieSeconds
					}
					c.SetSameSite(http.SameSiteLaxMode)
					c.SetCookie(AdminCookieName, token, maxAge, "/admin", "", secure, true)
					if csrf, err := c.Cookie(CSRFCookieName); err == nil && csrf != "" {
						c.SetCookie(CSRFCookieName, csrf, maxAge, "/", "", secure, false)
					}
				}
			}
		}
		c.Next()
	}
}

// sessionCookieSeconds 浏览器侧会话 Cookie 有效期上限（12 小时，与 SessionTTL 对齐）。
const sessionCookieSeconds = 12 * 60 * 60

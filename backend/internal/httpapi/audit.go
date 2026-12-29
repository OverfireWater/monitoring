package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// AuditSink 审计写入端口（实现由 13 号的 audit_logs 仓储提供）。
type AuditSink interface {
	Write(ctx context.Context, e AuditEvent) error
}

// AuditEvent 审计事件：只记动作与主体，不记请求体原文。
type AuditEvent struct {
	ActorType string // client | admin | system
	ActorID   uint64
	Action    string
	Route     string
	Method    string
	Status    int
	IP        string
	RequestID string
}

// 被拒请求（4xx）的审计写入上限：每分钟最多 rejectAuditPerMinute 条，超出只记访问日志，
// 避免来源白名单/限流被刷时把审计表写爆（13 号 M7 与抗刷的折中）。
const rejectAuditPerMinute = 120

type rejectAuditCounter struct {
	mu    sync.Mutex
	slot  int64
	count int
}

var rejectAudits rejectAuditCounter

func allowRejectAudit(now time.Time) bool {
	slot := now.Unix() / 60
	rejectAudits.mu.Lock()
	defer rejectAudits.mu.Unlock()
	if rejectAudits.slot != slot {
		rejectAudits.slot = slot
		rejectAudits.count = 0
	}
	rejectAudits.count++
	return rejectAudits.count <= rejectAuditPerMinute
}

// Audit 记录写操作的审计事件；sink 为 nil 时不写（装配方必须显式决定，见 13 号）。
func Audit(sink AuditSink, actorType string, log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		if sink == nil {
			c.Next()
			return
		}
		if c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead {
			c.Next()
			return
		}
		c.Next()
		if c.GetBool("auditWritten") {
			return // 业务代码已在事务内写过审计，避免重复记录
		}
		if c.Writer.Status() >= http.StatusBadRequest && !allowRejectAudit(time.Now()) {
			if log != nil {
				log.Warn("被拒请求审计超限，本次只记访问日志", "route", c.FullPath(), "status", c.Writer.Status())
			}
			return
		}
		event := AuditEvent{
			ActorType: actorType,
			Action:    c.GetString("routeGroup") + ":" + c.Request.Method,
			Route:     c.FullPath(),
			Method:    c.Request.Method,
			Status:    c.Writer.Status(),
			IP:        c.ClientIP(),
			RequestID: c.GetString("requestId"),
		}
		if id, ok := c.Get("adminID"); ok {
			event.ActorID, _ = id.(uint64)
		} else if id, ok := c.Get("clientDeviceID"); ok {
			event.ActorID, _ = id.(uint64)
		}
		// 请求 ctx 可能因客户端断开被取消，审计写入用独立 ctx + 短超时
		ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 2*time.Second)
		defer cancel()
		if err := sink.Write(ctx, event); err != nil {
			if log != nil {
				log.Error("审计写入失败", "err", err, "route", event.Route, "request_id", event.RequestID)
			}
		}
	}
}

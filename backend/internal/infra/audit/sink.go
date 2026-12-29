// Package audit 把 httpapi.AuditEvent 落到 audit_logs（13 号 M7）。
package audit

import (
	"context"
	"encoding/json"
	"time"

	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/httpapi"
)

// Writer 审计写入端口（由 repo.AuditRepo 实现）。
type Writer interface {
	Write(ctx context.Context, e domain.AuditLog) error
}

// Sink 实现 httpapi.AuditSink：中间件记录的通用请求审计。
type Sink struct{ w Writer }

// NewSink 构造审计写入器。
func NewSink(w Writer) Sink { return Sink{w: w} }

// Write 记录一条通用请求审计（detail 只含路由/方法/状态码/请求 ID，不含请求体）。
func (s Sink) Write(ctx context.Context, e httpapi.AuditEvent) error {
	detail, err := json.Marshal(map[string]any{
		"route": e.Route, "method": e.Method, "status": e.Status, "requestId": e.RequestID,
	})
	if err != nil {
		return err
	}
	result := domain.AuditOK
	if e.Status >= 400 {
		result = domain.AuditFail
	}
	return s.w.Write(ctx, domain.AuditLog{
		ActorType: actorType(e.ActorType), ActorID: e.ActorID, Action: e.Action,
		TargetType: "route", TargetID: e.Route, Result: result, Detail: string(detail),
		IP: e.IP, CreatedAt: time.Now(),
	})
}

func actorType(v string) int8 {
	switch v {
	case "admin":
		return domain.ActorAdmin
	case "client":
		return domain.ActorClient
	default:
		return domain.ActorSystem
	}
}

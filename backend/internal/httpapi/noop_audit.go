package httpapi

import "context"

// NoopAuditSink 显式占位实现：审计表与写入器在 13 号落地，装配期先接入它以便
// 路由清单里能看到「审计」中间件在位；13 号用 audit_logs 仓储替换，不保留空实现。
type NoopAuditSink struct{}

// Write 不做任何写入。
func (NoopAuditSink) Write(context.Context, AuditEvent) error { return nil }

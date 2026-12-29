package domain

import "time"

// 审计主体类型（audit_logs.actor_type）。
const (
	ActorAdmin  int8 = 1
	ActorClient int8 = 2
	ActorSystem int8 = 3
)

// 审计结果。
const (
	AuditFail int8 = 0
	AuditOK   int8 = 1
)

// AuditLog 审计记录（13 号 M7：detail 不得含凭据）。
type AuditLog struct {
	ID         uint64
	ActorType  int8
	ActorID    uint64
	Action     string
	TargetType string
	TargetID   string
	Result     int8
	Detail     string
	IP         string
	CreatedAt  time.Time
}

// AuditFilter 审计查询条件（时间倒序，按动作/目标/时间过滤）。
type AuditFilter struct {
	Action     string
	TargetType string
	TargetID   string
	From       *time.Time
	To         *time.Time
	Limit      int
	Offset     int
}

package model

import "time"

// AuditLog 对应 audit_logs 表。
type AuditLog struct {
	ID         uint64    `gorm:"column:id;primaryKey;autoIncrement"`
	ActorType  int8      `gorm:"column:actor_type;type:tinyint"`
	ActorID    uint64    `gorm:"column:actor_id"`
	Action     string    `gorm:"column:action;type:varchar(64)"`
	TargetType string    `gorm:"column:target_type;type:varchar(32)"`
	TargetID   string    `gorm:"column:target_id;type:varchar(64)"`
	Result     int8      `gorm:"column:result;type:tinyint"`
	Detail     string    `gorm:"column:detail;type:text"`
	IP         []byte    `gorm:"column:ip;type:varbinary(16)"`
	CreatedAt  time.Time `gorm:"column:created_at"`
}

// TableName 固定表名。
func (AuditLog) TableName() string { return "audit_logs" }

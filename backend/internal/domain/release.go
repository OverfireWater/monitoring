package domain

import "time"

// Setting 键值设置（15 号 M1 设置页）。
type Setting struct {
	Key       string
	Value     string
	UpdatedAt time.Time
	UpdatedBy *uint64
}

// 设置键（与 20261223175000_init_schema.sql 的种子一致）。
const (
	SettingEnrollMode        = "client.enroll.mode"
	SettingTicketTTL         = "client.ticket.ttl_seconds"
	SettingAdminLoginRate    = "admin.login.rate_limit"
	SettingAuditRetention    = "audit.retention_days"
	EnrollModeReview         = "review"
	EnrollModeAuto           = "auto"
	DefaultTicketTTLSeconds  = 900
	DefaultAuditRetentionDay = 180
)

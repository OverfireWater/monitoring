package domain

import "time"

// 实时桥接会话（26 号）：后端子码流 → 浏览器（WebRTC 默认 / WS+fMP4 备选 / 快照降级）。
// 本号只做「会话与治理」，不转码、不做多路并发。

// 传输方式（对应 live_bridge_sessions.transport）。
const (
	LiveTransportWebRTC   = "webrtc"
	LiveTransportWSMSE    = "ws-mse"
	LiveTransportSnapshot = "snapshot"
)

// 结束原因（对应 live_bridge_sessions.end_reason）。
const (
	LiveEndClient   = "client"   // 客户端主动关闭
	LiveEndTimeout  = "timeout"  // 无心跳 90 s 回收
	LiveEndMaxDur   = "max_dur"  // 单次超过时长上限
	LiveEndUpstream = "upstream" // 上游（桥接/转码）中断
	LiveEndShutdown = "shutdown" // 服务退出
	LiveEndSwitch   = "switch"   // 回放换时段重建会话
)

// 实时取流的设置键（26 号 M3/M4；种子见 20261224040000 迁移）。
const (
	SettingLiveMaxConcurrent  = "live.max_concurrent"
	SettingLiveDefaultProfile = "live.default_profile"
	SettingLiveMonthlyGB      = "live.monthly_budget_gb"
	SettingLiveSessionMaxMin  = "live.session_max_minutes"
)

// 实时取流的默认值（设置缺失/非法时使用）。
const (
	DefaultLiveMaxConcurrent = 1
	DefaultLiveProfile       = "sub"
	DefaultLiveMonthlyGB     = 500
	DefaultLiveSessionMaxMin = 30
	// LiveHeartbeatTimeout 无心跳回收阈值（26 号 M3：90 s）。
	LiveHeartbeatTimeout = 90 * time.Second
	// LiveDegradeRatio 当月流量超过配额的这个比例时提示并默认降级到快照（26 号 M3：70%）。
	LiveDegradeRatio = 0.70
)

// LiveSession 一次实时桥接会话。
type LiveSession struct {
	ID             uint64
	ClientDeviceID uint64
	DeviceID       uint64
	Transport      string
	StartedAt      time.Time
	EndedAt        *time.Time
	LastHeartbeat  *time.Time
	BytesOut       uint64
	FramesDropped  uint64
	EndReason      string
}

// LiveStartResult 开始取流的结果。
type LiveStartResult struct {
	Session LiveSession
	// Degraded 当月流量已超配额 70%：提示并默认降到快照模式（26 号 M3）。
	Degraded bool
	// DegradeReason 降级原因（空串表示未降级）。
	DegradeReason string
}

// LiveSettings 实时取流的有效设置（已解析成数值，非法值回落默认）。
type LiveSettings struct {
	MaxConcurrent   int
	DefaultProfile  string
	MonthlyBudgetGB int
	SessionMaxMin   int
}

// DefaultLiveSettings 设置缺失/非法时的默认值。
func DefaultLiveSettings() LiveSettings {
	return LiveSettings{
		MaxConcurrent: DefaultLiveMaxConcurrent, DefaultProfile: DefaultLiveProfile,
		MonthlyBudgetGB: DefaultLiveMonthlyGB, SessionMaxMin: DefaultLiveSessionMaxMin,
	}
}

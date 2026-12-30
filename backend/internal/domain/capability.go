package domain

// 设备能力位（与 devices.capabilities 对应，14/12 号共同口径）。
// 前端与后端只认这些常量，不允许各处重新定义数字。
const (
	CapPlayback uint32 = 1 << 0 // 回放（云或 SD，具体走哪条看 CapCloud / CapSdCard）
	CapAlert    uint32 = 1 << 1 // 告警消息
	CapPTZ      uint32 = 1 << 2 // 云台控制
	CapTalk     uint32 = 1 << 3 // 对讲（本期不实现，只留位）
	CapCloud    uint32 = 1 << 4 // 有云存储套餐
	CapSdCard   uint32 = 1 << 5 // 有 SD 卡（本期不实现回放，只留位）
	CapLive     uint32 = 1 << 6 // 支持实时预览
	CapAllMask  uint32 = CapPlayback | CapAlert | CapPTZ | CapTalk | CapCloud | CapSdCard | CapLive
)

// CapabilityNames 把能力位转成管理端展示用的中文名（保持 bit 定义单一来源）。
func CapabilityNames(mask uint32) []string {
	names := make([]string, 0, 7)
	for _, it := range []struct {
		bit  uint32
		name string
	}{
		{CapLive, "实时"},
		{CapPlayback, "回放"},
		{CapAlert, "告警"},
		{CapPTZ, "云台"},
		{CapTalk, "对讲"},
		{CapCloud, "云存储"},
		{CapSdCard, "SD 卡"},
	} {
		if mask&it.bit != 0 {
			names = append(names, it.name)
		}
	}
	return names
}

// 播放类型（官方枚举 0/1/2/3，见 docs/分析报告.md:132）。
const (
	PlayLive     int8 = 0 // 实时
	PlaySd       int8 = 1 // SD 卡回放（本期不实现）
	PlayCloud    int8 = 2 // 云回放
	PlayAlertVid int8 = 3 // 告警片段
)

// 播放类型的机器可读键：API 只下发这些键，中文名由客户端映射（避免把展示文案写进协议）。
const (
	PlaybackKeyLive  = "live"
	PlaybackKeyCloud = "cloud"
	PlaybackKeyAlert = "alert"
)

// PlaybackTypeName 播放类型的中文名（只用于服务端提示文案，不参与协议）。
func PlaybackTypeName(t int8) string {
	switch t {
	case PlayLive:
		return "实时"
	case PlaySd:
		return "SD 卡回放"
	case PlayCloud:
		return "云回放"
	case PlayAlertVid:
		return "告警片段"
	default:
		return "未知"
	}
}

// CanLive 设备此刻是否允许实时预览：启用 + CapLive + 后台桥接开关。
// 三处门禁（/live-sessions、/live.mjpg、PTZ）统一用它，避免各写一份漏掉某一位。
func (d Device) CanLive() bool {
	return d.Status == DeviceStatusEnabled && d.Capabilities&CapLive != 0 && d.LiveBridge
}

// CanPlayback 设备此刻是否允许回放：启用 + CapPlayback + 有云存储或 SD 卡。
func (d Device) CanPlayback() bool {
	if d.Status != DeviceStatusEnabled || d.Capabilities&CapPlayback == 0 {
		return false
	}
	return d.Capabilities&(CapCloud|CapSdCard) != 0
}

// CanPTZ 设备此刻是否允许云台：启用 + CapPTZ + 设备侧云台开关。
func (d Device) CanPTZ() bool {
	return d.Status == DeviceStatusEnabled && d.PTZEnabled && d.Capabilities&CapPTZ != 0
}

package p2p

// Frame 一帧媒体数据（22 号 R3：实时取流 H.264）。
// 生命周期约定：Data 由**实现方**持有，可能被下一帧复用/覆盖；
// 调用方要跨帧保留（入队、转发、落盘）必须自行复制。
type Frame struct {
	Data  []byte
	PTS   uint32 // 设备侧时间戳（毫秒，取自设备）
	IsKey bool   // 关键帧（SPS/PPS/IDR），解码器需要它才能起播
}

// PTZAction 云台动作（与 16 号 M3 的语义层同名同义；命令码待 22 号 M1 提取）。
type PTZAction string

const (
	PTZUp      PTZAction = "up"
	PTZDown    PTZAction = "down"
	PTZLeft    PTZAction = "left"
	PTZRight   PTZAction = "right"
	PTZZoomIn  PTZAction = "zoomIn"
	PTZZoomOut PTZAction = "zoomOut"
	PTZPreset  PTZAction = "preset"
	PTZStop    PTZAction = "stop"
)

// LiveSource 三端统一接口（22 号 R4）：Android 插件 / PC sidecar / 后端 worker 都实现它，
// 上层播放器与页面不感知实现来源。
type LiveSource interface {
	// Open 建立会话。pwd 是设备验证码——只在内存使用，**禁止写入日志、URL、审计与崩溃上报**
	// （AGENTS 敏感信息规范）；mode 取 ConnectMode* 常量。
	Open(deviceID, pwd, mode string) error
	// ReadFrame 读取下一帧；返回的 Data 可被实现方复用，调用方需保留时自行复制。
	ReadFrame() (Frame, error)
	// PTZ 下发云台指令。step 语义与 16 号一致：方向动作是步长、变倍是档位、
	// preset 时是预设索引；传 0 表示用设备默认步长/档位。
	PTZ(action PTZAction, step int) error
	// Close 关闭会话并释放本地资源（幂等）。
	Close() error
}

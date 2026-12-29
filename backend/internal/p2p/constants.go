// Package p2p 是三端共享的 P2P 协议层（22 号）：协议常量 + LiveSource 契约 + 会话状态机。
//
// 注意归属：本包放在 backend/ 下是为了让 26 号的后端 worker 直接复用，
// 但它**不是服务端业务层**——不含数据库、HTTP、审计依赖，只依赖标准库。
//
// 当前状态：协议常量来自官方 libPPCS_API.so 的**静态取证**（strings 提取），没有真机抓包。
// 因此这里只放「能从二进制里确证」的内容（22 个错误码名字、连接模式含义）；
// 消息表、加密算法、初始化串、CMD 数值尚未提取，不在此编造（见 22 号报告「未覆盖项」）。
package p2p

// ProtocolVersion 协议对照版本：APK 版本号 + 取证方式标记（不是哈希前缀）。
// 官方 App 升级后按 22 号 M7 的清单回归，并更新此值。
const ProtocolVersion = "cloudbirds-v7.2.8/ppcs-static-1"

// ConnectMode 连接模式（docs/分析报告.md §5）：决定「先直连还是纯中继」。
const (
	ConnectModeDirectFirst = "1"   // 普通 IPC：先局域网/直连，失败再中继
	ConnectMode4G          = "94"  // 4G/LTE 或带屏机
	ConnectModeRelayOnly   = "126" // 低功耗电池机 / NVR：纯中继（首帧 2~5 s）
)

// PPCS 返回码名字：从 libPPCS_API.so 提取的**全部 22 个** ERROR_PPCS_* 枚举名。
// 只拿到名字、没拿到数值，所以用字符串常量；数值待判读源码/反汇编后补。
const (
	ErrSuccessful            = "ERROR_PPCS_SUCCESSFUL"
	ErrDeviceNotOnline       = "ERROR_PPCS_DEVICE_NOT_ONLINE"
	ErrTimeOut               = "ERROR_PPCS_TIME_OUT"
	ErrInvalidID             = "ERROR_PPCS_INVALID_ID"
	ErrInvalidParameter      = "ERROR_PPCS_INVALID_PARAMETER"
	ErrNotInitialized        = "ERROR_PPCS_NOT_INITIALIZED"
	ErrMaxSession            = "ERROR_PPCS_MAX_SESSION"
	ErrUserConnectBreak      = "ERROR_PPCS_USER_CONNECT_BREAK"
	ErrUserListenBreak       = "ERROR_PPCS_USER_LISTEN_BREAK"
	ErrSessionClosedTimeout  = "ERROR_PPCS_SESSION_CLOSED_TIMEOUT"
	ErrSessionClosedRemote   = "ERROR_PPCS_SESSION_CLOSED_REMOTE"
	ErrSessionClosedByCall   = "ERROR_PPCS_SESSION_CLOSED_CALLED"
	ErrSessionClosedNoMemory = "ERROR_PPCS_SESSION_CLOSED_INSUFFICIENT_MEMORY"
	ErrInvalidSessionHandle  = "ERROR_PPCS_INVALID_SESSION_HANDLE"
	ErrFailToResolveName     = "ERROR_PPCS_FAIL_TO_RESOLVE_NAME"
	ErrUDPPortBindFailed     = "ERROR_PPCS_UDP_PORT_BIND_FAILED"
	ErrFailedTCPRelay        = "ERROR_PPCS_FAILED_TO_CONNECT_TCP_RELAY"
	ErrFailToCreateThread    = "ERROR_PPCS_FAIL_TO_CREATE_THREAD"
	ErrInvalidDSK            = "ERROR_PPCS_INVALID_DSK"
	ErrInvalidAPILicense     = "ERROR_PPCS_INVALID_APILICENSE"
	ErrInvalidPrefix         = "ERROR_PPCS_INVALID_PREFIX"
	ErrIDOutOfDate           = "ERROR_PPCS_ID_OUT_OF_DATE"
)

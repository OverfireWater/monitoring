package p2p

// 会话层（22 号 M6）：单设备单会话、失败分类、重连退避。
// 纯状态机，不自己起定时器——由调用方按 WaitMs 调度，便于在没有真机的情况下测全分支。

// Backoff 重连退避序列（与 16 号 M6 一致：1/2/4/8 s，最多 4 次）。
var Backoff = []int{1000, 2000, 4000, 8000}

// MaxReconnectAttempts 单轮重连上限。
const MaxReconnectAttempts = 4

// Failure 会话层失败分类（与 16 号 M4 / 12 号 V8 的文案口径一致）。
// FailSuccess 表示「没有失败」，不再用空串表成功——调用方不必担心把空串误判为未分类。
type Failure string

const (
	FailSuccess        Failure = "ok"
	FailOffline        Failure = "offline"        // 设备离线
	FailRelayFailed    Failure = "relayFailed"    // 直连/中继建立失败（含域名解析、端口绑定）
	FailTimeout        Failure = "timeout"        // 超时
	FailMaxSession     Failure = "maxSession"     // 会话数上限（同一设备并发冲突）
	FailInvalidID      Failure = "invalidId"      // did/参数不合法
	FailNotInitialized Failure = "notInitialized" // 未初始化（PPCS_Initialize 未调用或失败）
	FailClosedByPeer   Failure = "closedByPeer"   // 对端/远程关闭会话
	FailLicense        Failure = "license"        // DSK / API License 无效
	FailInternal       Failure = "internal"       // 线程/内存等本地资源错误
	FailUnknown        Failure = "unknown"        // 未识别的返回码
)

// ClassifyCode 把 PPCS 返回码名字映射成失败分类（22 号 R7：失败要能说出原因）。
func ClassifyCode(code string) Failure {
	switch code {
	case ErrSuccessful:
		return FailSuccess
	case ErrDeviceNotOnline:
		return FailOffline
	case ErrTimeOut, ErrSessionClosedTimeout:
		return FailTimeout
	case ErrMaxSession:
		return FailMaxSession
	case ErrInvalidID, ErrInvalidParameter, ErrInvalidPrefix, ErrIDOutOfDate:
		return FailInvalidID
	case ErrNotInitialized:
		return FailNotInitialized
	case ErrInvalidDSK, ErrInvalidAPILicense:
		return FailLicense
	case ErrUserConnectBreak, ErrUserListenBreak, ErrSessionClosedRemote,
		ErrSessionClosedByCall, ErrInvalidSessionHandle:
		return FailClosedByPeer
	case ErrFailToResolveName, ErrUDPPortBindFailed, ErrFailedTCPRelay:
		return FailRelayFailed
	case ErrFailToCreateThread, ErrSessionClosedNoMemory:
		return FailInternal
	default:
		return FailUnknown
	}
}

// FailureText 失败分类的界面文案（与 16 号 M4 的文案口径一致）。
func FailureText(f Failure) string {
	switch f {
	case FailSuccess:
		return ""
	case FailOffline:
		return "设备离线"
	case FailRelayFailed:
		return "无法建立连接（域名解析、端口绑定或中继失败）"
	case FailTimeout:
		return "设备响应超时"
	case FailMaxSession:
		return "该设备已有本地会话在播放"
	case FailInvalidID:
		return "设备标识或参数不合法"
	case FailNotInitialized:
		return "P2P 库尚未初始化"
	case FailClosedByPeer:
		return "会话被关闭，请重试"
	case FailLicense:
		return "P2P 授权无效，请检查安装包"
	case FailInternal:
		return "本地资源不足（线程或内存）"
	default:
		return "未知错误"
	}
}

// State 会话状态。
type State string

const (
	StateIdle         State = "idle"
	StateConnecting   State = "connecting"
	StateLive         State = "live"
	StateReconnecting State = "reconnecting"
	StateFailed       State = "failed"
)

// Decision 重连决策：RetryNow 立即重试；WaitMs>0 等这么久再试；Failed 本轮用尽；NoAction 表示本次调用无效果。
type Decision struct {
	RetryNow bool
	WaitMs   int
	Attempt  int
	Failed   bool
	NoAction bool
}

// Session 单设备会话状态机（不含定时器）。
type Session struct {
	state    State
	attempts int
}

// NewSession 新建会话。
func NewSession() *Session { return &Session{state: StateIdle} }

// State 当前状态。
func (s *Session) State() State { return s.state }

// Attempts 本轮已用重连次数。
func (s *Session) Attempts() int { return s.attempts }

// Connected 首次连上，进入 live。
func (s *Session) Connected() {
	s.state = StateLive
	s.attempts = 0
}

// Disconnected 掉线：按退避序列给出下一次等待；用尽则 failed。
func (s *Session) Disconnected() Decision {
	if s.attempts >= MaxReconnectAttempts {
		s.state = StateFailed
		return Decision{Failed: true, Attempt: s.attempts}
	}
	wait := Backoff[s.attempts]
	s.attempts++
	s.state = StateReconnecting
	return Decision{WaitMs: wait, Attempt: s.attempts}
}

// NetworkSwitched 切网立即重连，不占用退避预算（与 16 号 M6 的「切网不计入预算」一致）。
// 与 16 号不同的是这里不做 min(attempts+1, MAX) 的展示（Go 侧只做状态推进）；
// 上一版有个 `attempts > MaxReconnectAttempts` 的死分支，已删。
func (s *Session) NetworkSwitched() Decision {
	s.state = StateReconnecting
	return Decision{RetryNow: true, Attempt: s.attempts}
}

// RetryManual 失败后手动重试：清空预算，按第 1 次退避重新来。
// 非 failed 态调用时 NoAction=true（调用方据此判断「没动作」，不用数值去猜）。
func (s *Session) RetryManual() Decision {
	if s.state != StateFailed {
		return Decision{NoAction: true, Attempt: s.attempts}
	}
	s.attempts = 1
	s.state = StateReconnecting
	return Decision{WaitMs: Backoff[0], Attempt: 1}
}

// Close 主动关闭。
func (s *Session) Close() {
	s.state = StateIdle
	s.attempts = 0
}

// DeviceLock 同一设备同一时刻只允许一个本地会话（22 号 M6 并发约束）。
// acquire 返回持有凭证 token；release 必须带 token，避免「两个会话用了同一个 sessionID」误判重入（review-22）。
type DeviceLock struct {
	owners map[string]string // deviceID → owner
	tokens map[string]string // deviceID → token
	seq    int
}

// NewDeviceLock 构造锁表。
func NewDeviceLock() *DeviceLock {
	return &DeviceLock{owners: map[string]string{}, tokens: map[string]string{}}
}

// Acquire 获取设备锁，返回持有凭证；已被他人持有则 ok=false。
// 同一个 owner 重入返回同一 token——**调用方必须保证 owner 标识唯一**（如每次会话用独立 ID），
// 不能拿 deviceID 或 clientId 这类可重复的字符串冒充 owner，否则重入判断会失效（review-22b）。
func (l *DeviceLock) Acquire(deviceID, owner string) (token string, ok bool) {
	if held, isHeld := l.owners[deviceID]; isHeld {
		if held == owner {
			return l.tokens[deviceID], true
		}
		return "", false
	}
	l.seq++
	t := owner + "#" + itoa(l.seq)
	l.owners[deviceID] = owner
	l.tokens[deviceID] = t
	return t, true
}

// Release 释放设备锁（只有持有者能释放）。
func (l *DeviceLock) Release(deviceID, token string) {
	if l.tokens[deviceID] == token {
		delete(l.owners, deviceID)
		delete(l.tokens, deviceID)
	}
}

// itoa 极简 int→string，避免为一行引入 strconv。
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	if n < 0 {
		return "-" + itoa(-n)
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

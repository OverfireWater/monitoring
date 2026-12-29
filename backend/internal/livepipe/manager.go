package livepipe

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

// ErrNoBridge 该设备没有配置桥接地址。
var ErrNoBridge = errors.New("该设备未配置桥接地址")

// ErrNotRunning 会话还没开始或在重启中。
var ErrNotRunning = errors.New("实时会话未就绪")

// Meta 订阅方的身份信息（用于会话台账，不影响媒体路径）。
type Meta struct {
	ClientID uint64
	IP       string
}

// Observer 媒体会话生命周期回调（台账/指标）；实现可以为 nil。
type Observer interface {
	Started(deviceID, clientID uint64, transport, ip string, playback bool) uint64
	Finished(sessionID uint64, reason string, bytesOut, framesDropped uint64)
}

// Config 管线参数。
type Config struct {
	FFmpeg      string
	Height      string // 例 "360"；空表示不缩放
	FPS         int
	IdleTimeout time.Duration // 无订阅者后多久关会话
	DialTimeout time.Duration
	// RestartOnSubscribe 订阅时让桥接重起取流（逼新 IDR）。设备起流后约 1s 是灰底，
	// 关掉它则直接接现成码流，首帧更快但也可能等一个 GOP。
	RestartOnSubscribe bool
	// MaxDuration 单次会话最长时长（0 表示不限制）；到点由会话自己关掉。
	MaxDuration time.Duration
}

// Manager 每个设备一路会话，多个下游共享同一条上行。
type Manager struct {
	cfg   Config
	addrs func(deviceID uint64) (string, bool)
	log   *slog.Logger
	obs   Observer

	mu         sync.Mutex
	sessions   map[uint64]*session // 实时
	pbSessions map[uint64]*session // 回放
}

// withDefaults 补默认值（NewManager 与 NewManagerWithObserver 共用，避免后者绕过默认值）。
func withDefaults(cfg Config) Config {
	if cfg.FFmpeg == "" {
		cfg.FFmpeg = "ffmpeg"
	}
	if cfg.IdleTimeout <= 0 {
		cfg.IdleTimeout = 20 * time.Second
	}
	if cfg.DialTimeout <= 0 {
		cfg.DialTimeout = 5 * time.Second
	}
	return cfg
}

// NewManager 构造管线管理器。addrs 返回设备对应的桥接地址（host:port）。
func NewManager(cfg Config, addrs func(uint64) (string, bool), log *slog.Logger) *Manager {
	return NewManagerWithObserver(cfg, addrs, log, nil)
}

// NewManagerWithObserver 带台账回调的构造。
func NewManagerWithObserver(cfg Config, addrs func(uint64) (string, bool), log *slog.Logger, obs Observer) *Manager {
	cfg = withDefaults(cfg)
	return &Manager{cfg: cfg, addrs: addrs, log: log, obs: obs,
		sessions: map[uint64]*session{}, pbSessions: map[uint64]*session{}}
}

// reap 在无订阅者超过 IdleTimeout 后释放会话。
func (m *Manager) reap(deviceID uint64, s *session, playback bool) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for range tick.C {
		s.mu.Lock()
		idle := len(s.subs) == 0 && time.Since(s.lastUsed) > m.cfg.IdleTimeout
		closed := s.closed
		s.mu.Unlock()
		if closed {
			m.clear(deviceID, s, playback)
			return
		}
		if idle {
			s.closeWith(ErrIdle)
			m.clear(deviceID, s, playback)
			if m.log != nil {
				m.log.Info("livepipe: 空闲回收", "device_id", deviceID)
			}
			return
		}
	}
}

// PTZ 发送云台命令：优先复用现有会话，否则临时连一条连接。
func (m *Manager) PTZ(ctx context.Context, deviceID uint64, action, speed int) error {
	m.mu.Lock()
	s, ok := m.sessions[deviceID]
	m.mu.Unlock()
	if ok && !s.isClosed() {
		return s.bridge.Send(Command{Op: "ptz", Action: action, P1: speed, P2: 0, P3: 0})
	}
	addr, hasAddr := m.addrs(deviceID)
	if !hasAddr || addr == "" {
		return ErrNoBridge
	}
	bridge, err := DialBridge(addr, m.cfg.DialTimeout)
	if err != nil {
		return err
	}
	defer func() { _ = bridge.Close() }()
	return bridge.Send(Command{Op: "ptz", Action: action, P1: speed, P2: 0, P3: 0})
}

// clear 从对应表里摘掉会话。
func (m *Manager) clear(deviceID uint64, s *session, playback bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	table := m.sessions
	if playback {
		table = m.pbSessions
	}
	if table[deviceID] == s {
		delete(table, deviceID)
	}
}

// Close 关闭所有会话（进程退出时调用）。
func (m *Manager) Close() {
	m.mu.Lock()
	list := make([]*session, 0, len(m.sessions)+len(m.pbSessions))
	for _, s := range m.sessions {
		list = append(list, s)
	}
	for _, s := range m.pbSessions {
		list = append(list, s)
	}
	m.sessions = map[uint64]*session{}
	m.pbSessions = map[uint64]*session{}
	m.mu.Unlock()
	for _, s := range list {
		s.closeWith(ErrShutdown)
	}
}

func (m *Manager) ensureSession(
	ctx context.Context, deviceID uint64, startUnix int64, meta Meta,
) (*session, bool, error) {
	playback := startUnix > 0
	m.mu.Lock()
	defer m.mu.Unlock()
	table := m.tableFor(playback)
	cur, stale := m.reusable(table, deviceID, playback, startUnix)
	if cur != nil {
		return cur, false, nil
	}
	if stale != nil {
		// closeWith 会发 pstop（最多 2s 写超时）并回收 ffmpeg，必须放到锁外，避免阻塞其它设备建会话
		defer func() { go stale.closeWith(ErrSwitch) }()
	}
	addr, ok := m.addrs(deviceID)
	if !ok || addr == "" {
		return nil, false, ErrNoBridge
	}
	bridge, err := DialBridge(addr, m.cfg.DialTimeout)
	if err != nil {
		return nil, false, err
	}
	tr, err := NewTranscoder(m.cfg.FFmpeg, m.cfg.Height, m.cfg.FPS)
	if err != nil {
		_ = bridge.Close()
		return nil, false, err
	}
	if m.cfg.RestartOnSubscribe {
		if err := bridge.Send(Command{Op: "restart"}); err != nil && m.log != nil {
			m.log.Warn("livepipe: 重起取流失败，按原流继续", "device_id", deviceID, "err", err.Error())
		}
	}
	s := &session{id: deviceID, bridge: bridge, tr: tr, subs: map[chan []byte]struct{}{}, lastUsed: time.Now(),
		playback: playback, startUnix: startUnix, done: make(chan struct{}), obs: m.obs}
	if playback {
		if err := bridge.Send(Command{Op: "pstart", Cmd: 16, Param: 0, At: startUnix}); err != nil {
			_ = bridge.Close()
			_ = tr.Close()
			return nil, false, err
		}
	}
	table[deviceID] = s
	if m.log != nil {
		m.log.Info("livepipe: 会话已建立", "device_id", deviceID, "playback", playback)
	}
	return s, true, nil
}

// tableFor 按类型选表。
func (m *Manager) tableFor(playback bool) map[uint64]*session {
	if playback {
		return m.pbSessions
	}
	return m.sessions
}

// reusable 返回可复用的会话；回放换了时段时返回 (nil, 旧会话)，由调用方在锁外回收。
func (m *Manager) reusable(
	table map[uint64]*session, deviceID uint64, playback bool, startUnix int64,
) (*session, *session) {
	s, ok := table[deviceID]
	if !ok || s.isClosed() {
		return nil, nil
	}
	if !playback || s.startUnix == startUnix {
		return s, nil
	}
	return nil, s
}

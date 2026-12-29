package livepipe

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

type session struct {
	id     uint64
	bridge *Bridge
	tr     *Transcoder

	mu         sync.Mutex
	subs       map[chan []byte]struct{}
	lastUsed   time.Time
	closed     bool
	err        error
	playback   bool
	startUnix  int64
	done       chan struct{}
	observerID uint64
	bytesOut   uint64
	dropped    uint64
	obs        Observer
}

// Subscribe 订阅某设备的 JPEG 帧。返回的 cancel 必须在读完后调用。
func (m *Manager) Subscribe(ctx context.Context, deviceID uint64, meta Meta) (<-chan []byte, func(), error) {
	return m.subscribe(ctx, deviceID, 0, meta)
}

// SubscribePlayback 订阅某设备从 startUnix 开始的回放画面（设备需有录像）。
// 先用独立连接探一次回放是否可起：设备拒绝时直接给原因，不要开一个没画面的 200。
func (m *Manager) SubscribePlayback(
	ctx context.Context, deviceID uint64, startUnix int64, meta Meta,
) (<-chan []byte, func(), error) {
	if err := m.probePlayback(deviceID, startUnix); err != nil {
		return nil, nil, err
	}
	return m.subscribe(ctx, deviceID, startUnix, meta)
}

// probePlayback 用临时连接发一次回放请求，看设备是否接受（结果码 0）。
func (m *Manager) probePlayback(deviceID uint64, startUnix int64) error {
	addr, ok := m.addrs(deviceID)
	if !ok || addr == "" {
		return ErrNoBridge
	}
	bridge, err := DialBridge(addr, m.cfg.DialTimeout)
	if err != nil {
		return err
	}
	defer func() { _ = bridge.Close() }()
	code, answered := bridge.PlaybackProbe(3*time.Second, startUnix)
	if !answered {
		return nil // 设备没应答：交给后续会话去试，不在这里判死
	}
	if code != 0 {
		return fmt.Errorf("设备拒绝回放（结果码 %d）：该时段没有录像，或未开通云存储", code)
	}
	return nil
}

func (m *Manager) subscribe(ctx context.Context, deviceID uint64, startUnix int64, meta Meta) (
	<-chan []byte, func(), error,
) {
	s, created, err := m.ensureSession(ctx, deviceID, startUnix, meta)
	if err != nil {
		return nil, nil, err
	}
	if created {
		// 台账写在锁外：Started 会做一次数据库 INSERT，不能占着 Manager 的全局锁
		if m.obs != nil {
			transport := "mjpeg"
			if s.playback {
				transport = "mjpeg-pb"
			}
			s.observerID = m.obs.Started(deviceID, meta.ClientID, transport, meta.IP, s.playback)
		}
		go s.pump(m.log)
		go m.reap(deviceID, s, s.playback)
		if m.cfg.MaxDuration > 0 {
			go s.enforceMaxDuration(m.cfg.MaxDuration)
		}
	}
	ch := make(chan []byte, 2)
	s.mu.Lock()
	if s.closed {
		err := s.err
		s.mu.Unlock()
		return nil, nil, err
	}
	s.subs[ch] = struct{}{}
	s.lastUsed = time.Now()
	s.mu.Unlock()

	cancel := func() {
		s.mu.Lock()
		if _, ok := s.subs[ch]; ok {
			delete(s.subs, ch)
			close(ch)
		}
		s.lastUsed = time.Now()
		s.mu.Unlock()
	}
	return ch, cancel, nil
}

// 会话结束原因（写入 live_bridge_sessions.end_reason，与 domain.LiveEnd* 一一对应）。
const (
	EndReasonClient   = "client"
	EndReasonTimeout  = "timeout"
	EndReasonMaxDur   = "max_dur"
	EndReasonUpstream = "upstream"
	EndReasonShutdown = "shutdown"
	EndReasonSwitch   = "switch"
)

// 结束原因哨兵：closeWith 用它区分「客户端走了 / 上游断了 / 进程退出」。
var (
	ErrIdle     = errors.New("idle")
	ErrShutdown = errors.New("shutdown")
	ErrUpstream = errors.New("upstream closed")
	ErrSwitch   = errors.New("playback switched")
	ErrMaxDur   = errors.New("max duration exceeded")
)

// reasonOf 把结束错误映射成台账里的 end_reason。
func reasonOf(err error) string {
	switch {
	case errors.Is(err, ErrMaxDur):
		return EndReasonMaxDur
	case errors.Is(err, ErrSwitch):
		return EndReasonSwitch
	case errors.Is(err, ErrShutdown):
		return EndReasonShutdown
	case errors.Is(err, ErrUpstream):
		return EndReasonUpstream
	case errors.Is(err, ErrIdle), err == nil:
		return EndReasonClient
	default:
		return EndReasonTimeout
	}
}

func (s *session) closeWith(err error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.err = err
	sessionID := s.observerID
	bytesOut, dropped := s.bytesOut, s.dropped
	for ch := range s.subs {
		close(ch)
	}
	s.subs = map[chan []byte]struct{}{}
	s.mu.Unlock()
	close(s.done)
	if s.playback {
		_ = s.bridge.Send(Command{Op: "pstop"})
	}
	if s.observerID != 0 && s.obs != nil {
		s.obs.Finished(sessionID, reasonOf(err), bytesOut, dropped)
	}
	_ = s.tr.Close()
	_ = s.bridge.Close()
}

func (s *session) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

// lastParamSet 返回 ring 里最后一个含 VPS/SPS/PPS 的帧下标（找不到返回 0）。
func lastParamSet(ring [][]byte) int {
	for i := len(ring) - 1; i >= 0; i-- {
		if hasParamSet(ring[i]) {
			return i
		}
	}
	return 0
}

// hasParamSet 判断码流里是否有 VPS(32)/SPS(33)/PPS(34)。
func hasParamSet(stream []byte) bool {
	for i := 0; i+5 < len(stream); i++ {
		if stream[i] != 0 || stream[i+1] != 0 || stream[i+2] != 1 {
			continue
		}
		switch (stream[i+3] >> 1) & 0x3F {
		case 32, 33, 34:
			return true
		}
	}
	return false
}

// hasIDR 判断一段 Annex-B 码流里是否有 HEVC IDR（NAL 类型 19/20/21）。
func hasIDR(stream []byte) bool {
	for i := 0; i+5 < len(stream); i++ {
		if stream[i] != 0 || stream[i+1] != 0 || stream[i+2] != 1 {
			continue
		}
		typ := (stream[i+3] >> 1) & 0x3F
		if typ == 19 || typ == 20 || typ == 21 {
			return true
		}
	}
	return false
}

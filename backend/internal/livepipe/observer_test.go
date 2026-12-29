package livepipe

import (
	"bytes"
	"context"
	"net"
	"os/exec"
	"sync"
	"testing"
	"time"
)

type fakeObserver struct {
	mu       sync.Mutex
	started  int
	finished []string
	bytes    []uint64
}

func (f *fakeObserver) Started(uint64, uint64, string, string, bool) uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.started++
	return uint64(f.started)
}

func (f *fakeObserver) Finished(_ uint64, reason string, bytesOut, _ uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.finished = append(f.finished, reason)
	f.bytes = append(f.bytes, bytesOut)
}

// hevcStream 用 ffmpeg 生成一小段真实 HEVC（GOP 小，保证多个 IDR）；没有 ffmpeg 就跳过。
func hevcStream(t *testing.T) []byte {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("没有 ffmpeg，跳过需要真实码流的用例")
	}
	cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=size=320x180:rate=10", "-t", "2",
		"-c:v", "libx265", "-x265-params", "log-level=none:keyint=5:min-keyint=5",
		"-f", "hevc", "pipe:1")
	out, err := cmd.Output()
	if err != nil || len(out) < 1024 {
		t.Skipf("ffmpeg 生成码流失败: %v", err)
	}
	return out
}

// splitAccessUnits 按 IDR 起始码切成若干帧（每帧自带 VPS/SPS/PPS 或 IDR）。
func splitAccessUnits(stream []byte) [][]byte {
	marker := []byte{0, 0, 0, 1, 0x26}
	var cuts []int
	for i := 0; i+len(marker) <= len(stream); i++ {
		if bytes.Equal(stream[i:i+len(marker)], marker) {
			cuts = append(cuts, i)
		}
	}
	if len(cuts) == 0 {
		return [][]byte{stream}
	}
	var out [][]byte
	if cuts[0] > 0 {
		out = append(out, stream[:cuts[0]])
	}
	for i, c := range cuts {
		end := len(stream)
		if i+1 < len(cuts) {
			end = cuts[i+1]
		}
		out = append(out, stream[c:end])
	}
	return out
}

// videoBridge 起一个按帧回放真码流的桥接端（每帧都带 pts 头），发完保持连接。
func videoBridge(t *testing.T, stream []byte) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		aus := splitAccessUnits(stream)
		deadline := time.Now().Add(10 * time.Second)
		for i := 0; time.Now().Before(deadline); i++ {
			au := aus[i%len(aus)]
			payload := make([]byte, 8+len(au))
			copy(payload[8:], au)
			buf := make([]byte, 5+len(payload))
			buf[0] = byte(len(payload) >> 24)
			buf[1] = byte(len(payload) >> 16)
			buf[2] = byte(len(payload) >> 8)
			buf[3] = byte(len(payload))
			buf[4] = frameVideo
			copy(buf[5:], payload)
			if _, err := c.Write(buf); err != nil {
				return
			}
			time.Sleep(20 * time.Millisecond) // 持续推帧：上游一直忙，空闲回收只能靠订阅者计数
		}
	}()
	return ln.Addr().String()
}

// 同一设备第二个订阅者不能重复 Started，也不能再起一个 pump（会两个 reader 抢同一条 TCP）。
func TestSecondSubscriberDoesNotRestartSession(t *testing.T) {
	addr := videoBridge(t, hevcStream(t))
	obs := &fakeObserver{}
	mgr := NewManagerWithObserver(Config{}, func(uint64) (string, bool) { return addr, true }, nil, obs)
	defer mgr.Close()

	_, cancel1, err := mgr.Subscribe(context.Background(), 1, Meta{ClientID: 9})
	if err != nil {
		t.Fatalf("首个订阅失败: %v", err)
	}
	defer cancel1()
	_, cancel2, err := mgr.Subscribe(context.Background(), 1, Meta{ClientID: 10})
	if err != nil {
		t.Fatalf("第二个订阅失败: %v", err)
	}
	defer cancel2()

	obs.mu.Lock()
	started := obs.started
	obs.mu.Unlock()
	if started != 1 {
		t.Fatalf("同一会话只应交一次台账，实际 Started=%d", started)
	}
}

// 订阅者全部离开后，空闲回收必须真的关会话并通知台账（上游还在推帧也不能把 lastUsed 顶住）。
func TestIdleReapClosesSessionAndNotifiesObserver(t *testing.T) {
	addr := videoBridge(t, hevcStream(t))
	obs := &fakeObserver{}
	mgr := NewManagerWithObserver(Config{IdleTimeout: 200 * time.Millisecond}, func(uint64) (string, bool) {
		return addr, true
	}, nil, obs)
	defer mgr.Close()

	_, cancel, err := mgr.Subscribe(context.Background(), 1, Meta{ClientID: 9})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	time.Sleep(400 * time.Millisecond) // 让 fanout 真的跑起来（有帧、有 lastUsed 刷新）
	cancel()                           // 订阅者离开

	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		obs.mu.Lock()
		done := len(obs.finished) > 0
		reason := ""
		if done {
			reason = obs.finished[0]
		}
		obs.mu.Unlock()
		if done {
			if reason != EndReasonClient {
				t.Fatalf("结束原因应为 client，实际 %s", reason)
			}
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("空闲会话没有被回收，台账也没收到结束事件")
}

// 到时长上限必须自己关会话，并把 end_reason=max_dur 交给台账。
func TestSessionMaxDurationClosesAndNotifies(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		time.Sleep(2 * time.Second)
	}()

	obs := &fakeObserver{}
	mgr := NewManagerWithObserver(Config{MaxDuration: 100 * time.Millisecond}, func(uint64) (string, bool) {
		return ln.Addr().String(), true
	}, nil, obs)
	defer mgr.Close()

	frames, cancel, err := mgr.Subscribe(context.Background(), 1, Meta{ClientID: 9})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	defer cancel()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case _, ok := <-frames:
			if !ok {
				// 会话已关闭，检查台账
				obs.mu.Lock()
				defer obs.mu.Unlock()
				if len(obs.finished) == 0 {
					t.Fatal("会话关闭但没有通知台账")
				}
				for _, r := range obs.finished {
					if r == EndReasonMaxDur {
						return
					}
				}
				t.Fatalf("结束原因应为 max_dur，实际 %v", obs.finished)
			}
		case <-time.After(100 * time.Millisecond):
		}
	}
	t.Fatal("超过时长上限后会话没有关闭")
}

// 守卫的直接单测：没有订阅者时 recordFrame 不能刷新 lastUsed / 累计流量。
// （上游持续推帧的场景在集成路径里会被 backpressure 掩盖，这里用纯函数钉死语义。）
func TestRecordFrameIgnoresWhenNoSubscribers(t *testing.T) {
	s := &session{subs: map[chan []byte]struct{}{}, done: make(chan struct{})}
	before := s.lastUsed
	s.recordFrame(1024, 0, 0)
	if s.bytesOut != 0 || s.dropped != 0 {
		t.Fatalf("无订阅者不应记流量: bytes=%d dropped=%d", s.bytesOut, s.dropped)
	}
	if !s.lastUsed.Equal(before) {
		t.Fatal("无订阅者时刷新了 lastUsed（空闲回收会永远不触发）")
	}

	ch := make(chan []byte, 1)
	s.subs[ch] = struct{}{}
	s.recordFrame(1000, 1, 2)
	if s.bytesOut != 1000 || s.dropped != 2 {
		t.Fatalf("有订阅者时统计不对: bytes=%d dropped=%d", s.bytesOut, s.dropped)
	}
	if s.lastUsed.Equal(before) {
		t.Fatal("有订阅者时应刷新 lastUsed")
	}
}

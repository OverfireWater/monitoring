package livepipe

import (
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"testing"
	"time"
)

// TestSplitMJPEG 从一段带噪声的字节流里切出两帧 JPEG。
func TestSplitMJPEG(t *testing.T) {
	frame1 := append(append([]byte{}, jpegStart...), []byte{1, 2, 3, 0xD9 - 1}...)
	frame1 = append(frame1, jpegEnd...)
	frame2 := append(append([]byte{}, jpegStart...), []byte{9, 9}...)
	frame2 = append(frame2, jpegEnd...)
	stream := append(append([]byte("noise"), frame1...), append([]byte("gap"), frame2...)...)

	var got [][]byte
	splitMJPEG(bytes.NewReader(stream), func(f []byte) { got = append(got, f) })
	if len(got) != 2 {
		t.Fatalf("期望 2 帧，实际 %d", len(got))
	}
	if !bytes.Equal(got[0], frame1) || !bytes.Equal(got[1], frame2) {
		t.Fatalf("切分内容不一致: %x / %x", got[0], got[1])
	}
}

// bridgeServer 造一个只发一帧状态 + 一帧视频的桥接端，返回地址。
func bridgeServer(t *testing.T) string {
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
		writeFrame(c, frameStatus, []byte(`{"event":"init"}`))
		video := make([]byte, 8+4)
		copy(video[8:], []byte{0, 0, 0, 1}) // pts 8B + HEVC 起始码
		writeFrame(c, frameVideo, video)
		time.Sleep(200 * time.Millisecond)
	}()
	return ln.Addr().String()
}

func writeFrame(c net.Conn, typ byte, payload []byte) {
	buf := make([]byte, 5+len(payload))
	binary.BigEndian.PutUint32(buf, uint32(len(payload)))
	buf[4] = typ
	copy(buf[5:], payload)
	_, _ = c.Write(buf)
}

// 状态帧要回调出来；视频帧要去掉 8B pts。
func TestBridgeReadVideo(t *testing.T) {
	b, err := DialBridge(bridgeServer(t), time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = b.Close() }()
	status := make(chan string, 1)
	done := make(chan struct{})
	defer close(done)
	videos, errs := b.ReadVideo(func(s string) {
		select {
		case status <- s:
		default:
		}
	}, done)
	assertStatus(t, status)
	assertVideo(t, videos)
	if err := <-errs; err == nil {
		t.Fatal("连接关闭后应当有错误")
	}
}

func assertStatus(t *testing.T, status <-chan string) {
	t.Helper()
	select {
	case s := <-status:
		if s != `{"event":"init"}` {
			t.Fatalf("状态回调内容不对: %s", s)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("没收到状态帧")
	}
}

func assertVideo(t *testing.T, videos <-chan []byte) {
	t.Helper()
	select {
	case v := <-videos:
		if !bytes.Equal(v, []byte{0, 0, 0, 1}) {
			t.Fatalf("视频载荷去 pts 后不对: %x", v)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("没收到视频帧")
	}
}

// TestSendCommand 校验命令帧的封装格式。
func TestSendCommand(t *testing.T) {
	client, server := net.Pipe()
	defer func() { _ = client.Close() }()
	defer func() { _ = server.Close() }()

	b := &Bridge{conn: client}
	go func() {
		_ = b.Send(Command{Op: "ptz", Action: 1, P1: 3})
	}()

	buf := make([]byte, 5+32)
	_ = server.SetReadDeadline(time.Now().Add(time.Second))
	n, err := server.Read(buf)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	size := binary.BigEndian.Uint32(buf[:4])
	if buf[4] != frameCmd {
		t.Fatalf("类型应为命令帧，实际 %d", buf[4])
	}
	if int(size) != n-5 {
		t.Fatalf("长度字段 %d 与实收 %d 不一致", size, n-5)
	}
	if !bytes.Contains(buf[5:n], []byte(`"op":"ptz"`)) {
		t.Fatalf("命令内容不对: %s", buf[5:n])
	}
}

// TestHasIDR 验证 HEVC NAL 类型判定（IDR 19/20/21，普通帧 1）。
func TestHasIDR(t *testing.T) {
	idr := []byte{0, 0, 0, 1, 0x26, 0x01, 0xaf}
	trail := []byte{0, 0, 0, 1, 0x02, 0x01, 0xd0}
	if !hasIDR(idr) {
		t.Fatal("0x26 应当识别为 IDR")
	}
	if hasIDR(trail) {
		t.Fatal("0x02 不应识别为 IDR")
	}
}

// ffmpeg 一启动就退出时，会话必须关闭并让订阅者 channel 收尾，不能留一个空流挂住客户端。
func TestSessionClosesWhenTranscoderDies(t *testing.T) {
	addr := bridgeStreamServer(t)
	mgr := NewManager(Config{FFmpeg: "/bin/false", Height: "360", FPS: 5}, func(uint64) (string, bool) {
		return addr, true
	}, nil)
	defer mgr.Close()

	frames, cancel, err := mgr.Subscribe(context.Background(), 1, Meta{})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	defer cancel()
	select {
	case _, ok := <-frames:
		if ok {
			t.Fatal("transcoder 已死，不应有帧")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("5s 内会话没有关闭（会话僵死）")
	}
}

// bridgeStreamServer 持续发 IDR 帧的桥接端（够 transcode 起流程）。
func bridgeStreamServer(t *testing.T) string {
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
		// 两个 IDR（含参数集）让 gate 放行
		for i := 0; i < 2; i++ {
			body := append([]byte{}, 0, 0, 0, 1, 0x40, 0x01) // VPS
			body = append(body, 0, 0, 0, 1, 0x42, 0x01)      // SPS
			body = append(body, 0, 0, 0, 1, 0x44, 0x01)      // PPS
			body = append(body, 0, 0, 0, 1, 0x26, 0x01)      // IDR
			payload := make([]byte, 8+len(body))
			copy(payload[8:], body)
			buf := make([]byte, 5+len(payload))
			binary.BigEndian.PutUint32(buf, uint32(len(payload)))
			buf[4] = frameVideo
			copy(buf[5:], payload)
			if _, err := c.Write(buf); err != nil {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}()
	return ln.Addr().String()
}

// 设备接受 pstart 但既不发帧也不关连接时，探针必须在超时后返回（不能挂死）。
func TestPlaybackProbeReturnsOnSilentBridge(t *testing.T) {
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
		time.Sleep(2 * time.Second) // 收下命令但什么都不回
	}()

	b, err := DialBridge(ln.Addr().String(), time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = b.Close() }()
	start := time.Now()
	_, answered := b.PlaybackProbe(300*time.Millisecond, 1700000000)
	if answered {
		t.Fatal("静默设备不应有应答")
	}
	if d := time.Since(start); d > 1500*time.Millisecond {
		t.Fatalf("探针挂住了: %v", d)
	}
}

// 795 应答解析：命令号 + 结果码（小端有符号）。
func TestParsePlayControlResp(t *testing.T) {
	code, ok := parsePlayControlResp(`{"event":"cmd","type":795,"len":12,"hex":"10000000ffffffff00000000"}`)
	if !ok || code != -1 {
		t.Fatalf("解析失败: code=%d ok=%v", code, ok)
	}
	if _, ok := parsePlayControlResp(`{"event":"frames","count":1}`); ok {
		t.Fatal("非 795 状态不应被当成回放应答")
	}
}

// 回放换时段必须重建会话（不能复用上一段流）。
func TestReusableRebuildsOnDifferentStart(t *testing.T) {
	m := NewManager(Config{}, func(uint64) (string, bool) { return "", false }, nil)
	old := &session{id: 1, playback: true, startUnix: 100, done: make(chan struct{})}
	table := map[uint64]*session{1: old}

	if s, stale := m.reusable(table, 1, true, 100); s == nil || stale != nil {
		t.Fatalf("同时间段应复用: s=%v stale=%v", s, stale)
	}
	s, stale := m.reusable(table, 1, true, 200)
	if s != nil || stale != old {
		t.Fatalf("换时段应返回待回收的旧会话: s=%v stale=%v", s, stale)
	}
	if got, _ := m.reusable(map[uint64]*session{}, 1, true, 100); got != nil {
		t.Fatal("空表不应复用")
	}
}

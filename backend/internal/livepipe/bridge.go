// Package livepipe 把 Android 桥接（厂商 PPCS 库）的 HEVC 码流转成浏览器可播的 MJPEG，
// 并提供云台命令通道。行的来源是 `android-bridge` 的 TCP 帧协议：
//
//	4B 大端长度 | 1B 类型 | 载荷
//	类型 1 = 视频（8B pts + HEVC Annex-B）、2 = 状态 JSON、3 = 命令 JSON（客户端→桥接）
package livepipe

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

// 桥接帧类型。
const (
	frameVideo    = 1
	frameStatus   = 2
	frameCmd      = 3
	framePlayback = 4
)

// 桥接单帧上限，防止坏包把内存打爆。
const maxBridgeFrame = 2 << 20

// Bridge 是一条到 Android 桥接的 TCP 连接。
type Bridge struct {
	conn net.Conn
	wmu  sync.Mutex
}

// DialBridge 连接桥接。注意：这里不设读超时——实时流是长连接，读超时会把正常静默当断流；
// 需要限时的调用方（例如回放探针）自己用 SetReadDeadline 打断。
func DialBridge(addr string, timeout time.Duration) (*Bridge, error) {
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return nil, fmt.Errorf("连接桥接失败: %w", err)
	}
	return &Bridge{conn: conn}, nil
}

// ReadVideo 依次返回 HEVC 载荷；状态帧通过 onStatus 回调（可为 nil）。
// 返回的切片每次独立分配，调用方可以长期持有。
func (b *Bridge) ReadVideo(onStatus func(string), done <-chan struct{}) (<-chan []byte, <-chan error) {
	return b.readFrames(frameVideo, onStatus, done)
}

// readFrames 读指定类型的帧。done 关闭时读循环退出并关掉两个返回通道（避免调用方卡在发送）。
func (b *Bridge) readFrames(want byte, onStatus func(string), done <-chan struct{}) (<-chan []byte, <-chan error) {
	out := make(chan []byte, 8)
	errs := make(chan error, 1)
	go func() {
		defer close(out)
		defer close(errs)
		r := bufio.NewReaderSize(b.conn, 64<<10)
		head := make([]byte, 5)
		for {
			if _, err := io.ReadFull(r, head); err != nil {
				errs <- err
				return
			}
			size := binary.BigEndian.Uint32(head)
			typ := head[4]
			if size == 0 || size > maxBridgeFrame {
				errs <- fmt.Errorf("桥接帧长度异常: %d", size)
				return
			}
			payload := make([]byte, size)
			if _, err := io.ReadFull(r, payload); err != nil {
				errs <- err
				return
			}
			switch typ {
			case want:
				if len(payload) <= 8 {
					continue
				}
				select {
				case out <- payload[8:]: // 前 8 字节是 pts
				case <-done:
					return
				}
			case frameStatus:
				if onStatus != nil {
					onStatus(string(payload))
				}
			}
			select {
			case <-done:
				return
			default:
			}
		}
	}()
	return out, errs
}

// ReadPlayback 读回放帧（类型 4），语义同 ReadVideo。
func (b *Bridge) ReadPlayback(onStatus func(string), done <-chan struct{}) (<-chan []byte, <-chan error) {
	return b.readFrames(framePlayback, onStatus, done)
}

// PlaybackProbe 探测设备能否起回放：发一次 RECORD_PLAYCONTROL(START)，等 795 应答里的结果码。
// 返回 (结果码, 是否有应答)。设备无录像/未开通云存储时通常返回 -1。
func (b *Bridge) PlaybackProbe(timeout time.Duration, startUnix int64) (int, bool) {
	if err := b.Send(Command{Op: "pstart", Cmd: 16, Param: 0, At: startUnix}); err != nil {
		return 0, false
	}
	done := make(chan struct{})
	statuses := make(chan string, 16)
	video, errs := b.ReadVideo(func(s string) {
		select {
		case statuses <- s:
		default: // 状态太多就丢，探针只看 795
		}
	}, done)
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		for range video { // 探测期间如果有实时帧，丢掉
		}
	}()
	defer func() {
		// 读协程可能正阻塞在 io.ReadFull；先打断读，再等它退出，否则探针会永远挂住
		_ = b.conn.SetReadDeadline(time.Now())
		close(done)
		select {
		case <-drained:
		case <-time.After(time.Second):
		}
	}()
	deadline := time.After(timeout)
	for {
		select {
		case s := <-statuses:
			if code, ok := parsePlayControlResp(s); ok {
				return code, true
			}
		case _, ok := <-errs:
			if !ok {
				return 0, false
			}
		case <-deadline:
			return 0, false
		}
	}
}

// parsePlayControlResp 从状态 JSON 里认出 795 应答（hex 前 8 字节是命令，后 4 字节是结果码）。
func parsePlayControlResp(status string) (int, bool) {
	var v struct {
		Event string `json:"event"`
		Type  int    `json:"type"`
		Hex   string `json:"hex"`
	}
	if err := json.Unmarshal([]byte(status), &v); err != nil || v.Event != "cmd" || v.Type != 795 {
		return 0, false
	}
	raw, err := hex.DecodeString(v.Hex)
	if err != nil || len(raw) < 12 {
		return 0, false
	}
	return int(int32(binary.LittleEndian.Uint32(raw[4:8]))), true
}

// Command 桥接命令（JSON）。
type Command struct {
	Op      string `json:"op"`
	Action  int    `json:"action,omitempty"`
	P1      int    `json:"p1,omitempty"`
	P2      int    `json:"p2,omitempty"`
	P3      int    `json:"p3,omitempty"`
	Speed   int    `json:"speed,omitempty"`
	Cmd     int    `json:"cmd,omitempty"`
	Param   int    `json:"param,omitempty"`
	At      int64  `json:"at,omitempty"`
	Channel int    `json:"channel,omitempty"`
	From    int64  `json:"from,omitempty"`
	To      int64  `json:"to,omitempty"`
}

// Send 发送一条命令帧。
func (b *Bridge) Send(cmd Command) error {
	data, err := json.Marshal(cmd)
	if err != nil {
		return err
	}
	if len(data) > maxBridgeFrame {
		return errors.New("命令过长")
	}
	buf := make([]byte, 5+len(data))
	binary.BigEndian.PutUint32(buf, uint32(len(data)))
	buf[4] = frameCmd
	copy(buf[5:], data)
	b.wmu.Lock()
	defer b.wmu.Unlock()
	_ = b.conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	_, err = b.conn.Write(buf)
	return err
}

// Close 关闭连接。
func (b *Bridge) Close() error { return b.conn.Close() }

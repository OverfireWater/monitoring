package livepipe

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os/exec"
	"sync"
)

// jpegStart/jpegEnd MJPEG 帧的起止标记。
var (
	jpegStart = []byte{0xFF, 0xD8, 0xFF}
	jpegEnd   = []byte{0xFF, 0xD9}
)

// Transcoder 把 HEVC 码流（stdin）转成 MJPEG（stdout）。
type Transcoder struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	frames chan []byte
	once   sync.Once
}

// NewTranscoder 启动 ffmpeg。height<=0 时不缩放；fps<=0 时沿用源帧率。
func NewTranscoder(ffmpeg, height string, fps int) (*Transcoder, error) {
	if ffmpeg == "" {
		ffmpeg = "ffmpeg"
	}
	args := []string{"-hide_banner", "-loglevel", "error", "-fflags", "nobuffer", "-f", "hevc", "-i", "pipe:0", "-an"}
	if height != "" {
		args = append(args, "-vf", "scale=-2:"+height)
	}
	if fps > 0 {
		args = append(args, "-r", fmt.Sprintf("%d", fps))
	}
	args = append(args, "-f", "mjpeg", "-q:v", "5", "pipe:1")
	cmd := exec.Command(ffmpeg, args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("启动 ffmpeg 失败: %w", err)
	}
	t := &Transcoder{cmd: cmd, stdin: stdin, frames: make(chan []byte, 4)}
	go t.readLoop(stdout)
	return t, nil
}

func (t *Transcoder) readLoop(r io.Reader) {
	defer close(t.frames)
	splitMJPEG(r, func(frame []byte) {
		select {
		case t.frames <- frame:
		default: // 下游来不及消费就丢帧，保低延迟
		}
	})
}

// splitMJPEG 从字节流里切出完整 JPEG（FFD8FF … FFD9），每帧回调一次。
// 独立成函数便于单测（不依赖 ffmpeg）。
func splitMJPEG(r io.Reader, emit func([]byte)) {
	br := bufio.NewReaderSize(r, 1<<20)
	var acc []byte
	for {
		chunk, err := br.ReadBytes(0xD9)
		if len(chunk) > 0 {
			acc = append(acc, chunk...)
			for {
				start := bytes.Index(acc, jpegStart)
				if start < 0 {
					break
				}
				end := bytes.Index(acc[start:], jpegEnd)
				if end < 0 {
					break
				}
				end += start + len(jpegEnd)
				frame := make([]byte, end-start)
				copy(frame, acc[start:end])
				emit(frame)
				acc = acc[end:]
			}
			if len(acc) > 4<<20 { // 异常数据保护
				acc = nil
			}
		}
		if err != nil {
			return
		}
	}
}

// Write 把 HEVC 数据喂给 ffmpeg（实现 io.Writer）。
func (t *Transcoder) Write(p []byte) (int, error) { return t.stdin.Write(p) }

// Frames 转码后的 JPEG 帧。
func (t *Transcoder) Frames() <-chan []byte { return t.frames }

// Close 关闭 stdin 并回收进程。
func (t *Transcoder) Close() error {
	t.once.Do(func() {
		_ = t.stdin.Close()
		_ = t.cmd.Process.Kill()
		_, _ = t.cmd.Process.Wait()
	})
	return nil
}

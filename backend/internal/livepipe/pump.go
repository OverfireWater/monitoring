package livepipe

import (
	"log/slog"
	"time"
)

// pump 桥接视频 → ffmpeg；转码帧 → 各订阅者。任一上游出错都要把会话关掉，不能留一个空流。
func (s *session) pump(log *slog.Logger) {
	var video <-chan []byte
	var errs <-chan error
	if s.playback {
		video, errs = s.bridge.ReadPlayback(nil, s.done)
	} else {
		video, errs = s.bridge.ReadVideo(nil, s.done)
	}
	feedErr := make(chan error, 1)
	go s.feed(video, feedErr)
	go s.fanout()
	var err error
	select {
	case e, ok := <-errs:
		if ok && e != nil {
			err = e
		}
	case e := <-feedErr:
		err = e
	case <-s.done:
		return
	}
	if err != nil && log != nil {
		log.Warn("livepipe: 上游中断，关闭会话", "device_id", s.id, "playback", s.playback, "err", err.Error())
	}
	s.closeWith(err)
}

// feed 等参数集与 IDR 后再喂 ffmpeg：直接从 P 帧开喂会解出一堆灰底/垃圾帧。
// 出错通过 errCh 交给 pump，由 pump 统一关闭会话（不在这里静默 return）。
func (s *session) feed(video <-chan []byte, errCh chan<- error) {
	started := false
	idrSeen := 0
	var ring [][]byte // 等 IDR 期间缓存最近 90 帧，好把 VPS/SPS/PPS 一起喂进去
	for chunk := range video {
		if !started {
			ring = append(ring, chunk)
			if len(ring) > 90 {
				ring = ring[1:]
			}
			if !hasIDR(chunk) {
				continue
			}
			idrSeen++
			if idrSeen < 2 { // 起流后第一个 IDR 常是「空白帧」，等第二个
				continue
			}
			for _, c := range ring[lastParamSet(ring):] {
				if _, err := s.tr.Write(c); err != nil {
					select {
					case errCh <- err:
					default:
					}
					return
				}
			}
			ring = nil
			started = true
			continue
		}
		if _, err := s.tr.Write(chunk); err != nil {
			select {
			case errCh <- err:
			default:
			}
			return
		}
	}
}

// enforceMaxDuration 到点强制关会话（end_reason=max_dur），避免无限占用桥接与 CPU。
func (s *session) enforceMaxDuration(d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-s.done:
		return
	case <-timer.C:
		s.closeWith(ErrMaxDur)
	}
}

// fanout 把转码帧广播给订阅者；开头 ~1s 的灰底帧丢掉（按帧大小判定，最多等 3s）。
func (s *session) fanout() {
	firstAt := time.Time{}
	for frame := range s.tr.Frames() {
		if firstAt.IsZero() {
			firstAt = time.Now()
		}
		if len(frame) < 8192 && time.Since(firstAt) < 3*time.Second {
			continue
		}
		sent, dropped := 0, 0
		s.mu.Lock()
		for ch := range s.subs {
			select {
			case ch <- frame:
				sent++
			default: // 该订阅者积压，丢一帧保低延迟
				dropped++
			}
		}
		s.recordFrame(len(frame), sent, dropped)
		s.mu.Unlock()
	}
}

// recordFrame 记一帧的出口统计。注意：没有订阅者时不能刷新 lastUsed，
// 否则上游一直在推帧，空闲回收永远不触发（会话与台账行都不会结束）。调用方需持有 s.mu。
func (s *session) recordFrame(size, sent, dropped int) {
	if len(s.subs) == 0 {
		return
	}
	s.bytesOut += uint64(size * sent) // 只有真正入队的字节算出流量
	s.dropped += uint64(dropped)      // 丢帧按事件数记，不乘订阅者
	s.lastUsed = time.Now()
}

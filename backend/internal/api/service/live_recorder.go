package service

import (
	"context"
	"log/slog"
	"net"
	"sync"
	"time"

	"monitoring/backend/internal/domain"
)

// LiveSessionStore 媒体会话台账端口（实现见 repo.SessionRepo）。
type LiveSessionStore interface {
	CreateLiveSession(ctx context.Context, s domain.LiveSession, ip []byte) (uint64, error)
	UpdateLiveUsage(ctx context.Context, id uint64, bytesOut, framesDropped uint64) error
	EndLiveSession(ctx context.Context, clientDeviceID, id uint64, at time.Time, reason string) error
}

// LiveSessionRecorder 把媒体管线的会话事件写成 live_bridge_sessions 台账。
//
// 媒体路径不能因为写库失败而卡住：这里全部异步、带 3s 超时，失败只记日志。
type LiveSessionRecorder struct {
	store LiveSessionStore
	log   *slog.Logger

	mu      sync.Mutex
	clients map[uint64]uint64 // 会话 id → 客户端设备 id（EndLiveSession 需要）
}

// NewLiveSessionRecorder 构造台账记录器。
func NewLiveSessionRecorder(store LiveSessionStore, log *slog.Logger) *LiveSessionRecorder {
	return &LiveSessionRecorder{store: store, log: log, clients: map[uint64]uint64{}}
}

// Started 新建一条未结束的会话，返回主键（写库失败返回 0，后续 Finished 会忽略）。
func (r *LiveSessionRecorder) Started(deviceID, clientID uint64, transport, ip string, playback bool) uint64 {
	s := domain.LiveSession{
		ClientDeviceID: clientID, DeviceID: deviceID, Transport: transport, StartedAt: time.Now(),
	}
	var packed []byte
	if parsed := net.ParseIP(ip); parsed != nil {
		packed = parsed
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	id, err := r.store.CreateLiveSession(ctx, s, packed)
	if err != nil {
		r.log.Warn("实时会话台账写入失败", "device_id", deviceID, "playback", playback, "err", err.Error())
		return 0
	}
	r.mu.Lock()
	r.clients[id] = clientID
	r.mu.Unlock()
	return id
}

// Finished 收尾：先补流量/丢帧，再写结束时间与原因。
func (r *LiveSessionRecorder) Finished(sessionID uint64, reason string, bytesOut, framesDropped uint64) {
	if sessionID == 0 {
		return
	}
	r.mu.Lock()
	clientID, known := r.clients[sessionID]
	delete(r.clients, sessionID)
	r.mu.Unlock()
	if !known {
		return // 已经收过尾（或创建失败），不重复写
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := r.store.UpdateLiveUsage(ctx, sessionID, bytesOut, framesDropped); err != nil {
		r.log.Warn("实时会话流量写入失败", "session_id", sessionID, "err", err.Error())
	}
	if err := r.store.EndLiveSession(ctx, clientID, sessionID, time.Now(), reason); err != nil {
		r.log.Warn("实时会话结束写入失败", "session_id", sessionID, "reason", reason, "err", err.Error())
	}
}

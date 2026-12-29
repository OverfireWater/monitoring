package handler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/api/handler"
	"monitoring/backend/internal/domain"
)

type fakeLiveSvc struct {
	startRes  domain.LiveStartResult
	startErr  error
	hb        domain.LiveSession
	hbErr     error
	stopErr   error
	gotClient uint64
	gotDevice uint64
	gotID     uint64
}

func (f *fakeLiveSvc) Start(_ context.Context, clientID, deviceID uint64, _, _ string) (domain.LiveStartResult, error) {
	f.gotClient, f.gotDevice = clientID, deviceID
	return f.startRes, f.startErr
}

func (f *fakeLiveSvc) Heartbeat(_ context.Context, clientID, id uint64) (domain.LiveSession, error) {
	f.gotClient, f.gotID = clientID, id
	return f.hb, f.hbErr
}

func (f *fakeLiveSvc) Stop(_ context.Context, clientID, id uint64) error {
	f.gotClient, f.gotID = clientID, id
	return f.stopErr
}

func liveRouter(svc handler.LiveService) *gin.Engine {
	gin.SetMode(gin.TestMode)
	h := handler.NewLiveHandler(svc)
	r := gin.New()
	mw := func(c *gin.Context) { c.Set("clientDeviceID", uint64(9)) }
	r.POST("/live-sessions", mw, h.Start)
	r.POST("/live-sessions/:id/heartbeat", mw, h.Heartbeat)
	r.DELETE("/live-sessions/:id", mw, h.Stop)
	return r
}

// 并发上限时必须 429 + 可读原因，而不是内部错误（26 号 M3）。
func TestLiveStartConflictReturns429(t *testing.T) {
	r := liveRouter(&fakeLiveSvc{startErr: domain.ErrConflict})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/live-sessions", strings.NewReader(`{"deviceId":3}`))
	req = req.WithContext(context.Background())
	r.ServeHTTP(w, req)
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("并发冲突应 429，实际 %d body=%s", w.Code, w.Body.String())
	}
	for _, want := range []string{"106", "当前已有实时会话在播放"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Fatalf("响应缺 %s：%s", want, w.Body.String())
		}
	}
}

// transport 不在白名单 → 400 参数错误。
func TestLiveStartInvalidTransport(t *testing.T) {
	r := liveRouter(&fakeLiveSvc{})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/live-sessions",
		strings.NewReader(`{"deviceId":3,"transport":"rtsp"}`)).WithContext(context.Background())
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("非法 transport 应 400，实际 %d", w.Code)
	}
}

// 开始成功后回带降级标记与原因。
func TestLiveStartDegrade(t *testing.T) {
	svc := &fakeLiveSvc{startRes: domain.LiveStartResult{
		Session:  domain.LiveSession{ID: 5, DeviceID: 3, Transport: "webrtc", StartedAt: time.Now()},
		Degraded: true, DegradeReason: "当月流量已超过配额 70%",
	}}
	r := liveRouter(svc)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/live-sessions",
		strings.NewReader(`{"deviceId":3}`)).WithContext(context.Background())
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("应 200，实际 %d body=%s", w.Code, w.Body.String())
	}
	for _, want := range []string{`"degraded":true`, `"degradeReason"`, `"transport":"webrtc"`} {
		if !strings.Contains(w.Body.String(), want) {
			t.Fatalf("响应缺 %s：%s", want, w.Body.String())
		}
	}
	if svc.gotClient != 9 || svc.gotDevice != 3 {
		t.Fatalf("应把票据客户端与设备 id 透传：%d/%d", svc.gotClient, svc.gotDevice)
	}
}

func TestLiveHeartbeatAndStop(t *testing.T) {
	svc := &fakeLiveSvc{hb: domain.LiveSession{
		ID: 2, DeviceID: 3, Transport: "snapshot", StartedAt: time.Now(),
	}}
	r := liveRouter(svc)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/live-sessions/2/heartbeat", nil).
		WithContext(context.Background()))
	if w.Code != http.StatusOK || svc.gotID != 2 {
		t.Fatalf("心跳应 200 且带 id：%d %s", w.Code, w.Body.String())
	}

	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, httptest.NewRequest(http.MethodDelete, "/live-sessions/2", nil).
		WithContext(context.Background()))
	if w2.Code != http.StatusOK {
		t.Fatalf("结束应 200，实际 %d", w2.Code)
	}
}

func TestLiveInvalidID(t *testing.T) {
	r := liveRouter(&fakeLiveSvc{})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/live-sessions/abc", nil).
		WithContext(context.Background()))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("非法 id 应 400，实际 %d", w.Code)
	}
}

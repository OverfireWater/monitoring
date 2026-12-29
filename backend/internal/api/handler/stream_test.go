package handler_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/api/handler"
	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/livepipe"
)

type fakeDevices struct {
	device domain.Device
	err    error
}

func (f *fakeDevices) List(context.Context, domain.DeviceListQuery) ([]domain.Device, int64, error) {
	return nil, 0, f.err
}

func (f *fakeDevices) Get(context.Context, uint64, uint64) (domain.Device, error) {
	return f.device, f.err
}

func (f *fakeDevices) HasEnabledCapability(context.Context, uint64, uint32) (bool, error) {
	return true, nil
}

type fakePipe struct {
	frames   chan []byte
	subErr   error
	ptzErr   error
	gotAct   int
	gotSpeed int
}

func (f *fakePipe) Subscribe(context.Context, uint64, livepipe.Meta) (<-chan []byte, func(), error) {
	if f.subErr != nil {
		return nil, nil, f.subErr
	}
	return f.frames, func() {}, nil
}

func (f *fakePipe) SubscribePlayback(context.Context, uint64, int64, livepipe.Meta) (<-chan []byte, func(), error) {
	if f.subErr != nil {
		return nil, nil, f.subErr
	}
	return f.frames, func() {}, nil
}

func (f *fakePipe) PTZ(_ context.Context, _ uint64, action, speed int) error {
	f.gotAct, f.gotSpeed = action, speed
	return f.ptzErr
}

// fullCaps 一台「能实时、能回放、能云台」的设备。
func fullCaps() domain.Device {
	return domain.Device{
		ID: 1, Status: domain.DeviceStatusEnabled, LiveBridge: true, PTZEnabled: true,
		Capabilities: domain.CapLive | domain.CapPlayback | domain.CapPTZ | domain.CapCloud,
	}
}

func streamRouter(dev *fakeDevices, pipe *fakePipe) *gin.Engine {
	gin.SetMode(gin.TestMode)
	h := handler.NewStreamHandler(dev, pipe)
	r := gin.New()
	mw := func(c *gin.Context) { c.Set("clientDeviceID", uint64(9)) }
	r.GET("/devices/:id/live.mjpg", mw, h.Live)
	r.GET("/devices/:id/playback.mjpg", mw, h.PlaybackStream)
	r.POST("/devices/:id/ptz", mw, h.PTZ)
	return r
}

// 停用设备必须 403，不能出画面。
func TestLiveRejectsDisabledDevice(t *testing.T) {
	d := fullCaps()
	d.Status = domain.DeviceStatusDisabled
	dev := &fakeDevices{device: d}
	pipe := &fakePipe{frames: make(chan []byte)}
	r := streamRouter(dev, pipe)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devices/1/live.mjpg", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("期望 403，实际 %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "不可实时预览") {
		t.Fatalf("响应应说明原因: %s", w.Body.String())
	}
}

// 后台关掉桥接开关时，即使能力位还在也不能出流（18 号 M7）。
func TestLiveRespectsBridgeSwitch(t *testing.T) {
	d := fullCaps()
	d.LiveBridge = false
	r := streamRouter(&fakeDevices{device: d}, &fakePipe{frames: make(chan []byte)})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devices/1/live.mjpg", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("桥接开关关闭时应 403，实际 %d", w.Code)
	}
}

// 未配置桥接时给出 501 + 可读原因（不伪造成功）。
func TestLiveWithoutBridgeReturns501(t *testing.T) {
	r := streamRouter(&fakeDevices{device: fullCaps()}, &fakePipe{subErr: livepipe.ErrNoBridge})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devices/1/live.mjpg", nil))
	if w.Code != http.StatusNotImplemented {
		t.Fatalf("期望 501，实际 %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "桥接") {
		t.Fatalf("响应应说明原因: %s", w.Body.String())
	}
}

// 桥接连不上时不能把内网地址/端口写进响应（敏感信息规范）。
func TestLiveHidesUpstreamDetail(t *testing.T) {
	r := streamRouter(&fakeDevices{device: fullCaps()},
		&fakePipe{subErr: errUpstream})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devices/1/live.mjpg", nil))
	if w.Code != http.StatusBadGateway {
		t.Fatalf("期望 502，实际 %d", w.Code)
	}
	if strings.Contains(w.Body.String(), "127.0.0.1") || strings.Contains(w.Body.String(), "35653") {
		t.Fatalf("响应泄露了上游地址: %s", w.Body.String())
	}
}

type upstreamErr struct{}

func (upstreamErr) Error() string {
	return "连接桥接 127.0.0.1:35653 失败: connect: connection refused"
}

var errUpstream = upstreamErr{}

// 正常路径：multipart 头 + JPEG 分片。
func TestLiveStreamsMultipart(t *testing.T) {
	frames := make(chan []byte, 1)
	jpeg := []byte{0xFF, 0xD8, 0xFF, 0x01, 0x02, 0xFF, 0xD9}
	frames <- jpeg
	close(frames)
	r := streamRouter(&fakeDevices{device: fullCaps()}, &fakePipe{frames: frames})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devices/1/live.mjpg", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("期望 200，实际 %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "multipart/x-mixed-replace") {
		t.Fatalf("Content-Type 不对: %s", ct)
	}
	body := w.Body.Bytes()
	if !bytes.Contains(body, []byte("--frame")) || !bytes.Contains(body, jpeg) {
		t.Fatalf("响应体缺少分片或帧数据: %q", body)
	}
}

// 回放：缺 start 要 400；没有回放能力要 403；正常时出 multipart。
func TestPlaybackStream(t *testing.T) {
	dev := &fakeDevices{device: fullCaps()}
	frames := make(chan []byte, 1)
	frames <- []byte{0xFF, 0xD8, 0xFF, 0x00, 0xFF, 0xD9}
	close(frames)
	r := streamRouter(dev, &fakePipe{frames: frames})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devices/1/playback.mjpg", nil))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("缺 start 应 400，实际 %d", w.Code)
	}

	d := fullCaps()
	d.Capabilities = domain.CapLive
	dev.device = d
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devices/1/playback.mjpg?start=1700000000", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("无回放能力应 403，实际 %d", w.Code)
	}

	dev.device = fullCaps()
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devices/1/playback.mjpg?start=1700000000", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("期望 200，实际 %d", w.Code)
	}
}

// 云台：能力位/开关关闭时 403；参数越界 400；正常时把 action/speed 传下去。
func TestPTZ(t *testing.T) {
	dev := &fakeDevices{device: fullCaps()}
	pipe := &fakePipe{}
	r := streamRouter(dev, pipe)

	d := fullCaps()
	d.PTZEnabled = false
	dev.device = d
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/devices/1/ptz", strings.NewReader(`{"action":1}`)))
	if w.Code != http.StatusForbidden {
		t.Fatalf("未开云台应 403，实际 %d", w.Code)
	}

	dev.device = fullCaps()
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/devices/1/ptz", strings.NewReader(`{"action":3,"speed":8}`)))
	if w.Code != http.StatusOK {
		t.Fatalf("期望 200，实际 %d", w.Code)
	}
	if pipe.gotAct != 3 || pipe.gotSpeed != 8 {
		t.Fatalf("参数未按预期下发: action=%d speed=%d", pipe.gotAct, pipe.gotSpeed)
	}

	for _, body := range []string{`{"action":99}`, `{"action":1,"speed":9}`, `{"action":1,"speed":-1}`} {
		w = httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/devices/1/ptz", strings.NewReader(body)))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s 应 400，实际 %d", body, w.Code)
		}
	}
}

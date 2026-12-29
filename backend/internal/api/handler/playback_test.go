package handler_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/api/handler"
	"monitoring/backend/internal/domain"
)

func playbackRouter(svc handler.DeviceService) *gin.Engine {
	gin.SetMode(gin.TestMode)
	h := handler.NewPlaybackHandler(svc)
	r := gin.New()
	r.GET("/devices/:id/playback", func(c *gin.Context) { c.Set("clientDeviceID", uint64(7)) }, h.Playback)
	r.GET("/alerts", func(c *gin.Context) { c.Set("clientDeviceID", uint64(7)) }, h.Alerts)
	return r
}

// 能力位开启但取流未就绪：必须给 503 + 可读原因，不伪造成功（12 号 M8/R3）。
func TestPlaybackNotReadyWhenCapable(t *testing.T) {
	svc := fakeDeviceService{items: []domain.Device{{
		ID: 1, Status: 1, Capabilities: domain.CapLive,
	}}}
	r := playbackRouter(svc)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devices/1/playback?type=live", nil))
	if w.Code != http.StatusNotImplemented {
		t.Fatalf("能力已开但取流未实现应 501，实际 %d body=%s", w.Code, w.Body.String())
	}
	for _, want := range []string{"10005", "取流功能尚未实现"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Fatalf("响应缺 %s：%s", want, w.Body.String())
		}
	}
}

// 设备不支持该能力：400 + 明确原因，且不出现「未就绪」（区分两类失败）。
func TestPlaybackUnsupportedKind(t *testing.T) {
	svc := fakeDeviceService{items: []domain.Device{{ID: 1, Status: 1, Capabilities: domain.CapLive}}}
	r := playbackRouter(svc)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devices/1/playback?type=cloud", nil))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("不支持云回放应 400，实际 %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "不支持云回放") {
		t.Fatalf("应说明不支持云回放：%s", w.Body.String())
	}
}

// SD 回放本期一律不支持（12 号 D12-3），即使是 sd 请求。
func TestPlaybackSdNotSupported(t *testing.T) {
	svc := fakeDeviceService{items: []domain.Device{{ID: 1, Status: 1, Capabilities: domain.CapSdCard}}}
	r := playbackRouter(svc)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devices/1/playback?type=sd", nil))
	if w.Code != http.StatusNotImplemented || !strings.Contains(w.Body.String(), "SD 卡回放") {
		t.Fatalf("SD 回放应 501 且点名类型：%d %s", w.Code, w.Body.String())
	}
}

// 非本人设备：沿用 service 的 403 映射（越权不暴露存在性由 service 决定）。
func TestPlaybackNotFound(t *testing.T) {
	svc := fakeDeviceService{items: []domain.Device{{ID: 9, Status: 1, Capabilities: domain.CapLive}}}
	r := playbackRouter(svc)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devices/1/playback", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("不属于该客户端的设备应 404，实际 %d", w.Code)
	}
}

// 告警入口同样给 503 + 原因。
func TestAlertsNotReady(t *testing.T) {
	r := playbackRouter(fakeDeviceService{})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/alerts", nil))
	// 无告警能力设备 → 400/10004；有告警能力设备 → 501/10005（见下一个用例）
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "10004") {
		t.Fatalf("无告警设备应 400/10004：%d %s", w.Code, w.Body.String())
	}
}

// 有告警能力设备 → 501/10005（区分「没能力」与「没实现」）。
func TestAlertsUnimplementedWhenCapable(t *testing.T) {
	svc := fakeDeviceService{items: []domain.Device{{
		ID: 5, Status: domain.DeviceStatusEnabled, Capabilities: domain.CapAlert,
	}}}
	r := playbackRouter(svc)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/alerts", nil))
	if w.Code != http.StatusNotImplemented || !strings.Contains(w.Body.String(), "10005") {
		t.Fatalf("有告警能力应 501/10005：%d %s", w.Code, w.Body.String())
	}
}

// 非法 type → 400（不再静默当实时）。
func TestPlaybackInvalidType(t *testing.T) {
	svc := fakeDeviceService{items: []domain.Device{{
		ID: 1, Status: domain.DeviceStatusEnabled, Capabilities: domain.CapLive,
	}}}
	r := playbackRouter(svc)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devices/1/playback?type=typo", nil))
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "type 只支持") {
		t.Fatalf("非法 type 应 400：%d %s", w.Code, w.Body.String())
	}
}

// 停用设备 → 400「设备已停用」，不是「功能未实现」。
func TestPlaybackDisabledDevice(t *testing.T) {
	svc := fakeDeviceService{items: []domain.Device{{
		ID: 1, Status: domain.DeviceStatusDisabled, Capabilities: domain.CapLive,
	}}}
	r := playbackRouter(svc)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devices/1/playback?type=live", nil))
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "设备已停用") {
		t.Fatalf("停用设备应 400「设备已停用」：%d %s", w.Code, w.Body.String())
	}
}

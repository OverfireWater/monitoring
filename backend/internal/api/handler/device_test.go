package handler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/api/handler"
	"monitoring/backend/internal/domain"
)

type fakeDeviceService struct {
	items []domain.Device
	total int64
	err   error
}

func (f fakeDeviceService) List(_ context.Context, q domain.DeviceListQuery) ([]domain.Device, int64, error) {
	return f.items, f.total, f.err
}

func (f fakeDeviceService) HasEnabledCapability(_ context.Context, _ uint64, bit uint32) (bool, error) {
	for _, d := range f.items {
		if d.Status == domain.DeviceStatusEnabled && d.Capabilities&bit != 0 {
			return true, nil
		}
	}
	return false, nil
}

func (f fakeDeviceService) Get(_ context.Context, _, id uint64) (domain.Device, error) {
	if f.err != nil {
		return domain.Device{}, f.err
	}
	for _, item := range f.items {
		if item.ID == id {
			return item, nil
		}
	}
	return domain.Device{}, domain.ErrNotFound
}

func newRouter(svc handler.DeviceService) *gin.Engine {
	gin.SetMode(gin.TestMode)
	h := handler.NewDeviceHandler(svc)
	r := gin.New()
	r.GET("/devices", h.List)
	r.GET("/devices/:id", h.Get)
	return r
}

func device(id uint64) domain.Device {
	seen := time.Date(2026, 12, 23, 18, 0, 0, 0, time.Local)
	return domain.Device{ID: id, Alias: "门口", Status: 1, Capabilities: 3, PTZEnabled: true, LastSeenAt: &seen}
}

// 成功路径：返回字段白名单，且不含 pwd_enc / 品牌 token / 指纹。
func TestListOK(t *testing.T) {
	r := newRouter(fakeDeviceService{items: []domain.Device{device(7)}, total: 1})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devices?page=1&size=20", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("状态码=%d，应 200，body=%s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	for _, banned := range []string{"pwd_enc", "token", "fp_hash", "lastIp"} {
		if strings.Contains(body, banned) {
			t.Fatalf("响应出现禁止字段 %q：%s", banned, body)
		}
	}
	var resp struct {
		Code int `json:"code"`
		Data struct {
			Items []struct {
				ID    uint64 `json:"id"`
				Alias string `json:"alias"`
			} `json:"items"`
			Total int64 `json:"total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("响应不是合法 JSON: %v", err)
	}
	if resp.Code != 0 || resp.Data.Total != 1 || len(resp.Data.Items) != 1 || resp.Data.Items[0].ID != 7 {
		t.Fatalf("响应内容不符: %s", body)
	}
}

// 失败路径 1：参数非法 → 400 + 0xxx 码。
func TestListBadParam(t *testing.T) {
	r := newRouter(fakeDeviceService{})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devices?size=9999", nil))
	assertCode(t, w, http.StatusBadRequest, 100)
}

// 失败路径 2：资源不存在 → 404 + 0xxx 码。
func TestGetNotFound(t *testing.T) {
	r := newRouter(fakeDeviceService{})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devices/99", nil))
	assertCode(t, w, http.StatusNotFound, 104)
}

func assertCode(t *testing.T, w *httptest.ResponseRecorder, status, code int) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("状态码=%d，应 %d，body=%s", w.Code, status, w.Body.String())
	}
	var resp struct {
		Code      int    `json:"code"`
		Message   string `json:"message"`
		RequestID string `json:"requestId"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("响应不是合法 JSON: %v", err)
	}
	if resp.Code != code {
		t.Fatalf("业务码=%d，应 %d，body=%s", resp.Code, code, w.Body.String())
	}
}

// 成功路径：单个设备按白名单字段返回。
func TestGetOK(t *testing.T) {
	r := newRouter(fakeDeviceService{items: []domain.Device{device(7)}, total: 1})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devices/7", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("状态码=%d，应 200，body=%s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "pwd_enc") {
		t.Fatalf("响应出现禁止字段：%s", w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"alias":"门口"`) {
		t.Fatalf("响应缺少 alias：%s", w.Body.String())
	}
}

// 能力矩阵展开（12 号 M1/M2）：位图 + 布尔字段 + 可播类型，SD 本期不出现在列表（D12-3）。
func TestDeviceItemCapabilityMatrix(t *testing.T) {
	svc := fakeDeviceService{items: []domain.Device{{
		ID: 1, Alias: "客厅", Status: 1, ChannelCount: 2,
		Capabilities: domain.CapPlayback | domain.CapAlert | domain.CapPTZ |
			domain.CapCloud | domain.CapSdCard | domain.CapLive,
		PTZEnabled: true,
	}}, total: 1}
	r := newRouter(svc)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devices", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("状态码=%d", w.Code)
	}
	body := w.Body.String()
	for _, want := range []string{
		`"supportsLive":true`, `"supportsPtz":true`, `"supportsCloud":true`,
		`"hasSdCard":true`, `"hasAlert":true`, `"channelCount":2`,
		`"playbackTypes":["live","cloud","alert"]`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("响应缺 %s：%s", want, body)
		}
	}
	if strings.Contains(body, `"sd"`) {
		t.Fatalf("SD 回放本期不应出现在可播类型：%s", body)
	}
}

// 云台总开关关闭时 supportsPtz 必须为 false（12 号 D12-2：能力位 + 后台开关双重判定）。
func TestDeviceItemPTZSwitchOverridesCapability(t *testing.T) {
	svc := fakeDeviceService{items: []domain.Device{{
		ID: 2, Status: 1, Capabilities: domain.CapPTZ | domain.CapLive, PTZEnabled: false,
	}}, total: 1}
	r := newRouter(svc)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devices", nil))
	if !strings.Contains(w.Body.String(), `"supportsPtz":false`) {
		t.Fatalf("后台关云台时应 supportsPtz=false：%s", w.Body.String())
	}
}

// 无任何能力位时：只剩「仅查看」，可播类型为空（12 号 V10 安全默认）。
func TestDeviceItemNoCapability(t *testing.T) {
	svc := fakeDeviceService{items: []domain.Device{{ID: 3, Status: 1, Capabilities: 0}}, total: 1}
	r := newRouter(svc)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devices", nil))
	if !strings.Contains(w.Body.String(), `"playbackTypes":[]`) {
		t.Fatalf("无能力位时 playbackTypes 应为空数组：%s", w.Body.String())
	}
	for _, want := range []string{`"supportsLive":false`, `"supportsPtz":false`} {
		if !strings.Contains(w.Body.String(), want) {
			t.Fatalf("缺 %s", want)
		}
	}
}

// 停用设备（status=0）一律不可播，即使能力位齐全（12 号 N5 / 13 号 M6 的「禁止被看」闸门）。
func TestDeviceItemDisabledNotPlayable(t *testing.T) {
	svc := fakeDeviceService{items: []domain.Device{{
		ID: 4, Status: domain.DeviceStatusDisabled,
		Capabilities: domain.CapLive | domain.CapCloud | domain.CapAlert | domain.CapPTZ, PTZEnabled: true,
	}}, total: 1}
	r := newRouter(svc)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devices", nil))
	body := w.Body.String()
	for _, want := range []string{`"supportsLive":false`, `"supportsPtz":false`, `"playbackTypes":[]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("停用设备应 %s：%s", want, body)
		}
	}
}

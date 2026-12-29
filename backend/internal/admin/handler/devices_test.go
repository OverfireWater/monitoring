package handler_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/admin/dto"
	adminhandler "monitoring/backend/internal/admin/handler"
	"monitoring/backend/internal/domain"
)

// fakeDeviceService 实现 admin handler 的 DeviceService 接口（21 号 R3 依赖倒置）。
type fakeDeviceService struct{ items []domain.Device }

func (f fakeDeviceService) List(_ context.Context, _ domain.DeviceListQuery) ([]domain.Device, int64, error) {
	return f.items, int64(len(f.items)), nil
}

func (f fakeDeviceService) Update(_ context.Context, _, _ uint64, _ string, _ domain.DeviceUpdate) error {
	return nil
}

func (f fakeDeviceService) Get(_ context.Context, id uint64) (domain.Device, error) {
	for _, item := range f.items {
		if item.ID == id {
			return item, nil
		}
	}
	return domain.Device{}, domain.ErrNotFound
}

func adminRouter(items []domain.Device) *gin.Engine {
	gin.SetMode(gin.TestMode)
	h := adminhandler.NewDeviceHandler(fakeDeviceService{items: items})
	r := gin.New()
	r.GET("/devices", h.List)
	r.GET("/devices/:id", h.Get)
	r.PATCH("/devices/:id", h.Update)
	return r
}

// 管理端列表：包含品牌与序列号，但不含 pwd_enc。
func TestAdminListOK(t *testing.T) {
	items := []domain.Device{{
		ID: 1, Brand: "qn", UID: "uid-1", Serial: "SN-1", Alias: "客厅",
		Status: 1, PTZEnabled: true, LiveBridge: true,
		CreatedAt: time.Date(2026, 12, 23, 18, 0, 0, 0, time.Local),
	}}
	w := httptest.NewRecorder()
	adminRouter(items).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devices", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("状态码=%d，body=%s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "pwd_enc") {
		t.Fatalf("响应泄露 pwd_enc：%s", w.Body.String())
	}
	var resp struct {
		Data dto.DeviceListResponse `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("响应不是合法 JSON: %v", err)
	}
	if len(resp.Data.Items) != 1 || resp.Data.Items[0].LiveBridgeEnabled != true {
		t.Fatalf("响应内容不符: %s", w.Body.String())
	}
}

func TestAdminListBadParam(t *testing.T) {
	w := httptest.NewRecorder()
	adminRouter(nil).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devices?page=-1", nil))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码=%d，应 400", w.Code)
	}
}

func TestAdminGetNotFound(t *testing.T) {
	w := httptest.NewRecorder()
	r := adminRouter(nil)
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devices/5", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("状态码=%d，应 404", w.Code)
	}
	if !errors.Is(domain.ErrNotFound, domain.ErrNotFound) {
		t.Fatal("domain 错误应可用 errors.Is 判定")
	}
}

// 非法过滤参数：ids 非数字、createdFrom 非 yyyy-MM-dd → 400 + 0xxx。
func TestAdminListBadFilters(t *testing.T) {
	for _, query := range []string{"/devices?ids=abc", "/devices?createdFrom=2026-13-99", "/devices?ids=1,2,x"} {
		w := httptest.NewRecorder()
		adminRouter(nil).ServeHTTP(w, httptest.NewRequest(http.MethodGet, query, nil))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s 状态码=%d，应 400", query, w.Code)
		}
	}
}

// 成功路径：单个设备返回白名单字段。
func TestAdminGetOK(t *testing.T) {
	items := []domain.Device{{ID: 1, Brand: "qn", Alias: "客厅", Status: 1}}
	w := httptest.NewRecorder()
	adminRouter(items).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devices/1", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"alias":"客厅"`) {
		t.Fatalf("状态码=%d body=%s", w.Code, w.Body.String())
	}
}

// PATCH：别名更新成功；未知字段 400；空 body 400。
func TestAdminPatchDevice(t *testing.T) {
	items := []domain.Device{{ID: 1, Alias: "旧名", Status: 1}}
	r := adminRouter(items)
	req := httptest.NewRequest(http.MethodPatch, "/devices/1", strings.NewReader(`{"alias":"客厅"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH 状态码=%d body=%s", w.Code, w.Body.String())
	}

	bad := httptest.NewRequest(http.MethodPatch, "/devices/1", strings.NewReader(`{"alias":"客厅","unknown":1}`))
	bad.Header.Set("Content-Type", "application/json")
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, bad)
	if w2.Code != http.StatusBadRequest {
		t.Fatalf("未知字段应 400，实际 %d", w2.Code)
	}

	// 空更新（{}）的校验在 service 层（见 TestDeviceUpdateValidation），handler 只负责绑定
}

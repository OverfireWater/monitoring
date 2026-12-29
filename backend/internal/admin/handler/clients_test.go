package handler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/admin/dto"
	adminhandler "monitoring/backend/internal/admin/handler"
	"monitoring/backend/internal/domain"
)

// fakeClientService 实现 admin handler 的 ClientService 接口。
type fakeClientService struct {
	accessItems  []domain.DeviceAccess
	listErr      error
	authorizeErr error
	revokeErr    error
	clientID     uint64
	deviceID     uint64
}

func (f *fakeClientService) List(
	_ context.Context, _ *int8, _, _ int,
) ([]domain.ClientDevice, int64, error) {
	return nil, 0, nil
}

func (f *fakeClientService) Approve(_ context.Context, _, _ uint64, _ string) error { return nil }

func (f *fakeClientService) Disable(_ context.Context, _, _ uint64, _, _ string) error {
	return nil
}

func (f *fakeClientService) Reset(_ context.Context, _, _ uint64, _ string) error { return nil }

func (f *fakeClientService) ListDeviceAccess(
	_ context.Context, clientID uint64,
) ([]domain.DeviceAccess, error) {
	f.clientID = clientID
	return f.accessItems, f.listErr
}

func (f *fakeClientService) AuthorizeDevice(
	_ context.Context, clientID, deviceID, _ uint64, _ string,
) error {
	f.clientID, f.deviceID = clientID, deviceID
	return f.authorizeErr
}

func (f *fakeClientService) RevokeDevice(
	_ context.Context, clientID, deviceID, _ uint64, _ string,
) error {
	f.clientID, f.deviceID = clientID, deviceID
	return f.revokeErr
}

func clientRouter(svc *fakeClientService) *gin.Engine {
	gin.SetMode(gin.TestMode)
	h := adminhandler.NewClientHandler(svc)
	r := gin.New()
	r.GET("/clients/:id/devices", h.ListDeviceAccess)
	r.POST("/clients/:id/devices/:deviceId/authorize", h.AuthorizeDevice)
	r.DELETE("/clients/:id/devices/:deviceId", h.RevokeDevice)
	return r
}

func doClientReq(r *gin.Engine, method, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(method, path, nil))
	return w
}

// 设备授权列表：返回 deviceId/alias/status/authorized/grantedAt。
func TestClientListDeviceAccessOK(t *testing.T) {
	granted := time.Date(2026, 12, 27, 10, 0, 0, 0, time.Local)
	svc := &fakeClientService{accessItems: []domain.DeviceAccess{
		{DeviceID: 10, Alias: "客厅", Status: 1, Authorized: true, GrantedAt: &granted},
		{DeviceID: 11, Alias: "后院", Status: 0, Authorized: false},
	}}
	w := doClientReq(clientRouter(svc), http.MethodGet, "/clients/120/devices")
	if w.Code != http.StatusOK {
		t.Fatalf("状态码=%d body=%s", w.Code, w.Body.String())
	}
	if svc.clientID != 120 {
		t.Fatalf("clientID=%d，应 120", svc.clientID)
	}
	var resp struct {
		Data dto.ClientDeviceAccessResponse `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("响应不是合法 JSON: %v", err)
	}
	if len(resp.Data.Items) != 2 || resp.Data.Items[0].DeviceID != 10 ||
		!resp.Data.Items[0].Authorized || resp.Data.Items[0].GrantedAt == nil ||
		resp.Data.Items[1].Authorized || resp.Data.Items[1].GrantedAt != nil {
		t.Fatalf("响应内容不符: %s", w.Body.String())
	}
}

func TestClientListDeviceAccessErrors(t *testing.T) {
	svc := &fakeClientService{listErr: domain.ErrNotFound}
	if w := doClientReq(clientRouter(svc), http.MethodGet, "/clients/404/devices"); w.Code != http.StatusNotFound {
		t.Fatalf("客户端不存在状态码=%d，应 404", w.Code)
	}
	svc = &fakeClientService{}
	if w := doClientReq(clientRouter(svc), http.MethodGet, "/clients/abc/devices"); w.Code != http.StatusBadRequest {
		t.Fatalf("非法 id 状态码=%d，应 400", w.Code)
	}
}

// 授权/撤销成功返回 200；参数非法 400；冲突 409；不存在 404。
func TestClientAuthorizeAndRevoke(t *testing.T) {
	svc := &fakeClientService{}
	r := clientRouter(svc)
	w := doClientReq(r, http.MethodPost, "/clients/120/devices/10/authorize")
	if w.Code != http.StatusOK || svc.clientID != 120 || svc.deviceID != 10 {
		t.Fatalf("授权状态码=%d client=%d device=%d body=%s", w.Code, svc.clientID, svc.deviceID, w.Body.String())
	}
	w = doClientReq(r, http.MethodDelete, "/clients/120/devices/10")
	if w.Code != http.StatusOK || svc.clientID != 120 || svc.deviceID != 10 {
		t.Fatalf("撤销状态码=%d body=%s", w.Code, w.Body.String())
	}
	if w := doClientReq(r, http.MethodPost, "/clients/120/devices/abc/authorize"); w.Code != http.StatusBadRequest {
		t.Fatalf("非法 deviceId 状态码=%d，应 400", w.Code)
	}
	svc.authorizeErr = domain.ErrConflict
	if w := doClientReq(r, http.MethodPost, "/clients/120/devices/10/authorize"); w.Code != http.StatusConflict {
		t.Fatalf("未放行客户端授权状态码=%d，应 409", w.Code)
	}
	svc.revokeErr = domain.ErrNotFound
	if w := doClientReq(r, http.MethodDelete, "/clients/120/devices/10"); w.Code != http.StatusNotFound {
		t.Fatalf("设备不存在撤销状态码=%d，应 404", w.Code)
	}
}

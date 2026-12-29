package handler_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/api/handler"
	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/httpapi"
)

type fakeCredentialSvc struct {
	device    domain.Device
	pwd       string
	err       error
	gotClient uint64
	gotID     uint64
}

func (f *fakeCredentialSvc) Get(_ context.Context, clientID, id uint64) (domain.Device, string, error) {
	f.gotClient, f.gotID = clientID, id
	if f.err != nil {
		return domain.Device{}, "", f.err
	}
	return f.device, f.pwd, nil
}

type fakeCredentialTicket struct{ clientID uint64 }

func (f fakeCredentialTicket) VerifyTicket(context.Context, string) (uint64, error) {
	return f.clientID, nil
}

func credentialRouter(svc handler.CredentialService) *gin.Engine {
	gin.SetMode(gin.TestMode)
	h := handler.NewCredentialHandler(svc)
	r := gin.New()
	r.GET("/devices/:id/credentials", httpapi.DeviceTicket(fakeCredentialTicket{clientID: 9}), h.Credentials)
	return r
}

func credentialRequest(target string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req.Header.Set("Authorization", "Device test-ticket")
	return req
}

// 无票据 → 401/10001，不调用服务、不回显凭据。
func TestCredentialsNoTicket(t *testing.T) {
	svc := &fakeCredentialSvc{device: domain.Device{UID: "did-test"}, pwd: "device-pass-1"}
	r := credentialRouter(svc)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/devices/7/credentials", nil))
	assertCode(t, w, http.StatusUnauthorized, 10001)
	if svc.gotID != 0 {
		t.Fatalf("无票据不应调用服务，gotID=%d", svc.gotID)
	}
	if strings.Contains(w.Body.String(), "device-pass-1") {
		t.Fatalf("401 响应不应含口令：%s", w.Body.String())
	}
}

// 成功：200 返回 uid/pwd 两个字段，响应头 Cache-Control: no-store。
func TestCredentialsOK(t *testing.T) {
	svc := &fakeCredentialSvc{device: domain.Device{ID: 7, UID: "did-test"}, pwd: "device-pass-1"}
	r := credentialRouter(svc)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, credentialRequest("/devices/7/credentials"))
	if w.Code != http.StatusOK {
		t.Fatalf("状态码=%d，应 200，body=%s", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control=%q，应 no-store", got)
	}
	var resp struct {
		Code int               `json:"code"`
		Data map[string]string `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("响应不是合法 JSON: %v", err)
	}
	if resp.Code != 0 || resp.Data["uid"] != "did-test" || resp.Data["pwd"] != "device-pass-1" {
		t.Fatalf("响应内容不符: %s", w.Body.String())
	}
	if len(resp.Data) != 2 {
		t.Fatalf("data 只应含 uid/pwd 两个字段: %s", w.Body.String())
	}
	if svc.gotClient != 9 || svc.gotID != 7 {
		t.Fatalf("应透传 clientID/id：%d/%d", svc.gotClient, svc.gotID)
	}
}

// 403：禁用 / 无实时能力（领域 ErrForbidden → 403/10003）。
func TestCredentialsForbidden(t *testing.T) {
	svc := &fakeCredentialSvc{err: fmt.Errorf("%w：该设备当前不可实时预览", domain.ErrForbidden)}
	r := credentialRouter(svc)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, credentialRequest("/devices/7/credentials"))
	assertCode(t, w, http.StatusForbidden, 10003)
	if !strings.Contains(w.Body.String(), "不可实时预览") {
		t.Fatalf("403 应带可读文案：%s", w.Body.String())
	}
}

// 404：未授权该设备（仓储归一为 ErrNotFound → 404/104）。
func TestCredentialsNotFound(t *testing.T) {
	svc := &fakeCredentialSvc{err: domain.ErrNotFound}
	r := credentialRouter(svc)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, credentialRequest("/devices/7/credentials"))
	assertCode(t, w, http.StatusNotFound, 104)
}

// 409：设备尚未配置取流凭据（ErrConflict → 409/105）。
func TestCredentialsNotConfigured(t *testing.T) {
	svc := &fakeCredentialSvc{err: fmt.Errorf("%w：该设备尚未配置取流凭据", domain.ErrConflict)}
	r := credentialRouter(svc)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, credentialRequest("/devices/7/credentials"))
	assertCode(t, w, http.StatusConflict, 105)
	if !strings.Contains(w.Body.String(), "尚未配置取流凭据") {
		t.Fatalf("409 应带可读文案：%s", w.Body.String())
	}
}

// 非法 id → 400/100，不调用服务。
func TestCredentialsInvalidID(t *testing.T) {
	svc := &fakeCredentialSvc{}
	r := credentialRouter(svc)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, credentialRequest("/devices/abc/credentials"))
	assertCode(t, w, http.StatusBadRequest, 100)
	if svc.gotID != 0 {
		t.Fatalf("非法 id 不应调用服务，gotID=%d", svc.gotID)
	}
}

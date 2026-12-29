package handler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/api/handler"
	"monitoring/backend/internal/api/service"
	"monitoring/backend/internal/domain"
)

type fakeEnrollService struct {
	enroll service.EnrollResult
	ticket service.TicketResult
	rebind int
	err    error
}

func (f *fakeEnrollService) Enroll(_ context.Context, _ service.EnrollInput) (service.EnrollResult, error) {
	return f.enroll, f.err
}

func (f *fakeEnrollService) Ticket(_ context.Context, _, _ string) (service.TicketResult, error) {
	return f.ticket, f.err
}

func (f *fakeEnrollService) RequestRebind(_ context.Context, _ service.RebindInput) error {
	f.rebind++
	return f.err
}

func enrollRouter(svc handler.EnrollService) *gin.Engine {
	gin.SetMode(gin.TestMode)
	h := handler.NewEnrollHandler(svc)
	r := gin.New()
	r.POST("/enroll", h.Enroll)
	r.POST("/tickets", h.Ticket)
	r.POST("/enroll/rebind", h.Rebind)
	return r
}

const fp64 = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func postJSON(r *gin.Engine, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// 待审核：无票据、给出 6 位设备编号（14 号 M4）。
func TestEnrollPending(t *testing.T) {
	svc := &fakeEnrollService{enroll: service.EnrollResult{
		Status: domain.ClientStatusPending, ClientID: 9,
	}}
	w := postJSON(enrollRouter(svc), "/enroll", `{"fpHash":"`+fp64+`"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("状态码=%d body=%s", w.Code, w.Body.String())
	}
	for _, want := range []string{`"status":"pending"`, `"clientNo":"000009"`} {
		if !strings.Contains(w.Body.String(), want) {
			t.Fatalf("响应缺 %s：%s", want, w.Body.String())
		}
	}
	if strings.Contains(w.Body.String(), `"token"`) {
		t.Fatalf("待审核不应下发票据：%s", w.Body.String())
	}
}

// 已放行：同响应带票据与 expiresIn（14 号 M3 第 2 条）。
func TestEnrollApprovedCarriesTicket(t *testing.T) {
	svc := &fakeEnrollService{enroll: service.EnrollResult{
		Status: domain.ClientStatusApproved, ClientID: 12, Token: "tk-abc", ExpiresIn: 900,
	}}
	w := postJSON(enrollRouter(svc), "/enroll", `{"fpHash":"`+fp64+`"}`)
	for _, want := range []string{`"status":"approved"`, `"token":"tk-abc"`, `"expiresIn":900`} {
		if !strings.Contains(w.Body.String(), want) {
			t.Fatalf("响应缺 %s：%s", want, w.Body.String())
		}
	}
}

// 已禁用：回显原因（14 号 R4）。
func TestEnrollDisabledReason(t *testing.T) {
	svc := &fakeEnrollService{enroll: service.EnrollResult{
		Status: domain.ClientStatusDisabled, DisabledReason: "违规", ClientID: 3,
	}}
	w := postJSON(enrollRouter(svc), "/enroll", `{"fpHash":"`+fp64+`"}`)
	if !strings.Contains(w.Body.String(), `"reason":"违规"`) {
		t.Fatalf("响应缺禁用原因：%s", w.Body.String())
	}
}

// 指纹格式非法 → 400（不落库）。
func TestEnrollInvalidFingerprint(t *testing.T) {
	w := postJSON(enrollRouter(&fakeEnrollService{}), "/enroll", `{"fpHash":"zz"}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("非法指纹应 400，实际 %d", w.Code)
	}
}

// 待审核取票 → 403 且码 10003。
func TestTicketPendingForbidden(t *testing.T) {
	svc := &fakeEnrollService{ticket: service.TicketResult{Status: domain.ClientStatusPending}, err: domain.ErrForbidden}
	w := postJSON(enrollRouter(svc), "/tickets", `{"fpHash":"`+fp64+`"}`)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "10003") {
		t.Fatalf("状态码=%d body=%s（应 403/10003）", w.Code, w.Body.String())
	}
}

// 续期链超 7 天 → 403 提示重新注册（14 号 M3）。
func TestTicketChainLimit(t *testing.T) {
	svc := &fakeEnrollService{ticket: service.TicketResult{
		Status: domain.ClientStatusApproved, NeedsReenroll: true,
	}}
	w := postJSON(enrollRouter(svc), "/tickets", `{"fpHash":"`+fp64+`"}`)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "重新注册") {
		t.Fatalf("状态码=%d body=%s", w.Code, w.Body.String())
	}
}

// 正常取票 → 200 含 token/expiresIn。
func TestTicketOK(t *testing.T) {
	svc := &fakeEnrollService{ticket: service.TicketResult{
		Token: "tk-1", ExpiresIn: 900, Status: domain.ClientStatusApproved,
	}}
	w := postJSON(enrollRouter(svc), "/tickets", `{"fpHash":"`+fp64+`"}`)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"token":"tk-1"`) {
		t.Fatalf("状态码=%d body=%s", w.Code, w.Body.String())
	}
}

// 换绑申请：非法码 400，合法码 200 且调用一次（14 号 M7）。
func TestRebind(t *testing.T) {
	svc := &fakeEnrollService{}
	r := enrollRouter(svc)
	if w := postJSON(r, "/enroll/rebind", `{"fpHash":"`+fp64+`","code":"12"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("非法码应 400，实际 %d", w.Code)
	}
	if w := postJSON(r, "/enroll/rebind", `{"fpHash":"`+fp64+`","code":"123456"}`); w.Code != http.StatusOK {
		t.Fatalf("合法码应 200，实际 %d body=%s", w.Code, w.Body.String())
	}
	if svc.rebind != 1 {
		t.Fatalf("RequestRebind 调用次数=%d（应 1）", svc.rebind)
	}
}

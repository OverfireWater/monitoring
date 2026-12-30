package handler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/admin/handler"
	"monitoring/backend/internal/admin/service"
	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/httpapi"
)

type fakeSession struct{}

func (fakeSession) Login(_ context.Context, username, pwd, _, _ string) (service.LoginResult, error) {
	if username != "admin" || pwd != "correct-horse" {
		return service.LoginResult{}, domain.ErrForbidden
	}
	return service.LoginResult{
		Token: "tok-1", CSRFToken: "csrf-1",
		Admin:     domain.Admin{ID: 1, Username: "admin", DisplayName: "超管"},
		ExpiresAt: time.Now().Add(12 * time.Hour),
	}, nil
}

func (fakeSession) Logout(context.Context, uint64, string, string) error { return nil }

func (fakeSession) Me(_ context.Context, id uint64) (domain.Admin, error) {
	return domain.Admin{ID: id, Username: "admin"}, nil
}

func (fakeSession) UpdateProfile(_ context.Context, id uint64, displayName, _ string) (domain.Admin, error) {
	return domain.Admin{ID: id, Username: "admin", DisplayName: displayName}, nil
}

func (fakeSession) ChangePassword(context.Context, uint64, string, string, string, string) error {
	return nil
}

func sessionRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	h := handler.NewSessionHandler(fakeSession{}, false)
	r := gin.New()
	r.POST("/sessions", h.Login)
	r.POST("/sessions/logout", h.Logout)
	r.GET("/me", func(c *gin.Context) { c.Set("adminID", uint64(1)) }, h.Me)
	return r
}

func TestLoginSetsCookies(t *testing.T) {
	body := `{"username":"admin","password":"correct-horse"}`
	req := httptest.NewRequest(http.MethodPost, "/sessions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	sessionRouter().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("状态码=%d body=%s", w.Code, w.Body.String())
	}
	cookies := w.Result().Cookies()
	var adminCookie, csrfCookie *http.Cookie
	for _, c := range cookies {
		switch c.Name {
		case httpapi.AdminCookieName:
			adminCookie = c
		case httpapi.CSRFCookieName:
			csrfCookie = c
		}
	}
	if adminCookie == nil || adminCookie.Value != "tok-1" || !adminCookie.HttpOnly {
		t.Fatalf("mn_admin Cookie 不符: %+v", adminCookie)
	}
	if csrfCookie == nil || csrfCookie.Value != "csrf-1" || csrfCookie.HttpOnly {
		t.Fatalf("mn_csrf Cookie 应可被 JS 读取: %+v", csrfCookie)
	}
}

func TestLoginWrongPassword(t *testing.T) {
	body := `{"username":"admin","password":"wrong-password"}`
	req := httptest.NewRequest(http.MethodPost, "/sessions", strings.NewReader(body))
	w := httptest.NewRecorder()
	sessionRouter().ServeHTTP(w, req)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"code":20001`) {
		t.Fatalf("状态码=%d body=%s，应 403/20001", w.Code, w.Body.String())
	}
}

func TestLoginRejectsUnknownField(t *testing.T) {
	body := `{"username":"admin","password":"correct-horse","isAdmin":true}`
	req := httptest.NewRequest(http.MethodPost, "/sessions", strings.NewReader(body))
	w := httptest.NewRecorder()
	sessionRouter().ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("未知字段应 400，实际 %d", w.Code)
	}
}

func TestMe(t *testing.T) {
	w := httptest.NewRecorder()
	sessionRouter().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/me", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"username":"admin"`) {
		t.Fatalf("状态码=%d body=%s", w.Code, w.Body.String())
	}
}

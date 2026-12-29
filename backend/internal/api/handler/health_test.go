package handler_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/api/handler"
)

type fakeHealth struct{ err error }

func (f fakeHealth) Check(_ context.Context) error { return f.err }

func healthRouter(svc handler.HealthService) *gin.Engine {
	gin.SetMode(gin.TestMode)
	h := handler.NewHealthHandler(svc)
	r := gin.New()
	r.GET("/health", h.Check)
	r.GET("/healthz", h.Checkz)
	r.GET("/ping", handler.Ping)
	return r
}

func TestHealthOK(t *testing.T) {
	w := httptest.NewRecorder()
	healthRouter(fakeHealth{}).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/health", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"db":"ok"`) {
		t.Fatalf("状态码=%d body=%s", w.Code, w.Body.String())
	}
}

func TestHealthDown(t *testing.T) {
	w := httptest.NewRecorder()
	healthRouter(fakeHealth{err: errors.New("db down")}).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/health", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("状态码=%d，应 503", w.Code)
	}
	var resp struct {
		Code int `json:"code"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || resp.Code != 102 {
		t.Fatalf("业务码=%d err=%v，应 102", resp.Code, err)
	}
}

func TestHealthz(t *testing.T) {
	w := httptest.NewRecorder()
	healthRouter(fakeHealth{}).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"ok":true`) {
		t.Fatalf("状态码=%d body=%s", w.Code, w.Body.String())
	}
	w2 := httptest.NewRecorder()
	healthRouter(fakeHealth{err: errors.New("down")}).ServeHTTP(w2, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if w2.Code != http.StatusServiceUnavailable || !strings.Contains(w2.Body.String(), `"ok":false`) {
		t.Fatalf("状态码=%d body=%s", w2.Code, w2.Body.String())
	}
}

func TestPing(t *testing.T) {
	w := httptest.NewRecorder()
	healthRouter(fakeHealth{}).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ping", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"pong":true`) {
		t.Fatalf("状态码=%d body=%s", w.Code, w.Body.String())
	}
}

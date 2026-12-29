package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/httpapi"
)

// ErrNotImplemented 必须映射成 501/10005，不能被 default 分支伪装成 500（review-12c N3）。
func TestFromErrorNotImplemented(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	httpapi.FromError(c, httpapi.ScopeClient, domain.ErrNotImplemented)
	if w.Code != http.StatusNotImplemented {
		t.Fatalf("状态码应为 501，实际 %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "10005") {
		t.Fatalf("业务码应为 10005：%s", w.Body.String())
	}
}

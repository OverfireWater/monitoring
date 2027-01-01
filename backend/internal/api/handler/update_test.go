package handler_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/api/handler"
)

type fakeUpdate struct {
	releases []byte
	state    string
	err      error
	gotPage  int
	gotPer   int
	gotID    int64
}

func (f *fakeUpdate) RepoAllowed(owner, repo string) bool {
	return owner == "kz_y" && repo == "monitoring-releases"
}

func (f *fakeUpdate) Releases(_ context.Context, page, perPage int) ([]byte, string, error) {
	f.gotPage, f.gotPer = page, perPage
	return f.releases, f.state, f.err
}

func (f *fakeUpdate) AttachFiles(_ context.Context, id int64) ([]byte, string, error) {
	f.gotID = id
	return f.releases, f.state, f.err
}

func updateRouter(svc handler.UpdateServicePort) *gin.Engine {
	gin.SetMode(gin.TestMode)
	h := handler.NewUpdateHandler(svc)
	r := gin.New()
	r.GET("/gitee/repos/:owner/:repo/releases", h.Releases)
	r.GET("/gitee/repos/:owner/:repo/releases/:id/attach_files", h.AttachFiles)
	return r
}

func TestUpdateReleasesOK(t *testing.T) {
	svc := &fakeUpdate{releases: []byte(`[{"tag_name":"v1.0.9"}]`), state: "miss"}
	w := httptest.NewRecorder()
	updateRouter(svc).ServeHTTP(w,
		httptest.NewRequest(http.MethodGet, "/gitee/repos/kz_y/monitoring-releases/releases?page=1&per_page=20", nil))
	if w.Code != http.StatusOK || w.Header().Get("X-Update-Cache") != "miss" {
		t.Fatalf("状态码=%d cache=%s body=%s", w.Code, w.Header().Get("X-Update-Cache"), w.Body.String())
	}
	if svc.gotPage != 1 || svc.gotPer != 20 {
		t.Fatalf("分页参数错误: page=%d per=%d", svc.gotPage, svc.gotPer)
	}
}

func TestUpdateReleasesDefaults(t *testing.T) {
	svc := &fakeUpdate{releases: []byte(`[]`), state: "hit"}
	w := httptest.NewRecorder()
	updateRouter(svc).ServeHTTP(w,
		httptest.NewRequest(http.MethodGet, "/gitee/repos/kz_y/monitoring-releases/releases", nil))
	if w.Code != http.StatusOK || svc.gotPage != 1 || svc.gotPer != 20 {
		t.Fatalf("默认分页错误: code=%d page=%d per=%d", w.Code, svc.gotPage, svc.gotPer)
	}
}

func TestUpdateReleasesRejectsBadRepoAndParams(t *testing.T) {
	svc := &fakeUpdate{releases: []byte(`[]`), state: "miss"}
	r := updateRouter(svc)
	cases := []string{
		"/gitee/repos/other/repo/releases",
		"/gitee/repos/kz_y/monitoring-releases/releases?page=0",
		"/gitee/repos/kz_y/monitoring-releases/releases?per_page=51",
		"/gitee/repos/kz_y/monitoring-releases/releases?page=abc",
	}
	for _, path := range cases {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusNotFound && w.Code != http.StatusBadRequest {
			t.Fatalf("%s 状态码=%d，应 400/404", path, w.Code)
		}
	}
}

func TestUpdateReleasesUpstreamError(t *testing.T) {
	svc := &fakeUpdate{err: errors.New("upstream down")}
	w := httptest.NewRecorder()
	updateRouter(svc).ServeHTTP(w,
		httptest.NewRequest(http.MethodGet, "/gitee/repos/kz_y/monitoring-releases/releases", nil))
	if w.Code != http.StatusBadGateway {
		t.Fatalf("状态码=%d，应 502", w.Code)
	}
}

func TestUpdateAttachFiles(t *testing.T) {
	svc := &fakeUpdate{releases: []byte(`[{"name":"a.apk"}]`), state: "hit"}
	r := updateRouter(svc)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet,
		"/gitee/repos/kz_y/monitoring-releases/releases/123/attach_files", nil))
	if w.Code != http.StatusOK || svc.gotID != 123 {
		t.Fatalf("code=%d id=%d", w.Code, svc.gotID)
	}
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, httptest.NewRequest(http.MethodGet,
		"/gitee/repos/kz_y/monitoring-releases/releases/abc/attach_files", nil))
	if w2.Code != http.StatusBadRequest {
		t.Fatalf("非法 id 状态码=%d，应 400", w2.Code)
	}
}

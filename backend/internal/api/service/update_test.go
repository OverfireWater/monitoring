package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestUpdateReleasesCachesAndAddsToken(t *testing.T) {
	var calls int32
	var gotToken, gotPage, gotPerPage string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		gotToken = r.URL.Query().Get("access_token")
		gotPage = r.URL.Query().Get("page")
		gotPerPage = r.URL.Query().Get("per_page")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"tag_name":"v1.0.9"}]`))
	}))
	defer upstream.Close()

	svc := NewUpdateService(upstream.URL, "tok-123", "kz_y/monitoring-releases")
	body1, state1, err := svc.Releases(context.Background(), 1, 20)
	if err != nil || state1 != "miss" || !strings.Contains(string(body1), "v1.0.9") {
		t.Fatalf("首次请求失败: state=%s err=%v body=%s", state1, err, body1)
	}
	body2, state2, err := svc.Releases(context.Background(), 1, 20)
	if err != nil || state2 != "hit" || string(body2) != string(body1) {
		t.Fatalf("缓存命中失败: state=%s err=%v", state2, err)
	}
	if calls != 1 {
		t.Fatalf("上游调用次数=%d，应 1（缓存命中不应再请求）", calls)
	}
	if gotToken != "tok-123" || gotPage != "1" || gotPerPage != "20" {
		t.Fatalf("上游参数错误: token=%q page=%q per_page=%q", gotToken, gotPage, gotPerPage)
	}
}

func TestUpdateReleasesStaleOnUpstreamFailure(t *testing.T) {
	var fail int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.LoadInt32(&fail) == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`[{"tag_name":"v1.0.9"}]`))
	}))
	defer upstream.Close()

	svc := NewUpdateService(upstream.URL, "tok", "kz_y/monitoring-releases")
	now := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }
	if _, _, err := svc.Releases(context.Background(), 1, 20); err != nil {
		t.Fatalf("预热缓存失败: %v", err)
	}
	atomic.StoreInt32(&fail, 1)
	now = now.Add(UpdateCacheTTL + time.Minute)
	body, state, err := svc.Releases(context.Background(), 1, 20)
	if err != nil || state != "stale" || !strings.Contains(string(body), "v1.0.9") {
		t.Fatalf("过期缓存兜底失败: state=%s err=%v body=%s", state, err, body)
	}
}

func TestUpdateReleasesNoCacheUpstreamFailure(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer upstream.Close()
	svc := NewUpdateService(upstream.URL, "tok", "kz_y/monitoring-releases")
	if _, state, err := svc.Releases(context.Background(), 1, 20); err == nil || state != "miss" {
		t.Fatalf("上游失败且无缓存应报错: state=%s err=%v", state, err)
	}
}

func TestUpdateRepoAllowed(t *testing.T) {
	svc := NewUpdateService("http://example.invalid", "tok", "kz_y/monitoring-releases")
	if !svc.RepoAllowed("kz_y", "monitoring-releases") {
		t.Fatal("配置的发布仓应放行")
	}
	if svc.RepoAllowed("other", "repo") {
		t.Fatal("非配置发布仓应拒绝")
	}
}

func TestUpdateAttachFiles(t *testing.T) {
	var path string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_, _ = w.Write([]byte(`[{"name":"monitoring-1.0.9.apk"}]`))
	}))
	defer upstream.Close()
	svc := NewUpdateService(upstream.URL, "tok", "kz_y/monitoring-releases")
	body, _, err := svc.AttachFiles(context.Background(), 123)
	if err != nil || !strings.Contains(string(body), "monitoring-1.0.9.apk") {
		t.Fatalf("附件查询失败: err=%v body=%s", err, body)
	}
	if path != "/repos/kz_y/monitoring-releases/releases/123/attach_files" {
		t.Fatalf("上游路径错误: %s", path)
	}
}

func TestUpdateErrorDoesNotLeakToken(t *testing.T) {
	svc := NewUpdateService("http://127.0.0.1:1", "super-secret-token", "kz_y/monitoring-releases")
	_, _, err := svc.Releases(context.Background(), 1, 20)
	if err == nil {
		t.Fatal("连接失败应返回错误")
	}
	if strings.Contains(err.Error(), "super-secret-token") {
		t.Fatalf("错误信息泄露 token: %v", err)
	}
}

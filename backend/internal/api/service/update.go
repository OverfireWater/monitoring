package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	// UpdateCacheTTL 更新检查代理的默认缓存时长：客户端高频轮询不会穿透到 Gitee。
	UpdateCacheTTL = 5 * time.Minute
	updateMaxBody  = 2 << 20 // 2 MiB：Release 列表/附件 JSON 足够，防止异常大响应
)

// UpdateService 代理 Gitee 发布仓查询：服务端带 token 并做短时缓存。
type UpdateService struct {
	baseURL string
	token   string
	repo    string
	client  *http.Client
	now     func() time.Time
	ttl     time.Duration

	mu    sync.Mutex
	cache map[string]updateCacheEntry
}

type updateCacheEntry struct {
	body []byte
	at   time.Time
}

// NewUpdateService 构造更新检查代理；token 为空时仍可匿名请求（仅开发/测试用）。
func NewUpdateService(baseURL, token, repo string) *UpdateService {
	return &UpdateService{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		token:   strings.TrimSpace(token),
		repo:    strings.TrimSpace(repo),
		client:  &http.Client{Timeout: 10 * time.Second},
		now:     time.Now,
		ttl:     UpdateCacheTTL,
		cache:   map[string]updateCacheEntry{},
	}
}

// RepoAllowed 只允许代理配置的发布仓，避免成为开放代理。
func (s *UpdateService) RepoAllowed(owner, repo string) bool {
	return s.repo != "" && owner+"/"+repo == s.repo
}

// Releases 取发布仓 Release 列表（透传 Gitee JSON），返回响应体与缓存状态。
func (s *UpdateService) Releases(ctx context.Context, page, perPage int) ([]byte, string, error) {
	key := fmt.Sprintf("releases:%d:%d", page, perPage)
	q := url.Values{}
	q.Set("page", fmt.Sprint(page))
	q.Set("per_page", fmt.Sprint(perPage))
	return s.fetchCached(ctx, key, "/repos/"+s.repo+"/releases", q)
}

// AttachFiles 取 Release 附件列表（客户端 assets 缺失时的兜底路径）。
func (s *UpdateService) AttachFiles(ctx context.Context, id int64) ([]byte, string, error) {
	key := fmt.Sprintf("attach:%d", id)
	return s.fetchCached(ctx, key, fmt.Sprintf("/repos/%s/releases/%d/attach_files", s.repo, id), nil)
}

func (s *UpdateService) fetchCached(ctx context.Context, key, path string, q url.Values) ([]byte, string, error) {
	now := s.now()
	s.mu.Lock()
	entry, ok := s.cache[key]
	s.mu.Unlock()
	if ok && now.Sub(entry.at) < s.ttl {
		return cloneBytes(entry.body), "hit", nil
	}
	body, err := s.fetch(ctx, path, q)
	if err != nil {
		if ok {
			// 上游暂不可用时返回过期缓存，保证客户端仍能发现已发布的版本。
			return cloneBytes(entry.body), "stale", nil
		}
		return nil, "miss", err
	}
	s.mu.Lock()
	s.cache[key] = updateCacheEntry{body: body, at: now}
	s.mu.Unlock()
	return cloneBytes(body), "miss", nil
}

func (s *UpdateService) fetch(ctx context.Context, path string, q url.Values) ([]byte, error) {
	target, err := s.targetURL(path, q)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, errors.New("构造 Gitee 请求失败")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "monitoring-update-proxy")
	resp, err := s.client.Do(req)
	if err != nil {
		// 不透传 *url.Error：其字符串包含带 access_token 的完整 URL。
		return nil, errors.New("Gitee 上游请求失败")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Gitee 上游返回 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, updateMaxBody+1))
	if err != nil {
		return nil, errors.New("读取 Gitee 响应失败")
	}
	if len(body) > updateMaxBody {
		return nil, errors.New("Gitee 响应过大")
	}
	return body, nil
}

func (s *UpdateService) targetURL(path string, q url.Values) (string, error) {
	if s.baseURL == "" {
		return "", errors.New("GITEE_API_BASE 未配置")
	}
	u, err := url.Parse(s.baseURL + path)
	if err != nil {
		return "", errors.New("GITEE_API_BASE 非法")
	}
	query := url.Values{}
	for k, vals := range q {
		for _, v := range vals {
			query.Add(k, v)
		}
	}
	if s.token != "" {
		query.Set("access_token", s.token)
	}
	u.RawQuery = query.Encode()
	return u.String(), nil
}

func cloneBytes(src []byte) []byte {
	out := make([]byte, len(src))
	copy(out, src)
	return out
}

// Package settings 读取 settings 表并提供 60 秒缓存（15 号 M2 流程 6：设置改动 60 秒内生效）。
package settings

import (
	"context"
	"strconv"
	"sync"
	"time"

	"monitoring/backend/internal/domain"
)

// Store 设置读取端口（由 repo.SettingRepo 实现）。
type Store interface {
	List(ctx context.Context) ([]domain.Setting, error)
}

// Service 设置缓存读取器。
type Service struct {
	store Store
	ttl   time.Duration

	mu     sync.Mutex
	cached map[string]string
	at     time.Time
}

// NewService 构造设置读取器；ttl 为缓存时长（默认 60 秒）。
func NewService(store Store) *Service {
	return &Service{store: store, ttl: time.Minute}
}

func (s *Service) load(ctx context.Context) (map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cached != nil && time.Since(s.at) < s.ttl {
		return s.cached, nil
	}
	rows, err := s.store.List(ctx)
	if err != nil {
		return nil, err
	}
	values := make(map[string]string, len(rows))
	for _, row := range rows {
		values[row.Key] = row.Value
	}
	s.cached, s.at = values, time.Now()
	return values, nil
}

// Get 取单个设置值（未配置返回空串）。
func (s *Service) Get(ctx context.Context, key string) (string, error) {
	values, err := s.load(ctx)
	if err != nil {
		return "", err
	}
	return values[key], nil
}

// TicketTTL 票据有效期（秒 → Duration），不合法时回落默认值。
func (s *Service) TicketTTL(ctx context.Context) (time.Duration, error) {
	v, err := s.Get(ctx, domain.SettingTicketTTL)
	if err != nil {
		return 0, err
	}
	sec, err := strconv.Atoi(v)
	if err != nil || sec < domain.MinTicketTTLSeconds || sec > domain.MaxTicketTTLSeconds {
		sec = domain.DefaultTicketTTLSeconds
	}
	return time.Duration(sec) * time.Second, nil
}

// Invalidate 清缓存（本进程写入设置后调用；多实例部署时等 60 秒自然过期）。
func (s *Service) Invalidate() {
	s.mu.Lock()
	s.cached = nil
	s.mu.Unlock()
}

// LiveSettings 解析实时取流相关设置（26 号 M3/M4）；缺省或非法值回落默认。
func (s *Service) LiveSettings(ctx context.Context) (domain.LiveSettings, error) {
	out := domain.DefaultLiveSettings()
	keys := []struct {
		key      string
		dst      func(domain.LiveSettings, int) domain.LiveSettings
		min, max int
	}{
		{domain.SettingLiveMaxConcurrent, func(v domain.LiveSettings, n int) domain.LiveSettings {
			v.MaxConcurrent = n
			return v
		}, 1, 8},
		{domain.SettingLiveSessionMaxMin, func(v domain.LiveSettings, n int) domain.LiveSettings {
			v.SessionMaxMin = n
			return v
		}, 1, 1440},
		{domain.SettingLiveMonthlyGB, func(v domain.LiveSettings, n int) domain.LiveSettings {
			v.MonthlyBudgetGB = n
			return v
		}, 1, 100000},
	}
	for _, k := range keys {
		v, err := s.Get(ctx, k.key)
		if err != nil {
			return out, err
		}
		if n, err := strconv.Atoi(v); err == nil && n >= k.min && n <= k.max {
			out = k.dst(out, n)
		}
	}
	if v, err := s.Get(ctx, domain.SettingLiveDefaultProfile); err != nil {
		return out, err
	} else if v == "sub" || v == "main" {
		out.DefaultProfile = v
	}
	return out, nil
}

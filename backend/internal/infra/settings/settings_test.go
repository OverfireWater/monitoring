package settings_test

import (
	"context"
	"testing"
	"time"

	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/infra/settings"
)

type fakeStore struct {
	values map[string]string
	calls  int
}

func (f *fakeStore) List(context.Context) ([]domain.Setting, error) {
	f.calls++
	out := make([]domain.Setting, 0, len(f.values))
	for k, v := range f.values {
		out = append(out, domain.Setting{Key: k, Value: v})
	}
	return out, nil
}

func TestTicketTTLAndCache(t *testing.T) {
	store := &fakeStore{values: map[string]string{domain.SettingTicketTTL: "1200"}}
	svc := settings.NewService(store)
	ttl, err := svc.TicketTTL(context.Background())
	if err != nil || ttl != 1200*time.Second {
		t.Fatalf("ttl=%v err=%v", ttl, err)
	}
	// 第二次命中缓存（不再查库）
	if _, err := svc.TicketTTL(context.Background()); err != nil {
		t.Fatalf("第二次读取失败: %v", err)
	}
	if store.calls != 1 {
		t.Fatalf("应只查库 1 次（60s 缓存），实际 %d", store.calls)
	}
	// 改库 + Invalidate → 读到新值
	store.values[domain.SettingTicketTTL] = "600"
	svc.Invalidate()
	ttl2, err := svc.TicketTTL(context.Background())
	if err != nil || ttl2 != 600*time.Second || store.calls != 2 {
		t.Fatalf("失效后 ttl=%v calls=%d err=%v", ttl2, store.calls, err)
	}
}

func TestTicketTTLFallback(t *testing.T) {
	for _, raw := range []string{"", "abc", "10", "31536001"} {
		svc := settings.NewService(&fakeStore{values: map[string]string{domain.SettingTicketTTL: raw}})
		ttl, err := svc.TicketTTL(context.Background())
		if err != nil || ttl != time.Duration(domain.DefaultTicketTTLSeconds)*time.Second {
			t.Fatalf("非法值 %q 应回落默认值，实际 %v err=%v", raw, ttl, err)
		}
	}
}

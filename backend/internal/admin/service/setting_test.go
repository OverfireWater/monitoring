package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	adminservice "monitoring/backend/internal/admin/service"
	"monitoring/backend/internal/domain"
)

type fakeSettingStore struct {
	values map[string]string
	upsert int
}

func (f *fakeSettingStore) List(_ context.Context) ([]domain.Setting, error) {
	out := make([]domain.Setting, 0, len(f.values))
	for k, v := range f.values {
		out = append(out, domain.Setting{Key: k, Value: v, UpdatedAt: time.Now()})
	}
	return out, nil
}

func (f *fakeSettingStore) UpsertMany(_ context.Context, values map[string]string, _ uint64, _ time.Time) error {
	for k, v := range values {
		f.values[k] = v
	}
	f.upsert++
	return nil
}

type fakeInvalidator struct{ n int }

func (f *fakeInvalidator) Invalidate() { f.n++ }

func TestSettingUpdateValid(t *testing.T) {
	store, audit, cache := &fakeSettingStore{values: map[string]string{}}, &fakeAudit{}, &fakeInvalidator{}
	svc := adminservice.NewSettingService(store, &fakeTx{}, audit, cache)
	err := svc.Update(context.Background(), map[string]string{
		domain.SettingTicketTTL:      "1800",
		domain.SettingAuditRetention: "90",
		domain.SettingEnrollMode:     "review",
		domain.SettingAdminLoginRate: "10/600",
	}, 1, "127.0.0.1")
	if err != nil {
		t.Fatalf("更新失败: %v", err)
	}
	if store.upsert != 1 || cache.n != 1 || store.values[domain.SettingTicketTTL] != "1800" {
		t.Fatalf("写入/缓存不符: upsert=%d cache=%d values=%v", store.upsert, cache.n, store.values)
	}
	if len(audit.events) != 1 || audit.events[0].Action != "setting.update" {
		t.Fatalf("审计不符: %+v", audit.events)
	}
}

// 8 个键一起保存时，审计 target_id 必须仍在 VARCHAR(64) 内，键列表进 detail（2026-12-25 修复）。
func TestSettingUpdateAuditTargetWithinColumn(t *testing.T) {
	store, audit := &fakeSettingStore{values: map[string]string{}}, &fakeAudit{}
	svc := adminservice.NewSettingService(store, &fakeTx{}, audit, nil)
	values := map[string]string{
		domain.SettingAdminLoginRate:     "10/600",
		domain.SettingAuditRetention:     "180",
		domain.SettingEnrollMode:         "review",
		domain.SettingTicketTTL:          "900",
		domain.SettingLiveDefaultProfile: "sub",
		domain.SettingLiveMaxConcurrent:  "1",
		domain.SettingLiveMonthlyGB:      "500",
		domain.SettingLiveSessionMaxMin:  "30",
	}
	if err := svc.Update(context.Background(), values, 1, "127.0.0.1"); err != nil {
		t.Fatalf("更新失败: %v", err)
	}
	if len(audit.events) != 1 {
		t.Fatalf("审计条数: %d", len(audit.events))
	}
	ev := audit.events[0]
	if ev.TargetType != "setting" || ev.TargetID != "settings" {
		t.Fatalf("审计目标不符: %+v", ev)
	}
	if len(ev.TargetID) > 64 {
		t.Fatalf("target_id 超长: %d", len(ev.TargetID))
	}
	for k := range values {
		if !strings.Contains(ev.Detail, k) {
			t.Fatalf("detail 缺键 %s: %s", k, ev.Detail)
		}
	}
}

func TestSettingUpdateValidation(t *testing.T) {
	svc := adminservice.NewSettingService(&fakeSettingStore{values: map[string]string{}}, &fakeTx{}, nil, nil)
	bad := []map[string]string{
		{"unknown.key": "1"},
		{domain.SettingEnrollMode: "auto-all"},
		{domain.SettingTicketTTL: "10"},
		{domain.SettingTicketTTL: "31536001"},
		{domain.SettingTicketTTL: "abc"},
		{domain.SettingAdminLoginRate: "10"},
		{domain.SettingAdminLoginRate: "0/600"},
		{domain.SettingAuditRetention: "1"},
		{},
	}
	for i, values := range bad {
		if err := svc.Update(context.Background(), values, 1, "ip"); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("第 %d 组非法设置 err=%v，应 ErrValidation", i, err)
		}
	}
}

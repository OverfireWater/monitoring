package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	apiservice "monitoring/backend/internal/api/service"
	"monitoring/backend/internal/domain"
)

func TestTicketOnlyApproved(t *testing.T) {
	store := &fakeEnrollStore{items: map[string]domain.ClientDevice{
		testFP: {ID: 7, FPHash: testFP, Status: domain.ClientStatusPending},
	}}
	svc := apiservice.NewEnrollService(store)
	res, err := svc.Ticket(context.Background(), testFP, "1.2.3.4")
	if !errors.Is(err, domain.ErrForbidden) || res.Status != domain.ClientStatusPending {
		t.Fatalf("待审核取票 res=%+v err=%v，应 ErrForbidden+pending", res, err)
	}
	if store.sessions != 0 {
		t.Fatalf("待审核不应签发会话")
	}

	store.items[testFP] = domain.ClientDevice{ID: 7, FPHash: testFP, Status: domain.ClientStatusApproved}
	res, err = svc.Ticket(context.Background(), testFP, "1.2.3.4")
	if err != nil || res.Token == "" || res.ExpiresIn != 900 || store.sessions != 1 {
		t.Fatalf("放行取票 res=%+v err=%v sessions=%d", res, err, store.sessions)
	}
	if store.chainSet != 1 {
		t.Fatalf("首次取票应记录续期链起点，实际 %d", store.chainSet)
	}
}

func TestTicketChainExceedsMaxTTL(t *testing.T) {
	past := time.Now().Add(-domain.TicketChainMaxTTL - time.Hour)
	store := &fakeEnrollStore{items: map[string]domain.ClientDevice{
		testFP: {ID: 7, FPHash: testFP, Status: domain.ClientStatusApproved, TicketChainAt: &past},
	}}
	svc := apiservice.NewEnrollService(store)
	res, err := svc.Ticket(context.Background(), testFP, "ip")
	if err != nil {
		t.Fatalf("超上限不应报错（由 handler 提示重新注册）: %v", err)
	}
	if !res.NeedsReenroll || res.Token != "" || store.sessions != 0 {
		t.Fatalf("res=%+v sessions=%d（应 NeedsReenroll 且不发票据）", res, store.sessions)
	}
}

func TestTicketUnknownFingerprint(t *testing.T) {
	svc := apiservice.NewEnrollService(&fakeEnrollStore{items: map[string]domain.ClientDevice{}})
	if _, err := svc.Ticket(context.Background(), testFP, "ip"); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("未知指纹 err=%v，应 ErrForbidden", err)
	}
}

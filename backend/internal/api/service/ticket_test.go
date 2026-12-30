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
	res, err := svc.Ticket(context.Background(), testFP, "", "1.2.3.4")
	if !errors.Is(err, domain.ErrForbidden) || res.Status != domain.ClientStatusPending {
		t.Fatalf("待审核取票 res=%+v err=%v，应 ErrForbidden+pending", res, err)
	}
	if store.sessions != 0 {
		t.Fatalf("待审核不应签发会话")
	}

	store.items[testFP] = domain.ClientDevice{ID: 7, FPHash: testFP, Status: domain.ClientStatusApproved}
	res, err = svc.Ticket(context.Background(), testFP, "", "1.2.3.4")
	if err != nil || res.Token == "" || res.ExpiresIn != domain.DefaultTicketTTLSeconds || store.sessions != 1 {
		t.Fatalf("放行取票 res=%+v err=%v sessions=%d", res, err, store.sessions)
	}
}

func TestTicketIgnoresOldChain(t *testing.T) {
	past := time.Now().Add(-30 * 24 * time.Hour)
	store := &fakeEnrollStore{items: map[string]domain.ClientDevice{
		testFP: {ID: 7, FPHash: testFP, Status: domain.ClientStatusApproved, TicketChainAt: &past},
	}}
	svc := apiservice.NewEnrollService(store)
	res, err := svc.Ticket(context.Background(), testFP, "", "ip")
	if err != nil {
		t.Fatalf("旧续期链不应导致报错: %v", err)
	}
	if res.Token == "" || store.sessions != 1 {
		t.Fatalf("res=%+v sessions=%d（应正常发票据）", res, store.sessions)
	}
}

func TestTicketUnknownFingerprint(t *testing.T) {
	svc := apiservice.NewEnrollService(&fakeEnrollStore{items: map[string]domain.ClientDevice{}})
	if _, err := svc.Ticket(context.Background(), testFP, "", "ip"); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("未知指纹 err=%v，应 ErrForbidden", err)
	}
}

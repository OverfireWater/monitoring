package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	apiservice "monitoring/backend/internal/api/service"
	"monitoring/backend/internal/domain"
)

const testFP = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

type fakeEnrollStore struct {
	items        map[string]domain.ClientDevice
	created      int
	sessions     int
	conflictOnce bool
	seenCalls    int
	ipChanged    bool
	bindCalls    int
}

func (f *fakeEnrollStore) GetByFP(_ context.Context, fp string) (domain.ClientDevice, error) {
	c, ok := f.items[fp]
	if !ok {
		return domain.ClientDevice{}, domain.ErrNotFound
	}
	return c, nil
}

func (f *fakeEnrollStore) GetByInstallHash(_ context.Context, hash string) (domain.ClientDevice, error) {
	for _, c := range f.items {
		if c.InstallHash != nil && *c.InstallHash == hash {
			return c, nil
		}
	}
	return domain.ClientDevice{}, domain.ErrNotFound
}

func (f *fakeEnrollStore) BindInstallHash(_ context.Context, id uint64, hash string) error {
	for key, c := range f.items {
		if c.ID != id {
			continue
		}
		if c.InstallHash != nil {
			if *c.InstallHash == hash {
				return nil
			}
			return domain.ErrConflict
		}
		h := hash
		c.InstallHash = &h
		f.items[key] = c
		f.bindCalls++
		return nil
	}
	return domain.ErrNotFound
}

func (f *fakeEnrollStore) Create(_ context.Context, c domain.ClientDevice, _ []byte) (uint64, error) {
	if f.conflictOnce {
		f.conflictOnce = false
		f.items[c.FPHash] = domain.ClientDevice{
			ID: 55, FPHash: c.FPHash, InstallHash: c.InstallHash, Status: domain.ClientStatusPending,
		}
		return 0, domain.ErrConflict
	}
	f.created++
	c.ID = uint64(100 + f.created)
	f.items[c.FPHash] = c
	return c.ID, nil
}

func (f *fakeEnrollStore) CreateSession(_ context.Context, _ uint64, _ string, _ []byte, _ time.Time) error {
	f.sessions++
	return nil
}

func (f *fakeEnrollStore) RecordSeen(_ context.Context, _ uint64, _ []byte, _ time.Time) (bool, error) {
	f.seenCalls++
	return f.ipChanged, nil
}

func TestEnrollNewIsPending(t *testing.T) {
	store := &fakeEnrollStore{items: map[string]domain.ClientDevice{}}
	svc := apiservice.NewEnrollService(store)
	in := apiservice.EnrollInput{
		FPHash: testFP, Model: "Pixel", OSVersion: "14", AppVersion: "1.0.0",
		MACMasked: "AA:BB:**:**:**:CC", IP: "1.2.3.4",
	}
	res, err := svc.Enroll(context.Background(), in)
	if err != nil {
		t.Fatalf("注册失败: %v", err)
	}
	if res.Status != domain.ClientStatusPending || store.created != 1 || res.Token != "" {
		t.Fatalf("status=%d created=%d token=%q（应 pending/1/空）", res.Status, store.created, res.Token)
	}
	res2, err := svc.Enroll(context.Background(), apiservice.EnrollInput{FPHash: testFP})
	if err != nil || res2.Status != domain.ClientStatusPending || store.created != 1 {
		t.Fatalf("重复注册 res=%+v err=%v created=%d", res2, err, store.created)
	}
	if store.seenCalls == 0 {
		t.Fatalf("已注册设备再次上报应刷新访问记录")
	}
}

func TestEnrollApprovedReturnsTicket(t *testing.T) {
	store := &fakeEnrollStore{items: map[string]domain.ClientDevice{
		testFP: {ID: 7, FPHash: testFP, Status: domain.ClientStatusApproved},
	}}
	svc := apiservice.NewEnrollService(store)
	res, err := svc.Enroll(context.Background(), apiservice.EnrollInput{FPHash: testFP, IP: "1.2.3.4"})
	if err != nil {
		t.Fatalf("已放行上报失败: %v", err)
	}
	if res.Status != domain.ClientStatusApproved || res.Token == "" ||
		res.ExpiresIn != domain.DefaultTicketTTLSeconds {
		t.Fatalf("res=%+v（应 approved 且同响应带默认票据）", res)
	}
	if store.sessions != 1 {
		t.Fatalf("会话=%d（应为 1）", store.sessions)
	}
}

func TestEnrollReturnsDisabledReason(t *testing.T) {
	store := &fakeEnrollStore{items: map[string]domain.ClientDevice{
		testFP: {ID: 7, FPHash: testFP, Status: domain.ClientStatusDisabled, DisabledReason: "违规"},
	}}
	svc := apiservice.NewEnrollService(store)
	res, err := svc.Enroll(context.Background(), apiservice.EnrollInput{FPHash: testFP})
	if err != nil || res.Status != domain.ClientStatusDisabled || res.DisabledReason != "违规" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if res.Token != "" {
		t.Fatalf("禁用设备不应拿到票据")
	}
}

func TestEnrollIPChangeStaysApproved(t *testing.T) {
	store := &fakeEnrollStore{
		items:     map[string]domain.ClientDevice{testFP: {ID: 7, FPHash: testFP, Status: domain.ClientStatusApproved}},
		ipChanged: true,
	}
	audit := &fakeAudit{}
	svc := apiservice.NewEnrollService(store).WithAudit(audit)
	res, err := svc.Enroll(context.Background(), apiservice.EnrollInput{FPHash: testFP, IP: "9.9.9.9"})
	if err != nil {
		t.Fatalf("上报失败: %v", err)
	}
	if res.Status != domain.ClientStatusApproved || res.Token == "" {
		t.Fatalf("res=%+v（换 IP 不应降级）", res)
	}
	var ipChange bool
	for _, e := range audit.events {
		if e.Action == "client.ip.change" {
			ipChange = true
		}
	}
	if !ipChange {
		t.Fatalf("审计缺 client.ip.change: %+v", audit.events)
	}
}

func TestEnrollValidation(t *testing.T) {
	svc := apiservice.NewEnrollService(&fakeEnrollStore{items: map[string]domain.ClientDevice{}})
	for _, fp := range []string{"", "zz", strings.Repeat("A", 64), strings.Repeat("a", 63)} {
		_, err := svc.Enroll(context.Background(), apiservice.EnrollInput{FPHash: fp})
		if !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("fp=%q err=%v，应 ErrValidation", fp, err)
		}
	}
	longModel := strings.Repeat("x", 65)
	_, err := svc.Enroll(context.Background(), apiservice.EnrollInput{FPHash: testFP, Model: longModel})
	if !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("超长 model 应 ErrValidation")
	}
	_, err = svc.Enroll(context.Background(), apiservice.EnrollInput{FPHash: testFP, InstallHash: "zz"})
	if !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("非法 installHash 应 ErrValidation")
	}
}

func TestEnrollConflictIsIdempotent(t *testing.T) {
	store := &fakeEnrollStore{items: map[string]domain.ClientDevice{}, conflictOnce: true}
	svc := apiservice.NewEnrollService(store)
	res, err := svc.Enroll(context.Background(), apiservice.EnrollInput{FPHash: testFP})
	if err != nil {
		t.Fatalf("冲突应回读而非报错: %v", err)
	}
	if res.Status != domain.ClientStatusPending || res.ClientID != 55 {
		t.Fatalf("res=%+v，应返回已存在记录（pending/55）", res)
	}
}

func TestRequestRebind(t *testing.T) {
	store := &fakeEnrollStore{items: map[string]domain.ClientDevice{
		testFP: {ID: 7, FPHash: testFP, Status: domain.ClientStatusDisabled, DisabledReason: "违规"},
	}}
	audit := &fakeAudit{}
	svc := apiservice.NewEnrollService(store).WithAudit(audit)
	if err := svc.RequestRebind(context.Background(), apiservice.RebindInput{FPHash: testFP, Code: "123456"}); err != nil {
		t.Fatalf("换绑申请失败: %v", err)
	}
	if len(audit.events) != 1 || audit.events[0].Action != "client.rebind.request" {
		t.Fatalf("审计不符: %+v", audit.events)
	}
	for _, bad := range []apiservice.RebindInput{
		{FPHash: testFP, Code: "12345"},
		{FPHash: testFP, Code: "abcdef"},
		{FPHash: "bad", Code: "123456"},
	} {
		if err := svc.RequestRebind(context.Background(), bad); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("in=%+v err=%v，应 ErrValidation", bad, err)
		}
	}
	if err := svc.RequestRebind(context.Background(), apiservice.RebindInput{
		FPHash: strings.Repeat("f", 64), Code: "123456",
	}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("未知指纹换绑 err=%v，应 ErrForbidden", err)
	}
}

// 旧的续期链时间不再影响放行状态。
func TestEnrollIgnoresOldTicketChain(t *testing.T) {
	old := time.Now().Add(-30 * 24 * time.Hour)
	store := &fakeEnrollStore{items: map[string]domain.ClientDevice{
		testFP: {ID: 7, FPHash: testFP, Status: domain.ClientStatusApproved, TicketChainAt: &old},
	}}
	res, err := apiservice.NewEnrollService(store).Enroll(
		context.Background(), apiservice.EnrollInput{FPHash: testFP},
	)
	if err != nil {
		t.Fatalf("上报失败: %v", err)
	}
	if res.Status != domain.ClientStatusApproved || res.Token == "" {
		t.Fatalf("旧续期链不应导致降级，实际 %+v", res)
	}
}

// 新客户端带稳定 installHash：先按旧 fpHash 命中旧记录并绑定，后续换 fpHash 仍命中同一记录。
func TestEnrollBindsInstallHash(t *testing.T) {
	const newFP = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	store := &fakeEnrollStore{items: map[string]domain.ClientDevice{
		testFP: {ID: 7, FPHash: testFP, Status: domain.ClientStatusApproved},
	}}
	svc := apiservice.NewEnrollService(store)
	res, err := svc.Enroll(context.Background(), apiservice.EnrollInput{
		FPHash: testFP, InstallHash: newFP,
	})
	if err != nil || res.Status != domain.ClientStatusApproved || res.Token == "" {
		t.Fatalf("旧记录绑定失败 res=%+v err=%v", res, err)
	}
	if store.bindCalls != 1 {
		t.Fatalf("应绑定 install_hash 1 次，实际 %d", store.bindCalls)
	}
	res, err = svc.Enroll(context.Background(), apiservice.EnrollInput{
		FPHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", InstallHash: newFP,
	})
	if err != nil || res.Status != domain.ClientStatusApproved || res.ClientID != 7 {
		t.Fatalf("换指纹后应按 installHash 命中旧记录 res=%+v err=%v", res, err)
	}
}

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
	distinctIPs  int64
	chainSet     int
	resetPending int
	revoked      int
}

func (f *fakeEnrollStore) GetByFP(_ context.Context, fp string) (domain.ClientDevice, error) {
	c, ok := f.items[fp]
	if !ok {
		return domain.ClientDevice{}, domain.ErrNotFound
	}
	return c, nil
}

func (f *fakeEnrollStore) Create(_ context.Context, c domain.ClientDevice, _ []byte) (uint64, error) {
	if f.conflictOnce {
		f.conflictOnce = false
		f.items[c.FPHash] = domain.ClientDevice{ID: 55, FPHash: c.FPHash, Status: domain.ClientStatusPending}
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

func (f *fakeEnrollStore) CountDistinctIPsSince(_ context.Context, _ uint64, _ time.Time) (int64, error) {
	return f.distinctIPs, nil
}

func (f *fakeEnrollStore) SetTicketChain(_ context.Context, _ uint64, _ time.Time) error {
	f.chainSet++
	return nil
}

// DemoteToPending 现在是单事务方法；fake 里拆成两个计数器，便于断言「状态降级 + 票据吊销」都发生。
func (f *fakeEnrollStore) DemoteToPending(_ context.Context, _ uint64, _ time.Time) error {
	f.resetPending++
	f.revoked++
	return nil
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
	if res.Status != domain.ClientStatusApproved || res.Token == "" || res.ExpiresIn != 900 {
		t.Fatalf("res=%+v（应 approved 且同响应带票据 900s）", res)
	}
	if store.chainSet != 1 || store.sessions != 1 {
		t.Fatalf("续期链起点=%d 会话=%d（应各 1）", store.chainSet, store.sessions)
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

func TestEnrollIPChangeToPending(t *testing.T) {
	// 24h 内第 3 个出口 IP → 转待审核并写审计
	store := &fakeEnrollStore{
		items:       map[string]domain.ClientDevice{testFP: {ID: 7, FPHash: testFP, Status: domain.ClientStatusApproved}},
		ipChanged:   true,
		distinctIPs: 3,
	}
	audit := &fakeAudit{}
	svc := apiservice.NewEnrollService(store).WithAudit(audit)
	res, err := svc.Enroll(context.Background(), apiservice.EnrollInput{FPHash: testFP, IP: "9.9.9.9"})
	if err != nil {
		t.Fatalf("上报失败: %v", err)
	}
	if res.Status != domain.ClientStatusPending || store.resetPending != 1 {
		t.Fatalf("status=%d reset=%d（应 pending/1）", res.Status, store.resetPending)
	}
	if res.Token != "" {
		t.Fatalf("转待审核后不应发票据")
	}
	var ipChange, toPending bool
	for _, e := range audit.events {
		switch e.Action {
		case "client.ip.change":
			ipChange = true
		case "client.pending.on_ip_change":
			toPending = true
		}
	}
	if !ipChange || !toPending {
		t.Fatalf("审计缺 client.ip.change / client.pending.on_ip_change: %+v", audit.events)
	}
}

func TestEnrollIPChangeBelowThreshold(t *testing.T) {
	store := &fakeEnrollStore{
		items:       map[string]domain.ClientDevice{testFP: {ID: 7, FPHash: testFP, Status: domain.ClientStatusApproved}},
		ipChanged:   true,
		distinctIPs: 2,
	}
	svc := apiservice.NewEnrollService(store)
	res, err := svc.Enroll(context.Background(), apiservice.EnrollInput{FPHash: testFP})
	if err != nil || res.Status != domain.ClientStatusApproved || store.resetPending != 0 {
		t.Fatalf("res=%+v reset=%d err=%v（2 个 IP 不应转待审核）", res, store.resetPending, err)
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

// 续期链不被重复 enroll 重置：未超 7 天不重开，超 7 天才重开（14 号 M3 / 15 号 N12）。
func TestEnrollDoesNotResetTicketChain(t *testing.T) {
	recent := time.Now().Add(-time.Hour)
	store := &fakeEnrollStore{items: map[string]domain.ClientDevice{
		testFP: {ID: 7, FPHash: testFP, Status: domain.ClientStatusApproved, TicketChainAt: &recent},
	}}
	if _, err := apiservice.NewEnrollService(store).Enroll(
		context.Background(), apiservice.EnrollInput{FPHash: testFP},
	); err != nil {
		t.Fatalf("上报失败: %v", err)
	}
	if store.chainSet != 0 {
		t.Fatalf("未超 7 天不应重开续期链，实际 chainSet=%d", store.chainSet)
	}

	// 超 7 天：不再重开续期链，而是降级待审核 + 吊销票据 + 审计（N-01/N-02）
	old := time.Now().Add(-domain.TicketChainMaxTTL - time.Hour)
	store2 := &fakeEnrollStore{items: map[string]domain.ClientDevice{
		testFP: {ID: 8, FPHash: testFP, Status: domain.ClientStatusApproved, TicketChainAt: &old},
	}}
	audit2 := &fakeAudit{}
	res, err := apiservice.NewEnrollService(store2).WithAudit(audit2).Enroll(
		context.Background(), apiservice.EnrollInput{FPHash: testFP},
	)
	if err != nil {
		t.Fatalf("上报失败: %v", err)
	}
	if res.Status != domain.ClientStatusPending || res.Token != "" {
		t.Fatalf("超 7 天应回 pending 且不发票据，实际 %+v", res)
	}
	if store2.resetPending != 1 || store2.revoked != 1 || store2.chainSet != 0 {
		t.Fatalf("应降级 1 次、吊销 1 次、不重开链：reset=%d revoked=%d chainSet=%d",
			store2.resetPending, store2.revoked, store2.chainSet)
	}
	found := false
	for _, e := range audit2.events {
		if e.Action == "client.ticket.chain_exceeded" {
			found = true
		}
	}
	if !found {
		t.Fatalf("应写 client.ticket.chain_exceeded 审计: %+v", audit2.events)
	}
}

// IP 变化转待审核时必须吊销票据（N-02），否则重新放行后旧票复活。
func TestEnrollIPChangeRevokesSessions(t *testing.T) {
	store := &fakeEnrollStore{
		items:       map[string]domain.ClientDevice{testFP: {ID: 7, FPHash: testFP, Status: domain.ClientStatusApproved}},
		ipChanged:   true,
		distinctIPs: 3,
	}
	if _, err := apiservice.NewEnrollService(store).Enroll(
		context.Background(), apiservice.EnrollInput{FPHash: testFP},
	); err != nil {
		t.Fatalf("上报失败: %v", err)
	}
	if store.resetPending != 1 || store.revoked != 1 {
		t.Fatalf("应转待审核并吊销会话：reset=%d revoked=%d", store.resetPending, store.revoked)
	}
}

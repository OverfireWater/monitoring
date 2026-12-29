package service_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"

	"monitoring/backend/internal/api/service"
	"monitoring/backend/internal/crypto"
	"monitoring/backend/internal/domain"
)

type fakeCredentialStore struct {
	device    domain.Device
	deviceErr error
	enc       []byte
	encErr    error
	gotClient uint64
	gotID     uint64
}

func (f *fakeCredentialStore) GetForClient(_ context.Context, clientID, id uint64) (domain.Device, error) {
	f.gotClient, f.gotID = clientID, id
	if f.deviceErr != nil {
		return domain.Device{}, f.deviceErr
	}
	return f.device, nil
}

func (f *fakeCredentialStore) GetPwdEnc(_ context.Context, _, _ uint64) ([]byte, error) {
	if f.encErr != nil {
		return nil, f.encErr
	}
	return f.enc, nil
}

// liveableDevice 具备实时能力（启用 + CapLive + 桥接开关）。
func liveableDevice() domain.Device {
	return domain.Device{
		ID: 7, UID: "did-test", Status: domain.DeviceStatusEnabled,
		Capabilities: domain.CapLive, LiveBridge: true,
	}
}

func testEncKey() []byte { return bytes.Repeat([]byte{0x23}, crypto.EncKeySize) }

func encryptFor(t *testing.T, plain string) []byte {
	t.Helper()
	blob, err := crypto.EncryptGCM(testEncKey(), plain)
	if err != nil {
		t.Fatalf("EncryptGCM 失败: %v", err)
	}
	return blob
}

// 成功：返回 DID 与口令，写一条 device.credential.read，detail 只有 deviceId。
func TestCredentialGetOK(t *testing.T) {
	store := &fakeCredentialStore{device: liveableDevice(), enc: encryptFor(t, "device-pass-1")}
	audit := &fakeAudit{}
	svc := service.NewCredentialService(store, testEncKey()).WithAudit(audit)

	dev, pwd, err := svc.Get(context.Background(), 5, 7)
	if err != nil {
		t.Fatalf("应成功，err=%v", err)
	}
	if dev.UID != "did-test" || pwd != "device-pass-1" {
		t.Fatalf("返回不符: uid=%q pwd=%q", dev.UID, pwd)
	}
	if store.gotClient != 5 || store.gotID != 7 {
		t.Fatalf("应透传 clientID/id：%d/%d", store.gotClient, store.gotID)
	}
	assertCredentialAudit(t, audit, 5, 7)
}

// assertCredentialAudit 校验成功读取的审计记录：动作/目标/主体/结果，detail 只有 deviceId。
func assertCredentialAudit(t *testing.T, audit *fakeAudit, clientID, deviceID uint64) {
	t.Helper()
	if len(audit.events) != 1 {
		t.Fatalf("应写 1 条审计，实际 %d", len(audit.events))
	}
	e := audit.events[0]
	if e.ActorType != domain.ActorClient || e.ActorID != clientID {
		t.Fatalf("审计主体不符: %+v", e)
	}
	targetID := strconv.FormatUint(deviceID, 10)
	if e.Action != "device.credential.read" || e.TargetType != "device" || e.TargetID != targetID {
		t.Fatalf("审计动作/目标不符: %+v", e)
	}
	if e.Result != domain.AuditOK || e.CreatedAt.IsZero() {
		t.Fatalf("审计结果/时间不符: %+v", e)
	}
	var detail map[string]string
	if err := json.Unmarshal([]byte(e.Detail), &detail); err != nil {
		t.Fatalf("audit detail 不是合法 JSON: %q", e.Detail)
	}
	if len(detail) != 1 || detail["deviceId"] != targetID {
		t.Fatalf("detail 只应含 deviceId: %s", e.Detail)
	}
	for _, banned := range []string{"did-test", "device-pass-1", "pwd", "uid"} {
		if strings.Contains(e.Detail, banned) {
			t.Fatalf("detail 不应含 %q：%s", banned, e.Detail)
		}
	}
}

func TestCredentialGetForbiddenClient(t *testing.T) {
	svc := service.NewCredentialService(&fakeCredentialStore{}, testEncKey())
	if _, _, err := svc.Get(context.Background(), 0, 7); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("clientID=0 应 ErrForbidden，实际 %v", err)
	}
}

func TestCredentialGetInvalidID(t *testing.T) {
	svc := service.NewCredentialService(&fakeCredentialStore{}, testEncKey())
	if _, _, err := svc.Get(context.Background(), 5, 0); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("id=0 应 ErrValidation，实际 %v", err)
	}
}

// 未授权/不存在由仓储归一成 ErrNotFound，原样透传且不写审计。
func TestCredentialGetNotAuthorized(t *testing.T) {
	audit := &fakeAudit{}
	store := &fakeCredentialStore{deviceErr: domain.ErrNotFound}
	svc := service.NewCredentialService(store, testEncKey()).WithAudit(audit)
	if _, _, err := svc.Get(context.Background(), 5, 7); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("未授权应 ErrNotFound，实际 %v", err)
	}
	if len(audit.events) != 0 {
		t.Fatalf("失败不应写审计，实际 %d 条", len(audit.events))
	}
}

// CanLive 三个条件任一不满足 → 403，且文案可读。
func TestCredentialGetNotLive(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*domain.Device)
	}{
		{"设备停用", func(d *domain.Device) { d.Status = domain.DeviceStatusDisabled }},
		{"未开实时能力", func(d *domain.Device) { d.Capabilities = domain.CapPTZ }},
		{"后台关闭桥接", func(d *domain.Device) { d.LiveBridge = false }},
	}
	for _, c := range cases {
		d := liveableDevice()
		c.mutate(&d)
		store := &fakeCredentialStore{device: d, enc: encryptFor(t, "device-pass-1")}
		svc := service.NewCredentialService(store, testEncKey())
		_, _, err := svc.Get(context.Background(), 5, 7)
		if !errors.Is(err, domain.ErrForbidden) {
			t.Fatalf("%s：应 ErrForbidden，实际 %v", c.name, err)
		}
		if !strings.Contains(err.Error(), "不可实时预览") {
			t.Fatalf("%s：文案应含「不可实时预览」，实际 %v", c.name, err)
		}
	}
}

// pwd_enc 为空 → 409 哨兵，文案「该设备尚未配置取流凭据」，不写审计。
func TestCredentialGetPwdEmpty(t *testing.T) {
	audit := &fakeAudit{}
	store := &fakeCredentialStore{device: liveableDevice(), enc: []byte{}}
	svc := service.NewCredentialService(store, testEncKey()).WithAudit(audit)
	_, _, err := svc.Get(context.Background(), 5, 7)
	if !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("应 ErrConflict，实际 %v", err)
	}
	if err.Error() != "该设备尚未配置取流凭据" {
		t.Fatalf("文案不符: %v", err)
	}
	if len(audit.events) != 0 {
		t.Fatalf("失败不应写审计，实际 %d 条", len(audit.events))
	}
}

// 密文损坏/密钥不匹配 → 普通 error（500），不是哨兵。
func TestCredentialGetDecryptFail(t *testing.T) {
	audit := &fakeAudit{}
	store := &fakeCredentialStore{device: liveableDevice(), enc: []byte("tampered-ciphertext-0123456789")}
	svc := service.NewCredentialService(store, testEncKey()).WithAudit(audit)
	_, _, err := svc.Get(context.Background(), 5, 7)
	if err == nil {
		t.Fatal("解密失败应返回错误")
	}
	for _, sentinel := range []error{domain.ErrNotFound, domain.ErrForbidden, domain.ErrConflict, domain.ErrValidation} {
		if errors.Is(err, sentinel) {
			t.Fatalf("解密失败不应命中哨兵 %v：%v", sentinel, err)
		}
	}
	if len(audit.events) != 0 {
		t.Fatalf("失败不应写审计，实际 %d 条", len(audit.events))
	}
}

// 读密文列报错原样透传。
func TestCredentialGetPwdEncError(t *testing.T) {
	store := &fakeCredentialStore{device: liveableDevice(), encErr: errors.New("db down")}
	svc := service.NewCredentialService(store, testEncKey())
	if _, _, err := svc.Get(context.Background(), 5, 7); err == nil || err.Error() != "db down" {
		t.Fatalf("应透传存储错误，实际 %v", err)
	}
}

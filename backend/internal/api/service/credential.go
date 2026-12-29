package service

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"monitoring/backend/internal/crypto"
	"monitoring/backend/internal/domain"
)

// CredentialStore 设备凭据读取端口（由 repo.DeviceRepo 实现）：
// 两个方法都自带「已授权给该客户端」过滤，未授权与不存在一样返回 ErrNotFound。
type CredentialStore interface {
	GetForClient(ctx context.Context, clientID, id uint64) (domain.Device, error)
	GetPwdEnc(ctx context.Context, clientID, id uint64) ([]byte, error)
}

// CredentialService 设备取流凭据下发（25 日 4 号 M2）：校验归属与实时能力 → 解密 → 写审计。
type CredentialService struct {
	store CredentialStore
	key   []byte
	audit AuditWriter
	now   func() time.Time
}

// NewCredentialService 构造凭据服务；key 为 AES-256 密钥（启动时已由 crypto.ParseKey 校验）。
func NewCredentialService(store CredentialStore, key []byte) *CredentialService {
	return &CredentialService{store: store, key: key, now: time.Now}
}

// WithAudit 注入审计写入。
func (s *CredentialService) WithAudit(a AuditWriter) *CredentialService {
	s.audit = a
	return s
}

// Get 返回设备 DID 与设备口令明文；每次成功读取写一条审计（detail 不含 uid/pwd）。
func (s *CredentialService) Get(ctx context.Context, clientID, id uint64) (domain.Device, string, error) {
	if clientID == 0 {
		return domain.Device{}, "", domain.ErrForbidden
	}
	if id == 0 {
		return domain.Device{}, "", domain.ErrValidation
	}
	device, err := s.store.GetForClient(ctx, clientID, id)
	if err != nil {
		return domain.Device{}, "", err
	}
	if !device.CanLive() {
		return domain.Device{}, "", withMessage(domain.ErrForbidden,
			"该设备当前不可实时预览（已停用 / 未开实时能力 / 后台关闭了桥接）")
	}
	enc, err := s.store.GetPwdEnc(ctx, clientID, id)
	if err != nil {
		return domain.Device{}, "", err
	}
	if len(enc) == 0 {
		return domain.Device{}, "", withMessage(domain.ErrConflict, "该设备尚未配置取流凭据")
	}
	pwd, err := crypto.DecryptGCM(s.key, enc)
	if err != nil {
		// 解密失败是运行期/数据问题，按内部错误（500）返回，不伪装成「未配置」
		return domain.Device{}, "", err
	}
	s.writeAudit(ctx, clientID, id)
	return device, pwd, nil
}

// writeAudit 记录凭据读取：detail 只含 deviceId，绝不含 uid/pwd。
func (s *CredentialService) writeAudit(ctx context.Context, clientID, id uint64) {
	if s.audit == nil {
		return
	}
	payload := ""
	detail, err := json.Marshal(map[string]string{"deviceId": strconv.FormatUint(id, 10)})
	if err == nil {
		payload = string(detail)
	}
	_ = s.audit.Write(ctx, domain.AuditLog{
		ActorType: domain.ActorClient, ActorID: clientID, Action: "device.credential.read",
		TargetType: "device", TargetID: strconv.FormatUint(id, 10),
		Result: domain.AuditOK, Detail: payload, CreatedAt: s.now(),
	})
}

// userError 包装领域哨兵并保留面向用户的文案：errors.Is 命中哨兵交给 FromError 定状态码，
// Error() 返回文案（FromError 直接把 err.Error() 当 message）。
type userError struct {
	kind error
	msg  string
}

// Error 返回面向用户的文案。
func (e userError) Error() string { return e.msg }

// Unwrap 暴露哨兵错误，供 errors.Is / FromError 映射 HTTP 状态与业务码。
func (e userError) Unwrap() error { return e.kind }

// withMessage 用哨兵错误 + 用户文案构造错误。
func withMessage(kind error, msg string) error {
	return userError{kind: kind, msg: msg}
}

package service

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"monitoring/backend/internal/domain"
)

// ClientStore 客户端准入端口。
type ClientStore interface {
	List(ctx context.Context, status *int8, limit, offset int) ([]domain.ClientDevice, int64, error)
	GetByID(ctx context.Context, id uint64) (domain.ClientDevice, error)
	ListDeviceAccess(ctx context.Context, clientID uint64) ([]domain.DeviceAccess, error)
	SetStatus(
		ctx context.Context, id uint64, expect *int8, status int8, reason string, adminID uint64, at time.Time,
	) error
	RevokeSessions(ctx context.Context, clientID uint64, at time.Time) error
	ResetToPending(ctx context.Context, id uint64, at time.Time) error
}

// DeviceGranter 设备授权端口（放行后授予可访问设备，13 号 M8 #4；按设备授权/撤销见 D4）。
type DeviceGranter interface {
	GrantAllDevices(ctx context.Context, clientID, adminID uint64) error
	Get(ctx context.Context, id uint64) (domain.Device, error)
	GrantDevice(ctx context.Context, clientID, deviceID, adminID uint64, at time.Time) error
	RevokeDevice(ctx context.Context, clientID, deviceID uint64) error
	RevokeAllDevices(ctx context.Context, clientID uint64) error
}

// TxRunner 事务边界（由 repo.TxManager 实现）。
type TxRunner interface {
	Transaction(ctx context.Context, fn func(ctx context.Context) error) error
}

// AuditWriter 审计写入端口（可在事务内调用）。
type AuditWriter interface {
	Write(ctx context.Context, e domain.AuditLog) error
}

// ClientService 客户端准入用例：放行 / 禁用（审计与状态变更同事务，13 号 M7）。
type ClientService struct {
	store   ClientStore
	tx      TxRunner
	audit   AuditWriter
	granter DeviceGranter
	now     func() time.Time
}

// NewClientService 构造客户端准入服务。
func NewClientService(store ClientStore, tx TxRunner, audit AuditWriter, granter DeviceGranter) *ClientService {
	return &ClientService{store: store, tx: tx, audit: audit, granter: granter, now: time.Now}
}

// List 列客户端（可按状态过滤）。
func (s *ClientService) List(
	ctx context.Context, status *int8, limit, offset int,
) ([]domain.ClientDevice, int64, error) {
	if offset < 0 || limit < 0 {
		return nil, 0, domain.ErrValidation
	}
	return s.store.List(ctx, status, limit, offset)
}

// Approve 人工放行：状态改为 approved 并写审计，同一事务。
func (s *ClientService) Approve(ctx context.Context, id, adminID uint64, ip string) error {
	if id == 0 {
		return domain.ErrValidation
	}
	return s.tx.Transaction(ctx, func(ctx context.Context) error {
		if _, err := s.store.GetByID(ctx, id); err != nil {
			return err
		}
		expect := domain.ClientStatusPending
		if err := s.store.SetStatus(ctx, id, &expect, domain.ClientStatusApproved, "", adminID, s.now()); err != nil {
			return err
		}
		if s.granter != nil {
			if err := s.granter.GrantAllDevices(ctx, id, adminID); err != nil {
				return err
			}
		}
		return s.writeAudit(ctx, adminID, "client.approve", strconv.FormatUint(id, 10), ip)
	})
}

// Disable 禁用：必须给原因，状态改为 disabled 并写审计，同一事务。
func (s *ClientService) Disable(ctx context.Context, id, adminID uint64, ip, reason string) error {
	if id == 0 {
		return domain.ErrValidation
	}
	reason = strings.TrimSpace(reason)
	if reason == "" || len([]rune(reason)) > 255 {
		return domain.ErrValidation
	}
	return s.tx.Transaction(ctx, func(ctx context.Context) error {
		if _, err := s.store.GetByID(ctx, id); err != nil {
			return err
		}
		now := s.now()
		if err := s.store.SetStatus(ctx, id, nil, domain.ClientStatusDisabled, reason, adminID, now); err != nil {
			return err
		}
		// 禁用即吊销全部未过期票据：旧票据立即失效（13 号 M8 #4）
		if err := s.store.RevokeSessions(ctx, id, now); err != nil {
			return err
		}
		detail, err := json.Marshal(map[string]string{"reason": reason})
		if err != nil {
			return err
		}
		return s.writeAuditDetail(ctx, adminID, "client.disable", strconv.FormatUint(id, 10), ip, string(detail))
	})
}

// Reset 解绑：状态回 pending、清放行信息、吊销全部票据（15 号 M1 解绑 / 14 号 M7）。
func (s *ClientService) Reset(ctx context.Context, id, adminID uint64, ip string) error {
	if id == 0 {
		return domain.ErrValidation
	}
	return s.tx.Transaction(ctx, func(ctx context.Context) error {
		current, err := s.store.GetByID(ctx, id)
		if err != nil {
			return err
		}
		if current.Status == domain.ClientStatusPending {
			return domain.ErrConflict
		}
		now := s.now()
		if err := s.store.ResetToPending(ctx, id, now); err != nil {
			return err
		}
		// 解绑必须同时清空该客户端的全部设备授权：否则回到待审核后仍显示「已授权」，
		// 且旧逻辑禁止待审核客户端撤销，授权状态无法回退（2026-12-31 修复）。
		if s.granter != nil {
			if err := s.granter.RevokeAllDevices(ctx, id); err != nil {
				return err
			}
		}
		if err := s.store.RevokeSessions(ctx, id, now); err != nil {
			return err
		}
		return s.writeAudit(ctx, adminID, "client.reset", strconv.FormatUint(id, 10), ip)
	})
}

// ListDeviceAccess 列出某客户端对全部设备的授权状态（D4）。
func (s *ClientService) ListDeviceAccess(
	ctx context.Context, clientID uint64,
) ([]domain.DeviceAccess, error) {
	if clientID == 0 {
		return nil, domain.ErrValidation
	}
	if _, err := s.store.GetByID(ctx, clientID); err != nil {
		return nil, err
	}
	return s.store.ListDeviceAccess(ctx, clientID)
}

// AuthorizeDevice 按设备授权：任意准入状态均可授权（待审核客户端可先授权，放行时再补齐全部设备）；
// 幂等，写 client.device.grant 审计（D4）。
func (s *ClientService) AuthorizeDevice(
	ctx context.Context, clientID, deviceID, adminID uint64, ip string,
) error {
	if clientID == 0 || deviceID == 0 {
		return domain.ErrValidation
	}
	return s.tx.Transaction(ctx, func(ctx context.Context) error {
		if _, err := s.store.GetByID(ctx, clientID); err != nil {
			return err
		}
		if _, err := s.granter.Get(ctx, deviceID); err != nil {
			return err
		}
		if err := s.granter.GrantDevice(ctx, clientID, deviceID, adminID, s.now()); err != nil {
			return err
		}
		detail, err := deviceAuditDetail(deviceID)
		if err != nil {
			return err
		}
		return s.writeAuditDetail(
			ctx, adminID, "client.device.grant", strconv.FormatUint(clientID, 10), ip, detail,
		)
	})
}

// RevokeDevice 按设备撤销：任意准入状态均可撤销（待审核客户端也要能把授权改回未授权）；
// 幂等，写 client.device.revoke 审计（D4）。
func (s *ClientService) RevokeDevice(
	ctx context.Context, clientID, deviceID, adminID uint64, ip string,
) error {
	if clientID == 0 || deviceID == 0 {
		return domain.ErrValidation
	}
	return s.tx.Transaction(ctx, func(ctx context.Context) error {
		if _, err := s.store.GetByID(ctx, clientID); err != nil {
			return err
		}
		if _, err := s.granter.Get(ctx, deviceID); err != nil {
			return err
		}
		if err := s.granter.RevokeDevice(ctx, clientID, deviceID); err != nil {
			return err
		}
		detail, err := deviceAuditDetail(deviceID)
		if err != nil {
			return err
		}
		return s.writeAuditDetail(
			ctx, adminID, "client.device.revoke", strconv.FormatUint(clientID, 10), ip, detail,
		)
	})
}

// deviceAuditDetail 设备授权/撤销审计的 detail：只记录 deviceId（D4）。
func deviceAuditDetail(deviceID uint64) (string, error) {
	detail, err := json.Marshal(map[string]uint64{"deviceId": deviceID})
	if err != nil {
		return "", err
	}
	return string(detail), nil
}

func (s *ClientService) writeAudit(ctx context.Context, adminID uint64, action, targetID, ip string) error {
	return s.writeAuditDetail(ctx, adminID, action, targetID, ip, "")
}

func (s *ClientService) writeAuditDetail(
	ctx context.Context, adminID uint64, action, targetID, ip, detail string,
) error {
	return s.audit.Write(ctx, domain.AuditLog{
		ActorType: domain.ActorAdmin, ActorID: adminID, Action: action,
		TargetType: "client", TargetID: targetID, Result: domain.AuditOK,
		Detail: detail, IP: ip, CreatedAt: s.now(),
	})
}

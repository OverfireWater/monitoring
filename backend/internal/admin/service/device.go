package service

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"monitoring/backend/internal/domain"
)

// DeviceReader 设备读取端口（管理端自己声明，由 repo 实现）。
type DeviceReader interface {
	List(ctx context.Context, q domain.DeviceListQuery) ([]domain.Device, int64, error)
	Get(ctx context.Context, id uint64) (domain.Device, error)
}

// DeviceUpdater 设备更新端口。
type DeviceUpdater interface {
	Update(ctx context.Context, id uint64, u domain.DeviceUpdate) error
}

// DeviceService 管理端设备用例。
type DeviceService struct {
	reader  DeviceReader
	updater DeviceUpdater
	tx      TxRunner
	audit   AuditWriter
	now     func() time.Time
}

// NewDeviceService 构建设备服务。
func NewDeviceService(reader DeviceReader, updater DeviceUpdater, tx TxRunner, audit AuditWriter) *DeviceService {
	return &DeviceService{reader: reader, updater: updater, tx: tx, audit: audit, now: time.Now}
}

// List 列设备（管理端不过滤状态，便于处理禁用设备）。
func (s *DeviceService) List(ctx context.Context, q domain.DeviceListQuery) ([]domain.Device, int64, error) {
	if q.Offset < 0 || q.Limit < 0 {
		return nil, 0, domain.ErrValidation
	}
	return s.reader.List(ctx, q)
}

// Get 取单个设备。
func (s *DeviceService) Get(ctx context.Context, id uint64) (domain.Device, error) {
	if id == 0 {
		return domain.Device{}, domain.ErrValidation
	}
	return s.reader.Get(ctx, id)
}

// Update 修改设备字段（别名/启停/PTZ/能力位），审计与更新同事务（13 号 M6/M7）。
func (s *DeviceService) Update(ctx context.Context, id, adminID uint64, ip string, u domain.DeviceUpdate) error {
	if id == 0 {
		return domain.ErrValidation
	}
	fields, err := validateDeviceUpdate(&u)
	if err != nil {
		return err
	}
	if len(fields) == 0 {
		return domain.ErrValidation
	}
	return s.tx.Transaction(ctx, func(ctx context.Context) error {
		if _, err := s.reader.Get(ctx, id); err != nil {
			return err
		}
		if err := s.updater.Update(ctx, id, u); err != nil {
			return err
		}
		detail, err := json.Marshal(map[string]any{"fields": fields})
		if err != nil {
			return err
		}
		action := "device.update"
		if len(fields) == 1 && fields[0] == "alias" {
			action = "device.alias.update" // 仅纯别名修改用单独动作名（15 号 V5）
		}
		return s.audit.Write(ctx, domain.AuditLog{
			ActorType: domain.ActorAdmin, ActorID: adminID, Action: action,
			TargetType: "device", TargetID: strconv.FormatUint(id, 10),
			Result: domain.AuditOK, Detail: string(detail), IP: ip, CreatedAt: s.now(),
		})
	})
}

// validateDeviceUpdate 校验并归一化字段，返回被修改的字段名（审计用）。
func validateDeviceUpdate(u *domain.DeviceUpdate) ([]string, error) {
	var fields []string
	if u.Alias != nil {
		alias := strings.TrimSpace(*u.Alias)
		if alias == "" || len([]rune(alias)) > 64 {
			return nil, domain.ErrValidation
		}
		u.Alias = &alias
		fields = append(fields, "alias")
	}
	if u.Status != nil {
		if *u.Status != domain.DeviceStatusEnabled && *u.Status != domain.DeviceStatusDisabled {
			return nil, domain.ErrValidation
		}
		fields = append(fields, "status")
	}
	if u.PTZEnabled != nil {
		fields = append(fields, "ptz_enabled")
	}
	if u.LiveBridge != nil {
		fields = append(fields, "live_bridge_enabled")
	}
	if u.ChannelCount != nil {
		fields = append(fields, "channel_count")
	}
	if u.Capabilities != nil {
		fields = append(fields, "capabilities")
	}
	return fields, nil
}

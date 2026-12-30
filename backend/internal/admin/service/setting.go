package service

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"

	"monitoring/backend/internal/domain"
)

// SettingStore 设置端口。
type SettingStore interface {
	List(ctx context.Context) ([]domain.Setting, error)
	UpsertMany(ctx context.Context, values map[string]string, adminID uint64, at time.Time) error
}

// SettingService 设置读写（键与取值白名单见 15 号 M1 设置页）。
type SettingService struct {
	store SettingStore
	tx    TxRunner
	audit AuditWriter
	cache interface{ Invalidate() }
	now   func() time.Time
}

// NewSettingService 构造设置服务；cache 可为 nil。
func NewSettingService(
	store SettingStore, tx TxRunner, audit AuditWriter, cache interface{ Invalidate() },
) *SettingService {
	return &SettingService{store: store, tx: tx, audit: audit, cache: cache, now: time.Now}
}

// List 读取全部设置。
func (s *SettingService) List(ctx context.Context) ([]domain.Setting, error) {
	return s.store.List(ctx)
}

// Update 写入设置：只接受白名单键，逐个校验取值。
func (s *SettingService) Update(ctx context.Context, values map[string]string, adminID uint64, ip string) error {
	if len(values) == 0 {
		return domain.ErrValidation
	}
	for k, v := range values {
		if err := validateSetting(k, strings.TrimSpace(v)); err != nil {
			return err
		}
	}
	clean := make(map[string]string, len(values))
	for k, v := range values {
		clean[k] = strings.TrimSpace(v)
	}
	now := s.now()
	changed := keys(clean)
	sort.Strings(changed)
	err := s.tx.Transaction(ctx, func(ctx context.Context) error {
		if err := s.store.UpsertMany(ctx, clean, adminID, now); err != nil {
			return err
		}
		if s.audit == nil {
			return nil
		}
		// target_id 是单目标字段（VARCHAR(64)）：设置是单例目标，改动的键写进 detail。
		// 之前把多个键用逗号拼进 target_id，4 个键就有 87 字符，写审计超长导致整笔事务回滚（2026-12-25 修复）。
		detail, err := json.Marshal(struct {
			Keys []string `json:"keys"`
		}{Keys: changed})
		if err != nil {
			return err
		}
		return s.audit.Write(ctx, domain.AuditLog{
			ActorType: domain.ActorAdmin, ActorID: adminID, Action: "setting.update",
			TargetType: "setting", TargetID: "settings", Detail: string(detail),
			Result: domain.AuditOK, IP: ip, CreatedAt: now,
		})
	})
	if err != nil {
		return err
	}
	if s.cache != nil {
		s.cache.Invalidate()
	}
	return nil
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// validateSetting 校验单个设置项。
func validateSetting(key, value string) error {
	switch key {
	case domain.SettingEnrollMode:
		return validateEnrollMode(value)
	case domain.SettingTicketTTL:
		return validateIntRange(value, domain.MinTicketTTLSeconds, domain.MaxTicketTTLSeconds)
	case domain.SettingAdminLoginRate:
		return validateLoginRate(value)
	case domain.SettingAuditRetention:
		return validateIntRange(value, 7, 3650)
	case domain.SettingLiveMaxConcurrent:
		return validateIntRange(value, 1, 8)
	case domain.SettingLiveSessionMaxMin:
		return validateIntRange(value, 1, 1440)
	case domain.SettingLiveMonthlyGB:
		return validateIntRange(value, 1, 100000)
	case domain.SettingLiveDefaultProfile:
		if value != "sub" && value != "main" {
			return domain.ErrValidation
		}
		return nil
	default:
		return domain.ErrValidation
	}
}

func validateEnrollMode(value string) error {
	if value != domain.EnrollModeReview && value != domain.EnrollModeAuto {
		return domain.ErrValidation
	}
	return nil
}

func validateIntRange(value string, min, max int) error {
	n, err := strconv.Atoi(value)
	if err != nil || n < min || n > max {
		return domain.ErrValidation
	}
	return nil
}

// validateLoginRate 校验「次数/窗口秒数」，如 10/600。
func validateLoginRate(value string) error {
	parts := strings.Split(value, "/")
	if len(parts) != 2 {
		return domain.ErrValidation
	}
	if err := validateIntRange(parts[0], 1, 100); err != nil {
		return err
	}
	return validateIntRange(parts[1], 60, 86400)
}

package repo

import (
	"context"
	"time"

	"gorm.io/gorm"

	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/model"
)

// AuditRepo 审计日志仓储。
type AuditRepo struct{ db *gorm.DB }

// NewAuditRepo 构造审计仓储。
func NewAuditRepo(db *gorm.DB) *AuditRepo { return &AuditRepo{db: db} }

// PurgeBefore 删除早于 before 的审计（13 号 M7：保留 180 天，每日清理，真删）。
func (r *AuditRepo) PurgeBefore(ctx context.Context, before time.Time) (int64, error) {
	res := conn(ctx, r.db).Where("created_at < ?", before).Delete(&model.AuditLog{})
	if res.Error != nil {
		return 0, mapErr(res.Error)
	}
	return res.RowsAffected, nil
}

// Write 追加一条审计（可在事务内调用）。
func (r *AuditRepo) Write(ctx context.Context, e domain.AuditLog) error {
	row := model.AuditLog{
		ActorType: e.ActorType, ActorID: e.ActorID, Action: e.Action,
		TargetType: e.TargetType, TargetID: e.TargetID, Result: e.Result,
		Detail: e.Detail, IP: ipBytes(e.IP), CreatedAt: e.CreatedAt,
	}
	return conn(ctx, r.db).Create(&row).Error
}

// List 查询审计：固定 2 条 SQL（count + page）。
func (r *AuditRepo) List(ctx context.Context, f domain.AuditFilter) ([]domain.AuditLog, int64, error) {
	base := conn(ctx, r.db).Model(&model.AuditLog{})
	if f.Action != "" {
		base = base.Where("action = ?", f.Action)
	}
	if f.TargetType != "" {
		base = base.Where("target_type = ?", f.TargetType)
	}
	if f.TargetID != "" {
		base = base.Where("target_id = ?", f.TargetID)
	}
	if f.From != nil {
		base = base.Where("created_at >= ?", *f.From)
	}
	if f.To != nil {
		base = base.Where("created_at < ?", *f.To)
	}
	var total int64
	if err := base.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, mapErr(err)
	}
	var rows []model.AuditLog
	err := base.Session(&gorm.Session{}).
		Order("created_at DESC, id DESC").
		Limit(normalizeLimit(f.Limit)).
		Offset(normalizeOffset(f.Offset)).
		Find(&rows).Error
	if err != nil {
		return nil, 0, mapErr(err)
	}
	out := make([]domain.AuditLog, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.AuditLog{
			ID: row.ID, ActorType: row.ActorType, ActorID: row.ActorID, Action: row.Action,
			TargetType: row.TargetType, TargetID: row.TargetID, Result: row.Result,
			Detail: row.Detail, IP: ipString(row.IP), CreatedAt: row.CreatedAt,
		})
	}
	return out, total, nil
}

package repo

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/model"
)

// SettingRepo 键值设置仓储。
type SettingRepo struct{ db *gorm.DB }

// NewSettingRepo 构造设置仓储。
func NewSettingRepo(db *gorm.DB) *SettingRepo { return &SettingRepo{db: db} }

// List 列出全部设置（按键排序）。
func (r *SettingRepo) List(ctx context.Context) ([]domain.Setting, error) {
	var rows []model.Setting
	if err := conn(ctx, r.db).Order("skey ASC").Find(&rows).Error; err != nil {
		return nil, mapErr(err)
	}
	out := make([]domain.Setting, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.Setting{
			Key: row.Key, Value: row.Value, UpdatedAt: row.UpdatedAt, UpdatedBy: row.UpdatedBy,
		})
	}
	return out, nil
}

// UpsertMany 批量写入设置（只写传入的键；主键冲突时更新，事务由调用方通过 ctx 注入）。
func (r *SettingRepo) UpsertMany(ctx context.Context, values map[string]string, adminID uint64, at time.Time) error {
	if len(values) == 0 {
		return nil
	}
	rows := make([]model.Setting, 0, len(values))
	for k, v := range values {
		rows = append(rows, model.Setting{Key: k, Value: v, UpdatedAt: at, UpdatedBy: &adminID})
	}
	return conn(ctx, r.db).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "skey"}},
			DoUpdates: clause.AssignmentColumns([]string{"svalue", "updated_at", "updated_by"}),
		}).
		Create(&rows).Error
}

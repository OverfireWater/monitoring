package repo

import (
	"context"

	"gorm.io/gorm"
)

// HealthRepo 健康检查：只做连接可用性探测。
type HealthRepo struct{ db *gorm.DB }

// NewHealthRepo 构造健康检查仓储。
func NewHealthRepo(db *gorm.DB) *HealthRepo { return &HealthRepo{db: db} }

// Ping 探测数据库连接。
func (r *HealthRepo) Ping(ctx context.Context) error {
	sqlDB, err := r.db.DB()
	if err != nil {
		return err
	}
	return sqlDB.PingContext(ctx)
}

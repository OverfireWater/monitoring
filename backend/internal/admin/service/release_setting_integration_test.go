//go:build integration

// 15 号：设置写入与 60 秒缓存读取（真实 MySQL）。
package service_test

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	adminservice "monitoring/backend/internal/admin/service"
	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/infra/settings"
	"monitoring/backend/internal/model"
	"monitoring/backend/internal/repo"
)

func TestSettingsIntegration(t *testing.T) {
	dsn := os.Getenv("DB_DSN_TEST")
	if dsn == "" {
		t.Skip("DB_DSN_TEST 未设置，跳过集成测试")
	}
	db, err := repo.Open(dsn, "test", slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err != nil {
		t.Fatalf("连接测试库失败: %v", err)
	}
	ctx := context.Background()
	auditRepo := repo.NewAuditRepo(db)
	tx := repo.NewTxManager(db)

	// 设置：写入 → 缓存服务读取 → 失效后读到新值
	settingRepo := repo.NewSettingRepo(db)
	cacheSvc := settings.NewService(settingRepo)
	setSvc := adminservice.NewSettingService(settingRepo, tx, auditRepo, cacheSvc)
	// 先显式写入 900 秒，避免依赖测试库的初始种子值
	if err := setSvc.Update(ctx, map[string]string{domain.SettingTicketTTL: "900"}, 1, "127.0.0.1"); err != nil {
		t.Fatalf("初始化 TTL 失败: %v", err)
	}
	if err := setSvc.Update(ctx, map[string]string{domain.SettingTicketTTL: "1200"}, 1, "127.0.0.1"); err != nil {
		t.Fatalf("更新设置失败: %v", err)
	}
	t.Cleanup(func() {
		db.Unscoped().Where("skey = ?", domain.SettingTicketTTL).Update("svalue", "900")
		db.Unscoped().Where("action = ? AND target_type = ?", "setting.update", "setting").Delete(&model.AuditLog{})
		cacheSvc.Invalidate()
	})
	ttlAfter, err := cacheSvc.TicketTTL(ctx)
	if err != nil || ttlAfter != 1200*time.Second {
		t.Fatalf("更新后 TTL=%v err=%v，应 1200s（缓存已失效）", ttlAfter, err)
	}
}

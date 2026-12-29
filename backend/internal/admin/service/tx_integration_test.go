//go:build integration

// 13 号 V5：审核放行 + 审计同事务；审计写失败时状态不变（21 号 V5）。
package service_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"testing"
	"time"

	adminservice "monitoring/backend/internal/admin/service"
	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/model"
	"monitoring/backend/internal/repo"
)

type failingAudit struct{}

func (failingAudit) Write(context.Context, domain.AuditLog) error { return errors.New("audit down") }

func TestApproveRollbackWhenAuditFails(t *testing.T) {
	dsn := os.Getenv("DB_DSN_TEST")
	if dsn == "" {
		t.Skip("DB_DSN_TEST 未设置，跳过集成测试")
	}
	db, err := repo.Open(dsn, "test", slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err != nil {
		t.Fatalf("连接测试库失败: %v", err)
	}
	clientRepo := repo.NewClientRepo(db)
	auditRepo := repo.NewAuditRepo(db)
	tx := repo.NewTxManager(db)

	fp := fmt.Sprintf("%064x", time.Now().UnixNano())
	id, err := clientRepo.Create(context.Background(), domain.ClientDevice{FPHash: fp, Model: "it"}, nil)
	if err != nil {
		t.Fatalf("造数失败: %v", err)
	}
	t.Cleanup(func() {
		db.Unscoped().Where("id = ?", id).Delete(&model.ClientDevice{})
		// 清理本用例写的审计行（action + target 唯一）
		db.Unscoped().Where("action = ? AND target_id = ?", "client.approve", fmt.Sprint(id)).Delete(&model.AuditLog{})
	})

	// 1) 审计写失败 → 整体回滚，状态保持 pending
	bad := adminservice.NewClientService(clientRepo, tx, failingAudit{}, nil)
	if err := bad.Approve(context.Background(), id, 1, "127.0.0.1"); err == nil {
		t.Fatalf("审计失败时应返回错误")
	}
	got, err := clientRepo.GetByID(context.Background(), id)
	if err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	if got.Status != domain.ClientStatusPending {
		t.Fatalf("回滚失败：status=%d（应 pending=0）", got.Status)
	}

	// 2) 正常放行 → 状态 approved 且审计落库
	good := adminservice.NewClientService(clientRepo, tx, auditRepo, nil)
	if err := good.Approve(context.Background(), id, 1, "127.0.0.1"); err != nil {
		t.Fatalf("放行失败: %v", err)
	}
	got, _ = clientRepo.GetByID(context.Background(), id)
	if got.Status != domain.ClientStatusApproved {
		t.Fatalf("放行后 status=%d（应 1）", got.Status)
	}
	logs, total, err := auditRepo.List(context.Background(), domain.AuditFilter{TargetType: "client", TargetID: fmt.Sprint(id)})
	if err != nil || total != 1 || logs[0].Action != "client.approve" {
		t.Fatalf("审计落库不符: total=%d err=%v", total, err)
	}
}

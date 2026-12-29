// audit-clean 删除超过保留期的审计日志与客户端出口 IP 记录（13 号 M7：审计保留 180 天，每日执行）。
// 客户端 IP 记录属排障数据，默认只留 30 天（14 号 P4：只增不减会无限增长）。
// 用法：go run ./cmd/audit-clean -days 180 -ip-days 30
package main

import (
	"context"
	"flag"
	"log"
	"time"

	"monitoring/backend/internal/config"
	"monitoring/backend/internal/repo"
)

func main() {
	days := flag.Int("days", 180, "审计保留天数（早于该时间的审计会被删除）")
	ipDays := flag.Int("ip-days", 30, "客户端出口 IP 记录保留天数")
	flag.Parse()
	if *days <= 0 || *ipDays <= 0 {
		log.Fatalf("保留天数必须为正数：-days=%d -ip-days=%d", *days, *ipDays)
	}
	cfg := config.Load()
	if cfg.DBDSN == "" {
		log.Fatal("DB_DSN 未配置（检查 backend/.env）")
	}
	db, err := repo.Open(cfg.DBDSN, "prod", nil)
	if err != nil {
		log.Fatalf("连接数据库失败: %v", err)
	}
	before := time.Now().AddDate(0, 0, -*days)
	n, err := repo.NewAuditRepo(db).PurgeBefore(context.Background(), before)
	if err != nil {
		log.Fatalf("清理失败: %v", err)
	}
	log.Printf("审计清理完成：删除 %d 条（早于 %s）", n, before.Format(time.RFC3339))

	ipBefore := time.Now().AddDate(0, 0, -*ipDays)
	m, err := repo.NewClientRepo(db).PurgeIPLogBefore(context.Background(), ipBefore)
	if err != nil {
		log.Fatalf("client_ip_log 清理失败: %v", err)
	}
	log.Printf("客户端 IP 记录清理完成：删除 %d 条（早于 %s）", m, ipBefore.Format(time.RFC3339))
}

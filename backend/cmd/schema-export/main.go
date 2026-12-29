// schema-export 导出真实表结构快照（只读）：go run ./cmd/schema-export > database/schema.sql
//
// 结构来源是数据库本身（由 goose 迁移建立）。本工具是**结构快照工具**，不是业务代码，
// 因此允许对每张表执行固定的 `SHOW CREATE TABLE`（表名来自 Migrator.GetTables()，
// 经反引号转义后拼接；不接受任何外部输入）。这是 19 号 M2/M6 记录在案的唯一例外。
package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"regexp"
	"sort"
	"strings"

	"monitoring/backend/internal/config"
	"monitoring/backend/internal/repo"
)

var autoIncrementPattern = regexp.MustCompile(` AUTO_INCREMENT=\d+`)

func main() {
	cfg := config.Load()
	if cfg.DBDSN == "" {
		log.Fatal("DB_DSN 未配置（检查 backend/.env）")
	}
	db, err := repo.Open(cfg.DBDSN, "prod", nil)
	if err != nil {
		log.Fatalf("连接数据库失败: %v", err)
	}
	tables, err := db.Migrator().GetTables()
	if err != nil {
		log.Fatalf("读取表清单失败: %v", err)
	}
	sort.Strings(tables)

	sqlDB, err := db.DB()
	if err != nil {
		log.Fatalf("获取连接失败: %v", err)
	}

	var b strings.Builder
	b.WriteString("-- 本文件由 `go run ./cmd/schema-export` 从真实库导出，只读快照，禁止手改（19 号 M6）。\n")
	b.WriteString("-- 结构变更走 goose 迁移：database/migrations/<YYYYMMDDHHMMSS>_<名称>.sql\n")
	b.WriteString("-- 导出方式：逐表 SHOW CREATE TABLE，去掉 AUTO_INCREMENT=N（避免快照随行数变化）。\n\n")
	for _, table := range tables {
		if strings.HasPrefix(table, "goose_") {
			continue
		}
		ddl, err := showCreateTable(context.Background(), sqlDB, table)
		if err != nil {
			log.Fatalf("读取表 %s 结构失败: %v", table, err)
		}
		b.WriteString(autoIncrementPattern.ReplaceAllString(ddl, ""))
		b.WriteString(";\n\n")
	}
	if _, err := os.Stdout.WriteString(b.String()); err != nil {
		log.Fatalf("写出失败: %v", err)
	}
}

// showCreateTable 取单表完整 DDL（含索引、唯一键、注释、排序规则、ON UPDATE）。
func showCreateTable(ctx context.Context, sqlDB *sql.DB, table string) (string, error) {
	quoted := "`" + strings.ReplaceAll(table, "`", "``") + "`"
	rows, err := sqlDB.QueryContext(ctx, "SHOW CREATE TABLE "+quoted)
	if err != nil {
		return "", err
	}
	defer func() { _ = rows.Close() }()
	var name, ddl string
	if !rows.Next() {
		return "", fmt.Errorf("表 %s 未返回 DDL", table)
	}
	if err := rows.Scan(&name, &ddl); err != nil {
		return "", err
	}
	return ddl, rows.Err()
}

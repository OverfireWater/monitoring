// admin-passwd 设置管理员口令（部署时一次性执行，13 号 M4）。
// 推荐用法（口令不进 shell 历史与进程列表）：
//
//	echo '<口令>' | go run ./cmd/admin-passwd -username admin
//	echo '<口令>' | docker compose run --rm --entrypoint /usr/local/bin/admin-passwd api -username admin
//
// -password 参数仅用于本地联调，口令会出现在进程列表，生产不要使用。
// 只写 bcrypt(cost=12) 哈希，不打印口令。
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	"monitoring/backend/internal/config"
	"monitoring/backend/internal/crypto"
	"monitoring/backend/internal/repo"
)

func main() {
	username := flag.String("username", "admin", "管理员用户名")
	password := flag.String("password", "", "口令（留空则从 stdin 读取一行）")
	displayName := flag.String("display-name", "超级管理员", "显示名")
	flag.Parse()

	pwd := *password
	if pwd == "" {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			log.Fatalf("读取口令失败: %v", err)
		}
		pwd = strings.TrimSpace(line)
	}
	if len(pwd) < 8 {
		log.Fatal("口令至少 8 位")
	}
	hash, err := crypto.HashPassword(pwd)
	if err != nil {
		log.Fatalf("生成哈希失败: %v", err)
	}
	cfg := config.Load()
	if cfg.DBDSN == "" {
		log.Fatal("DB_DSN 未配置（检查 backend/.env）")
	}
	db, err := repo.Open(cfg.DBDSN, "prod", nil)
	if err != nil {
		log.Fatalf("连接数据库失败: %v", err)
	}
	if err := repo.NewAdminRepo(db).UpsertPassword(context.Background(), *username, *displayName, hash); err != nil {
		log.Fatalf("写入失败: %v", err)
	}
	fmt.Println("已更新管理员口令:", *username, "（哈希已写入，口令未打印）")
}

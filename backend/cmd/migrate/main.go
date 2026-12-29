package main

import (
	"database/sql"
	"flag"
	"log"

	_ "github.com/go-sql-driver/mysql"
	"github.com/pressly/goose/v3"

	"monitoring/backend/internal/config"
)

// 迁移工具：goose（文件名带时间戳，如 20261223175000_init_schema.sql）
func main() {
	dir := flag.String("dir", "database/migrations", "migrations directory")
	cmd := flag.String("cmd", "up", "up|down|status|version")
	flag.Parse()

	cfg := config.Load()
	db, err := sql.Open("mysql", cfg.DBDSN)
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	defer func() { _ = db.Close() }()
	if err := goose.SetDialect("mysql"); err != nil {
		log.Fatal(err)
	}
	switch *cmd {
	case "up":
		err = goose.Up(db, *dir)
	case "down":
		err = goose.Down(db, *dir)
	case "status":
		err = goose.Status(db, *dir)
	case "version":
		err = goose.Version(db, *dir)
	default:
		log.Fatalf("unknown cmd %q", *cmd)
	}
	if err != nil {
		log.Fatalf("goose %s: %v", *cmd, err)
	}
}

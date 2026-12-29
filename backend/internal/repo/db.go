// Package repo 仓储层：唯一允许访问数据库的地方（19 号 M2），只写 GORM 链式 API。
package repo

import (
	stdlog "log"
	"log/slog"
	"os"
	"time"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"monitoring/backend/internal/sqlstats"
)

// SlowThreshold 单条 SQL 慢查询阈值（19 号 M5）。
const SlowThreshold = 100 * time.Millisecond

// Open 建立 GORM 连接：日志经 sqlstats.CountingLogger 计数并告警慢查询，参数值不进日志。
func Open(dsn, env string, log *slog.Logger) (*gorm.DB, error) {
	level := gormlogger.Warn
	if env == "dev" {
		level = gormlogger.Info
	}
	base := gormlogger.New(stdlog.New(os.Stderr, "", stdlog.LstdFlags), gormlogger.Config{
		SlowThreshold:             0, // 慢查询统一由 CountingLogger 用 slog 输出，避免双阈值双日志
		LogLevel:                  level,
		ParameterizedQueries:      true, // 日志与错误里只出现占位符，不出现参数值
		IgnoreRecordNotFoundError: true,
	})
	cfg := &gorm.Config{
		Logger: sqlstats.CountingLogger{
			Base: base,
			Slow: SlowThreshold,
			Log:  log,
		},
		NowFunc:        func() time.Time { return time.Now().Local() },
		TranslateError: true, // 驱动错误转 gorm.ErrDuplicatedKey 等，便于 repo 归一成领域错误
	}
	db, err := gorm.Open(mysql.Open(dsn), cfg)
	if err != nil {
		return nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(20)
	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetConnMaxLifetime(time.Hour)
	return db, nil
}

package sqlstats_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	gormlogger "gorm.io/gorm/logger"

	"monitoring/backend/internal/sqlstats"
)

// ParamsFilter 必须让 GORM 返回占位符 SQL（不内联参数值）。
func TestParamsFilterKeepsPlaceholders(t *testing.T) {
	l := sqlstats.CountingLogger{}
	sql, params := l.ParamsFilter(context.Background(), "SELECT * FROM devices WHERE id = ?", 42)
	if sql != "SELECT * FROM devices WHERE id = ?" {
		t.Fatalf("SQL 被改写: %q", sql)
	}
	if params != nil {
		t.Fatalf("参数不应返回: %v", params)
	}
}

// fc 按需求值：非慢查询且不输出日志时不调用；慢查询时只调用一次（避免重复 Explain 与就地改参）。
func TestTraceLazyFc(t *testing.T) {
	l := sqlstats.CountingLogger{Slow: 100 * time.Millisecond}
	calls := 0
	fc := func() (string, int64) {
		calls++
		return "SELECT 1", 1
	}
	l.Trace(context.Background(), time.Now(), fc, nil)
	if calls != 0 {
		t.Fatalf("非慢查询不应求值 SQL，实际调用 %d 次", calls)
	}
	slowCalls := 0
	slowFc := func() (string, int64) {
		slowCalls++
		return "SELECT 1", 1
	}
	slowLogger := sqlstats.CountingLogger{
		Slow: 100 * time.Millisecond,
		Log:  slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
	}
	slowLogger.Trace(context.Background(), time.Now().Add(-time.Second), slowFc, nil)
	if slowCalls != 1 {
		t.Fatalf("慢查询时 fc 调用 %d 次（应 1）", slowCalls)
	}
}

// 慢查询：计数 + 日志只有占位符，不含参数值；Base 为 nil 不 panic。
func TestTraceSlowLogRedacted(t *testing.T) {
	buf := &bytes.Buffer{}
	counter := &sqlstats.Counter{}
	ctx := sqlstats.WithCounter(context.Background(), counter)
	l := sqlstats.CountingLogger{
		Slow: 100 * time.Millisecond,
		Log:  slog.New(slog.NewTextHandler(buf, nil)),
	}
	l.Trace(ctx, time.Now().Add(-200*time.Millisecond), func() (string, int64) {
		return "SELECT * FROM devices WHERE id = ?", 3
	}, nil)
	if counter.Count() != 1 || counter.Slow() != 1 {
		t.Fatalf("count=%d slow=%d（应 1/1）", counter.Count(), counter.Slow())
	}
	if counter.Duration() < 190*time.Millisecond {
		t.Fatalf("累计耗时=%v（应 ≥190ms）", counter.Duration())
	}
	out := buf.String()
	if !strings.Contains(out, "id = ?") {
		t.Fatalf("日志缺少占位符 SQL：%s", out)
	}
	if strings.Contains(out, "42") {
		t.Fatalf("日志包含参数值：%s", out)
	}
}

// Slow<=0 时不产生慢日志；LogMode 换级别不丢计数能力。
func TestTraceNoSlowWhenDisabled(t *testing.T) {
	buf := &bytes.Buffer{}
	counter := &sqlstats.Counter{}
	ctx := sqlstats.WithCounter(context.Background(), counter)
	l := sqlstats.CountingLogger{Slow: 0, Log: slog.New(slog.NewTextHandler(buf, nil))}.LogMode(gormlogger.Warn)
	l.Trace(ctx, time.Now().Add(-time.Second), func() (string, int64) { return "SELECT 1", 1 }, nil)
	if counter.Count() != 1 || counter.Slow() != 0 {
		t.Fatalf("count=%d slow=%d（应 1/0）", counter.Count(), counter.Slow())
	}
	if buf.Len() != 0 {
		t.Fatalf("关闭慢查询后不应有日志：%s", buf.String())
	}
}

// 没有 counter 的 context 不 panic（迁移、后台任务）。
func TestTraceWithoutCounter(t *testing.T) {
	sqlstats.CountingLogger{Slow: time.Millisecond}.Trace(context.Background(), time.Now(), func() (string, int64) {
		return "SELECT 1", 1
	}, nil)
}

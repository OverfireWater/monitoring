// Package sqlstats 统计单请求的 SQL 条数、耗时与慢查询（19 号 M5）。
// 日志只输出占位符 SQL（? 参数），不输出绑定参数值。
package sqlstats

import (
	"context"
	"log/slog"
	"sync"
	"time"

	gormlogger "gorm.io/gorm/logger"
)

// Counter 单请求的 SQL 计量器，挂在 context 上，由 CountingLogger 累加。
type Counter struct {
	mu      sync.Mutex
	count   int
	slow    int
	elapsed time.Duration
}

// Inc 记录一条 SQL；slow 表示该条超过慢查询阈值。
func (c *Counter) Inc(d time.Duration, slow bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.count++
	c.elapsed += d
	if slow {
		c.slow++
	}
}

// Count 返回本请求已执行的 SQL 条数。
func (c *Counter) Count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.count
}

// Slow 返回本请求超过慢查询阈值的 SQL 条数。
func (c *Counter) Slow() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.slow
}

// Duration 返回本请求 SQL 累计耗时。
func (c *Counter) Duration() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.elapsed
}

type ctxKey struct{}

// WithCounter 把计量器挂到 context（仓储层用 WithContext 传下去）。
func WithCounter(ctx context.Context, c *Counter) context.Context {
	return context.WithValue(ctx, ctxKey{}, c)
}

// FromContext 取出计量器；没有则返回 nil（如迁移、后台任务）。
func FromContext(ctx context.Context) *Counter {
	c, _ := ctx.Value(ctxKey{}).(*Counter)
	return c
}

// CountingLogger 包一层 GORM logger：计数 + 慢查询告警 + 参数化 SQL。
// 实现 gorm.ParamsFilter，使 GORM 传给 Trace 的 fc() 返回占位符 SQL（不含参数值）。
type CountingLogger struct {
	Base gormlogger.Interface
	Slow time.Duration
	Log  *slog.Logger
}

// ParamsFilter 告诉 GORM 不要内联参数值（GORM 会优先调用本方法，见 callbacks.go）。
func (l CountingLogger) ParamsFilter(_ context.Context, sql string, _ ...any) (string, []any) {
	return sql, nil
}

func (l CountingLogger) LogMode(level gormlogger.LogLevel) gormlogger.Interface {
	return CountingLogger{Base: l.base(), Slow: l.Slow, Log: l.Log}
}

func (l CountingLogger) Info(ctx context.Context, msg string, data ...any) {
	l.base().Info(ctx, msg, data...)
}

func (l CountingLogger) Warn(ctx context.Context, msg string, data ...any) {
	l.base().Warn(ctx, msg, data...)
}

func (l CountingLogger) Error(ctx context.Context, msg string, data ...any) {
	l.base().Error(ctx, msg, data...)
}

// Trace 由 GORM 每执行一条 SQL 调用一次。fc 只调用一次，避免重复 Explain 与副作用。
func (l CountingLogger) Trace(ctx context.Context, begin time.Time, fc func() (string, int64), err error) {
	elapsed := time.Since(begin)
	slow := l.Slow > 0 && elapsed > l.Slow
	if c := FromContext(ctx); c != nil {
		c.Inc(elapsed, slow)
	}
	var helper onceFunc
	if slow && l.Log != nil {
		sql, rows := helper.do(fc)
		l.Log.Warn("慢查询", "duration_ms", elapsed.Milliseconds(), "rows", rows, "sql", sql)
	}
	l.base().Trace(ctx, begin, helper.wrap(fc), err)
}

func (l CountingLogger) base() gormlogger.Interface {
	if l.Base == nil {
		return gormlogger.Discard
	}
	return l.Base
}

// onceFunc 保证 fc 只执行一次（GORM 与自定义日志都需要同一份结果）。
type onceFunc struct {
	done bool
	sql  string
	rows int64
}

func (o *onceFunc) do(fc func() (string, int64)) (string, int64) {
	if !o.done {
		o.sql, o.rows = fc()
		o.done = true
	}
	return o.sql, o.rows
}

func (o *onceFunc) wrap(fc func() (string, int64)) func() (string, int64) {
	return func() (string, int64) { return o.do(fc) }
}

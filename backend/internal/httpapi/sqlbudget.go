package httpapi

import (
	"log/slog"
	"sync/atomic"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/sqlstats"
)

// budgetHook 供测试注入：超预算时调用，测试据此判失败（19 号 M5/V4）。原子读写，支持并发用例。
type budgetHookFunc func(c *gin.Context, count, budget int)

var budgetHook atomic.Pointer[budgetHookFunc]

// SetBudgetHook 设置超预算回调（测试专用；生产不设置，只打日志）。
func SetBudgetHook(fn func(c *gin.Context, count, budget int)) {
	if fn == nil {
		budgetHook.Store(nil)
		return
	}
	hook := budgetHookFunc(fn)
	budgetHook.Store(&hook)
}

// sqlBudgetKey 路由级预算覆盖键：路由在 handler 之前 c.Set 该键即可抬高/降低本路由预算。
const sqlBudgetKey = "sqlBudgetOverride"

// SQLBudgetFor 路由级预算覆盖（比分组默认更精确，例如 /enroll 因准入判定天然多几条）。
func SQLBudgetFor(budget int) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Set(sqlBudgetKey, budget)
		c.Next()
	}
}

// SQLBudget 给每个请求挂 SQL 计量器：请求结束时记录 sql_count / sql_duration_ms，
// 超预算打 warn 并触发 hook（19 号 M5）。defer 保证 panic 路径也会记录。
func SQLBudget(budget int, log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		counter := &sqlstats.Counter{}
		c.Request = c.Request.WithContext(sqlstats.WithCounter(c.Request.Context(), counter))
		defer func() {
			// eff 是本请求的生效预算：路由级覆盖只改副本，绝不回写闭包参数，
			// 否则覆盖值会泄漏到后续请求并被并发读（N1：DATA RACE）。
			eff := budget
			if v, ok := c.Get(sqlBudgetKey); ok {
				if b, isInt := v.(int); isInt && b > 0 {
					eff = b
				}
			}
			count := counter.Count()
			fields := []any{
				"route_group", c.GetString("routeGroup"),
				"path", c.FullPath(),
				"sql_count", count,
				"slow_count", counter.Slow(),
				"sql_duration_ms", counter.Duration().Milliseconds(),
			}
			if eff > 0 && count > eff {
				if log != nil {
					log.Warn("SQL 条数超预算", append(fields, "budget", eff)...)
				}
				if hook := budgetHook.Load(); hook != nil {
					(*hook)(c, count, eff)
				}
				return
			}
			if log != nil {
				log.Debug("sql budget", fields...)
			}
		}()
		c.Next()
	}
}

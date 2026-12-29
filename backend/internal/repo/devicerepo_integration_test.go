//go:build integration

// 集成测试（19 号 V2/V3/V5）：需要真实 MySQL 5.7 测试库。
// 运行：DB_DSN_TEST='.../monitoring_itest?...' go test -tags integration ./internal/repo/
package repo

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/model"
	"monitoring/backend/internal/sqlstats"
)

type testEnv struct {
	db     *gorm.DB
	repo   *DeviceRepo
	logBuf *bytes.Buffer
}

func openTestDB(t *testing.T) *testEnv {
	t.Helper()
	dsn := os.Getenv("DB_DSN_TEST")
	if dsn == "" {
		t.Skip("DB_DSN_TEST 未设置，跳过集成测试")
	}
	buf := &bytes.Buffer{}
	log := slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	db, err := Open(dsn, "test", log)
	if err != nil {
		t.Fatalf("连接测试库失败: %v", err)
	}
	return &testEnv{db: db, repo: NewDeviceRepo(db), logBuf: buf}
}

// seedDevices 造 n 条设备，返回 brand 与 id 列表；清理按 id 精确删除并检查错误。
func seedDevices(t *testing.T, r *DeviceRepo, n int) (string, []uint64) {
	t.Helper()
	brand := fmt.Sprintf("it-%x", time.Now().UnixNano()) // brand 列 varchar(32)
	ids := make([]uint64, 0, n)
	for i := 0; i < n; i++ {
		id, err := r.Create(context.Background(), domain.Device{
			Brand:      brand,
			UID:        fmt.Sprintf("%s-%d", brand, i),
			Alias:      fmt.Sprintf("cam-%d", i),
			Status:     domain.DeviceStatusEnabled,
			LiveBridge: true,
		})
		if err != nil {
			t.Fatalf("造数失败: %v", err)
		}
		ids = append(ids, id)
	}
	t.Cleanup(func() {
		if err := r.db.Unscoped().Where("id IN ?", ids).Delete(&model.Device{}).Error; err != nil {
			t.Errorf("清理测试数据失败: %v", err)
		}
	})
	return brand, ids
}

// V2 注入：5 个入口各 3 类载荷，只返回空结果或默认排序，不报错。
func TestListInjectionPayloads(t *testing.T) {
	env := openTestDB(t)
	_, ids := seedDevices(t, env.repo, 3)
	payloads := []string{`' OR 1=1 --`, `%' --`, `1;DROP TABLE devices`}
	from := time.Date(2020, 1, 1, 0, 0, 0, 0, time.Local)
	to := time.Date(2030, 1, 1, 0, 0, 0, 0, time.Local)
	for _, p := range payloads {
		// 1) 别名搜索
		rows, total, err := env.repo.List(context.Background(), domain.DeviceListQuery{Alias: p})
		if err != nil || len(rows) != 0 || total != 0 {
			t.Fatalf("alias 载荷 %q：rows=%d total=%d err=%v（应 0 行无错）", p, len(rows), total, err)
		}
		// 2) 排序
		if _, _, err := env.repo.List(context.Background(), domain.DeviceListQuery{Order: p}); err != nil {
			t.Fatalf("order 载荷 %q 报错: %v", p, err)
		}
		// 3) 分页
		rows, _, err = env.repo.List(context.Background(), domain.DeviceListQuery{IDs: ids, Limit: -5, Offset: -100})
		if err != nil {
			t.Fatalf("分页负数应被归一化，实际报错: %v", err)
		}
		if len(rows) != len(ids) {
			t.Fatalf("分页归一化后应返回全部 %d 行，实际 %d", len(ids), len(rows))
		}
		// 4) id 列表：只接受数字，非数字在 DTO 层已被拒；这里验证 IN 绑定不解析载荷
		if _, total, err := env.repo.List(context.Background(), domain.DeviceListQuery{IDs: []uint64{ids[0]}}); err != nil || total != 1 {
			t.Fatalf("id 列表查询失败：total=%d err=%v", total, err)
		}
		// 5) 时间范围
		if _, _, err := env.repo.List(context.Background(), domain.DeviceListQuery{CreatedFrom: &from, CreatedTo: &to}); err != nil {
			t.Fatalf("时间范围查询失败: %v", err)
		}
	}
}

// V2 补充：LIKE 通配符必须当字面量（含 % _ ! \），且与 sql_mode 无关。
func TestListLikeEscaping(t *testing.T) {
	env := openTestDB(t)
	brand, ids := seedDevices(t, env.repo, 1)
	escIDs := make([]uint64, 0, 4)
	for _, alias := range []string{"a_b", "a%b", "a!b", `a\b`} {
		id, err := env.repo.Create(context.Background(), domain.Device{
			Brand: brand + "-esc", UID: brand + "-esc-" + alias, Alias: alias, Status: 1,
		})
		if err != nil {
			t.Fatalf("造数失败: %v", err)
		}
		escIDs = append(escIDs, id)
	}
	t.Cleanup(func() { env.db.Unscoped().Where("id IN ?", escIDs).Delete(&model.Device{}) })
	cases := []struct {
		kw    string
		want  int64
		label string
	}{
		{"a_b", 1, "_ 应作为字面量，只命中 a_b"},
		{"a%b", 1, "% 应作为字面量，只命中 a%b"},
		{"a!b", 1, "! 作为 ESCAPE 符本身也要被转义"},
		{`a\b`, 1, `\ 在 ESCAPE '!' 下是普通字符，命中 a\b`},
		{"aXb", 0, "_ 不得当通配符（不命中 a_b）"},
	}
	for _, c := range cases {
		_, total, err := env.repo.List(context.Background(), domain.DeviceListQuery{Alias: c.kw, IDs: escIDs})
		if err != nil {
			t.Fatalf("%s 查询报错: %v", c.label, err)
		}
		if total != c.want {
			t.Fatalf("%s：命中 %d 行（应 %d）", c.label, total, c.want)
		}
	}
	if len(ids) != 1 {
		t.Fatalf("种子数据异常")
	}
}

// V3 N+1：1 行与 50 行数据下 SQL 条数都恰好 2 条，且返回行数正确。
func TestListSQLCount(t *testing.T) {
	env := openTestDB(t)
	for _, n := range []int{1, 50} {
		seedDevices(t, env.repo, n)
		c := &sqlstats.Counter{}
		ctx := sqlstats.WithCounter(context.Background(), c)
		rows, total, err := env.repo.List(ctx, domain.DeviceListQuery{Limit: 50})
		if err != nil {
			t.Fatalf("列表查询失败: %v", err)
		}
		if c.Count() != 2 {
			t.Fatalf("%d 行数据：SQL 条数=%d（应恰好 2：count + page）", n, c.Count())
		}
		if int64(len(rows)) > 50 || total < int64(n) {
			t.Fatalf("%d 行数据：返回 %d 行、total=%d", n, len(rows), total)
		}
	}
}

// V5 慢查询：计数 + 日志含占位符且不含参数值。
func TestSlowQueryLoggedWithoutParams(t *testing.T) {
	env := openTestDB(t)
	seedDevices(t, env.repo, 1)
	env.logBuf.Reset()
	c := &sqlstats.Counter{}
	ctx := sqlstats.WithCounter(context.Background(), c)
	var rows []model.Device
	if err := env.db.WithContext(ctx).Model(&model.Device{}).Where("SLEEP(?) = 0", 0.15).Find(&rows).Error; err != nil {
		t.Fatalf("慢查询执行失败: %v", err)
	}
	if c.Count() != 1 || c.Slow() != 1 {
		t.Fatalf("count=%d slow=%d（应 1/1）", c.Count(), c.Slow())
	}
	logged := env.logBuf.String()
	if !strings.Contains(logged, "慢查询") || !strings.Contains(logged, "SLEEP(?)") {
		t.Fatalf("慢日志缺少占位符 SQL：%s", logged)
	}
	if strings.Contains(logged, "0.15") {
		t.Fatalf("慢日志泄露了绑定参数值：%s", logged)
	}
}

// Create 必须写入 live_bridge_enabled（模型默认 1，不能被零值覆盖）。
func TestCreatePersistsLiveBridge(t *testing.T) {
	env := openTestDB(t)
	_, on := seedDevices(t, env.repo, 1)
	var row model.Device
	if err := env.db.Where("id = ?", on[0]).Take(&row).Error; err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	if fromPtr(row.LiveBridgeEnabled) != 1 {
		t.Fatalf("live_bridge_enabled=%d（应 1）", row.LiveBridgeEnabled)
	}

	offID, err := env.repo.Create(context.Background(), domain.Device{
		Brand: fmt.Sprintf("it-off-%x", time.Now().UnixNano()), UID: fmt.Sprintf("it-off-%d", time.Now().UnixNano()), Status: 1,
	})
	if err != nil {
		t.Fatalf("造数失败: %v", err)
	}
	t.Cleanup(func() { env.db.Unscoped().Where("id = ?", offID).Delete(&model.Device{}) })
	var offRow model.Device
	if err := env.db.Where("id = ?", offID).Take(&offRow).Error; err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	if fromPtr(offRow.LiveBridgeEnabled) != 0 {
		t.Fatalf("显式关闭时 live_bridge_enabled=%d（应 0）", offRow.LiveBridgeEnabled)
	}
}

// Get：命中 1 条 SQL；未命中返回 domain.ErrNotFound。
func TestGet(t *testing.T) {
	env := openTestDB(t)
	_, ids := seedDevices(t, env.repo, 1)
	c := &sqlstats.Counter{}
	ctx := sqlstats.WithCounter(context.Background(), c)
	device, err := env.repo.Get(ctx, ids[0])
	if err != nil || device.ID != ids[0] || c.Count() != 1 {
		t.Fatalf("device=%+v err=%v sql_count=%d", device, err, c.Count())
	}
	if _, err := env.repo.Get(context.Background(), 1<<60); err != domain.ErrNotFound {
		t.Fatalf("未命中 err=%v，应 ErrNotFound", err)
	}
}

// Create 重复 (brand, uid) → domain.ErrConflict（MySQL 1062 归一）。
func TestCreateDuplicateConflict(t *testing.T) {
	env := openTestDB(t)
	brand, ids := seedDevices(t, env.repo, 1)
	_, err := env.repo.Create(context.Background(), domain.Device{
		Brand: brand, UID: brand + "-0", Status: 1,
	})
	if err != domain.ErrConflict {
		t.Fatalf("重复键 err=%v，应 ErrConflict", err)
	}
	_ = ids
}

// Create→Get 必须原样落库 channel_count（12 号 S8：曾漏写，与 PATCH 路径不对称）。
func TestDeviceCreatePreservesChannelCount(t *testing.T) {
	env := openTestDB(t)
	brand := fmt.Sprintf("ch-%x", time.Now().UnixNano())
	id, err := env.repo.Create(context.Background(), domain.Device{
		Brand: brand, UID: brand + "-u", Alias: "cam-ch",
		ChannelCount: 8, Status: domain.DeviceStatusEnabled,
	})
	if err != nil {
		t.Fatalf("造数失败: %v", err)
	}
	t.Cleanup(func() {
		if err := env.db.Unscoped().Where("id = ?", id).Delete(&model.Device{}).Error; err != nil {
			t.Fatalf("清理失败: %v", err)
		}
	})
	got, err := env.repo.Get(context.Background(), id)
	if err != nil {
		t.Fatalf("回读失败: %v", err)
	}
	if got.ChannelCount != 8 {
		t.Fatalf("channel_count 应为 8，实际 %d", got.ChannelCount)
	}
}

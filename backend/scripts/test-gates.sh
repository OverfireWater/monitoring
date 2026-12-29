#!/usr/bin/env bash
# 门禁自测：构造违规样例，断言 check-sql.sh / check-size.sh / check-layers.sh 能拦下与放行；
# 最后跑 gofmt 与路由断言（20 号 M6 / 21 号 M5）。
# 用法：bash scripts/test-gates.sh   （0=门禁行为符合预期）
set -uo pipefail
cd "$(dirname "$0")/.."

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
fail=0

mk() { # mk <相对路径>  （内容来自 stdin）
  mkdir -p "$work/$(dirname "$1")"
  cat >"$work/$1"
}

reset_work() { rm -rf "$work"; mkdir -p "$work/internal/repo" "$work/cmd"; }

run_sql() {
  CHECK_SQL_ROOT="$work" bash scripts/check-sql.sh >"$work/out.log" 2>&1
  echo $?
}

expect_fail_sql() { # expect_fail_sql <名称> <期望出现的文件> <期望出现的规则片段>
  local name="$1" file="$2" rule="$3" code
  code=$(run_sql)
  if [ "$code" -ne 1 ]; then
    echo "[失败] 应被拦下却通过：$name"
    fail=1
    return
  fi
  if ! grep -q "$file" "$work/out.log"; then
    echo "[失败] 拦下了但没给出位置：$name"
    fail=1
    return
  fi
  if [ -n "$rule" ] && ! grep -q "$rule" "$work/out.log"; then
    echo "[失败] 命中的规则不是预期的「$rule」：$name"
    sed -n '1,10p' "$work/out.log"
    fail=1
    return
  fi
  echo "[通过] 拦下：$name"
}

expect_pass_sql() {
  local name="$1" code
  code=$(run_sql)
  if [ "$code" -ne 0 ]; then
    echo "[失败] 合法写法被误拦：$name"
    sed -n '1,20p' "$work/out.log"
    fail=1
    return
  fi
  echo "[通过] 放行：$name"
}

# ---------- check-sql 样例（AST 规则）----------
reset_work
mk internal/repo/bad.go <<'GO'
package repo

func bad(db dbLike, kw string) {
	db.Where(kw).Find(nil)
}
GO
expect_fail_sql "Where 变量直传" "internal/repo/bad.go" "查询子句"

reset_work
mk internal/repo/bad.go <<'GO'
package repo

func bad(db dbLike, ids string) {
	db.Where("id IN (" + ids + ")").Find(nil)
}
GO
expect_fail_sql "字符串拼接进 Where" "internal/repo/bad.go" "查询子句"

reset_work
mk internal/repo/bad.go <<'GO'
package repo

import "fmt"

func bad(db dbLike, id int) {
	db.Joins(fmt.Sprintf("JOIN devices d ON d.id = %d", id)).Find(nil)
}
GO
expect_fail_sql "Joins Sprintf" "internal/repo/bad.go" "查询子句"

reset_work
mk internal/repo/bad.go <<'GO'
package repo

import "fmt"

func bad(db dbLike, v string) {
	q := fmt.Sprintf("a = %s", v)
	db.Where(q).Find(nil)
}
GO
expect_fail_sql "两步拼接（先 Sprintf 再直传变量）" "internal/repo/bad.go" "查询子句"

reset_work
mk internal/repo/bad.go <<'GO'
package repo

func bad(db dbLike, v string) {
	s := "a = " + v
	db.Where(s).Find(nil)
}
GO
expect_fail_sql "两步拼接（先 + 再直传变量）" "internal/repo/bad.go" "查询子句"

reset_work
mk internal/repo/bad.go <<'GO'
package repo

import "strings"

func bad(db dbLike, parts []string) {
	s := strings.Join(parts, " AND ")
	db.Where(s).Find(nil)
}
GO
expect_fail_sql "strings.Join 拼接" "internal/repo/bad.go" "查询子句"

reset_work
mk internal/repo/bad.go <<'GO'
package repo

import f "fmt"

func bad(db dbLike, v string) {
	db.Where(f.Sprintf("a = %s", v)).Find(nil)
}
GO
expect_fail_sql "fmt 包别名 Sprintf" "internal/repo/bad.go" "查询子句"

reset_work
mk internal/repo/bad.go <<'GO'
package repo

import "database/sql"

type rawConn struct{ raw *sql.DB }

func (r *rawConn) q() { r.raw.Query("SELECT 1") }
GO
expect_fail_sql "非白名单名的裸 SQL Query（失效闭合）" "internal/repo/bad.go" "手写 SQL 连接"

reset_work
mk internal/api/handler/bad.go <<'GO'
package handler

type ginLike struct{}

func (g *ginLike) Query(string) string { return "" }

func bad(c *ginLike) string { return c.Query("type") }
GO
expect_fail_sql "非 gin.Context 的 .Query( 仍拦" "internal/api/handler/bad.go" "手写 SQL 连接"

reset_work
mk internal/api/handler/ok.go <<'GO'
package handler

import "github.com/gin-gonic/gin"

func ok(c *gin.Context) string { return c.Query("type") }
GO
expect_pass_sql "gin.Context 的 .Query( 放行"

reset_work
mk internal/api/handler/ok.go <<'GO'
package handler

import ginLib "github.com/gin-gonic/gin"

func ok(c *ginLib.Context) string { return c.Query("type") }
GO
expect_pass_sql "gin 别名导入的 .Query( 放行"

reset_work
mk internal/repo/bad.go <<'GO'
package repo

func bad(db dbLike) {
	db.Session(nil).Exec("DELETE FROM devices")
}
GO
expect_fail_sql "链式 Exec" "internal/repo/bad.go" "原生语句"

reset_work
mk internal/repo/bad.go <<'GO'
package repo

func bad(db dbLike, kw string) {
	db.Model(nil).Order(kw).Find(nil)
}
GO
expect_fail_sql "链式 Model().Order(变量)" "internal/repo/bad.go" "查询子句"

reset_work
mk internal/repo/bad.go <<'GO'
package repo

func bad(db dbLike, q string) {
	db.Query(q)
}
GO
expect_fail_sql "裸 SQL 连接 Query" "internal/repo/bad.go" "手写 SQL"

reset_work
mk internal/api/handler/bad.go <<'GO'
package handler

import "gorm.io/gorm"

type H struct{ DB *gorm.DB }
GO
expect_fail_sql "handler 持有 *gorm.DB" "internal/api/handler/bad.go" "gorm.DB"

reset_work
mk internal/repo/bad.go <<'GO'
package repo

import "gorm.io/gorm"

func bad(db dbLike, kw string) {
	db.Where(gorm.Expr("status = " + kw))
}
GO
expect_fail_sql "gorm.Expr 拼接" "internal/repo/bad.go" "原始表达式"

reset_work
mk internal/repo/good.go <<'GO'
package repo

import "bufio"

func good(db dbLike, q deviceQuery, sc *bufio.Scanner) {
	db.Where("alias LIKE ? ESCAPE '!'", "%"+q.Alias+"%").Where("revoked_at IS NULL").
		Order(normalizeOrder(q.Order)).Limit(20).Find(nil)
	db.Where("id IN ?", q.IDs)
	for sc.Scan() {
	}
}
GO
expect_pass_sql "参数绑定 + 常量 SQL + 白名单排序 + bufio"

# ---------- check-size 样例 ----------
reset_work
{
  echo 'package repo'
  echo
  echo 'func long() {'
  for i in $(seq 1 59); do echo "	_ = $i"; done
  echo '} // end'
} >"$work/internal/repo/long.go"
if CHECK_ROOT="$work" bash scripts/check-size.sh >"$work/size.log" 2>&1; then
  echo "[失败] 61 行函数（闭合行带注释）应被拦下"
  fail=1
else
  echo "[通过] 拦下：61 行函数（} // end）"
fi

reset_work
{ echo 'package repo'; for i in $(seq 1 301); do echo "// line $i"; done; } >"$work/internal/repo/big.go"
if CHECK_ROOT="$work" bash scripts/check-size.sh >"$work/size.log" 2>&1; then
  echo "[失败] 301 行文件应被拦下"
  fail=1
else
  echo "[通过] 拦下：301 行文件"
fi

# ---------- check-layers 样例 ----------
reset_layers() {
  rm -rf "$work"
  mkdir -p "$work/internal/domain" "$work/internal/repo" "$work/internal/api/handler" \
    "$work/internal/api/service" "$work/internal/admin" "$work/cmd"
  printf 'module monitoring/backend\n\ngo 1.26\n' >"$work/go.mod"
  printf 'package domain\n' >"$work/internal/domain/d.go"
  printf 'package repo\n' >"$work/internal/repo/r.go"
  printf 'package handler\n' >"$work/internal/api/handler/h.go"
  printf 'package service\n' >"$work/internal/api/service/s.go"
  printf 'package admin\n' >"$work/internal/admin/a.go"
}
reset_layers
if CHECK_ROOT="$work" bash scripts/check-layers.sh >"$work/layers.log" 2>&1; then
  echo "[通过] 合法分层放行"
else
  echo "[失败] 合法分层被误拦"
  sed -n '1,10p' "$work/layers.log"
  fail=1
fi

reset_layers
mk internal/api/service/s.go <<'GO'
package service

import _ "monitoring/backend/internal/repo"
GO
if CHECK_ROOT="$work" bash scripts/check-layers.sh >"$work/layers.log" 2>&1; then
  echo "[失败] service import repo 应被拦下"
  fail=1
else
  echo "[通过] 拦下：service import repo"
fi

reset_layers
mk internal/domain/d.go <<'GO'
package domain

import _ "github.com/google/uuid"
GO
if CHECK_ROOT="$work" bash scripts/check-layers.sh >"$work/layers.log" 2>&1; then
  echo "[失败] domain 依赖第三方包应被拦下"
  fail=1
else
  echo "[通过] 拦下：domain 依赖第三方包"
fi

# ---------- 仓库自身门禁 ----------
if [ -n "$(gofmt -l .)" ]; then
  echo "[失败] gofmt 不通过："
  gofmt -l .
  fail=1
else
  echo "[通过] gofmt"
fi
if ! go run ./cmd/routes -assert >/dev/null 2>&1; then
  echo "[失败] 路由断言（cmd/routes -assert）"
  fail=1
else
  echo "[通过] 路由断言"
fi

if [ "$fail" -ne 0 ]; then
  echo "门禁自测失败"
  exit 1
fi
echo "门禁自测通过"

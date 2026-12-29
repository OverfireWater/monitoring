#!/usr/bin/env bash
# 19 号 M2/V1 门禁：禁止原生 SQL、禁止变量拼接进查询子句、禁止跨层持有 *gorm.DB。
# 实现：cmd/sqlgate（go/ast 静态分析，支持跨行与链式写法）+ 一条 grep 分层规则。
# 用法：bash scripts/check-sql.sh
#      CHECK_SQL_ROOT=/tmp/x bash scripts/check-sql.sh   （扫描指定目录，供门禁自测使用）
set -uo pipefail

HERE="$(cd "$(dirname "$0")/.." && pwd)"
ROOT="${CHECK_SQL_ROOT:-$HERE}"
fail=0

if [ ! -d "$ROOT/internal" ]; then
  echo "[违规] 缺少 internal/ 目录（$ROOT）"
  exit 1
fi

# 1. AST 规则（原生语句、Scan、裸 SQL 连接、子句拼接、gorm.Expr）
if ! (cd "$HERE" && go run ./cmd/sqlgate -root "$ROOT"); then
  fail=1
fi

# 2. 分层：handler/service/httpapi 不得持有 *gorm.DB（21 号 V2）
hits=$(grep -rn '\*gorm\.DB' --include='*.go' "$ROOT/internal/api" "$ROOT/internal/admin" "$ROOT/internal/httpapi" 2>/dev/null \
  | grep -v '_test.go' || true)
if [ -n "$hits" ]; then
  echo "[违规] handler/service/httpapi 禁止 *gorm.DB"
  echo "$hits"
  fail=1
else
  echo "[通过] handler/service/httpapi 禁止 *gorm.DB"
fi

exit $fail

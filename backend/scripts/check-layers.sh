#!/usr/bin/env bash
# 21 号 M2/V1/V2 门禁：五层依赖方向与跨层禁令。
# 用法：bash scripts/check-layers.sh
#      CHECK_ROOT=/tmp/x bash scripts/check-layers.sh   （扫描指定目录，供门禁自测使用）
set -uo pipefail

ROOT="${CHECK_ROOT:-$(cd "$(dirname "$0")/.." && pwd)}"
cd "$ROOT"

fail=0
module="monitoring/backend"

check_empty() {
  local desc="$1" out="$2"
  if [ -n "$out" ]; then
    echo "[违规] $desc"
    echo "$out"
    fail=1
  else
    echo "[通过] $desc"
  fi
}

# 0. go list 必须成功；失败说明依赖不可解析，不能当作「通过」
if ! deps_all=$(go list -deps ./internal/... 2>&1); then
  echo "[违规] go list 失败（依赖不可解析，门禁无法判定）："
  echo "$deps_all" | head -5
  exit 1
fi

# 1. repo 不得依赖 api/admin
check_empty "repo 不依赖 api/admin" \
  "$(go list -deps ./internal/repo/... 2>/dev/null | grep -E "^${module}/internal/(api|admin)" || true)"

# 2. domain 只依赖标准库（go list -deps 与 go list std 求差集）
std_list=$(go list std 2>/dev/null)
domain_deps=$(go list -deps ./internal/domain/... 2>/dev/null | grep -v "^${module}/internal/domain$" | grep -v '^vendor/' || true)
domain_nonstd=$(comm -23 <(printf '%s\n' "$domain_deps" | sort -u) <(printf '%s\n' "$std_list" | sort -u) || true)
check_empty "domain 只依赖标准库" "$domain_nonstd"

# 3. handler 与 service 不 import repo 实现包
check_empty "handler 不 import repo" \
  "$(grep -rn "${module}/internal/repo" --include='*.go' internal/api/handler internal/admin/handler 2>/dev/null | grep -v '_test.go' || true)"
check_empty "service 不 import repo" \
  "$(grep -rn "${module}/internal/repo" --include='*.go' internal/api/service internal/admin/service 2>/dev/null | grep -v '_test.go' || true)"

# 4. api 与 admin 互不 import
check_empty "api 不 import admin" \
  "$(grep -rn "${module}/internal/admin" internal/api 2>/dev/null || true)"
check_empty "admin 不 import api" \
  "$(grep -rn "${module}/internal/api" internal/admin 2>/dev/null || true)"

# 5. *gorm.DB 只允许出现在 repo / model / infra / cmd
check_empty "*gorm.DB 只在 repo/model/infra/cmd" \
  "$(grep -rn '\*gorm\.DB' internal --include='*.go' 2>/dev/null \
     | grep -v '^internal/repo/' | grep -v '^internal/model/' | grep -v '^internal/infra/' \
     | grep -v '_test.go' || true)"

exit $fail

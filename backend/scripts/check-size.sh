#!/usr/bin/env bash
# 21 号 M3 门禁：文件与函数粒度、包文件数、禁用聚合式文件名。
# 用法：bash scripts/check-size.sh          （0=通过，1=有违规）
#      CHECK_ROOT=/tmp/x bash scripts/check-size.sh   （扫描指定目录，供门禁自测使用）
set -uo pipefail

ROOT="${CHECK_ROOT:-$(cd "$(dirname "$0")/.." && pwd)}"
cd "$ROOT"

MAX_FILE=300
MAX_FUNC=60
MAX_PKG_FILES=12
fail=0

[ -d internal ] || { echo "[违规] 缺少 internal/ 目录（$ROOT）"; exit 1; }

# 1. 单文件行数（含测试文件，M3 未给测试例外）
while IFS= read -r file; do
  lines=$(wc -l <"$file")
  if [ "$lines" -gt "$MAX_FILE" ]; then
    echo "[违规] $file 有 $lines 行（上限 $MAX_FILE）"
    fail=1
  fi
done < <(find internal cmd -name '*.go' | sort)

# 2. 单函数行数：顶层 func 到行首 '}'（允许行尾注释）；超限直接判失败
func_hits=$(find internal cmd -name '*.go' -print0 | xargs -0 awk -v max="$MAX_FUNC" '
  FNR == 1 { start = 0 }
  /^func / { start = FNR; name = $0 }
  start && /^}[[:space:]]*(\/\/.*|\/\*.*\*\/)?[[:space:]]*$/ {
    len = FNR - start + 1
    if (len > max) printf "[违规] %s:%d 函数 %d 行（上限 %d）%s\n", FILENAME, start, len, max, name
    start = 0
  }
')
if [ -n "$func_hits" ]; then
  echo "$func_hits"
  fail=1
fi

# 3. 单包非测试文件数
while IFS= read -r dir; do
  count=$(find "$dir" -maxdepth 1 -name '*.go' ! -name '*_test.go' | wc -l)
  if [ "$count" -gt "$MAX_PKG_FILES" ]; then
    echo "[违规] $dir 有 $count 个非测试文件（上限 $MAX_PKG_FILES）"
    fail=1
  fi
done < <(find internal cmd -type d | sort)

# 4. 禁用聚合式文件名
banned=$(find internal cmd \( -name 'handlers.go' -o -name 'services.go' -o -name 'utils.go' -o -name 'helpers.go' \) | sort)
if [ -n "$banned" ]; then
  echo "[违规] 出现聚合式命名文件："
  echo "$banned"
  fail=1
fi

if [ "$fail" -eq 0 ]; then
  echo "[通过] 文件/函数/包粒度与命名规则（≤${MAX_FILE} 行、≤${MAX_FUNC} 行、≤${MAX_PKG_FILES} 文件）"
fi
exit $fail

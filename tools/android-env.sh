#!/usr/bin/env bash
# 安卓运行环境唯一入口：导出变量 + 固定 AVD 启停 + 只读状态查询。
# 用法：
#   bash tools/android-env.sh avd-start
#   bash tools/android-env.sh avd-stop
#   bash tools/android-env.sh status
#   source tools/android-env.sh     # 只导出环境变量（不执行子命令、不改调用方 shell 选项）
if [ "${BASH_SOURCE[0]}" != "$0" ]; then
  SOURCED=1
else
  SOURCED=0
  set -euo pipefail
fi

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# Android SDK：优先 ANDROID_SDK_DIR，其次 ANDROID_SDK_ROOT / ANDROID_HOME。
SDK_DIR="${ANDROID_SDK_DIR:-${ANDROID_SDK_ROOT:-${ANDROID_HOME:-}}}"
if [ -z "$SDK_DIR" ] || [ ! -d "$SDK_DIR" ]; then
  echo "未找到 Android SDK：请先设置 ANDROID_SDK_DIR（或 ANDROID_SDK_ROOT / ANDROID_HOME）" >&2
  if [ "${SOURCED:-0}" = "1" ]; then return 1; else exit 1; fi
fi

export ANDROID_SDK_ROOT="$SDK_DIR"
export ANDROID_HOME="$SDK_DIR"
export ANDROID_AVD_HOME="$ROOT/runtime/android/avd"
export PATH="$ANDROID_SDK_ROOT/platform-tools:$ANDROID_SDK_ROOT/build-tools/35.0.0:$PATH"

AVD_NAME="monitor"
PORT="5556"
SERIAL="emulator-$PORT"
EMULATOR="$ANDROID_SDK_ROOT/emulator/emulator"
BOOT_TARGET_SECONDS=120
BOOT_TIMEOUT_SECONDS=180
LOG_DIR="$ROOT/runtime/$(date +%Y/%m/%d)/android-emulator"

# 读出当前在线的设备序列号（不含表头）。
list_devices() {
  adb devices | awk 'NR > 1 && $2 == "device" { print $1 }'
}

# 该序列号是否仍出现在 adb devices（含 offline 等中间状态）——avd-stop 退出前必须消失。
serial_listed() {
  adb devices | awk 'NR > 1 { print $1 }' | grep -qx "$1"
}

avd_start() {
  mkdir -p "$LOG_DIR"
  local log_file
  log_file="$LOG_DIR/emulator-$(date +%H%M%S).log"

  if serial_listed "$SERIAL"; then
    echo "FAIL: $SERIAL 已在 adb devices 中（含 offline），先执行 avd-stop" >&2
    return 1
  fi
  if [ ! -x "$EMULATOR" ]; then
    echo "FAIL: 找不到 $EMULATOR" >&2
    return 1
  fi

  echo "== avd-start == AVD=$AVD_NAME port=$PORT log=$log_file"
  SECONDS=0
  "$EMULATOR" -avd "$AVD_NAME" -port "$PORT" -no-window -no-audio \
    -no-boot-anim -no-snapshot -gpu swiftshader_indirect \
    -camera-back none -camera-front none >"$log_file" 2>&1 &
  local emu_pid=$!
  echo "pid=$emu_pid"
  echo "$emu_pid" > "$LOG_DIR/emulator.pid"

  local booted=""
  while [ "$SECONDS" -lt "$BOOT_TIMEOUT_SECONDS" ]; do
    if ! kill -0 "$emu_pid" 2>/dev/null; then
      echo "FAIL: 模拟器进程在启动完成前退出（${SECONDS}s）" >&2
      tail -n 20 "$log_file" >&2
      return 1
    fi
    booted="$(adb -s "$SERIAL" shell getprop sys.boot_completed 2>/dev/null | tr -d '\r' || true)"
    if [ "$booted" = "1" ]; then
      break
    fi
    sleep 2
  done

  if [ "$booted" != "1" ]; then
    echo "FAIL: 等待 sys.boot_completed=1 超时（${BOOT_TIMEOUT_SECONDS}s 兜底上限）" >&2
    tail -n 20 "$log_file" >&2
    return 1
  fi

  local elapsed=$SECONDS
  if [ "$elapsed" -gt "$BOOT_TARGET_SECONDS" ]; then
    echo "sys.boot_completed=1 但耗时 ${elapsed}s，超过 ${BOOT_TARGET_SECONDS}s 验收门槛" >&2
    return 1
  fi
  echo "sys.boot_completed=1 ($SERIAL, ${elapsed}s)"
  echo "OK: avd-start 完成（门槛 ${BOOT_TARGET_SECONDS}s，兜底 ${BOOT_TIMEOUT_SECONDS}s）"
}

avd_stop() {
  local pid_file="$LOG_DIR/emulator.pid"
  local pid=""
  if [ -f "$pid_file" ]; then
    pid="$(cat "$pid_file")"
  fi

  local was_listed=0
  if serial_listed "$SERIAL"; then
    was_listed=1
    echo "== avd-stop == 发送 emu kill"
    adb -s "$SERIAL" emu kill >/dev/null 2>&1 || true
  else
    echo "== avd-stop == $SERIAL 未在线"
  fi

  local waited=0
  while serial_listed "$SERIAL"; do
    if [ "$waited" -ge 30 ]; then
      echo "FAIL: 30s 内 $SERIAL 未从 adb devices 消失" >&2
      return 1
    fi
    sleep 1
    waited=$((waited + 1))
  done

  if [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; then
    waited=0
    while kill -0 "$pid" 2>/dev/null && [ "$waited" -lt 10 ]; do
      sleep 1
      waited=$((waited + 1))
    done
    if kill -0 "$pid" 2>/dev/null; then
      kill "$pid" 2>/dev/null || true
      sleep 2
    fi
    if kill -0 "$pid" 2>/dev/null; then
      kill -9 "$pid" 2>/dev/null || true
      sleep 1
    fi
  fi
  rm -f "$pid_file"

  if [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; then
    echo "FAIL: 模拟器进程 $pid 仍存活" >&2
    return 1
  fi
  if [ "$was_listed" = 1 ]; then
    echo "OK: $SERIAL 已下线，模拟器进程已退出"
  else
    if pgrep -f 'qemu[-]system' >/dev/null 2>&1; then
      echo "OK: $SERIAL 未在线，但仍有 qemu 进程（无 pid 文件）：" >&2
      pgrep -af 'qemu[-]system' >&2
      return 1
    fi
    echo "OK: $SERIAL 未在线，无需停止；无模拟器进程残留"
  fi
}

status() {
  echo "== adb devices -l =="
  adb devices -l
  echo

  local serial model release sdk abilist webview
  for serial in $(list_devices); do
    echo "== $serial =="
    model="$(adb -s "$serial" shell getprop ro.product.model 2>/dev/null | tr -d '\r' || true)"
    release="$(adb -s "$serial" shell getprop ro.build.version.release 2>/dev/null | tr -d '\r' || true)"
    sdk="$(adb -s "$serial" shell getprop ro.build.version.sdk 2>/dev/null | tr -d '\r' || true)"
    abilist="$(adb -s "$serial" shell getprop ro.product.cpu.abilist 2>/dev/null | tr -d '\r' || true)"
    webview="$(adb -s "$serial" shell dumpsys webviewupdate 2>/dev/null | grep -m1 'Current WebView package' | tr -d '\r' || true)"
    echo "model=$model"
    echo "release=$release sdk=$sdk"
    echo "cpu.abilist=$abilist"
    echo "webview=${webview:-<无输出>}"
    echo
  done
}

if [ "$SOURCED" = 1 ]; then
  return 0
fi

case "${1:-}" in
  avd-start) avd_start ;;
  avd-stop) avd_stop ;;
  status) status ;;
  *)
    echo "用法: $0 {avd-start|avd-stop|status}" >&2
    exit 1
    ;;
esac

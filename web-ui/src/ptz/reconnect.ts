// 断线与重连（16 号 M6）：
// - 触发：状态变 disconnected 或心跳超时 10 s
// - 指数退避 1/2/4/8 s，最多 4 次；期间显示「重连中（第 n/4 次）」
// - 失败后手动重试；切网（Wi-Fi ↔ 4G）立即重连一次，**不占用**退避预算
export const HEARTBEAT_TIMEOUT_MS = 10_000
export const BACKOFF_MS = [1000, 2000, 4000, 8000]
export const MAX_ATTEMPTS = 4

export type ReconnectState =
  | { kind: 'idle' }
  | { kind: 'waiting'; attempt: number; delayMs: number }
  | { kind: 'retrying'; attempt: number }
  | { kind: 'failed'; attempts: number }

// ReconnectPolicy 纯状态机：不自己起定时器，由调用方按 delayMs 调度，便于测试。
export class ReconnectPolicy {
  private attempts = 0

  // onDisconnected 消耗一次退避预算；预算用尽后进入 failed（终态，需 retry()）。
  onDisconnected(): ReconnectState {
    if (this.attempts >= MAX_ATTEMPTS) {
      return { kind: 'failed', attempts: this.attempts }
    }
    const delayMs = BACKOFF_MS[this.attempts]
    this.attempts += 1
    return { kind: 'waiting', attempt: this.attempts, delayMs }
  }

  // onNetworkSwitch 切网立即重连：不计入退避预算，预算用尽时也能重连一次。
  onNetworkSwitch(): ReconnectState {
    return { kind: 'retrying', attempt: Math.min(this.attempts + 1, MAX_ATTEMPTS) }
  }

  // retry 用户在「重连失败」后手动重试：要求「当前态为 failed」且「内部预算确已用满」同时成立，
  // 避免调用方传错/过期的 state 对象就误复位预算（review-16c 提示）。
  retry(current: ReconnectState): ReconnectState {
    if (current.kind !== 'failed' || this.attempts < MAX_ATTEMPTS) return current
    // 第 1 次重试就按 1 s 退避（消耗 1 格预算），后续 onDisconnected 走 2 s / 4 s / 8 s
    this.attempts = 1
    return { kind: 'waiting', attempt: 1, delayMs: BACKOFF_MS[0] }
  }

  onConnected(): ReconnectState {
    this.attempts = 0
    return { kind: 'idle' }
  }

  get attemptsUsed(): number {
    return this.attempts
  }
}

// reconnectText 界面文案。
export function reconnectText(state: ReconnectState): string {
  switch (state.kind) {
    case 'waiting':
    case 'retrying':
      return `重连中（第 ${state.attempt}/${MAX_ATTEMPTS} 次）`
    case 'failed':
      return '重连失败，请手动重试'
    default:
      return ''
  }
}

// HeartbeatWatch 心跳超时判定（16 号 M6：10 s 无心跳视为断线）。
// 纯状态记录，定时器由调用方驱动，便于测试。
export class HeartbeatWatch {
  // null 表示「从未收到心跳」；不能用 0 做哨兵——beat(0)（如 performance.now() 起点）会被误判为从未心跳（review-16b N5）。
  private lastSeenAt: number | null = null

  beat(now: number): void {
    this.lastSeenAt = now
  }

  // isTimedOut 距上次心跳 ≥10 s 视为超时；从未收到心跳时 false（还没开始计时）。
  isTimedOut(now: number): boolean {
    if (this.lastSeenAt === null) return false
    return now - this.lastSeenAt >= HEARTBEAT_TIMEOUT_MS
  }
}

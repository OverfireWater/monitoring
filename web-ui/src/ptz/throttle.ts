// 云台节流、队列与长按重发（16 号 M4）：
// - 单步最小间隔 250 ms
// - 队列深度 1：新指令覆盖尚未发出的旧指令
// - 长按：hold() 起 250 ms 周期重发，松开或 endHold() 停止
// - 松开必发一次 stop；冷却期内「按下即松开」也要保证至少下发一次方向
import type { PtzAction, PtzCommand } from './types'

export const MIN_INTERVAL_MS = 250

type Send = (cmd: PtzCommand) => void

// PtzThrottle 按最小间隔下发指令，深度为 1 的槽位保存「最新一条待发」。
export class PtzThrottle {
  private lastSentAt = 0
  private hasSent = false
  private lastAction: PtzAction = 'stop'
  private pending: PtzCommand | null = null
  private timer: ReturnType<typeof setTimeout> | null = null
  // 延迟 stop 单独一个定时器：与排队用的 timer 分开，避免互相 clearTimeout 把待发方向丢掉（review-16c N8）
  private stopTimer: ReturnType<typeof setTimeout> | null = null
  private holdTimer: ReturnType<typeof setInterval> | null = null
  private disposed = false

  constructor(
    private readonly send: Send,
    private readonly now: () => number = () => Date.now(),
  ) {}

  // push 收一条指令：可立即发则发，否则放进深度为 1 的槽位（覆盖旧值）。
  push(cmd: PtzCommand): void {
    if (this.disposed) return
    const elapsed = this.now() - this.lastSentAt
    // 第一条指令不受节流限制（`lastSentAt` 初值为 0，不能直接比较）
    if (!this.hasSent || elapsed >= MIN_INTERVAL_MS) {
      // 立即发送时必须清掉旧 pending 与定时器，否则时钟跳变/事件循环阻塞时旧值会迟发（乱序）
      this.clearPending()
      this.flush(cmd)
      return
    }
    this.pending = cmd
    this.schedule(MIN_INTERVAL_MS - elapsed)
  }

  // hold 长按：立即发一次，然后每 250 ms 重发同一条，直到 release()/endHold()。
  // 重发走内部 flush，**不走 push 的立即分支**——否则会在重发点清掉用户刚压入的新方向（review-16b N1）。
  hold(cmd: PtzCommand): void {
    if (this.disposed) return
    if (this.stopTimer) {
      clearTimeout(this.stopTimer)
      this.stopTimer = null
    }
    this.clearPending()
    this.flush(cmd)
    this.endHold()
    this.holdTimer = setInterval(() => this.flush(cmd), MIN_INTERVAL_MS)
  }

  // endHold 只停长按重发，不补 stop。
  endHold(): void {
    if (this.holdTimer) {
      clearInterval(this.holdTimer)
      this.holdTimer = null
    }
  }

  // release 松手：停长按；若队列里还留着没发出的方向（冷却期内「按下即松开」），
  // 先发这条方向、**隔一个 250ms tick 再发 stop**，让单步点按真的产生一小段位移（review-16b N7）；
  // 否则方向与 stop 同毫秒连发，设备侧位移≈0，观感上等于「按了不动」。
  release(): void {
    if (this.disposed) return
    this.endHold()
    const lost = this.pending
    this.clearPending()
    if (!lost) {
      // 连续 release（如 pointerup + pointerleave 同时绑）时不能再让旧的 stopTimer 补一次 stop
      if (this.stopTimer) {
        clearTimeout(this.stopTimer)
        this.stopTimer = null
      }
      this.flush({ action: 'stop' })
      return
    }
    this.flush(lost)
    this.scheduleStop()
  }

  // dispose 页面卸载：停长按、清队列并进入终态，之后 push/release/hold 一律忽略。
  // 若仍在长按（或末条不是 stop），先补发一次 stop——否则云台会一直转到设备端超时（review-16b N2）。
  dispose(): void {
    if (this.disposed) return
    const wasHolding = this.holdTimer !== null || this.pending !== null
    this.disposed = true
    this.endHold()
    this.clearTimers()
    if (wasHolding || this.lastAction !== 'stop') {
      this.flush({ action: 'stop' })
    }
  }

  // scheduleStop 排一次「250 ms 后的 stop」；到点时若队列里又压了新方向，
  // 先把方向发出去、再补 stop（否则会出现「方向是最后一条、没有 stop」）。
  private scheduleStop(): void {
    if (this.stopTimer) return
    this.stopTimer = setTimeout(() => {
      this.stopTimer = null
      const next = this.pending
      this.pending = null
      if (this.timer) {
        clearTimeout(this.timer)
        this.timer = null
      }
      if (next) this.flush(next)
      this.flush({ action: 'stop' })
    }, MIN_INTERVAL_MS)
  }

  private schedule(delay: number): void {
    if (this.timer) return
    this.timer = setTimeout(() => {
      this.timer = null
      const next = this.pending
      this.pending = null
      if (next) this.flush(next)
    }, delay)
  }

  private clearPending(): void {
    this.pending = null
    if (this.timer) {
      clearTimeout(this.timer)
      this.timer = null
    }
  }

  private clearTimers(): void {
    if (this.timer) {
      clearTimeout(this.timer)
      this.timer = null
    }
    if (this.stopTimer) {
      clearTimeout(this.stopTimer)
      this.stopTimer = null
    }
  }

  private flush(cmd: PtzCommand): void {
    this.lastSentAt = this.now()
    this.hasSent = true
    this.lastAction = cmd.action
    this.send(cmd)
  }
}

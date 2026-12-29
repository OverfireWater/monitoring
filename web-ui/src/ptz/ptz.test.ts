import { afterEach, describe, expect, it, vi } from 'vitest'

import { MIN_INTERVAL_MS, PtzThrottle } from './throttle'
import {
  COMMAND_TIMEOUT_MS,
  CommandTimer,
  ControlLock,
  FailureTracker,
  MAX_CONSECUTIVE_FAILURES,
  classifyFailure,
} from './failure'
import {
  BACKOFF_MS,
  HeartbeatWatch,
  HEARTBEAT_TIMEOUT_MS,
  MAX_ATTEMPTS,
  ReconnectPolicy,
  reconnectText,
} from './reconnect'
import type { PtzCommand } from './types'

// 统一清理：任一用例失败也不会把 fake timers 漏给后续用例（review-16 P12）
afterEach(() => {
  vi.useRealTimers()
})

function setup(): { sent: PtzCommand[]; th: PtzThrottle } {
  vi.useFakeTimers()
  vi.setSystemTime(0)
  const sent: PtzCommand[] = []
  return { sent, th: new PtzThrottle((c) => sent.push(c)) }
}

describe('PtzThrottle（16 号 M4 节流与深度 1 队列）', () => {
  it('第一条立即下发（不受节流限制）', () => {
    const { sent, th } = setup()
    th.push({ action: 'up' })
    expect(sent).toEqual([{ action: 'up' }])
    th.dispose()
  })

  it('间隔不足时进队列，满 250ms 才发', () => {
    const { sent, th } = setup()
    th.push({ action: 'up' })
    vi.advanceTimersByTime(100)
    th.push({ action: 'down' })
    expect(sent).toEqual([{ action: 'up' }])
    vi.advanceTimersByTime(MIN_INTERVAL_MS - 100 - 1)
    expect(sent).toEqual([{ action: 'up' }]) // 差 1ms 仍不发（精确边界）
    vi.advanceTimersByTime(1)
    expect(sent).toEqual([{ action: 'up' }, { action: 'down' }])
    th.dispose()
  })

  it('队列深度为 1：新指令覆盖未发出的旧指令', () => {
    const { sent, th } = setup()
    th.push({ action: 'up' })
    th.push({ action: 'left' })
    th.push({ action: 'right' })
    vi.advanceTimersByTime(MIN_INTERVAL_MS)
    expect(sent).toEqual([{ action: 'up' }, { action: 'right' }])
    th.dispose()
  })

  // 必须走「立即发送」分支才算覆盖 clearPending：用时钟跳变（而不是推进定时器）制造 elapsed>=250，
  // 此时队列里还压着 left，若不清就会在 right 之后补发 left（乱序）。删掉 clearPending() 这条用例必须挂。
  it('立即发送会清掉旧 pending，不产生乱序迟发（竞态）', () => {
    const { sent, th } = setup()
    th.push({ action: 'up' })
    vi.setSystemTime(100)
    th.push({ action: 'left' }) // 冷却期内 → 进 pending
    vi.setSystemTime(1000) // 时钟跳变，下一条走立即分支
    th.push({ action: 'right' })
    vi.advanceTimersByTime(MIN_INTERVAL_MS * 4)
    expect(sent).toEqual([{ action: 'up' }, { action: 'right' }])
    th.dispose()
  })

  it('松开必发一次 stop', () => {
    const { sent, th } = setup()
    th.push({ action: 'up' })
    th.release()
    expect(sent).toEqual([{ action: 'up' }, { action: 'stop' }])
    th.dispose()
  })

  it('冷却期内「按下即松开」：方向与 stop 之间隔一个 tick（点按真的动一下）', () => {
    const { sent, th } = setup()
    th.push({ action: 'up' })
    vi.advanceTimersByTime(50)
    th.push({ action: 'down' }) // 冷却期内，进队列
    th.release()
    expect(sent).toEqual([{ action: 'up' }, { action: 'down' }]) // stop 还没发
    vi.advanceTimersByTime(MIN_INTERVAL_MS)
    expect(sent).toEqual([{ action: 'up' }, { action: 'down' }, { action: 'stop' }])
    th.dispose()
  })

  it('hold 每 250ms 重发同一条，endHold 后停止', () => {
    const { sent, th } = setup()
    th.hold({ action: 'up' })
    expect(sent).toEqual([{ action: 'up' }])
    vi.advanceTimersByTime(MIN_INTERVAL_MS)
    expect(sent).toEqual([{ action: 'up' }, { action: 'up' }])
    vi.advanceTimersByTime(MIN_INTERVAL_MS)
    expect(sent).toEqual([{ action: 'up' }, { action: 'up' }, { action: 'up' }])
    th.endHold()
    vi.advanceTimersByTime(MIN_INTERVAL_MS * 3)
    expect(sent.length).toBe(3)
    th.dispose()
  })

  it('长按期间用户换向：新方向不能被周期重发吞掉（review-16b N1）', () => {
    const { sent, th } = setup()
    th.hold({ action: 'up' })
    vi.advanceTimersByTime(100)
    th.push({ action: 'down' }) // 用户换向，进 pending
    vi.advanceTimersByTime(MIN_INTERVAL_MS)
    expect(sent).toContainEqual({ action: 'down' })
    th.dispose()
  })

  it('长按中 dispose 必须补发 stop（review-16b N2）', () => {
    const { sent, th } = setup()
    th.hold({ action: 'up' })
    vi.advanceTimersByTime(MIN_INTERVAL_MS)
    th.dispose()
    expect(sent[sent.length - 1]).toEqual({ action: 'stop' })
  })

  it('待发 stop 期间的新方向不会被丢掉（review-16c N8）', () => {
    const { sent, th } = setup()
    th.push({ action: 'up' })
    vi.advanceTimersByTime(50)
    th.push({ action: 'down' }) // 进队列
    th.release() // down 立即发，stop 排到 +250ms
    expect(sent).toEqual([{ action: 'up' }, { action: 'down' }])
    vi.advanceTimersByTime(100)
    th.push({ action: 'left' }) // 用户又按了：不能因为 stop 定时器占位而被丢
    vi.advanceTimersByTime(MIN_INTERVAL_MS * 3)
    expect(sent).toContainEqual({ action: 'left' })
    expect(sent[sent.length - 1]).toEqual({ action: 'stop' })
    th.dispose()
  })

  it('连续 release 只发一次 stop（pointerup + pointerleave 同时触发）', () => {
    const { sent, th } = setup()
    th.push({ action: 'up' })
    vi.advanceTimersByTime(50)
    th.push({ action: 'down' })
    th.release() // down 立即发，stop 排到 +250ms
    th.release() // 第二次 release：应立即 stop 并取消待发 stop
    vi.advanceTimersByTime(MIN_INTERVAL_MS * 3)
    expect(sent.filter((c) => c.action === 'stop').length).toBe(1)
    th.dispose()
  })

  it('release 会停掉 hold 并补 stop', () => {
    const { sent, th } = setup()
    th.hold({ action: 'left' })
    vi.advanceTimersByTime(MIN_INTERVAL_MS)
    th.release()
    const len = sent.length
    expect(sent[len - 1]).toEqual({ action: 'stop' })
    vi.advanceTimersByTime(MIN_INTERVAL_MS * 3)
    expect(sent.length).toBe(len)
    th.dispose()
  })

  it('dispose 后 push/release 一律忽略（卸载竞态）', () => {
    const { sent, th } = setup()
    th.push({ action: 'up' })
    th.dispose()
    sent.length = 0
    th.push({ action: 'down' })
    th.release()
    vi.advanceTimersByTime(MIN_INTERVAL_MS * 2)
    expect(sent).toEqual([])
  })
})

describe('classifyFailure（16 号 M4 分类与判定顺序）', () => {
  it('按「网络 → 会话 → 离线 → 停用 → 无能力 → PTZ 开关」顺序', () => {
    expect(classifyFailure({ networkUp: false, sessionValid: false })).toBe('unreachable')
    expect(classifyFailure({ sessionValid: false, online: false })).toBe('sessionInvalid')
    expect(classifyFailure({ online: false, deviceEnabled: false })).toBe('offline')
    expect(classifyFailure({ deviceEnabled: false, ptzCapable: false })).toBe('deviceDisabled')
    expect(classifyFailure({ ptzCapable: false, ptzEnabled: false })).toBe('noCapability')
    expect(classifyFailure({ ptzEnabled: false })).toBe('ptzDisabled')
    expect(classifyFailure({})).toBeNull()
  })

  it('后台禁用 PTZ 可达：硬件有能力但开关关闭（review-16 P2）', () => {
    expect(classifyFailure({ ptzCapable: true, ptzEnabled: false })).toBe('ptzDisabled')
  })

  it('后台停用设备不再被误报为「离线」（review-16 P4）', () => {
    expect(classifyFailure({ online: true, deviceEnabled: false })).toBe('deviceDisabled')
  })
})

describe('FailureTracker（连续 3 次才提示设备响应异常）', () => {
  it('前两次不提示，第三次才提示，成功清零', () => {
    const ft = new FailureTracker()
    expect(ft.record(false)).toEqual({ failure: null, text: '' })
    expect(ft.record(false)).toEqual({ failure: null, text: '' })
    expect(ft.record(false)).toEqual({ failure: 'timeout', text: '设备响应异常' })
    expect(ft.count).toBe(MAX_CONSECUTIVE_FAILURES)
    expect(ft.record(true)).toEqual({ failure: null, text: '' })
    expect(ft.count).toBe(0)
  })
})

describe('CommandTimer（单条指令 3s 超时）', () => {
  it('超时回调一次，ack 后不再回调', () => {
    vi.useFakeTimers()
    const onTimeout = vi.fn()
    const t = new CommandTimer(onTimeout)
    t.start()
    vi.advanceTimersByTime(COMMAND_TIMEOUT_MS - 1)
    expect(onTimeout).not.toHaveBeenCalled()
    vi.advanceTimersByTime(1)
    expect(onTimeout).toHaveBeenCalledTimes(1)

    const t2 = new CommandTimer(onTimeout)
    t2.start()
    t2.ack()
    vi.advanceTimersByTime(COMMAND_TIMEOUT_MS * 2)
    expect(onTimeout).toHaveBeenCalledTimes(1)
  })
})

describe('ControlLock（本地控制锁）', () => {
  it('同一时刻只有一个持锁者，且必须用 token 释放（review-16b N6）', () => {
    const lock = new ControlLock()
    const a = lock.acquire('tab-a')
    expect(a).toBeTruthy()
    expect(lock.acquire('tab-a')).toBe(a) // 同 owner 可重入，拿到同一 token
    expect(lock.acquire('tab-b')).toBeNull() // 另一个标签页被拒
    lock.release('tab-a#999') // 假 token 无效
    expect(lock.holder).toBe('tab-a')
    lock.release(a as string)
    expect(lock.holder).toBeNull()
    expect(lock.acquire('tab-b')).toBeTruthy()
  })
})

describe('ReconnectPolicy（16 号 M6 退避与手动重试）', () => {
  it('1/2/4/8 秒退避，第 5 次判失败', () => {
    const rp = new ReconnectPolicy()
    for (let i = 0; i < MAX_ATTEMPTS; i++) {
      const st = rp.onDisconnected()
      expect(st.kind).toBe('waiting')
      expect(st.kind === 'waiting' ? st.delayMs : 0).toBe(BACKOFF_MS[i])
    }
    expect(rp.onDisconnected()).toEqual({ kind: 'failed', attempts: MAX_ATTEMPTS })
  })

  it('失败后手动重试：只在 failed 态生效，退避从 1s 重新开始（review-16b N4）', () => {
    const rp = new ReconnectPolicy()
    const failed = (() => {
      for (let i = 0; i < MAX_ATTEMPTS; i++) rp.onDisconnected()
      return rp.onDisconnected()
    })()
    expect(failed.kind).toBe('failed')
    expect(rp.retry(failed)).toEqual({ kind: 'waiting', attempt: 1, delayMs: BACKOFF_MS[0] })
    expect(rp.onDisconnected()).toEqual({ kind: 'waiting', attempt: 2, delayMs: BACKOFF_MS[1] })
  })

  it('非 failed 态调 retry 不改变状态（门禁）', () => {
    const rp = new ReconnectPolicy()
    const idle = { kind: 'idle' as const }
    expect(rp.retry(idle)).toEqual(idle)
    const waiting = rp.onDisconnected()
    expect(rp.retry(waiting)).toEqual(waiting)
    expect(rp.attemptsUsed).toBe(1)
  })

  it('切网立即重连且不占退避预算，满额后仍可重连（review-16 P8）', () => {
    const rp = new ReconnectPolicy()
    for (let i = 0; i < MAX_ATTEMPTS; i++) rp.onDisconnected()
    expect(rp.attemptsUsed).toBe(MAX_ATTEMPTS)
    expect(rp.onNetworkSwitch()).toEqual({ kind: 'retrying', attempt: MAX_ATTEMPTS })
    expect(rp.attemptsUsed).toBe(MAX_ATTEMPTS) // 未消耗预算
  })

  it('连上后计数归零', () => {
    const rp = new ReconnectPolicy()
    rp.onDisconnected()
    rp.onDisconnected()
    expect(rp.onConnected()).toEqual({ kind: 'idle' })
    expect(rp.attemptsUsed).toBe(0)
  })

  it('文案：waiting/retrying 都带第 n/4 次，failed 提示手动重试', () => {
    expect(reconnectText({ kind: 'waiting', attempt: 2, delayMs: 2000 })).toBe('重连中（第 2/4 次）')
    expect(reconnectText({ kind: 'retrying', attempt: 3 })).toBe('重连中（第 3/4 次）')
    expect(reconnectText({ kind: 'failed', attempts: 4 })).toBe('重连失败，请手动重试')
    expect(reconnectText({ kind: 'idle' })).toBe('')
  })
})

describe('HeartbeatWatch（10s 心跳超时）', () => {
  it('beat(0) 也是有效心跳（哨兵不能用 0，review-16b N5）', () => {
    const hb = new HeartbeatWatch()
    hb.beat(0)
    expect(hb.isTimedOut(9_999)).toBe(false)
    expect(hb.isTimedOut(10_000)).toBe(true)
  })

  it('未收到心跳时不判超时；超过 10s 判超时', () => {
    const hb = new HeartbeatWatch()
    expect(hb.isTimedOut(20_000)).toBe(false)
    hb.beat(1000)
    expect(hb.isTimedOut(1000 + HEARTBEAT_TIMEOUT_MS - 1)).toBe(false)
    expect(hb.isTimedOut(1000 + HEARTBEAT_TIMEOUT_MS)).toBe(true)
    hb.beat(20_000)
    expect(hb.isTimedOut(20_001)).toBe(false)
  })
})

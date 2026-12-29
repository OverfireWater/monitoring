// 云台失败分类、指令超时与连续失败判定（16 号 M4）。
//
// 判定顺序按「越靠前越能解释根因」排：
// 网络 → 会话 → 连接态（离线）→ 后台停用 → 硬件能力 → 后台 PTZ 开关 → 超时。
// 注意 `supportsPtz`（后端已把 ptzEnabled 合进去）不能用来判「后台禁用」，
// 否则 `ptzDisabled` 永远不可达；这里改用原始 `ptzCapable`（只有硬件位）。
import { FAILURE_TEXT, type PtzFailure } from './types'

export const COMMAND_TIMEOUT_MS = 3000
export const MAX_CONSECUTIVE_FAILURES = 3

export type FailureInput = {
  networkUp?: boolean
  sessionValid?: boolean
  online?: boolean // 连接态/心跳，**不是**后台启停位
  deviceEnabled?: boolean // 后台启停位（status == 1）
  ptzCapable?: boolean // 硬件是否具备云台（原始能力位）
  ptzEnabled?: boolean // 后台 PTZ 开关
}

// classifyFailure 把底层状态映射成失败分类；返回 null 表示可以下发。
export function classifyFailure(input: FailureInput): PtzFailure | null {
  if (input.networkUp === false) return 'unreachable'
  if (input.sessionValid === false) return 'sessionInvalid'
  if (input.online === false) return 'offline'
  if (input.deviceEnabled === false) return 'deviceDisabled'
  if (input.ptzCapable === false) return 'noCapability'
  if (input.ptzEnabled === false) return 'ptzDisabled'
  return null
}

// messageOf 失败分类 → 可读文案。
export function messageOf(failure: PtzFailure): string {
  return FAILURE_TEXT[failure]
}

// FailureTracker 统计连续失败：前两次只记账不提示，达到阈值才给「设备响应异常」。
export class FailureTracker {
  private consecutive = 0

  record(ok: boolean): { failure: PtzFailure | null; text: string } {
    if (ok) {
      this.consecutive = 0
      return { failure: null, text: '' }
    }
    this.consecutive += 1
    if (this.consecutive < MAX_CONSECUTIVE_FAILURES) {
      return { failure: null, text: '' }
    }
    return { failure: 'timeout', text: FAILURE_TEXT.timeout }
  }

  get count(): number {
    return this.consecutive
  }

  reset(): void {
    this.consecutive = 0
  }
}

// CommandTimer 单条指令的 3 s 超时：超时回调一次，ack() 取消。
export class CommandTimer {
  private timer: ReturnType<typeof setTimeout> | null = null

  constructor(private readonly onTimeout: () => void) {}

  start(): void {
    this.cancel()
    this.timer = setTimeout(() => {
      this.timer = null
      this.onTimeout()
    }, COMMAND_TIMEOUT_MS)
  }

  ack(): void {
    this.cancel()
  }

  cancel(): void {
    if (this.timer) {
      clearTimeout(this.timer)
      this.timer = null
    }
  }
}

// ControlLock 本地控制锁（16 号 M4：同一设备同一时刻只允许一个客户端在控）。
// acquire 返回持有凭证 token；release 必须带 token 校验，避免「同一个 clientId 的另一个标签页」把锁清掉（review-16b N6）。
// 调用方应给每个标签页生成独立 owner（sessionStorage 随机 id），不要直接用账号或设备 id。
export class ControlLock {
  private owner: string | null = null
  private token = ''
  private seq = 0

  acquire(owner: string): string | null {
    if (this.owner && this.owner !== owner) return null
    if (this.owner === owner && this.token) return this.token
    this.seq += 1
    this.owner = owner
    this.token = `${owner}#${this.seq}`
    return this.token
  }

  release(token: string): void {
    if (this.token && this.token === token) {
      this.owner = null
      this.token = ''
    }
  }

  get holder(): string | null {
    return this.owner
  }
}

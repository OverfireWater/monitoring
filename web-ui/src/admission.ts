// 客户端准入状态机（14 号 M3/M4）：无任何账号密码输入，只靠设备指纹 + 后台放行。
import { api, ApiError, getTicket, setTicket } from './api/http'
import { buildFingerprint } from './fingerprint'

export type AdmissionStatus = 'pending' | 'approved' | 'disabled'

export type EnrollState = {
  status: AdmissionStatus
  reason?: string
  clientNo?: string
  createdAt?: string
}

type EnrollResponse = {
  status: string
  reason?: string
  clientNo?: string
  createdAt?: string
  token?: string
  expiresIn?: number
}

// 票据剩余不足 3 分钟时静默续期（14 号 M3 第 3 条）。
const REFRESH_AHEAD_MS = 3 * 60 * 1000

let expiresAt = 0

// ticketExpiresAt 当前票据到期时间戳（0 表示未知/无票据）。
export function ticketExpiresAt(): number {
  return expiresAt
}

function remember(token?: string, expiresIn?: number) {
  if (!token || !expiresIn) return
  setTicket(token)
  expiresAt = Date.now() + expiresIn * 1000
}

// enroll 上报指纹：已放行时后端同响应带票据，无需二次请求（14 号 M3 第 2 条）。
export async function enroll(): Promise<EnrollState> {
  const data = await api.post<EnrollResponse>('enroll', buildFingerprint())
  remember(data.token, data.expiresIn)
  return {
    status: data.status as AdmissionStatus,
    reason: data.reason,
    clientNo: data.clientNo,
    createdAt: data.createdAt,
  }
}

// renewTicket 用身份换新票据（已放行状态长期有效，票据过期后自动恢复）。
export async function renewTicket(): Promise<void> {
  const fp = buildFingerprint()
  const data = await api.post<{ token: string; expiresIn: number }>('tickets', {
    fpHash: fp.fpHash,
    installHash: fp.installHash,
  })
  remember(data.token, data.expiresIn)
}

// ensureFreshTicket 请求前确保票据仍有效；返回 false 表示没有票据可用。
export async function ensureFreshTicket(): Promise<boolean> {
  // 无票据（页面刷新后模块状态丢失、或 enroll 响应未带 token）时先续期一次，
  // 而不是直接返回 false 让页面裸奔到 401（review-15e P9）。
  if (!getTicket() || !expiresAt || expiresAt - Date.now() <= REFRESH_AHEAD_MS) {
    await renewTicket()
  }
  return true
}

// clearTicket 进入禁用/待审核页时丢弃本地票据（不缓存可继续观看的凭据）。
export function clearTicket() {
  setTicket('')
  expiresAt = 0
}

// requestRebind 生成并提交 6 位一次性申请码（14 号 M7），返回该码供用户口头报给管理员。
export async function requestRebind(): Promise<string> {
  const code = String(Math.floor(100000 + Math.random() * 900000))
  const fp = buildFingerprint()
  await api.post('enroll/rebind', { fpHash: fp.fpHash, installHash: fp.installHash, code })
  return code
}

// isAuthLost 判断票据是否已失效：禁用/解绑会吊销票据，下一次请求返回 401
// （403 是设备级拒绝，如未开实时能力，交给页面显示原因，不当作票据失效）。
export function isAuthLost(e: unknown): boolean {
  return e instanceof ApiError && e.status === 401
}

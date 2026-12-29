// 客户端 HTTP 封装：baseURL = VITE_API_BASE + /api/v1（4 号 M1）；未设置时用相对路径走 Vite 代理。
// 票据只在内存 + sessionStorage（7 号隐私原则：不持久化、不落盘）。
const API_HOST = (import.meta.env.VITE_API_BASE ?? '').replace(/\/+$/, '')
const BASE = `${API_HOST}/api/v1`
const TICKET_KEY = 'mn_ticket'

export type Envelope<T> = { code: number; message: string; data?: T; requestId?: string }

export class ApiError extends Error {
  status: number
  code: number
  constructor(status: number, code: number, message: string) {
    super(message)
    this.status = status
    this.code = code
  }
}

let memoryTicket = ''

// setTicket 保存短期票据（内存优先，sessionStorage 兜底页面刷新；清空即登出）。
export function setTicket(ticket: string) {
  memoryTicket = ticket
  try {
    if (ticket) sessionStorage.setItem(TICKET_KEY, ticket)
    else sessionStorage.removeItem(TICKET_KEY)
  } catch {
    // 隐私模式禁用存储时只保留内存副本，刷新即失效（可接受）
  }
}

// getTicket 取当前票据。
export function getTicket(): string {
  if (memoryTicket) return memoryTicket
  try {
    memoryTicket = sessionStorage.getItem(TICKET_KEY) ?? ''
  } catch {
    memoryTicket = ''
  }
  return memoryTicket
}

async function request<T>(path: string, init: RequestInit): Promise<T> {
  const ticket = getTicket()
  const headers: Record<string, string> = { Accept: 'application/json' }
  if (init.body) headers['Content-Type'] = 'application/json'
  if (ticket) headers.Authorization = `Device ${ticket}`
  const resp = await fetch(`${BASE}/${path.replace(/^\//, '')}`, {
    ...init,
    headers: { ...headers, ...(init.headers as Record<string, string> | undefined) },
  })
  let body: Envelope<T>
  try {
    body = (await resp.json()) as Envelope<T>
  } catch {
    throw new ApiError(resp.status, -1, `响应不是 JSON（HTTP ${resp.status}）`)
  }
  if (!resp.ok || body.code !== 0) {
    throw new ApiError(resp.status, body.code, body.message || `HTTP ${resp.status}`)
  }
  return body.data as T
}

export function apiURL(path: string): string {
  return `${BASE}/${path.replace(/^\//, '')}`
}

export const api = {
  get: <T>(path: string) => request<T>(path, { method: 'GET' }),
  post: <T>(path: string, data?: unknown) =>
    request<T>(path, { method: 'POST', body: data === undefined ? undefined : JSON.stringify(data) }),
}

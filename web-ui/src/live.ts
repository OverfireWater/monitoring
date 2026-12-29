// 实时画面客户端：用 fetch 读 multipart/x-mixed-replace（这样能带 Authorization 头，
// <img src> 不能带）。每帧转成 blob URL 交给 <img>，旧 URL 立即 revoke 防止内存涨。
import { apiURL, getTicket } from './api/http'

export type LiveOptions = {
  deviceId: number
  onFrame: (url: string) => void
  onState?: (state: 'connecting' | 'streaming' | 'closed', detail?: string) => void
  // 回放：传开始时间（Unix 秒），走 /playback.mjpg
  playbackStart?: number
  // 有些 WebView 不支持 fetch 流式响应：读流失败时回调，让页面退回 <img src>
  onFallback?: () => void
}

export type LiveHandle = { stop: () => void }

// liveImgURL 兜底地址：给不支持「fetch 流式响应」的 WebView（如 WebKitGTK）直接用 <img>。
// 票据只能走 query —— 服务端只对 .mjpg 的 GET 放开这个口子。
export function liveImgURL(deviceId: number, playbackStart?: number): string {
  const ticket = encodeURIComponent(getTicket())
  if (playbackStart !== undefined) {
    return apiURL(`/devices/${deviceId}/playback.mjpg?start=${playbackStart}&ticket=${ticket}`)
  }
  return apiURL(`/devices/${deviceId}/live.mjpg?ticket=${ticket}`)
}

const BOUNDARY = '--frame'

// openLive 打开一路实时画面；返回的 handle.stop() 会中断请求。
export async function openLive(opts: LiveOptions): Promise<LiveHandle> {
  const ctrl = new AbortController()
  const ticket = getTicket()
  opts.onState?.('connecting')
  const path =
    opts.playbackStart !== undefined
      ? `/devices/${opts.deviceId}/playback.mjpg?start=${opts.playbackStart}`
      : `/devices/${opts.deviceId}/live.mjpg`
  const resp = await fetch(apiURL(path), {
    headers: ticket ? { Authorization: `Device ${ticket}` } : {},
    signal: ctrl.signal,
    cache: 'no-store',
  })
  if (!resp.ok || !resp.body) {
    opts.onState?.('closed', `HTTP ${resp.status}`)
    throw new Error(`实时画面不可用（HTTP ${resp.status}）`)
  }
  opts.onState?.('streaming')
  void pump(resp.body, opts, ctrl.signal)
    .catch((e: unknown) => {
      if (ctrl.signal.aborted) return
      opts.onState?.('closed', e instanceof Error ? e.message : String(e))
      opts.onFallback?.()
    })
  return {
    stop: () => {
      ctrl.abort()
      opts.onState?.('closed')
    },
  }
}

// pump 增量解析 multipart：按 Content-Length 切 JPEG，避免依赖正则啃二进制。
async function pump(body: ReadableStream<Uint8Array>, opts: LiveOptions, signal: AbortSignal) {
  const reader = body.getReader()
  const buf = new StreamBuffer()
  let lastUrl = ''
  try {
    while (!signal.aborted) {
      const { value, done } = await reader.read()
      if (done) break
      if (value) buf.push(value)
      for (;;) {
        const jpeg = buf.nextJPEG()
        if (!jpeg) break
        const url = URL.createObjectURL(new Blob([jpeg], { type: 'image/jpeg' }))
        const prev = lastUrl
        lastUrl = url
        opts.onFrame(url)
        // 等新帧被渲染后再回收上一张，避免 <img> 短暂裂图
        if (prev) window.setTimeout(() => URL.revokeObjectURL(prev), 120)
      }
    }
  } finally {
    // 异常/abort 也要回收最后一帧，否则每次离开页面泄漏一个 blob URL
    if (lastUrl) URL.revokeObjectURL(lastUrl)
  }
}

// StreamBuffer 攒字节、按 multipart 头里的 Content-Length 抠出完整 JPEG。
export class StreamBuffer {
  private chunks: Uint8Array[] = []
  private total = 0

  push(chunk: Uint8Array) {
    this.chunks.push(chunk)
    this.total += chunk.length
  }

  private all(): Uint8Array {
    const merged = new Uint8Array(this.total)
    let off = 0
    for (const c of this.chunks) {
      merged.set(c, off)
      off += c.length
    }
    return merged
  }

  private take(n: number): Uint8Array {
    const merged = this.all()
    const out = merged.slice(0, n)
    const rest = merged.slice(n)
    this.chunks = rest.length ? [rest] : []
    this.total = rest.length
    return out
  }

  // nextJPEG 返回下一张完整 JPEG；数据不够就返回 null（下次再试）。
  nextJPEG(): Uint8Array | null {
    if (this.total < BOUNDARY.length + 4) return null
    const head = new TextDecoder('latin1').decode(this.all().subarray(0, Math.min(this.total, 4096)))
    const start = head.indexOf(BOUNDARY)
    if (start < 0) return null
    if (start > 0) {
      // 丢掉边界前的残留，交给下一轮用新的 head 重新算（否则索引会整体偏移）
      this.take(start)
      return null
    }
    const headEnd = head.indexOf('\r\n\r\n')
    if (headEnd < 0) return null
    const m = /Content-Length:\s*(\d+)/i.exec(head.slice(0, headEnd))
    if (!m) {
      this.take(headEnd + 4)
      return null
    }
    const len = Number(m[1])
    const begin = headEnd + 4
    if (this.total < begin + len + 2) return null
    this.take(begin)
    const jpeg = this.take(len)
    this.take(2) // 尾随 CRLF
    return jpeg
  }
}

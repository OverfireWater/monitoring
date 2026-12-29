import { describe, expect, it } from 'vitest'
import { StreamBuffer } from './live'

// 造一段 multipart（带前导垃圾 + 两帧 + 半帧）
function multipart(frames: Uint8Array[], tail = true): Uint8Array {
  const parts: Uint8Array[] = []
  for (const f of frames) {
    const head = new TextEncoder().encode(
      `--frame\r\nContent-Type: image/jpeg\r\nContent-Length: ${f.length}\r\n\r\n`,
    )
    parts.push(head, f, new TextEncoder().encode('\r\n'))
  }
  const total = parts.reduce((n, p) => n + p.length, 0)
  const out = new Uint8Array(total)
  let off = 0
  for (const p of parts) {
    out.set(p, off)
    off += p.length
  }
  return tail ? out : out.slice(0, out.length - 3)
}

const jpeg = (n: number) => new Uint8Array([0xff, 0xd8, 0xff, n, 0xff, 0xd9])

describe('StreamBuffer', () => {
  it('按 Content-Length 抠出两帧', () => {
    const b = new StreamBuffer()
    b.push(multipart([jpeg(1), jpeg(2)]))
    const first = b.nextJPEG()
    const second = b.nextJPEG()
    expect(first && Array.from(first)).toEqual(Array.from(jpeg(1)))
    expect(second && Array.from(second)).toEqual(Array.from(jpeg(2)))
    expect(b.nextJPEG()).toBeNull()
  })

  it('分包边界：数据不齐时返回 null，补齐后继续', () => {
    const full = multipart([jpeg(7)])
    const b = new StreamBuffer()
    b.push(full.slice(0, 20))
    expect(b.nextJPEG()).toBeNull()
    b.push(full.slice(20))
    const frame = b.nextJPEG()
    expect(frame && Array.from(frame)).toEqual(Array.from(jpeg(7)))
  })

  it('前导垃圾会被丢掉，帧本身不被平移', () => {
    const b = new StreamBuffer()
    const junk = new TextEncoder().encode('junkjunk')
    const full = multipart([jpeg(9)])
    const merged = new Uint8Array(junk.length + full.length)
    merged.set(junk, 0)
    merged.set(full, junk.length)
    b.push(merged)
    // 第一轮丢掉垃圾（可能返回 null），之后必须拿到原样帧
    let frame = b.nextJPEG()
    let guard = 0
    while (!frame && guard++ < 4) frame = b.nextJPEG()
    expect(frame && Array.from(frame)).toEqual(Array.from(jpeg(9)))
  })

  it('半帧不会当成完整帧吐出来', () => {
    const b = new StreamBuffer()
    b.push(multipart([jpeg(3)], false))
    expect(b.nextJPEG()).toBeNull()
  })
})

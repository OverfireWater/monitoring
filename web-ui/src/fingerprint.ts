// 设备身份：installHash 由安装 ID 单独哈希，是跨 App/系统/UA 更新的稳定身份；
// fpHash 保留旧算法作为服务端迁移回退，版本号固定为旧版本，避免升级后匹配不到旧记录。
// 只上报哈希与掩码，不上报原始串；安装 ID 存 localStorage（清除即新设备，需换绑）。
const INSTALL_KEY = 'mn_install_id'
const APP_VERSION = __APP_VERSION__
const LEGACY_FP_VERSION = '1.0.1'

// SHA-256 常量表（纯 JS 实现，避免局域网 http 下 crypto.subtle 不可用）。
const K = [
  0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
  0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
  0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
  0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
  0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
  0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
  0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
  0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
]

function rotr(x: number, n: number): number {
  return (x >>> n) | (x << (32 - n))
}

// sha256Hex 返回十六进制摘要（小写 64 位）。
export function sha256Hex(input: string): string {
  const bytes = new TextEncoder().encode(input)
  const len = bytes.length
  const bitLen = len * 8
  const total = (((len + 9) >> 6) + 1) << 6
  const buf = new Uint8Array(total)
  buf.set(bytes)
  buf[len] = 0x80
  const view = new DataView(buf.buffer)
  view.setUint32(total - 4, bitLen >>> 0, false)
  view.setUint32(total - 8, Math.floor(bitLen / 0x100000000), false)

  const h = [0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19]
  const w = new Uint32Array(64)
  for (let off = 0; off < total; off += 64) {
    for (let i = 0; i < 16; i++) w[i] = view.getUint32(off + i * 4, false)
    for (let i = 16; i < 64; i++) {
      const s0 = rotr(w[i - 15], 7) ^ rotr(w[i - 15], 18) ^ (w[i - 15] >>> 3)
      const s1 = rotr(w[i - 2], 17) ^ rotr(w[i - 2], 19) ^ (w[i - 2] >>> 10)
      w[i] = (w[i - 16] + s0 + w[i - 7] + s1) >>> 0
    }
    let a = h[0], b = h[1], c = h[2], d = h[3], e = h[4], f = h[5], g = h[6], hh = h[7]
    for (let i = 0; i < 64; i++) {
      const S1 = rotr(e, 6) ^ rotr(e, 11) ^ rotr(e, 25)
      const ch = (e & f) ^ (~e & g)
      const t1 = (hh + S1 + ch + K[i] + w[i]) >>> 0
      const S0 = rotr(a, 2) ^ rotr(a, 13) ^ rotr(a, 22)
      const maj = (a & b) ^ (a & c) ^ (b & c)
      const t2 = (S0 + maj) >>> 0
      hh = g; g = f; f = e; e = (d + t1) >>> 0; d = c; c = b; b = a; a = (t1 + t2) >>> 0
    }
    h[0] = (h[0] + a) >>> 0; h[1] = (h[1] + b) >>> 0; h[2] = (h[2] + c) >>> 0; h[3] = (h[3] + d) >>> 0
    h[4] = (h[4] + e) >>> 0; h[5] = (h[5] + f) >>> 0; h[6] = (h[6] + g) >>> 0; h[7] = (h[7] + hh) >>> 0
  }
  return h.map((v) => v.toString(16).padStart(8, '0')).join('')
}

// randomUUID 生成 RFC 4122 v4 UUID；非 HTTPS 局域网源没有 crypto.randomUUID（N9），
// 故用 http 下也可用的 crypto.getRandomValues 自行拼装，避免所有设备退化成同一指纹。
function randomUUID(): string {
  const buf = new Uint8Array(16)
  crypto.getRandomValues(buf)
  buf[6] = (buf[6] & 0x0f) | 0x40
  buf[8] = (buf[8] & 0x3f) | 0x80
  const hex = Array.from(buf, (b) => b.toString(16).padStart(2, '0'))
  return `${hex.slice(0, 4).join('')}-${hex.slice(4, 6).join('')}-${hex.slice(6, 8).join('')}-` +
    `${hex.slice(8, 10).join('')}-${hex.slice(10).join('')}`
}

// sessionId 模块级缓存：localStorage 不可用（隐私模式/存储禁用）时的兜底标识。
// 必须缓存，否则每次 enroll/轮询都会生成新指纹 → 每 30 秒新增一条 pending 记录（review-14b 新问题 5）。
let sessionId = ''

// installId 取/建安装 ID：优先 localStorage 持久 UUID；
// 存储不可用时退回「本次页面会话内稳定」的 UUID（同一标签页刷新前不变）。
export function installId(): string {
  try {
    const saved = localStorage.getItem(INSTALL_KEY)
    if (saved) return saved
    const id = randomUUID()
    localStorage.setItem(INSTALL_KEY, id)
    return id
  } catch {
    if (!sessionId) sessionId = randomUUID()
    return sessionId
  }
}

// browserInfo 从 UA 粗略解析型号与系统（14 号 M2：Web 端只能 UA 解析）。
function browserInfo(): { model: string; osVersion: string } {
  const ua = navigator.userAgent
  const win = /Windows NT ([\d.]+)/.exec(ua)
  if (win) return { model: 'PC/Windows', osVersion: `NT ${win[1]}` }
  const mac = /Mac OS X ([\d_]+)/.exec(ua)
  if (mac) return { model: 'PC/macOS', osVersion: mac[1].replace(/_/g, '.') }
  const android = /Android ([\d.]+)/.exec(ua)
  if (android) return { model: 'Android', osVersion: android[1] }
  const ios = /(iPhone|iPad).*OS ([\d_]+)/.exec(ua)
  if (ios) return { model: ios[1], osVersion: ios[2].replace(/_/g, '.') }
  return { model: 'Browser', osVersion: 'unknown' }
}

export type Fingerprint = {
  installHash: string
  fpHash: string
  model: string
  osVersion: string
  appVersion: string
  macMasked: string
}

// buildFingerprint 生成本设备的指纹上报体（同设备多次调用结果稳定）。
export function buildFingerprint(): Fingerprint {
  const info = browserInfo()
  const id = installId()
  const legacyRaw = [id, info.model, info.osVersion, LEGACY_FP_VERSION, navigator.userAgent].join('|')
  return {
    installHash: sha256Hex(id),
    fpHash: sha256Hex(legacyRaw),
    model: info.model.slice(0, 64),
    osVersion: info.osVersion.slice(0, 32),
    appVersion: APP_VERSION,
    macMasked: 'web:n/a',
  }
}

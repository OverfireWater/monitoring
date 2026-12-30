import { beforeEach, describe, expect, it, vi } from 'vitest'
import { buildFingerprint, sha256Hex } from './fingerprint'

const storage = new Map<string, string>()

beforeEach(() => {
  storage.clear()
  vi.stubGlobal('localStorage', {
    getItem: (key: string) => storage.get(key) ?? null,
    setItem: (key: string, value: string) => storage.set(key, value),
  })
})

describe('buildFingerprint', () => {
  it('installHash 只由安装 ID 决定，不随 UA 变化', () => {
    storage.set('mn_install_id', 'fixed-install-id')
    vi.stubGlobal('navigator', {
      userAgent: 'Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36',
    })
    const first = buildFingerprint()
    vi.stubGlobal('navigator', {
      userAgent: 'Mozilla/5.0 (Linux; Android 15; Pixel 8) AppleWebKit/537.36',
    })
    const second = buildFingerprint()

    expect(first.installHash).toBe(sha256Hex('fixed-install-id'))
    expect(second.installHash).toBe(first.installHash)
    expect(second.fpHash).not.toBe(first.fpHash)
  })

  it('fpHash 保留旧算法与固定版本号，供旧记录迁移回退', () => {
    storage.set('mn_install_id', 'fixed-install-id')
    const ua = 'Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36'
    vi.stubGlobal('navigator', { userAgent: ua })
    const fp = buildFingerprint()
    const legacy = ['fixed-install-id', 'Android', '14', '1.0.1', ua].join('|')

    expect(fp.fpHash).toBe(sha256Hex(legacy))
    expect(fp.installHash).not.toBe(fp.fpHash)
  })
})

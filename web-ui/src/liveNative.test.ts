import { describe, expect, it } from 'vitest'
import { nativeLiveAvailable } from './liveNative'

describe('nativeLiveAvailable', () => {
  it('非 Capacitor 环境（浏览器 / PC 端）为 false', () => {
    expect(nativeLiveAvailable()).toBe(false)
  })
})

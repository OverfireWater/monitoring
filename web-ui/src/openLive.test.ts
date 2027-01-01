import { beforeEach, describe, expect, it, vi } from 'vitest'

const { getMock, startMock } = vi.hoisted(() => ({ getMock: vi.fn(), startMock: vi.fn() }))

vi.mock('./api/http', () => {
  class ApiError extends Error {
    status: number
    code: number
    constructor(status: number, code: number, message: string) {
      super(message)
      this.status = status
      this.code = code
    }
  }
  return { ApiError, api: { get: (...args: unknown[]) => getMock(...args) } }
})

vi.mock('./admission', async () => {
  const { ApiError } = await import('./api/http')
  return { isAuthLost: (e: unknown) => e instanceof ApiError && e.status === 401 }
})

vi.mock('./liveNative', () => ({
  nativeLiveAvailable: () => true,
  startNativeLive: (...args: unknown[]) => startMock(...args),
}))

import { ApiError } from './api/http'
import { openLive } from './openLive'

const target = { id: 7, alias: '后院', canPtz: true, devType: '29', channelCount: 3 }

describe('openLive', () => {
  beforeEach(() => {
    getMock.mockReset()
    startMock.mockReset()
  })

  it('取凭据后直接起原生播放页，不经过中间页', async () => {
    getMock.mockResolvedValue({ uid: 'did-x', pwd: 'p' })
    startMock.mockResolvedValue({ reason: 'back' })
    await expect(openLive(target)).resolves.toEqual({ ok: true, reason: 'back' })
    expect(getMock).toHaveBeenCalledWith('devices/7/credentials')
    expect(startMock).toHaveBeenCalledWith({
      did: 'did-x',
      pwd: 'p',
      alias: '后院',
      canPtz: true,
      devType: '29',
      channelCount: 3,
      deviceId: 7,
    })
  })

  it('票据失效（401）标记 forbidden，由调用方回准入页', async () => {
    getMock.mockRejectedValue(new ApiError(401, 401, 'unauthorized'))
    await expect(openLive(target)).resolves.toEqual({ ok: false, forbidden: true, message: '' })
  })

  it('404 / 409 给出对应文案', async () => {
    getMock.mockRejectedValue(new ApiError(404, 404, 'not found'))
    expect(await openLive(target)).toEqual({ ok: false, forbidden: false, message: '设备不存在或未授权' })
    getMock.mockRejectedValue(new ApiError(409, 409, 'conflict'))
    expect(await openLive(target)).toEqual({
      ok: false,
      forbidden: false,
      message: '该设备尚未配置取流凭据，请联系管理员',
    })
  })
})

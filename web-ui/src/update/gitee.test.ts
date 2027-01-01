import { afterEach, describe, expect, it, vi } from 'vitest'

import {
  checkForUpdate,
  checkForUpdateOutcome,
  compareVersions,
  parseGiteeRelease,
  parseUpdateManifest,
} from './gitee'

afterEach(() => {
  vi.unstubAllEnvs()
  vi.unstubAllGlobals()
})

const SHA = 'a'.repeat(64)
const SHA2 = 'b'.repeat(64)

function manifestBlock(value: unknown): string {
  return `更新说明\n\n\`\`\`monitoring-update\n${JSON.stringify(value)}\n\`\`\``
}

function asset(name: string, url: string) {
  return {name, browser_download_url: url}
}

function fullRelease(overrides: Record<string, unknown> = {}) {
  const manifest = {
    schema: 1,
    channel: 'stable',
    type: 'full',
    nativeVersion: '1.2.0',
    webVersion: '1.2.0',
    assetName: 'app.apk',
    sha256: SHA,
    notes: '完整包说明',
  }
  return {
    id: 10,
    tag_name: 'v1.2.0',
    prerelease: false,
    body: manifestBlock(manifest),
    assets: [asset('app.apk', 'https://gitee.test/dl/app.apk')],
    ...overrides,
  }
}

function hotRelease(overrides: Record<string, unknown> = {}) {
  const manifest = {
    schema: 1,
    channel: 'test',
    type: 'hot',
    nativeVersion: '1.0.2',
    webVersion: '1.0.2.1',
    assetName: 'bundle-1.0.2.1.zip',
    sha256: SHA2,
    notes: '热更说明',
  }
  return {
    id: 11,
    tag_name: 'v1.0.2-test.2',
    prerelease: true,
    body: manifestBlock(manifest),
    assets: [asset('bundle-1.0.2.1.zip', 'https://gitee.test/dl/bundle.zip')],
    ...overrides,
  }
}

function mockReleases(list: unknown[]): ReturnType<typeof vi.fn> {
  const fetchMock = vi.fn((url: string) => {
    if (url.includes('/attach_files')) {
      return Promise.resolve(new Response(JSON.stringify([asset('fallback.apk', 'https://gitee.test/dl/fallback.apk')]), {status: 200}))
    }
    return Promise.resolve(new Response(JSON.stringify(list), {status: 200}))
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

describe('compareVersions', () => {
  it('比较三段/四段版本并允许 v 前缀', () => {
    expect(compareVersions('1.0.1', 'v1.0.1')).toBe(0)
    expect(compareVersions('1.2.0', '1.10.0')).toBe(-1)
    expect(compareVersions('1.0.2.1', '1.0.2')).toBe(1)
    expect(compareVersions('1.0.2.10', '1.0.2.9')).toBe(1)
  })
  it('非法版本返回 null', () => {
    expect(compareVersions('1.0', '1.1.0')).toBeNull()
    expect(compareVersions('1.0.0-beta', '1.0.0')).toBeNull()
  })
})

describe('parseGiteeRelease', () => {
  it('兼容旧 Release：取更高版本、正文与 .apk 附件', () => {
    const payload = {
      tag_name: 'v1.2.3',
      body: ' 修复若干问题\n新增更新弹窗 ',
      prerelease: false,
      attach_files: [asset('app.apk', 'https://gitee.com/o/r/releases/download/v1.2.3/app.apk')],
    }
    expect(parseGiteeRelease(payload, '1.0.1')).toEqual({
      kind: 'full',
      version: '1.2.3',
      notes: '修复若干问题\n新增更新弹窗',
      apkUrl: 'https://gitee.com/o/r/releases/download/v1.2.3/app.apk',
      sha256: '',
      releaseTag: 'v1.2.3',
      assetName: '',
    })
  })

  it('相同/更低/非法 tag、prerelease、无 APK 都不提示', () => {
    const withApk = {tag_name: 'v1.2.3', prerelease: false, attach_files: [asset('app.apk', 'https://x/y.apk')]}
    expect(parseGiteeRelease(withApk, '1.2.3')).toBeNull()
    expect(parseGiteeRelease(withApk, '2.0.0')).toBeNull()
    expect(parseGiteeRelease({...withApk, tag_name: 'latest'}, '1.0.1')).toBeNull()
    expect(parseGiteeRelease({...withApk, prerelease: true}, '1.0.1')).toBeNull()
    expect(parseGiteeRelease({tag_name: 'v1.2.3', prerelease: false}, '1.0.1')).toBeNull()
    expect(parseGiteeRelease(null, '1.0.1')).toBeNull()
  })
})

describe('parseUpdateManifest', () => {
  it('解析 monitoring-update 代码块并规范 sha256', () => {
    const raw = {
      schema: 1,
      channel: 'stable',
      type: 'hot',
      nativeVersion: '1.0.1',
      webVersion: '1.0.1.1',
      assetName: 'bundle.zip',
      sha256: SHA.toUpperCase(),
      notes: '  说明  ',
    }
    expect(parseUpdateManifest(manifestBlock(raw))).toEqual({
      ...raw,
      sha256: SHA,
      notes: '说明',
    })
  })

  it('非法 JSON/字段/校验和返回 null', () => {
    expect(parseUpdateManifest('no manifest')).toBeNull()
    expect(parseUpdateManifest('```monitoring-update\n{bad}\n```')).toBeNull()
    for (const patch of [
      {schema: 2},
      {channel: 'beta'},
      {type: 'zip'},
      {assetName: 'app.txt'},
      {sha256: 'abc'},
      {nativeVersion: '1.0'},
    ]) {
      const raw = {
        schema: 1,
        channel: 'stable',
        type: 'hot',
        nativeVersion: '1.0.1',
        webVersion: '1.0.1.1',
        assetName: 'bundle.zip',
        sha256: SHA,
        notes: '',
        ...patch,
      }
      expect(parseUpdateManifest(manifestBlock(raw))).toBeNull()
    }
  })
})

describe('checkForUpdate', () => {
  it('未配置仓库时直接返回 null，不发请求', async () => {
    vi.stubEnv('VITE_GITEE_REPO', '')
    const fetchMock = vi.fn()
    vi.stubGlobal('fetch', fetchMock)
    await expect(checkForUpdate('1.0.1')).resolves.toBeNull()
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('请求 Release 列表并解析 full manifest', async () => {
    vi.stubEnv('VITE_GITEE_REPO', 'owner/release-repo')
    vi.stubEnv('VITE_GITEE_API_BASE', 'https://gitee.test/api/v5/')
    const fetchMock = mockReleases([fullRelease()])
    await expect(checkForUpdate('1.0.1', '1.0.1', 'stable')).resolves.toEqual({
      kind: 'full',
      version: '1.2.0',
      notes: '完整包说明',
      apkUrl: 'https://gitee.test/dl/app.apk',
      sha256: SHA,
      releaseTag: 'v1.2.0',
      assetName: 'app.apk',
    })
    expect(fetchMock.mock.calls[0][0]).toBe('https://gitee.test/api/v5/repos/owner/release-repo/releases?page=1&per_page=20')
  })

  it('hot 只在 nativeVersion 相同且 webVersion 更高时返回', async () => {
    vi.stubEnv('VITE_GITEE_REPO', 'owner/release-repo')
    mockReleases([hotRelease()])
    await expect(checkForUpdateOutcome('1.0.2', '1.0.2', 'test')).resolves.toEqual({
      release: {
        kind: 'hot',
        nativeVersion: '1.0.2',
        webVersion: '1.0.2.1',
        notes: '热更说明',
        bundleUrl: 'https://gitee.test/dl/bundle.zip',
        sha256: SHA2,
        releaseTag: 'v1.0.2-test.2',
        assetName: 'bundle-1.0.2.1.zip',
      },
      failed: false,
    })
    vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(new Response(JSON.stringify([hotRelease()]), {status: 200}))))
    await expect(checkForUpdate('1.0.1', '1.0.2.0', 'test')).resolves.toBeNull()
    await expect(checkForUpdate('1.0.2', '1.0.2.1', 'test')).resolves.toBeNull()
  })

  it('full 优先于 hot，且按最高版本选择', async () => {
    vi.stubEnv('VITE_GITEE_REPO', 'owner/release-repo')
    mockReleases([hotRelease(), fullRelease(), fullRelease({id: 12, tag_name: 'v1.3.0', body: manifestBlock({
      schema: 1,
      channel: 'stable',
      type: 'full',
      nativeVersion: '1.3.0',
      webVersion: '1.3.0',
      assetName: 'app.apk',
      sha256: SHA,
      notes: '',
    })})])
    const out = await checkForUpdateOutcome('1.0.2', '1.0.2', 'stable')
    expect(out.release?.kind).toBe('full')
    if (out.release?.kind === 'full') expect(out.release.version).toBe('1.3.0')
  })

  it('stable 忽略测试 Release，test 通道也只接受 prerelease + channel=test', async () => {
    vi.stubEnv('VITE_GITEE_REPO', 'owner/release-repo')
    mockReleases([hotRelease()])
    await expect(checkForUpdate('1.0.2', '1.0.2', 'stable')).resolves.toBeNull()
    vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(new Response(JSON.stringify([hotRelease({prerelease: false})]), {status: 200}))))
    await expect(checkForUpdate('1.0.2', '1.0.2', 'test')).resolves.toBeNull()
  })

  it('Release 列表缺附件时回退 attach_files 接口', async () => {
    vi.stubEnv('VITE_GITEE_REPO', 'owner/release-repo')
    const release = fullRelease({assets: []})
    release.assets = []
    const fetchMock = vi.fn((url: string) => {
      if (url.includes('/attach_files')) {
        return Promise.resolve(new Response(JSON.stringify([asset('app.apk', 'https://gitee.test/dl/fallback.apk')]), {status: 200}))
      }
      return Promise.resolve(new Response(JSON.stringify([release]), {status: 200}))
    })
    vi.stubGlobal('fetch', fetchMock)
    const out = await checkForUpdateOutcome('1.0.1', '1.0.1', 'stable')
    expect(out.release?.kind).toBe('full')
    if (out.release?.kind === 'full') expect(out.release.apkUrl).toBe('https://gitee.test/dl/fallback.apk')
    expect(fetchMock.mock.calls.some(([u]) => String(u).includes('/attach_files'))).toBe(true)
  })

  it('未设置 VITE_GITEE_API_BASE 时走自有后端代理', async () => {
    vi.stubEnv('VITE_GITEE_REPO', 'owner/release-repo')
    vi.stubEnv('VITE_API_BASE', 'https://monitor.api.gzykzy.top/')
    const fetchMock = mockReleases([fullRelease()])
    await checkForUpdate('1.0.1', '1.0.1', 'stable')
    expect(fetchMock.mock.calls[0][0]).toBe(
      'https://monitor.api.gzykzy.top/api/v1/gitee/repos/owner/release-repo/releases?page=1&per_page=20',
    )
  })

  it('404/网络错误返回 null，不抛', async () => {
    vi.stubEnv('VITE_GITEE_REPO', 'owner/release-repo')
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('{"message":"Not Found"}', {status: 404})))
    await expect(checkForUpdate('1.0.1')).resolves.toBeNull()
    await expect(checkForUpdateOutcome('1.0.1')).resolves.toEqual({release: null, failed: false})
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('offline')))
    await expect(checkForUpdate('1.0.1')).resolves.toBeNull()
    await expect(checkForUpdateOutcome('1.0.1')).resolves.toEqual({release: null, failed: true})
  })
})

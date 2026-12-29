import { afterEach, describe, expect, it, vi } from 'vitest'

import { checkForUpdate, checkForUpdateOutcome, compareVersions, parseGiteeRelease } from './gitee'

afterEach(() => {
  vi.unstubAllEnvs()
  vi.unstubAllGlobals()
})

describe('compareVersions', () => {
  it('比较三段版本并允许 v 前缀', () => {
    expect(compareVersions('1.0.1', 'v1.0.1')).toBe(0)
    expect(compareVersions('1.2.0', '1.10.0')).toBe(-1)
    expect(compareVersions('v2.0.0', '1.9.9')).toBe(1)
  })
  it('非法版本返回 null', () => {
    expect(compareVersions('1.0', '1.0.0')).toBeNull()
    expect(compareVersions('1.0.0-beta', '1.0.0')).toBeNull()
  })
})

describe('parseGiteeRelease', () => {
  const base = {
    tag_name: 'v1.2.3',
    body: ' 修复若干问题\n新增更新弹窗 ',
    prerelease: false,
    assets: [{ name: 'v1.2.3.zip', browser_download_url: 'https://gitee.com/o/r/archive/v1.2.3.zip' }],
  }

  it('取更高版本、正文与 .apk 附件', () => {
    const payload = {
      ...base,
      assets: [...base.assets, { name: 'monitoring-v1.2.3.apk', browser_download_url: 'https://gitee.com/o/r/releases/download/v1.2.3/monitoring-v1.2.3.apk' }],
    }
    expect(parseGiteeRelease(payload, '1.0.1')).toEqual({
      version: '1.2.3',
      notes: '修复若干问题\n新增更新弹窗',
      apkUrl: 'https://gitee.com/o/r/releases/download/v1.2.3/monitoring-v1.2.3.apk',
    })
  })

  it('兼容 Gitee attach_files / browserDownloadUrl 字段', () => {
    const payload = {
      tag_name: '1.2.3',
      body: '',
      attach_files: [{ name: 'app.apk', browserDownloadUrl: 'https://gitee.com/o/r/releases/download/1.2.3/app.apk' }],
    }
    expect(parseGiteeRelease(payload, '1.0.1')).toEqual({
      version: '1.2.3',
      notes: '',
      apkUrl: 'https://gitee.com/o/r/releases/download/1.2.3/app.apk',
    })
  })

  it('相同/更低/非法 tag、prerelease、无 APK 都不提示', () => {
    const withApk = { ...base, attach_files: [{ name: 'app.apk', browser_download_url: 'https://x/y.apk' }] }
    expect(parseGiteeRelease(withApk, '1.2.3')).toBeNull()
    expect(parseGiteeRelease(withApk, '2.0.0')).toBeNull()
    expect(parseGiteeRelease({ ...withApk, tag_name: 'latest' }, '1.0.1')).toBeNull()
    expect(parseGiteeRelease({ ...withApk, prerelease: true }, '1.0.1')).toBeNull()
    expect(parseGiteeRelease({ ...base }, '1.0.1')).toBeNull()
    expect(parseGiteeRelease(null, '1.0.1')).toBeNull()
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

  it('请求 releases/latest 并解析 APK 附件', async () => {
    vi.stubEnv('VITE_GITEE_REPO', 'owner/release-repo')
    vi.stubEnv('VITE_GITEE_API_BASE', 'https://gitee.test/api/v5/')
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({
          tag_name: 'v1.1.0',
          body: '更新说明',
          attach_files: [{ name: 'app-release.apk', browser_download_url: 'https://gitee.test/dl/app-release.apk' }],
        }),
        { status: 200 },
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    await expect(checkForUpdate('1.0.1')).resolves.toEqual({
      version: '1.1.0',
      notes: '更新说明',
      apkUrl: 'https://gitee.test/dl/app-release.apk',
    })
    expect(fetchMock.mock.calls[0][0]).toBe('https://gitee.test/api/v5/repos/owner/release-repo/releases/latest')
  })

  it('404/网络错误返回 null，不抛', async () => {
    vi.stubEnv('VITE_GITEE_REPO', 'owner/release-repo')
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('{"message":"Not Found"}', { status: 404 })))
    await expect(checkForUpdate('1.0.1')).resolves.toBeNull()
    await expect(checkForUpdateOutcome('1.0.1')).resolves.toEqual({release: null, failed: false})
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('offline')))
    await expect(checkForUpdate('1.0.1')).resolves.toBeNull()
    await expect(checkForUpdateOutcome('1.0.1')).resolves.toEqual({release: null, failed: true})
  })
})

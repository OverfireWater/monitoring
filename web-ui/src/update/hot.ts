// Android 原生热更新封装：Capgo 手动模式，不使用 Capgo Cloud / 统计。
// 仅替换 WebView 的 Web 资源；原生改动必须通过完整 APK。
import { Capacitor } from '@capacitor/core'
import { CapacitorUpdater } from '@capgo/capacitor-updater'
import { compareVersions, type HotRelease } from './gitee'

export type HotUpdateResult = 'staged' | 'already' | 'skipped' | 'failed'

export type HotState = {
  bundleId: string
  webVersion: string
  nativeVersion: string
}

let readyCalled = false
let bootPromise: Promise<void> | null = null
let pending: HotRelease | null = null
let inflight: Promise<HotUpdateResult> | null = null
let retryTimer: number | null = null
let retryCount = 0
let downloadListener: Promise<void> | null = null
const RETRY_DELAYS_MS = [5000, 15000, 60000]
const FAILED_KEY = 'mn_hot_failed_versions'
const progressByVersion = new Map<string, number>()

export function updaterAvailable(): boolean {
  return Capacitor.isNativePlatform()
}

function failedVersions(): string[] {
  try {
    const raw = localStorage.getItem(FAILED_KEY)
    const parsed = raw ? JSON.parse(raw) : []
    return Array.isArray(parsed) ? parsed.filter((v): v is string => typeof v === 'string') : []
  } catch (e) {
    return []
  }
}

function rememberFailed(version: string) {
  if (!version) return
  const next = Array.from(new Set([...failedVersions(), version])).slice(-20)
  try {
    localStorage.setItem(FAILED_KEY, JSON.stringify(next))
  } catch {
    // 存储不可用时仅本次进程内生效
  }
}

function forgetFailed(version: string) {
  if (!version) return
  const next = failedVersions().filter((v) => v !== version)
  try {
    localStorage.setItem(FAILED_KEY, JSON.stringify(next))
  } catch {
    // ignore
  }
}

export function isHotVersionBlocked(version: string): boolean {
  return failedVersions().includes(version)
}

async function doNotifyAppReady(): Promise<void> {
  if (!updaterAvailable()) return
  try {
    const ready = await CapacitorUpdater.notifyAppReady()
    const currentVersion = ready?.bundle?.version
    if (currentVersion) forgetFailed(currentVersion)
  } catch (e) {
    console.warn('hot update notifyAppReady failed:', e instanceof Error ? e.message : e)
  }
  try {
    const failed = await CapacitorUpdater.getFailedUpdate()
    const version = failed?.bundle?.version
    if (version) {
      rememberFailed(version)
      console.warn('hot update failed and rolled back:', version)
    }
  } catch (e) {
    console.warn('hot update getFailedUpdate failed:', e instanceof Error ? e.message : e)
  }
}

// 每个 Web 资源包启动成功后调用一次；未调用会被 Capgo 判定失败并回退。
export function notifyAppReadyOnce(): Promise<void> {
  if (!readyCalled) {
    readyCalled = true
    bootPromise = doNotifyAppReady()
  }
  return bootPromise ?? Promise.resolve()
}

export async function currentHotState(): Promise<HotState> {
  if (!updaterAvailable()) {
    return {bundleId: 'builtin', webVersion: __WEB_VERSION__, nativeVersion: __APP_VERSION__}
  }
  try {
    const current = await CapacitorUpdater.current()
    return {
      bundleId: current.bundle.id,
      webVersion: current.bundle.version || __WEB_VERSION__,
      nativeVersion: current.native || __APP_VERSION__,
    }
  } catch (e) {
    console.warn('hot update current failed:', e instanceof Error ? e.message : e)
    return {bundleId: 'builtin', webVersion: __WEB_VERSION__, nativeVersion: __APP_VERSION__}
  }
}

function clearRetryTimer() {
  if (retryTimer !== null) {
    window.clearTimeout(retryTimer)
    retryTimer = null
  }
}

function isPermanentDownloadError(error: unknown): boolean {
  const message = error instanceof Error ? error.message : String(error)
  return /checksum|invalid zip|not a valid zip|index\.html|manifest/i.test(message)
}

function ensureDownloadListener(): Promise<void> {
  if (!updaterAvailable()) return Promise.resolve()
  if (!downloadListener) {
    downloadListener = Promise.all([
      CapacitorUpdater.addListener('download', (event) => {
        const version = event.bundle?.version
        if (version) progressByVersion.set(version, Math.max(progressByVersion.get(version) ?? 0, event.percent))
      }),
      CapacitorUpdater.addListener('downloadFailed', (event) => {
        const e = event as {version?: string; error?: string}
        if (!e.version) return
        const reachedFinishPhase = (progressByVersion.get(e.version) ?? 0) >= 71
        if (isPermanentDownloadError(e.error ?? '') || reachedFinishPhase) rememberFailed(e.version)
      }),
    ]).then(() => undefined).catch((e) => {
      console.warn('hot update listener failed:', e instanceof Error ? e.message : e)
    })
  }
  return downloadListener
}

function scheduleRetry(release: HotRelease) {
  pending = release
  clearRetryTimer()
  if (typeof navigator !== 'undefined' && navigator.onLine === false) return
  const delay = RETRY_DELAYS_MS[Math.min(retryCount, RETRY_DELAYS_MS.length - 1)]
  retryCount++
  retryTimer = window.setTimeout(() => {
    retryTimer = null
    void retryPendingHotUpdate()
  }, delay)
}

async function ensureNext(releaseId: string): Promise<void> {
  await CapacitorUpdater.next({id: releaseId})
}

async function stage(release: HotRelease): Promise<HotUpdateResult> {
  const state = await currentHotState()
  if (release.nativeVersion !== state.nativeVersion) return 'skipped'
  const cmp = compareVersions(release.webVersion, state.webVersion)
  if (cmp === null || cmp <= 0) return 'already'

  const list = await CapacitorUpdater.list()
  const existing = list.bundles.find((b) => b.version === release.webVersion && b.status !== 'error')
  if (existing) {
    if (existing.status === 'success' || existing.status === 'pending') {
      await ensureNext(existing.id)
    }
    return 'staged'
  }

  const bundle = await CapacitorUpdater.download({
    url: release.bundleUrl,
    version: release.webVersion,
    checksum: release.sha256,
  })
  await ensureNext(bundle.id)
  return 'staged'
}

// downloadHotUpdate：静默下载并排队到下次切后台/重启生效；失败进入重试。
export async function downloadHotUpdate(release: HotRelease): Promise<HotUpdateResult> {
  if (!updaterAvailable()) return 'skipped'
  if (isHotVersionBlocked(release.webVersion)) return 'skipped'
  if (inflight) return inflight
  await ensureDownloadListener()
  pending = release
  clearRetryTimer()
  inflight = stage(release)
    .then((result) => {
      progressByVersion.delete(release.webVersion)
      if (result === 'staged' || result === 'already') {
        pending = null
        retryCount = 0
      }
      return result
    })
    .catch((e) => {
      console.warn('hot update download failed:', e instanceof Error ? e.message : e)
      const reachedFinishPhase = (progressByVersion.get(release.webVersion) ?? 0) >= 71
      if (isPermanentDownloadError(e) || reachedFinishPhase) {
        rememberFailed(release.webVersion)
        pending = null
        return 'failed' as const
      }
      progressByVersion.delete(release.webVersion)
      scheduleRetry(release)
      return 'failed' as const
    })
    .finally(() => {
      inflight = null
    })
  return inflight
}

// retryPendingHotUpdate：网络恢复 / 回到前台 / 下次启动时重试未完成版本。
export async function retryPendingHotUpdate(): Promise<HotUpdateResult | null> {
  if (!pending || !updaterAvailable()) return null
  if (typeof navigator !== 'undefined' && navigator.onLine === false) return 'failed'
  return downloadHotUpdate(pending)
}

export function pendingHotRelease(): HotRelease | null {
  return pending
}

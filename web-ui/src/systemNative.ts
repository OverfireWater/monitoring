// 原生系统桥：打开外部链接、应用内下载并安装更新。浏览器 dev 回落到 window.open。
import { Capacitor, registerPlugin, type PluginListenerHandle } from '@capacitor/core'

export type UpdateDownloadProgress = { percent: number; downloaded: number; total: number }
export type UpdateInstallResult = { started: boolean; needPermission: boolean; message?: string }

type SystemNativePlugin = {
  openUrl(opts: { url: string }): Promise<void>
  setSystemBarsTheme(opts: { dark: boolean }): Promise<void>
  downloadUpdate(opts: { url: string; fileName: string; sha256: string }): Promise<{ path: string; bytes: number }>
  installUpdate(opts: { path: string }): Promise<UpdateInstallResult>
  addListener(
    eventName: 'downloadProgress',
    listenerFunc: (data: UpdateDownloadProgress) => void,
  ): Promise<PluginListenerHandle>
}

const SystemNative = registerPlugin<SystemNativePlugin>('SystemNative')

export async function openExternalUrl(url: string): Promise<void> {
  if (!/^https?:\/\//i.test(url)) throw new Error('仅支持 http/https 链接')
  if (Capacitor.isNativePlatform()) {
    await SystemNative.openUrl({ url })
    return
  }
  window.open(url, '_blank', 'noopener')
}

// 原生壳内切换状态栏/导航栏图标明暗（深色页传 true）；浏览器无操作。
export async function setSystemBarsTheme(dark: boolean): Promise<void> {
  if (!Capacitor.isNativePlatform()) return
  try {
    await SystemNative.setSystemBarsTheme({dark})
  } catch (e) {
    console.warn('set system bars theme failed:', e instanceof Error ? e.message : e)
  }
}

// 应用内下载更新 APK（仅原生）：监听原生 downloadProgress 事件，resolve 本地 APK 路径。
export async function downloadUpdateApk(
  url: string,
  fileName: string,
  sha256: string,
  onProgress: (p: UpdateDownloadProgress) => void,
): Promise<string> {
  if (!Capacitor.isNativePlatform()) throw new Error('仅 Android App 支持应用内下载')
  let handle: PluginListenerHandle | null = null
  try {
    handle = await SystemNative.addListener('downloadProgress', onProgress)
    const result = await SystemNative.downloadUpdate({url, fileName, sha256})
    return result.path
  } finally {
    if (handle) await handle.remove()
  }
}

// 调起系统安装器；未授权安装未知应用时返回 needPermission，用户授权返回后由原生自动继续。
export async function installDownloadedUpdate(path: string): Promise<UpdateInstallResult> {
  const result = await SystemNative.installUpdate({path})
  return {
    started: !!result.started,
    needPermission: !!result.needPermission,
    message: result.message,
  }
}

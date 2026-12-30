// 原生系统桥：打开外部链接（APK 下载用）。浏览器 dev 回落到 window.open。
import { Capacitor, registerPlugin } from '@capacitor/core'

type SystemNativePlugin = {
  openUrl(opts: { url: string }): Promise<void>
  setSystemBarsTheme(opts: { dark: boolean }): Promise<void>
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

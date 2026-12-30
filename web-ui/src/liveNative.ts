// 原生实时播放桥接：实时画面在 Android 原生播放页里渲染，WebView 只负责发指令。
// 取凭据由页面通过 /devices/:id/credentials 完成，插件本身不碰鉴权。
import { Capacitor, registerPlugin } from '@capacitor/core'

export type NativeLiveOptions = {
  did: string
  pwd: string
  alias: string
  canPtz: boolean
  // 设备 ID（列表用于读首帧缩略图）
  deviceId?: number
  // 后端 /api/v1/devices 的 devType：原生侧按机型做云台门控（未知/缺省视为不隐藏）。
  devType?: string
  // 多镜头设备的通道数（v2.1 设计稿）；start 原样透传给原生侧（当前原生侧只播主通道）。
  channelCount?: number
}

// start 在原生播放页关闭后 resolve：reason 是短字符串（如 back / stop / no-hevc / connect-failed:…）。
export type NativeLiveResult = { reason: string }

// 插件契约与 Android 侧 LiveNative 一致：start / stop / ptz。
type LiveNativePlugin = {
  start(opts: NativeLiveOptions): Promise<NativeLiveResult>
  stop(): Promise<void>
  ptz(opts: { action: number; speed: number }): Promise<{ ok: boolean }>
  getThumbnail(opts: { deviceId: number }): Promise<{ dataUrl: string | null }>
}

const LiveNative = registerPlugin<LiveNativePlugin>('LiveNative')

// nativeLiveAvailable 仅 Capacitor 的 Android 原生壳内为 true；浏览器站点与 PC 端没有原生播放页。
export function nativeLiveAvailable(): boolean {
  return Capacitor.isNativePlatform() && Capacitor.getPlatform() === 'android'
}

// 读取 Android 原生播放页缓存的设备首帧缩略图；非原生环境返回 null，列表使用占位图。
export async function getNativeThumbnail(deviceId: number): Promise<string | null> {
  if (!nativeLiveAvailable()) return null
  try {
    const res = await LiveNative.getThumbnail({deviceId})
    return res?.dataUrl ?? null
  } catch {
    return null
  }
}

// startNativeLive 打开原生播放页并起播；Promise 在播放页关闭后 resolve。
// opts 整体透传（含可选 channelCount），新增字段不影响旧调用方。
export function startNativeLive(opts: NativeLiveOptions): Promise<NativeLiveResult> {
  return LiveNative.start(opts)
}

// stopNativeLive 让原生播放页退出；页面卸载时调用。
export function stopNativeLive(): Promise<void> {
  return LiveNative.stop()
}

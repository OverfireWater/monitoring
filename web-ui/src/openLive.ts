// 首页卡片 → 原生实时播放页：取凭据并发起播放，不经过中间页。
// 取凭据只在内存里交给原生插件，不写日志、不上页面。
import { api, ApiError } from './api/http'
import { isAuthLost } from './admission'
import { nativeLiveAvailable, startNativeLive } from './liveNative'

export type LiveTarget = {
  id: number
  alias: string
  canPtz: boolean
  devType: string
  channelCount: number
}

// ok=true 时 reason 是原生页关闭原因（back / stop / no-hevc / …），调用方据此刷新列表即可。
// ok=false 时 forbidden=true 表示票据已失效（调用方回准入页）；否则 message 给用户看。
export type OpenLiveResult =
  | { ok: true; reason: string }
  | { ok: false; forbidden: boolean; message: string }

export async function openLive(t: LiveTarget): Promise<OpenLiveResult> {
  if (!nativeLiveAvailable()) {
    return { ok: false, forbidden: false, message: '实时画面需要在 Android App 内查看' }
  }
  let cred: { uid: string; pwd: string }
  try {
    cred = await api.get<{ uid: string; pwd: string }>(`devices/${t.id}/credentials`)
  } catch (e) {
    if (isAuthLost(e)) return { ok: false, forbidden: true, message: '' }
    if (e instanceof ApiError && e.status === 404) {
      return { ok: false, forbidden: false, message: '设备不存在或未授权' }
    }
    if (e instanceof ApiError && e.status === 409) {
      return { ok: false, forbidden: false, message: '该设备尚未配置取流凭据，请联系管理员' }
    }
    return { ok: false, forbidden: false, message: e instanceof ApiError ? e.message : String(e) }
  }
  try {
    const result = await startNativeLive({
      did: cred.uid,
      pwd: cred.pwd,
      alias: t.alias,
      canPtz: t.canPtz,
      devType: t.devType,
      channelCount: t.channelCount,
      deviceId: t.id,
    })
    return { ok: true, reason: result.reason }
  } catch (e) {
    return { ok: false, forbidden: false, message: e instanceof Error ? e.message : String(e) }
  }
}

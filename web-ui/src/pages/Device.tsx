// 设备详情页：实时画面在 Android 原生播放页里渲染，WebView 只负责取凭据并发起播放指令。
// 回放本版不做（决策 D8），回放入口已移除。v2 改成深色全屏的发起/失败提示页。
import { useCallback, useEffect, useRef, useState } from 'react'
import { api, ApiError } from '../api/http'
import { isAuthLost } from '../admission'
import { nativeLiveAvailable, startNativeLive, stopNativeLive } from '../liveNative'
import { setSystemBarsTheme } from '../systemNative'

type Props = {
  deviceId: number
  alias: string
  canPtz: boolean
  devType: string
  channelCount: number
  onBack: () => void
  onForbidden: () => void
}

type Phase = 'unavailable' | 'opening' | 'closed' | 'error'

export default function Device({ deviceId, alias, canPtz, devType, channelCount, onBack, onForbidden }: Props) {
  const [phase, setPhase] = useState<Phase>(() => (nativeLiveAvailable() ? 'opening' : 'unavailable'))
  const [message, setMessage] = useState('')
  const [retryable, setRetryable] = useState(false)
  // 原生播放页是否已起播（卸载时据此决定要不要发 stop）。
  const playing = useRef(false)
  // 每次打开递增；异步返回后不一致说明页面已卸载或被新一次打开取代，不再改状态。
  const seq = useRef(0)

  // 深色实时页：状态栏/导航栏换成浅色图标；离开时恢复浅色页的深色图标。
  useEffect(() => {
    void setSystemBarsTheme(true)
    return () => {
      void setSystemBarsTheme(false)
    }
  }, [])

  const open = useCallback(async () => {
    const my = ++seq.current
    if (!nativeLiveAvailable()) {
      setPhase('unavailable')
      return
    }
    setPhase('opening')
    setMessage('')
    setRetryable(false)
    let cred: { uid: string; pwd: string }
    try {
      // 凭据只在内存中交给原生插件，不写日志、不上页面。
      cred = await api.get<{ uid: string; pwd: string }>(`devices/${deviceId}/credentials`)
    } catch (e) {
      if (my !== seq.current) return
      if (isAuthLost(e)) {
        onForbidden()
        return
      }
      if (e instanceof ApiError && e.status === 404) {
        setMessage('设备不存在或未授权')
        setPhase('error')
        return
      }
      if (e instanceof ApiError && e.status === 409) {
        setMessage('该设备尚未配置取流凭据，请联系管理员')
        setPhase('error')
        return
      }
      setMessage(e instanceof ApiError ? e.message : String(e))
      setRetryable(true)
      setPhase('error')
      return
    }
    if (my !== seq.current) return
    playing.current = true
    try {
      const result = await startNativeLive({ did: cred.uid, pwd: cred.pwd, alias, canPtz, devType, channelCount, deviceId })
      if (my !== seq.current) return
      playing.current = false
      setMessage(result.reason)
      setPhase('closed')
    } catch (e) {
      if (my !== seq.current) return
      playing.current = false
      setMessage(e instanceof Error ? e.message : String(e))
      setRetryable(true)
      setPhase('error')
    }
  }, [deviceId, alias, canPtz, devType, channelCount, onForbidden])

  useEffect(() => {
    void open()
    return () => {
      seq.current += 1
      if (playing.current) {
        playing.current = false
        // 页面已卸载，停止失败无处提示，只能忽略。
        void stopNativeLive().catch(() => {})
      }
    }
  }, [open])

  return (
    <main className="page dark">
      <header className="dark-top">
        <button type="button" className="iconbtn" aria-label="返回设备列表" onClick={onBack}>
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
            <path d="M15 5l-7 7 7 7" />
          </svg>
        </button>
        <span className="dark-title">{alias || `设备 ${deviceId}`}</span>
      </header>
      <div className="dark-body">
        {phase === 'unavailable' && (
          <>
            <p className="dark-msg">实时画面需要在 Android App 内查看</p>
            <p className="hint">当前是网页预览，只展示设备信息；请安装手机 App 后查看实时画面。</p>
            <button type="button" className="btn-primary" onClick={onBack}>
              返回设备列表
            </button>
          </>
        )}
        {phase === 'opening' && (
          <div className="center-box">
            <span className="spinner light" role="progressbar" aria-label="正在打开实时画面" />
            <p className="hint">正在打开实时画面…</p>
          </div>
        )}
        {phase === 'closed' && (
          <>
            <p className="dark-msg">实时画面已关闭（{message}）</p>
            <button type="button" className="btn-primary" onClick={() => void open()}>
              重新打开实时画面
            </button>
          </>
        )}
        {phase === 'error' && (
          <>
            <p className="dark-msg dark-error">{message}</p>
            {retryable && (
              <button type="button" className="btn-primary" onClick={() => void open()}>
                重试
              </button>
            )}
          </>
        )}
      </div>
    </main>
  )
}

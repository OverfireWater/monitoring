// 客户端主状态机（14 号 M3/M4）：启动即上报设备指纹，按后端准入状态渲染三页。
// 全程无账号/密码/验证码输入框；唯一人工动作是「刷新状态」与「申请换绑」。
import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { ApiError } from './api/http'
import { clearTicket, enroll, type EnrollState } from './admission'
import Pending from './pages/Pending'
import Disabled from './pages/Disabled'
import Devices from './pages/Devices'
import My from './pages/My'
import type { HomeTab } from './pages/ui'
import UpdateDialog from './update/UpdateDialog'
import { checkForUpdateOnce, checkForUpdateOutcome, updateCheckEnabled, type UpdateRelease } from './update/gitee'
import { openExternalUrl } from './systemNative'

// 等待/禁用页每 30 秒自动轮询一次状态（14 号 D14-6 方向 A：不做推送）。
const POLL_MS = 30_000

export default function App() {
  const [state, setState] = useState<EnrollState | null>(null)
  const [err, setErr] = useState('')
  const [refreshing, setRefreshing] = useState(true)
  // approved 后底部 tab 的容器状态：设备列表 / 我的（v2 设计稿）。
  const [tab, setTab] = useState<HomeTab>('devices')
  const polling = useRef(false)

  // APK 更新：每次冷启动查一次 Gitee 最新 Release（tag 管理版本，正文即更新说明）。
  const [update, setUpdate] = useState<UpdateRelease | null>(null)
  const [updateOpen, setUpdateOpen] = useState(false)
  const [updateChecking, setUpdateChecking] = useState(() => updateCheckEnabled())
  const [updateNotice, setUpdateNotice] = useState('')
  const noticeTimer = useRef<number | null>(null)
  // 点了「下载」后本次启动不再自动进入实时页（避免浏览器下载时被原生播放页打断）。
  const [suppressAutoEnter, setSuppressAutoEnter] = useState(false)

  const refresh = useCallback(async () => {
    setRefreshing(true)
    try {
      const next = await enroll()
      if (next.status !== 'approved') clearTicket()
      setState(next)
      setErr('')
    } catch (e) {
      setErr(e instanceof ApiError ? e.message : String(e))
    } finally {
      setRefreshing(false)
    }
  }, [])

  useEffect(() => {
    void refresh()
  }, [refresh])

  // 更新检查：每次冷启动一次；失败静默、不阻塞首屏。
  useEffect(() => {
    if (!updateCheckEnabled()) return
    let alive = true
    void checkForUpdateOnce(__APP_VERSION__)
      .then((r) => {
        if (alive && r) {
          setUpdate(r)
          setUpdateOpen(true)
        }
      })
      .finally(() => {
        if (alive) setUpdateChecking(false)
      })
    return () => {
      alive = false
    }
  }, [])

  // 仅在非 approved 时轮询；approved 由设备页自己按 30 秒刷新。
  useEffect(() => {
    if (!state || state.status === 'approved') return
    const t = window.setInterval(() => {
      if (polling.current) return
      polling.current = true
      void refresh().finally(() => {
        polling.current = false
      })
    }, POLL_MS)
    return () => window.clearInterval(t)
  }, [state, refresh])

  // 离开已放行态（如被禁用/退回待审）时把 tab 复位，下次放行先回设备列表。
  useEffect(() => {
    if (state && state.status !== 'approved') setTab('devices')
  }, [state])

  // 设备页收到 401（票据被吊销，如被禁用/退回待审）时回到状态页重新判定。
  const onForbidden = useCallback(() => {
    clearTicket()
    void refresh()
  }, [refresh])

  const showNotice = useCallback((msg: string) => {
    setUpdateNotice(msg)
    if (noticeTimer.current !== null) window.clearTimeout(noticeTimer.current)
    noticeTimer.current = window.setTimeout(() => {
      setUpdateNotice('')
      noticeTimer.current = null
    }, 2200)
  }, [])

  useEffect(
    () => () => {
      if (noticeTimer.current !== null) window.clearTimeout(noticeTimer.current)
    },
    [],
  )

  // 「我的」页手动检查：有更新弹窗；否则提示已是最新/检查失败。
  const checkUpdateNow = useCallback(() => {
    if (updateChecking) return
    setUpdateChecking(true)
    void checkForUpdateOutcome(__APP_VERSION__)
      .then(({release, failed}) => {
        if (release) {
          setUpdate(release)
          setUpdateOpen(true)
        } else {
          showNotice(failed ? '检查更新失败，请稍后重试' : '当前已是最新版本')
        }
      })
      .finally(() => setUpdateChecking(false))
  }, [updateChecking, showNotice])

  const closeUpdate = useCallback(() => setUpdateOpen(false), [])
  const downloadUpdate = useCallback(() => {
    if (!update) return
    setSuppressAutoEnter(true)
    void openExternalUrl(update.apkUrl)
      .then(() => setUpdateOpen(false))
      .catch((e) => console.warn('open download failed:', e instanceof Error ? e.message : e))
  }, [update])

  // 更新检查/弹窗期间暂缓「单设备自动进入实时」，否则弹窗会被原生播放页盖住。
  const holdAutoEnter = updateChecking || updateOpen || suppressAutoEnter

  let content: ReactNode
  if (!state) {
    content = (
      <main className="page boot">
        <div className="brand-bar">
          <img className="brand-logo" src="/logo.png" alt="" aria-hidden="true" />
        <span className="brand">监控</span>
        </div>
        <div className="center-box grow">
          <span className="spinner" role="progressbar" aria-label="正在确认设备状态" />
          <p className="state-title">正在确认设备状态…</p>
          {err ? (
            <>
              <p className="error">{err}</p>
              <button type="button" className="btn-primary btn-inline" disabled={refreshing} onClick={() => void refresh()}>
                {refreshing ? '重试中…' : '重试'}
              </button>
            </>
          ) : (
            <p className="hint">首次启动需要提交设备信息，请稍候。</p>
          )}
        </div>
      </main>
    )
  } else if (state.status === 'pending') {
    content = (
      <Pending
        clientNo={state.clientNo}
        createdAt={state.createdAt}
        onRefresh={() => void refresh()}
        refreshing={refreshing}
      />
    )
  } else if (state.status === 'disabled') {
    content = (
      <Disabled
        reason={state.reason}
        clientNo={state.clientNo}
        onRefresh={() => void refresh()}
        refreshing={refreshing}
      />
    )
  } else if (tab === 'my') {
    content = (
      <My
        clientNo={state.clientNo}
        refreshing={refreshing}
        onRefresh={() => void refresh()}
        onOpenDevices={() => setTab('devices')}
        onCheckUpdate={checkUpdateNow}
        updateChecking={updateChecking}
      />
    )
  } else {
    content = <Devices onForbidden={onForbidden} holdAutoEnter={holdAutoEnter} onOpenMy={() => setTab('my')} />
  }

  return (
    <>
      {content}
      {updateOpen && update ? (
        <UpdateDialog current={__APP_VERSION__} release={update} onDownload={downloadUpdate} onClose={closeUpdate} />
      ) : null}
      {updateNotice ? (
        <div className="update-toast" role="status">
          {updateNotice}
        </div>
      ) : null}
    </>
  )
}

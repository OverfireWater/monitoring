// 客户端主状态机（14 号 M3/M4）：启动即上报设备指纹，按后端准入状态渲染三页。
// 全程无账号/密码/验证码输入框；唯一人工动作是「刷新状态」与「申请换绑」。
import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { ApiError } from './api/http'
import { clearTicket, enroll, type EnrollState } from './admission'
import Pending from './pages/Pending'
import Disabled from './pages/Disabled'
import Devices from './pages/Devices'
import My from './pages/My'
import About from './pages/About'
import type { HomeTab } from './pages/ui'
import { Capacitor } from '@capacitor/core'
import UpdateDialog, { type UpdateDownloadStatus } from './update/UpdateDialog'
import {
  checkForUpdateOnce,
  checkForUpdateOutcome,
  updateChannel,
  updateCheckEnabled,
  type UpdateRelease,
} from './update/gitee'
import {
  currentHotState,
  downloadHotUpdate,
  isHotVersionBlocked,
  notifyAppReadyOnce,
  retryPendingHotUpdate,
} from './update/hot'
import {
  downloadUpdateApk,
  installDownloadedUpdate,
  openExternalUrl,
} from './systemNative'

// 等待/禁用页每 30 秒自动轮询一次状态（14 号 D14-6 方向 A：不做推送）。
const POLL_MS = 30_000

export default function App() {
  const [state, setState] = useState<EnrollState | null>(null)
  const [err, setErr] = useState('')
  const [refreshing, setRefreshing] = useState(true)
  // approved 后底部 tab 的容器状态：设备列表 / 我的（v2 设计稿）。
  const [tab, setTab] = useState<HomeTab>('devices')
  const polling = useRef(false)
  const lastHotCheck = useRef(0)

  // APK 更新：每次冷启动查一次 Gitee 最新 Release（tag 管理版本，正文即更新说明）。
  const [update, setUpdate] = useState<UpdateRelease | null>(null)
  const [updateOpen, setUpdateOpen] = useState(false)
  const [updateChecking, setUpdateChecking] = useState(() => updateCheckEnabled())
  const [updateNotice, setUpdateNotice] = useState('')
  const noticeTimer = useRef<number | null>(null)
  // 完整包应用内下载：progress 为 -1 表示进度不确定；downloadedPathRef 保存已下载 APK 路径。
  const [updateDl, setUpdateDl] = useState<{ status: UpdateDownloadStatus; progress: number; error: string }>({
    status: 'idle',
    progress: 0,
    error: '',
  })
  const downloadedPathRef = useRef('')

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

  // 确认当前 Web 资源已成功渲染；未确认的坏包由 Capgo 在 appReadyTimeout 后回退。
  useEffect(() => {
    void notifyAppReadyOnce()
  }, [])

  // 更新检查：每次冷启动一次；full 弹窗，hot 静默下载；失败静默、不阻塞首屏。
  useEffect(() => {
    if (!updateCheckEnabled()) return
    let alive = true
    void notifyAppReadyOnce()
      .then(() => currentHotState())
      .then((s) => checkForUpdateOnce(__APP_VERSION__, s.webVersion, updateChannel()))
      .then((r) => {
        if (!alive || !r) return
        if (r.kind === 'full') {
          downloadedPathRef.current = ''
          setUpdateDl({status: 'idle', progress: 0, error: ''})
          setUpdate(r)
          setUpdateOpen(true)
        } else if (!isHotVersionBlocked(r.webVersion)) {
          void downloadHotUpdate(r)
        }
      })
      .finally(() => {
        if (alive) setUpdateChecking(false)
      })
    return () => {
      alive = false
    }
  }, [])

  // 前台恢复/联网后检查热更并重试未完成下载；每 6 小时最多检查一次。
  useEffect(() => {
    if (!updateCheckEnabled()) return
    const checkHot = () => {
      const now = Date.now()
      if (now - lastHotCheck.current < 6 * 60 * 60 * 1000) return
      lastHotCheck.current = now
      void currentHotState()
        .then((s) => checkForUpdateOutcome(__APP_VERSION__, s.webVersion, updateChannel()))
        .then(({release}) => {
          if (release?.kind === 'hot' && !isHotVersionBlocked(release.webVersion)) {
            void downloadHotUpdate(release)
          }
        })
        .catch((e) => console.warn('hot update check failed:', e instanceof Error ? e.message : e))
    }
    const onOnline = () => {
      void retryPendingHotUpdate()
      checkHot()
    }
    const onVisible = () => {
      if (document.visibilityState === 'visible') checkHot()
    }
    window.addEventListener('online', onOnline)
    document.addEventListener('visibilitychange', onVisible)
    const timer = window.setInterval(checkHot, 6 * 60 * 60 * 1000)
    return () => {
      window.removeEventListener('online', onOnline)
      document.removeEventListener('visibilitychange', onVisible)
      window.clearInterval(timer)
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

  // 「我的」页手动检查：full 弹窗；hot 静默排队；否则提示已是最新/检查失败。
  const checkUpdateNow = useCallback(() => {
    if (updateChecking) return
    setUpdateChecking(true)
    void currentHotState()
      .then((s) => checkForUpdateOutcome(__APP_VERSION__, s.webVersion, updateChannel()))
      .then(({release, failed}) => {
        if (!release) {
          showNotice(failed ? '检查更新失败，请稍后重试' : '当前已是最新版本')
          return
        }
        if (release.kind === 'full') {
          downloadedPathRef.current = ''
          setUpdateDl({status: 'idle', progress: 0, error: ''})
          setUpdate(release)
          setUpdateOpen(true)
          return
        }
        if (isHotVersionBlocked(release.webVersion)) {
          showNotice('当前已是最新版本')
          return
        }
        void downloadHotUpdate(release).then((result) => {
          if (result === 'staged') showNotice('更新已下载，下次启动生效')
          else if (result === 'already') showNotice('当前已是最新版本')
          else if (result === 'failed') showNotice('更新下载失败，将在联网后重试')
        })
      })
      .finally(() => setUpdateChecking(false))
  }, [updateChecking, showNotice])

  const closeUpdate = useCallback(() => {
    if (updateDl.status === 'downloading' || updateDl.status === 'installing') return
    setUpdateOpen(false)
    setUpdateDl({status: 'idle', progress: 0, error: ''})
  }, [updateDl.status])

  // 调起系统安装器；未授权「安装未知应用」时状态为 permission，用户返回后自动继续。
  const startInstall = useCallback(async (path: string) => {
    setUpdateDl({status: 'installing', progress: 100, error: ''})
    try {
      const result = await installDownloadedUpdate(path)
      if (result.needPermission) {
        setUpdateDl({
          status: 'permission',
          progress: 100,
          error: result.message || '请在系统设置中允许本应用安装应用，返回后自动继续',
        })
        return
      }
      if (!result.started) {
        setUpdateDl({status: 'failed', progress: 100, error: '无法打开系统安装器，请重试'})
        return
      }
      setUpdateOpen(false)
      setUpdateDl({status: 'idle', progress: 0, error: ''})
    } catch (e) {
      setUpdateDl({
        status: 'failed',
        progress: 100,
        error: e instanceof Error ? e.message : String(e),
      })
    }
  }, [])

  // 仅 Android App 应用内下载并显示进度；浏览器端退回外部浏览器下载。
  const downloadUpdate = useCallback(() => {
    if (!update) return
    if (!Capacitor.isNativePlatform()) {
      void openExternalUrl(update.apkUrl)
        .then(() => setUpdateOpen(false))
        .catch((e) => console.warn('open download failed:', e instanceof Error ? e.message : e))
      return
    }
    if (updateDl.status === 'downloading' || updateDl.status === 'installing') return
    setUpdateDl({status: 'downloading', progress: 0, error: ''})
    const fileName = update.assetName || `monitoring-${update.version}.apk`
    void downloadUpdateApk(update.apkUrl, fileName, update.sha256 || '', (p) => {
      const percent = p.total > 0 ? p.percent : -1
      setUpdateDl((prev) =>
        prev.status === 'downloading' ? {...prev, progress: percent} : prev,
      )
    })
      .then((path) => {
        downloadedPathRef.current = path
        return startInstall(path)
      })
      .catch((e) => {
        setUpdateDl({
          status: 'failed',
          progress: 0,
          error: e instanceof Error ? e.message : String(e),
        })
      })
  }, [update, updateDl.status, startInstall])

  const installUpdateAgain = useCallback(() => {
    if (!downloadedPathRef.current) {
      downloadUpdate()
      return
    }
    void startInstall(downloadedPathRef.current)
  }, [downloadUpdate, startInstall])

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
  } else if (tab === 'about') {
    content = <About onBack={() => setTab('my')} />
  } else if (tab === 'my') {
    content = (
      <My
        clientNo={state.clientNo}
        refreshing={refreshing}
        onRefresh={() => void refresh()}
        onOpenDevices={() => setTab('devices')}
        onOpenAbout={() => setTab('about')}
        onCheckUpdate={checkUpdateNow}
        updateChecking={updateChecking}
      />
    )
  } else {
    content = <Devices onForbidden={onForbidden} onOpenMy={() => setTab('my')} />
  }

  return (
    <>
      {content}
      {updateOpen && update ? (
        <UpdateDialog
          current={__APP_VERSION__}
          release={update}
          downloadStatus={updateDl.status}
          progress={updateDl.progress}
          error={updateDl.error}
          onDownload={downloadUpdate}
          onInstallAgain={installUpdateAgain}
          onClose={closeUpdate}
        />
      ) : null}
      {updateNotice ? (
        <div className="update-toast" role="status">
          {updateNotice}
        </div>
      ) : null}
    </>
  )
}

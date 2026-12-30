// 设备列表页（14 号 M5，v2 设计稿 01）：按后台别名展示；进入拉一次、每 30 秒静默刷新。
// 断网时回落到上次成功结果并标注「离线」（V5）。
import { useCallback, useEffect, useRef, useState } from 'react'
import { api, ApiError } from '../api/http'
import { ensureFreshTicket, isAuthLost } from '../admission'
import Device from './Device'
import TabBar from './ui'
import { getNativeThumbnail, nativeLiveAvailable } from '../liveNative'

// 能力矩阵由后端展开下发（12 号 M1/M2）：客户端不再自己解析位图。
type DeviceItem = {
  id: number
  alias: string
  devType: string
  status: number
  capabilities: number
  supportsLive: boolean
  supportsPtz: boolean
  supportsCloud: boolean
  hasSdCard: boolean
  hasAlert: boolean
  ptzEnabled: boolean
  channelCount: number
  playbackTypes: string[]
  lastSeenAt?: string
}

type DeviceList = { items: DeviceItem[]; total: number; page: number; size: number }

type Props = {
  onForbidden: () => void
  holdAutoEnter: boolean
  onOpenMy: () => void
}

// 缓存最近一次成功列表（只存展示字段，不含票据）；断网时用于 V5 的离线展示。
const CACHE_KEY = 'mn_devices_cache'

function readCache(): DeviceList | null {
  try {
    const raw = localStorage.getItem(CACHE_KEY)
    return raw ? (JSON.parse(raw) as DeviceList) : null
  } catch {
    return null
  }
}

function writeCache(list: DeviceList) {
  try {
    localStorage.setItem(CACHE_KEY, JSON.stringify(list))
  } catch {
    // 存储禁用时跳过缓存，不影响在线使用
  }
}

// 在线态与启用位是两件事（review-15e P3）：status 是后台启停位，lastSeenAt 才反映设备是否在报。
const STALE_MS = 5 * 60 * 1000
const PTR_THRESHOLD = 56
const PTR_MAX = 96
const PTR_DAMP = 0.6

function deviceStateText(d: DeviceItem): string {
  if (d.status !== 1) return '已停用'
  if (!d.lastSeenAt) return '状态未知 · 设备未上报'
  const seen = new Date(d.lastSeenAt).getTime()
  if (Number.isNaN(seen)) return '离线 · 时间未知'
  if (Date.now() - seen > STALE_MS) {
    return '离线 · 最后在线 ' + new Date(seen).toLocaleString('zh-CN', { hour12: false })
  }
  return '在线可用'
}

// 卡片只分在线/离线两态；离线包含已停用与未上报。
function isOnline(d: DeviceItem): boolean {
  return deviceStateText(d) === '在线可用'
}

// 本次页面打开期间只在第一次成功拿到列表时自动进入（恰好 1 台）；切到「我的」再回来不重复进入。
let autoEntered = false

export default function Devices({ onForbidden, onOpenMy, holdAutoEnter }: Props) {
  const [data, setData] = useState<DeviceList | null>(null)
  const [selected, setSelected] = useState<DeviceItem | null>(null)
  const [err, setErr] = useState('')
  const [refreshing, setRefreshing] = useState(false)
  const [offline, setOffline] = useState(false)
  const [thumbs, setThumbs] = useState<Record<number, string>>({})
  const [pull, setPull] = useState(0)
  const [ptrRefreshing, setPtrRefreshing] = useState(false)
  const scrollRef = useRef<HTMLDivElement>(null)
  const pullRef = useRef(0)
  const suppressClickRef = useRef(false)

  const load = useCallback(async () => {
    setRefreshing(true)
    try {
      await ensureFreshTicket()
      const list = await api.get<DeviceList>('devices')
      setData(list)
      writeCache(list)
      setOffline(false)
      setErr('')
    } catch (e) {
      if (isAuthLost(e)) {
        onForbidden()
        return
      }
      // 网络错误：用缓存列表兜底并标注离线；403 已在上分支处理
      if (!(e instanceof ApiError)) {
        const cached = readCache()
        if (cached) setData(cached)
        setOffline(true)
      }
      setErr(e instanceof ApiError ? e.message : String(e))
    } finally {
      setRefreshing(false)
    }
  }, [onForbidden])

  useEffect(() => {
    void load()
    const t = window.setInterval(() => void load(), 30_000)
    return () => window.clearInterval(t)
  }, [load])

  const manualRefresh = useCallback(async () => {
    setPtrRefreshing(true)
    try {
      await load()
    } finally {
      setPtrRefreshing(false)
    }
  }, [load])

  // 下拉刷新：列表滚动到顶部时，下拉显示水滴指示器；超过阈值松手刷新。
  // 触摸与桌面鼠标拖动都支持；拖动后抑制随后的 click，避免误进设备。
  useEffect(() => {
    const el = scrollRef.current
    if (!el) return
    let startY: number | null = null
    let startX = 0
    let active = false
    let moved = false
    const canStart = () => el.scrollTop <= 0 && !refreshing && !ptrRefreshing
    const reset = () => {
      active = false
      moved = false
      startY = null
      pullRef.current = 0
      setPull(0)
    }
    const finish = () => {
      if (!active) return
      const dist = pullRef.current
      const didMove = moved
      reset()
      if (didMove) {
        suppressClickRef.current = true
        window.setTimeout(() => { suppressClickRef.current = false }, 80)
      }
      if (dist >= PTR_THRESHOLD) void manualRefresh()
    }
    const applyPull = (dy: number) => {
      if (dy <= 0) {
        pullRef.current = 0
        setPull(0)
        if (dy < -4) {
          active = false
          startY = null
        }
        return false
      }
      moved = true
      const dist = Math.min(PTR_MAX, dy * PTR_DAMP)
      pullRef.current = dist
      setPull(dist)
      return true
    }
    const onTouchStart = (e: TouchEvent) => {
      if (e.touches.length !== 1 || !canStart()) return
      startY = e.touches[0].clientY
      startX = e.touches[0].clientX
      active = true
      moved = false
    }
    const onTouchMove = (e: TouchEvent) => {
      if (!active || startY === null || e.touches.length !== 1) return
      const dy = e.touches[0].clientY - startY
      if (dy > 0 && Math.abs(e.touches[0].clientX - startX) > dy) {
        reset()
        return
      }
      if (dy > 0 && el.scrollTop > 0) {
        reset()
        return
      }
      if (applyPull(dy)) e.preventDefault()
    }
    const onMouseDown = (e: MouseEvent) => {
      if (e.button !== 0 || !canStart()) return
      const target = e.target as HTMLElement | null
      if (target?.closest('input, textarea, a')) return
      startY = e.clientY
      active = true
      moved = false
    }
    const onMouseMove = (e: MouseEvent) => {
      if (!active || startY === null) return
      const dy = e.clientY - startY
      if (dy > 0 && el.scrollTop > 0) {
        reset()
        return
      }
      if (applyPull(dy)) e.preventDefault()
    }
    const onClickCapture = (e: MouseEvent) => {
      if (!suppressClickRef.current) return
      e.preventDefault()
      e.stopPropagation()
      suppressClickRef.current = false
    }
    el.addEventListener('touchstart', onTouchStart, {passive: true})
    el.addEventListener('touchmove', onTouchMove, {passive: false})
    el.addEventListener('touchend', finish)
    el.addEventListener('touchcancel', reset)
    el.addEventListener('mousedown', onMouseDown)
    window.addEventListener('mousemove', onMouseMove, {passive: false})
    window.addEventListener('mouseup', finish)
    el.addEventListener('click', onClickCapture, true)
    return () => {
      el.removeEventListener('touchstart', onTouchStart)
      el.removeEventListener('touchmove', onTouchMove)
      el.removeEventListener('touchend', finish)
      el.removeEventListener('touchcancel', reset)
      el.removeEventListener('mousedown', onMouseDown)
      window.removeEventListener('mousemove', onMouseMove)
      window.removeEventListener('mouseup', finish)
      el.removeEventListener('click', onClickCapture, true)
    }
  }, [manualRefresh, refreshing, ptrRefreshing])

  // 首帧缩略图：仅 Android 原生壳内读取播放时缓存的首帧；浏览器/管理端无摄像头直连，返回占位。
  useEffect(() => {
    if (!data || selected || !nativeLiveAvailable()) return
    void (async () => {
      const next: Record<number, string> = {}
      await Promise.all(data.items.map(async (d) => {
        try {
          const dataUrl = await getNativeThumbnail(d.id)
          if (dataUrl) next[d.id] = dataUrl
        } catch {
          // 缩略图读取失败只回退占位，不影响设备列表
        }
      }))
      setThumbs(next)
    })()
  }, [data, selected])

  // 恰好 1 台时自动进入；更新检查/弹窗期间暂缓，弹窗关闭后再进入。
  useEffect(() => {
    if (holdAutoEnter || autoEntered || !data || data.items.length !== 1) return
    autoEntered = true
    setSelected(data.items[0])
  }, [data, holdAutoEnter])

  if (selected) {
    return (
      <Device
        deviceId={selected.id}
        alias={selected.alias}
        canPtz={selected.supportsPtz && selected.ptzEnabled}
        devType={selected.devType || ''}
        channelCount={selected.channelCount}
        onBack={() => setSelected(null)}
        onForbidden={onForbidden}
      />
    )
  }

  const onlineCount = data ? data.items.filter(isOnline).length : 0
  const totalCount = data ? data.items.length : 0

  return (
    <main className="page">
      <header className="appbar">
        <h1>设备</h1>
        <button type="button" className="iconbtn" aria-label="刷新设备列表" onClick={() => void load()}>
          <svg
            className={refreshing ? 'spin' : undefined}
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            strokeWidth="2"
            strokeLinecap="round"
            strokeLinejoin="round"
            aria-hidden="true"
          >
            <path d="M20 11a8 8 0 1 0-2.34 5.66" />
            <path d="M20 4v7h-7" />
          </svg>
        </button>
      </header>
      {data && (
        <div className="summary">
          <span className="chip on">
            <span className="dot" />
            {onlineCount} 在线
          </span>
          <span className="chip off">
            <span className="dot" />
            {totalCount - onlineCount} 离线
          </span>
        </div>
      )}
      <div className="scroll" ref={scrollRef}>
        <div className={`ptr${pull > 0 ? ' pulling' : ''}${pull >= PTR_THRESHOLD ? ' armed' : ''}${ptrRefreshing ? ' refreshing' : ''}`}
             style={{height: ptrRefreshing ? 56 : pull}} aria-hidden={!ptrRefreshing && pull === 0}>
          <span className="ptr-drop" aria-hidden="true">
            <svg viewBox="0 0 24 24" fill="currentColor">
              <path d="M12 2.2C12 2.2 5 10 5 15a7 7 0 0 0 14 0c0-5-7-12.8-7-12.8z" />
            </svg>
          </span>
          <span>{ptrRefreshing ? '正在刷新…' : pull >= PTR_THRESHOLD ? '松开刷新' : '下拉刷新'}</span>
        </div>
        {offline && (
          <div className="offline-bar" role="status">
            本机网络离线：正在显示上次缓存的设备列表，联网后自动更新。
          </div>
        )}
        {err && <p className="error">{err}</p>}
        {!data && !err && (
          <div className="center-box">
            <span className="spinner" role="progressbar" aria-label="加载设备列表" />
            <p className="hint">加载中…</p>
          </div>
        )}
        {data && data.items.length === 0 && (
          <div className="empty-box">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <rect x="2.5" y="6" width="13" height="12" rx="3" />
              <path d="M15.5 10.5l6-3.5v10l-6-3.5" />
            </svg>
            <p>管理员尚未授权设备，请联系管理员</p>
          </div>
        )}
        {data && data.items.length > 0 && (
          <div className="dev-list">
          {data.items.map((d) => {
            const on = isOnline(d)
            const name = d.alias || `设备 ${d.id}`
            return (
              <button
                key={d.id}
                  type="button"
                  className={`dev-card ${on ? 'online' : 'offline'}`}
                  aria-label={`打开 ${name} 实时画面`}
                  onClick={() => {
                    autoEntered = true
                    setSelected(d)
                  }}
                >
                  <span className="dev-thumb">
                    {thumbs[d.id] ? (
                      <img src={thumbs[d.id]} alt="" />
                    ) : (
                    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                      <rect x="2.5" y="6" width="13" height="12" rx="3" />
                      <path d="M15.5 10.5l6-3.5v10l-6-3.5" />
                    </svg>
                    )}
                    <span className="sdot" />
                  </span>
                  <span className="dev-main">
                    <span className="dev-top">
                      <span className="dev-name">{name}</span>
                      <span className="dev-status">
                        <span className="dot" />
                        {on ? '在线' : '离线'}
                      </span>
                    </span>
                  </span>
                </button>
              )
            })}
          </div>
        )}
      </div>
      <TabBar active="devices" onSelect={(t) => { if (t === 'my') onOpenMy() }} />
    </main>
  )
}

// 「我的」页（v2 设计稿 05）：准入状态卡 + 三行入口；设备数只做展示，失败不影响页面。
import { useEffect, useState } from 'react'
import { api } from '../api/http'
import { ensureFreshTicket } from '../admission'
import TabBar, { formatClientNo } from './ui'

// 版本号唯一真源是 package.json，由 vite define 注入（当前 1.0.1）。
const VERSION = typeof __APP_VERSION__ === 'string' && __APP_VERSION__ ? __APP_VERSION__ : '1.0.8'

type Props = {
  clientNo?: string
  refreshing: boolean
  onRefresh: () => void
  onOpenDevices: () => void
  onOpenAbout: () => void
  onCheckUpdate: () => void
  updateChecking: boolean
}

function Chevron() {
  return (
    <svg className="ch" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" aria-hidden="true">
      <path d="M9 5l7 7-7 7" />
    </svg>
  )
}

export default function My({ clientNo, refreshing, onRefresh, onOpenDevices, onOpenAbout, onCheckUpdate, updateChecking }: Props) {
  const [count, setCount] = useState<number | null>(null)

  useEffect(() => {
    let alive = true
    void (async () => {
      try {
        await ensureFreshTicket()
        const list = await api.get<{ total: number }>('devices')
        if (alive) setCount(list.total)
      } catch {
        // 已授权设备数取不到时保持占位，不阻断「我的」页
      }
    })()
    return () => {
      alive = false
    }
  }, [])

  return (
    <main className="page">
      <header className="appbar compact">
        <h1>我的</h1>
      </header>
      <div className="scroll">
        <section className="me-status">
          <div className="me-row">
            <span className="me-label">准入状态</span>
            <span className="me-value">
              <span className="dot" />
              已放行
            </span>
          </div>
          <div className="me-no">{formatClientNo(clientNo)}</div>
          <div className="me-sub">已授权 {count ?? '—'} 台设备</div>
        </section>
        <div className="me-list">
          <button type="button" className="me-item" onClick={onCheckUpdate} disabled={updateChecking}>
            <span className="ic">
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" aria-hidden="true">
                <circle cx="12" cy="12" r="9" />
                <path d="M12 8v5M12 16v.01" />
              </svg>
            </span>
            <span className="l">检查更新</span>
            <span className="v">{updateChecking ? '检查中…' : VERSION}</span>
            <Chevron />
          </button>
          <button type="button" className="me-item" onClick={onRefresh} disabled={refreshing}>
            <span className="ic">
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" aria-hidden="true">
                <path d="M20 11a8 8 0 1 0-2.34 5.66" />
                <path d="M20 4v7h-7" />
              </svg>
            </span>
            <span className="l">重新检查准入</span>
            <span className="v">{refreshing ? '检查中…' : '已放行'}</span>
            <Chevron />
          </button>
          <button type="button" className="me-item" onClick={onOpenAbout}>
            <span className="ic">
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" aria-hidden="true">
                <circle cx="12" cy="12" r="9" />
                <path d="M12 11v5M12 8v.01" />
              </svg>
            </span>
            <span className="l">关于</span>
            <span className="v">监控</span>
            <Chevron />
          </button>
        </div>
      </div>
      <TabBar active="my" onSelect={(t) => { if (t === 'devices') onOpenDevices() }} />
    </main>
  )
}

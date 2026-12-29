// 等待放行页（14 号 M4，v2 设计稿 04）：显示 6 位设备编号与已等待时间，可手动刷新；无任何输入框。
import { useEffect, useState } from 'react'
import { requestRebind } from '../admission'
import { formatClientNo } from './ui'

type Props = {
  clientNo?: string
  createdAt?: string
  onRefresh: () => void
  refreshing: boolean
}

// waitedText 把 createdAt 到当前时间的差格式化成 mm:ss；时间缺失/非法时占位。
function waitedText(createdAt: string | undefined, now: number): string {
  if (!createdAt) return '--:--'
  const start = new Date(createdAt).getTime()
  if (Number.isNaN(start)) return '--:--'
  const sec = Math.max(0, Math.floor((now - start) / 1000))
  return `${String(Math.floor(sec / 60)).padStart(2, '0')}:${String(sec % 60).padStart(2, '0')}`
}

export default function Pending({ clientNo, createdAt, onRefresh, refreshing }: Props) {
  const [code, setCode] = useState('')
  const [rebindErr, setRebindErr] = useState('')
  const [now, setNow] = useState(() => Date.now())

  // 已等待时长每秒走一次（仅展示）。
  useEffect(() => {
    const t = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(t)
  }, [])

  const rebind = async () => {
    setRebindErr('')
    try {
      setCode(await requestRebind())
    } catch (e) {
      setRebindErr(String(e))
    }
  }

  return (
    <main className="page white">
      <div className="brand-bar">
        <img className="brand-logo" src="/logo.png" alt="" aria-hidden="true" />
        <span className="brand">监控</span>
      </div>
      <div className="screen-body">
        <div className="hero">
          <h1>等待放行</h1>
          <p className="hint">把设备编号告诉管理员</p>
        </div>
        <div className="code-card">
          <div className="k">设备编号</div>
          <div className="code">{formatClientNo(clientNo)}</div>
          <div className="foot">
            <span>已等待 {waitedText(createdAt, now)}</span>
            <span>30 秒自动刷新</span>
          </div>
        </div>
        <div className="actions">
          <button type="button" className="btn-primary" disabled={refreshing} onClick={onRefresh}>
            刷新状态
          </button>
          <button type="button" className="btn-ghost" onClick={() => void rebind()}>
            申请换绑
          </button>
        </div>
        {code && (
          <div className="rebind-bar" role="status">
            <span className="k">换绑申请码</span>
            <span className="code">{formatClientNo(code)}</span>
            <span className="hint">已提交，请报给管理员</span>
          </div>
        )}
        {rebindErr && <p className="error">{rebindErr}</p>}
        <p className="note">管理员放行后自动进入</p>
      </div>
    </main>
  )
}

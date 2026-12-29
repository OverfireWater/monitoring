// 已禁用页（14 号 M4，v2 风格）：显示后台填写的原因 + 设备编号 + 申请换绑入口。
import { useState } from 'react'
import { requestRebind } from '../admission'
import { formatClientNo } from './ui'

type Props = {
  reason?: string
  clientNo?: string
  onRefresh: () => void
  refreshing: boolean
}

export default function Disabled({ reason, clientNo, onRefresh, refreshing }: Props) {
  const [code, setCode] = useState('')
  const [err, setErr] = useState('')

  const rebind = async () => {
    setErr('')
    try {
      setCode(await requestRebind())
    } catch (e) {
      setErr(String(e))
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
          <h1>设备已停用</h1>
          <p className="hint">停用原因：{reason || '未填写'}</p>
        </div>
        <div className="code-card">
          <div className="k">设备编号</div>
          <div className="code">{formatClientNo(clientNo)}</div>
          <div className="foot end">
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
        {err && <p className="error">{err}</p>}
        <p className="note">如需恢复使用，请联系管理员</p>
      </div>
    </main>
  )
}

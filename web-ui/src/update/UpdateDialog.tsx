// 启动更新弹窗：展示新版本与 Release 正文（更新说明），提供「下载」「暂不下载」。
import { useEffect, useRef } from 'react'
import type { UpdateRelease } from './gitee'

type Props = {
  current: string
  release: UpdateRelease
  onDownload: () => void
  onClose: () => void
}

export default function UpdateDialog({ current, release, onDownload, onClose }: Props) {
  const downloadRef = useRef<HTMLButtonElement>(null)

  useEffect(() => {
    downloadRef.current?.focus()
  }, [])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onClose])

  return (
    <div
      className="update-mask"
      role="presentation"
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose()
      }}
    >
      <div className="update-card" role="dialog" aria-modal="true" aria-labelledby="update-title">
        <header className="update-head">
          <h2 id="update-title" className="update-title">
            发现新版本 v{release.version}
          </h2>
          <p className="update-sub"><span>当前版本 v{current}</span><span>下载完成后需手动安装</span></p>
        </header>
        <div className="update-notes" id="update-notes">
          {release.notes || '暂无更新说明'}
        </div>
        <div className="update-actions">
          <button type="button" className="btn-ghost" onClick={onClose}>
            暂不下载
          </button>
          <button type="button" ref={downloadRef} className="btn-primary" onClick={onDownload}>
            下载
          </button>
        </div>
      </div>
    </div>
  )
}

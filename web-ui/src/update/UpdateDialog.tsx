// 启动更新弹窗：展示新版本与 Release 正文（更新说明）；完整包在应用内下载并显示进度，下载完调起系统安装器。
import { useEffect, useRef } from 'react'
import type { UpdateRelease } from './gitee'

export type UpdateDownloadStatus = 'idle' | 'downloading' | 'installing' | 'permission' | 'failed'

type Props = {
  current: string
  release: UpdateRelease
  downloadStatus: UpdateDownloadStatus
  /** 0–100；-1 表示服务端未给 Content-Length，进度不确定 */
  progress: number
  error: string
  onDownload: () => void
  onInstallAgain: () => void
  onClose: () => void
}

export default function UpdateDialog({
  current,
  release,
  downloadStatus,
  progress,
  error,
  onDownload,
  onInstallAgain,
  onClose,
}: Props) {
  const primaryRef = useRef<HTMLButtonElement>(null)
  const busy = downloadStatus === 'downloading' || downloadStatus === 'installing'
  const showProgress =
    downloadStatus === 'downloading' || downloadStatus === 'installing' || downloadStatus === 'permission'

  useEffect(() => {
    primaryRef.current?.focus()
  }, [])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onClose])

  let progressText = ''
  if (downloadStatus === 'downloading') {
    progressText = progress >= 0 ? `正在下载安装包 ${progress}%` : '正在下载安装包…'
  } else if (downloadStatus === 'installing') {
    progressText = '下载完成，正在打开系统安装器…'
  } else if (downloadStatus === 'permission') {
    progressText = error || '请在系统设置中允许安装应用，返回后自动继续'
  }

  let primaryLabel = '下载'
  if (downloadStatus === 'downloading') primaryLabel = '下载中…'
  else if (downloadStatus === 'installing') primaryLabel = '安装中…'
  else if (downloadStatus === 'permission') primaryLabel = '继续安装'
  else if (downloadStatus === 'failed') primaryLabel = '重试'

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
          <p className="update-sub">
            <span>当前版本 v{current}</span>
            <span>应用内下载，下载完成后调起系统安装</span>
          </p>
        </header>
        <div className="update-notes" id="update-notes">
          {release.notes || '暂无更新说明'}
        </div>
        {showProgress && (
          <div className="update-progress-wrap">
            <div
              className="update-progress"
              role="progressbar"
              aria-valuemin={0}
              aria-valuemax={100}
              aria-valuenow={progress >= 0 ? progress : undefined}
              aria-label="更新下载进度"
            >
              <span
                className={`update-progress-bar${progress < 0 ? ' indeterminate' : ''}`}
                style={progress >= 0 ? {width: `${progress}%`} : undefined}
              />
            </div>
            <p className="update-progress-text">{progressText}</p>
          </div>
        )}
        {downloadStatus === 'failed' && error ? (
          <p className="update-error" role="alert">{error}</p>
        ) : null}
        <div className="update-actions">
          <button type="button" className="btn-ghost" onClick={onClose} disabled={busy}>
            暂不下载
          </button>
          <button
            type="button"
            ref={primaryRef}
            className="btn-primary"
            disabled={busy}
            onClick={downloadStatus === 'permission' ? onInstallAgain : onDownload}
          >
            {primaryLabel}
          </button>
        </div>
      </div>
    </div>
  )
}

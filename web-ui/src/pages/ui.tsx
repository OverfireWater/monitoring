// v2 共享 UI：底部导航与设备编号格式化（设计稿：设备 / 我的 两个 tab）。
import type { ReactNode } from 'react'

export type HomeTab = 'devices' | 'my' | 'about'

type Tab = { key: HomeTab; label: string; icon: ReactNode }

const TABS: Tab[] = [
  {
    key: 'devices',
    label: '设备',
    icon: (
      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" aria-hidden="true">
        <rect x="3" y="4" width="18" height="16" rx="3" />
        <path d="M3 10h18M9 4v16" />
      </svg>
    ),
  },
  {
    key: 'my',
    label: '我的',
    icon: (
      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" aria-hidden="true">
        <circle cx="12" cy="8" r="4" />
        <path d="M4 21c0-4 4-6 8-6s8 2 8 6" />
      </svg>
    ),
  },
]

type Props = {
  active: HomeTab
  onSelect: (tab: HomeTab) => void
}

export default function TabBar({ active, onSelect }: Props) {
  return (
    <nav className="tabbar" aria-label="主导航">
      {TABS.map((t) => (
        <button
          key={t.key}
          type="button"
          className={t.key === active ? 'on' : undefined}
          aria-current={t.key === active ? 'page' : undefined}
          onClick={() => onSelect(t.key)}
        >
          {t.icon}
          {t.label}
        </button>
      ))}
    </nav>
  )
}

// 设备编号 6 位中间留空（830 421），便于口头报读；其他格式原样返回。
export function formatClientNo(clientNo?: string): string {
  if (!clientNo) return '—'
  return /^\d{6}$/.test(clientNo) ? `${clientNo.slice(0, 3)} ${clientNo.slice(3)}` : clientNo
}

// 「关于」页：版本、项目说明、开源与许可、链接、免责声明与隐私说明。
import { useEffect, useState } from 'react'
import { openExternalUrl } from '../systemNative'
import { currentHotState } from '../update/hot'

const VERSION = typeof __APP_VERSION__ === 'string' && __APP_VERSION__ ? __APP_VERSION__ : '1.0.9'
const BUILD = typeof __APP_BUILD__ === 'string' && __APP_BUILD__ ? __APP_BUILD__ : '—'

const LINKS = [
  { label: '源代码（GitHub）', url: 'https://github.com/OverfireWater/monitoring' },
  { label: '更新发布（Gitee）', url: 'https://gitee.com/kz_y/monitoring-releases' },
  { label: '问题反馈', url: 'https://github.com/OverfireWater/monitoring/issues' },
  { label: '许可全文（MIT + 使用声明）', url: 'https://github.com/OverfireWater/monitoring/blob/main/LICENSE' },
]

export default function About({ onBack }: { onBack: () => void }) {
  const [err, setErr] = useState('')
  const [webVersion, setWebVersion] = useState('')

  useEffect(() => {
    void currentHotState().then((s) => setWebVersion(s.webVersion))
  }, [])

  const openLink = (url: string) => {
    setErr('')
    void openExternalUrl(url).catch(() => setErr('打开链接失败，请检查系统浏览器是否可用'))
  }

  return (
    <main className="page">
      <header className="appbar compact about-top">
        <button type="button" className="iconbtn" aria-label="返回我的" onClick={onBack}>
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
            <path d="M15 5l-7 7 7 7" />
          </svg>
        </button>
        <h1>关于</h1>
      </header>
      <div className="scroll about-scroll">
        <section className="about-hero">
          <img className="about-logo" src="/logo.png" alt="" aria-hidden="true" />
          <div>
            <div className="about-name">监控</div>
            <div className="about-version">
              v{VERSION}{webVersion && webVersion !== VERSION ? ` · web ${webVersion}` : ''} · build {BUILD}
            </div>
          </div>
        </section>

        <section className="about-card">
          <h2>项目简介</h2>
          <p>家庭监控统一客户端：把家里的多台摄像头收口到一个自建 Android 客户端中，支持客户端准入、设备授权、实时画面与云台控制；回放、告警等能力按后端下发的设备能力展示。</p>
        </section>

        <section className="about-card">
          <h2>开源与许可</h2>
          <p>本项目采用 MIT License，并附有作者的使用声明：非盈利项目，仅供学习、研究与个人自用；请勿用于商业盈利、违法或黑产用途；因使用、修改或分发本项目造成的一切问题由使用者自行承担，作者不承担责任；如本项目内容侵犯了您的权益，请通过 GitHub / Gitee 联系作者，核实后删除。</p>
          <div className="about-links">
            {LINKS.map((l) => (
              <button key={l.url} type="button" className="about-link" onClick={() => openLink(l.url)}>
                <span>{l.label}</span>
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                  <path d="M9 5l7 7-7 7" />
                </svg>
              </button>
            ))}
          </div>
          {err && <p className="about-error" role="alert">{err}</p>}
        </section>

        <section className="about-card">
          <h2>免责与隐私</h2>
          <p>本软件按「现状」提供，不提供任何明示或暗示的担保，使用风险由使用者自行承担。</p>
          <p>本 App 不包含广告或第三方统计 SDK；业务数据只连接你自行部署的监测后端，更新检查会访问 Gitee 的公开仓库接口。</p>
        </section>

        <p className="about-foot">Copyright © 2026 OverfireWater</p>
      </div>
    </main>
  )
}

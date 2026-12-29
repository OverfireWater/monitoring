// 客户端更新检查：直接从 Gitee 发布仓读取最新 Release（版本由 tag 管理，说明取 Release 正文）。
// 构建期 VITE_GITEE_REPO=owner/repo 指定发布仓；VITE_GITEE_API_BASE 可选（默认 Gitee v5，测试/镜像用）。
// 检查失败静默返回 null，不阻塞 App。
export type UpdateRelease = {
  version: string
  notes: string
  apkUrl: string
}

const DEFAULT_API_BASE = 'https://gitee.com/api/v5'
const DEFAULT_REPO = 'kz_y/monitoring-releases'
const REPO_RE = /^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/
const VERSION_RE = /^v?(\d+)\.(\d+)\.(\d+)$/
const CHECK_TIMEOUT_MS = 3000

function apiBase(): string {
  return (import.meta.env.VITE_GITEE_API_BASE ?? DEFAULT_API_BASE).replace(/\/+$/, '')
}

// 默认指向项目自己的发行仓；显式设置 VITE_GITEE_REPO='' 可关闭更新检查。
function repo(): string {
  return (import.meta.env.VITE_GITEE_REPO ?? DEFAULT_REPO).trim()
}

export function updateCheckEnabled(): boolean {
  return REPO_RE.test(repo())
}

function parseVersion(raw: string): number[] | null {
  const m = VERSION_RE.exec(raw.trim())
  if (!m) return null
  return [Number(m[1]), Number(m[2]), Number(m[3])]
}

// compareVersions：a>b 返回 1，a<b 返回 -1，相等 0；任一非法返回 null。
export function compareVersions(a: string, b: string): number | null {
  const av = parseVersion(a)
  const bv = parseVersion(b)
  if (!av || !bv) return null
  for (let i = 0; i < 3; i++) {
    if (av[i] !== bv[i]) return av[i] > bv[i] ? 1 : -1
  }
  return 0
}

type AssetLike = { name?: unknown; browser_download_url?: unknown; browserDownloadUrl?: unknown }

function apkUrlFrom(...lists: unknown[]): string | null {
  for (const list of lists) {
    if (!Array.isArray(list)) continue
    for (const item of list) {
      if (!item || typeof item !== 'object') continue
      const a = item as AssetLike
      const name = typeof a.name === 'string' ? a.name : ''
      const url =
        typeof a.browser_download_url === 'string'
          ? a.browser_download_url
          : typeof a.browserDownloadUrl === 'string'
            ? a.browserDownloadUrl
            : ''
      if (/\.apk$/i.test(name) && /^https?:\/\//i.test(url)) return url
    }
  }
  return null
}

// parseGiteeRelease 解析 Gitee /releases/latest 响应（纯函数，便于测试）。
// 需要：tag 为 x.y.z（可带 v）、非 prerelease、版本高于当前、且附件里有 .apk。
export function parseGiteeRelease(payload: unknown, currentVersion: string): UpdateRelease | null {
  if (!payload || typeof payload !== 'object') return null
  const r = payload as Record<string, unknown>
  if (r.prerelease === true) return null
  if (typeof r.tag_name !== 'string') return null
  const cmp = compareVersions(r.tag_name, currentVersion)
  if (cmp === null || cmp <= 0) return null
  const apkUrl = apkUrlFrom(r.assets, r.attach_files, r.attachFiles)
  if (!apkUrl) return null
  return {
    version: r.tag_name.replace(/^v/i, ''),
    notes: typeof r.body === 'string' ? r.body.trim() : '',
    apkUrl,
  }
}

export type UpdateCheckOutcome = {
  release: UpdateRelease | null
  // true 表示网络/配置/解析失败；false 表示请求成功（无 release 也算成功）
  failed: boolean
}

// checkForUpdateOutcome：读 Gitee 最新 Release；manual 检查需要区分「失败」与「已是最新」。
export async function checkForUpdateOutcome(currentVersion: string): Promise<UpdateCheckOutcome> {
  const slug = repo()
  if (!REPO_RE.test(slug)) return {release: null, failed: true}
  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(), CHECK_TIMEOUT_MS)
  try {
    const resp = await fetch(`${apiBase()}/repos/${slug}/releases/latest`, {
      headers: { Accept: 'application/json' },
      cache: 'no-store',
      signal: controller.signal,
    })
    if (!resp.ok) return {release: null, failed: resp.status !== 404}
    return {release: parseGiteeRelease(await resp.json(), currentVersion), failed: false}
  } catch (e) {
    console.warn('update check failed:', e instanceof Error ? e.message : e)
    return {release: null, failed: true}
  } finally {
    clearTimeout(timer)
  }
}

// checkForUpdate：启动检查用，只返回更新信息（失败/无更新都为 null）。
export async function checkForUpdate(currentVersion: string): Promise<UpdateRelease | null> {
  return (await checkForUpdateOutcome(currentVersion)).release
}

// checkForUpdateOnce：每次页面启动只发一次请求（dev StrictMode 双执行时复用到同一 Promise）。
let startupCheck: Promise<UpdateRelease | null> | null = null
export function checkForUpdateOnce(currentVersion: string): Promise<UpdateRelease | null> {
  if (!startupCheck) startupCheck = checkForUpdate(currentVersion)
  return startupCheck
}

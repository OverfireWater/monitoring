// 客户端更新检查：默认通过自有后端代理（/api/v1/gitee/...）读取 Gitee 发布仓 Release，
// 由服务端带 token 查询并缓存，避免客户端出口 IP 被 Gitee 未认证限流。
// 构建期 VITE_API_BASE 决定后端地址；VITE_GITEE_API_BASE 可显式覆盖（测试/镜像用）；
// VITE_GITEE_REPO=owner/repo 指定发布仓。检查失败静默返回 null，不阻塞 App。
export type UpdateChannel = 'stable' | 'test'

export type UpdateRelease = {
  kind: 'full'
  version: string
  notes: string
  apkUrl: string
  sha256: string
  releaseTag: string
  assetName: string
}

export type HotRelease = {
  kind: 'hot'
  nativeVersion: string
  webVersion: string
  notes: string
  bundleUrl: string
  sha256: string
  releaseTag: string
  assetName: string
}

export type UpdateCandidate = UpdateRelease | HotRelease

const DEFAULT_REPO = 'kz_y/monitoring-releases'
const REPO_RE = /^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/
const VERSION_RE = /^v?(\d+)\.(\d+)\.(\d+)(?:\.(\d+))?$/
const SHA256_RE = /^[0-9a-fA-F]{64}$/
const MANIFEST_RE = /```monitoring-update\s*([\s\S]*?)```/i
const CHECK_TIMEOUT_MS = 8000

function apiBase(): string {
  const override = import.meta.env.VITE_GITEE_API_BASE
  if (override !== undefined && override !== '') {
    return override.replace(/\/+$/, '')
  }
  const host = (import.meta.env.VITE_API_BASE ?? '').replace(/\/+$/, '')
  return `${host}/api/v1/gitee`
}

// 默认指向项目自己的发行仓；显式设置 VITE_GITEE_REPO='' 可关闭更新检查。
function repo(): string {
  return (import.meta.env.VITE_GITEE_REPO ?? DEFAULT_REPO).trim()
}

export function updateCheckEnabled(): boolean {
  return REPO_RE.test(repo())
}

export function updateChannel(): UpdateChannel {
  return import.meta.env.VITE_UPDATE_CHANNEL === 'test' ? 'test' : 'stable'
}

function parseVersion(raw: string): number[] | null {
  const m = VERSION_RE.exec(raw.trim())
  if (!m) return null
  return [Number(m[1]), Number(m[2]), Number(m[3]), m[4] === undefined ? 0 : Number(m[4])]
}

// compareVersions：a>b 返回 1，a<b 返回 -1，相等 0；支持 3 段或 4 段数字版本。
export function compareVersions(a: string, b: string): number | null {
  const av = parseVersion(a)
  const bv = parseVersion(b)
  if (!av || !bv) return null
  for (let i = 0; i < 4; i++) {
    if (av[i] !== bv[i]) return av[i] > bv[i] ? 1 : -1
  }
  return 0
}

type AssetLike = { name?: unknown; browser_download_url?: unknown; browserDownloadUrl?: unknown }

function assetUrlFrom(list: unknown[], name?: string): string | null {
  for (const item of list) {
    if (!item || typeof item !== 'object') continue
    const a = item as AssetLike
    const assetName = typeof a.name === 'string' ? a.name : ''
    const url =
      typeof a.browser_download_url === 'string'
        ? a.browser_download_url
        : typeof a.browserDownloadUrl === 'string'
          ? a.browserDownloadUrl
          : ''
    if (!/^https?:\/\//i.test(url)) continue
    if (name ? assetName === name : /\.apk$/i.test(assetName)) return url
  }
  return null
}

function assetsOf(release: Record<string, unknown>): unknown[] {
  for (const list of [release.assets, release.attach_files, release.attachFiles]) {
    if (Array.isArray(list) && list.length > 0) return list
  }
  return []
}

export type UpdateManifest = {
  schema: 1
  channel: UpdateChannel
  type: 'full' | 'hot'
  nativeVersion: string
  webVersion: string
  assetName: string
  sha256: string
  notes: string
}

// parseUpdateManifest 解析 Release 正文中的 monitoring-update JSON 块。
export function parseUpdateManifest(body: unknown): UpdateManifest | null {
  if (typeof body !== 'string') return null
  const m = MANIFEST_RE.exec(body)
  if (!m) return null
  let raw: unknown
  try {
    raw = JSON.parse(m[1].trim())
  } catch {
    return null
  }
  if (!raw || typeof raw !== 'object') return null
  const v = raw as Record<string, unknown>
  if (v.schema !== 1) return null
  if (v.channel !== 'stable' && v.channel !== 'test') return null
  if (v.type !== 'full' && v.type !== 'hot') return null
  if (typeof v.nativeVersion !== 'string' || parseVersion(v.nativeVersion) === null) return null
  if (typeof v.webVersion !== 'string' || parseVersion(v.webVersion) === null) return null
  if (typeof v.assetName !== 'string' || !/\.(apk|zip)$/i.test(v.assetName)) return null
  if (typeof v.sha256 !== 'string' || !SHA256_RE.test(v.sha256)) return null
  return {
    schema: 1,
    channel: v.channel,
    type: v.type,
    nativeVersion: v.nativeVersion,
    webVersion: v.webVersion,
    assetName: v.assetName,
    sha256: v.sha256.toLowerCase(),
    notes: typeof v.notes === 'string' ? v.notes.trim() : '',
  }
}

// parseGiteeRelease 兼容没有 manifest 的旧 stable Release（tag 为 x.y.z，附件为 .apk）。
export function parseGiteeRelease(payload: unknown, currentVersion: string): UpdateRelease | null {
  if (!payload || typeof payload !== 'object') return null
  const r = payload as Record<string, unknown>
  if (r.prerelease === true) return null
  if (typeof r.tag_name !== 'string') return null
  const cmp = compareVersions(r.tag_name, currentVersion)
  if (cmp === null || cmp <= 0) return null
  const apkUrl = assetUrlFrom(assetsOf(r), undefined)
  if (!apkUrl) return null
  return {
    kind: 'full',
    version: r.tag_name.replace(/^v/i, ''),
    notes: typeof r.body === 'string' ? r.body.trim() : '',
    apkUrl,
    sha256: '',
    releaseTag: r.tag_name,
    assetName: '',
  }
}

export type UpdateCheckOutcome = {
  release: UpdateCandidate | null
  // true 表示网络/配置/解析失败；false 表示请求成功（无 release 也算成功）
  failed: boolean
}

type FetchResult = { ok: true; data: unknown } | { ok: false; status: number; error: unknown }

async function fetchJSON(path: string): Promise<FetchResult> {
  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(), CHECK_TIMEOUT_MS)
  try {
    const resp = await fetch(`${apiBase()}${path}`, {
      headers: { Accept: 'application/json' },
      cache: 'no-store',
      signal: controller.signal,
    })
    if (!resp.ok) {
      return {ok: false, status: resp.status, error: new Error(`HTTP ${resp.status}`)}
    }
    return {ok: true, data: await resp.json()}
  } catch (e) {
    return {ok: false, status: 0, error: e}
  } finally {
    clearTimeout(timer)
  }
}

async function attachFiles(releaseId: unknown): Promise<unknown[] | null> {
  if (typeof releaseId !== 'number') return null
  const res = await fetchJSON(`/repos/${repo()}/releases/${releaseId}/attach_files`)
  if (!res.ok || !Array.isArray(res.data)) return null
  return res.data
}

async function assetUrlForRelease(release: Record<string, unknown>, assetName: string): Promise<string | null> {
  const direct = assetUrlFrom(assetsOf(release), assetName)
  if (direct) return direct
  const files = await attachFiles(release.id)
  if (!files) return null
  return assetUrlFrom(files, assetName)
}

async function releaseFromRelease(
  release: unknown,
  nativeVersion: string,
  webVersion: string,
  channel: UpdateChannel,
): Promise<{release: UpdateCandidate | null; failed: boolean}> {
  if (!release || typeof release !== 'object') return {release: null, failed: false}
  const r = release as Record<string, unknown>
  const manifest = parseUpdateManifest(r.body)
  if (!manifest) return {release: null, failed: false}
  if (manifest.channel !== channel) return {release: null, failed: false}
  if (channel === 'test' && r.prerelease !== true) return {release: null, failed: false}
  if (channel === 'stable' && r.prerelease === true) return {release: null, failed: false}

  if (manifest.type === 'full') {
    const cmp = compareVersions(manifest.nativeVersion, nativeVersion)
    if (cmp === null || cmp <= 0) return {release: null, failed: false}
  } else {
    if (manifest.nativeVersion !== nativeVersion) return {release: null, failed: false}
    const cmp = compareVersions(manifest.webVersion, webVersion)
    if (cmp === null || cmp <= 0) return {release: null, failed: false}
  }

  const url = await assetUrlForRelease(r, manifest.assetName)
  if (!url) return {release: null, failed: false}
  const releaseTag = typeof r.tag_name === 'string' ? r.tag_name : ''
  if (manifest.type === 'full') {
    if (!/\.apk$/i.test(manifest.assetName)) return {release: null, failed: false}
    return {
      release: {
        kind: 'full', version: manifest.nativeVersion, notes: manifest.notes, apkUrl: url,
        sha256: manifest.sha256, releaseTag, assetName: manifest.assetName,
      },
      failed: false,
    }
  }
  if (!/\.zip$/i.test(manifest.assetName)) return {release: null, failed: false}
  return {
    release: {
      kind: 'hot', nativeVersion: manifest.nativeVersion, webVersion: manifest.webVersion,
      notes: manifest.notes, bundleUrl: url, sha256: manifest.sha256, releaseTag,
      assetName: manifest.assetName,
    },
    failed: false,
  }
}

function newerFull(a: UpdateRelease, b: UpdateRelease): boolean {
  const cmp = compareVersions(a.version, b.version)
  return cmp !== null && cmp > 0
}

function newerHot(a: HotRelease, b: HotRelease): boolean {
  const cmp = compareVersions(a.webVersion, b.webVersion)
  return cmp !== null && cmp > 0
}

// checkForUpdateOutcome：读取 Release 列表；full 优先，其次 hot；manual 检查区分失败与无更新。
export async function checkForUpdateOutcome(
  currentVersion: string,
  currentWebVersion = currentVersion,
  channel = updateChannel(),
): Promise<UpdateCheckOutcome> {
  const slug = repo()
  if (!REPO_RE.test(slug)) return {release: null, failed: true}
  const res = await fetchJSON(`/repos/${slug}/releases?page=1&per_page=20`)
  if (!res.ok) return {release: null, failed: res.status !== 404}
  if (!Array.isArray(res.data)) return {release: null, failed: true}

  let full: UpdateRelease | null = null
  let hot: HotRelease | null = null
  let assetFailed = false
  for (const raw of res.data) {
    if (!raw || typeof raw !== 'object') continue
    const r = raw as Record<string, unknown>
    const manifest = parseUpdateManifest(r.body)
    if (!manifest) {
      if (channel === 'stable') {
        const legacy = parseGiteeRelease(r, currentVersion)
        if (legacy && (!full || newerFull(legacy, full))) full = legacy
      }
      continue
    }
    const result = await releaseFromRelease(r, currentVersion, currentWebVersion, channel)
    if (result.failed) assetFailed = true
    if (!result.release) continue
    if (result.release.kind === 'full') {
      if (!full || newerFull(result.release, full)) full = result.release
    } else if (!hot || newerHot(result.release, hot)) {
      hot = result.release
    }
  }
  if (full) return {release: full, failed: false}
  if (hot) return {release: hot, failed: false}
  return {release: null, failed: assetFailed}
}

// checkForUpdate：启动检查用，只返回更新信息（失败/无更新都为 null）。
export async function checkForUpdate(
  currentVersion: string,
  currentWebVersion = currentVersion,
  channel = updateChannel(),
): Promise<UpdateCandidate | null> {
  return (await checkForUpdateOutcome(currentVersion, currentWebVersion, channel)).release
}

// checkForUpdateOnce：每次页面启动只发一次请求（dev StrictMode 双执行时复用到同一 Promise）。
let startupCheck: Promise<UpdateCandidate | null> | null = null
export function checkForUpdateOnce(
  currentVersion: string,
  currentWebVersion = currentVersion,
  channel = updateChannel(),
): Promise<UpdateCandidate | null> {
  if (!startupCheck) startupCheck = checkForUpdate(currentVersion, currentWebVersion, channel)
  return startupCheck
}

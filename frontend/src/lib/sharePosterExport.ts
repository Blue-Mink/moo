/** 0.6.618 分享海报：导出/下载/系统分享（与绘制分离，便于组件测试与会话降级）。 */

/**
 * 0.6.639：支持指定 MIME 与质量（默认仍是 PNG 0.95，旧调用点行为不变）。
 * 上传失败时用 JPEG(0.9) 重试一次 —— 同一张海报 JPEG 体积通常是 PNG 的 1/5~1/10，
 * 能绕过网关对请求体的限制。
 */
export function canvasToBlob(
  canvas: HTMLCanvasElement,
  type = 'image/png',
  quality = 0.95,
): Promise<Blob> {
  return new Promise((resolve, reject) => {
    canvas.toBlob((b) => (b ? resolve(b) : reject(new Error('导出图片失败'))), type, quality)
  })
}

export function downloadBlob(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  a.rel = 'noopener'
  document.body.appendChild(a)
  a.click()
  a.remove()
  // Safari 需要延迟释放，否则下载被中断
  setTimeout(() => URL.revokeObjectURL(url), 4000)
}

/**
 * 文件名：moo-<应用名>.<ext>（去掉文件系统非法字符）。
 * 0.6.639：新增 ext 参数（默认 png，旧调用点不变）；JPEG 回退时传 'jpg'。
 */
export function posterFilename(name: string, ext = 'png'): string {
  // 0.6.652：按码点（而非 UTF-16 码元）截到 60，emoji 不会被切成半个；
  // 同时与后端 posterStem 的 60 rune 上限一致（空白/非法字符都折叠为单个 '-'）。
  const safe =
    Array.from(name.replace(/[\\/:*?"<>|\s]+/g, '-').replace(/^[-.]+|[-.]+$/g, ''))
      .slice(0, 60)
      .join('') || 'app'
  const e = (ext || 'png').replace(/^\.+/, '').toLowerCase() || 'png'
  return `moo-${safe}.${e === 'jpeg' ? 'jpg' : e}`
}

/** 移动端 UA 判定（做纯函数，便于单测；不依赖 navigator）。 */
export function isMobileUA(ua: string): boolean {
  return /Android|iPhone|iPad|iPod|HarmonyOS|Mobile/i.test(ua)
}

/** 微信/QQ/微博 等内置浏览器：`a[download]` 基本被忽略，必须靠长按保存。 */
export function isInAppWebView(ua: string): boolean {
  return /MicroMessenger|QQ\/|Weibo|AlipayClient|DingTalk/i.test(ua)
}

/**
 * 飞牛官方 App（FNOS App）的 WebView：UA 带 `FNOS/<版本> FNAppType/<Android|iOS>`
 * （实测样例 `… FNOS/1.2.0701 FNAppType/Android FNAppVer/1.36.2`）。
 *
 * 为什么要单独认：App 内嵌 WebView 不支持网页下载（`a[download]` 点了没反应），
 * 只能走「真实图片 + 长按保存」；即使 UA 里没有 Mobile/Android 字样也必须走
 * 手机流程，否则用户点「保存图片」会静默无反应。
 */
export function isFnOSApp(ua: string): boolean {
  return /FNAppType\/|FNOS\/\d/.test(ua)
}

/** 当前设备是否按「长按保存」流程处理（iOS/Android/鸿蒙/微信/飞牛 App WebView）。 */
export function isMobileDevice(): boolean {
  if (typeof navigator === 'undefined') return false
  const ua = navigator.userAgent || ''
  if (isMobileUA(ua) || isInAppWebView(ua) || isFnOSApp(ua)) return true
  // iPadOS 13+ 默认桌面 UA，用触点数量兜底
  return (navigator.maxTouchPoints ?? 0) > 1 && /Macintosh/.test(ua)
}

/**
 * 真实图片地址 + `download=1`：后端 sharePosterGet 见到这个参数会加
 * `Content-Disposition: attachment`，浏览器/WebView 才会当成下载而不是当网页打开。
 * 0.6.652+：WebView 会忽略 `a[download]`，实际文件名由后端响应头决定，
 * 因此把应用名一并带上（`&name=`），保存下来的文件是 `moo-<应用名>.<ext>`。
 */
export function posterDownloadSrc(url: string, appName?: string): string {
  if (!url) return ''
  const sep = url.includes('?') ? '&' : '?'
  const extra = appName ? `&name=${encodeURIComponent(appName)}` : ''
  return `${url}${sep}download=1${extra}`
}

/**
 * 0.6.624「点保存就直接保存」：用同源 http 地址点一次下载链接。
 * 比 blob: 地址更容易被系统/App 的下载通道接管（WebView 里 blob: 常被静默丢弃）。
 */
export function downloadUrl(url: string, filename: string): void {
  if (!url || typeof document === 'undefined') return
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  a.rel = 'noopener'
  document.body.appendChild(a)
  a.click()
  a.remove()
}

/** 后端暂存海报返回的地址（`url` 已是带挂载前缀的绝对路径）。 */
export type PosterUpload = { url: string; id: string }

/**
 * 0.6.639 上传结果（带确切失败原因，供真机诊断与用户提示）。
 * reason 取值：`http-<status>` / `network` / `bad-json`。
 */
export type PosterUploadResult = {
  ok: boolean
  status?: number
  reason?: string
  url?: string
  id?: string
}

/**
 * 把海报上传到后端换一个真实 HTTP 图片地址（0.6.639：把失败原因带出来）。
 *
 * 真机 2026-12-09 证据：网关层直接拒掉上传，`fetch` 只拿到非 2xx，
 * 旧实现一律返回 null，前端无法区分「403 被网关拦」还是「网络断了」。
 */
export async function uploadPosterDetailed(
  endpoint: string,
  blob: Blob,
  contentType = 'application/octet-stream',
  method = 'POST',
): Promise<PosterUploadResult> {
  if (typeof fetch !== 'function') return { ok: false, reason: 'network' }
  try {
    const r = await fetch(endpoint, {
      method,
      // 0.6.641：不再带 X-Moo-Admin。真机 10:20 实测：同样的 POST，
      // /api/share/diag（不带自定义头）能到后端，而海报上传（带 X-Moo-Admin）
      // 拿到网关 403 且 moo.log 无任何 [api] 记录 —— 怀疑面板网关拦自定义头。
      // 后端已把该端点改为 requireAdminNoCsrf（仍要求管理员身份）。
      headers: { 'Content-Type': contentType },
      body: blob,
    })
    if (!r.ok) return { ok: false, status: r.status, reason: `http-${r.status}` }
    let j: { url?: string; id?: string }
    try {
      j = (await r.json()) as { url?: string; id?: string }
    } catch {
      return { ok: false, status: r.status, reason: 'bad-json' }
    }
    if (!j || !(j.id || j.url)) return { ok: false, status: r.status, reason: 'bad-json' }
    // 0.6.623：图片地址必须和上传地址挂在同一个前缀下。后端只知道
    // `/api/share/poster/<id>.png`，而网关部署时真实路径是
    // `/app/moo/api/share/poster/<id>.png` —— 直接用后端返回的 url 会 404，
    // 浮层变成破图（0.6.622 真机现象）。所以用 endpoint 自身拼。
    const base = endpoint.replace(/\/+$/, '')
    const id = j.id || ''
    // 0.6.639：后端按真实图片类型给后缀（PNG=.png / JPEG=.jpg），
    // 前缀仍用上传端点（网关部署时带 /app/moo）。
    const ext = /\.jpe?g$/i.test(j.url || '') ? 'jpg' : 'png'
    const url = id ? `${base}/${id}.${ext}` : apiJoin(base, j.url || '')
    return { ok: true, status: r.status, url, id }
  } catch {
    return { ok: false, reason: 'network' }
  }
}

/**
 * 旧签名（保持兼容）：成功返回地址，失败返回 null；内部走 detailed。
 */
export async function uploadPoster(endpoint: string, blob: Blob): Promise<PosterUpload | null> {
  const r = await uploadPosterDetailed(endpoint, blob)
  return r.ok && r.url ? { url: r.url, id: r.id || '' } : null
}

/** 仅用于「后端没回 id」的兜底：把后端 url 拼到 endpoint 前缀上。 */
function apiJoin(base: string, url: string): string {
  if (!url) return base
  if (url.startsWith(base)) return url
  return base + (url.startsWith('/') ? url : '/' + url)
}

/** 当前环境的能力快照（随诊断日志上报；字段名短，省日志长度）。 */
export function shareFeatures(): Record<string, unknown> {
  const nav = typeof navigator !== 'undefined' ? navigator : ({} as Navigator)
  const ua = nav.userAgent || ''
  const doc = typeof document !== 'undefined' ? document : null
  return {
    mobile: isMobileDevice(),
    fnos: isFnOSApp(ua),
    wx: isInAppWebView(ua),
    share: typeof nav.share === 'function',
    canShare: typeof nav.canShare === 'function',
    clip: !!(nav as Navigator & { clipboard?: { writeText?: unknown } }).clipboard?.writeText,
    exec: !!doc && typeof doc.execCommand === 'function',
    secure: typeof window !== 'undefined' && window.isSecureContext === true,
  }
}

/**
 * 保存 / 复制的结果上报（0.6.625）：手机 WebView 无法本地调试，后端只把
 * 「走了哪条分支 + 失败原因 + 能力快照」写一行 `[share] diag` 日志。
 * 失败绝不打扰主流程。
 */
export function reportShareDiag(
  endpoint: string,
  action: ShareAction,
  path: string,
  ok: boolean,
  err = '',
  flags: Record<string, unknown> = shareFeatures(),
): void {
  try {
    if (typeof fetch !== 'function') return
    void fetch(endpoint, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ a: action, p: path, ok, e: err.slice(0, 200), f: flags }),
      keepalive: true,
    }).catch(() => {})
  } catch {
    /* 诊断上报失败不影响保存/复制 */
  }
}

/** 0.6.633：上报动作类型（与后端日志 `a=` 字段对应）。 */
/** 0.6.663：新增 download（设置页备份下载走真实 URL 后的 diag 上报）。 */
export type ShareAction = 'save' | 'copy' | 'share' | 'probe' | 'probe2' | 'download'

/** 系统分享（Web Share API Level 2）：需要 https 安全上下文 + 支持 files 的实现。 */
export function canSharePoster(): boolean {
  const nav =
    typeof navigator !== 'undefined'
      ? (navigator as Navigator & { canShare?: (d: ShareData) => boolean })
      : null
  if (!nav || typeof nav.share !== 'function' || typeof nav.canShare !== 'function') return false
  try {
    const probe = new File([new Uint8Array([0])], 'p.png', { type: 'image/png' })
    return nav.canShare({ files: [probe] })
  } catch {
    return false
  }
}

/** 调系统分享面板分享海报 PNG；返回走到哪一分支，供 diag 上报。 */
export async function sharePosterBlob(
  blob: Blob,
  filename: string,
  text: string,
): Promise<'shared' | 'canceled' | 'failed'> {
  try {
    const file = new File([blob], filename, { type: 'image/png' })
    await (navigator as Navigator).share({ files: [file], title: filename, text })
    return 'shared'
  } catch (e) {
    // 用户点系统面板外面的取消会抛 AbortError：不算失败，不必打扰
    return (e as DOMException | undefined)?.name === 'AbortError' ? 'canceled' : 'failed'
  }
}

/**
 * 0.6.633 原生桥探针：只回 `键名:typeof`，不回值（防泄隐私）。
 * 用途：飞牛 App WebView 若注入了「保存到相册」一类原生桥，这里能看见。
 */
export function probeBridgeKeys(): string[] {
  if (typeof window === 'undefined') return []
  const out: string[] = []
  const w = window as unknown as Record<string, unknown>
  // 0.6.635：Chromium 自带一堆 onwebkitanimation* / webkitRequestAnimationFrame 噪声，
  // 会把 p 字段（后端截 240 字）挤满，导致真正关键的 messageHandlers 名字看不到。
  const noise =
    /^onwebkit|^webkit(cancel|request)(animation|idle)callback$|^webkit(cancel)?requestanimationframe$|^external$/
  // 最关键的一条放最前面：iOS WKWebView 的原生桥都挂在 window.webkit.messageHandlers.<名字>
  try {
    const mh = (w.webkit as { messageHandlers?: Record<string, unknown> } | undefined)?.messageHandlers
    if (mh && typeof mh === 'object') out.push(`webkit.mh:${Object.keys(mh).join('|') || '-'}`)
  } catch {
    /* messageHandlers 可能是只读代理 */
  }
  try {
    for (const k of Object.keys(w)) {
      if (noise.test(k)) continue
      if (!/fnos|fnnas|bridge|jsbr|jssdk|trim|moo|webkit|android|native|external|messagehandler/i.test(k)) {
        continue
      }
      out.push(`${k}:${typeof w[k]}`)
    }
  } catch {
    /* 某些 WebView 的 window 代理会抛错 */
  }
  return out.slice(0, 12)
}

/**
 * 0.6.638 深探针：把 window 上「像原生桥」的对象连同其可枚举方法名一起报回去。
 *
 * 为什么需要：浅探针只回对象名（如 `FNOSBridge:object`），无法判断它到底有没有
 * 「存相册」方法；飞牛 App WebView 无法在本机调试，只能让真机自己把方法名报上来。
 * 只报名字与类型，不读取任何值（不碰页面数据 / 用户信息），总长受限。
 */
export function probeDeepKeys(limit = 900): string[] {
  if (typeof window === 'undefined') return []
  const w = window as unknown as Record<string, unknown>
  const re = /fnos|fnnas|bridge|jsbr|jssdk|trim|native|android|jsinterface|jsobj|sdk|channel|handler/i
  // 浏览器/框架自带的通用宿主对象，即使名字命中也不报（webkit 由浅探针负责）
  const skip = /^(webkit|chrome|external|parent|top|self|frames|location|navigator|document|history|screen|performance|console|app)$/i
  const out: string[] = []
  let budget = limit
  for (const k of Object.keys(w)) {
    if (budget <= 0) break
    if (!re.test(k) || skip.test(k)) continue
    let v: unknown
    try {
      v = w[k]
    } catch {
      continue
    }
    const t = typeof v
    if (t !== 'object' && t !== 'function') continue
    let methods = ''
    try {
      const names = (t === 'function' ? Object.getOwnPropertyNames(v as object) : Object.keys(v as object))
        .filter((n) => !n.startsWith('_') && n.length <= 32)
        .slice(0, 10)
      if (names.length) methods = '(' + names.join('|') + ')'
    } catch {
      /* 跨域代理 / 只读代理会抛错，方法名拿不到就只报对象名 */
    }
    const item = `${k.slice(0, 32)}:${t}${methods.slice(0, 200)}`
    out.push(item)
    budget -= item.length + 1
  }
  return out
}


/** 0.6.641：上传路径网关探针（一次点击产出多条结论，用于定位 403 的来源）。 */
export type PosterProbeLine = { k: string; s: number; t?: string }

function tinyPng(): Blob {
  const head = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a])
  const body = new Uint8Array(8 * 1024)
  for (let i = 0; i < body.length; i++) body[i] = i & 0xff
  const all = new Uint8Array(head.length + body.length)
  all.set(head, 0)
  all.set(body, head.length)
  return new Blob([all], { type: 'application/octet-stream' })
}

async function probeOne(k: string, url: string, init: RequestInit): Promise<PosterProbeLine> {
  try {
    const r = await fetch(url, init)
    let t = ''
    try {
      t = (await r.text()).slice(0, 40)
    } catch {
      /* ignore */
    }
    return { k, s: r.status, t }
  } catch {
    return { k, s: -1 }
  }
}

/** 返回紧凑串：`gh403,gn404,p1 400,p2 403,d200`（hdr=带 X-Moo-Admin）。 */
export async function probePosterGateway(endpoint: string, diag = ''): Promise<string> {
  const base = endpoint.replace(/\/+$/, '')
  const small = tinyPng()
  const lines = await Promise.all([
    probeOne('gh', base + '/probe.png', { method: 'GET', headers: { 'X-Moo-Admin': '1' } }),
    probeOne('gn', base + '/probe.png', { method: 'GET' }),
    probeOne('ph', base, { method: 'POST', headers: { 'Content-Type': 'application/octet-stream', 'X-Moo-Admin': '1' }, body: small }),
    probeOne('pn', base, { method: 'POST', headers: { 'Content-Type': 'application/octet-stream' }, body: small }),
    probeOne('dh', diag, { method: 'POST', headers: { 'Content-Type': 'application/octet-stream', 'X-Moo-Admin': '1' }, body: small }),
  ])
  return lines.map((l) => `${l.k}${l.s}`).join(',')
}

/** 0.6.642：Content-Type 维度探针。0.6.641 实测 `ph403,pn403,dh403` 但 `gh404,gn404`：
 * GET 能到 Moo（404 是 Moo 自己回的），所有 POST 一律 403 —— 与自定义头无关、
 * 与路径无关、与体积无关（8KB 也 403），唯一变量是 Content-Type: octet-stream。
 * 这里用 8KB 包分别试 image/png / application/json / text/plain，判定网关白名单。 */
export async function probePosterCT(endpoint: string): Promise<string> {
  const small = tinyPng()
  const cts = ['image/png', 'application/json', 'text/plain']
  const out = await Promise.all(
    cts.map(async (ct, i) => {
      const l = await probeOne(`c${i + 1}`, endpoint, {
        method: 'POST',
        headers: { 'Content-Type': ct },
        body: small,
      })
      return `${l.k}${l.s}`
    }),
  )
  return out.join(',')
}

/** 0.6.643：Blob → base64（FileReader，避免大文件 String.fromCharCode 爆栈）。 */
export function blobToBase64(blob: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    try {
      const fr = new FileReader()
      fr.onload = () => {
        const s = String(fr.result || '')
        const i = s.indexOf(',')
        resolve(i >= 0 ? s.slice(i + 1) : s)
      }
      fr.onerror = () => reject(fr.error)
      fr.readAsDataURL(blob)
    } catch (e) {
      reject(e)
    }
  })
}

/** 0.6.643：JSON + base64 上传（网关对二进制 body 的 POST 一律 403 之后的通道）。 */
export async function uploadPosterJson(
  endpoint: string,
  blob: Blob,
): Promise<PosterUploadResult> {
  if (typeof fetch !== 'function') return { ok: false, reason: 'network' }
  try {
    const b64 = await blobToBase64(blob)
    const r = await fetch(endpoint, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ b64 }),
    })
    if (!r.ok) return { ok: false, status: r.status, reason: `http-${r.status}` }
    let j: { url?: string; id?: string }
    try {
      j = (await r.json()) as { url?: string; id?: string }
    } catch {
      return { ok: false, status: r.status, reason: 'bad-json' }
    }
    if (!j || !(j.id || j.url)) return { ok: false, status: r.status, reason: 'bad-json' }
    const base = endpoint.replace(/\/+$/, '')
    const id = j.id || ''
    const ext = /\.jpe?g$/i.test(j.url || '') ? 'jpg' : 'png'
    const url = id ? `${base}/${id}.${ext}` : apiJoin(base, j.url || '')
    return { ok: true, status: r.status, url, id }
  } catch {
    return { ok: false, reason: 'network' }
  }
}

/** 0.6.643：JSON+base64 通道探针（8KB）——确认「ASCII body」是否被网关放行。 */
export async function probePosterJson(endpoint: string): Promise<string> {
  const r = await uploadPosterJson(endpoint, tinyPng())
  return r.ok ? 'json-ok' : `json-${r.reason || 'fail'}`
}

/** 0.6.645：方法维度探针——网关对二进制 POST 一律 403，试 PUT / PATCH 是否放行。 */
export async function probePosterMethods(endpoint: string): Promise<string> {
  const small = tinyPng()
  const live = ['PUT', 'PATCH', 'DELETE'].map(async (m) => {
    const l = await probeOne(m.slice(0, 3).toLowerCase(), endpoint, {
      method: m,
      headers: { 'Content-Type': 'image/png' },
      body: m === 'DELETE' ? undefined : small,
    })
    return `${l.k}${l.s}`
  })
  return (await Promise.all(live)).join(',')
}

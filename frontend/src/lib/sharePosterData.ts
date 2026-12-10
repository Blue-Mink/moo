import type { AppInfo } from '@/api/client'
import { apiUrl } from '@/api/base'

/**
 * 0.6.618 应用分享海报：数据/文案推导（纯函数，不碰 DOM，便于单测）。
 *
 * 二维码口径（用户 2026-12-08 定调「先按最优方案做」）：
 *  - 有项目主页（homepage / upstream_url，http(s)）→ 码里放主页；
 *    域名是 github.com 时文案说「GitHub 项目」，否则说「项目主页」（不冒充 GitHub）。
 *  - 飞牛官方应用（面板契约没有 homepage/repo）→ 放一段可扫的文本：
 *    「飞牛NAS 应用中心 · 搜索「<应用名>」」，扫出来就是一个搜索词，
 *    朋友照着在 NAS 应用中心搜索即可安装（局域网 Moo 地址对外部人无效）。
 */
export interface PosterData {
  name: string
  version: string
  sourceLabel: string
  desc: string
  qrText: string
  qrCaption: string
  domain: string
  /** 项目链接原文（海报小字去协议；复制文案必须带完整链接）。官方应用为空。 */
  link: string
  tip: string
  iconUrl: string
  /** 二维码图片地址（同源 /api/share/qr，后端生成并缓存）。 */
  qrSrc: string
  tone: 'community' | 'official'
}

const isHttp = (s?: string): s is string => !!s && /^https?:\/\//i.test(s.trim())

/** 去掉协议与末尾斜杠，做海报上的「域名/路径」小字。 */
export const prettyUrl = (u: string): string => {
  const s = u.trim().replace(/^https?:\/\//i, '').replace(/\/+$/, '')
  return s
}

const isGithub = (u: string): boolean => {
  try {
    const h = new URL(u).hostname.toLowerCase()
    return h === 'github.com' || h.endsWith('.github.com')
  } catch {
    return false
  }
}

/** 纯文本描述（源里常见 HTML 片段），压成一行，供海报绘制前再按宽度截。 */
export const plainDesc = (app: AppInfo): string =>
  (app.description || '').replace(/<[^>]*>/g, ' ').replace(/\s+/g, ' ').trim()

export function buildPosterData(app: AppInfo): PosterData {
  const name = (app.display_name || app.appname || '').trim() || '应用'
  const official = app.source === 'fnos-official'
  const version = (app.latest_version || app.installed_version || '').trim()
  const iconUrl = apiUrl(
    `/api/apps/${encodeURIComponent(app.key)}/asset?type=icon${version ? `&v=${encodeURIComponent(version)}` : ''}`,
  )

  const homepage = isHttp(app.homepage) ? app.homepage.trim() : ''
  const upstream = !homepage && isHttp(app.upstream_url) ? app.upstream_url.trim() : ''
  const target = homepage || upstream
  const qrSrc = (text: string) => apiUrl(`/api/share/qr?text=${encodeURIComponent(text)}&size=512`)

  if (target) {
    return {
      name,
      version,
      sourceLabel: official ? '飞牛官方应用中心' : '社区应用',
      desc: plainDesc(app),
      qrText: target,
      qrCaption: isGithub(target) ? '扫码查看 GitHub 项目' : '扫码查看项目主页',
      domain: prettyUrl(target),
      link: target,
      tip: official ? `在飞牛 NAS「应用中心」搜索「${name}」安装` : `在 Moo 里搜索「${name}」即可一键安装`,
      iconUrl,
      qrSrc: qrSrc(target),
      tone: official ? 'official' : 'community',
    }
  }

  // 没有可分享的项目主页（典型：飞牛官方应用）→ 文本码，扫码得到搜索词。
  const fallbackText = `飞牛NAS 应用中心 · 搜索「${name}」`
  return {
    name,
    version,
    sourceLabel: official ? '飞牛官方应用中心' : '社区应用',
    desc: plainDesc(app),
    qrText: fallbackText,
    qrCaption: '扫码查看安装方式',
    domain: '飞牛 NAS · 应用中心',
    link: '',
    tip: `在飞牛 NAS「应用中心」搜索「${name}」安装`,
    iconUrl,
    qrSrc: qrSrc(fallbackText),
    tone: official ? 'official' : 'community',
  }
}

/** 复制文案里描述最多这么长（长描述会把链接挤到很下面）。 */
export const COPY_DESC_MAX = 120

/**
 * 分享文案（0.6.624 用户要求）：必须带**完整项目链接**（此前只有去掉协议的域名，
 * 复制出去点不开）。官方应用没有项目主页 → 换成安装方式，不留空链接。
 */
export function buildCopyText(d: PosterData): string {
  const lines: string[] = [`${d.name}${d.version ? ` v${d.version}` : ''}`]
  const desc = (d.desc || '').replace(/\s+/g, ' ').trim()
  if (desc) lines.push(desc.length > COPY_DESC_MAX ? `${desc.slice(0, COPY_DESC_MAX)}…` : desc)
  if (d.link) lines.push(`项目链接：${d.link}`)
  else if (d.tip) lines.push(d.tip)
  lines.push('#飞牛NAS #Moo应用商店')
  return lines.join('\n')
}

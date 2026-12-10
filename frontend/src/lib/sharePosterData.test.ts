/**
 * 0.6.618 应用分享海报 · 二维码口径与文案推导（纯函数）。
 *
 * 用户 2026-12-08 的判定口径：
 *  - 社区应用：有项目主页 → 码里放主页；github.com 才说「GitHub 项目」；
 *  - 飞牛官方应用（面板没有 homepage）→ 文本码「飞牛NAS 应用中心 · 搜索「x」」。
 */
import { describe, expect, it } from 'vitest'
import type { AppInfo } from '../api/client'
import { buildCopyText, COPY_DESC_MAX, buildPosterData, plainDesc, prettyUrl } from './sharePosterData'

const app = (over: Partial<AppInfo>): AppInfo =>
  ({
    key: 'ani-rss@fnos-store',
    appname: 'ani-rss',
    display_name: 'ANI-RSS',
    installed: false,
    installed_version: '',
    latest_version: '3.3.5',
    has_update: false,
    platform: 'x86',
    release_url: '',
    release_notes: '',
    status: '',
    blurb: '',
    changelog: '',
    author: '',
    source: 'fnos-store',
    ...over,
  }) as AppInfo

describe('buildPosterData · 社区应用', () => {
  it('GitHub 主页 → 码是主页，文案说 GitHub 项目', () => {
    const d = buildPosterData(app({ homepage: 'https://github.com/wushuo894/ani-rss' }))
    expect(d.qrText).toBe('https://github.com/wushuo894/ani-rss')
    expect(d.qrCaption).toBe('扫码查看 GitHub 项目')
    expect(d.domain).toBe('github.com/wushuo894/ani-rss')
    expect(d.tone).toBe('community')
    expect(d.qrSrc).toContain('/api/share/qr?text=')
    expect(d.iconUrl).toContain('&v=3.3.5')
  })

  it('非 GitHub 主页 → 不冒充 GitHub', () => {
    const d = buildPosterData(app({ homepage: 'https://ani-rss.example.com/' }))
    expect(d.qrCaption).toBe('扫码查看项目主页')
    expect(d.domain).toBe('ani-rss.example.com')
  })

  it('homepage 缺失时回退 upstream_url', () => {
    const d = buildPosterData(app({ homepage: '', upstream_url: 'https://github.com/o/r' } as Partial<AppInfo>))
    expect(d.qrText).toBe('https://github.com/o/r')
  })
})

describe('buildPosterData · 飞牛官方应用', () => {
  it('无主页 → 文本码，扫出搜索词', () => {
    const d = buildPosterData(
      app({ key: '100b-cards@fnos-official', appname: '100b-cards', display_name: '100B Cards', source: 'fnos-official' }),
    )
    expect(d.tone).toBe('official')
    expect(d.qrText).toBe('飞牛NAS 应用中心 · 搜索「100B Cards」')
    expect(d.qrCaption).toBe('扫码查看安装方式')
    expect(d.tip).toContain('应用中心')
    expect(d.qrSrc).toContain(encodeURIComponent('100B Cards'))
  })

  it('官方应用若将来补了 homepage，仍按主页码走', () => {
    const d = buildPosterData(
      app({ source: 'fnos-official', display_name: 'X', homepage: 'https://github.com/a/b' }),
    )
    expect(d.qrCaption).toBe('扫码查看 GitHub 项目')
  })
})

describe('复制文案（0.6.624 必须带完整项目链接）', () => {
  it('社区应用：标题 + 描述 + 完整链接（带协议，可直接点开）', () => {
    const d = buildPosterData(
      app({ homepage: 'https://github.com/wushuo894/ani-rss', description: '订阅动画 RSS 的工具' }),
    )
    expect(d.link).toBe('https://github.com/wushuo894/ani-rss')
    const text = buildCopyText(d)
    expect(text.split('\n')[0]).toBe('ANI-RSS v3.3.5')
    expect(text).toContain('订阅动画 RSS 的工具')
    expect(text).toContain('项目链接：https://github.com/wushuo894/ani-rss')
    // 不能再只有去协议的域名（此前复制出去点不开）
    expect(text).not.toContain('项目链接：github.com/')
    expect(text).toContain('#飞牛NAS')
  })

  it('官方应用无主页：不写空链接，改写安装方式', () => {
    const d = buildPosterData(app({ source: 'fnos-official', display_name: '100B Cards', appname: '100b-cards' }))
    expect(d.link).toBe('')
    const text = buildCopyText(d)
    expect(text).not.toContain('项目链接')
    expect(text).toContain('应用中心')
  })

  it('超长描述按上限截断，链接仍在文案里', () => {
    const d = buildPosterData(app({ homepage: 'https://github.com/o/r', description: 'x'.repeat(300) }))
    const text = buildCopyText(d)
    expect(text).toContain('…')
    expect(text).toContain('项目链接：https://github.com/o/r')
    expect(text.length).toBeLessThan(COPY_DESC_MAX + 100)
  })
})

describe('辅助函数', () => {
  it('prettyUrl 去协议与尾斜杠', () => {
    expect(prettyUrl('https://github.com/a/b/')).toBe('github.com/a/b')
  })
  it('plainDesc 去 HTML 标签并压空白', () => {
    expect(plainDesc(app({ description: '<p>你好<br/>世界</p>  test' }))).toBe('你好 世界 test')
  })
})

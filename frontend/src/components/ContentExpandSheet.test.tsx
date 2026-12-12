// @vitest-environment jsdom
/**
 * 0.6.599（用户令）：详情页 README / 更新日志「框左上角展开 → 从底部升起」。
 * 锁住：入口按钮可访问且可点；展开层出现标题与内容；关闭回传 false；关闭态不渲染。
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createRoot, type Root } from 'react-dom/client'
import { act, type ReactElement } from 'react'

(globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true
;(globalThis as unknown as { window: Record<string, unknown> }).window.matchMedia = () =>
  ({ matches: false, addEventListener() {}, removeEventListener() {} }) as unknown as MediaQueryList

const { ContentExpandSheet, ExpandButton } = await import('./ContentExpandSheet')

let container: HTMLDivElement
let root: Root

beforeEach(() => {
  container = document.createElement('div')
  document.body.appendChild(container)
  root = createRoot(container)
})

afterEach(() => {
  act(() => root.unmount())
  container.remove()
})

const render = (el: ReactElement) => {
  act(() => root.render(el))
  return container
}

describe('ExpandButton', () => {
  it('渲染可访问按钮，点击回调触发', () => {
    const fn = vi.fn()
    const el = render(<ExpandButton label="展开 README" onClick={fn} />)
    const btn = el.querySelector('button[aria-label="展开 README"]') as HTMLButtonElement
    expect(btn).toBeTruthy()
    act(() => { btn.dispatchEvent(new MouseEvent('click', { bubbles: true })) })
    expect(fn).toHaveBeenCalledTimes(1)
  })
})

describe('ContentExpandSheet', () => {
  it('打开时渲染标题与正文', () => {
    render(
      <ContentExpandSheet open onOpenChange={() => {}} title="README">
        <p>正文内容</p>
      </ContentExpandSheet>,
    )
    expect(document.body.textContent).toContain('README')
    expect(document.body.textContent).toContain('正文内容')
  })

  it('点关闭按钮回传 onOpenChange(false)', () => {
    const fn = vi.fn()
    render(
      <ContentExpandSheet open onOpenChange={fn} title="更新日志">
        <p>条目</p>
      </ContentExpandSheet>,
    )
    const close = document.body.querySelector('button[aria-label="关闭"]') as HTMLButtonElement
    expect(close).toBeTruthy()
    act(() => { close.dispatchEvent(new MouseEvent('click', { bubbles: true })) })
    expect(fn).toHaveBeenCalledWith(false)
  })

  it('0.6.600：展开层高度用 max-h 封顶（内容撑高），不写死整屏高度', () => {
    render(
      <ContentExpandSheet open onOpenChange={() => {}} title="README">
        <p>短内容</p>
      </ContentExpandSheet>,
    )
    const content = document.body.querySelector('[role="dialog"]') as HTMLElement
    expect(content).toBeTruthy()
    const cls = content.className
    // 用户实报：固定 h-[92dvh] 时短内容下面整块空白 → 改为 max-h 由内容撑高
    expect(cls).toContain('max-h-[92%]')
    expect(cls).not.toMatch(/(^|\s)h-\[92%\](\s|$)/)
    expect(cls).toContain('sm:max-h-[85%]')
  })

  it('0.6.601：挂到指定 container（详情页 DialogContent）内，避免外层滚动锁拦掉滚动手势', () => {
    const host = document.createElement('div')
    host.id = 'detail-host'
    document.body.appendChild(host)
    render(
      <ContentExpandSheet open onOpenChange={() => {}} title="README" container={host}>
        <p>正文</p>
      </ContentExpandSheet>,
    )
    const dialog = document.body.querySelector('[role="dialog"]') as HTMLElement
    expect(dialog).toBeTruthy()
    expect(host.contains(dialog)).toBe(true)
    host.remove()
  })

  it('0.6.603：展开层不渲染自己的遮罩（避免二次压暗导致开合闪一下）', () => {
    const host = document.createElement('div')
    document.body.appendChild(host)
    render(
      <ContentExpandSheet open onOpenChange={() => {}} title="README" container={host}>
        <p>正文</p>
      </ContentExpandSheet>,
    )
    // 只应有一个 Radix 遮罩层节点（来自外层详情对话框时这里应没有）
    const overlays = host.querySelectorAll('[data-state]')
    expect(overlays.length).toBeGreaterThan(0)
    expect(host.querySelector('[class*="bg-black"]')).toBeNull()
    host.remove()
  })

  it('0.6.604：展开层底色对齐详情主卡片（bg-card/95，不再透出 bg-background）', () => {
    render(
      <ContentExpandSheet open onOpenChange={() => {}} title="README">
        <p>正文</p>
      </ContentExpandSheet>,
    )
    const content = document.body.querySelector('[role="dialog"]') as HTMLElement
    expect(content).toBeTruthy()
    expect(content.className).toContain('bg-card/95')
    // twMerge 必须吃掉 Sheet 变体自带的 bg-background（浅色主题下即 #e2e2e9 发灰）
    expect(content.className.split(/\s+/)).not.toContain('bg-background')
    expect(content.className).toContain('sm:bg-background/70')
  })

  it('关闭态不渲染正文', () => {
    render(
      <ContentExpandSheet open={false} onOpenChange={() => {}} title="README">
        <p>隐藏内容</p>
      </ContentExpandSheet>,
    )
    expect(document.body.textContent).not.toContain('隐藏内容')
  })
})

describe('0.6.655 展开态图标与收起', () => {
  it('ExpandButton 展开态换「两个斜箭头相对」图标且可点击收起', () => {
    const fn = vi.fn()
    const el = render(
      <ExpandButton label="展开 README" collapseLabel="收起 README" expanded onClick={fn} />,
    )
    const btn = el.querySelector('button[aria-label="收起 README"]') as HTMLButtonElement
    expect(btn).toBeTruthy()
    expect(btn.getAttribute('aria-expanded')).toBe('true')
    expect(btn.querySelector('.lucide-minimize-2')).toBeTruthy()
    expect(btn.querySelector('.lucide-maximize-2')).toBeNull()
    act(() => { btn.dispatchEvent(new MouseEvent('click', { bubbles: true })) })
    expect(fn).toHaveBeenCalledTimes(1)
  })

  it('展开层左上角是「收起」按钮（Minimize2），点击回传 false', () => {
    const fn = vi.fn()
    render(
      <ContentExpandSheet open onOpenChange={fn} title="README">
        <p>正文</p>
      </ContentExpandSheet>,
    )
    const btn = document.body.querySelector('button[aria-label="收起"]') as HTMLButtonElement
    expect(btn).toBeTruthy()
    expect(btn.querySelector('.lucide-minimize-2')).toBeTruthy()
    act(() => { btn.dispatchEvent(new MouseEvent('click', { bubbles: true })) })
    expect(fn).toHaveBeenCalledWith(false)
  })
})

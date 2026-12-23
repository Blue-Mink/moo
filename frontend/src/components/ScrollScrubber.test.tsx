// @vitest-environment jsdom
/**
 * 0.6.687 · 应用源列表右侧固定 Scroll Scrubber。
 * 验收要点：rail 用 position: fixed 按滚动容器当前视口矩形定位；滚动内部列表
 * 和窗口滚动都不改变 rail 的 top/height/right，只更新滑块/气泡；卸载清理干净。
 */
import React, { act, createRef } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import ScrollScrubber from './ScrollScrubber'

;(globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true

let rafSeq = 0
let rafQueue: FrameRequestCallback[] = []
function flushRaf() {
  let guard = 0
  while (rafQueue.length && guard++ < 20) {
    const q = rafQueue
    rafQueue = []
    act(() => { q.forEach((cb) => cb(performance.now())) })
  }
}
const rect = (top: number, bottom: number, left: number, right: number): DOMRect => {
  const w = right - left
  const h = bottom - top
  return { top, bottom, left, right, width: w, height: h, x: left, y: top, toJSON: () => ({}) } as DOMRect
}

interface Fixture {
  scroller: HTMLDivElement
  rows: HTMLDivElement[]
  root: Root
  host: HTMLDivElement
  rail: HTMLElement
  setScrollTop: (v: number) => void
  setScrollHeight: (v: number) => void
  setScrollerTop: (v: number) => void
}

let cleanup: (() => void) | null = null

function mount(opt: { count?: number; clientH?: number; scrollH?: number } = {}): Fixture {
  const count = opt.count ?? 20
  const clientH = opt.clientH ?? 500
  let scrollH = opt.scrollH ?? 2000
  let scrollerTop = 100
  let scrollTopVal = 0
  const scroller = document.createElement('div')
  document.body.appendChild(scroller)
  Object.defineProperty(scroller, 'clientHeight', { get: () => clientH, configurable: true })
  Object.defineProperty(scroller, 'scrollHeight', { get: () => scrollH, configurable: true })
  Object.defineProperty(scroller, 'clientWidth', { value: 700, configurable: true })
  Object.defineProperty(scroller, 'scrollTop', {
    get: () => scrollTopVal,
    set: (v: number) => { scrollTopVal = v },
    configurable: true,
  })
  scroller.getBoundingClientRect = () =>
    rect(scrollerTop, scrollerTop + clientH, 200, 900)
  const rows: HTMLDivElement[] = []
  for (let i = 0; i < count; i++) {
    const row = document.createElement('div')
    row.setAttribute('data-source-id', `src-${i}`)
    row.setAttribute('data-source-label', `源 ${i}`)
    // 模拟真实设置页：滚动容器顶到首条源行之间有页头/搜索框（contentTop 偏移 100）。
    const contentTop = 100 + i * 90
    row.getBoundingClientRect = () =>
      rect(scrollerTop + contentTop - scrollTopVal, scrollerTop + contentTop - scrollTopVal + 80, 220, 880)
    scroller.appendChild(row)
    rows.push(row)
  }
  const host = document.createElement('div')
  document.body.appendChild(host)
  const root = createRoot(host)
  const ref = createRef<HTMLElement>()
  ;(ref as React.MutableRefObject<HTMLElement | null>).current = scroller
  act(() => {
    root.render(
      <ScrollScrubber scrollerRef={ref} itemSelector="[data-source-id]" labelAttribute="data-source-label" />,
    )
  })
  flushRaf()
  const rail = document.querySelector('.moo-scrubber') as HTMLElement
  cleanup = () => {
    act(() => root.unmount())
    host.remove()
    scroller.remove()
  }
  return {
    scroller, rows, root, host, rail,
    setScrollTop: (v) => { scrollTopVal = v },
    setScrollHeight: (v) => { scrollH = v },
    setScrollerTop: (v) => { scrollerTop = v },
  }
}

beforeEach(() => {
  rafQueue = []
  rafSeq = 0
  vi.stubGlobal('requestAnimationFrame', (cb: FrameRequestCallback) => {
    rafQueue.push(cb)
    return ++rafSeq
  })
  vi.stubGlobal('cancelAnimationFrame', vi.fn())
  Object.defineProperty(window, 'innerWidth', { value: 1200, writable: true, configurable: true })
  Object.defineProperty(window, 'innerHeight', { value: 800, writable: true, configurable: true })
})

afterEach(() => {
  cleanup?.()
  cleanup = null
  vi.unstubAllGlobals()
  document.body.innerHTML = ''
})

describe('ScrollScrubber · 应用源列表', () => {
  it('按滚动容器可见矩形固定定位，渲染刻度与首项名称气泡', () => {
    const f = mount()
    expect(f.rail).toBeTruthy()
    expect(f.rail.classList.contains('is-ready')).toBe(true)
    // 轨道只从首条源行顶部开始（row0=100+100=200），不覆盖上方页头空白；
    // bottom=min(800-6,600-4)=596 => height 396
    expect(f.rail.style.top).toBe('200px')
    expect(f.rail.style.height).toBe('396px')
    // right=innerWidth 1200 - scroller.right 900 + inset 2 = 302
    expect(f.rail.style.right).toBe('302px')
    expect(f.scroller.classList.contains('moo-scrubber-scroller')).toBe(true)
    expect(f.rail.querySelectorAll('.moo-scrubber-tick').length).toBe(20)
    // 首项 contentTop=100 / maxScroll(2000-500=1500) = 6.67%；刻度按滑块中心行程：
    // thumbH=99, railH=396 => 49.5 + 0.0667*(396-99)=69.3px
    expect((f.rail.querySelector('.moo-scrubber-tick') as HTMLElement).style.top).toBe('69.3px')
    const thumb = f.rail.querySelector('.moo-scrubber-thumb') as HTMLElement
    // thumbH=396*500/2000=99px
    expect(thumb.style.height).toBe('99px')
    const bubble = f.rail.querySelector('.moo-scrubber-bubble') as HTMLElement
    expect(bubble.textContent).toBe('源 0')
    // 气泡中心与滑块中心对齐（y=0 + thumbH/2=49.5）
    expect(bubble.style.top).toBe('49.5px')
  })

  it('内部列表滚动后轨道按可见源行裁剪，气泡名称取气泡中心正对的行', () => {
    const f = mount()
    const right = f.rail.style.right
    f.setScrollTop(1000)
    act(() => { f.scroller.dispatchEvent(new Event('scroll')) })
    flushRaf()
    // 源列表已滚到容器顶部：top=max(104, row0=200-1000)=104，bottom=596 => 492
    expect(f.rail.style.top).toBe('104px')
    expect(f.rail.style.height).toBe('492px')
    expect(f.rail.style.right).toBe(right)
    expect(f.rail.classList.contains('is-visible')).toBe(true)
    const thumb = f.rail.querySelector('.moo-scrubber-thumb') as HTMLElement
    expect(thumb.style.transform).not.toBe('translate3d(0,0.0px,0)')
    // scrollTop=1000 时视口顶行是「源 10」，但气泡中心落在视口 y≈411.5（内容 1311.5），
    // 正对「源 13」[1270,1350] —— 气泡必须显示它贴着的那一行，而不是顶行。
    expect((f.rail.querySelector('.moo-scrubber-bubble') as HTMLElement).textContent).toBe('源 13')
    expect(f.scroller.style.scrollBehavior).not.toBe('auto')
  })

  it('气泡与滑块中心精确跟随指针（按滑块中心行程映射，不按轨道顶端偏移）', () => {
    const f = mount()
    // 初始 rail top=200, height=396, thumbH=99；pointer 在 rail 内 100px 处
    f.rail.getBoundingClientRect = () => rect(200, 596, 876, 900)
    const down = new MouseEvent('pointerdown', { bubbles: true, cancelable: true, clientY: 300 })
    Object.defineProperty(down, 'pointerId', { value: 1 })
    act(() => { f.rail.dispatchEvent(down) })
    // center=100; travel=396-99=297; ratio=(100-49.5)/297=0.17; scrollTop=255
    expect(Math.round(f.scroller.scrollTop)).toBe(255)
    const bubble = f.rail.querySelector('.moo-scrubber-bubble') as HTMLElement
    // 气泡中心 = pointer 相对 rail 的 100px
    expect(bubble.style.top).toBe('100px')
    const up = new MouseEvent('pointerup', { bubbles: true, cancelable: true, clientY: 300 })
    Object.defineProperty(up, 'pointerId', { value: 1 })
    act(() => { f.rail.dispatchEvent(up) })
  })

  it('窗口滚动导致外层容器移动时，rail 保持 fixed 不随页面移动', () => {
    const f = mount()
    const { top, height, right } = f.rail.style
    f.setScrollerTop(40)
    act(() => { window.dispatchEvent(new Event('scroll')) })
    flushRaf()
    expect(f.rail.style.top).toBe(top)
    expect(f.rail.style.height).toBe(height)
    expect(f.rail.style.right).toBe(right)
  })

  it('拖拽轨道滑块可跳转滚动，结束后恢复滚动态与样式类', () => {
    const f = mount()
    f.rail.getBoundingClientRect = () => rect(104, 596, 876, 900)
    const down = new MouseEvent('pointerdown', { bubbles: true, cancelable: true, clientY: 350 })
    Object.defineProperty(down, 'pointerId', { value: 1 })
    act(() => { f.rail.dispatchEvent(down) })
    expect(Math.round(f.scroller.scrollTop)).toBe(750)
    expect(f.rail.classList.contains('is-dragging')).toBe(true)
    expect(f.scroller.style.scrollBehavior).toBe('auto')

    const move = new MouseEvent('pointermove', { bubbles: true, cancelable: true, clientY: 596 })
    Object.defineProperty(move, 'pointerId', { value: 1 })
    act(() => { f.rail.dispatchEvent(move) })
    flushRaf()
    expect(Math.round(f.scroller.scrollTop)).toBe(1500)

    const up = new MouseEvent('pointerup', { bubbles: true, cancelable: true, clientY: 596 })
    Object.defineProperty(up, 'pointerId', { value: 1 })
    act(() => { f.rail.dispatchEvent(up) })
    expect(f.rail.classList.contains('is-dragging')).toBe(false)
    expect(f.scroller.style.scrollBehavior).not.toBe('auto')
  })

  it('列表本身不足一屏时，即使页头让容器可滚动也不显示', () => {
    const f = mount({ count: 1, scrollH: 2000, clientH: 500 })
    expect(f.rail.classList.contains('is-ready')).toBe(false)
    expect(f.scroller.classList.contains('moo-scrubber-scroller')).toBe(false)
  })

  it('无溢出时不显示，也不挂滚动条隐藏类', () => {
    const f = mount({ scrollH: 500, clientH: 500 })
    expect(f.rail.classList.contains('is-ready')).toBe(false)
    expect(f.rail.querySelectorAll('.moo-scrubber-tick').length).toBe(0)
    expect(f.scroller.classList.contains('moo-scrubber-scroller')).toBe(false)
  })

  it('展开阅读层模式：铺满内容区、不要求条目跨度超一屏、无标签属性回退标题文本、zIndex=95', () => {
    const scroller = document.createElement('div')
    document.body.appendChild(scroller)
    Object.defineProperty(scroller, 'clientHeight', { value: 500, configurable: true })
    Object.defineProperty(scroller, 'scrollHeight', { value: 2000, configurable: true })
    Object.defineProperty(scroller, 'clientWidth', { value: 700, configurable: true })
    let scrollTopVal = 0
    Object.defineProperty(scroller, 'scrollTop', {
      get: () => scrollTopVal,
      set: (v: number) => { scrollTopVal = v },
      configurable: true,
    })
    const scrollerTop = 100
    scroller.getBoundingClientRect = () => rect(scrollerTop, scrollerTop + 500, 200, 900)
    const h1 = document.createElement('h2')
    h1.textContent = '功能特性'
    h1.getBoundingClientRect = () => rect(scrollerTop + 20 - scrollTopVal, scrollerTop + 170 - scrollTopVal, 220, 880)
    const h2 = document.createElement('h2')
    h2.textContent = '安装方法'
    h2.getBoundingClientRect = () => rect(scrollerTop + 80 - scrollTopVal, scrollerTop + 110 - scrollTopVal, 220, 880)
    scroller.append(h1, h2)
    const host = document.createElement('div')
    document.body.appendChild(host)
    const root = createRoot(host)
    const ref = createRef<HTMLElement>()
    ;(ref as React.MutableRefObject<HTMLElement | null>).current = scroller
    act(() => {
      root.render(
        <ScrollScrubber
          scrollerRef={ref}
          itemSelector="h2"
          labelAttribute="data-scrub-label"
          clipToItems={false}
          requireListOverflow={false}
          zIndex={95}
        />,
      )
    })
    flushRaf()
    const rail = document.querySelector('.moo-scrubber') as HTMLElement
    cleanup = () => { act(() => root.unmount()); host.remove(); scroller.remove() }
    // 内容区从 scroller.top+4 铺到 bottom-4（不被首末标题裁剪）；仅两条标题也显示。
    expect(rail.classList.contains('is-ready')).toBe(true)
    expect(rail.style.top).toBe('104px')
    expect(rail.style.height).toBe('492px')
    expect(rail.style.zIndex).toBe('95')
    expect(rail.querySelectorAll('.moo-scrubber-tick').length).toBe(2)
    expect((rail.querySelector('.moo-scrubber-bubble') as HTMLElement).textContent).toBe('功能特性')
  })

  it('章节模式：气泡取气泡中心所在章节（不提前跳到下方标题），刻度按滑块中心行程定位', () => {
    const scroller = document.createElement('div')
    document.body.appendChild(scroller)
    Object.defineProperty(scroller, 'clientHeight', { value: 500, configurable: true })
    Object.defineProperty(scroller, 'scrollHeight', { value: 2000, configurable: true })
    Object.defineProperty(scroller, 'clientWidth', { value: 700, configurable: true })
    let scrollTopVal = 0
    Object.defineProperty(scroller, 'scrollTop', {
      get: () => scrollTopVal,
      set: (v: number) => { scrollTopVal = v },
      configurable: true,
    })
    const scrollerTop = 100
    scroller.getBoundingClientRect = () => rect(scrollerTop, scrollerTop + 500, 200, 900)
    const makeH = (text: string, top: number, height = 30) => {
      const h = document.createElement('h2')
      h.textContent = text
      h.getBoundingClientRect = () => rect(scrollerTop + top - scrollTopVal, scrollerTop + top + height - scrollTopVal, 220, 880)
      scroller.appendChild(h)
    }
    makeH('第一节', 20)
    makeH('第二节', 300)
    makeH('第三节', 900)
    const host = document.createElement('div')
    document.body.appendChild(host)
    const root = createRoot(host)
    const ref = createRef<HTMLElement>()
    ;(ref as React.MutableRefObject<HTMLElement | null>).current = scroller
    act(() => {
      root.render(
        <ScrollScrubber
          scrollerRef={ref}
          itemSelector="h2"
          labelAttribute="data-scrub-label"
          clipToItems={false}
          requireListOverflow={false}
          labelMode="section"
        />,
      )
    })
    flushRaf()
    const rail = document.querySelector('.moo-scrubber') as HTMLElement
    cleanup = () => { act(() => root.unmount()); host.remove(); scroller.remove() }
    // scrollTop=500 时气泡中心换算到内容 684.5：属于第二节（300 起），下一标题 900 未到；
    // 若按最近标题几何距离会误选 900 的第三节。
    scrollTopVal = 500
    act(() => { scroller.dispatchEvent(new Event('scroll')) })
    flushRaf()
    expect((rail.querySelector('.moo-scrubber-bubble') as HTMLElement).textContent).toBe('第二节')
    // 滚动到气泡中心越过第三节标题（内容 900）：scrollTop=715.5 时中心 900 => 切换第三节
    scrollTopVal = 715.5
    act(() => { scroller.dispatchEvent(new Event('scroll')) })
    flushRaf()
    expect((rail.querySelector('.moo-scrubber-bubble') as HTMLElement).textContent).toBe('第三节')
    // 刻度：thumbH=492*500/2000=123；railH=492 => 第二节 300/1500 对应 61.5+0.2*369=135.3px
    const ticks = rail.querySelectorAll('.moo-scrubber-tick')
    expect(ticks.length).toBe(3)
    expect((ticks[1] as HTMLElement).style.top).toBe('135.3px')
  })

  it('卸载后移除 rail 并还原滚动容器类', () => {
    const f = mount()
    expect(document.querySelector('.moo-scrubber')).toBeTruthy()
    expect(f.scroller.classList.contains('moo-scrubber-scroller')).toBe(true)
    act(() => { f.root.unmount() })
    cleanup = null
    expect(document.querySelector('.moo-scrubber')).toBeNull()
    expect(f.scroller.classList.contains('moo-scrubber-scroller')).toBe(false)
  })
})

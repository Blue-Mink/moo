// @vitest-environment jsdom
/**
 * 0.6.600（用户实报「README 展开只显示半屏」）：
 * 展开层里的正文必须能取消详情页小框的 24rem 上限——否则长 README 被裁半屏、
 * 下面整块空白。这里锁住 ReadmeRender 的 maxH 覆盖能力与默认值不被顺手改掉。
 */
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { createRoot, type Root } from 'react-dom/client'
import { act, type ReactElement } from 'react'

(globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true

const { ReadmeRender } = await import('./AppDetailDialog')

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

describe('ReadmeRender maxH 覆盖（展开层取消小框上限）', () => {
  it('传 maxH="max-h-none" 时不再带 24rem 上限类', () => {
    const el = render(<ReadmeRender readme={'# 标题\n\n正文'} appKey="moo" maxH="max-h-none" plain />)
    const box = el.firstElementChild as HTMLElement
    expect(box.className).toContain('max-h-none')
    expect(box.className).not.toContain('max-h-[24rem]')
  })

  it('0.6.601：overscroll={false} 时去掉 overscroll-contain（否则吞掉外层滚动手势）', () => {
    const el = render(<ReadmeRender readme={'正文'} appKey="moo" maxH="max-h-none" overscroll={false} />)
    const box = el.firstElementChild as HTMLElement
    expect(box.className).not.toContain('overscroll-contain')
  })

  it('默认仍保留 overscroll-contain（详情页小框行为不变）', () => {
    const el = render(<ReadmeRender readme={'正文'} appKey="moo" />)
    const box = el.firstElementChild as HTMLElement
    expect(box.className).toContain('overscroll-contain')
  })

  it('不传 maxH 时仍保持详情页小框默认上限', () => {
    const el = render(<ReadmeRender readme={'正文'} appKey="moo" />)
    const box = el.firstElementChild as HTMLElement
    expect(box.className).toContain('max-h-[24rem]')
  })
})

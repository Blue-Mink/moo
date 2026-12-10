import type { CSSProperties } from 'react'

/**
 * 设置页（全屏 Dialog）在窄屏 + 键盘弹起时的内联几何。
 *
 * 0.6.598 修正：iOS 上输入控件字号提到 16px 后不再自动 zoom，系统改为
 * **滚动 layout viewport** 露出焦点框，`visualViewport.offsetTop` 会 > 0。
 * Dialog 是 position:fixed（定位基准 = layout viewport），若 top 仍写 0，
 * 整个对话框会向上漂移，底部空出一截露出后面的首页列表。
 * → clip 型分支的 top 必须用可视视口的 offsetTop。
 *
 * resize 型壳（飞牛 App adjustResize，virtualKeyboard.boundingClientRect
 * 为真）沿用 0.6.225 定稿：高度取键盘弹出前的整屏基线，布局零重排。
 */
export interface KeyboardDialogGeometry {
  narrowViewport: boolean
  kbOpen: boolean
  kbBaseH: number
  vkbRealOpen: boolean
  kbVvTop: number
  kbVvHeight: number
}

export function keyboardDialogStyle(g: KeyboardDialogGeometry): CSSProperties | undefined {
  if (!g.narrowViewport) return undefined
  if (g.kbOpen && g.kbBaseH > 240 && g.vkbRealOpen) {
    return { top: 0, height: g.kbBaseH, bottom: 'auto' }
  }
  if (g.kbVvHeight > 240) {
    return { top: g.kbVvTop, left: 0, right: 0, bottom: 'auto', height: g.kbVvHeight }
  }
  return undefined
}

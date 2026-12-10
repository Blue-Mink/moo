import { describe, it, expect } from 'vitest'
import { keyboardDialogStyle } from './keyboardGeometry'

describe('keyboardDialogStyle（0.6.598 iOS 键盘几何）', () => {
  it('桌面（非窄屏）不写内联几何', () => {
    expect(keyboardDialogStyle({
      narrowViewport: false, kbOpen: true, kbBaseH: 900, vkbRealOpen: false, kbVvTop: 0, kbVvHeight: 500,
    })).toBeUndefined()
  })

  it('iOS clip 型：top 补偿 visualViewport.offsetTop（否则整体上移露背景）', () => {
    expect(keyboardDialogStyle({
      narrowViewport: true, kbOpen: true, kbBaseH: 844, vkbRealOpen: false, kbVvTop: 200, kbVvHeight: 500,
    })).toEqual({ top: 200, left: 0, right: 0, bottom: 'auto', height: 500 })
  })

  it('resize 型（飞牛 App adjustResize）：保持键盘前整屏基线，top 恒 0', () => {
    expect(keyboardDialogStyle({
      narrowViewport: true, kbOpen: true, kbBaseH: 844, vkbRealOpen: true, kbVvTop: 0, kbVvHeight: 500,
    })).toEqual({ top: 0, height: 844, bottom: 'auto' })
  })

  it('键盘收起且无可用可视高度：不写内联几何', () => {
    expect(keyboardDialogStyle({
      narrowViewport: true, kbOpen: false, kbBaseH: 0, vkbRealOpen: false, kbVvTop: 0, kbVvHeight: 0,
    })).toBeUndefined()
  })
})

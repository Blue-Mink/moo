/**
 * 0.6.650（用户实报）：「iOS 移动端点 FPK 搜索框 / 添加应用源输入框，输入框会漂移，
 * 定位不是刚好在键盘上面」。
 *
 * 原因：iOS(WKWebView/Safari) 弹键盘时只改视觉视口 visualViewport，不重排布局；
 * 浏览器自带的「聚焦即滚动」经常滚不到位（输入框停在键盘下沿或被顶栏压住），
 * 于是看起来在漂。这里用 visualViewport 的实时高度做二次校正。
 *
 * 只在 iOS / 触屏 Mac 启用；桌面与 Android 完全不受影响（Android 由
 * viewport 的 interactive-widget=resizes-content 处理）。
 */
function isIOSLike(): boolean {
  if (typeof navigator === 'undefined') return false
  const ua = navigator.userAgent || ''
  return /iPhone|iPad|iPod/.test(ua) || ((navigator.maxTouchPoints ?? 0) > 1 && /Macintosh/.test(ua))
}

function isEditable(el: EventTarget | null): el is HTMLElement {
  if (!(el instanceof HTMLElement)) return false
  const tag = el.tagName
  return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT'
}

function nearestScroller(el: HTMLElement): HTMLElement | null {
  let p = el.parentElement
  while (p && p !== document.body) {
    const st = window.getComputedStyle(p)
    if (/(auto|scroll)/.test(st.overflowY) && p.scrollHeight > p.clientHeight + 1) return p
    p = p.parentElement
  }
  return null
}

export function installIOSKeyboardAssist(): void {
  if (typeof window === 'undefined' || !isIOSLike()) return
  const vv = window.visualViewport
  if (!vv) return
  const PAD = 14

  const adjust = (el: HTMLElement) => {
    try {
      const vvTop = vv.offsetTop
      const vvBottom = vvTop + vv.height
      const r = el.getBoundingClientRect()
      let delta = 0
      if (r.bottom > vvBottom - PAD) delta = r.bottom - (vvBottom - PAD)
      else if (r.top < vvTop + PAD) delta = r.top - (vvTop + PAD)
      if (Math.abs(delta) < 2) return
      const box = nearestScroller(el)
      if (box) box.scrollBy({ top: delta, behavior: 'smooth' })
      else window.scrollBy({ top: delta, behavior: 'smooth' })
    } catch {
      /* 校正失败不影响输入 */
    }
  }

  document.addEventListener(
    'focusin',
    (e) => {
      const t = e.target
      if (!isEditable(t)) return
      // 键盘弹出动画期间布局还在变，两次校正覆盖「刚弹」和「弹完」
      window.setTimeout(() => adjust(t), 300)
      window.setTimeout(() => adjust(t), 650)
    },
    true,
  )

  const onViewportChange = () => {
    const t = document.activeElement
    if (isEditable(t)) adjust(t)
  }
  vv.addEventListener('resize', onViewportChange)
  vv.addEventListener('scroll', onViewportChange)
}

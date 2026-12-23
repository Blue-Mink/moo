import { useEffect, type RefObject } from 'react'

export interface ScrollScrubberProps {
  /** 设置页内部滚动容器（flex-1 overflow-y-auto） */
  scrollerRef: RefObject<HTMLElement | null>
  /** 列表行选择器（例如 [data-source-id]） */
  itemSelector: string
  /** 行上的标签属性（例如 data-source-label） */
  labelAttribute: string
  /** 距滚动容器右边缘的内缩（px） */
  insetRight?: number
  /** 刻度上限；超过则不画刻度（保留滑块/气泡） */
  maxTicks?: number
  /** 激活期间挂到滚动容器上的类（隐藏原生滚动条滑块，gutter 不动） */
  hideScrollbarClass?: string
  /** 轨道上下边界是否裁到首/末条目范围（应用源列表=true；展开阅读层=false） */
  clipToItems?: boolean
  /** 是否要求条目首末跨度本身超过一屏（应用源列表=true；标题/版本条目可=false） */
  requireListOverflow?: boolean
  /** 浮层层级（详情展开 Sheet z-[90] 需高于它、低于灯箱 z-[100]） */
  zIndex?: number
  /**
   * 气泡名称取哪个位置的条目：
   * - center：气泡中心屏幕高度（应用源行列表，行短且视觉就在气泡旁）
   * - section：气泡中心所在章节块（README 标题章节 / 更新日志版本块，按章节语义定位）
   */
  labelMode?: 'center' | 'section'
}

interface ScrubberItem {
  el: HTMLElement
  label: string
  top?: number
  height?: number
}

const clamp = (v: number, lo: number, hi: number) => (v < lo ? lo : v > hi ? hi : v)

/**
 * 右侧固定 Scroll Scrubber：轨道 + 刻度 + 可拖滑块 + 名称气泡。
 *
 * 与 moo-dev 相册版的关键差别（用户 2026-12-22 明确要求）：
 * **不监听 window scroll 重新贴列表**；仅按滚动容器的视口矩形把 rail 固定在
 * 当前可见区域（position: fixed），页面/内部列表滚动时轨道与滑块大小不动，
 * 只有滑块位置和气泡文字变化。
 */
export default function ScrollScrubber({
  scrollerRef,
  itemSelector,
  labelAttribute,
  insetRight = 2,
  maxTicks = 260,
  hideScrollbarClass = 'moo-scrubber-scroller',
  clipToItems = true,
  requireListOverflow = true,
  zIndex = 50,
  labelMode = 'center',
}: ScrollScrubberProps) {
  useEffect(() => {
    const root = scrollerRef.current
    if (!root) return
    const scroller: HTMLElement = root

    const rail = document.createElement('div')
    rail.className = 'moo-scrubber'
    rail.style.zIndex = String(zIndex)
    rail.setAttribute('aria-hidden', 'true')
    rail.innerHTML =
      '<div class="moo-scrubber-track">' +
      '<div class="moo-scrubber-ticks"></div>' +
      '<div class="moo-scrubber-thumb"></div>' +
      '</div>' +
      '<div class="moo-scrubber-bubble"></div>'
    document.body.appendChild(rail)

    const ticksEl = rail.querySelector<HTMLElement>('.moo-scrubber-ticks')
    const thumbEl = rail.querySelector<HTMLElement>('.moo-scrubber-thumb')
    const bubbleEl = rail.querySelector<HTMLElement>('.moo-scrubber-bubble')
    if (!ticksEl || !thumbEl || !bubbleEl) {
      rail.remove()
      return
    }
    const ticks: HTMLElement = ticksEl
    const thumb: HTMLElement = thumbEl
    const bubble: HTMLElement = bubbleEl

    const ac = new AbortController()
    const opt = { signal: ac.signal }
    const prevScrollBehavior = scroller.style.scrollBehavior
    let items: ScrubberItem[] = []
    let dragging = false
    let dragMode: 'absolute' | 'relative' = 'absolute'
    let startY = 0
    let startRatio = 0
    let moved = false
    let moveRaf = 0
    let pendingY: number | null = null
    let updateRaf = 0
    let updateQueued = false
    let hideTimer = 0
    let lastKey = ''
    let railH = 0
    let thumbH = 24
    let listHeight = 0
    let tickRatios: number[] = []

    const readItems = (): ScrubberItem[] =>
      Array.from(scroller.querySelectorAll<HTMLElement>(itemSelector))
        .map((el) => {
          const raw = (el.getAttribute(labelAttribute) || el.textContent || '').replace(/\s+/g, ' ').trim()
          return { el, label: raw.length > 64 ? raw.slice(0, 64) + '…' : raw }
        })
        .filter((it) => !!it.label)

    const hasOverflow = () =>
      items.length > 0 &&
      scroller.scrollHeight > scroller.clientHeight + 8 &&
      (!requireListOverflow || listHeight > scroller.clientHeight)
    const maxScroll = () => Math.max(0, scroller.scrollHeight - scroller.clientHeight)

    function show() {
      if (hasOverflow()) rail.classList.add('is-visible')
    }
    function hideSoon(ms: number) {
      window.clearTimeout(hideTimer)
      if (dragging) return
      hideTimer = window.setTimeout(() => {
        if (!dragging) rail.classList.remove('is-visible')
      }, ms)
    }
    function clearRail() {
      rail.classList.remove('is-ready', 'is-visible', 'is-dragging')
      scroller.classList.remove(hideScrollbarClass)
      // 不在这里清刻度：展开动画期间 place() 可能短暂隐藏轨道，但 sig 未变；
      // 若把刻度删掉，动画结束后 place() 恢复时不会再跑 renderTicks → 轨道没刻度。
      railH = 0
    }
    /** 固定到滚动容器的当前视口矩形；窗口滚动时不重算、不跟随移动 */
    function place() {
      if (!hasOverflow()) {
        clearRail()
        return false
      }
      // 拖动期间冻结轨道几何，保证滑块/气泡中心始终精确跟随指针；松手后再贴合列表可见区。
      if (dragging && railH > 0) return true
      const sr = scroller.getBoundingClientRect()
      let top = Math.max(4, sr.top + 4)
      let bottom = Math.min(window.innerHeight - 6, sr.bottom - 4)
      // 应用源列表要裁到源行范围（避免从页头/搜索框顶部开始）；展开阅读层则铺满内容区。
      if (clipToItems && items.length) {
        const first = items[0]
        const last = items[items.length - 1]
        const st = scroller.scrollTop
        const firstViewport = sr.top + (first.top || 0) - st
        const lastViewport = sr.top + (last.top || 0) + (last.height || 0) - st
        top = Math.max(top, firstViewport)
        bottom = Math.min(bottom, lastViewport)
      }
      if (bottom - top < 40) {
        clearRail()
        return false
      }
      railH = bottom - top
      rail.style.top = top + 'px'
      rail.style.height = railH + 'px'
      rail.style.right = Math.max(1, window.innerWidth - sr.right + insetRight) + 'px'
      rail.classList.add('is-ready')
      scroller.classList.add(hideScrollbarClass)
      return true
    }

    function measure() {
      const sr = scroller.getBoundingClientRect()
      items.forEach((it) => {
        const r = it.el.getBoundingClientRect()
        it.top = r.top - sr.top + scroller.scrollTop
        it.height = r.height
      })
      items.sort((a, b) => (a.top || 0) - (b.top || 0))
      if (!items.length) {
        listHeight = 0
      } else {
        const first = items[0]
        const last = items[items.length - 1]
        listHeight = (last.top || 0) + (last.height || 0) - (first.top || 0)
      }
    }
    function positionTicks() {
      if (!ticks.children.length) return
      if (railH <= 0) return
      // 刻度也要按「滑块中心」行程定位：滑块中心 = thumbH/2 + ratio*(railH - thumbH)。
      // 原先把刻度画在 ratio*railH，和中心行程相差最多 thumbH/2（长内容可达数百 px）。
      const h = clamp(railH * scroller.clientHeight / Math.max(scroller.scrollHeight, 1), 30, railH)
      const travel = Math.max(0, railH - h)
      for (let i = 0; i < ticks.children.length; i++) {
        const t = ticks.children[i] as HTMLElement
        const ratio = tickRatios[i] || 0
        t.style.top = (h / 2 + ratio * travel).toFixed(1) + 'px'
      }
    }
    function renderTicks() {
      while (ticks.firstChild) ticks.removeChild(ticks.firstChild)
      tickRatios = []
      if (!items.length || items.length > maxTicks) return
      const max = Math.max(maxScroll(), 1)
      items.forEach((it) => {
        const ratio = clamp((it.top || 0) / max, 0, 1)
        tickRatios.push(ratio)
        const t = document.createElement('span')
        t.className = 'moo-scrubber-tick'
        t.style.top = (ratio * 100).toFixed(2) + '%'
        ticks.appendChild(t)
      })
      positionTicks()
    }
    function labelAtViewportY(y: number) {
      if (!items.length) return ''
      const sr = scroller.getBoundingClientRect()
      const pos = scroller.scrollTop + (y - sr.top)
      if (labelMode === 'section') {
        // README 标题/更新日志版本是「从自己开始直到下一条」的章节块：
        // 取气泡中心屏幕位置所在章节（最后一条 top <= pos），落到间隙保持上一条；
        // 不能按最近标题几何距离取，否则会提前显示下一标题。
        let cur = items[0]
        for (let i = 0; i < items.length; i++) {
          if ((items[i].top || 0) <= pos) cur = items[i]
          else break
        }
        return cur.label || ''
      }
      // 应用源行列表：取气泡中心所在屏幕高度对应的行（气泡贴着哪一行就显示哪一行）。
      let best = items[0]
      let bestDist = Number.POSITIVE_INFINITY
      for (let i = 0; i < items.length; i++) {
        const it = items[i]
        const top = it.top || 0
        const bottom = top + (it.height || 0)
        if (pos >= top && pos <= bottom) return it.label || ''
        const dist = pos < top ? top - pos : pos - bottom
        if (dist < bestDist) {
          bestDist = dist
          best = it
        }
      }
      return best.label || ''
    }
    function sync() {
      const max = maxScroll()
      const ratio = max > 0 ? clamp(scroller.scrollTop / max, 0, 1) : 0
      const railTop = parseFloat(rail.style.top || '0') || 0
      let bubbleCenterRel = 0
      if (railH > 0) {
        thumbH = clamp(railH * scroller.clientHeight / Math.max(scroller.scrollHeight, 1), 30, railH)
        const y = ratio * (railH - thumbH)
        thumb.style.height = Math.round(thumbH) + 'px'
        thumb.style.transform = 'translate3d(0,' + y.toFixed(1) + 'px,0)'
        positionTicks()
        // 气泡中心对齐滑块中心；只在贴近浏览器视口上下沿时才让位，避免被裁掉。
        const centerAbs = railTop + y + thumbH / 2
        bubbleCenterRel = clamp(centerAbs, 16, Math.max(16, window.innerHeight - 16)) - railTop
        bubble.style.top = bubbleCenterRel.toFixed(1) + 'px'
      }
      const lab = labelAtViewportY(railTop + bubbleCenterRel)
      if (lab) bubble.textContent = lab
    }
    function updateGeometry() {
      if (dragging) return false
      const sig = scroller.clientWidth + 'x' + scroller.clientHeight + ':' +
        scroller.scrollHeight + ':' + items.length
      if (sig !== lastKey) {
        lastKey = sig
        measure()
        renderTicks()
      }
      if (!place()) return false
      sync()
      return true
    }
    function queueUpdate() {
      if (updateQueued) return
      updateQueued = true
      updateRaf = window.requestAnimationFrame(() => {
        updateQueued = false
        updateRaf = 0
        updateGeometry()
      })
    }
    function refresh() {
      items = readItems()
      lastKey = ''
      measure()
      if (!hasOverflow()) {
        clearRail()
        return
      }
      queueUpdate()
    }

    function onScroll() {
      if (!hasOverflow()) return
      queueUpdate()
      show()
      hideSoon(1100)
    }
    function applyY(clientY: number) {
      const r = rail.getBoundingClientRect()
      if (r.height <= 0) return
      // 让滑块中心（以及气泡）精确落在指针下，而不是按轨道顶部比例偏移。
      const h = Math.min(thumbH, r.height)
      const travel = Math.max(1, r.height - h)
      const center = clamp(clientY - r.top, h / 2, r.height - h / 2)
      const t = clamp((center - h / 2) / travel, 0, 1)
      scroller.style.scrollBehavior = 'auto'
      scroller.scrollTop = t * maxScroll()
      sync()
      show()
    }
    function applyRelative(clientY: number) {
      const r = rail.getBoundingClientRect()
      if (r.height <= 0) return
      const h = Math.min(thumbH, r.height)
      const travel = Math.max(1, r.height - h)
      const ratio = clamp(startRatio + (clientY - startY) / travel, 0, 1)
      scroller.style.scrollBehavior = 'auto'
      scroller.scrollTop = ratio * maxScroll()
      sync()
      show()
    }
    function queueMove(clientY: number) {
      pendingY = clientY
      if (moveRaf) return
      moveRaf = window.requestAnimationFrame(() => {
        moveRaf = 0
        if (pendingY === null) return
        const y = pendingY
        pendingY = null
        if (dragging) {
          if (dragMode === 'relative') applyRelative(y)
          else applyY(y)
        }
      })
    }
    function endDrag(e?: PointerEvent) {
      if (!dragging) return
      if (pendingY !== null) {
        const y = pendingY
        pendingY = null
        if (dragMode === 'relative') applyRelative(y)
        else applyY(y)
      }
      if (moveRaf) {
        window.cancelAnimationFrame(moveRaf)
        moveRaf = 0
      }
      dragging = false
      rail.classList.remove('is-dragging')
      queueUpdate()
      try {
        if (e && rail.hasPointerCapture && rail.hasPointerCapture(e.pointerId)) {
          rail.releasePointerCapture(e.pointerId)
        }
      } catch { /* ignore */ }
      scroller.style.scrollBehavior = prevScrollBehavior
      hideSoon(moved ? 900 : 3600)
    }

    rail.addEventListener('pointerdown', (e) => {
      if (!hasOverflow()) return
      const target = e.target as Element | null
      if (target && typeof target.closest === 'function' && target.closest('.moo-scrubber-bubble')) return
      window.clearTimeout(hideTimer)
      dragging = true
      dragMode = 'absolute'
      startY = e.clientY
      moved = false
      try { rail.setPointerCapture(e.pointerId) } catch { /* ignore */ }
      rail.classList.add('is-dragging')
      show()
      scroller.style.scrollBehavior = 'auto'
      applyY(e.clientY)
      e.preventDefault()
      e.stopPropagation()
    }, opt)
    bubble.addEventListener('pointerdown', (e) => {
      if (!hasOverflow()) return
      window.clearTimeout(hideTimer)
      const max = maxScroll()
      dragging = true
      dragMode = 'relative'
      moved = false
      startY = e.clientY
      startRatio = max > 0 ? clamp(scroller.scrollTop / max, 0, 1) : 0
      try { rail.setPointerCapture(e.pointerId) } catch { /* ignore */ }
      rail.classList.add('is-dragging')
      show()
      scroller.style.scrollBehavior = 'auto'
      e.preventDefault()
      e.stopPropagation()
    }, opt)
    rail.addEventListener('pointermove', (e) => {
      if (!dragging) return
      if (Math.abs(e.clientY - startY) > 2) moved = true
      queueMove(e.clientY)
      e.preventDefault()
    }, opt)
    rail.addEventListener('pointerup', (e) => endDrag(e), opt)
    rail.addEventListener('pointercancel', (e) => endDrag(e), opt)
    rail.addEventListener('pointerenter', () => {
      if (!hasOverflow()) return
      window.clearTimeout(hideTimer)
      show()
    }, opt)
    rail.addEventListener('pointerleave', () => { if (!dragging) hideSoon(700) }, opt)
    bubble.addEventListener('pointerenter', () => {
      if (!hasOverflow()) return
      window.clearTimeout(hideTimer)
      show()
    }, opt)
    bubble.addEventListener('pointerleave', () => { if (!dragging) hideSoon(700) }, opt)
    scroller.addEventListener('scroll', onScroll, { passive: true, signal: ac.signal })
    // README 图片加载/Sheet 上滑动画都会改变滚动容器视口位置或内容高度（ResizeObserver 只盯尺寸）
    scroller.addEventListener('load', queueUpdate, { capture: true, passive: true, signal: ac.signal })
    document.addEventListener('animationend', queueUpdate, { capture: true, signal: ac.signal })
    document.addEventListener('transitionend', queueUpdate, { capture: true, signal: ac.signal })
    window.addEventListener('resize', queueUpdate, opt)

    const mo = typeof MutationObserver !== 'undefined' ? new MutationObserver(() => refresh()) : null
    mo?.observe(scroller, { childList: true, subtree: true, characterData: true })
    const ro = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(() => queueUpdate()) : null
    ro?.observe(scroller)

    refresh()

    return () => {
      ac.abort()
      if (updateRaf) window.cancelAnimationFrame(updateRaf)
      if (moveRaf) window.cancelAnimationFrame(moveRaf)
      window.clearTimeout(hideTimer)
      mo?.disconnect()
      ro?.disconnect()
      scroller.style.scrollBehavior = prevScrollBehavior
      scroller.classList.remove(hideScrollbarClass)
      rail.remove()
    }
  }, [scrollerRef, itemSelector, labelAttribute, insetRight, maxTicks, hideScrollbarClass, clipToItems, requireListOverflow, zIndex, labelMode])

  return null
}

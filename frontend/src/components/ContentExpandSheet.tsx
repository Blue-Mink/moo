import * as React from 'react'
import { Maximize2, Minimize2 } from 'lucide-react'

import { Sheet, SheetContent, SheetTitle } from '@/components/ui/sheet'
import ScrollScrubber from './ScrollScrubber'
import { cn } from '@/lib/utils'

/**
 * 0.6.599（用户令）：详情页 README / 更新日志小框左上角的「展开」按钮。
 * 视觉 = 四角外扩图标；按钮压在小框左上角（框体滚动时位置不变）。
 */
export const ExpandButton: React.FC<{
  label: string
  onClick: () => void
  className?: string
  /** 0.6.655（用户实报）：展开态要变成「两个斜箭头相对（收起）」并可点击收起，
   *  不能让按钮一直显示外扩图标。 */
  expanded?: boolean
  collapseLabel?: string
}> = ({ label, onClick, className, expanded = false, collapseLabel = '收起' }) => (
  <button
    type="button"
    aria-label={expanded ? collapseLabel : label}
    title={expanded ? collapseLabel : label}
    aria-expanded={expanded}
    onClick={onClick}
    className={cn(
      'absolute left-1.5 top-1.5 z-10 flex h-7 w-7 items-center justify-center rounded-md',
      'border border-border/60 bg-background/90 text-muted-foreground shadow-sm backdrop-blur',
      'transition-colors hover:text-foreground active:scale-95',
      'focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring',
      className,
    )}
  >
    {expanded ? <Minimize2 className="h-3.5 w-3.5" /> : <Maximize2 className="h-3.5 w-3.5" />}
  </button>
)

/**
 * 0.6.599：内容「从底部展开」的全屏阅读层（双端统一，桌面同样从底部升起）。
 *
 * 为什么不用普通 Dialog：详情页本身是 Radix Dialog，这里复用 Sheet
 * （同为 Radix Dialog primitive，自带层叠/DismissableLayer 计数），
 * 关闭本层不会带走详情页；z-[90] 高于详情（z-50）、低于预览灯箱（z-[100]）。
 * p-0 + 自绘标题栏：让长文只保留一层滚动条（Sheet 内容区），避免双滚动。
 * 0.6.600（用户实报「只显示半屏、底下一半空白」）：高度必须是 max-h 而非固定 h——
 * 固定 92dvh 时短内容（更新日志几条）下面整块留白；改用 max-h 后由内容撑高、
 * 超过上限才封顶并由内容区滚动。
 */
export interface ExpandScrubberConfig {
  /** 阅读层内的条目选择器（例如 README 标题 / 更新日志版本条目） */
  itemSelector: string
  /** 条目上的标签属性；缺省时回退到条目的纯文本 */
  labelAttribute?: string
  maxTicks?: number
}

export const ContentExpandSheet: React.FC<{
  open: boolean
  onOpenChange: (open: boolean) => void
  title: string
  children: React.ReactNode
  /** 0.6.601：挂载容器（详情页 DialogContent）。不传则挂 body——那种情况下
   *  外层详情 Dialog 的滚动锁会拦掉 wheel/touchmove，滑动条拖不动。 */
  container?: HTMLElement | null
  /** 可选：为展开阅读层启用右侧 Scroll Scrubber（README / 更新日志） */
  scrubber?: ExpandScrubberConfig
}> = ({ open, onOpenChange, title, children, container, scrubber }) => {
  const scrollerRef = React.useRef<HTMLDivElement>(null)
  return (
  <Sheet open={open} onOpenChange={onOpenChange}>
    <SheetContent
      side="bottom"
      container={container}
      overlay={false}
      className={cn(
        // 0.6.601：外层详情 Dialog 开着 react-remove-scroll，挂在 body 上的浮层
        // 收不到滚动（wheel/touchmove 被全局 preventDefault）→ 滑动条拖不动。
        // 挂到 DialogContent 里（container 传入）+ 用 absolute 定位，即可正常滚动。
        // 0.6.602：底部 Sheet 变体自带 border-t（浅灰 1px），在展开层顶部会显示成一条
        // 「白色线框」→ 用 border-0 覆盖（cn/twMerge 会吃掉 border-t）。
        // 0.6.603：百分比上限（相对详情对话框=可视区）而非 dvh/vh——iOS 地址栏收放时
        // dvh 会变，展开层高度跟着跳，表现为「展开时闪一下」。
        'absolute inset-x-0 bottom-0 z-[90] flex max-h-[92%] flex-col gap-0 border-0 p-0 outline-none',
        // 0.6.604（用户实报「展开的卡片颜色和主卡片不一样」）：Sheet 变体自带
        // bg-background（浅色 #e2e2e9），而详情主卡片是 bg-card/95（近白 #fcfcfd），
        // 展开层因此比卡片明显发灰。这里按断点对齐主卡片底色：移动端 = 卡片同款
        // bg-card/95；桌面端 = 详情对话框同款玻璃底（bg-background/70 + blur-2xl）。
        'bg-card/95 sm:bg-background/70 sm:backdrop-blur-2xl',
        'sm:mx-auto sm:max-h-[85%] sm:max-w-3xl sm:rounded-t-2xl',
      )}
    >
      <div className="flex shrink-0 items-center gap-2 border-b border-border/60 px-4 py-3 pr-12">
        {/* 0.6.655（用户实报）：展开层左上角此前是静态外扩图标，看着仍像「展开」；
            改为可点的「收起」按钮（两个斜箭头相对），点一下即关层。 */}
        <button
          type="button"
          aria-label="收起"
          title="收起"
          onClick={() => onOpenChange(false)}
          className="flex h-7 w-7 shrink-0 items-center justify-center rounded-md text-muted-foreground transition-colors hover:text-foreground focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring active:scale-95"
        >
          <Minimize2 className="h-4 w-4" />
        </button>
        <SheetTitle className="truncate text-sm font-medium">{title}</SheetTitle>
      </div>
      <div ref={scrollerRef} className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-4 pb-[max(0.75rem,env(safe-area-inset-bottom))] pt-3">
        {children}
      </div>
      {open && scrubber && (
        <ScrollScrubber
          scrollerRef={scrollerRef}
          itemSelector={scrubber.itemSelector}
          labelAttribute={scrubber.labelAttribute || 'data-scrub-label'}
          maxTicks={scrubber.maxTicks ?? 160}
          clipToItems={false}
          requireListOverflow={false}
          zIndex={95}
          labelMode="section"
        />
      )}
    </SheetContent>
  </Sheet>
  )
}

import React, { useCallback, useEffect, useId, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { MoreHorizontal } from 'lucide-react';
import { cn } from '@/lib/utils';
import { moreMenuLayout } from '@/lib/moreMenuLayout';

/* 0.6.582：版本号宽度实测（11px 等宽近似）。canvas 拿不到时退回「6.6px/字符」估算。 */
let hintMeasureCtx: CanvasRenderingContext2D | null | undefined;
function measureHintWidth(text: string): number {
  if (hintMeasureCtx === undefined) {
    try { hintMeasureCtx = document.createElement('canvas').getContext('2d'); } catch { hintMeasureCtx = null; }
  }
  if (!hintMeasureCtx) return text.length * 6.6;
  hintMeasureCtx.font = '11px ui-monospace, SFMono-Regular, Menlo, Consolas, monospace';
  return hintMeasureCtx.measureText(text).width;
}

/* ── 0.6.360（用户定稿）：通用「⋯ 更多操作」钮 + 菜单 ─────────────────────
   用户要求（网页端）：①按钮不要外面的白色圆框（裸图标）②弹窗以按钮为中心
   居中展开（此前右缘对齐按钮，观感偏左）③选项文字居中对齐。
   同一个组件两处复用：
   - 详情页头部（portal=false）：菜单 absolute 挂按钮包裹层，CSS 居中
     （left-1/2 + -translate-x-1/2）。**不能 portal**：挂到 body 会被 Radix
     Dialog 判为「外部交互」直接关掉详情页。
   - 列表卡（portal=true）：卡片 overflow-hidden 会裁掉菜单，必须 portal 到
     body 用 fixed 定位（位置由按钮矩形现算，居中并夹在视口内）。 */

export interface MoreMenuItem {
  key: string;
  icon: React.ReactNode;
  label: string;
  hint?: string;
  onClick: () => void;
  danger?: boolean;
  disabled?: boolean;
}

interface Props {
  items: MoreMenuItem[];
  /** 分隔线之下的危险项（卸载） */
  dangerItems?: MoreMenuItem[];
  portal?: boolean;
  className?: string;
  ariaLabel?: string;
  /** 按钮右上角小蓝点（后台下载进行中提示） */
  dot?: boolean;
  menuWidth?: number;
  onOpenChange?: (open: boolean) => void;
}

const MoreMenuButton: React.FC<Props> = ({
  items, dangerItems = [], portal = false, className, ariaLabel = '更多操作',
  /* 0.6.361（用户定稿）：「弹窗不要这么宽」——168 → 132（最长项「取消忽略更新」
     6 字 + 图标 + 内边距实测 ≈ 122） */
  dot = false, menuWidth = 132, onOpenChange,
}) => {
  const [open, setOpen] = useState(false);
  const [pos, setPos] = useState<{ left: number; top: number } | null>(null);
  /* 0.6.367（用户令）：非 portal（详情页头部）菜单的横向修正量——默认以按钮
     居中展开；右侧卡片内余量不足时整体左移到卡片右内边距处（「靠左显示」），
     总之不溢出卡片区域。 */
  const [dx, setDx] = useState(0);
  /* 0.6.536（用户令）：危险项（卸载）不再弹 AlertDialog，改为与设置页删除一致的
     「点一次变红 → 再点一次才执行」二次确认。默认与其他菜单项同色。 */
  const [confirmKey, setConfirmKey] = useState<string | null>(null);
  const confirmTimer = useRef<number | null>(null);
  const wrapRef = useRef<HTMLDivElement | null>(null);
  const btnRef = useRef<HTMLButtonElement | null>(null);
  const menuId = useId();
  /* 0.6.581（用户实报详情页「更新」项被版本号压住）：带 hint（版本提示）的菜单项
     按 132px 排不下 —— 图标 + 「更新」+ vX.Y.Z 需要约 155px。这里统一抬到 168，
     再由行内 min-w-0/truncate 兜底，绝不互相覆盖。 */
  /* 0.6.582（用户追问「特别长的版本号怎么办」）：按最长版本号**实测**算宽——
     短版本按内容加宽（下限 168）；长到 260px 还放不下时不再截断，改成两行
     （上行「更新」，下行完整版本号，可断词换行），信息不丢、菜单不无限变宽。 */
  const layout = moreMenuLayout([...items, ...dangerItems].map((i) => i.hint), measureHintWidth, menuWidth);
  const width = layout.width;

  const resetConfirm = useCallback(() => {
    if (confirmTimer.current !== null) {
      window.clearTimeout(confirmTimer.current);
      confirmTimer.current = null;
    }
    setConfirmKey(null);
  }, []);

  useEffect(() => { onOpenChange?.(open); }, [open]); // eslint-disable-line react-hooks/exhaustive-deps

  // 点外部关闭：portal 菜单在 body 上（DOM 已离开 wrapRef），按 id 一并判定
  useEffect(() => {
    if (!open) return;
    const onDown = (e: Event) => {
      const t = e.target as Node;
      if (wrapRef.current?.contains(t)) return;
      if (document.getElementById(menuId)?.contains(t)) return;
      resetConfirm();
      setOpen(false);
    };
    document.addEventListener('pointerdown', onDown, true);
    return () => document.removeEventListener('pointerdown', onDown, true);
  }, [open, menuId, resetConfirm]);

  const toggle = () => {
    if (open) { resetConfirm(); setOpen(false); return; }
    if (portal && btnRef.current) {
      const r = btnRef.current.getBoundingClientRect();
      const rows = items.length + dangerItems.length;
      const h = rows * 34 + 8 + (items.length && dangerItems.length ? 9 : 0);
      const left = Math.max(8, Math.min(r.left + r.width / 2 - width / 2, window.innerWidth - width - 8));
      const top = Math.max(8, Math.min(r.bottom + 8, window.innerHeight - h - 8));
      setPos({ left, top });
    } else if (!portal && btnRef.current) {
      /* 0.6.367（用户令）：「有些会溢出卡片外」——右侧位置够就以按钮居中展开，
         右侧卡片内不够就整体左移（靠左显示），总之不越出卡片（详情对话框）
         内边距。以前纯居中在手机端 ⋯ 贴卡片右缘时右溢 ~40px 被 overflow-hidden 裁掉。 */
      const r = btnRef.current.getBoundingClientRect();
      const box = btnRef.current.closest('[role="dialog"]') as HTMLElement | null;
      const br = box ? box.getBoundingClientRect() : null;
      /* 12 = 详情页内容卡相对 dialog 的内缩（手机端列容器 px-3 / 极光面板 m-3），
         按 12 夹取后菜单右缘正好贴卡片内边而不是贴屏幕边。 */
      const pad = 12;
      const minLeft = (br ? br.left : 0) + pad;
      const maxLeft = (br ? br.right : window.innerWidth) - width - pad;
      const centered = r.left + r.width / 2 - width / 2;
      const left = maxLeft < minLeft ? minLeft : Math.min(Math.max(centered, minLeft), maxLeft);
      setDx(Math.round(left - centered));
    }
    setOpen(true);
  };

  const row = (it: MoreMenuItem) => {
    const armed = !!it.danger && confirmKey === it.key;
    /* 0.6.582：这张菜单里有放不下的超长版本号 → 该项两行显示（全菜单统一口径） */
    const stack = layout.stackHint && !!it.hint;
    return (
    <button
      key={it.key}
      type="button"
      role="menuitem"
      disabled={it.disabled}
      aria-label={armed ? `确认${it.label}` : undefined}
      title={armed ? `再点一次确认${it.label}（3 秒内有效）` : undefined}
      onClick={() => {
        if (it.disabled) return;
        if (it.danger) {
          // 第一下只变红，第二下才执行；3 秒无操作自动复位
          if (!armed) {
            if (confirmTimer.current !== null) window.clearTimeout(confirmTimer.current);
            setConfirmKey(it.key);
            confirmTimer.current = window.setTimeout(() => {
              confirmTimer.current = null;
              setConfirmKey(null);
            }, 3000);
            return;
          }
          resetConfirm();
          setOpen(false);
          it.onClick();
          return;
        }
        resetConfirm();
        setOpen(false);
        it.onClick();
      }}
      className={cn(
        // 0.6.360（用户定稿）：选项文字居中对齐（图标 + 文案作为一组居中）
        // 0.6.581（用户实报「详情页更新项被重叠覆盖」）：0.6.360 的
        // justify-center + whitespace-nowrap + 132px 窄菜单，遇到「更新 +
        // v1.4.1-beta.1」这种带版本提示的项时，label（flex 子项无 min-w-0）
        // 不肯收缩 → 文字溢出压到版本提示上（截图上像「更」被版本覆盖）。
        // 修法：行内 overflow-hidden + label min-w-0 可截断 + 有 hint 时加宽菜单。
        'flex w-full items-center justify-center gap-1.5 overflow-hidden rounded-lg px-2 py-2 text-center text-[13px] hover:bg-muted disabled:opacity-50',
        // 0.6.582：超长版本号 → 上行图标+标签、下行完整版本号（两行；不再省略丢信息）
        stack ? 'flex-col gap-0.5' : 'whitespace-nowrap',
        // 0.6.536：危险项默认与其他项同色，确认态才变红
        armed ? 'bg-red-500/15 text-red-500 hover:bg-red-500/20' : 'text-foreground',
      )}
    >
      <span className={cn('flex items-center gap-1.5', stack ? 'max-w-full justify-center' : 'min-w-0')}>
        <span className="shrink-0 opacity-80">{it.icon}</span>
        {/* 0.6.581：min-w-0 才能让 flex 子项真正收缩并省略，否则溢出压住版本提示 */}
        <span className="min-w-0 truncate">{armed ? `确认${it.label}` : it.label}</span>
      </span>
      {it.hint && (stack ? (
        /* 0.6.582：特别长的版本号完整显示（可断词换行，灰色小字第二行） */
        <span className="max-w-full break-all text-center text-[10.5px] leading-tight text-muted-foreground">
          {it.hint}
        </span>
      ) : (
        /* 0.6.582：宽度已按实测算过，这里不再用 52% 硬性截半（否则中等长度版本会被
           提前省略）；只保留 max-w-full + truncate 作为「测量偏差/超长」的最后兜底。 */
        <span className="max-w-full shrink-0 truncate text-[11px] tabular-nums text-muted-foreground">
          {it.hint}
        </span>
      ))}
    </button>
    );
  };

  const body = (
    <div
      id={menuId}
      role="menu"
      style={portal
        ? { left: pos?.left ?? -9999, top: pos?.top ?? -9999, width }
        /* 0.6.366（用户实报「弹窗位置在安装/打开按钮下面」）：0.6.365 加的视口夹取
           在手机端把 innerWidth 读小，菜单被误左移半个菜单宽 → 整块跑到左边按钮下方。
           0.6.367：改为「以按钮居中为基准 + 按卡片（dialog）内边界算修正量 dx」，
           dx=0 时就是 0.6.360 定稿的纯居中；只有会溢出卡片时才左移。
           ⚠️ Tailwind v4 的 -translate-x-1/2 编译成 CSS `translate` 属性（不是
           transform）→ 这里必须覆盖 `translate`；若写 transform 会与类叠加，
           再左移半个菜单宽（实测菜单右缘跑到按钮中心）。 */
        : { width, translate: `calc(-50% + ${dx}px)` }}
      className={cn(
        'z-[80] rounded-xl border border-border bg-popover p-1 shadow-lg',
        portal
          ? 'fixed'
          // 详情页头部：以按钮为中心展开（不再右缘对齐）
          : 'absolute left-1/2 top-[calc(100%+8px)] -translate-x-1/2',
      )}
    >
      {items.map(row)}
      {items.length > 0 && dangerItems.length > 0 && (
        <div aria-hidden className="my-1 h-px bg-border/70" />
      )}
      {dangerItems.map(row)}
    </div>
  );

  return (
    <div ref={wrapRef} className={cn('relative shrink-0', portal ? 'inline-flex' : '')}>
      <button
        ref={btnRef}
        type="button"
        onClick={toggle}
        aria-label={ariaLabel}
        aria-haspopup="menu"
        aria-expanded={open}
        title={ariaLabel}
        className={cn(
          // 0.6.360（用户定稿）：去掉外部白色圆框（原 bg-card/55 + border + blur）
          'relative inline-flex items-center justify-center rounded-full text-muted-foreground transition-colors hover:bg-card/70 hover:text-foreground focus:outline-none focus-visible:outline-none',
          open && 'bg-card/70 text-foreground',
          className,
        )}
      >
        <MoreHorizontal className="h-[18px] w-[18px]" />
        {dot && (
          <span aria-hidden className="absolute right-0.5 top-0.5 h-1.5 w-1.5 animate-pulse rounded-full bg-primary" />
        )}
      </button>
      {open && (portal ? createPortal(body, document.body) : body)}
    </div>
  );
};

export default MoreMenuButton;

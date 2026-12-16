import React from 'react';
import type { AppInfo, AppOperation } from '../api/client';
import { Loader2, Play } from 'lucide-react';
import MoreMenuButton from './MoreMenu';
import { useAppMoreMenu } from '@/lib/useAppMoreMenu';

/* ── 0.6.365（用户令）：移动端行列表右侧动作列 ─────────────────────────
   主操作在上、⋯ 在下；无主操作时 ⋯ 顶到主操作位（与桌面卡面同规则）。
   0.6.675（用户令）：收藏图标移入左侧 appname 下方、紧跟安装状态，
   本列只保留主操作 + ⋯ 两槽；两钮仍 shrink-0，hit-40 各 40px。
   0.6.676（用户令）：两槽间距 14 → 12px（gap-3），视觉间距 19 → 17px，
   中心距 40px ⇒ 两个 40px 热区恰好相邻、仍不重叠。 */

interface Props {
  app: AppInfo;
  operation?: AppOperation;
  isInstalled: boolean;
  canUpdate: boolean;
  /** P1-4 已下架：未装 → 主操作位换「查看说明」；已装 → 打开 + 显式「卸载」；不提供安装/更新 */
  delisted?: boolean;
  canOpen: boolean;
  canStart: boolean;
  controlBusy: boolean;
  upgradeAllowed?: boolean;
  controlling?: string | null;
  onInstall: (app: AppInfo) => void;
  onUpdate: (app: AppInfo) => void;
  onOpenApp?: (app: AppInfo) => void;
  onControl?: (app: AppInfo, action: 'start' | 'stop') => void;
  onDetail?: (app: AppInfo) => void;
  onUninstall?: (app: AppInfo) => void;
  onIgnoreUpdate?: (app: AppInfo) => void;
  onUnignoreUpdate?: (app: AppInfo) => void;
  onInstallDone?: () => void;
  /** 0.6.671（用户令）：行内「⋯ 更多」也提供分享 */
  onShare?: (app: AppInfo) => void;
}

const AppRowActions: React.FC<Props> = ({
  app, operation, isInstalled, canUpdate, canOpen, canStart, controlBusy,
  upgradeAllowed = true, controlling, onInstall, onUpdate, onOpenApp,
  onControl, onDetail, onUninstall, onIgnoreUpdate, onUnignoreUpdate, onInstallDone, onShare,
  delisted = false,
}) => {
  const { items, dangerItems, fpkBusy } = useAppMoreMenu({
    app, operation, isInstalled, canUpdate, controlBusy, controlling,
    onUpdate, onControl, onUninstall, onIgnoreUpdate, onUnignoreUpdate,
    onInstalled: onInstallDone, onNeedDetail: onDetail, onShare, delisted,
  });
  const hasMore = items.length > 0 || dangerItems.length > 0;
  const hasPrimary = !operation && (!isInstalled || canUpdate || controlBusy || canStart || canOpen);

  const primaryBtn = delisted && !isInstalled ? (
    /* P1-4：未装的已下架应用 → 只给「查看说明」（不渲染安装，点进去由详情红条解释） */
    <button
      onClick={() => onDetail?.(app)}
      className="pill hit-40 shrink-0 h-7 px-4 text-[13px] font-semibold border border-destructive/40 bg-destructive/10 text-destructive active:bg-destructive/15"
    >
      查看说明
    </button>
  ) : !isInstalled ? (
    <button
      onClick={() => onInstall(app)}
      className="pill hit-40 shrink-0 bg-muted/60 text-foreground border border-border/50 h-7 px-4 text-[13px] font-semibold active:bg-muted"
    >
      安装
    </button>
  ) : canUpdate ? (
    <button
      onClick={() => onUpdate(app)}
      disabled={!upgradeAllowed}
      className="pill hit-40 shrink-0 h-7 px-3.5 text-[13px] font-semibold border border-border/50 bg-muted/60 text-foreground active:bg-muted disabled:border-muted disabled:bg-transparent disabled:text-muted-foreground"
    >
      {upgradeAllowed ? '更新' : '需手动'}
    </button>
  ) : controlBusy ? (
    <button
      disabled
      aria-label={app.status === 'starting' ? '启动中' : '停用中'}
      className="pill hit-40 shrink-0 h-7 px-3 text-[13px] font-semibold border border-border/60 bg-muted/40 text-muted-foreground inline-flex items-center gap-1"
    >
      <Loader2 className="h-3 w-3 animate-spin" />
      {app.status === 'starting' ? '启动中' : '停用中'}
    </button>
  ) : canStart ? (
    <button
      onClick={() => onControl?.(app, 'start')}
      disabled={controlling === app.appname}
      aria-label={`启动 ${app.display_name}`}
      title={`「${app.display_name}」已停止，点击启动`}
      className="pill hit-40 shrink-0 h-7 px-4 text-[13px] font-semibold border border-border/60 bg-muted/60 text-muted-foreground active:bg-muted disabled:opacity-60 inline-flex items-center gap-1"
    >
      {controlling === app.appname
        ? <Loader2 className="h-3 w-3 animate-spin" />
        : <Play className="h-3 w-3 fill-current" />}
      启动
    </button>
  ) : (
    <button
      onClick={() => onOpenApp?.(app)}
      aria-label={`打开 ${app.display_name}`}
      className="pill hit-40 shrink-0 bg-muted/60 text-foreground border border-border/50 h-7 px-4 text-[13px] font-semibold active:bg-muted"
    >
      打开
    </button>
  );

  const moreBtn = hasMore ? (
    <MoreMenuButton
      items={items}
      dangerItems={dangerItems}
      portal
      className="h-7 w-7 shrink-0 hit-40"
      ariaLabel="更多操作"
      dot={fpkBusy}
    />
  ) : null;

  return (
    <div
      data-testid="row-actions-col"
      className="relative shrink-0 self-stretch flex flex-col items-center justify-center gap-3 min-w-[60px]"
      onClick={(e) => e.stopPropagation()}
    >
      {/* 主操作槽：无主操作时 ⋯ 占这一槽（0.6.365 定稿「放在打开那里」），
          保证「有/无主操作」两行类型的 ⋯ 落点完全同高 */}
      {hasPrimary ? (
        // P1-4：已装的已下架应用 = 「打开」（可继续用）+ 显式「卸载」（红），并排同槽
        delisted && isInstalled && onUninstall ? (
          <div className="flex items-center gap-1.5">
            {primaryBtn}
            <button
              onClick={() => onUninstall(app)}
              title={`卸载 ${app.display_name}`}
              className="pill hit-40 shrink-0 h-7 px-3 text-[13px] font-semibold border border-destructive/40 bg-destructive/10 text-destructive active:bg-destructive/15"
            >
              卸载
            </button>
          </div>
        ) : primaryBtn
      ) : moreBtn}
      {/* ⋯ 槽恒占位（0.6.675：收藏已移出本列，保留主操作 + ⋯ 两槽占位，
         有/无主操作的行落点与高度保持一致） */}
      <div className="h-7 w-7 shrink-0">{hasPrimary ? moreBtn : null}</div>
    </div>
  );
};

export default React.memo(AppRowActions);

import { opForApp } from '@/lib/appOpKey';
import { canCancelOp } from '@/lib/appOpState';
import React, { useEffect, useRef, useState } from 'react';
import type { AppInfo, AppOperation } from '../api/client';
import { availableVersionLabel, installedVersionLabel, appWebUrl, appDownloadNumberLabel, appRoleBadges, appRoleLabel, descriptionPlainText, hasActiveUpdate } from '../api/client';
import { cn, formatSpeed, formatProgress } from '@/lib/utils';
import { Progress } from '@/components/ui/progress';
import { Badge } from '@/components/ui/badge';
import {
  Download, Package, BellOff, Globe, User, Check, Star, Ban, Copy,
} from 'lucide-react';
import { CheckCircle2, RefreshCw as UpdateIcon, Search } from 'lucide-react';
// 0.6.342：已停止/启动中 的列表口径（与桌面卡、极简/极光网格共用）
import { canStartInList, installedStateLabel, isStoppedState } from '@/lib/appRunState';
// P1-4 已下架：行模式同语义（名称旁小徽章 + 一行原因；已装打开/卸载，未装查看说明）
import { DELIST_BADGE, delistNotice, delistReasonShort } from '@/lib/delist';
import { centerAppRow } from '@/lib/jumpToApp';
import { CI_BADGE, caseVariantCount, hasCaseVariant } from './SameNamePanel';
import AppIcon from './AppIcon';
import { DockerIcon } from './DockerIcon';
import AppRowActions from './AppRowActions';

interface AppRowListProps {
  apps: AppInfo[];
  onInstall: (app: AppInfo) => void;
  onUpdate: (app: AppInfo) => void;
  onDetail: (app: AppInfo) => void;
  onCancelOp?: (app: AppInfo) => void;
  appOperations?: Map<string, AppOperation>;
  searchQuery?: string;
  filterType?: string;
  /** false when this fnOS build cannot update apps without destroying them. */
  upgradeAllowed?: boolean;
  onSourceFilter?: (source: string) => void;
  onAuthorFilter?: (author: string) => void;
  onDistributorFilter?: (distributor: string) => void;
  /** 搜索框内当前词条（徽章词条叠加多选），命中者渲染选中态。 */
  activeTerms?: string[];
  /** 打开应用 Web UI（与 fnOS 应用中心"打开"按钮同目标） */
  onOpenApp?: (app: AppInfo) => void;
  /** 收藏 key 集合（O(1) 查询） */
  favoriteSet?: Set<string>;
  /** 切换收藏（行内星标） */
  onToggleFavorite?: (app: AppInfo) => void;
  /** 321R7 B：需要滚动定位并高亮的应用 key（「XX 安装成功」→「查看」） */
  highlightKey?: string | null;
  /** 0.6.342：已装应用启动（列表「已停止」→ 置灰「启动」按钮直接启动） */
  onControl?: (app: AppInfo, action: 'start' | 'stop') => void;
  /** 正在执行启停操作的应用名（按钮转圈） */
  controlling?: string | null;
  /** 0.6.365（用户令）：行内 ⋯ 菜单的次要动作（与桌面卡面/详情页同一套） */
  onUninstall?: (app: AppInfo) => void;
  onIgnoreUpdate?: (app: AppInfo) => void;
  onUnignoreUpdate?: (app: AppInfo) => void;
  /** 行内 ⋯ 「安装本地包」完成后刷新目录与缓存计数 */
  onInstallDone?: () => void;
  /** 0.6.671（用户令）：行内「⋯ 更多」分享 */
  onShare?: (app: AppInfo) => void;
}

// 渐进渲染批量：首批只渲染这么多行，滚动接近底部再追加（同 AppList）。
const PAGE_SIZE = 48;

/**
 * 移动端 App Store 风格列表：
 * iOS grouped table（白色圆角容器 + 发丝线分隔），每行 =
 * 超椭圆图标 + 名称/开发者/描述/版本 + 右侧药丸按钮，
 * 关键信息一屏可见，无需二次点击。
 * 注意：行内应用名用 <span>（非 heading），避免与桌面卡片
 * 的 e2e heading 选择器冲突（桌面布局下本组件 display:none）。
 */
const AppRowList: React.FC<AppRowListProps> = ({
  apps, onInstall, onUpdate, onDetail, onCancelOp, appOperations, searchQuery, filterType, upgradeAllowed = true, onSourceFilter, onAuthorFilter, onDistributorFilter, onOpenApp, activeTerms, favoriteSet, onToggleFavorite, highlightKey, onControl, controlling,
  onUninstall, onIgnoreUpdate, onUnignoreUpdate, onInstallDone, onShare,
}) => {
  // 渐进渲染（与 AppCard 网格同款）：1624 行一次性挂载 + 每次交互全量
  // reconcile 是移动端「触屏反馈慢」的根因（实测点击→详情 356ms vs
  // 781 行列表 166ms）。首批只挂 48 行，滚动接近底部再追加；
  // 集合变化（搜索/切 tab/刷新后首尾不同）时回到首批。
  const [visible, setVisible] = useState(PAGE_SIZE);
  const sig = apps.length === 0 ? 'empty' : `${apps.length}:${apps[0].key}:${apps[apps.length - 1].key}`;
  const prevSigRef = useRef('');
  useEffect(() => {
    if (prevSigRef.current !== sig) {
      prevSigRef.current = sig;
      setVisible(PAGE_SIZE);
    }
  }, [sig]);
  const shown = apps.slice(0, visible);
  const sentinelRef = useRef<HTMLDivElement | null>(null);
  useEffect(() => {
    const el = sentinelRef.current;
    if (!el || visible >= apps.length) return;
    const io = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) {
          setVisible((v) => Math.min(v + PAGE_SIZE, apps.length));
        }
      },
      // 0.6.319：800px→200px，减少追加恰好落在 fling（惯性滚动）中段的概率
      // （perf 对比实测：追加尖峰是 fling 最低 FPS 44.8 vs New Store 56.2 的来源）
      { rootMargin: '200px 0px' },
    );
    io.observe(el);
    return () => io.disconnect();
  }, [apps.length, visible]);

  // 321R7 B：「XX 安装成功」→「查看」定位——展开渐进渲染覆盖目标行，
  // 行挂载后滚到视口中央；高亮样式由行内 highlightKey 判定（父组件 2.5s 后清除）。
  // 0.6.346：滚动改走 centerAppRow（分帧校正），单次 scrollIntoView 在渐进
  // 渲染期间会把视口甩到列表末尾（实测 scrollY 溢出 5 万像素）。
  const highlightIdx = highlightKey ? apps.findIndex(a => (a.key || a.appname) === highlightKey) : -1;
  useEffect(() => {
    if (highlightIdx < 0 || !highlightKey) return;
    setVisible(v => Math.max(v, highlightIdx + 1));
    centerAppRow(highlightKey);
  }, [highlightKey, highlightIdx]);

  if (apps.length === 0) {
    const emptyText = searchQuery?.trim()
      ? `未找到匹配「${searchQuery.trim()}」的应用`
      : filterType === 'installed' ? '暂无已安装的应用'
      : filterType === 'update_available' ? '所有应用都是最新版本'
      : '暂无可用应用';
    const Icon = searchQuery?.trim() ? Search : filterType === 'installed' ? CheckCircle2 : filterType === 'update_available' ? UpdateIcon : Search;
    return (
      <div className="flex flex-col items-center justify-center h-64 text-muted-foreground">
        <Icon className="h-12 w-12 mb-4 opacity-40" />
        <p className="text-sm">{emptyText}</p>
      </div>
    );
  }

  // 0.6.319：列表容器去毛玻璃（B 方向，用户真机反馈"不跟手"后定的视觉稿变体 B）。
  // 根因：滚动容器自身 backdrop-blur = 每帧对背后区域重采样+重模糊，移动端 WebView
  // 的 GPU 主瓶颈（PERF_MOO_VS_NEWSTORE.md：Moo 35 处 blur vs New Store 3 处）。
  // 桌面 AppCard 网格与 MobileDock 的毛玻璃不受影响（各自独立）。
  return (
    <div className="bg-card rounded-[18px] overflow-hidden border border-white/10 shadow-appstore">
      {shown.map((app, i) => {
        const operation = opForApp(appOperations, app);
        const isInstalled = app.installed;
        // P1-4：命中下架清单的行仍留在列表里，只打标 + 不提供安装/更新
        const hit = !!app.blacklisted;
        // 0.6.363（用户定稿）：只认「有效更新」（未忽略）；下架应用一律不显示更新
        const canUpdate = hasActiveUpdate(app) && !hit;
        const downloadLabel = appDownloadNumberLabel(app);
        // "打开"目标：daemon appServiceInfo；无 Web 入口的应用不渲染按钮
        const openUrl = isInstalled ? appWebUrl(app) : null;
        // "打开"药丸：运行中且有 Web 入口；或处于可启动状态
        //（停止时 daemon 不下发 web 字段，启动成功后由 handleOpenApp 重新解析目标）
        const canOpen = isInstalled && !!onOpenApp && (
          !!openUrl || ((app.start_stop ?? true) && app.status !== 'nostart' &&
            (app.status === 'stopped' || app.status === 'starting' || app.status === 'stopping'))
        );
        // 0.6.342（用户令）：停用的已装应用在列表直接显示「已停止」，
        // 「打开」换成置灰「启动」按钮，点击即启动（不必先打开再隐式启动）。
        const canStart = canStartInList(app) && !!onControl;
        const controlBusy = app.status === 'starting' || app.status === 'stopping';
        const stateLabel = installedStateLabel(app);
        const descPlain = descriptionPlainText(app.description || '');
        const roleGroups = appRoleBadges(app);
        const favoriteKey = app.key || app.appname;
        const isFavorite = !!favoriteSet?.has(favoriteKey);
        const favoriteButton = onToggleFavorite ? (
          <button
            data-testid="row-favorite"
            onClick={(e) => { e.stopPropagation(); onToggleFavorite(app); }}
            className={cn(
              "relative -my-1 inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-full hit-40 transition-colors focus:outline-none focus-visible:outline-none",
              isFavorite ? "text-amber-500" : "text-muted-foreground/50 hover:text-amber-500"
            )}
            title={isFavorite ? '取消收藏' : '收藏'}
            aria-label={isFavorite ? `取消收藏 ${app.display_name}` : `收藏 ${app.display_name}`}
            aria-pressed={isFavorite}
          >
            <Star className={cn("h-3.5 w-3.5", isFavorite && "fill-amber-400 text-amber-500")} />
          </button>
        ) : null;
        const onPick = onSourceFilter || onAuthorFilter || onDistributorFilter;
        const pillBase = "inline-flex items-start gap-1 rounded-full border px-2 py-[3px] max-w-full text-xs leading-[17px] font-normal transition-colors";
        const pillCls = (active: boolean) => cn(pillBase, active ? "bg-primary/15 text-primary border-primary/40" : "bg-muted/50 text-muted-foreground border-border/40 hover:bg-muted");
        // 0.6.682：「另有同名变体」移到版本/下载量行（下载量之后），不再撑起徽章行
        const showBadgeRow = (!!onPick && roleGroups.length > 0)
          || (!!app.update_ignored && !hit);
        return (
          <div
            key={app.key || app.appname}
            data-app-key={app.key || app.appname}
            // content-visibility:auto：视口外的行跳过排版/绘制，滚动与
            // 重渲染都更省（行高近似稳定，containIntrinsicSize 给估算值
            // 防滚动条跳动）
            style={{ contentVisibility: 'auto', containIntrinsicSize: 'auto 176px' }}
            className={cn(
              // 0.6.674：移动端标准模式空间重排——行拆成「顶部 图标/信息/操作」+
              // 「底部满宽徽章」；简介与徽章不再争 180px 中列宽，徽章 45/48 行回到单行。
              "relative px-4 py-3 cursor-pointer transition-colors hover:bg-muted/30 active:bg-muted/50 touch-manipulation",
              // 动作列内容高 ~104 + 上下 py-3（24）→ 最小行高 128，短行按钮不挤出。
              "min-h-[128px]",
              i > 0 && "border-t border-border/40",
              // 321R7 B：「查看」定位高亮（~2.5s，父组件清除 highlightKey 后自动消失）
              highlightIdx === i && "bg-primary/10 ring-1 ring-inset ring-primary/40"
            )}
            onClick={() => onDetail(app)}
          >
            {/* P1-4（2026-11-23 用户令）：右下架角标与极光/标准卡一致，钉在行右上角；
                此前挂在应用名后面会把长名称挤成「全…」。动作列命中时下移 pt-8 让位。 */}
            {hit && (
              <span
                data-testid="delist-badge"
                className="absolute right-3 top-3 z-10 inline-flex items-center gap-1 rounded-full border border-destructive/35 bg-destructive/10 px-2 py-[3px] text-[11px] font-bold leading-none text-destructive shadow-sm backdrop-blur-md"
              >
                <Ban className="h-3 w-3" />
                {DELIST_BADGE}
              </span>
            )}

            {/* 0.6.674：移动端标准模式空间重排 —— 顶部「图标+名称/简介/版本」占满
                操作列左侧 250px（原 180px），徽章移到行尾满宽 324px；
                简介每行多 ~4 字、2-3 枚徽章 45/48 行回到单行，行高随之收紧。 */}
            <div className="flex items-start gap-3.5">
              <div className="flex-1 min-w-0">
                <div className="flex items-start gap-3.5 min-w-0">
                  {/* 图标（P1-4：下架行去饱和） */}
                  <AppIcon app={app} className={cn("w-14 h-14 shrink-0", hit && "grayscale opacity-55")} />
                  <div className="flex-1 min-w-0">
                    <div className="flex items-center gap-1.5 min-w-0">
                      <span data-testid="app-name" className="font-semibold text-[16px] leading-tight truncate" title={app.display_name}>
                        {app.display_name}
                      </span>
                      {/* 0.6.219：Docker 应用标记由通用盒子改为 Docker 官方鲸鱼
                          （配色跟随主题色，方案 B）；16px 比原 14px 更易辨认 */}
                      {app.app_type === 'docker' && (
                        <DockerIcon className="h-4 w-4 text-primary" />
                      )}
                      {/* 0.6.290（用户定稿）：应用名旁「有更新」徽章撤下——名字被挤截断，
                          且更新信息已有两处（下方版本行 v旧→v新 + 右侧「更新」胶囊），三重标注冗余 */}
                      {/* P1-4：下架角标已移至行右上角；0.6.674「已忽略」也移到行尾徽章行 */}
                    </div>
                    {/* 所有应用：appname 统一显示在应用名下面 */}
                    {app.appname && (
                      <span className="block text-[13px] leading-[17px] text-muted-foreground/80 truncate" title={app.appname}>
                        {app.appname}
                      </span>
                    )}
                    {/* 0.6.675（用户令）：安装状态放 appname 下方，收藏图标紧跟状态；
                        利用左列空白，右侧动作列不再占顶部星标槽。
                        0.6.676（用户令）：状态↔收藏 gap 4→6（视觉 9→13px）、
                        版本↔下载外层 gap 6→10 / 分隔点内 6→8 / 图标文字 2→4px。 */}
                    <div data-testid="row-status-line" className="mt-0.5 flex min-w-0 items-center gap-1.5 text-xs leading-4">
                      <span
                        data-testid="row-status"
                        className={cn(
                          "shrink-0 font-medium whitespace-nowrap",
                          (!isInstalled || app.status === 'nostart') ? "text-muted-foreground/50"
                            : isStoppedState(app) ? "text-amber-600 dark:text-amber-500"
                            : "text-emerald-600 dark:text-emerald-500"
                        )}
                        title={stateLabel}
                      >
                        {stateLabel}
                      </span>
                      {favoriteButton}
                    </div>
                  </div>
                </div>

                {/* 简介/下架原因：宽度随左列 250px（原 180px），仍 line-clamp-2；
                    行高 20 对齐桌面标准卡。无简介显示轻量占位，不再整块空白。 */}
                <div className="mt-1.5 min-w-0">
                  {hit ? (
                    <p data-testid="delist-reason" className="text-[13px] leading-relaxed truncate">
                      <span className="font-semibold text-destructive">{delistReasonShort(app.blacklist_reason)}</span>
                      <span className="text-muted-foreground"> · {delistNotice(app)}</span>
                    </p>
                  ) : descPlain ? (
                    <p className="text-sm text-foreground/70 leading-[20px] line-clamp-2" title={descPlain}>
                      {descPlain}
                    </p>
                  ) : (
                    <div data-testid="row-desc-empty" className="flex min-h-[20px] items-center text-sm text-muted-foreground/45">
                      暂无简介，点击查看详情
                    </div>
                  )}
                </div>

                <div data-testid="row-meta" className="mt-1 flex items-center flex-wrap gap-x-2.5 gap-y-0.5 text-xs leading-4 text-muted-foreground">
                  <span className="inline-flex items-center gap-x-1.5">
                    <span>{isInstalled ? `v${installedVersionLabel(app) || '-'}` : (app.latest_version ? `v${app.latest_version}` : '-')}</span>
                    {canUpdate && (
                      <span className="text-primary">→ v{availableVersionLabel(app)}</span>
                    )}
                  </span>
                  {downloadLabel && (
                    // 分隔点与下载量成组换行，窄屏（320/360）不放行尾孤立「·」
                    <span data-testid="row-download" className="inline-flex items-center gap-x-2 whitespace-nowrap">
                      <span className="text-muted-foreground/30">·</span>
                      <span data-testid="row-download-value" className="inline-flex items-center gap-1">
                        <Download className="h-3 w-3" />{downloadLabel}
                      </span>
                    </span>
                  )}
                  {/* 0.6.682（用户令）：「另有同名变体」放在下载量后面（版本/下载量行内）；
                      仍不在名称节点内，窄屏由本行 flex-wrap 自然换行，不挤占名称。 */}
                  {hasCaseVariant(app) && (
                    <span
                      data-testid="ci-badge"
                      title={`另有 ${caseVariantCount(app)} 张同名变体卡（appname 大小写不同）· 打开详情查看`}
                      className="inline-flex shrink-0 items-center gap-1 rounded-full border border-border/40 bg-muted/50 px-1.5 py-[1px] text-[11px] leading-[16px] text-muted-foreground"
                    >
                      <Copy className="h-2.5 w-2.5 shrink-0" />
                      {CI_BADGE}
                    </span>
                  )}
                </div>

              {/* 进行中的操作：实时百分比 + 阶段文字快闪在进度条上（0.6.263 用户定稿：
                  阶段提示只在进度条上以快闪方式出现，不做常驻行；顶部通知栏只在
                  安装成功时显示。下载阶段 message 自带 MB 进度且高频刷新 →
                  快闪持续可见；安装阶段每换一次阶段文字闪一次，百分比实时走。 */}
              {operation && (
                <div className="mt-2">
                  <div className="relative mb-1 h-6">
                    <span
                      key={operation.message}
                      className="stage-flash absolute left-0 top-0 max-w-[60%] truncate text-[11px] leading-6 text-primary"
                    >
                      {operation.message}
                    </span>
                    <span className="absolute right-0 top-0 text-[11px] leading-6 tabular-nums text-muted-foreground">
                      {Math.round(operation.progress)}%
                    </span>
                  </div>
                  {/* 0.6.604（用户令）：取消按钮从进度条上方挪到进度条之后（同排右侧） */}
                  <div className="flex items-center gap-2">
                    <Progress value={operation.progress} className="h-1 flex-1" />
                    {canCancelOp(operation) && (
                      <button
                        onClick={(e) => { e.stopPropagation(); onCancelOp?.(app); }}
                        className="shrink-0 h-6 px-2.5 rounded-md border border-border/60 text-[11px] leading-none text-muted-foreground hover:text-destructive hover:border-destructive/50"
                        aria-label="取消下载" data-testid="cancel-download"
                      >
                        取消
                      </button>
                    )}
                  </div>
                  {operation.step === 'downloading' && (
                    <div className="mt-1 flex justify-end gap-2 text-[10px] tabular-nums text-muted-foreground">
                      {operation.speed != null && operation.speed > 0 && <span>{formatSpeed(operation.speed)}</span>}
                      {operation.downloaded != null && operation.total != null && operation.total > 0 && <span>{formatProgress(operation.downloaded, operation.total)}</span>}
                    </div>
                  )}
                </div>
              )}
            </div>

            {/* 右侧操作（0.6.287 用户定稿：「更新」药丸恢复——有更新就要第一时间
                看到「更新」两个字，不能撤；启停/卸载仍不进卡面）。
                安装/打开=主色药丸，更新=描边主色药丸。
                0.6.675（用户令）：收藏星标移到左侧 appname 下方状态行；本列只留
                主操作 + ⋯ 两槽，无主操作时 ⋯ 仍顶到主操作位。 */}
            <div data-testid="row-actions" className={cn("shrink-0 self-stretch flex items-center", hit && "pt-8")} onClick={e => e.stopPropagation()}>
              {/* 0.6.365（用户令）：移动端行右侧动作列 = 主操作 + ⋯（次要动作/下载），
                  无主操作时 ⋯ 顶到「打开」按钮的位置（与桌面卡面同一规则） */}
              <AppRowActions
                app={app}
                operation={operation}
                isInstalled={isInstalled}
                canUpdate={canUpdate}
                delisted={hit}
                canOpen={canOpen}
                canStart={canStart}
                controlBusy={controlBusy}
                upgradeAllowed={upgradeAllowed}
                controlling={controlling}
                onInstall={onInstall}
                onUpdate={onUpdate}
                onOpenApp={onOpenApp}
                onControl={onControl}
                onDetail={onDetail}
                onUninstall={onUninstall}
                onIgnoreUpdate={onIgnoreUpdate}
                onUnignoreUpdate={onUnignoreUpdate}
                onInstallDone={onInstallDone}
                onShare={onShare}
              />
            </div>
            </div>

            {/* 0.6.674：徽章满宽行（行内 324px，原中列 180px）——源/开发者/发布者
                + 已忽略都收在这里，45/48 行单行放下；0.6.682 同名变体移到下载量后。 */}
            {showBadgeRow && (
              <div data-testid="row-badges" className="mt-1.5 flex items-start flex-wrap gap-1 min-w-0">
                {onPick && roleGroups.map(g => {
                  const active = !!activeTerms && activeTerms.includes(g.name);
                  return (
                    <button
                      key={g.name}
                      onClick={(e) => { e.stopPropagation(); onPick(g.name); }}
                      className={pillCls(active)}
                      title={active ? `正在筛选「${g.name}」· 点击清除` : `只看「${g.name}」（${appRoleLabel(g.roles)}）的应用`}
                    >
                      {g.roles.includes('source') && <Globe className="h-3 w-3 mt-px shrink-0" />}
                      {g.roles.includes('author') && <User className="h-3 w-3 mt-px shrink-0" />}
                      {g.roles.includes('distributor') && <Package className="h-3 w-3 mt-px shrink-0" />}
                      <span className="min-w-0 break-words">{g.name}</span>
                      {active && <Check className="h-2.5 w-2.5 mt-px shrink-0" />}
                    </button>
                  );
                })}
                {app.update_ignored && !hit && (
                  <Badge variant="secondary" className="bg-muted text-muted-foreground border-0 font-medium px-1.5 h-5 text-[11px] shrink-0 rounded-full gap-0.5">
                    <BellOff className="h-2.5 w-2.5" />已忽略
                  </Badge>
                )}
              </div>
            )}
          </div>
        );
      })}
      {visible < apps.length && <div ref={sentinelRef} className="h-px" />}
    </div>
  );
};

// memo：搜索输入（防抖前）/其他无关状态变化时，若 apps 引用与回调未变，
// 跳过整棵行列表的重新渲染 —— WebView 输入流畅度的关键。
export default React.memo(AppRowList);

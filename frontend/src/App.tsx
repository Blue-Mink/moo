import React, { useState, useEffect, useCallback, useRef, useMemo, Suspense } from 'react';
import { createPortal } from 'react-dom';
import { useDebouncedValue, useKeyboardDock, useIsDesktop, useCoarsePointer } from './lib/hooks';
import { appOpKey, busyOpForApp, opForApp } from './lib/appOpKey';
import { dependencyProgressToast } from './lib/dependencyProgressToast';
import { LayoutGrid, CheckCircle2, RefreshCw, Settings, ChevronsLeft, ChevronsRight, Search, X, Film, ArrowDownToLine, Globe, Loader2, AlertTriangle, CircleX, CircleCheck, WifiOff, Compass, Brain, Clapperboard, Network, ChevronsUpDown, ChevronDown, Gamepad2, Camera, Zap, Code2, Home, Database, Cpu, Star, BellOff, EyeOff, Grid2x2, Sparkles, MousePointer2, Download, Menu, Table2, Server, MessageSquare, Boxes, Cctv } from 'lucide-react';
import { Button } from './components/ui/button';
import { Input } from './components/ui/input';
import { Badge } from './components/ui/badge';
import AppList from './components/AppList';
import ProgressOverlay from './components/ProgressOverlay';
import BackgroundTasksIndicator from './components/BackgroundTasksIndicator';
import AppCard from './components/AppCard';
import { WebAppDetailCardSkeleton } from './components/webCardSkeleton';
import AppIcon from './components/AppIcon';
import FeaturedShowcase from './components/FeaturedShowcase';
// 重型对话框懒加载：首屏 bundle 只保留列表/导航核心，设置页(1089行)/详情
// (975行，含 SourceManager)/向导/面板安装/失败报告按需下载（LAN 内瞬时），
// 首屏 JS 解析编译时间减半（对齐参照实现的轻量首屏）。
const AppDetailDialog = React.lazy(() => import('./components/AppDetailDialog'));
const SettingsPage = React.lazy(() => import('./components/SettingsPage'));
const WizardDialog = React.lazy(() => import('./components/WizardDialog'));
// 0.6.5xx：升级「需要人做一步」的两类失败（依赖占用 / 许可协议）
const UpdateBlockedDialog = React.lazy(() => import('./components/UpdateBlockedDialog'));
// 懒加载弹窗的兜底边界（chunk 加载失败不能静默，见组件注释）
import LazyBoundary from './components/LazyBoundary';
import ThemeToggle from './components/ThemeToggle';
import MobileDock from './components/MobileDock';
import FpkDownloads from './components/FpkDownloads';
import LocalFpkInstall from './components/LocalFpkInstall';
import UninstallDialog from './components/UninstallDialog';
import { Dialog, DialogContent, DialogTitle } from './components/ui/dialog';
import AppRowList from './components/AppRowList';
import { MinimalIconGridM, AuroraGridM } from './components/ViewModeGrids';
import { fetchApps, fetchAppDetail, triggerCheck, installApp, stageApp, updateApp, uninstallApp, fetchUninstallImpact, cancelOp, fetchStatus, fetchStoreUpdate, triggerStoreUpdate, reloadApps, ignoreUpdate, unignoreUpdate, hideApp, unhideApp, fetchRecommended, fetchDedupSummary, fetchWizard, controlApp, appWebUrl, isPublicAccessContext, urlReachableInPublicContext, isFnOSAppWebview, fetchPanelDetail, sourceLabel, effectiveMaintainer, fetchFavorites, toggleFavorite, fetchSettings, fetchSearchSourceKeys, updateSettings, fetchFpkDownloads, uploadFpkDownload, fetchManualUpdates, fetchSelfUpdateLast, type ManualUpdatesResponse, type SelfUpdateLast } from './api/client';
import { connectFnOSBridge, openAppInShell } from './lib/fnos-bridge';
import { alphaInitial } from './lib/pinyin';
import { isLinkLike, sourceKey } from './lib/sourceKey';
import { installPresenceTracking } from './lib/pagePresence';
import { installUIHeartbeat } from './lib/uiHeartbeat';
import type { AppInfo, AppOperation, SSECallback, RecommendedApp, AppWizard, WizardParam, PanelDetailResponse, PanelInstallParams, OperationErrorDetail, UninstallImpact } from './api/client';
import { wizardNeedsDialog } from './lib/wizardScope';
import { toast } from "sonner"
import { Toaster } from "@/components/ui/sonner"
// 重型对话框懒加载（见上方说明）：按需分包，首屏只加载列表/导航核心。
const PanelInstallDialog = React.lazy(() => import('./components/PanelInstallDialog'));
const SourceWizardDialog = React.lazy(() => import('./components/SourceWizardDialog'));
const ReportFailureDialog = React.lazy(() => import('./components/ReportFailureDialog').then(m => ({ default: m.ReportFailureDialog })));
// 0.6.284 网页版详情卡片（收藏区桌面端使用；markdown 依赖随懒包，不进主包）
const WebAppDetailCard = React.lazy(() => import('./components/WebAppDetailCard'));
// 0.6.671（用户令）：应用列表「⋯ 更多」的分享入口 → 与详情页同款海报弹窗（懒包）
const SharePosterDialog = React.lazy(() => import('./components/SharePosterDialog'));
import { Tooltip, TooltipTrigger, TooltipContent, TooltipProvider } from "@/components/ui/tooltip"
import { cn } from "@/lib/utils"
import { stableApps } from "@/lib/stableApps"
import { resolveDisplayApps } from "@/lib/recoPins"
// 批次①（用户令 2026-11-22）：更新类提示只在「有更新」页显示；入口用状态点兜底。
import { shouldShowUpdatePrompts, updateBadgeKind, updateIssueCount } from "@/lib/updatePrompts"
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"

// 分类体系以飞牛官方应用中心为准（实用效率/开发工具/生活服务/影音娱乐/
// 游戏/AI/备份同步/摄影摄像/驱动/下载），fndepot 生态补充官方未覆盖的
// 媒体自动化/网络工具/浏览器 + 数据库/监控运维/通讯通知/容器虚拟化/安防监控，共 18 类
// （见后端 classify.go 注释）。胶囊顺序按各类当前应用数（热度）降序动态排列。
const CATEGORIES = [
  { key: 'ai', label: 'AI', icon: Brain },
  { key: 'media', label: '影音娱乐', icon: Film },
  { key: 'automation', label: '媒体自动化', icon: Clapperboard },
  { key: 'game', label: '游戏', icon: Gamepad2 },
  { key: 'photo', label: '摄影摄像', icon: Camera },
  { key: 'efficiency', label: '实用效率', icon: Zap },
  { key: 'devtools', label: '开发工具', icon: Code2 },
  { key: 'lifestyle', label: '生活服务', icon: Home },
  { key: 'backup', label: '备份同步', icon: Database },
  { key: 'download', label: '下载', icon: ArrowDownToLine },
  { key: 'network', label: '网络工具', icon: Network },
  { key: 'browser', label: '浏览器', icon: Globe },
  { key: 'driver', label: '驱动', icon: Cpu },
  { key: 'database', label: '数据库', icon: Table2 },
  { key: 'monitoring', label: '监控运维', icon: Server },
  { key: 'messaging', label: '通讯通知', icon: MessageSquare },
  { key: 'virtualization', label: '容器虚拟化', icon: Boxes },
  { key: 'surveillance', label: '安防监控', icon: Cctv },
] as const;

type CategoryKey = typeof CATEGORIES[number]['key'];

type SortKey = 'default' | 'downloads' | 'name' | 'alpha' | 'updated';

const SORT_OPTIONS: { value: SortKey; label: string }[] = [
  { value: 'default', label: '随机' },
  { value: 'alpha', label: 'A-Z' },
  { value: 'downloads', label: '下载量' },
  { value: 'name', label: '名称' },
  { value: 'updated', label: '最近更新' },
];

// 0.6.312 B2：列表去重（首页胶囊，「全部」与「AI」之间）。只并展示身份，
// 不动版本/更新判定；代表卡详情仍有候选表 + 显式引用逃生门。
// 0.6.575（用户定稿）：三档 → 两档，取消「标准」档；「去重」档吸收溯源级
//（代表卡优先真实项目源，不再让 fork/搬运卡靠版本顶掉上游）。
// 值 = all（默认，不去重）/ one（去重）；旧 merge 由后端归一为 one。
const DEDUP_OPTIONS: { value: string; label: string; sub: string }[] = [
  { value: 'all', label: '默认', sub: '所有源卡片照旧（不去重）' },
  { value: 'one', label: '去重', sub: '每个应用留一张代表卡，优先真实项目源' },
];

// 0.6.312 B2：安装冲突分支（后端 install_conflict 字段，与详情页同源）。
type InstallConflictBranch = 'same' | 'lineage' | 'different' | 'official';

// 0.6.282：解析深链 hash（0.6.281 的 #app=<key>，扩展为 #app=<key>&settings[=<tab>]）。
// 参数顺序不敏感；app 名经 encodeURIComponent 后取值内不会出现裸 & / =。
const DEEPLINK_TAB_KEYS = ['system', 'accel', 'source', 'backup', 'notify', 'log', 'about'];
const parseHashParams = (): { app: string | null; settings: string | null } => {
  const h = window.location.hash.replace(/^#/, '');
  const appM = h.match(/(?:^|&)app=([^&]+)/);
  const app = appM ? decodeURIComponent(appM[1]) : null;
  const settingsM = h.match(/(?:^|&)settings(?:=([^&]+))?/);
  let settings: string | null = null;
  if (settingsM) {
    const t = settingsM[1] ? decodeURIComponent(settingsM[1]) : 'system';
    settings = DEEPLINK_TAB_KEYS.includes(t) ? t : 'system';
  }
  return { app, settings };
};

// P1-1：手动更新队列里的到期时间本地化展示（到「分」即可）。
// 解析失败 / 缺字段返回空串——调用方据此省略该段，不显示 Invalid Date。
const formatManualUntil = (until?: string): string => {
  if (!until) return '';
  const d = new Date(until);
  if (Number.isNaN(d.getTime())) return '';
  return d.toLocaleString(undefined, { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' });
};

const App: React.FC = () => {
  const [apps, setApps] = useState<AppInfo[]>([]);
  // false on fnOS builds whose update path destroys the app (see backend
  // platform.UpgradeCapability). Surfaced so the UI does not offer an update
  // button that can only ever fail.
  const [upgradeAllowed, setUpgradeAllowed] = useState(true);
  const [loadStatus, setLoadStatus] = useState<'loading' | 'loaded' | 'retrying' | 'failed'>('loading');
  const [loadMessages, setLoadMessages] = useState<{text: string; status: 'info' | 'success' | 'error'}[]>([]);
  const [checking, setChecking] = useState<boolean>(false);
  const [lastCheck, setLastCheck] = useState<string>('');
  // 0.6.228：侧边栏头部实时时钟（用户要求「下面的时间换成实时时间，格式同原来一样」）
  const [nowText, setNowText] = useState<string>(() => new Date().toLocaleString());
  useEffect(() => {
    const t = window.setInterval(() => setNowText(new Date().toLocaleString()), 1000);
    return () => window.clearInterval(t);
  }, []);
  const [reportTarget, setReportTarget] = useState<{ app: string; step: string; error: string } | null>(null);
  // 0.6.615：卸载弹窗（保留数据 / 删除数据 二选一）。purge 集合用于终态提示区分。
  const [uninstallTarget, setUninstallTarget] = useState<AppInfo | null>(null);
  // 0.6.685：卸载前只读依赖提醒（fail-open，不影响卸载按钮/流程）。
  const [uninstallImpact, setUninstallImpact] = useState<UninstallImpact | null>(null);
  const uninstallImpactSeqRef = useRef(0);
  const uninstallPurgeRef = useRef<Set<string>>(new Set());

  const [appOperations, setAppOperations] = useState<Map<string, AppOperation>>(new Map());
  const [selfUpdateActive, setSelfUpdateActive] = useState(false);
  const [selfUpdateState, setSelfUpdateState] = useState<{message: string; progress: number; speed?: number; downloaded?: number; total?: number} | null>(null);
  // selfUpdateActiveRef tracks whether the self-update OVERLAY should be shown.
  // It can be set optimistically (handleStoreUpdate sets it BEFORE the SSE opens).
  // selfUpdateRestartSeenRef tracks whether the backend has actually emitted the
  // 'self_update' SSE event - meaning the server is committed to killing itself
  // and a subsequent connection drop is EXPECTED, not a failure.
  // Catch blocks must read selfUpdateRestartSeenRef (not selfUpdateActiveRef)
  // when deciding whether to suppress the error toast, otherwise pre-SSE failures
  // (HTTP 409, network errors) get silently swallowed.
  const selfUpdateActiveRef = useRef(false);
  const selfUpdateRestartSeenRef = useRef(false);
  // 0.6.325 H2(E1)：SSE 流内 error 事件已在 onEvent 弹出后端原文，
  // 置位后 .catch 不再补弹笼统「商店更新失败」（streamSSE 对 error
  // 事件会同时 reject，此前同一条失败弹两次 toast）。
  const selfUpdateErrorSeenRef = useRef(false);
  const pollTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const reloadHandleRef = useRef<{ cancel: () => void } | null>(null);
  // 0.6.325 H3(E2)：reload SSE 流内已出 error 事件（后端原文已展示），
  // .catch 不再追加「网络连接失败」误导行。
  const reloadInStreamErrorRef = useRef(false);
  const appOperationsRef = useRef<Map<string, AppOperation>>(new Map());
  // 0.6.547：ref 与 state 由 mutateAppOps 同步更新（不再依赖 render）。
  // 旧写法只在 render 时赋值 → 同一 tick 内连点两次都能穿过守卫，
  // 造成双提交（真的会安装/升级两遍）。

  const [settingsVisible, setSettingsVisible] = useState(false);
  // 0.6.282：设置页深链——关闭时重置 tab 记忆（下次打开默认「系统设置」，同旧行为），
  // hash 由下方同步 effect 随状态收敛
  const handleSettingsOpenChange = (open: boolean) => {
    setSettingsVisible(open);
    if (!open) {
      setSettingsTab(null);
      // 0.6.325 C4：设置页内可能删除/上传/安装过 FPK → 关闭后重拉下载数
      void refreshFpkCount();
    }
  };
  // Dock 主导航顺序（系统设置「Dock 栏排序」）：启动拉一次 + 设置页改完刷新
  const [dockOrder, setDockOrder] = useState<string[] | null>(null);
  // 0.6.284：桌面/移动真分支（收藏区两套卡片只挂载一套，见 useIsDesktop）
  const isDesktop = useIsDesktop();

  // 0.6.293 网页端三种预览模式（用户定稿）：
  //   minimal=极简（图标+名称+安装/未安装）| aurora=极光（底部极光渐变推荐卡）
  //   | standard=标准（现 WebAppDetailCard）。localStorage 持久化。
  // 0.6.301：移动端同享三模式（发现页搜索框后的入口；其他 dock 页不显示按钮）。
  const [viewMode, setViewMode] = useState<'minimal' | 'aurora' | 'standard'>(() => {
    const v = localStorage.getItem('moo.web_view_mode');
    return v === 'minimal' || v === 'aurora' ? v : 'standard';
  });
  useEffect(() => { localStorage.setItem('moo.web_view_mode', viewMode); }, [viewMode]);

  // 0.6.319F（用户定稿）：鼠标操作习惯（网页端）——鼠标打开应用详情的点击方式。
  // double=双击（0.6.293 定稿，默认）/ single=单击；localStorage 持久化。
  // 只影响细指针（鼠标）路径；触屏恒单击开详情，且开关按钮隐藏（网页端专属）。
  const coarse = useCoarsePointer();
  const [clickMode, setClickMode] = useState<'single' | 'double'>(() =>
    localStorage.getItem('moo.web_click_mode') === 'single' ? 'single' : 'double');
  useEffect(() => { localStorage.setItem('moo.web_click_mode', clickMode); }, [clickMode]);

  // 习惯开关钮（0.6.319F）：摆在三模式切换组左侧（用户指定位置），触屏不渲染。
  // 0.6.319i（用户定稿）：右上角数字角标废除——图标本身表达当前模式：
  // 单击=一个鼠标箭头；双击=两个平行、部分重叠的鼠标箭头（第二个右下错位
  // 5/3px + opacity 70%，重叠区可见）。title 说明当前习惯与点击切换。
  const clickHabitButton = coarse ? null : (
    <button
      type="button"
      onClick={() => setClickMode(m => (m === 'double' ? 'single' : 'double'))}
      title={clickMode === 'double' ? '打开详情：双击（点击切换为单击打开）' : '打开详情：单击（点击切换为双击打开）'}
      aria-label="鼠标操作习惯：单击或双击打开详情"
      aria-pressed={clickMode === 'single'}
      className="h-7 w-7 shrink-0 rounded-full bg-muted/60 flex items-center justify-center text-muted-foreground hover:text-foreground transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-primary/40 active:opacity-80"
    >
      {clickMode === 'single' ? (
        <MousePointer2 className="h-[15px] w-[15px]" />
      ) : (
        // 双箭头：同向平行，第二个右下错位部分重叠（13px 双箭，包围盒 18×16）
        <span className="relative block h-[16px] w-[18px]">
          <MousePointer2 className="absolute left-0 top-0 h-[13px] w-[13px]" />
          <MousePointer2 className="absolute left-[5px] top-[3px] h-[13px] w-[13px] opacity-70" />
        </span>
      )}
    </button>
  );
  // 细指针=习惯开关说了算；触屏=恒单击（coarse 短路在前）
  const singleOpen = coarse || clickMode === 'single';

  // 0.6.301：三模式切换组（桌面顶栏 / 移动端发现页共用同一份 JSX）
  const viewModeSwitchGroup = (
    <div className="flex items-center gap-0.5 rounded-full bg-muted/60 p-1" role="group" aria-label="预览模式">
      {([
        ['minimal', Grid2x2, '极简模式'],
        ['aurora', Sparkles, '极光模式'],
        ['standard', LayoutGrid, '标准模式'],
      ] as const).map(([mode, Icon, label]) => (
        <button
          key={mode}
          onClick={() => setViewMode(mode)}
          title={label}
          aria-label={label}
          aria-pressed={viewMode === mode}
          className={cn(
            "h-7 w-7 rounded-full flex items-center justify-center transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-primary/40",
            viewMode === mode ? "bg-background text-primary shadow-sm" : "text-muted-foreground hover:text-foreground"
          )}
        >
          <Icon className="h-[15px] w-[15px]" />
        </button>
      ))}
    </div>
  );

  // 0.6.290：0.6.284 的滚动条「活动才显示」(.ui-active) 已撤——隐形时抓不住拖不到顶；
  // 样式改为常驻细竖条（见 index.css），此类切换逻辑随之删除

  const [storeHasUpdate, setStoreHasUpdate] = useState(false);
  const [activeFilter, setActiveFilter] = useState<'all' | 'installed' | 'update_available' | 'recommended'>('all');
  // P1-1：自动更新「需人工处理」队列（/api/updates/manual，requireAdmin）。
  // null = 尚未拿到/拿不到（403、旧版本无此端点）→ 整条提示不渲染。
  const [manualUpdates, setManualUpdates] = useState<ManualUpdatesResponse | null>(null);
  const [manualOpen, setManualOpen] = useState(false);
  // P1-2：上次自更新对账结果（failed / unknown 才提示；confirmed 不打扰）。
  const [selfUpdateLast, setSelfUpdateLast] = useState<SelfUpdateLast | null>(null);
  const [recommendedApps, setRecommendedApps] = useState<RecommendedApp[]>([]);
  // 应用收藏（目录 key 数组，顺序 = 收藏先后；发现页「收藏列表」按此顺序渲染）。
  const [favoriteKeys, setFavoriteKeys] = useState<string[]>([]);
  const [searchInput, setSearchInput] = useState('');
  const [searchExpanded, setSearchExpanded] = useState(false);
  const searchInputRef = useRef<HTMLInputElement>(null);
  // 收起 = 立即（无过渡，1.14.24 用户要求恢复原来的生硬但干脆的行为）。
  // 收起触发源：Enter / 点外部(blur) / × 清除 / 收起按钮 / 键盘收起（无论有无输入，
  // 有输入时搜索词保留、列表保持过滤）。
  // 注意：**不做**输入停顿自动收起 —— 中文输入停顿思考时会被误收（1.14.23 修复）。
  const collapseSearch = () => {
    setSearchExpanded(false);
    searchInputRef.current?.blur();
  };
  const expandSearch = () => {
    setSearchExpanded(true);
  };
  // 搜索防抖：按键即时更新输入框（廉价），筛选/列表只依赖 150ms 后的
  // searchQuery —— WebView 里打字不再每个字符都重渲染数百张卡片。
  const searchQuery = useDebouncedValue(searchInput, 150);
  // 0.6.198 源链接搜索：「归一化 key → 源名集合」map（启动拉一次源列表构建）。
  // 搜索框贴源链接（仓库根 / raw 前缀 / JSON 索引 / fndepot v1v2 / 镜像）
  // → 归一化后命中已配置源 → 该词条 = 源过滤条件，搜出该源全部应用。
  const [sourceKeyMap, setSourceKeyMap] = useState<Map<string, string[]> | null>(null);
  useEffect(() => {
    // 公开端点（归一化 key → 源名，后端已处理 fnos-store/fnos-apps 别名）
    fetchSearchSourceKeys().then(entries => {
      const m = new Map<string, string[]>();
      for (const e of entries || []) {
        if (e.key && e.names?.length) m.set(e.key, e.names);
      }
      setSourceKeyMap(m);
    }).catch(() => { /* 静默：源链接搜索不可用，普通搜索不受影响 */ });
  }, []);
  // 0.6.198 未命中提示：链接词条对不上任何已配置源 → toast 一次（同词条
  // 不重复弹；词条移出搜索框后重置，可再弹）。
  const linkMissToastRef = useRef<Set<string>>(new Set());
  useEffect(() => {
    if (!sourceKeyMap) return;
    const terms = searchQuery.trim().toLowerCase().split(/\s+/).filter(Boolean);
    const linkTerms = new Set<string>();
    for (const q of terms) {
      if (!isLinkLike(q)) continue;
      linkTerms.add(q);
      const hit = (k => k && sourceKeyMap.get(k))(sourceKey(q));
      if (!hit && !linkMissToastRef.current.has(q)) {
        linkMissToastRef.current.add(q);
        toast('未找到匹配的已配置源（可先在「源管理」里添加）');
      }
    }
    for (const k of [...linkMissToastRef.current]) {
      if (!linkTerms.has(k)) linkMissToastRef.current.delete(k);
    }
  }, [searchQuery, sourceKeyMap]);
  // 底部 dock 键盘处理（钉在屏幕底边方案，对齐 iOS App Store 观感）：
  //   offsetPx = 键盘高度 → dock 用 bottom:-offset 下移，键盘弹出时 dock
  //   停在物理屏幕底边被键盘盖住（不跟键盘上移、不重挂载、无回弹位移），
  //   收起时已就位于视口底边；hidden 仅 pan 型壳（整个 WebView 被平移、
  //   视口不变）兜底用 —— 聚焦输入框期间整体隐藏。
  // 兼容：浏览器型（visualViewport 差值）、飞牛 app 等 adjustResize
  // WebView（innerHeight 收缩）、iframe 裁剪型。
  const { offsetPx: dockOffsetPx, open: kbOpen, hidden: dockHidden } = useKeyboardDock();
  // 键盘收起自动收搜索框：展开态下键盘从弹出到收起（open 开→关沿）即收起 ——
  // 飞牛 app 点 IME 完成/收起按钮不触发 blur，需键盘收起信号兜底。
  // 无论有无输入：空=直接收起；有输入=搜索词保留、列表保持过滤。
  // 0.6.210：改用 open 标志（clip 型视口下 offsetPx 恒 0，旧判据会失效）。
  const prevKbOpenRef = useRef(false);
  useEffect(() => {
    if (prevKbOpenRef.current && !kbOpen && searchExpanded) {
      collapseSearch();
    }
    prevKbOpenRef.current = kbOpen;
  }, [kbOpen, searchExpanded]);

  // Dock 主导航顺序：启动拉一次；设置页每次关闭后重拉（「Dock 栏排序」改完即生效）
  useEffect(() => {
    fetchSettings()
      .then((s) => { if (s.dock_order) setDockOrder(s.dock_order); })
      .catch(() => { /* 静默：默认顺序兜底 */ });
  }, [settingsVisible]);
  // 源 / 开发者 / 发布者 多选筛选：点徽章 = 把词条跳进搜索框（与原行为一致），
  // 多个徽章词条在搜索框内叠加（空格分隔、AND 组合）；再点同一徽章移除该词条；
  // 搜索框后的 × 一次性清空全部词条。无独立筛选 chip 行。
  const applyTextFilter = (term: string) => {
    const t = (term || '').trim();
    if (!t) return;
    if (activeFilter === 'recommended') switchFilter('all');
    setSearchInput(prev => {
      const terms = prev.split(/\s+/).filter(Boolean);
      if (terms.includes(t)) return terms.filter(x => x !== t).join(' ');
      return terms.length ? `${terms.join(' ')} ${t}` : t;
    });
  };
  // 搜索框内当前生效的徽章/搜索词条（徽章选中态 + 计数联动用）
  const activeSearchTerms = useMemo(
    () => searchInput.trim().split(/\s+/).filter(Boolean),
    [searchInput]
  );
  const [activeCategory, setActiveCategory] = useState<CategoryKey | null>(null);
  // 0.6.535（用户令）：应用源列表行内「列表」按钮 → 主页只显示该源的应用。
  // 精确匹配 app.source（= 源 id/name，改名后后端会同步改写），不依赖搜索词条。
  // 顶部显示可清除的「只看源」胶囊；切到「发现」或点胶囊 × 即清除。
  const [sourceOnly, setSourceOnly] = useState<{ id: string; label: string } | null>(null);
  // 0.6.611（B-DEDUP-TRUESOURCE）：按源浏览走**显式源上下文**（/api/apps?source=）。
  // 全量列表在「去重」档下已隐藏非代表卡，若仍在客户端按 source 过滤，就会出现
  // 「真源卡被顶掉后点该源列表为空」。带 source 的请求后端不做去重隐藏，
  // 拿到该源全部卡（含被隐藏的非代表卡）。
  const [sourceApps, setSourceApps] = useState<AppInfo[] | null>(null);
  useEffect(() => {
    const id = sourceOnly?.id;
    if (!id) {
      setSourceApps(null);
      return;
    }
    let cancelled = false;
    fetchApps(id)
      .then(d => { if (!cancelled) setSourceApps(d.apps || []); })
      .catch(() => { if (!cancelled) setSourceApps(null); /* 失败回落：客户端过滤 */ });
    return () => { cancelled = true; };
  }, [sourceOnly?.id]);
  // 0.6.312 B2：安装冲突对话框（同名组已有已装卡时点「安装」→ 四分支裁决）。
  const [installConflict, setInstallConflict] = useState<{ app: AppInfo; branch: InstallConflictBranch } | null>(null);
  // Apps can declare an install-time form (fnos/wizard/install). When one
  // exists we ask first, then install with the answers — matching what the
  // native App Center does. Previously the store silently accepted defaults,
  // so an app needing a token or password came up misconfigured.
  const [wizardApp, setWizardApp] = useState<AppInfo | null>(null);
  const [wizardDef, setWizardDef] = useState<AppWizard | null>(null);
  const [wizardLoading, setWizardLoading] = useState(false);
  // 官方通道：用户在体积/依赖弹窗里确认的参数，向导弹窗确认后随安装一起提交
  // （FPK 通道恒为 null）。
  const [panelWizardParams, setPanelWizardParams] = useState<PanelInstallParams | null>(null);
  // 0.6.5xx：官方 cloud 升级确认。平台要求填/确认向导字段的版本，首次 update
  // 会以 error + detail.kind='wizard_required' 返回（后端带完整向导定义）；
  // 这里独立于安装向导状态，收集后带 ?wizard= 重入 handleUpdate。
  const [updateWizardApp, setUpdateWizardApp] = useState<AppInfo | null>(null);
  const [updateWizardDef, setUpdateWizardDef] = useState<AppWizard | null>(null);
  const [updateWizardMissing, setUpdateWizardMissing] = useState<string[]>([]);
  // 依赖占用 / 许可协议：同样由弹窗接管（detail.kind 区分）
  const [updateBlocked, setUpdateBlocked] = useState<{ app: AppInfo; detail: OperationErrorDetail } | null>(null);
  const [updateBlockedBusy, setUpdateBlockedBusy] = useState(false);
  // 0.6.614 B1：本地 FPK 安装入口（双击 .fpk 打开 / 拖拽文件到窗口）
  const [localFpk, setLocalFpk] = useState<{ path?: string; name: string } | null>(null);
  const [dragFpk, setDragFpk] = useState(false);

  // 双击 .fpk：平台按 ui/config 的 fileTypes 入口打开 /app/moo/?path=<绝对路径>
  useEffect(() => {
    const p = new URLSearchParams(window.location.search).get('path');
    if (p && /\.fpk$/i.test(p)) {
      setLocalFpk({ path: p, name: p.split('/').pop() || 'install.fpk' });
    }
  }, []);

  // 拖拽 .fpk 到窗口：上传到 FPK 下载目录后走同一安装流程
  useEffect(() => {
    const onOver = (e: DragEvent) => {
      if (!Array.from(e.dataTransfer?.types || []).includes('Files')) return;
      e.preventDefault();
      setDragFpk(true);
    };
    const onLeave = (e: DragEvent) => {
      if (e.relatedTarget === null) setDragFpk(false);
    };
    const onDrop = async (e: DragEvent) => {
      e.preventDefault();
      setDragFpk(false);
      const file = e.dataTransfer?.files?.[0];
      if (!file) return;
      if (!/\.fpk$/i.test(file.name)) {
        toast.error('只支持 .fpk 安装包');
        return;
      }
      try {
        const r = await uploadFpkDownload(file);
        setLocalFpk({ name: r.name });
      } catch (err) {
        toast.error(err instanceof Error ? err.message : '上传安装包失败');
      }
    };
    window.addEventListener('dragover', onOver);
    window.addEventListener('dragleave', onLeave);
    window.addEventListener('drop', onDrop);
    return () => {
      window.removeEventListener('dragover', onOver);
      window.removeEventListener('dragleave', onLeave);
      window.removeEventListener('drop', onDrop);
    };
  }, []);
  // 详情类失败（向导/依赖/许可）已由弹窗接管 → handleUpdate 的 catch 不再重复报错。
  const updateDetailHandledRef = useRef(false);
  // 0.6.587：被用户取消的卡片 key —— await 返回后据此中断「stage→向导→安装」后续流程。
  const canceledKeysRef = useRef<Set<string>>(new Set());
  // 0.6.590：本地已确认取消的卡片 → 一段时间内忽略该卡后续进度事件（避免 UI 弹回「下载中」）。
  const suppressOpsRef = useRef<Map<string, number>>(new Map());
  // 0.6.685：依赖阶段 toast 去重（同一 op 的停用/恢复消息；SSE 续传重复补发时不重复弹）。
  const depToastSeenRef = useRef<Set<string>>(new Set());
  // 0.6.269：源声明的安装向导（moo.json wizard.fields）——先收集、后走 FPK 探测流；
  // 收集值暂存 ref，最终在 runInstall 调用点与 FPK 向导参数合并（?wizard= 契约）。
  const [sourceWizardApp, setSourceWizardApp] = useState<AppInfo | null>(null);
  const pendingSourceParamsRef = useRef<WizardParam[]>([]);
  // 0.6.681：安装确认里的「允许普通用户授权文件访问」决策；冲突对话框重入时不丢失。
  const pendingUserAuthPathsRef = useRef<boolean | undefined>(undefined);
  // 官方应用中心（fnos-official）安装：详情+依赖弹窗
  const [panelApp, setPanelApp] = useState<AppInfo | null>(null);
  const [panelDetail, setPanelDetail] = useState<PanelDetailResponse | null>(null);
  const [panelLoading, setPanelLoading] = useState(false);
  const [detailApp, setDetailApp] = useState<AppInfo | null>(null);
  // 0.6.671（用户令）：列表卡/行「⋯ 更多」点「分享」→ 打开海报弹窗（不复用详情页状态）
  const [shareApp, setShareApp] = useState<AppInfo | null>(null);
  const handleShare = useCallback((app: AppInfo) => setShareApp(app), []);
  // 0.6.282：设置页深链——设置对话框 + 当前选中 tab 一并写入 URL（#settings[=<tab>]），
  // 「关于」tab 等页面的外链返回后也能回到设置页。tab 本体状态在 SettingsPage 内，
  // 这里只记最近 tab；关闭时重置（下次打开仍默认「系统设置」，行为同旧版）。
  const [settingsTab, setSettingsTab] = useState<string | null>(null);
  // 0.6.282：深链 hash 同步——详情页 + 设置页状态原地写入 URL（#app=<key>[&settings[=<tab>]]），
  // 不加历史条目。关键竞态：挂载首帧两个状态必为 false，若此时同步会把 URL 里
  // 待恢复的 hash 清掉（恢复 effect 等列表加载后才跑）→ 首帧跳过，只跳过这一次。
  const hashSyncReadyRef = useRef(false);
  useEffect(() => {
    if (!hashSyncReadyRef.current) { hashSyncReadyRef.current = true; return; }
    const base = window.location.pathname + window.location.search;
    const parts: string[] = [];
    const key = detailApp?.key || detailApp?.appname || '';
    if (key) {
      parts.push(`app=${encodeURIComponent(key)}`);
    } else if (pendingAppRef.current) {
      // 0.6.282：恢复尚未判定（深链待解析）时保留 app 参数——以挂载时捕获的 ref 为准，
      // 不读当前 hash（避免「自己刚要清掉的参数又被自己保留」的自锁）；
      // 判定完成后 ref 被恢复 effect 清空，本分支自然失效
      parts.push(`app=${encodeURIComponent(pendingAppRef.current)}`);
    }
    if (settingsVisible) parts.push(settingsTab ? `settings=${settingsTab}` : 'settings');
    window.history.replaceState(null, '', parts.length ? `${base}#${parts.join('&')}` : base);
  }, [detailApp, settingsVisible, settingsTab]);
  // 0.6.282：恢复门——挂载时 URL 带深链参数（外链返回/F5 刷新）就先显示纯净加载屏
  // （不渲染列表/顶栏），恢复判定完成才放行，消除「首页列表闪一下再弹详情」的跳闪。
  // 放行：无 app 参数 / 目录就绪完成解析 / 加载失败（交还正常 UI，重试后可再恢复）/ 8s 兜底。
  const [restoreGate, setRestoreGate] = useState(() => {
    const p = parseHashParams();
    return p.app !== null || p.settings !== null;
  });
  // 0.6.282：待解析的深链 app 参数（挂载时从 URL 取一次）。恢复判定完成前同步 effect
  // 以它为准保留 hash 参数；loaded 后必被下方恢复 effect 消费（开了/失效清了），不会残留
  const pendingAppRef = useRef<string | null>(null);
  // 挂载即：捕获待解析 app 参数 + 与目录拉取**并行**预载详情/设置懒加载 chunk——
  // 否则目录就绪、门放行后 chunk 才开始下载，对话框仍会晚于列表出现（列表闪一下）
  useEffect(() => {
    const p = parseHashParams();
    if (p.app) pendingAppRef.current = p.app;
    if (p.app) import('./components/AppDetailDialog').catch(() => {});
    if (p.settings) import('./components/SettingsPage').catch(() => {});
  }, []);
  // settings 参数不依赖目录：与判定同批应用（failed/兜底/正常三路都覆盖）——
  // 不单独提前开设置对话框，避免其中间态重渲染冲掉待解析的 app 参数
  const applySettingsParam = () => {
    const s = parseHashParams().settings;
    if (s && !settingsVisible) {
      setSettingsVisible(true);
      setSettingsTab(s);
    }
  };
  // 0.6.282：期望恢复的对话框数量（判定时刻写入）= 详情（命中时）+ 设置（有参数时）。
  // 门只在 DOM 对话框数达到它时才放——列表与对话框同帧出现，结构性消除跳闪
  // （懒加载 chunk 的 eval / Radix 挂载可能滞后于 detailApp 置位，实测 276ms）。
  // 初值从 hash 取：只有设置参数时挂载首帧就要开始等对话框，不能等判定 effect
  // 的状态更新（同提交里 effect 闭包还是旧值 0，会提前放门）
  const [expectedDialogs, setExpectedDialogs] = useState(() => (parseHashParams().settings ? 1 : 0));
  // app 参数是否仍待解析（目录未就绪）——为 true 期间门不放行
  const [appPending, setAppPending] = useState(() => parseHashParams().app !== null);
  // 判定：目录就绪后解析 app 参数；failed/兜底交还正常 UI（hash 不动，
  // 目录稍后就绪时下方恢复 effect 仍能补开详情）
  useEffect(() => {
    if (!restoreGate) return;
    const p = parseHashParams();
    if (loadStatus === 'failed') {
      setAppPending(false);
      setExpectedDialogs(p.settings ? 1 : 0);
      applySettingsParam();
      return;
    }
    if (p.app !== null && loadStatus !== 'loaded') return;
    let need = p.settings ? 1 : 0;
    if (p.app) {
      const found = apps.find(a => (a.key || a.appname) === p.app || a.appname === p.app);
      if (found) { setDetailApp(found); need += 1; }
    }
    setAppPending(false);
    setExpectedDialogs(need);
    applySettingsParam();
  }, [restoreGate, loadStatus, apps]);
  // 放门前确认：DOM 对话框数达到期望即放门；3s 兜底防对话框异常未挂载时恒挂加载屏
  useEffect(() => {
    if (!restoreGate || appPending) return;
    const have = () => document.querySelectorAll('[role="dialog"]').length;
    if (have() >= expectedDialogs) { setRestoreGate(false); return; }
    let raf = 0;
    const t0 = performance.now();
    const tick = () => {
      if (have() >= expectedDialogs || performance.now() - t0 > 3000) setRestoreGate(false);
      else raf = requestAnimationFrame(tick);
    };
    raf = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(raf);
  }, [restoreGate, appPending, expectedDialogs]);
  // 8s 兜底：目录长超时卡住时不再等 app 参数（hash 不动——下方恢复 effect 在目录
  // 就绪后仍会补开详情），设置参数照常恢复
  useEffect(() => {
    if (!restoreGate) return;
    const t = window.setTimeout(() => {
      const p = parseHashParams();
      setAppPending(false);
      setExpectedDialogs(p.settings ? 1 : 0);
      applySettingsParam();
    }, 8000);
    return () => window.clearTimeout(t);
  }, [restoreGate]);
  // 0.6.281：加载/刷新后若 URL 带深链参数且未开，列表就绪后自动恢复
  // （等 loadStatus=loaded 再匹配，避免目录未拉到时误判「无此应用」；
  //  0.6.282：loaded 即目录定论——空目录也算，失效 app 参数在此清理）
  // 0.6.282：兼管「门因失败/兜底放行后、重试成功」的补恢复场景
  useEffect(() => {
    if (loadStatus !== 'loaded') return;
    const { app, settings } = parseHashParams();
    if (detailApp) {
      // 详情已开（深链所开或用户点开的）：待解析标记已消费
      pendingAppRef.current = null;
      return;
    }
    if (!app) {
      pendingAppRef.current = null;
      return;
    }
    const found = apps.find(a => (a.key || a.appname) === app || a.appname === app);
    if (found) {
      setDetailApp(found);
      pendingAppRef.current = null;
    } else {
      // 深链目标不在目录（应用已删/源未同步）：清掉失效 app 参数（保留 settings 参数）
      pendingAppRef.current = null;
      const base = window.location.pathname + window.location.search;
      window.history.replaceState(null, '', settings ? `${base}#settings=${settings}` : base);
    }
  }, [apps, loadStatus, detailApp]);
  // App Store large title：内容滚动后标题收缩、头部转毛玻璃
  const [mainScrolled, setMainScrolled] = useState(false);
  const [sortBy, setSortBy] = useState<SortKey>('default');
  // 「全部」视图随机展示（322R4 回退到 0.6.321 最早态 / 320 风格 Fisher-Yates）：
  // 每次数据加载后重新洗牌（setShuffleTick），同一次会话内顺序稳定
  //（切 tab 返回不重洗，记住的滚动位置仍落在同一应用上）。
  const [shuffleTick, setShuffleTick] = useState(0);
  // 0.6.594：首屏洗牌只做一次（见 loadApps）；后续数据刷新保持列表顺序。
  const shuffledOnceRef = useRef(false);
  const [sortMenuOpen, setSortMenuOpen] = useState(false);
  // 发现页「收藏列表」区：默认折叠，点「展开」显示收藏应用网格
  const [favExpanded, setFavExpanded] = useState(false);
  // 发现页「忽略更新」区（0.6.181）：收藏列表下方的折叠按钮，默认折叠，
  // 展开后列出被忽略更新的应用（行内可快速取消忽略）
  const [ignoreExpanded, setIgnoreExpanded] = useState(false);
  // 0.6.326-ui 应用溯源：发现页「禁用列表」区（忽略更新区下方）的折叠态。
  const [hiddenExpanded, setHiddenExpanded] = useState(false);
  // 排序菜单位置：pill 行是 overflow-x-auto 滚动容器（会同时裁剪 y 轴），
  // 菜单必须 fixed 定位逃出裁剪，坐标在打开时按触发钮实测位置计算。
  const [sortMenuPos, setSortMenuPos] = useState<{ left: number; top: number; w: number } | null>(null);
  // 0.6.312 B2：去重胶囊（「全部」与「AI」之间）——策略 + 菜单开合。
  const [dedupPolicy, setDedupPolicy] = useState<string>('all');
  const [dedupMenuOpen, setDedupMenuOpen] = useState(false);
  const [dedupMenuPos, setDedupMenuPos] = useState<{ left: number; top: number; w: number } | null>(null);
  const [sidebarCollapsed, setSidebarCollapsed] = useState(() =>
    localStorage.getItem('sidebar-collapsed') === 'true'
  );

  const toggleSidebar = useCallback(() => {
    setSidebarCollapsed(prev => {
      const next = !prev;
      localStorage.setItem('sidebar-collapsed', String(next));
      return next;
    });
  }, []);

  // P1-1：手动更新队列（/api/updates/manual）最多 5 分钟拉一次。
  // 只在启动与目录刷新后拉，不做轮询：静默期到期是小时级的，5 分钟足够新鲜；
  // 失败（403 非管理员 / 旧后端 404）静默为 null，整条提示不渲染。
  const manualFetchedAtRef = useRef(0);
  const loadManualUpdates = useCallback(async (force = false) => {
    const now = Date.now();
    if (!force && now - manualFetchedAtRef.current < 5 * 60 * 1000) return;
    manualFetchedAtRef.current = now;
    try {
      const data = await fetchManualUpdates();
      setManualUpdates(data.items.length > 0 ? data : null);
    } catch (e) {
      console.warn('manual updates unavailable:', e);
      setManualUpdates(null);
    }
  }, []);

  useEffect(() => {
    loadApps();
    // 0.6.325 C6（FINDING-325C-1 修复）：挂载首载即拉一次已下载 FPK 数——
    void loadManualUpdates(true);
    fetchSelfUpdateLast().then(setSelfUpdateLast).catch(() => { /* 403/旧后端静默 */ });
    // 此前仅「进一次下载页/关一次对话框」才补齐，F5/新开页首载角标恒不显
    void refreshFpkCount();
    fetchStoreUpdate().then(info => setStoreHasUpdate(info.has_update)).catch(() => {});
    fetchRecommended().then(data => setRecommendedApps(data.apps)).catch(() => {});
    fetchFavorites().then(setFavoriteKeys).catch(() => {});
    // 预握手 fnOS Web UI 壳窗口（postmate 子端协议）：内嵌时"应用设置"
    // 才能秒开「设置→应用」面板；独立打开时静默失败无副作用。
    connectFnOSBridge().catch(() => {});
    // large title 收缩：滚动容器是 window（实测 main 的 overflow-y-auto
    // 不生效，整页随窗口滚动、sticky 头部吸顶），监听 window scroll
    const onScroll = () => setMainScrolled(window.scrollY > 24);
    window.addEventListener('scroll', onScroll, { passive: true });
    onScroll();
    return () => {
      window.removeEventListener('scroll', onScroll);
      // Cleanup on unmount: cancel pending poll timer and any in-flight reload SSE
      if (pollTimerRef.current) {
        clearTimeout(pollTimerRef.current);
        pollTimerRef.current = null;
      }
      reloadHandleRef.current?.cancel();
      reloadHandleRef.current = null;
    };
  }, []);

  // 0.6.664：切到「有更新」页时强制回读「需手动处理」队列（绕过 5 分钟节流）——
  // 后台自动更新轮次跑完、或去官方应用中心升级后再回到 Moo，都需要这份队列
  // 与已装版本即时对齐（后端读取时会按已装版本剔除已解决条目）。
  useEffect(() => {
    if (activeFilter === 'update_available') void loadManualUpdates(true);
  }, [activeFilter, loadManualUpdates]);

  // 底部 dock / 侧栏切换 tab：记住每个 tab 的滚动位置，切回时恢复
  //（实际滚动容器是 window —— 实测 main 的 overflow-y-auto 不生效，整页随窗口滚动）
  const scrollPosRef = useRef<Record<string, number>>({});
  const activeFilterRef = useRef(activeFilter);
  // 持续记录当前 tab 的滚动位置。不能在切换后的 effect 里读 window.scrollY：
  // React 提交新列表后文档高度突变，浏览器会先把 scrollY 钳制到新列表的
  // 最大值，effect 再读就已经是被钳制过的错误值（深滚动切短列表必丢位置）。
  useEffect(() => {
    const onScroll = () => { scrollPosRef.current[activeFilterRef.current] = window.scrollY; };
    window.addEventListener('scroll', onScroll, { passive: true });
    onScroll();
    return () => window.removeEventListener('scroll', onScroll);
  }, []);
  // tab 切换（dock / 侧栏 / 返回按钮 / 搜索跳转统一走这里）：
  // 点击时 DOM 还没换、浏览器也还没钳制 scrollY，此刻保存的才是旧 tab 的真实
  // 位置；并同步把 activeFilterRef 指向新 tab，使 DOM 切换期间浏览器因文档
  // 高度突变发出的 scroll 事件记到新 tab 名下，不会覆盖旧 tab 的位置。
  const switchFilter = useCallback((next: 'all' | 'installed' | 'update_available' | 'recommended') => {
    const prev = activeFilterRef.current;
    scrollPosRef.current[prev] = window.scrollY;
    activeFilterRef.current = next;
    setActiveFilter(next);
    // 分类选择跨 tab 保留（all/installed/update_available
    // 三个 tab 都有分类条，切换后分类过滤仍可用且有 UI 可取消）。
    // 仅切到「发现」（recommended，无分类条）时清掉——无处取消会困住选择。
    // 原实现无条件清空 = 选分类后每切一个 tab 都要重选，重复操作。
    if (next === 'recommended') {
      setActiveCategory(null);
      // 0.6.535：发现页没有「只看源」胶囊的位置，切过去时一并清掉源筛选
      setSourceOnly(null);
    }
  }, []);

  // 0.6.535（用户令）：源列表行内「列表」按钮 → 回主页只显示该源的应用。
  // 关掉设置、清词典/分类/搜索，再切「全部」；源筛选为精确匹配，不走搜索框。
  const openSourceApps = useCallback((id: string, label: string) => {
    setSourceOnly({ id, label });
    setSearchInput('');
    setSearchExpanded(false);
    setActiveCategory(null);
    switchFilter('all');
  }, [switchFilter]);

  // 用户令：Dock 的 tab（全部/已安装/有更新）**双击**
  // = 切到该 tab 并把分类筛选清回「全部」。
  // 设计取舍：单击必须保持即时切 tab（0.6.232 定下的"点下就有反应"），
  // 所以不做「等 300ms 判断是否双击」的延迟；双击在第二次点击时补一个
  // 清分类动作即可。350ms 窗口，命中后时间戳清零防三连击重复触发。
  const lastDockTapRef = useRef<{ key: string; t: number } | null>(null);
  const handleDockTap = useCallback((key: string) => {
    if (key === 'settings') { setSettingsVisible(true); return; }
    const now = Date.now();
    const last = lastDockTapRef.current;
    const isDouble = !!last && last.key === key && now - last.t < 350;
    lastDockTapRef.current = { key, t: isDouble ? 0 : now };
    switchFilter(key as 'all' | 'installed' | 'update_available' | 'recommended');
    if (isDouble) setActiveCategory(null);
  }, [switchFilter]);
  // 切回某 tab 时恢复其滚动位置：等新列表提交布局；目标超出当前文档高度时
  // 逐帧重试（列表还在渲染），最多 10 帧后钳制到当前最大值兜底。
  const skipScrollRestoreRef = useRef(false);
  useEffect(() => {
    // 321R7 B：「查看」触发的切 tab 不恢复旧滚动位置（目标由 highlightKey 滚动决定）
    if (skipScrollRestoreRef.current) { skipScrollRestoreRef.current = false; return; }
    const target = scrollPosRef.current[activeFilter] ?? 0;
    let tries = 0;
    let raf = 0;
    const attempt = () => {
      const max = Math.max(0, document.documentElement.scrollHeight - window.innerHeight);
      if (target <= max) { window.scrollTo(0, target); return; }
      if (tries++ < 10) { raf = requestAnimationFrame(attempt); }
      else { window.scrollTo(0, max); }
    };
    requestAnimationFrame(() => requestAnimationFrame(attempt));
    return () => cancelAnimationFrame(raf);
  }, [activeFilter]);

  // 通知栏残留修复（「退出 Moo 再进来不应看到旧通知」）：
  // 双信号在场跟踪（visibilitychange + IntersectionObserver 识别
  // iframe 被隐藏），返回时清空屏上通知、离开期间吞掉新通知。
  // 实现见 lib/pagePresence.ts。
  useEffect(() => installPresenceTracking(), []);
  // issue #39：页面可见时续期 UI 活性（隐藏/离开即停），后台据此决定
  // 是否跳过预热与降频镜像探针。
  useEffect(() => installUIHeartbeat(), []);

  // 321R7 B：「XX 安装成功」通知的「查看」——定位到刚装的应用。
  // highlightKey 置位后由列表组件滚动到该行并高亮，2.5s 后自动清除。
  const [highlightKey, setHighlightKey] = useState<string | null>(null);
  useEffect(() => {
    if (!highlightKey) return;
    const t = setTimeout(() => setHighlightKey(null), 2500);
    return () => clearTimeout(t);
  }, [highlightKey]);
  const handleViewApp = useCallback(async (appname: string) => {
    // 任务视图给的是裸 appname，大小写容错匹配（daemon 记账名可能大小写漂移）。
    // 0.6.346：同名多卡（dedup=all 下同一 appname 有多张源卡）必须**优先已安装
    // 那张**——旧实现取数组里第一张，实测点「1panel 安装成功」的「查看」会落到
    // 别的源的未装卡：tab 不切、目标卡在 2 万像素外、视口被甩到列表末尾，
    // 用户看到的就是「跳不过去 + 没有蓝色框选」。
    const pick = (list: AppInfo[]) => {
      const eq = (a: AppInfo) => (a.appname || '').toLowerCase() === (appname || '').toLowerCase();
      return list.find(a => eq(a) && a.installed)
        || list.find(eq)
        || null;
    };
    let found = pick(appsRef.current);
    if (!found) {
      // 刚装完目录可能尚未刷新（SSE 完成到前端 loadApps 之间）：重拉一次再定位。
      try { await loadAppsRef.current(false); } catch { /* 保持原列表 */ }
      await new Promise(r => setTimeout(r, 60));
      found = pick(appsRef.current);
    }
    if (!found) {
      toast.info('应用已在后台完成，但当前目录里还没有它——请稍后下拉刷新');
      return;
    }
    // 详情对话框开着 → 直接切到该应用的内容（比列表定位更直达）
    if (detailApp) { setDetailApp(found); setHighlightKey(found.key || found.appname); return; }
    // 清掉会隐藏该应用的搜索/分类过滤，再落到必定展示它的 tab
    if (searchInput) setSearchInput('');
    setActiveCategory(null);
    const target = found.installed ? 'installed' : 'all';
    if (activeFilterRef.current !== target) {
      skipScrollRestoreRef.current = true;
      switchFilter(target);
    }
    setHighlightKey(found.key || found.appname);
  }, [detailApp, searchInput, switchFilter]);

  // mutateAppOps：操作表的唯一写入口——ref 与 state 同时更新，
  // 事件处理里的守卫才能看到「刚刚提交」的操作（防同 tick 双提交）。
  const mutateAppOps = useCallback((fn: (m: Map<string, AppOperation>) => Map<string, AppOperation>) => {
    const next = fn(new Map(appOperationsRef.current));
    appOperationsRef.current = next;
    setAppOperations(next);
  }, []);

  // 命中「同一应用已有操作」时的统一反馈（此前静默 return，用户以为没点动）。
  // id 固定 → 连点只会刷新同一条提示，不会刷屏。
  const busyHint = useCallback((app: AppInfo) => {
    // 0.6.586：同名卡按 appname 找“是否在处理”，但进度只画在发起卡上（opForApp）。
    const op = busyOpForApp(appOperationsRef.current, app);
    const pct = op?.progress ? Math.round(op.progress) : 0;
    toast.info(`「${app.display_name}」正在处理中${pct > 0 ? `（${pct}%）` : ''}，请稍候`, {
      id: `busy-${app.appname}`,
    });
  }, []);

  const setAppOp = useCallback((key: string, op: AppOperation | null) => {
    mutateAppOps(prev => {
      if (op === null) {
        prev.delete(key);
      } else {
        // 新操作开始 → 解除上一轮取消留下的抑制
        suppressOpsRef.current.delete(key);
        prev.set(key, op);
      }
      return prev;
    });
  }, [mutateAppOps]);

  const pollForRestart = useCallback(() => {
    // Dedup: createSSEHandler and handleStoreUpdate may both call this.
    if (pollTimerRef.current) return;

    let retries = 0;
    const poll = async () => {
      pollTimerRef.current = null;
      try {
        await fetchStatus();
        window.location.reload();
      } catch {
        retries++;
        if (retries > 30) {
          setSelfUpdateState({ message: '重启超时，请手动刷新页面', progress: 100 });
          return;
        }
        setSelfUpdateState({ message: '正在重启...', progress: 100 });
        pollTimerRef.current = setTimeout(poll, 2000);
      }
    };
    pollTimerRef.current = setTimeout(poll, 2000);
  }, []);

  const translateStep = (step?: string) => {
      switch(step) {
          case 'downloading': return '正在下载...';
          case 'pulling': return '正在拉取镜像...';
          case 'installing': return '正在安装...';
          case 'verifying': return '正在验证...';
          case 'starting': return '正在启动...';
          case 'uninstalling': return '正在卸载...';
          default: return '处理中...';
      }
  };

  // 0.6.312 B2：去重策略同步（GET /api/dedup）——随每次列表刷新对齐服务端真值
  //（applyDedup 后回读；档位计数展示已按用户要求从菜单移除，仅保留策略回读）。
  const loadDedup = async () => {
    try {
      const d = await fetchDedupSummary();
      if (d) setDedupPolicy(d.policy);
    } catch { /* 端点不可用（旧版本）时静默 */ }
  };

  const loadApps = async (autoReload = true) => {
    try {
      const data = await fetchApps();
      // 稳定合并：内容未变的条目复用旧对象引用（见 lib/stableApps.ts）——
      // memo 化行跳过重渲染，无变化的全量刷新主线程开销从数百 ms 降到 ~ms。
      setApps(prev => stableApps(prev, data.apps).list);
      // 0.6.611：源视图下同步刷新「该源显式上下文」（目录重建后同一轮对齐；
      // 失败保持旧值/回落客户端过滤，不打断主列表）。
      if (sourceOnly?.id) {
        fetchApps(sourceOnly.id)
          .then(d => setSourceApps(d.apps || []))
          .catch(() => setSourceApps(null));
      }
      // 0.6.594（用户实报）：随机展示只在首屏数据到达时洗一次。此前每次 loadApps
      // （安装/更新/轮询/关详情）都重洗，装完应用退出详情后列表顺序整体跳变，
      // 用户找不到刚才那张卡。后续刷新沿用既有位次，新卡排末尾（rank 缺省）。
      if (!shuffledOnceRef.current && data.apps.length > 0) {
        shuffledOnceRef.current = true;
        setShuffleTick(t => t + 1);
      }
      setUpgradeAllowed(data.upgrade_allowed !== false);
      setLastCheck(data.last_check);
      loadDedup(); // 目录变了 → 去重策略回读（两档）
      void loadManualUpdates(); // 同理：目录刷新后手动处理队列可能已变（5 分钟节流）
      if (data.apps.length > 0) {
        setLoadStatus('loaded');
      } else if (!data.last_check && autoReload) {
        triggerReload();
      } else {
        setLoadStatus('loaded');
      }
    } catch (error) {
      console.error('Failed to load apps:', error);
      triggerReload();
    }
  };

  // 官方应用描述后台回填轮询：面板 app/list 不带 desc，后端首启后异步
  // 逐条 app/detail 回填（并发 8）。列表首屏官方卡无简介时，指数退避
  // 4s/8s/16s/32s（封顶 32s）静默重拉 /api/apps，直到描述出现（整轮
  // 封顶 20 次）。稳定合并：无变化的刷新复用旧引用、不触发 setApps，
  // 行级 memo 全跳过——此前固定 4s 拉全量 1.2MB 并整表重渲染，4G 手机
  // 上每次占主线程 200-600ms，点击落在窗口内就「卡一下」。
  const descPollsRef = useRef(0);
  useEffect(() => {
    if (loadStatus !== 'loaded') return;
    const missing = apps.some(a => a.source === 'fnos-official' && !a.description);
    if (!missing || descPollsRef.current >= 20) return;
    const delay = Math.min(4000 * 2 ** descPollsRef.current, 32000);
    const t = window.setTimeout(async () => {
      descPollsRef.current += 1;
      try {
        const data = await fetchApps();
        setApps(prev => {
          const m = stableApps(prev, data.apps);
          return m.changed ? m.list : prev;
        });
      } catch { /* 单次失败静默，下一轮再试 */ }
    }, delay);
    return () => window.clearTimeout(t);
  }, [apps, loadStatus]);

  // 启动/停用已安装应用（与 fnOS 应用中心同步）
  const [controlling, setControlling] = useState<string | null>(null);
  // loadApps 每次渲染都是新函数；handleControl 要稳定（供 memo 化列表使用），
  // 故经 ref 间接调用，避免把 loadApps 身份带进依赖数组。
  const loadAppsRef = useRef<(autoReload?: boolean) => Promise<void>>(() => Promise.resolve());
  loadAppsRef.current = loadApps;

  const handleControl = useCallback(async (app: AppInfo, action: 'start' | 'stop') => {
    setControlling(app.appname);
    try {
      await controlApp(app.appname, action);
      toast.success(action === 'start' ? `已启动「${app.display_name}」` : `已停用「${app.display_name}」`);
      await loadAppsRef.current();
      // 0.6.342：列表里点「启动」后 daemon 往往先报 starting，短暂停留在停止态；
      // 轮询轻量详情端点（约 1.6KB）直到状态离开过渡/停止态，再刷一次列表，
      // 让卡面从「启动中」及时变成「打开」（否则用户以为没反应）。
      if (action === 'start') {
        const key = app.key || app.appname;
        const t0 = Date.now();
        while (Date.now() - t0 < 20000) {
          await new Promise(r => setTimeout(r, 1200));
          try {
            const fresh = await fetchAppDetail(key);
            const st = fresh.status || '';
            if (st && st !== 'starting' && st !== 'stopping' && st !== 'stopped') break;
          } catch { /* 单次失败继续轮询 */ }
          if (Date.now() - t0 >= 20000) break;
        }
        await loadAppsRef.current();
      }
    } catch (e) {
      toast.error(e instanceof Error ? e.message : `${action === 'start' ? '启动' : '停用'}失败`);
    } finally {
      setControlling(null);
    }
  }, []);

  // 打开已安装应用的 Web UI（与 fnOS 应用中心"打开"按钮同机制）：
  // 内嵌 fnOS Web UI（microApp 桥可用）时走壳窗口 openApp(serviceName)
  // 在壳内任务标签页打开 —— 原生应用中心同款行为；
  // 独立打开 :38011（桥不可用）时降级为新浏览器标签打开应用 URL。
  const handleOpenApp = useCallback(async (app: AppInfo) => {
    // App Store 风格单一"打开"按钮：应用未运行时先自动启动，轮询到 running 再打开。
    // 注意：应用停止时 daemon 不下发 web 字段（web_port/web_service_name 均为空），
    // 启动成功后必须用重新拉取的最新记录解析打开目标。
    let target = app;
    if (app.status && app.status !== 'running' && app.status !== 'nostart' && (app.start_stop ?? true)) {
      try {
        toast.info(`「${app.display_name}」尚未运行，正在启动后打开…`);
        await controlApp(app.appname, 'start');
        const t0 = Date.now();
        let fresh: AppInfo | undefined;
        let running = false;
        while (Date.now() - t0 < 30000) {
          await new Promise(r => setTimeout(r, 2000));
          try {
            const res = await fetchApps();
            fresh = (res.apps || []).find(a => a.appname === app.appname);
            if (fresh) {
              if (fresh.status === 'running') { running = true; break; }
              if (fresh.status === 'stopped') break; // 启动后又回落到 stopped，视为失败
            }
          } catch { /* 单次拉取失败继续轮询 */ }
        }
        await loadAppsRef.current();
        if (!running) {
          toast.error(`「${app.display_name}」未能及时运行，请稍后重试`);
          return;
        }
        if (fresh) target = fresh;
      } catch (e) {
        toast.error(e instanceof Error ? e.message : '启动失败，无法打开');
        return;
      }
    }
    if (target.web_service_name) {
      const ok = await openAppInShell(target.web_service_name);
      if (ok) return;
    }
    const url = appWebUrl(target);
    if (!url) {
      toast.error(`「${target.display_name}」没有可打开的 Web 界面`);
      return;
    }
    // 公网上下文（FN Connect / 公网 IP / 自建域名，飞牛 app 公网入口即此类）：
    // 桥不可用（独立标签页访问 /app/moo/）时，端口型 URL（公网入口不转发
    // 应用端口）/ 指向局域网地址的 web_url 必然不可达 → 不开死标签页。
    // 内网（私网 IP / .local）不触发此分支。
    //
    // 两种环境的处理（实测差异，勿混）：
    // - 浏览器：有真实 Web 会话 → 新标签开飞牛主页，在主页点该应用即可
    //   （平台壳按 fnDomain 子域名打开，与主页行为一致）。
    // - 飞牛 App WebView：无有效 Web 会话（主页 SPA 会自己路由到 /login，
    //   12:33 日志实锤），且 app 为顶层直载 /app/moo/、无 iframe 桥 →
    //   任何「带用户去主页」的动作都是登录陷阱。只给明确指引：回 app
    //   主界面点该应用图标（原生路径）。不做 window.open、不做页面跳转。
    if (isPublicAccessContext() && !urlReachableInPublicContext(target, url)) {
      if (isFnOSAppWebview()) {
        toast.warning(
          `「${target.display_name}」当前访问方式下无法在 Moo 内直接打开`,
          {
            description:
              '请返回飞牛 App 主界面，点击该应用的图标打开（App 内走的是平台原生通道）。',
            duration: 8000,
          },
        );
      } else {
        toast.warning(
          `公网访问下「${target.display_name}」需从飞牛主页打开`,
          {
            description:
              '已为你打开主页，在那里点击该应用即可。若仍打不开，请在 系统设置→远程访问 中确认该应用配置了外链访问。',
            duration: 6000,
          },
        );
        window.open(`${window.location.origin}/`, '_blank', 'noopener');
      }
      return;
    }
    window.open(url, '_blank', 'noopener');
  }, []);

  const triggerReload = () => {
    // Cancel any in-flight reload SSE before starting a new one.
    reloadHandleRef.current?.cancel();

    setLoadStatus('retrying');
    setLoadMessages([]);
    reloadInStreamErrorRef.current = false;

    // 0.6.325 H3(E2)：后端 reloadSSE 只发 refresh/done/error 三种 step
    // （store_routes.go reloadSSE）——此前按 trying/failed/success 维护
    // 逐源进度行是死分支（永不触发），且 error 只读 message（后端只带
    // error 键）恒加空行、「网络连接失败」硬编码顶替真实原因。
    // 现按后端实际协议消费：refresh=进行中轻提示、done=成功、
    // error=显示后端原文并防 .catch 二次追加。
    const handle = reloadApps((data) => {
      if (data.step === 'refresh') {
        setLoadMessages(prev => [...prev, { text: data.message || '刷新应用源…', status: 'info' }]);
      } else if (data.step === 'done') {
        setLoadMessages(prev => [...prev, { text: data.message || '已刷新', status: 'success' }]);
        loadApps(false);
      } else if (data.step === 'error') {
        reloadInStreamErrorRef.current = true;
        setLoadMessages(prev => [...prev, { text: data.error || data.message || '刷新失败', status: 'error' }]);
        setLoadStatus('failed');
      }
    });
    reloadHandleRef.current = handle;

    handle.promise.catch((err: unknown) => {
      if (reloadInStreamErrorRef.current) return; // 流内 error 已展示后端原文
      const m = err instanceof Error && err.message && !(err instanceof TypeError)
        ? err.message // HTTP 错误体原文（requireAdmin 403 等）
        : '网络连接失败'; // fetch 网络层失败（TypeError）用通用文案
      setLoadStatus('failed');
      setLoadMessages(prev => [...prev, { text: m, status: 'error' }]);
    }).finally(() => {
      if (reloadHandleRef.current === handle) {
        reloadHandleRef.current = null;
      }
    });
  };

  const createSSEHandler = useCallback((app: AppInfo, operation: 'install' | 'update' | 'uninstall'): SSECallback => (data) => {
    const appname = app.appname;
    const key = appOpKey(app); // 0.6.586：进度只落在发起卡（源+appname）
    // 0.6.590（用户实报「取消后 UI 反应很慢、一直提示」）：取消是本地先行确认的，
    // 后端真正停下前还会继续推 running 事件——这段时间直接丢弃，免得卡片弹回
    // 「下载中 xx%」。收到终态事件即解除抑制。
    const supAt = suppressOpsRef.current.get(key);
    if (supAt && Date.now() - supAt < 120000) {
      if (data.step === 'canceled' || data.step === 'done' || data.step === 'error') {
        suppressOpsRef.current.delete(key);
        if (data.step !== 'canceled') loadApps();
      }
      return;
    }
    // 0.6.587：服务端事件带 op id → 记到当前操作上，供「取消」调 /api/ops/{id}/cancel。
    const opId = typeof (data as { id?: string }).id === 'string' ? (data as { id?: string }).id : undefined;
    if (opId) {
      const cur = appOperationsRef.current.get(key);
      if (cur && cur.id !== opId) setAppOp(key, { ...cur, id: opId });
    }

    if (data.step === 'self_update') {
      setSelfUpdateActive(true);
      selfUpdateActiveRef.current = true;
      selfUpdateRestartSeenRef.current = true;
      setSelfUpdateState({ message: data.message || '商店正在更新，请稍候...', progress: 100 });
      pollForRestart();
      return;
    }

    if (data.step === 'error') {
      // 0.6.616（B1）：后端 busy=true + existing_op =「同一应用已有操作在跑」，
      // 本次提交被拒但**不是失败**（用户连点同名卡/另一源的同名卡时最常遇到）。
      // 进度层切到那条操作（client 会继续跟随它，直到它自己的 done/error），
      // 并明确告诉用户「已切换到该进度」——此前这里直接报错，用户以为操作失败。
      if (data.busy === true && data.existing_op) {
        setAppOp(key, {
          id: data.existing_op,
          step: 'starting',
          progress: 0,
          message: '已有同应用操作在进行，已切换到该进度',
        });
        toast.info(`「${app.display_name}」已有操作在进行，已切换到该进度`, {
          id: `busy-switch-${app.appname}`,
        });
        return;
      }
      // 0.6.5xx：官方 cloud 升级需要「升级确认」（向导必填项）——后端随 error
      // 事件带 detail.wizard_required（含完整向导定义），这里弹窗收集参数重试，
      // 不当作失败上报（此前用户只会看到「需要先完成升级确认（必填：xxx）」文本）。
      if (operation === 'update' && data.detail?.kind === 'wizard_required' && data.detail.wizard) {
        updateDetailHandledRef.current = true;
        setAppOp(key, null);
        setUpdateWizardApp(app);
        setUpdateWizardDef(data.detail.wizard);
        setUpdateWizardMissing(data.detail.missing ?? []);
        return;
      }
      // 依赖占用（平台 16006）/ 许可协议（平台要求交互同意）：给出可执行动作，
      // 不再是「请先停用后再升级」这句让用户自己去猜的话。
      if (operation === 'update' && data.detail
          && (data.detail.kind === 'dependency_blocked' || data.detail.kind === 'license_required')) {
        updateDetailHandledRef.current = true;
        setAppOp(key, null);
        setUpdateBlocked({ app, detail: data.detail });
        return;
      }
      const lastStep = appOperationsRef.current.get(key)?.step || 'starting';
      toast.error(data.message || data.error || '发生未知错误', {
        duration: 8000, // 带「上报」操作的错误通知留足点击时间，其余通知 3 秒自动消失
        action: {
          label: '上报',
          onClick: () => setReportTarget({ app: appname, step: lastStep, error: data.message || data.error || '发生未知错误' })
        }
      });
      uninstallPurgeRef.current.delete(key);
      setAppOp(key, null);
      loadApps();
      return;
    }

    if (data.step === 'canceled') {
      // 0.6.587：后端真取消后的终态（此前只断 SSE，前端无从得知）。
      canceledKeysRef.current.add(key);
      setAppOp(key, null);
      toast.info('已取消下载');
      loadApps();
      return;
    }

    if (data.step === 'done') {
      setAppOp(key, null);
      loadApps();
      // 0.6.664（用户实报：更新完「需手动处理」横幅还残留）：操作终态立即
      // 强制回读队列，不等 5 分钟节流——后端已按已装版本剔除已解决条目。
      void loadManualUpdates(true);

      if (operation === 'uninstall') {
        // 0.6.615：明确告诉用户数据到底删没删（deleteData 只影响这一步，不影响卸载本身）。
        const purged = uninstallPurgeRef.current.delete(key);
        toast.success(purged ? `${app.display_name} 已卸载并删除数据` : `${app.display_name} 已卸载（数据已保留）`);
      }
      // 安装/更新成功不再弹大弹窗（0.6.119 用户定稿「安装成功的这个大弹窗就不要了」）：
      // 顶部通知栏统一提示「XX 安装成功」（BackgroundTasksIndicator 监听任务终态）。
      return;
    }

    // 0.6.685：依赖方停用/恢复的明确名称提示（借鉴 FnDepot 0.9.1），只加提示不改流程。
    const depNotice = dependencyProgressToast(data.message);
    if (depNotice) {
      const dedupe = `${opId || key}:${depNotice.text}`;
      if (!depToastSeenRef.current.has(dedupe)) {
        depToastSeenRef.current.add(dedupe);
        if (depToastSeenRef.current.size > 64) depToastSeenRef.current.clear();
        if (depNotice.kind === 'success') toast.success(depNotice.text);
        else if (depNotice.kind === 'error') toast.error(depNotice.text, { duration: depNotice.duration ?? 8000 });
        else toast.info(depNotice.text);
      }
    }

    setAppOp(key, {
      id: opId || appOperationsRef.current.get(key)?.id,
      step: data.step || 'processing',
      // 0.6.589：后端推断的阶段（download = 可取消），见 canCancelOp
      phase: (data as { phase?: string }).phase,
      progress: data.progress || 0,
      message: data.message || translateStep(data.step),
      speed: data.speed,
      downloaded: data.downloaded,
      total: data.total,
    });
  }, [setAppOp, loadApps, loadManualUpdates]);

  const handleCheck = async () => {
    setChecking(true);
    try {
      await triggerCheck();
      await loadApps();
    } catch (error) {
      console.error('Check failed:', error);
      toast.error('检查更新失败');
    } finally {
      setChecking(false);
    }
  };

  const runInstall = useCallback(async (app: AppInfo, wizard?: WizardParam[], panel?: PanelInstallParams, bypassConflict = false, allowUserAuthorizationPaths?: boolean) => {
    const key = appOpKey(app);
    // Guard: prevent double-trigger overwriting an in-flight operation's cancel handle.
    if (busyOpForApp(appOperationsRef.current, app)) { busyHint(app); return; }

    // 冲突对话框重入（bypassConflict）沿用首次决策；否则记录本次决策（含 undefined）。
    const allowUserAuthPaths = bypassConflict
      ? pendingUserAuthPathsRef.current
      : allowUserAuthorizationPaths;
    if (!bypassConflict) pendingUserAuthPathsRef.current = allowUserAuthorizationPaths;

    // 0.6.312 B2：安装冲突（同名组已有已装卡）→ 四分支对话框显式裁决
    //（bypassConflict = 用户在对话框里已裁决「仍要安装」）。
    const conflict = app.install_conflict;
    if (conflict && !bypassConflict) {
      setInstallConflict({ app, branch: conflict as InstallConflictBranch });
      return;
    }

    const handler = createSSEHandler(app, 'install');
    const handle = installApp(key, handler, wizard, panel, allowUserAuthPaths);
    setAppOp(key, {
      step: 'starting',
      progress: 0,
      message: `正在安装 ${app.display_name}...`,
      cancel: handle.cancel,
    });

    try {
      await handle.promise;
      if (canceledKeysRef.current.delete(key)) {
        setAppOp(key, null);
        return;
      }
    } catch (error) {
      if (error instanceof DOMException && error.name === 'AbortError') {
        toast.info('已取消');
        setAppOp(key, null);
        return;
      }
      // Self-update path: backend kills itself; SSE drop is expected ONLY
      // after we have actually seen the 'self_update' event.
      // pollForRestart() (started by self_update event) handles recovery.
      if (selfUpdateRestartSeenRef.current) {
        return;
      }
      // 详情类失败已被弹窗接管（createSSEHandler 里置位）：不报错
      if (updateDetailHandledRef.current) {
        updateDetailHandledRef.current = false;
        setAppOp(key, null);
        loadApps();
        return;
      }
      // SSE_RESUME（2026-11-21）：连接中断，但服务端操作仍在后台继续——不再报
      // 「更新请求失败 / Load failed」，改为提示 + 延迟刷新目录（3s / 10s 各一次）。
      const bg = error as { background?: boolean; opId?: string } | null;
      if (bg && bg.background === true) {
        toast.info('连接中断，操作仍在后台继续，正在刷新…');
        setAppOp(key, null);
        window.setTimeout(() => { void loadApps(); }, 3000);
        window.setTimeout(() => { void loadApps(); }, 10000);
        return;
      }
      console.error(error);
      toast.error('安装请求失败', {
        action: {
          label: '上报',
          onClick: () => setReportTarget({ app: app.appname, step: 'request', error: error instanceof Error ? error.message : String(error) })
        }
      });
      // 0.6.312：同 handleUpdate——即时失败时 finally 的 ref 检查会跳过
      // loadApps，这里补一次确定性重拉（badge/目录状态自愈）
      loadApps();
    } finally {
      // 失败/中断路径清掉「删除数据」标记，避免下次卸载误报「已删除数据」。
      uninstallPurgeRef.current.delete(key);
      const hadOperation = appOperationsRef.current.has(key);
      mutateAppOps(prev => {
        if (prev.has(key)) prev.delete(key);
        return prev;
      });
      // Skip loadApps during self-update: the server is restarting and the
      // poll-then-reload flow will refresh the entire page anyway.
      if (hadOperation && !selfUpdateActiveRef.current) {
        loadApps();
      }
    }
  }, [createSSEHandler, setAppOp]);

  /** 0.6.321r6 方案2：安装主流程（源级向导收集后 / 无源级向导时直达）：
      先下载——stage SSE 推送 FPK 下载进度（详情页进度胶囊+列表行可见，可取消）；
      下载完成再查向导定义（包已落缓存，毫秒级）→ 有则弹就绪态 WizardDialog
      （其 onConfirm 合并 pending 源参数），无则直接 runInstall（进度无缝续接）。
      相比 0.6.269 的「先探测向导（静默下载）后弹窗」：下载阶段进度可见、
      失败提前暴露（不再白等数分钟后才报错）、向导页出现即零等待。 */
  const continueInstall = useCallback(async (app: AppInfo) => {
    const pending = pendingSourceParamsRef.current;
    const appname = app.appname;
    const key = appOpKey(app);
    if (busyOpForApp(appOperationsRef.current, app)) { busyHint(app); return; }
    const handler = createSSEHandler(app, 'install');
    const handle = stageApp(key, handler);
    setAppOp(key, {
      step: 'starting',
      progress: 0,
      message: `正在下载 ${app.display_name}…`,
      cancel: handle.cancel,
    });
    try {
      await handle.promise;
      if (canceledKeysRef.current.delete(key)) {
        setAppOp(key, null);
        return;
      }
    } catch (error) {
      if (error instanceof DOMException && error.name === 'AbortError') {
        toast.info('已取消');
        setAppOp(key, null);
        return;
      }
      console.error(error);
      // 0.6.587：stage 失败（如 501「官方云通道无需独立下载阶段」/网络错误）必须清掉操作态，
      // 否则胶囊永远停在「正在下载… 0%」且没有取消入口（用户实报）。
      setAppOp(key, null);
      toast.error(error instanceof Error && error.message ? error.message : '下载失败', {
        action: {
          label: '上报',
          onClick: () => setReportTarget({ app: appname, step: 'stage', error: error instanceof Error ? error.message : String(error) })
        }
      });
      loadApps();
      return;
    }
    // 下载完成 → 查向导定义（缓存命中毫秒级）。探测失败不得阻塞安装，
    // 任何意外都回落直装（与 0.6.269 行为一致）。
    let w: AppWizard | null = null;
    try {
      w = await fetchWizard(key);
    } catch {
      w = null;
    }
    const wizError = w?.error;
    if (wizError && wizError.trim()) {
      // 0.6.684：/wizard 在黑名单 / appname 守卫 / 暂存或取向导失败时返回 HTTP 200
      // {has_wizard:false, error:"..."}；必须提示并中止安装，不能忽略 error 继续
      // runInstall（会二次下载后再报错）。
      setAppOp(key, null);
      setWizardApp(null);
      setWizardDef(null);
      setWizardLoading(false);
      setPanelWizardParams(null);
      pendingSourceParamsRef.current = [];
      toast.error(wizError, {
        duration: 8000,
        action: {
          label: '上报',
          onClick: () => setReportTarget({ app: appname, step: 'wizard', error: wizError })
        }
      });
      return;
    }
    if (wizardNeedsDialog(w, 'install')) {
      // FPK 自带向导 / 授权范围确认：源向导值已暂存 ref，WizardDialog onConfirm 处合并
      setWizardApp(app);
      setWizardDef(w);
      setWizardLoading(false);
      setPanelWizardParams(null);
      return;
    }
    setWizardApp(null);
    setWizardDef(null);
    setWizardLoading(false);
    setPanelWizardParams(null);
    pendingSourceParamsRef.current = [];
    void runInstall(app, pending.length ? pending : undefined);
  }, [createSSEHandler, setAppOp, runInstall, loadApps]);

  // 0.6.312 B2：冲突对话框「仍要安装」——bypass 裁决重入安装流
  //（向导参数沿用 continueInstall 暂存值，若已收集）。
  const proceedConflictInstall = useCallback(() => {
    if (!installConflict) return;
    const app = installConflict.app;
    const pending = pendingSourceParamsRef.current;
    setInstallConflict(null);
    void runInstall(app, pending && pending.length ? pending : undefined, undefined, true);
  }, [installConflict, runInstall]);

  /** 0.6.595：官方应用（fnos-official）安装主流程 = 与社区通道一致
      「先下载 → 再弹安装确认（卷/依赖）→ 平台向导 → 安装」。
      用户原话（2026-11-30）：「社区先走下载再弹向导页面 飞牛官方先弹向导再走下载安装
      这个也要修 下下载再弹向导 安装」。
      先跑 stage SSE（后端走 app-center daemon 下载，进度 5→90，卡片/详情可见、可取消），
      下载完成后才拉 panel-detail 弹确认框；确认后的向导由后端幂等快路径秒回，
      不会二次下载。 */
  const continueOfficialInstall = useCallback(async (app: AppInfo) => {
    const appname = app.appname;
    const key = appOpKey(app);
    if (busyOpForApp(appOperationsRef.current, app)) { busyHint(app); return; }
    const handler = createSSEHandler(app, 'install');
    const handle = stageApp(key, handler);
    setAppOp(key, {
      step: 'starting',
      progress: 0,
      message: `正在下载 ${app.display_name}…`,
      cancel: handle.cancel,
    });
    try {
      await handle.promise;
      if (canceledKeysRef.current.delete(key)) {
        setAppOp(key, null);
        return;
      }
    } catch (error) {
      if (error instanceof DOMException && error.name === 'AbortError') {
        toast.info('已取消');
        setAppOp(key, null);
        return;
      }
      console.error(error);
      // 下载失败必须清掉操作态（否则胶囊停在「正在下载… 0%」且无取消入口）。
      setAppOp(key, null);
      toast.error(error instanceof Error && error.message ? error.message : '下载失败', {
        action: {
          label: '上报',
          onClick: () => setReportTarget({ app: appname, step: 'stage', error: error instanceof Error ? error.message : String(error) })
        }
      });
      loadApps();
      return;
    }
    setAppOp(key, null);
    // 包已落盘 → 才弹安装确认（卷/依赖）。详情失败必须提示而不是静默回退
    //（回退到 FPK 通道会 404/死循环，无意义）。
    setPanelApp(app);
    setPanelLoading(true);
    setPanelDetail(null);
    try {
      const d = await fetchPanelDetail(appname);
      setPanelDetail(d);
    } catch (err) {
      setPanelApp(null);
      setPanelLoading(false);
      toast.error(err instanceof Error ? err.message : '获取官方应用详情失败');
      return;
    }
    setPanelLoading(false);
  }, [createSSEHandler, setAppOp, loadApps]);

  const handleInstall = useCallback(async (app: AppInfo) => {
    if (busyOpForApp(appOperationsRef.current, app)) { busyHint(app); return; }

    // 官方应用中心源：走面板 cloud 通道。0.6.595 起与社区同一节奏——
    // 先下载（进度可见、可取消），下载完成才弹卷/依赖确认框。
    // 失败必须提示而不是静默回退（回退到 FPK 通道会 404/死循环，无意义）。
    if (app.source === 'fnos-official') {
      void continueOfficialInstall(app);
      return;
    }

    // 0.6.269：源声明了向导字段（moo.json wizard.fields）→ 先收集再走安装流
    if (app.wizard?.fields?.length) {
      pendingSourceParamsRef.current = [];
      setSourceWizardApp(app);
      return;
    }
    void continueInstall(app);
  }, [continueInstall, continueOfficialInstall]);

  const handleUpdate = useCallback(async (app: AppInfo, wizard?: WizardParam[], stopDeps?: boolean, allowUserAuthorizationPaths?: boolean) => {
    const key = appOpKey(app);
    if (busyOpForApp(appOperationsRef.current, app)) { busyHint(app); return; }

    const handler = createSSEHandler(app, 'update');
    // 0.6.547：stopDeps 交给后端在同一个操作里完成「停依赖→升级→恢复」，
    // 不再由前端逐个 stop（关浏览器/SSE 中断时前端没有机会恢复）。
    const handle = updateApp(key, handler, wizard, stopDeps, allowUserAuthorizationPaths);
    setAppOp(key, {
      step: 'starting',
      progress: 0,
      message: `正在更新 ${app.display_name}...`,
      cancel: handle.cancel,
    });

    try {
      await handle.promise;
      if (canceledKeysRef.current.delete(key)) {
        setAppOp(key, null);
        return;
      }
    } catch (error) {
      if (error instanceof DOMException && error.name === 'AbortError') {
        toast.info('已取消');
        setAppOp(key, null);
        return;
      }
      if (selfUpdateRestartSeenRef.current) {
        return;
      }
      // 详情类失败已被弹窗接管（createSSEHandler 里置位）：不报错
      if (updateDetailHandledRef.current) {
        updateDetailHandledRef.current = false;
        setAppOp(key, null);
        loadApps();
        return;
      }
      // SSE_RESUME（2026-11-21）：连接中断，但服务端操作仍在后台继续——不再报
      // 「更新请求失败 / Load failed」，改为提示 + 延迟刷新目录（3s / 10s 各一次）。
      const bg = error as { background?: boolean; opId?: string } | null;
      if (bg && bg.background === true) {
        toast.info('连接中断，操作仍在后台继续，正在刷新…');
        setAppOp(key, null);
        window.setTimeout(() => { void loadApps(); }, 3000);
        window.setTimeout(() => { void loadApps(); }, 10000);
        return;
      }
      console.error(error);
      // 0.6.5xx：把后端原文带到主提示上（此前 409「没有可更新的更高版本」
      // 只显示成「更新请求失败」，用户不知道原因；原文只藏在「上报」弹窗里）。
      const failReason = error instanceof Error && error.message ? error.message : String(error);
      toast.error('更新请求失败', {
        description: failReason,
        duration: 8000,
        action: {
          label: '上报',
          onClick: () => setReportTarget({ app: app.appname, step: 'request', error: failReason })
        }
      });
      // 0.6.312：409「没有可更新的更高版本」等即时失败——finally 的
      // loadApps 依赖 appOperationsRef（render 才同步），快失败时 ref 还是
      // 旧值被跳过 → badge 残留，用户循环点击。这里补一次确定性重拉。
      loadApps();
    } finally {
      // 失败/中断路径清掉「删除数据」标记，避免下次卸载误报「已删除数据」。
      uninstallPurgeRef.current.delete(key);
      const hadOperation = appOperationsRef.current.has(key);
      mutateAppOps(prev => {
        if (prev.has(key)) prev.delete(key);
        return prev;
      });
      if (hadOperation && !selfUpdateActiveRef.current) {
        loadApps();
      }
    }
  }, [createSSEHandler, setAppOp]);

  // 卸载 = 破坏性操作：⋯ 菜单内「卸载」点一次变红、再点一次才执行（0.6.536 用户令：
  // 不再弹 AlertDialog，改为与设置页删除同款二次确认）。
  const performUninstall = useCallback(async (app: AppInfo, deleteData: boolean) => {
    const key = appOpKey(app);
    const handler = createSSEHandler(app, 'uninstall');
    if (deleteData) uninstallPurgeRef.current.add(key);
    else uninstallPurgeRef.current.delete(key);

    setAppOp(key, {
      step: 'uninstalling',
      progress: 0,
      message: deleteData
        ? `正在卸载 ${app.display_name}（并删除数据）...`
        : `正在卸载 ${app.display_name}...`,
    });

    const handle = uninstallApp(key, handler, deleteData);

    try {
      await handle.promise;
    } catch (error) {
      if (error instanceof DOMException && error.name === 'AbortError') {
        toast.info('已取消');
        setAppOp(key, null);
        return;
      }
      // SSE_RESUME（审计 G2）：卸载同样可能断流——操作在后台跑完时不再报「卸载请求失败」。
      const bg = error as { background?: boolean; opId?: string } | null;
      if (bg && bg.background === true) {
        toast.info('连接中断，卸载仍在后台继续，正在刷新…');
        setAppOp(key, null);
        window.setTimeout(() => { void loadApps(); }, 3000);
        window.setTimeout(() => { void loadApps(); }, 10000);
        return;
      }
      console.error(error);
      toast.error('卸载请求失败', {
        action: {
          label: '上报',
          onClick: () => setReportTarget({ app: app.appname, step: 'request', error: error instanceof Error ? error.message : String(error) })
        }
      });
    } finally {
      // 失败/中断路径清掉「删除数据」标记，避免下次卸载误报「已删除数据」。
      uninstallPurgeRef.current.delete(key);
      const hadOperation = appOperationsRef.current.has(key);
      mutateAppOps(prev => {
        if (prev.has(key)) prev.delete(key);
        return prev;
      });
      if (hadOperation) {
        loadApps();
      }
    }
  }, [createSSEHandler, setAppOp]);

  const handleUninstall = useCallback((app: AppInfo) => {
    // 0.6.615：先弹窗二选一，再由弹窗回调真正执行卸载。
    // 0.6.685：打开弹窗即异步取依赖提醒；失败/超时保持空清单，绝不阻断卸载。
    const seq = ++uninstallImpactSeqRef.current;
    setUninstallTarget(app);
    setUninstallImpact(null);
    void fetchUninstallImpact(app.key).then(
      (impact) => {
        if (uninstallImpactSeqRef.current === seq) setUninstallImpact(impact);
      },
      () => undefined,
    );
  }, []);

  const closeUninstallDialog = useCallback(() => {
    uninstallImpactSeqRef.current += 1;
    setUninstallTarget(null);
    setUninstallImpact(null);
  }, []);

  const handleCancelOp = useCallback((app: AppInfo) => {
    // 0.6.590（用户实报「每次取消 UI 反应都很慢、一直提示」）：本地先清态——按钮
    // 立刻消失、进度立刻停，再后台通知后端真取消；失败才回滚提示。
    const key = appOpKey(app);
    const op = opForApp(appOperationsRef.current, app);
    if (!op) return;
    const id = op.id;
    const abort = op.cancel;
    canceledKeysRef.current.add(key);
    suppressOpsRef.current.set(key, Date.now());
    setAppOp(key, null);
    toast.info('已取消下载');
    loadApps();
    if (id) {
      void cancelOp(id).then(
        () => undefined,
        (e) => {
          suppressOpsRef.current.delete(key);
          toast.error(e instanceof Error ? e.message : '取消失败');
          loadApps();
        },
      );
      return;
    }
    // 还没拿到 opID（SSE 首帧未到）：退回本地 abort，服务端操作随后由终态事件收尾。
    abort?.();
  }, [setAppOp, loadApps]);

  const handleIgnoreUpdate = useCallback(async (app: AppInfo) => {
    try {
      await ignoreUpdate(app.appname);
      await loadApps();
      toast.success(`${app.display_name} 已忽略更新`);
    } catch {
      toast.error('忽略更新失败');
    }
  }, []);

  const handleUnignoreUpdate = useCallback(async (app: AppInfo) => {
    try {
      await unignoreUpdate(app.appname);
      await loadApps();
      toast.success(`${app.display_name} 已取消忽略更新`);
    } catch {
      toast.error('取消忽略更新失败');
    }
  }, []);

  // 0.6.326 应用溯源：禁用/恢复（列表/搜索/推荐隐藏；已安装卡与详情保留=可恢复）。
  // key 用卡片 key（外部源应用为 appname@源名，接口内已 encodeURIComponent）。
  const handleToggleHide = useCallback(async (app: AppInfo) => {
    const key = app.key || app.appname;
    // 0.6.326 修正：入参 `user_hidden` 的语义 = **目标态**（详情对话框按本次
    // 点击算出 next 后传入，连点也能正确来回切，不受陈旧快照影响）。
    // 初版这里当作「当前态」解读 → 点击实际发出的是反向请求（禁用变取消禁用），
    // 落库失败而 UI 因本地即时回显显示「已禁用」，E2E D6 抓出。
    const wantHidden = !!app.user_hidden;
    try {
      if (wantHidden) {
        await hideApp(key);
        toast.success(`${app.display_name} 已禁用`);
      } else {
        await unhideApp(key);
        toast.success(`${app.display_name} 已恢复显示`);
      }
      await loadApps();
    } catch (e) {
      toast.error(e instanceof Error ? e.message : (wantHidden ? '禁用失败' : '恢复失败'));
    }
  }, []);

  // 收藏：key→Set 派生（O(1) 查询，行/卡 memo 依赖稳定）
  const favoriteSet = useMemo(() => new Set(favoriteKeys), [favoriteKeys]);
  const favoriteKeysRef = useRef(favoriteKeys);
  favoriteKeysRef.current = favoriteKeys;
  // 收藏列表（发现页）：按收藏先后排序；目录中已不存在的 key 静默跳过。
  const favoriteApps = useMemo(() => {
    if (favoriteKeys.length === 0) return [] as AppInfo[];
    const byKey = new Map(apps.map(a => [a.key || a.appname, a]));
    const out: AppInfo[] = [];
    for (const k of favoriteKeys) {
      const a = byKey.get(k);
      if (a) out.push(a);
    }
    return out;
  }, [favoriteKeys, apps]);
  // 忽略更新（发现页，0.6.181）：更新信号被忽略的已装应用（后端
  // update_ignored 标记；has_update 已在目录层置假，更新列表/角标不再出现）。
  const ignoredApps = useMemo(() => apps.filter(a => a.update_ignored), [apps]);
  // 0.6.326-ui 应用溯源：被「禁用」的应用——已从列表/搜索/推荐隐藏，
  // 在发现页「禁用列表」区集中找回（行内「恢复」一键解除；详情页同入口）。
  const hiddenApps = useMemo(() => apps.filter(a => a.user_hidden), [apps]);

  const handleToggleFavorite = useCallback((app: AppInfo) => {
    const key = app.key || app.appname;
    if (!key) return;
    // 乐观更新（星标即时反馈），完成后以后端权威集合校准，失败回滚。
    const prev = favoriteKeysRef.current;
    const willFavor = !prev.includes(key);
    setFavoriteKeys(willFavor ? [...prev, key] : prev.filter(k => k !== key));
    toggleFavorite(key)
      .then(res => setFavoriteKeys(res.favorites && res.favorites.length > 0 ? res.favorites : []))
      .catch(() => {
        setFavoriteKeys(prev);
        toast.error('收藏操作失败，请重试');
      });
  }, []);

  const handleStoreUpdate = useCallback(async () => {
    setSelfUpdateActive(true);
    selfUpdateActiveRef.current = true;
    selfUpdateErrorSeenRef.current = false;
    setSelfUpdateState({ message: '正在更新商店...', progress: 0 });

    const handle = triggerStoreUpdate((data) => {
      if (data.step === 'self_update') {
        selfUpdateRestartSeenRef.current = true;
        setSelfUpdateState({ message: '商店正在重启...', progress: 100 });
        pollForRestart();
        return;
      }
      if (data.step === 'error') {
        // 0.6.325 H2(E1)：后端 store-update 的错误事件只带 `error` 键
        // （self_update.go 全部出口，无 message）——此前只读 message
        // 恒显示笼统「商店更新失败」，真实原因（已是最新版/探测失败/
        // 校验失败…）全被吞。对齐 322 模式：error 优先、message 次之。
        toast.error(data.error || data.message || '商店更新失败');
        selfUpdateErrorSeenRef.current = true;
        setSelfUpdateActive(false);
        selfUpdateActiveRef.current = false;
        setSelfUpdateState(null);
        return;
      }
      setSelfUpdateState({
        message: data.message || '正在更新商店...',
        progress: data.progress || 0,
        speed: data.speed,
        downloaded: data.downloaded,
        total: data.total,
      });
    });

    try {
      await handle.promise;
    } catch (error) {
      if (error instanceof DOMException && error.name === 'AbortError') return;
      // Only suppress the toast if the backend actually emitted the self_update
      // event - otherwise pre-SSE failures (HTTP 409, network errors) would be
      // silently swallowed and the overlay would be stuck at 0% forever.
      if (selfUpdateRestartSeenRef.current || selfUpdateErrorSeenRef.current) {
        return; // 流内终态已提示过（restart 或 error 原文），不再补弹
      }
      console.error(error);
      // 0.6.325 H2：streamSSE 对 HTTP 错误体/流内 error 事件都携后端原文
      // reject，直接展示，不再一律顶替成「商店更新失败」。
      toast.error(error instanceof Error && error.message ? error.message : '商店更新失败');
      setSelfUpdateActive(false);
      selfUpdateActiveRef.current = false;
      setSelfUpdateState(null);
    }
  }, []);

  // 随机排序权重（322R4 回退到 0.6.321 最早态 / 320 风格 Fisher-Yates）：洗牌当前
  // 应用列表，key → 随机位次。故意只依赖 shuffleTick——洗牌时机 = 每次 loadApps
  // 成功（见 setShuffleTick），同一次会话内顺序稳定（切 tab 返回不重洗）。
  const appsRef = useRef<AppInfo[]>(apps);
  appsRef.current = apps;
  const shuffledRank = useMemo(() => {
    const arr = appsRef.current.map(a => a.key || a.appname);
    for (let i = arr.length - 1; i > 0; i--) {
      const j = Math.floor(Math.random() * (i + 1));
      [arr[i], arr[j]] = [arr[j], arr[i]];
    }
    const rank = new Map<string, number>();
    arr.forEach((n, idx) => rank.set(n, idx));
    return rank;
    // 故意只依赖 shuffleTick：洗牌时机 = 每次 loadApps 成功（见 setShuffleTick）
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [shuffleTick]);

  // 0.6.611（B-DEDUP-TRUESOURCE）：源视图以「显式源上下文」为准（含被去重
  // 隐藏的卡）；请求未回/失败时回落全量列表 + 客户端过滤（旧行为）。
  const sourceBase = sourceOnly && sourceApps ? sourceApps : apps;
  const filteredApps = useMemo(() => sourceBase.filter(app => {
    // 0.6.535：源列表「列表」按钮的精确源筛选（app.source = 源 id/name）
    if (sourceOnly && app.source !== sourceOnly.id) return false;
    // 0.6.326 应用溯源：被禁用的应用从「全部/发现/有更新/搜索/分类」隐藏，
    // 但「已安装」tab 不过滤——否则用户禁用自己装的应用后再也找不回来。
    if (app.user_hidden && activeFilter !== 'installed') return false;
    if (activeFilter === 'installed' && !app.installed) return false;
    // 0.6.197：已忽略但有被压住更新的应用也列入「有更新」（行上带
    // 「已忽略」徽章标记；纯已最新的忽略 app 不进列表）
    // 0.6.312：忽略后彻底不再出现（update_ignored_pending 仅由发现页忽略区展示）
    if (activeFilter === 'update_available' && !app.has_update) return false;
    if (activeCategory && app.category !== activeCategory) return false;
    if (searchQuery.trim()) {
      // 多词条 AND：搜索框里的每个空格分隔词条都必须命中（徽章词条叠加多选即走这里）
      const terms = searchQuery.toLowerCase().split(/\s+/).filter(Boolean);
      const name = (app.display_name || '').toLowerCase();
      const appname = (app.appname || '').toLowerCase();
      const desc = (app.description || '').toLowerCase();
      // 源名/开发者走显示名（官方→飞牛应用中心源、内置→fnos-store/conversun），
      // 与徽章点击填入搜索框的词条一致
      const source = sourceLabel(app).toLowerCase();
      const author = effectiveMaintainer(app).toLowerCase();
      const distributor = (app.distributor || '').toLowerCase();
      const hay = [name, appname, desc, source, author, distributor];
      for (const q of terms) {
        // 0.6.198 链接词条 → 归一化匹配已配置源：命中 = 应用 source 在
        // 该源名集合内（搜出该源全部应用）；未命中 = 词条永不可满足。
        if (isLinkLike(q)) {
          const k = sourceKey(q);
          const hit = k ? sourceKeyMap?.get(k) : undefined;
          if (!hit || !app.source || !hit.includes(app.source)) return false;
          continue;
        }
        if (!hay.some(h => h.includes(q))) return false;
      }
    }

    return true;
  }).sort((a, b) => {
    switch (sortBy) {
      case 'downloads':
        return (b.download_count ?? 0) - (a.download_count ?? 0);
      case 'name':
        return (a.display_name || '').localeCompare(b.display_name || '');
      case 'alpha': {
        // 首字母 A-Z：字母优先（1Panel→P）、纯数字名 0-9、中文按拼音首字母
        const ia = alphaInitial(a.display_name || a.appname);
        const ib = alphaInitial(b.display_name || b.appname);
        if (ia !== ib) {
          if (ia === '#') return 1;
          if (ib === '#') return -1;
          return ia.localeCompare(ib);
        }
        return (a.display_name || '').localeCompare(b.display_name || '', 'zh-Hans-CN');
      }
      case 'updated':
        return (b.updated_at || '').localeCompare(a.updated_at || '');
      default:
        // 随机展示：「全部」视图按洗牌顺序（不按来源分组）；其他 tab 保持后端顺序
        if (activeFilter === 'all') {
          const ra = shuffledRank.get(a.key || a.appname) ?? Number.MAX_SAFE_INTEGER;
          const rb = shuffledRank.get(b.key || b.appname) ?? Number.MAX_SAFE_INTEGER;
          return ra - rb;
        }
        return 0;
    }
  }), [sourceBase, activeFilter, activeCategory, searchQuery, sortBy, shuffledRank, sourceKeyMap, sourceOnly]);

  // 0.6.314r（用户定稿）：发现页前三固定——fnOS Apps → FnDepot → 敲门knock
  //（顺序由后端 /api/recommended 决定，固定不随机）。无论选中哪种排序都恒定
  // 钉在发现页前三位；其余列表剔除这三个（按 base key 去重，不在后面再出现）。
  // 源缺失时后端给快照条目（AppInfo 同构形态），卡/图标/详情/安装全走后端
  // 回落（appDetail/appAsset 三 key 快照）。仅发现页且无搜索词/分类过滤时
  // 生效（发现页结构上即无此二态，双保险防状态残留）。
  // 0.6.326z5（2.1 修复）：钉序命中卡若被用户禁用（user_hidden）→ 该位整位跳过
  // （不再把禁用卡钉回列表），base 仍记入 baseKeys 防其从 rest 冒出；逻辑已抽到
  // lib/recoPins.ts（纯函数，单测覆盖矩阵见 recoPins.test.ts）。
  const displayApps = useMemo(() => resolveDisplayApps({
    apps, filteredApps, recommendedApps, activeFilter, searchQuery, activeCategory,
  }), [activeFilter, recommendedApps, filteredApps, apps, searchQuery, activeCategory]);

  const counts = useMemo(() => ({
      // 0.6.326：计数与各自列表同口径（被禁用者不在「全部/有更新」列表里，
      // 就不计入；「已安装」列表仍含已装被禁用者 → 计数照含）
      all: apps.filter(a => !a.user_hidden).length,
      installed: apps.filter(a => a.installed).length,
      // 0.6.197：计数含「已忽略但有被压住更新」的应用（与列表一致）
      // 0.6.312：与列表过滤同口径——忽略 pending 不再计入「有更新」
      update_available: apps.filter(a => a.has_update && !a.user_hidden).length,
      recommended: recommendedApps.length
  }), [apps, recommendedApps]);

  // 批次①（用户令 2026-11-22）：两块更新提示（自更新未生效 / 需手动处理）只在
  // 「有更新」页渲染；其它 tab 不显示，但不静默丢失——侧栏/桌面 Dock/移动端 Dock
  // 的「有更新」入口按 updateBadgeKind 显示红点(status=red)或琥珀点(amber)，
  // 并在 title 里补「，N 项需处理」。判定逻辑见 lib/updatePrompts.ts（有单测）。
  const selfUpdateProblem = !!selfUpdateLast
    && (selfUpdateLast.status === 'failed' || selfUpdateLast.status === 'unknown');
  const manualUpdateCount = manualUpdates?.items.length ?? 0;
  const updateIssues = updateIssueCount(manualUpdateCount, selfUpdateProblem);
  const updateBadge = updateBadgeKind({
    updateCount: counts.update_available,
    manualCount: manualUpdateCount,
    selfUpdateProblem,
  });

  // 0.6.325 C4：下载数角标（0 不显）；C6 起计数挂在顶栏「下载」钮上。
  // 计数=已下载 FPK 条数；宿主 FpkDownloads 列表变化经 onCountChange 即时回传，
  // 另在关键时点主动重拉（挂载[含 FINDING-325C-1 修复]/开下载弹窗/
  // 设置与详情对话框关闭——下载完成或缓存删除可能发生在其中）。
  const [fpkCount, setFpkCount] = useState(0);
  // 0.6.325 C6（用户令）：「下载」不再是 Dock 页——顶栏钮打开此弹窗，
  // 列表浮在主页上方（居中卡片，非全屏）
  const [fpkListOpen, setFpkListOpen] = useState(false);
  const refreshFpkCount = useCallback(async () => {
    try {
      const res = await fetchFpkDownloads();
      setFpkCount((res.files || []).length);
    } catch { /* 后端短暂不可用：保持旧值 */ }
  }, []);

  const categoryCounts = useMemo(() => CATEGORIES.reduce((acc, cat) => {
    // 0.6.326：与列表同口径（被禁用者不在分类列表里，不计入分类计数）
    acc[cat.key] = apps.filter(a => a.category === cat.key && !a.user_hidden).length;
    return acc;
  }, {} as Record<string, number>), [apps]);

  // 0.6.656：分类胶囊按「热度」排序——当前可见应用数降序（数量相同保持原顺序），
  // 数据随源同步自动刷新，不写死顺序。后端新增分类也无需再手工调位置。
  const sortedCategories = useMemo(
    () => [...CATEGORIES].sort((x, y) => (categoryCounts[y.key] ?? 0) - (categoryCounts[x.key] ?? 0)),
    [categoryCounts],
  );

  // 排序 pill：pill 主体 = 选择全部分类（不变）；右侧 ▾ = 排序菜单（折叠在胶囊里）
  // 0.6.313（用户定稿）：胶囊内「全部」二字删除，pill 只显示当前排序名（随机/A-Z/…）
  const allCategoryPill = (
    // 0.6.315（iOS 真机修复，用户实报两胶囊点不开）：
    // ① 拆嵌套——胶囊壳 button 改纯 div，正文=真按钮（选全部分类）、▾=真按钮（开合
    //    菜单）。原 button>span[role=button] 嵌套在 iOS WebKit 触摸派生下会重定位，
    //    内层 onClick 真机不触发；Chromium/WebKitGTK 不复现（引擎特定行为）。
    // ② 菜单+遮罩 createPortal 到 document.body——fixed 链上不再有 sticky 头
    //    （backdrop-blur-xl）/overflow-x-auto pill 栏祖先；iOS WebKit 对
    //    「backdrop-filter 层内的 fixed 合成层」渲染异常（真机菜单合成不出来），
    //    portal 到视口坐标系后全引擎一致。z-59 遮罩 / z-60 菜单，高于 sticky 头
    //    （z-20），低于 Radix 对话框（z-50 之上无冲突：菜单只在列表态可用）。
    <div className="relative z-50 shrink-0">
      <div className={cn(
        // 0.6.284：「全部」胶囊与其他胶囊统一 Dock 毛玻璃材质
        // 0.6.313r（用户定稿）：胶囊无蓝色选中态——选中任何排序项胶囊都保持原色
        "relative z-[60] flex items-center gap-0.5 shrink-0 h-8 pl-3.5 pr-1.5 rounded-full border border-white/10 backdrop-blur-xl bg-card/55 text-foreground text-[13px] font-medium whitespace-nowrap"
      )}>
        {/* 0.6.312c（用户定稿）：当前排序名直接显示在胶囊里（切哪种显哪种）；
            0.6.313（用户定稿）：「全部」二字删除，胶囊只显排序名；
            0.6.313r（用户定稿）：字体与去重胶囊统一（去 font-normal/muted，
            继承胶囊壳 13px/medium/foreground，两胶囊观感一致） */}
        <button
          onClick={() => setActiveCategory(null)}
          className="bg-transparent border-0 p-0 cursor-pointer text-inherit font-inherit"
        >
          <span>
            {SORT_OPTIONS.find(o => o.value === sortBy)?.label ?? '随机'}
          </span>
        </button>
        <button
          aria-label="排序"
          title="排序"
          onClick={(e) => {
            e.stopPropagation();
            if (sortMenuOpen) {
              setSortMenuOpen(false);
              return;
            }
            // 菜单左缘与「全部」pill 左缘对齐（不用 ▾ 的位置）
            // 0.6.312：宽度 = max(胶囊实测宽, 内容自然宽)——「最近更新」5 字比胶囊略宽，
            // 取自然宽防裁切；去重菜单标签全 ≤2 字，实际就是胶囊宽
            // parentElement = 胶囊壳 div（0.6.315 拆嵌套后），取整胶囊矩形
            const r = ((e.currentTarget as HTMLElement).parentElement as HTMLElement).getBoundingClientRect();
            const contentW = Math.max(...SORT_OPTIONS.map(o => [...o.label].length * 13)) + 16 + 8 + 2;
            const menuW = Math.max(r.width, contentW);
            const menuH = 190;
            const left = Math.max(8, Math.min(r.left, window.innerWidth - menuW - 8));
            const top = Math.max(8, Math.min(r.bottom + 4, window.innerHeight - menuH - 8));
            setSortMenuPos({ left, top, w: Math.round(menuW) });
            setSortMenuOpen(true);
          }}
          className={cn("flex items-center justify-center h-6 w-6 rounded-full bg-transparent border-0 cursor-pointer transition-colors", sortMenuOpen && "bg-black/10")}
        >
          <ChevronsUpDown className="h-3.5 w-3.5" />
        </button>
      </div>
      {sortMenuOpen && sortMenuPos && createPortal(
        <>
          <div className="fixed inset-0 z-[59]" onClick={() => setSortMenuOpen(false)} />
          <div
            className="fixed z-[60] rounded-xl border border-border bg-popover p-1 shadow-lg"
            style={{ left: sortMenuPos.left, top: sortMenuPos.top, width: sortMenuPos.w }}
          >
            {/* 0.6.312c（用户定稿）：删除菜单顶部「排序」两个字，当前排序已显在胶囊里 */}
            {SORT_OPTIONS.map(o => (
              <button
                key={o.value}
                onClick={() => { setSortBy(o.value); setSortMenuOpen(false); }}
                className={cn(
                  "block w-full whitespace-nowrap rounded-lg px-2 py-1.5 text-left text-[13px] hover:bg-muted",
                  sortBy === o.value ? "font-medium text-primary" : "text-foreground"
                )}
              >
                {o.label}
              </button>
            ))}
          </div>
        </>,
        document.body
      )}
    </div>
  );

  // 0.6.312 B2：切换去重策略——乐观更新胶囊色，后端白名单校验失败则回读真值。
  const applyDedup = async (v: string) => {
    setDedupMenuOpen(false);
    if (v === dedupPolicy) return;
    setDedupPolicy(v);
    try {
      await updateSettings({ dedup_policy: v });
      await loadApps(); // 服务端失效目录缓存 → 列表按新策略重建
      await loadDedup();
    } catch (error) {
      console.error('Dedup policy change failed:', error);
      toast.error('去重策略切换失败');
      await loadDedup(); // 回读服务端真值
    }
  };

  // 去重胶囊（用户定稿位置：分类行「全部」与「AI」之间）——与「全部」排序
  // 同款材质/展开折叠；点胶囊开合菜单，选档即时生效（仅展示层）。
  const dedupPill = (
    <div className="relative z-50 shrink-0">
      <button
        type="button"
        title="列表去重（只并展示，不改更新判定）"
        onClick={(e) => {
          if (dedupMenuOpen) {
            setDedupMenuOpen(false);
            return;
          }
          // 0.6.312：弹出框宽度 = 「去重」胶囊自身实测宽度，左缘与胶囊对齐
          const r = e.currentTarget.getBoundingClientRect();
          const menuW = r.width;
          const menuH = 84; // 2 项估算高，仅用于视口内 clamp
          const left = Math.max(8, Math.min(r.left, window.innerWidth - menuW - 8));
          const top = Math.max(8, Math.min(r.bottom + 4, window.innerHeight - menuH - 8));
          setDedupMenuPos({ left, top, w: Math.round(menuW) });
          setDedupMenuOpen(true);
        }}
        className={cn(
          // 0.6.284 同款 Dock 毛玻璃材质
          // 0.6.313r（用户定稿）：胶囊无蓝色选中态——选中任何档位胶囊都保持原色
          //（与排序胶囊同款材质/字体，两胶囊观感一致）
          "relative z-[60] flex items-center gap-0.5 shrink-0 h-8 pl-3.5 pr-1.5 rounded-full border border-white/10 backdrop-blur-xl bg-card/55 text-foreground text-[13px] font-medium whitespace-nowrap transition-colors"
        )}
      >
        {/* 0.6.312c（用户定稿）：胶囊标签=当前档位名，切哪种去重显哪种 */}
        {DEDUP_OPTIONS.find(o => o.value === dedupPolicy)?.label ?? '默认'}
        <span className={cn("flex items-center justify-center h-6 w-6 rounded-full transition-colors", dedupMenuOpen && "bg-black/10")}>
          <ChevronsUpDown className="h-3.5 w-3.5" />
        </span>
      </button>
      {/* 0.6.315：菜单+遮罩 createPortal 到 document.body——与排序菜单同因
          （iOS WebKit 对 backdrop-filter 层内 fixed 合成层渲染异常，真机两胶囊
          同构同病）；portal 到视口坐标系后全引擎一致。胶囊本体（真 button）不动。 */}
      {dedupMenuOpen && dedupMenuPos && createPortal(
        <>
          <div className="fixed inset-0 z-[59]" onClick={() => setDedupMenuOpen(false)} />
          <div
            className="fixed z-[60] rounded-xl border border-border bg-popover p-1 shadow-lg"
            style={{ left: dedupMenuPos.left, top: dedupMenuPos.top, width: dedupMenuPos.w }}
          >
            {DEDUP_OPTIONS.map(o => (
              <button
                key={o.value}
                onClick={() => applyDedup(o.value)}
                className={cn(
                  "block w-full whitespace-nowrap rounded-lg px-2 py-1.5 text-left text-[13px] hover:bg-muted",
                  dedupPolicy === o.value ? "font-medium text-primary" : "text-foreground"
                )}
              >
                {o.label}
              </button>
            ))}
          </div>
        </>,
        document.body
      )}
    </div>
  );

  // 0.6.282：恢复门——门开启期间主树保持挂载（display:none 离屏；恢复对话框可
  // portal 到 body 先就绪），视觉上只有纯净加载屏（无列表/顶栏/Dock）；门一开
  // 列表与对话框同帧出现，结构性消除跳闪
  const gateSplash = restoreGate ? (
    <div className="fixed inset-0 z-[100] flex items-center justify-center bg-background">
      <img src="./icon-192.png" alt="" className="h-14 w-14 rounded-2xl opacity-80" />
    </div>
  ) : null;

  return (
    <>
      {gateSplash}
      <div className={cn("min-h-dvh bg-background text-foreground flex flex-col md:flex-row", restoreGate && "hidden")}>
      {/* 0.6.306（用户定稿）：页面环境光——极淡静态径向渐变（极光语言 ~1/4 强度），
          让毛玻璃卡/顶栏/胶囊「透」到有色内容才有玻璃质感；纯静态层零滚动成本。
          色值随主题切换见 index.css .app-ambient。fixed 贴底渲染，内容自然盖其上。 */}
      <div aria-hidden className="app-ambient pointer-events-none fixed inset-0" />
      {/* 0.6.230（用户定稿）：「苹果风」PC 布局 —— 左侧栏隐去，菜单模块搬到
          底部毛玻璃 Dock（见页面末尾的 Desktop Dock），品牌与实时时钟移到顶栏左侧。
          这里保留原侧栏结构（已置为 hidden）便于随时回退 / 后续复用。 */}
      <aside className={cn(
        "hidden flex-col bg-card/70 backdrop-blur-xl border-r border-border/50 h-dvh sticky top-0 transition-all duration-300 overflow-hidden shrink-0",
        sidebarCollapsed ? "w-[68px]" : "w-64"
      )}>
        <TooltipProvider delayDuration={0}>
         <div className={cn("border-b border-border shrink-0", sidebarCollapsed ? "p-3 flex items-center justify-center" : "p-6")}>
           {sidebarCollapsed ? (
             <Button variant="ghost" size="icon" className="h-8 w-8" onClick={toggleSidebar}>
               <ChevronsRight className="h-4 w-4" />
             </Button>
           ) : (
             <div className="flex items-start justify-between gap-2">
               <div className="min-w-0">
                 {/* 0.6.228（用户定稿）：侧边栏标题 Moo → Moo is more；
                     下方由「上次检查」改为**实时时钟**（格式沿用 toLocaleString()），
                     上次检查时间移到 title 提示里，不丢信息 */}
                 <h1 className="text-xl font-semibold tracking-tight whitespace-nowrap">Moo is more</h1>
                 <p
                   className="text-sm text-muted-foreground mt-1.5 whitespace-nowrap tabular-nums"
                   title={`上次检查: ${lastCheck ? new Date(lastCheck).toLocaleString() : '从未'}`}
                 >
                   {nowText}
                 </p>
               </div>
               <Button variant="ghost" size="icon" className="h-8 w-8 shrink-0 -mr-2 -mt-1" onClick={toggleSidebar}>
                 <ChevronsLeft className="h-4 w-4" />
               </Button>
             </div>
           )}
         </div>

         <div className="flex-1 overflow-y-auto">
          <nav className={cn("space-y-1", sidebarCollapsed ? "p-2" : "p-4")}>
            <Tooltip>
              <TooltipTrigger asChild>
                <Button
                  variant={activeFilter === 'recommended' ? 'default' : 'ghost'}
                  className={cn("w-full h-10 shadow-none rounded-lg font-medium", sidebarCollapsed ? "justify-center px-0" : "justify-start px-3")}
                  onClick={() => { switchFilter('recommended'); }}
                >
                  <Compass className={cn("h-4 w-4 shrink-0", !sidebarCollapsed && "mr-3")} />
                  {!sidebarCollapsed && (
                    <>
                      <span className="flex-1 text-left whitespace-nowrap">发现</span>
                      <span className="ml-auto text-xs opacity-80 tabular-nums">{counts.recommended}</span>
                    </>
                  )}
                </Button>
              </TooltipTrigger>
              {sidebarCollapsed && <TooltipContent side="right">发现 ({counts.recommended})</TooltipContent>}
            </Tooltip>
            <Tooltip>
              <TooltipTrigger asChild>
                <Button
                  variant={activeFilter === 'all' ? 'default' : 'ghost'}
                  className={cn("w-full h-10 shadow-none rounded-lg font-medium", sidebarCollapsed ? "justify-center px-0" : "justify-start px-3")}
                  onClick={() => { switchFilter('all'); }}
                >
                  <LayoutGrid className={cn("h-4 w-4 shrink-0", !sidebarCollapsed && "mr-3")} />
                  {!sidebarCollapsed && (
                    <>
                      <span className="flex-1 text-left whitespace-nowrap">全部</span>
                      <span className={cn("ml-auto text-xs tabular-nums", activeFilter === 'all' ? "text-white/80" : "text-muted-foreground")}>{counts.all}</span>
                    </>
                  )}
                </Button>
              </TooltipTrigger>
              {sidebarCollapsed && <TooltipContent side="right">全部 ({counts.all})</TooltipContent>}
            </Tooltip>
            <Tooltip>
              <TooltipTrigger asChild>
                <Button
                  variant={activeFilter === 'installed' ? 'default' : 'ghost'}
                  className={cn("w-full h-10 shadow-none rounded-lg font-medium", sidebarCollapsed ? "justify-center px-0" : "justify-start px-3")}
                  onClick={() => { switchFilter('installed'); }}
                >
                  <CheckCircle2 className={cn("h-4 w-4 shrink-0", !sidebarCollapsed && "mr-3")} />
                  {!sidebarCollapsed && (
                    <>
                      <span className="flex-1 text-left whitespace-nowrap">已安装</span>
                      <span className={cn("ml-auto text-xs tabular-nums", activeFilter === 'installed' ? "text-white/80" : "text-muted-foreground")}>{counts.installed}</span>
                    </>
                  )}
                </Button>
              </TooltipTrigger>
              {sidebarCollapsed && <TooltipContent side="right">已安装 ({counts.installed})</TooltipContent>}
            </Tooltip>
            <Tooltip>
              <TooltipTrigger asChild>
                <Button
                  variant={activeFilter === 'update_available' ? 'default' : 'ghost'}
                  className={cn("w-full h-10 shadow-none rounded-lg font-medium", sidebarCollapsed ? "justify-center px-0" : "justify-start px-3")}
                  onClick={() => { switchFilter('update_available'); }}
                  title={updateIssues > 0 ? `有更新（${counts.update_available}），${updateIssues} 项需处理` : undefined}
                >
                  <div className="relative shrink-0">
                    <RefreshCw className={cn("h-4 w-4", !sidebarCollapsed && "mr-3")} />
                    {/* 批次①：红点=有应用可更新；琥珀点=无应用可更新但有需人工处理项 */}
                    {updateBadge !== 'none' && (
                      <span className={cn("absolute -top-1 -right-1 h-2 w-2 rounded-full", updateBadge === 'red' ? 'bg-destructive' : 'bg-amber-500')} />
                    )}
                  </div>
                  {!sidebarCollapsed && (
                    <>
                      <span className="flex-1 text-left whitespace-nowrap">有更新</span>
                      {counts.update_available > 0 ? (
                        <Badge
                          variant={activeFilter === 'update_available' ? 'secondary' : 'destructive'}
                          className={cn("ml-auto shrink-0", activeFilter === 'update_available' && "bg-white/25 text-white border-0")}
                        >
                          {counts.update_available}
                        </Badge>
                      ) : (
                        <span className="ml-auto text-xs text-muted-foreground tabular-nums">0</span>
                      )}
                    </>
                  )}
                </Button>
              </TooltipTrigger>
              {sidebarCollapsed && (
                <TooltipContent side="right">
                  有更新 ({counts.update_available}){updateIssues > 0 ? `，${updateIssues} 项需处理` : ''}
                </TooltipContent>
              )}
            </Tooltip>
            {/* 0.6.325 C6：「下载」移出 Dock/侧栏=顶栏搜索框后按钮+主页上方弹窗（用户令） */}
            {/* 0.6.228（用户定稿）：设置从「侧栏底部固定」改到「有更新」之后，同一组菜单里 */}
            <Tooltip>
              <TooltipTrigger asChild>
                <Button
                  variant="ghost"
                  className={cn(
                    // 0.6.229（用户定稿）：与上面「发现/全部/已安装/有更新」**统一字体与配色**
                    // （原来这里是底部固定项，用的是 font-normal + text-muted-foreground，
                    //  移进同一组菜单后显得不一致）
                    "w-full h-10 shadow-none rounded-lg font-medium",
                    sidebarCollapsed ? "justify-center px-0" : "justify-start px-3"
                  )}
                  onClick={() => setSettingsVisible(true)}
                 >
                  <div className="relative shrink-0">
                    <Settings className={cn("h-4 w-4", !sidebarCollapsed && "mr-3")} />
                    {storeHasUpdate && (
                      <span className="absolute -top-1 -right-1 h-2 w-2 rounded-full bg-destructive" />
                    )}
                  </div>
                  {!sidebarCollapsed && <span className="flex-1 text-left whitespace-nowrap">设置</span>}
                </Button>
              </TooltipTrigger>
              {sidebarCollapsed && <TooltipContent side="right">设置{storeHasUpdate ? ' (有更新)' : ''}</TooltipContent>}
            </Tooltip>
          </nav>
          
         </div>
        </TooltipProvider>
       </aside>

      <div className="flex-1 flex flex-col min-h-0 md:min-h-dvh min-w-0">
        {/* 0.6.319j（用户令）：引入网页端「推挤」——列表下滑（window.scrollY>24，实测移动端
            滚动容器同为 window）时头内边距/行距压缩（pt-4→pt-2 / pb-3→pb-2 / gap-3→gap-2），
            整条头变薄上收，与网页端 py-4→py-2 同款手感；控件尺寸（h-9/h-8）不动保触摸目标。
            玻璃底+描边移动端本就常显，故只压缩间距层。 */}
        <div className={cn(
            "md:hidden bg-card/70 backdrop-blur-xl border-b border-border/50 px-4 sticky top-0 z-20 flex flex-col transition-[box-shadow,border-color,padding-top,padding-bottom,gap] duration-300",
            mainScrolled ? "pt-2 pb-2 gap-2" : "pt-4 pb-3 gap-3",
            searchExpanded && "shadow-lg border-b-transparent"
          )}>
            {searchExpanded ? (
              <>
              {/* 展开态：与原搜索框等长的全宽搜索框，悬浮在页面上方（sticky header + 阴影）；
                 收起立即（无过渡，1.14.24 用户要求） */}
              <div className="search-expand-anim relative">
                <Search className="absolute left-3.5 top-1/2 -translate-y-1/2 h-4 w-4 text-muted-foreground pointer-events-none" />
                <Input
                  ref={searchInputRef}
                  autoFocus
                  type="text"
                  placeholder="搜索应用..."
                  value={searchInput}
                  onChange={(e) => {
                    setSearchInput(e.target.value);
                    /* 从"发现"页搜索时切到应用列表，保证有结果区。
                       输入不再触发任何自动收起（输入途中保持展开） */
                    if (activeFilter === 'recommended' && e.target.value) switchFilter('all');
                  }}
                  onKeyDown={(e) => {
                    /* 按回车 → 收起（搜索词保留，列表保持过滤） */
                    if (e.key === 'Enter') collapseSearch();
                  }}
                  onBlur={() => collapseSearch()}
                  className="w-full pl-9 pr-16 h-9 shadow-none rounded-full border-0 bg-muted/60 focus-visible:ring-primary/40"
                />
                {searchInput && (
                  <button
                    /* preventDefault 保住输入框焦点，让清除点击生效（否则 blur 先收起）；
                       清空 → 带动画收起 */
                    onMouseDown={(e) => e.preventDefault()}
                    onClick={() => { setSearchInput(''); collapseSearch(); }}
                    className="absolute right-[52px] top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
                  >
                    <X className="h-4 w-4" />
                  </button>
                )}
                <button
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => collapseSearch()}
                  className="absolute right-2.5 top-1/2 -translate-y-1/2 h-8 px-1.5 text-[13px] font-medium text-primary"
                >
                  收起
                </button>
              </div>
              {/* 0.6.379（用户令）：展开态**只留拉长的搜索框**，与会话/全部页一致——
                  此前发现页在三模式入口后会折到第二行，头变高；现按「其他页搜索时
                  其他图标折叠」的口径统一（0.6.301 的展开态模式入口取消）。 */}
            </>
            ) : (
              /* 收起态：标题 + 紧凑搜索药丸 + 三个按钮（间距加大防误触） */
              <div className="flex items-center justify-between gap-2">
                {/* 收起态：加长药丸；有搜索词时显示内容 + × 清除 */}
                <button
                  onClick={() => expandSearch()}
                  className="flex items-center gap-1.5 h-9 w-[150px] pl-3.5 pr-2.5 rounded-full bg-muted/60 hover:bg-muted text-muted-foreground hover:text-foreground transition-colors"
                  aria-label="搜索"
                  title="搜索"
                >
                  <Search className="h-[18px] w-[18px] shrink-0" />
                  {searchInput ? (
                    <>
                      <span className="min-w-0 flex-1 truncate text-left text-[13px]">{searchInput}</span>
                      <span
                        role="button"
                        aria-label="清除搜索"
                        title="清除搜索"
                        onMouseDown={(e) => { e.preventDefault(); e.stopPropagation(); }}
                        onClick={(e) => {
                          e.stopPropagation();
                          setSearchInput('');
                        }}
                        className="flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-black/10 text-muted-foreground hover:text-foreground"
                      >
                        <X className="h-3 w-3" />
                      </span>
                    </>
                  ) : (
                    <span className="text-[13px]">搜索</span>
                  )}
                </button>
                {/* 搜索栏后常显应用数：始终=当前视图条目数
                    （tab 过滤 + 分类 + 搜索词全生效）；发现 tab 不显示（用户要求）；
                    0.6.325 C3：去「个应用」后缀只留数字 */}
                {activeFilter !== 'recommended' && (
                  <span className="shrink-0 text-[12px] tabular-nums text-muted-foreground" title="当前视图应用数">
                    {filteredApps.length}
                  </span>
                )}
                {/* 0.6.301（用户定稿）：移动端三模式按钮 = 发现页搜索框后常显；
                    其他 dock 页（全部/已安装/有更新）不显示 */}
                {activeFilter === 'recommended' && (
                  <div className="shrink-0">{viewModeSwitchGroup}</div>
                )}
                <div className="flex items-center gap-3 shrink-0">
                  {/* 0.6.325 C6（用户令）：「下载」从 Dock 移入顶栏（占原设置齿轮位，
                      与设置换位）；发现页不显示（用户令）。点击=主页上方 FPK 列表
                      弹窗（居中卡片非全屏）；设置改为进底部 Dock（MobileDock 末位）。 */}
                  {activeFilter !== 'recommended' && (
                    <Button
                      variant="ghost"
                      size="icon"
                      className="h-9 w-9"
                      onClick={() => setFpkListOpen(true)}
                      aria-label="已下载的 FPK"
                      title={fpkCount > 0 ? `已下载的 FPK（${fpkCount}）` : '已下载的 FPK'}
                    >
                      <span className="relative">
                        <Download className="h-[18px] w-[18px]" />
                        {fpkCount > 0 && (
                          <span className="absolute -top-1.5 -right-2 min-w-[17px] h-[17px] px-1 rounded-full text-[10px] font-semibold flex items-center justify-center bg-muted text-muted-foreground border border-border/40">
                            {fpkCount > 99 ? '99+' : fpkCount}
                          </span>
                        )}
                      </span>
                    </Button>
                  )}
                  <ThemeToggle className="h-9 w-9" />
                  <Button
                    variant="ghost"
                    size="icon"
                    className="h-9 w-9"
                    onClick={handleCheck}
                    disabled={checking}
                    aria-label="检查更新"
                    title="检查更新"
                  >
                    <RefreshCw className={cn("h-[18px] w-[18px]", checking && "animate-spin")} />
                  </Button>
                </div>
              </div>
            )}
            {/* 分类 pill 行：与上方搜索框左缘对齐（header px-4），不再贴屏幕边 */}
            {activeFilter !== 'recommended' && (
              // 0.6.292：触屏保持隐藏滑条（移动端布局不变）；鼠标设备（含缩小窗口的
              // 网页端）溢出时显示全局同款极简横向细条，可用鼠标拖动切换类别
              // 0.6.312c（用户定稿）：移动端取消「排序/去重」两胶囊左冻结，恢复随滑条一起横滑
              <div className="flex gap-2 overflow-x-auto pill-bar">
                {allCategoryPill}
                {dedupPill}
                {sortedCategories.map(cat => (
                  <button
                    key={cat.key}
                    onClick={() => setActiveCategory(prev => prev === cat.key ? null : cat.key)}
                    className={cn(
                      // 0.6.284：移动端胶囊与桌面同材质（Dock 毛玻璃）；布局不变
                      "shrink-0 h-8 px-3.5 rounded-full border border-white/10 backdrop-blur-xl text-[13px] font-medium whitespace-nowrap",
                      activeCategory === cat.key ? "bg-primary/15 text-primary border-primary/40" : "bg-card/55 text-foreground"
                    )}
                  >
                    {cat.label}
                  </button>
                ))}
              </div>
            )}
        </div>

        <header className={cn(
            "hidden md:flex flex-col px-8 sticky top-0 z-10 transition-all duration-300",
            /* 0.6.364（用户定稿 = 方案 C「三段统一 12px」）：原顶部 16 / 两排之间 0 / 底部 16
               → 顶部 12 + 行间 12 + 底部 12。header 只长 4px（116→120），卡片区几乎不动，
               搜索框与类别胶囊之间从 1.5px 视觉贴边恢复到 12px 呼吸。 */
            mainScrolled ? "bg-card/70 backdrop-blur-xl border-b border-border/50 py-2" : "bg-transparent border-b border-transparent pt-3 pb-3"
          )}>
           {/* row1：品牌+大标题 | 搜索+计数 | 三视图+主题+刷新（原顶栏内容，布局不变） */}
           {/* 0.6.502（用户实报）：选中分类后标题变「应用 · 分类」，窄窗口（~1080px 及以下）
               标题被右侧搜索框盖住——根因是左组、h2、搜索框全是 shrink-0，总宽超限时谁都
               不让位，搜索框按 flex 溢出压到标题上。修法：
               · row1 加 gap-4；左组允许收缩、品牌「Moo is more」保持不截断；
               · h2 拆成「页面名 + 分类名」两个 flex 子项，空间不足时先省略分类名；
               · 分类名 <lg（1024）直接不显示（分类胶囊已有高亮，不丢信息）；
               · 搜索框 320/420 可收缩（min 180），窄窗口优先保标题与搜索可用宽度。 */}
           <div className="flex w-full items-center justify-between gap-4">
           <div className="flex items-center gap-2 min-w-0">
           {/* 0.6.230：侧栏隐去后，品牌「Moo is more」+ 实时时钟移到顶栏左侧
               （用户要求内容与格式保持不变：日期+时间、秒级刷新；上次检查在悬停提示里） */}
           <div className="mr-4 min-w-0 shrink-0">
             <div className="text-lg font-semibold tracking-tight whitespace-nowrap leading-tight">Moo is more</div>
             <div
               className="text-[11px] text-muted-foreground tabular-nums whitespace-nowrap"
               title={`上次检查: ${lastCheck ? new Date(lastCheck).toLocaleString() : '从未'}`}
             >
               {nowText}
             </div>
           </div>
           <h2 className={cn("flex items-baseline font-bold tracking-tight min-w-0 truncate transition-all duration-300", mainScrolled ? "text-lg" : "text-[32px] leading-[1.2]")}>
              {/* 0.6.502：页面名与分类名分开收缩——空间不足时先省略分类名，页面名（应用/已安装/…）始终保住 */}
              <span className="shrink-0">
                {/* 0.6.503（用户实报）：标题文案与 Dock / 侧栏 / 设置里的 Dock 排序清单逐字一致——
                    全部（不是「应用」）、有更新（不是「可用更新」），避免同一视图两个叫法。 */}
                {activeFilter === 'recommended' && '发现'}
                {activeFilter === 'all' && '全部'}
                {activeFilter === 'installed' && '已安装'}
                {activeFilter === 'update_available' && '有更新'}
              </span>
              {activeFilter !== 'recommended' && activeCategory && (
                <span className={cn("hidden lg:block min-w-0 truncate text-muted-foreground font-normal transition-all duration-300", mainScrolled ? "text-sm" : "text-xl")}>{' · '}{CATEGORIES.find(c => c.key === activeCategory)?.label}</span>
              )}
           </h2>
           </div>
           {/* 0.6.284（用户定稿）：搜索框从右侧组独立出来，居中占顶栏中段并加长
               （224/256px → 320/420px），计数跟随其后；主题/刷新保持在最右。 */}
           <div className="flex flex-1 basis-64 xl:basis-[420px] min-w-[208px] items-center justify-center gap-2">
               <>
                 <div className="relative basis-80 xl:basis-[420px] shrink min-w-[180px] max-w-full">
                   <Search className="absolute left-3.5 top-1/2 -translate-y-1/2 h-4 w-4 text-muted-foreground pointer-events-none" />
                     <Input
                       type="text"
                       placeholder="搜索应用..."
                       value={searchInput}
                       onChange={(e) => {
                         const v = e.target.value;
                         setSearchInput(v);
                         // 与移动端一致：发现 tab 里输入即跳「全部」搜索目录
                         if (activeFilter === 'recommended' && v) switchFilter('all');
                       }}
                       className="w-full pl-9 pr-8 h-9 shadow-none rounded-full border-0 bg-muted/60 focus-visible:ring-primary/40"
                     />
                     {searchInput && (
                       <button
                         onClick={() => setSearchInput('')}
                         className="absolute right-2 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
                       >
                         <X className="h-4 w-4" />
                       </button>
                     )}
                   </div>
                   {/* 搜索框后常显应用数：始终=当前视图条目数
                       （tab 过滤 + 分类 + 搜索词全生效）；发现 tab 不显示（用户要求）；
                       0.6.325 C3：去「个应用」后缀只留数字 */}
                   {activeFilter !== 'recommended' && (
                     <span className="shrink-0 text-[12px] tabular-nums text-muted-foreground" title="当前视图应用数">
                       {filteredApps.length}
                     </span>
                   )}
                 </>
           </div>
           {/* 0.6.325 C8（用户令）：「下载」钮位置=应用数与三模式按钮之间 →
               并入右侧图标组首位（与移动端顶栏同构：下载与主题/刷新同组）。
               C13（用户令）：**桌面/网页端发现页也常显**（去掉 activeFilter
               条件；移动端顶栏那处条件保留 → 移动端发现页仍不显示）。
               点击=主页上方 FPK 列表弹窗（非全屏）。 */}
           <div className="flex items-center gap-3 shrink-0">
               <Button
                 variant="ghost"
                 size="icon"
                 className="h-9 w-9 shrink-0"
                 onClick={() => setFpkListOpen(true)}
                 aria-label="已下载的 FPK"
                 title={fpkCount > 0 ? `已下载的 FPK（${fpkCount}）` : '已下载的 FPK'}
               >
                 <span className="relative">
                   <Download className="h-[18px] w-[18px]" />
                   {fpkCount > 0 && (
                     <span className="absolute -top-1.5 -right-2 min-w-[17px] h-[17px] px-1 rounded-full text-[10px] font-semibold flex items-center justify-center bg-muted text-muted-foreground border border-border/40">
                       {fpkCount > 99 ? '99+' : fpkCount}
                     </span>
                   )}
                 </span>
               </Button>
               {/* 0.6.319F：鼠标操作习惯钮=模式组左侧（触屏不渲染，网页端专属） */}
               {clickHabitButton}
               {/* 0.6.293 预览模式切换（用户定位）：ThemeToggle 之前、与后面的
                   刷新按钮同组同 gap-3 间距。极简=Grid2x2 / 极光=Sparkles / 标准=LayoutGrid */}
               <div className="flex items-center gap-0.5 rounded-full bg-muted/60 p-1" role="group" aria-label="预览模式">
                 {([
                   ['minimal', Grid2x2, '极简模式'],
                   ['aurora', Sparkles, '极光模式'],
                   ['standard', LayoutGrid, '标准模式'],
                 ] as const).map(([mode, Icon, label]) => (
                   <button
                     key={mode}
                     onClick={() => setViewMode(mode)}
                     title={label}
                     aria-label={label}
                     aria-pressed={viewMode === mode}
                     className={cn(
                       "h-7 w-7 rounded-full flex items-center justify-center transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-primary/40",
                       viewMode === mode ? "bg-background text-primary shadow-sm" : "text-muted-foreground hover:text-foreground"
                     )}
                   >
                     <Icon className="h-[15px] w-[15px]" />
                   </button>
                 ))}
               </div>
               <ThemeToggle />
               {/* 0.6.319j（用户令）：刷新页面钮不再用 default 蓝色选中态——中性玻璃胶囊
                   （与左侧三视图组 bg-muted/60 同语言），twMerge 覆盖 default 变体蓝 */}
               <Button
                 onClick={handleCheck}
                 disabled={checking}
                 className="rounded-full border-border/40 bg-muted/60 text-foreground hover:bg-muted hover:text-foreground"
               >
                 {checking ? (
                   <>
                     <RefreshCw className="mr-2 h-4 w-4 animate-spin" />
                     刷新中...
                   </>
                 ) : (
                   <>
                     <RefreshCw className="mr-2 h-4 w-4" />
                     刷新页面
                   </>
                 )}
               </Button>
           </div>
           </div>
           {/* row2：分类 pill 行（0.6.305 从 main 顶部移入顶栏冻结区，对齐移动端既有
               模式——移动端分类条本就在 sticky 头里）：滚列表时类别常顶，不用回顶换类。
               发现页（recommended）与移动端同款不显示。 */}
           {activeFilter !== 'recommended' && (
             /* 0.6.356 修复（用户实报错位）：本行**必须 items-start**，不能 items-center ——
                .pill-bar 在 pointer:fine 下有 10px 自定义横向滚动条，滚动条占布局高度
                （bar 高 42 = 胶囊 32 + 滚动条 10），items-center 会把左侧冻结组（排序/去重）
                在 42px 里垂直居中 → 比类别胶囊低 5px，肉眼看就是「类别胶囊上移、两胶囊不在
                一行」。items-start 让两侧都以行顶对齐，有/无滚动条两种情况都严丝合缝
                （实测 deltaTop: center=5px / start=0px）。冻结功能（左侧 shrink-0 不随
                横滑移动）不受影响。 */
             <div className="flex items-start gap-2 mt-3">
               {/* 0.6.312：冻结组——横滑类别时「排序」「去重」两胶囊不随滑条移动（0.6.313 起排序胶囊不显「全部」） */}
               <div className="flex items-center gap-2 shrink-0">
                 {allCategoryPill}
                 {dedupPill}
               </div>
               <div className="flex items-center gap-2 overflow-x-auto pill-bar flex-1 min-w-0">
                 {sortedCategories.map(cat => (
                   <button
                     key={cat.key}
                     onClick={() => setActiveCategory(prev => prev === cat.key ? null : cat.key)}
                     className={cn(
                       // 0.6.284：胶囊统一 Dock 毛玻璃材质（bg-card/55 + backdrop-blur + white/10 描边）
                       "shrink-0 h-8 px-3.5 rounded-full border border-white/10 backdrop-blur-xl text-[13px] font-medium whitespace-nowrap transition-colors",
                       activeCategory === cat.key ? "bg-primary/15 text-primary border-primary/40" : "bg-card/55 text-foreground hover:bg-card/80"
                     )}
                   >
                     {cat.label}
                     <span className="ml-1 text-xs opacity-60 tabular-nums">{categoryCounts[cat.key] ?? 0}</span>
                   </button>
                 ))}
               </div>
             </div>
           )}
        </header>

        {/* 0.6.273：移动端 Dock 改悬浮胶囊（距底 10px+safe），内容底部留白 96→112px */}
        {/* 0.6.357（用户实报）：网页端滚到最顶时，分类胶囊行与首排卡片之间空 49px
            （header 自身 pb 16 + 1px 描边 + main pt 32），是卡片间距 gap-4(16px) 的 3 倍，
            肉眼就是一条空白带。桌面端把 main 顶部内距归零，只留 header 的 16px 下内距 +
            1px 描边 ≈ 17px，和卡片上下间距齐平；左右 32 / 底部 36 不动，移动端 p-4 不动
            （移动端顶栏是另一套，不受影响）。
            0.6.358（用户实报「发现页面的卡片和顶部的间距没有改」）：发现页同样归零——
            发现页 header 没有分类胶囊行，顶栏内容底(y≈55) + pb16 + 1px = 17px，与列表页
            视觉一致；原 md:pt-8 让首屏推荐横幅离顶栏 49px，明显比列表页空。 */}
        <main className={cn(
          "flex-grow p-4 pb-28 md:px-8 md:pt-0 md:pb-36 overflow-y-auto"
        )}>
          {/* 0.6.325 C6（用户令）：「下载」不再是页面 tab——改为顶栏钮+主页上方弹窗（见 fpkListOpen Dialog） */}
          {activeFilter === 'recommended' ? (
            <div className="space-y-10">
              {/* 0.6.314r（用户定稿）：发现页前三=固定推荐位（/api/recommended
                  前三，顺序固定不随机；源缺=后端快照条目回落） */}
              {apps.length > 0 && (
                <FeaturedShowcase apps={apps} featured={recommendedApps} onDetail={setDetailApp} />
              )}
              {/* 收藏列表（原「探索推荐」位）：收藏的应用按收藏先后呈现；
                  保留折叠按钮（默认折叠）；空态给收藏入口提示。 */}
              <section>
                <div className="flex items-center gap-2 mb-3">
                  <h2 className="text-lg font-bold tracking-tight flex items-center gap-1.5">
                    <Star className="h-4 w-4 text-muted-foreground" />
                    收藏列表
                  </h2>
                  {favoriteApps.length > 0 && (
                    <span className="text-sm text-muted-foreground tabular-nums">{favoriteApps.length}</span>
                  )}
                  <button
                    type="button"
                    onClick={() => setFavExpanded(v => !v)}
                    aria-expanded={favExpanded}
                    className="inline-flex items-center gap-1 h-7 px-3 rounded-full bg-muted/60 hover:bg-muted text-xs font-medium text-foreground transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
                  >
                    {favExpanded ? '收起' : '展开'}
                    <ChevronDown className={cn("h-3.5 w-3.5 transition-transform", favExpanded && "rotate-180")} />
                  </button>
                </div>
                {favExpanded && (
                  favoriteApps.length > 0 ? (
                    /* 0.6.295（用户定稿）：收藏区随三种预览模式切换（0.6.301 移动端同享） */
                    viewMode === 'minimal' ? (
                      <MinimalIconGridM apps={favoriteApps} onDetail={setDetailApp} clickMode={clickMode} />
                    ) : viewMode === 'aurora' ? (
                      <AuroraGridM apps={favoriteApps} onDetail={setDetailApp} clickMode={clickMode} />
                    ) : isDesktop ? (
                      /* 0.6.285：与主列表统一 —— 固定等高大卡网格（h-180）；
                         卡面动作只剩安装/打开；2xl 5 列 */
                      <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4 2xl:grid-cols-5 gap-4 items-start">
                        {favoriteApps.map(app => (
                          <Suspense key={app.key || app.appname} fallback={<WebAppDetailCardSkeleton />}>
                            <WebAppDetailCard
                              app={app}
                              operation={opForApp(appOperations, app)}
                              onInstall={handleInstall}
                              onUpdate={handleUpdate}
                              upgradeAllowed={upgradeAllowed}
                              onDetail={setDetailApp}
                              onCancelOp={handleCancelOp}
                              onOpenApp={handleOpenApp}
                              isFavorite={favoriteSet.has(app.key || app.appname)}
                              onToggleFavorite={handleToggleFavorite}
                              clickMode={clickMode}
                              onControl={handleControl}
                              controlling={controlling}
                              /* 0.6.360：收藏卡同样带「⋯ 更多」（卸载/忽略更新） */
                              onUninstall={handleUninstall}
                              onIgnoreUpdate={handleIgnoreUpdate}
                              onUnignoreUpdate={handleUnignoreUpdate}
                              onShare={handleShare}
                            />
                          </Suspense>
                        ))}
                      </div>
                    ) : (
                      /* 移动端布局不变：保留原瀑布流卡（单列宽度） */
                      <div className="columns-1 gap-4">
                        {favoriteApps.map(app => (
                          <div key={app.key || app.appname} className="mb-4 break-inside-avoid">
                          <AppCard
                            app={app}
                            operation={opForApp(appOperations, app)}
                            onInstall={handleInstall}
                            onUpdate={handleUpdate}
                            onUninstall={handleUninstall}
                            onDetail={setDetailApp}
                            onCancelOp={handleCancelOp}
                            upgradeAllowed={upgradeAllowed}
                            onOpenApp={handleOpenApp}
                            isFavorite={favoriteSet.has(app.key || app.appname)}
                            onToggleFavorite={handleToggleFavorite}
                            onControl={handleControl}
                            controlling={controlling}
                            /* 0.6.366（用户令）：收藏卡也带 ⋯（忽略更新/启停/下载/卸载） */
                            onIgnoreUpdate={handleIgnoreUpdate}
                            onUnignoreUpdate={handleUnignoreUpdate}
                            onInstallDone={() => { void loadApps(); void refreshFpkCount(); }}
                            onShare={handleShare}
                          />
                          </div>
                        ))}
                      </div>
                    )
                  ) : (
                    <div className="flex flex-col items-center justify-center h-64 text-muted-foreground">
                      <Star className="h-12 w-12 mb-4 opacity-40" />
                      <p className="text-sm font-medium">还没有收藏应用</p>
                      <p className="text-sm mt-1">点应用卡片或详情页的 ☆ 收藏，收藏的应用会出现在这里</p>
                    </div>
                  )
                )}
              </section>
              {/* 忽略更新（0.6.181）：被忽略更新的应用；收藏列表下方的折叠
                  按钮（默认折叠）；行内展示 旧→新 版本 + 快速「取消忽略」。 */}
              <section>
                <div className="flex items-center gap-2 mb-3">
                  <h2 className="text-lg font-bold tracking-tight flex items-center gap-1.5">
                    <BellOff className="h-4 w-4 text-muted-foreground" />
                    忽略更新
                  </h2>
                  {ignoredApps.length > 0 && (
                    <span className="text-sm text-muted-foreground tabular-nums">{ignoredApps.length}</span>
                  )}
                  <button
                    type="button"
                    onClick={() => setIgnoreExpanded(v => !v)}
                    aria-expanded={ignoreExpanded}
                    className="inline-flex items-center gap-1 h-7 px-3 rounded-full bg-muted/60 hover:bg-muted text-xs font-medium text-foreground transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
                  >
                    {ignoreExpanded ? '收起' : '展开'}
                    <ChevronDown className={cn("h-3.5 w-3.5 transition-transform", ignoreExpanded && "rotate-180")} />
                  </button>
                </div>
                {ignoreExpanded && (
                  ignoredApps.length > 0 ? (
                    /* 0.6.295（用户定稿）：忽略更新区随三种预览模式切换（0.6.301 移动端同享）；
                       极简/极光形态下「取消忽略」经详情对话框完成 */
                    viewMode === 'minimal' ? (
                      <MinimalIconGridM apps={ignoredApps} onDetail={setDetailApp} clickMode={clickMode} />
                    ) : viewMode === 'aurora' ? (
                      <AuroraGridM apps={ignoredApps} onDetail={setDetailApp} clickMode={clickMode} />
                    ) : (
                    <div className="bg-card rounded-[18px] overflow-hidden border border-border/20 shadow-appstore">
                      {ignoredApps.map((app, i) => (
                        <div
                          key={app.key || app.appname}
                          className={cn(
                            "flex items-center gap-3.5 p-4 cursor-pointer transition-colors hover:bg-muted/30 active:bg-muted/50",
                            i > 0 && "border-t border-border/40"
                          )}
                          // 0.6.319F：忽略更新行打开详情=单击/双击受习惯开关控制
                          onClick={singleOpen ? () => setDetailApp(app) : undefined}
                          onDoubleClick={singleOpen ? undefined : () => setDetailApp(app)}
                        >
                          <AppIcon app={app} className="w-11 h-11 shrink-0" />
                          <div className="flex-1 min-w-0">
                            <div className="flex items-center gap-1.5 min-w-0">
                              <span className="font-semibold text-[15px] leading-tight truncate" title={app.display_name}>
                                {app.display_name}
                              </span>
                              {app.available_version ? (
                                <span className="text-[12px] text-muted-foreground truncate tabular-nums">
                                  {app.installed_version} → {app.available_version}
                                </span>
                              ) : (
                                <span className="text-[12px] text-muted-foreground/70 shrink-0">已是最新</span>
                              )}
                            </div>
                            <span className="text-[12px] text-muted-foreground/80 truncate block" title={app.appname}>
                              {app.appname}
                            </span>
                          </div>
                          <button
                            type="button"
                            onClick={(e) => { e.stopPropagation(); handleUnignoreUpdate(app); }}
                            className="shrink-0 h-7 px-3 rounded-full bg-muted/60 hover:bg-muted text-xs font-medium text-foreground transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
                          >
                            取消忽略
                          </button>
                        </div>
                      ))}
                    </div>
                    )
                  ) : (
                    <div className="flex flex-col items-center justify-center h-40 text-muted-foreground">
                      <BellOff className="h-10 w-10 mb-3 opacity-40" />
                      <p className="text-sm font-medium">还没有忽略更新的应用</p>
                      <p className="text-sm mt-1">在应用详情页点「忽略更新」，该应用会出现在这里</p>
                    </div>
                  )
                )}
              </section>
              {/* 0.6.326-ui 应用溯源（用户定稿）：被禁用的应用集中列表，
                  位于「忽略更新」区下方；行内「恢复」一键解除禁用
                  （应用重新进入 列表/搜索/推荐）。三种预览模式同「忽略更新」区
                  一致：极简/极光形态下经详情对话框恢复。 */}
              <section>
                <div className="flex items-center gap-2 mb-3">
                  <h2 className="text-lg font-bold tracking-tight flex items-center gap-1.5">
                    <EyeOff className="h-4 w-4 text-muted-foreground" />
                    禁用列表
                  </h2>
                  {hiddenApps.length > 0 && (
                    <span className="text-sm text-muted-foreground tabular-nums">{hiddenApps.length}</span>
                  )}
                  <button
                    type="button"
                    onClick={() => setHiddenExpanded(v => !v)}
                    aria-expanded={hiddenExpanded}
                    className="inline-flex items-center gap-1 h-7 px-3 rounded-full bg-muted/60 hover:bg-muted text-xs font-medium text-foreground transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
                  >
                    {hiddenExpanded ? '收起' : '展开'}
                    <ChevronDown className={cn("h-3.5 w-3.5 transition-transform", hiddenExpanded && "rotate-180")} />
                  </button>
                </div>
                {hiddenExpanded && (
                  hiddenApps.length > 0 ? (
                    viewMode === 'minimal' ? (
                      <MinimalIconGridM apps={hiddenApps} onDetail={setDetailApp} clickMode={clickMode} />
                    ) : viewMode === 'aurora' ? (
                      <AuroraGridM apps={hiddenApps} onDetail={setDetailApp} clickMode={clickMode} />
                    ) : (
                    <div className="bg-card rounded-[18px] overflow-hidden border border-border/20 shadow-appstore">
                      {hiddenApps.map((app, i) => (
                        <div
                          key={app.key || app.appname}
                          className={cn(
                            "flex items-center gap-3.5 p-4 cursor-pointer transition-colors hover:bg-muted/30 active:bg-muted/50",
                            i > 0 && "border-t border-border/40"
                          )}
                          // 与「忽略更新」行同款：打开详情=单击/双击受习惯开关控制
                          onClick={singleOpen ? () => setDetailApp(app) : undefined}
                          onDoubleClick={singleOpen ? undefined : () => setDetailApp(app)}
                        >
                          <AppIcon app={app} className="w-11 h-11 shrink-0" />
                          <div className="flex-1 min-w-0">
                            <div className="flex items-center gap-1.5 min-w-0">
                              <span className="font-semibold text-[15px] leading-tight truncate" title={app.display_name}>
                                {app.display_name}
                              </span>
                            </div>
                            <span className="text-[12px] text-muted-foreground/80 truncate block" title={app.appname}>
                              {app.upstream_source || app.upstream_repo
                                ? `溯源 上游 ${app.upstream_source || app.upstream_repo}`
                                : app.appname}
                            </span>
                          </div>
                          {/* 0.6.326-ui：handleToggleHide 的 `user_hidden` 是**目标态**
                              （详情对话框按本次点击算 next 后传入）。本行按钮语义固定
                              =「恢复显示」，必须显式传 false；直接传 app（其 user_hidden
                              此时恒为 true）会被读成「目标=禁用」→ 再发一次 PUT，永远恢复不了。 */}
                          <button
                            type="button"
                            onClick={(e) => { e.stopPropagation(); handleToggleHide({ ...app, user_hidden: false }); }}
                            className="shrink-0 h-7 px-3 rounded-full bg-muted/60 hover:bg-muted text-xs font-medium text-foreground transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
                          >
                            恢复
                          </button>
                        </div>
                      ))}
                    </div>
                    )
                  ) : (
                    <div className="flex flex-col items-center justify-center h-40 text-muted-foreground">
                      <EyeOff className="h-10 w-10 mb-3 opacity-40" />
                      <p className="text-sm font-medium">还没有禁用的应用</p>
                      <p className="text-sm mt-1">在应用详情页点「禁用」，该应用会出现在这里</p>
                    </div>
                  )
                )}
              </section>
            </div>
          ) : loadStatus === 'loaded' ? (
            <>
              {/* 批次①（用户令 2026-11-22）：下面两块「更新问题」提示只在「有更新」
                  页渲染——全部/已安装/发现 一律不显示；不静默丢失由侧栏 / 桌面 Dock /
                  移动端 Dock 的「有更新」入口状态点 + title「，N 项需处理」兜底。 */}
              {shouldShowUpdatePrompts(activeFilter) && (<>
              {/* P1-2：上次自更新未生效/结果未知（GET /api/self-update/last）。
                  confirmed 不提示；旧后端/403 时 selfUpdateLast 为 null，不渲染。 */}
              {selfUpdateProblem && (
                <div className="mb-3 rounded-xl border border-amber-500/40 bg-amber-500/5 px-3 py-2.5" data-self-update-warning>
                  <div className="flex items-start gap-2">
                    <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-amber-500" />
                    <div className="min-w-0 flex-1">
                      <p className="text-sm font-medium">
                        {selfUpdateLast.status === 'failed' ? '上次自更新未生效' : '上次自更新结果未知'}
                        {selfUpdateLast.from_version && selfUpdateLast.to_version && (
                          <span className="ml-1 text-xs font-normal tabular-nums text-muted-foreground">
                            v{selfUpdateLast.from_version} → v{selfUpdateLast.to_version}
                          </span>
                        )}
                      </p>
                      {selfUpdateLast.detail && (
                        <p className="mt-0.5 text-xs text-muted-foreground break-words">{selfUpdateLast.detail}</p>
                      )}
                    </div>
                    <button
                      type="button"
                      onClick={() => setSettingsVisible(true)}
                      className="inline-flex h-7 shrink-0 items-center rounded-full bg-amber-500/15 px-3 text-xs font-medium text-amber-700 transition-colors hover:bg-amber-500/25 focus:outline-none focus-visible:ring-2 focus-visible:ring-primary dark:text-amber-400"
                    >
                      前往设置
                    </button>
                  </div>
                </div>
              )}
              {/* P1-1：自动更新「需人工处理」队列（管理员经 /api/updates/manual）。
                  无条目时整条不渲染、不占空间；「去更新」切到「有更新」筛选并收起。
                  在滚动内容区顶部（桌面/移动同一处），不塞进侧栏。 */}
              {manualUpdates && manualUpdates.items.length > 0 && (
                <div className="mb-3 overflow-hidden rounded-xl border border-border bg-card" data-manual-updates>
                  <button
                    type="button"
                    onClick={() => setManualOpen(v => !v)}
                    aria-expanded={manualOpen}
                    className="flex w-full items-center gap-2 px-3 py-2.5 text-left transition-colors hover:bg-muted/40 focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
                  >
                    <AlertTriangle className="h-4 w-4 shrink-0 text-amber-500" />
                    <span className="text-sm font-medium">{manualUpdates.items.length} 个应用需手动处理</span>
                    <ChevronDown className={cn('ml-auto h-4 w-4 shrink-0 text-muted-foreground transition-transform', manualOpen && 'rotate-180')} />
                  </button>
                  {manualOpen && (
                    <div className="border-t border-border">
                      <ul className="divide-y divide-border">
                        {manualUpdates.items.map(item => {
                          const until = formatManualUntil(item.until);
                          const name = apps.find(a => a.appname === item.app)?.display_name || item.app;
                          return (
                            <li key={`${item.app}@${item.version || ''}@${item.reason}`} className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5 px-3 py-2">
                              <span className="text-sm font-medium break-all">{name}</span>
                              {item.version && <span className="text-xs tabular-nums text-muted-foreground">→ {item.version}</span>}
                              <span className="text-xs text-muted-foreground">{item.reason_label || item.reason}</span>
                              {until && <span className="text-xs text-muted-foreground">· {until} 后自动重试</span>}
                              {item.missing && <span className="text-xs text-amber-600">· 缺 {item.missing}</span>}
                            </li>
                          );
                        })}
                      </ul>
                      <div className="flex justify-end px-3 py-2">
                        <button
                          type="button"
                          onClick={() => { switchFilter('update_available'); setManualOpen(false); }}
                          className="inline-flex h-7 items-center rounded-full bg-primary/10 px-3 text-xs font-medium text-primary transition-colors hover:bg-primary/15 focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
                        >
                          去更新
                        </button>
                      </div>
                    </div>
                  )}
                </div>
              )}
              </>)}
              {/* 0.6.535b（用户令）：源列表胶囊跳转后的来源筛选提示，文案改成
                  「☰<源名>的源」——可一键清除；列表已精确过滤到该源。 */}
              {sourceOnly && (
                <div className="mb-3 flex items-center gap-2" data-source-only>
                  <button
                    type="button"
                    onClick={() => setSourceOnly(null)}
                    title="清除来源筛选，显示全部应用"
                    className="inline-flex h-7 max-w-full items-center gap-1.5 rounded-full bg-primary/10 px-3 text-xs font-medium text-primary transition-colors hover:bg-primary/15 focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
                  >
                    <Menu className="h-3.5 w-3.5 shrink-0" />
                    <span className="truncate">「{sourceOnly.label}」的源</span>
                    <X className="h-3.5 w-3.5 shrink-0" />
                  </button>
                </div>
              )}
              {/* 0.6.301（用户定稿）：三种预览模式引入移动端 —— 极简/极光桌面移动
                  共用同一网格（auto-fill/响应式列数已适配窄屏）；标准模式保持
                  各自形态：桌面=卡网格 / 移动=行列表。交互：触屏单击开详情、
                  鼠标双击（见各卡组件的 coarse 分支）。 */}
              {viewMode === 'minimal' ? (
                <MinimalIconGridM apps={displayApps} onDetail={setDetailApp} clickMode={clickMode} highlightKey={highlightKey} />
              ) : viewMode === 'aurora' ? (
                <AuroraGridM apps={displayApps} onDetail={setDetailApp} clickMode={clickMode} highlightKey={highlightKey} />
              ) : isDesktop ? (
                <AppList
                   apps={displayApps}
                   loading={false}
                   onInstall={handleInstall}
                   onUpdate={handleUpdate}
                   upgradeAllowed={upgradeAllowed}
                   onDetail={setDetailApp}
                   onCancelOp={handleCancelOp}
                   filterType={activeFilter}
                   appOperations={appOperations}
                   searchQuery={searchQuery}
                   onSourceFilter={applyTextFilter}
                   onAuthorFilter={applyTextFilter}
                   onDistributorFilter={applyTextFilter}
                   activeTerms={activeSearchTerms}
                   onOpenApp={handleOpenApp}
                   favoriteSet={favoriteSet}
                   onToggleFavorite={handleToggleFavorite}
                   clickMode={clickMode}
                   highlightKey={highlightKey}
                   onControl={handleControl}
                   controlling={controlling}
                   /* 0.6.360（用户定稿）：卡面「⋯ 更多」菜单的次要动作 */
                   onUninstall={handleUninstall}
                   onIgnoreUpdate={handleIgnoreUpdate}
                   onUnignoreUpdate={handleUnignoreUpdate}
                   /* 0.6.362：卡面装完本地缓存 FPK → 刷新目录与缓存计数 */
                   onInstallDone={() => { void loadApps(); void refreshFpkCount(); }}
                   /* 0.6.671（用户令）：卡面「⋯ 更多」→ 分享 */
                   onShare={handleShare}
                />
              ) : (
                <AppRowList
                  apps={displayApps}
                  onInstall={handleInstall}
                  onUpdate={handleUpdate}
                  onDetail={setDetailApp}
                  onCancelOp={handleCancelOp}
                  appOperations={appOperations}
                  searchQuery={searchQuery}
                  filterType={activeFilter}
                  upgradeAllowed={upgradeAllowed}
                  onSourceFilter={applyTextFilter}
                  onAuthorFilter={applyTextFilter}
                  onDistributorFilter={applyTextFilter}
                  activeTerms={activeSearchTerms}
                  onOpenApp={handleOpenApp}
                  favoriteSet={favoriteSet}
                  onToggleFavorite={handleToggleFavorite}
                  highlightKey={highlightKey}
                  onControl={handleControl}
                  controlling={controlling}
                  /* 0.6.365（用户令）：移动端行内 ⋯ 菜单的次要动作，与桌面卡面同源 */
                  onUninstall={handleUninstall}
                  onIgnoreUpdate={handleIgnoreUpdate}
                  onUnignoreUpdate={handleUnignoreUpdate}
                  onInstallDone={() => { void loadApps(); void refreshFpkCount(); }}
                  /* 0.6.671（用户令）：行内「⋯ 更多」→ 分享 */
                  onShare={handleShare}
                />
              )}
            </>
          ) : loadStatus === 'loading' ? (
            <div className="flex flex-col items-center justify-center h-64">
              <Loader2 className="h-8 w-8 animate-spin text-muted-foreground mb-4" />
              <p className="text-sm text-muted-foreground">正在加载应用列表...</p>
            </div>
          ) : (
            <div className="flex flex-col items-center justify-center h-64 max-w-sm mx-auto">
              {loadStatus === 'retrying' && (
                <Loader2 className="h-8 w-8 animate-spin text-primary mb-6" />
              )}
              {loadStatus === 'failed' && (
                <WifiOff className="h-8 w-8 text-muted-foreground mb-6" />
              )}
              <div className="w-full space-y-2 mb-6">
                {loadMessages.map((msg, i) => (
                  <div key={i} className="flex items-center gap-2 text-sm">
                    {msg.status === 'info' && i === loadMessages.length - 1 ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin text-primary shrink-0" />
                    ) : msg.status === 'success' ? (
                      <CircleCheck className="h-3.5 w-3.5 text-emerald-500 shrink-0" />
                    ) : msg.status === 'error' ? (
                      <CircleX className="h-3.5 w-3.5 text-destructive shrink-0" />
                    ) : (
                      <div className="h-3.5 w-3.5 shrink-0" />
                    )}
                    <span className={cn(
                      msg.status === 'error' ? 'text-destructive' :
                      msg.status === 'success' ? 'text-emerald-500' :
                      'text-muted-foreground'
                    )}>{msg.text}</span>
                  </div>
                ))}
              </div>
              {loadStatus === 'failed' && (
                <div className="flex gap-2">
                  <Button size="sm" onClick={triggerReload}>
                    <RefreshCw className="mr-1.5 h-3.5 w-3.5" />
                    重试
                  </Button>
                  <Button size="sm" variant="outline" onClick={() => setSettingsVisible(true)}>
                    <Settings className="mr-1.5 h-3.5 w-3.5" />
                    更换加速节点
                  </Button>
                </div>
              )}
            </div>
          )}
        </main>
      </div>

      {/* 移动端底部 dock（iOS App Store 标签栏）：
          始终挂载，键盘弹出时靠 bottomOffset 下移钉在物理屏幕底边
          （被键盘盖住、不跟键盘上移、收起无回弹）；仅 pan 型壳兜底
          时整体隐藏。 */}
      {!dockHidden && (
        <MobileDock
          active={activeFilter}
          onSelect={handleDockTap}
          updateCount={counts.update_available}
          updateBadge={updateBadge}
          updateIssues={updateIssues}
          storeHasUpdate={storeHasUpdate}
          order={dockOrder ?? undefined}
          bottomOffset={dockOffsetPx}
        />
      )}

      {/* 0.6.230（用户定稿）：「苹果风」底部毛玻璃 Dock（桌面端）——
          原左侧菜单模块（发现 / 全部 / 已安装 / 有更新 / 设置）搬到这里；
          悬浮居中、圆角、毛玻璃（backdrop-blur），有更新时右上角小红点，
          计数放 title 提示里（保持 Dock 干净，贴近 macOS 观感）。
          0.6.284（用户报「网页版排序不起作用+太小太短」）：
          ① 应用系统设置「Dock 栏排序」（此前桌面端固定顺序，设置只对移动端生效）；
          ② 整体加大加宽：按钮 70→88px、图标 24→28px、字号 10→11px、留白全面加大。
          0.6.316（用户定稿「大一点、长一点」）：按钮 88→100px、图标 28→32px、
          字号 11→12px、gap-3→gap-4、px-4 py-3→px-5 py-3.5、圆角 26→28px，
          整体宽 ~530→~620px；移动端 Dock 不加尺寸（只贴底，见 MobileDock）。 */}
      {/* 0.6.379（用户令）：Dock 自适应**只做移动端**，网页端保持原固定宽度样式。 */}
      <nav className="hidden md:flex fixed bottom-2 left-1/2 -translate-x-1/2 z-30 items-end gap-4 rounded-[28px] border border-white/10 bg-card/55 px-5 py-3.5 shadow-2xl shadow-black/40 backdrop-blur-2xl">
        {(() => {
          type DockKey = 'recommended' | 'all' | 'installed' | 'update_available';
          const items: { key: DockKey; label: string; icon: React.ElementType; count: number }[] = [
            { key: 'recommended', label: '发现', icon: Compass, count: counts.recommended },
            { key: 'all', label: '全部', icon: LayoutGrid, count: counts.all },
            { key: 'installed', label: '已安装', icon: CheckCircle2, count: counts.installed },
            { key: 'update_available', label: '有更新', icon: RefreshCw, count: counts.update_available },
            // 0.6.325 C6（用户令）：「下载」移出 Dock=顶栏搜索框后按钮+主页上方弹窗
          ];
          // 与 MobileDock.orderTabs 同逻辑：按已存顺序排，缺 key 追加末尾
          if (!dockOrder || dockOrder.length === 0) return items;
          const byKey = new Map(items.map((t) => [t.key as string, t]));
          const out: typeof items = [];
          for (const k of dockOrder) {
            const t = byKey.get(k);
            if (t) { out.push(t); byKey.delete(k); }
          }
          for (const t of byKey.values()) out.push(t);
          return out;
        })().map(({ key, label, icon: Icon, count }) => {
          const active = activeFilter === key;
          return (
            <button
              key={key}
              type="button"
              onClick={() => handleDockTap(key)}
              title={key === 'update_available' && updateIssues > 0 ? `${label}（${count}），${updateIssues} 项需处理` : `${label}（${count}）`}
              className={cn(
                'relative flex w-[100px] flex-col items-center gap-1.5 rounded-2xl px-2 py-2 transition-[background-color,color,transform] duration-100 active:scale-90',
                active ? 'bg-primary/15 text-primary' : 'text-muted-foreground hover:bg-white/5 hover:text-foreground'
              )}
            >
              <Icon className="h-8 w-8" strokeWidth={active ? 2.2 : 1.8} />
              <span className={cn('text-[12px] leading-none', active && 'font-semibold')}>{label}</span>
              {/* 批次①：红点=有应用可更新；琥珀点=无应用可更新但有需人工处理项 */}
              {key === 'update_available' && updateBadge !== 'none' && (
                <span className={cn('absolute right-3 top-1 h-2 w-2 rounded-full', updateBadge === 'red' ? 'bg-destructive' : 'bg-amber-500')} />
              )}
            </button>
          );
        })}
        <span className="mx-1 h-9 w-px self-center bg-border/60" />
        <button
          type="button"
          onClick={() => setSettingsVisible(true)}
          title="设置"
          className="relative flex w-[100px] flex-col items-center gap-1.5 rounded-2xl px-2 py-2 text-muted-foreground transition-[background-color,color,transform] duration-100 hover:bg-white/5 hover:text-foreground active:scale-90"
        >
          <div className="relative">
            <Settings className="h-8 w-8" strokeWidth={1.8} />
            {storeHasUpdate && (
              <span className="absolute -right-1 -top-0.5 h-2 w-2 rounded-full bg-destructive" />
            )}
          </div>
          <span className="text-[12px] leading-none">设置</span>
        </button>
      </nav>

      {selfUpdateActive && selfUpdateState && (
        <ProgressOverlay
          visible={true}
          message={selfUpdateState.message}
          progress={selfUpdateState.progress}
          speed={selfUpdateState.speed}
          downloaded={selfUpdateState.downloaded}
          total={selfUpdateState.total}
        />
      )}

      {/* 后台任务进度（退出应用后继续跑的安装/更新，轮询展示）；
          321R7 B：安装/更新成功通知带「查看」→ 定位到刚装的应用 */}
      <BackgroundTasksIndicator onView={handleViewApp} />

      <Suspense fallback={null}>
        <SettingsPage
          open={settingsVisible}
          onOpenChange={handleSettingsOpenChange}
          initialTab={settingsTab ?? undefined}
          onTabChange={setSettingsTab}
          onStoreUpdate={handleStoreUpdate}
          aurora={viewMode === 'aurora'}
          onCatalogChanged={() => setTimeout(() => loadApps(), 2500)}
          onOpenSourceApps={openSourceApps}
        />
      </Suspense>

      {wizardApp && (
        <Suspense fallback={null}>
        <WizardDialog
          appDisplayName={wizardApp.display_name}
          wizard={wizardDef}
          loading={wizardLoading}
          onCancel={() => {
            setWizardApp(null);
            setWizardDef(null);
            setWizardLoading(false);
            setPanelWizardParams(null);
          }}
          onConfirm={(params, opts) => {
            const app = wizardApp;
            const panelParams = panelWizardParams;
            // 0.6.269：源向导参数（pending）+ FPK 向导参数 合并下发
            const pending = pendingSourceParamsRef.current;
            pendingSourceParamsRef.current = [];
            setWizardApp(null);
            setWizardDef(null);
            setWizardLoading(false);
            setPanelWizardParams(null);
            const merged = [...pending, ...params];
            void runInstall(app, merged.length ? merged : undefined, panelParams ?? undefined, false, opts?.allowUserAuthorizationPaths);
          }}
        />
        </Suspense>
      )}

      {/* 0.6.5xx：官方 cloud 升级确认（平台要求确认向导字段）——
          收集后带 ?wizard= 重入更新；与上面的安装向导状态互不干扰 */}
      {updateWizardApp && (
        <LazyBoundary>
        <Suspense fallback={null}>
          <WizardDialog
            appDisplayName={updateWizardApp.display_name}
            wizard={updateWizardDef}
            loading={false}
            mode="update"
            missing={updateWizardMissing}
            onCancel={() => {
              setUpdateWizardApp(null);
              setUpdateWizardDef(null);
              setUpdateWizardMissing([]);
            }}
            onConfirm={(params, opts) => {
              const app = updateWizardApp;
              setUpdateWizardApp(null);
              setUpdateWizardDef(null);
              setUpdateWizardMissing([]);
              void handleUpdate(app, params.length ? params : undefined, undefined, opts?.allowUserAuthorizationPaths);
            }}
          />
        </Suspense>
        </LazyBoundary>
      )}

      {/* 0.6.5xx：依赖占用 / 许可协议——详情由后端 error.detail 提供 */}
      {updateBlocked && (
        <LazyBoundary>
        <Suspense fallback={null}>
          <UpdateBlockedDialog
            appName={updateBlocked.app.display_name}
            kind={updateBlocked.detail.kind as 'dependency_blocked' | 'license_required'}
            blockers={updateBlocked.detail.blockers}
            version={updateBlocked.detail.version}
            busy={updateBlockedBusy}
            onClose={() => setUpdateBlocked(null)}
            onStopAndRetry={
              updateBlocked.detail.kind === 'dependency_blocked'
                ? async () => {
                    // 0.6.547：不在前端逐个停用——后端在升级操作里停用并保证恢复。
                    const target = updateBlocked;
                    setUpdateBlockedBusy(true);
                    setUpdateBlocked(null);
                    void handleUpdate(target.app, undefined, true);
                    setUpdateBlockedBusy(false);
                  }
                : undefined
            }
          />
        </Suspense>
        </LazyBoundary>
      )}

      {/* 0.6.269：源声明的安装向导（moo.json wizard.fields，键名由应用定义） */}
      {sourceWizardApp && (
        <Suspense fallback={null}>
        <SourceWizardDialog
          appDisplayName={sourceWizardApp.display_name}
          fields={sourceWizardApp.wizard?.fields ?? []}
          onCancel={() => {
            pendingSourceParamsRef.current = [];
            setSourceWizardApp(null);
          }}
          onConfirm={(params) => {
            const app = sourceWizardApp;
            pendingSourceParamsRef.current = params;
            setSourceWizardApp(null);
            void continueInstall(app);
          }}
        />
        </Suspense>
      )}

      {panelApp && panelDetail && (
        <Suspense fallback={null}>
        <PanelInstallDialog
          detail={panelDetail}
          loading={panelLoading}
          onCancel={() => {
            setPanelApp(null);
            setPanelDetail(null);
            setPanelLoading(false);
          }}
          onConfirm={(params: PanelInstallParams) => {
            const app = panelApp;
            setPanelApp(null);
            setPanelDetail(null);
            setPanelLoading(false);
            // 官方通道：体积/依赖确认后先静默预取向导（后端会先下载包再取
            // install/info，安装时直接复用）。带向导则弹向导，否则直接装。
            // 预取失败不阻塞安装（与 FPK 通道同一契约）。
            setPanelWizardParams(params);
            setWizardApp(app);
            setWizardLoading(true);
            setWizardDef(null);
            fetchWizard(app.appname)
              .then((w) => {
                const wizError = w?.error;
                if (wizError && wizError.trim()) {
                  // 0.6.684：官方安装预取向导返回 error（黑名单 / appname 守卫等）→
                  // 提示并中止，不回落 runInstall 二次下载安装后才报错。
                  setWizardApp(null);
                  setWizardDef(null);
                  setWizardLoading(false);
                  setPanelWizardParams(null);
                  toast.error(wizError, {
                    duration: 8000,
                    action: {
                      label: '上报',
                      onClick: () => setReportTarget({ app: app.appname, step: 'wizard', error: wizError })
                    }
                  });
                  return;
                }
                if (wizardNeedsDialog(w, 'install')) {
                  setWizardDef(w);
                  setWizardLoading(false);
                  return;
                }
                setWizardApp(null);
                setWizardLoading(false);
                setPanelWizardParams(null);
                void runInstall(app, undefined, params);
              })
              .catch(() => {
                setWizardApp(null);
                setWizardLoading(false);
                setPanelWizardParams(null);
                void runInstall(app, undefined, params);
              });
          }}
        />
        </Suspense>
      )}

      {/* 0.6.312 B2：安装冲突四分支对话框（同名组已有已装卡时点「安装」）。 */}
      <AlertDialog open={!!installConflict} onOpenChange={(open) => !open && setInstallConflict(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {installConflict?.branch === 'same' && '已安装相同版本'}
              {installConflict?.branch === 'lineage' && '已安装同宗版本'}
              {installConflict?.branch === 'different' && '与已装版本来源不同'}
              {installConflict?.branch === 'official' && '官方应用由平台管理'}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {installConflict?.branch === 'same' &&
                `「${installConflict.app.display_name}」已安装相同版本（同来源 v${installConflict.app.latest_version || '-'}），无需重复安装。`}
              {installConflict?.branch === 'lineage' &&
                `「${installConflict.app.display_name}」已装版本与本卡可验证同宗（同发布仓库或同构建）。直接安装=就地升级，保留 @appdata 数据目录。`}
              {installConflict?.branch === 'different' &&
                `「${installConflict.app.display_name}」已装版本与本卡来自不同源、不同构建。覆盖安装保留数据目录，但跨构建兼容性无保证；建议先卸载已装版本再安装本卡。`}
              {installConflict?.branch === 'official' &&
                `「${installConflict.app.display_name}」已装版本为官方平台应用，更新/卸载请到 fnOS 面板（应用中心）操作。`}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            {installConflict?.branch === 'lineage' && (
              <>
                <AlertDialogCancel>取消</AlertDialogCancel>
                <AlertDialogAction onClick={proceedConflictInstall}>直接安装</AlertDialogAction>
              </>
            )}
            {installConflict?.branch === 'different' && (
              <>
                <AlertDialogCancel>取消（先卸载已装版本）</AlertDialogCancel>
                <AlertDialogAction onClick={proceedConflictInstall}>仍要覆盖安装</AlertDialogAction>
              </>
            )}
            {(installConflict?.branch === 'same' || installConflict?.branch === 'official') && (
              <AlertDialogAction onClick={() => setInstallConflict(null)}>知道了</AlertDialogAction>
            )}
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <Suspense fallback={null}>
        <AppDetailDialog
          app={detailApp}
          open={!!detailApp}
          // 0.6.325 C4：详情内可能完成过 FPK 下载/缓存安装 → 关闭后重拉下载数
          onOpenChange={(open) => { if (!open) { setDetailApp(null); void refreshFpkCount(); } }}
          onInstall={handleInstall}
          // 0.6.325 C5：详情内「已下载」直接安装成功 → 刷新目录（已装态）+下载计数
          onLocalInstallDone={() => { void loadApps(); void refreshFpkCount(); }}
          onUpdate={handleUpdate}
          onIgnoreUpdate={handleIgnoreUpdate}
          onUnignoreUpdate={handleUnignoreUpdate}
          onToggleHide={handleToggleHide}
          // 0.6.326f：详情页「禁用fork源 / 恢复fork源」成功后刷新目录
          //（禁用源 → 该源全部卡片从列表消失；恢复 → 回来）。
          // 0.6.326z4：恢复（启用）时后端会顺带后台重拉该源（约 1~3s），故补两次
          // 延时刷新让卡片自己回来——此前实测要等一次刷新轮次（~20 分钟）。
          onSourceToggled={() => {
            void loadApps();
            window.setTimeout(() => { void loadAppsRef.current(); }, 2500);
            window.setTimeout(() => { void loadAppsRef.current(); }, 8000);
          }}
          onUninstall={handleUninstall}
          onCancelOp={handleCancelOp}
          operation={detailApp ? opForApp(appOperations, detailApp) : undefined}
          onSourceFilter={applyTextFilter}
          onAuthorFilter={applyTextFilter}
          onDistributorFilter={applyTextFilter}
          activeTerms={activeSearchTerms}
          onOpenApp={handleOpenApp}
          onControl={handleControl}
          controlling={controlling}
          isFavorite={detailApp ? favoriteSet.has(detailApp.key || detailApp.appname) : false}
          onToggleFavorite={handleToggleFavorite}
          aurora={viewMode === 'aurora'}
          /* D3（0.6.579）：同名候选表 → 按 key 切到该卡详情（沿用既有详情通道）。
             列表里找不到（被去重隐藏的卡）就用最小骨架开对话框——AppDetailDialog
             会用 key 拉 /api/apps/{key} 补齐全字段（显式引用逃生门）。 */
          onOpenKey={(key) => {
            if (!key) return;
            const found = appsRef.current.find(a => a.key === key);
            setDetailApp(found ?? ({ key } as AppInfo));
            setHighlightKey(key);
          }}
        />
      </Suspense>

      {/* 0.6.671（用户令）：列表「⋯ 更多 → 分享」海报弹窗（独立于详情页挂载） */}
      {shareApp && (
        <Suspense fallback={null}>
          <SharePosterDialog
            app={shareApp}
            open
            onOpenChange={(open) => { if (!open) setShareApp(null); }}
          />
        </Suspense>
      )}

      {/* 安装/更新成功大弹窗已移除（0.6.119）：顶部通知栏统一提示「XX 安装成功」 */}

      <Suspense fallback={null}>
        <ReportFailureDialog
          open={!!reportTarget}
          onClose={() => setReportTarget(null)}
          app={reportTarget?.app || ''}
          step={reportTarget?.step || ''}
          errorMessage={reportTarget?.error || ''}
        />
      </Suspense>

      {/* 0.6.615（用户令）：卸载弹窗二选一（保留数据 / 删除数据）。
          点「取消」只关弹窗，不发起任何卸载请求。 */}
      <UninstallDialog
        app={uninstallTarget}
        open={!!uninstallTarget}
        impact={uninstallImpact}
        onOpenChange={(open) => { if (!open) closeUninstallDialog(); }}
        onConfirm={(deleteData) => {
          const target = uninstallTarget;
          closeUninstallDialog();
          if (target) void performUninstall(target, deleteData);
        }}
      />

      {/* 0.6.325 C6（用户令）：「下载」列表弹窗——浮在主页上方（居中卡片、遮罩 45%、
          四周留边，非全屏）；列表段复用共用 FpkDownloads（挂载自取数、行内安装/
          删除/向导，折叠态与设置页共享 localStorage fpk-list-collapsed） */}
      <Dialog
        open={fpkListOpen}
        onOpenChange={(open) => {
          setFpkListOpen(open);
          if (!open) void refreshFpkCount();
        }}
      >
        <DialogContent className="max-w-2xl max-h-[85vh] overflow-y-auto overflow-x-hidden">
          <DialogTitle className="sr-only">已下载的 FPK</DialogTitle>
          {/* 0.6.325 C7（用户令）：Radix 关闭「×」（right-4 top-4，底边 32px）与
              FpkDownloads 头部行右端折叠/展开钮（行顶边 28px）垂直几乎贴合 →
              列表块整体下移 16px，× 与头部行留 12px 间隙（组件本身不动，
              设置页宿主零变化）。
              C8（用户令）：弹窗「不能左右滑动」+ 行内安装/删除钮不得露在卡片外
              ——根因=Grid 内容列 min-width:auto 被 nowrap 文件名撑到 min-content
              （实测 390 端 scrollWidth 443 > clientWidth 364=可横向拖动、右侧钮
              被裁到卡片外）→ 本包裹层加 min-w-0 让列可收缩到可用宽（行内名字
              本就 truncate + min-w-0，收缩后正常省略号），并给 DialogContent 加
              overflow-x-hidden 双保险（内容已适配，不会裁掉任何控件）。 */}
          <div className="pt-4 min-w-0">
          {/* 0.6.325 C13（用户报「移动端点下载按钮弹窗跳闪」）：
              根因=FpkDownloads 仅在 fpkFiles.length>0 时渲染列表容器，
              取数那 ~200ms 内弹窗高度只有「头部行」→ DOM 实测定格 89px 停留
              约 200ms 后一次性跳到 334px（+240px，正是 max-h-60 列表区）。
              （宿主 {fpkCount===0} 空态块**不是**本处成因：点开时角标已知
              计数非 0，实测 empty 恒 false。）
              修法=给列表区定高（stableHeight：加载/空/满同占 h-60、内部滚动），
              空态内容由 emptyHint 渲染在同一恒高区内（故删除宿主的独立空态块，
              同时消除「确实 0 条」场景同样存在的 160px 高度跳变）。
              既有定稿不动：非全屏居中卡片 / max-h-[85vh] 内滚 / pt-4 避让 × /
              min-w-0 + overflow-x-hidden / defaultExpanded / 折叠态持久化。 */}
          <FpkDownloads
            defaultExpanded
            stableHeight
            enableUpload
            emptyHint={(
              <div className="flex flex-col items-center justify-center text-muted-foreground">
                <Download className="h-10 w-10 mb-3 opacity-40" />
                <p className="text-sm font-medium">暂无已下载的 FPK</p>
                <p className="text-sm mt-1">在应用详情页点「下载 FPK」，或在设置页上传本地 FPK 后，会出现在这里</p>
              </div>
            )}
            onCountChange={setFpkCount}
            onCatalogChanged={() => setTimeout(() => loadApps(), 2500)}
          />
          </div>
        </DialogContent>
      </Dialog>
      {localFpk && (
        <LocalFpkInstall target={localFpk} onClose={() => setLocalFpk(null)} />
      )}
      {dragFpk && (
        <div className="fixed inset-0 z-[70] flex items-center justify-center bg-background/70 backdrop-blur-sm">
          <div className="rounded-xl border-2 border-dashed border-primary/60 px-10 py-8 text-center">
            <Download className="mx-auto mb-3 h-8 w-8 text-primary" />
            <p className="text-sm font-medium">松手即可安装该 FPK</p>
            <p className="mt-1 text-xs text-muted-foreground">仅接受 .fpk 安装包</p>
          </div>
        </div>
      )}
      {/* 通知栏（对齐 fn-knock 模式）：顶部居中、3 秒自动消失；
          visibleToasts=1 = 同一时刻只显示最新 1 条，其余排队折叠隐藏
          （前一条消失后自动顶上来），绝不出现多条通知栏上下排列 */}
      <Toaster position="top-center" duration={3000} visibleToasts={1} gap={8} />
      </div>
    </>
  );
};

export default App;

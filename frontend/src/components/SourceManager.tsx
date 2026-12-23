import React, { useState, useEffect, useCallback } from 'react';
import { fetchSources, addSourcesBatch, removeSource, renameSource, syncSource, syncAllSources, toggleSource, syncSourceList, fetchSettings, updateSettings, reorderSources, toggleSourceFavorite, type SourceEntry } from '../api/client';
import { Button } from "@/components/ui/button"
import { Badge } from "@/components/ui/badge"
import { Switch } from "@/components/ui/switch"
import {
  Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogHeader,
  AlertDialogFooter,
  AlertDialogTitle,
  AlertDialogDescription,
  AlertDialogCancel,
  AlertDialogAction,
} from "@/components/ui/alert-dialog"
import { Loader2, Plus, Trash2, ExternalLink, Link2, RefreshCw, ListTree, ChevronDown, Check, Activity, MoreHorizontal, Copy, GripVertical, Star, ShieldAlert, KeyRound, Search, X, DownloadCloud, Menu } from 'lucide-react'
import { cn } from '@/lib/utils'
import { shouldWarnPlainHttp } from '@/lib/sourceWarnings'
import { copyTextToClipboard } from '@/lib/clipboard'
import { listSyncText } from '@/lib/probeTiming'
import { toast } from 'sonner'
import OfficialOAuthDialog from './OfficialOAuthDialog'
import ScrollScrubber from './ScrollScrubber'
import { SourceCareInline, SourceCareSecondLine } from './SourceCareBadges'

interface SourceManagerProps {
  /** 源列表变化后通知父组件刷新应用目录 */
  onCatalogChanged?: () => void;
  /** 父级「保存」动作计数；变化时退出抖动排序模式（界面收敛到静态） */
  saveCounter?: number;
  /** 0.6.535（用户令）：行内「列表」按钮——跳到主页「全部」并只显示该源的应用 */
  onOpenSourceApps?: (src: SourceEntry) => void;
  /** 设置页内容滚动容器：供应用源列表右侧固定 Scroll Scrubber 使用 */
  scrollContainerRef?: React.RefObject<HTMLElement | null>;
}

/** 0.6.216 P1①：明文 http 源警示规则抽到 lib（官方源豁免，见 sourceWarnings） */

/** 0.6.326z：源重合率（只读信号）——档位文案 + 中性色。
 * 纪律：三档共用同一套 muted 体系（仅描边深浅不同），不用红黄警告色；
 * 只陈述数值事实，不出现「搬运/盗用/抄袭/危险」等定性词；
 * **不提供任何按钮**（不作为停源依据，见 OVERLAP_326Z_PLAN.md）。 */
const overlapRiskLabel = (risk?: string): string =>
  risk === 'high' ? '重合高' : risk === 'medium' ? '重合中' : '重合低'

const overlapTone = (risk?: string): string =>
  risk === 'high'
    ? 'border-border/80 text-foreground/80'
    : risk === 'medium'
      ? 'border-border/60 text-muted-foreground'
      : 'border-border/40 text-muted-foreground'

const overlapPct = (v?: number): string => `${Math.round((v ?? 0) * 100)}%`

const SourceManager: React.FC<SourceManagerProps> = ({ onCatalogChanged, saveCounter = 0, onOpenSourceApps, scrollContainerRef }) => {
  const [sources, setSources] = useState<SourceEntry[]>([]);
  const [loading, setLoading] = useState(true);
  // 0.6.346（用户令）：应用源搜索——列表卡前面加搜索框，输入即筛选，
  // 结果可点（或回车）一键直达：滚到该源行并高亮 2.5s。
  const [srcQuery, setSrcQuery] = useState('');
  const [srcJumpId, setSrcJumpId] = useState<string | null>(null);
  const searching = srcQuery.trim() !== '';
  useEffect(() => {
    if (!srcJumpId) return;
    const t = setTimeout(() => setSrcJumpId(null), 2500);
    return () => clearTimeout(t);
  }, [srcJumpId]);
  const srcMatches = React.useMemo(() => {
    const q = srcQuery.trim().toLowerCase();
    if (!q) return sources;
    return sources.filter(s =>
      [s.name, s.url, s.homepage].some(v => (v || '').toLowerCase().includes(q)));
  }, [sources, srcQuery]);
  const jumpToSource = useCallback((src: SourceEntry) => {
    setSrcJumpId(src.id);
    // 等一帧让筛选后的列表落盘，再滚（设置页的滚动容器是对话框内部 div）
    setTimeout(() => {
      const el = document.querySelector<HTMLElement>(`[data-source-id="${CSS.escape(src.id)}"]`);
      if (el) el.scrollIntoView({ block: 'center', behavior: 'smooth' });
    }, 60);
  }, []);
  const [input, setInput] = useState('');
  const [adding, setAdding] = useState(false);
  const [removingId, setRemovingId] = useState<string | null>(null);
  const [syncingId, setSyncingId] = useState<string | null>(null);
  // 0.6.171：一键刷新所有应用源（「刷新源」按钮）
  const [syncingAll, setSyncingAll] = useState(false);
  // 0.6.529（用户令）：「删除源」改为批量删除——进入选择态 → 勾选多个源 →
  // 确认后逐个删除。原「删默认清单历史源」逻辑整体下线。
  const [batchMode, setBatchMode] = useState(false);
  const [batchSel, setBatchSel] = useState<Set<string>>(new Set());
  const [batchDeleting, setBatchDeleting] = useState(false);
  const [batchConfirm, setBatchConfirm] = useState(false);
  // 源列表折叠（本地持久化）
  const [collapsed, setCollapsed] = useState<boolean>(() => {
    try {
      // 默认折叠（无持久化记录时）；用户手动展开/折叠后按保存值
      const v = localStorage.getItem('new-store.sources.collapsed');
      return v === null ? true : v === '1';
    } catch { return true; }
  });
  const [togglingId, setTogglingId] = useState<string | null>(null);
  // 内置源列表自动同步（列表地址固定用内置/配置值，界面不再暴露输入框）
  const [listAuto, setListAuto] = useState(true);
  // 0.6.512：内网源开关已移除（远端清单不收录本地/内网源，开关无实际用途）
  // 0.6.334：GitHub API token（可选）——服务端只回传「是否已配置」，
  // token 本身永不下发；保存/清除均即时生效（无需重启）。
  const [tokenSet, setTokenSet] = useState(false);
  const [tokenInput, setTokenInput] = useState('');
  const [savingToken, setSavingToken] = useState(false);
  // 2026-11-26 B-SRC-LISTSYNC：上次同步痕迹（时间 + 上轮新增数），
  // 此前成功且无新增时前端一片空白，用户无法判断自动同步是否在跑。
  const [listSyncMeta, setListSyncMeta] = useState<{ last_list_sync_at?: string; last_list_sync_added?: number }>({});
  const [syncingList, setSyncingList] = useState(false);
  const [savingList, setSavingList] = useState(false);
  // 应用源自动监测（连续无应用自动关闭 + 空源沉底）
  const [autoCare, setAutoCare] = useState(true);
  const [savingCare, setSavingCare] = useState(false);
  // 点击复制源地址（短暂高亮反馈）
  const [copiedId, setCopiedId] = useState<string | null>(null);
  const copyTimerRef = React.useRef<ReturnType<typeof setTimeout> | null>(null);
  // 一键复制全部源地址（短暂 ✓ 反馈）
  const [copiedAll, setCopiedAll] = useState(false);
  const copyAllTimerRef = React.useRef<ReturnType<typeof setTimeout> | null>(null);
  // 0.6.314 B：自动复制真实失败（剪贴板 API 不可用且 execCommand 兜底也失败）时，
  // 弹出对话框展示完整文本供手动全选复制，不再假报「已复制」
  const [copyFailText, setCopyFailText] = useState<string | null>(null);
  // 0.6.319j：失败弹框 refs——单 URL=只读 input 自动聚焦+全选（一步 Ctrl+C）；
  // 多行=code 块「全选」按钮（Range 选中整块）。旧版裸 URL 墙观感=用户报的「乱码」
  const copyFailInputRef = React.useRef<HTMLInputElement>(null);
  const copyFailCodeRef = React.useRef<HTMLElement>(null);
  useEffect(() => {
    if (copyFailText === null || copyFailText.includes('\n')) return;
    // Radix 打开后自动聚焦第一个可聚焦元素；再延迟一步确保选区落上
    const t = setTimeout(() => {
      const el = copyFailInputRef.current;
      if (el) { el.focus(); el.select(); }
    }, 60);
    return () => clearTimeout(t);
  }, [copyFailText]);
  // 重命名应用源（⋯ 设置按钮 → 弹窗）
  const [renameSrc, setRenameSrc] = useState<SourceEntry | null>(null);
  const [renameValue, setRenameValue] = useState('');
  // 0.6.532（用户令）：删除源改为行内两段式确认（点一次变红，3s 内再点才删）——
  // 与加速源 / FPK / 备份删除同口径，不再弹确认对话框。
  const [confirmDelId, setConfirmDelId] = useState<string | null>(null);
  const confirmDelTimer = React.useRef<ReturnType<typeof setTimeout> | null>(null);
  const armRemove = (src: SourceEntry) => {
    if (confirmDelId === src.id) {
      if (confirmDelTimer.current) { clearTimeout(confirmDelTimer.current); confirmDelTimer.current = null; }
      setConfirmDelId(null);
      void handleRemove(src);
      return;
    }
    setConfirmDelId(src.id);
    if (confirmDelTimer.current) clearTimeout(confirmDelTimer.current);
    confirmDelTimer.current = setTimeout(() => {
      confirmDelTimer.current = null;
      setConfirmDelId(null);
    }, 3000);
  };
  // 0.6.253：官方应用中心 OAuth 免登录连接对话框
  const [oauthOpen, setOauthOpen] = useState(false);
  const [renaming, setRenaming] = useState(false);
  // ── 长按抖动排序（参考 knock 子域排序）─────────────────────────────────
  // 非排序态：长按源行 500ms（手指不移）进入抖动模式；
  // 抖动态：再长按 150ms 抓住某行拖动换位，落位即保存；点「完成」/短按退出。
  // 飞牛应用中心（官方源）固定最顶部，不参与排序。
  const [wiggle, setWiggle] = useState(false);
  const [dragIdx, setDragIdx] = useState<number | null>(null);
  const [dragOffset, setDragOffset] = useState(0);
  const [targetIdx, setTargetIdx] = useState<number | null>(null);
  const [savingOrder, setSavingOrder] = useState(false);
  const lpTimerRef = React.useRef<ReturnType<typeof setTimeout> | null>(null);
  const pressRef = React.useRef<{ x: number; y: number; idx: number; pointerId: number; grabbed: boolean; moved: boolean; entered: boolean } | null>(null);
  // 刚由长按进入抖动模式：屏蔽该次按压的后续 click（避免 URL 复制按钮副作用）
  const wiggleJustEnteredRef = React.useRef(false);
  const rowElsRef = React.useRef<(HTMLDivElement | null)[]>([]);
  const ROW_GAP = 8; // space-y-2 行间距

  const openRename = (src: SourceEntry) => {
    setRenameValue(src.name);
    setRenameSrc(src);
  };

  // 关注源（星标，0.6.143）：⋯ 前一颗星；乐观更新 + 失败回滚。
  // 关注源新增应用时后端推 favorite_source_apps 通知。
  const handleFavorite = async (src: SourceEntry) => {
    const next = !src.favorite;
    setSources((prev) => prev.map((s) => (s.id === src.id ? { ...s, favorite: next } : s)));
    try {
      await toggleSourceFavorite(src.id, next);
    } catch (e) {
      setSources((prev) => prev.map((s) => (s.id === src.id ? { ...s, favorite: !next } : s)));
      toast.error(e instanceof Error ? e.message : '更新源关注失败');
    }
  };

  const handleRenameSave = async () => {
    if (!renameSrc || renaming) return;
    const name = renameValue.trim();
    if (name === '') {
      toast.error('源名称不能为空');
      return;
    }
    setRenaming(true);
    try {
      await renameSource(renameSrc.id, name);
      toast.success(`已将应用源「${renameSrc.name}」重命名为「${name}」`);
      setRenameSrc(null);
      await load();
      onCatalogChanged?.(); // 应用列表源徽章跟随新名
    } catch (e) {
      toast.error(e instanceof Error ? e.message : '重命名应用源失败');
    } finally {
      setRenaming(false);
    }
  };

  const handleCopyAll = async () => {
    // 官方应用中心的 url 是面板地址（非源链接），不参与复制；去重保序
    // 0.6.141：无协议的存量地址复制时补 https://（与后端添加归一化双保险）
    const seen = new Set<string>();
    const urls = sources
      .filter((s) => s.id !== 'fnos-official' && s.url)
      .map((s) => (s.url as string).match(/^https?:\/\//i) ? s.url : `https://${s.url}`)
      .filter((u) => {
        const k = u.toLowerCase();
        if (seen.has(k)) return false;
        seen.add(k);
        return true;
      });
    if (urls.length === 0) {
      toast.error('没有可复制的应用源地址');
      return;
    }
    const text = urls.join('\n');
    // 0.6.314 B：校验真实写入结果；两条路都失败 → 弹框展示文本供手动复制
    const ok = await copyTextToClipboard(text);
    if (!ok) {
      setCopyFailText(text);
      return;
    }
    setCopiedAll(true);
    toast.success(`已复制 ${urls.length} 个应用源地址（每行一个）`);
    if (copyAllTimerRef.current) clearTimeout(copyAllTimerRef.current);
    copyAllTimerRef.current = setTimeout(() => setCopiedAll(false), 2000);
  };

  const handleCollapse = () => {
    const next = !collapsed;
    // 0.6.347（用户令）：折叠时清空搜索——搜索框随列表一起收起，
    // 否则残留关键字会让列表在折叠状态下仍然显示。
    if (next) setSrcQuery('');
    setCollapsed(next);
    try { localStorage.setItem('new-store.sources.collapsed', next ? '1' : '0'); } catch { /* ignore */ }
  };

  const handleToggle = async (src: SourceEntry, enabled: boolean) => {
    if (togglingId === src.id) return;
    setTogglingId(src.id);
    try {
      await toggleSource(src.id, enabled);
      toast.success(`应用源「${src.name}」已${enabled ? '开启' : '关闭'}`);
      await load();
      onCatalogChanged?.();
    } catch (e) {
      toast.error(e instanceof Error ? e.message : '切换应用源状态失败');
    } finally {
      setTogglingId(null);
    }
  };

  const load = useCallback(async () => {
    try {
      const res = await fetchSources();
      setSources(res.sources || []);
      setListSyncMeta({ last_list_sync_at: res.last_list_sync_at, last_list_sync_added: res.last_list_sync_added });
    } catch (e) {
      console.error('Failed to load sources:', e);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    load();
    fetchSettings()
      .then((s) => {
        setListAuto(!(s.source_list_disabled ?? false));
        setAutoCare(!(s.source_auto_care_disabled ?? false));
        setTokenSet(!!s.github_token_set);
      })
      .catch(() => {});
  }, [load]);

  // 保存源列表设置（带上现有设置全量回传，避免覆盖其它配置；
  // 列表地址沿用当前值，界面已不提供修改入口）
  const persistListSettings = useCallback(async (auto?: boolean, care?: boolean) => {
    const cur = await fetchSettings();
    await updateSettings({
      check_interval_hours: cur.check_interval_hours,
      mirror: cur.mirror,
      docker_mirror: cur.docker_mirror,
      custom_github_mirror: cur.custom_github_mirror,
      custom_docker_mirror: cur.custom_docker_mirror,
      custom_github_mirrors: cur.custom_github_mirrors,
      custom_docker_mirrors: cur.custom_docker_mirrors,
      install_volume: cur.install_volume,
      source_list_url: cur.source_list_url,
      source_list_disabled: !(auto ?? listAuto),
      // 0.6.512（用户令）：界面不再提供「允许同步内网源」开关——远端清单本来
      // 就不会收录本地/内网源；此处恒为 false，保留字段仅为兼容旧配置。
      source_list_allow_private: false,
      // 全量回传：FPK 下载目录 / 自动监测不能被本组件的保存抹掉
      download_dir: cur.download_dir,
      source_auto_care_disabled: !(care ?? autoCare),
      // 0.6.255：官方源 = 纯 OAuth，无 panel_* 字段可回传
    });
  }, [listAuto, autoCare]);

  const handleListAutoChange = async (v: boolean) => {
    setListAuto(v);
    setSavingList(true);
    try {
      await persistListSettings(v);
      toast.success(v ? '已开启源列表自动同步' : '已关闭源列表自动同步');
    } catch (e) {
      toast.error(e instanceof Error ? e.message : '保存设置失败');
    } finally {
      setSavingList(false);
    }
  };

  // 0.6.512（用户令）：删除「允许同步内网源」开关——远端清单本来就不会收录
  // 本地/内网源，开关没有实际用途；后端字段保留且恒为 false（安全默认不变）。

  const handleCareChange = async (v: boolean) => {
    setAutoCare(v);
    setSavingCare(true);
    try {
      await persistListSettings(undefined, v);
      toast.success(v ? '已开启应用源自动监测' : '已关闭应用源自动监测');
    } catch (e) {
      toast.error(e instanceof Error ? e.message : '保存设置失败');
    } finally {
      setSavingCare(false);
    }
  };

  // 0.6.334：GitHub token（可选）——保存后后端立即 SetToken，无需重启。
  // 只影响「上游溯源」的 fork 关系查询额度（匿名 60/h → 5000/h），
  // 不改动任何源/目录数据；空串 = 清除回匿名。
  const handleSaveToken = async () => {
    const tok = tokenInput.trim();
    if (!tok) {
      toast.error('请先填写 GitHub token');
      return;
    }
    if (!/^(ghp_|github_pat_)/.test(tok)) {
      toast.error('token 应以 ghp_ 或 github_pat_ 开头');
      return;
    }
    setSavingToken(true);
    try {
      await updateSettings({ github_token: tok });
      setTokenSet(true);
      setTokenInput('');
      toast.success('已保存 GitHub token，上游溯源补全将加速');
    } catch (e) {
      toast.error(e instanceof Error ? e.message : '保存 token 失败');
    } finally {
      setSavingToken(false);
    }
  };

  const handleClearToken = async () => {
    setSavingToken(true);
    try {
      await updateSettings({ github_token: '' });
      setTokenSet(false);
      setTokenInput('');
      toast.success('已清除 GitHub token（回到匿名额度）');
    } catch (e) {
      toast.error(e instanceof Error ? e.message : '清除 token 失败');
    } finally {
      setSavingToken(false);
    }
  };

  // 点击源地址复制到剪贴板（短暂 ✓ 反馈）
  const handleCopyUrl = async (src: SourceEntry) => {
    // 0.6.141：无协议的存量地址（如早期的 Blue-Mink 源）复制时补 https://
    const fullUrl = (src.url as string).match(/^https?:\/\//i) ? src.url : `https://${src.url}`;
    // 0.6.314 B：校验真实写入结果；两条路都失败 → 弹框展示文本供手动复制
    const ok = await copyTextToClipboard(fullUrl);
    if (!ok) {
      setCopyFailText(fullUrl);
      return;
    }
    setCopiedId(src.id);
    toast.success(`已复制应用源地址：${src.name}`);
    if (copyTimerRef.current) clearTimeout(copyTimerRef.current);
    copyTimerRef.current = setTimeout(() => setCopiedId(null), 2000);
  };

  const handleSyncList = async () => {
    setSyncingList(true);
    try {
      // 先落盘当前地址/开关，再触发同步
      try {
        await persistListSettings();
      } catch {
        /* 保存失败不阻断同步 */
      }
      const res = await syncSourceList();
      if (res.added > 0) {
        toast.success(
          `源列表同步完成：${res.fetched} 个条目，新增 ${res.added} 个源` +
            (res.added_names?.length ? `（${res.added_names.join('、')}）` : '')
        );
      } else {
        toast.success(`源列表同步完成：${res.fetched} 个条目，没有新源`);
      }
      if (res.failed > 0) {
        const errs = (res.errors || []).slice(0, 3).join('；');
        toast.warning(`源列表同步：${res.failed} 个地址无效（${errs}${(res.errors || []).length > 3 ? '…' : ''}）`);
      }
      // 2026-11-26：失败退避——死链不再每小时被重抓，本轮直接跳过多少条要说清
      if ((res.backoff_skipped ?? 0) > 0) {
        toast.info(`${res.backoff_skipped} 个地址因连续失败被暂时跳过（退避 6~24 小时）`);
      }
      await load();
      onCatalogChanged?.();
    } catch (e) {
      toast.error(e instanceof Error ? e.message : '同步源列表失败');
    } finally {
      setSyncingList(false);
    }
  };

  const lines = input.split('\n').map((l) => l.trim()).filter(Boolean);

  const handleAdd = async () => {
    if (lines.length === 0) {
      toast.error('请输入应用源地址（每行一个）');
      return;
    }
    setAdding(true);
    try {
      const res = await addSourcesBatch(lines.map((url) => ({ url })));
      const ok = res.results.filter((r) => r.ok);
      const dedup = res.results.filter((r) => r.deduped);
      const fail = res.results.filter((r) => !r.ok && !r.deduped);
      if (ok.length > 0) {
        const names = ok.map((r) => `「${r.name}」`).join('、');
        toast.success(`已添加 ${ok.length} 个应用源：${names}`);
      }
      // 0.6.173：重复源（与列表已有/本批已加同地址）只保留一个，友好提示而非报错
      if (dedup.length > 0) {
        const names = dedup.slice(0, 3).map((r) => `「${r.name || r.url}」`).join('、');
        toast.info(`已跳过 ${dedup.length} 个重复应用源（相同地址只保留一个）${names ? `：${names}${dedup.length > 3 ? ' 等' : ''}` : ''}`);
      }
      for (const r of fail) {
        toast.error(`${r.url}：${r.error || '添加失败'}`);
      }
      if (ok.length > 0) setInput('');
      await load();
      onCatalogChanged?.();
    } catch (e) {
      toast.error(e instanceof Error ? e.message : '批量添加应用源失败');
    } finally {
      setAdding(false);
    }
  };

  const handleRemove = async (src: SourceEntry) => {
    setRemovingId(src.id);
    try {
      await removeSource(src.id);
      toast.success(`已移除应用源「${src.name}」`);
      await load();
      onCatalogChanged?.();
    } catch (e) {
      toast.error(e instanceof Error ? e.message : '删除应用源失败');
    } finally {
      setRemovingId(null);
    }
  };

  // ── 抖动排序 handlers（knock 子域排序同款交互）────────────────────────
  const clearLpTimer = () => {
    if (lpTimerRef.current) { clearTimeout(lpTimerRef.current); lpTimerRef.current = null; }
  };
  const exitWiggle = () => {
    clearLpTimer();
    pressRef.current = null;
    setWiggle(false);
    setDragIdx(null);
    setDragOffset(0);
    setTargetIdx(null);
  };
  // 父级点过「保存」→ 退出抖动排序模式（跳过首次挂载；排序已随拖拽落位持久化）
  const lastSaveCounterRef = React.useRef(saveCounter);
  React.useEffect(() => {
    if (lastSaveCounterRef.current === saveCounter) return;
    lastSaveCounterRef.current = saveCounter;
    if (wiggle) exitWiggle();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [saveCounter]);
  const draggableSources = sources.filter((s) => s.id !== 'fnos-official');
  const dragIdxById: Record<string, number> = {};
  draggableSources.forEach((s, i) => { dragIdxById[s.id] = i; });

  // 拖拽只从行左侧 ⠿ 手柄发起（手柄 touch-action:none，移动端浏览器无法把
  // 该手势劫持成页面滚动）；行体本身保持可滚动——抖动态里划行 = 翻页，
  // 短按行体 = 退出排序。行体长按 500ms（手指不动）进入抖动模式。
  const onRowPointerDown = (idx: number, e: React.PointerEvent<HTMLDivElement>) => {
    if (savingOrder) return;
    // 0.6.346：搜索筛选时允许的索引与完整列表不一致，禁用长按排序
    if (searching) return;
    if (e.pointerType === 'mouse' && e.button !== 0) return;
    // 长按右侧控制组/手柄/链接 不进入排序模式，避免误触；
    // 信息区（含 URL 复制按钮）允许长按进入——移动端窄屏下它占行体大部分
    const t = e.target as HTMLElement;
    if (t.closest('.src-controls, .src-handle, a, input, textarea')) return;
    if (pressRef.current && pressRef.current.idx === idx && pressRef.current.grabbed) return; // 手柄已抓住
    clearLpTimer();
    pressRef.current = { x: e.clientX, y: e.clientY, idx, pointerId: e.pointerId, grabbed: false, moved: false, entered: false };
    if (!wiggle) {
      // 非抖动态：长按 500ms 进入抖动模式
      lpTimerRef.current = setTimeout(() => {
        const p = pressRef.current;
        if (!p || p.idx !== idx || p.moved) return;
        p.entered = true; // 本次按压即进入抖动的那次：抬起时保持模式，不退出
        wiggleJustEnteredRef.current = true; // 屏蔽随后的 click（URL 复制等副作用）
        setWiggle(true);
      }, 500);
    } else if (e.pointerType === 'mouse') {
      // 桌面端抖动态：长按行体 150ms 抓住拖拽（鼠标无滚动劫持问题）
      lpTimerRef.current = setTimeout(() => {
        const p = pressRef.current;
        if (!p || p.idx !== idx || p.moved) return;
        p.grabbed = true;
        const el = rowElsRef.current[idx];
        if (el) { try { el.setPointerCapture(p.pointerId); } catch { /* 忽略 */ } }
        setDragIdx(idx);
        setDragOffset(0);
        setTargetIdx(idx);
      }, 150);
    }
    // 抖动态 + 触控行体按压 = 短按退出候选 / 划行滚动，不抓行
  };

  // 手柄按压：立即抓住该行开始拖（手柄上浏览器不可能发起滚动）
  const onHandlePointerDown = (idx: number, e: React.PointerEvent<HTMLButtonElement>) => {
    if (savingOrder || !wiggle) return;
    if (e.pointerType === 'mouse' && e.button !== 0) return;
    e.preventDefault();
    clearLpTimer();
    pressRef.current = { x: e.clientX, y: e.clientY, idx, pointerId: e.pointerId, grabbed: true, moved: false, entered: false };
    const el = rowElsRef.current[idx];
    if (el) {
      try { el.setPointerCapture(e.pointerId); } catch { /* 忽略 */ }
    }
    setDragIdx(idx);
    setDragOffset(0);
    setTargetIdx(idx);
  };

  const onRowPointerMove = (idx: number, e: React.PointerEvent<HTMLDivElement>) => {
    const p = pressRef.current;
    if (!p || p.idx !== idx) return;
    if (!p.moved && Math.abs(e.clientX - p.x) + Math.abs(e.clientY - p.y) > 10) {
      p.moved = true;
      if (!p.grabbed) clearLpTimer(); // 还没抓住就移动了 = 滚动，取消长按判定
      return;
    }
    if (!p.grabbed) return;
    // 已抓住：计算拖动偏移与目标槽位（按各行实际高度累计）
    const els = rowElsRef.current;
    const n = draggableSources.length;
    const heights: number[] = [];
    for (let i = 0; i < n; i++) {
      const el = els[i];
      heights.push((el ? el.offsetHeight : 72) + ROW_GAP);
    }
    const offset = e.clientY - p.y;
    let acc = 0;
    for (let i = 0; i < idx; i++) acc += heights[i];
    const center = acc + heights[idx] / 2 + offset;
    let t = idx;
    acc = 0;
    for (let i = 0; i < n; i++) {
      if (center >= acc + heights[i] / 2) t = i; else break;
      acc += heights[i];
    }
    setDragOffset(offset);
    setTargetIdx(t);
  };

  const onRowPointerUp = (idx: number) => {
    const p = pressRef.current;
    pressRef.current = null;
    clearLpTimer();
    if (!wiggle) return; // 非抖动态：进入抖动由定时器处理；短按/滚动无动作
    if (!p) return; // 无按压记录（如定时器已消费）：保持当前状态
    if (p.entered) return; // 本次按压刚进入抖动模式：保持，不退出
    if (p.grabbed) {
      // 落位：若目标槽位变化则保存排序
      const to = targetIdx;
      setDragIdx(null);
      setDragOffset(0);
      setTargetIdx(null);
      if (to === null || to === idx) return;
      const arr = draggableSources.slice();
      const [moved] = arr.splice(idx, 1);
      arr.splice(to, 0, moved);
      const order = arr.map((s) => s.id);
      setSavingOrder(true);
      reorderSources(order)
        .then(() => {
          setSources((prev) => {
            const off = prev.find((s) => s.id === 'fnos-official');
            return off ? [off, ...arr] : arr;
          });
          toast.success('应用源顺序已保存');
        })
        .catch((e) => toast.error(e instanceof Error ? e.message : '排序保存失败'))
        .finally(() => setSavingOrder(false));
      return;
    }
    if (p.moved) return; // 抖动态里划行滚动：什么都不做
    // 短按行体 = 退出抖动模式（与 iOS 一致）
    exitWiggle();
  };

  const onRowPointerCancel = (idx: number) => {
    const p = pressRef.current;
    pressRef.current = null;
    clearLpTimer();
    // 拖拽被系统手势打断：还原，不保存
    if (wiggle && p && p.idx === idx && p.grabbed) {
      setDragIdx(null);
      setDragOffset(0);
      setTargetIdx(null);
    }
  };

  const handleSync = async (src: SourceEntry) => {
    setSyncingId(src.id);
    try {
      const updated = await syncSource(src.id);
      if (updated.error) {
        toast.error(`源「${src.name}」同步失败：${updated.error}`);
      } else {
        toast.success(`源「${src.name}」同步完成，${updated.app_count} 个应用`);
      }
      await load();
      onCatalogChanged?.();
    } catch (e) {
      toast.error(e instanceof Error ? e.message : '同步应用源失败');
    } finally {
      setSyncingId(null);
    }
  };

  // 一键刷新所有应用源（0.6.171）：后端并发 8 只刷已启用源，单源失败不影响其他
  const handleSyncAll = async () => {
    if (sources.length === 0) return;
    setSyncingAll(true);
    try {
      const r = await syncAllSources();
      if (r.failed.length === 0) {
        toast.success(`已刷新全部 ${r.total} 个应用源`);
      } else {
        const names = r.failed.slice(0, 3).map((f) => f.name).join('、');
        const more = r.failed.length > 3 ? ` 等 ${r.failed.length} 个` : '';
        toast.warning(`已刷新 ${r.synced}/${r.total} 个应用源，失败：${names}${more}`);
      }
      await load();
      onCatalogChanged?.();
    } catch (e) {
      toast.error(e instanceof Error ? e.message : '刷新所有应用源失败');
    } finally {
      setSyncingAll(false);
    }
  };

  // 0.6.529（用户令）：「删除源」= 批量删除模式（不再删默认清单历史源）。
  // 进入选择态后每行出现勾选框，确认后逐个 DELETE；官方源不参与。
  const enterBatch = () => {
    exitWiggle();
    setBatchSel(new Set());
    setBatchMode(true);
    if (collapsed) {
      setCollapsed(false);
      try { localStorage.setItem('new-store.sources.collapsed', '0'); } catch { /* ignore */ }
    }
  };
  const exitBatch = () => {
    setBatchMode(false);
    setBatchSel(new Set());
    setBatchConfirm(false);
  };
  const toggleBatchSel = (id: string) => {
    setBatchSel((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id); else next.add(id);
      return next;
    });
  };
  // 全选/取消全选只作用于当前筛选结果中的非官方源（所见即所选）
  const batchCandidates = srcMatches.filter((s) => s.id !== 'fnos-official');
  const allBatchSelected = batchCandidates.length > 0 && batchCandidates.every((s) => batchSel.has(s.id));
  const toggleBatchAll = () => {
    setBatchSel((prev) => {
      const next = new Set(prev);
      if (allBatchSelected) batchCandidates.forEach((s) => next.delete(s.id));
      else batchCandidates.forEach((s) => next.add(s.id));
      return next;
    });
  };
  const handleBatchDelete = async () => {
    const ids = [...batchSel];
    if (ids.length === 0) return;
    setBatchDeleting(true);
    let ok = 0;
    let failed = 0;
    try {
      // 每批 4 个并发，单源失败不阻断其余（与后端批量同步的并发口径一致）
      for (let i = 0; i < ids.length; i += 4) {
        const chunk = ids.slice(i, i + 4);
        const rs = await Promise.allSettled(chunk.map((id) => removeSource(id)));
        rs.forEach((r) => { if (r.status === 'fulfilled') ok += 1; else failed += 1; });
      }
      if (failed === 0) toast.success(`已删除 ${ok} 个应用源`);
      else toast.warning(`已删除 ${ok} 个应用源，${failed} 个删除失败`);
      setBatchConfirm(false);
      setBatchMode(false);
      setBatchSel(new Set());
      await load();
      onCatalogChanged?.();
    } catch (e) {
      toast.error(e instanceof Error ? e.message : '批量删除应用源失败');
    } finally {
      setBatchDeleting(false);
    }
  };

  return (
    <div className="space-y-3">
      <div className="flex items-center justify-between gap-2">
        <h3 className="text-sm font-medium">
          应用源
        </h3>
        {wiggle ? (
          <Button
            variant="outline"
            size="sm"
            className="h-7 rounded-full px-3 text-xs font-medium"
            onClick={exitWiggle}
            disabled={savingOrder}
          >
            {savingOrder && <Loader2 className="mr-1 h-3 w-3 animate-spin" />}
            完成
          </Button>
        ) : (
          <span className="text-[11px] text-muted-foreground">FnDepot V1/V2 Moo</span>
        )}
      </div>
      {wiggle && (
        <p className="text-[11px] leading-relaxed text-muted-foreground">
          按住源左侧 ⠿ 手柄拖动可调整顺序（飞牛应用中心固定在最顶部）；点「完成」或短按源退出排序。
        </p>
      )}

      {/* 应用源自动监测（连续无应用自动关闭 + 空源沉底；列表折叠也放在这里） */}
      <div className="space-y-2 rounded-lg border border-white/10 bg-card/95 sm:bg-card/55 sm:backdrop-blur-xl p-3">
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-1.5 text-xs font-medium text-foreground">
            <Activity className="h-3.5 w-3.5 text-muted-foreground" />
            应用源自动监测
            {sources.length > 0 && (
              <span className="text-[11px] font-normal text-muted-foreground">
                {sources.length} 个 · {autoCare ? '监测中' : '已关闭'}
              </span>
            )}
          </div>
          {/* 0.6.319k（用户令）：开关与下方「源列表自动同步」卡的开关垂直对齐
              （该卡最右列=折叠/展开钮 w-7=28px + gap-1=4px，此处右侧留同款占位） */}
          <div className="flex items-center gap-1">
            <Switch
              checked={autoCare}
              onCheckedChange={handleCareChange}
              disabled={savingCare}
              title="开启后，应用源连续 5 次无应用将自动关闭，空源自动沉底"
            />
            <div className="w-7" aria-hidden="true" />
          </div>
        </div>
        <p className="text-[11px] leading-relaxed text-muted-foreground">
          持续探测各应用源可用性：连续 5 次无应用将自动关闭该源，空源自动沉底，减少无效抓取。
        </p>
      </div>

      {/* 0.6.318：本卡从列表顶部移到「应用源自动监测」下方；三按钮依次
          同步官源 → 删除默认源 → 恢复官源 */}
      <div className="space-y-2 rounded-lg border border-white/10 bg-card/95 sm:bg-card/55 sm:backdrop-blur-xl p-3">
        <div
          className="flex cursor-pointer items-center justify-between gap-2"
          onClick={handleCollapse}
          title={collapsed ? '点击展开应用源列表' : '点击折叠应用源列表'}
        >
          <div className="flex items-center gap-1.5 text-xs font-medium text-foreground">
            <ListTree className="h-3.5 w-3.5 text-muted-foreground" />
            源列表自动同步
          </div>
          <div className="flex items-center gap-2" onClick={(e) => e.stopPropagation()}>
            {/* 0.6.319k（用户令）：四项依次为 复制 → 刷新 → 开关(打开/关闭) → 折叠/展开 */}
            <Button
              variant="ghost"
              size="icon"
              className="h-7 w-7"
              onClick={handleCopyAll}
              title="复制全部应用源地址（每行一个）"
              aria-label="复制全部应用源地址"
            >
              {copiedAll ? (
                <Check className="h-3.5 w-3.5 text-primary" />
              ) : (
                <Copy className="h-3.5 w-3.5" />
              )}
            </Button>
            <div className="flex items-center gap-1">
              <Switch checked={listAuto} onCheckedChange={handleListAutoChange} disabled={savingList || syncingList} title="开启后每次目录检查自动添加官源列表中的新源" />
              <Button
                variant="ghost"
                size="icon"
                className="h-7 w-7"
                onClick={handleCollapse}
                title={collapsed ? '展开应用源列表' : '折叠应用源列表'}
                aria-label={collapsed ? '展开应用源列表' : '折叠应用源列表'}
              >
                <ChevronDown className={cn("h-3.5 w-3.5 transition-transform", collapsed && "-rotate-90")} />
              </Button>
            </div>
          </div>
        </div>
        <div className="flex gap-2">
          {/* 0.6.529（用户令）：三钮语义重排 ——
              同步源 = 从内置清单发现并添加新源（图标改 DownloadCloud，与加速源
              「同步」同款，避免与刷新源同为 RefreshCw）；
              删除源 = 批量删除模式（文案不变，逻辑从「删历史默认源」改为多选删除）；
              刷新源 = 替代原「恢复源」位置，立即重抓所有已启用源的应用。 */}
          <Button
            variant="outline"
            className="h-9 flex-1 gap-1.5 text-xs"
            onClick={handleSyncList}
            disabled={syncingList || savingList}
            title="从内置源清单自动发现并添加新应用源（只增不删）"
          >
            <DownloadCloud className={`h-3.5 w-3.5 shrink-0 ${syncingList ? 'animate-pulse text-primary' : ''}`} />
            {syncingList ? '同步中…' : '同步源'}
          </Button>
          <Button
            variant={batchMode ? 'destructive' : 'outline'}
            className="h-9 flex-1 gap-1.5 text-xs"
            onClick={() => (batchMode ? exitBatch() : enterBatch())}
            aria-pressed={batchMode}
            disabled={syncingList || savingList || batchDeleting}
            title={batchMode ? '退出批量删除模式' : '批量删除应用源：进入选择态后勾选要删的源'}
          >
            <Trash2 className="h-3.5 w-3.5 shrink-0" />
            删除源
          </Button>
          <Button
            variant="outline"
            className="h-9 flex-1 gap-1.5 text-xs"
            onClick={handleSyncAll}
            disabled={syncingAll || syncingList || savingList || sources.length === 0}
            title="立即重新抓取所有已启用应用源（并发抓取，只刷已启用源）"
          >
            <RefreshCw className={`h-3.5 w-3.5 shrink-0 ${syncingAll ? 'animate-spin text-primary' : ''}`} />
            {syncingAll ? '刷新中…' : '刷新源'}
          </Button>
        </div>
        <p className="text-[11px] leading-relaxed text-muted-foreground">
          「同步源」从内置源清单自动发现并添加新应用源，只增不删；「删除源」进入批量删除模式，勾选后一次删除多个源；「刷新源」立即重新抓取所有已启用源的应用。
        </p>
        {listSyncText(listSyncMeta) && (
          <p className="text-[11px] text-muted-foreground/80">{listSyncText(listSyncMeta)}</p>
        )}
        {batchMode && (
          <div className="flex flex-wrap items-center gap-2 rounded-lg border border-destructive/30 bg-destructive/5 px-3 py-2">
            <span className="text-xs">
              已选 <b className="tabular-nums">{batchSel.size}</b> 个源
            </span>
            <div className="ml-auto flex items-center gap-1.5">
              <Button
                size="sm"
                variant="ghost"
                className="h-7 text-xs"
                onClick={toggleBatchAll}
                disabled={batchCandidates.length === 0 || batchDeleting}
              >
                {allBatchSelected ? '取消全选' : '全选'}
              </Button>
              <Button size="sm" variant="ghost" className="h-7 text-xs" onClick={exitBatch} disabled={batchDeleting}>
                取消
              </Button>
              <Button
                size="sm"
                variant="destructive"
                className="h-7 text-xs"
                onClick={() => setBatchConfirm(true)}
                disabled={batchSel.size === 0 || batchDeleting}
              >
                {batchDeleting ? '删除中…' : `删除 ${batchSel.size} 个`}
              </Button>
            </div>
          </div>
        )}
      </div>

      {/* 0.6.346（用户令）：应用源搜索框——列表卡前面，输入即筛选；命中项可
          单击（或回车跳第一个）一键直达该源：列表滚到对应行并高亮 2.5s。
          0.6.347（用户令）：折叠时搜索框一并收起，展开后与列表一起出现。 */}
      {!collapsed && (
      <div className="space-y-1.5">
        <div className="relative">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input
            value={srcQuery}
            onChange={(e) => { setSrcQuery(e.target.value); if (wiggle) exitWiggle(); }}
            onKeyDown={(e) => {
              if (e.key === 'Enter') { e.preventDefault(); if (srcMatches.length > 0) jumpToSource(srcMatches[0]); }
              if (e.key === 'Escape') setSrcQuery('');
            }}
            placeholder="搜索应用源（名称 / 地址）"
            aria-label="搜索应用源"
            className="h-9 pl-8 pr-8 text-sm"
          />
          {srcQuery !== '' && (
            <button
              type="button"
              onClick={() => setSrcQuery('')}
              aria-label="清空应用源搜索"
              className="absolute right-1.5 top-1/2 -translate-y-1/2 rounded-full p-1 text-muted-foreground hover:text-foreground"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          )}
        </div>
        {searching && (
          <div className="rounded-lg border border-border/40 bg-card/80 p-1">
            {srcMatches.length === 0 ? (
              <p className="px-2 py-1.5 text-[11px] text-muted-foreground">没有匹配的应用源</p>
            ) : (
              <>
                <p className="px-2 py-1 text-[11px] text-muted-foreground">
                  匹配 {srcMatches.length} 个 · 点击直达（回车跳到第一个）
                </p>
                <div className="max-h-44 overflow-auto">
                  {srcMatches.slice(0, 30).map(s => (
                    <button
                      key={s.id}
                      type="button"
                      onClick={() => jumpToSource(s)}
                      className="flex w-full items-center gap-2 rounded px-2 py-1.5 text-left hover:bg-muted/60"
                    >
                      <span className="max-w-[38%] truncate text-xs font-medium">{s.name}</span>
                      <span className="min-w-0 flex-1 truncate text-[11px] text-muted-foreground">{s.url}</span>
                      {s.app_count > 0 && (
                        <span className="shrink-0 text-[10px] text-muted-foreground">{s.app_count} 个</span>
                      )}
                    </button>
                  ))}
                </div>
              </>
            )}
          </div>
        )}
      </div>
      )}

      {(!collapsed || searching) && (loading ? (
        <div className="flex justify-center py-3">
          <Loader2 className="h-4 w-4 animate-spin text-muted-foreground" />
        </div>
      ) : srcMatches.length === 0 ? (
        <p className="text-xs leading-relaxed text-muted-foreground">
          {searching
            ? `没有匹配「${srcQuery.trim()}」的应用源。`
            : '暂无外部应用源。添加后，源中的应用会并入商店目录，来源与作者会在应用上标注。'}
        </p>
      ) : (
        <div className="space-y-2">
          {scrollContainerRef && (
            <ScrollScrubber
              scrollerRef={scrollContainerRef}
              itemSelector="[data-source-id]"
              labelAttribute="data-source-label"
            />
          )}
          {srcMatches.map((src) => {
            const isOfficialSrc = src.id === 'fnos-official';
            const disabled = src.enabled === false;
            // ── 抖动排序（knock 子域排序同款）：本行拖拽状态；官方源 idx=-1 固定最顶 ──
            const idx = dragIdxById[src.id] ?? -1;
            const isDragging = !isOfficialSrc && dragIdx === idx;
            let shift = 0;
            if (!isOfficialSrc && dragIdx !== null && targetIdx !== null && !isDragging) {
              const draggedEl = rowElsRef.current[dragIdx];
              const h = (draggedEl ? draggedEl.offsetHeight : 72) + ROW_GAP;
              if (dragIdx < targetIdx && idx > dragIdx && idx <= targetIdx) shift = -h;
              else if (dragIdx > targetIdx && idx >= targetIdx && idx < dragIdx) shift = h;
            }
            // 行内容（官方行 / 可排序行共用）：拖动时控件淡出但保留占位，布局不跳
            const rowContent = (
              <>
              {/* 0.6.529（用户令）：批量删除模式——每行左侧勾选框（官方源除外） */}
              {batchMode && !isOfficialSrc && (
                <button
                  type="button"
                  role="checkbox"
                  aria-checked={batchSel.has(src.id)}
                  aria-label={`选择源 ${src.name}`}
                  onClick={(e) => { e.stopPropagation(); toggleBatchSel(src.id); }}
                  className={cn(
                    'flex h-5 w-5 shrink-0 items-center justify-center rounded-md border transition-colors',
                    batchSel.has(src.id)
                      ? 'border-primary bg-primary text-primary-foreground'
                      : 'border-border/60 text-transparent hover:border-primary/60',
                  )}
                >
                  <Check className="h-3.5 w-3.5" />
                </button>
              )}
              {wiggle && !isOfficialSrc && (
                <button
                  type="button"
                  onPointerDown={(e) => onHandlePointerDown(idx, e)}
                  onContextMenu={(e) => e.preventDefault()}
                  className="src-handle -ml-1.5 shrink-0 cursor-grab touch-none select-none rounded p-1 active:cursor-grabbing"
                  title="按住拖动排序"
                  aria-label={`拖动排序 ${src.name}`}
                >
                  <GripVertical className="h-4 w-4 text-muted-foreground" />
                </button>
              )}
              <div className={`min-w-0 flex-1 ${wiggle && !isOfficialSrc ? 'pointer-events-none' : ''}`}>
                <div className="flex items-center gap-2">
                  <span className="truncate text-sm font-medium">{src.name}</span>
                  {/* 0.6.535b（用户令）：三条横杠与「数量」合并成一个胶囊——点它跳到主页
                      只看该源的应用（精确匹配 app.source，不靠搜索词条）。图标改用 Menu
                      （三条等长横杠，区别于筛选漏斗的递减横杠）；批量选择态只留数字不可点。 */}
                  {src.app_count > 0 && (onOpenSourceApps && !batchMode ? (
                    <button
                      type="button"
                      onClick={(e) => { e.stopPropagation(); onOpenSourceApps(src); }}
                      title={`只看「${src.name}」的源（${src.app_count} 个应用）`}
                      aria-label={`只看源 ${src.name} 的 ${src.app_count} 个应用`}
                      className="inline-flex h-5 shrink-0 items-center gap-1 rounded-full bg-secondary px-1.5 text-[10px] font-normal tabular-nums text-secondary-foreground transition-colors hover:bg-primary/15 hover:text-primary focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
                    >
                      <Menu className="h-3 w-3 shrink-0" />
                      {src.app_count}
                    </button>
                  ) : (
                    <Badge
                      variant="secondary"
                      className="h-5 shrink-0 whitespace-nowrap px-1.5 text-[10px] font-normal tabular-nums"
                      title={`${src.app_count} 个应用`}
                    >
                      {src.app_count}
                    </Badge>
                  ))}
                  {/* 策略停用的源改由自动监测角标说「已自动停用（+原因）」，避免
                      同一状态挂两枚徽标；用户手动关闭仍显示「已关闭」。 */}
                  {disabled && src.disabled_by !== 'auto-care' && (
                    <Badge variant="outline" className="h-5 shrink-0 whitespace-nowrap px-1.5 text-[10px] font-normal text-muted-foreground">
                      已关闭
                    </Badge>
                  )}
                  {/* 2026-11-26 CARE（P1-2 分因）：宽屏 inline 角标，失败态与空源态
                      文案分开；窄屏下沉到 URL 行下第二行（见下方 SourceCareSecondLine），
                      不占源名横向空间。 */}
                  <SourceCareInline src={src} />
                  {src.error && (
                    <Badge variant="destructive" className="h-5 shrink-0 whitespace-nowrap px-1.5 text-[10px] font-normal">
                      不可用
                    </Badge>
                  )}
                </div>
                <div className="mt-0.5 flex items-center gap-1.5 text-xs text-muted-foreground">
                  {/* 0.6.319j：官方源行的 url 字段是中文说明文字（非真实地址），
                      点击复制会得到无意义的 https:// 中文串（用户报「乱码」来源之一）
                      → 改纯文本不可复制；其余源保持点击复制 */}
                  {isOfficialSrc || batchMode ? (
                    <span
                      className="min-w-0 flex-1 truncate text-left"
                      title={isOfficialSrc ? '官方应用中心：走本机面板通道，无需复制地址' : undefined}
                    >
                      {src.url}
                    </span>
                  ) : (
                    <button
                      type="button"
                      onClick={() => handleCopyUrl(src)}
                      className="min-w-0 flex-1 cursor-pointer truncate text-left hover:text-foreground hover:underline"
                      title="点击复制应用源地址"
                    >
                      {src.url}
                    </button>
                  )}
                  {/* 0.6.216 P1①：http 明文源警示（展示层，不影响下载逻辑）。
                      官方应用源（fnos-official）豁免：它是平台本机面板地址，属可信来源，
                      对它标「未加密」只会误导；其余 http 明文源（社区源/自建源）仍保留警示。 */}
                  {shouldWarnPlainHttp(src) && (
                    <span
                      title="非加密 http 源：下载内容未做传输完整性保护，请核对 sha256"
                      className="shrink-0 text-amber-500"
                    >
                      <ShieldAlert className="h-3 w-3" />
                    </span>
                  )}
                  {copiedId === src.id && <Check className="h-3 w-3 shrink-0 text-primary" />}
                  {src.homepage && !batchMode && (
                    <a
                      href={src.homepage}
                      target="_blank"
                      rel="noreferrer"
                      className="shrink-0 hover:text-foreground"
                      title={src.homepage}
                    >
                      <ExternalLink className="h-3 w-3" />
                    </a>
                  )}
                </div>
                {/* 2026-11-26 CARE：窄屏（<sm）第二行——分因小字，不挤压源名与应用数胶囊 */}
                <SourceCareSecondLine src={src} />
                {/* 0.6.326z：源重合率（只读一行）——与「最相似的对方源」的应用名/版本
                    重合情况。只读：无按钮、不影响源状态；官方源恒不显示。 */}
                {!isOfficialSrc && src.overlap_risk && src.overlap_risk !== 'none' && (
                  <div
                    className="src-overlap mt-0.5 flex items-center gap-1.5 text-[11px] text-muted-foreground"
                    data-overlap-risk={src.overlap_risk}
                    title={`按应用名/版本与其它源比对：本方 ${src.overlap_self_count ?? 0} 个应用中 ${src.overlap_name_count ?? 0} 个同名、${src.overlap_exact_count ?? 0} 个同名同版本；仅供参考，不影响任何源的状态`}
                  >
                    <Badge
                      variant="outline"
                      className={cn('h-5 shrink-0 whitespace-nowrap px-1.5 text-[10px] font-normal', overlapTone(src.overlap_risk))}
                    >
                      {overlapRiskLabel(src.overlap_risk)}
                    </Badge>
                    <span className="min-w-0 truncate">
                      与「{src.overlap_with}」应用重合 {overlapPct(src.overlap_name_ratio)}（版本精确 {overlapPct(src.overlap_exact_ratio)}）· 本方独有 {src.overlap_unique_names ?? 0} 个应用
                    </span>
                  </div>
                )}
                {src.error && (
                  <div className="mt-0.5 truncate text-[11px] text-red-500">{src.error}</div>
                )}
              </div>
              {/* 右侧两组：[收藏 + ⋯ 设置] 与 [刷新 + 开关 + 删除]（0.6.319k 用户令：
                  行按钮依次为 收藏 → 刷新 → 打开 → 删除），组内 6px、组间 12px；
                  危险操作（删除）与日常操作（刷新/开关）视觉分离；抖动模式下控件隐藏（保留占位）。
                  .src-controls 供长按排序的守卫识别（长按控件不进入排序） */}
              <div className={`src-controls flex shrink-0 items-center gap-1.5 ${(wiggle || batchMode) && !isOfficialSrc ? 'pointer-events-none opacity-0' : ''}`}>
                {/* 0.6.253：官方源 OAuth 免登录连接（iframe 内嵌授权页 + 验证码输入） */}
                {isOfficialSrc && (
                  <Button
                    variant="ghost"
                    size="icon"
                    className="h-7 w-7 rounded-full"
                    onClick={() => setOauthOpen(true)}
                    title="连接官方应用中心：新面板走「OAuth授权登录」，旧面板走「临时登录面板」"
                    aria-label="连接官方应用中心"
                  >
                    <KeyRound className="h-3.5 w-3.5" />
                  </Button>
                )}
                {/* 关注星标（0.6.143）：⋯ 前；关注源新增应用时推通知 */}
                <Button
                  variant="ghost"
                  size="icon"
                  className="h-7 w-7 rounded-full"
                  onClick={() => handleFavorite(src)}
                  title={src.favorite ? '取消关注该源' : '关注该源（新增应用时通知）'}
                  aria-label={src.favorite ? `取消关注源 ${src.name}` : `关注源 ${src.name}`}
                >
                  <Star
                    className={`h-3.5 w-3.5 ${src.favorite ? 'fill-amber-400 text-amber-400' : 'text-muted-foreground'}`}
                  />
                </Button>
                {/* 源设置（⋯ → 重命名；官方源名固定不可改） */}
                <Button
                  variant="ghost"
                  size="icon"
                  className="h-7 w-7 rounded-full"
                  onClick={() => openRename(src)}
                  disabled={isOfficialSrc || renaming}
                  title={isOfficialSrc ? '官方源名称固定不可改' : `重命名源 ${src.name}`}
                  aria-label={`重命名源 ${src.name}`}
                >
                  <MoreHorizontal className="h-3.5 w-3.5" />
                </Button>
              </div>
              <div className={`src-controls flex shrink-0 items-center gap-1.5 ${(wiggle || batchMode) && !isOfficialSrc ? 'pointer-events-none opacity-0' : ''}`}>
                {/* 手动同步 */}
                <Button
                  variant="ghost"
                  size="icon"
                  className="h-7 w-7 rounded-full"
                  onClick={() => handleSync(src)}
                  disabled={src.enabled === false || syncingId === src.id || removingId === src.id}
                  title={src.enabled === false ? '源已关闭，先开启才能同步' : '立即同步该源'}
                  aria-label={`同步源 ${src.name}`}
                >
                  <RefreshCw className={`h-3.5 w-3.5 ${syncingId === src.id ? 'animate-spin text-primary' : ''}`} />
                </Button>
                {/* 开/关（0.6.319k 从第一组挪来，置于 刷新 与 删除 之间；
                    自动匹配：关后该源不参与同步，目录内已有应用保留可检索） */}
                <Switch
                  checked={src.enabled !== false}
                  onCheckedChange={(v) => handleToggle(src, v)}
                  disabled={isOfficialSrc}
                  title={src.enabled === false ? '开启该应用源' : '关闭该应用源'}
                />
                <Button
                  variant="ghost"
                  size="icon"
                  className={`h-7 w-7 rounded-full ${confirmDelId === src.id ? 'bg-red-500/15 text-red-500 hover:bg-red-500/20 hover:text-red-500' : 'hover:bg-destructive/10 hover:text-destructive'}`}
                  onClick={() => armRemove(src)}
                  disabled={isOfficialSrc || removingId === src.id}
                  title={isOfficialSrc
                    ? '官方应用中心不可删除'
                    : confirmDelId === src.id
                      ? '再点一次确认删除（该源应用不再出现在目录，已安装应用与数据不受影响）'
                      : '删除该应用源（点一次先变红确认）'}
                  aria-label={confirmDelId === src.id ? `确认删除源 ${src.name}` : `删除源 ${src.name}`}
                >
                  {removingId === src.id ? (
                    <Loader2 className="h-3.5 w-3.5 animate-spin" />
                  ) : (
                    <Trash2 className="h-3.5 w-3.5" />
                  )}
                </Button>
              </div>
              </>
            );
            if (isOfficialSrc) {
              // 飞牛应用中心：固定最顶部，不参与抖动/排序
              return (
                <div
                  key={src.id}
                  data-source-id={src.id}
                  data-source-label={src.name}
                  className={`flex items-center gap-3 rounded-lg border bg-card/95 px-3 py-2 sm:bg-card/55 ${disabled ? 'opacity-55' : ''} ${srcJumpId === src.id ? 'border-primary/50 ring-2 ring-primary/40' : ''}`}
                >
                  {rowContent}
                </div>
              );
            }
            // 可排序行：外层负责拖动位移（transform），内层负责抖动动画（rotate），两层不冲突
            return (
              <div
                key={src.id}
                data-source-id={src.id}
                data-source-label={src.name}
                ref={(el) => { rowElsRef.current[idx] = el; }}
                onPointerDown={(e) => { if (!batchMode) onRowPointerDown(idx, e); }}
                onPointerMove={(e) => { if (!batchMode) onRowPointerMove(idx, e); }}
                onPointerUp={() => { if (!batchMode) onRowPointerUp(idx); }}
                onPointerCancel={() => { if (!batchMode) onRowPointerCancel(idx); }}
                onContextMenu={(e) => e.preventDefault()}
                onClickCapture={(e) => {
                  // 长按刚进入抖动模式：吞掉该次按压的 click（URL 复制等副作用）
                  if (wiggleJustEnteredRef.current) {
                    e.preventDefault();
                    e.stopPropagation();
                    wiggleJustEnteredRef.current = false;
                  }
                }}
                className={`select-none ${isDragging ? 'relative z-20' : ''}`}
                style={{
                  transform: isDragging ? `translateY(${dragOffset}px)` : shift !== 0 ? `translateY(${shift}px)` : undefined,
                  transition: isDragging ? 'none' : shift !== 0 ? 'transform 150ms ease' : undefined,
                }}
              >
                <div
                  className={`flex items-center gap-3 rounded-lg border bg-card/95 px-3 py-2 sm:bg-card/55 ${disabled ? 'opacity-55' : ''} ${isDragging ? 'shadow-lg' : ''} ${wiggle && !isDragging ? 'animate-wiggle' : ''} ${srcJumpId === src.id ? 'border-primary/50 ring-2 ring-primary/40' : ''} ${batchMode ? 'cursor-pointer' : ''} ${batchMode && batchSel.has(src.id) ? 'border-primary/60 ring-2 ring-primary/30' : ''}`}
                  onClick={batchMode ? () => toggleBatchSel(src.id) : undefined}
                  style={wiggle && !isDragging ? { animationDelay: `${idx * 40}ms` } : undefined}
                >
                  {rowContent}
                </div>
              </div>
            );
          })}
        </div>
      ))}

      {/* 重命名应用源（⋯ 打开；应用列表源徽章自动跟随） */}
      <Dialog open={!!renameSrc} onOpenChange={(v) => { if (!v) setRenameSrc(null); }}>
        <DialogContent className="sm:max-w-md rounded-[18px] max-h-[calc(100dvh-2rem)] flex flex-col border-border/20 shadow-appstore bg-card">
          <DialogHeader>
            <DialogTitle>重命名应用源</DialogTitle>
            <DialogDescription>
              将「{renameSrc?.name}」改为新名称，应用列表中的源徽章会同步更新。
            </DialogDescription>
          </DialogHeader>
          <Input
            value={renameValue}
            onChange={(e) => setRenameValue(e.target.value)}
            onKeyDown={(e) => { if (e.key === 'Enter') handleRenameSave(); }}
            maxLength={32}
            placeholder="源名称（最多 32 字符）"
            className="h-10 font-mono text-sm"
            autoFocus
          />
          <DialogFooter className="gap-2 sm:gap-2">
            <Button variant="ghost" onClick={() => setRenameSrc(null)}>
              取消
            </Button>
            <Button onClick={handleRenameSave} disabled={renaming || renameValue.trim() === ''}>
              {renaming && <Loader2 className="mr-1.5 h-3.5 w-3.5 animate-spin" />}
              保存
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* 0.6.529（用户令）：批量删除确认（危险操作二次确认） */}
      <AlertDialog open={batchConfirm} onOpenChange={(v) => { if (!v && !batchDeleting) setBatchConfirm(false); }}>
        <AlertDialogContent className="sm:max-w-md rounded-[18px] border-border/20 shadow-appstore bg-card">
          <AlertDialogHeader>
            <AlertDialogTitle>批量删除应用源</AlertDialogTitle>
            <AlertDialogDescription>
              将删除已选中的 <b className="text-foreground">{batchSel.size}</b> 个应用源。
              删除后这些源的应用将不再出现在目录中，也不再检测更新；已安装的应用与其数据不受影响。
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={batchDeleting}>取消</AlertDialogCancel>
            <Button variant="destructive" onClick={handleBatchDelete} disabled={batchDeleting || batchSel.size === 0}>
              {batchDeleting && <Loader2 className="mr-1.5 h-3.5 w-3.5 animate-spin" />}
              {batchDeleting ? '删除中…' : `删除 ${batchSel.size} 个源`}
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      {/* 0.6.314 B：自动复制失败（非 secure context / execCommand 兜底失败）
          → 诚实提示，展开完整文本供手动全选复制，不再假报「已复制」。
          0.6.319j（用户报「复制时是一串乱码」）：旧版直接把原始 URL 墙倒进 code 块，
          观感=乱码。重做为——单 URL=只读 input 自动聚焦+全选（一步 Ctrl/Cmd+C）；
          多行（复制全部）=整洁列表+「全选」按钮（Range 选中后 Ctrl/Cmd+C）。 */}
      <AlertDialog open={copyFailText !== null} onOpenChange={(v) => { if (!v) setCopyFailText(null); }}>
        <AlertDialogContent className="sm:max-w-md rounded-[18px] border-border/20 shadow-appstore bg-card">
          <AlertDialogHeader>
            <AlertDialogTitle>自动复制未成功</AlertDialogTitle>
            <AlertDialogDescription>
              {copyFailText && copyFailText.includes('\n')
                ? '当前环境不允许自动写入剪贴板。点下方「全选」选中全部地址，再复制（Ctrl+C / ⌘+C / 长按复制）：'
                : '当前环境不允许自动写入剪贴板。下方地址已自动选中，直接复制即可（Ctrl+C / ⌘+C / 长按复制）：'}
            </AlertDialogDescription>
          </AlertDialogHeader>
          {copyFailText && !copyFailText.includes('\n') ? (
            <Input
              ref={copyFailInputRef}
              readOnly
              value={copyFailText}
              className="h-9 rounded-full border-border/40 bg-muted/60 px-4 font-mono text-xs"
            />
          ) : (
            <div className="space-y-1.5">
              <code
                ref={copyFailCodeRef}
                className="block max-h-44 w-full select-text overflow-auto whitespace-pre-wrap break-all rounded-lg bg-muted/70 p-3 font-mono text-xs leading-relaxed text-foreground"
              >
                {copyFailText}
              </code>
              <Button
                size="sm"
                className="h-8 rounded-full border-border/40 bg-muted/60 text-foreground hover:bg-muted hover:text-foreground"
                onClick={() => {
                  const el = copyFailCodeRef.current;
                  if (!el) return;
                  const range = document.createRange();
                  range.selectNodeContents(el);
                  const sel = window.getSelection();
                  if (!sel) return;
                  sel.removeAllRanges();
                  sel.addRange(range);
                }}
              >
                全选
              </Button>
            </div>
          )}
          <AlertDialogFooter>
            <AlertDialogAction>知道了</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      {/* 0.6.253：官方应用中心 OAuth 免登录连接（iframe 内嵌授权页 + 返回钮 + 验证码输入） */}
      <OfficialOAuthDialog
        open={oauthOpen}
        onOpenChange={setOauthOpen}
        onCatalogChanged={onCatalogChanged}
      />

      <div className="space-y-2 rounded-lg border border-white/10 bg-card/95 sm:bg-card/55 sm:backdrop-blur-xl p-3">
        <div className="flex items-center gap-1.5 text-xs font-medium text-foreground">
          <Link2 className="h-3.5 w-3.5 text-muted-foreground" />
          添加应用源
          {lines.length > 1 && (
            <Badge variant="secondary" className="h-4 px-1 text-[10px]">
              {lines.length} 行
            </Badge>
          )}
          {/* 0.6.532（用户令）：输入框一键清空；0.6.534（用户令）：图标改用与「删除源」同款垃圾桶 */}
          <Button
            variant="ghost"
            size="sm"
            className="ms-auto h-6 px-2 text-[11px] text-muted-foreground hover:text-foreground"
            onClick={() => setInput('')}
            disabled={!input}
            title="清空输入框"
            aria-label="清空应用源输入框"
          >
            <Trash2 className="mr-0.5 h-3.5 w-3.5" />
            清空
          </Button>
        </div>
        {/* 0.6.537（用户令）：示例不再用作者自己的 FnDepot 仓（会被误认成已填写的内容），
            改两条通用示例：GitHub 仓库 + Moo 协议 JSON 直链。 */}
        <textarea
          value={input}
          onChange={(e) => setInput(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && (e.metaKey || e.ctrlKey) && !adding) {
              e.preventDefault();
              handleAdd();
            }
          }}
          placeholder={'每行一个源地址，回车换行继续输入，例如：\nhttps://github.com/SomeAuthor/Apps\nhttps://example.com/moo.json'}
          rows={3}
          className="w-full resize-y scroll-mb-[45vh] rounded-md border border-input bg-background px-3 py-2 text-xs leading-relaxed placeholder:text-muted-foreground/60 focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring"
        />
        <div className="flex items-center justify-between gap-2">
          <p className="text-[11px] leading-relaxed text-muted-foreground">
            支持 FnDepot V1/V2、 Moo协议（JSON 直链或 GitHub 仓库）与 conversun/fnos-apps。源名自动取仓库作者名，重名时自动追加仓库名区分；同一仓库的不同链接（仓库/直链/双协议）只保留一个。
          </p>
          <Button size="sm" onClick={handleAdd} disabled={adding || lines.length === 0} className="h-8 shrink-0">
            {adding ? (
              <Loader2 className="mr-1 h-3.5 w-3.5 animate-spin" />
            ) : (
              <Plus className="mr-1 h-3.5 w-3.5" />
            )}
            {adding ? '验证中…' : `添加${lines.length > 1 ? ` ${lines.length} 个` : ''}`}
          </Button>
        </div>
      </div>

      {/* 0.6.334：GitHub API token（可选）——「上游溯源」靠 GitHub 仓库 fork
          关系判定搬运来源；匿名 60 次/小时补满 159 个源仓要数小时（用户实测
          覆盖率掉到 45%、picoclaw 33 张卡全无溯源）。配置 token 后 5000 次/小时，
          冷装几分钟内补满。token 加密保存、只在本机进程内使用，界面只回显
          「已配置」，不回显内容。 */}
      <div className="space-y-2 rounded-lg border border-white/10 bg-card/95 sm:bg-card/55 sm:backdrop-blur-xl p-3">
        <div className="flex items-center gap-1.5 text-xs font-medium text-foreground">
          <KeyRound className="h-3.5 w-3.5 text-muted-foreground" />
          GitHub Token（可选）
          <Badge variant={tokenSet ? 'secondary' : 'outline'} className="h-5 px-1.5 text-[10px] font-normal">
            {tokenSet ? '已配置' : '未配置 · 匿名 60 次/小时'}
          </Badge>
        </div>
        <p className="text-[11px] leading-relaxed text-muted-foreground">
          用于加速「上游溯源」的 fork 关系探测：配置后额度 5000 次/小时，冷装几分钟内补满；不配置也能工作，只是补全更慢。Token 加密保存、仅本机使用，不会下发到页面。Moo Mate 会自动复用这里的 Token，无需在伴侣侧重复填写。
        </p>
        <div className="flex items-center gap-2">
          <Input
            type="password"
            value={tokenInput}
            onChange={(e) => setTokenInput(e.target.value)}
            placeholder={tokenSet ? '已配置（重新填写可覆盖）' : 'ghp_… 或 github_pat_…'}
            className="h-9 min-w-0 flex-1 text-xs"
            autoComplete="off"
          />
          <Button
            variant="outline"
            className="h-9 shrink-0 gap-1.5 text-xs"
            onClick={handleSaveToken}
            disabled={savingToken || !tokenInput.trim()}
            title="保存 GitHub token（立即生效，无需重启）"
          >
            <KeyRound className={`h-3.5 w-3.5 ${savingToken ? 'animate-pulse text-primary' : ''}`} />
            保存
          </Button>
          {tokenSet && (
            <Button
              variant="ghost"
              className="h-9 shrink-0 text-xs text-muted-foreground"
              onClick={handleClearToken}
              disabled={savingToken}
              title="清除 token，回到匿名额度"
            >
              清除
            </Button>
          )}
        </div>
      </div>

    </div>
  );
};

export default SourceManager;

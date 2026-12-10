import { useEffect, useState } from 'react';
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from '@/components/ui/dialog';
import { Button } from '@/components/ui/button';
import { toast } from 'sonner';
import { Check, Copy } from 'lucide-react';
import { fetchDiagnostic } from '@/api/client';
import type { DiagnosticResponse } from '@/api/client';
import {
  FAULT_TYPES,
  asFaultType,
  buildIssueUrl,
  composeReportMarkdown,
  detectErrorCode,
  faultLabel,
  inferFaultType,
  issueTitle,
  stepLabel,
} from '@/lib/failureReport';
import type { FaultType } from '@/lib/failureReport';

interface ReportFailureDialogProps {
  open: boolean;
  onClose: () => void;
  app: string;
  step: string;
  errorMessage: string;
}

/** 上报正文的默认落点：Moo 自己的仓库（安装/升级失败属 Moo 链路）。 */
const DEFAULT_ISSUE_URL = 'https://github.com/Blue-Mink/moo/issues/new';

/**
 * 0.6.617：把后端解析的面板基址换成本浏览器可达的应用中心地址。
 * 回环地址是 Moo 进程视角的，用户浏览器多半访问不到 → 用当前 origin。
 */
export function isAppCenterError(code: number | null): boolean {
  return code === 10900 || code === 10371;
}

export function appCenterHref(raw?: string): string {
  const fallback = `${window.location.origin}/app-center`;
  if (!raw) return fallback;
  try {
    const u = new URL(raw);
    if (['127.0.0.1', 'localhost', '::1', '[::1]'].includes(u.hostname)) return fallback;
    return raw;
  } catch {
    return fallback;
  }
}

export function ReportFailureDialog({ open, onClose, app, step, errorMessage }: ReportFailureDialogProps) {
  const [loading, setLoading] = useState(false);
  const [data, setData] = useState<DiagnosticResponse | null>(null);
  const [fetchError, setFetchError] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);
  // 0.6.610：故障类型按失败步骤/错误码先猜一个（可改），故障描述由用户补充。
  const [faultType, setFaultType] = useState<FaultType>('other');
  const [description, setDescription] = useState('');

  useEffect(() => {
    let mounted = true;
    if (open && app) {
      // Use setTimeout to avoid synchronous setState in effect
      setTimeout(() => {
        if (!mounted) return;
        setLoading(true);
        setFetchError(null);
        setData(null);
        setDescription('');
        setFaultType(inferFaultType(step, errorMessage));
      }, 0);
      fetchDiagnostic(app, step, errorMessage)
        .then((res) => {
          if (mounted) setData(res);
        })
        .catch((err) => {
          if (mounted) setFetchError(err instanceof Error ? err.message : String(err));
        })
        .finally(() => {
          if (mounted) setLoading(false);
        });
    } else {
      setTimeout(() => {
        if (!mounted) return;
        setLoading(false);
        setData(null);
        setFetchError(null);
      }, 0);
    }
    return () => {
      mounted = false;
    };
  }, [open, app, step, errorMessage]);

  // 0.6.610：上报改用「故障类型 + 故障描述 + 环境 + 日志」的 Markdown，
  // 不再是整段 JSON；URL 预填正文（logLimit 控制长度，完整版走复制）。
  const buildMarkdown = () => {
    if (data?.report) {
      return composeReportMarkdown(data.report, faultType, description, { logLimit: 3000 });
    }
    return [
      '### 故障类型', faultLabel(faultType), '',
      '### 故障描述', description.trim() || '（未填写）', '',
      '### 错误信息', '```text', errorMessage || '（空）', '```',
    ].join('\n');
  };

  const handleReport = () => {
    // 0.6.610：默认落到 Moo 自己的仓库（Blue-Mink/moo）。此前指向 FnDepot
    // （应用源索引仓），安装/升级失败要绕一圈才回到 Moo。后端 issue_url 优先。
    const base = data?.issue_url || DEFAULT_ISSUE_URL;
    const title = data?.report
      ? issueTitle(data.report, faultType)
      : `[故障] ${faultLabel(faultType)}：${app}`;
    window.open(buildIssueUrl(base, title, buildMarkdown()), '_blank');
  };

  const handleCopy = () => {
    navigator.clipboard.writeText(buildMarkdown())
      .then(() => {
        setCopied(true);
        window.setTimeout(() => setCopied(false), 2000);
        toast.success('已复制上报内容');
      })
      .catch(() => toast.error('复制失败'));
  };

  // 0.6.617：10900（平台要求签名确认）/ 10371（官方中心装的应用被社区卡升级拒绝）
  // 都是「必须去应用中心手动处理」的场景——给一键入口，别让用户自己翻。
  const errorCode = data?.report?.error_code ?? detectErrorCode(errorMessage || '');
  const showAppCenter = isAppCenterError(errorCode);

  const copyButton = (
    <Button variant="outline" size="sm" onClick={handleCopy} title="复制上报内容（Markdown）">
      {copied ? <Check className="h-4 w-4 text-primary" /> : <Copy className="h-4 w-4" />}
    </Button>
  );

  return (
    <Dialog open={open} onOpenChange={(isOpen) => !isOpen && onClose()}>
      <DialogContent className="rounded-[18px] sm:max-w-[600px] max-h-[calc(100dvh-2rem)] overflow-y-auto border-border/20 shadow-appstore bg-card">
        <DialogHeader>
          <DialogTitle>应用操作失败</DialogTitle>
          <DialogDescription>
            选好故障类型、补充一句描述，我们会附上自动诊断信息一起提交。
          </DialogDescription>
        </DialogHeader>

        {/* 0.6.610：先让用户说清「哪类故障 / 发生了什么」，再看自动诊断。 */}
        <div className="space-y-3">
          <div className="space-y-1.5">
            <label htmlFor="report-fault-type" className="text-xs text-muted-foreground">故障类型</label>
            <select
              id="report-fault-type"
              value={faultType}
              onChange={(e) => setFaultType(asFaultType(e.target.value))}
              className="h-9 w-full rounded-md border border-input bg-transparent px-3 text-sm focus:outline-none focus:ring-1 focus:ring-ring"
            >
              {FAULT_TYPES.map((f) => (
                <option key={f.id} value={f.id} className="bg-card text-foreground">{f.label}</option>
              ))}
            </select>
          </div>
          <div className="space-y-1.5">
            <div className="flex items-center justify-between">
              <label htmlFor="report-description" className="text-xs text-muted-foreground">
                故障描述（可选）
              </label>
              <span className="text-[11px] text-muted-foreground">{description.length}/2000</span>
            </div>
            <textarea
              id="report-description"
              value={description}
              onChange={(e) => setDescription(e.target.value.slice(0, 2000))}
              rows={3}
              placeholder="补充当时的操作和期望结果，例如：点「安装」后约 30 秒报错；这台机器之前是否装过同名应用…"
              className="w-full resize-y rounded-md border border-input bg-transparent px-3 py-2 text-sm placeholder:text-muted-foreground focus:outline-none focus:ring-1 focus:ring-ring"
            />
          </div>
        </div>

        <div className="py-4">
          {loading ? (
            <div className="flex justify-center items-center py-8">
              <div className="animate-spin rounded-full h-8 w-8 border-b-2 border-primary"></div>
            </div>
          ) : fetchError ? (
            <div className="space-y-4">
              <p className="text-sm text-destructive">获取诊断信息失败: {fetchError}</p>
              <div className="space-y-2">
                <div className="flex items-center justify-between">
                  <span className="text-xs text-muted-foreground">错误信息:</span>
                  {copyButton}
                </div>
                <div className="bg-muted p-4 rounded-md">
                  <p className="text-sm font-mono break-all">{errorMessage}</p>
                </div>
              </div>
            </div>
          ) : data?.report ? (
            <div className="space-y-4 text-sm">
              {/* 0.6.312：grid 列 min-width:auto——长连续串（多候选 URL 拼接的
                  错误信息）会撑宽列、溢出卡片右缘（同 0.6.308 pre bug 机理）。
                  error_message 加 break-all 根治；其余值 span 加 break-words 兜底 */}
              <div className="grid grid-cols-2 gap-2">
                <div className="min-w-0">
                  <span className="text-muted-foreground">应用: </span>
                  <span className="break-words font-medium">{data.report.display_name} {data.report.version ? `v${data.report.version}` : ''}</span>
                </div>
                <div className="min-w-0">
                  <span className="text-muted-foreground">架构: </span>
                  <span className="break-words font-medium">{data.report.arch}</span>
                </div>
                <div className="min-w-0">
                  <span className="text-muted-foreground">Moo 版本: </span>
                  <span className="break-words font-medium">{data.report.store_version || '未知'}</span>
                </div>
                <div className="min-w-0">
                  <span className="text-muted-foreground">fnOS 版本: </span>
                  <span className="break-words font-medium">{data.report.fnos_version || '未知'}</span>
                </div>
                <div className="col-span-2 min-w-0">
                  <span className="text-muted-foreground">失败步骤: </span>
                  <span className="break-words font-medium">
                    {stepLabel(data.report.failed_step)}
                    {data.report.error_code ? `（错误码 ${data.report.error_code}）` : ''}
                  </span>
                </div>
                <div className="col-span-2 min-w-0">
                  <span className="text-muted-foreground">错误信息: </span>
                  <span className="break-all font-medium text-destructive">{data.report.error_message}</span>
                </div>
              </div>
              
              <div className="space-y-2">
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-2">
                    <span className="text-muted-foreground">相关日志:</span>
                    {data.report.log_truncated && (
                      <span className="text-xs text-muted-foreground italic">日志已截断</span>
                    )}
                  </div>
                  {copyButton}
                </div>
                {/* 0.6.308 修订 r1：break-all 根治长连续串（长 URL/sha256/长 JSON）
                    撑宽 grid 列、溢出卡片右缘的问题（pre-wrap 只在空格换行） */}
                <pre className="bg-muted p-4 rounded-md overflow-auto max-h-[200px] text-xs font-mono whitespace-pre-wrap break-all">
                  {data.report.log_tail || '暂无相关日志'}
                </pre>
              </div>
            </div>
          ) : null}
        </div>

        {/* 0.6.308 修订 r1：复制按钮移到日志框右上角，底部只留 上报 + 关闭 */}
        <DialogFooter className="gap-2 sm:justify-between">
          <div className="flex gap-2">
            {showAppCenter && (
              <Button
                variant="secondary"
                onClick={() => window.open(appCenterHref(data?.app_center_url), '_blank')}
                title="打开飞牛应用中心核对或手动处理（例如同意签名确认）"
              >
                打开应用中心
              </Button>
            )}
          </div>
          <div className="flex gap-2">
            <Button variant="outline" onClick={onClose}>
              关闭
            </Button>
            <Button onClick={handleReport} title="在 Blue-Mink/moo 新建 issue，自动预填标题与正文">
              打开 GitHub 上报
            </Button>
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

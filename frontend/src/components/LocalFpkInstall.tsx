import { useEffect, useState } from 'react';
import { Loader2, CircleCheck, CircleX, ShieldAlert } from 'lucide-react';
import { Dialog, DialogContent, DialogTitle } from './ui/dialog';
import { Button } from './ui/button';
import { checkFpkSignature, installFpkDownload, installFpkPath, type FpkSignatureInfo, type UpdateProgress } from '../api/client';

/** 0.6.651：本地/缓存 FPK 安装（双击 .fpk / 拖拽）。
 *  安装前先做签名预检：未签名 / 自签无效 / 无法校验时先弹确认，
 *  用户点「仍要安装」才提交（对齐 FnDepot 的签名确认口径）。 */
type Phase = 'checking' | 'confirm' | 'installing';

const RISK_UNSIGNED = '该安装文件缺少飞牛可信签名，无法确认来源与完整性。继续安装意味着你信任该应用的提供方，并自行承担风险。';
const RISK_INVALID = '安装文件的签名校验未通过，可能已损坏或被篡改。不建议继续安装。';
const RISK_UNKNOWN = '当前无法校验该安装文件的签名状态。继续安装意味着你自行承担风险。';

function sigLabel(status?: string): string {
  switch (status) {
    case 'unsigned':
    case 'signature_missing':
      return '未带飞牛可信签名';
    case 'invalid':
    case 'signature_invalid':
      return '签名校验未通过';
    case 'valid':
    case 'trusted':
    case 'signed':
      return '飞牛可信签名校验通过';
    default:
      return '签名状态未知';
  }
}

/** 签名预检结论 → UI 文案（0.6.651，导出便于单测）。 */
export function fpkSignatureView(sig: FpkSignatureInfo | null): { label: string; risk: string; needsConfirm: boolean } {
  if (!sig || !sig.ok) return { label: '无法校验签名', risk: RISK_UNKNOWN, needsConfirm: true };
  const label = sigLabel(sig.status);
  const risk =
    sig.status === 'invalid' || sig.status === 'signature_invalid'
      ? RISK_INVALID
      : sig.status === 'unsigned' || sig.status === 'signature_missing'
        ? RISK_UNSIGNED
        : RISK_UNKNOWN;
  return { label, risk, needsConfirm: !!sig.requires_confirmation };
}

export default function LocalFpkInstall({
  target,
  onClose,
}: {
  target: { path?: string; name: string };
  onClose: () => void;
}) {
  const [phase, setPhase] = useState<Phase>('checking');
  const [sig, setSig] = useState<FpkSignatureInfo | null>(null);
  const [progress, setProgress] = useState(0);
  const [message, setMessage] = useState('准备安装…');
  const [err, setErr] = useState('');
  const [done, setDone] = useState(false);

  // 签名预检：通过（平台不要求确认）直接安装，否则停在确认页
  useEffect(() => {
    let alive = true;
    checkFpkSignature(target.path ? { path: target.path } : { name: target.name }).then((info) => {
      if (!alive) return;
      setSig(info);
      setPhase(info.ok && !info.requires_confirmation ? 'installing' : 'confirm');
    });
    return () => {
      alive = false;
    };
  }, [target.path, target.name]);

  // 安装（仅在用户确认后 / 签名通过时启动）
  useEffect(() => {
    if (phase !== 'installing') return;
    const onEvent = (ev: UpdateProgress) => {
      if (ev.step === 'error') {
        setErr(ev.error || '安装失败');
        return;
      }
      if (typeof ev.progress === 'number') setProgress(Math.max(0, Math.min(100, ev.progress)));
      if (ev.message) setMessage(ev.message);
      if (ev.step === 'done') setDone(true);
    };
    const handle = target.path
      ? installFpkPath(target.path, onEvent)
      : installFpkDownload(target.name, onEvent);
    handle.promise.catch((e: unknown) => setErr(e instanceof Error ? e.message : String(e)));
    return () => {
      try {
        handle.cancel();
      } catch {
        /* 忽略取消异常 */
      }
    };
  }, [phase, target.path, target.name]);

  const finished = done || !!err;
  const view = fpkSignatureView(sig);
  const risky = !!sig && view.needsConfirm;
  const riskText = view.risk;
  const title = done ? '安装完成' : err ? '安装失败' : phase === 'checking' ? '正在校验安装包' : phase === 'confirm' ? '安装本地 FPK' : '正在安装本地 FPK';
  return (
    <Dialog open onOpenChange={(open) => { if (!open && (finished || phase === 'confirm')) onClose(); }}>
      <DialogContent className="max-w-md" onInteractOutside={(e) => { if (!finished && phase !== 'confirm') e.preventDefault(); }}>
        <DialogTitle className="flex items-center gap-2 text-base">
          {done ? (
            <CircleCheck className="h-4 w-4 text-emerald-500" />
          ) : err ? (
            <CircleX className="h-4 w-4 text-destructive" />
          ) : phase === 'confirm' ? (
            <ShieldAlert className="h-4 w-4 text-amber-500" />
          ) : (
            <Loader2 className="h-4 w-4 animate-spin" />
          )}
          {title}
        </DialogTitle>
        <div className="space-y-3 pt-1">
          <p className="text-sm text-muted-foreground break-all">{target.path || target.name}</p>
          {phase === 'checking' && <p className="text-xs text-muted-foreground">正在读取安装包签名信息…</p>}
          {phase === 'confirm' && (
            <div className="space-y-2">
              {(sig?.app_name || sig?.version) && (
                <p className="text-sm">
                  {sig?.app_name || '未知应用'}
                  {sig?.version ? ` ${sig.version}` : ''}
                </p>
              )}
              <div className="flex items-center gap-2 rounded-md border border-amber-500/30 bg-amber-500/10 px-2 py-1.5">
                <ShieldAlert className="h-4 w-4 shrink-0 text-amber-500" />
                <span className="text-sm text-amber-600 dark:text-amber-400">
                  {view.label}
                </span>
              </div>
              <p className="text-xs leading-relaxed text-muted-foreground whitespace-pre-wrap">{riskText}</p>
              <div className="flex justify-end gap-2 pt-1">
                <Button variant="outline" size="sm" onClick={onClose}>取消</Button>
                <Button variant="destructive" size="sm" onClick={() => setPhase('installing')}>仍要安装</Button>
              </div>
            </div>
          )}
          {phase === 'installing' && (
            <div className="space-y-2">
              {risky && (
                <p className="rounded-md border border-amber-500/30 bg-amber-500/10 px-2 py-1 text-xs text-amber-600 dark:text-amber-400">
                  {view.label}
                </p>
              )}
              {!err && (
                <div className="space-y-1">
                  <div className="h-2 w-full overflow-hidden rounded-full bg-muted">
                    <div className="h-full rounded-full bg-primary transition-all" style={{ width: `${progress}%` }} />
                  </div>
                  <p className="text-xs text-muted-foreground">{message}</p>
                </div>
              )}
              {err && <p className="text-sm text-destructive whitespace-pre-wrap">{err}</p>}
              <div className="flex justify-end gap-2 pt-1">
                <Button variant={finished ? 'default' : 'outline'} size="sm" onClick={onClose}>
                  {finished ? '关闭' : '后台继续'}
                </Button>
              </div>
            </div>
          )}
        </div>
      </DialogContent>
    </Dialog>
  );
}

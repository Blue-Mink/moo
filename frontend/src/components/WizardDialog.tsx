import React, { useEffect, useMemo, useState } from 'react';
import { Loader2 } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Switch } from '@/components/ui/switch';
import { cn } from '@/lib/utils';
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogFooter,
} from '@/components/ui/dialog';
import type { AppWizard, WizardItem, WizardParam, WizardStep } from '@/api/client';
import { wizardShowsUserAccess } from '@/lib/wizardScope';
import { WizardPathPicker } from '@/components/WizardPathPicker';
import DOMPurify from 'dompurify';

export interface WizardConfirmOptions {
  allowUserAuthorizationPaths?: boolean;
}

interface WizardDialogProps {
  /** App display name, for the title. */
  appDisplayName: string;
  wizard: AppWizard | null;
  loading: boolean;
  onCancel: () => void;
  onConfirm: (params: WizardParam[], options?: WizardConfirmOptions) => void;
  /** 0.6.5xx：升级确认复用同一弹窗（标题「升级 X」、末页按钮「开始升级」）。 */
  mode?: 'install' | 'update';
  /** 升级时平台缺的必填项标签（展示在标题下，让人知道为什么要填）。 */
  missing?: string[];
}

/**
 * Renders an app's install-time form.
 *
 * Apps declare this themselves (fnos/wizard/install) and the native App Center
 * renders the same definition. Without it the store silently installed with
 * defaults, so an app needing a token or password came up misconfigured.
 *
 * 0.6.264（用户定稿）：对齐飞牛官方应用中心向导——
 * ① 每个输入框下方显示应用的 helpText 提示；
 * ② 向导定义本身就是分步的（stepTitle 组）→ 一组一页，内容多时不再一屏到底；
 *    底部按钮同款「上一页 / 取消 / 下一页」，末页为「安装」；
 * ③ 逐页校验：点「下一页」只校验当前页，不通过不翻页。
 *
 * The field types come from fnOS, so unknown ones fall back to a text input
 * rather than being dropped — a field we cannot render is still a field the
 * app may require.
 */
const WizardDialog: React.FC<WizardDialogProps> = ({
  appDisplayName,
  wizard,
  loading,
  onCancel,
  onConfirm,
  mode = 'install',
  missing,
}) => {
  const isUpdate = mode === 'update';
  const steps = useMemo<WizardStep[]>(() => wizard?.content ?? [], [wizard]);
  const [values, setValues] = useState<Record<string, string>>({});
  const [touched, setTouched] = useState<Record<string, boolean>>({});
  const [page, setPage] = useState(0);
  const [filePicker, setFilePicker] = useState<{
    field: string;
    mode: 'dir' | 'file';
    accept?: string;
  } | null>(null);
  const showUserAccess = wizardShowsUserAccess(wizard, mode);
  const [allowUserPaths, setAllowUserPaths] = useState(true);

  // 切换向导或模式时重置授权开关为默认开启。
  useEffect(() => {
    setAllowUserPaths(true);
  }, [wizard, mode]);

  // Seed defaults the app declares; reset paging when the wizard changes.
  useEffect(() => {
    const seed: Record<string, string> = {};
    for (const s of steps) {
      for (const it of s.items ?? []) {
        // 0.6.265：默认值预填（initValue 部分 FPK 里是数字，统一转字符串）
        if (it.field && it.initValue !== undefined && it.initValue !== '') {
          seed[it.field] = String(it.initValue);
        }
      }
    }
    setValues(seed);
    setTouched({});
    setPage(0);
  }, [steps]);

  const errorFor = (item: WizardItem): string | null => {
    if (!item.field) return null;
    const v = values[item.field] ?? '';
    for (const rule of item.rules ?? []) {
      if (rule.required && v.trim() === '') return rule.message || '此项为必填';
      if (rule.min !== undefined && v.length < rule.min) {
        return rule.message || `至少 ${rule.min} 位`;
      }
    }
    if (item.type === 'file' && v.trim() !== '') {
      const p = v.trim();
      const segs = p.split('/');
      const first = segs[2] ?? '';
      const ok =
        /^\/vol[1-9][0-9]*\/.+/.test(p) &&
        !segs.includes('..') &&
        first !== 'docker' &&
        !first.startsWith('_') &&
        !first.startsWith('.') &&
        !(first.startsWith('@app') && first !== '@appshare');
      if (!ok) return item.directory === false ? '请选择文件' : '请选择文件夹';
    }
    return null;
  };

  const isRequiredItem = (item: WizardItem) =>
    (item.rules ?? []).some((rule) => rule.required);

  const fieldItemsOf = (idx: number): WizardItem[] =>
    (steps[idx]?.items ?? []).filter((it) => it.field && it.type !== 'tips');

  const pageValid = (idx: number) =>
    fieldItemsOf(idx).every((it) => errorFor(it) === null);

  const isMulti = steps.length > 1;
  const isLast = page >= steps.length - 1;
  const curTitle = steps[page]?.stepTitle?.trim() || '';
  // 0.6.397（用户复测第 2 项）：限高滚动只作用于「含勾选项」的步骤——勾选框和按钮
  // 必须同屏；纯说明页（如 Moo 向导第 3 页「关于 Moo」）没有勾选框，应完整显示，
  // 不该被截成 224px 小框。
  const stepHasCheckbox = (steps[page]?.items ?? []).some((it) => it.type === 'checkbox');

  const markTouched = (idx: number) => {
    setTouched((prev) => {
      const next = { ...prev };
      for (const it of fieldItemsOf(idx)) next[it.field as string] = true;
      return next;
    });
  };

  const allParams = (): WizardParam[] =>
    steps
      .flatMap((s) => s.items ?? [])
      .filter((it) => it.field && it.type !== 'tips')
      .map((it) => ({ key: it.field as string, value: values[it.field as string] ?? '' }));

  const next = () => {
    markTouched(page);
    if (!pageValid(page)) return;
    if (isLast) {
      if (showUserAccess) onConfirm(allParams(), { allowUserAuthorizationPaths: allowUserPaths });
      else onConfirm(allParams());
    } else setPage(page + 1);
  };

  const prev = () => {
    if (page > 0) setPage(page - 1);
  };

  return (
    <>
    <Dialog open onOpenChange={(open) => !open && onCancel()}>
      {/* 移动端宽度对齐详情页卡片（100vw-24px，与详情卡内卡 px-3 同宽） */}
      <DialogContent className="rounded-[18px] max-w-[calc(100vw-1.5rem)] sm:max-w-md max-h-[calc(100dvh-2rem)] flex flex-col border-border/20 shadow-appstore bg-card">
        <DialogHeader className="shrink-0">
          <div className="flex items-center justify-between gap-3 pr-6">
            <DialogTitle>{isUpdate ? '升级' : '安装'} {appDisplayName}</DialogTitle>
            {isMulti && (
              <span className="shrink-0 rounded-full bg-muted/80 px-2 py-0.5 text-[11px] tabular-nums text-muted-foreground">
                {page + 1} / {steps.length}
              </span>
            )}
          </div>
          {isMulti && curTitle && (
            <p className="text-xs text-muted-foreground">{curTitle}</p>
          )}
          {isUpdate && !loading && (
            <p className="text-xs text-muted-foreground leading-relaxed">
              {missing && missing.length
                ? `新版本需要先确认：${missing.join('、')}`
                : steps.length === 0
                  ? '新版本需要确认权限设置，确认后开始升级。'
                  : '新版本需要先确认安装设置，确认后开始升级。'}
            </p>
          )}
        </DialogHeader>

        {loading ? (
          <div className="flex flex-col items-center gap-3 py-8">
            <Loader2 className="h-8 w-8 animate-spin text-muted-foreground" />
            <p className="text-xs text-muted-foreground text-center leading-relaxed">
              正在读取{isUpdate ? '升级' : '安装'}向导…
            </p>
          </div>
        ) : (
          // 0.6.144 补丁2 同款（渠道弹窗先例）：表单区左右各收 6px——
          // 微信 webview 下超宽输入框的 1px 边框/聚焦环两侧渲染不完整
          // （「两边竖线折叠」），收窄后输入框与弹窗内容区不再贴边
          <div className="space-y-4 py-2 px-1.5 overflow-y-auto flex-1 min-h-0">
            {(steps[page]?.items ?? []).map((item, idx) => {
              if (item.type === 'tips') {
                // 0.6.396：长文案（如 LICENSE 全文）改用限高可滚动框——否则在手机上
                // 会把勾选框和按钮挤出屏幕，用户得先滚完整篇才能勾选。
                // 0.6.397：仅本步骤确实含勾选项时才限高；纯说明页完整显示。
                const longTips = stepHasCheckbox && (item.helpText ?? '').length > 500;
                return (
                  <p
                    key={idx}
                    className={cn(
                      'text-xs text-muted-foreground leading-relaxed [&_a]:text-primary [&_a]:underline',
                      longTips && 'max-h-56 overflow-y-auto rounded-lg border border-border/40 bg-muted/20 px-3 py-2',
                    )}
                    // 0.6.328 安全审计 W1：helpText 由打包者编写、可能含 <b>/<a>，
                    // 与全站（desc_html / README）统一过 DOMPurify 消毒后再渲染，
                    // 剥离 script/iframe/on* 等危险节点（默认白名单保留 strong/a/br/span）。
                    dangerouslySetInnerHTML={{ __html: DOMPurify.sanitize(item.helpText ?? '') }}
                  />
                );
              }
              if (!item.field) return null;
              const err = touched[item.field] ? errorFor(item) : null;
              // 0.6.321：带 options 的字段（fnOS radio/select，如 fnMusic「初始音源（三选一）」）
              // 渲染为可选项组+默认预选（initValue 已预填进 values，选中态即默认项）；
              // 此前一律掉级为文本框，用户被迫手输 "musicdl" 这类值。
              // 0.6.394（用户报「勾选我已阅读并同意」只显示成文字/输入框）：checkbox 不再
              // 掉级为文本框——带 options 的渲染成方形勾选框（值=勾选项 value 逗号拼接，
              // 单项即 "agree"，与 fnmedia-ext 的 install 脚本 *agree* 匹配口径一致）；
              // 无 options 时渲染单个勾选框，值 "true"/""。
              const opts = item.options;
              const isChoice = !!opts && opts.length > 0 && item.type !== 'checkbox';
              const isCheckbox = item.type === 'checkbox';
              const cbOpts = opts && opts.length > 0 ? opts : [{ label: '同意', value: 'true' }];
              const cbRaw = (values[item.field as string] ?? '').trim();
              const cbSet = new Set(cbRaw.split(',').map((x) => x.trim()).filter(Boolean));
              // 兼容 initValue 直接写 "true"/"1" 的单项勾选（视作已勾）
              const cbTruthy = /^(true|1|yes|on)$/i.test(cbRaw) && cbOpts.length === 1;
              const cbChecked = (ov: string) => cbSet.has(ov) || cbTruthy;
              const toggleCb = (ov: string) => setValues((v) => {
                const cur = new Set(
                  (v[item.field as string] ?? '').split(',').map((x) => x.trim()).filter(Boolean),
                );
                if (cur.has(ov)) cur.delete(ov); else cur.add(ov);
                return { ...v, [item.field as string]: [...cur].join(',') };
              });
              // 0.6.321：switch 字段（如 fnMusic「安装完成后立即启用扩展」，initValue "true"）
              // 渲染为真开关（此前掉级为文本框，用户要手输 true/false）；取值契约 "true"/"false"
              const isSwitch = item.type === 'switch';
              const switchOn = (values[item.field as string] ?? '') === 'true';
              const isFile = item.type === 'file';
              const fileDirMode = item.directory !== false;
              const fileVal = values[item.field as string] ?? '';
              const fileRequired = isRequiredItem(item);
              const openFilePicker = () =>
                setFilePicker({
                  field: item.field as string,
                  mode: fileDirMode ? 'dir' : 'file',
                  accept: item.accept,
                });
              return (
                <div key={item.field} className="space-y-1.5">
                  <label className="flex items-center justify-between gap-2 text-sm font-medium leading-none">
                    <span>{item.label ?? item.field}</span>
                    {/* 0.6.265：应用声明了默认值的字段，标签行直接标出
                        （默认值已预填进输入框，无需手工输入） */}
                    {item.initValue ? (
                      <span className="shrink-0 text-[10px] font-normal text-muted-foreground">
                        默认 {item.initValue}
                      </span>
                    ) : null}
                  </label>
                  {isFile ? (
                    <div className="flex flex-wrap items-center gap-2">
                      <Input
                        readOnly
                        value={fileVal}
                        placeholder={fileDirMode ? '请选择文件夹' : '请选择文件'}
                        onClick={openFilePicker}
                        className="min-w-0 flex-1 cursor-pointer"
                        data-testid={`wizard-file-value-${item.field}`}
                        aria-invalid={err ? true : undefined}
                      />
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        className="shrink-0"
                        onClick={openFilePicker}
                      >
                        {fileDirMode ? '选择文件夹' : '选择文件'}
                      </Button>
                      {!fileRequired && fileVal ? (
                        <Button
                          type="button"
                          variant="ghost"
                          size="sm"
                          className="shrink-0"
                          onClick={() => {
                            setValues((v) => ({ ...v, [item.field as string]: '' }));
                            setTouched((t) => {
                              if (!t[item.field as string]) return t;
                              const next = { ...t };
                              delete next[item.field as string];
                              return next;
                            });
                          }}
                        >
                          清空
                        </Button>
                      ) : null}
                    </div>
                  ) : isChoice ? (
                    <div className="space-y-1" role="radiogroup" aria-label={item.label ?? item.field}>
                      {opts!.map((o) => {
                        const ov = String(o.value);
                        const selected = (values[item.field as string] ?? '') === ov;
                        return (
                          <label
                            key={ov}
                            className={cn(
                              'flex cursor-pointer items-start gap-2 rounded-lg px-2 py-1.5 text-sm transition-colors',
                              selected ? 'bg-primary/10' : 'hover:bg-muted/50'
                            )}
                          >
                            <input
                              type="radio"
                              name={item.field}
                              value={ov}
                              checked={selected}
                              onChange={() =>
                                setValues((v) => ({ ...v, [item.field as string]: ov }))
                              }
                              className="mt-0.5 h-4 w-4 shrink-0 accent-primary"
                            />
                            <span className="leading-relaxed">{o.label ?? ov}</span>
                          </label>
                        );
                      })}
                    </div>
                  ) : isCheckbox ? (
                    <div className="space-y-1" role="group" aria-label={item.label ?? item.field}>
                      {cbOpts.map((o) => {
                        const ov = String(o.value);
                        const checked = cbChecked(ov);
                        return (
                          <label
                            key={ov}
                            className={cn(
                              'flex cursor-pointer items-start gap-2 rounded-lg px-2 py-1.5 text-sm transition-colors',
                              checked ? 'bg-primary/10' : 'hover:bg-muted/50'
                            )}
                          >
                            <input
                              type="checkbox"
                              value={ov}
                              checked={checked}
                              onChange={() => toggleCb(ov)}
                              className="mt-0.5 h-4 w-4 shrink-0 rounded accent-primary"
                            />
                            <span className="leading-relaxed">{o.label ?? ov}</span>
                          </label>
                        );
                      })}
                    </div>
                  ) : isSwitch ? (
                    <div className="flex items-center gap-2.5 py-1.5">
                      <Switch
                        id={item.field}
                        checked={switchOn}
                        onCheckedChange={(c) =>
                          setValues((v) => ({
                            ...v,
                            [item.field as string]: c ? 'true' : 'false',
                          }))
                        }
                      />
                      <span className="text-xs text-muted-foreground">
                        {switchOn ? '启用' : '停用'}
                      </span>
                    </div>
                  ) : (
                    <Input
                      type={item.type === 'password' ? 'password' : 'text'}
                      value={values[item.field] ?? ''}
                      onChange={(e) =>
                        setValues((v) => ({ ...v, [item.field as string]: e.target.value }))
                      }
                      aria-invalid={err ? true : undefined}
                    />
                  )}
                  {err ? (
                    <p className="text-xs text-destructive">{err}</p>
                  ) : item.helpText ? (
                    // 0.6.264：每个输入框下方显示应用自带的提示（对齐官方应用中心）
                    <p className="text-xs text-muted-foreground leading-relaxed">
                      {item.helpText}
                    </p>
                  ) : null}
                </div>
              );
            })}
            {showUserAccess && (
              <div
                className="space-y-1.5 rounded-lg border border-border/50 bg-muted/20 px-3 py-2.5"
                data-testid="wizard-user-access-scope"
              >
                <div className="flex items-center justify-between gap-3">
                  <label
                    htmlFor="wizard-allow-user-auth-paths"
                    className="cursor-pointer text-sm font-medium leading-snug"
                  >
                    允许普通用户授权应用访问其文件和文件夹
                  </label>
                  <Switch
                    id="wizard-allow-user-auth-paths"
                    data-testid="wizard-allow-user-auth-paths-switch"
                    checked={allowUserPaths}
                    onCheckedChange={setAllowUserPaths}
                    disabled={loading}
                  />
                </div>
                <p className="text-xs text-muted-foreground leading-relaxed">
                  开启后，普通用户可将自己的文件和文件夹授权给应用访问；关闭后仅管理员可授权。
                </p>
              </div>
            )}
          </div>
        )}

        {/* 0.6.266：人类友好布局（用户定稿）——取消靠左（退出动作），
            上一页 + 下一页/安装 靠右（前进动作）；同一排、间距 8px */}
        <DialogFooter className="shrink-0">
          <div className="flex w-full items-center justify-between gap-2">
            <Button variant="outline" onClick={onCancel} disabled={loading}>
              取消
            </Button>
            <div className="flex items-center gap-2">
              {isMulti && (
                <Button variant="outline" onClick={prev} disabled={page === 0 || loading}>
                  上一页
                </Button>
              )}
              <Button onClick={next} disabled={loading}>
                {isLast ? (isUpdate ? '开始升级' : '安装') : '下一页'}
              </Button>
            </div>
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
    {filePicker ? (
      <WizardPathPicker
        open
        initialPath={
          (values[filePicker.field] ?? '').startsWith('/') ? values[filePicker.field] : '/'
        }
        mode={filePicker.mode}
        accept={filePicker.accept}
        onSelect={(path) => {
          setValues((v) => ({ ...v, [filePicker.field]: path }));
          setTouched((t) => {
            if (!t[filePicker.field]) return t;
            const next = { ...t };
            delete next[filePicker.field];
            return next;
          });
          setFilePicker(null);
        }}
        onClose={() => setFilePicker(null)}
      />
    ) : null}
    </>
  );
};

export default WizardDialog;

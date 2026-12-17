import React from 'react';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from './ui/alert-dialog';
import type { AppInfo, UninstallImpact } from '../api/client';

/**
 * 0.6.615（用户令）：卸载弹窗二选一 ——「保留数据卸载」/「卸载并删除数据」。
 *
 * 平台卸载向导本来就是「保留/删除应用数据」二选一（wizard_delete_data），
 * 卡片菜单直接卸会导致用户无从表达；此前后端写死 false（恒保留），
 * 「删除数据」是死能力。这个弹窗把选择权交回用户，并明示不可恢复。
 */
interface UninstallDialogProps {
  app: AppInfo | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onConfirm: (deleteData: boolean) => void;
  /** 0.6.685：只读依赖提醒；null/缺省/空清单不显示任何警告，也不影响按钮。 */
  impact?: UninstallImpact | null;
}

const UninstallDialog: React.FC<UninstallDialogProps> = ({ app, open, onOpenChange, onConfirm, impact }) => {
  if (!app) return null;
  const dependents = impact?.dependents ?? [];
  const dependentNames = dependents.map((d) => d.display_name || d.appname).join('、');
  const runningNames = dependents.filter((d) => d.running).map((d) => d.display_name || d.appname).join('、');
  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent data-testid="uninstall-dialog" className="max-w-[480px] text-left">
        <AlertDialogHeader>
          <AlertDialogTitle>卸载 {app.display_name}</AlertDialogTitle>
          <AlertDialogDescription asChild>
            <div className="space-y-3 text-[13px] leading-relaxed text-muted-foreground">
              <p>
                应用会被卸载。请选择是否同时删除应用数据目录
                <code className="mx-1 rounded bg-muted px-1 py-0.5 text-[12px]">@appdata/{app.appname}</code>
                （配置、缓存、密钥等）。
              </p>
              {dependents.length > 0 && (
                <div
                  data-testid="uninstall-dependents-warning"
                  className="rounded-md border border-amber-500/35 bg-amber-500/10 px-3 py-2 text-[12px] leading-relaxed text-amber-800 dark:text-amber-200"
                >
                  <p className="font-medium text-foreground">依赖提醒</p>
                  <p>以下应用依赖 {app.display_name}：{dependentNames}。卸载后它们可能无法使用。</p>
                  {runningNames && (
                    <p>其中正在运行：{runningNames}。如果平台拒绝卸载，请先停用它们后重试。</p>
                  )}
                </div>
              )}
              <ul className="space-y-1.5">
                <li>
                  <span className="font-medium text-foreground">保留数据</span>：数据目录不动，重新安装后可继续使用。
                </li>
                <li className="text-destructive">
                  <span className="font-medium">卸载并删除数据</span>：数据目录一并删除，<span className="font-semibold">不可恢复</span>。
                </li>
              </ul>
            </div>
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter className="gap-2 sm:space-x-0">
          <AlertDialogCancel data-testid="uninstall-cancel">取消</AlertDialogCancel>
          <AlertDialogAction data-testid="uninstall-keep" onClick={() => onConfirm(false)}>
            保留数据卸载
          </AlertDialogAction>
          <AlertDialogAction
            data-testid="uninstall-purge"
            className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
            onClick={() => onConfirm(true)}
          >
            卸载并删除数据
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
};

export default UninstallDialog;

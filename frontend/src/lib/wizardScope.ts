import type { AppWizard } from '../api/client';

/** 0.6.681：官方 App Center 普通用户文件授权 scope。 */
export const USER_ACCESS_SCOPE = 'trim.file.userAccess';

/** 0.6.681：是否需要弹安装/升级确认向导（含仅授权范围变更/新增的情况）。 */
export function wizardNeedsDialog(
  w: AppWizard | null | undefined,
  mode: 'install' | 'update' = 'install',
): boolean {
  if (!w) return false;
  const hasContent = !!w.has_wizard && (w.content?.length ?? 0) > 0;
  const hasScope = Array.isArray(w.api_scope) && w.api_scope.includes(USER_ACCESS_SCOPE);
  if (mode === 'install') return hasContent || hasScope;
  const oldHasScope = Array.isArray(w.old_api_scope) && w.old_api_scope.includes(USER_ACCESS_SCOPE);
  return hasContent || (hasScope && !oldHasScope);
}

/** 0.6.681：向导里是否显示「普通用户授权文件访问」开关。 */
export function wizardShowsUserAccess(
  w: AppWizard | null | undefined,
  mode: 'install' | 'update' = 'install',
): boolean {
  if (!w) return false;
  const hasScope = Array.isArray(w.api_scope) && w.api_scope.includes(USER_ACCESS_SCOPE);
  if (!hasScope) return false;
  if (mode === 'update') {
    return !(Array.isArray(w.old_api_scope) && w.old_api_scope.includes(USER_ACCESS_SCOPE));
  }
  return true;
}

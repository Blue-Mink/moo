import type { AppInfo, AppOperation } from '@/api/client';

/* 0.6.586（用户实报）：同名多源卡（dedup=all）共用一个 appname 作操作键，导致
 * 「装 A 源的那张，B 源的同名卡也出现进度条」。改为按卡片唯一键 `key`（源+appname）
 * 键控；「是否已有操作在跑」仍按 appname 判断，避免对同一底层应用重复提交。 */

type AppLike = Pick<AppInfo, 'key' | 'appname'>;

/** 操作表键：优先卡片唯一键，回退 appname（老数据/缺 key 时）。 */
export const appOpKey = (app: AppLike): string => app.key || app.appname;

/** 取该卡片的操作——只认本卡片的键，绝不跨源命中。 */
export function opForApp(
  ops: Map<string, AppOperation> | undefined | null,
  app: AppLike,
): AppOperation | undefined {
  if (!ops) return undefined;
  return ops.get(appOpKey(app));
}

/** 键里是否包含该 appname（兼容 `<源>@<appname>` 与 `<appname>@<源>` 两种拼法）。 */
export const keyHasAppname = (key: string, appname: string): boolean => {
  if (!appname) return false;
  if (key === appname) return true;
  const i = key.indexOf('@');
  if (i < 0) return false;
  return key.slice(0, i) === appname || key.slice(i + 1) === appname;
};

/** 同一底层应用（同名）是否已有操作在跑——仅用于防重复提交与提示，不用于渲染进度。 */
export function busyOpForApp(
  ops: Map<string, AppOperation> | undefined | null,
  app: AppLike,
): AppOperation | undefined {
  if (!ops) return undefined;
  const own = ops.get(appOpKey(app));
  if (own) return own;
  for (const [k, op] of ops.entries()) {
    if (op.appname === app.appname || keyHasAppname(k, app.appname)) return op;
  }
  return undefined;
}

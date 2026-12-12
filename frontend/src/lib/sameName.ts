/**
 * 同名卡「已装在其他来源」探测（0.6.659 · magpie 身份/内容串源收尾）。
 *
 * 场景：magpie 这类应用，官方目录卡（fnos-official）显示的版本与「本机从
 * 社区源装的同包」不同。目录卡自身未装，但同一组同名卡里有一张已装——
 * 详情页若继续写「未安装 /（最新）」，用户会以为本机根本没装过。
 *
 * 口径：只在**同一同名组**内找（后端已把同组条目放在 `same_name` /
 * `same_name_ci`，两者互补），命中「installed 且 key 不是自己」的第一条即
 * 视为「已装他源」。旧后端缺字段 ⇒ null（界面零变化）。
 */
import type { AppInfo, SameNameEntry } from '../api/client';

/**
 * 返回同组里「已安装、且不是本卡」的条目（含 version），没有则 null。
 * 注意：本卡自己在组里通常是 `is_rep=true` 的代表条目，必须按 key 排除，
 * 否则会把「自己装没装」误当成「他源已装」。
 */
export function sameNameInstalledElsewhere(app?: AppInfo | null): SameNameEntry | null {
  if (!app) return null;
  const self = app.key;
  for (const list of [app.same_name, app.same_name_ci]) {
    for (const e of list ?? []) {
      if (!e || !e.installed) continue;
      if (self && e.key === self) continue;
      return e;
    }
  }
  return null;
}

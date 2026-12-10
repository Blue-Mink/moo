/* 0.6.582：⋯ 菜单宽度与「超长版本号」布局的纯计算（可单测，不碰 DOM）。
 *
 * 背景（用户实报 + 追问）：
 *  - 0.6.580 及以前菜单固定 132px，「更新 + v1.4.1-beta.1」放不下 → label 溢出压版本号；
 *  - 0.6.581 先修成「带 hint 的菜单 168px + 双向 truncate」，短版本好了；
 *  - 但特别长的版本号（如 v2.0.0-rc.1+build.20261124.abcdef）在单行里只能被截成
 *    「v2.0.0-rc.1+buil…」，信息丢失。
 *
 * 本函数给出确定策略：
 *  1) 无 hint → 用调用方基准宽（默认 132），单行；
 *  2) 有 hint → 以「最长 hint 实测宽度 + 固有宽度（图标/标签/间距/内边距）」定宽，
 *     下限 168、上限 260；
 *  3) 260 也放不下 → 返回 stackHint=true，该项改成两行（上行图标+标签，下行完整
 *     版本号，允许断词换行），菜单不再变宽，版本号**完整可见**。
 */

export const MORE_MENU_BASE_W = 132;
export const MORE_MENU_HINT_MIN_W = 168;
export const MORE_MENU_MAX_W = 260;
/** 图标 14 + 间距 6×2 + 两字标签 26 + 左右内边距 16 + 左右余量 24 ≈ 92 */
const INTRINSIC_W = 92;

export interface MoreMenuLayout {
  width: number;
  /** true = 版本号改为第二行完整显示（单行放不下时） */
  stackHint: boolean;
}

export function moreMenuLayout(
  hints: Array<string | undefined>,
  measure: (text: string) => number,
  base: number = MORE_MENU_BASE_W,
): MoreMenuLayout {
  const texts = hints.filter((h): h is string => !!h && h.trim().length > 0);
  if (texts.length === 0) return { width: base, stackHint: false };
  let maxHint = 0;
  for (const t of texts) maxHint = Math.max(maxHint, measure(t) || 0);
  const need = INTRINSIC_W + maxHint;
  if (need > MORE_MENU_MAX_W) {
    // 单行放不下：菜单取上限宽，版本号换到第二行完整显示
    return { width: Math.max(base, MORE_MENU_MAX_W), stackHint: true };
  }
  return { width: Math.max(base, MORE_MENU_HINT_MIN_W, Math.ceil(need)), stackHint: false };
}

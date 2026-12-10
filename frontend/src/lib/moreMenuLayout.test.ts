import { describe, expect, it } from 'vitest';
import { moreMenuLayout, MORE_MENU_BASE_W, MORE_MENU_HINT_MIN_W, MORE_MENU_MAX_W } from './moreMenuLayout';

// 模拟等宽 11px：约 6.6px/字符（版本号是 ASCII，够近似）
const m = (s: string) => s.length * 6.6;

describe('moreMenuLayout（0.6.582 ⋯ 菜单宽度 / 超长版本号）', () => {
  it('没有 hint 时保持基准宽、单行', () => {
    expect(moreMenuLayout([undefined, ''], m)).toEqual({ width: MORE_MENU_BASE_W, stackHint: false });
  });

  it('短版本号：单行且不低于 168（0.6.581 的下限）', () => {
    const r = moreMenuLayout(['v1.4.1-beta.1'], m);
    expect(r.stackHint).toBe(false);
    expect(r.width).toBeGreaterThanOrEqual(MORE_MENU_HINT_MIN_W);
    expect(r.width).toBeLessThanOrEqual(200);
  });

  it('中等长版本号：按内容继续加宽、仍单行、不超上限', () => {
    const short = moreMenuLayout(['v1.4.1-beta.1'], m).width;
    const r = moreMenuLayout(['v2.0.0-rc.1+build.2026'], m);
    expect(r.stackHint).toBe(false);
    expect(r.width).toBeGreaterThan(short);
    expect(r.width).toBeLessThanOrEqual(MORE_MENU_MAX_W);
  });

  it('特别长的版本号：不再截断，改为两行且取上限宽', () => {
    const r = moreMenuLayout(['v2.0.0-rc.1+build.20261124.abcdef'], m);
    expect(r.stackHint).toBe(true);
    expect(r.width).toBe(MORE_MENU_MAX_W);
  });

  it('多项取最长 hint 决定宽度', () => {
    const a = moreMenuLayout(['v1.0.0'], m).width;
    const b = moreMenuLayout(['v2.0.0-rc.1+build.2026'], m).width;
    expect(moreMenuLayout(['v1.0.0', 'v2.0.0-rc.1+build.2026'], m).width).toBe(Math.max(a, b));
  });

  it('measure 返回 0 时不炸，退回下限宽', () => {
    const r = moreMenuLayout(['v1.4.1'], () => 0);
    expect(r.width).toBe(MORE_MENU_HINT_MIN_W);
    expect(r.stackHint).toBe(false);
  });
});

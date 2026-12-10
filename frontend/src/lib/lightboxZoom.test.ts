import { describe, it, expect } from 'vitest';
import { zoomClampScale, zoomPanBounds, clampPan, shouldDismissZoomedPan } from './lightboxZoom';

describe('lightboxZoom', () => {
  it('zoomClampScale 限制在 1–5 倍', () => {
    expect(zoomClampScale(0.4)).toBe(1);
    expect(zoomClampScale(2.5)).toBe(2.5);
    expect(zoomClampScale(9)).toBe(5);
  });

  it('边界按图片实际尺寸算：横图 2× 时纵向不可平移', () => {
    // 390×844 容器里放 390×219 的横图，放大 2×
    const b = zoomPanBounds(2, 390, 844, 390, 219);
    expect(b.mx).toBe(195);   // (2*390-390)/2
    expect(b.my).toBe(0);     // 图片仍比容器矮 → 纵向无平移余量
  });

  it('竖图放大后两个方向都有平移余量', () => {
    const b = zoomPanBounds(2, 390, 844, 390, 1000);
    expect(b.mx).toBe(195);
    expect(b.my).toBe(578);   // (2*1000-844)/2
  });

  it('clampPan 边界内不产生越界量', () => {
    const r = clampPan(100, -200, { mx: 195, my: 578 });
    expect(r).toEqual({ x: 100, y: -200, overX: 0, overY: 0 });
  });

  it('clampPan 越界时给出越界距离（拖过头多少）', () => {
    const r = clampPan(0, 640, { mx: 195, my: 578 });
    expect(r.x).toBe(0);
    expect(r.y).toBe(578);
    expect(r.overY).toBe(62);
  });

  it('缩放态纵向拖过头 → 退出；横向占主导 → 不退出', () => {
    expect(shouldDismissZoomedPan(0, 62)).toBe(true);
    expect(shouldDismissZoomedPan(5, -80)).toBe(true);
    expect(shouldDismissZoomedPan(0, 59)).toBe(false);
    expect(shouldDismissZoomedPan(120, 70)).toBe(false); // 横向为主，归平移
  });
});

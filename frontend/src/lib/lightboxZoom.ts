// 预览灯箱缩放手势的纯计算（0.6.596）。
// 抽成纯函数便于单测；边界必须按「图片实际布局尺寸 × 缩放」算，而不是按容器算——
// 否则横图放大到 2× 时纵向仍被判成「可平移」，纵向拖拽永远只能平移、无法退出。

export interface PanBounds {
  mx: number;
  my: number;
}

export interface PanResult {
  x: number;
  y: number;
  /** 越过左右边界的距离（正负号=方向；0 表示还在边界内） */
  overX: number;
  /** 越过上下边界的距离 */
  overY: number;
}

export const ZOOM_MAX = 5;

export function zoomClampScale(s: number, max = ZOOM_MAX): number {
  return Math.min(max, Math.max(1, s));
}

/** 可平移余量：缩放后图片超出容器的部分的一半；图片比容器小的方向 = 0（不可平移）。 */
export function zoomPanBounds(s: number, rectW: number, rectH: number, imgW: number, imgH: number): PanBounds {
  return {
    mx: Math.max(0, (s * imgW - rectW) / 2),
    my: Math.max(0, (s * imgH - rectH) / 2),
  };
}

/** 钳制平移；同时回传越界量（手指拖到边界之外多远）——用于「拖到头再拖 = 退出」。 */
export function clampPan(x: number, y: number, b: PanBounds): PanResult {
  const cx = Math.min(b.mx, Math.max(-b.mx, x));
  const cy = Math.min(b.my, Math.max(-b.my, y));
  return { x: cx, y: cy, overX: x - cx, overY: y - cy };
}

/**
 * 缩放态退出判定：主要纵向越界且超过阈值（与 1× 时「上下滑动 60px 退出」同口径）。
 * 横向越界占主导时不退出（左右方向仍归平移，避免误关）。
 */
export function shouldDismissZoomedPan(overX: number, overY: number, threshold = 60): boolean {
  return Math.abs(overY) > threshold && Math.abs(overY) >= Math.abs(overX);
}

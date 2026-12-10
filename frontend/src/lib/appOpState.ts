/* 0.6.588（用户实报）：下载阶段的操作 step 是 `starting`（continueInstall 里
 * `step: 'starting', message: '正在下载…'`），不是 `downloading` —— 之前只在
 * downloading/pulling 显示「取消」，导致「下载中看不到取消按钮」。 */
export const CANCELABLE_STEPS = ['starting', 'downloading', 'pulling'] as const;

export function canCancelStep(step: string | undefined | null): boolean {
  return !!step && (CANCELABLE_STEPS as readonly string[]).includes(step);
}

/** 0.6.589：能否对该操作显示「取消」。
 * step 是操作种类（install/stage/update/uninstall），下载阶段同样发 install；
 * 后端另外给 phase="download" 标识下载阶段，两者任一命中即可取消。
 * 安装/校验/卸载阶段不显示（取消会留下半完成状态）。 */
export function canCancelOp(op: {
  step?: string | null;
  phase?: string | null;
  id?: string;
  cancel?: () => void;
} | null | undefined): boolean {
  if (!op) return false;
  // 0.6.590（用户实报「下载时没有取消按钮」）：不再要求 id/cancel 已就绪——
  // SSE 首个事件带 id 之前的那几秒同样要能点；点击时若还没拿到 id，
  // handleCancelOp 会退回本地 abort / 提示。
  return op.phase === 'download' || canCancelStep(op.step);
}

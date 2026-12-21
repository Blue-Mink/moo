/**
 * issue #39：UI 活性心跳（只从「用户实际看得见的 Moo 页面」发出）。
 *
 * 后端不再把任意 HTTP 请求（/api/status、Moo Mate、看门狗）当作 UI 访问；
 * 页面打开且处于前台时每 5 分钟 GET /api/ui/activity 续期，离开/隐藏后
 * 停止。后端据此在无人打开页面时跳过图标/README/预览预热并把镜像探针
 * 降到 6 小时一次。
 */
import { apiFetch } from '../api/client';
import { apiUrl } from '../api/base';
import { isPageAway } from './pagePresence';

export const UI_HEARTBEAT_INTERVAL_MS = 5 * 60_000;
export const UI_HEARTBEAT_MIN_GAP_MS = 45_000;

/** 心跳节流判定（纯函数，便于单测）。 */
export const heartbeatDue = (lastSent: number, now: number): boolean =>
  lastSent <= 0 || now - lastSent >= UI_HEARTBEAT_MIN_GAP_MS;

export const sendUIHeartbeat = (): void => {
  void apiFetch(apiUrl('/api/ui/activity'), {
    method: 'GET',
    cache: 'no-store',
    keepalive: true,
  }).catch(() => {});
};

export function installUIHeartbeat(): () => void {
  let lastSent = 0;
  const ping = () => {
    if (typeof document !== 'undefined' && document.visibilityState !== 'visible') return;
    if (isPageAway()) return;
    const now = Date.now();
    if (!heartbeatDue(lastSent, now)) return;
    lastSent = now;
    sendUIHeartbeat();
  };
  const onVisible = () => {
    if (typeof document === 'undefined' || document.visibilityState === 'visible') ping();
  };
  const onInteract = () => ping();

  if (typeof window === 'undefined' || typeof document === 'undefined') return () => {};
  ping();
  const timer = window.setInterval(ping, UI_HEARTBEAT_INTERVAL_MS);
  document.addEventListener('visibilitychange', onVisible);
  window.addEventListener('pointerdown', onInteract, { passive: true });
  window.addEventListener('keydown', onInteract, { passive: true });
  window.addEventListener('focus', onVisible);
  return () => {
    window.clearInterval(timer);
    document.removeEventListener('visibilitychange', onVisible);
    window.removeEventListener('pointerdown', onInteract);
    window.removeEventListener('keydown', onInteract);
    window.removeEventListener('focus', onVisible);
  };
}

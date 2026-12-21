// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import { heartbeatDue, UI_HEARTBEAT_INTERVAL_MS, UI_HEARTBEAT_MIN_GAP_MS } from './uiHeartbeat';

// issue #39：前端心跳只在真实可见页面发（GET），节流 45s、周期 5min。
describe('uiHeartbeat（issue #39 UI 活性心跳）', () => {
  it('周期 5 分钟、最小间隔 45 秒', () => {
    expect(UI_HEARTBEAT_INTERVAL_MS).toBe(5 * 60_000);
    expect(UI_HEARTBEAT_MIN_GAP_MS).toBe(45_000);
  });

  it('首次立即允许；间隔内拒绝；到点允许', () => {
    expect(heartbeatDue(0, 1_000_000)).toBe(true);
    expect(heartbeatDue(900_000, 900_000 + 44_999)).toBe(false);
    expect(heartbeatDue(900_000, 900_000 + 45_000)).toBe(true);
  });
});

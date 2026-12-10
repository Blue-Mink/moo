// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import { appsPath } from './client';

// 0.6.611 / B-DEDUP-TRUESOURCE：按源浏览必须走显式源上下文（后端不施加去重隐藏），
// 否则全量列表里被去重隐藏的真源卡在客户端按 source 过滤后为空。
describe('appsPath（按源浏览的显式源上下文）', () => {
  it('不带源 → 全量列表', () => {
    expect(appsPath()).toBe('/api/apps');
    expect(appsPath('')).toBe('/api/apps');
  });

  it('带源 → ?source= 且做 URL 编码', () => {
    expect(appsPath('shuangji66')).toBe('/api/apps?source=shuangji66');
    expect(appsPath('a b/c')).toBe('/api/apps?source=a%20b%2Fc');
  });
});

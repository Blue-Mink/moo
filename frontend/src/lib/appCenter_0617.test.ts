// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import { appCenterHref, isAppCenterError } from '../components/ReportFailureDialog';

// 0.6.617：失败弹窗的「打开应用中心」入口。
describe('appCenter 入口（0.6.617）', () => {
  it('仅 10900 / 10371 触发入口', () => {
    expect(isAppCenterError(10900)).toBe(true);
    expect(isAppCenterError(10371)).toBe(true);
    expect(isAppCenterError(10500)).toBe(false);
    expect(isAppCenterError(null)).toBe(false);
  });

  it('回环地址换成当前 origin，外网地址原样保留', () => {
    expect(appCenterHref('http://127.0.0.1:5666/app-center')).toBe(
      `${window.location.origin}/app-center`,
    );
    expect(appCenterHref('http://localhost:5666/app-center')).toBe(
      `${window.location.origin}/app-center`,
    );
    expect(appCenterHref('https://nas.example.com/app-center')).toBe(
      'https://nas.example.com/app-center',
    );
  });

  it('空值/坏值退化为同源 /app-center', () => {
    expect(appCenterHref()).toBe(`${window.location.origin}/app-center`);
    expect(appCenterHref('not a url')).toBe(`${window.location.origin}/app-center`);
  });
});

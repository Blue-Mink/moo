/**
 * 0.6.675 · 移动端标准模式行：
 * 1) 安装状态放到 appname 下方，收藏图标紧跟状态（不再占右侧动作列顶部）；
 * 2) 版本/下载量行只显示数字，不拼「累计」「次下载」「本机安装」。
 *
 * 先于实现写断言并运行：旧实现应 FAIL，作为反向验证证据。
 */
import { describe, expect, it } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
(globalThis as unknown as { window: unknown }).window = {
  fetch: () => Promise.reject(new Error('unit test: no network')),
  matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
};

const { default: AppRowList } = await import('./AppRowList');
const { appDownloadNumberLabel } = await import('../api/client');
import type { AppInfo } from '../api/client';

const noop = () => {};
const app = (over: Partial<AppInfo> & Record<string, unknown>): AppInfo =>
  ({
    key: 'demo@src',
    appname: 'demo',
    display_name: '演示应用',
    description: '这是一段很长的应用简介，用来验证状态、收藏和版本行的位置关系。',
    installed: false,
    latest_version: '1.2.3',
    has_update: false,
    platform: 'x86',
    release_url: '',
    release_notes: '',
    status: 'nostart',
    ...over,
  }) as AppInfo;

const render = (a: AppInfo, extra: Record<string, unknown> = {}) =>
  renderToStaticMarkup(
    <AppRowList
      apps={[a]}
      onInstall={noop}
      onUpdate={noop}
      onDetail={noop}
      onOpenApp={noop}
      onToggleFavorite={noop}
      favoriteSet={new Set<string>()}
      {...extra}
    />,
  );

describe('行列表 · 状态/收藏/数字（0.6.675）', () => {
  it('安装状态位于 appname 下方；收藏图标紧跟状态，不再占用右侧动作列', () => {
    const out = render(app({ download_count: 3900 }));
    const appname = out.indexOf('>demo</span>');
    const line = out.indexOf('data-testid="row-status-line"');
    const status = out.indexOf('data-testid="row-status"');
    const fav = out.indexOf('data-testid="row-favorite"');
    const desc = out.indexOf('这是一段很长的应用简介');
    const actions = out.indexOf('data-testid="row-actions"');
    expect(appname).toBeGreaterThan(0);
    expect(line).toBeGreaterThan(appname);
    expect(status).toBeGreaterThan(line);
    expect(fav).toBeGreaterThan(status);
    expect(fav).toBeLessThan(desc);
    expect(actions).toBeGreaterThan(fav);
    expect(out).toContain('未安装');
  });

  it('收藏图标的无障碍语义保持一致（aria-label / aria-pressed）', () => {
    const out = render(app({}), { favoriteSet: new Set(['demo@src']) });
    expect(out).toContain('data-testid="row-favorite"');
    expect(out).toContain('aria-label="取消收藏 演示应用"');
    expect(out).toContain('aria-pressed="true"');
  });

  it('版本/下载量只显示数字，不出现累计/次下载/本机安装/当前版本文案', () => {
    const out = render(app({ download_count: 3900 }));
    expect(out).toContain('v1.2.3');
    expect(out).toContain('3.9k');
    expect(out).not.toContain('累计');
    expect(out).not.toContain('次下载');
    expect(out).not.toContain('本机安装');
    expect(out).not.toContain('当前版本');
  });

  it('下载量回退链都只返回数字（github 口径也不带累计文案）', () => {
    expect(appDownloadNumberLabel(app({ download_count: 3900, download_scope: 'github' }))).toBe('3.9k');
    expect(appDownloadNumberLabel(app({ download_current: 520 }))).toBe('520');
    expect(appDownloadNumberLabel(app({ local_installs: 3 }))).toBe('3');
    expect(appDownloadNumberLabel(app({}))).toBeNull();
  });

  it('0.6.676：状态与收藏、版本与下载量、动作列主操作与更空间的间距', () => {
    const out = render(app({ download_count: 3900 }));
    const tag = (id: string) => out.match(new RegExp(`<[^>]*data-testid="${id}"[^>]*>`))?.[0] || '';
    expect(tag('row-status-line')).toContain('gap-1.5');
    expect(tag('row-status-line')).not.toContain('gap-0.5');
    expect(tag('row-meta')).toContain('gap-x-2.5');
    expect(tag('row-download')).toContain('gap-x-2');
    expect(tag('row-download-value')).toContain('gap-1');
    expect(tag('row-download-value')).not.toContain('gap-0.5');
    const col = tag('row-actions-col');
    expect(col).toContain('gap-3');
    expect(col).not.toContain('gap-3.5');
    expect(out).toContain('hit-40');
  });
});

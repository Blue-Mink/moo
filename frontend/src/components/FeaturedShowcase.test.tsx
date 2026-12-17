/**
 * 发现页 FeaturedShowcase：横幅列数自适应、前三去重、简介纯文本截断、
 * 热门/最近行副标题（版本优先，缺版本回退下载量）、空 featured 不渲染。
 */
import { describe, expect, it } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
(globalThis as unknown as { window: unknown }).window = {
  fetch: () => Promise.reject(new Error('unit test: no network')),
  matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
};
const { default: FeaturedShowcase } = await import('./FeaturedShowcase');
import type { AppInfo } from '../api/client';

const noop = () => {};
const app = (over: Partial<AppInfo> & Record<string, unknown>): AppInfo => ({
  key: 'demo@src', appname: 'demo', display_name: '演示',
  installed: false, latest_version: '1.0.0', has_update: false, platform: 'x86',
  release_url: '', release_notes: '', status: 'nostart', source: 'demo-src',
  author: '', distributor: '', description: '', ...over,
} as AppInfo);
const render = (apps: AppInfo[], featured: AppInfo[]) =>
  renderToStaticMarkup(<FeaturedShowcase apps={apps} featured={featured} onDetail={noop} />);

describe('FeaturedShowcase 渲染', () => {
  it('横幅列数随 featured 条数自适应：1/2/3/4 条', () => {
    const fa = [1, 2, 3, 4].map((n) => app({ key: `f${n}@src`, appname: `f${n}`, display_name: `F${n}` }));
    for (const [n, cls] of [
      [1, 'class="grid gap-4 grid-cols-1"'],
      [2, 'class="grid gap-4 grid-cols-1 md:grid-cols-2"'],
      [3, 'class="grid gap-4 grid-cols-1 md:grid-cols-3"'],
      [4, 'class="grid gap-4 grid-cols-1 md:grid-cols-2"'],
    ] as [number, string][]) {
      const out = render(fa.slice(0, n), fa.slice(0, n));
      expect(out).toContain(cls);
    }
  });

  it('featured 条目（含同名其它源）不进热门/最近行；简介去 HTML 标签且 40 字截断', () => {
    const feat = app({
      key: 'FeaturedOne@src', appname: 'FeaturedOne', display_name: 'FeaturedOne',
      description: `<p>${'A'.repeat(50)}</p>`, updated_at: '2026-03-01', download_count: 99999,
    });
    const sameBase = app({
      key: 'FeaturedOne@other', appname: 'FeaturedOne', display_name: 'FeaturedOne',
      source: 'other-src', updated_at: '2026-02-01', download_count: 88888,
    });
    const popular = app({ key: 'PopularApp@src', appname: 'PopularApp', display_name: 'PopularApp', updated_at: '2026-01-01', download_count: 100 });
    const hidden = app({ key: 'HiddenApp@src', appname: 'HiddenApp', display_name: 'HiddenApp', user_hidden: true, updated_at: '2026-01-02', download_count: 77777 });
    const out = render([feat, sameBase, popular, hidden], [feat]);
    expect(out).toContain('热门应用');
    expect(out).toContain('最近更新');
    expect(out).toContain('PopularApp');
    expect(out).not.toContain('HiddenApp');
    expect(out).not.toContain('>FeaturedOne</p>');
    expect(out).toContain(`${'A'.repeat(40)}…`);
    expect(out).not.toContain('<p>AAAA');
    expect(out).not.toContain('A'.repeat(45));
  });

  it('最近更新行：有版本显示 v版本，无版本回退下载量（不出现 vundefined）', () => {
    const feat = app({ key: 'F@src', appname: 'F', display_name: 'F' });
    const ver = app({ key: 'VerApp@src', appname: 'VerApp', display_name: 'VerApp', latest_version: '2.3.4', updated_at: '2026-02-02' });
    const noVer = app({ key: 'DlApp@src', appname: 'DlApp', display_name: 'DlApp', latest_version: '', download_count: 3900, updated_at: '2026-01-01' });
    const out = render([feat, ver, noVer], [feat]);
    const recent = out.slice(out.indexOf('最近更新'));
    expect(recent).toContain('VerApp');
    expect(recent).toContain('v2.3.4');
    expect(recent).toContain('DlApp');
    expect(recent).toContain('3.9k 次下载');
    expect(recent).not.toContain('vundefined');
  });

  it('featured 为空（全隐藏或无应用）时不渲染任何区块', () => {
    expect(render([], [])).toBe('');
    const hidden = app({ key: 'H@src', appname: 'H', display_name: 'H', user_hidden: true });
    expect(renderToStaticMarkup(<FeaturedShowcase apps={[hidden]} featured={[hidden]} onDetail={noop} />)).toBe('');
  });
});

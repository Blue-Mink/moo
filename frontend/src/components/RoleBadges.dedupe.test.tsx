import { describe, expect, it } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
// client.ts 模块作用域会执行 window.fetch.bind(window)，node 环境先补最小桩
(globalThis as unknown as { window: unknown }).window = {
  fetch: () => Promise.reject(new Error('unit test: no network')),
  matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
};

const { appRoleBadges } = await import('../api/client');
const { default: AppCard } = await import('./AppCard');
import type { AppInfo } from '../api/client';

const noop = () => {};
const app = (over: Partial<AppInfo>): AppInfo =>
  ({
    key: 'x@demo-src',
    appname: 'x',
    display_name: 'X',
    installed: false,
    installed_version: '',
    latest_version: '1.0.0',
    has_update: false,
    platform: 'x86',
    release_url: '',
    release_notes: '',
    status: '',
    source: 'demo-src',
    ...over,
  }) as AppInfo;
const html = (a: AppInfo) =>
  renderToStaticMarkup(
    <AppCard
      app={a}
      onInstall={noop}
      onUpdate={noop}
      onUninstall={noop}
      onDetail={noop}
      onOpenApp={noop}
      onSourceFilter={noop}
      onAuthorFilter={noop}
      onDistributorFilter={noop}
    />,
  );
const count = (s: string, sub: string) => s.split(sub).length - 1;

describe('0.6.606 角色徽章归并 · appRoleBadges', () => {
  it('三者都不同：三枚独立徽章', () => {
    const g = appRoleBadges(app({ source: 'src-a', maintainer: 'aa', distributor: 'dd' }));
    expect(g.map(x => x.roles)).toEqual([['source'], ['author'], ['distributor']]);
  });
  it('开发者=发布者：合并一枚（author+distributor），保留源', () => {
    const g = appRoleBadges(app({ source: 'src-a', maintainer: 'Alice', distributor: 'Alice' }));
    expect(g).toHaveLength(2);
    expect(g.find(x => x.name === 'Alice')?.roles).toEqual(['author', 'distributor']);
  });
  it('源=发布者（忽略大小写）：合并一枚，名称沿用源', () => {
    const g = appRoleBadges(app({ source: 'Demo-Src', maintainer: 'Alice', distributor: 'demo-src' }));
    expect(g).toHaveLength(2);
    expect(g.find(x => x.roles.includes('distributor'))).toEqual({ name: 'Demo-Src', roles: ['source', 'distributor'] });
  });
  it('源=开发者（无发布者）：合并一枚', () => {
    const g = appRoleBadges(app({ source: 'Same', maintainer: 'same' }));
    expect(g).toEqual([{ name: 'Same', roles: ['source', 'author'] }]);
  });
  it('三者全同（含首尾空格）：只出一枚，图标三角色齐全', () => {
    const g = appRoleBadges(app({ source: ' Acme ', maintainer: 'acme', distributor: 'ACME' }));
    expect(g).toEqual([{ name: 'Acme', roles: ['source', 'author', 'distributor'] }]);
  });
  it('空字段不产生空徽章', () => {
    expect(appRoleBadges(app({ source: 's', maintainer: '', distributor: '' }))).toEqual([{ name: 's', roles: ['source'] }]);
    expect(appRoleBadges(app({ source: '', maintainer: '', distributor: '' }))).toEqual([]);
  });
  it('内置源默认开发者 conversun 与 fnos-store 不等，不得误合并', () => {
    const g = appRoleBadges(app({ source: 'fnos-apps' }));
    expect(g.map(x => x.name)).toEqual(['fnos-store', 'conversun']);
  });
});

describe('0.6.606 角色徽章归并 · 卡片渲染', () => {
  it('开发=发布：名称只出现一次，user+package 图标同在一枚胶囊', () => {
    const out = html(app({ source: 'src-a', maintainer: 'Alice', distributor: 'Alice' }));
    expect(count(out, '>Alice<')).toBe(1);
    expect(out).toContain('lucide-user');
    expect(out).toContain('lucide-package');
    expect(count(out, 'lucide-globe')).toBe(1);
    expect(count(out, 'title="只看')).toBe(2); // 源 + 合并徽章
  });
  it('三者全同：一枚胶囊、三个角色图标、名称一次', () => {
    const out = html(app({ source: 'Acme', maintainer: 'Acme', distributor: 'Acme' }));
    expect(count(out, '>Acme<')).toBe(1);
    expect(out).toContain('lucide-globe');
    expect(out).toContain('lucide-user');
    expect(out).toContain('lucide-package');
    expect(count(out, 'title="只看')).toBe(1);
  });
  it('三者不同：仍渲染三枚', () => {
    const out = html(app({ source: 'src-a', maintainer: 'Bob', distributor: 'Dave' }));
    expect(count(out, 'title="只看')).toBe(3);
  });
});

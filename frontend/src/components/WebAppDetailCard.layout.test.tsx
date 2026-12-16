/**
 * 标准卡空间与元素排布：
 * - 0.6.672：徽章用满卡宽，简介区获得整行空间（仍为 h-180 等高卡）。
 * - 0.6.679（用户令）：还原桌面原布局——状态回到图标列（图标下方）；
 *   收藏星标回到 appname 后并留足间距；分类徽章撤下；头/徽章/简介留白重调。
 */
import { describe, expect, it } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';

(globalThis as unknown as { window: unknown }).window = {
  fetch: () => Promise.reject(new Error('unit test: no network')),
  matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
};
const { default: WebAppDetailCard } = await import('./WebAppDetailCard');
import type { AppInfo } from '../api/client';
import { categoryLabel } from '@/lib/categories';

const noop = () => {};
const app = (over: Partial<AppInfo> = {}): AppInfo => ({
  key: 'demo@demo', appname: 'demo', display_name: 'Demo App',
  installed: false, installed_version: '', latest_version: '1.0.0',
  has_update: false, source: 'demo', category: 'efficiency',
  description: '演示简介', ...over,
} as AppInfo);

const html = (a = app()) => renderToStaticMarkup(
  <WebAppDetailCard
    app={a} onInstall={noop} onUpdate={noop} onDetail={noop}
    onSourceFilter={noop} onAuthorFilter={noop} onDistributorFilter={noop}
  />,
);

describe('WebAppDetailCard layout density (0.6.672 / 0.6.679)', () => {
  it('固定等高仍为 h-[180px]，状态回到图标列（图标下），徽章行不含状态与分类徽章', () => {
    const out = html();
    expect(out).toContain('h-[180px]');
    const header = out.indexOf('data-card-header');
    const iconStatus = out.indexOf('data-card-icon-status="true"');
    const status = out.indexOf('data-card-status="true"');
    const appname = out.indexOf('data-testid="card-appname"');
    const badges = out.indexOf('data-card-badges');
    const desc = out.indexOf('data-card-desc');
    expect(header).toBeGreaterThanOrEqual(0);
    expect(header < iconStatus && iconStatus < status && status < appname && appname < badges && badges < desc).toBe(true);
    expect(out.slice(iconStatus, appname)).toContain('未安装');
    const badgeHtml = out.slice(badges, desc);
    expect(badgeHtml).not.toContain('未安装');
    expect(badgeHtml).not.toContain('分类：');
    expect(badgeHtml).not.toContain(categoryLabel('efficiency'));
    expect(badgeHtml).toContain('demo');
  });

  it('状态文案随状态变化并保留桌面原状态点（运行绿点/未安装无点）', () => {
    const statusRegion = (out: string) => {
      const p = out.indexOf('data-card-status="true"');
      return out.slice(p, out.indexOf('</div>', p));
    };
    const running = html(app({ installed: true, installed_version: '1.0.0', status: 'running', start_stop: true }));
    expect(statusRegion(running)).toContain('bg-emerald-500');
    expect(statusRegion(running)).toContain('运行中');
    const stopped = html(app({ installed: true, installed_version: '1.0.0', status: 'stopped', start_stop: true }));
    expect(statusRegion(stopped)).toContain('bg-muted-foreground/50');
    expect(statusRegion(stopped)).toContain('已停止');
    const notInstalled = html();
    expect(statusRegion(notInstalled)).toContain('未安装');
    expect(statusRegion(notInstalled)).not.toContain('rounded-full');
  });

  it('间距重调：头部 gap-3/pt-2.5、图标列 gap-1、版本行 mt-1/gap-x-2、简介 py-1.5', () => {
    const out = html();
    const headerTag = out.match(/<[^>]*data-card-header="true"[^>]*>/)?.[0] || '';
    expect(headerTag).toContain('gap-3');
    expect(headerTag).toContain('pt-2.5');
    const iconTag = out.match(/<[^>]*data-card-icon-status="true"[^>]*>/)?.[0] || '';
    expect(iconTag).toContain('gap-1');
    const metaTag = out.match(/<[^>]*data-card-meta-row="true"[^>]*>/)?.[0] || '';
    expect(metaTag).toContain('mt-1');
    expect(metaTag).toContain('gap-x-2');
    expect(out).toContain('data-card-desc');
    expect(out).toContain('px-3 py-1.5');
    expect(out).toContain('leading-[20px]');
  });

  it('无简介（官方源列表常见）显示占位，避免底部留白像坏卡片', () => {
    for (const over of [{ description: undefined }, { description: '' }, { description: '<p></p>' }]) {
      const out = html(app(over as Partial<AppInfo>));
      expect(out).toContain('data-card-desc-empty');
      expect(out).toContain('暂无简介，点击查看详情');
    }
  });
});

describe('WebAppDetailCard 收藏与下载量口径（0.6.677 / 0.6.679）', () => {
  const withFav = (over: Partial<AppInfo> = {}) => renderToStaticMarkup(
    <WebAppDetailCard
      app={app({ appname: 'demo-pkg', download_count: 3900, ...over })}
      onInstall={noop} onUpdate={noop} onDetail={noop}
      isFavorite={false} onToggleFavorite={noop}
    />,
  );

  it('收藏星标回到 appname 后（与名称留足间距，不再跟在状态后），版本行在其下', () => {
    const out = withFav();
    const header = out.indexOf('data-card-header');
    const iconStatus = out.indexOf('data-card-icon-status="true"');
    const status = out.indexOf('data-card-status="true"');
    const row = out.indexOf('data-card-appname-row="true"');
    const appname = out.indexOf('data-testid="card-appname"');
    const fav = out.indexOf('data-testid="card-favorite"');
    const version = out.indexOf('v1.0.0');
    const badges = out.indexOf('data-card-badges');
    expect(header).toBeGreaterThanOrEqual(0);
    expect(iconStatus > header && status > iconStatus && status < row).toBe(true);
    expect(row < appname && appname < fav).toBe(true);
    expect(fav < version && version < badges).toBe(true);
    // 收藏不进状态行（0.6.678 的状态行已撤）
    expect(out).not.toContain('data-card-status-line');
    const rowTag = out.match(/<[^>]*data-card-appname-row="true"[^>]*>/)?.[0] || '';
    const appnameTag = out.match(/<[^>]*data-testid="card-appname"[^>]*>/)?.[0] || '';
    const favTag = out.match(/<[^>]*data-testid="card-favorite"[^>]*>/)?.[0] || '';
    // gap-3(12px) + 按钮内边距 6px = 星形距 appname 约 18px，不再贴脸
    expect(rowTag).toContain('gap-3');
    expect(appnameTag).toContain('truncate');
    expect(favTag).toContain('h-7 w-7');
    expect(favTag).toContain('-my-1');
    expect(favTag).toContain('shrink-0');
    expect(favTag).toContain('aria-pressed="false"');
    const favSlice = out.slice(fav, version);
    expect(favSlice).toContain('h-4 w-4');
    expect(favTag).toContain('text-muted-foreground/60');
  });

  it('下载量只用数字（保留下载图标），不出现累计/次下载/当前版本/本机安装文案', () => {
    const out = withFav();
    expect(out).toContain('3.9k');
    expect(out).not.toContain('累计');
    expect(out).not.toContain('次下载');
    expect(out).not.toContain('当前版本');
    expect(out).not.toContain('本机安装');
    expect(out).toMatch(/lucide-download/);
  });
});

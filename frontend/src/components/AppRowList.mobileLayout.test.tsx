/**
 * 0.6.674 · 行列表（移动端标准模式）空间重排。
 *
 * 用户实报（2026-12-15）：移动端标准模式单行浪费大、信息展示不全。
 * 根因：中列只有 180px，2-3 枚徽章被挤成 2~3 行；图标下左列空白；
 * 简介只能显示两行很短；「已忽略」还挤占名称行。
 * 本次：顶部左列吃满 250px，徽章行移到行尾满宽 324px，状态挪进版本行，
 * 简介 20px 行高；无简介出轻量占位。
 * 0.6.682：「另有同名变体」从 row-badges 移到 row-meta（下载量之后）；
 * 仅有同名变体时不再渲染空的 row-badges 行。
 */
import { describe, expect, it } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
(globalThis as unknown as { window: unknown }).window = {
  fetch: () => Promise.reject(new Error('unit test: no network')),
  matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
};

const { default: AppRowList } = await import('./AppRowList');
import type { AppInfo } from '../api/client';

const noop = () => {};
const app = (over: Partial<AppInfo> & Record<string, unknown>): AppInfo =>
  ({
    key: 'demo@src',
    appname: 'demo',
    display_name: '演示应用',
    description: '这是一段很长的应用简介，用来验证移动端标准模式的行布局：简介占满左列宽度、保持两行 20px 行高，不会因为徽章挤压而只剩很窄的一列。',
    installed: false,
    latest_version: '1.2.3',
    has_update: false,
    platform: 'x86',
    release_url: '',
    release_notes: '',
    status: 'nostart',
    source: 'demo-src',
    author: 'demo-author',
    distributor: 'demo-dist',
    ...over,
  }) as AppInfo;

const render = (a: AppInfo) =>
  renderToStaticMarkup(
    <AppRowList
      apps={[a]}
      onInstall={noop}
      onUpdate={noop}
      onDetail={noop}
      onOpenApp={noop}
      onSourceFilter={noop}
      onAuthorFilter={noop}
      onDistributorFilter={noop}
    />,
  );

describe('行列表 · 移动端标准模式空间重排（0.6.674）', () => {
  it('角色徽章 / 已忽略在行尾满宽行；0.6.682 同名变体在版本/下载量行且位于下载量之后；状态在版本行', () => {
    const out = render(app({ update_ignored: true, same_name_ci_count: 2, download_count: 3900 }));
    const meta = out.indexOf('data-testid="row-meta"');
    const download = out.indexOf('data-testid="row-download"');
    const ci = out.indexOf('data-testid="ci-badge"');
    const badges = out.indexOf('data-testid="row-badges"');
    const ignored = out.indexOf('已忽略');
    const status = out.indexOf('data-testid="row-status"');
    expect(meta).toBeGreaterThanOrEqual(0);
    expect(download).toBeGreaterThan(meta);
    expect(ci).toBeGreaterThan(download);
    expect(ci).toBeLessThan(badges);
    expect(badges).toBeGreaterThanOrEqual(0);
    expect(ignored).toBeGreaterThan(badges);
    expect(status).toBeGreaterThan(0);
    expect(out).not.toContain('left:-70');
    // 同名变体不再落在徽章行内（否则只凭变体也会撑起一行）
    const metaEnd = out.indexOf('</div>', meta);
    expect(ci).toBeLessThan(metaEnd);
  });

  it('仅有同名变体时不渲染空的 row-badges 行，角标仍在 row-meta 下载量后', () => {
    const out = render(app({ same_name_ci_count: 1, download_count: 3900, update_ignored: false, source: '', author: '', distributor: '' }));
    expect(out).not.toContain('data-testid="row-badges"');
    expect(out.indexOf('data-testid="row-meta"')).toBeLessThan(out.indexOf('data-testid="ci-badge"'));
    expect(out.indexOf('data-testid="row-download"')).toBeLessThan(out.indexOf('data-testid="ci-badge"'));
  });

  it('无下载量时同名变体仍在 row-meta 内、版本号之后，不落 row-badges', () => {
    const out = render(app({ same_name_ci_count: 1, download_count: 0, update_ignored: false, source: '', author: '', distributor: '' }));
    expect(out).not.toContain('data-testid="row-badges"');
    const meta = out.indexOf('data-testid="row-meta"');
    const version = out.indexOf('v1.2.3', meta);
    const badge = out.indexOf('data-testid="ci-badge"');
    expect(meta).toBeGreaterThanOrEqual(0);
    expect(version).toBeGreaterThan(meta);
    expect(badge).toBeGreaterThan(version);
    expect(out).not.toContain('data-testid="row-download"');
  });

  it('简介使用 250px 左列 + 20px 行高两行，完整文本进 title', () => {
    const out = render(app({}));
    const m = out.match(/<p[^>]*title="[^"]*"[^>]*>/);
    expect(m).not.toBeNull();
    expect(m![0]).toContain('leading-[20px]');
    expect(m![0]).toContain('line-clamp-2');
    expect(out).toContain('这是一段很长的应用简介');
    expect(out).not.toContain('row-desc-empty');
  });

  it('无简介：出「暂无简介，点击查看详情」占位，不再整块空白', () => {
    const out = render(app({ description: '' }));
    expect(out).toContain('data-testid="row-desc-empty"');
    expect(out).toContain('暂无简介，点击查看详情');
  });

  it('无任何徽章时整行不渲染空的徽章行（不浪费一行高度）', () => {
    const out = renderToStaticMarkup(
      <AppRowList apps={[app({ author: '', distributor: '', source: '', update_ignored: false })]} onInstall={noop} onUpdate={noop} onDetail={noop} onOpenApp={noop} />,
    );
    expect(out).not.toContain('data-testid="row-badges"');
  });
});

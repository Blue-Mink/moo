import { describe, expect, it } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';

(globalThis as unknown as { window: unknown }).window = {
  fetch: () => Promise.reject(new Error('unit test: no network')),
  matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
};

const { default: AppCard } = await import('./AppCard');
const { default: WebAppDetailCard } = await import('./WebAppDetailCard');
import type { AppInfo, AppOperation } from '../api/client';

const noop = () => {};
const app = {
  key: 'demo@demo', appname: 'demo', display_name: 'Demo App',
  installed: false, installed_version: '', latest_version: '1.0.0',
  has_update: false, source: 'demo', category: 'efficiency',
  description: '演示简介',
} as AppInfo;
const op = { id: 'op1', step: 'starting', progress: 0, message: '正在准备…' } as AppOperation;

describe('操作起始态文案（0.6.685，借鉴 FnDepot 装载中）', () => {
  it('AppCard 的 starting 显示「装载中...」，不再误报「正在启动...」', () => {
    const out = renderToStaticMarkup(
      <AppCard app={app} operation={op} onInstall={noop} onUpdate={noop} onUninstall={noop} onDetail={noop} onOpenApp={noop} />,
    );
    expect(out).toContain('装载中...');
    expect(out).not.toContain('正在启动...');
  });

  it('WebAppDetailCard 的 starting 显示「装载中…」', () => {
    const out = renderToStaticMarkup(
      <WebAppDetailCard app={app} operation={op} onInstall={noop} onUpdate={noop} onDetail={noop}
        onSourceFilter={noop} onAuthorFilter={noop} onDistributorFilter={noop} />,
    );
    expect(out).toContain('装载中…');
    expect(out).not.toContain('正在启动…');
  });
});

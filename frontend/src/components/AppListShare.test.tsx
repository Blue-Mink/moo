// @vitest-environment jsdom
/**
 * 0.6.671（用户令）：应用列表的「⋯ 更多」按钮漏了「分享」。
 * 锁住三处列表卡：桌面标准卡（WebAppDetailCard）、收藏卡（AppCard）、窄屏行（AppRowList）。
 * 点「分享」→ 调用 onShare(app)（由 App.tsx 打开与详情页同款 SharePosterDialog）；
 * 未传 onShare 时不出现「分享」。
 */
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act, type ReactElement } from 'react';
import type { AppInfo } from '../api/client';

(globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
(globalThis as unknown as { window: Record<string, unknown> }).window.fetch = () =>
  Promise.reject(new Error('unit test: no network'));
(globalThis as unknown as { window: Record<string, unknown> }).window.matchMedia = () =>
  ({ matches: false, addEventListener() {}, removeEventListener() {} }) as unknown as MediaQueryList;
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = class {
  observe() {} unobserve() {} disconnect() {}
};

const { default: WebAppDetailCard } = await import('./WebAppDetailCard');
const { default: AppCard } = await import('./AppCard');
const { default: AppRowList } = await import('./AppRowList');

const noop = () => {};
const app = (over: Partial<AppInfo> = {}): AppInfo => ({
  key: 'demo-app', appname: 'demo-app', display_name: 'Demo App',
  installed: false, installed_version: '', latest_version: '1.0.0',
  has_update: false, source: 'demo', category: 'efficiency',
  ...over,
} as AppInfo);

let container: HTMLDivElement;
let root: Root;

beforeEach(() => {
  container = document.createElement('div');
  document.body.appendChild(container);
  root = createRoot(container);
});

afterEach(() => {
  act(() => root.unmount());
  container.remove();
});

const render = (el: ReactElement): HTMLElement => {
  act(() => root.render(el));
  return container;
};

const items = () => Array.from(document.querySelectorAll('[role="menuitem"]')) as HTMLButtonElement[];
const openMenu = (el: HTMLElement) => {
  const btn = el.querySelector('button[aria-label="更多操作"]') as HTMLButtonElement | null;
  expect(btn).not.toBeNull();
  act(() => btn!.click());
  return items();
};

describe('应用列表「⋯ 更多」分享入口', () => {
  for (const kind of ['card', 'favorite', 'row'] as const) {
    it(`${kind}：菜单含「分享」且点击回调 onShare(app)`, () => {
      const a = app();
      const got: AppInfo[] = [];
      const onShare = (x: AppInfo) => got.push(x);
      const el = render(
        kind === 'card'
          ? <WebAppDetailCard app={a} onInstall={noop} onUpdate={noop} onDetail={noop} onShare={onShare} />
          : kind === 'favorite'
            ? <AppCard app={a} onInstall={noop} onUpdate={noop} onDetail={noop} onShare={onShare} />
            : <AppRowList apps={[a]} onInstall={noop} onUpdate={noop} onDetail={noop} onShare={onShare} />,
      );
      const share = openMenu(el).find((b) => b.textContent?.includes('分享'));
      expect(share).toBeTruthy();
      act(() => share!.click());
      expect(got).toHaveLength(1);
      expect(got[0].key).toBe('demo-app');
    });
  }

  it('未传 onShare：三个列表入口都不出现「分享」', () => {
    const a = app();
    const el = render(
      <WebAppDetailCard app={a} onInstall={noop} onUpdate={noop} onDetail={noop} />,
    );
    const btn = el.querySelector('button[aria-label="更多操作"]') as HTMLButtonElement | null;
    expect(btn).not.toBeNull();
    act(() => btn!.click());
    expect(items().some((b) => b.textContent?.includes('分享'))).toBe(false);
  });
});

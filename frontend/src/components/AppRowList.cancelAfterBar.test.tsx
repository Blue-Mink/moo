// @vitest-environment jsdom
/**
 * 0.6.604（用户令）：应用列表点安装后，取消按钮要在进度条「之后」（同排右侧），
 * 不再挂在进度条上方与百分比同排。
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';

// 0.6.605 盲点补充：本文件改用 jsdom（需要真实 DOM 测点击）；
// 只补 jsdom 未实现的 API，不整体替换 window（否则 document 丢失）。
{
  const w = globalThis.window as unknown as Record<string, unknown>;
  if (typeof w.matchMedia !== 'function') {
    w.matchMedia = () => ({ matches: false, addEventListener() {}, removeEventListener() {} });
  }
  if (typeof w.fetch !== 'function') {
    w.fetch = () => Promise.reject(new Error('unit test: no network'));
  }
}

const { default: AppRowList } = await import('./AppRowList');
import type { AppInfo, AppOperation } from '../api/client';

const noop = () => {};

const app = {
  key: 'shuangji66@ekko-studio', appname: 'ekko-studio', display_name: 'Ekko Studio',
  version: '1.0.0', source: 'shuangji66', author: 'EKKOLearnAI', distributor: 'shuangji66',
  category: '工具', desc: 'cancel position fixture', installed: false,
} as unknown as AppInfo;

const html = (op?: AppOperation) => renderToStaticMarkup(
  <AppRowList apps={[app]} onInstall={noop} onUpdate={noop} onDetail={noop}
    appOperations={op ? new Map([[app.key as string, op]]) : new Map()} />,
);

describe('列表取消按钮位置（0.6.604）', () => {
  it('取消按钮排在进度条之后', () => {
    const out = html({ id: 'op1', step: 'starting', progress: 12, message: '正在下载…' });
    const bar = out.indexOf('role="progressbar"');
    const btn = out.indexOf('data-testid="cancel-download"');
    expect(bar).toBeGreaterThan(-1);
    expect(btn).toBeGreaterThan(bar);
  });
  it('取消按钮与进度条同排容器内（flex 行），不在百分比行', () => {
    const out = html({ id: 'op1', step: 'downloading', progress: 40, message: '正在下载…' });
    const bar = out.indexOf('role="progressbar"');
    const btn = out.indexOf('data-testid="cancel-download"');
    expect(btn).toBeGreaterThan(bar); // 先钉顺序，避免 cancel<bar 时切片为空导致空过
    const seg = out.slice(bar, btn);
    // 进度条到按钮之间不能再出现文案行/百分比行（即同一行容器直接相邻）
    expect(seg.includes('stage-flash')).toBe(false);
    expect(seg.includes('tabular-nums')).toBe(false);
  });
  it('安装阶段（不可中断）不渲染取消', () => {
    const out = html({ id: 'op1', step: 'installing', progress: 70, message: '正在安装…' });
    expect(out.includes('data-testid="cancel-download"')).toBe(false);
  });
});

describe('列表取消按钮位置（0.6.605 盲点补充）', () => {
  it('百分比独占一行且右对齐（不再是给按钮让位的 right-16）', () => {
    const out = html({ id: 'op1', step: 'downloading', progress: 33, message: '正在下载…' });
    expect(out.includes('absolute right-0 top-0 text-[11px] leading-6 tabular-nums')).toBe(true);
    expect(out.includes('right-16')).toBe(false);
  });
  it('进度条用 flex-1 与按钮同行分配宽度', () => {
    const out = html({ id: 'op1', step: 'downloading', progress: 33, message: '正在下载…' });
    expect(out.includes('h-1 flex-1')).toBe(true);
    expect(out.includes('flex items-center gap-2')).toBe(true);
  });
  it('阶段文字限宽 max-w-[60%]（长文案不压到百分比/按钮）', () => {
    const out = html({ id: 'op1', step: 'downloading', progress: 33, message: '正在下载 一个特别特别长的应用名称 1.2 MB/10.0 MB…' });
    expect(out.includes('max-w-[60%]')).toBe(true);
  });
  it('不可取消阶段：不出取消，进度条仍占满整行', () => {
    const out = html({ id: 'op1', step: 'installing', progress: 70, message: '正在安装…' });
    expect(out.includes('cancel-download')).toBe(false);
    expect(out.includes('h-1 flex-1')).toBe(true);
  });
  it('无操作时既不渲染进度条也不渲染取消', () => {
    const out = html(undefined);
    expect(out.includes('role="progressbar"')).toBe(false);
    expect(out.includes('cancel-download')).toBe(false);
  });
});

describe('列表取消按钮（0.6.605 盲点补充 · 可访问性 / 事件）', () => {
  it('取消按钮带 aria-label=取消下载（读屏与几何探针同一锚点）', () => {
    const out = html({ id: 'op1', step: 'downloading', progress: 33, message: '正在下载…' });
    const i = out.indexOf('data-testid="cancel-download"');
    expect(i).toBeGreaterThan(-1);
    expect(out.slice(Math.max(0, i - 160), i).includes('aria-label="取消下载"')).toBe(true);
  });

  let container: HTMLDivElement | null = null;
  let root: Root | null = null;
  beforeEach(() => {
    (globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
    container = document.createElement('div');
    document.body.appendChild(container);
  });
  afterEach(() => {
    act(() => root?.unmount());
    container?.remove();
    container = null; root = null;
  });

  it('点取消 → 只调用 onCancelOp，不冒泡触发 onDetail', () => {
    const onCancelOp = vi.fn();
    const onDetail = vi.fn();
    const op = { id: 'op1', step: 'downloading', progress: 40, message: '正在下载…' } as AppOperation;
    root = createRoot(container!);
    act(() => {
      root!.render(
        <AppRowList apps={[app]} onInstall={noop} onUpdate={noop} onDetail={onDetail}
          onCancelOp={onCancelOp} appOperations={new Map([[app.key as string, op]])} />,
      );
    });
    const btn = container!.querySelector('[data-testid="cancel-download"]') as HTMLButtonElement;
    expect(btn).toBeTruthy();
    act(() => { btn.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true })); });
    expect(onCancelOp).toHaveBeenCalledTimes(1);
    expect(onCancelOp.mock.calls[0][0]).toBe(app);
    expect(onDetail).not.toHaveBeenCalled();
  });
});

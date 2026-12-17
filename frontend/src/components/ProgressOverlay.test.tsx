// @vitest-environment jsdom
/** 全局进度浮层：百分比钳制 0-100、速度/已下载文案、取消/关闭按钮互斥。 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act, type ComponentProps } from 'react';
import ProgressOverlay from './ProgressOverlay';

(globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let container: HTMLDivElement | null = null;
let root: Root | null = null;

beforeEach(() => {
  container = document.createElement('div');
  document.body.appendChild(container);
  root = createRoot(container);
});
afterEach(() => {
  act(() => root?.unmount());
  container?.remove();
  document.body.innerHTML = '';
  container = null;
  root = null;
});

function render(over: Partial<ComponentProps<typeof ProgressOverlay>> = {}) {
  const base: ComponentProps<typeof ProgressOverlay> = {
    visible: true, message: '正在下载', progress: 50,
  };
  act(() => { root!.render(<ProgressOverlay {...base} {...over} />); });
}
const text = () => document.body.textContent || '';
const findBtn = (label: string) =>
  Array.from(document.body.querySelectorAll('button')).find((b) => (b.textContent || '').trim() === label);

describe('ProgressOverlay', () => {
  it('进度 >100 钳到 100%，负数钳到 0%，标题与消息渲染', () => {
    render({ progress: 150 });
    expect(text()).toContain('正在处理...');
    expect(text()).toContain('正在下载');
    expect(text()).toContain('100%');
    expect(text()).not.toContain('150%');
    render({ progress: -25 });
    expect(text()).toContain('0%');
    expect(text()).not.toContain('-25%');
  });

  it('有速度时显示速度与已下载/总量；速度未给/为 0 不显示速度行', () => {
    render({ progress: 50, speed: 1048576, downloaded: 524288, total: 1048576 });
    expect(text()).toContain('1.0 MB/s');
    expect(text()).toContain('0.5/1.0 MB');
    render({ progress: 50, speed: 0, downloaded: 524288, total: 1048576 });
    expect(text()).not.toContain('MB/s');
    expect(text()).not.toContain('0.5/1.0 MB');
  });

  it('speed 有值但缺 total 时只显示速度、不显示进度明细', () => {
    render({ progress: 10, speed: 2048, downloaded: 100 });
    expect(text()).toContain('2.0 KB/s');
    expect(text()).not.toContain('100/');
  });

  it('同时给 onCancel/onDismiss 时只显示「取消」并触发 onCancel', () => {
    const onCancel = vi.fn();
    const onDismiss = vi.fn();
    render({ onCancel, onDismiss });
    const cancel = findBtn('取消');
    expect(cancel).toBeTruthy();
    expect(findBtn('关闭')).toBeUndefined();
    act(() => { cancel!.click(); });
    expect(onCancel).toHaveBeenCalledTimes(1);
    expect(onDismiss).not.toHaveBeenCalled();
  });

  it('只给 onDismiss 时显示「关闭」并触发 onDismiss；两者都没有时不渲染按钮', () => {
    const onDismiss = vi.fn();
    render({ onDismiss });
    const close = findBtn('关闭');
    expect(close).toBeTruthy();
    expect(findBtn('取消')).toBeUndefined();
    act(() => { close!.click(); });
    expect(onDismiss).toHaveBeenCalledTimes(1);
    render({});
    expect(findBtn('关闭')).toBeUndefined();
    expect(findBtn('取消')).toBeUndefined();
  });
});

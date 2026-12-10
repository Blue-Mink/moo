// @vitest-environment jsdom
/**
 * 0.6.605 盲点：取消按钮换位置后仍要「点得到、只触发取消、不冒泡开详情」。
 * 位置改动涉及 stopPropagation 与行根 onClick 的关系，SSR 断言覆盖不到点击行为。
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';

(globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const noop = () => {};

const { default: AppRowList } = await import('./AppRowList');
import type { AppInfo, AppOperation } from '../api/client';

const app = {
  key: 'shuangji66@ekko-studio', appname: 'ekko-studio', display_name: 'Ekko Studio',
  version: '1.0.0', source: 'shuangji66', author: 'EKKOLearnAI', distributor: 'shuangji66',
  category: '工具', desc: 'click fixture', installed: false,
} as unknown as AppInfo;

let container: HTMLDivElement | null = null;
let root: Root | null = null;

beforeEach(() => {
  container = document.createElement('div');
  document.body.appendChild(container);
});

afterEach(() => {
  act(() => root?.unmount());
  container?.remove();
  container = null; root = null;
});

describe('列表取消按钮点击行为（0.6.605）', () => {
  it('点取消 → 只调用 onCancelOp，不冒泡触发 onDetail', () => {
    const onCancelOp = vi.fn();
    const onDetail = vi.fn();
    const op = { id: 'op1', step: 'starting', progress: 5, message: '正在下载…' } as AppOperation;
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
  it('不可取消阶段点行本体仍开详情（按钮不存在，行不被破坏）', () => {
    const onDetail = vi.fn();
    const op = { id: 'op2', step: 'installing', progress: 60, message: '正在安装…' } as AppOperation;
    root = createRoot(container!);
    act(() => {
      root!.render(
        <AppRowList apps={[app]} onInstall={noop} onUpdate={noop} onDetail={onDetail}
          appOperations={new Map([[app.key as string, op]])} />,
      );
    });
    expect(container!.querySelector('[data-testid="cancel-download"]')).toBeNull();
    const name = container!.querySelector('[data-testid="app-name"]') as HTMLElement;
    act(() => { name.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true })); });
    expect(onDetail).toHaveBeenCalledTimes(1);
  });
});

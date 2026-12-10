// @vitest-environment jsdom
/**
 * 0.6.615（用户令）：卸载弹窗二选一。
 * 断言三件事：①两个选项文案都在；②「保留数据卸载」回调 false、「卸载并删除数据」回调 true；
 * ③「取消」只关弹窗、不触发卸载回调（不能把取消当成保留数据卸载）。
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';

(globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const { default: UninstallDialog } = await import('./UninstallDialog');
import type { AppInfo } from '../api/client';

const app = {
  key: 'demo@src', appname: 'demo', display_name: '演示应用',
  installed: true, source: 'src',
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

function mount(onConfirm = vi.fn(), onOpenChange = vi.fn()) {
  root = createRoot(container!);
  act(() => {
    root!.render(
      <UninstallDialog app={app} open onOpenChange={onOpenChange} onConfirm={onConfirm} />,
    );
  });
  return { onConfirm, onOpenChange };
}

const btn = (id: string) =>
  document.querySelector(`[data-testid="${id}"]`) as HTMLButtonElement | null;

describe('卸载弹窗 · 保留/删除数据二选一（0.6.615）', () => {
  it('两个选项与数据目录说明都渲染出来', () => {
    mount();
    expect(document.body.textContent).toContain('保留数据卸载');
    expect(document.body.textContent).toContain('卸载并删除数据');
    expect(document.body.textContent).toContain('@appdata/demo');
    expect(document.body.textContent).toContain('不可恢复');
  });

  it('点「保留数据卸载」→ onConfirm(false)', () => {
    const { onConfirm } = mount();
    act(() => { btn('uninstall-keep')!.click(); });
    expect(onConfirm).toHaveBeenCalledTimes(1);
    expect(onConfirm.mock.calls[0][0]).toBe(false);
  });

  it('点「卸载并删除数据」→ onConfirm(true)', () => {
    const { onConfirm } = mount();
    act(() => { btn('uninstall-purge')!.click(); });
    expect(onConfirm).toHaveBeenCalledTimes(1);
    expect(onConfirm.mock.calls[0][0]).toBe(true);
  });

  it('点「取消」→ 只关弹窗，不执行卸载', () => {
    const { onConfirm, onOpenChange } = mount();
    act(() => { btn('uninstall-cancel')!.click(); });
    expect(onConfirm).not.toHaveBeenCalled();
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });
});

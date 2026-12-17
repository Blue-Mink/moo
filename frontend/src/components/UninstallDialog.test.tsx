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
import type { AppInfo, UninstallImpact } from '../api/client';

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

function mount(onConfirm = vi.fn(), onOpenChange = vi.fn(), impact?: UninstallImpact) {
  root = createRoot(container!);
  act(() => {
    root!.render(
      <UninstallDialog app={app} open onOpenChange={onOpenChange} onConfirm={onConfirm} impact={impact} />,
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
    expect(document.querySelector('[data-testid="uninstall-dependents-warning"]')).toBeNull();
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

  it('有依赖时显示只读提醒与运行中名单，且不阻断卸载按钮（0.6.685）', () => {
    const impact: UninstallImpact = { dependents: [
      { appname: 'dep-a', display_name: '依赖甲', running: false },
      { appname: 'dep-b', display_name: '', running: true },
    ] };
    const { onConfirm } = mount(vi.fn(), vi.fn(), impact);
    const warn = document.querySelector('[data-testid="uninstall-dependents-warning"]');
    expect(warn?.textContent).toContain('依赖提醒');
    expect(warn?.textContent).toContain('依赖甲、dep-b');
    expect(warn?.textContent).toContain('其中正在运行：dep-b');
    expect(warn?.textContent).toContain('请先停用它们后重试');
    act(() => { btn('uninstall-keep')!.click(); });
    expect(onConfirm).toHaveBeenCalledWith(false);
  });
});

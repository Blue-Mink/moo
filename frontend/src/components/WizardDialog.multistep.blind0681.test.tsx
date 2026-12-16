// @vitest-environment jsdom
/** 0.6.681 盲点：WizardDialog 多步骤 + scope 校验/参数/决策。 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import type { AppWizard } from '../api/client';
import { USER_ACCESS_SCOPE } from '@/lib/wizardScope';

(globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
vi.mock('@/api/client', () => ({ browseFsPaths: vi.fn(), mkdirFsPath: vi.fn() }));
const { default: WizardDialog } = await import('./WizardDialog');

let container: HTMLDivElement | null = null;
let root: Root | null = null;
let onConfirm = vi.fn();
const flush = async () => { await act(async () => { await new Promise((r) => setTimeout(r, 0)); }); };
beforeEach(() => {
  onConfirm = vi.fn();
  document.body.innerHTML = '';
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
async function paint(wizard: AppWizard) {
  await act(async () => {
    root!.render(
      <WizardDialog appDisplayName="演示" wizard={wizard} loading={false}
        onCancel={() => {}} onConfirm={onConfirm} />,
    );
  });
  await flush();
}
const sw = () => document.querySelector('[data-testid="wizard-allow-user-auth-paths-switch"]') as HTMLElement | null;
function clickButton(label: string) {
  const hits = Array.from(document.querySelectorAll('button')).filter((b) => (b.textContent || '').trim() === label);
  if (!hits.length) throw new Error('no button ' + label);
  act(() => { (hits[hits.length - 1] as HTMLButtonElement).click(); });
}
function setText(el: HTMLInputElement, value: string) {
  const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
  setter.call(el, value);
  el.dispatchEvent(new Event('input', { bubbles: true }));
}

describe('WizardDialog 多步骤 scope 盲点', () => {
  it('scope 不破坏逐页校验：未填不翻页，末页传参数与决策', async () => {
    await paint({
      appname: 'demo', has_wizard: true, api_scope: [USER_ACCESS_SCOPE],
      content: [
        { stepTitle: '一', items: [{ type: 'text', field: 'name', label: '名称', rules: [{ required: true, message: '请填名称' }] }] },
        { stepTitle: '二', items: [{ type: 'switch', field: 'auto', label: '自动' }] },
      ],
    });
    expect(document.body.textContent).toContain('1 / 2');
    clickButton('下一页');
    await flush();
    expect(onConfirm).not.toHaveBeenCalled();
    expect(document.body.textContent).toContain('请填名称');
    expect(document.body.textContent).toContain('1 / 2');
    const input = document.querySelector('input[type="text"]') as HTMLInputElement;
    act(() => setText(input, 'moo'));
    clickButton('下一页');
    await flush();
    expect(document.body.textContent).toContain('2 / 2');
    expect(sw()).not.toBeNull();
    act(() => { sw()!.click(); });
    await flush();
    clickButton('安装');
    await flush();
    expect(onConfirm).toHaveBeenCalledTimes(1);
    expect(onConfirm.mock.calls[0][0]).toEqual([{ key: 'name', value: 'moo' }, { key: 'auto', value: '' }]);
    expect(onConfirm.mock.calls[0][1]).toEqual({ allowUserAuthorizationPaths: false });
    expect(onConfirm.mock.calls[0].length).toBe(2);
  });

});

// @vitest-environment jsdom
/** 0.6.681 盲点：WizardDialog scope（混合/no scope/空 content/关闭后双参数）。 */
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
async function paint(wizard: AppWizard | null, opts?: { mode?: 'install' | 'update'; missing?: string[] }) {
  await act(async () => {
    root!.render(
      <WizardDialog appDisplayName="演示" wizard={wizard} loading={false}
        mode={opts?.mode} missing={opts?.missing} onCancel={() => {}} onConfirm={onConfirm} />,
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

describe('WizardDialog scope 盲点（一）', () => {
  it('混合多个 scope 显示开关并默认开启；关闭后即便有向导字段仍传 false + 双参数', async () => {
    await paint({
      appname: 'demo', has_wizard: true,
      content: [{ stepTitle: '设置', items: [{ type: 'text', field: 'token', label: 'Token', initValue: 'abc' }] }],
      api_scope: ['trim.app.center', USER_ACCESS_SCOPE, 'trim.file.sharedAccess'],
    });
    expect(sw()).not.toBeNull();
    expect(sw()!.getAttribute('aria-checked')).toBe('true');
    act(() => { sw()!.click(); });
    await flush();
    expect(sw()!.getAttribute('aria-checked')).toBe('false');
    clickButton('安装');
    await flush();
    expect(onConfirm).toHaveBeenCalledTimes(1);
    expect(onConfirm.mock.calls[0][0]).toEqual([{ key: 'token', value: 'abc' }]);
    expect(onConfirm.mock.calls[0][1]).toEqual({ allowUserAuthorizationPaths: false });
    expect(onConfirm.mock.calls[0].length).toBe(2);
  });

  it('无 scope（仅其他 scope）不显示；有字段时仍只传一个参数', async () => {
    await paint({
      appname: 'demo', has_wizard: true, api_scope: ['trim.app.center', 'trim.file.sharedAccess'],
      content: [{ items: [{ type: 'text', field: 'k', label: 'K', initValue: 'v' }] }],
    });
    expect(sw()).toBeNull();
    clickButton('安装');
    await flush();
    expect(onConfirm).toHaveBeenCalledTimes(1);
    expect(onConfirm.mock.calls[0].length).toBe(1);
    expect(onConfirm.mock.calls[0][1]).toBeUndefined();
    expect(onConfirm.mock.calls[0][0]).toEqual([{ key: 'k', value: 'v' }]);
  });

  it('has_wizard=true 但 content 为空且仅 scope：无 steps 也显示并确认', async () => {
    await paint({ appname: 'demo', has_wizard: true, content: [], api_scope: [USER_ACCESS_SCOPE] });
    expect(sw()).not.toBeNull();
    expect(document.body.textContent).not.toContain('上一页');
    clickButton('安装');
    await flush();
    expect(onConfirm).toHaveBeenCalledWith([], { allowUserAuthorizationPaths: true });
  });
});

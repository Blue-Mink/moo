// @vitest-environment jsdom
/** 0.6.681 old_api_scope + reset blind tests. */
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
async function paint(wizard: AppWizard | null, opts?: { mode?: 'install' | 'update'; missing?: string[] }) {
  await act(async () => {
    root!.render(
      <WizardDialog appDisplayName="演示" wizard={wizard} loading={false}
        mode={opts?.mode} missing={opts?.missing} onCancel={() => {}} onConfirm={onConfirm} />,
    );
  });
  await flush();
}
async function fresh(wizard: AppWizard | null, opts?: { mode?: 'install' | 'update'; missing?: string[] }) {
  act(() => root?.unmount());
  document.body.innerHTML = '';
  container = document.createElement('div');
  document.body.appendChild(container);
  root = createRoot(container);
  onConfirm.mockClear();
  await paint(wizard, opts);
}
const sw = () => document.querySelector('[data-testid="wizard-allow-user-auth-paths-switch"]') as HTMLElement | null;
function clickButton(label: string) {
  const hits = Array.from(document.querySelectorAll('button')).filter((b) => (b.textContent || '').trim() === label);
  if (!hits.length) throw new Error('no button ' + label);
  act(() => { (hits[hits.length - 1] as HTMLButtonElement).click(); });
}
describe('WizardDialog scope 盲点（二）', () => {
  it('install old scope combo', async () => {
    for (const old of [undefined, [], [USER_ACCESS_SCOPE], ['other']] as (string[] | undefined)[]) {
      await fresh({ appname: 'demo', has_wizard: false, api_scope: [USER_ACCESS_SCOPE], old_api_scope: old });
      expect(sw()).not.toBeNull();
    }
  });

  it('update old scope combo', async () => {
    await fresh({ appname: 'demo', has_wizard: false, api_scope: [USER_ACCESS_SCOPE], old_api_scope: [USER_ACCESS_SCOPE] }, { mode: 'update', missing: [] });
    expect(sw()).toBeNull();
    clickButton('开始升级');
    await flush();
    expect(onConfirm.mock.calls[0].length).toBe(1);
    for (const old of [undefined, [], ['other']] as (string[] | undefined)[]) {
      await fresh({ appname: 'demo', has_wizard: false, api_scope: [USER_ACCESS_SCOPE], old_api_scope: old }, { mode: 'update', missing: [] });
      expect(sw()).not.toBeNull();
      expect(sw()!.getAttribute('aria-checked')).toBe('true');
    }
  });

  it('reset on wizard/mode change', async () => {
    const scopeWizard: AppWizard = { appname: 'a', has_wizard: false, api_scope: [USER_ACCESS_SCOPE] };
    await paint(scopeWizard, { mode: 'install' });
    act(() => { sw()!.click(); });
    await flush();
    expect(sw()!.getAttribute('aria-checked')).toBe('false');
    await paint({ ...scopeWizard, appname: 'b' }, { mode: 'install' });
    expect(sw()!.getAttribute('aria-checked')).toBe('true');
    act(() => { sw()!.click(); });
    await flush();
    expect(sw()!.getAttribute('aria-checked')).toBe('false');
    await paint(scopeWizard, { mode: 'update', missing: [] });
    expect(sw()!.getAttribute('aria-checked')).toBe('true');
  });

});

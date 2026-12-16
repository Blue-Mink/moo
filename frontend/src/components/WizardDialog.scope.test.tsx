// @vitest-environment jsdom
/** 0.6.681：安装/升级向导的普通用户授权范围（api_scope）区块。 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import type { AppWizard } from '../api/client';
import { USER_ACCESS_SCOPE, wizardNeedsDialog } from '@/lib/wizardScope';

(globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

vi.mock('@/api/client', () => ({
  browseFsPaths: vi.fn(),
  mkdirFsPath: vi.fn(),
}));

const { default: WizardDialog } = await import('./WizardDialog');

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

const flush = async () => {
  await act(async () => { await new Promise((r) => setTimeout(r, 0)); });
};

async function renderDialog(
  wizard: AppWizard,
  opts?: { mode?: 'install' | 'update'; missing?: string[] },
) {
  const onConfirm = vi.fn();
  await act(async () => {
    root!.render(
      <WizardDialog
        appDisplayName="演示"
        wizard={wizard}
        loading={false}
        mode={opts?.mode}
        missing={opts?.missing}
        onCancel={() => {}}
        onConfirm={onConfirm}
      />,
    );
  });
  await flush();
  return { onConfirm };
}

const switchEl = () =>
  document.querySelector('[data-testid="wizard-allow-user-auth-paths-switch"]') as HTMLElement | null;
function clickButton(label: string) {
  const hits = Array.from(document.querySelectorAll('button'))
    .filter((b) => (b.textContent || '').trim() === label);
  if (!hits.length) throw new Error(`未找到按钮: ${label}`);
  act(() => { (hits[hits.length - 1] as HTMLButtonElement).click(); });
}

describe('WizardDialog · api_scope 普通用户文件授权', () => {
  it('安装：只有 api_scope（无 steps）也显示开关，默认开启并传 true', async () => {
    const { onConfirm } = await renderDialog({
      appname: 'demo',
      has_wizard: false,
      api_scope: [USER_ACCESS_SCOPE],
    });
    expect(switchEl()).not.toBeNull();
    expect(switchEl()!.getAttribute('aria-checked')).toBe('true');
    expect(document.body.textContent).toContain('允许普通用户授权应用访问其文件和文件夹');
    clickButton('安装');
    await flush();
    expect(onConfirm).toHaveBeenCalledWith([], { allowUserAuthorizationPaths: true });
  });

  it('关闭开关后确认传 false', async () => {
    const { onConfirm } = await renderDialog({
      appname: 'demo',
      has_wizard: false,
      content: [{ stepTitle: '设置', items: [] }],
      api_scope: ['trim.file.userAccess', 'other.scope'],
    });
    act(() => { switchEl()!.click(); });
    await flush();
    expect(switchEl()!.getAttribute('aria-checked')).toBe('false');
    clickButton('安装');
    await flush();
    expect(onConfirm).toHaveBeenCalledWith([], { allowUserAuthorizationPaths: false });
  });

  it('无 api_scope 时不显示开关，onConfirm 只传一个参数', async () => {
    const { onConfirm } = await renderDialog({
      appname: 'demo',
      has_wizard: true,
      content: [{ stepTitle: '说明', items: [{ type: 'tips', helpText: '请阅读' }] }],
    });
    expect(switchEl()).toBeNull();
    clickButton('安装');
    await flush();
    expect(onConfirm).toHaveBeenCalledTimes(1);
    expect(onConfirm.mock.calls[0].length).toBe(1);
    expect(onConfirm.mock.calls[0][0]).toEqual([]);
  });

  it('升级：新增 scope 才显示，且旧 scope 已有时不显示', async () => {
    const oldScope: AppWizard = {
      appname: 'demo', has_wizard: false, api_scope: [USER_ACCESS_SCOPE],
      old_api_scope: [USER_ACCESS_SCOPE],
    };
    const r1 = await renderDialog(oldScope, { mode: 'update', missing: [] });
    expect(switchEl()).toBeNull();
    clickButton('开始升级');
    await flush();
    expect(r1.onConfirm.mock.calls[0].length).toBe(1);

    act(() => root!.unmount());
    root = createRoot(container!);
    const added: AppWizard = {
      appname: 'demo', has_wizard: false, api_scope: [USER_ACCESS_SCOPE],
      old_api_scope: [],
    };
    const r2 = await renderDialog(added, { mode: 'update', missing: [] });
    expect(switchEl()).not.toBeNull();
    expect(document.body.textContent).toContain('新版本需要确认权限设置，确认后开始升级。');
    clickButton('开始升级');
    await flush();
    expect(r2.onConfirm).toHaveBeenCalledWith([], { allowUserAuthorizationPaths: true });
  });

  it('切换向导时开关重置为默认开启', async () => {
    await renderDialog({ appname: 'a', has_wizard: false, api_scope: [USER_ACCESS_SCOPE] });
    act(() => { switchEl()!.click(); });
    await flush();
    expect(switchEl()!.getAttribute('aria-checked')).toBe('false');
    await act(async () => {
      root!.render(
        <WizardDialog
          appDisplayName="演示"
          wizard={{ appname: 'b', has_wizard: false, api_scope: [USER_ACCESS_SCOPE] }}
          loading={false}
          onCancel={() => {}}
          onConfirm={() => {}}
        />,
      );
    });
    await flush();
    expect(switchEl()!.getAttribute('aria-checked')).toBe('true');
  });

  it('wizardNeedsDialog 判定（安装含 scope；升级仅新增 scope 或原向导内容）', () => {
    expect(wizardNeedsDialog(null, 'install')).toBe(false);
    expect(wizardNeedsDialog({ appname: 'x', has_wizard: false }, 'install')).toBe(false);
    expect(wizardNeedsDialog({ appname: 'x', has_wizard: false, api_scope: [USER_ACCESS_SCOPE] }, 'install')).toBe(true);
    expect(wizardNeedsDialog({ appname: 'x', has_wizard: true, content: [{ items: [] }] }, 'install')).toBe(true);
    expect(wizardNeedsDialog({ appname: 'x', has_wizard: false, api_scope: [USER_ACCESS_SCOPE], old_api_scope: [USER_ACCESS_SCOPE] }, 'update')).toBe(false);
    expect(wizardNeedsDialog({ appname: 'x', has_wizard: false, api_scope: [USER_ACCESS_SCOPE], old_api_scope: [] }, 'update')).toBe(true);
    expect(wizardNeedsDialog({ appname: 'x', has_wizard: true, content: [{ items: [] }], old_api_scope: [USER_ACCESS_SCOPE], api_scope: [USER_ACCESS_SCOPE] }, 'update')).toBe(true);
  });
});

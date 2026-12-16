// @vitest-environment jsdom
/** 0.6.681 盲点：WizardDialog update 文案与参数个数。 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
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
function clickButton(label: string) {
  const hits = Array.from(document.querySelectorAll('button')).filter((b) => (b.textContent || '').trim() === label);
  if (!hits.length) throw new Error('no button ' + label);
  act(() => { (hits[hits.length - 1] as HTMLButtonElement).click(); });
}

describe('WizardDialog update wording 盲点', () => {
  it('无 steps 仅新增 scope：权限设置文案且传决策', async () => {
    await act(async () => {
      root!.render(
        <WizardDialog appDisplayName="演示" wizard={{ appname: 'demo', has_wizard: false, api_scope: [USER_ACCESS_SCOPE], old_api_scope: [] }}
          loading={false} mode="update" missing={[]} onCancel={() => {}} onConfirm={onConfirm} />,
      );
    });
    await flush();
    expect(document.body.textContent).toContain('新版本需要确认权限设置，确认后开始升级。');
    clickButton('开始升级');
    await flush();
    expect(onConfirm).toHaveBeenLastCalledWith([], { allowUserAuthorizationPaths: true });
  });

  it('有缺项与 steps：缺项文案，无 scope 只传一参', async () => {
    await act(async () => {
      root!.render(
        <WizardDialog appDisplayName="演示" loading={false} mode="update" missing={['权限']}
          wizard={{ appname: 'demo', has_wizard: true, content: [{ items: [{ type: 'tips', helpText: '说明' }] }] }}
          onCancel={() => {}} onConfirm={onConfirm} />,
      );
    });
    await flush();
    expect(document.body.textContent).toContain('新版本需要先确认：权限');
    clickButton('开始升级');
    await flush();
    expect(onConfirm.mock.calls[0].length).toBe(1);
  });
});

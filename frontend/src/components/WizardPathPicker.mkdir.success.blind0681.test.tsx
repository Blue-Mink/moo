// @vitest-environment jsdom
/** 0.6.681 盲点：mkdir 成功后进入新目录并刷新列表。 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act } from 'react';
import {
  browseMock, mkdirMock, resetPickerMock, teardownPicker, flush,
  byTestId, setInput, clickNewDir, renderPicker,
} from './WizardPathPicker.testhelper';

vi.mock('@/api/client', async () => {
  const h = await import('./WizardPathPicker.testhelper');
  return {
    browseFsPaths: (...a: unknown[]) => h.browseMock(...a),
    mkdirFsPath: (...a: unknown[]) => h.mkdirMock(...a),
  };
});
const { WizardPathPicker } = await import('./WizardPathPicker');
beforeEach(resetPickerMock);
afterEach(teardownPicker);

async function submitName(name: string) {
  clickNewDir();
  const input = byTestId('wizard-path-mkdir-input') as HTMLInputElement;
  act(() => setInput(input, name));
  act(() => { byTestId('wizard-path-mkdir-submit')!.click(); });
  await flush();
  return input;
}

describe('WizardPathPicker 成功后刷新（盲点）', () => {
  it('成功后进入新目录并展示刷新后的子项', async () => {
    browseMock.mockImplementation(async (p: string, m: string) => {
      if (p === '/vol1') return { path: '/vol1', parent: '/', mode: m, entries: [] };
      if (p === '/vol1/newdir') return {
        path: '/vol1/newdir', parent: '/vol1', mode: m,
        entries: [{ name: 'child', path: '/vol1/newdir/child', type: 'dir' }],
      };
      return { path: p, parent: '/vol1', mode: m, entries: [] };
    });
    await renderPicker(WizardPathPicker, { initialPath: '/vol1' });
    mkdirMock.mockResolvedValueOnce({ path: '/vol1/newdir' });
    await submitName('newdir');
    await flush();
    expect(document.body.textContent).toContain('当前目录：/vol1/newdir');
    const entries = Array.from(document.querySelectorAll('[data-testid="wizard-path-entry"]')).map((e) => (e.textContent || '').trim());
    expect(entries).toContain('child');
    expect(byTestId('wizard-path-mkdir-input')).toBeNull();
    expect(browseMock).toHaveBeenCalledWith('/vol1/newdir', 'dir', undefined);
  });
});

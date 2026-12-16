// @vitest-environment jsdom
/** 0.6.681 盲点：mkdir 后刷新失败行为与重试。 */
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

describe('WizardPathPicker 刷新失败（盲点）', () => {
  it('mkdir 成功后 load 失败：显示错误且当前目录为新路径，重试后恢复列表', async () => {
    let failOnce = true;
    browseMock.mockImplementation(async (p: string, m: string) => {
      if (p === '/vol1') return { path: '/vol1', parent: '/', mode: m, entries: [] };
      if (p === '/vol1/fresh') {
        if (failOnce) { failOnce = false; throw new Error('读取目录超时'); }
        return { path: '/vol1/fresh', parent: '/vol1', mode: m, entries: [{ name: 'ok', path: '/vol1/fresh/ok', type: 'dir' }] };
      }
      return { path: p, parent: '/vol1', mode: m, entries: [] };
    });
    await renderPicker(WizardPathPicker, { initialPath: '/vol1' });
    mkdirMock.mockResolvedValueOnce({ path: '/vol1/fresh' });
    clickNewDir();
    act(() => setInput(byTestId('wizard-path-mkdir-input') as HTMLInputElement, 'fresh'));
    act(() => { byTestId('wizard-path-mkdir-submit')!.click(); });
    await flush();
    await flush();
    expect(document.body.textContent).toContain('当前目录：/vol1/fresh');
    expect(document.body.textContent).toContain('读取目录超时');
    expect(byTestId('wizard-path-mkdir-input')).toBeNull();
    expect(browseMock.mock.calls.filter((c) => c[0] === '/vol1/fresh').length).toBe(1);
    const retry = Array.from(document.querySelectorAll('button')).find((b) => (b.textContent || '').trim() === '重试');
    expect(retry).toBeTruthy();
    act(() => { retry!.click(); });
    await flush();
    expect(document.body.textContent).not.toContain('读取目录超时');
    const entries = Array.from(document.querySelectorAll('[data-testid="wizard-path-entry"]')).map((e) => (e.textContent || '').trim());
    expect(entries).toContain('ok');
    expect(browseMock.mock.calls.filter((c) => c[0] === '/vol1/fresh').length).toBe(2);
  });
});

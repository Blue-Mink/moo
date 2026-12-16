// @vitest-environment jsdom
/** 0.6.681 盲点：WizardPathPicker 409/进行中禁用/成功进入并刷新列表。 */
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

describe('WizardPathPicker 请求与状态（盲点）', () => {
  it('409 冲突展示错误、保留输入且可修改后重试', async () => {
    await renderPicker(WizardPathPicker, { initialPath: '/vol1' });
    mkdirMock.mockRejectedValueOnce(new Error('目标已存在（文件或文件夹）: /vol1/media'));
    await submitName('media');
    expect(document.body.textContent).toContain('目标已存在（文件或文件夹）: /vol1/media');
    const still = byTestId('wizard-path-mkdir-input') as HTMLInputElement;
    expect(still).not.toBeNull();
    expect(still.value).toBe('media');
    expect((byTestId('wizard-path-mkdir-submit') as HTMLButtonElement).disabled).toBe(false);
    expect(browseMock.mock.calls.some((c) => c[0] === '/vol1/media')).toBe(false);
    act(() => setInput(still, 'media2'));
    expect(document.body.textContent).not.toContain('目标已存在');
    mkdirMock.mockResolvedValueOnce({ path: '/vol1/media2' });
    act(() => { byTestId('wizard-path-mkdir-submit')!.click(); });
    await flush();
    await flush();
    expect(mkdirMock).toHaveBeenLastCalledWith('/vol1', 'media2');
    expect(byTestId('wizard-path-mkdir-input')).toBeNull();
  });

  it('in-flight 时提交/输入禁用，重复点击不重复请求', async () => {
    await renderPicker(WizardPathPicker, { initialPath: '/vol1' });
    let resolve!: (v: { path: string }) => void;
    mkdirMock.mockReturnValueOnce(new Promise((r) => { resolve = r; }));
    clickNewDir();
    const input = byTestId('wizard-path-mkdir-input') as HTMLInputElement;
    const submit = byTestId('wizard-path-mkdir-submit') as HTMLButtonElement;
    act(() => setInput(input, 'slow'));
    act(() => { submit.click(); });
    await flush();
    expect(mkdirMock).toHaveBeenCalledTimes(1);
    expect((byTestId('wizard-path-mkdir-submit') as HTMLButtonElement).disabled).toBe(true);
    expect((byTestId('wizard-path-mkdir-input') as HTMLInputElement).disabled).toBe(true);
    act(() => { (byTestId('wizard-path-mkdir-submit') as HTMLButtonElement).click(); });
    expect(mkdirMock).toHaveBeenCalledTimes(1);
    await act(async () => { resolve({ path: '/vol1/slow' }); });
    await flush();
    await flush();
    expect(mkdirMock).toHaveBeenCalledTimes(1);
    expect(byTestId('wizard-path-mkdir-input')).toBeNull();
    expect(browseMock).toHaveBeenCalledWith('/vol1/slow', 'dir', undefined);
  });

});

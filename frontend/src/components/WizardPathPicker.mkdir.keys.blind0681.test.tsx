// @vitest-environment jsdom
/** 0.6.681 盲点：取消/Escape/Enter 行为。 */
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

function open(name = '') {
  clickNewDir();
  const input = byTestId('wizard-path-mkdir-input') as HTMLInputElement;
  if (name) act(() => setInput(input, name));
  return input;
}

describe('WizardPathPicker 键盘与取消（盲点）', () => {
  it('取消/Escape 隐藏输入并清空，重新打开为新空输入', async () => {
    await renderPicker(WizardPathPicker, { initialPath: '/vol1' });
    open('abc');
    const cancel = Array.from(byTestId('wizard-path-new-dir')!.querySelectorAll('button'))
      .find((b) => (b.textContent || '').trim() === '取消') as HTMLButtonElement;
    act(() => { cancel.click(); });
    expect(byTestId('wizard-path-mkdir-input')).toBeNull();
    expect(open().value).toBe('');
    act(() => setInput(byTestId('wizard-path-mkdir-input') as HTMLInputElement, 'xyz'));
    act(() => {
      byTestId('wizard-path-mkdir-input')!.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    });
    expect(byTestId('wizard-path-mkdir-input')).toBeNull();
    expect(open().value).toBe('');
    expect(mkdirMock).not.toHaveBeenCalled();
  });

  it('Enter 非法名显示错误不发请求；合法名触发 mkdir 并进入新目录', async () => {
    await renderPicker(WizardPathPicker, { initialPath: '/vol1' });
    const input = open('a/b');
    act(() => { input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true })); });
    await flush();
    expect(document.body.textContent).toContain('文件夹名称不能包含斜杠');
    expect(mkdirMock).not.toHaveBeenCalled();
    mkdirMock.mockResolvedValueOnce({ path: '/vol1/enter' });
    act(() => setInput(input, 'enter'));
    act(() => { input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true })); });
    await flush();
    await flush();
    expect(mkdirMock).toHaveBeenCalledWith('/vol1', 'enter');
    expect(browseMock).toHaveBeenCalledWith('/vol1/enter', 'dir', undefined);
    expect(byTestId('wizard-path-mkdir-input')).toBeNull();
  });
});

// @vitest-environment jsdom
/**
 * 回归（原 BUG-0681-HIDDEN，已修复）：
 * 后端 fsMkdir 的 validateMkdirName 拒绝以 '.' 开头的隐藏目录名（400）；
 * 前端 WizardPathPicker 现已在 submitMkdir 本地拦截，不发 POST /api/fs/mkdir。
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act } from 'react';
import {
  mkdirMock, resetPickerMock, teardownPicker, flush,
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

describe('隐藏目录名前端拦截（原 BUG-0681-HIDDEN 回归）', () => {
  it('输入 .hidden 应校验失败且不发 mkdir 请求', async () => {
    await renderPicker(WizardPathPicker, { initialPath: '/vol1' });
    mkdirMock.mockResolvedValue({ path: '/vol1/.hidden' });
    clickNewDir();
    act(() => setInput(byTestId('wizard-path-mkdir-input') as HTMLInputElement, '.hidden'));
    act(() => { byTestId('wizard-path-mkdir-submit')!.click(); });
    await flush();
    await flush();
    expect(mkdirMock).not.toHaveBeenCalled();
  });
});

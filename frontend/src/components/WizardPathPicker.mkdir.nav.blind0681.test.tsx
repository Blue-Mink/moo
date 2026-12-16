// @vitest-environment jsdom
/** 0.6.681 盲点：新建入口显示条件（根/卷根/文件模式/导航后）。 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act } from 'react';
import {
  browseMock, resetPickerMock, teardownPicker, flush,
  byTestId, renderPicker,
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

function clickText(label: string) {
  const btn = Array.from(document.querySelectorAll('button')).find((b) => (b.textContent || '').trim() === label);
  if (!btn) throw new Error('no button ' + label);
  act(() => { btn.click(); });
}

describe('WizardPathPicker 入口显示条件（盲点）', () => {
  it('根目录 / 不显示，进入 /vol1 显示，回到根隐藏', async () => {
    await renderPicker(WizardPathPicker, { initialPath: '/' });
    expect(byTestId('wizard-path-new-dir')).toBeNull();
    const vol1 = Array.from(document.querySelectorAll('[data-testid="wizard-path-entry"]'))
      .find((e) => (e.textContent || '').trim() === 'vol1') as HTMLButtonElement;
    act(() => { vol1.click(); });
    await flush();
    expect(document.body.textContent).toContain('当前目录：/vol1');
    expect(byTestId('wizard-path-new-dir')).not.toBeNull();
    clickText('根目录');
    await flush();
    expect(document.body.textContent).toContain('当前目录：/');
    expect(byTestId('wizard-path-new-dir')).toBeNull();
  });

  it('文件模式不显示新建入口且向 browse 传 accept', async () => {
    await renderPicker(WizardPathPicker, { initialPath: '/vol1/demo.txt', mode: 'file', accept: '.json,.yaml' });
    expect(byTestId('wizard-path-new-dir')).toBeNull();
    expect(browseMock).toHaveBeenCalledWith('/vol1', 'file', '.json,.yaml');
  });
});

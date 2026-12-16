// @vitest-environment jsdom
/** 0.6.681 盲点：WizardPathPicker 新建文件夹名称校验与 trim。 */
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

describe('WizardPathPicker 新建校验（盲点）', () => {
  it('空白/含斜杠/./.. 校验失败不发请求并保留输入；首尾空白 trim 后提交', async () => {
    await renderPicker(WizardPathPicker, { initialPath: '/vol1' });
    clickNewDir();
    const cases: [string, string][] = [
      ['   ', '请输入文件夹名称'],
      ['a/b', '文件夹名称不能包含斜杠'],
      ['a\\b', '文件夹名称不能包含斜杠'],
      ['.', '文件夹名称不能为 . 或 ..'],
      ['..', '文件夹名称不能为 . 或 ..'],
    ];
    for (const [name, msg] of cases) {
      const input = byTestId('wizard-path-mkdir-input') as HTMLInputElement;
      actSet(input, name);
      act(() => { byTestId('wizard-path-mkdir-submit')!.click(); });
      await flush();
      expect(document.body.textContent).toContain(msg);
      expect(mkdirMock).not.toHaveBeenCalled();
      expect(byTestId('wizard-path-mkdir-input')).not.toBeNull();
      expect(input.getAttribute('aria-invalid')).toBe('true');
    }
    actSet(byTestId('wizard-path-mkdir-input') as HTMLInputElement, 'ok');
    expect(document.body.textContent).not.toContain('请输入文件夹名称');
    mkdirMock.mockResolvedValueOnce({ path: '/vol1/alpha' });
    actSet(byTestId('wizard-path-mkdir-input') as HTMLInputElement, '  alpha  ');
    act(() => { byTestId('wizard-path-mkdir-submit')!.click(); });
    await flush();
    await flush();
    expect(mkdirMock).toHaveBeenCalledWith('/vol1', 'alpha');
    expect(browseMock).toHaveBeenCalledWith('/vol1/alpha', 'dir', undefined);
  });

  it('隐藏目录/超长/控制字符与后端规则对齐，不发 mkdir 请求', async () => {
    await renderPicker(WizardPathPicker, { initialPath: '/vol1' });
    clickNewDir();
    const cases: [string, string][] = [
      ['.hidden', '隐藏目录'],
      ['.', '不能为 . 或 ..'],
      ['..', '不能为 . 或 ..'],
      ['a'.repeat(129), '文件夹名称过长'],
      ['\u6c49'.repeat(86), '文件夹名称过长'],
      ['bad\u0001name', '控制字符'],
      ['bad\u007fname', '控制字符'],
    ];
    for (const [name, msg] of cases) {
      actSet(byTestId('wizard-path-mkdir-input') as HTMLInputElement, name);
      act(() => { byTestId('wizard-path-mkdir-submit')!.click(); });
      await flush();
      expect(document.body.textContent).toContain(msg);
      expect(mkdirMock).not.toHaveBeenCalled();
    }
    // 128 个 ASCII 字符在上限内，允许通过前端校验（边界校验）。
    actSet(byTestId('wizard-path-mkdir-input') as HTMLInputElement, 'a'.repeat(128));
    mkdirMock.mockResolvedValueOnce({ path: '/vol1/' + 'a'.repeat(128) });
    act(() => { byTestId('wizard-path-mkdir-submit')!.click(); });
    await flush();
    await flush();
    expect(mkdirMock).toHaveBeenCalledTimes(1);
    expect(mkdirMock).toHaveBeenCalledWith('/vol1', 'a'.repeat(128));
  });
});

function actSet(input: HTMLInputElement, value: string) {
  act(() => setInput(input, value));
}

// @vitest-environment jsdom
/** 0.6.681：WizardPathPicker 目录模式内联「新建文件夹」。 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';

(globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const browseFsPathsMock = vi.fn();
const mkdirFsPathMock = vi.fn();
vi.mock('@/api/client', () => ({
  browseFsPaths: (...args: unknown[]) => browseFsPathsMock(...args),
  mkdirFsPath: (...args: unknown[]) => mkdirFsPathMock(...args),
}));

const { WizardPathPicker } = await import('./WizardPathPicker');

let container: HTMLDivElement | null = null;
let root: Root | null = null;

beforeEach(() => {
  browseFsPathsMock.mockReset();
  mkdirFsPathMock.mockReset();
  browseFsPathsMock.mockImplementation(async (p: string, m: string) => {
    if (p === '/') return { path: '/', parent: '', mode: m, entries: [{ name: 'vol1', path: '/vol1', type: 'dir' }] };
    if (p === '/vol1') {
      return {
        path: '/vol1', parent: '/', mode: m,
        entries: [{ name: 'media', path: '/vol1/media', type: 'dir' }],
      };
    }
    if (p === '/vol1/新目录') return { path: '/vol1/新目录', parent: '/vol1', mode: m, entries: [] };
    return { path: p, parent: '', mode: m, entries: [] };
  });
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
const byTestId = (id: string) => document.querySelector(`[data-testid="${id}"]`) as HTMLElement | null;

async function renderPicker(opts?: { mode?: 'dir' | 'file'; initialPath?: string }) {
  const onSelect = vi.fn();
  const onClose = vi.fn();
  await act(async () => {
    root!.render(
      <WizardPathPicker
        open
        mode={opts?.mode ?? 'dir'}
        initialPath={opts?.initialPath ?? '/vol1'}
        onSelect={onSelect}
        onClose={onClose}
      />,
    );
  });
  await flush();
  return { onSelect, onClose };
}

function setInput(el: HTMLInputElement, value: string) {
  const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
  setter.call(el, value);
  el.dispatchEvent(new Event('input', { bubbles: true }));
}

function clickNewDir() {
  const btn = Array.from(byTestId('wizard-path-new-dir')!.querySelectorAll('button'))
    .find((b) => (b.textContent || '').trim() === '新建文件夹');
  if (!btn) throw new Error('未找到新建文件夹按钮');
  act(() => { btn.click(); });
}

describe('WizardPathPicker · 新建文件夹', () => {
  it('根目录不显示入口；子目录点击后内联输入，校验通过后创建并进入新目录', async () => {
    await renderPicker({ initialPath: '/' });
    expect(byTestId('wizard-path-new-dir')).toBeNull();

    act(() => root!.unmount());
    root = createRoot(container!);
    await renderPicker({ initialPath: '/vol1' });
    expect(byTestId('wizard-path-new-dir')).not.toBeNull();
    clickNewDir();
    const input = byTestId('wizard-path-mkdir-input') as HTMLInputElement;
    expect(input).not.toBeNull();

    // 空名
    act(() => { byTestId('wizard-path-mkdir-submit')!.click(); });
    await flush();
    expect(document.body.textContent).toContain('请输入文件夹名称');
    expect(mkdirFsPathMock).not.toHaveBeenCalled();
    // 含斜杠
    act(() => setInput(input, 'a/b'));
    act(() => { byTestId('wizard-path-mkdir-submit')!.click(); });
    await flush();
    expect(document.body.textContent).toContain('文件夹名称不能包含斜杠');
    expect(mkdirFsPathMock).not.toHaveBeenCalled();
    // ..
    act(() => setInput(input, '..'));
    act(() => { byTestId('wizard-path-mkdir-submit')!.click(); });
    await flush();
    expect(document.body.textContent).toContain('文件夹名称不能为 . 或 ..');
    expect(mkdirFsPathMock).not.toHaveBeenCalled();

    mkdirFsPathMock.mockResolvedValueOnce({ path: '/vol1/新目录' });
    act(() => setInput(input, '新目录'));
    act(() => { byTestId('wizard-path-mkdir-submit')!.click(); });
    await flush();
    await flush();
    expect(mkdirFsPathMock).toHaveBeenCalledWith('/vol1', '新目录');
    expect(browseFsPathsMock).toHaveBeenCalledWith('/vol1/新目录', 'dir', undefined);
    expect(document.body.textContent).toContain('当前目录：/vol1/新目录');
    expect(byTestId('wizard-path-mkdir-input')).toBeNull();
  });

  it('创建失败展示错误且不关闭输入，不进入新目录', async () => {
    await renderPicker({ initialPath: '/vol1' });
    clickNewDir();
    const input = byTestId('wizard-path-mkdir-input') as HTMLInputElement;
    mkdirFsPathMock.mockRejectedValueOnce(new Error('同名文件夹已存在'));
    act(() => setInput(input, 'media'));
    act(() => { byTestId('wizard-path-mkdir-submit')!.click(); });
    await flush();
    expect(document.body.textContent).toContain('同名文件夹已存在');
    expect(byTestId('wizard-path-mkdir-input')).not.toBeNull();
    expect(browseFsPathsMock.mock.calls.some((c) => c[0] === '/vol1/media')).toBe(false);
  });

  it('文件模式不提供新建文件夹入口', async () => {
    await renderPicker({ initialPath: '/vol1', mode: 'file' });
    expect(byTestId('wizard-path-new-dir')).toBeNull();
  });
});

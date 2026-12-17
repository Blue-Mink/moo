// @vitest-environment jsdom
/** 0.6.684：WizardPathPicker.load 序号守卫（乱序响应/旧请求不得覆盖新状态与 loading）。 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';

(globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const browseFsPathsMock = vi.fn();
vi.mock('@/api/client', () => ({
  browseFsPaths: (...args: unknown[]) => browseFsPathsMock(...args),
  mkdirFsPath: vi.fn(),
}));

const { WizardPathPicker } = await import('./WizardPathPicker');

let container: HTMLDivElement | null = null;
let root: Root | null = null;
const flush = () => act(async () => { await new Promise((r) => setTimeout(r, 0)); });

function deferred<T>() {
  let resolve!: (v: T) => void;
  let reject!: (e: unknown) => void;
  const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej; });
  return { promise, resolve, reject };
}

async function renderPicker(open: boolean, initialPath: string) {
  await act(async () => {
    root!.render(
      <WizardPathPicker open={open} mode="dir" initialPath={initialPath} onSelect={() => {}} onClose={() => {}} />,
    );
  });
  await flush();
}

beforeEach(() => {
  browseFsPathsMock.mockReset();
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

describe('WizardPathPicker · 乱序响应守卫（0.6.684）', () => {
  it('旧慢请求晚回不覆盖新请求：/a 挂起 → 重开 /b 先返回 → 迟到的 /a 被丢弃', async () => {
    const a = deferred<Record<string, unknown>>();
    const calls: string[] = [];
    browseFsPathsMock.mockImplementation((p: string) => {
      calls.push(p);
      if (p === '/a') return a.promise;
      return Promise.resolve({
        path: p, parent: '/', mode: 'dir',
        entries: [{ name: 'bDir', path: `${p}/bDir`, type: 'dir' }],
      });
    });
    await renderPicker(true, '/a');
    expect(calls).toEqual(['/a']);
    await renderPicker(false, '/a');
    await renderPicker(true, '/b');
    expect(calls).toEqual(['/a', '/b']);
    expect(document.body.textContent).toContain('当前目录：/b');
    expect(document.body.textContent).toContain('bDir');

    await act(async () => {
      a.resolve({ path: '/a', parent: '/', mode: 'dir', entries: [{ name: 'oldDir', path: '/a/oldDir', type: 'dir' }] });
    });
    await flush();
    expect(document.body.textContent).toContain('当前目录：/b');
    expect(document.body.textContent).toContain('bDir');
    expect(document.body.textContent).not.toContain('当前目录：/a');
    expect(document.body.textContent).not.toContain('oldDir');
  });

  it('旧请求迟到 reject 不覆盖新请求 loading/状态：不显示旧错误，/b 返回后正常展示', async () => {
    const a = deferred<Record<string, unknown>>();
    const b = deferred<Record<string, unknown>>();
    browseFsPathsMock.mockImplementation((p: string) => (p === '/a' ? a.promise : b.promise));
    await renderPicker(true, '/a');
    await renderPicker(false, '/a');
    await renderPicker(true, '/b');
    expect(document.body.textContent).toContain('加载中');
    await act(async () => { a.reject(new Error('旧目录读取失败')); });
    await flush();
    expect(document.body.textContent).toContain('加载中');
    expect(document.body.textContent).not.toContain('旧目录读取失败');
    await act(async () => {
      b.resolve({ path: '/b', parent: '/', mode: 'dir', entries: [{ name: 'newDir', path: '/b/newDir', type: 'dir' }] });
    });
    await flush();
    expect(document.body.textContent).toContain('当前目录：/b');
    expect(document.body.textContent).toContain('newDir');
    expect(document.body.textContent).not.toContain('加载中');
  });
});

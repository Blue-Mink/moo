import { createRoot, type Root } from 'react-dom/client';
import type { ComponentType } from 'react';
import { act } from 'react';
import { vi } from 'vitest';

(globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
export const browseMock = vi.fn();
export const mkdirMock = vi.fn();
export const flush = async () => { await act(async () => { await new Promise((r) => setTimeout(r, 0)); }); };
let container: HTMLDivElement | null = null;
let root: Root | null = null;
export function resetPickerMock() {
  browseMock.mockReset();
  mkdirMock.mockReset();
  browseMock.mockImplementation(async (p: string, m: string) => {
    if (p === '/') return { path: '/', parent: '', mode: m, entries: [{ name: 'vol1', path: '/vol1', type: 'dir' }] };
    if (p === '/vol1') return { path: '/vol1', parent: '/', mode: m, entries: [{ name: 'media', path: '/vol1/media', type: 'dir' }] };
    return { path: p, parent: '/vol1', mode: m, entries: [] };
  });
  document.body.innerHTML = '';
  container = document.createElement('div');
  document.body.appendChild(container);
  root = createRoot(container);
}
export function teardownPicker() {
  act(() => root?.unmount());
  container?.remove();
  document.body.innerHTML = '';
  container = null;
  root = null;
}
export const byTestId = (id: string) => document.querySelector(`[data-testid="${id}"]`) as HTMLElement | null;
export function setInput(el: HTMLInputElement, value: string) {
  const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
  setter.call(el, value);
  el.dispatchEvent(new Event('input', { bubbles: true }));
}
export function clickNewDir() {
  const btn = Array.from(byTestId('wizard-path-new-dir')!.querySelectorAll('button'))
    .find((b) => (b.textContent || '').trim() === '新建文件夹');
  if (!btn) throw new Error('no new dir btn');
  act(() => { btn.click(); });
}
export async function renderPicker(Comp: ComponentType<any>, opts?: { mode?: 'dir' | 'file'; initialPath?: string; accept?: string }) {
  const onSelect = vi.fn();
  const onClose = vi.fn();
  await act(async () => {
    root!.render(<Comp open mode={opts?.mode ?? 'dir'} initialPath={opts?.initialPath ?? '/vol1'}
      accept={opts?.accept} onSelect={onSelect} onClose={onClose} />);
  });
  await flush();
  return { onSelect, onClose };
}

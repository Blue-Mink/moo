// @vitest-environment jsdom
/** 本地 FPK 安装弹窗全流程：预检中 → 可信直接装 / 未签名确认门 → 进度与错误 → 关闭。 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import type { FpkSignatureInfo, UpdateProgress } from '../api/client';

(globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  checkFpkSignature: vi.fn(),
  installFpkDownload: vi.fn(),
  installFpkPath: vi.fn(),
}));
vi.mock('../api/client', () => mocks);
const { default: LocalFpkInstall } = await import('./LocalFpkInstall');

let container: HTMLDivElement | null = null;
let root: Root | null = null;
const flush = async () => { await act(async () => { await new Promise((r) => setTimeout(r, 0)); }); };
const settle = async () => { await flush(); await flush(); };
const text = () => document.body.textContent || '';
const findBtn = (label: string) =>
  Array.from(document.body.querySelectorAll('button')).find((b) => (b.textContent || '').trim() === label);

beforeEach(() => {
  mocks.checkFpkSignature.mockReset();
  mocks.installFpkDownload.mockReset();
  mocks.installFpkPath.mockReset();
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

function renderTarget(target: { path?: string; name: string }) {
  const onClose = vi.fn();
  act(() => { root!.render(<LocalFpkInstall target={target} onClose={onClose} />); });
  return onClose;
}
const pendingHandle = () => ({ promise: new Promise<void>(() => {}), cancel: vi.fn() });

describe('LocalFpkInstall 流程', () => {
  it('预检中先提示读取签名；可信签名不打断，直接安装并展示进度/完成', async () => {
    let resolveCheck!: (v: FpkSignatureInfo) => void;
    mocks.checkFpkSignature.mockReturnValue(new Promise<FpkSignatureInfo>((r) => { resolveCheck = r; }));
    let cb: ((ev: UpdateProgress) => void) | undefined;
    mocks.installFpkPath.mockImplementation((_p: string, onEvent: (ev: UpdateProgress) => void) => {
      cb = onEvent;
      return pendingHandle();
    });
    const onClose = renderTarget({ path: '/vol1/demo.fpk', name: 'demo.fpk' });
    await flush();
    expect(text()).toContain('正在校验安装包');
    expect(text()).toContain('正在读取安装包签名信息');
    expect(mocks.installFpkPath).not.toHaveBeenCalled();

    await act(async () => { resolveCheck({ ok: true, status: 'valid', requires_confirmation: false }); });
    await settle();
    expect(mocks.checkFpkSignature).toHaveBeenCalledWith({ path: '/vol1/demo.fpk' });
    expect(mocks.installFpkPath).toHaveBeenCalledTimes(1);
    expect((mocks.installFpkPath.mock.calls[0] as unknown[])[0]).toBe('/vol1/demo.fpk');
    expect(text()).toContain('正在安装本地 FPK');
    expect(cb).toBeTruthy();

    act(() => { cb!({ step: 'progress', progress: 42, message: '正在解压' }); });
    expect(text()).toContain('正在解压');
    expect(document.querySelector('[style*="42%"]')).not.toBeNull();

    act(() => { cb!({ step: 'done', message: '完成' }); });
    expect(text()).toContain('安装完成');
    act(() => { findBtn('关闭')!.click(); });
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('未签名必须走确认门：取消不装，「仍要安装」才启动安装', async () => {
    mocks.checkFpkSignature.mockResolvedValue({
      ok: true, status: 'unsigned', requires_confirmation: true, app_name: 'Demo', version: '1.0',
    });
    mocks.installFpkPath.mockReturnValue(pendingHandle());
    const onClose = renderTarget({ path: '/vol1/u.fpk', name: 'u.fpk' });
    await settle();
    expect(mocks.installFpkPath).not.toHaveBeenCalled();
    expect(text()).toContain('安装本地 FPK');
    expect(text()).toContain('未带飞牛可信签名');
    expect(text()).toContain('Demo 1.0');
    expect(text()).toContain('自行承担风险');
    expect(findBtn('取消')).toBeTruthy();

    act(() => { findBtn('取消')!.click(); });
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(mocks.installFpkPath).not.toHaveBeenCalled();

    act(() => { findBtn('仍要安装')!.click(); });
    await settle();
    expect(mocks.installFpkPath).toHaveBeenCalledTimes(1);
    expect(text()).toContain('正在安装本地 FPK');
  });

  it('安装事件 error → 显示失败与原因并给关闭按钮', async () => {
    mocks.checkFpkSignature.mockResolvedValue({ ok: true, status: 'valid', requires_confirmation: false });
    let cb: ((ev: UpdateProgress) => void) | undefined;
    mocks.installFpkPath.mockImplementation((_p: string, onEvent: (ev: UpdateProgress) => void) => {
      cb = onEvent;
      return pendingHandle();
    });
    renderTarget({ path: '/vol1/e.fpk', name: 'e.fpk' });
    await settle();
    act(() => { cb!({ step: 'error', error: '磁盘空间不足' }); });
    expect(text()).toContain('安装失败');
    expect(text()).toContain('磁盘空间不足');
    expect(findBtn('关闭')).toBeTruthy();
  });

  it('只给应用名时走 installFpkDownload（缓存/下载目录 FPK）', async () => {
    mocks.checkFpkSignature.mockResolvedValue({ ok: true, status: 'valid', requires_confirmation: false });
    mocks.installFpkDownload.mockReturnValue(pendingHandle());
    renderTarget({ name: 'cached.fpk' });
    await settle();
    expect(mocks.checkFpkSignature).toHaveBeenCalledWith({ name: 'cached.fpk' });
    expect(mocks.installFpkDownload).toHaveBeenCalledTimes(1);
    expect((mocks.installFpkDownload.mock.calls[0] as unknown[])[0]).toBe('cached.fpk');
    expect(mocks.installFpkPath).not.toHaveBeenCalled();
  });
});
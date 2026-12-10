/**
 * 0.6.651：本地 FPK 安装前的签名预检（对齐 FnDepot 的确认口径）。
 * 用户实报：双击 .fpk 安装没有任何签名提示。
 */
import { describe, expect, it } from 'vitest';
(globalThis as unknown as { window: unknown }).window = {
  fetch: () => Promise.reject(new Error('unit test: no network')),
  matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
};

const { fpkSignatureView } = await import('./LocalFpkInstall');

describe('本地 FPK 签名预检（0.6.651）', () => {
  it('未签名 → 必须确认，文案说明可信签名缺失', () => {
    const v = fpkSignatureView({ ok: true, status: 'unsigned', reason: 'signature_missing', requires_confirmation: true });
    expect(v.needsConfirm).toBe(true);
    expect(v.label).toContain('未带飞牛可信签名');
    expect(v.risk).toContain('缺少飞牛可信签名');
  });

  it('签名校验未通过 → 必须确认，提示可能被篡改', () => {
    const v = fpkSignatureView({ ok: true, status: 'invalid', requires_confirmation: true });
    expect(v.needsConfirm).toBe(true);
    expect(v.label).toContain('签名校验未通过');
    expect(v.risk).toContain('可能已损坏或被篡改');
  });

  it('签名通过 → 不再打断安装', () => {
    const v = fpkSignatureView({ ok: true, status: 'valid', requires_confirmation: false });
    expect(v.needsConfirm).toBe(false);
    expect(v.label).toContain('校验通过');
  });

  it('预检失败 → 按「无法校验」要求确认', () => {
    const v = fpkSignatureView({ ok: false, error: 'boom' });
    expect(v.needsConfirm).toBe(true);
    expect(v.label).toBe('无法校验签名');
    expect(v.risk).toContain('当前无法校验');
  });

});

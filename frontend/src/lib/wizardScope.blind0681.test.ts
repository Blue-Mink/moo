import { describe, expect, it } from 'vitest';
import type { AppWizard } from '../api/client';
import { USER_ACCESS_SCOPE, wizardNeedsDialog } from './wizardScope';

const w = (patch: Partial<AppWizard> = {}): AppWizard => ({
  appname: 'demo',
  has_wizard: false,
  ...patch,
});

describe('wizardScope · 全矩阵盲点（0.6.681）', () => {
  it('常量值固定为 trim.file.userAccess', () => {
    expect(USER_ACCESS_SCOPE).toBe('trim.file.userAccess');
  });

  it('wizardNeedsDialog install：无向导/空内容/混合 scope/旧 scope 组合', () => {
    expect(wizardNeedsDialog(null, 'install')).toBe(false);
    expect(wizardNeedsDialog(undefined, 'install')).toBe(false);
    expect(wizardNeedsDialog(w(), 'install')).toBe(false);
    expect(wizardNeedsDialog(w())).toBe(false); // 默认 mode = install
    expect(wizardNeedsDialog(w({ has_wizard: true }), 'install')).toBe(false);
    expect(wizardNeedsDialog(w({ has_wizard: true, content: [] }), 'install')).toBe(false);
    expect(wizardNeedsDialog(w({ has_wizard: true, content: [{ items: [] }] }), 'install')).toBe(true);
    // has_wizard=false 即使 content 有内容也不算有向导内容
    expect(wizardNeedsDialog(w({ has_wizard: false, content: [{ items: [] }] }), 'install')).toBe(false);
    expect(wizardNeedsDialog(w({ api_scope: [] }), 'install')).toBe(false);
    expect(wizardNeedsDialog(w({ api_scope: ['trim.app.center'] }), 'install')).toBe(false);
    expect(wizardNeedsDialog(w({ api_scope: ['trim.app.center', USER_ACCESS_SCOPE] }), 'install')).toBe(true);
    expect(wizardNeedsDialog(w({ api_scope: [USER_ACCESS_SCOPE], old_api_scope: [USER_ACCESS_SCOPE] }), 'install')).toBe(true);
    expect(wizardNeedsDialog(w({ api_scope: [], old_api_scope: [USER_ACCESS_SCOPE] }), 'install')).toBe(false);
    expect(wizardNeedsDialog(w({ has_wizard: true, content: [], api_scope: [] }), 'install')).toBe(false);
    expect(wizardNeedsDialog(w({ has_wizard: true, content: [{ items: [] }], api_scope: [] }), 'install')).toBe(true);
  });

  it('wizardNeedsDialog update：仅新增 scope 或原向导存在才需要', () => {
    expect(wizardNeedsDialog(null, 'update')).toBe(false);
    expect(wizardNeedsDialog(w(), 'update')).toBe(false);
    expect(wizardNeedsDialog(w({ api_scope: [USER_ACCESS_SCOPE], old_api_scope: undefined }), 'update')).toBe(true);
    expect(wizardNeedsDialog(w({ api_scope: [USER_ACCESS_SCOPE], old_api_scope: [] }), 'update')).toBe(true);
    expect(wizardNeedsDialog(w({ api_scope: [USER_ACCESS_SCOPE], old_api_scope: ['other.scope'] }), 'update')).toBe(true);
    expect(wizardNeedsDialog(w({ api_scope: [USER_ACCESS_SCOPE], old_api_scope: [USER_ACCESS_SCOPE] }), 'update')).toBe(false);
    expect(wizardNeedsDialog(w({ api_scope: ['a', USER_ACCESS_SCOPE], old_api_scope: ['a', USER_ACCESS_SCOPE] }), 'update')).toBe(false);
    expect(wizardNeedsDialog(w({ api_scope: ['trim.app.center'], old_api_scope: [] }), 'update')).toBe(false);
    expect(wizardNeedsDialog(w({ api_scope: [], old_api_scope: [USER_ACCESS_SCOPE] }), 'update')).toBe(false);
    // 旧已有 scope 但原向导仍有内容 → 仍需弹窗
    expect(wizardNeedsDialog(w({ has_wizard: true, content: [{ items: [] }], api_scope: [USER_ACCESS_SCOPE], old_api_scope: [USER_ACCESS_SCOPE] }), 'update')).toBe(true);
    expect(wizardNeedsDialog(w({ has_wizard: true, content: [], api_scope: [USER_ACCESS_SCOPE], old_api_scope: [USER_ACCESS_SCOPE] }), 'update')).toBe(false);
    expect(wizardNeedsDialog(w({ has_wizard: true, content: [{ items: [] }], api_scope: [] }), 'update')).toBe(true);
  });

});

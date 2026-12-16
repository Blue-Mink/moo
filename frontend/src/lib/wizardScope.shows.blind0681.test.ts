import { describe, expect, it } from 'vitest';
import type { AppWizard } from '../api/client';
import { USER_ACCESS_SCOPE, wizardShowsUserAccess } from './wizardScope';

const w = (patch: Partial<AppWizard> = {}): AppWizard => ({
  appname: 'demo',
  has_wizard: false,
  ...patch,
});

describe('wizardShowsUserAccess · 盲点组合（0.6.681）', () => {
  it('安装/升级与旧 scope 组合', () => {
    expect(wizardShowsUserAccess(null, 'install')).toBe(false);
    expect(wizardShowsUserAccess(undefined, 'update')).toBe(false);
    expect(wizardShowsUserAccess(w(), 'install')).toBe(false);
    expect(wizardShowsUserAccess(w({ api_scope: ['a'] }), 'install')).toBe(false);
    expect(wizardShowsUserAccess(w({ api_scope: [USER_ACCESS_SCOPE] }), 'install')).toBe(true);
    expect(wizardShowsUserAccess(w({ api_scope: ['a', USER_ACCESS_SCOPE] }))).toBe(true);
    expect(wizardShowsUserAccess(w({ api_scope: [USER_ACCESS_SCOPE], old_api_scope: [USER_ACCESS_SCOPE] }), 'install')).toBe(true);
    expect(wizardShowsUserAccess(w({ api_scope: [USER_ACCESS_SCOPE], old_api_scope: [] }), 'update')).toBe(true);
    expect(wizardShowsUserAccess(w({ api_scope: [USER_ACCESS_SCOPE], old_api_scope: undefined }), 'update')).toBe(true);
    expect(wizardShowsUserAccess(w({ api_scope: [USER_ACCESS_SCOPE], old_api_scope: ['a'] }), 'update')).toBe(true);
    expect(wizardShowsUserAccess(w({ api_scope: ['a', USER_ACCESS_SCOPE], old_api_scope: [USER_ACCESS_SCOPE] }), 'update')).toBe(false);
    expect(wizardShowsUserAccess(w({ api_scope: ['a'], old_api_scope: [USER_ACCESS_SCOPE] }), 'update')).toBe(false);
    expect(wizardShowsUserAccess(w({ api_scope: [USER_ACCESS_SCOPE], old_api_scope: [USER_ACCESS_SCOPE] }), 'update')).toBe(false);
  });
});

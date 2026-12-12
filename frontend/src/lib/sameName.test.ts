import { describe, it, expect } from 'vitest';
import { sameNameInstalledElsewhere } from './sameName';
import type { AppInfo, SameNameEntry } from '../api/client';

// 0.6.659：详情页「已装他源」判定（只读展示，不改任何安装通道）。
const app = (over: Partial<AppInfo> = {}): AppInfo =>
  ({
    key: 'magpie@fnos-official',
    appname: 'magpie',
    display_name: 'magpie',
    installed: false,
    installed_version: '',
    latest_version: '0.1.4409',
    has_update: false,
    ...over,
  }) as AppInfo;

const entry = (over: Partial<SameNameEntry> = {}): SameNameEntry => ({
  key: 'magpie@fnos-store',
  source: 'fnos-store',
  installed: false,
  is_rep: false,
  ...over,
});

describe('sameNameInstalledElsewhere', () => {
  it('命中：同名组里有已装的他源卡 → 返回该条（带 version）', () => {
    const a = app({
      same_name: [entry({ key: 'magpie@fnos-official', is_rep: true }), entry({ installed: true, version: '1.1.30' })],
    });
    const hit = sameNameInstalledElsewhere(a);
    expect(hit?.key).toBe('magpie@fnos-store');
    expect(hit?.version).toBe('1.1.30');
  });

  it('不命中：组里没有已装卡 → null', () => {
    const a = app({ same_name: [entry({ key: 'magpie@fnos-official', is_rep: true }), entry()] });
    expect(sameNameInstalledElsewhere(a)).toBeNull();
    expect(sameNameInstalledElsewhere(app())).toBeNull();
    expect(sameNameInstalledElsewhere(null)).toBeNull();
  });

  it('排除自身：本卡自己的代表条目不算「已装他源」', () => {
    const a = app({ same_name: [entry({ key: 'magpie@fnos-official', installed: true, is_rep: true, version: '0.1.4409' })] });
    expect(sameNameInstalledElsewhere(a)).toBeNull();
  });

  it('兼容 same_name_ci：大小写变体组里的已装卡同样命中', () => {
    const a = app({ same_name_ci: [entry({ key: 'Magpie@src', case_variant: true, installed: true, version: '2.0.0' })] });
    expect(sameNameInstalledElsewhere(a)?.key).toBe('Magpie@src');
  });
});

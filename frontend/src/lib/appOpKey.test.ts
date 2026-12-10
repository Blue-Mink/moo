import { describe, it, expect } from 'vitest';
import { appOpKey, opForApp, busyOpForApp, keyHasAppname } from './appOpKey';
import type { AppOperation } from '@/api/client';

const a = { key: 'shuangji66@ekko-studio', appname: 'ekko-studio' };
const b = { key: 'fnos-official@ekko-studio', appname: 'ekko-studio' };
const op = (appname: string): AppOperation => ({ step: 'installing', progress: 0, message: '', appname });

describe('appOpKey / opForApp / busyOpForApp（0.6.586 同名卡进度串台）', () => {
  it('键优先用 key', () => {
    expect(appOpKey(a)).toBe('shuangji66@ekko-studio');
    expect(appOpKey({ key: '', appname: 'x' })).toBe('x');
  });
  it('同名不同源的卡片互不命中进度', () => {
    const ops = new Map([['shuangji66@ekko-studio', op('ekko-studio')]]);
    expect(opForApp(ops, a)?.step).toBe('installing');
    expect(opForApp(ops, b)).toBeUndefined();
  });
  it('busy 判定跨源按 appname 命中（防重复提交）', () => {
    const ops = new Map([['shuangji66@ekko-studio', op('ekko-studio')]]);
    expect(busyOpForApp(ops, b)?.appname).toBe('ekko-studio');
  });
  it('键包含 appname 判定（两种拼法 + 官方裸键）', () => {
    expect(keyHasAppname('shuangji66@ekko-studio', 'ekko-studio')).toBe(true);
    expect(keyHasAppname('ekko-studio@shuangji66', 'ekko-studio')).toBe(true);
    expect(keyHasAppname('ekko-studio', 'ekko-studio')).toBe(true);
    expect(keyHasAppname('shuangji66@other', 'ekko-studio')).toBe(false);
  });
  it('空表/未定义不炸', () => {
    expect(opForApp(undefined, a)).toBeUndefined();
    expect(busyOpForApp(null, a)).toBeUndefined();
    expect(opForApp(new Map(), a)).toBeUndefined();
  });
  it('不同 appname 不误判 busy', () => {
    const ops = new Map([['other@src', op('other')]]);
    expect(busyOpForApp(ops, a)).toBeUndefined();
  });
  it('本卡有操作时 busy 返回本卡的（而非别人的）', () => {
    const ops = new Map([
      ['shuangji66@ekko-studio', op('ekko-studio')],
      ['fnos-official@ekko-studio', op('ekko-studio')],
    ]);
    expect(opForApp(ops, b)?.appname).toBe('ekko-studio');
    expect(busyOpForApp(ops, b)).toBe(ops.get('fnos-official@ekko-studio'));
  });
});

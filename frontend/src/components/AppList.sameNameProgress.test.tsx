/**
 * 0.6.586（用户实报）：dedup=all 下同名多源卡共享 appname，点其中一张安装时，
 * 另一张同名卡也会出现进度条。修复后进度只画在「发起操作的那张卡」。
 * 说明：桌面网格 AppList 走 React.lazy（SSR 只能拿到骨架），这里用行列表
 * AppRowList 验证同一处 opForApp 查询——两者改的是同一个 helper 与同一份 map。
 */
import { describe, expect, it } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';

(globalThis as unknown as { window: unknown }).window = {
  fetch: () => Promise.reject(new Error('unit test: no network')),
  matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
};

const { default: AppRowList } = await import('./AppRowList');
import type { AppInfo, AppOperation } from '../api/client';

const noop = () => {};

const mk = (key: string, source: string): AppInfo => ({
  key, appname: 'ekko-studio', display_name: 'Ekko Studio', version: '1.0.0',
  source, author: 'EKKOLearnAI', distributor: source, category: '工具',
  desc: 'same-name fixture', installed: false,
} as unknown as AppInfo);

const html = (ops: Map<string, AppOperation>) => renderToStaticMarkup(
  <AppRowList
    apps={[mk('shuangji66@ekko-studio', 'shuangji66'), mk('fnos-official@ekko-studio', '飞牛应用中心源')]}
    onInstall={noop}
    onUpdate={noop}
    onDetail={noop}
    appOperations={ops}
  />,
);

const count = (s: string, sub: string) => s.split(sub).length - 1;

describe('同名卡进度隔离（0.6.586）', () => {
  it('只有发起卡（源1）出现进度', () => {
    const ops = new Map<string, AppOperation>([['shuangji66@ekko-studio', { step: 'installing', progress: 0, message: '' }]]);
    expect(count(html(ops), '>0%<')).toBe(1);
  });
  it('只有发起卡（源2）出现进度', () => {
    const ops = new Map<string, AppOperation>([['fnos-official@ekko-studio', { step: 'installing', progress: 0, message: '' }]]);
    expect(count(html(ops), '>0%<')).toBe(1);
  });
  it('无操作时两张卡都没有进度', () => {
    expect(count(html(new Map()), '>0%<')).toBe(0);
  });
  it('下载阶段（starting）出现「取消」按钮', () => {
    const ops = new Map<string, AppOperation>([['shuangji66@ekko-studio', { id: 'op1', step: 'starting', progress: 0, message: '正在下载 Ekko Studio…' }]]);
    expect(count(html(ops), 'data-testid="cancel-download"')).toBe(1);
  });
  it('安装阶段不显示取消（平台任务不可中断）', () => {
    const ops = new Map<string, AppOperation>([['shuangji66@ekko-studio', { id: 'op1', step: 'installing', progress: 70, message: '正在安装…' }]]);
    expect(count(html(ops), 'data-testid="cancel-download"')).toBe(0);
  });
});

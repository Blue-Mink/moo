// @vitest-environment jsdom
/** 移动端底部 Dock：排序、更新角标语义（red/amber/none）、商店红点、键盘高度偏移。 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act, type ComponentProps } from 'react';
import MobileDock, { type MobileTabKey } from './MobileDock';

(globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let container: HTMLDivElement | null = null;
let root: Root | null = null;

beforeEach(() => {
  container = document.createElement('div');
  document.body.appendChild(container);
  root = createRoot(container);
});
afterEach(() => {
  act(() => root?.unmount());
  container?.remove();
  container = null;
  root = null;
});

function render(over: Partial<ComponentProps<typeof MobileDock>> = {}) {
  const onSelect = vi.fn();
  act(() => {
    root!.render(
      <MobileDock active="recommended" onSelect={onSelect} updateCount={0} {...over} />,
    );
  });
  return { onSelect };
}
const nav = () => container!.querySelector('nav[aria-label="主导航"]') as HTMLElement;
const buttons = () => Array.from(nav().querySelectorAll('button')) as HTMLButtonElement[];
const labels = () => buttons().map((b) => (b.lastElementChild?.textContent || '').trim());
const btnByLabel = (label: string) => buttons().find((b) => (b.lastElementChild?.textContent || '').trim() === label)!;

describe('MobileDock', () => {
  it('默认五页顺序 + 激活态 aria-current + 点击回调', () => {
    const { onSelect } = render({ active: 'all' as MobileTabKey });
    expect(labels()).toEqual(['发现', '全部', '已安装', '有更新', '设置']);
    expect(btnByLabel('全部').getAttribute('aria-current')).toBe('page');
    expect(btnByLabel('发现').getAttribute('aria-current')).toBeNull();
    act(() => { btnByLabel('设置').click(); });
    expect(onSelect).toHaveBeenCalledWith('settings');
  });

  it('红色计数角标：3 → 3，120 → 99+；0 不渲染角标', () => {
    render({ updateCount: 3 });
    expect(btnByLabel('有更新').querySelectorAll('span.absolute').length).toBe(1);
    expect(btnByLabel('有更新').textContent).toContain('3');
    act(() => {
      root!.render(<MobileDock active="recommended" onSelect={() => {}} updateCount={120} />);
    });
    expect(btnByLabel('有更新').textContent).toContain('99+');
    expect(btnByLabel('有更新').textContent).not.toContain('120');
    act(() => {
      root!.render(<MobileDock active="recommended" onSelect={() => {}} updateCount={0} />);
    });
    expect(btnByLabel('有更新').querySelectorAll('span.absolute').length).toBe(0);
  });

  it('amber 语义：无计数只显示琥珀点，且无障碍标题带需处理项数', () => {
    render({ updateBadge: 'amber', updateCount: 5, updateIssues: 2 });
    const b = btnByLabel('有更新');
    expect(b.getAttribute('aria-label')).toBe('有更新，2 项需处理');
    expect(b.querySelector('span.bg-amber-500')).not.toBeNull();
    expect(b.textContent).not.toContain('5');
    expect(b.querySelector('span.bg-destructive')).toBeNull();
  });

  it('商店自身有更新 → 设置页签红点', () => {
    render({ storeHasUpdate: true });
    expect(btnByLabel('设置').querySelector('span.bg-destructive')).not.toBeNull();
    act(() => {
      root!.render(<MobileDock active="recommended" onSelect={() => {}} updateCount={0} storeHasUpdate={false} />);
    });
    expect(btnByLabel('设置').querySelector('span.bg-destructive')).toBeNull();
  });

  it('自定义 order：按配置重排、忽略未知/重复项，缺项追加到末尾', () => {
    render({ order: ['settings', 'installed', 'bogus', 'settings'] });
    expect(labels()).toEqual(['设置', '已安装', '发现', '全部', '有更新']);
  });

  it('bottomOffset>0 时 dock 下移该高度；缺省 bottom=0', () => {
    render({ bottomOffset: 320 });
    expect(nav().style.bottom).toBe('-320px');
    act(() => {
      root!.render(<MobileDock active="recommended" onSelect={() => {}} updateCount={0} />);
    });
    expect(nav().style.bottom).toBe('0px');
  });
});

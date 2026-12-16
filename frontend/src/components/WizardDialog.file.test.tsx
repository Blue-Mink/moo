// @vitest-environment jsdom
/**
 * 0.6.680：WizardDialog 对 fnOS type:"file" 字段的交互。
 * 覆盖：目录/文件选择器、accept 下传、必填阻止下一步、非必填清空、onConfirm 值。
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import type { WizardItem, WizardParam, WizardStep } from '../api/client';

(globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const browseFsPathsMock = vi.fn();
vi.mock('@/api/client', () => ({
  browseFsPaths: (...args: unknown[]) => browseFsPathsMock(...args),
}));

const { default: WizardDialog } = await import('./WizardDialog');

let container: HTMLDivElement | null = null;
let root: Root | null = null;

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

const flush = async () => {
  await act(async () => { await new Promise((r) => setTimeout(r, 0)); });
};

async function renderWizard(items: WizardItem[]) {
  const onConfirm = vi.fn();
  const content: WizardStep[] = [{ stepTitle: '设置', items }];
  await act(async () => {
    root!.render(
      <WizardDialog
        appDisplayName="演示"
        wizard={{ appname: 'demo', has_wizard: true, content }}
        loading={false}
        onCancel={() => {}}
        onConfirm={onConfirm}
      />,
    );
  });
  await flush();
  return { onConfirm };
}

const allButtons = () => Array.from(document.querySelectorAll('button'));
function clickButton(label: string) {
  const hits = allButtons().filter((b) => (b.textContent || '').trim() === label);
  if (!hits.length) throw new Error(`未找到按钮: ${label}`);
  act(() => { (hits[hits.length - 1] as HTMLButtonElement).click(); });
}
function clickEntry(name: string) {
  const hits = Array.from(document.querySelectorAll('[data-testid="wizard-path-entry"]'))
    .filter((e) => (e.textContent || '').trim() === name);
  if (!hits.length) throw new Error(`未找到条目: ${name}`);
  act(() => { (hits[0] as HTMLButtonElement).click(); });
}
const valueInput = (field: string) =>
  document.querySelector(`[data-testid="wizard-file-value-${field}"]`) as HTMLInputElement;

function mockTree(mode: 'dir' | 'file') {
  browseFsPathsMock.mockImplementation(async (p: string, m: string, accept?: string) => {
    if (p === '/') {
      return { path: '/', parent: '', mode: m, entries: [{ name: 'vol1', path: '/vol1', type: 'dir' }] };
    }
    if (p === '/vol1') {
      return { path: '/vol1', parent: '/', mode: m, entries: [{ name: 'media', path: '/vol1/media', type: 'dir' }] };
    }
    if (p === '/vol1/media') {
      return {
        path: '/vol1/media', parent: '/vol1', mode: m,
        entries: mode === 'file'
          ? [{ name: 'config.json', path: '/vol1/media/config.json', type: 'file' }]
          : [],
      };
    }
    void accept;
    return { path: p, parent: '', mode: m, entries: [] };
  });
}

describe('WizardDialog · type:file 字段（0.6.680）', () => {
  it('目录模式：打开选择器→进入子目录→写入值→onConfirm 收到 key/value', async () => {
    mockTree('dir');
    const { onConfirm } = await renderWizard([
      { type: 'file', field: 'wizard_dir', label: '下载目录', directory: true,
        rules: [{ required: true, message: '请选择目录' }] },
    ]);
    expect(valueInput('wizard_dir').readOnly).toBe(true);
    clickButton('选择文件夹');
    await flush();
    expect(browseFsPathsMock).toHaveBeenCalledWith('/', 'dir', undefined);
    clickEntry('vol1');
    await flush();
    clickEntry('media');
    await flush();
    clickButton('选择此文件夹');
    await flush();
    expect(valueInput('wizard_dir').value).toBe('/vol1/media');
    expect(document.querySelector('[data-testid="wizard-path-picker"]')).toBeNull();
    clickButton('安装');
    await flush();
    expect(onConfirm).toHaveBeenCalledWith([
      { key: 'wizard_dir', value: '/vol1/media' } as WizardParam,
    ]);
  });

  it('文件模式：传 accept，选中文件后写入值并提交', async () => {
    mockTree('file');
    const { onConfirm } = await renderWizard([
      { type: 'file', field: 'wizard_cfg', label: '配置文件', directory: false, accept: '.json,.yaml' },
    ]);
    clickButton('选择文件');
    await flush();
    expect(browseFsPathsMock).toHaveBeenCalledWith('/', 'file', '.json,.yaml');
    clickEntry('vol1');
    await flush();
    clickEntry('media');
    await flush();
    expect(browseFsPathsMock).toHaveBeenCalledWith('/vol1/media', 'file', '.json,.yaml');
    clickEntry('config.json');
    await flush();
    clickButton('选择文件');
    await flush();
    expect(valueInput('wizard_cfg').value).toBe('/vol1/media/config.json');
    clickButton('安装');
    await flush();
    expect(onConfirm).toHaveBeenCalledWith([{ key: 'wizard_cfg', value: '/vol1/media/config.json' }]);
  });

  it('必填但未选值阻止提交并提示', async () => {
    const { onConfirm } = await renderWizard([
      { type: 'file', field: 'wizard_dir', label: '下载目录', directory: true,
        rules: [{ required: true, message: '请选择目录' }] },
    ]);
    clickButton('安装');
    await flush();
    expect(onConfirm).not.toHaveBeenCalled();
    expect(document.body.textContent).toContain('请选择目录');
    expect(valueInput('wizard_dir').getAttribute('aria-invalid')).toBe('true');
  });

  it('非必填可清空并提交空值', async () => {
    const { onConfirm } = await renderWizard([
      { type: 'file', field: 'wizard_dir', label: '下载目录', directory: true, initValue: '/vol1/media' },
    ]);
    expect(valueInput('wizard_dir').value).toBe('/vol1/media');
    clickButton('清空');
    await flush();
    expect(valueInput('wizard_dir').value).toBe('');
    expect(allButtons().some((b) => (b.textContent || '').trim() === '清空')).toBe(false);
    clickButton('安装');
    await flush();
    expect(onConfirm).toHaveBeenCalledWith([{ key: 'wizard_dir', value: '' }]);
  });
});

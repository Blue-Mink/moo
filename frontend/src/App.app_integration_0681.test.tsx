// @vitest-environment jsdom
/**
 * 0.6.681 App.tsx 页面级集成测试（盲点补测）
 * 目标：用真实 <App /> 渲染 + mock ./api/client + 轻量 mock 重型子组件，
 * 驱动 App 内部真实回调链（runInstall / continueInstall / handleUpdate /
 * handleInstall / handleShare / 官方 PanelInstallDialog / 冲突重入 / 向导等）。
 * 约束：不改生产代码、不改既有测试断言；每个 it 独立可跑。
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, useEffect } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import type { AppInfo, AppWizard, PanelDetailResponse, PanelInstallParams, WizardParam } from './api/client';

(globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const win = window as unknown as Record<string, unknown>;
win.fetch = () => Promise.reject(new Error('unit-test: no network'));
win.matchMedia = (query: string) => ({
  matches: /min-width:\s*768px/.test(query),
  media: query,
  onchange: null,
  addListener: () => {},
  removeListener: () => {},
  addEventListener: () => {},
  removeEventListener: () => {},
  dispatchEvent: () => false,
});
(win as unknown as { scrollTo: () => void }).scrollTo = () => {};
if (typeof win.requestAnimationFrame !== 'function') {
  win.requestAnimationFrame = (cb: FrameRequestCallback) => window.setTimeout(() => cb(Date.now()), 0) as unknown as number;
  win.cancelAnimationFrame = (id: number) => window.clearTimeout(id);
}
class MockObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
  takeRecords() { return []; }
}
(globalThis as unknown as Record<string, unknown>).ResizeObserver = MockObserver;
(globalThis as unknown as Record<string, unknown>).IntersectionObserver = MockObserver;
HTMLCanvasElement.prototype.getContext = (() => null) as unknown as typeof HTMLCanvasElement.prototype.getContext;

const api = vi.hoisted(() => ({
  fetchApps: vi.fn(),
  stageApp: vi.fn(),
  installApp: vi.fn(),
  updateApp: vi.fn(),
  fetchWizard: vi.fn(),
  fetchPanelDetail: vi.fn(),
  fetchDedupSummary: vi.fn(),
  fetchManualUpdates: vi.fn(),
  fetchSelfUpdateLast: vi.fn(),
  fetchFpkDownloads: vi.fn(),
  fetchStoreUpdate: vi.fn(),
  fetchRecommended: vi.fn(),
  fetchFavorites: vi.fn(),
  fetchSearchSourceKeys: vi.fn(),
  fetchSettings: vi.fn(),
}));

const ctrl = vi.hoisted(() => ({
  wizardParams: [] as WizardParam[],
  wizardOpts: undefined as { allowUserAuthorizationPaths?: boolean } | undefined,
  sourceParams: [] as WizardParam[],
  panelParams: { volumeID: 1 } as PanelInstallParams,
  lastWizard: null as Record<string, unknown> | null,
  lastPanel: null as Record<string, unknown> | null,
  lastSource: null as Record<string, unknown> | null,
  lastDetail: null as Record<string, unknown> | null,
  lastShare: null as Record<string, unknown> | null,
  lastList: null as Record<string, unknown> | null,
}));


vi.mock('./api/client', async () => {
  const actual = await vi.importActual<typeof import('./api/client')>('./api/client');
  return {
    ...actual,
    fetchApps: api.fetchApps,
    stageApp: api.stageApp,
    installApp: api.installApp,
    updateApp: api.updateApp,
    fetchWizard: api.fetchWizard,
    fetchPanelDetail: api.fetchPanelDetail,
    fetchDedupSummary: api.fetchDedupSummary,
    fetchManualUpdates: api.fetchManualUpdates,
    fetchSelfUpdateLast: api.fetchSelfUpdateLast,
    fetchFpkDownloads: api.fetchFpkDownloads,
    fetchStoreUpdate: api.fetchStoreUpdate,
    fetchRecommended: api.fetchRecommended,
    fetchFavorites: api.fetchFavorites,
    fetchSearchSourceKeys: api.fetchSearchSourceKeys,
    fetchSettings: api.fetchSettings,
  };
});

const toastSpy = vi.hoisted(() => ({ error: vi.fn() }));
vi.mock('sonner', () => {
  const fn = vi.fn();
  const toast = Object.assign(fn, {
    success: vi.fn(),
    error: toastSpy.error,
    info: vi.fn(),
    warning: vi.fn(),
    message: vi.fn(),
    loading: vi.fn(),
    dismiss: vi.fn(),
    custom: vi.fn(),
  });
  return { toast, Toaster: () => null };
});
vi.mock('@/components/ui/sonner', () => ({ Toaster: () => null }));

const MockWizardDialog = (props: Record<string, unknown>) => {
  useEffect(() => { ctrl.lastWizard = props; }, [props]);
  const wizard = props.wizard as AppWizard | undefined;
  return (
    <div
      data-testid="wizard-dialog"
      data-mode={(props.mode as string | undefined) || 'install'}
      data-loading={String(!!props.loading)}
      data-scope={JSON.stringify(wizard?.api_scope ?? [])}
    >
      <button type="button" data-testid="wizard-confirm" onClick={() => (props.onConfirm as (p: WizardParam[], o?: { allowUserAuthorizationPaths?: boolean }) => void)(ctrl.wizardParams, ctrl.wizardOpts)}>confirm</button>
      <button type="button" data-testid="wizard-cancel" onClick={() => (props.onCancel as () => void)()}>cancel</button>
    </div>
  );
};
const MockPanelInstallDialog = (props: Record<string, unknown>) => {
  useEffect(() => { ctrl.lastPanel = props; }, [props]);
  const detail = props.detail as PanelDetailResponse | undefined;
  return (
    <div data-testid="panel-install-dialog" data-appname={detail?.app?.appName ?? ''}>
      <button type="button" data-testid="panel-confirm" onClick={() => (props.onConfirm as (p: PanelInstallParams) => void)(ctrl.panelParams)}>confirm</button>
    </div>
  );
};
const MockSourceWizardDialog = (props: Record<string, unknown>) => {
  useEffect(() => { ctrl.lastSource = props; }, [props]);
  return (
    <div data-testid="source-wizard-dialog">
      <button type="button" data-testid="source-confirm" onClick={() => (props.onConfirm as (p: WizardParam[]) => void)(ctrl.sourceParams)}>confirm</button>
    </div>
  );
};
const MockAppDetailDialog = (props: Record<string, unknown>) => {
  useEffect(() => { ctrl.lastDetail = props; }, [props]);
  const app = props.app as AppInfo | null;
  return (
    <div data-testid="app-detail-dialog" data-open={String(!!props.open)} data-app={app?.key ?? ''}>
      <button type="button" data-testid="app-detail-close" onClick={() => (props.onOpenChange as ((v: boolean) => void) | undefined)?.(false)}>close</button>
    </div>
  );
};
const MockSharePosterDialog = (props: Record<string, unknown>) => {
  useEffect(() => { ctrl.lastShare = props; }, [props]);
  const app = props.app as AppInfo | null;
  return <div data-testid="share-poster-dialog" data-app={app?.key ?? ''}>share</div>;
};
const MockAppList = (props: Record<string, unknown>) => {
  useEffect(() => { ctrl.lastList = props; }, [props]);
  const apps = (props.apps as AppInfo[] | undefined) ?? [];
  return (
    <div data-testid="mock-applist">
      {apps.map((a) => {
        const k = a.key || a.appname;
        return (
          <div key={k} data-testid={`app-row-${k}`}>
            <button type="button" data-testid={`install-${k}`} onClick={() => (props.onInstall as (x: AppInfo) => void)(a)}>install</button>
            <button type="button" data-testid={`update-${k}`} onClick={() => (props.onUpdate as (x: AppInfo) => void)(a)}>update</button>
            <button type="button" data-testid={`detail-${k}`} onClick={() => (props.onDetail as (x: AppInfo) => void)(a)}>detail</button>
            <button type="button" data-testid={`share-${k}`} onClick={() => (props.onShare as ((x: AppInfo) => void) | undefined)?.(a)}>share</button>
          </div>
        );
      })}
    </div>
  );
};
const MockNull = () => null;
const MockRowList = () => <div data-testid="mock-approswlist" />;


vi.mock('./components/AppList', () => ({ default: MockAppList }));
vi.mock('./components/AppRowList', () => ({ default: MockRowList }));
vi.mock('./components/ProgressOverlay', () => ({ default: MockNull }));
vi.mock('./components/BackgroundTasksIndicator', () => ({ default: MockNull }));
vi.mock('./components/AppCard', () => ({ default: MockNull }));
vi.mock('./components/FeaturedShowcase', () => ({ default: MockNull }));
vi.mock('./components/ThemeToggle', () => ({ default: MockNull }));
vi.mock('./components/MobileDock', () => ({ default: MockNull }));
vi.mock('./components/LocalFpkInstall', () => ({ default: MockNull }));
vi.mock('./components/UninstallDialog', () => ({ default: MockNull }));
vi.mock('./components/ViewModeGrids', () => ({ MinimalIconGridM: MockNull, AuroraGridM: MockNull }));
vi.mock('./components/WizardDialog', () => ({ default: MockWizardDialog }));
vi.mock('./components/PanelInstallDialog', () => ({ default: MockPanelInstallDialog }));
vi.mock('./components/SourceWizardDialog', () => ({ default: MockSourceWizardDialog }));
vi.mock('./components/UpdateBlockedDialog', () => ({ default: MockNull }));
vi.mock('./components/SettingsPage', () => ({ default: MockNull }));
vi.mock('./components/SharePosterDialog', () => ({ default: MockSharePosterDialog }));
vi.mock('./components/ReportFailureDialog', () => ({ default: MockNull, ReportFailureDialog: MockNull }));
vi.mock('./components/AppDetailDialog', () => ({
  default: MockAppDetailDialog,
  META_PILL: 'inline-flex items-center rounded-full border px-2 py-0.5 text-[11px]',
}));

const { default: App } = await import('./App');

function makeApp(over: Partial<AppInfo> & Record<string, unknown> = {}): AppInfo {
  return {
    key: 'demo@community',
    appname: 'demo',
    display_name: '演示应用',
    installed: false,
    installed_version: '',
    latest_version: '1.0.0',
    has_update: false,
    source: 'community',
    category: 'efficiency',
    description: 'desc',
    status: '',
    platform: 'linux',
    ...over,
  } as unknown as AppInfo;
}

async function resetApi(): Promise<void> {
  for (const fn of Object.values(api)) fn.mockReset();
  api.fetchApps.mockResolvedValue({ apps: [], last_check: '', upgrade_allowed: true });
  api.fetchDedupSummary.mockResolvedValue({ policy: 'all', total: 0, merged: 0, one: 0 });
  api.fetchManualUpdates.mockResolvedValue({ items: [] });
  api.fetchSelfUpdateLast.mockResolvedValue(null);
  api.fetchFpkDownloads.mockResolvedValue({ files: [] });
  api.fetchStoreUpdate.mockResolvedValue({ has_update: false });
  api.fetchRecommended.mockResolvedValue({ apps: [] });
  api.fetchFavorites.mockResolvedValue([]);
  api.fetchSearchSourceKeys.mockResolvedValue([]);
  api.fetchSettings.mockResolvedValue({});
  api.fetchWizard.mockResolvedValue({ appname: '', has_wizard: false, content: [], api_scope: [] });
  api.stageApp.mockImplementation((_key: string, handler?: (data: Record<string, unknown>) => void) => {
    const promise = new Promise<void>((resolve) => {
      window.setTimeout(() => {
        try { handler?.({ step: 'done' }); } finally { resolve(); }
      }, 0);
    });
    return { promise, cancel: vi.fn() };
  });
  api.installApp.mockImplementation(() => ({ promise: Promise.resolve(), cancel: vi.fn() }));
  api.updateApp.mockImplementation(() => ({ promise: Promise.resolve(), cancel: vi.fn() }));
  api.fetchPanelDetail.mockRejectedValue(new Error('no panel detail configured'));
}
let container: HTMLDivElement | null = null;
let root: Root | null = null;
async function flush(ms = 0): Promise<void> {
  await act(async () => { await new Promise<void>((r) => window.setTimeout(r, ms)); });
}


async function waitFor<T>(fn: () => T | null | undefined | false, label = 'condition'): Promise<T> {
  const start = Date.now();
  for (;;) {
    const v = fn();
    if (v) return v as T;
    if (Date.now() - start > 3000) throw new Error('waitFor timeout: ' + label);
    await flush(5);
  }
}
function byTestId(id: string): HTMLElement | null {
  return document.querySelector(`[data-testid="${id}"]`) as HTMLElement | null;
}
function mustTestId(id: string): HTMLElement {
  const el = byTestId(id);
  if (!el) throw new Error('missing testid: ' + id);
  return el;
}
function clickEl(el: Element): void {
  act(() => { (el as HTMLElement).click(); });
}
function clickTestId(id: string): void {
  clickEl(mustTestId(id));
}
async function renderApp(): Promise<void> {
  container = document.createElement('div');
  document.body.appendChild(container);
  root = createRoot(container);
  await act(async () => { root!.render(<App />); });
  await flush(5);
}
function scopeWizard(appname: string, extra: Partial<AppWizard> = {}): AppWizard {
  return {
    appname,
    has_wizard: false,
    content: [],
    api_scope: ['trim.file.userAccess'],
    ...extra,
  } as unknown as AppWizard;
}
function panelDetail(appname: string): PanelDetailResponse {
  return {
    app: { appName: appname, name: '官方应用', version: '2.0.0', icon: '', description: 'official desc' },
    volume: 1,
    volume_path: '/vol1',
  } as unknown as PanelDetailResponse;
}

beforeEach(async () => {
  await resetApi();
  ctrl.wizardParams = [];
  ctrl.wizardOpts = undefined;
  ctrl.sourceParams = [];
  ctrl.panelParams = { volumeID: 1 };
  ctrl.lastWizard = null;
  ctrl.lastPanel = null;
  ctrl.lastSource = null;
  ctrl.lastDetail = null;
  ctrl.lastShare = null;
  ctrl.lastList = null;
  localStorage.clear();
  window.history.replaceState(null, '', '/');
  document.body.innerHTML = '';
});

afterEach(async () => {
  if (root) {
    await act(async () => { root!.unmount(); });
    root = null;
  }
  container?.remove();
  container = null;
  document.body.innerHTML = '';
  localStorage.clear();
  window.history.replaceState(null, '', '/');
});

describe('App.tsx 页面级集成（0.6.681）', () => {
  it('a1 社区安装 + fetchWizard 返回 scope → 弹 WizardDialog，确认 allow=false 进入 installApp', async () => {
    const app = makeApp();
    api.fetchApps.mockResolvedValue({ apps: [app], last_check: '', upgrade_allowed: true });
    api.fetchWizard.mockResolvedValue(scopeWizard(app.appname));
    ctrl.wizardParams = [];
    ctrl.wizardOpts = { allowUserAuthorizationPaths: false };
    await renderApp();
    await waitFor(() => byTestId(`install-${app.key}`), 'app list');
    clickTestId(`install-${app.key}`);
    await waitFor(() => byTestId('wizard-dialog'), 'install scope wizard');
    expect(api.stageApp).toHaveBeenCalledTimes(1);
    expect(api.stageApp.mock.calls[0][0]).toBe(app.key);
    expect(api.fetchWizard).toHaveBeenCalledWith(app.key);
    expect(api.installApp).not.toHaveBeenCalled();
    const dlg = mustTestId('wizard-dialog');
    expect(dlg.getAttribute('data-mode')).toBe('install');
    expect(dlg.getAttribute('data-loading')).toBe('false');
    expect(dlg.getAttribute('data-scope')).toContain('trim.file.userAccess');
    expect((ctrl.lastWizard?.wizard as AppWizard).api_scope).toEqual(['trim.file.userAccess']);
    clickTestId('wizard-confirm');
    await waitFor(() => api.installApp.mock.calls.length > 0, 'installApp called');
    const args = api.installApp.mock.calls[0];
    expect(args[0]).toBe(app.key);
    expect(typeof args[1]).toBe('function');
    expect(args[2]).toBeUndefined();
    expect(args[3]).toBeUndefined();
    expect(args[4]).toBe(false);
  });


  it('a2 社区安装：源向导参数 + 平台 scope 向导参数合并后下发 installApp', async () => {
    const app = makeApp({
      wizard: { fields: [{ key: 'src_field', label: '源字段', default: '' }] },
    });
    api.fetchApps.mockResolvedValue({ apps: [app], last_check: '', upgrade_allowed: true });
    api.fetchWizard.mockResolvedValue(scopeWizard(app.appname, {
      has_wizard: true,
      content: [{ stepTitle: '平台字段', items: [{ type: 'text', field: 'fpk_field', label: '平台字段' }] }],
    }));
    ctrl.sourceParams = [{ key: 'src_field', value: 's1' }];
    ctrl.wizardParams = [{ key: 'fpk_field', value: 'f1' }];
    ctrl.wizardOpts = { allowUserAuthorizationPaths: false };
    await renderApp();
    await waitFor(() => byTestId(`install-${app.key}`), 'app list');
    clickTestId(`install-${app.key}`);
    await waitFor(() => byTestId('source-wizard-dialog'), 'source wizard dialog');
    expect(api.stageApp).not.toHaveBeenCalled();
    clickTestId('source-confirm');
    await waitFor(() => byTestId('wizard-dialog'), 'platform wizard after source');
    expect(api.stageApp).toHaveBeenCalledTimes(1);
    expect(api.fetchWizard).toHaveBeenCalledWith(app.key);
    clickTestId('wizard-confirm');
    await waitFor(() => api.installApp.mock.calls.length > 0, 'installApp called');
    const args = api.installApp.mock.calls[0];
    expect(args[0]).toBe(app.key);
    expect(args[2]).toEqual([
      { key: 'src_field', value: 's1' },
      { key: 'fpk_field', value: 'f1' },
    ]);
    expect(args[3]).toBeUndefined();
    expect(args[4]).toBe(false);
  });

  it('a3 社区安装：无 scope 无向导 → 直接 installApp 且不传授权决策', async () => {
    const app = makeApp();
    api.fetchApps.mockResolvedValue({ apps: [app], last_check: '', upgrade_allowed: true });
    api.fetchWizard.mockResolvedValue({ appname: app.appname, has_wizard: false, content: [], api_scope: [] });
    await renderApp();
    await waitFor(() => byTestId(`install-${app.key}`), 'app list');
    clickTestId(`install-${app.key}`);
    await waitFor(() => api.installApp.mock.calls.length > 0, 'installApp direct');
    expect(byTestId('wizard-dialog')).toBeNull();
    expect(ctrl.lastWizard).toBeNull();
    const args = api.installApp.mock.calls[0];
    expect(args[0]).toBe(app.key);
    expect(args[2]).toBeUndefined();
    expect(args[3]).toBeUndefined();
    expect(args[4]).toBeUndefined();
  });

  it('b 冲突重入：向导确认 allow=false 后弹冲突确认，「直接安装」重入仍保留 allow=false', async () => {
    const app = makeApp({ install_conflict: 'lineage' });
    api.fetchApps.mockResolvedValue({ apps: [app], last_check: '', upgrade_allowed: true });
    api.fetchWizard.mockResolvedValue(scopeWizard(app.appname));
    ctrl.wizardParams = [];
    ctrl.wizardOpts = { allowUserAuthorizationPaths: false };
    await renderApp();
    await waitFor(() => byTestId(`install-${app.key}`), 'app list');
    clickTestId(`install-${app.key}`);
    await waitFor(() => byTestId('wizard-dialog'), 'scope wizard');
    clickTestId('wizard-confirm');
    const dialog = await waitFor(() => document.querySelector('[role="alertdialog"]') as HTMLElement | null, 'conflict dialog');
    expect(api.installApp).not.toHaveBeenCalled();
    const directBtn = Array.from(dialog.querySelectorAll('button')).find((b) => (b.textContent || '').includes('直接安装'));
    expect(directBtn).toBeTruthy();
    clickEl(directBtn!);
    await waitFor(() => api.installApp.mock.calls.length > 0, 'installApp after conflict');
    const args = api.installApp.mock.calls[0];
    expect(args[0]).toBe(app.key);
    expect(args[1]).toEqual(expect.any(Function));
    expect(args[2]).toBeUndefined();
    expect(args[3]).toBeUndefined();
    expect(args[4]).toBe(false);
    expect(api.installApp).toHaveBeenCalledTimes(1);
  });


  it('c 升级 wizard_required：error 事件弹 WizardDialog(mode=update)，确认后 updateApp 重入保留 params + allow=false', async () => {
    const app = makeApp({ installed: true, installed_version: '1.0.0', has_update: true, latest_version: '2.0.0' });
    api.fetchApps.mockResolvedValue({ apps: [app], last_check: '', upgrade_allowed: true });
    await renderApp();
    await waitFor(() => byTestId(`update-${app.key}`), 'app list');
    clickTestId(`update-${app.key}`);
    await waitFor(() => api.updateApp.mock.calls.length === 1, 'first updateApp');
    const first = api.updateApp.mock.calls[0];
    expect(first[0]).toBe(app.key);
    expect(typeof first[1]).toBe('function');
    expect(first[2]).toBeUndefined();
    expect(first[3]).toBeUndefined();
    expect(first[4]).toBeUndefined();
    const cb = first[1] as (data: Record<string, unknown>) => void;
    act(() => {
      cb({
        step: 'error',
        detail: {
          kind: 'wizard_required',
          wizard: {
            appname: app.appname,
            has_wizard: false,
            content: [],
            api_scope: ['trim.file.userAccess'],
            old_api_scope: [],
          },
          missing: [],
        },
      });
    });
    await waitFor(() => byTestId('wizard-dialog'), 'update wizard dialog');
    const dlg = mustTestId('wizard-dialog');
    expect(dlg.getAttribute('data-mode')).toBe('update');
    expect(dlg.getAttribute('data-loading')).toBe('false');
    expect(dlg.getAttribute('data-scope')).toContain('trim.file.userAccess');
    expect(ctrl.lastWizard?.missing).toEqual([]);
    ctrl.wizardParams = [{ key: 'up_field', value: 'yes' }];
    ctrl.wizardOpts = { allowUserAuthorizationPaths: false };
    clickTestId('wizard-confirm');
    await waitFor(() => api.updateApp.mock.calls.length === 2, 'second updateApp');
    const second = api.updateApp.mock.calls[1];
    expect(second[0]).toBe(app.key);
    expect(second[1]).toEqual(expect.any(Function));
    expect(second[2]).toEqual([{ key: 'up_field', value: 'yes' }]);
    expect(second[3]).toBeUndefined();
    expect(second[4]).toBe(false);
    expect(byTestId('wizard-dialog')).toBeNull();
  });

  it('d1 官方安装（PanelInstallDialog→fetchWizard 需弹窗）：参数与 allow=false 一并传 installApp', async () => {
    const app = makeApp({
      key: 'officialapp@fnos-official',
      appname: 'officialapp',
      display_name: '官方应用',
      source: 'fnos-official',
      description: 'official desc',
    });
    api.fetchApps.mockResolvedValue({ apps: [app], last_check: '', upgrade_allowed: true });
    api.fetchPanelDetail.mockResolvedValue(panelDetail(app.appname));
    api.fetchWizard.mockResolvedValue(scopeWizard(app.appname));
    ctrl.panelParams = { volumeID: 2 };
    ctrl.wizardParams = [{ key: 'p_field', value: 'p1' }];
    ctrl.wizardOpts = { allowUserAuthorizationPaths: false };
    await renderApp();
    await waitFor(() => byTestId(`install-${app.key}`), 'app list');
    clickTestId(`install-${app.key}`);
    await waitFor(() => byTestId('panel-install-dialog'), 'panel install dialog');
    expect(api.stageApp).toHaveBeenCalledTimes(1);
    expect(api.fetchPanelDetail).toHaveBeenCalledWith(app.appname);
    expect(api.fetchWizard).not.toHaveBeenCalled();
    clickTestId('panel-confirm');
    await waitFor(() => byTestId('wizard-dialog'), 'wizard after panel');
    expect(api.fetchWizard).toHaveBeenCalledWith(app.appname);
    expect(mustTestId('wizard-dialog').getAttribute('data-mode')).toBe('install');
    clickTestId('wizard-confirm');
    await waitFor(() => api.installApp.mock.calls.length > 0, 'installApp after official wizard');
    const args = api.installApp.mock.calls[0];
    expect(args[0]).toBe(app.key);
    expect(args[2]).toEqual([{ key: 'p_field', value: 'p1' }]);
    expect(args[3]).toEqual({ volumeID: 2 });
    expect(args[4]).toBe(false);
  });


  it('d2 官方安装（PanelInstallDialog→fetchWizard 无需弹窗）：直接 installApp 带 panel params 且无授权决策', async () => {
    const app = makeApp({
      key: 'officialapp@fnos-official',
      appname: 'officialapp',
      display_name: '官方应用',
      source: 'fnos-official',
      description: 'official desc',
    });
    api.fetchApps.mockResolvedValue({ apps: [app], last_check: '', upgrade_allowed: true });
    api.fetchPanelDetail.mockResolvedValue(panelDetail(app.appname));
    api.fetchWizard.mockResolvedValue({ appname: app.appname, has_wizard: false, content: [], api_scope: [] });
    ctrl.panelParams = { volumeID: 1 };
    await renderApp();
    await waitFor(() => byTestId(`install-${app.key}`), 'app list');
    clickTestId(`install-${app.key}`);
    await waitFor(() => byTestId('panel-install-dialog'), 'panel install dialog');
    clickTestId('panel-confirm');
    await waitFor(() => api.installApp.mock.calls.length > 0, 'installApp directly after panel');
    expect(byTestId('wizard-dialog')).toBeNull();
    const args = api.installApp.mock.calls[0];
    expect(args[0]).toBe(app.key);
    expect(args[2]).toBeUndefined();
    expect(args[3]).toEqual({ volumeID: 1 });
    expect(args[4]).toBeUndefined();
  });

  it('e1 AppDetailDialog 页面级挂载：点击详情 → 传 app/open/回调；关闭后 open=false', async () => {
    const app = makeApp();
    api.fetchApps.mockResolvedValue({ apps: [app], last_check: '', upgrade_allowed: true });
    await renderApp();
    await waitFor(() => byTestId(`detail-${app.key}`), 'app list');
    clickTestId(`detail-${app.key}`);
    await waitFor(() => byTestId('app-detail-dialog'), 'detail dialog mount');
    const dlg = mustTestId('app-detail-dialog');
    expect(dlg.getAttribute('data-open')).toBe('true');
    expect(dlg.getAttribute('data-app')).toBe(app.key);
    expect((ctrl.lastDetail?.app as AppInfo).key).toBe(app.key);
    expect(typeof ctrl.lastDetail?.onInstall).toBe('function');
    expect(typeof ctrl.lastDetail?.onUpdate).toBe('function');
    clickTestId('app-detail-close');
    await waitFor(() => {
      const d = byTestId('app-detail-dialog');
      return d && d.getAttribute('data-open') === 'false';
    }, 'detail dialog closed');
  });

  it('e2 FpkDownloads 在页面弹窗正常渲染（真实组件 + fetchFpkDownloads 数据）', async () => {
    const app = makeApp();
    api.fetchApps.mockResolvedValue({ apps: [app], last_check: '', upgrade_allowed: true });
    api.fetchFpkDownloads.mockResolvedValue({
      files: [{ name: 'demo-file.fpk', size: 2048, mod_at: '2026-12-16 10:00:00', appname: 'demo', version: '1.0.0', installed: false }],
    });
    await renderApp();
    await waitFor(() => byTestId(`install-${app.key}`), 'app list');
    const btn = document.querySelector('button[aria-label="已下载的 FPK"]') as HTMLElement | null;
    expect(btn).toBeTruthy();
    clickEl(btn!);
    await waitFor(() => (document.body.textContent || '').includes('demo-file.fpk'), 'FpkDownloads row');
    expect(document.body.textContent).toContain('已下载的 FPK（1）');
    expect(api.fetchFpkDownloads).toHaveBeenCalled();
  });


  it('e3 发现页收藏区挂载真实 WebAppDetailCard，更多菜单「分享」触发 App 的 SharePosterDialog', async () => {
    const fav = makeApp({ key: 'fav@community', appname: 'fav', display_name: '收藏应用' });
    api.fetchApps.mockResolvedValue({ apps: [fav], last_check: '', upgrade_allowed: true });
    api.fetchFavorites.mockResolvedValue([fav.key]);
    await renderApp();
    await waitFor(() => byTestId(`install-${fav.key}`), 'app list');
    const discoverBtn = Array.from(document.querySelectorAll('button')).find((b) => (b.textContent || '').trim().startsWith('发现'));
    expect(discoverBtn).toBeTruthy();
    clickEl(discoverBtn!);
    await waitFor(() => (document.body.textContent || '').includes('收藏列表'), 'recommended favorites section');
    const expandBtn = Array.from(document.querySelectorAll('button')).find((b) => (b.textContent || '').trim() === '展开');
    expect(expandBtn).toBeTruthy();
    clickEl(expandBtn!);
    const moreBtn = await waitFor(() => document.querySelector('button[aria-label="更多操作"]') as HTMLElement | null, 'WebAppDetailCard mount + MoreMenu');
    expect(document.body.textContent).toContain('收藏应用');
    clickEl(moreBtn);
    const shareItem = await waitFor(() => Array.from(document.querySelectorAll('[role="menuitem"]')).find((el) => (el.textContent || '').includes('分享')) as HTMLElement | undefined, 'share menu item');
    clickEl(shareItem);
    await waitFor(() => byTestId('share-poster-dialog'), 'SharePosterDialog');
    expect(mustTestId('share-poster-dialog').getAttribute('data-app')).toBe(fav.key);
    expect((ctrl.lastShare?.app as AppInfo).key).toBe(fav.key);
  });
});

describe('0.6.684 fetchWizard 返回 error 必须提示并中止安装', () => {
  beforeEach(() => { toastSpy.error.mockReset(); });

  it('w1 社区安装：fetchWizard 返回 error → toast.error 原文、不 installApp、无残留操作态', async () => {
    const app = makeApp();
    const msg = '安装包身份不一致（appname guard）：拒绝安装';
    api.fetchApps.mockResolvedValue({ apps: [app], last_check: '', upgrade_allowed: true });
    api.fetchWizard.mockResolvedValue({ appname: app.appname, has_wizard: false, content: [], api_scope: [], error: msg });
    await renderApp();
    await waitFor(() => byTestId(`install-${app.key}`), 'app list');
    clickTestId(`install-${app.key}`);
    await waitFor(() => toastSpy.error.mock.calls.length > 0, 'wizard error toast');
    await flush(15);
    expect(api.fetchWizard).toHaveBeenCalledWith(app.key);
    expect(toastSpy.error.mock.calls[0][0]).toBe(msg);
    const opts = toastSpy.error.mock.calls[0][1] as { action?: { label?: string } } | undefined;
    expect(opts?.action?.label).toBe('上报');
    expect(api.installApp).not.toHaveBeenCalled();
    expect(byTestId('wizard-dialog')).toBeNull();
    const ops = ctrl.lastList?.appOperations as Map<string, unknown> | undefined;
    expect(ops?.has(app.key) ?? false).toBe(false);
    expect(ops?.size ?? 0).toBe(0);
  });

  it('w2 社区安装：fetchWizard 无 error 且无向导 → 仍回落直装 installApp', async () => {
    const app = makeApp();
    api.fetchApps.mockResolvedValue({ apps: [app], last_check: '', upgrade_allowed: true });
    api.fetchWizard.mockResolvedValue({ appname: app.appname, has_wizard: false, content: [], api_scope: [] });
    await renderApp();
    await waitFor(() => byTestId(`install-${app.key}`), 'app list');
    clickTestId(`install-${app.key}`);
    await waitFor(() => api.installApp.mock.calls.length > 0, 'installApp fallback');
    expect(api.installApp.mock.calls[0][0]).toBe(app.key);
    expect(toastSpy.error).not.toHaveBeenCalled();
    expect(byTestId('wizard-dialog')).toBeNull();
  });

  it('w3 官方安装：PanelInstallDialog 确认后 fetchWizard error → toast.error、不 installApp、清向导 loading 态', async () => {
    const app = makeApp({
      key: 'officialapp@fnos-official', appname: 'officialapp', display_name: '官方应用',
      source: 'fnos-official', description: 'official desc',
    });
    const msg = '应用名与安装包不一致（0.6.684 appname guard）';
    let resolveWizard!: (w: AppWizard) => void;
    const wizPromise = new Promise<AppWizard>((res) => { resolveWizard = res; });
    api.fetchApps.mockResolvedValue({ apps: [app], last_check: '', upgrade_allowed: true });
    api.fetchPanelDetail.mockResolvedValue(panelDetail(app.appname));
    api.fetchWizard.mockReturnValue(wizPromise);
    ctrl.panelParams = { volumeID: 1 };
    await renderApp();
    await waitFor(() => byTestId(`install-${app.key}`), 'app list');
    clickTestId(`install-${app.key}`);
    await waitFor(() => byTestId('panel-install-dialog'), 'panel install dialog');
    clickTestId('panel-confirm');
    await waitFor(() => byTestId('wizard-dialog'), 'wizard loading dialog');
    expect(mustTestId('wizard-dialog').getAttribute('data-loading')).toBe('true');
    expect(api.fetchWizard).toHaveBeenCalledWith(app.appname);
    expect(api.installApp).not.toHaveBeenCalled();
    await act(async () => {
      resolveWizard({ appname: app.appname, has_wizard: false, content: [], api_scope: [], error: msg });
    });
    await waitFor(() => toastSpy.error.mock.calls.length > 0, 'official wizard error toast');
    await flush(15);
    expect(toastSpy.error.mock.calls[0][0]).toBe(msg);
    expect(api.installApp).not.toHaveBeenCalled();
    expect(byTestId('wizard-dialog')).toBeNull();
  });
});

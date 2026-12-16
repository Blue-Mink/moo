// @vitest-environment jsdom
/** 0.6.681 盲点：install/update/fpk 安装的 allow 授权 query 与已有参数顺序。 */
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';

const sseDone = 'data: {"step":"done","progress":100,"message":"完成"}\n\n';
let urls: string[] = [];
const stub = vi.fn(async (input: RequestInfo | URL) => {
  const url = typeof input === 'string' ? input : input instanceof URL ? input.toString() : input.url;
  urls.push(url);
  return new Response(sseDone, { status: 200, headers: { 'Content-Type': 'text/event-stream' } });
});
let client: typeof import('./client');

beforeAll(async () => {
  vi.stubGlobal('fetch', stub);
  (window as unknown as { fetch: typeof fetch }).fetch = stub as unknown as typeof fetch;
  client = await import('./client');
});
beforeEach(() => { urls = []; stub.mockClear(); });

const param = (i: number) => new URL(urls[i], 'http://localhost');

describe('client · allow_user_authorization_paths query 盲点', () => {
  it('installApp true/false/undefined 且 wizard/panel/allow 顺序不变', async () => {
    await client.installApp('demo', () => {}, [{ key: 'a', value: 'b' }], { volumeID: 1 }, true).promise;
    await client.installApp('demo', () => {}, [{ key: 'a', value: 'b' }], undefined, false).promise;
    await client.installApp('demo', () => {}, [{ key: 'a', value: 'b' }], { volumeID: 2 }).promise;
    const u0 = param(0);
    expect(u0.pathname).toBe('/api/apps/demo/install');
    const raw0 = u0.search;
    expect(raw0.indexOf('wizard=')).toBeLessThan(raw0.indexOf('panel='));
    expect(raw0.indexOf('panel=')).toBeLessThan(raw0.indexOf('allow_user_authorization_paths='));
    expect(u0.searchParams.get('allow_user_authorization_paths')).toBe('true');
    expect(u0.searchParams.get('wizard')).toBe('[{"key":"a","value":"b"}]');
    expect(JSON.parse(u0.searchParams.get('panel') as string)).toEqual({ volumeID: 1 });
    expect(param(1).searchParams.get('allow_user_authorization_paths')).toBe('false');
    expect(param(1).searchParams.has('panel')).toBe(false);
    expect(param(2).searchParams.has('allow_user_authorization_paths')).toBe(false);
  });

  it('updateApp wizard/stop_deps/allow 顺序与缺省', async () => {
    await client.updateApp('demo', () => {}, [{ key: 'x', value: 'y' }], true, false).promise;
    await client.updateApp('demo', () => {}, undefined, false, true).promise;
    await client.updateApp('demo', () => {}, undefined, false).promise;
    const u0 = param(0);
    expect(u0.pathname).toBe('/api/apps/demo/update');
    const raw0 = u0.search;
    expect(raw0.indexOf('wizard=')).toBeLessThan(raw0.indexOf('stop_deps='));
    expect(raw0.indexOf('stop_deps=')).toBeLessThan(raw0.indexOf('allow_user_authorization_paths='));
    expect(u0.searchParams.get('stop_deps')).toBe('1');
    expect(u0.searchParams.get('allow_user_authorization_paths')).toBe('false');
    expect(param(1).searchParams.has('stop_deps')).toBe(false);
    expect(param(1).searchParams.get('allow_user_authorization_paths')).toBe('true');
    expect(param(2).searchParams.has('allow_user_authorization_paths')).toBe(false);
  });

  it('installFpkDownload wizard/allow 顺序、undefined 无参、名称编码', async () => {
    await client.installFpkDownload('my app.fpk', () => {}, [{ key: 'k', value: 'v' }], true).promise;
    await client.installFpkDownload('x.fpk', () => {}, undefined, false).promise;
    await client.installFpkDownload('x.fpk', () => {}).promise;
    const u0 = param(0);
    expect(u0.pathname).toBe('/api/fpk-downloads/my%20app.fpk/install');
    const raw0 = u0.search;
    expect(raw0.indexOf('wizard=')).toBeLessThan(raw0.indexOf('allow_user_authorization_paths='));
    expect(u0.searchParams.get('allow_user_authorization_paths')).toBe('true');
    expect(param(1).searchParams.get('allow_user_authorization_paths')).toBe('false');
    expect(param(2).search).toBe('');
  });
});

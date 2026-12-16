// @vitest-environment jsdom
/** 0.6.681：安装/更新/本地 FPK 安装的 allow_user_authorization_paths query 与 mkdir 契约。 */
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';

const sseDone = 'data: {"step":"done","progress":100,"message":"完成"}\n\n';
let urls: string[] = [];
let bodies: { url: string; body?: string }[] = [];
const stub = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
  const url = typeof input === 'string' ? input : input instanceof URL ? input.toString() : input.url;
  urls.push(url);
  if (url.includes('/api/fs/mkdir')) {
    bodies.push({ url, body: typeof init?.body === 'string' ? init.body : undefined });
    return new Response(JSON.stringify({ path: '/vol1/new' }), { status: 200, headers: { 'Content-Type': 'application/json' } });
  }
  return new Response(sseDone, { status: 200, headers: { 'Content-Type': 'text/event-stream' } });
});

let client: typeof import('./client');

beforeAll(async () => {
  (window as unknown as { fetch: typeof fetch }).fetch = stub as unknown as typeof fetch;
  vi.stubGlobal('fetch', stub);
  client = await import('./client');
});
beforeEach(() => {
  urls = [];
  bodies = [];
  stub.mockClear();
});

describe('授权范围 query 契约', () => {
  it('installApp 传 true/false 写 allow_user_authorization_paths；不传则无该参数', async () => {
    await client.installApp('demo', () => {}, undefined, undefined, true).promise;
    await client.installApp('demo', () => {}, undefined, undefined, false).promise;
    await client.installApp('demo', () => {}).promise;
    const params = urls.map((u) => new URL(u, 'http://localhost').searchParams);
    expect(params[0].get('allow_user_authorization_paths')).toBe('true');
    expect(params[1].get('allow_user_authorization_paths')).toBe('false');
    expect(params[2].has('allow_user_authorization_paths')).toBe(false);
  });

  it('updateApp 追加在 stopDeps 之后且不破坏原有参数', async () => {
    await client.updateApp('demo', () => {}, [{ key: 'a', value: 'b' }], true, false).promise;
    const u = new URL(urls[0], 'http://localhost');
    expect(u.pathname).toBe('/api/apps/demo/update');
    expect(u.searchParams.get('stop_deps')).toBe('1');
    expect(JSON.parse(u.searchParams.get('wizard') as string)).toEqual([{ key: 'a', value: 'b' }]);
    expect(u.searchParams.get('allow_user_authorization_paths')).toBe('false');
  });

  it('installFpkDownload 支持授权决策 query', async () => {
    await client.installFpkDownload('x.fpk', () => {}, undefined, true).promise;
    const u = new URL(urls[0], 'http://localhost');
    expect(u.pathname).toBe('/api/fpk-downloads/x.fpk/install');
    expect(u.searchParams.get('allow_user_authorization_paths')).toBe('true');
  });

  it('mkdirFsPath POST JSON {parent,name} 并返回 path', async () => {
    const res = await client.mkdirFsPath('/vol1', 'new');
    expect(res).toEqual({ path: '/vol1/new' });
    expect(bodies[0].url).toBe('/api/fs/mkdir');
    expect(JSON.parse(bodies[0].body as string)).toEqual({ parent: '/vol1', name: 'new' });
  });
});

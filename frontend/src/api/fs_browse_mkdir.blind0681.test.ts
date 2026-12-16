// @vitest-environment jsdom
/** 0.6.681 盲点：mkdirFsPath method/body/错误解析；browseFsPaths mode/accept 编码。 */
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';

type Call = { url: string; init?: RequestInit };
let calls: Call[] = [];
let responder: (url: string, init?: RequestInit) => Response | Promise<Response>;
const stub = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
  const url = typeof input === 'string' ? input : input instanceof URL ? input.toString() : input.url;
  calls.push({ url, init });
  return responder(url, init);
});
let client: typeof import('./client');

beforeAll(async () => {
  vi.stubGlobal('fetch', stub);
  (window as unknown as { fetch: typeof fetch }).fetch = stub as unknown as typeof fetch;
  client = await import('./client');
});
beforeEach(() => {
  calls = [];
  stub.mockClear();
  responder = () => new Response(JSON.stringify({ path: '/vol1/new' }), {
    status: 200, headers: { 'Content-Type': 'application/json' },
  });
});
const json = (body: unknown, status = 200, statusText = '') =>
  new Response(JSON.stringify(body), { status, statusText, headers: { 'Content-Type': 'application/json' } });

describe('client · fs mkdir/browse 盲点', () => {
  it('mkdirFsPath POST JSON body + Content-Type + 返回 path', async () => {
    const res = await client.mkdirFsPath('/vol1/media', '子目录');
    expect(res).toEqual({ path: '/vol1/new' });
    expect(calls[0].url).toBe('/api/fs/mkdir');
    expect(calls[0].init?.method).toBe('POST');
    const headers = new Headers(calls[0].init?.headers);
    expect(headers.get('Content-Type')).toBe('application/json');
    expect(headers.get('X-Moo-Admin')).toBe('1');
    expect(JSON.parse(calls[0].init?.body as string)).toEqual({ parent: '/vol1/media', name: '子目录' });
  });

  it('mkdirFsPath 409 JSON error 透传后端文案；非 JSON 走 fallback', async () => {
    responder = () => json({ error: '目标已存在（文件或文件夹）: /vol1/media' }, 409, 'Conflict');
    await expect(client.mkdirFsPath('/vol1', 'media')).rejects.toThrow('目标已存在（文件或文件夹）: /vol1/media');
    responder = () => new Response('boom', { status: 409, statusText: 'Conflict' });
    await expect(client.mkdirFsPath('/vol1', 'media')).rejects.toThrow('新建文件夹失败: Conflict');
  });

  it('browseFsPaths 默认 dir/mode 参数与 accept 编码', async () => {
    responder = () => json({ path: '/vol1', parent: '/', mode: 'dir', entries: [] });
    await client.browseFsPaths('/vol1 a');
    const u0 = new URL(calls[0].url, 'http://localhost');
    expect(u0.pathname).toBe('/api/fs/browse');
    expect(u0.searchParams.get('path')).toBe('/vol1 a');
    expect(u0.searchParams.get('mode')).toBe('dir');
    expect(u0.searchParams.has('accept')).toBe(false);

    await client.browseFsPaths('/vol1/media', 'file', '.json,.yaml');
    const raw1 = calls[1].url;
    expect(raw1).toContain('mode=file');
    expect(raw1).toContain('accept=.json%2C.yaml');
    const u1 = new URL(raw1, 'http://localhost');
    expect(u1.searchParams.get('accept')).toBe('.json,.yaml');
    expect(u1.searchParams.get('path')).toBe('/vol1/media');
  });

  it('browseFsPaths 错误解析：JSON error 优先，非 JSON fallback', async () => {
    responder = () => json({ error: '路径不允许访问' }, 400, 'Bad Request');
    await expect(client.browseFsPaths('/root', 'dir')).rejects.toThrow('路径不允许访问');
    responder = () => new Response('bad', { status: 500, statusText: 'Internal Server Error' });
    await expect(client.browseFsPaths('/vol1', 'dir')).rejects.toThrow('读取目录失败: Internal Server Error');
  });
});

// @vitest-environment jsdom
/**
 * 0.6.616（B1）：消费 SSE `busy:true` / `existing_op`。
 *
 * 缺陷：同一应用已有长操作在跑时，后端拒绝新提交并回一条
 * `{"step":"error","busy":true,"existing_op":"<id>","error":"该应用已有操作正在进行…"}`。
 * 前端此前把任何 step=error 都当失败终态（弹「安装请求失败」），而用户真正想要的
 * 是「切到正在跑的那条进度」。现在：busy + existing_op 不是失败，客户端跟随该
 * 操作（GET /api/operations/{id}/events + 终态轮询），进度画在发起卡上，终态由
 * 那条操作给出；existing_op 缺失时保持原语义（照旧报错）。
 */
import { beforeAll, describe, expect, it, vi } from 'vitest';

const enc = new TextEncoder();

type Route = (url: string, init?: RequestInit) => Response | Promise<Response>;
let route: Route = () => { throw new Error('unexpected fetch'); };
const calls: string[] = [];

const stub = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
  const url = String(input);
  calls.push(url);
  return route(url, init);
});

/** 一次性把给定事件吐完并正常关闭的流。 */
function sseOf(events: string[]): Response {
  const body = new ReadableStream<Uint8Array>({
    start(c) {
      for (const e of events) c.enqueue(enc.encode(e));
      c.close();
    },
  });
  return new Response(body, { status: 200, headers: { 'Content-Type': 'text/event-stream' } });
}

function jsonOf(v: unknown, status = 200): Response {
  return new Response(JSON.stringify(v), { status, headers: { 'Content-Type': 'application/json' } });
}

let installApp: typeof import('./client')['installApp'];

beforeAll(async () => {
  // client.ts 在模块加载时 window.fetch.bind(window)，必须先替换再 import
  (window as unknown as { fetch: typeof fetch }).fetch = stub as unknown as typeof fetch;
  vi.stubGlobal('fetch', stub);
  const client = await import('./client');
  installApp = client.installApp;
  // 轮询退避压到毫秒级，避免用例真等 3s/5s。
  client.__sseTimingForTests.pollBackoff = [10];
  client.__sseTimingForTests.pollTimeoutMs = 2000;
  client.__sseTimingForTests.pollMaxMisses = 2;
});

const INSTALL_URL = '/api/apps/gitea%40srcA/install';
const BUSY_EVENT =
  'data: {"step":"error","busy":true,"existing_op":"op-busy-1","error":"该应用已有操作正在进行，请等当前操作结束或先取消"}\n\n';
const FOLLOW_URL = '/api/operations/op-busy-1/events';

describe('streamSSE busy 事件（0.6.616 B1）', () => {
  // a) busy + existing_op：切到该操作，跟随到 done —— 不产生错误、不谎报失败。
  it('a) busy + existing_op → 切流并跟随到该操作的 done', async () => {
    calls.length = 0;
    route = (url) => {
      if (url === INSTALL_URL) return sseOf([BUSY_EVENT]);
      if (url === FOLLOW_URL) {
        return sseOf([
          'data: {"step":"install","progress":42,"message":"安装中…","id":"op-busy-1"}\n\n',
          'data: {"step":"done","progress":100,"message":"安装完成","id":"op-busy-1"}\n\n',
        ]);
      }
      throw new Error(`unexpected url: ${url}`);
    };
    const seen: { step: string; busy?: boolean; existing_op?: string; progress?: number }[] = [];
    await installApp('gitea@srcA', (ev) => {
      seen.push({ step: ev.step, busy: ev.busy, existing_op: ev.existing_op, progress: ev.progress });
    }).promise;
    // 回调可见「切流信号」：busy + existing_op 原样透传给 UI。
    const busy = seen.find((e) => e.busy === true);
    expect(busy?.existing_op).toBe('op-busy-1');
    // 进度层切到了那条操作：拿到它的中途进度与终态。
    expect(seen.some((e) => e.progress === 42)).toBe(true);
    expect(seen[seen.length - 1].step).toBe('done');
    expect(calls).toContain(FOLLOW_URL);
  });

  // b) busy 但没有 existing_op（旧服务端/信息缺失）：保持原语义，照旧报错。
  it('b) busy 但 existing_op 缺失 → 仍按失败抛出', async () => {
    route = (url) => {
      if (url === INSTALL_URL) {
        return sseOf([
          'data: {"step":"error","busy":true,"error":"该应用已有操作正在进行，请等当前操作结束或先取消"}\n\n',
        ]);
      }
      throw new Error(`unexpected url: ${url}`);
    };
    let caught: unknown = null;
    try {
      await installApp('gitea@srcA', () => {}).promise;
    } catch (e) {
      caught = e;
    }
    expect(caught).toBeInstanceOf(Error);
    expect((caught as Error).message).toContain('已有操作正在进行');
  });

  // c) existing_op 已过期（跟随与轮询都 404）：明确失败并带 opId，绝不伪造成功。
  it('c) existing_op 过期 → 明确失败（background + opId），不伪造 done', async () => {
    route = (url) => {
      if (url === INSTALL_URL) return sseOf([BUSY_EVENT]);
      if (url === FOLLOW_URL) return jsonOf({ error: '操作不存在或已过期' }, 404);
      if (url === '/api/operations/op-busy-1') return jsonOf({ error: '操作不存在或已过期' }, 404);
      throw new Error(`unexpected url: ${url}`);
    };
    let caught: unknown = null;
    try {
      await installApp('gitea@srcA', () => {}).promise;
    } catch (e) {
      caught = e;
    }
    const err = caught as Error & { background?: boolean; opId?: string };
    expect(err).toBeInstanceOf(Error);
    expect(err.background).toBe(true);
    expect(err.opId).toBe('op-busy-1');
  }, 15000);
});

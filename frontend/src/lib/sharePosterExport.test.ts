/** 0.6.618/0.6.624 分享海报导出：文件名、保存地址与移动端判定。 */
import { afterEach, describe, expect, it, vi } from 'vitest'
import { canSharePoster, downloadUrl, isFnOSApp, isInAppWebView, isMobileUA, posterDownloadSrc, posterFilename, probeBridgeKeys, probeDeepKeys, reportShareDiag, shareFeatures, sharePosterBlob, uploadPoster, uploadPosterDetailed } from './sharePosterExport'

describe('posterFilename', () => {
  it('保留中文、去掉路径非法字符', () => {
    expect(posterFilename('ANI-RSS')).toBe('moo-ANI-RSS.png')
    expect(posterFilename('a/b:c*d')).toBe('moo-a-b-c-d.png')
  })
  it('0.6.652：空白与非法字符同一规则，按码点截断（emoji 不被切坏）', () => {
    expect(posterFilename('A B')).toBe('moo-A-B.png')
    expect(posterFilename('a  b')).toBe('moo-a-b.png')
    expect(posterFilename('😀'.repeat(70))).toBe(`moo-${'😀'.repeat(60)}.png`)
    // 0.6.652 P2-新-2：NBSP / 全角空格与 \s 同规则；首尾点与连字符一起 trim（与后端对齐）
    expect(posterFilename('a\u00a0b')).toBe('moo-a-b.png')
    expect(posterFilename('测试\u3000应用')).toBe('moo-测试-应用.png')
    expect(posterFilename(' .a. ')).toBe('moo-a.png')
  })
  it('空名回退 app', () => {
    expect(posterFilename('   ')).toBe('moo-app.png')
  })
  it('0.6.639 扩展名参数：JPEG 回退时文件名同步 .jpg', () => {
    expect(posterFilename('ANI-RSS', 'jpg')).toBe('moo-ANI-RSS.jpg')
    expect(posterFilename('ANI-RSS', '.jpeg')).toBe('moo-ANI-RSS.jpg')
    expect(posterFilename('ANI-RSS', 'png')).toBe('moo-ANI-RSS.png')
  })
})


describe('shareFeatures / reportShareDiag（0.6.625 真机诊断）', () => {
  it('能力快照是纯布尔/字符串，不抛错', () => {
    const f = shareFeatures()
    expect(typeof f.mobile).toBe('boolean')
    expect(typeof f.exec).toBe('boolean')
    expect(typeof f.share).toBe('boolean')
  })

  it('上报把动作/分支/结果塞进 JSON body，失败不影响主流程', async () => {
    const fn = vi.fn(async () => ({}) as Response)
    vi.stubGlobal('fetch', fn)
    reportShareDiag('/app/moo/api/share/diag', 'copy', 'exec', true, '', { mobile: true })
    expect(fn).toHaveBeenCalledTimes(1)
    const [url, init] = fn.mock.calls[0] as unknown as [string, RequestInit]
    expect(url).toBe('/app/moo/api/share/diag')
    expect(init.method).toBe('POST')
    const body = JSON.parse(String(init.body))
    expect(body).toMatchObject({ a: 'copy', p: 'exec', ok: true })
    expect(body.f.mobile).toBe(true)
    vi.unstubAllGlobals()
  })

  it('fetch 抛错时静默吞掉', async () => {
    vi.stubGlobal('fetch', vi.fn(() => Promise.reject(new Error('boom'))))
    expect(() => reportShareDiag('/x', 'save', 'prewarm', false, 'upload-failed')).not.toThrow()
    await Promise.resolve()
    vi.unstubAllGlobals()
  })
})

describe('posterDownloadSrc / downloadUrl（0.6.624 点保存直接下载）', () => {
  it('给真实图片地址带上 download=1（后端据此回 attachment）', () => {
    expect(posterDownloadSrc('/app/moo/api/share/poster/abc.png')).toBe(
      '/app/moo/api/share/poster/abc.png?download=1',
    )
  })
  it('已有查询参数时用 & 续接', () => {
    expect(posterDownloadSrc('/x.png?v=1')).toBe('/x.png?v=1&download=1')
  })
  it('带应用名时附加 name（后端据此命名下载文件 moo-<应用名>.<ext>）', () => {
    expect(posterDownloadSrc('/app/moo/api/share/poster/abc.png', 'ANI-RSS')).toBe(
      '/app/moo/api/share/poster/abc.png?download=1&name=ANI-RSS',
    )
    expect(posterDownloadSrc('/x.png?v=1', '测试 应用')).toBe(
      '/x.png?v=1&download=1&name=%E6%B5%8B%E8%AF%95%20%E5%BA%94%E7%94%A8',
    )
  })
  it('空地址不产链接；非浏览器环境调用 downloadUrl 不抛错', () => {
    expect(posterDownloadSrc('')).toBe('')
    expect(() => downloadUrl('', 'x.png')).not.toThrow()
    expect(() => downloadUrl('/x.png', 'x.png')).not.toThrow()
  })
})

describe('移动端判定（0.6.621 保存到相册）', () => {
  it('手机 UA 走长按保存', () => {
    expect(isMobileUA('Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) Mobile/15E148')).toBe(true)
    expect(isMobileUA('Mozilla/5.0 (Linux; Android 14; Pixel 8) Mobile Safari/537.36')).toBe(true)
    expect(isMobileUA('Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/120')).toBe(false)
  })
  it('微信/QQ 内置浏览器识别', () => {
    expect(isInAppWebView('Mozilla/5.0 (iPhone) MicroMessenger/8.0.49')).toBe(true)
    expect(isInAppWebView('Mozilla/5.0 (Linux; Android) QQ/9.0.1')).toBe(true)
    expect(isInAppWebView('Mozilla/5.0 (Windows NT 10.0) Chrome/120')).toBe(false)
  })
})

describe('飞牛 App WebView 判定（0.6.622 长按保存真实图片）', () => {
  it('FNOS/FNAppType 标识都算飞牛 App', () => {
    expect(isFnOSApp('Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 FNOS/1.2.0701 FNAppType/Android FNAppVer/1.36.2')).toBe(true)
    expect(isFnOSApp('Mozilla/5.0 (iPhone; CPU iPhone OS 17_0) FNAppType/iOS')).toBe(true)
  })
  it('普通浏览器/微信不算飞牛 App', () => {
    expect(isFnOSApp('Mozilla/5.0 (Windows NT 10.0) Chrome/120')).toBe(false)
    expect(isFnOSApp('Mozilla/5.0 (iPhone) MicroMessenger/8.0.49')).toBe(false)
  })
})

describe('uploadPoster（后端暂存 → 真实图片地址）', () => {
  const blob = new Blob([new Uint8Array([0x89, 0x50, 0x4e, 0x47])], { type: 'image/png' })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('成功：POST method/PNG 头/管理头正确，返回 url+id', async () => {
    const calls: { url: string; init?: RequestInit }[] = []
    vi.stubGlobal('fetch', (url: string, init?: RequestInit) => {
      calls.push({ url, init })
      return Promise.resolve(
        new Response(JSON.stringify({ id: 'abc', url: '/app/moo/api/share/poster/abc.png' }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      )
    })
    const up = await uploadPoster('/app/moo/api/share/poster', blob)
    expect(up).toEqual({ url: '/app/moo/api/share/poster/abc.png', id: 'abc' })
    expect(calls[0].init?.method).toBe('POST')
    expect((calls[0].init?.headers as Record<string, string>)['Content-Type']).toBe('application/octet-stream')
    // 0.6.641：不带 X-Moo-Admin（真机上带该头会被面板网关 403；后端改 requireAdminNoCsrf）
    expect((calls[0].init?.headers as Record<string, string>)['X-Moo-Admin']).toBeUndefined()
  })

  it('网关前缀：后端只回 /api/… 时，图片地址要拼到上传端点前缀下（0.6.623 真机破图回归）', async () => {
    vi.stubGlobal('fetch', () =>
      Promise.resolve(
        new Response(JSON.stringify({ id: 'abc', url: '/api/share/poster/abc.png' }), { status: 200 }),
      ),
    )
    const up = await uploadPoster('/app/moo/api/share/poster', blob)
    expect(up?.url).toBe('/app/moo/api/share/poster/abc.png')
  })

  it('HTTP 非 2xx / 非 JSON / 网络异常一律返回 null（调用方回落 dataURL）', async () => {
    vi.stubGlobal('fetch', () => Promise.resolve(new Response('nope', { status: 500 })))
    expect(await uploadPoster('/x', blob)).toBeNull()

    vi.stubGlobal('fetch', () => Promise.resolve(new Response('not json', { status: 200 })))
    expect(await uploadPoster('/x', blob)).toBeNull()

    vi.stubGlobal('fetch', () => Promise.reject(new Error('offline')))
    expect(await uploadPoster('/x', blob)).toBeNull()
  })
})

describe('uploadPosterDetailed（0.6.639 失败原因可见）', () => {
  const png = new Blob([new Uint8Array([0x89, 0x50, 0x4e, 0x47])], { type: 'image/png' })
  const jpg = new Blob([new Uint8Array([0xff, 0xd8, 0xff, 0xe0])], { type: 'image/jpeg' })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('403 → reason=http-403，且带上 status（真机就是网关层拒掉上传）', async () => {
    vi.stubGlobal('fetch', () => Promise.resolve(new Response('forbidden', { status: 403 })))
    const r = await uploadPosterDetailed('/app/moo/api/share/poster', png)
    expect(r).toMatchObject({ ok: false, status: 403, reason: 'http-403' })
    expect(r.url).toBeUndefined()
  })

  it('fetch 抛异常 → reason=network', async () => {
    vi.stubGlobal('fetch', () => Promise.reject(new TypeError('Failed to fetch')))
    expect(await uploadPosterDetailed('/x', png)).toEqual({ ok: false, reason: 'network' })
  })

  it('200 但不是 JSON → reason=bad-json', async () => {
    vi.stubGlobal('fetch', () => Promise.resolve(new Response('<html>gateway</html>', { status: 200 })))
    expect(await uploadPosterDetailed('/x', png)).toMatchObject({ ok: false, reason: 'bad-json' })
  })

  it('JPEG 上传：0.6.640 起统一用 application/octet-stream（绕网关按图片类型拦 body），地址后缀跟后端返回的 .jpg', async () => {
    const calls: RequestInit[] = []
    vi.stubGlobal('fetch', (_u: string, init?: RequestInit) => {
      calls.push(init || {})
      return Promise.resolve(
        new Response(JSON.stringify({ id: 'abc', url: '/api/share/poster/abc.jpg' }), { status: 200 }),
      )
    })
    const r = await uploadPosterDetailed('/app/moo/api/share/poster', jpg)
    expect(r).toMatchObject({ ok: true, id: 'abc', url: '/app/moo/api/share/poster/abc.jpg' })
    expect((calls[0].headers as Record<string, string>)['Content-Type']).toBe('application/octet-stream')
  })

  it('成功但缺 id/url → bad-json（不返回半成品地址）', async () => {
    vi.stubGlobal('fetch', () => Promise.resolve(new Response('{}', { status: 200 })))
    expect(await uploadPosterDetailed('/x', png)).toMatchObject({ ok: false, reason: 'bad-json' })
  })
})

describe('0.6.633 系统分享（Web Share API Level 2）', () => {
  const setNav = (obj: Record<string, unknown>) => {
    for (const [k, v] of Object.entries(obj)) {
      Object.defineProperty(navigator, k, { value: v, configurable: true })
    }
  }
  afterEach(() => {
    delete (navigator as unknown as Record<string, unknown>).share
    delete (navigator as unknown as Record<string, unknown>).canShare
  })

  it('环境没有 share/canShare 时不显示分享入口', () => {
    expect(canSharePoster()).toBe(false)
  })

  it('必须 canShare({files}) 为真才算支持（只支持 url 不算）', () => {
    setNav({ share: async () => {}, canShare: () => true })
    expect(canSharePoster()).toBe(true)
    setNav({ share: async () => {}, canShare: () => false })
    expect(canSharePoster()).toBe(false)
  })

  it('成功 / 用户取消 / 真失败 三种结果分开', async () => {
    setNav({ share: async () => {} })
    expect(await sharePosterBlob(new Blob(['x'], { type: 'image/png' }), 'a.png', 't')).toBe('shared')

    setNav({
      share: async () => {
        throw Object.assign(new Error('cancel'), { name: 'AbortError' })
      },
    })
    expect(await sharePosterBlob(new Blob(['x']), 'a.png', 't')).toBe('canceled')

    setNav({
      share: async () => {
        throw new Error('boom')
      },
    })
    expect(await sharePosterBlob(new Blob(['x']), 'a.png', 't')).toBe('failed')
  })

  it('原生桥探针只回键名:类型，不带值、不回无关键', () => {
    // 单测跑在 node 环境：直接造一个 window 替身，避免依赖 jsdom
    const w: Record<string, unknown> = {
      FNOSBridge: { saveToAlbum: 1 },
      someUnrelatedKey: 1,
      webkit: { messageHandlers: { fnSaveImage: {} } },
      onwebkitanimationend: {},
    }
    vi.stubGlobal('window', w)
    try {
      const keys = probeBridgeKeys()
      expect(keys).toContain('FNOSBridge:object')
      // 关键项必须排在最前（后端日志对 p 只留 240 字）
      expect(keys[0]).toBe('webkit.mh:fnSaveImage')
      // Chromium 自带的 webkit 动画属性不该挤占名额
      expect(keys.some((k) => k.startsWith('onwebkitanimation'))).toBe(false)
      expect(keys.some((k) => k.includes('saveToAlbum'))).toBe(false)
      expect(keys.some((k) => k.startsWith('someUnrelatedKey'))).toBe(false)
    } finally {
      vi.unstubAllGlobals()
    }
  })
  it('0.6.638 深探针回「对象:类型(方法名)」，不带下划线私有项', () => {
    const w: Record<string, unknown> = {
      FNOSBridge: { saveToAlbum: () => 1, _secret: 2 },
      unrelated: 1,
    }
    vi.stubGlobal('window', w)
    try {
      const keys = probeDeepKeys()
      expect(keys.join(',')).toContain('FNOSBridge:object(saveToAlbum)')
      expect(keys.join(',')).not.toContain('_secret')
      expect(keys.join(',')).not.toContain('unrelated')
    } finally {
      vi.unstubAllGlobals()
    }
  })

})


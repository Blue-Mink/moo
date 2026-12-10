import React, { useEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { Copy, Download, Loader2, Share2, X } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import type { AppInfo } from '@/api/client'
import { buildCopyText, buildPosterData, type PosterData } from '@/lib/sharePosterData'
import { renderSharePoster } from '@/lib/sharePosterCanvas'
import { canSharePoster, canvasToBlob, downloadBlob, downloadUrl, isMobileDevice, posterDownloadSrc, posterFilename, reportShareDiag, sharePosterBlob, uploadPosterDetailed, type ShareAction } from '@/lib/sharePosterExport'
import { apiUrl } from '@/api/base'

/**
 * 0.6.618 应用分享海报弹窗（用户 2026-12-08：生成带二维码的海报保存到手机/电脑）。
 *
 * 交互（0.6.648，用户令）：预览 3:4 海报 →「保存」直接下载成文件，不再弹整屏卡片；
 * 点海报图片才进整屏页（截屏 / 长按保存）；另有「复制文案」与（支持的浏览器上）「分享」。
 *  - 复制文案改成「先同步 execCommand → 再 async clipboard → 最后把文案显示出来」，
 *    并保证用户一定能看到文字（此前在飞牛 App 里复制出来是空的）。
 *  - 每次走到哪条分支都上报 `/api/share/diag` 一行日志，便于定位真机行为。
 */
const SharePosterDialog: React.FC<{
  app: AppInfo
  open: boolean
  onOpenChange: (v: boolean) => void
}> = ({ app, open, onOpenChange }) => {
  const canvasRef = useRef<HTMLCanvasElement | null>(null)
  // 复制用的隐藏 textarea：必须放在**本弹窗内部**。放到 document.body 时，
  // 外层详情弹窗的焦点陷阱会把焦点抢回去，execCommand 拷到的是空内容
  // （0.6.625 实测：剪贴板里只有一个换行 → 用户「复制出来是空的」）。
  const copyRef = useRef<HTMLDivElement | null>(null)
  const [data, setData] = useState<PosterData | null>(null)
  const [ready, setReady] = useState(false)
  const [busy, setBusy] = useState<'save' | 'share' | null>(null)
  // 0.6.636：全屏截屏模式——飞牛 App 的 WebView 没有分享/剪贴板/原生桥，
  // 系统相册唯一能收到图的方式就是用户自己截屏，所以给一个干净的整屏海报。
  const [fullOpen, setFullOpen] = useState(false)
  // 0.6.637：全屏直接用 canvas 现取 dataURL，不依赖上传结果（点海报即可截屏）。
  // 0.6.638：整屏底部提示 1 秒后自动淡出，截屏就是干净海报
  const [hintFade, setHintFade] = useState(false)
  const [fullSrc, setFullSrc] = useState('')
  // 自动复制失败时才把文案展开给人手动长按复制（正常情况全程隐藏）
  const [copyFail, setCopyFail] = useState(false)
  const mobile = isMobileDevice()
  // 0.6.650：iOS（含 iPadOS 桌面 UA）没有「保存到相册」的下载通道，标准做法是长按图片
  // 选「存储到照片」；Android/桌面才提示截屏。
  const ios = useMemo(() => {
    if (typeof navigator === 'undefined') return false
    const ua = navigator.userAgent || ''
    return /iPhone|iPad|iPod/.test(ua) || ((navigator.maxTouchPoints ?? 0) > 1 && /Macintosh/.test(ua))
  }, [])
  // 0.6.633：只有 https 安全上下文 + 支持 Web Share(files) 的环境才有「分享」按钮
  const canShare = useMemo(() => canSharePoster(), [])
  const copyText = useMemo(() => (data ? buildCopyText(data) : ''), [data])
  const diag = (a: ShareAction, p: string, ok: boolean, e = '') =>
    reportShareDiag(apiUrl('/api/share/diag'), a, p, ok, e)

  useEffect(() => {
    if (!open) return
    // 0.6.633 探针：每次打开报一行，判定飞牛 App WebView 有没有原生桥（
    // 有桥才可能「点一下直接存相册」，没有就只能靠长按/下载）。只报键名，不报值。
    const canvas = canvasRef.current
    if (!canvas) return
    let alive = true
    const d = buildPosterData(app)
    setData(d)
    setReady(false)
    setCopyFail(false)
    renderSharePoster(canvas, d)
      .then(() => alive && setReady(true))
      .catch(() => alive && setReady(true))
    return () => {
      alive = false
    }
  }, [open, app])
  const blobOrToast = async (): Promise<Blob | null> => {
    const canvas = canvasRef.current
    if (!canvas) return null
    try {
      return await canvasToBlob(canvas)
    } catch {
      toast.error('导出图片失败，请重试')
      return null
    }
  }

  /**
   * 0.6.633：系统分享。手机浏览器（https）上一步到位：系统面板里既能
   * 「保存到相册」也能直接发微信/QQ；飞牛 App WebView 不支持时这个按钮不出现。
   */
  const handleShare = async () => {
    if (!data) return
    setBusy('share')
    try {
      const blob = await blobOrToast()
      if (!blob) return
      const r = await sharePosterBlob(blob, posterFilename(data.name), copyText)
      diag('share', r, r !== 'failed')
      if (r === 'shared') toast.success('已打开系统分享：可「保存到相册」或直接发给好友')
      else if (r === 'failed') toast.error('系统分享没成功，可改用「保存」')
    } finally {
      setBusy(null)
    }
  }

  /**
   * 0.6.648 / 0.6.649（用户令）：点「保存」= 直接下载成文件，**不弹整屏卡片**。
   * 真机 15:32 证据：blob: 地址在飞牛 App WebView 里静默无效（diag `p="blob" ok=true`
   * 但用户拿不到文件）。故 0.6.649 改成「上传换真实地址 → 带 download=1 触发下载」，
   * 真实同源地址才会被 App 的下载通道接管；上传失败再退回本地 blob。
   */
  const handleSave = async () => {
    if (!data) return
    const canvas = canvasRef.current
    if (!canvas) return
    const name = posterFilename(data.name, 'jpg')
    setBusy('save')
    try {
      const jpg = await canvasToBlob(canvas, 'image/jpeg', 0.92)
      const up = await uploadPosterDetailed(apiUrl('/api/share/poster'), jpg, 'image/jpeg', 'PUT')
      if (up?.ok && up.url) {
        diag('save', 'put-jpg', true)
        downloadUrl(posterDownloadSrc(up.url, data.name), name)
        toast.success('海报已开始下载', {
          description: '没看到文件？到「下载」目录查看，或点海报整屏截屏保存',
        })
      } else {
        downloadBlob(jpg, name)
        diag('save', 'blob', true, up?.reason || 'no-upload')
        toast.success('海报已开始下载', {
          description: '没看到文件？到「下载」目录查看，或点海报整屏截屏保存',
        })
      }
    } catch {
      diag('save', 'blob', false, 'export-failed')
      toast.error('导出图片失败，请重试')
    } finally {
      setBusy(null)
    }
  }

  /**
   * 同步复制：WebView 里唯一稳的通道，必须在点击手势内同步执行。
   * 用弹窗内部那个隐藏 textarea（焦点不会被外层弹窗抢走），拷完核对选区长度。
   */
  // 选中「页面文本」而不是表单控件里的文本再 copy。
  // 实测：弹窗的焦点陷阱会把焦点抢回按钮，textarea 方案 execCommand 返回 true
  // 但剪贴板只拿到一个换行；改成 Range 选中普通文本节点后复制即可拿到全文
  // （桌面 Chromium 与 Android WebView 同引擎，行为一致）。
  const selectCopyText = (): boolean => {
    const el = copyRef.current
    const sel = window.getSelection()
    if (!el || !sel) return false
    const range = document.createRange()
    range.selectNodeContents(el)
    sel.removeAllRanges()
    sel.addRange(range)
    return String(sel).length > 0
  }

  const execCopy = (text: string): boolean => {
    try {
      if (!selectCopyText()) return false
      if (String(window.getSelection()).length < text.length) return false
      const ok = document.execCommand('copy')
      window.getSelection()?.removeAllRanges()
      return ok
    } catch {
      return false
    }
  }

  const handleCopy = () => {
    if (!data) return
    const text = copyText
    if (execCopy(text)) {
      diag('copy', 'exec', true)
      toast.success(data.link ? '文案已复制（含项目链接）' : '文案已复制')
      return
    }
    const clip = typeof navigator !== 'undefined' ? navigator.clipboard : undefined
    if (clip?.writeText) {
      clip
        .writeText(text)
        .then(() => {
          diag('copy', 'clipboard', true)
          toast.success(data.link ? '文案已复制（含项目链接）' : '文案已复制')
        })
        .catch((e: unknown) => {
          diag('copy', 'clipboard', false, String(e))
          setCopyFail(true)
          toast.error('自动复制没成功：文案已展开，长按可手动复制')
        })
      return
    }
    diag('copy', 'none', false, 'no-clipboard')
    setCopyFail(true)
    toast.error('自动复制没成功：文案已展开，长按可手动复制')
  }
  // Esc 关闭（详情弹窗同样吃 Esc，这里先关分享层）
  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopPropagation()
        if (fullOpen) setFullOpen(false)
        else onOpenChange(false)
      }
    }
    window.addEventListener('keydown', onKey, true)
    return () => window.removeEventListener('keydown', onKey, true)
  }, [open, onOpenChange, fullOpen])

  // 关弹窗时顺手退出全屏，避免下次打开还停在整屏
  useEffect(() => {
    if (!open) setFullOpen(false)
  }, [open])

  // 0.6.640：进入整屏 1 秒后提示自动淡出（800ms 过渡），截屏只剩海报本体。
  useEffect(() => {
    if (!fullOpen) {
      setHintFade(false)
      return
    }
    const t = window.setTimeout(() => setHintFade(true), 1000)
    return () => window.clearTimeout(t)
  }, [fullOpen])

  if (!open) return null

  return createPortal(
    <div
      className="fixed inset-0 z-[120] flex items-center justify-center bg-black/70 p-4 pointer-events-auto"
      // 独立 portal 层：拦掉 pointerdown，避免触发详情弹窗的「外点关闭」
      onPointerDown={(e) => {
        e.stopPropagation()
        if (e.target === e.currentTarget) onOpenChange(false)
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label={`分享 ${app.display_name || app.appname}`}
        className="max-h-[92vh] w-full max-w-[540px] overflow-auto rounded-2xl border border-border/60 bg-card p-4 shadow-2xl sm:p-5"
      >
        <div className="mb-3 flex items-center justify-between gap-2">
          <h3 className="text-base font-medium">分享「{app.display_name || app.appname}」</h3>
          <button
            type="button"
            onClick={() => onOpenChange(false)}
            aria-label="关闭分享"
            className="h-7 w-7 inline-flex items-center justify-center rounded-full text-muted-foreground hover:text-foreground hover:bg-muted"
          >
            <X className="h-4 w-4" />
          </button>
        </div>
        {/* 0.6.631（用户实报「点保存会跳闪」）：预览区固定 3:4 高，
            图片加载期间背后仍有 canvas，既不会空白闪一下，也不会因为高度变化把弹窗顶跳位。
            0.6.648：点图片 = 进整屏截屏页（与「保存」按钮分开）。 */}
        <button
          type="button"
          onClick={() => {
            const src = canvasRef.current?.toDataURL('image/png') || ''
            if (!src) return
            setFullSrc(src)
            setFullOpen(true)
            diag('save', 'fullscreen', true)
          }}
          aria-label="全屏查看海报（可截屏保存到相册）"
          className="relative mx-auto block w-full max-w-[380px] cursor-zoom-in"
          style={{ aspectRatio: '3 / 4' }}
        >
          <canvas
            ref={canvasRef}
            aria-label="应用分享海报预览"
            className="absolute inset-0 h-full w-full rounded-xl border border-border/50 shadow-lg bg-slate-900/90"
          />
        </button>
        {mobile && (
          <p className="mt-2 text-center text-xs text-muted-foreground">
            {ios ? '想存相册？点海报全屏 → 长按图片「存储到照片」' : '想存相册？点海报全屏 → 截屏'}
          </p>
        )}
        <div className="grid grid-cols-2 gap-2">
          {canShare && (
            <Button onClick={handleShare} disabled={!ready || busy !== null}>
              {busy === 'share' ? <Loader2 className="h-4 w-4 animate-spin" /> : <Share2 className="h-4 w-4" />}
              分享
            </Button>
          )}
          <Button variant={canShare ? 'outline' : 'default'} onClick={handleSave} disabled={!ready || busy !== null}>
            {busy === 'save' ? <Loader2 className="h-4 w-4 animate-spin" /> : <Download className="h-4 w-4" />}
            保存
          </Button>
          <Button className={canShare ? 'col-span-2' : ''} variant="outline" onClick={handleCopy} disabled={!ready}>
            <Copy className="h-4 w-4" />
            复制文案
          </Button>
        </div>
        {copyFail ? (
          <div className="mt-3">
            <p className="text-xs leading-relaxed text-muted-foreground">
              长按下面文字 → 全选 → 复制：
            </p>
            <div
              ref={copyRef}
              role="textbox"
              aria-readonly="true"
              tabIndex={0}
              onClick={() => selectCopyText()}
              className="mt-1 max-h-28 select-text overflow-auto whitespace-pre-wrap break-words rounded-lg border border-border/60 bg-muted/30 p-2 text-xs leading-relaxed"
            >
              {copyText}
            </div>
          </div>
        ) : (
          // 常驻但不显示：复制时用 Range 选中这段文本即可拿到全文
          <div ref={copyRef} aria-hidden="true" className="sr-only">
            {copyText}
          </div>
        )}
        <p className="mt-3 text-xs text-muted-foreground leading-relaxed">
          {data?.tone === 'official'
            ? '官方应用没有开源主页：二维码扫出的是应用名，朋友在飞牛 NAS「应用中心」搜索即可安装。'
            : '二维码指向该项目的 GitHub 主页，扫码可直接查看源码与文档。'}
        </p>
      </div>

      {/* 0.6.636 全屏截屏层：整屏只留海报 + 一行提示，用户按系统截屏即可入相册 */}
      {fullOpen && fullSrc && (
        <div
          role="dialog"
          aria-label="海报全屏"
          className="fixed inset-0 z-[130] flex flex-col bg-[linear-gradient(180deg,#0A0E20,#181030)]"
          onClick={() => setFullOpen(false)}
        >
          <div className="flex flex-1 items-center justify-center overflow-hidden">
            <img
              src={fullSrc}
              alt="应用分享海报全屏"
              draggable={false}
              onClick={(e) => e.stopPropagation()}
              onContextMenu={(e) => e.stopPropagation()}
              className="max-h-full max-w-full select-auto object-contain"
              style={{ WebkitTouchCallout: 'default', WebkitUserSelect: 'auto' }}
            />
          </div>
          <div
            className="px-4 pb-[max(16px,env(safe-area-inset-bottom))] pt-3 text-center"
            onClick={(e) => e.stopPropagation()}
            style={{ opacity: hintFade ? 0 : 1, transition: 'opacity 800ms ease' }}
          >
            <p className="text-sm text-slate-200">
              {ios ? '长按图片 →「存储到照片」，也可直接截屏' : '截屏即可保存到相册，截完可直接分享'}
            </p>
            <p className="mt-1 text-xs text-slate-400">点背景关闭</p>
          </div>
        </div>
      )}
    </div>,
    document.body,
  )
}

export default SharePosterDialog




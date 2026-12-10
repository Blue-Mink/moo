import type { PosterData } from './sharePosterData'

/** 0.6.618 应用分享海报：1080×1440（3:4）Canvas 绘制。
 *
 * 配色/版式与设计样张一致：深色极光底 + 圆角图标 + 白卡二维码 + 品牌页脚。
 * 图标与二维码都走同源端点（asset 代理 / api/share/qr），因此 canvas 不会被
 * 跨域图片污染，`toBlob` 可正常导出。
 */
export const POSTER_W = 1080
export const POSTER_H = 1440

const FONT = '-apple-system, "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Noto Sans SC", system-ui, sans-serif'
const INK = '#FFFFFF'
const MUTED = '#CBD5E1'
const DIM = '#94A3B8'
const ACCENT = '#A5B4FC'

function loadImage(src: string): Promise<HTMLImageElement | null> {
  return new Promise((resolve) => {
    const img = new Image()
    img.onload = () => resolve(img)
    img.onerror = () => resolve(null)
    img.src = src
  })
}

function roundRect(ctx: CanvasRenderingContext2D, x: number, y: number, w: number, h: number, r: number) {
  const rr = Math.min(r, w / 2, h / 2)
  ctx.beginPath()
  ctx.moveTo(x + rr, y)
  ctx.arcTo(x + w, y, x + w, y + h, rr)
  ctx.arcTo(x + w, y + h, x, y + h, rr)
  ctx.arcTo(x, y + h, x, y, rr)
  ctx.arcTo(x, y, x + w, y, rr)
  ctx.closePath()
}

function setFont(ctx: CanvasRenderingContext2D, size: number, weight = 400) {
  ctx.font = `${weight} ${size}px ${FONT}`
}

/** 按可用宽度折行，最多 maxLines 行，末行超出补省略号。 */
export function wrapLines(ctx: CanvasRenderingContext2D, text: string, maxWidth: number, maxLines: number): string[] {
  if (!text) return []
  const lines: string[] = []
  let cur = ''
  for (const ch of Array.from(text)) {
    const next = cur + ch
    if (ctx.measureText(next).width > maxWidth && cur) {
      lines.push(cur)
      cur = ch
      if (lines.length === maxLines) break
    } else {
      cur = next
    }
  }
  if (lines.length < maxLines && cur) lines.push(cur)
  if (lines.length === maxLines) {
    // 还有剩余内容 → 末行加省略号并裁到宽度内
    const consumed = lines.join('')
    if (consumed.length < text.length) {
      let last = lines[maxLines - 1]
      while (last && ctx.measureText(last + '…').width > maxWidth) last = last.slice(0, -1)
      lines[maxLines - 1] = last + '…'
    }
  }
  return lines
}

export async function renderSharePoster(canvas: HTMLCanvasElement, d: PosterData): Promise<void> {
  canvas.width = POSTER_W
  canvas.height = POSTER_H
  const ctx = canvas.getContext('2d')
  if (!ctx) return

  // 背景：深蓝紫 → 靛青
  const bg = ctx.createLinearGradient(0, 0, 0, POSTER_H)
  bg.addColorStop(0, '#0A0E20')
  bg.addColorStop(0.55, '#141033')
  bg.addColorStop(1, '#181030')
  ctx.fillStyle = bg
  ctx.fillRect(0, 0, POSTER_W, POSTER_H)

  // 两团光斑（screen 混合，接近样张的极光感）
  ctx.save()
  ctx.globalCompositeOperation = 'screen'
  const g1 = ctx.createRadialGradient(300, 240, 0, 300, 240, 380)
  g1.addColorStop(0, 'rgba(76,45,150,0.75)')
  g1.addColorStop(1, 'rgba(76,45,150,0)')
  ctx.fillStyle = g1
  ctx.fillRect(0, 0, POSTER_W, POSTER_H)
  const g2 = ctx.createRadialGradient(830, 1120, 0, 830, 1120, 420)
  g2.addColorStop(0, 'rgba(16,90,120,0.60)')
  g2.addColorStop(1, 'rgba(16,90,120,0)')
  ctx.fillStyle = g2
  ctx.fillRect(0, 0, POSTER_W, POSTER_H)
  ctx.restore()

  // 顶栏
  ctx.fillStyle = '#A78BFA'
  ctx.beginPath()
  ctx.arc(74, 78, 10, 0, Math.PI * 2)
  ctx.fill()
  setFont(ctx, 30, 700)
  ctx.fillStyle = 'rgba(226,232,240,0.94)'
  ctx.textAlign = 'left'
  ctx.textBaseline = 'middle'
  ctx.fillText('Moo 应用商店', 98, 79)

  const chip = d.tone === 'official' ? '官方应用' : '社区应用'
  setFont(ctx, 26, 400)
  const chipW = ctx.measureText(chip).width + 44
  ctx.fillStyle = 'rgba(255,255,255,0.10)'
  roundRect(ctx, POSTER_W - 64 - chipW, 58, chipW, 46, 23)
  ctx.fill()
  ctx.strokeStyle = 'rgba(255,255,255,0.16)'
  ctx.lineWidth = 1
  ctx.stroke()
  ctx.fillStyle = '#C4B5FD'
  ctx.fillText(chip, POSTER_W - 64 - chipW + 22, 81)

  ctx.textAlign = 'center'

  // 图标（加载失败 → 首字母色块，保证海报永远出得来）
  const ICON = 224
  const ix = (POSTER_W - ICON) / 2
  const iy = 168
  ctx.save()
  ctx.shadowColor = 'rgba(0,0,0,0.55)'
  ctx.shadowBlur = 40
  ctx.shadowOffsetY = 18
  ctx.fillStyle = 'rgba(15,23,42,0.9)'
  roundRect(ctx, ix, iy, ICON, ICON, 50)
  ctx.fill()
  ctx.restore()
  const icon = await loadImage(d.iconUrl)
  ctx.save()
  roundRect(ctx, ix, iy, ICON, ICON, 50)
  ctx.clip()
  if (icon) {
    ctx.drawImage(icon, ix, iy, ICON, ICON)
  } else {
    const hue = Array.from(d.name).reduce((h, c) => (h * 31 + c.charCodeAt(0)) % 360, 7)
    ctx.fillStyle = `hsl(${hue} 45% 32%)`
    ctx.fillRect(ix, iy, ICON, ICON)
    setFont(ctx, 104, 700)
    ctx.fillStyle = INK
    ctx.textBaseline = 'middle'
    ctx.fillText(d.name.charAt(0).toUpperCase(), POSTER_W / 2, iy + ICON / 2)
  }
  ctx.restore()

  ctx.textBaseline = 'middle'

  // 应用名（超宽自动缩字号）
  let nameSize = 64
  setFont(ctx, nameSize, 700)
  while (ctx.measureText(d.name).width > POSTER_W - 200 && nameSize > 34) {
    nameSize -= 2
    setFont(ctx, nameSize, 700)
  }
  ctx.fillStyle = INK
  ctx.fillText(d.name, POSTER_W / 2, 462)

  // 版本 + 来源
  setFont(ctx, 30, 400)
  ctx.fillStyle = DIM
  ctx.fillText(`${d.version ? 'v' + d.version : ''}${d.version ? '  ·  ' : ''}${d.sourceLabel}`, POSTER_W / 2, 556)

  // 描述两行
  setFont(ctx, 33, 400)
  ctx.fillStyle = MUTED
  const descLines = wrapLines(ctx, d.desc, POSTER_W - 240, 2)
  descLines.forEach((ln, i) => ctx.fillText(ln, POSTER_W / 2, 624 + i * 48))

  // 0.6.632（用户令）：二维码后面不要任何底板/外框，只留二维码本身的白底
  const qr = await loadImage(d.qrSrc ?? '')
  if (qr) {
    ctx.save()
    roundRect(ctx, POSTER_W / 2 - 150, 790, 300, 300, 8)
    ctx.clip()
    ctx.fillStyle = '#FFFFFF'
    ctx.fillRect(POSTER_W / 2 - 150, 790, 300, 300)
    ctx.drawImage(qr, POSTER_W / 2 - 150, 790, 300, 300)
    ctx.restore()
  }

  setFont(ctx, 31, 700)
  ctx.fillStyle = '#F1F5F9'
  ctx.fillText(d.qrCaption, POSTER_W / 2, 1208)
  setFont(ctx, 24, 400)
  ctx.fillStyle = ACCENT
  ctx.fillText(d.domain, POSTER_W / 2, 1252)

  ctx.strokeStyle = 'rgba(255,255,255,0.10)'
  ctx.lineWidth = 2
  ctx.beginPath()
  ctx.moveTo(240, 1300)
  ctx.lineTo(POSTER_W - 240, 1300)
  ctx.stroke()

  setFont(ctx, 24, 400)
  ctx.fillStyle = 'rgba(148,163,184,0.88)'
  ctx.fillText(d.tip, POSTER_W / 2, 1330)
  setFont(ctx, 21, 400)
  ctx.fillStyle = 'rgba(100,116,139,0.88)'
  ctx.fillText('来自 Moo · 飞牛 NAS 第三方应用中心', POSTER_W / 2, 1380)
}

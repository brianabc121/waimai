// A group order's poster (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ14): the
// brand and its logo on red, "拼单", in big letters the time and the place,
// the deadline and the fee, the link's QR and the store's line. Drawn here on
// a canvas and saved as a picture to print for a lobby; nothing is sent.
import QRCode from 'qrcode'
import { t } from '../../i18n'
import '../../groupRuns'

const RED = '#a02c20', CREAM = '#fbf3e6', GOLD = '#f4cf73', INK = '#3b1d14', MUTED = '#8a6a55'
const FONT = '"PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Noto Sans SC", system-ui, "Noto Sans Myanmar", "Noto Sans Khmer", sans-serif'

export interface RunPosterIn {
  brand: string; logo?: string; title: string; line: string; note: string; link: string; code: string
  // a place's poster (SJ32) says what its QR is for in its own words
  scan?: string; codeLine?: string
  // the store's 拼单码 (SJ31) is the customers' own group order: its line under the brand
  tag?: string
}

// lines: the text broken where it no longer fits, at most max lines (the
// last one cut with …); words stay whole where there are spaces
function lines(c: CanvasRenderingContext2D, text: string, width: number, max: number): string[] {
  const out: string[] = []
  let cur = ''
  const parts = text.match(/[\u3000-\u9fff\uff00-\uffef]|[^\s\u3000-\u9fff\uff00-\uffef]+|\s+/g) ?? []
  for (const p of parts) {
    const next = cur + p
    if (c.measureText(next.trim()).width <= width || !cur.trim()) { cur = next; continue }
    out.push(cur.trim()); cur = p.trimStart()
  }
  if (cur.trim()) out.push(cur.trim())
  if (out.length <= max) return out
  const kept = out.slice(0, max)
  let last = kept[max - 1]
  while (last && c.measureText(last + '…').width > width) last = last.slice(0, -1)
  kept[max - 1] = last + '…'
  return kept
}

// fit is one line that fits the width, its font shrunk down to min
function fit(c: CanvasRenderingContext2D, text: string, x: number, y: number, max: number, px: number, weight = 600, min = 14) {
  let size = px
  for (; size > min; size -= 2) {
    c.font = `${weight} ${size}px ${FONT}`
    if (c.measureText(text).width <= max) break
  }
  c.font = `${weight} ${size}px ${FONT}`
  c.fillText(text, x, y, max)
}

async function logoOf(src?: string): Promise<HTMLImageElement | null> {
  if (!src) return null
  const img = new Image()
  img.crossOrigin = 'anonymous'
  img.src = src
  try {
    await Promise.race([img.decode(), new Promise((_, no) => setTimeout(() => no(new Error('slow')), 3000))])
    return img
  } catch { return null }
}

const W = 874, QR = 440

function draw(p: RunPosterIn, qr: HTMLImageElement, logo: HTMLImageElement | null): string {
  const probe = document.createElement('canvas').getContext('2d')!
  probe.font = `700 58px ${FONT}`
  const title = lines(probe, p.title, W - 120, 3)
  probe.font = `400 28px ${FONT}`
  const note = p.note ? lines(probe, p.note, W - 140, 2) : []
  const titleTop = 300, titleH = title.length * 74
  const lineY = titleTop + titleH + 26
  const noteTop = lineY + 58 + 24
  const qrTop = (note.length ? noteTop + note.length * 40 : lineY + 58) + 50
  const h = qrTop + QR + 170
  const cv = document.createElement('canvas')
  cv.width = W; cv.height = h
  const c = cv.getContext('2d')!
  c.textAlign = 'center'; c.textBaseline = 'middle'
  c.direction = document.documentElement.dir === 'rtl' ? 'rtl' : 'ltr'
  c.fillStyle = CREAM; c.fillRect(0, 0, W, h)
  // the red head: the logo, the brand, "拼单 · 商家发起 · 各付各的"
  c.fillStyle = RED; c.fillRect(0, 0, W, 240)
  const side = 96, lx = (W - side) / 2, ly = 26
  c.fillStyle = '#fff'; c.beginPath(); c.roundRect(lx - 4, ly - 4, side + 8, side + 8, 26); c.fill()
  if (logo) {
    c.save(); c.beginPath(); c.roundRect(lx, ly, side, side, 22); c.clip()
    c.drawImage(logo, lx, ly, side, side); c.restore()
  } else {
    c.fillStyle = RED; fit(c, [...p.brand][0] ?? '', W / 2, ly + side / 2 + 2, side, 52, 700)
  }
  c.fillStyle = '#fff'; fit(c, p.brand, W / 2, 164, W - 80, 40, 700)
  c.fillStyle = GOLD; fit(c, p.tag ?? t('gr.ps.tag'), W / 2, 212, W - 80, 26, 600)
  // the time and the place, as big as they go
  c.fillStyle = INK; c.font = `700 58px ${FONT}`
  title.forEach((l, i) => c.fillText(l, W / 2, titleTop + i * 74 + 30, W - 100))
  // the deadline and the fee on gold
  c.font = `600 30px ${FONT}`
  const lw = Math.min(W - 120, c.measureText(p.line).width + 80)
  c.fillStyle = GOLD; c.beginPath(); c.roundRect((W - lw) / 2, lineY, lw, 58, 29); c.fill()
  c.fillStyle = RED; fit(c, p.line, W / 2, lineY + 30, lw - 40, 30, 600)
  if (note.length) {
    c.fillStyle = MUTED; c.font = `400 28px ${FONT}`
    note.forEach((l, i) => c.fillText(l, W / 2, noteTop + 20 + i * 40, W - 120))
  }
  // the link's QR on white
  c.fillStyle = '#fff'; c.beginPath(); c.roundRect((W - QR) / 2 - 22, qrTop - 22, QR + 44, QR + 44, 24); c.fill()
  c.drawImage(qr, (W - QR) / 2, qrTop, QR, QR)
  c.fillStyle = INK; fit(c, p.scan ?? t('gr.ps.scan'), W / 2, qrTop + QR + 72, W - 80, 30, 600)
  c.fillStyle = MUTED; fit(c, p.codeLine ?? t('gr.ps.code', { code: p.code }), W / 2, qrTop + QR + 120, W - 80, 22, 400)
  return cv.toDataURL('image/png')
}

// drawRunPoster draws the poster as a picture (a data URL).
export async function drawRunPoster(p: RunPosterIn): Promise<string> {
  const qr = new Image()
  qr.src = await QRCode.toDataURL(p.link, { width: QR, margin: 1, color: { dark: INK, light: '#ffffff' } })
  await qr.decode()
  const logo = await logoOf(p.logo)
  try { return draw(p, qr, logo) } catch (e) {
    // a logo the browser lets show but not save: the poster without it
    if (logo) return draw(p, qr, null)
    throw e
  }
}

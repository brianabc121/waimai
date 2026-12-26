// The group code's poster (docs/CUSTOMER_GROUP_DESIGN.md §7.1, §16): an A5
// table sticker and a square sticker for takeaway bags, drawn here on a
// canvas and saved as a picture: the brand, "scan to join", the joining gift,
// the code's QR and the code itself. Nothing is sent to the server.
import QRCode from 'qrcode'
import { extend, t } from '../../i18n'

export type PosterSize = 'a5' | 'bag'
// A5 at 150 dpi; the bag sticker 80 mm square at the same
const SIZES: Record<PosterSize, [number, number]> = { a5: [874, 1240], bag: [472, 472] }
export const RED = '#a02c20', CREAM = '#fbf3e6', GOLD = '#f4cf73', INK = '#3b1d14'
const FONT = '"PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Noto Sans SC", system-ui, "Noto Sans Myanmar", "Noto Sans Khmer", sans-serif'

export interface PosterIn { size: PosterSize; brand: string; group: string; gift: string; link: string; code: string }

// fit is a line that fits the width, shrinking the font down to min
export function fit(c: CanvasRenderingContext2D, text: string, x: number, y: number, max: number, px: number, weight = 600, min = 14) {
  let size = px
  for (; size > min; size -= 2) {
    c.font = `${weight} ${size}px ${FONT}`
    if (c.measureText(text).width <= max) break
  }
  c.font = `${weight} ${size}px ${FONT}`
  c.fillText(text, x, y, max)
}

export async function drawPoster(p: PosterIn): Promise<string> {
  const [w, h] = SIZES[p.size]
  const cv = document.createElement('canvas')
  cv.width = w; cv.height = h
  const c = cv.getContext('2d')!
  c.textAlign = 'center'; c.textBaseline = 'middle'
  c.fillStyle = CREAM; c.fillRect(0, 0, w, h)
  const qrSide = p.size === 'a5' ? 520 : 260
  const qr = new Image()
  qr.src = await QRCode.toDataURL(p.link, { width: qrSide, margin: 1, color: { dark: INK, light: '#ffffff' } })
  await qr.decode()

  if (p.size === 'a5') {
    // the red head with the brand
    c.fillStyle = RED; c.fillRect(0, 0, w, 230)
    c.fillStyle = '#fff'; fit(c, p.brand, w / 2, 90, w - 80, 64, 700)
    c.fillStyle = GOLD; fit(c, t('grpd.ps.join'), w / 2, 170, w - 80, 40, 600)
    // the gift
    if (p.gift) {
      c.fillStyle = GOLD; c.beginPath(); c.roundRect(70, 270, w - 140, 96, 48); c.fill()
      c.fillStyle = RED; fit(c, t('grpd.ps.gift', { what: p.gift }), w / 2, 318, w - 180, 40, 700)
    }
    const y = p.gift ? 410 : 350
    c.fillStyle = '#fff'; c.beginPath(); c.roundRect((w - qrSide) / 2 - 24, y - 24, qrSide + 48, qrSide + 48, 24); c.fill()
    c.drawImage(qr, (w - qrSide) / 2, y, qrSide, qrSide)
    c.fillStyle = INK; fit(c, p.group, w / 2, y + qrSide + 70, w - 100, 34, 600)
    c.fillStyle = '#8a6a55'; fit(c, t('grpd.ps.scan'), w / 2, y + qrSide + 120, w - 100, 26, 400)
    fit(c, t('grpd.ps.code', { code: p.code }), w / 2, h - 50, w - 100, 24, 400)
  } else {
    c.fillStyle = RED; c.fillRect(0, 0, w, 86)
    c.fillStyle = '#fff'; fit(c, p.brand, w / 2, 32, w - 40, 30, 700)
    c.fillStyle = GOLD; fit(c, p.gift ? t('grpd.ps.gift', { what: p.gift }) : t('grpd.ps.join'), w / 2, 66, w - 40, 20, 600)
    c.drawImage(qr, (w - qrSide) / 2, 104, qrSide, qrSide)
    c.fillStyle = INK; fit(c, t('grpd.ps.scan'), w / 2, 104 + qrSide + 30, w - 40, 20, 600)
    c.fillStyle = '#8a6a55'; fit(c, p.code, w / 2, h - 22, w - 40, 16, 400)
  }
  return cv.toDataURL('image/png')
}

// ---- the share card (2026-12-20) ----
// ShareIn is the group's QR card the store or a member saves and sends to
// friends: the brand on red, the group, the joining gift, the code's QR and
// how to scan it. line is the line under the group's name (its members).
export interface ShareIn { brand: string; logo?: string; group: string; line: string; gift: string; link: string; code: string }

// the brand's logo when the browser may draw it (same site, or a server that
// allows it); none, and the card has the brand's first letter instead
export async function logoOf(src?: string): Promise<HTMLImageElement | null> {
  if (!src) return null
  const img = new Image()
  img.crossOrigin = 'anonymous'
  img.src = src
  try {
    await Promise.race([img.decode(), new Promise((_, no) => setTimeout(() => no(new Error('slow')), 3000))])
    return img
  } catch { return null }
}

const CARD_W = 720, CARD_QR = 440

function drawCard(p: ShareIn, qr: HTMLImageElement, logo: HTMLImageElement | null): string {
  const w = CARD_W
  const qrTop = p.gift ? 444 : 370
  const h = qrTop + CARD_QR + 190
  const cv = document.createElement('canvas')
  cv.width = w; cv.height = h
  const c = cv.getContext('2d')!
  c.textAlign = 'center'; c.textBaseline = 'middle'
  c.direction = document.documentElement.dir === 'rtl' ? 'rtl' : 'ltr'
  c.fillStyle = CREAM; c.fillRect(0, 0, w, h)
  // the red head: the logo, the brand and "scan to join"
  c.fillStyle = RED; c.fillRect(0, 0, w, 232)
  const side = 96, lx = (w - side) / 2, ly = 26
  c.fillStyle = '#fff'; c.beginPath(); c.roundRect(lx - 4, ly - 4, side + 8, side + 8, 26); c.fill()
  if (logo) {
    c.save(); c.beginPath(); c.roundRect(lx, ly, side, side, 22); c.clip()
    c.drawImage(logo, lx, ly, side, side); c.restore()
  } else {
    c.fillStyle = RED; fit(c, [...p.brand][0] ?? '', w / 2, ly + side / 2 + 2, side, 52, 700)
  }
  c.fillStyle = '#fff'; fit(c, p.brand, w / 2, 160, w - 80, 36, 700)
  c.fillStyle = GOLD; fit(c, t('grpd.ps.join'), w / 2, 205, w - 80, 24, 600)
  // the group
  c.fillStyle = INK; fit(c, p.group, w / 2, 276, w - 80, 38, 700)
  c.fillStyle = '#8a6a55'; fit(c, p.line, w / 2, 318, w - 80, 22, 400)
  if (p.gift) {
    c.fillStyle = GOLD; c.beginPath(); c.roundRect(90, 346, w - 180, 64, 32); c.fill()
    c.fillStyle = RED; fit(c, t('grpd.ps.gift', { what: p.gift }), w / 2, 379, w - 220, 28, 700)
  }
  // the code's QR on white
  c.fillStyle = '#fff'; c.beginPath(); c.roundRect((w - CARD_QR) / 2 - 22, qrTop - 22, CARD_QR + 44, CARD_QR + 44, 24); c.fill()
  c.drawImage(qr, (w - CARD_QR) / 2, qrTop, CARD_QR, CARD_QR)
  c.fillStyle = INK; fit(c, t('grpd.ps.scan_card'), w / 2, qrTop + CARD_QR + 72, w - 80, 28, 600)
  c.fillStyle = '#8a6a55'; fit(c, t('grpd.ps.code', { code: p.code }), w / 2, qrTop + CARD_QR + 122, w - 80, 22, 400)
  return cv.toDataURL('image/png')
}

// drawShareCard draws the card as a picture (a data URL); nothing is sent.
export async function drawShareCard(p: ShareIn): Promise<string> {
  const qr = new Image()
  qr.src = await QRCode.toDataURL(p.link, { width: CARD_QR, margin: 1, color: { dark: INK, light: '#ffffff' } })
  await qr.decode()
  const logo = await logoOf(p.logo)
  try { return drawCard(p, qr, logo) } catch (e) {
    // a logo the browser lets show but not save: the card without it
    if (logo) return drawCard(p, qr, null)
    throw e
  }
}

extend({
  'grpd.ps.title': ['群码海报', 'Group code posters'],
  'grpd.ps.a5': ['A5 桌贴', 'A5 table sticker'],
  'grpd.ps.bag': ['外卖袋贴纸', 'Takeaway bag sticker'],
  'grpd.ps.join': ['扫码加入粉丝群', 'Scan to join our group'],
  'grpd.ps.gift': ['进群送 {what}', 'Join and get {what}'],
  'grpd.ps.scan': ['手机相机扫一扫就能进', 'Scan with a phone camera'],
  'grpd.ps.scan_card': ['用手机相机或微信扫一扫，加入粉丝群', 'Scan with your phone camera to join'],
  'grpd.ps.code': ['群码 {code}', 'Group code {code}'],
  'grpd.ps.h': ['下载后拿去打印：桌贴贴在桌上和收银台，贴纸贴在外卖袋上', 'Download and print: the sticker for tables and the counter, the small one for takeaway bags'],
  'grpd.ps.print': ['要打印贴在店里：', 'To print for the store:'],
  'grpd.ps.receipt': ['小票底部印群码', 'Print the group code under receipts'],
  'grpd.ps.receipt_h': ['打印小票时在最下面印品牌群码和进群礼', 'Receipts print the brand code and the joining gift at the bottom'],
})

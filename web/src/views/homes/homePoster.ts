// A home's poster (docs/HOMES_DESIGN.md FY18): drawn here on a canvas and
// saved as a picture, as a meetup's is: its first photo, the title, the
// price, its rooms and where (the building and the area, never the unit),
// who lists it, and the QR of its page. Nothing is sent to the server.
import QRCode from 'qrcode'
import { t } from '../../i18n'

const GREEN = '#2f6f5e', RED = '#a02c20', CREAM = '#fbf3e6', INK = '#3b1d14', SOFT = '#8a6a55'
const FONT = '"PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Noto Sans SC", system-ui, "Noto Sans Myanmar", "Noto Sans Khmer", sans-serif'
const W = 750, COVER = 520, QR = 260

export interface HomePosterIn { title: string; price: string; shape: string; where: string; by: string; tag: string; link: string; cover?: string }

// lines breaks the title into at most two lines that fit the width
function lines(c: CanvasRenderingContext2D, text: string, max: number): string[] {
  const chars = [...text], out: string[] = []
  let cur = '', i = 0
  for (; i < chars.length; i++) {
    if (cur && c.measureText(cur + chars[i]).width > max) {
      out.push(cur); cur = ''
      if (out.length === 2) break
    }
    cur += chars[i]
  }
  if (out.length < 2) { if (cur) out.push(cur) } else if (i < chars.length) out[1] = [...out[1]].slice(0, -1).join('') + '…'
  return out
}
function fit(c: CanvasRenderingContext2D, text: string, x: number, y: number, max: number, px: number, weight = 500, min = 16) {
  let size = px
  for (; size > min; size -= 2) {
    c.font = `${weight} ${size}px ${FONT}`
    if (c.measureText(text).width <= max) break
  }
  c.font = `${weight} ${size}px ${FONT}`
  c.fillText(text, x, y, max)
}
async function picture(src?: string): Promise<HTMLImageElement | null> {
  if (!src) return null
  const img = new Image()
  img.crossOrigin = 'anonymous'
  img.src = src
  try {
    await Promise.race([img.decode(), new Promise((_, no) => setTimeout(() => no(new Error('slow')), 4000))])
    return img
  } catch { return null }
}

function draw(p: HomePosterIn, qr: HTMLImageElement, cover: HTMLImageElement | null): string {
  const h = COVER + 330 + QR + 110
  const cv = document.createElement('canvas')
  cv.width = W; cv.height = h
  const c = cv.getContext('2d')!
  c.direction = document.documentElement.dir === 'rtl' ? 'rtl' : 'ltr'
  c.fillStyle = CREAM; c.fillRect(0, 0, W, h)
  if (cover) {
    const k = Math.max(W / cover.naturalWidth, COVER / cover.naturalHeight)
    const sw = W / k, sh = COVER / k
    c.drawImage(cover, (cover.naturalWidth - sw) / 2, (cover.naturalHeight - sh) / 2, sw, sh, 0, 0, W, COVER)
  } else {
    c.fillStyle = '#e8dcc8'; c.fillRect(0, 0, W, COVER)
    c.textAlign = 'center'; c.textBaseline = 'middle'; c.font = `160px ${FONT}`; c.fillText('🏠', W / 2, COVER / 2)
  }
  // 租房 / 买房 / 商铺写字楼 in the corner
  c.textAlign = 'start'; c.textBaseline = 'middle'; c.font = `700 26px ${FONT}`
  const tw = c.measureText(p.tag).width + 32
  const tx = c.direction === 'rtl' ? W - 32 - tw : 32
  c.fillStyle = GREEN; c.beginPath(); c.roundRect(tx, 28, tw, 44, 10); c.fill()
  // (right to left, a text's start is its right edge)
  const rtl = c.direction === 'rtl'
  c.fillStyle = '#fff'; c.fillText(p.tag, rtl ? tx + tw - 16 : tx + 16, 51)
  c.textBaseline = 'alphabetic'
  const x = rtl ? W - 48 : 48, max = W - 96
  let y = COVER + 74
  c.fillStyle = RED; fit(c, p.price, x, y, max, 48, 700); y += 64
  c.fillStyle = INK; c.font = `700 36px ${FONT}`
  for (const l of lines(c, p.title, max)) { c.fillText(l, x, y, max); y += 48 }
  y += 6
  c.fillStyle = INK; fit(c, p.shape, x, y, max, 28, 500); y += 44
  c.fillStyle = SOFT; fit(c, [p.where, p.by].filter(Boolean).join(' · '), x, y, max, 24, 400)
  // the QR of its page on white
  const qy = COVER + 330
  c.fillStyle = '#fff'; c.beginPath(); c.roundRect((W - QR) / 2 - 20, qy - 20, QR + 40, QR + 40, 22); c.fill()
  c.drawImage(qr, (W - QR) / 2, qy, QR, QR)
  c.textAlign = 'center'; c.fillStyle = INK; fit(c, t('fy.sh.scan'), W / 2, qy + QR + 66, max, 26, 600)
  return cv.toDataURL('image/png')
}

// drawHomePoster draws the poster as a picture (a data URL).
export async function drawHomePoster(p: HomePosterIn): Promise<string> {
  const qr = new Image()
  qr.src = await QRCode.toDataURL(p.link, { width: QR, margin: 1, color: { dark: INK, light: '#ffffff' } })
  await qr.decode()
  const cover = await picture(p.cover)
  try { return draw(p, qr, cover) } catch (e) {
    // a photo the browser lets show but not save: the poster without it
    if (cover) return draw(p, qr, null)
    throw e
  }
}

export const homeQR = (link: string) => QRCode.toDataURL(link, { width: 480, margin: 1, color: { dark: INK, light: '#ffffff' } })

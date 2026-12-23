// A meetup's poster (docs/MEETUP_DESIGN.md HZ32): drawn here on a canvas
// and saved as a picture, as the group codes' posters are: its cover (or its
// kind's colour), the title in big letters, when and where on its place's
// clock, and the QR of its link. Nothing is sent to the server.
import QRCode from 'qrcode'
import { t } from '../../i18n'

const RED = '#a02c20', CREAM = '#fbf3e6', INK = '#3b1d14', SOFT = '#8a6a55'
const FONT = '"PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Noto Sans SC", system-ui, "Noto Sans Myanmar", "Noto Sans Khmer", sans-serif'
const W = 750, COVER = 420, QR = 300

export interface MeetupPosterIn { title: string; when: string; place: string; fee: string; host: string; link: string; cover?: string; bg: string; icon: string }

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

function draw(p: MeetupPosterIn, qr: HTMLImageElement, cover: HTMLImageElement | null): string {
  const h = COVER + 360 + QR + 120
  const cv = document.createElement('canvas')
  cv.width = W; cv.height = h
  const c = cv.getContext('2d')!
  c.direction = document.documentElement.dir === 'rtl' ? 'rtl' : 'ltr'
  c.fillStyle = CREAM; c.fillRect(0, 0, W, h)
  // the cover, cut to fill its box
  if (cover) {
    const k = Math.max(W / cover.naturalWidth, COVER / cover.naturalHeight)
    const sw = W / k, sh = COVER / k
    c.drawImage(cover, (cover.naturalWidth - sw) / 2, (cover.naturalHeight - sh) / 2, sw, sh, 0, 0, W, COVER)
  } else {
    c.fillStyle = p.bg.match(/#[0-9a-f]{6}/i)?.[0] ?? RED; c.fillRect(0, 0, W, COVER)
    c.textAlign = 'center'; c.textBaseline = 'middle'; c.font = `160px ${FONT}`; c.fillText(p.icon, W / 2, COVER / 2)
  }
  c.textAlign = 'start'; c.textBaseline = 'alphabetic'
  const x = 48, max = W - 96
  c.fillStyle = INK; c.font = `700 46px ${FONT}`
  let y = COVER + 74
  for (const l of lines(c, p.title, max)) { c.fillText(l, x, y, max); y += 60 }
  y += 10
  c.fillStyle = RED; fit(c, p.when, x, y, max, 30, 600); y += 50
  c.fillStyle = INK; fit(c, p.place, x, y, max, 28, 500); y += 46
  c.fillStyle = SOFT; fit(c, [p.fee, p.host].filter(Boolean).join(' · '), x, y, max, 24, 400)
  // the QR of its link on white
  const qy = COVER + 360
  c.fillStyle = '#fff'; c.beginPath(); c.roundRect((W - QR) / 2 - 20, qy - 20, QR + 40, QR + 40, 22); c.fill()
  c.drawImage(qr, (W - QR) / 2, qy, QR, QR)
  c.textAlign = 'center'; c.fillStyle = INK; fit(c, t('hz.s.scan'), W / 2, qy + QR + 70, max, 26, 600)
  return cv.toDataURL('image/png')
}

// drawMeetupPoster draws the poster as a picture (a data URL).
export async function drawMeetupPoster(p: MeetupPosterIn): Promise<string> {
  const qr = new Image()
  qr.src = await QRCode.toDataURL(p.link, { width: QR, margin: 1, color: { dark: INK, light: '#ffffff' } })
  await qr.decode()
  const cover = await picture(p.cover)
  try { return draw(p, qr, cover) } catch (e) {
    // a cover the browser lets show but not save: the poster without it
    if (cover) return draw(p, qr, null)
    throw e
  }
}

export const meetupQR = (link: string) => QRCode.toDataURL(link, { width: 480, margin: 1, color: { dark: INK, light: '#ffffff' } })

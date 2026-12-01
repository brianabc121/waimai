// 分享图 (docs/NEWS_DESIGN.md §5.5, 效果图 05): a picture of a news to save
// and send where links do not show well (WeChat): the cover, the section and
// the place, the title, two lines of the lead, then "河马新闻", the date and
// "长按识别二维码，看全文" beside a QR code of the link with its share code.
// Drawn here on a canvas; nothing is sent.
import QRCode from 'qrcode'
import { t } from '../../i18n'

const W = 750, PAD = 48
const RED = '#a02c20', CREAM = '#fbf3e6', INK = '#3b1d14', MUTED = '#8a6a55', GOLD = '#f4cf73'
const FONT = '"PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Noto Sans SC", system-ui, sans-serif'

export interface NewsImageIn { title: string; dek: string; section: string; place?: string; date: string; cover?: string; link: string }

// punctuation that does not begin a line: it hangs at the end of the one before
const NO_START = '，。、；：！？）」』”’》,.;:!?)%'

// lines breaks text to the width, a character at a time (Chinese has no
// spaces), at most max lines, the last one cut with "…"
export function lines(measure: (s: string) => number, text: string, width: number, max: number): string[] {
  const out: string[] = []
  let line = ''
  const chars = [...text.replace(/\s+/g, ' ').trim()]
  for (let i = 0; i < chars.length; i++) {
    const next = line + chars[i]
    if (measure(next) <= width || line && NO_START.includes(chars[i])) { line = next; continue }
    if (out.length === max - 1) {
      let cut = line
      while (cut && measure(cut + '…') > width) cut = cut.slice(0, -1)
      out.push(cut + '…')
      return out
    }
    out.push(line)
    line = chars[i] === ' ' ? '' : chars[i]
  }
  if (line) out.push(line)
  return out
}

function picture(src: string): Promise<HTMLImageElement | null> {
  return new Promise(resolve => {
    const img = new Image()
    img.crossOrigin = 'anonymous' // a picture on the CDN must not taint the canvas
    img.onload = () => resolve(img)
    img.onerror = () => resolve(null)
    img.src = src
  })
}

function draw(p: NewsImageIn, qr: HTMLImageElement, cover: HTMLImageElement | null): string {
  // measured first, so the picture is as tall as what it holds
  const probe = document.createElement('canvas').getContext('2d')!
  const measure = (font: string) => (s: string) => { probe.font = font; return probe.measureText(s).width }
  const titleFont = `700 46px ${FONT}`, dekFont = `400 30px ${FONT}`
  const title = lines(measure(titleFont), p.title, W - 2 * PAD, 3)
  const dek = p.dek ? lines(measure(dekFont), p.dek, W - 2 * PAD, 2) : []
  const headH = Math.round(W * 9 / 16), footH = 300
  const H = headH + 40 + 50 + title.length * 64 + (dek.length ? 16 + dek.length * 46 : 0) + 40 + footH

  const cv = document.createElement('canvas')
  cv.width = W; cv.height = H
  const c = cv.getContext('2d')!
  c.fillStyle = CREAM; c.fillRect(0, 0, W, H)
  // the head: the cover at 16:9, else the red band with the name
  if (cover) {
    const r = Math.max(W / cover.width, headH / cover.height)
    const sw = W / r, sh = headH / r
    c.drawImage(cover, (cover.width - sw) / 2, (cover.height - sh) / 2, sw, sh, 0, 0, W, headH)
  } else {
    c.fillStyle = RED; c.fillRect(0, 0, W, headH)
    c.fillStyle = GOLD; c.font = `700 72px ${FONT}`; c.textAlign = 'center'; c.textBaseline = 'middle'
    c.fillText(t('nw.title'), W / 2, headH / 2)
  }
  c.textAlign = 'left'; c.textBaseline = 'top'
  let y = headH + 40
  // the section in red, then where
  c.font = `600 28px ${FONT}`; c.fillStyle = RED; c.fillText(p.section, PAD, y)
  if (p.place) {
    const w = c.measureText(p.section).width
    c.fillStyle = MUTED; c.font = `400 28px ${FONT}`; c.fillText(' · ' + p.place, PAD + w, y)
  }
  y += 50
  c.fillStyle = INK; c.font = titleFont
  for (const l of title) { c.fillText(l, PAD, y); y += 64 }
  if (dek.length) {
    y += 16
    c.fillStyle = MUTED; c.font = dekFont
    for (const l of dek) { c.fillText(l, PAD, y); y += 46 }
  }
  // the foot under a dashed line: the name, what it is, the date and what to
  // do with the code; the code on the right
  const footY = H - footH
  c.strokeStyle = '#d9c6aa'; c.lineWidth = 2; c.setLineDash([10, 8])
  c.beginPath(); c.moveTo(PAD, footY); c.lineTo(W - PAD, footY); c.stroke(); c.setLineDash([])
  const side = 210, qx = W - PAD - side, qy = footY + (footH - side) / 2
  c.fillStyle = '#fff'; c.beginPath(); c.roundRect(qx - 12, qy - 12, side + 24, side + 24, 14); c.fill()
  c.drawImage(qr, qx, qy, side, side)
  const tw = qx - 36 - PAD
  c.fillStyle = RED; c.font = `700 42px ${FONT}`; c.fillText(t('nw.title'), PAD, footY + 70)
  c.fillStyle = MUTED; c.font = `400 26px ${FONT}`
  c.fillText(lines(measure(c.font), t('nw.img_tag'), tw, 1)[0] ?? '', PAD, footY + 130)
  lines(measure(c.font), p.date + ' · ' + t('nw.img_scan'), tw, 2).forEach((l, i) => c.fillText(l, PAD, footY + 172 + i * 38))
  return cv.toDataURL('image/png')
}

// drawNewsImage answers the picture as a data URL.
export async function drawNewsImage(p: NewsImageIn): Promise<string> {
  const qr = new Image()
  qr.src = await QRCode.toDataURL(p.link, { width: 440, margin: 1, color: { dark: INK, light: '#ffffff' } })
  await qr.decode()
  const cover = p.cover ? await picture(p.cover) : null
  try { return draw(p, qr, cover) } catch {
    // a cover from elsewhere without leave to be copied taints the canvas: without it
    return draw(p, qr, null)
  }
}

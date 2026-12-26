// The poster of a person's page or a store's (docs/FOLLOW_DESIGN.md GS88,
// §23.8): the face, the name, a line of their own, their numbers (粉丝 first)
// and the page's QR, drawn here on a canvas and saved or sent as a picture.
// Whoever scans it opens the page, signs in and taps 关注. Nothing is sent to
// the server.
import QRCode from 'qrcode'
import { count } from '../../follows'
import { t } from '../../i18n'
import { CREAM, GOLD, INK, RED, fit, logoOf } from '../groups/poster'

export interface ProfileCardIn {
  name: string
  // the face: a person's picture (round) or a store's logo (square); none, the first letter
  pic?: string; store?: boolean; color?: string
  // a line under the name: a person's signature, nothing for a store
  line?: string
  // the numbers the page itself shows: 粉丝 first, then 关注 and 获赞
  fans?: number; following?: number; likes?: number
  link: string
}

const W = 720, QR = 400, HEAD = 262, NUMS = 330, QR_TOP = 440

function draw(p: ProfileCardIn, qr: HTMLImageElement, pic: HTMLImageElement | null): string {
  const h = QR_TOP + QR + 176
  const cv = document.createElement('canvas')
  cv.width = W; cv.height = h
  const c = cv.getContext('2d')!
  c.textAlign = 'center'; c.textBaseline = 'middle'
  c.direction = document.documentElement.dir === 'rtl' ? 'rtl' : 'ltr'
  c.fillStyle = CREAM; c.fillRect(0, 0, W, h)
  // the red head: the face, the name, their line
  c.fillStyle = RED; c.fillRect(0, 0, W, HEAD)
  const side = 112, x = (W - side) / 2, y = 30, r = p.store ? 26 : side / 2
  c.fillStyle = '#fff'; c.beginPath(); c.roundRect(x - 4, y - 4, side + 8, side + 8, r + 4); c.fill()
  c.save(); c.beginPath(); c.roundRect(x, y, side, side, r); c.clip()
  if (pic) {
    // the picture fills the square, whatever its shape: what is over is cut
    // by the square (no part of it is picked out, which a drawing without a
    // size of its own, an SVG logo, does not take)
    const w = pic.naturalWidth || side, h = pic.naturalHeight || side, k = Math.max(side / w, side / h)
    c.drawImage(pic, x + (side - w * k) / 2, y + (side - h * k) / 2, w * k, h * k)
  } else {
    c.fillStyle = p.color || '#c98b4a'; c.fillRect(x, y, side, side)
    c.fillStyle = '#fff'; fit(c, [...p.name][0] ?? '', W / 2, y + side / 2 + 2, side, 56, 700)
  }
  c.restore()
  c.fillStyle = '#fff'; fit(c, p.name, W / 2, p.line ? 184 : 198, W - 80, 38, 700)
  if (p.line) {
    const line = [...p.line].length > 34 ? [...p.line].slice(0, 33).join('') + '…' : p.line
    c.fillStyle = GOLD; fit(c, line, W / 2, 228, W - 96, 22, 400, 18)
  }
  // the numbers, side by side
  const nums = ([['fans', p.fans], ['following', p.following], ['likes', p.likes]] as const)
    .filter(m => m[1] != null).map(m => ({ n: count(m[1] ?? 0), label: t('fo.n_' + m[0]) }))
  const col = (W - 120) / Math.max(nums.length, 1)
  nums.forEach((m, i) => {
    const cx = 60 + col * i + col / 2
    c.fillStyle = INK; fit(c, m.n, cx, NUMS - 6, col - 16, 44, 700)
    c.fillStyle = '#8a6a55'; fit(c, m.label, cx, NUMS + 38, col - 16, 22, 400)
  })
  // the page's QR on white
  c.fillStyle = '#fff'; c.beginPath(); c.roundRect((W - QR) / 2 - 22, QR_TOP - 22, QR + 44, QR + 44, 24); c.fill()
  c.drawImage(qr, (W - QR) / 2, QR_TOP, QR, QR)
  c.fillStyle = INK; fit(c, t(p.store ? 'fo.ps.scan_store' : 'fo.ps.scan'), W / 2, QR_TOP + QR + 70, W - 80, 27, 600)
  c.fillStyle = '#8a6a55'; fit(c, p.link.replace(/^https?:\/\//, ''), W / 2, QR_TOP + QR + 118, W - 80, 20, 400)
  return cv.toDataURL('image/png')
}

// drawProfileCard draws the poster as a picture (a data URL).
export async function drawProfileCard(p: ProfileCardIn): Promise<string> {
  const qr = new Image()
  qr.src = await QRCode.toDataURL(p.link, { width: QR, margin: 1, color: { dark: INK, light: '#ffffff' } })
  await qr.decode()
  const pic = await logoOf(p.pic)
  try { return draw(p, qr, pic) } catch (e) {
    // a picture the browser lets show but not save: the poster with the first letter
    if (pic) return draw(p, qr, null)
    throw e
  }
}

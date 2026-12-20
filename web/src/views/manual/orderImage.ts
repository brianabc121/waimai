// The order as a picture (外卖下单 → 复制订单图片, ManualOrderView): what was
// put in, as a table the customer reads at a glance in WeChat, LINE or
// WhatsApp, then the amounts and who it is for; once placed (复制告诉客户),
// the QR code of the order's page under it. Drawn on a canvas and put on the
// clipboard as a PNG; nothing is sent. The amounts are only shown here: they
// come worked out (the server's quote, the order's own), none is added up.
import { lines } from '../../canvasText.ts'
import type { ItemRow } from '../../itemRows.ts'
import type { Totals } from '../../types'

// opts are the item's choices as every page writes them (itemRows.ts)
export interface PicRow { code: string; name: string; opts: ItemRow[]; qty: number; sum: string }
export interface PicLine { label: string; value: string; off?: boolean }
export interface OrderPicture {
  title: string // the store, or the brand
  logo?: string // its logo, drawn round beside it
  sub: string // what it is and when: 订单明细 · 2026-12-19 01:53
  no?: string // once placed: 订单号 …
  head: [no: string, item: string, qty: string, sum: string]
  rows: PicRow[]
  fees: PicLine[] // what the total is made of; empty before the order is priced
  total: PicLine
  pay: string // how it is paid: 货到付款, 已在线支付…
  info: PicLine[] // the customer: name, phone, address, when, the order's note
  // once placed: the QR code of the order's own page, to follow it (brian 2026-12-20)
  qr?: { link: string; title: string; hint: string }
}

// totalLines are the lines of the amounts, as the ticket shows them
// (TotalsTable.vue): only figures the quote has, none worked out here.
// say gives the words: t, or a stand-in in the tests.
export function totalLines(tt: Totals, delivery: boolean, money: (v: number) => string, say: (k: string) => string, promo: string): PicLine[] {
  const out: PicLine[] = [{ label: say('subtotal'), value: money(tt.subtotal) }]
  if (tt.packaging_fee) out.push({ label: say('packaging_fee'), value: money(tt.packaging_fee) })
  if (delivery) out.push({ label: say('delivery_fee'), value: tt.delivery_fee ? money(tt.delivery_fee) : say('vo.free') })
  if (tt.service_charge) out.push({ label: say('service_charge'), value: money(tt.service_charge) })
  if (tt.tax_amount && !tt.tax_inclusive) out.push({ label: `${say('tax')} ${tt.tax_rate_bp / 100}%`, value: money(tt.tax_amount) })
  if (tt.discount) out.push({ label: promo || say('discount'), value: '−' + money(tt.discount), off: true })
  if (tt.staff_discount) out.push({ label: say('ck.staff_disc'), value: '−' + money(tt.staff_discount), off: true })
  if (tt.round_off) out.push({ label: say(tt.adj_mode === 'round' ? 'ck.round_off' : 'ck.staff_disc'), value: '−' + money(tt.round_off), off: true })
  return out
}

// OptLine is a choice row laid out under an item's name: its label, the
// lines of what was chosen (an extra a line, wrapped), how tall it is.
export interface OptLine { title: string; tagW: number; text: string[]; list: boolean; h: number }
export const OPT_LINE = 17, OPT_GAP = 3

// optLines lays the rows out in width: the label at most 42% of it, the
// rest wrapped beside it, an extra "珍珠 ×1 · ₱15" on lines of its own.
// tagWidth and textWidth measure the label's and the words' fonts.
export function optLines(rows: ItemRow[], width: number, tagWidth: (s: string) => number, textWidth: (s: string) => number): OptLine[] {
  return rows.map(r => {
    const tagW = Math.min(Math.ceil(tagWidth(r.title)) + 10, Math.floor(width * 0.42))
    const room = width - tagW - 6
    const list = Array.isArray(r.value)
    const text = typeof r.value === 'string'
      ? lines(textWidth, r.value, room, 3)
      : r.value.flatMap(a => lines(textWidth, [a.label, a.amount].filter(Boolean).join(' · '), room - 8, 2))
    return { title: r.title, tagW, text, list, h: Math.max(1, text.length) * OPT_LINE + OPT_GAP }
  })
}

// pictureFile names the picture when it is downloaded instead (the time in the
// store's zone, digits only so any system keeps the name).
export function pictureFile(now: Date, timeZone?: string): string {
  const p = Object.fromEntries(new Intl.DateTimeFormat('en-GB', { timeZone, year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23' })
    .formatToParts(now).map(x => [x.type, x.value]))
  return `order-${p.year}${p.month}${p.day}-${p.hour}${p.minute}${p.second}.png`
}

// stamp is the time on the picture, in the store's zone: 2026-12-19 01:53
export function stamp(now: Date, timeZone?: string): string {
  return `${now.toLocaleDateString('en-CA', { timeZone })} ${now.toLocaleTimeString('en-GB', { timeZone, hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })}`
}

// The look (brian 2026-12-20, "样式不好看"): a receipt card on the warm
// page colour, the store on a red head with the 七宝 pattern of the customer
// pages, the items as a list under thin column names, the amounts after a
// torn-off edge, the total in red with how it is paid in a pill, the customer
// in a soft box, and once the order is placed its QR code to follow it.
const W = 440, M = 14, CW = W - 2 * M, PAD = 18, X0 = M + PAD, X1 = W - M - PAD, SCALE = 3
const PAGE = '#f3ebdf', CARD = '#ffffff', RED = '#a62f22', RED_DARK = '#86241a', INK = '#33190f', SOFT = '#6f574a', MUTED = '#a08a79'
const RULE = '#eee3d4', CHIP = '#f6ede1', CHIP_INK = '#9a6b4f', GOLD = '#c8923a', PILL = '#fff6e8', PILL_LINE = '#e6c690', BOX = '#fbf7f1'
const FONT = '"PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Noto Sans SC", "Noto Sans Myanmar", "Noto Sans Khmer", system-ui, sans-serif'
const f = (weight: number, size: number) => `${weight} ${size}px ${FONT}`
const NAME = f(600, 15.5), NAME_H = 22, OPT_TITLE = f(400, 12), OPT = f(400, 12.5)

// the pictures drawn in: the logo (none when it cannot be had) and the code
export interface PicImages { logo: CanvasImageSource | null; qr: CanvasImageSource | null }

function rounded(c: CanvasRenderingContext2D, x: number, y: number, w: number, h: number, r: number | number[]) {
  c.beginPath()
  if (c.roundRect) c.roundRect(x, y, w, h, r)
  else c.rect(x, y, w, h)
}

// paint draws the picture on c and answers how tall it is: run once on a
// scrap canvas to measure, then on the real one (the card is drawn last
// there, under what was drawn, once its height is known).
function paint(c: CanvasRenderingContext2D, p: OrderPicture, img: PicImages, height = 0): number {
  const width = (font: string) => (s: string) => { c.font = font; return c.measureText(s).width }
  const text = (s: string, x: number, y: number, font: string, color: string, align: CanvasTextAlign = 'left') => {
    c.font = font; c.fillStyle = color; c.textAlign = align; c.fillText(s, x, y)
  }
  const one = (s: string, font: string, w: number) => lines(width(font), s, w, 1)[0] ?? ''
  const dashed = (y: number, from = X0, to = X1) => {
    c.strokeStyle = RULE; c.lineWidth = 1; c.setLineDash([4, 4])
    c.beginPath(); c.moveTo(from, y + 0.5); c.lineTo(to, y + 0.5); c.stroke(); c.setLineDash([])
  }
  // a torn-off edge across the card: a dashed line between two notches
  const tear = (y: number) => {
    c.fillStyle = PAGE
    for (const x of [M, W - M]) { c.beginPath(); c.arc(x, y, 8, 0, Math.PI * 2); c.fill() }
    c.strokeStyle = '#e4d6c2'; c.lineWidth = 1; c.setLineDash([6, 5])
    c.beginPath(); c.moveTo(M + 14, y + 0.5); c.lineTo(W - M - 14, y + 0.5); c.stroke(); c.setLineDash([])
  }
  c.textBaseline = 'top'
  c.fillStyle = PAGE; c.fillRect(0, 0, W, height || 1)
  if (height) {
    // the card, with a soft shadow
    c.save()
    c.shadowColor = 'rgba(90, 50, 20, 0.12)'; c.shadowBlur = 18; c.shadowOffsetY = 4
    rounded(c, M, M, CW, height - 2 * M, 16); c.fillStyle = CARD; c.fill()
    c.restore()
  }

  // the head: red, the 七宝 pattern, the logo, the store, what and when
  const headH = p.no ? 100 : 86
  c.save()
  rounded(c, M, M, CW, headH, [16, 16, 0, 0]); c.clip()
  const g = c.createLinearGradient(0, M, 0, M + headH)
  g.addColorStop(0, RED); g.addColorStop(1, RED_DARK)
  c.fillStyle = g; c.fillRect(M, M, CW, headH)
  c.strokeStyle = 'rgba(255, 255, 255, 0.07)'; c.lineWidth = 1
  for (let i = 0; i * 16 < W + 32; i++) for (let j = 0; j * 16 < headH + 32; j++) {
    if ((i + j) % 2) continue
    c.beginPath(); c.arc(M + i * 16, M + j * 16, 16, 0, Math.PI * 2); c.stroke()
  }
  c.restore()
  const lx = X0, ly = M + 20, ls = 46
  c.save()
  c.beginPath(); c.arc(lx + ls / 2, ly + ls / 2, ls / 2, 0, Math.PI * 2); c.closePath()
  c.fillStyle = '#fff'; c.fill()
  if (img.logo) {
    c.clip(); c.drawImage(img.logo, lx, ly, ls, ls)
  } else {
    c.fillStyle = '#fbe9cf'; c.fill()
    text([...p.title.trim()][0] ?? '', lx + ls / 2, ly + 11, f(700, 22), RED, 'center')
  }
  c.restore()
  c.strokeStyle = 'rgba(255, 255, 255, 0.85)'; c.lineWidth = 2
  c.beginPath(); c.arc(lx + ls / 2, ly + ls / 2, ls / 2, 0, Math.PI * 2); c.stroke()
  const hx = lx + ls + 12, hw = X1 - hx
  text(one(p.title, f(700, 19), hw), hx, ly + 2, f(700, 19), '#fff')
  text(one(p.sub, f(400, 12.5), hw), hx, ly + 30, f(400, 12.5), 'rgba(255, 238, 214, 0.9)')
  if (p.no) text(one(p.no, f(500, 12.5), hw), hx, ly + 49, f(500, 12.5), '#f7d79b')
  let y = M + headH

  // the items: thin column names, then one item a row under a dashed rule
  const qtyW = 46, sumW = 84
  const nameW = X1 - X0 - qtyW - sumW
  const qtyX = X0 + nameW + qtyW / 2
  y += 14
  text(p.head[1], X0, y, f(500, 12), MUTED)
  text(p.head[2], qtyX, y, f(500, 12), MUTED, 'center')
  text(p.head[3], X1, y, f(500, 12), MUTED, 'right')
  y += 22
  c.fillStyle = RULE; c.fillRect(X0, y, X1 - X0, 1)
  const codeFont = f(700, 11)
  p.rows.forEach((r, i) => {
    if (i) dashed(y)
    y += 12
    // the code in a small chip before the name, on the name's first line
    const codeW = r.code ? Math.ceil(width(codeFont)(r.code)) + 10 : 0
    const nm = r.name.replace(/\s+/g, ' ').trim()
    const first = lines(width(NAME), nm, nameW - (codeW ? codeW + 6 : 0) - 6, 99)[0] ?? ''
    const rest = nm.slice(first.length).trim()
    const name = [first, ...(rest ? lines(width(NAME), rest, nameW - 6, 2) : [])]
    if (codeW) {
      rounded(c, X0, y + 3, codeW, 17, 4); c.fillStyle = CHIP; c.fill()
      text(r.code, X0 + codeW / 2, y + 5.5, codeFont, CHIP_INK, 'center')
    }
    name.forEach((l, k) => text(l, k ? X0 : X0 + (codeW ? codeW + 6 : 0), y + k * NAME_H, NAME, INK))
    text('×' + r.qty, qtyX, y + 2, f(500, 14), SOFT, 'center')
    text(r.sum, X1, y + 1, f(600, 15), INK, 'right')
    y += name.length * NAME_H
    // the choices: the group's name, quiet, then what was chosen
    const opts = optLines(r.opts, nameW - 6, width(OPT_TITLE), width(OPT))
    if (opts.length) y += 2
    for (const o of opts) {
      text(one(o.title, OPT_TITLE, o.tagW - 6), X0, y + 1, OPT_TITLE, MUTED)
      o.text.forEach((l, k) => text(l, X0 + o.tagW, y + k * OPT_LINE, OPT, SOFT))
      y += o.h
    }
    y += 10
  })

  // the amounts after a torn-off edge; the total in red, how it is paid in a pill
  y += 8; tear(y); y += 16
  const lf = f(400, 13.5)
  for (const l of p.fees) {
    text(one(l.label, lf, X1 - X0 - 130), X0, y, lf, l.off ? INK : SOFT)
    text(l.value, X1, y, lf, l.off ? RED : INK, 'right')
    y += 25
  }
  if (p.fees.length) { y += 2; dashed(y); y += 12 } else y += 2
  text(p.total.label, X0, y + 8, f(700, 16), INK)
  if (p.pay) {
    const tw = Math.ceil(width(f(700, 16))(p.total.label))
    const pay = one(p.pay, f(500, 12), X1 - X0 - tw - 170)
    const pw = Math.ceil(width(f(500, 12))(pay)) + 16
    rounded(c, X0 + tw + 10, y + 7, pw, 22, 11); c.fillStyle = PILL; c.fill(); c.strokeStyle = PILL_LINE; c.lineWidth = 1; c.stroke()
    text(pay, X0 + tw + 10 + pw / 2, y + 11.5, f(500, 12), '#946226', 'center')
  }
  text(p.total.value, X1, y, f(800, 28), RED, 'right')
  y += 46

  // who it is for, in a soft box
  if (p.info.length) {
    const labW = 60, valX = X0 + 12 + labW, valW = X1 - 12 - valX
    const rows = p.info.map(l => ({ l, v: lines(width(f(400, 14)), l.value, valW, 4) }))
    const h = 12 + rows.reduce((s, r) => s + r.v.length * 20 + 7, 0) + 5
    rounded(c, X0, y, X1 - X0, h, 10); c.fillStyle = BOX; c.fill()
    let yy = y + 12
    for (const r of rows) {
      text(one(r.l.label, f(400, 12.5), labW - 6), X0 + 12, yy + 1.5, f(400, 12.5), MUTED)
      r.v.forEach((l, k) => text(l, valX, yy + k * 20, f(400, 14), INK))
      yy += r.v.length * 20 + 7
    }
    y += h + 16
  }

  // once placed: the QR code of the order's page, and what it is for
  if (p.qr) {
    y += 2; tear(y); y += 18
    const qs = 116
    rounded(c, X0, y, qs + 12, qs + 12, 10); c.fillStyle = '#fff'; c.fill(); c.strokeStyle = RULE; c.lineWidth = 1; c.stroke()
    if (img.qr) c.drawImage(img.qr, X0 + 6, y + 6, qs, qs)
    // the words beside it, in the middle of its height
    const tx = X0 + qs + 28, tw = X1 - tx
    const title = lines(width(f(700, 16)), p.qr.title, tw, 2)
    const hint = lines(width(f(400, 12.5)), p.qr.hint, tw, 4)
    const ty = y + 6 + (qs - (title.length * 22 + 6 + hint.length * 18)) / 2
    title.forEach((l, k) => text(l, tx, ty + k * 22, f(700, 16), INK))
    hint.forEach((l, k) => text(l, tx, ty + 6 + title.length * 22 + k * 18, f(400, 12.5), SOFT))
    y += qs + 12 + 18
  }
  return y + M
}

// picture loads a picture to draw in; null when it cannot be had
function picture(src: string): Promise<HTMLImageElement | null> {
  return new Promise(resolve => {
    const img = new Image()
    img.crossOrigin = 'anonymous' // a picture on the CDN must not taint the canvas
    img.onload = () => resolve(img)
    img.onerror = () => resolve(null)
    img.src = src
  })
}

function render(p: OrderPicture, img: PicImages): Promise<Blob> {
  const scrap = document.createElement('canvas')
  scrap.width = W; scrap.height = 1
  const h = Math.ceil(paint(scrap.getContext('2d')!, p, img))
  const cv = document.createElement('canvas')
  cv.width = W * SCALE; cv.height = h * SCALE
  const c = cv.getContext('2d')!
  c.scale(SCALE, SCALE)
  paint(c, p, img, h)
  return new Promise((resolve, reject) => {
    try { cv.toBlob(b => b ? resolve(b) : reject(new Error('no picture')), 'image/png') } catch (e) { reject(e) }
  })
}

// drawOrderPicture answers the picture as a PNG, three times the size it is
// laid out at so it stays sharp on a phone. A logo from elsewhere without
// leave to be copied taints the canvas: then it is drawn without.
export async function drawOrderPicture(p: OrderPicture): Promise<Blob> {
  await document.fonts?.ready
  let qr: HTMLImageElement | null = null
  if (p.qr) {
    const QRCode = (await import('qrcode')).default
    qr = new Image()
    qr.src = await QRCode.toDataURL(p.qr.link, { width: 360, margin: 1, errorCorrectionLevel: 'M', color: { dark: INK, light: '#ffffff' } })
    await qr.decode()
  }
  const logo = p.logo ? await picture(p.logo) : null
  try { return await render(p, { logo, qr }) } catch {
    return render(p, { logo: null, qr })
  }
}

// copyPicture puts the picture on the clipboard; where the browser cannot
// (an older one, a page not on https) it is downloaded instead. Call it in the
// click itself, the picture still being drawn: Safari copies only inside the
// click.
// download false: nothing is downloaded, the answer is null (copied right
// after placing, where the words are copied instead).
export async function copyPicture(png: Promise<Blob>, file: string, download?: true): Promise<'copied' | 'saved'>
export async function copyPicture(png: Promise<Blob>, file: string, download: false): Promise<'copied' | null>
export async function copyPicture(png: Promise<Blob>, file: string, download = true): Promise<'copied' | 'saved' | null> {
  try {
    if (typeof ClipboardItem === 'undefined' || !navigator.clipboard?.write) throw new Error('no picture clipboard')
    await navigator.clipboard.write([new ClipboardItem({ 'image/png': png })])
    return 'copied'
  } catch {
    if (!download) return null
    const a = document.createElement('a')
    a.href = URL.createObjectURL(await png)
    a.download = file
    a.click()
    setTimeout(() => URL.revokeObjectURL(a.href), 10000)
    return 'saved'
  }
}

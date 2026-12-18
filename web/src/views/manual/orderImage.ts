// The order as a picture (外卖下单 → 复制订单图片, ManualOrderView): what was
// put in, as a table the customer reads at a glance in WeChat, LINE or
// WhatsApp, then the amounts and who it is for. Drawn on a canvas and put on
// the clipboard as a PNG; nothing is sent. The amounts are only shown here:
// they come worked out (the server's quote), none is added up.
import { lines } from '../../canvasText.ts'
import type { ItemRow } from '../../itemRows.ts'
import type { Totals } from '../../types'

// opts are the item's choices as every page writes them (itemRows.ts)
export interface PicRow { code: string; name: string; opts: ItemRow[]; qty: number; sum: string }
export interface PicLine { label: string; value: string; off?: boolean }
export interface OrderPicture {
  title: string // the store, or the brand
  sub: string // what it is and when: 订单明细 · 2026-12-19 01:53
  head: [no: string, item: string, qty: string, sum: string]
  rows: PicRow[]
  fees: PicLine[] // what the total is made of; empty before the order is priced
  total: PicLine
  pay: string // how it is paid: 货到付款, 已在线支付…
  info: PicLine[] // the customer: name, phone, address, when, the order's note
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

const W = 440, PAD = 16, SCALE = 3
// the label of a choice, blue as on the order desk's table
const TAG_BG = '#eef6ff', TAG_LINE = '#bdd6ec', TAG_INK = '#244c73', BAR = '#c9b99f'
const RED = '#a02c20', CREAM = '#fbf3e6', BEIGE = '#f5ebdd', INK = '#3b1d14', MUTED = '#8a6a55', GOLD = '#c8923a', RULE = '#e9dccb', ZEBRA = '#fdfaf5'
const FONT = '"PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Noto Sans SC", "Noto Sans Myanmar", "Noto Sans Khmer", system-ui, sans-serif'
const f = (weight: number, size: number) => `${weight} ${size}px ${FONT}`

// paint draws the picture on c and answers how tall it is: run once on a
// scrap canvas to measure, then on the real one.
function paint(c: CanvasRenderingContext2D, p: OrderPicture): number {
  const width = (font: string) => (s: string) => { c.font = font; return c.measureText(s).width }
  const text = (s: string, x: number, y: number, font: string, color: string, align: CanvasTextAlign = 'left') => {
    c.font = font; c.fillStyle = color; c.textAlign = align; c.fillText(s, x, y)
  }
  c.textBaseline = 'top'
  // the head: the store on red, what it is and when under it
  c.fillStyle = RED; c.fillRect(0, 0, W, 66)
  text(lines(width(f(700, 19)), p.title, W - 2 * PAD, 1)[0] ?? '', PAD, 14, f(700, 19), '#fff')
  text(lines(width(f(400, 12.5)), p.sub, W - 2 * PAD, 1)[0] ?? '', PAD, 42, f(400, 12.5), '#f6dcc0')
  let y = 66

  // the table: a code column only when an item has a code
  const coded = p.rows.some(r => r.code)
  const codeW = coded ? 48 : 0, qtyW = 44, sumW = 86
  const nameX = PAD + codeW, nameW = W - 2 * PAD - codeW - qtyW - sumW - 8
  const qtyX = nameX + nameW + 8 + qtyW / 2, sumX = W - PAD
  c.fillStyle = BEIGE; c.fillRect(0, y, W, 32)
  const hf = f(600, 12.5)
  if (coded) text(p.head[0], PAD, y + 9, hf, MUTED)
  text(p.head[1], nameX, y + 9, hf, MUTED)
  text(p.head[2], qtyX, y + 9, hf, MUTED, 'center')
  text(p.head[3], sumX, y + 9, hf, MUTED, 'right')
  y += 32
  const tagFont = f(600, 11), optFont = f(400, 12.5)
  p.rows.forEach((r, i) => {
    const name = lines(width(f(600, 15)), r.name, nameW, 3)
    const opts = optLines(r.opts, nameW, width(tagFont), width(optFont))
    const optH = opts.reduce((s, o) => s + o.h, 0)
    const h = 20 + name.length * 21 + (opts.length ? 4 + optH : 0)
    c.fillStyle = i % 2 ? ZEBRA : '#fff'; c.fillRect(0, y, W, h)
    c.fillStyle = RULE; c.fillRect(0, y + h - 1, W, 1)
    if (r.code) text(lines(width(f(400, 13)), r.code, codeW - 6, 1)[0] ?? '', PAD, y + 12, f(400, 13), MUTED)
    name.forEach((l, k) => text(l, nameX, y + 10 + k * 21, f(600, 15), INK))
    // the choices: a blue label, then what was chosen; the extras after a rule
    let oy = y + 14 + name.length * 21
    for (const o of opts) {
      c.beginPath()
      if (c.roundRect) c.roundRect(nameX + 0.5, oy + 0.5, o.tagW - 1, 16, 4); else c.rect(nameX + 0.5, oy + 0.5, o.tagW - 1, 16)
      c.fillStyle = TAG_BG; c.fill(); c.strokeStyle = TAG_LINE; c.lineWidth = 1; c.stroke()
      text(lines(width(tagFont), o.title, o.tagW - 10, 1)[0] ?? '', nameX + 5, oy + 2.5, tagFont, TAG_INK)
      const vx = nameX + o.tagW + 6
      if (o.list) { c.fillStyle = BAR; c.fillRect(vx, oy + 1, 1, o.text.length * OPT_LINE - 2) }
      o.text.forEach((l, k) => text(l, o.list ? vx + 8 : vx, oy + 1 + k * OPT_LINE, optFont, MUTED))
      oy += o.h
    }
    text('×' + r.qty, qtyX, y + 11, f(500, 14), INK, 'center')
    text(r.sum, sumX, y + 11, f(600, 14.5), INK, 'right')
    y += h
  })

  // the amounts on cream, the total in red under a dashed rule
  const lf = f(400, 13.5)
  c.fillStyle = CREAM; c.fillRect(0, y, W, 10 + p.fees.length * 24 + 6 + 62)
  y += 10
  for (const l of p.fees) {
    text(lines(width(lf), l.label, W - 2 * PAD - 120, 1)[0] ?? '', PAD, y + 4, lf, MUTED)
    text(l.value, W - PAD, y + 4, lf, l.off ? RED : INK, 'right')
    y += 24
  }
  y += 6
  if (p.fees.length) {
    c.strokeStyle = '#d9c6aa'; c.lineWidth = 1; c.setLineDash([5, 4])
    c.beginPath(); c.moveTo(PAD, y + 0.5); c.lineTo(W - PAD, y + 0.5); c.stroke(); c.setLineDash([])
  }
  text(p.total.label, PAD, y + 12, f(600, 15), INK)
  if (p.pay) text(lines(width(f(400, 12.5)), p.pay, W - 2 * PAD - 160, 1)[0] ?? '', PAD, y + 35, f(400, 12.5), MUTED)
  text(p.total.value, W - PAD, y + 12, f(700, 24), RED, 'right')
  y += 62

  // who it is for
  if (p.info.length) {
    c.fillStyle = RULE; c.fillRect(0, y, W, 1)
    const labW = 64, valX = PAD + labW, valW = W - PAD - valX
    const rows = p.info.map(l => ({ l, v: lines(width(f(400, 14)), l.value, valW, 4) }))
    const h = 12 + rows.reduce((s, r) => s + r.v.length * 20 + 6, 0) + 6
    c.fillStyle = '#fff'; c.fillRect(0, y + 1, W, h)
    let yy = y + 13
    for (const r of rows) {
      text(lines(width(f(400, 13)), r.l.label, labW - 8, 1)[0] ?? '', PAD, yy + 1, f(400, 13), MUTED)
      r.v.forEach((l, k) => text(l, valX, yy + k * 20, f(400, 14), INK))
      yy += r.v.length * 20 + 6
    }
    y += 1 + h
  }
  // a gold edge at the foot, as on the order desk
  c.fillStyle = GOLD; c.fillRect(0, y, W, 4)
  return y + 4
}

// drawOrderPicture answers the picture as a PNG, three times the size it is
// laid out at so it stays sharp on a phone.
export async function drawOrderPicture(p: OrderPicture): Promise<Blob> {
  await document.fonts?.ready
  const scrap = document.createElement('canvas')
  scrap.width = W; scrap.height = 1
  const h = paint(scrap.getContext('2d')!, p)
  const cv = document.createElement('canvas')
  cv.width = W * SCALE; cv.height = Math.ceil(h * SCALE)
  const c = cv.getContext('2d')!
  c.scale(SCALE, SCALE)
  paint(c, p)
  return new Promise((resolve, reject) => cv.toBlob(b => b ? resolve(b) : reject(new Error('no picture')), 'image/png'))
}

// copyPicture puts the picture on the clipboard; where the browser cannot
// (an older one, a page not on https) it is downloaded instead. Call it in the
// click itself, the picture still being drawn: Safari copies only inside the
// click.
export async function copyPicture(png: Promise<Blob>, file: string): Promise<'copied' | 'saved'> {
  try {
    if (typeof ClipboardItem === 'undefined' || !navigator.clipboard?.write) throw new Error('no picture clipboard')
    await navigator.clipboard.write([new ClipboardItem({ 'image/png': png })])
    return 'copied'
  } catch {
    const a = document.createElement('a')
    a.href = URL.createObjectURL(await png)
    a.download = file
    a.click()
    setTimeout(() => URL.revokeObjectURL(a.href), 10000)
    return 'saved'
  }
}

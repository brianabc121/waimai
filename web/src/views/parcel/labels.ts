// 标签模板和打印 (docs/PARCEL_DESIGN.md §5.3, §5.4, §5.6, §19, 快递集运第四批):
// three labels for thermal printers, on the paper the store set (100×100 by
// default; 100×150, 75×50, 60×40):
//   库位标签  a parcel taken in: the mark big, its shelf, a QR of its tracking
//            number (the desk and the packing panel find it by that)
//   箱唛      a packed box: the mark, box 1/2, a QR of the box's code (the
//            batch and the arrivals scan it), the line, where it goes
//   上架标签  a box arrived at the pickup point: the mark, its shelf, the
//            shipment and the box
// The customer's name is printed only when the store says so: a label goes
// through many hands, the mark is enough to find whose it is.
// Printing goes through a hidden frame, so no window opens and nothing is
// blocked; the browser's print dialog picks the printer.
import QRCode from 'qrcode'
import { get } from '../../api'
import { t } from '../../i18n'
import { kg, lineName, parcelBase, type ParcelBox, type ParcelInfo, type ParcelSettings, type ParcelView } from '../../parcel'
import type { Order } from '../../types'
import './parcelTools'

export const LABEL_SIZES = ['100x100', '100x150', '75x50', '60x40'] as const

// Label is what one label says: big is the mark, corner the shelf or box
// number, qr what the code holds, lines the small print under it.
export interface Label { big: string; corner: string; qr: string; lines: string[] }

const esc = (s: string) => s.replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c] as string))
const day = (iso: string | null | undefined) => iso ? iso.slice(0, 10) : ''

export function sizeOf(size: string): { w: number; h: number } {
  const [w, h] = (LABEL_SIZES.includes(size as never) ? size : '100x100').split('x').map(Number)
  return { w, h }
}

// labelPage is the whole page to print: one label a page, each with its QR
// as SVG (from qrSVG), sized for the paper.
export function labelPage(labels: (Label & { svg: string })[], size: string): string {
  const { w, h } = sizeOf(size)
  const wide = w / h >= 1.4 // 75×50, 60×40: the code on the left, the words on the right
  const unit = Math.min(w, h)
  const big = Math.round(unit * (wide ? 0.2 : 0.17) * 10) / 10
  const small = Math.max(2.4, Math.round(unit * (wide ? 0.075 : 0.05) * 10) / 10)
  const qr = Math.round(unit * (wide ? 0.62 : 0.5))
  const css = `@page { size: ${w}mm ${h}mm; margin: 0 }
* { box-sizing: border-box; margin: 0; padding: 0 }
body { font-family: "Noto Sans SC", "PingFang SC", "Microsoft YaHei", Arial, sans-serif; color: #000; background: #fff }
.label { width: ${w}mm; height: ${h}mm; padding: ${unit * 0.04}mm; overflow: hidden; page-break-after: always; break-after: page;
  display: grid; gap: ${unit * 0.02}mm; ${wide ? 'grid-template-columns: auto 1fr; align-items: center' : 'grid-template-rows: auto auto 1fr; justify-items: center'} }
.label:last-child { page-break-after: auto; break-after: auto }
.top { display: flex; justify-content: space-between; align-items: baseline; width: 100%; gap: 2mm }
.big { font-size: ${big}mm; font-weight: 800; letter-spacing: 0.02em; line-height: 1.05; word-break: break-all }
.corner { font-size: ${big * 0.6}mm; font-weight: 700; border: 0.4mm solid #000; padding: 0 1.2mm; white-space: nowrap }
.qr svg { width: ${qr}mm; height: ${qr}mm; display: block }
.lines { font-size: ${small}mm; line-height: 1.3; ${wide ? '' : 'text-align: center; width: 100%'} }
.lines div { white-space: nowrap; overflow: hidden; text-overflow: ellipsis }`
  const one = (l: Label & { svg: string }) => {
    const top = `<div class="top"><div class="big">${esc(l.big)}</div>${l.corner ? `<div class="corner">${esc(l.corner)}</div>` : ''}</div>`
    const lines = `<div class="lines">${l.lines.filter(Boolean).map(x => `<div>${esc(x)}</div>`).join('')}</div>`
    const code = `<div class="qr">${l.svg}</div>`
    return wide ? `<section class="label">${code}<div>${top}${lines}</div></section>` : `<section class="label">${top}${code}${lines}</section>`
  }
  return `<!doctype html><html><head><meta charset="utf-8"><title>labels</title><style>${css}</style></head><body>${labels.map(one).join('')}</body></html>`
}

export const qrSVG = (text: string) => QRCode.toString(text || '-', { type: 'svg', margin: 0, errorCorrectionLevel: 'M' })

// printLabels prints the labels on the store's paper.
export async function printLabels(labels: Label[], size: string): Promise<void> {
  if (!labels.length) return
  const withCodes = await Promise.all(labels.map(async l => ({ ...l, svg: await qrSVG(l.qr) })))
  document.querySelector('iframe[data-label-print]')?.remove()
  const frame = document.createElement('iframe')
  frame.setAttribute('data-label-print', size)
  frame.setAttribute('aria-hidden', 'true')
  frame.style.cssText = 'position:fixed;right:0;bottom:0;width:0;height:0;border:0;visibility:hidden'
  document.body.appendChild(frame)
  const doc = frame.contentDocument!
  doc.open(); doc.write(labelPage(withCodes, size)); doc.close()
  await new Promise(r => setTimeout(r, 50))
  frame.contentWindow?.focus()
  frame.contentWindow?.print()
}

// ---- the three labels ----

export function parcelLabel(p: ParcelView, name: boolean): Label {
  return {
    big: p.mark || t('jy.lb.unknown'), corner: p.shelf ?? '', qr: p.tracking,
    lines: [p.tracking, [p.weight_g ? kg(p.weight_g) : '', p.stored_at ? `${t('jy.lb.in')} ${day(p.stored_at)}` : ''].filter(Boolean).join(' · '),
      p.warehouse_name, name ? p.customer_name ?? '' : ''],
  }
}

function whereTo(o: Order, s: ParcelInfo): string {
  if (s.point) return s.point.name
  return [o.address_line].filter(Boolean).join(' ').slice(0, 40)
}

export function boxLabel(o: Order, s: ParcelInfo, b: ParcelBox, name: boolean): Label {
  return {
    big: s.mark, corner: `${b.no}/${s.boxes.length}`, qr: b.code,
    lines: [b.code, s.line ? lineName(s.line) : '', `${kg(b.weight_g)} · ${b.l}×${b.w}×${b.h}`, whereTo(o, s), name ? o.customer_name : ''],
  }
}

export function shelfLabel(o: Order, s: ParcelInfo, b: ParcelBox, name: boolean): Label {
  return {
    big: s.mark, corner: b.shelf ?? '', qr: b.code,
    lines: [`${o.public_no} · ${t('jy.lb.box', { n: b.no, of: s.boxes.length })}`, s.point?.name ?? '', name ? o.customer_name : ''],
  }
}

// a sample to try the printer with
export function sampleLabel(): Label {
  return { big: 'ABC000123', corner: 'A-01', qr: 'SF1234567890', lines: ['SF1234567890', `2.345 kg · ${t('jy.lb.in')} 2026-12-04`, t('jy.lb.sample')] }
}

// ---- the store's paper ----

type Paper = Pick<ParcelSettings, 'label_size' | 'label_name'>
const papers = new Map<string, Promise<Paper>>()
export function labelSettings(): Promise<Paper> {
  const base = parcelBase()
  let p = papers.get(base)
  if (!p) {
    p = get<ParcelSettings>(`${base}/settings`).then(s => ({ label_size: s.label_size || '100x100', label_name: !!s.label_name }))
      .catch(() => { papers.delete(base); return { label_size: '100x100', label_name: false } })
    papers.set(base, p)
  }
  return p
}
export function forgetLabelSettings() { papers.clear() }

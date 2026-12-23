// Rows copied from Excel, a Google sheet or a table in a chat and pasted
// into the grid (docs/INVENTORY_FORM_DESIGN.md §14.5, Q28): each row's name
// (or code, or barcode), quantity, unit and price, by the columns' heads
// when the first row has them, else by what the cells look like: the first
// that is not a number is the name, then the numbers are the quantity, the
// price and the amount, a short word the unit ("3箱" is 3 of 箱). A line
// without tabs is split at its spaces. The server puts the names to stock
// items. Nothing here knows the language of the page.

// label: the name as pasted when a code was pasted too (name is then the code, found first)
export interface PastedRow { name: string; qty: string; unit: string; price: string; amount: string; label?: string }

const HEADS: [keyof PastedRow | 'code', RegExp][] = [
  ['code', /^(编号|編號|代码|代碼|货号|貨號|code|sku|item\s*code)$/i],
  ['name', /^(名称|名稱|品名|商品|商品名称|库存品|庫存品|货品|貨品|物品|名字|品项|品項|name|item|product|description|stock\s*item)$/i],
  ['qty', /^(数量|數量|件数|件數|qty|quantity|count)$/i],
  ['unit', /^(单位|單位|unit|uom)$/i],
  ['price', /^(单价|單價|价格|價格|进价|進價|price|unit\s*price)$/i],
  ['amount', /^(金额|金額|小计|小計|合计|合計|总价|總價|amount|total|subtotal)$/i],
]
const NUM = /^[₱$¥€£]?\s*[\d,]*\.?\d+$/
const QTY_UNIT = /^([\d,]*\.?\d+)\s*([^\d\s.,]{1,6})$/

const clean = (s: string) => s.replace(/ /g, ' ').trim()
const isNum = (s: string) => NUM.test(s)
export const numOf = (s: string) => s.replace(/[₱$¥€£,\s]/g, '')

// a line without tabs: the words up to the first number are the name
function splitLine(line: string): string[] {
  if (line.includes('\t')) return line.split('\t').map(clean)
  const wide = line.split(/\s{2,}/).map(clean).filter(Boolean)
  if (wide.length > 1) return wide
  const words = line.split(/\s+/).map(clean).filter(Boolean)
  const k = words.findIndex((w, i) => i > 0 && (isNum(w) || QTY_UNIT.test(w)))
  return k > 0 ? [words.slice(0, k).join(' '), ...words.slice(k)] : [words.join(' ')]
}

function headOf(cells: string[]): Map<number, string> | null {
  const m = new Map<number, string>()
  cells.forEach((c, i) => {
    const w = c.replace(/[:：\s]+$/, '')
    const h = HEADS.find(([, re]) => re.test(w))
    if (h && ![...m.values()].includes(h[0])) m.set(i, h[0])
  })
  const kinds = [...m.values()]
  return (kinds.includes('name') || kinds.includes('code')) && kinds.length >= 2 ? m : null
}

function byLook(cells: string[]): PastedRow {
  const r: PastedRow = { name: '', qty: '', unit: '', price: '', amount: '' }
  const nums: string[] = []
  for (const c of cells) {
    if (!c) continue
    if (!r.name && !isNum(c) && !QTY_UNIT.test(c)) { r.name = c; continue }
    const qu = QTY_UNIT.exec(c)
    if (qu && !nums.length) { nums.push(numOf(qu[1])); r.unit = r.unit || qu[2]; continue }
    if (isNum(c)) { nums.push(numOf(c)); continue }
    if (r.name && !r.unit && c.length <= 6) r.unit = c
  }
  ;[r.qty = '', r.price = '', r.amount = ''] = nums
  return r
}

export function parsePaste(text: string): PastedRow[] {
  const lines = text.replace(/\r\n?/g, '\n').split('\n').filter(l => l.trim())
  if (!lines.length) return []
  const rows = lines.map(splitLine)
  const head = headOf(rows[0])
  const out: PastedRow[] = []
  for (const cells of head ? rows.slice(1) : rows) {
    let r: PastedRow
    if (head) {
      r = { name: '', qty: '', unit: '', price: '', amount: '' }
      let code = ''
      head.forEach((k, i) => {
        const v = cells[i] ?? ''
        if (k === 'code') code = v
        else if (k === 'qty') {
          const qu = QTY_UNIT.exec(v)
          if (qu) { r.qty = numOf(qu[1]); r.unit = r.unit || qu[2] } else r.qty = numOf(v)
        } else if (k === 'price' || k === 'amount') r[k] = numOf(v)
        // a blank 单位 cell leaves the unit written with the quantity (3箱)
        else if (k === 'unit') { if (v) r.unit = v }
        else r[k as keyof PastedRow] = v
      })
      // the code finds it before the name
      if (code) { r.label = r.name || undefined; r.name = code }
    } else r = byLook(cells)
    if (r.name) out.push(r)
  }
  return out
}

// PASTE_MAX is how many rows the server puts to stock items at a time
// (pasteRowsMax in internal/app/stock_paste.go, 200); cutPaste takes the
// first so many and says how many were left (review 5b80f72 F05b-6: the rest
// was cut without a word). It was 100 here while the server took 200 and
// each said it followed the other (review 21f1e0c F05a+F05b-9): 200 it is,
// here, there and in docs/INVENTORY_FORM_DESIGN.md §14.5. A document still
// holds its own number of rows (100), and what does not fit is told apart.
export const PASTE_MAX = 200
export function cutPaste(rows: PastedRow[]): { rows: PastedRow[]; cut: number } {
  return { rows: rows.slice(0, PASTE_MAX), cut: Math.max(0, rows.length - PASTE_MAX) }
}

// fillRows puts a list into the rows of a document one by one; put says
// false when no row is free any more (the document is full). It returns how
// many of the list were left out.
export function fillRows<T>(list: T[], put: (x: T) => boolean): number {
  for (let i = 0; i < list.length; i++) if (!put(list[i])) return list.length - i
  return 0
}

// several cells (a row of tabs, or lines): a paste for the grid, not for a cell
export const manyCells = (text: string) => /\t|\n./.test(text.replace(/\r/g, '').trim())

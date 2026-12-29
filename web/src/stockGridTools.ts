// The tools of a stock document written as a grid on a computer, shared by
// its forms (docs/INVENTORY_FORM_DESIGN.md §14.4–14.5): picking many at once
// (F7), rows pasted from Excel put to stock items, a new stock item made from
// the grid (Alt+N), the grid copied out as a table, what the row's stock
// item has on the way and its last prices, and a document not sent kept on
// this computer. The form keeps its lines and their rules; it says how a
// stock item goes into a line.
import { computed, onMounted, ref, shallowRef, watch, type Ref } from 'vue'
import { get, post } from './api'
import { t } from './i18n'
import { PASTE_MAX, cutPaste, fillRows, parsePaste } from './gridPaste'
import { stockError, toMilli, qtyNum, type StockItem } from './stock'
import { clearDraft, loadDraft, saveDraft, type ItemBuying } from './stockGridMore'
import type { InvoiceLine } from './stockTools'

export interface ToolLine { stock_item_id: number; unit_id: number; qty: string }
// a stock item picked many at once, a row pasted
export interface Picked { stock_item_id: number; unit_id: number | null; qty: string }
// unit_text: the unit word the row was written with, kept with what was put by hand
export interface PasteRow { stock_item_id: number; unit_id: number | null; qty: string; price: string; invoice: string; unit_text?: string; hand: boolean; qty_changed?: boolean }
interface Sheet { focusAt(r: number, c: string): void; asText(keep?: (row: any) => boolean): string }

export interface GridToolsOptions<L extends ToolLine, D> {
  base: string
  lines: () => L[]
  blank: () => L
  // how many lines a document takes
  max: number
  items: () => StockItem[]
  row: Ref<number>
  sheet: Ref<Sheet | null>
  // a stock item put in a line: its unit (null the one it is bought in) and what follows (a price)
  put: (l: L, id: number, unit: number | null) => void
  // a line the tools leave alone (an order's line), the tools off (against an order)
  locked?: (l: L) => boolean
  off?: () => boolean
  // the document's supplier, for the names pasted
  supplier?: () => number
  // a row pasted: its price and its name as pasted
  pasted?: (l: L, p: PasteRow) => void
  // the page is showing (the row's buying is read only then)
  page: () => boolean
  // a new stock item made: the overview read again
  reload: () => void
  error: Ref<string>
  // kept on this computer: the kind of document and which one, whether it is
  // kept now, what is kept and put back, whether a kept one still fits, and
  // whether what is written is worth keeping
  draft?: {
    kind: string; ref: () => number | string; on: () => boolean
    // whether the draft kept is this form's own: one opened to put a receipt
    // right, or with what a reminder filled in, shares its place with a new
    // document's draft and leaves that alone (review bea0966 F05a+F05b-8)
    own?: () => boolean
    snap: () => D; restore: (d: D) => void; fits?: (d: D) => boolean; worth?: () => boolean
    // the form's Idempotency-Key: kept with the document, and put back with it
    idem?: () => string; reidem?: (key: string) => void
  }
}

export function useGridTools<L extends ToolLine, D = unknown>(o: GridToolsOptions<L, D>) {
  const off = () => !!o.off?.()
  const free = (l: L) => !l.stock_item_id && !o.locked?.(l)
  // the line a stock item goes to: the next empty one from row at, else a new one
  function freeLine(at: number): L | null {
    const lines = o.lines()
    for (let i = Math.max(0, at); i < lines.length; i++) if (free(lines[i])) return lines[i]
    for (const l of lines) if (free(l)) return l
    if (lines.length >= o.max) return null
    lines.push(o.blank())
    return lines[lines.length - 1]
  }

  // ---- F7 ----
  const picking = ref(false)
  function onPick() { if (!off()) picking.value = true }
  function pickedIn(list: Picked[]) {
    picking.value = false
    const left = fillRows(list, p => {
      // already in the grid in that unit: the quantity is added
      const same = o.lines().find(l => l.stock_item_id === p.stock_item_id && l.unit_id === (p.unit_id ?? 0) && !o.locked?.(l))
      if (same) { same.qty = qtyNum(toMilli(same.qty) + toMilli(p.qty)); return true }
      const l = freeLine(o.row.value)
      if (!l) return false
      o.put(l, p.stock_item_id, p.unit_id ?? 0)
      l.qty = p.qty
      return true
    })
    said(left, 0)
  }
  // rows that did not go in are said, not dropped without a word (review
  // 5b80f72 F05b-6): the document is full (left), or more was pasted than
  // is read at a time (cut)
  function said(left: number, cut: number) {
    const parts = [left > 0 ? t('kc.gm.over', { n: left, max: o.max }) : '', cut > 0 ? t('kc.gm.paste_cut', { n: cut, max: PASTE_MAX }) : '']
      .filter(Boolean)
    if (parts.length) o.error.value = parts.join(' ')
  }

  // ---- pasted from Excel or a chat ----
  const pasting = ref<{ lines: InvoiceLine[]; labels: string[]; at: number; cut: number } | null>(null)
  async function onPaste(text: string, at: number) {
    if (off()) return
    const { rows, cut } = cutPaste(parsePaste(text))
    if (!rows.length) { o.error.value = t('kc.gm.paste_none'); return }
    o.error.value = ''
    const sup = o.supplier?.() ?? 0
    try {
      const r = await post<{ lines: InvoiceLine[] }>(`${o.base}/stock/paste`, {
        supplier_id: sup > 0 ? sup : null, rows: rows.map(x => ({ name: x.name, qty: x.qty, unit: x.unit, price: x.price, amount: x.amount })),
      })
      pasting.value = { lines: r.lines, labels: rows.map(x => x.label ?? x.name), at, cut }
    } catch (e) { o.error.value = stockError(e) }
  }
  async function pasteIn(rows: PasteRow[]) {
    const at = pasting.value?.at ?? o.lines().length
    const cut = pasting.value?.cut ?? 0
    pasting.value = null
    const left = fillRows(rows, p => {
      const l = freeLine(at)
      if (!l) return false
      o.put(l, p.stock_item_id, p.unit_id ?? 0)
      l.qty = p.qty
      o.pasted?.(l, p)
      return true
    })
    said(left, cut)
    // what was put by hand is remembered for the next time, sent or not
    const hand = rows.filter(r => r.hand && r.invoice)
    if (!hand.length) return
    const sup = o.supplier?.() ?? 0
    try {
      await post(`${o.base}/stock/paste/names`, { supplier_id: sup > 0 ? sup : null,
        names: hand.map(r => ({ name: r.invoice, stock_item_id: r.stock_item_id, unit_id: r.unit_id, unit_text: r.unit_text ?? '', qty_changed: !!r.qty_changed })) })
    } catch { /* not remembered: picked again next time */ }
  }

  // ---- Alt+N: a new stock item named as typed, put in the row ----
  const creating = ref<{ at: number; name: string } | null>(null)
  const waiting = ref<{ at: number; id: number } | null>(null)
  function onCreate(at: number, name: string) { if (!off()) creating.value = { at, name } }
  function created(id?: number) {
    const at = creating.value?.at ?? o.row.value
    creating.value = null
    if (!id) return
    waiting.value = { at, id }
    o.reload()
  }
  // once the overview has it, it goes in the row it was made from
  watch(() => o.items(), list => {
    const w = waiting.value
    if (!w || !list.some(x => x.id === w.id)) return
    waiting.value = null
    const lines = o.lines()
    const l = lines[w.at] && free(lines[w.at]) ? lines[w.at] : freeLine(w.at)
    if (l) { o.put(l, w.id, null); o.sheet.value?.focusAt(lines.indexOf(l), 'qty') }
  })

  // ---- the grid copied out as a table ----
  const copied = ref('')
  async function copyOut() {
    const text = o.sheet.value?.asText((l: L) => !!l.stock_item_id) ?? ''
    try { await navigator.clipboard.writeText(text) } catch {
      const ta = document.createElement('textarea')
      ta.value = text; document.body.appendChild(ta); ta.select()
      try { document.execCommand('copy') } catch { /* nothing */ }
      ta.remove()
    }
    copied.value = t('kc.gm.copied')
    setTimeout(() => { copied.value = '' }, 4000)
  }

  // ---- what the row's stock item has on the way and its last three prices ----
  const buying = ref(new Map<number, ItemBuying>())
  const rowLine = computed(() => o.lines()[o.row.value] ?? null)
  watch(() => o.page() ? rowLine.value?.stock_item_id ?? 0 : 0, async id => {
    if (!id || buying.value.has(id)) return
    try {
      const b = await get<ItemBuying>(`${o.base}/stock/items/${id}/buying`)
      buying.value = new Map(buying.value).set(id, b)
    } catch { /* none shown */ }
  }, { immediate: true })
  const rowBuying = computed(() => rowLine.value ? buying.value.get(rowLine.value.stock_item_id) ?? null : null)

  // ---- a document not sent, kept on this computer (Q30) ----
  const branch = o.base.replace(/\D+/g, '')
  const d = o.draft
  const kept = shallowRef<{ at: number; data: D; idem?: string } | null>(null)
  let asked = false
  let timer = 0
  onMounted(() => {
    if (!d || !d.on()) return
    const x = loadDraft<D>(d.kind, branch, d.ref())
    if (!x) return
    if (d.fits && !d.fits(x.data)) { clearDraft(d.kind, branch, d.ref()); return }
    kept.value = x
  })
  function takeDraft() {
    const x = kept.value
    kept.value = null; asked = true
    if (x && d) { if (x.idem) d.reidem?.(x.idem); d.restore(x.data) }
  }
  function dropDraft() {
    kept.value = null; asked = true
    if (d) clearDraft(d.kind, branch, d.ref())
  }
  function clearKept() {
    clearTimeout(timer)
    if (d && (!d.own || d.own())) clearDraft(d.kind, branch, d.ref())
  }
  if (d) {
    watch(() => d.snap(), () => {
      // a draft found is asked about first, so it is not written over
      if (!d.on() || kept.value) return
      clearTimeout(timer)
      timer = window.setTimeout(() => {
        if (!asked && d.worth && !d.worth()) return
        // every line taken out: the draft kept goes too, so it is not
        // offered back (review 5b80f72 F05b-18)
        if (!o.lines().some(l => l.stock_item_id)) { clearDraft(d.kind, branch, d.ref()); return }
        saveDraft<D>(d.kind, branch, d.ref(), d.snap(), d.idem?.())
      }, 600)
    }, { deep: true })
  }
  // The page took a new key (what went under the old one is another
  // document, in the books already): the draft kept goes with the new one.
  function rekey() {
    if (!d || !d.on()) return
    clearTimeout(timer)
    if (!o.lines().some(l => l.stock_item_id)) { clearDraft(d.kind, branch, d.ref()); return }
    saveDraft<D>(d.kind, branch, d.ref(), d.snap(), d.idem?.())
  }
  const draftTime = (at: number) => new Date(at).toLocaleString([], { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' })

  return {
    picking, onPick, pickedIn, pasting, onPaste, pasteIn, creating, onCreate, created, copied, copyOut,
    rowLine, rowBuying, kept, takeDraft, dropDraft, clearKept, rekey, draftTime, freeLine,
  }
}

<script setup lang="ts">
// A document written as a grid, like a finance program's (docs/
// INVENTORY_FORM_DESIGN.md §14): one line a row, the columns named on top,
// the row's number on the left, the cells nobody writes grey, the totals at
// the bottom. The keyboard runs it: Enter goes to the next cell to write
// (each kind of document has its route), Shift+Enter back, ↑ ↓ the same
// column, → ← on past a cell's end, F8 copies the cell above, Ctrl+Delete
// takes the row away, Ctrl+Enter sends the document, Esc closes the list or
// puts the cell back. A stock item is found by typing its name, its own
// code, the initials of its pinyin (芋圆粉 yyf) or scanning its barcode
// (§14.4); a quantity may be a sum (3×12). F7 asks the form to pick many at
// once, Alt+N for a new stock item, rows pasted from Excel go to the form
// (§14.5). The grid only writes cells: what a row is worth, what is wrong
// with it and the sending stay with the form. Given its kind of document,
// each person keeps which columns show, in what order and how wide (Q29: on
// this computer, by the person signed in); the stock item and the cells on
// the Enter route always show.
import { computed, nextTick, reactive, ref, toRaw, watch } from 'vue'
import { t } from '../../i18n'
import { session } from '../../session'
import { calcQty } from '../../gridCalc'
import { manyCells } from '../../gridPaste'
import { firstMark, markKey, rowNamer, staleMarks, type Left } from '../../gridMarks'
import { type Cell, type GridCol } from '../../grid'
import { scanned, type StockItem, unitLabel } from '../../stock'
import '../../stockReceipts'
import '../../stockGridMore'

const props = defineProps<{
  cols: GridCol[]; rows: any[]; items?: StockItem[]
  // stock items listed first (this supplier's); what a stock item's line in the list says
  first?: Set<number>; meta?: (it: StockItem) => string
  // the last row's Enter adds one; the totals under each column; a new stock item may be made from the list
  canAdd?: boolean; foot?: Record<string, string>; test?: string; canNew?: boolean
  // the kind of document, for the columns kept (receive, order, waste…)
  kind?: string
  // a row may be moved up and down (Alt+↑ / Alt+↓): a template's shelf order
  canMove?: boolean
  // what a row is, for a page whose rows are made anew from what the server
  // sends (a count): the marks of its cells stay with it (gridMarks.ts)
  rowKey?: (row: any) => string | number
}>()
const emit = defineEmits<{
  add: []; remove: [number]; submit: []; focus: [number]
  // F7 at a row; Alt+N (or the list's last line) with what was typed; rows pasted at a row
  pick: [number]; create: [number, string]; paste: [string, number]
  // a row moved one up (−1) or down (1)
  move: [number, -1 | 1]
}>()
// ---- the columns each person keeps (Q29) ----
interface ColSet { order: string[]; hidden: string[]; width: Record<string, number> }
const colKey = props.kind ? `kc.cols.${session.user?.id ?? 0}.${props.kind}` : ''
function readCols(): ColSet {
  try {
    const v = colKey ? JSON.parse(localStorage.getItem(colKey) || 'null') : null
    if (v) return { order: v.order ?? [], hidden: v.hidden ?? [], width: v.width ?? {} }
  } catch { /* the default */ }
  return { order: [], hidden: [], width: {} }
}
const colSet = ref<ColSet>(readCols())
function keepCols() {
  if (!colKey) return
  const s = colSet.value
  if (!s.order.length && !s.hidden.length && !Object.keys(s.width).length) localStorage.removeItem(colKey)
  else localStorage.setItem(colKey, JSON.stringify(s))
}
// the stock item and the cells on the Enter route are not hidden
const must = (c: GridCol) => c.key === 'item' || c.stop === true || typeof c.stop === 'function'
// every column in the order kept (a column the form adds later goes last)
const ordered = computed(() => {
  const o = colSet.value.order
  if (!o.length) return props.cols
  const at = (c: GridCol, i: number) => { const k = o.indexOf(c.key); return k < 0 ? 1000 + i : k }
  return props.cols.map((c, i) => ({ c, at: at(c, i) })).sort((a, b) => a.at - b.at).map(x => x.c)
})
const shown = computed(() => ordered.value.filter(c => must(c) || !colSet.value.hidden.includes(c.key)))
const widthOf = (c: GridCol) => colSet.value.width[c.key] ? colSet.value.width[c.key] + 'px' : c.width
const colsOpen = ref(false)
function toggleCol(c: GridCol) {
  const h = colSet.value.hidden
  colSet.value.hidden = h.includes(c.key) ? h.filter(k => k !== c.key) : [...h, c.key]
  keepCols()
}
function moveCol(k: number, dir: -1 | 1) {
  const keys = ordered.value.map(c => c.key)
  const j = k + dir
  if (j < 0 || j >= keys.length) return
  ;[keys[k], keys[j]] = [keys[j], keys[k]]
  colSet.value.order = keys
  keepCols()
}
function resetCols() { colSet.value = { order: [], hidden: [], width: {} }; keepCols() }
// a column's head dragged at its edge: its width
function startResize(c: GridCol, e: MouseEvent) {
  const th = (e.target as HTMLElement).closest('th')
  if (!th) return
  const from = e.clientX
  const w0 = th.getBoundingClientRect().width
  const rtl = getComputedStyle(th).direction === 'rtl'
  const move = (ev: MouseEvent) => { colSet.value.width = { ...colSet.value.width, [c.key]: Math.max(48, Math.round(w0 + (rtl ? from - ev.clientX : ev.clientX - from))) } }
  const up = () => { window.removeEventListener('mousemove', move); window.removeEventListener('mouseup', up); keepCols() }
  window.addEventListener('mousemove', move)
  window.addEventListener('mouseup', up)
}
// a row with no stock item yet is not printed
const blank = (row: any) => row && typeof row === 'object' && 'stock_item_id' in row && !row.stock_item_id
const table = ref<HTMLTableElement | null>(null)
const editable = (c: GridCol, r: number) => c.kind !== 'show' && !!c.set && !c.ro?.(props.rows[r], r)
const stopAt = (c: GridCol, r: number) => typeof c.stop === 'function' ? c.stop(props.rows[r], r) : !!c.stop
const stops = (r: number) => shown.value.map((c, j) => (stopAt(c, r) && editable(c, r) ? j : -1)).filter(j => j >= 0)
const cells = (r: number) => shown.value.map((c, j) => (editable(c, r) ? j : -1)).filter(j => j >= 0)

// the cell being written: its text as typed (a sum, a name searched)
const draft = ref<{ r: number; c: number; text: string } | null>(null)
const at = ref({ r: -1, c: -1 })
let orig: Cell = null
const bad = ref('')
// a cell by its row and its column, not by where they stand (gridMarks.ts)
const nameOf = rowNamer()
const rowId = (row: any): string => row == null ? '' : props.rowKey ? `k${props.rowKey(row)}` : nameOf(toRaw(row))
const key = (r: number, c: number) => markKey(rowId(props.rows[r]), shown.value[c]?.key ?? '')
// sums that make no number, left when the cell was left: the cell keeps
// what was typed and its mark until it is put right or Esc takes it back,
// and the page does not send meanwhile (review 5b80f72 F05b-20: the text
// went, the cell showed the number before it and that was sent)
const stuck = reactive(new Map<string, Left>())
const isBad = (r: number, c: number) => bad.value === key(r, c) || stuck.has(key(r, c))
// A row taken out takes its marks with it, a column put away its own. A row
// added, rows moved or the list taken anew leave the rest: they were all
// wiped, the cell showed the number before it unmarked, and that was sent
// (review 21f1e0c F05a+F05b-2).
const rowIds = () => props.rows.map(rowId)
const colKeys = () => shown.value.map(c => c.key)
watch([() => props.rows, () => props.rows.length, shown], () => {
  for (const k of staleMarks(stuck, rowIds(), colKeys())) stuck.delete(k)
})
const itemName = (id: Cell) => props.items?.find(x => x.id === id)?.name ?? ''
function cellText(c: GridCol, row: any, i: number, j: number): string {
  const d = draft.value
  if (d && d.r === i && d.c === j) return d.text
  const left = stuck.get(key(i, j))
  if (left != null) return left.text
  const v = c.get(row, i)
  if (c.kind === 'item') return itemName(v)
  return v == null || v === false ? '' : String(v)
}
const roText = (c: GridCol, row: any, i: number) => c.text ? c.text(row, i) : c.kind === 'item' ? itemName(c.get(row, i)) : String(c.get(row, i) ?? '')

// ---- the stock item list ----
const hl = ref(0)
const hits = computed<StockItem[]>(() => {
  const d = draft.value
  if (!d || shown.value[d.c]?.kind !== 'item') return []
  const q = d.text.trim().toLowerCase()
  if (!q) return []
  const all = props.items ?? []
  const code = scanned(all, d.text)
  if (code) return [code.item]
  // its own code exactly, then the name, the code or the initials
  const own = all.find(x => !!x.code && x.code.toLowerCase() === q)
  const found = all.filter(x => x !== own && (x.name.toLowerCase().includes(q) || (!!x.code && x.code.toLowerCase().startsWith(q)) ||
    (!!x.py && x.py.startsWith(q))))
  const first = props.first
  const score = (x: StockItem) => (first?.has(x.id) ? 4 : 0) + (x.recent ? 2 : 0) + (x.name.toLowerCase().startsWith(q) ? 1 : 0)
  found.sort((a, b) => score(b) - score(a))
  return [...(own ? [own] : []), ...found].slice(0, 8)
})
const why = (it: StockItem) => props.first?.has(it.id) ? t('kc.gm.mine') : it.recent ? t('kc.gm.recent') : ''
const listAt = computed(() => draft.value && shown.value[draft.value.c]?.kind === 'item' && draft.value.text.trim() ? key(draft.value.r, draft.value.c) : '')
function pick(it: StockItem) {
  const d = draft.value
  if (!d) return
  shown.value[d.c].set?.(props.rows[d.r], it.id, d.r)
  draft.value = null
  void go(d.r, d.c, 1)
}

// ---- writing ----
function typed(c: GridCol, i: number, j: number, e: Event) {
  const text = (e.target as HTMLInputElement).value
  draft.value = { r: i, c: j, text }
  bad.value = ''
  stuck.delete(key(i, j))
  if (c.kind === 'item') { hl.value = 0; return }
  if (c.kind === 'num' && c.calc) {
    const v = calcQty(text)
    if (!text.trim()) c.set?.(props.rows[i], '', i)
    else if (v != null) c.set?.(props.rows[i], String(v), i)
    return
  }
  c.set?.(props.rows[i], text, i)
}
// a sum that makes no number stays to be put right
function settle(): boolean {
  const d = draft.value
  if (!d) return true
  const c = shown.value[d.c]
  if (c?.kind === 'num' && c.calc && d.text.trim() && calcQty(d.text) == null) { bad.value = key(d.r, d.c); return false }
  if (c?.kind === 'item') { draft.value = null; return true }
  draft.value = null
  return true
}
function chose(c: GridCol, i: number, e: Event) {
  const el = e.target as HTMLSelectElement
  const o = c.options?.(props.rows[i])[el.selectedIndex]
  if (o) c.set?.(props.rows[i], o.value, i)
}

// ---- moving ----
function el(r: number, c: number): HTMLElement | null {
  return table.value?.querySelector<HTMLElement>(`[data-r="${r}"][data-c="${c}"]`) ?? null
}
function focusCell(r: number, c: number, again = true) {
  const x = el(r, c)
  // a cell that only now takes input (a template's 怎么填 once its stock item is chosen) is drawn on the next tick
  if (!x) { if (again) void nextTick(() => focusCell(r, c, false)); return }
  x.focus()
  if (x instanceof HTMLInputElement && x.type === 'text') x.select()
}
async function go(r: number, c: number, dir: 1 | -1) {
  if (dir > 0) {
    const next = stops(r).find(j => j > c)
    if (next != null) return focusCell(r, next)
    for (let i = r + 1; i < props.rows.length; i++) if (stops(i).length) return focusCell(i, stops(i)[0])
    if (props.canAdd) {
      emit('add')
      await nextTick()
      const i = props.rows.length - 1
      if (stops(i).length) focusCell(i, stops(i)[0])
    }
    return
  }
  const prev = stops(r).filter(j => j < c).pop()
  if (prev != null) return focusCell(r, prev)
  for (let i = r - 1; i >= 0; i--) if (stops(i).length) return focusCell(i, stops(i)[stops(i).length - 1])
}
function upDown(r: number, c: number, dir: 1 | -1) {
  for (let i = r + dir; i >= 0 && i < props.rows.length; i += dir) if (editable(shown.value[c], i)) return focusCell(i, c)
}
function side(r: number, c: number, dir: 1 | -1) {
  const list = cells(r)
  const j = dir > 0 ? list.find(x => x > c) : list.filter(x => x < c).pop()
  if (j != null) focusCell(r, j)
}
function atEdge(x: HTMLElement, dir: 1 | -1): boolean {
  if (!(x instanceof HTMLInputElement) || x.type !== 'text') return true
  const s = x.selectionStart ?? 0
  const e = x.selectionEnd ?? 0
  if (s === 0 && e === x.value.length) return true
  return dir > 0 ? e === x.value.length : s === 0
}

function onKey(e: KeyboardEvent) {
  // an input method still putting a word together owns Enter and the
  // arrows (review 5b80f72 F05b-7)
  if (e.isComposing || e.keyCode === 229) return
  const x = e.target as HTMLElement
  const r = Number(x.dataset.r)
  const c = Number(x.dataset.c)
  if (Number.isNaN(r) || Number.isNaN(c)) return
  const col = shown.value[c]
  if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') {
    e.preventDefault()
    // held down it repeats: sent once (F05b-3)
    if (e.repeat || !settle()) return
    const first = firstMark(stuck, rowIds(), colKeys())
    if (first) { focusCell(first.r, first.c); return }
    emit('submit')
    return
  }
  if ((e.ctrlKey || e.metaKey) && e.key === 'Delete') {
    e.preventDefault()
    draft.value = null
    bad.value = ''
    // the marks of this row go with it (a last row is emptied, not taken out)
    const gone = rowId(props.rows[r])
    for (const [k, l] of [...stuck]) if (l.row === gone) stuck.delete(k)
    emit('remove', r)
    void nextTick(() => {
      const i = Math.min(r, props.rows.length - 1)
      if (i < 0) return
      const j = cells(i).includes(c) ? c : cells(i)[0] ?? c
      // the row that came up is in the same cell, which keeps the focus and
      // gets no focusin: what Esc puts back is its own value, not that of the
      // row taken out (review 5b80f72 F05b-1)
      at.value = { r: i, c: j }
      orig = shown.value[j]?.get(props.rows[i], i) ?? null
      focusCell(i, j)
    })
    return
  }
  if (e.key === 'F7') {
    e.preventDefault()
    if (settle()) emit('pick', r)
    return
  }
  if (e.altKey && (e.key === 'n' || e.key === 'N' || e.code === 'KeyN') && props.canNew) {
    e.preventDefault()
    const d = draft.value
    const text = d && d.r === r && d.c === c ? d.text.trim() : ''
    draft.value = null
    emit('create', r, text)
    return
  }
  if (e.key === 'F8') {
    e.preventDefault()
    if (r > 0 && editable(col, r)) {
      draft.value = null
      // the cell holds the number above now: what was stuck in it is gone
      // with its mark (review 21f1e0c F05a+F05b-12)
      stuck.delete(key(r, c))
      if (bad.value === key(r, c)) bad.value = ''
      col.set?.(props.rows[r], col.get(props.rows[r - 1], r - 1), r)
      void nextTick(() => focusCell(r, c))
    }
    return
  }
  if (e.key === 'Escape') {
    e.preventDefault()
    if (listAt.value) { draft.value = null; return }
    draft.value = null
    bad.value = ''
    stuck.delete(key(r, c))
    if (editable(col, r) && col.get(props.rows[r], r) !== orig) col.set?.(props.rows[r], orig, r)
    return
  }
  if (e.key === 'Enter') {
    e.preventDefault()
    if (listAt.value) {
      const it = hits.value[hl.value]
      if (it) pick(it)
      else if (props.canNew) newFromList()
      return
    }
    if (x instanceof HTMLInputElement && x.type === 'checkbox' && !e.shiftKey) col.set?.(props.rows[r], !x.checked, r)
    if (settle()) void go(r, c, e.shiftKey ? -1 : 1)
    return
  }
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    const dir = e.key === 'ArrowDown' ? 1 : -1
    e.preventDefault()
    if (e.altKey && props.canMove && !listAt.value) {
      const to = r + dir
      if (to < 0 || to >= props.rows.length || !settle()) return
      emit('move', r, dir)
      void nextTick(() => focusCell(to, c))
      return
    }
    if (listAt.value) { hl.value = Math.max(0, Math.min(hits.value.length - 1, hl.value + dir)); return }
    if (settle()) upDown(r, c, dir)
    return
  }
  if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') {
    const dir = e.key === 'ArrowRight' ? 1 : -1
    if (!atEdge(x, dir)) return
    e.preventDefault()
    if (settle()) side(r, c, dir)
  }
}
// a cell clicked into is taken whole, as in a spreadsheet: typing writes over it
let fresh = false
function focusIn(e: FocusEvent) {
  const x = e.target as HTMLElement
  const r = Number(x.dataset.r)
  const c = Number(x.dataset.c)
  if (Number.isNaN(r) || Number.isNaN(c)) return
  // come back to the cell after the grid was left: what Esc puts back is
  // what it has now, not what it had the first time (F05b-1)
  if (at.value.r !== r || at.value.c !== c || away) orig = shown.value[c].get(props.rows[r], r)
  away = false
  at.value = { r, c }
  if (x instanceof HTMLInputElement && x.type === 'text') { x.select(); fresh = true }
  emit('focus', r)
}
function mouseUp(e: MouseEvent) {
  if (fresh) e.preventDefault()
  fresh = false
}
// the grid left for another part of the page (not the window losing focus,
// which gives the same cell back)
let away = false
function focusOut(e: FocusEvent) {
  const x = e.target as HTMLElement
  const to = e.relatedTarget as Node | null
  if (document.hasFocus() && !(to && table.value?.contains(to))) away = true
  const d = draft.value
  if (!d || Number(x.dataset.r) !== d.r || Number(x.dataset.c) !== d.c) return
  // a sum that makes no number stays in its cell, marked, to be put right;
  // the row keeps what it had before the cell was written in (not the last
  // part of the sum that made a number), which is what Esc shows again
  if (!settle()) {
    stuck.set(key(d.r, d.c), { row: rowId(props.rows[d.r]), col: shown.value[d.c]?.key ?? '', text: d.text })
    const c = shown.value[d.c]
    if (c && editable(c, d.r) && c.get(props.rows[d.r], d.r) !== orig) c.set?.(props.rows[d.r], orig, d.r)
  }
  draft.value = null
}
// the form sends the eye to a cell (要注意的)
function focusAt(r: number, colKey: string) {
  const j = shown.value.findIndex(c => c.key === colKey)
  const c = j >= 0 && editable(shown.value[j], r) ? j : stops(r)[0] ?? cells(r)[0]
  if (c != null) focusCell(r, c)
}
// several cells pasted: rows for the form to put to stock items; one goes in the cell
function onPaste(e: ClipboardEvent) {
  const text = e.clipboardData?.getData('text/plain') ?? ''
  if (!manyCells(text)) return
  e.preventDefault()
  draft.value = null
  const r = Number((e.target as HTMLElement).dataset.r)
  emit('paste', text, Number.isNaN(r) ? props.rows.length : r)
}
function newFromList() {
  const d = draft.value
  if (!d) return
  draft.value = null
  emit('create', d.r, d.text.trim())
}
// the grid as a table for Excel or a chat: the heads, then a line a row
function asText(keep?: (row: any) => boolean): string {
  const head = shown.value.map(c => c.label)
  const lines = props.rows.map((row, i) => keep && !keep(row) ? [] : shown.value.map(c => {
    const v = c.kind === 'check' ? (c.get(row, i) ? '✓' : '') : roText(c, row, i)
    return String(v ?? '').replace(/[\t\n]/g, ' ')
  }))
  return [head, ...lines.filter(l => l.some(v => v !== ''))].map(l => l.join('\t')).join('\n')
}
defineExpose({ focusAt, asText })
</script>

<template>
  <div class="sgrid-wrap">
    <table ref="table" class="sgrid" :data-testid="test ?? 'grid'" @keydown="onKey" @focusin="focusIn" @focusout="focusOut" @mouseup="mouseUp"
      @paste="onPaste">
      <colgroup><col class="rn" /><col v-for="c in shown" :key="c.key" :style="widthOf(c) ? { width: widthOf(c) } : undefined" /></colgroup>
      <thead><tr><th class="rn"><button v-if="kind" type="button" class="colbtn" data-testid="grid-cols" :title="t('kc.gd.cols')" :aria-label="t('kc.gd.cols')"
        @click="colsOpen = !colsOpen">⚙</button><template v-else>#</template></th>
        <th v-for="c in shown" :key="c.key" :class="{ right: c.right }" :data-col="c.key">{{ c.label }}<span v-if="kind" class="rs" aria-hidden="true"
          @mousedown.prevent="startResize(c, $event)" /></th></tr></thead>
      <tbody>
        <tr v-for="(row, i) in rows" :key="i" :class="{ cur: i === at.r, blank: blank(row) }" data-testid="grid-row" :data-row="i">
          <td class="rn">{{ i + 1 }}</td>
          <td v-for="(c, j) in shown" :key="c.key" :data-col="c.key"
            :class="[c.mark?.(row, i) ?? '', { right: c.right, ro: !editable(c, i), bad: isBad(i, j) }]" :data-stuck="isBad(i, j) || undefined">
            <span v-if="!editable(c, i)" class="rot" :data-testid="c.test">{{ roText(c, row, i) }}</span>
            <input v-else-if="c.kind === 'check'" type="checkbox" :checked="!!c.get(row, i)" :data-r="i" :data-c="j" :data-testid="c.test"
              @change="c.set?.(row, ($event.target as HTMLInputElement).checked, i)" />
            <select v-else-if="c.kind === 'select'" :data-r="i" :data-c="j" :data-testid="c.test" @change="chose(c, i, $event)">
              <option v-for="(o, k) in c.options?.(row) ?? []" :key="k" :selected="o.value === c.get(row, i)">{{ o.label }}</option></select>
            <div v-else-if="c.kind === 'item'" class="itc">
              <input type="text" autocomplete="off" :value="cellText(c, row, i, j)" :placeholder="c.ph?.(row, i) ?? t('kc.gd.find')"
                :data-r="i" :data-c="j" :data-testid="c.test" @input="typed(c, i, j, $event)" />
              <ul v-if="listAt === key(i, j)" class="hits" data-testid="grid-hits">
                <li v-for="(it, k) in hits" :key="it.id" :class="{ on: k === hl }" :data-item="it.name" @mousedown.prevent="pick(it)">
                  <span class="hn"><span v-if="it.code" class="ox-code">{{ it.code }}</span> <b>{{ it.name }}</b>
                    <em v-if="why(it)" class="why">{{ why(it) }}</em></span>
                  <span class="small muted">{{ meta?.(it) ?? unitLabel(it.unit) }}</span></li>
                <li v-if="!hits.length" class="none small muted">{{ t('kc.gd.none', { q: draft?.text ?? '' }) }}</li>
                <li v-if="canNew" class="new" data-testid="grid-new" @mousedown.prevent="newFromList">＋ {{ t('kc.gm.new', { q: draft?.text.trim() ?? '' }) }}
                  <span class="small muted">Alt+N</span></li>
              </ul>
            </div>
            <input v-else :type="c.kind === 'date' ? 'date' : 'text'" :inputmode="c.kind === 'num' ? 'decimal' : undefined" autocomplete="off"
              :value="cellText(c, row, i, j)" :placeholder="c.ph?.(row, i)" :data-r="i" :data-c="j" :data-testid="c.test"
              :title="isBad(i, j) ? t('kc.gd.calc_bad') : undefined" @input="typed(c, i, j, $event)" />
          </td>
        </tr>
      </tbody>
      <tfoot v-if="foot">
        <tr data-testid="grid-foot"><td class="rn">Σ</td>
          <td v-for="c in shown" :key="c.key" :class="{ right: c.right }" :data-col="c.key">{{ foot[c.key] ?? '' }}</td></tr>
      </tfoot>
    </table>
    <div v-if="colsOpen" class="colset" data-testid="grid-colset">
      <b>{{ t('kc.gd.cols_title') }}</b>
      <div v-for="(c, k) in ordered" :key="c.key" class="crow" :data-col="c.key">
        <label><input type="checkbox" :checked="must(c) || !colSet.hidden.includes(c.key)" :disabled="must(c)" data-testid="grid-col-show" @change="toggleCol(c)" />
          {{ c.label }}<small v-if="must(c)" class="muted"> · {{ t('kc.gd.cols_must') }}</small></label>
        <span class="mv"><button type="button" :disabled="k === 0" data-act="up" :aria-label="t('kc.gd.cols_up')" @click="moveCol(k, -1)">↑</button>
          <button type="button" :disabled="k === ordered.length - 1" data-act="down" :aria-label="t('kc.gd.cols_down')" @click="moveCol(k, 1)">↓</button></span>
      </div>
      <small class="muted">{{ t('kc.gd.cols_hint') }}</small>
      <div class="cfoot"><button type="button" class="btn small" data-testid="grid-cols-reset" @click="resetCols">{{ t('kc.gd.cols_reset') }}</button>
        <button type="button" class="btn small primary" data-testid="grid-cols-done" @click="colsOpen = false">{{ t('kc.gd.cols_done') }}</button></div>
    </div>
  </div>
</template>

<style scoped>
.sgrid-wrap { border: 1px solid var(--line); border-radius: 8px; background: #fff; position: relative; }
.sgrid .colbtn { border: 0; background: transparent; cursor: pointer; font-size: 14px; color: var(--muted); padding: 0; width: 100%; }
.sgrid .colbtn:hover { color: #c8102e; }
.sgrid .rs { position: absolute; top: 0; bottom: 0; inset-inline-end: -3px; width: 7px; cursor: col-resize; z-index: 2; }
.sgrid .rs:hover { background: rgba(200, 16, 46, .25); }
.colset { position: absolute; z-index: 30; top: 34px; inset-inline-start: 4px; width: 280px; background: #fff; border: 1px solid var(--line); border-radius: 10px;
  box-shadow: 0 8px 22px rgba(0, 0, 0, .14); padding: 10px 12px; display: grid; gap: 6px; }
.colset .crow { display: flex; justify-content: space-between; align-items: center; gap: 8px; }
.colset .crow label { display: flex; align-items: center; gap: 6px; min-width: 0; }
.colset .mv button { border: 1px solid var(--line); background: #fff; border-radius: 6px; width: 26px; height: 24px; cursor: pointer; color: var(--ink); }
.colset .mv button:disabled { opacity: .35; cursor: default; }
.colset .cfoot { display: flex; justify-content: space-between; gap: 8px; }
.sgrid { width: 100%; border-collapse: collapse; table-layout: fixed; font-size: 13px; }
.sgrid col.rn { width: 36px; }
.sgrid th { position: sticky; top: 0; background: #f6f2ea; font-weight: 600; text-align: start; padding: 6px 8px; border-bottom: 1px solid var(--line);
  white-space: nowrap; overflow: hidden; text-overflow: ellipsis; z-index: 1; }
.sgrid td { border-bottom: 1px solid #eee5d8; border-inline-start: 1px solid #f1ebe1; padding: 0; height: 32px; position: relative; }
.sgrid td.rn, .sgrid th.rn { text-align: center; color: var(--muted); background: #faf7f1; border-inline-start: 0; }
.sgrid td.ro { background: #f7f5f2; }
.sgrid .rot { display: block; padding: 0 8px; line-height: 32px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; color: #555; }
.sgrid .right, .sgrid .right input { text-align: end; }
.sgrid input[type=text], .sgrid input[type=date], .sgrid select { width: 100%; height: 32px; border: 0; border-radius: 0; padding: 0 8px; background: transparent;
  font: inherit; box-shadow: none; min-width: 0; }
.sgrid input[type=checkbox] { margin: 0 auto; display: block; }
.sgrid input:focus, .sgrid select:focus { outline: 2px solid #c8102e; outline-offset: -2px; background: #fffdf8; }
.sgrid tr.cur td.rn { background: #c8102e; color: #fff; }
.sgrid td.warn { background: #fff6dd; }
.sgrid td.bad { background: #fdecea; }
.sgrid td.ok { color: #1d7a3a; }
.sgrid tfoot td { position: sticky; bottom: 0; background: #f6f2ea; font-weight: 600; padding: 6px 8px; border-top: 2px solid var(--line); }
.itc { position: relative; }
.hits { position: absolute; z-index: 20; inset-inline-start: 0; top: 32px; min-width: 280px; max-height: 300px; overflow: auto; margin: 0; padding: 4px 0;
  list-style: none; background: #fff; border: 1px solid var(--line); border-radius: 8px; box-shadow: 0 6px 18px rgba(0, 0, 0, .12); }
.hits li { display: flex; justify-content: space-between; gap: 12px; padding: 6px 10px; cursor: pointer; }
.hits li.on, .hits li:hover { background: #fdf1e6; }
.hits li.none { cursor: default; }
.hits li.new { color: #c8102e; border-top: 1px solid #f1ebe1; }
.hits .hn { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.hits .why { font-style: normal; font-size: 11px; color: #9a6b00; background: #fff6dd; border-radius: 4px; padding: 0 4px; margin-inline-start: 4px; }
</style>

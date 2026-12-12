<script setup lang="ts">
// 退回供应商 TG- (docs/INVENTORY_DESIGN.md §9.4): what goes back, why, a
// photo. The stock goes out at its average cost; what the store owes the
// supplier comes down by what the supplier takes off (by default the last
// price paid this supplier for it, which may be changed). A supplier paid
// on the spot may give the money back there and then (§9.5): all of what
// it takes off unless less is typed. On a computer it is a whole page with a
// grid (docs/INVENTORY_FORM_DESIGN.md §14.6): what goes back, how many, why,
// what the supplier takes off (shown as the last price would make it); Enter
// goes stock item → how many → why; kept on this computer until sent.
import { computed, reactive, ref } from 'vue'
import { newKey, post } from '../../api'
import { money, t, toMinor } from '../../i18n'
import { MILLI, qtyNum, stockError, toMilli, type StockDoc, type StockItem, type StockOverview } from '../../stock'
import { supplierName, type Supplier } from '../../stockBuy'
import { gridPrefer, setGridPrefer, useWide, type Cell, type GridCol } from '../../grid'
import { useGridTools } from '../../stockGridTools'
import StockGrid from './StockGrid.vue'
import StockPage, { type Watch } from './StockPage.vue'
import StockPick from './StockPick.vue'
import StockPaste from './StockPaste.vue'
import StockItemForm from './StockItemForm.vue'
import StockPhotos from './StockPhotos.vue'
import '../../stockGridMore'

// canNew: a new stock item may be made from the grid (inventory.manage)
const props = defineProps<{ base: string; cur: string; overview: StockOverview; suppliers: Supplier[]; canNew?: boolean }>()
const emit = defineEmits<{ close: []; done: [StockDoc]; reload: [] }>()
const REASONS = ['broken', 'wrong', 'expired', 'quality', 'other']
interface Line { stock_item_id: number; unit_id: number; qty: string; bill: string; reason: string }
const blank = (): Line => ({ stock_item_id: 0, unit_id: 0, qty: '', bill: '', reason: 'broken' })
const f = reactive({ supplier_id: 0, note: '', photos: [] as number[], lines: [blank()] })
const back = reactive({ on: false, way: 'cash' as 'cash' | 'bank', amount: '', ref: '' })
const canBack = computed(() => !!props.overview.can_pay)
const key = newKey()
const error = ref('')
const busy = ref(false)
const shooting = ref(false)
const sup = computed(() => props.suppliers.find(s => s.id === f.supplier_id) ?? null)
// what this supplier supplies first
const picks = computed(() => {
  const mine = new Set(sup.value?.items.map(x => x.stock_item_id) ?? [])
  return [...props.overview.items].sort((a, b) => Number(mine.has(b.id)) - Number(mine.has(a.id)))
})
const itemOf = (id: number) => props.overview.items.find(x => x.id === id)
function pick(l: Line) {
  const si = sup.value?.items.find(x => x.stock_item_id === l.stock_item_id)
  const it = itemOf(l.stock_item_id)
  l.unit_id = si?.unit_id ?? (it?.units.find(u => u.buy_default) ?? it?.units[0])?.id ?? 0
}

async function save() {
  const lines = f.lines.filter(l => l.stock_item_id && Number(l.qty) > 0)
  if (!f.supplier_id || !lines.length) { error.value = t('kc.b.t.need'); return }
  error.value = ''; busy.value = true
  try {
    const d = await post<StockDoc>(`${props.base}/stock/returns`, {
      supplier_id: f.supplier_id, note: f.note, photo_ids: f.photos,
      refund: canBack.value && back.on ? { way: back.way, amount: toMinor(back.amount), ref: back.way === 'bank' ? back.ref : '' } : null,
      lines: lines.map(l => ({ stock_item_id: l.stock_item_id, unit_id: l.unit_id || null, unit_qty: toMilli(l.qty),
        bill: l.bill === '' ? null : toMinor(l.bill), reason: l.reason })),
    }, { 'Idempotency-Key': key })
    tools.clearKept()
    emit('done', d)
  } catch (e) { error.value = stockError(e) } finally { busy.value = false }
}

// ---- the page and its grid on a computer (§14.6) ----
const wide = useWide()
const prefer = ref(gridPrefer())
const page = computed(() => wide.value && prefer.value)
function switchTo(grid: boolean) { prefer.value = grid; setGridPrefer(grid) }
const sheetRef = ref<InstanceType<typeof StockGrid> | null>(null)
const row = ref(0)
const MAX = 100
const unitOf = (l: Line) => itemOf(l.stock_item_id)?.units.find(u => u.id === l.unit_id)
const factorOf = (l: Line) => unitOf(l)?.factor ?? MILLI
const unitName = (l: Line) => unitOf(l)?.name ?? itemOf(l.stock_item_id)?.unit ?? ''
const inUnit = (milli: number | null | undefined, l: Line) => milli == null || !l.stock_item_id ? '' : qtyNum(Math.round(milli * MILLI / factorOf(l)))
const str = (v: Cell) => v == null ? '' : String(v)
// what the supplier takes off when nothing is typed: what the store last
// paid it (the server's price is a thousandth of a cent per base unit)
const lastBill = (l: Line) => {
  const p = sup.value?.items.find(x => x.stock_item_id === l.stock_item_id)?.last_price
  return p == null || !l.stock_item_id || !(toMilli(l.qty) > 0) ? null : Math.round(toMilli(l.qty) * factorOf(l) / MILLI * p / 1_000_000)
}
const cols = computed<GridCol[]>(() => [
  { key: 'item', label: t('kc.gd.col.item'), kind: 'item', stop: l => !l.stock_item_id, width: '26%', test: 'grid-item',
    get: l => l.stock_item_id || null, set: (l, v) => { l.stock_item_id = Number(v) || 0; pick(l) } },
  { key: 'unit', label: t('kc.gd.col.unit'), kind: 'select', width: '80px', test: 'grid-unit', ro: l => !l.stock_item_id,
    options: l => [{ value: 0 as Cell, label: itemOf(l.stock_item_id)?.unit ?? '' }, ...(itemOf(l.stock_item_id)?.units ?? []).map(u => ({ value: u.id as Cell, label: u.name }))],
    get: l => l.unit_id, text: l => unitName(l), set: (l, v) => { l.unit_id = Number(v) || 0 } },
  { key: 'have', label: t('kc.gd.col.have'), kind: 'show', width: '72px', right: true, test: 'grid-have', get: l => inUnit(itemOf(l.stock_item_id)?.level?.qty, l) },
  { key: 'qty', label: t('kc.gd.col.back'), kind: 'num', calc: true, stop: true, width: '90px', right: true, test: 'grid-qty',
    get: l => l.qty, set: (l, v) => { l.qty = str(v) }, mark: l => l.stock_item_id && !(toMilli(l.qty) > 0) ? 'warn' : '' },
  { key: 'reason', label: t('kc.b.t.reason'), kind: 'select', stop: true, width: '110px', test: 'grid-reason', ro: l => !l.stock_item_id,
    options: () => REASONS.map(r => ({ value: r as Cell, label: t('kc.b.t.r.' + r) })), get: l => l.reason, text: l => t('kc.b.t.r.' + l.reason),
    set: (l, v) => { l.reason = String(v || 'broken') } },
  { key: 'bill', label: t('kc.gd.col.bill'), kind: 'num', width: '110px', right: true, test: 'grid-bill',
    ph: l => lastBill(l) != null ? String(lastBill(l)! / 100) : '', get: l => l.bill, set: (l, v) => { l.bill = str(v) } },
])
const billOf = (l: Line) => l.bill !== '' ? toMinor(l.bill) : lastBill(l) ?? 0
const foot = computed<Record<string, string>>(() => {
  const ls = f.lines.filter(l => l.stock_item_id && toMilli(l.qty) > 0)
  const sum = ls.reduce((s, l) => s + billOf(l), 0)
  return { item: t('kc.gd.lines', { n: ls.length }), ...(sum ? { bill: (ls.some(l => l.bill === '') ? '≈ ' : '') + money(sum, props.cur) } : {}) }
})
function addRow() { if (f.lines.length < MAX) f.lines.push(blank()) }
function dropRow(i: number) { f.lines.splice(i, 1); if (!f.lines.length) f.lines.push(blank()) }
// what to look at before sending: no quantity, more than in stock, twice
const watchList = computed<Watch[]>(() => {
  const out: Watch[] = []
  const seen = new Set<string>()
  f.lines.forEach((l, i) => {
    if (!l.stock_item_id) return
    const it = itemOf(l.stock_item_id)
    const name = it?.name ?? ''
    if (!(toMilli(l.qty) > 0)) out.push({ i, col: 'qty', kind: 'warn', text: t('kc.gd.w.noqty', { row: i + 1, name }) })
    else if (it?.level && toMilli(l.qty) * factorOf(l) / MILLI > it.level.qty) out.push({ i, col: 'qty', kind: 'warn', text: t('kc.gd.w.more', { row: i + 1, name }) })
    const k = `${l.stock_item_id}:${l.unit_id}`
    if (seen.has(k)) out.push({ i, col: 'item', kind: 'warn', text: t('kc.gd.w.twice', { row: i + 1, name }) })
    seen.add(k)
  })
  return out
})
const firstItems = computed(() => new Set(sup.value?.items.map(x => x.stock_item_id) ?? []))
const itemMeta = (it: StockItem) => [it.units.find(x => x.buy_default)?.name ?? it.unit,
  it.level ? t('kc.gd.r.have') + ' ' + qtyNum(it.level.qty) + ' ' + it.unit : ''].filter(Boolean).join(' · ')
const items = computed(() => props.overview.items)
interface Kept { supplier_id: number; note: string; lines: Line[] }
const tools = useGridTools<Line, Kept>({
  base: props.base, lines: () => f.lines, blank, max: MAX, items: () => props.overview.items, row, sheet: sheetRef,
  put: (l, id, unit) => { l.stock_item_id = id; pick(l); if (unit != null) l.unit_id = unit },
  supplier: () => f.supplier_id, page: () => page.value, reload: () => emit('reload'), error,
  draft: {
    kind: 'return', ref: () => 0, on: () => page.value,
    snap: () => ({ supplier_id: f.supplier_id, note: f.note, lines: f.lines }),
    restore: d => {
      f.supplier_id = d.supplier_id; f.note = d.note
      f.lines = d.lines.map(l => ({ ...blank(), ...l }))
      back.on = sup.value?.terms === 'cash'
    },
    fits: d => !!d.lines?.some(l => l.stock_item_id),
    worth: () => f.lines.some(l => l.stock_item_id && (l.qty || l.bill)),
  },
})
const { picking, onPick, pickedIn, pasting, onPaste, pasteIn, creating, onCreate, created, copied, copyOut, rowLine, rowBuying, kept, takeDraft, dropDraft } = tools
const rowItem = computed(() => rowLine.value?.stock_item_id ? itemOf(rowLine.value.stock_item_id) ?? null : null)
</script>

<template>
  <!-- on a computer: a page with a grid (§14.6) -->
  <StockPage v-if="page" test="return-form" :signs="[t('kc.gd.sign.handle'), t('kc.gd.sign.supplier')]" prefix="return" :title="t('kc.b.t.new')" :send="t('kc.b.t.post')" :busy="busy || shooting" :error="error"
    :kept-at="kept?.at" drafts :watch="watchList" :row="row" :item="rowItem"
    :unit="rowLine && rowItem ? { name: unitName(rowLine), factor: factorOf(rowLine) } : null" :buying="rowBuying" :cur="cur"
    @close="emit('close')" @cards="switchTo(false)" @send="save" @draft-on="takeDraft" @draft-drop="dropDraft" @goto="(i, c) => sheetRef?.focusAt(i, c)">
    <template #fields>
      <label class="field"><span>{{ t('kc.rc.supplier') }}</span>
        <select v-model="f.supplier_id" data-testid="return-supplier" @change="back.on = sup?.terms === 'cash'"><option :value="0" disabled>{{ t('kc.b.r.pick') }}</option>
          <option v-for="s in suppliers" :key="s.id" :value="s.id">{{ supplierName(s) }}</option></select></label>
      <label class="field wide2"><span>{{ t('kc.rc.note') }}</span><input v-model="f.note" maxlength="300" data-testid="return-note" /></label>
    </template>
    <StockGrid ref="sheetRef" kind="return" :cols="cols" :rows="f.lines" :items="items" :first="firstItems" :meta="itemMeta" :foot="foot"
      :can-add="f.lines.length < MAX" :can-new="canNew" test="return-grid" @add="addRow" @remove="dropRow" @submit="save" @focus="i => row = i"
      @pick="onPick" @create="onCreate" @paste="onPaste" />
    <div class="rp-sum">
      <span class="tools">
        <button v-if="f.lines.length < MAX" type="button" class="btn small" data-testid="return-add" @click="addRow">＋ {{ t('kc.rc.add_line') }}</button>
        <button type="button" class="btn small" data-testid="grid-pick" @click="onPick">{{ t('kc.gm.pick_btn') }}</button>
        <button type="button" class="btn small" data-testid="grid-copy" @click="copyOut">{{ t('kc.gm.copy') }}</button>
        <small v-if="copied" class="muted" data-testid="grid-copied">{{ copied }}</small></span>
    </div>
    <small class="muted">{{ t('kc.b.t.bill_hint') }}</small>
    <StockPhotos v-model="f.photos" :base="base" :label="t('kc.ws.photo')" @error="e => error = e" @busy="b => shooting = b" />
    <template #side-top>
      <section v-if="canBack && f.supplier_id" class="card paybox" data-testid="return-refund">
        <label class="check"><input v-model="back.on" type="checkbox" data-testid="return-refund-on" /><b>{{ t('kc.b.p.refund_now') }}</b></label>
        <template v-if="back.on">
          <select v-model="back.way" :aria-label="t('kc.b.p.way_back')" data-testid="return-refund-way">
            <option value="cash">{{ t('kc.b.p.w.cash') }}</option><option value="bank">{{ t('kc.b.p.w.bank') }}</option></select>
          <input v-model="back.amount" type="number" min="0" step="0.01" :placeholder="t('kc.b.t.bill')" :aria-label="t('kc.b.p.amount')" data-testid="return-refund-amount" />
          <input v-if="back.way === 'bank'" v-model="back.ref" maxlength="60" :placeholder="t('kc.b.p.ref')" />
        </template>
      </section>
    </template>
    <template #after>
      <StockPick v-if="picking" :items="items" :categories="overview.categories" :first="firstItems" @close="picking = false" @add="pickedIn" />
      <StockPaste v-if="pasting" :lines="pasting.lines" :labels="pasting.labels" :items="items" :prices="false" @close="pasting = null" @add="pasteIn" />
      <StockItemForm v-if="creating" :item="null" :overview="overview" :base="base" :name="creating.name" @close="creating = null" @saved="created" />
    </template>
  </StockPage>
  <div v-else class="sheet-mask" @click.self="emit('close')">
    <form class="sheet center wide" data-testid="return-form" @submit.prevent="save">
      <div class="sheet-head row between"><h2>{{ t('kc.b.t.new') }}</h2>
        <button v-if="wide" type="button" class="btn small" data-testid="return-mode-grid" @click="switchTo(true)">{{ t('kc.gd.table') }}</button></div>
      <div class="sheet-body stack">
        <div v-if="error" class="banner bad" data-testid="return-error">{{ error }}</div>
        <div class="grid2">
          <label class="field"><span>{{ t('kc.rc.supplier') }}</span>
            <select v-model="f.supplier_id" data-testid="return-supplier" @change="back.on = sup?.terms === 'cash'"><option :value="0" disabled>{{ t('kc.b.r.pick') }}</option>
              <option v-for="s in suppliers" :key="s.id" :value="s.id">{{ supplierName(s) }}</option></select></label>
          <label class="field"><span>{{ t('kc.rc.note') }}</span><input v-model="f.note" maxlength="300" /></label>
        </div>
        <div v-for="(l, i) in f.lines" :key="i" class="tline" data-testid="return-line">
          <select v-model="l.stock_item_id" class="it" data-testid="return-item" @change="pick(l)">
            <option :value="0" disabled>{{ t('kc.it.pick') }}</option>
            <option v-for="x in picks" :key="x.id" :value="x.id">{{ x.name }}</option></select>
          <input v-model="l.qty" type="number" min="0" step="any" :placeholder="t('kc.rc.qty')" :aria-label="t('kc.rc.qty')" data-testid="return-qty" />
          <select v-model="l.unit_id" :aria-label="t('kc.rc.unit')" data-testid="return-unit">
            <option :value="0">{{ itemOf(l.stock_item_id)?.unit ?? '' }}</option>
            <option v-for="u in itemOf(l.stock_item_id)?.units ?? []" :key="u.id" :value="u.id">{{ u.name }}</option></select>
          <select v-model="l.reason" :aria-label="t('kc.b.t.reason')" data-testid="return-reason">
            <option v-for="r in REASONS" :key="r" :value="r">{{ t('kc.b.t.r.' + r) }}</option></select>
          <input v-model="l.bill" type="number" min="0" step="0.01" :placeholder="t('kc.b.t.bill')" :aria-label="t('kc.b.t.bill')" data-testid="return-bill" />
          <button type="button" class="btn small danger" :aria-label="t('delete')" @click="f.lines.splice(i, 1)">×</button>
        </div>
        <small class="muted">{{ t('kc.b.t.bill_hint') }}</small>
        <button v-if="f.lines.length < 100" type="button" class="btn small add" @click="f.lines.push(blank())">＋ {{ t('kc.rc.add_line') }}</button>
        <StockPhotos v-model="f.photos" :base="base" :label="t('kc.ws.photo')" @error="e => error = e" @busy="b => shooting = b" />
        <section v-if="canBack && f.supplier_id" class="paybox" data-testid="return-refund">
          <label class="check"><input v-model="back.on" type="checkbox" data-testid="return-refund-on" /><b>{{ t('kc.b.p.refund_now') }}</b></label>
          <div v-if="back.on" class="grid3">
            <select v-model="back.way" :aria-label="t('kc.b.p.way_back')" data-testid="return-refund-way">
              <option value="cash">{{ t('kc.b.p.w.cash') }}</option><option value="bank">{{ t('kc.b.p.w.bank') }}</option></select>
            <input v-model="back.amount" type="number" min="0" step="0.01" :placeholder="t('kc.b.t.bill')" :aria-label="t('kc.b.p.amount')" data-testid="return-refund-amount" />
            <input v-if="back.way === 'bank'" v-model="back.ref" maxlength="60" :placeholder="t('kc.b.p.ref')" />
          </div>
        </section>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn grow" @click="emit('close')">{{ t('cancel') }}</button>
        <button class="btn primary grow" :disabled="busy || shooting" data-testid="return-post">{{ t('kc.b.t.post') }}</button>
      </div>
    </form>
  </div>
</template>

<style scoped>
.stack { display: grid; gap: 10px; }
.grid2 { display: grid; grid-template-columns: 1fr 1fr; gap: 0 12px; }
.tline { display: grid; grid-template-columns: minmax(0, 2fr) 80px 80px 100px 110px auto; gap: 6px; align-items: center; }
.add { justify-self: start; }
.paybox { border: 1px solid var(--line); border-radius: 12px; padding: 10px 12px; display: grid; gap: 8px; }
.paybox .check { display: flex; gap: 8px; align-items: center; }
.grid3 { display: grid; grid-template-columns: 1fr 1fr 1fr; gap: 6px; }
.sheet.wide { max-width: 760px; }
@media (max-width: 640px) {
  .grid2 { grid-template-columns: 1fr; }
  .tline { grid-template-columns: 1fr 1fr 1fr; border-bottom: 1px dashed var(--line); padding-bottom: 8px; }
  .tline .it { grid-column: 1 / -1; }
}
</style>

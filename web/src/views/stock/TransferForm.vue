<script setup lang="ts">
// A new 调拨单 DB- to another store of the merchant (docs/INVENTORY_DESIGN.md
// §12; no 要货单 since 2026-12-13, the sending store writes it): the store,
// the lines (a stock item that keeps a book, in any of its units), a note.
// It leaves this store's book at once, at the average cost. On a computer it
// is a whole page with a grid (docs/INVENTORY_FORM_DESIGN.md §14.6): what
// this store has, how many, what it costs; Enter goes down how many; kept on
// this computer until sent. Only to a store of the same money, and no more
// than this store has to use (E1, E2, 2026-12-13).
import { computed, reactive, ref } from 'vue'
import { newKey, post } from '../../api'
import { money, t } from '../../i18n'
import { haveOf, MILLI, qtyNum, stockError, toMilli, type StockItem, type StockOverview, unitLabel } from '../../stock'
import type { StockStore, TransferDoc, TransferPrefill } from '../../stockTransfer'
import { gridPrefer, setGridPrefer, useWide, type Cell, type GridCol } from '../../grid'
import { useGridTools } from '../../stockGridTools'
import StockGrid from './StockGrid.vue'
import StockPage, { type Watch } from './StockPage.vue'
import StockPick from './StockPick.vue'
import StockPaste from './StockPaste.vue'
import StockItemForm from './StockItemForm.vue'
import TplBar from './TplBar.vue'
import { can } from '../../session'
import { differs, fillQty, keepAsSent, offerTemplate, type StockTemplate, type TemplateFill, type TplUsed } from '../../stockTemplates'
import { sendAgain, sentBefore, sentGone, sentNo, sentSame } from '../../stockGridMore'

// canNew: a new stock item may be made from the grid (inventory.manage)
const props = defineProps<{ base: string; overview: StockOverview; stores: StockStore[]; prefill: TransferPrefill; canNew?: boolean; cur?: string }>()
const emit = defineEmits<{ close: []; done: [TransferDoc]; reload: [] }>()
// tpl: put by a template (blank there: not a line to mind)
interface Line { stock_item_id: number; unit_id: number; qty: string; tpl?: boolean }
const blank = (): Line => ({ stock_item_id: 0, unit_id: 0, qty: '' })
const itemOf = (id: number) => props.overview.items.find(x => x.id === id)
// a store goods can go to: stock on there, the same money as here
const open = (s: StockStore) => s.enabled && (!s.currency || !props.cur || s.currency === props.cur)
const storeText = (s: StockStore) => !s.enabled ? t('kc.tf.form.off', { name: s.name })
  : open(s) ? s.name : t('kc.tf.form.money', { name: s.name, cur: s.currency ?? '' })
const f = reactive({
  store: props.prefill.store ?? (props.stores.length === 1 && open(props.stores[0]) ? props.stores[0].id : 0),
  note: '',
  lines: props.prefill.lines.length
    ? props.prefill.lines.map(l => ({ stock_item_id: l.stock_item_id, unit_id: l.unit_id ?? 0, qty: qtyNum(l.unit_qty) } as Line))
    : [blank()],
})
let key = newKey()
// the document in the books under this key when what is on the page is not what was sent then ('' none)
let sentAs = ''
const error = ref('')
const busy = ref(false)
// what keeps a book of its own: not a good's own, not taken from its parts
const picks = computed(() => props.overview.items.filter(x => !x.for_item && !(x.class === 'semi' && x.semi_mode === 'expand')))
function pick(l: Line) {
  const it = itemOf(l.stock_item_id)
  l.unit_id = (it?.units.find(u => u.buy_default) ?? null)?.id ?? 0
}

// ---- from a template or the last one (docs/INVENTORY_FORM_DESIGN.md §13.5) ----
const kind = 'transfer'
const used = ref<TplUsed | null>(null)
const bar = ref(!props.prefill.lines.length)
const notice = ref('')
const tplKeeper = computed(() => can('inventory.manage'))
function useFill(x: TemplateFill, tpl: StockTemplate | null) {
  if (f.lines.some(l => l.stock_item_id) && !confirm(t('kc.tp.replace'))) return
  if (x.other_branch) f.store = x.other_branch
  const on = x.lines.filter(l => !l.off && picks.value.some(p => p.id === l.stock_item_id))
  f.lines = on.map(l => ({ stock_item_id: l.stock_item_id, unit_id: l.unit_id ?? 0, qty: fillQty(l), tpl: true }))
  if (!f.lines.length) f.lines.push(blank())
  const off = x.lines.length - on.length
  used.value = { tpl, fill: x }
  bar.value = false
  notice.value = [tpl ? t('kc.tp.used', { name: tpl.name }) : x.from ? t('kc.tp.last_from', { no: x.from }) : '', off ? t('kc.tp.off', { n: off }) : '']
    .filter(Boolean).join(' · ')
}
const keepTpl = ref(false)
// a template this person may not change (the head office's) offers no
// 下次也这样 (review 5b80f72 F05b-17)
const tplDiffers = computed(() => !!used.value?.tpl && tplKeeper.value && used.value.tpl.edit !== false && differs(kind, f.lines, used.value.tpl, itemOf))
const blankN = computed(() => f.lines.filter(l => l.stock_item_id && l.tpl && !(toMilli(l.qty) > 0)).length)

async function save() {
  const lines = f.lines.filter(l => l.stock_item_id && Number(l.qty) > 0)
  if (!f.store || !lines.length) { error.value = t('kc.tf.form.need'); return }
  const over = overLines.value[0]
  if (over) { error.value = t('kc.tf.form.over', over); return }
  if (sentAs) { if (!sendAgain(sentAs)) return; sentAs = ''; key = newKey(); tools.rekey() }
  error.value = ''; busy.value = true
  const body = {
    note: f.note, template_id: used.value?.fill.template_id ?? null,
    lines: lines.map(l => ({ stock_item_id: l.stock_item_id, unit_id: l.unit_id || null, unit_qty: toMilli(String(l.qty).trim()) })),
    to_branch: f.store,
  }
  try {
    const d = await post<TransferDoc>(`${props.base}/stock/transfers`, body, { 'Idempotency-Key': key })
    tools.clearKept()
    const tpl = used.value?.tpl
    if (tpl && keepTpl.value && tplDiffers.value) {
      try { await keepAsSent(props.base, tpl, f.lines, itemOf) } catch { /* kept as it was */ }
    } else if (!used.value && tplKeeper.value) {
      offerTemplate({ base: props.base, kind, name: props.stores.find(s => s.id === f.store)?.name ?? '', other_branch: f.store,
        lines: f.lines.map(l => ({ ...l })), items: props.overview.items })
    }
    emit('done', d)
  } catch (e) {
    error.value = stockError(e)
    // in the books already under this key, not as it is now: said, and what is
    // on the page goes as a new document when pressed again and confirmed
    const was = sentBefore(e)
    if (was) {
      error.value = was
      if (sentGone(e)) { key = newKey(); tools.rekey() } else { sentAs = sentNo(e); if (sentSame(e)) tools.clearKept() }
    }
  } finally { busy.value = false }
}

// ---- the page and its grid on a computer (§14.6) ----
const wide = useWide()
const prefer = ref(gridPrefer())
const page = computed(() => wide.value && prefer.value)
function switchTo(grid: boolean) { prefer.value = grid; setGridPrefer(grid) }
const sheetRef = ref<InstanceType<typeof StockGrid> | null>(null)
const row = ref(0)
const MAX = 100
const costs = computed(() => !!props.overview.can_cost)
const unitOf = (l: Line) => itemOf(l.stock_item_id)?.units.find(u => u.id === l.unit_id)
const factorOf = (l: Line) => unitOf(l)?.factor ?? MILLI
const unitName = (l: Line) => unitLabel(unitOf(l)?.name ?? itemOf(l.stock_item_id)?.unit)
const inUnit = (milli: number | null | undefined, l: Line) => milli == null || !l.stock_item_id ? '' : qtyNum(Math.round(milli * MILLI / factorOf(l)))
const str = (v: Cell) => v == null ? '' : String(v)
const baseQty = (l: Line) => Math.round(toMilli(l.qty) * factorOf(l) / MILLI)
// what it leaves this store's book at: the average cost (a thousandth of a cent a base unit)
const costOf = (l: Line) => {
  const p = itemOf(l.stock_item_id)?.level?.avg_price
  return p == null || !l.stock_item_id || !(toMilli(l.qty) > 0) ? null : Math.round(baseQty(l) * p / 1_000_000)
}
const cols = computed<GridCol[]>(() => {
  const list: GridCol[] = [
    { key: 'item', label: t('kc.gd.col.item'), kind: 'item', stop: l => !l.stock_item_id, width: '26%', test: 'grid-item',
      get: l => l.stock_item_id || null, set: (l, v) => { l.stock_item_id = Number(v) || 0; pick(l) } },
    { key: 'unit', label: t('kc.gd.col.unit'), kind: 'select', width: '80px', test: 'grid-unit', ro: l => !l.stock_item_id,
      options: l => [{ value: 0 as Cell, label: unitLabel(itemOf(l.stock_item_id)?.unit) }, ...(itemOf(l.stock_item_id)?.units ?? []).map(u => ({ value: u.id as Cell, label: unitLabel(u.name) }))],
      get: l => l.unit_id, text: l => unitName(l), set: (l, v) => { l.unit_id = Number(v) || 0 } },
  ]
  list.push({ key: 'have', label: t('kc.gd.col.mine'), kind: 'show', width: '80px', right: true, test: 'grid-have', get: l => inUnit(haveOf(itemOf(l.stock_item_id)?.level), l) })
  list.push({ key: 'qty', label: t('kc.gd.col.send'), kind: 'num', calc: true, stop: true, width: '90px', right: true, test: 'grid-qty',
    get: l => l.qty, set: (l, v) => { l.qty = str(v) },
    mark: l => !l.stock_item_id ? '' : !(toMilli(l.qty) > 0) ? 'warn' : overLines.value.some(o => f.lines[o.i] === l) ? 'bad' : '' })
  if (costs.value) list.push({ key: 'cost', label: t('kc.gd.col.cost'), kind: 'show', width: '100px', right: true, test: 'grid-cost',
    get: l => costOf(l) != null ? money(costOf(l)!, props.cur ?? '') : '' })
  return list
})
const foot = computed<Record<string, string>>(() => {
  const ls = f.lines.filter(l => l.stock_item_id && toMilli(l.qty) > 0)
  const sum = ls.reduce((s, l) => s + (costOf(l) ?? 0), 0)
  return { item: t('kc.gd.lines', { n: ls.length }), ...(costs.value && sum ? { cost: money(sum, props.cur ?? '') } : {}) }
})
function addRow() { if (f.lines.length < MAX) f.lines.push(blank()) }
function dropRow(i: number) { f.lines.splice(i, 1); if (!f.lines.length) f.lines.push(blank()) }
// lines of more than this store has to use: they cannot go (E2)
const overLines = computed(() => f.lines.flatMap((l, i) => {
  const it = l.stock_item_id ? itemOf(l.stock_item_id) : undefined
  const have = haveOf(it?.level) ?? 0
  if (!it || !(toMilli(l.qty) > 0) || baseQty(l) <= have) return []
  return [{ i, row: i + 1, name: it.name, have: qtyNum(have) + ' ' + unitLabel(it.unit) }]
}))
// what to look at before sending: no quantity, more than this store has (it cannot go), twice
const watchList = computed<Watch[]>(() => {
  const out: Watch[] = []
  const seen = new Set<string>()
  f.lines.forEach((l, i) => {
    if (!l.stock_item_id) return
    const it = itemOf(l.stock_item_id)
    const name = it?.name ?? ''
    if (!(toMilli(l.qty) > 0)) { if (!l.tpl) out.push({ i, col: 'qty', kind: 'warn', text: t('kc.gd.w.noqty', { row: i + 1, name }) }) }
    else { const o = overLines.value.find(x => x.i === i); if (o) out.push({ i, col: 'qty', kind: 'bad', text: t('kc.tf.form.over', o) }) }
    const k = `${l.stock_item_id}:${l.unit_id}`
    if (seen.has(k)) out.push({ i, col: 'item', kind: 'warn', text: t('kc.gd.w.twice', { row: i + 1, name }) })
    seen.add(k)
  })
  if (blankN.value) out.push({ i: -1, col: '', kind: 'info', text: t('kc.tp.blank_n', { n: blankN.value }) })
  return out
})
const itemMeta = (it: StockItem) => [unitLabel(it.units.find(x => x.buy_default)?.name ?? it.unit),
  it.level ? t('kc.gd.r.have') + ' ' + qtyNum(haveOf(it.level)) + ' ' + unitLabel(it.unit) : ''].filter(Boolean).join(' · ')
interface Kept { store: number; note: string; lines: Line[] }
const tools = useGridTools<Line, Kept>({
  base: props.base, lines: () => f.lines, blank, max: MAX, items: () => picks.value, row, sheet: sheetRef,
  put: (l, id, unit) => { l.stock_item_id = id; pick(l); if (unit != null) l.unit_id = unit },
  page: () => page.value, reload: () => emit('reload'), error,
  draft: {
    kind: 'transfer', ref: () => 0, on: () => page.value, idem: () => key, reidem: k => { key = k; sentAs = '' },
    snap: () => ({ store: f.store, note: f.note, lines: f.lines }),
    restore: d => { f.store = d.store; f.note = d.note; f.lines = d.lines.map(l => ({ ...blank(), ...l })) },
    fits: d => !!d.lines?.some(l => l.stock_item_id),
    worth: () => f.lines.some(l => l.stock_item_id && l.qty) && !(props.prefill.lines.length && !f.note &&
      f.lines.length === props.prefill.lines.length && f.lines.every((l, i) => l.stock_item_id === props.prefill.lines[i].stock_item_id &&
        toMilli(l.qty) === props.prefill.lines[i].unit_qty)),
  },
})
const { picking, onPick, pickedIn, pasting, onPaste, pasteIn, creating, onCreate, created, copied, copyOut, rowLine, rowBuying, kept, takeDraft, dropDraft } = tools
const rowItem = computed(() => rowLine.value?.stock_item_id ? itemOf(rowLine.value.stock_item_id) ?? null : null)
</script>

<template>
  <!-- on a computer: a page with a grid (§14.6) -->
  <StockPage v-if="page" test="transfer-form" :signs="[t('kc.gd.sign.send'), t('kc.gd.sign.receive')]" prefix="transfer" data-kind="transfer" :title="t('kc.tf.new')"
    :send="t('kc.tf.form.send')" :busy="busy" :error="error" :kept-at="kept?.at" drafts :watch="watchList" :row="row"
    :item="rowItem" :unit="rowLine && rowItem ? { name: unitName(rowLine), factor: factorOf(rowLine) } : null" :buying="rowBuying" :cur="cur ?? ''" :tz="overview.timezone"
    @close="emit('close')" @cards="switchTo(false)" @send="save" @draft-on="takeDraft" @draft-drop="dropDraft" @goto="(i, c) => sheetRef?.focusAt(i, c)">
    <template #fields>
      <label class="field"><span>{{ t('kc.tf.form.to') }}</span>
        <select v-model="f.store" data-testid="transfer-store">
          <option :value="0" disabled>{{ t('kc.tf.form.pick') }}</option>
          <option v-for="s in stores" :key="s.id" :value="s.id" :disabled="!open(s)">{{ storeText(s) }}</option>
        </select></label>
      <label class="field wide2"><span>{{ t('kc.rc.note') }}</span><input v-model="f.note" maxlength="200" data-testid="transfer-note" /></label>
    </template>
    <TplBar v-if="bar" :base="base" :kind="kind" :last="() => ({ branch: f.store })" :start="prefill.tpl" @use="useFill" @skip="bar = false" />
    <div v-if="notice" class="banner ok small" data-testid="transfer-notice">{{ notice }}</div>
    <StockGrid ref="sheetRef" kind="transfer" :cols="cols" :rows="f.lines" :items="picks" :meta="itemMeta" :foot="foot"
      :can-add="f.lines.length < MAX" :can-new="canNew" test="transfer-grid" @add="addRow" @remove="dropRow" @submit="save" @focus="i => row = i"
      @pick="onPick" @create="onCreate" @paste="onPaste" />
    <div class="rp-sum">
      <span class="tools">
        <button v-if="f.lines.length < MAX" type="button" class="btn small" data-testid="transfer-add" @click="addRow">＋ {{ t('kc.rc.add_line') }}</button>
        <button type="button" class="btn small" data-testid="grid-pick" @click="onPick">{{ t('kc.gm.pick_btn') }}</button>
        <button type="button" class="btn small" data-testid="grid-copy" @click="copyOut">{{ t('kc.gm.copy') }}</button>
        <small v-if="copied" class="muted" data-testid="grid-copied">{{ copied }}</small></span>
      <label v-if="tplDiffers" class="row keep small" data-testid="tpl-keep"><input v-model="keepTpl" type="checkbox" />
        {{ t('kc.tp.keep', { name: used!.tpl!.name }) }}</label>
    </div>
    <small class="muted">{{ t('kc.tf.form.hint') }}</small>
    <template #after>
      <StockPick v-if="picking" :items="picks" :categories="overview.categories" @close="picking = false" @add="pickedIn" />
      <StockPaste v-if="pasting" :lines="pasting.lines" :labels="pasting.labels" :items="picks" :prices="false" @close="pasting = null" @add="pasteIn" />
      <StockItemForm v-if="creating" :item="null" :overview="overview" :base="base" :name="creating.name" @close="creating = null" @saved="created" />
    </template>
  </StockPage>
  <div v-else class="sheet-mask" @click.self="emit('close')">
    <form class="sheet center wide" data-testid="transfer-form" data-kind="transfer" @submit.prevent="save">
      <div class="sheet-head row between"><h2>{{ t('kc.tf.new') }}</h2>
        <button v-if="wide" type="button" class="btn small" data-testid="transfer-mode-grid" @click="switchTo(true)">{{ t('kc.gd.table') }}</button></div>
      <div class="sheet-body stack">
        <div v-if="error" class="banner bad" data-testid="transfer-error">{{ error }}</div>
        <TplBar v-if="bar" :base="base" :kind="kind" :last="() => ({ branch: f.store })" :start="prefill.tpl" @use="useFill" @skip="bar = false" />
        <div v-if="notice" class="banner ok small" data-testid="transfer-notice">{{ notice }}</div>
        <div class="grid2">
          <label class="field"><span>{{ t('kc.tf.form.to') }}</span>
            <select v-model="f.store" data-testid="transfer-store">
              <option :value="0" disabled>{{ t('kc.tf.form.pick') }}</option>
              <option v-for="s in stores" :key="s.id" :value="s.id" :disabled="!open(s)">{{ storeText(s) }}</option>
            </select></label>
          <label class="field"><span>{{ t('kc.rc.note') }}</span><input v-model="f.note" maxlength="200" data-testid="transfer-note" /></label>
        </div>
        <div v-for="(l, i) in f.lines" :key="i" class="tline" data-testid="transfer-line">
          <select v-model="l.stock_item_id" class="it" data-testid="transfer-item" @change="pick(l)">
            <option :value="0" disabled>{{ t('kc.it.pick') }}</option>
            <option v-for="x in picks" :key="x.id" :value="x.id">{{ x.name }}</option></select>
          <input v-model="l.qty" type="number" min="0" step="any" :placeholder="t('kc.rc.qty')" :aria-label="t('kc.rc.qty')" data-testid="transfer-qty" />
          <select v-model="l.unit_id" :aria-label="t('kc.rc.unit')" data-testid="transfer-unit">
            <option :value="0">{{ unitLabel(itemOf(l.stock_item_id)?.unit) }}</option>
            <option v-for="u in itemOf(l.stock_item_id)?.units ?? []" :key="u.id" :value="u.id">{{ unitLabel(u.name) }}</option></select>
          <button type="button" class="btn small danger" :aria-label="t('delete')" @click="f.lines.splice(i, 1)">×</button>
        </div>
        <button v-if="f.lines.length < 100" type="button" class="btn small add" @click="f.lines.push(blank())">＋ {{ t('kc.rc.add_line') }}</button>
        <small v-if="blankN" class="muted" data-testid="tpl-blank">{{ t('kc.tp.blank_n', { n: blankN }) }}</small>
        <label v-if="tplDiffers" class="row keep small" data-testid="tpl-keep"><input v-model="keepTpl" type="checkbox" />
          {{ t('kc.tp.keep', { name: used!.tpl!.name }) }}</label>
        <small class="muted">{{ t('kc.tf.form.hint') }}</small>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn grow" @click="emit('close')">{{ t('cancel') }}</button>
        <button class="btn primary grow" :disabled="busy" data-testid="transfer-post">{{ t('kc.tf.form.send') }}</button>
      </div>
    </form>
  </div>
</template>

<style scoped>
.stack { display: grid; gap: 10px; }
.grid2 { display: grid; grid-template-columns: 1fr 1fr; gap: 0 12px; }
.tline { display: grid; grid-template-columns: minmax(0, 2fr) 100px 100px auto; gap: 6px; align-items: center; }
.add { justify-self: start; }
.keep { gap: 6px; align-items: center; }
.sheet.wide { max-width: 680px; }
@media (max-width: 640px) {
  .grid2 { grid-template-columns: 1fr; }
  .tline { grid-template-columns: 1fr 1fr auto; border-bottom: 1px dashed var(--line); padding-bottom: 8px; }
  .tline .it { grid-column: 1 / -1; }
}
</style>

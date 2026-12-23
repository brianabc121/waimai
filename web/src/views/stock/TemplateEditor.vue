<script setup lang="ts">
// A template made or changed in the back office (库存 → 模板,
// docs/INVENTORY_FORM_DESIGN.md §13.4, mockup 13): its kind and who it is
// for, the stock items in shelf order (Alt+↑ / Alt+↓, or the buttons), each
// in its unit filled up to the usual level, so many, or blank; beside each
// what it would fill today. A computer has the grid (F7 and pasting too),
// a phone the cards. No prices.
import { computed, reactive, ref, watch } from 'vue'
import { post, put } from '../../api'
import { t } from '../../i18n'
import { haveOf, MILLI, qtyNum, reasonName, stockError, toMilli, type StockItem, type StockOverview, type WasteReason, unitLabel } from '../../stock'
import { supplierName, type Supplier } from '../../stockBuy'
import type { StockStore } from '../../stockTransfer'
import { fillUp, hasPar, howFor, parOf, TPL_KINDS, tplKindName, type StockTemplate, type TemplateHQ, type TplHow, type TplKind } from '../../stockTemplates'
import { gridPrefer, setGridPrefer, useWide, type Cell, type GridCol } from '../../grid'
import { kindLoss } from '../../tplKind'
import { useGridTools } from '../../stockGridTools'
import StockGrid from './StockGrid.vue'
import StockPage, { type Watch } from './StockPage.vue'
import StockPick from './StockPick.vue'
import StockPaste from './StockPaste.vue'
import '../../stockGridMore'

// seed: a new template filled in to start with (存成模板？ of a document written again and again);
// hqInfo: what a head office's template can be for, to who keeps them (§13.7); branch: this store
const props = defineProps<{ base: string; cur: string; overview: StockOverview; template: StockTemplate | null; kind?: TplKind; seed?: StockTemplate | null
  hqInfo?: TemplateHQ | null; branch?: number
  suppliers: Supplier[]; stores: StockStore[]; reasons: WasteReason[]; kinds: TplKind[] }>()
const emit = defineEmits<{ close: []; saved: [StockTemplate] }>()

interface Line { stock_item_id: number; unit_id: number; how: TplHow; qty: string; off?: boolean }
const blank = (): Line => ({ stock_item_id: 0, unit_id: 0, how: 'fixed', qty: '' })
const x = props.template
const src = x ?? props.seed ?? null
const f = reactive({
  kind: (src?.kind ?? props.kind ?? props.kinds[0] ?? 'order') as TplKind,
  name: src?.name ?? '', supplier_id: src?.supplier_id ?? 0, supplier_name: src?.supplier_name && !src.supplier_id ? src.supplier_name : '',
  other_branch: src?.other_branch ?? 0, reason_id: src?.reason_id ?? 0, remind: !!src?.remind,
  // the head office's: for every store, or these groups and stores
  hq: !!x?.hq, all: x?.scope?.all ?? true, groups: [...(x?.scope?.groups ?? [])] as number[], branches: [...(x?.scope?.branches ?? [])] as number[],
  lines: src?.lines.length ? src.lines.map(l => ({ stock_item_id: l.stock_item_id, unit_id: l.unit_id ?? 0, how: l.how,
    qty: l.unit_qty != null ? qtyNum(l.unit_qty) : '', off: l.off } as Line)) : [blank()],
})
const MAX = computed(() => f.kind === 'waste' ? 20 : 100)
const error = ref('')
const busy = ref(false)
const itemOf = (id: number) => props.overview.items.find(i => i.id === id)
// what each kind can hold: a transfer what keeps a book of its own
const items = computed(() => props.overview.items.filter(i => f.kind !== 'transfer' || !i.for_item && !(i.class === 'semi' && i.semi_mode === 'expand')))
const sup = computed(() => props.suppliers.find(s => s.id === f.supplier_id) ?? null)
const firstItems = computed(() => new Set(sup.value?.items.map(i => i.stock_item_id) ?? []))
function pick(l: Line) {
  const it = itemOf(l.stock_item_id)
  const si = sup.value?.items.find(i => i.stock_item_id === l.stock_item_id)
  l.unit_id = si?.unit_id ?? it?.units.find(u => u.buy_default)?.id ?? 0
  l.how = howFor(f.kind, it)
  l.off = false
}
const unitOf = (l: Line) => itemOf(l.stock_item_id)?.units.find(u => u.id === l.unit_id)
const factorOf = (l: Line) => unitOf(l)?.factor ?? MILLI
const unitName = (l: Line) => unitLabel(unitOf(l)?.name ?? itemOf(l.stock_item_id)?.unit)
const inUnit = (milli: number | null | undefined, l: Line) => milli == null || !l.stock_item_id ? '' : qtyNum(Math.round(milli * MILLI / factorOf(l)))
const str = (v: Cell) => v == null ? '' : String(v)
// the other store's levels are not here: a transfer's 补到标准量 is worked out there
const ownLevel = computed(() => f.kind !== 'transfer')
const hows = computed<TplHow[]>(() => f.kind === 'waste' ? ['fixed', 'blank'] : ['par', 'fixed', 'blank'])
// the kind changed with lines in: each takes a way the new kind has, and
// what the new kind cannot hold leaves (review 5b80f72 F05b-11). Asked
// first, with how many rows leave and how many change: a slip to 报损 and
// back left 20 of 60 rows, with nothing said (review 21f1e0c F05a+F05b-13).
let kindBack = false
watch(() => f.kind, (_now, was) => {
  if (kindBack) { kindBack = false; return }
  const ok = new Set(items.value.map(i => i.id))
  const loss = kindLoss(f.lines, id => ok.has(id), hows.value, MAX.value)
  if (loss.gone || loss.how) {
    const what = [loss.gone ? t('kc.tp.kind_gone', { n: loss.gone }) : '', loss.how ? t('kc.tp.kind_how', { n: loss.how }) : ''].filter(Boolean).join(t('kc.tp.kind_and'))
    if (!confirm(t('kc.tp.kind_confirm', { what }))) { kindBack = true; f.kind = was; return }
  }
  f.lines = f.lines.filter(l => !l.stock_item_id || ok.has(l.stock_item_id))
  for (const l of f.lines) if (l.stock_item_id && !hows.value.includes(l.how)) l.how = howFor(f.kind, itemOf(l.stock_item_id))
  if (f.lines.length > MAX.value) f.lines = f.lines.slice(0, MAX.value)
  if (!f.lines.length) f.lines.push(blank())
})
const today = (l: Line) => {
  if (!l.stock_item_id || l.off) return ''
  if (l.how === 'blank') return ''
  if (l.how === 'fixed') return l.qty ? `${l.qty} ${unitName(l)}` : ''
  if (!ownLevel.value) return t('kc.tp.par_other')
  const n = fillUp(itemOf(l.stock_item_id), factorOf(l))
  return n == null ? '' : `${qtyNum(n)} ${unitName(l)}`
}
// a head office's is filled up to each store's own level: none here is no fault
const parBad = (l: Line) => !f.hq && l.how === 'par' && ownLevel.value && !!l.stock_item_id && !hasPar(itemOf(l.stock_item_id))
// 用于: who keeps the head office's templates chooses, when making one
const canHQ = computed(() => !!props.hqInfo && (!x || !!x.hq))
const otherStores = computed(() => f.hq && props.hqInfo ? props.hqInfo.stores.map(s => ({ id: s.id, name: s.name, enabled: true }))
  : props.stores)
function toggleIn(list: number[], id: number) { const i = list.indexOf(id); if (i >= 0) list.splice(i, 1); else list.push(id) }

const cols = computed<GridCol[]>(() => {
  const list: GridCol[] = [
    { key: 'item', label: t('kc.gd.col.item'), kind: 'item', stop: l => !l.stock_item_id, width: '26%', test: 'grid-item',
      get: l => l.stock_item_id || null, set: (l, v) => { l.stock_item_id = Number(v) || 0; pick(l) },
      mark: l => l.off ? 'bad' : '' },
    { key: 'unit', label: t('kc.gd.col.unit'), kind: 'select', width: '80px', test: 'grid-unit', ro: l => !l.stock_item_id,
      options: l => [{ value: 0 as Cell, label: unitLabel(itemOf(l.stock_item_id)?.unit) }, ...(itemOf(l.stock_item_id)?.units ?? []).map(u => ({ value: u.id as Cell, label: unitLabel(u.name) }))],
      get: l => l.unit_id, text: l => unitName(l), set: (l, v) => { l.unit_id = Number(v) || 0 } },
    { key: 'how', label: t('kc.tp.col.how'), kind: 'select', width: '130px', test: 'grid-how', ro: l => !l.stock_item_id, stop: l => !!l.stock_item_id,
      options: () => hows.value.map(h => ({ value: h as Cell, label: t('kc.tp.how.' + h) })),
      get: l => l.how, text: l => t('kc.tp.how.' + l.how), set: (l, v) => { l.how = (v as TplHow) || 'fixed' }, mark: l => parBad(l) ? 'bad' : '' },
    { key: 'qty', label: t('kc.tp.how.fixed'), kind: 'num', calc: true, width: '90px', right: true, test: 'grid-qty', stop: l => l.how === 'fixed',
      ro: l => l.how !== 'fixed', get: l => l.how === 'fixed' ? l.qty : '', set: (l, v) => { l.qty = str(v) },
      mark: l => l.stock_item_id && l.how === 'fixed' && !(toMilli(l.qty) > 0) ? 'warn' : '' },
  ]
  if (ownLevel.value) {
    list.push({ key: 'par', label: t('kc.tp.col.par'), kind: 'show', width: '80px', right: true, test: 'grid-par', get: l => inUnit(parOf(itemOf(l.stock_item_id)), l) })
    list.push({ key: 'have', label: t('kc.gd.col.have'), kind: 'show', width: '80px', right: true, test: 'grid-have', get: l => inUnit(haveOf(itemOf(l.stock_item_id)?.level), l) })
  }
  list.push({ key: 'today', label: t('kc.tp.col.today'), kind: 'show', width: '110px', right: true, test: 'grid-today',
    get: l => l.off ? t('kc.tp.off_line') : today(l) })
  return list
})
const foot = computed<Record<string, string>>(() => ({ item: t('kc.tp.lines', { n: f.lines.filter(l => l.stock_item_id && !l.off).length }) }))
function addRow() { if (f.lines.length < MAX.value) f.lines.push(blank()) }
function dropRow(i: number) { f.lines.splice(i, 1); if (!f.lines.length) f.lines.push(blank()) }
function move(i: number, dir: -1 | 1) {
  const j = i + dir
  if (j < 0 || j >= f.lines.length) return
  const [l] = f.lines.splice(i, 1)
  f.lines.splice(j, 0, l)
  if (row.value === i) row.value = j
}
const watchList = computed<Watch[]>(() => {
  const out: Watch[] = []
  const seen = new Set<number>()
  f.lines.forEach((l, i) => {
    if (!l.stock_item_id) return
    const name = itemOf(l.stock_item_id)?.name ?? ''
    if (l.off) out.push({ i, col: 'item', kind: 'warn', text: `${i + 1}. ${name}：${t('kc.tp.off_line')}` })
    if (parBad(l)) out.push({ i, col: 'how', kind: 'bad', text: `${i + 1}. ${name}：${t('kc.err.TEMPLATE_PAR')}` })
    if (seen.has(l.stock_item_id)) out.push({ i, col: 'item', kind: 'warn', text: t('kc.gd.w.twice', { row: i + 1, name }) })
    seen.add(l.stock_item_id)
  })
  if (f.lines.some(l => l.off)) out.push({ i: -1, col: '', kind: 'info', text: t('kc.tp.off_drop') })
  return out
})

async function save() {
  // one at a time: a second press while the first is out made a second
  // template (review 5b80f72 F05b-3)
  if (busy.value) return
  const lines = f.lines.filter(l => l.stock_item_id && !l.off)
  const target = f.kind === 'order' ? !!f.supplier_id : f.kind === 'transfer' ? !!f.other_branch : true
  if (!f.name.trim() || !lines.length || !target) { error.value = t('kc.tp.need'); return }
  if (f.hq && !f.all && !f.groups.length && !f.branches.length) { error.value = t('kc.tp.hq.pick'); return }
  const noQty = lines.find(l => l.how === 'fixed' && !(toMilli(l.qty) > 0))
  if (noQty) {
    const i = f.lines.indexOf(noQty)
    error.value = t('kc.gd.w.noqty', { row: i + 1, name: itemOf(noQty.stock_item_id)?.name ?? '' })
    sheetRef.value?.focusAt(i, 'qty')
    return
  }
  error.value = ''; busy.value = true
  const body = {
    kind: f.kind, name: f.name.trim(), supplier_id: f.supplier_id || null, supplier_name: f.supplier_id ? '' : f.supplier_name.trim(),
    other_branch: f.other_branch || null, reason_id: f.reason_id || null, remind: f.kind === 'order' && !f.hq ? f.remind : null,
    hq: f.hq ? { all: f.all, groups: f.all ? [] : f.groups, branches: f.all ? [] : f.branches } : null,
    lines: lines.map(l => ({ stock_item_id: l.stock_item_id, unit_id: l.unit_id || null, how: l.how, unit_qty: l.how === 'fixed' ? toMilli(l.qty) : null })),
  }
  try {
    const r = x ? await put<StockTemplate>(`${props.base}/stock/templates/${x.id}`, body) : await post<StockTemplate>(`${props.base}/stock/templates`, body)
    emit('saved', r)
  } catch (e) {
    error.value = stockError(e)
    const i = Number((e as { details?: { line?: number } })?.details?.line)
    if (!Number.isNaN(i) && lines[i]) sheetRef.value?.focusAt(f.lines.indexOf(lines[i]), 'how')
  } finally { busy.value = false }
}

// ---- the page and its grid on a computer ----
const wide = useWide()
const prefer = ref(gridPrefer())
const page = computed(() => wide.value && prefer.value)
function switchTo(grid: boolean) { prefer.value = grid; setGridPrefer(grid) }
const sheetRef = ref<InstanceType<typeof StockGrid> | null>(null)
const row = ref(0)
const itemMeta = (it: StockItem) => [unitLabel(it.units.find(u => u.buy_default)?.name ?? it.unit),
  it.level ? t('kc.gd.r.have') + ' ' + qtyNum(haveOf(it.level)) + ' ' + unitLabel(it.unit) : ''].filter(Boolean).join(' · ')
// F7 and pasting give a number: a line given one takes so many, the rest fill up as their kind does
const given = (l: Line) => { if (toMilli(l.qty) > 0) l.how = 'fixed' }
const tools = useGridTools<Line>({
  // a write-off's template holds 20, the others 100 (F05b-10)
  base: props.base, lines: () => f.lines, blank, get max() { return MAX.value }, items: () => items.value, row, sheet: sheetRef,
  put: (l, id, unit) => { l.stock_item_id = id; pick(l); if (unit != null) l.unit_id = unit },
  pasted: l => given(l), supplier: () => f.supplier_id, page: () => false, reload: () => {}, error,
})
const { picking, onPick, pickedIn, pasting, onPaste, pasteIn } = tools
function pickedInTpl(list: Parameters<typeof pickedIn>[0]) {
  pickedIn(list)
  const ids = new Set(list.map(p => p.stock_item_id))
  f.lines.forEach(l => { if (ids.has(l.stock_item_id)) given(l) })
}
const title = computed(() => x ? t('kc.tp.edit') : t('kc.tp.new'))
</script>

<template>
  <StockPage v-if="page" test="tpl-editor" prefix="tpl" :title="title" :send="t('save')" :busy="busy" :error="error" :watch="watchList" :row="row"
    :item="f.lines[row]?.stock_item_id ? itemOf(f.lines[row].stock_item_id) : null" :cur="cur" :data-kind="f.kind"
    @close="emit('close')" @cards="switchTo(false)" @send="save" @goto="(i, c) => sheetRef?.focusAt(i, c)">
    <template #fields>
      <label v-if="!x" class="field"><span>{{ t('kc.tp.kind') }}</span>
        <select v-model="f.kind" data-testid="tpl-kind"><option v-for="k in kinds" :key="k" :value="k">{{ tplKindName(k) }}</option></select></label>
      <label class="field"><span>{{ t('kc.tp.name') }}</span><input v-model="f.name" maxlength="40" :placeholder="t('kc.tp.name_ph')" data-testid="tpl-name" /></label>
      <div v-if="canHQ" class="field wide2 hqfor" data-testid="tpl-for-box"><span>{{ t('kc.tp.hq.for') }}</span>
        <div class="row gap wrap">
          <select v-if="!x" v-model="f.hq" data-testid="tpl-for"><option :value="false">{{ t('kc.tp.hq.own') }}</option><option :value="true">{{ t('kc.tp.hq.hq') }}</option></select>
          <b v-else>{{ t('kc.tp.hq.hq') }}</b>
          <template v-if="f.hq">
            <label class="row gap small"><input v-model="f.all" type="checkbox" data-testid="tpl-scope-all" /> {{ t('kc.tp.hq.all') }}</label>
            <template v-if="!f.all">
              <label v-for="g in hqInfo?.groups ?? []" :key="'g' + g.id" class="chip" data-testid="tpl-scope-group" :data-name="g.name">
                <input type="checkbox" :checked="f.groups.includes(g.id)" @change="toggleIn(f.groups, g.id)" /> {{ g.name }}</label>
              <label v-for="st in hqInfo?.stores ?? []" :key="'s' + st.id" class="chip" data-testid="tpl-scope-store" :data-name="st.name">
                <input type="checkbox" :checked="f.branches.includes(st.id)" @change="toggleIn(f.branches, st.id)" /> {{ st.name }}</label>
            </template>
          </template>
        </div>
        <small v-if="f.hq" class="muted">{{ t('kc.tp.hq.hint') }}<template v-if="f.kind === 'order'"> {{ t('kc.tp.hq.no_remind') }}</template></small>
      </div>
      <label v-if="f.kind === 'order' || f.kind === 'receive'" class="field"><span>{{ t('kc.tp.for_sup') }}</span>
        <select v-model="f.supplier_id" data-testid="tpl-supplier">
          <option :value="0" :disabled="f.kind === 'order'">{{ f.kind === 'order' ? t('kc.b.r.pick') : t('kc.b.r.other') }}</option>
          <option v-for="s in suppliers" :key="s.id" :value="s.id">{{ supplierName(s) }}</option></select></label>
      <label v-if="f.kind === 'order' && !f.hq" class="field remind wide2" :title="t('kc.tp.remind_hint')"><span>{{ t('kc.tp.remind') }}</span>
        <span class="row gap small"><input v-model="f.remind" type="checkbox" data-testid="tpl-remind" /> {{ t('kc.tp.remind_hint') }}</span></label>
      <label v-if="f.kind === 'receive' && !f.supplier_id" class="field"><span>{{ t('kc.tp.for_name') }}</span>
        <input v-model="f.supplier_name" maxlength="60" data-testid="tpl-supplier-name" /></label>
      <label v-if="f.kind === 'transfer'" class="field"><span>{{ t('kc.tp.for_store') }}</span>
        <select v-model="f.other_branch" data-testid="tpl-store"><option :value="0" disabled>{{ t('kc.tf.form.pick') }}</option>
          <option v-for="s in otherStores" :key="s.id" :value="s.id" :disabled="!s.enabled">{{ s.name }}</option></select></label>
      <label v-if="f.kind === 'waste'" class="field"><span>{{ t('kc.tp.for_reason') }}</span>
        <select v-model="f.reason_id" data-testid="tpl-reason"><option :value="0">{{ t('kc.tp.no_reason') }}</option>
          <option v-for="r in reasons" :key="r.id" :value="r.id">{{ reasonName(r) }}</option></select></label>
    </template>
    <StockGrid ref="sheetRef" :kind="'template-' + f.kind" :cols="cols" :rows="f.lines" :items="items" :first="firstItems" :meta="itemMeta" :foot="foot"
      :can-add="f.lines.length < MAX" can-move test="tpl-grid" @add="addRow" @remove="dropRow" @submit="save" @focus="i => row = i" @move="move"
      @pick="onPick" @paste="onPaste" />
    <div class="rp-sum">
      <span class="tools">
        <button v-if="f.lines.length < MAX" type="button" class="btn small" data-testid="tpl-add" @click="addRow">＋ {{ t('kc.rc.add_line') }}</button>
        <button type="button" class="btn small" data-testid="grid-pick" @click="onPick">{{ t('kc.gm.pick_btn') }}</button>
        <button type="button" class="btn small" data-testid="tpl-up" :disabled="row <= 0" @click="move(row, -1)">↑ {{ t('kc.tp.up') }}</button>
        <button type="button" class="btn small" data-testid="tpl-down" :disabled="row >= f.lines.length - 1" @click="move(row, 1)">↓ {{ t('kc.tp.down') }}</button>
        <small class="muted">{{ t('kc.tp.move_hint') }}</small></span>
    </div>
    <small class="muted">{{ ownLevel ? t('kc.tp.today_hint') : t('kc.tp.par_other') }}</small>
    <template #after>
      <StockPick v-if="picking" :items="items" :categories="overview.categories" :first="firstItems" @close="picking = false" @add="pickedInTpl" />
      <StockPaste v-if="pasting" :lines="pasting.lines" :labels="pasting.labels" :items="items" :prices="false" @close="pasting = null" @add="pasteIn" />
    </template>
  </StockPage>
  <div v-else class="sheet-mask" @click.self="emit('close')">
    <form class="sheet center wide" data-testid="tpl-editor" :data-kind="f.kind" @submit.prevent="save">
      <div class="sheet-head row between"><h2>{{ title }}</h2>
        <button v-if="wide" type="button" class="btn small" data-testid="tpl-mode-grid" @click="switchTo(true)">{{ t('kc.gd.table') }}</button></div>
      <div class="sheet-body stack">
        <div v-if="error" class="banner bad" data-testid="tpl-error">{{ error }}</div>
        <div class="grid2">
          <label v-if="!x" class="field"><span>{{ t('kc.tp.kind') }}</span>
            <select v-model="f.kind" data-testid="tpl-kind"><option v-for="k in kinds" :key="k" :value="k">{{ tplKindName(k) }}</option></select></label>
          <label class="field"><span>{{ t('kc.tp.name') }}</span><input v-model="f.name" maxlength="40" :placeholder="t('kc.tp.name_ph')" data-testid="tpl-name" /></label>
          <div v-if="canHQ" class="field wide2 hqfor" data-testid="tpl-for-box"><span>{{ t('kc.tp.hq.for') }}</span>
            <div class="row gap wrap">
              <select v-if="!x" v-model="f.hq" data-testid="tpl-for"><option :value="false">{{ t('kc.tp.hq.own') }}</option><option :value="true">{{ t('kc.tp.hq.hq') }}</option></select>
              <b v-else>{{ t('kc.tp.hq.hq') }}</b>
              <template v-if="f.hq">
                <label class="row gap small"><input v-model="f.all" type="checkbox" data-testid="tpl-scope-all" /> {{ t('kc.tp.hq.all') }}</label>
                <template v-if="!f.all">
                  <label v-for="g in hqInfo?.groups ?? []" :key="'g' + g.id" class="chip" data-testid="tpl-scope-group" :data-name="g.name">
                    <input type="checkbox" :checked="f.groups.includes(g.id)" @change="toggleIn(f.groups, g.id)" /> {{ g.name }}</label>
                  <label v-for="st in hqInfo?.stores ?? []" :key="'s' + st.id" class="chip" data-testid="tpl-scope-store" :data-name="st.name">
                    <input type="checkbox" :checked="f.branches.includes(st.id)" @change="toggleIn(f.branches, st.id)" /> {{ st.name }}</label>
                </template>
              </template>
            </div>
            <small v-if="f.hq" class="muted">{{ t('kc.tp.hq.hint') }}<template v-if="f.kind === 'order'"> {{ t('kc.tp.hq.no_remind') }}</template></small>
          </div>
          <label v-if="f.kind === 'order' || f.kind === 'receive'" class="field"><span>{{ t('kc.tp.for_sup') }}</span>
            <select v-model="f.supplier_id" data-testid="tpl-supplier">
              <option :value="0" :disabled="f.kind === 'order'">{{ f.kind === 'order' ? t('kc.b.r.pick') : t('kc.b.r.other') }}</option>
              <option v-for="s in suppliers" :key="s.id" :value="s.id">{{ supplierName(s) }}</option></select></label>
          <label v-if="f.kind === 'order' && !f.hq" class="field remind wide2" :title="t('kc.tp.remind_hint')"><span>{{ t('kc.tp.remind') }}</span>
            <span class="row gap small"><input v-model="f.remind" type="checkbox" data-testid="tpl-remind" /> {{ t('kc.tp.remind_hint') }}</span></label>
          <label v-if="f.kind === 'receive' && !f.supplier_id" class="field"><span>{{ t('kc.tp.for_name') }}</span>
            <input v-model="f.supplier_name" maxlength="60" data-testid="tpl-supplier-name" /></label>
          <label v-if="f.kind === 'transfer'" class="field"><span>{{ t('kc.tp.for_store') }}</span>
            <select v-model="f.other_branch" data-testid="tpl-store"><option :value="0" disabled>{{ t('kc.tf.form.pick') }}</option>
              <option v-for="s in otherStores" :key="s.id" :value="s.id" :disabled="!s.enabled">{{ s.name }}</option></select></label>
          <label v-if="f.kind === 'waste'" class="field"><span>{{ t('kc.tp.for_reason') }}</span>
            <select v-model="f.reason_id" data-testid="tpl-reason"><option :value="0">{{ t('kc.tp.no_reason') }}</option>
              <option v-for="r in reasons" :key="r.id" :value="r.id">{{ reasonName(r) }}</option></select></label>
        </div>
        <div v-for="(l, i) in f.lines" :key="i" class="tline" :class="{ off: l.off }" data-testid="tpl-line">
          <select v-model="l.stock_item_id" class="it" data-testid="tpl-item" @change="pick(l)">
            <option :value="0" disabled>{{ t('kc.it.pick') }}</option>
            <option v-for="it in items" :key="it.id" :value="it.id">{{ it.name }}</option></select>
          <select v-model="l.unit_id" :aria-label="t('kc.rc.unit')" data-testid="tpl-unit">
            <option :value="0">{{ unitLabel(itemOf(l.stock_item_id)?.unit) }}</option>
            <option v-for="u in itemOf(l.stock_item_id)?.units ?? []" :key="u.id" :value="u.id">{{ unitLabel(u.name) }}</option></select>
          <select v-model="l.how" :aria-label="t('kc.tp.col.how')" data-testid="tpl-how">
            <option v-for="h in hows" :key="h" :value="h">{{ t('kc.tp.how.' + h) }}</option></select>
          <input v-model="l.qty" type="number" min="0" step="any" :disabled="l.how !== 'fixed'" :placeholder="t('kc.rc.qty')" :aria-label="t('kc.rc.qty')" data-testid="tpl-qty" />
          <span class="acts">
            <button type="button" class="btn small" :aria-label="t('kc.tp.up')" :disabled="i === 0" @click="move(i, -1)">↑</button>
            <button type="button" class="btn small" :aria-label="t('kc.tp.down')" :disabled="i === f.lines.length - 1" @click="move(i, 1)">↓</button>
            <button type="button" class="btn small danger" :aria-label="t('delete')" @click="dropRow(i)">×</button></span>
          <small class="muted today" data-testid="tpl-today">{{ l.off ? t('kc.tp.off_line') : parBad(l) ? t('kc.err.TEMPLATE_PAR') : today(l) ? t('kc.tp.col.today') + ' ' + today(l) : '' }}</small>
        </div>
        <button v-if="f.lines.length < MAX" type="button" class="btn small add" data-testid="tpl-add" @click="addRow">＋ {{ t('kc.rc.add_line') }}</button>
        <small class="muted">{{ ownLevel ? t('kc.tp.today_hint') : t('kc.tp.par_other') }}</small>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn grow" @click="emit('close')">{{ t('cancel') }}</button>
        <button class="btn primary grow" :disabled="busy" data-testid="tpl-post">{{ t('save') }}</button>
      </div>
    </form>
  </div>
</template>

<style scoped>
.stack { display: grid; gap: 10px; }
.grid2 { display: grid; grid-template-columns: 1fr 1fr; gap: 0 12px; }
.tline { display: grid; grid-template-columns: minmax(0, 2fr) 80px 130px 80px auto; gap: 6px; align-items: center; }
.tline.off .it { color: var(--muted, #888); text-decoration: line-through; }
.tline .today { grid-column: 1 / -1; }
.tline .acts { display: flex; gap: 4px; }
.add { justify-self: start; }
.sheet.wide { max-width: 760px; }
.grid2 .wide2 { grid-column: 1 / -1; }
.hqfor .chip { display: inline-flex; gap: 4px; align-items: center; padding: 2px 8px; border: 1px solid var(--line, #ddd); border-radius: 12px; font-size: 13px; cursor: pointer; }
.hqfor .wrap { flex-wrap: wrap; align-items: center; }
@media (max-width: 640px) {
  .grid2 { grid-template-columns: 1fr; }
  .tline { grid-template-columns: 1fr 1fr; border-bottom: 1px dashed var(--line); padding-bottom: 8px; }
  .tline .it { grid-column: 1 / -1; }
}
</style>

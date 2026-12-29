<script setup lang="ts">
// A purchase order DH- (docs/INVENTORY_DESIGN.md §9.2): a draft is written
// and saved, then its text, in the supplier's language, is copied to
// WhatsApp / WeChat / LINE and the order marked sent: from then on what has
// not come counts as on the way. Goods come in against it (收货) until all
// came or what is left is not wanted any more (关闭). The system never
// reaches the supplier itself. On a computer a draft is a whole page with a
// grid (docs/INVENTORY_FORM_DESIGN.md §14.6): the usual level, in stock and
// on the way beside how many to order, Enter going down that column, F7
// filling each up to its usual level; Ctrl+Enter saves it. The server keeps
// the draft, not this computer.
import { computed, reactive, ref, watch } from 'vue'
import { get, post, put } from '../../api'
import { locale, money, t, toMinor, whenText } from '../../i18n'
import { haveOf, MILLI, qtyNum, stockError, toMilli, type StockDoc, type StockItem, type StockOverview, unitLabel } from '../../stock'
import { amountBig, dayText, LANG_CHOICES, leftOf, orderPill, supplierName, type Supplier } from '../../stockBuy'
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
import '../../stockGridMore'
import QRCode from 'qrcode'
import { orderLink } from '../../stockTodo'

// canNew: a new stock item may be made from the grid (inventory.manage)
const props = defineProps<{ base: string; cur: string; overview: StockOverview; order: StockDoc | null; suppliers: Supplier[]; canNew?: boolean }>()
const emit = defineEmits<{ close: []; changed: [StockDoc | null, string?]; receive: [StockDoc]; reload: [] }>()

const doc = ref<StockDoc | null>(props.order)
const draft = computed(() => !doc.value || doc.value.status === 'draft')
const open = computed(() => doc.value?.status === 'sent' || doc.value?.status === 'partial')
const costs = computed(() => props.overview.can_cost)
// tpl: put by a template (blank there: not a line to mind)
interface Line { stock_item_id: number; unit_id: number; qty: string; price: string; tpl?: boolean }
const f = reactive({ supplier_id: 0, deliver_on: '', note: '', lines: [] as Line[] })
function fill(d: StockDoc | null) {
  f.supplier_id = d?.supplier_id ?? 0
  f.deliver_on = d?.deliver_on ?? ''
  f.note = d?.note ?? ''
  f.lines = (d?.lines ?? []).map(l => ({ stock_item_id: l.stock_item_id, unit_id: l.unit_id ?? 0, qty: qtyNum(l.unit_qty), price: l.price != null ? String(l.price / 100) : '' }))
  if (!f.lines.length) f.lines.push({ stock_item_id: 0, unit_id: 0, qty: '', price: '' })
}
fill(doc.value)
const sup = computed(() => props.suppliers.find(s => s.id === f.supplier_id) ?? null)
watch(() => f.supplier_id, () => { if (draft.value && !f.deliver_on && sup.value?.next_delivery) f.deliver_on = sup.value.next_delivery })
const itemOf = (id: number) => props.overview.items.find(x => x.id === id)
// what the supplier supplies first
const picks = computed(() => {
  const mine = new Set(sup.value?.items.map(x => x.stock_item_id) ?? [])
  return [...props.overview.items].filter(x => !x.for_item || mine.has(x.id)).sort((a, b) => Number(mine.has(b.id)) - Number(mine.has(a.id)))
})
function pick(l: Line) {
  const si = sup.value?.items.find(x => x.stock_item_id === l.stock_item_id)
  const it = itemOf(l.stock_item_id)
  l.unit_id = si?.unit_id ?? (it?.units.find(u => u.buy_default) ?? it?.units[0])?.id ?? 0
}
const error = ref('')
const notice = ref('')
const busy = ref(false)

// ---- from a template or the last order (docs/INVENTORY_FORM_DESIGN.md §13.5) ----
const used = ref<TplUsed | null>(null)
const bar = ref(!props.order)
const offNote = ref('')
// who keeps templates: manages the stock and buys
const tplKeeper = computed(() => can('inventory.manage') && can('inventory.purchase'))
function useFill(x: TemplateFill, tpl: StockTemplate | null) {
  if (f.lines.some(l => l.stock_item_id) && !confirm(t('kc.tp.replace'))) return
  if (x.supplier_id) { f.supplier_id = x.supplier_id; f.deliver_on = sup.value?.next_delivery ?? f.deliver_on }
  const on = x.lines.filter(l => !l.off)
  f.lines = on.map(l => ({ stock_item_id: l.stock_item_id, unit_id: l.unit_id ?? 0, qty: fillQty(l), price: '', tpl: true }))
  if (!f.lines.length) f.lines.push({ stock_item_id: 0, unit_id: 0, qty: '', price: '' })
  offNote.value = x.lines.length > on.length ? t('kc.tp.off', { n: x.lines.length - on.length }) : ''
  used.value = { tpl, fill: x }
  bar.value = false
  notice.value = tpl ? t('kc.tp.used', { name: tpl.name }) : x.from ? t('kc.tp.last_from', { no: x.from }) : ''
}
const keepTpl = ref(false)
// a template this person may not change (the head office's) offers no
// 下次也这样 (review 5b80f72 F05b-17)
const tplDiffers = computed(() => !!used.value?.tpl && tplKeeper.value && used.value.tpl.edit !== false && differs('order', f.lines, used.value.tpl, itemOf))
const blankN = computed(() => f.lines.filter(l => l.stock_item_id && l.tpl && !(toMilli(l.qty) > 0)).length)

// what the form says now, to tell the text for the supplier out of date
const formKey = () => JSON.stringify([f.supplier_id, f.deliver_on, f.note,
  f.lines.filter(l => l.stock_item_id && toMilli(l.qty) > 0).map(l => [l.stock_item_id, l.unit_id, toMilli(l.qty), l.price])])
const savedAs = ref(formKey())
// the text was made from the draft saved: changed since, it is not copied as
// it is (review 5b80f72 F05a-8)
const stale = computed(() => draft.value && !!doc.value && formKey() !== savedAs.value)
// something written here and not saved: asked about before another order is
// opened in its place (BuyPanel.vue)
defineExpose({ dirty: () => draft.value && formKey() !== savedAs.value })

// after a save: the lines saved as the server has them, and the lines left
// empty (a template's) where they were, still a template's; the template is
// then not "changed" by lines it never lost (review 5b80f72 F05a-4)
function merged(d: StockDoc): Line[] {
  const sentN = f.lines.filter(l => l.stock_item_id && Number(l.qty) > 0).length
  const fromDoc = (x: StockDoc['lines'][number], tpl?: boolean): Line => ({ stock_item_id: x.stock_item_id, unit_id: x.unit_id ?? 0,
    qty: qtyNum(x.unit_qty), price: x.price != null ? String(x.price / 100) : '', ...(tpl ? { tpl } : {}) })
  if (d.lines.length !== sentN) {
    // the server put two lines of a stock item together: its lines, then the empty ones
    const tplIds = new Set(f.lines.filter(l => l.tpl).map(l => l.stock_item_id))
    const have = new Set(d.lines.map(x => x.stock_item_id))
    const out = [...d.lines.map(x => fromDoc(x, tplIds.has(x.stock_item_id) || undefined)),
      ...f.lines.filter(l => l.stock_item_id && !(Number(l.qty) > 0) && !have.has(l.stock_item_id)).map(l => ({ ...l }))]
    return out.length ? out : [{ stock_item_id: 0, unit_id: 0, qty: '', price: '' }]
  }
  let i = 0
  const out: Line[] = []
  for (const l of f.lines) {
    if (l.stock_item_id && Number(l.qty) > 0) out.push(fromDoc(d.lines[i++], l.tpl))
    else if (l.stock_item_id) out.push({ ...l })
  }
  return out.length ? out : [{ stock_item_id: 0, unit_id: 0, qty: '', price: '' }]
}

async function save(): Promise<StockDoc | null> {
  // pressed again (Ctrl+Enter twice) while it saves: once (review 5b80f72 F05a-12)
  if (busy.value) return null
  return saveNow()
}
async function saveNow(): Promise<StockDoc | null> {
  const lines = f.lines.filter(l => l.stock_item_id && Number(l.qty) > 0)
  if (!f.supplier_id || !lines.length) { error.value = t('kc.b.o.need'); return null }
  error.value = ''; busy.value = true
  const body = { supplier_id: f.supplier_id, deliver_on: f.deliver_on, note: f.note, template_id: used.value?.fill.template_id ?? null,
    lines: lines.map(l => ({ stock_item_id: l.stock_item_id, unit_id: l.unit_id || null, unit_qty: toMilli(l.qty), price: l.price === '' ? null : toMinor(l.price) })) }
  try {
    const d = doc.value ? await put<StockDoc>(`${props.base}/stock/orders/${doc.value.id}`, body) : await post<StockDoc>(`${props.base}/stock/orders`, body)
    const kept = merged(d)
    doc.value = d
    f.supplier_id = d.supplier_id ?? 0; f.deliver_on = d.deliver_on ?? ''; f.note = d.note ?? ''
    f.lines = kept
    savedAs.value = formKey()
    notice.value = t('kc.b.o.saved')
    emit('changed', d)
    await loadText()
    return d
  } catch (e) { error.value = amountBig(e, f.lines, lines) ?? stockError(e); return null } finally { busy.value = false }
}

// the text for the supplier, in its language unless another is picked
const lang = ref('')
const text = ref('')
const copied2 = ref(false)
async function loadText() {
  if (!doc.value) return
  try { text.value = (await get<{ text: string }>(`${props.base}/stock/orders/${doc.value.id}/text?lang=${encodeURIComponent(lang.value)}`)).text } catch (e) { error.value = stockError(e) }
}
watch(lang, loadText)
if (doc.value && doc.value.status !== 'voided') void loadText()
// 收货码 (docs/INVENTORY_FORM_DESIGN.md §12, Q14): printed on the order or
// on the supplier's delivery note; the workbench's 扫一扫 opens the order to
// take it in (the phone's camera opens the same link)
const qr = ref('')
watch(() => doc.value?.id, async id => {
  qr.value = id ? await QRCode.toDataURL(orderLink(location.origin, id), { width: 240, margin: 1 }).catch(() => '') : ''
}, { immediate: true })
async function copy() {
  // changed since it was saved: saved first, so what is copied is the order
  // as it will go (review 5b80f72 F05a-8)
  const saved = stale.value
  if (saved && !(await save())) return
  try { await navigator.clipboard.writeText(text.value); copied2.value = true; setTimeout(() => { copied2.value = false }, 2000) } catch {
    // Safari writes to the clipboard only within the press itself, and after
    // the save the press is over: the order is saved and nothing was copied.
    // Said, so the next press (nothing to save now) copies (review 21f1e0c
    // F05a+F05b-8: nothing happened and nothing was said)
    if (saved) notice.value = t('kc.b.o.copy_again')
  }
}

async function act(what: 'send' | 'close' | 'drop') {
  if (!doc.value || busy.value) return
  if (what === 'close' && !confirm(t('kc.b.o.close_confirm', { no: doc.value.no }))) return
  if (what === 'drop' && !confirm(t('kc.b.o.drop_confirm', { no: doc.value.no }))) return
  error.value = ''; busy.value = true
  try {
    // a draft changed is saved before it goes; the lines as written, for its template
    const sent = f.lines.map(l => ({ ...l }))
    const tplNow = used.value?.tpl ?? null
    const keep = keepTpl.value && tplDiffers.value
    if (what === 'send' && !(await saveNow())) return
    busy.value = true // the save let it go
    const d = await post<StockDoc>(`${props.base}/stock/orders/${doc.value.id}/${what}`, {})
    doc.value = d
    let told = t('kc.b.o.st.' + d.status) + ' ' + d.no
    if (what === 'send' && tplNow && keep) {
      try { await keepAsSent(props.base, tplNow, sent, itemOf); told += ' · ' + t('kc.tp.kept', { name: tplNow.name }) } catch { /* kept as it was */ }
    } else if (what === 'send' && !d.template_id && !used.value && tplKeeper.value) {
      offerTemplate({ base: props.base, kind: 'order', name: supplierName(sup.value), supplier_id: f.supplier_id, lines: sent, items: props.overview.items })
    }
    emit('changed', d, told)
    if (what !== 'send') emit('close')
  } catch (e) { error.value = stockError(e) } finally { busy.value = false }
}
const total = computed(() => f.lines.reduce((s, l) => s + Math.round(Number(l.qty || 0) * toMinor(l.price)), 0))
const gotText = (l: StockDoc['lines'][number]) => qtyNum(Math.round((l.received ?? 0) * l.unit_qty / (l.qty || 1)))
const supLang = computed(() => sup.value?.lang || '')

// ---- the page and its grid on a computer (§14) ----
const wide = useWide()
const prefer = ref(gridPrefer())
const page = computed(() => wide.value && prefer.value && draft.value)
function switchTo(grid: boolean) { prefer.value = grid; setGridPrefer(grid) }
const sheetRef = ref<InstanceType<typeof StockGrid> | null>(null)
const row = ref(0)
const blank = (): Line => ({ stock_item_id: 0, unit_id: 0, qty: '', price: '' })
const unitOf = (l: Line) => itemOf(l.stock_item_id)?.units.find(u => u.id === l.unit_id)
const factorOf = (l: Line) => unitOf(l)?.factor ?? MILLI
const unitName = (l: Line) => unitLabel(unitOf(l)?.name ?? itemOf(l.stock_item_id)?.unit)
// so many of the base unit in the line's unit
const inUnit = (milli: number | null | undefined, l: Line) => milli == null || !l.stock_item_id ? '' : qtyNum(Math.round(milli * MILLI / factorOf(l)))
const str = (v: Cell) => v == null ? '' : String(v)
// what the store last paid this supplier for the line's unit (cents; the
// server's price is a thousandth of a cent per base unit): what the price starts from
const supPrice = (l: Line) => {
  const p = sup.value?.items.find(x => x.stock_item_id === l.stock_item_id)?.last_price
  return p == null || !l.stock_item_id ? null : Math.round(p * factorOf(l) / 1_000_000)
}
const lineAmount = (l: Line) => Math.round(toMilli(l.qty) / MILLI * (l.price === '' ? supPrice(l) ?? 0 : toMinor(l.price)))
const cols = computed<GridCol[]>(() => {
  const list: GridCol[] = [
    { key: 'item', label: t('kc.gd.col.item'), kind: 'item', stop: l => !l.stock_item_id, width: '24%', test: 'grid-item',
      get: l => l.stock_item_id || null, set: (l, v) => { l.stock_item_id = Number(v) || 0; pick(l) } },
    { key: 'unit', label: t('kc.gd.col.unit'), kind: 'select', width: '80px', test: 'grid-unit', ro: l => !l.stock_item_id,
      options: l => [{ value: 0 as Cell, label: unitLabel(itemOf(l.stock_item_id)?.unit) }, ...(itemOf(l.stock_item_id)?.units ?? []).map(u => ({ value: u.id as Cell, label: unitLabel(u.name) }))],
      get: l => l.unit_id, text: l => unitName(l), set: (l, v) => { l.unit_id = Number(v) || 0 } },
    { key: 'par', label: t('kc.gd.col.par'), kind: 'show', width: '72px', right: true, test: 'grid-par', get: l => inUnit(itemOf(l.stock_item_id)?.level?.par_qty, l) },
    { key: 'have', label: t('kc.gd.col.have'), kind: 'show', width: '72px', right: true, test: 'grid-have', get: l => inUnit(haveOf(itemOf(l.stock_item_id)?.level), l) },
    { key: 'way', label: t('kc.gd.col.way'), kind: 'show', width: '72px', right: true, test: 'grid-way',
      get: l => itemOf(l.stock_item_id)?.level?.on_way ? inUnit(itemOf(l.stock_item_id)!.level!.on_way, l) : '' },
    { key: 'qty', label: t('kc.gd.col.order'), kind: 'num', calc: true, stop: true, width: '90px', right: true, test: 'grid-qty',
      get: l => l.qty, set: (l, v) => { l.qty = str(v) }, mark: l => l.stock_item_id && !(toMilli(l.qty) > 0) ? 'warn' : '' },
  ]
  if (costs.value) {
    list.push({ key: 'price', label: t('kc.gd.col.est'), kind: 'num', width: '96px', right: true, test: 'grid-price',
      ph: l => supPrice(l) != null ? String(supPrice(l)! / 100) : '', get: l => l.price, set: (l, v) => { l.price = str(v) } })
    list.push({ key: 'amount', label: t('kc.gd.col.amount'), kind: 'show', width: '100px', right: true, test: 'grid-amount',
      get: l => l.stock_item_id && lineAmount(l) ? money(lineAmount(l), props.cur) : '' })
  }
  return list
})
const foot = computed<Record<string, string>>(() => ({
  item: t('kc.gd.lines', { n: f.lines.filter(l => l.stock_item_id && toMilli(l.qty) > 0).length }),
  ...(costs.value ? { amount: money(f.lines.reduce((s, l) => s + (l.stock_item_id ? lineAmount(l) : 0), 0), props.cur) } : {}),
}))
function addRow() { if (f.lines.length < 100) f.lines.push(blank()) }
function dropRow(i: number) { f.lines.splice(i, 1); if (!f.lines.length) f.lines.push(blank()) }
// what to look at before saving: a line with no quantity, a stock item twice
const watchList = computed<Watch[]>(() => {
  const out: Watch[] = []
  const seen = new Set<string>()
  f.lines.forEach((l, i) => {
    if (!l.stock_item_id) return
    const name = itemOf(l.stock_item_id)?.name ?? ''
    if (!(toMilli(l.qty) > 0) && !l.tpl) out.push({ i, col: 'qty', kind: 'warn', text: t('kc.gd.w.noqty', { row: i + 1, name }) })
    const k = `${l.stock_item_id}:${l.unit_id}`
    if (seen.has(k)) out.push({ i, col: 'item', kind: 'warn', text: t('kc.gd.w.twice', { row: i + 1, name }) })
    seen.add(k)
  })
  if (blankN.value) out.push({ i: -1, col: '', kind: 'info', text: t('kc.tp.blank_n', { n: blankN.value }) })
  return out
})
// this supplier's stock items first in the list
const firstItems = computed(() => new Set(sup.value?.items.map(x => x.stock_item_id) ?? []))
const itemMeta = (it: StockItem) => [unitLabel(it.units.find(x => x.buy_default)?.name ?? it.unit),
  it.level ? t('kc.gd.r.have') + ' ' + qtyNum(haveOf(it.level)) + ' ' + unitLabel(it.unit) : ''].filter(Boolean).join(' · ')
const items = computed(() => props.overview.items.filter(x => !x.for_item || firstItems.value.has(x.id)))
const tools = useGridTools<Line>({
  base: props.base, lines: () => f.lines, blank, max: 100, items: () => props.overview.items, row, sheet: sheetRef,
  put: (l, id, unit) => { l.stock_item_id = id; pick(l); if (unit != null) l.unit_id = unit },
  supplier: () => f.supplier_id, pasted: (l, p) => { if (p.price) l.price = p.price },
  page: () => page.value, reload: () => emit('reload'), error,
})
const { picking, onPick, pickedIn, pasting, onPaste, pasteIn, creating, onCreate, created, copied, copyOut, rowLine, rowBuying } = tools
const rowItem = computed(() => rowLine.value?.stock_item_id ? itemOf(rowLine.value.stock_item_id) ?? null : null)
function gridSave() { void save() }
</script>

<template>
  <!-- a draft on a computer: a page with a grid (§14.6) -->
  <StockPage v-if="page" test="order-sheet" :signs="[t('kc.gd.sign.order'), t('kc.gd.sign.check')]" prefix="order" :data-no="doc?.no" :data-status="doc?.status ?? 'new'"
    :title="doc ? t('kc.b.o.title', { no: doc.no }) : t('kc.b.o.new')" :send="t('kc.b.o.save')" :busy="busy" :error="error"
    :watch="watchList" :row="row" :item="rowItem" :unit="rowLine && rowItem ? { name: unitName(rowLine), factor: factorOf(rowLine) } : null"
    :buying="rowBuying" :cur="cur" :tz="overview.timezone" @close="emit('close')" @cards="switchTo(false)" @send="gridSave" @goto="(i, c) => sheetRef?.focusAt(i, c)">
    <template #acts>
      <button v-if="doc" type="button" class="btn danger" :disabled="busy" data-testid="order-drop" @click="act('drop')">{{ t('kc.b.o.drop') }}</button>
      <button v-if="doc" type="button" class="btn" :disabled="busy" data-testid="order-send" @click="act('send')">{{ t('kc.b.o.send') }}</button>
    </template>
    <template #fields>
      <label class="field"><span>{{ t('kc.rc.supplier') }}</span>
        <select v-model="f.supplier_id" data-testid="order-supplier"><option :value="0" disabled>{{ t('kc.b.r.pick') }}</option>
          <option v-for="s in suppliers" :key="s.id" :value="s.id">{{ supplierName(s) }}</option></select></label>
      <label class="field"><span>{{ t('kc.b.o.deliver') }}</span><input v-model="f.deliver_on" type="date" data-testid="order-deliver" /></label>
      <label class="field wide2"><span>{{ t('kc.rc.note') }}</span><input v-model="f.note" maxlength="300" data-testid="order-note" /></label>
    </template>
    <TplBar v-if="bar && !doc" :base="base" kind="order" :last="() => ({ supplier_id: f.supplier_id })" @use="useFill" @skip="bar = false" />
    <div v-if="notice && !error" class="banner ok small" data-testid="order-notice">{{ notice }}<span v-if="offNote"> · {{ offNote }}</span></div>
    <StockGrid ref="sheetRef" kind="order" :cols="cols" :rows="f.lines" :items="items" :first="firstItems" :meta="itemMeta" :foot="foot"
      :can-add="f.lines.length < 100" :can-new="canNew" test="order-grid" @add="addRow" @remove="dropRow" @submit="gridSave" @focus="i => row = i"
      @pick="onPick" @create="onCreate" @paste="onPaste" />
    <div class="rp-sum">
      <span class="tools">
        <button v-if="f.lines.length < 100" type="button" class="btn small" data-testid="order-add" @click="addRow">＋ {{ t('kc.rc.add_line') }}</button>
        <button type="button" class="btn small" data-testid="grid-pick" @click="onPick">{{ t('kc.gm.pick_btn') }}</button>
        <button type="button" class="btn small" data-testid="grid-copy" @click="copyOut">{{ t('kc.gm.copy') }}</button>
        <small v-if="copied" class="muted" data-testid="grid-copied">{{ copied }}</small></span>
      <label v-if="tplDiffers && doc" class="row keep small" data-testid="tpl-keep"><input v-model="keepTpl" type="checkbox" />
        {{ t('kc.tp.keep', { name: used!.tpl!.name }) }}</label>
    </div>
    <section v-if="doc" class="sendbox" data-testid="order-text-box">
      <div class="row between">
        <b>{{ t('kc.b.o.text') }}</b>
        <label class="row lang"><span class="small muted">{{ t('kc.b.o.lang') }}</span>
          <select v-model="lang" data-testid="order-lang"><option value="">{{ (LANG_CHOICES.find(x => x.code === (supLang || locale))?.name ?? '') + (supLang ? ' ' + t('kc.b.o.lang_sup') : '') }}</option>
            <option v-for="l in LANG_CHOICES" :key="l.code" :value="l.code">{{ l.name }}</option></select></label>
      </div>
      <pre class="text" :class="{ stale }" data-testid="order-text">{{ text }}</pre>
      <p v-if="stale" class="small warnline" data-testid="order-text-stale">{{ t('kc.b.o.text_stale') }}</p>
      <div class="row between">
        <button type="button" class="btn small" :disabled="busy" data-testid="order-copy" @click="copy">{{ copied2 ? t('kc.b.o.copied') : t('kc.b.o.copy') }}</button>
      </div>
      <p class="small muted">{{ t('kc.b.o.send_hint') }}</p>
      <div v-if="qr" class="row oqr" data-testid="order-qr"><img :src="qr" :alt="t('kc.oq.title')" width="96" height="96" />
        <span class="small"><b>{{ t('kc.oq.title') }}</b><br /><span class="muted">{{ t('kc.oq.hint') }}</span><br />
          <a :href="qr" :download="`${doc?.no}.png`">{{ t('kc.oq.save') }}</a></span></div>
    </section>
    <template #after>
      <StockPick v-if="picking" :items="items" :categories="overview.categories" :first="firstItems" @close="picking = false" @add="pickedIn" />
      <StockPaste v-if="pasting" :lines="pasting.lines" :labels="pasting.labels" :items="items" :prices="costs" @close="pasting = null" @add="pasteIn" />
      <StockItemForm v-if="creating" :item="null" :overview="overview" :base="base" :name="creating.name" @close="creating = null" @saved="created" />
    </template>
  </StockPage>
  <div v-else class="sheet-mask" @click.self="emit('close')">
    <div class="sheet center wide" data-testid="order-sheet" :data-no="doc?.no" :data-status="doc?.status ?? 'new'">
      <div class="sheet-head row between">
        <h2>{{ doc ? t('kc.b.o.title', { no: doc.no }) : t('kc.b.o.new') }}<span v-if="sup"> · {{ supplierName(sup) }}</span></h2>
        <span class="row hd"><span v-if="doc" class="ox-pill" :class="orderPill(doc.status)" data-testid="order-status">{{ t('kc.b.o.st.' + doc.status) }}</span>
          <button v-if="wide && draft" type="button" class="btn small" data-testid="order-mode-grid" @click="switchTo(true)">{{ t('kc.gd.table') }}</button></span>
      </div>
      <div class="sheet-body stack">
        <div v-if="error" class="banner bad" data-testid="order-error">{{ error }}</div>
        <div v-if="notice && !error" class="banner ok small">{{ notice }}<span v-if="offNote"> · {{ offNote }}</span></div>
        <TplBar v-if="bar && !doc && draft" :base="base" kind="order" :last="() => ({ supplier_id: f.supplier_id })" @use="useFill" @skip="bar = false" />
        <template v-if="draft">
          <div class="grid3">
            <label class="field"><span>{{ t('kc.rc.supplier') }}</span>
              <select v-model="f.supplier_id" data-testid="order-supplier"><option :value="0" disabled>{{ t('kc.b.r.pick') }}</option>
                <option v-for="s in suppliers" :key="s.id" :value="s.id">{{ supplierName(s) }}</option></select></label>
            <label class="field"><span>{{ t('kc.b.o.deliver') }}</span><input v-model="f.deliver_on" type="date" data-testid="order-deliver" /></label>
            <label class="field"><span>{{ t('kc.rc.note') }}</span><input v-model="f.note" maxlength="300" data-testid="order-note" /></label>
          </div>
          <div v-for="(l, i) in f.lines" :key="i" class="oline" data-testid="order-line">
            <select v-model="l.stock_item_id" class="it" data-testid="order-item" @change="pick(l)">
              <option :value="0" disabled>{{ t('kc.it.pick') }}</option>
              <option v-for="x in picks" :key="x.id" :value="x.id">{{ x.name }}</option></select>
            <input v-model="l.qty" type="number" min="0" step="any" :aria-label="t('kc.rc.qty')" :placeholder="t('kc.rc.qty')" data-testid="order-qty" />
            <select v-model="l.unit_id" :aria-label="t('kc.rc.unit')" data-testid="order-unit">
              <option :value="0">{{ unitLabel(itemOf(l.stock_item_id)?.unit) }}</option>
              <option v-for="u in itemOf(l.stock_item_id)?.units ?? []" :key="u.id" :value="u.id">{{ unitLabel(u.name) }}</option></select>
            <input v-if="costs" v-model="l.price" type="number" min="0" step="any" :aria-label="t('kc.rc.price')" :placeholder="t('kc.rc.price')" data-testid="order-price" />
            <button type="button" class="btn small danger" :aria-label="t('delete')" @click="f.lines.splice(i, 1)">×</button>
          </div>
          <div class="row between">
            <button v-if="f.lines.length < 100" type="button" class="btn small" data-testid="order-add" @click="f.lines.push({ stock_item_id: 0, unit_id: 0, qty: '', price: '' })">＋ {{ t('kc.rc.add_line') }}</button>
            <b v-if="costs && total" data-testid="order-total">{{ t('kc.rc.total', { amount: money(total, cur) }) }}</b>
          </div>
          <small v-if="blankN" class="muted" data-testid="tpl-blank">{{ t('kc.tp.blank_n', { n: blankN }) }}</small>
          <label v-if="tplDiffers && doc" class="row keep small" data-testid="tpl-keep"><input v-model="keepTpl" type="checkbox" />
            {{ t('kc.tp.keep', { name: used!.tpl!.name }) }}</label>
        </template>
        <template v-else-if="doc">
          <div class="small muted">
            <span v-if="doc.deliver_on">{{ t('kc.b.o.deliver') }} {{ dayText(doc.deliver_on) }}</span>
            <span v-if="doc.sent_at"> · {{ t('kc.b.o.sent_at', { when: whenText(doc.sent_at) }) }}</span>
            <span v-if="doc.note"> · {{ doc.note }}</span></div>
          <table class="data">
            <thead><tr><th>{{ t('kc.col.name') }}</th><th class="right">{{ t('kc.b.o.col.ordered') }}</th><th class="right">{{ t('kc.b.o.col.got') }}</th>
              <th class="right">{{ t('kc.b.o.col.left') }}</th><th v-if="costs" class="right">{{ t('kc.rc.price') }}</th></tr></thead>
            <tbody>
              <tr v-for="l in doc.lines" :key="l.id" data-testid="order-row" :data-stock="l.name">
                <td>{{ l.name }}</td>
                <td class="right">{{ qtyNum(l.unit_qty) }} {{ unitLabel(l.unit_name) }}</td>
                <td class="right" data-testid="order-got">{{ l.subbed ? t('kc.b.r.sub') : gotText(l) }}</td>
                <td class="right" data-testid="order-left"><span v-if="leftOf(l)" class="ox-pill warn">{{ qtyNum(leftOf(l)) }} {{ unitLabel(l.unit_name) }}</span></td>
                <td v-if="costs" class="right ox-money">{{ l.price != null ? money(l.price, cur) : '' }}</td>
              </tr>
            </tbody>
          </table>
        </template>

        <section v-if="doc && (draft || open)" class="sendbox" data-testid="order-text-box">
          <div class="row between">
            <b>{{ t('kc.b.o.text') }}</b>
            <label class="row lang"><span class="small muted">{{ t('kc.b.o.lang') }}</span>
              <select v-model="lang" data-testid="order-lang"><option value="">{{ (LANG_CHOICES.find(x => x.code === (supLang || locale))?.name ?? '') + (supLang ? ' ' + t('kc.b.o.lang_sup') : '') }}</option>
                <option v-for="l in LANG_CHOICES" :key="l.code" :value="l.code">{{ l.name }}</option></select></label>
          </div>
          <pre class="text" :class="{ stale }" data-testid="order-text">{{ text }}</pre>
          <p v-if="stale" class="small warnline" data-testid="order-text-stale">{{ t('kc.b.o.text_stale') }}</p>
          <div class="row between">
            <button type="button" class="btn small" :disabled="busy" data-testid="order-copy" @click="copy">{{ copied2 ? t('kc.b.o.copied') : t('kc.b.o.copy') }}</button>
          </div>
          <p v-if="draft" class="small muted">{{ t('kc.b.o.send_hint') }}</p>
          <div v-if="qr" class="row oqr" data-testid="order-qr"><img :src="qr" :alt="t('kc.oq.title')" width="96" height="96" />
            <span class="small"><b>{{ t('kc.oq.title') }}</b><br /><span class="muted">{{ t('kc.oq.hint') }}</span><br />
              <a :href="qr" :download="`${doc?.no}.png`">{{ t('kc.oq.save') }}</a></span></div>
        </section>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn" @click="emit('close')">{{ t('close') }}</button>
        <template v-if="draft">
          <button v-if="doc" type="button" class="btn danger" :disabled="busy" data-testid="order-drop" @click="act('drop')">{{ t('kc.b.o.drop') }}</button>
          <button type="button" class="btn grow" :disabled="busy" data-testid="order-save" @click="save">{{ t('kc.b.o.save') }}</button>
          <button v-if="doc" type="button" class="btn primary grow" :disabled="busy" data-testid="order-send" @click="act('send')">{{ t('kc.b.o.send') }}</button>
        </template>
        <template v-else-if="open && doc">
          <button type="button" class="btn" :disabled="busy" data-testid="order-close" @click="act('close')">{{ t('kc.b.o.close') }}</button>
          <button type="button" class="btn primary grow" data-testid="order-receive" @click="emit('receive', doc)">{{ t('kc.b.o.receive') }}</button>
        </template>
      </div>
    </div>
  </div>
</template>

<style scoped>
.stack { display: grid; gap: 10px; }
.grid3 { display: grid; grid-template-columns: 1.4fr 1fr 1.4fr; gap: 0 12px; }
.oline { display: grid; grid-template-columns: minmax(0, 2fr) 80px 90px 90px auto; gap: 6px; align-items: center; }
.sendbox { border: 1px solid var(--line); border-radius: 10px; padding: 10px 12px; display: grid; gap: 8px; background: #fbfdf9; }
.sendbox .lang { gap: 6px; align-items: center; }
.text { margin: 0; white-space: pre-wrap; font: inherit; background: #eaf7ea; border-radius: 10px; padding: 10px 12px; }
.text.stale { opacity: .45; }
.warnline { color: #9a5b00; margin: 4px 0 0; }
.sendbox p { margin: 0; }
.sheet.wide { max-width: 760px; }
.hd { gap: 8px; align-items: center; }
.keep { gap: 6px; align-items: center; }
@media (max-width: 640px) {
  .grid3 { grid-template-columns: 1fr; }
  .oline { grid-template-columns: 1fr 1fr 1fr; border-bottom: 1px dashed var(--line); padding-bottom: 8px; }
  .oline .it { grid-column: 1 / -1; }
}
.oqr { gap: 10px; align-items: flex-start; margin-top: 6px; }
.oqr img { flex: none; border: 1px solid var(--line); border-radius: 6px; }
</style>

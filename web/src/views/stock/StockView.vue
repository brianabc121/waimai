<script setup lang="ts">
// The store's stock (docs/INVENTORY_DESIGN.md §5, first batch): the
// overview with what sold out by itself, goods in, the moves and the
// settings. Amounts show only to who may see costs (inventory.cost).
import { computed, onMounted, ref, watch } from 'vue'
import { latest } from '../../retry'
import TplOffer from './TplOffer.vue'
import { useRoute, useRouter } from 'vue-router'
import { del, get, post, put } from '../../api'
import { money, t, toMinor, whenText } from '../../i18n'
import { can, currentRole, session } from '../../session'
import { bookText, finePrice, haveOf, MOVE_KINDS, qtyNum, qtyText, stockError, toMilli, type CountPerson, type CountSheet, type InventorySettings, type StockABCRow,
  type StockCount, type StockCountBrief, type StockDoc, type StockItem, type StockMove, type StockOpening, type StockOverview, type StockBatch, type Waste, unitLabel } from '../../stock'
import { reasonText, REJECT_CODES } from '../../stockReceive'
import { daysSince } from '../../stockCountLive'
import { GOODS_OFF_MAX } from '../../stockGoodsOff'
import type { TransferPrefill } from '../../stockTransfer'
import { batchFree, daysText, writeOff, type WastePrefill } from '../../stockExpiry'
import '../../officeStrings'
import '../../stockForce'
import '../../stockTools'
import { lazyPart } from '../../lazyPart'

// a tab, or a dialog, comes down when it is opened (docs/MERCHANT_PERF_DESIGN.md SD5)
const ReceiptsPanel = lazyPart(() => import('./ReceiptsPanel.vue'), 'tab')
const WastePanel = lazyPart(() => import('./WastePanel.vue'), 'tab')
const BuyPanel = lazyPart(() => import('./BuyPanel.vue'), 'tab')
const ReportPanel = lazyPart(() => import('./ReportPanel.vue'), 'tab')
const MakePanel = lazyPart(() => import('./MakePanel.vue'), 'tab')
const TransferPanel = lazyPart(() => import('./TransferPanel.vue'), 'tab')
const TemplatesPanel = lazyPart(() => import('./TemplatesPanel.vue'), 'tab')
const StockOffSale = lazyPart(() => import('./StockOffSale.vue'), 'tab')
const StockItemForm = lazyPart(() => import('./StockItemForm.vue'))
const StockSellSheet = lazyPart(() => import('./StockSellSheet.vue'))
const ReceiveForm = lazyPart(() => import('./ReceiveForm.vue'))
const OpeningSheet = lazyPart(() => import('./OpeningSheet.vue'))
const RecipeSheet = lazyPart(() => import('./RecipeSheet.vue'))
const CountRun = lazyPart(() => import('./CountRun.vue'))
const CountReview = lazyPart(() => import('./CountReview.vue'))
const CountSheetForm = lazyPart(() => import('./CountSheetForm.vue'))
const WasteForm = lazyPart(() => import('./WasteForm.vue'))


const props = defineProps<{ tab?: 'home' | 'receive' | 'buy' | 'count' | 'waste' | 'make' | 'transfer' | 'templates' | 'moves' | 'report' | 'settings' | 'offsale' }>()
const bid = session.branchId!
const base = `/merchant/branches/${bid}`
const cur = currentRole()?.currency ?? 'PHP'
const route = useRoute()
const router = useRouter()
const tab = computed(() => props.tab ?? 'home')
const manage = computed(() => can('inventory.manage'))
// 进货 (§9) for who may buy, or decide the staff's asks to send back
// 调拨 (§12) once the merchant has another store
const TABS = computed(() => ['home', 'receive', ...(can('inventory.purchase') || can('inventory.return_confirm') ? ['buy'] : []), 'count', 'waste', 'make',
  ...(ov.value?.stores ? ['transfer'] : []), ...(manage.value && ov.value?.settings.enabled ? ['templates'] : []), 'moves', ...(manage.value ? ['report'] : []), 'settings'])
// transfers to take in
const transferN = computed(() => (ov.value?.counts.transfer_in ?? 0) + (ov.value?.counts.transfer_short ?? 0))
const go = (x: string) => router.push(x === 'home' ? '/merchant/stock' : '/merchant/stock/' + x)
const tpanel = ref<InstanceType<typeof TemplatesPanel> | null>(null)

const ov = ref<StockOverview | null>(null)
const error = ref('')
const notice = ref('')
async function load() {
  try { ov.value = await get<StockOverview>(`${base}/stock`); error.value = '' } catch (e) { error.value = stockError(e) }
}
onMounted(load)
// the moves (tab 库存流水): declared before the watch below opens the tab
const moves = ref<StockMove[]>([])
const kind = ref('')
const mvItem = ref(Number(route.query.item) || 0)
const more = ref(false)
const movesTurn = latest()
watch(tab, async () => {
  notice.value = ''
  if (tab.value === 'moves') void loadMoves(true)
  if (tab.value === 'count') await loadCounts()
  // from a checklist item (§27.7): count this sheet, or take goods in
  const sheet = Number(route.query.sheet) || 0
  if (tab.value === 'count' && sheet) {
    const s = sheets.value.find(x => x.id === sheet)
    if (s) { if (s.open) running.value = s.open.id; else await startCount(s) }
  }
  if (sheet) void router.replace({ query: {} })
}, { immediate: true })

// ---- overview ----
// a reminder opens the list filtered (?filter=low)
const FILTERS = ['all', 'low', 'out', 'negative', 'stale'] as const
// 上次盘点 (27.18): not counted in so many days (or never)
const STALE_DAYS = 30
const lastDays = (x: StockItem) => daysSince(x.level?.last_counted)
const stale = (x: StockItem) => !!x.level && x.level.status !== 'made' && !x.level.unused && (lastDays(x) ?? Infinity) > STALE_DAYS
const lastText = (x: StockItem) => {
  if (!x.level || x.level.status === 'made') return '—'
  const d = lastDays(x)
  return d == null ? t('kc.lv.never') : d <= 0 ? t('kc.lv.today') : t('kc.lv.days_ago', { n: d })
}
const filter = ref<(typeof FILTERS)[number]>(FILTERS.find(x => x === route.query.filter) ?? 'all')
// a reminder pressed while this page is open goes to it by the router: the
// same page with another ?filter= (review d70f746 X1-1)
watch(() => route.query.filter, f => { const x = FILTERS.find(k => k === f); if (x) filter.value = x })
const cat = ref(0)
const q = ref('')
const items = computed(() => (ov.value?.items ?? []).filter(x => {
  // on a blind count now: no book to filter by (27.17)
  const s = x.counting ? 'counting' : x.level?.status ?? 'out'
  if (filter.value === 'low' && s !== 'low') return false
  if (filter.value === 'out' && s !== 'out') return false
  if (filter.value === 'negative' && s !== 'negative') return false
  if (filter.value === 'stale' && !stale(x)) return false
  if (cat.value && x.category_id !== cat.value) return false
  const w = q.value.trim().toLowerCase()
  // by its name, its own code or the initials of its pinyin (芋圆粉 yyf)
  return !w || x.name.toLowerCase().includes(w) || (x.code ?? '').toLowerCase().includes(w) || (x.py ?? '').startsWith(w)
}))
const catName = (id: number | null) => ov.value?.categories.find(c => c.id === id)?.name ?? ''
const pill = (s?: string) => s === 'negative' || s === 'out' ? 'bad' : s === 'low' ? 'warn' : 'ok'
const editing = ref<StockItem | null>(null)
const creating = ref(false)
function edit(x: StockItem | null) { editing.value = x; creating.value = !x; notice.value = '' }
async function saved() { editing.value = null; creating.value = false; notice.value = t('kc.it.saved'); await load() }
// 还没商品在扣 (§27.19): a 成品 no good of the store takes, or a good's own
// count it went off; a 成品 is hung on a good from here (挂到商品)
const idle = (x: StockItem) => !x.used && (!!x.for_item || x.class === 'product')
const selling = ref<StockItem | null>(null)
async function sold() { selling.value = null; notice.value = t('kc.sl.done'); await load() }
// 下架用到它们的商品 (27.21): tick stock items (kept across filters and
// searches), then a page lists the goods using them to take off sale
const canOff = computed(() => can('menu.edit'))
const picked = ref<Set<number>>(new Set())
const allPicked = computed(() => items.value.length > 0 && items.value.every(x => picked.value.has(x.id)))
function pick(id: number) { const s = new Set(picked.value); s.has(id) ? s.delete(id) : s.add(id); picked.value = s }
function pickAll() {
  const s = new Set(picked.value)
  if (allPicked.value) items.value.forEach(x => s.delete(x.id)); else items.value.forEach(x => s.add(x.id))
  picked.value = s
}
function goodsOff() {
  if (picked.value.size > GOODS_OFF_MAX) { error.value = t('kc.gx.max', { n: GOODS_OFF_MAX }); return }
  error.value = ''
  void router.push({ path: '/merchant/stock/offsale', query: { ids: [...picked.value].join(',') } })
}
const offIds = computed(() => String(route.query.ids ?? '').split(',').map(Number).filter(n => n > 0))

async function enable(on: boolean) {
  if (!ov.value) return
  try {
    await put(`${base}/stock/settings`, { ...ov.value.settings, enabled: on })
    notice.value = on ? t('kc.on.done') : t('kc.set.saved')
    await load()
  } catch (e) { error.value = stockError(e) }
}

// ---- goods in (ReceiptsPanel, docs/INVENTORY_FORM_DESIGN.md §7) ----
const receiving = ref(false)
const rpanel = ref<InstanceType<typeof ReceiptsPanel> | null>(null)
const loadDocs = () => rpanel.value?.load()

// ---- Excel 期初 (§5.6): one opening document, undone as a whole within 7 days ----
const opening = ref(false)
async function opened(o: StockOpening) {
  opening.value = false
  notice.value = o.doc ? t('kc.op.done', { no: o.doc.no }) : t('kc.op.done_none')
  await Promise.all([load(), loadDocs()])
}
// ---- 配方 Excel (§6, fifth batch): recipes out to a sheet and back ----
const recipes = ref(false)
function recipesTaken(n: number) {
  recipes.value = false
  notice.value = t('kc.rs.done', { n })
  load()
}
async function received(d: StockDoc) {
  const fixed = fixing.value
  receiving.value = false; receiveOrder.value = null; fixing.value = null
  notice.value = fixed ? t('kc.b.r.fixed', { no: fixed.no, new: d.no }) : t('kc.rc.posted', { no: d.no })
  await Promise.all([loadDocs(), load(), bpanel.value?.load()])
}

// ---- buying (§9): orders waiting for goods, receipts against them, corrections ----
const receiveOrder = ref<StockDoc | null>(null)
const fixing = ref<StockDoc | null>(null)
// one form at a time: on a slow line the page can still be pressed while the
// form is on its way down, and an order's 收货 and then a receipt's 更正 opened
// a correction of that receipt with the order's goods (review 1184f67 F05a-2)
function openReceive(order: StockDoc | null, fix: StockDoc | null = null) {
  receiveOrder.value = order; fixing.value = fix; receiving.value = !order && !fix
  notice.value = ''
}
const bpanel = ref<InstanceType<typeof BuyPanel> | null>(null)
// ---- counts (§10): the sheets, the counts, counting and checking ----
const sheets = ref<CountSheet[]>([])
const people = ref<CountPerson[]>([])
const counts = ref<StockCountBrief[]>([])
const abc = ref<StockABCRow[]>([])
const sheetEdit = ref<CountSheet | null>(null)
const sheetNew = ref(false)
const running = ref(0)
const reviewing = ref(0)
async function loadCounts() {
  try {
    const [s, c] = await Promise.all([get<{ sheets: CountSheet[]; people?: CountPerson[] }>(`${base}/stock/count-sheets`),
      get<{ counts: StockCountBrief[] }>(`${base}/stock/counts`)])
    sheets.value = s.sheets; people.value = s.people ?? []; counts.value = c.counts
    if (manage.value && !abc.value.length) abc.value = (await get<{ items: StockABCRow[] }>(`${base}/stock/abc`)).items
  } catch (e) { error.value = stockError(e) }
}
const whoText = (s: CountSheet) => s.user_ids.length
  ? s.user_ids.map(id => people.value.find(p => p.id === id)?.name).filter(Boolean).join('、') : t('kc.ct.who_all')
function editSheet(s: CountSheet | null) { sheetEdit.value = s; sheetNew.value = !s; notice.value = '' }
async function sheetSaved() { sheetEdit.value = null; sheetNew.value = false; notice.value = t('kc.ct.saved'); await loadCounts() }
async function archiveSheet(s: CountSheet) {
  if (!confirm(t('kc.ct.archive_confirm', { name: s.name }))) return
  try { await del(`${base}/stock/count-sheets/${s.id}`); await loadCounts() } catch (e) { error.value = stockError(e) }
}
async function startCount(s: CountSheet) {
  notice.value = ''; error.value = ''
  try { running.value = (await post<StockCount>(`${base}/stock/counts`, { sheet_id: s.id })).id } catch (e) { error.value = stockError(e) }
}
function openCount(b: StockCountBrief) {
  notice.value = ''
  if (b.status === 'counting') running.value = b.id
  else reviewing.value = b.id
}
async function countDone(v: StockCount, msg?: string) {
  running.value = 0; reviewing.value = 0
  notice.value = msg ?? (v.status === 'posted' ? t('kc.ct.r.taken', { no: v.no }) : v.status === 'voided' ? t('kc.ct.r.dropped', { no: v.no })
    : t('kc.ct.r.handed', { no: v.no }))
  await Promise.all([loadCounts(), load()])
}
const countPill = (s: string) => s === 'submitted' ? 'warn' : s === 'posted' ? 'ok' : s === 'voided' ? 'bad' : 'info'

// ---- waste (§11) ----
const wasting = ref(false)
// 临期和过期 (§13): a batch (or all expired ones) written off in one tap
const wprefill = ref<WastePrefill | null>(null)
// expired, and not all of it on a write-off that waits for a manager already
const expired = computed(() => (ov.value?.expiring ?? []).filter(b => b.days < 0 && batchFree(b) > 0))
// all the expired ones: writeOff leaves out what waits already and the form says how many (review d70f746 F05a-13)
const writeOffExpired = () => writeOffBatches((ov.value?.expiring ?? []).filter(b => b.days < 0))
function writeOffBatches(bs: StockBatch[]) { wprefill.value = writeOff(bs); wasting.value = true; notice.value = '' }
const wpanel = ref<InstanceType<typeof WastePanel> | null>(null)
async function wasted(w: Waste) {
  wasting.value = false; wprefill.value = null
  notice.value = t(w.status === 'waiting' ? 'kc.ws.waiting_sent' : w.status === 'voided' ? 'kc.ws.undone' : 'kc.ws.posted', { no: w.no })
  wpanel.value?.quiet()
  await Promise.all([load(), wpanel.value?.load()])
}

// ---- from a checklist item (§27.7; docs/INVENTORY_FORM_DESIGN.md §13.6):
// ?new=<kind> opens a new document, ?tpl= filled from that template, ?mark=
// the item (a write-off's 今天没有 ticks it) ----
const asked = ref<{ tpl: number | null; mark: number | null }>({ tpl: null, mark: null })
const tstart = ref<TransferPrefill | null>(null)
watch([tab, () => route.query.new], () => {
  const what = String(route.query.new ?? '')
  if (!what) return
  asked.value = { tpl: Number(route.query.tpl) || null, mark: Number(route.query.mark) || null }
  if (tab.value === 'receive') openReceive(null)
  if (tab.value === 'waste') { wprefill.value = null; wasting.value = true }
  if (tab.value === 'transfer') tstart.value = { lines: [], tpl: asked.value.tpl }
  void router.replace({ query: {} })
}, { immediate: true })
function noneToday() { wasting.value = false; asked.value = { tpl: null, mark: null }; notice.value = t('kc.tp.none_done') }

// ---- moves ----
async function loadMoves(fresh: boolean) {
  const before = fresh ? 0 : moves.value[moves.value.length - 1]?.id ?? 0
  const mine = movesTurn.next()
  try {
    const r = await get<{ moves: StockMove[] }>(`${base}/stock/moves?kind=${kind.value}&item=${mvItem.value}&before=${before}&limit=100`)
    // a filter changed while this was out: its answer is dropped (F05b-15)
    if (!mine()) return
    moves.value = fresh ? r.moves : [...moves.value, ...r.moves]
    more.value = r.moves.length === 100
  } catch (e) { error.value = stockError(e) }
}
watch([kind, mvItem], () => void loadMoves(true))
// an opening document's lines are goods in, its undoing an adjustment (§5.6)
const moveKind = (m: StockMove) => !m.doc_no?.startsWith('QC') ? m.kind : m.kind === 'receive' ? 'opening' : m.kind === 'adjust' ? 'undone' : m.kind
const signed = (m: StockMove) => (m.qty > 0 ? '+' : '') + qtyText(m.qty, m.unit)
function movesOf(x: StockItem) { mvItem.value = x.id; void router.push('/merchant/stock/moves') }

// ---- settings ----
const set = ref<InventorySettings>({ enabled: false, left_hint: 5, takeout_extras: [] })
// a count's line past this is red (§10): its worth in the store's money, its share in %
const countAmount = ref('')
// a write-off over this waits for a manager (§11), in the store's money
const wasteApprove = ref('')
// a price this % above the last is marked (§9.3)
const priceAlert = ref<number>(10)
// what every takeout order takes once (a bag, a set of cutlery), §5.4
const extras = ref<{ stock_item_id: number; qty: string }[]>([])
// the reasons to refuse goods (docs/INVENTORY_FORM_DESIGN.md §5): one a line, the system's said in the person's language
const rejects = ref('')
const rejectsText = (rs: string[]) => rs.map(reasonText).join('\n')
const rejectsOf = (text: string) => text.split('\n').map(x => x.trim()).filter(Boolean)
  .map(x => REJECT_CODES.find(c => reasonText(c) === x) ?? x)
// the boxes follow the settings only when those changed: a reload for
// something else (a category added) keeps what is typed and not saved yet
// (review 5b80f72 F05b-14)
let settingsWas = ''
watch(() => ov.value?.settings, s => {
  if (!s) return
  const k = JSON.stringify(s)
  if (k === settingsWas) return
  settingsWas = k
  set.value = { ...s }
  countAmount.value = s.count_amount != null ? String(s.count_amount / 100) : ''
  wasteApprove.value = s.waste_approve != null ? String(s.waste_approve / 100) : ''
  priceAlert.value = s.price_alert ?? 10
  rejects.value = rejectsText(s.reject_reasons?.length ? s.reject_reasons : REJECT_CODES)
  extras.value = (s.takeout_extras ?? []).map(x => ({ stock_item_id: x.stock_item_id, qty: qtyNum(x.qty) }))
}, { immediate: true })
const extraPicks = computed(() => (ov.value?.items ?? []).filter(x => !x.for_item))
const unitOf = (id: number) => unitLabel(ov.value?.items.find(x => x.id === id)?.unit)
async function saveSettings() {
  const body = { ...set.value, takeout_extras: extras.value.filter(x => x.stock_item_id && Number(x.qty) > 0)
    .map(x => ({ stock_item_id: x.stock_item_id, qty: toMilli(x.qty) })), count_amount: toMinor(countAmount.value),
    waste_approve: toMinor(wasteApprove.value), price_alert: Number(priceAlert.value) || 0,
    reject_reasons: rejectsOf(rejects.value) }
  try { await put(`${base}/stock/settings`, body); notice.value = t('kc.set.saved'); await load() } catch (e) { error.value = stockError(e) }
}
const newCat = ref('')
const newPlace = ref('')
async function addNamed(kind: 'categories' | 'places', name: string) {
  if (!name.trim()) return
  try { await post(`${base}/stock/${kind}`, { name: name.trim() }); newCat.value = ''; newPlace.value = ''; await load() } catch (e) { error.value = stockError(e) }
}
async function rename(kind: 'categories' | 'places', id: number, old: string) {
  const name = prompt(t('kc.it.name'), old)
  if (!name?.trim() || name.trim() === old) return
  try { await put(`${base}/stock/${kind}/${id}`, { name: name.trim() }); await load() } catch (e) { error.value = stockError(e) }
}
async function drop(kind: 'categories' | 'places', id: number) {
  try { await del(`${base}/stock/${kind}/${id}`); await load() } catch (e) { error.value = stockError(e) }
}
</script>

<template>
  <div class="ox warm">
    <div class="page ox-page stockpage" data-testid="stock-page" :data-tab="tab">
      <div class="ox-head">
        <div><h1>{{ t('kc.n.' + tab) }}</h1><p class="ox-sub">{{ tab === 'offsale' ? t('kc.gx.sub') : tab === 'buy' ? t('kc.b.sub') : tab === 'report' ? t('kc.rp.sub') : tab === 'make' ? t('kc.mk.sub') : tab === 'transfer' ? t('kc.tf.sub') : tab === 'templates' ? t('kc.tp.sub') : t('kc.sub') }}</p></div>
        <div class="ox-acts">
          <button data-help="stock-receive" v-if="tab === 'receive' || tab === 'home' || tab === 'buy'" class="btn" :class="{ primary: tab === 'receive' }" data-testid="stock-receive" @click="openReceive(null); asked.tpl = null">＋ {{ t('kc.rc.new') }}</button>
          <button data-help="stock-opening" v-if="manage && ov?.settings.enabled && (tab === 'home' || tab === 'receive')" class="btn" data-testid="stock-opening" @click="opening = true">{{ t('kc.op.btn') }}</button>
          <button data-help="stock-recipes" v-if="manage && ov?.settings.enabled && tab === 'home'" class="btn" data-testid="stock-recipes" @click="recipes = true; notice = ''">{{ t('kc.rs.btn') }}</button>
          <button data-help="stock-new" v-if="manage && tab === 'home'" class="btn primary" data-testid="stock-new" @click="edit(null)">＋ {{ t('kc.new') }}</button>
          <button data-help="stock-waste-new" v-if="tab === 'waste' && ov?.settings.enabled" class="btn primary" data-testid="stock-waste-new" @click="wasting = true; asked = { tpl: null, mark: null }; notice = ''">＋ {{ t('kc.ws.new') }}</button>
          <button v-if="tab === 'templates' && ov?.settings.enabled && manage" class="btn primary" :disabled="!tpanel" data-testid="tpl-new" @click="tpanel?.create()">＋ {{ t('kc.tp.new') }}</button>
        </div>
      </div>
      <nav class="ox-tabs">
        <button v-for="x in TABS" :key="x" :class="{ on: tab === x }" :data-tab="x" @click="go(x)">{{ t('kc.n.' + x) }}<span
          v-if="x === 'transfer' && transferN" class="tabn" data-testid="stock-transfer-n">{{ transferN }}</span></button>
      </nav>
      <div v-if="error" class="banner bad" data-testid="stock-error">{{ error }}</div>
      <div v-if="notice" class="banner ok" data-testid="stock-notice">{{ notice }}</div>
      <TplOffer />

      <div v-if="ov && !ov.settings.enabled && tab !== 'settings' && tab !== 'offsale'" class="ox-panel offbox" data-testid="stock-off">
        <b>{{ t('kc.off.title') }}</b><p class="small muted">{{ t('kc.off.body') }}</p>
        <button data-help="stock-enable" v-if="manage" class="btn primary small" data-testid="stock-enable" @click="enable(true)">{{ t('kc.off.go') }}</button>
        <span v-else class="small muted">{{ t('kc.off.ask') }}</span>
      </div>

      <!-- overview -->
      <template v-if="tab === 'home' && ov">
        <div class="ox-stats" data-testid="stock-stats">
          <div class="ox-stat"><span class="l">{{ t('kc.st.items') }}</span><b class="v">{{ ov.items.length }}</b></div>
          <div class="ox-stat"><span class="l">{{ t('kc.st.low') }}</span><b class="v" :class="{ red: ov.counts.low }" data-testid="stock-low">{{ ov.counts.low }}</b></div>
          <div class="ox-stat"><span class="l">{{ t('kc.st.out') }}</span><b class="v" :class="{ red: ov.counts.out }" data-testid="stock-out">{{ ov.counts.out }}</b></div>
          <div class="ox-stat"><span class="l">{{ t('kc.st.negative') }}</span><b class="v" :class="{ red: ov.counts.negative }">{{ ov.counts.negative }}</b></div>
          <div v-if="ov.counts.near || ov.counts.expired" class="ox-stat"><span class="l">{{ t('kc.st.near') }}</span><b class="v" :class="{ red: ov.counts.near }" data-testid="stock-near">{{ ov.counts.near ?? 0 }}</b></div>
          <div v-if="ov.counts.near || ov.counts.expired" class="ox-stat"><span class="l">{{ t('kc.st.expired') }}</span><b class="v" :class="{ red: ov.counts.expired }" data-testid="stock-expired">{{ ov.counts.expired ?? 0 }}</b></div>
          <div v-if="ov.amount != null" class="ox-stat"><span class="l">{{ t('kc.st.worth') }}</span><b class="v" data-testid="stock-worth">{{ money(ov.amount, cur) }}</b></div>
        </div>
        <div v-if="ov.counts.transfer_in" class="ox-panel transferbox row between" data-testid="stock-transfer-due">
          <span>{{ t('kc.tf.to_take', { n: ov.counts.transfer_in }) }}</span>
          <button class="btn small primary" @click="go('transfer')">{{ t('kc.n.transfer') }}</button>
        </div>
        <div v-if="ov.counts.transfer_short" class="ox-panel transferbox row between" data-testid="stock-transfer-short">
          <span>{{ t('kc.tf.ls.wait', { n: ov.counts.transfer_short }) }}</span>
          <button class="btn small primary" @click="go('transfer')">{{ t('kc.n.transfer') }}</button>
        </div>
        <section v-if="ov.sold_out.length" class="ox-panel soldout" data-testid="stock-soldout">
          <div class="ox-panel-h"><h2>{{ t('kc.so.title') }} <span class="n">{{ ov.sold_out.length }}</span></h2></div>
          <ul>
            <li v-for="s in ov.sold_out" :key="s.item_id" :data-item="s.item_id">
              <b>{{ s.name }}</b>
              <span v-if="s.why" class="muted"> · {{ t('kc.so.why', { why: s.why }) }}</span>
              <span v-if="s.options?.length" class="muted"> · {{ t('kc.so.opts', { names: s.options.join('、') }) }}</span>
            </li>
          </ul>
          <p v-if="ov.platforms.length" class="small warnline" data-testid="stock-platforms">{{ t('kc.so.platforms', { names: ov.platforms.join('、') }) }}</p>
        </section>
        <section v-if="ov.expiring?.length" class="ox-panel expiring" data-testid="stock-expiring">
          <div class="ox-panel-h"><h2>{{ t('kc.ex.title') }} <span class="n">{{ ov.expiring.length }}</span></h2>
            <button v-if="expired.length > 1" class="btn small" data-testid="stock-expired-all" @click="writeOffExpired">{{ t('kc.ex.write_off_all') }}</button></div>
          <div v-for="b in ov.expiring" :key="b.id" class="row between oprow" :data-stock="b.name" :data-batch="b.id" :data-status="b.status">
            <span><b>{{ b.name }}</b> {{ qtyText(b.left, b.unit) }}
              <span class="small muted"> · {{ t('kc.ex.expires') }} {{ b.expires_on }}<span v-if="b.doc_no"> · {{ t('kc.ex.from', { no: b.doc_no }) }}</span></span>
              <span class="ox-pill" :class="b.days < 0 ? 'bad' : 'warn'"> {{ daysText(b) }}</span>
              <span v-if="b.waiting" class="ox-pill" data-testid="stock-batch-waiting"> {{ batchFree(b) > 0 ? t('kc.ex.waiting', { qty: qtyText(b.waiting, b.unit) }) : t('kc.ex.waiting_all') }}</span></span>
            <button v-if="batchFree(b) > 0" class="btn small" :class="{ primary: b.days < 0 }" data-act="write-off" @click="writeOffBatches([b])">{{ t('kc.ex.write_off') }}</button>
          </div>
        </section>
        <div class="ox-tools">
          <div class="ox-chips">
            <button v-for="f in FILTERS" :key="f" :class="{ on: filter === f }" :data-filter="f" @click="filter = f">
              {{ f === 'all' ? t('kc.f.all') : f === 'stale' ? t('kc.lv.stale', { n: STALE_DAYS }) : t('kc.status.' + f) }}</button>
          </div>
          <select v-if="ov.categories.length" v-model="cat"><option :value="0">{{ t('kc.f.cat_all') }}</option>
            <option v-for="c in ov.categories" :key="c.id" :value="c.id">{{ c.name }}</option></select>
          <label class="ox-search"><input v-model="q" type="search" :placeholder="t('kc.search')" data-testid="stock-search" /></label>
        </div>
        <div v-if="picked.size" class="ox-panel pickbar row" data-testid="stock-picked">
          <b>{{ t('kc.gx.pick_n', { n: picked.size }) }}</b>
          <button class="btn small primary" data-testid="stock-goods-off" @click="goodsOff">{{ t('kc.gx.go') }}</button>
          <span class="grow"></span>
          <button class="btn small link" data-testid="stock-pick-clear" @click="picked = new Set()">{{ t('cancel') }}</button>
        </div>
        <div class="ox-scroll">
          <table class="data" data-testid="stock-items">
            <thead><tr><th v-if="canOff" class="pickcol"><input type="checkbox" :checked="allPicked" :aria-label="t('kc.gx.pick_all')"
              :title="t('kc.gx.pick_all')" data-testid="stock-pick-all" @change="pickAll" /></th><th>{{ t('kc.col.name') }}</th><th>{{ t('kc.col.class') }}</th><th class="right">{{ t('kc.col.book') }}</th>
              <th>{{ t('kc.lv.last') }}</th>
              <th v-if="ov.can_cost" class="right">{{ t('kc.col.avg') }}</th><th v-if="ov.can_cost" class="right">{{ t('kc.col.amount') }}</th>
              <th>{{ t('kc.col.stop') }}</th><th></th></tr></thead>
            <tbody>
              <tr v-for="x in items" :key="x.id" :data-stock="x.name" :data-status="x.counting ? 'counting' : x.level?.status">
                <td v-if="canOff" class="pickcol"><input type="checkbox" :checked="picked.has(x.id)" :aria-label="x.name" data-act="pick"
                  @change="pick(x.id)" /></td>
                <td><span v-if="x.code" class="ox-code" data-testid="stock-code">{{ x.code }}</span> <b>{{ x.name }}</b>
                  <div class="small muted"><span v-if="catName(x.category_id)">{{ catName(x.category_id) }} · </span>
                    <span v-if="idle(x)" class="idle" data-testid="stock-idle">{{ t(x.for_item ? 'kc.sl.off' : 'kc.sl.idle') }}<button v-if="manage && !x.for_item"
                      type="button" class="btn small link" data-act="sell" @click="selling = x">{{ t('kc.sl.link') }}</button></span>
                    <span v-else-if="x.for_item">{{ t('kc.for_item') }}</span><span v-else-if="x.used">{{ t('kc.used', { n: x.used }) }}</span></div></td>
                <td :data-label="t('kc.col.class')">{{ t('kc.class.' + x.class) }}</td>
                <td class="right" :data-label="t('kc.col.book')"><span v-if="x.level?.status === 'made'" class="small muted" data-testid="stock-book">{{ t('kc.status.made') }}</span>
                  <span v-else-if="x.counting" class="ox-pill info" data-testid="stock-book">🙈 {{ t('kc.ct.status.counting') }}</span>
                  <span v-else class="ox-pill" :class="pill(x.level?.status)" data-testid="stock-book">{{ bookText(x, x.level?.qty ?? 0) }}</span>
                  <div v-if="x.level?.held" class="small held" data-testid="stock-held">{{ t('kc.held', { n: qtyText(x.level.held, x.unit), m: qtyText(haveOf(x.level), x.unit) }) }}</div>
                  <div v-if="x.level?.pending" class="small muted">{{ t('kc.pending', { n: qtyText(x.level.pending, x.unit) }) }}</div></td>
                <td :data-label="t('kc.lv.last')" data-testid="stock-last" :class="{ stale: stale(x) }">{{ lastText(x) }}</td>
                <td v-if="ov.can_cost" class="right" :data-label="t('kc.col.avg')"><template v-if="x.level?.avg_price || x.level?.last_price">{{ finePrice(x.level?.avg_price || x.level?.last_price, cur) }}<span class="muted"> / {{ unitLabel(x.unit) }}</span></template><span v-else class="muted">—</span></td>
                <td v-if="ov.can_cost" class="right ox-money" :data-label="t('kc.col.amount')">{{ x.level?.amount != null ? money(x.level.amount, cur) : '—' }}</td>
                <td :data-label="t('kc.col.stop')">{{ x.level?.stop ? '✓' : '' }}</td>
                <td class="right nowrap">
                  <button class="btn small link" data-act="moves" @click="movesOf(x)">{{ t('kc.n.moves') }}</button>
                  <button data-help="stock-edit" v-if="manage" class="btn small" data-act="edit" @click="edit(x)">{{ t('edit') }}</button></td>
              </tr>
              <tr v-if="!items.length"><td :colspan="canOff ? 9 : 8" class="ox-empty">{{ ov.items.length ? t('kc.none_match') : t('kc.empty') }}</td></tr>
            </tbody>
          </table>
        </div>
      </template>

      <!-- 下架用到它们的商品 (27.21) -->
      <StockOffSale v-else-if="tab === 'offsale'" :key="offIds.join(',')" :base="base" :ids="offIds" @back="go('home')" />

      <!-- goods in -->
      <ReceiptsPanel v-else-if="tab === 'receive' && ov" ref="rpanel" :base="base" :cur="cur" :overview="ov" :manage="manage"
        @receive="d => openReceive(d)" @fix="d => openReceive(null, d)" @changed="load" />

      <!-- counts -->
      <template v-else-if="tab === 'count' && ov?.settings.enabled">
        <section class="ox-panel stack" data-testid="count-sheets">
          <div class="ox-panel-h row between"><div><h2>{{ t('kc.ct.sheets') }}</h2><p class="small muted">{{ t('kc.ct.sheets_hint') }}</p></div>
            <button data-help="count-new" v-if="manage" class="btn primary small" data-testid="count-sheet-new" @click="editSheet(null)">＋ {{ t('kc.ct.new_sheet') }}</button></div>
          <div v-for="s in sheets" :key="s.id" class="row between srow" :data-sheet="s.name">
            <div class="grow"><b>{{ s.name }}</b>
              <div class="small muted">{{ s.full ? t('kc.ct.full') + ' · ' : '' }}{{ t('kc.ct.items_n', { n: s.items }) }} · {{ s.blind ? t('kc.ct.blind') : t('kc.ct.not_blind') }}
                <span v-if="s.auto_post"> · {{ t('kc.ct.auto') }}</span>
                <span v-if="s.rotate_days" data-testid="count-sheet-rotating"> · {{ t('kc.lv.rotate', { d: s.rotate_days, n: s.per_day ?? s.items }) }}</span> · {{ whoText(s) }} ·
                {{ s.last_done ? t('kc.ct.last', { when: whenText(s.last_done) }) : t('kc.ct.never') }}</div></div>
            <span class="row acts">
              <button v-if="s.open?.status === 'submitted'" class="btn small" :class="{ primary: manage }" data-act="check" @click="openCount(s.open)">
                {{ manage ? t('kc.ct.check') : t('kc.ct.status.submitted') }}</button>
              <button v-else-if="s.open" class="btn small primary" data-act="continue" @click="running = s.open.id">{{ t('kc.ct.continue') }}</button>
              <button v-else class="btn small primary" data-act="start" @click="startCount(s)">{{ t('kc.ct.start') }}</button>
              <button v-if="manage" class="btn small link" data-act="edit" @click="editSheet(s)">{{ t('edit') }}</button>
              <button v-if="manage" class="btn small link danger" data-act="archive" @click="archiveSheet(s)">{{ t('kc.it.archive') }}</button>
            </span>
          </div>
          <div v-if="!sheets.length" class="ox-empty">{{ t('kc.ct.none_sheets') }}</div>
        </section>
        <div class="ox-panel-h"><h2>{{ t('kc.ct.counts') }}</h2></div>
        <div class="ox-scroll">
          <table class="data" data-testid="count-list">
            <thead><tr><th>{{ t('kc.col.ref') }}</th><th>{{ t('kc.ct.col.status') }}</th><th>{{ t('kc.col.time') }}</th><th>{{ t('kc.ct.col.counted') }}</th>
              <th>{{ t('kc.ct.col.over') }}</th><th v-if="ov.can_cost" class="right">{{ t('kc.ct.col.result') }}</th><th>{{ t('kc.col.by') }}</th></tr></thead>
            <tbody>
              <tr v-for="b in counts" :key="b.id" class="click" :data-doc="b.no" :data-status="b.status" @click="openCount(b)">
                <td><span class="ox-code">{{ b.no }}</span> {{ b.name }}</td>
                <td :data-label="t('kc.ct.col.status')"><span class="ox-pill" :class="countPill(b.status)">{{ t('kc.ct.status.' + b.status) }}</span></td>
                <td :data-label="t('kc.col.time')">{{ whenText(b.posted_at ?? b.submitted_at ?? b.created_at) }}</td>
                <td :data-label="t('kc.ct.col.counted')">{{ b.counted }} / {{ b.lines }}</td>
                <td :data-label="t('kc.ct.col.over')"><span v-if="b.over" class="ox-pill bad">{{ b.over }}</span></td>
                <td v-if="ov.can_cost" class="right ox-money" :data-label="t('kc.ct.col.result')">
                  <template v-if="b.loss != null">{{ money(b.loss, cur) }} / +{{ money(b.gain ?? 0, cur) }}</template></td>
                <td :data-label="t('kc.col.by')">{{ b.by }}</td>
              </tr>
              <tr v-if="!counts.length"><td colspan="7" class="ox-empty">{{ t('kc.ct.none') }}</td></tr>
            </tbody>
          </table>
        </div>
      </template>

      <!-- waste -->
      <WastePanel v-else-if="tab === 'waste' && ov?.settings.enabled" ref="wpanel" :base="base" :cur="cur" :manage="manage"
        :limit="ov.settings.waste_approve ?? null" @changed="notice = ''; load()" />

      <!-- buying -->
      <BuyPanel v-else-if="tab === 'buy' && ov?.settings.enabled" ref="bpanel" :base="base" :cur="cur" :overview="ov"
        @receive="d => openReceive(d)" @changed="load" />

      <!-- moves -->
      <ReportPanel v-else-if="tab === 'report' && ov?.settings.enabled" :base="base" :cur="cur" :overview="ov" />
      <MakePanel v-else-if="tab === 'make' && ov?.settings.enabled" :base="base" :cur="cur" :overview="ov" :manage="manage" @changed="load" />
      <TransferPanel v-else-if="tab === 'transfer' && ov?.settings.enabled" :base="base" :cur="cur" :overview="ov" :manage="manage" :start="tstart"
        @changed="load" @taken="tstart = null" />
      <TemplatesPanel v-else-if="tab === 'templates' && ov?.settings.enabled && manage" ref="tpanel" :base="base" :cur="cur" :overview="ov" @count="go('count')" />
      <template v-else-if="tab === 'moves'">
        <div class="ox-tools">
          <select v-model="kind" data-testid="moves-kind"><option value="">{{ t('kc.mv.all') }}</option>
            <option v-for="k in MOVE_KINDS" :key="k" :value="k">{{ t('kc.mv.' + k) }}</option></select>
          <select v-model="mvItem" data-testid="moves-item"><option :value="0">{{ t('kc.mv.item_all') }}</option>
            <option v-for="x in ov?.items ?? []" :key="x.id" :value="x.id">{{ x.name }}</option></select>
        </div>
        <div class="ox-scroll">
          <table class="data" data-testid="stock-moves">
            <thead><tr><th>{{ t('kc.col.time') }}</th><th>{{ t('kc.col.name') }}</th><th>{{ t('kc.col.kind') }}</th><th class="right">{{ t('kc.col.qty') }}</th>
              <th v-if="ov?.can_cost" class="right">{{ t('kc.col.amount') }}</th><th>{{ t('kc.col.ref') }}</th><th>{{ t('kc.col.by') }}</th></tr></thead>
            <tbody>
              <tr v-for="m in moves" :key="m.id" :data-kind="m.kind" :data-stock="m.name">
                <td class="nowrap">{{ whenText(m.at) }}</td>
                <td :data-label="t('kc.col.name')">{{ m.name }}</td>
                <td :data-label="t('kc.col.kind')">{{ t('kc.mv.' + moveKind(m)) }}</td>
                <td class="right" :class="{ neg: m.qty < 0 }" :data-label="t('kc.col.qty')" data-testid="move-qty">{{ m.kind === 'cost_adjust' ? '' : signed(m) }}</td>
                <td v-if="ov?.can_cost" class="right" :data-label="t('kc.col.amount')">{{ m.amount != null ? money(m.amount, cur) : '' }}</td>
                <td :data-label="t('kc.col.ref')"><span v-if="m.order_no" class="ox-code">{{ m.order_no }}</span><span v-else-if="m.doc_no" class="ox-code">{{ m.doc_no }}</span>
                  <span v-if="m.note === 'takeout'" class="small muted"> {{ t('kc.mv.takeout') }}</span>
                  <span v-else-if="m.note && !m.doc_no" class="small muted"> {{ m.note }}</span>
                  <span v-if="m.forced" class="tag forced" data-testid="move-forced">{{ t('kc.force.on') }}</span></td>
                <td :data-label="t('kc.col.by')">{{ m.by }}</td>
              </tr>
              <tr v-if="!moves.length"><td colspan="7" class="ox-empty">{{ t('kc.mv.none') }}</td></tr>
            </tbody>
          </table>
        </div>
        <button v-if="more" class="btn small" @click="loadMoves(false)">{{ t('kc.mv.more') }}</button>
      </template>

      <!-- settings -->
      <template v-else-if="tab === 'settings' && ov">
        <section class="ox-panel stack" data-testid="stock-settings">
          <label class="check"><input type="checkbox" v-model="set.enabled" :disabled="!manage" data-testid="stock-set-enabled" />{{ t('kc.set.enabled') }}</label>
          <p class="small muted">{{ t('kc.set.enabled_hint') }}</p>
          <label class="field"><span>{{ t('kc.set.hint') }}</span>
            <input v-model.number="set.left_hint" type="number" min="0" max="99" :disabled="!manage" data-testid="stock-set-hint" />
            <small class="muted">{{ t('kc.set.hint_n', { n: set.left_hint }) }}</small></label>
          <fieldset class="xbox" data-testid="stock-set-extras">
            <legend>{{ t('kc.set.extras') }}</legend>
            <small class="muted">{{ t('kc.set.extras_hint') }}</small>
            <div v-for="(x, i) in extras" :key="i" class="row xrow" data-testid="stock-extra">
              <select v-model="x.stock_item_id" class="grow" :disabled="!manage" data-testid="stock-extra-item">
                <option :value="0" disabled>{{ t('kc.it.pick') }}</option>
                <option v-for="o in extraPicks" :key="o.id" :value="o.id">{{ o.name }}</option></select>
              <input v-model="x.qty" type="number" min="0" step="any" :disabled="!manage" :aria-label="t('kc.rc.qty')" data-testid="stock-extra-qty" />
              <span>{{ unitOf(x.stock_item_id) }}</span>
              <button v-if="manage" type="button" class="btn small danger" :aria-label="t('delete')" @click="extras.splice(i, 1)">×</button>
            </div>
            <button v-if="manage && extras.length < 10" type="button" class="btn small" data-testid="stock-extra-add"
              @click="extras.push({ stock_item_id: 0, qty: '1' })">＋ {{ t('kc.set.extras_add') }}</button>
          </fieldset>
          <fieldset class="xbox" data-testid="stock-set-count">
            <legend>{{ t('kc.set.count') }}</legend>
            <div class="row xrow">
              <label class="field"><span>{{ t('kc.set.count_amount') }}</span>
                <input v-model="countAmount" type="number" min="0" step="any" :disabled="!manage" data-testid="stock-set-count-amount" /></label>
              <label class="field"><span>{{ t('kc.set.count_pct') }}</span>
                <input v-model.number="set.count_pct" type="number" min="0" max="100" :disabled="!manage" data-testid="stock-set-count-pct" /></label>
            </div>
            <small class="muted">{{ t('kc.set.count_hint') }}</small>
          </fieldset>
          <fieldset class="xbox" data-testid="stock-set-waste">
            <legend>{{ t('kc.set.waste') }}</legend>
            <label class="field"><span>{{ t('kc.set.waste_approve') }}</span>
              <input v-model="wasteApprove" type="number" min="0" step="any" :disabled="!manage" data-testid="stock-set-waste-approve" /></label>
            <small class="muted">{{ t('kc.set.waste_hint') }}</small>
          </fieldset>
          <fieldset class="xbox" data-testid="stock-set-price">
            <legend>{{ t('kc.set.price') }}</legend>
            <label class="field"><span>{{ t('kc.set.price_alert') }}</span>
              <input v-model.number="priceAlert" type="number" min="0" max="100" :disabled="!manage" data-testid="stock-set-price-alert" /></label>
            <small class="muted">{{ t('kc.set.price_hint') }}</small>
          </fieldset>
          <fieldset class="xbox" data-testid="stock-set-rejects">
            <legend>{{ t('kc.rv.reasons') }}</legend>
            <textarea v-model="rejects" rows="4" :disabled="!manage" data-testid="stock-set-rejects-text"></textarea>
            <div class="row between"><small class="muted">{{ t('kc.rv.reasons_hint') }}</small>
              <button v-if="manage" type="button" class="btn small link" @click="rejects = rejectsText(REJECT_CODES)">{{ t('kc.rv.reasons_reset') }}</button></div>
          </fieldset>
          <div v-if="manage"><button class="btn primary" data-testid="stock-set-save" @click="saveSettings">{{ t('save') }}</button></div>
        </section>
        <section class="ox-panel stack" data-testid="stock-cats">
          <div class="ox-panel-h"><h2>{{ t('kc.set.cats') }}</h2></div>
          <div v-for="c in ov.categories" :key="c.id" class="row between" :data-cat="c.name">
            <span>{{ c.name }} <span class="muted small">{{ c.count }}</span></span>
            <span v-if="manage"><button class="btn small link" @click="rename('categories', c.id, c.name)">{{ t('edit') }}</button>
              <button class="btn small link danger" @click="drop('categories', c.id)">{{ t('delete') }}</button></span>
          </div>
          <form v-if="manage" class="row" @submit.prevent="addNamed('categories', newCat)"><input v-model="newCat" maxlength="30" class="grow" data-testid="stock-cat-new" />
            <button class="btn">{{ t('kc.set.add') }}</button></form>
        </section>
        <section class="ox-panel stack" data-testid="stock-places">
          <div class="ox-panel-h"><h2>{{ t('kc.set.places') }}</h2></div>
          <p class="small muted">{{ t('kc.set.places_hint') }}</p>
          <div v-for="c in ov.places" :key="c.id" class="row between"><span>{{ c.name }}</span>
            <span v-if="manage"><button class="btn small link" @click="rename('places', c.id, c.name)">{{ t('edit') }}</button>
              <button class="btn small link danger" @click="drop('places', c.id)">{{ t('delete') }}</button></span></div>
          <form v-if="manage" class="row" @submit.prevent="addNamed('places', newPlace)"><input v-model="newPlace" maxlength="30" class="grow" />
            <button class="btn">{{ t('kc.set.add') }}</button></form>
        </section>
      </template>

      <StockItemForm v-if="(editing || creating) && ov" :item="editing" :overview="ov" :base="base" @close="editing = null; creating = false" @saved="saved" />
      <StockSellSheet v-if="selling" :base="base" :item="selling" @close="selling = null" @saved="sold" />
      <ReceiveForm v-if="(receiving || receiveOrder || fixing) && ov" :overview="ov" :base="base" :cur="cur" :order="receiveOrder" :fix="fixing"
        :can-new="manage" :tpl="receiveOrder || fixing ? null : asked.tpl" @close="receiving = false; receiveOrder = null; fixing = null; asked.tpl = null"
        @done="d => { asked.tpl = null; received(d) }" @reload="load" />
      <OpeningSheet v-if="opening" :base="base" :cur="cur" @close="opening = false" @done="opened" />
      <RecipeSheet v-if="recipes" :base="base" @close="recipes = false" @done="s => recipesTaken(s.items)" />
      <CountSheetForm v-if="(sheetEdit || sheetNew) && ov" :base="base" :sheet="sheetEdit" :overview="ov" :people="people" :abc="abc"
        @close="sheetEdit = null; sheetNew = false" @saved="sheetSaved" />
      <WasteForm v-if="wasting && ov" :base="base" :cur="cur" :items="ov.items" :prefill="wprefill" :overview="ov" :can-new="manage"
        :tpl="wprefill ? null : asked.tpl" :mark="wprefill ? null : asked.mark"
        @close="wasting = false; wprefill = null; asked = { tpl: null, mark: null }" @done="w => { asked = { tpl: null, mark: null }; wasted(w) }"
        @none="noneToday" @reload="load" />
      <CountRun v-if="running" :base="base" :id="running" @close="running = 0; loadCounts()" @done="v => countDone(v)" />
      <CountReview v-if="reviewing" :base="base" :id="reviewing" :cur="cur" :people="people" @close="reviewing = 0"
        @done="(v, m) => countDone(v, m)" @count="running = reviewing; reviewing = 0" />
    </div>
  </div>
</template>

<style scoped>
.held { color: #9a5b00; }
.idle { color: #9a5b00; }
.idle .btn { margin-left: 4px; }
td.stale { color: #9a5b00; font-weight: 600; }
.xbox { border: 1px solid var(--line); border-radius: 10px; padding: 8px 12px 12px; display: grid; gap: 8px; margin: 0; }
.xbox legend { font-weight: 600; padding: 0 4px; }
.xbox > .btn { justify-self: start; }
.xrow { gap: 6px; align-items: center; }
.xrow input { width: 90px; }
.tag.forced { margin-left: 4px; font-size: 12px; padding: 0 6px; border-radius: 4px; background: #fdecea; color: #b3261e; }
.stockpage .ox-stats { margin-bottom: 14px; }
.pickbar { margin-bottom: 10px; gap: 10px; align-items: center; background: #fff7e6; }
.pickcol { width: 32px; }
.offbox { margin-bottom: 14px; display: grid; gap: 6px; justify-items: start; }
.offbox p { margin: 0; }
.soldout, .expiring { margin-bottom: 14px; }
.transferbox { margin-bottom: 14px; gap: 10px; background: #e8f0fd; }
.tabn { margin-inline-start: 4px; padding: 0 6px; border-radius: 999px; background: #b3261e; color: #fff; font-size: 11px; }
.expiring { display: grid; gap: 8px; }
.soldout ul { margin: 0; padding-inline-start: 18px; display: grid; gap: 4px; }
.warnline { color: var(--warn); margin: 8px 0 0; }
.neg { color: var(--brand); }
tr.click { cursor: pointer; }
.stack { display: grid; gap: 10px; margin-bottom: 14px; }
.oprow { gap: 8px; flex-wrap: wrap; border-top: 1px solid var(--line); padding-top: 8px; }
.oprow .acts { gap: 8px; align-items: center; }
.srow { gap: 10px; border-top: 1px solid var(--line); padding-top: 8px; flex-wrap: wrap; }
.srow .acts { gap: 6px; align-items: center; }
.waiting { margin-bottom: 14px; display: grid; gap: 8px; }
.pics { display: flex; gap: 6px; flex-wrap: wrap; }
.xrow .field input { width: 120px; }
</style>

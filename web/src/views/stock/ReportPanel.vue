<script setup lang="ts">
// 报表 (docs/INVENTORY_DESIGN.md §14.2, 效果图 08, fourth batch): 理论 vs
// 实际 between two counts; 进销存汇总; 商品成本和毛利 and 进货和进价 (all
// money: only for who may see costs); 损耗 of any days. Read only; each one
// downloads as Excel. The days are the store's: a preset is worked out by
// the server, in the store's time.
import { computed, onMounted, ref, watch } from 'vue'
import { latest } from '../../retry'
import { useRoute, useRouter } from 'vue-router'
import { get } from '../../api'
import { intlTag, locale, money, t, whenText } from '../../i18n'
import { finePrice, reasonName, stockError, type StockOverview, type WasteReport, unitLabel } from '../../stock'
import { bpSigned, bpText, PERIODS, type Period, type PriceRow, type StockBuyReport, type StockFlow, type StockGap, type StockMargin } from '../../stockReport'
import '../../stockCountLive'
import '../../stats'
import { storeShows } from '../../help/reach'

const props = defineProps<{ base: string; cur: string; overview: StockOverview }>()
const route = useRoute()
const router = useRouter()
const costs = computed(() => props.overview.can_cost)
const VIEWS = computed(() => ['gap', 'flow', ...(costs.value ? ['margin'] : []), 'waste', ...(costs.value ? ['buy'] : [])])
const view = computed(() => VIEWS.value.find(x => x === route.query.v) ?? 'gap')
const query = (q: Record<string, string>) => router.replace({ query: Object.fromEntries(Object.entries(q).filter(([, v]) => v)) })
const go = (v: string) => query({ v: v === 'gap' ? '' : v })

// the period: a preset, or two days
const period = computed<Period | ''>(() => (route.query.from ? '' : PERIODS.find(x => x === route.query.p) ?? 'this_week'))
const days = ref({ from: '', to: '' })
function pick(p: Period) { query({ v: view.value === 'gap' ? '' : view.value, p: p === 'this_week' ? '' : p }) }
function setDays() {
  if (days.value.from && days.value.to) query({ v: view.value, from: days.value.from, to: days.value.to })
}
// 理论 vs 实际 each item by its own last two counts (轮着盘, 27.18)
const byItem = computed(() => route.query.by === 'item')
const q = computed(() => {
  if (view.value === 'gap') return byItem.value ? 'by=item' : `from=${route.query.f ?? ''}&to=${route.query.t ?? ''}`
  if (route.query.from) return `from=${route.query.from}&to=${route.query.to ?? route.query.from}`
  return `period=${period.value}`
})
const brand = computed(() => Number(route.query.brand) || 0)
const exportHref = computed(() => `/api/v1${props.base}/stock/report/${view.value}?${q.value}${view.value === 'margin' && brand.value ? '&brand=' + brand.value : ''}&format=xlsx&lang=${locale.value}`)

const error = ref('')
const loading = ref(false)
const gap = ref<StockGap | null>(null)
const flow = ref<StockFlow | null>(null)
const margin = ref<StockMargin | null>(null)
const waste = ref<WasteReport & { to_day?: string } | null>(null)
const buy = ref<StockBuyReport | null>(null)
// only the report asked last is shown: a view or days switched fast does
// not end on the one before (review 5b80f72 F05a-13)
const reportTurn = latest()
async function load() {
  loading.value = true
  const mine = reportTurn.next()
  try {
    const url = `${props.base}/stock/report/${view.value}?${q.value}`
    switch (view.value) {
      case 'gap': { const r = await get<StockGap>(url); if (!mine()) return; gap.value = r; break }
      case 'flow': { const r = await get<StockFlow>(url); if (!mine()) return; flow.value = r; days.value = { from: r.from, to: r.to }; break }
      case 'margin': { const r = await get<StockMargin>(url + (brand.value ? `&brand=${brand.value}` : '')); if (!mine()) return; margin.value = r; days.value = { from: r.from, to: r.to }; break }
      case 'waste': { const r = await get<WasteReport & { to_day?: string }>(url); if (!mine()) return; waste.value = r; days.value = { from: r.from_day, to: r.to_day ?? r.from_day }; break }
      case 'buy': { const r = await get<StockBuyReport>(url); if (!mine()) return; buy.value = r; days.value = { from: r.from, to: r.to }; break }
    }
    error.value = ''
  } catch (e) { if (mine()) error.value = stockError(e) } finally { if (mine()) loading.value = false }
}
onMounted(load)
watch(() => route.fullPath, () => { if (route.params.tab === 'report') void load() })

const amt = (v: number | null | undefined) => (v != null ? money(v, props.cur) : '—')
// a quantity in its base unit, grouped: 124,000 ml
const qty = (milli: number, unit: string) => `${(milli / 1000).toLocaleString(intlTag(), { maximumFractionDigits: 3 })} ${unitLabel(unit)}`
const signed = (milli: number, unit: string) => (milli > 0 ? '+' : milli < 0 ? '−' : '') + qty(Math.abs(milli), unit)
const moves = (id: number) => router.push({ path: '/merchant/stock/moves', query: { item: String(id) } })

// ---- 理论 vs 实际 ----
const pickText = (c: { at: string; name: string; no: string }) => t('kc.rp.g.pick', { at: whenText(c.at), name: c.name, no: c.no })
const fromID = computed(() => gap.value?.from?.id ?? 0)
const toID = computed(() => gap.value?.to?.id ?? 0)
const setCounts = (f: number, to: number) => query({ f: f ? String(f) : '', t: to ? String(to) : '' })
const spanDays = computed(() => {
  const g = gap.value
  return g?.start && g.end ? Math.max(1, Math.round((Date.parse(g.end) - Date.parse(g.start)) / 86400000)) : 0
})
const showAll = ref(false)
const shown = computed(() => (showAll.value ? gap.value?.rows ?? [] : (gap.value?.rows ?? []).slice(0, 10)))
const rest = computed(() => (gap.value?.rows ?? []).slice(10))
const restSum = (k: 'theory' | 'actual' | 'waste' | 'unknown') => rest.value.reduce((s, r) => s + (r[k].amount ?? 0), 0)
// the waterfall: should have used, + waste, + unexplained, = used; from a round base below
const fall = computed(() => {
  const g = gap.value
  if (!g || g.theory == null || g.actual == null) return null
  const w = g.waste ?? 0, u = g.unknown ?? 0
  const steps = [
    { key: 'theory', lo: 0, hi: g.theory, v: g.theory },
    { key: 'waste', lo: g.theory, hi: g.theory + w, v: w },
    { key: 'unknown', lo: g.theory + w, hi: g.actual, v: u },
    { key: 'actual', lo: 0, hi: g.actual, v: g.actual },
  ]
  const top = Math.max(...steps.map(s => Math.max(s.lo, s.hi)), 1)
  const low = Math.min(g.theory, g.actual, g.theory + w)
  const mag = Math.pow(10, Math.max(0, Math.floor(Math.log10(Math.max(1, low)))))
  const base = Math.max(0, Math.floor((low * 0.9) / mag) * mag)
  // the baseline at 150, the highest bar at 24: room for its label above
  const H = 150, room = 126
  const y = (v: number) => H - ((Math.max(v, base) - base) * room) / Math.max(1, top - base)
  return { base, bars: steps.map((s, i) => ({ ...s, x: 18 + i * 70, y: Math.min(y(s.lo), y(s.hi)), h: Math.max(2, Math.abs(y(s.lo) - y(s.hi))) })) }
})
const gapDiff = (w: { theory_bp: number | null; actual_bp: number | null }) =>
  w.theory_bp != null && w.actual_bp != null ? ((w.actual_bp - w.theory_bp) / 100).toFixed(1) : '—'

// ---- 进销存 ----
const cat = ref<number | 'none' | 0>(0)
const catName = (id: number | null) => props.overview.categories.find(c => c.id === id)?.name ?? t('kc.rp.f.cat_none')
const flowRows = computed(() => (flow.value?.rows ?? []).filter(r => cat.value === 0 || (cat.value === 'none' ? r.category_id == null : r.category_id === cat.value)))
// a column with nothing in it is left out
const flowCols = computed(() => (flow.value?.cols ?? []).filter(c => (flow.value?.rows ?? []).some(r => r.cols[c]?.qty || r.cols[c]?.amount)))
const flowSum = (pick: (r: StockFlow['rows'][number]) => number | null) => flowRows.value.reduce((s, r) => s + (pick(r) ?? 0), 0)

// ---- 毛利 ----
const setBrand = (id: number) => query({ v: 'margin', p: route.query.p as string ?? '', from: route.query.from as string ?? '', to: route.query.to as string ?? '', brand: id ? String(id) : '' })

// ---- 进价 ----
function spark(r: PriceRow) {
  const W = 120, H = 28, ps = r.points
  const lo = r.min, hi = r.max === r.min ? r.min + 1 : r.max
  const pts = ps.map((p, i) => ({ x: ps.length === 1 ? W / 2 : 4 + (i * (W - 8)) / (ps.length - 1), y: 4 + ((hi - p.price) * (H - 8)) / (hi - lo), p }))
  return { W, H, pts, line: pts.map(p => `${p.x.toFixed(1)},${p.y.toFixed(1)}`).join(' ') }
}
const pointText = (r: PriceRow, i: number) => {
  const p = r.points[i]
  return t('kc.rp.b.point', { at: whenText(p.at), supplier: p.supplier, price: `${finePrice(p.price, props.cur)} / ${unitLabel(r.unit)}` })
}
defineExpose({ load })
</script>

<template>
  <div class="rep" data-testid="stock-report">
    <nav class="ox-tabs sub">
      <button v-for="v in VIEWS" :key="v" :class="{ on: view === v }" :data-view="v" @click="go(v)">{{ t('kc.rp.v.' + v) }}</button>
    </nav>
    <div class="row tools">
      <template v-if="view === 'gap'">
        <div class="chips">
          <button class="chip" :class="{ on: !byItem }" data-testid="gap-by-two" @click="query({})">{{ t('kc.lv.g.by_two') }}</button>
          <button class="chip" :class="{ on: byItem }" data-testid="gap-by-item" @click="query({ by: 'item' })">{{ t('kc.lv.g.by_item') }}</button>
        </div>
        <template v-if="gap?.counts.length && !byItem">
          <select :value="fromID" data-testid="gap-from" @change="setCounts(Number(($event.target as HTMLSelectElement).value), toID)">
            <option :value="0" disabled>{{ t('kc.rp.g.from') }}</option>
            <option v-for="c in gap.counts" :key="c.id" :value="c.id" :disabled="gap.to != null && c.at >= gap.to.at">{{ pickText(c) }}</option></select>
          <span class="muted">{{ t('kc.rp.to') }}</span>
          <select :value="toID" data-testid="gap-to" @change="setCounts(0, Number(($event.target as HTMLSelectElement).value))">
            <option v-for="c in gap.counts" :key="c.id" :value="c.id">{{ pickText(c) }}</option></select>
          <span v-if="spanDays" class="small muted">{{ t('kc.rp.g.span', { days: spanDays }) }}</span>
        </template>
      </template>
      <template v-else>
        <div class="chips">
          <button v-for="p in PERIODS" :key="p" class="chip" :class="{ on: period === p }" :data-period="p" @click="pick(p)">{{ t('kc.rp.p.' + p) }}</button>
        </div>
        <input v-model="days.from" type="date" data-testid="report-from" @change="setDays" />
        <span class="muted">{{ t('kc.rp.to') }}</span>
        <input v-model="days.to" type="date" data-testid="report-to" @change="setDays" />
        <select v-if="view === 'margin' && (margin?.brands.length ?? 0) > 1" :value="brand" data-testid="margin-brand"
          @change="setBrand(Number(($event.target as HTMLSelectElement).value))">
          <option :value="0">{{ t('kc.rp.m.brand_all') }}</option>
          <option v-for="b in margin?.brands ?? []" :key="b.id" :value="b.id">{{ b.name }}</option></select>
      </template>
      <a class="btn small export" :href="exportHref" data-testid="report-export">⬇ {{ t('kc.rp.export') }}</a>
    </div>
    <div v-if="error" class="banner bad" data-testid="report-error">{{ error }}</div>
    <p v-if="!costs" class="banner warnish small">{{ t('kc.rp.no_amounts') }}</p>

    <!-- 理论 vs 实际 -->
    <template v-if="view === 'gap' && gap">
      <p v-if="gap.by_item" class="banner warnish small" data-testid="gap-by-item-hint">{{ t('kc.lv.g.by_item_hint') }}</p>
      <div v-if="!gap.by_item && (!gap.from || !gap.to) || gap.by_item && !gap.rows.length" class="ox-empty" data-testid="gap-none">{{ t('kc.rp.g.none') }}</div>
      <div v-else-if="!gap.rows.length" class="ox-empty" data-testid="gap-none">{{ t('kc.rp.g.none_common') }}</div>
      <template v-else>
        <div class="ox-stats" data-testid="gap-stats">
          <div v-if="costs && !gap.by_item" class="ox-stat"><span class="l">{{ t('kc.rp.g.sales') }}</span><b class="v" data-testid="gap-sales">{{ amt(gap.sales) }}</b><span class="s">{{ t('kc.rp.g.sales_s') }}</span></div>
          <div class="ox-stat"><span class="l">{{ t('kc.rp.g.theory') }}</span><b class="v" data-testid="gap-theory">{{ costs ? amt(gap.theory) : gap.rows.length }}</b>
            <span class="s">{{ costs && !gap.by_item ? t('kc.rp.g.theory_s', { pct: bpText(gap.theory_bp) }) : t('kc.rp.g.theory_q') }}</span></div>
          <div v-if="costs" class="ox-stat"><span class="l">{{ t('kc.rp.g.actual') }}</span><b class="v red" data-testid="gap-actual">{{ amt(gap.actual) }}</b>
            <span v-if="!gap.by_item" class="s">{{ t('kc.rp.g.actual_s', { pct: bpText(gap.actual_bp) }) }}</span></div>
          <div v-if="costs" class="ox-stat"><span class="l">{{ t('kc.rp.g.waste') }}</span><b class="v" data-testid="gap-waste">{{ amt(gap.waste) }}</b><span class="s">{{ t('kc.rp.g.waste_s') }}</span></div>
          <div v-if="costs" class="ox-stat"><span class="l">{{ t('kc.rp.g.unknown') }}</span><b class="v red" data-testid="gap-unknown">{{ amt(gap.unknown) }}</b><span class="s">{{ t('kc.rp.g.unknown_s') }}</span></div>
        </div>
        <div class="cols">
          <div class="main">
            <section class="ox-panel">
              <div class="ox-panel-h row between"><h2>{{ costs ? t('kc.rp.g.list') : t('kc.rp.g.list_q') }}</h2><span class="small muted">{{ t('kc.rp.g.list_hint') }}</span></div>
              <div class="ox-scroll">
                <table class="data" data-testid="gap-rows">
                  <thead><tr><th>{{ t('kc.col.name') }}</th><th class="right">{{ t('kc.rp.g.col.theory') }}</th><th class="right">{{ t('kc.rp.g.col.actual') }}</th>
                    <th class="right">{{ t('kc.rp.g.col.waste') }}</th><th class="right">{{ t('kc.rp.g.col.unknown') }}</th>
                    <th v-if="costs" class="right">{{ t('kc.rp.g.col.amount') }}</th><th class="right">{{ t('kc.rp.g.col.pct') }}</th></tr></thead>
                  <tbody>
                    <tr v-for="r in shown" :key="r.stock_item_id" class="click" :class="{ flag: r.flag }" :data-stock="r.name" data-testid="gap-row" @click="moves(r.stock_item_id)">
                      <td>{{ r.name }}<div v-if="r.from_no" class="small muted" data-testid="gap-span">{{ r.from_no }} {{ whenText(r.from_at!) }} → {{ r.to_no }} {{ whenText(r.to_at!) }}</div></td>
                      <td class="right" :data-label="t('kc.rp.g.col.theory')">{{ qty(r.theory.qty, r.unit) }}<div v-if="costs" class="small muted">{{ amt(r.theory.amount) }}</div></td>
                      <td class="right" :data-label="t('kc.rp.g.col.actual')">{{ qty(r.actual.qty, r.unit) }}<div v-if="costs" class="small muted">{{ amt(r.actual.amount) }}</div></td>
                      <td class="right" :data-label="t('kc.rp.g.col.waste')"><template v-if="r.waste.qty">{{ qty(r.waste.qty, r.unit) }}<span v-if="costs"> · {{ amt(r.waste.amount) }}</span></template><span v-else class="muted">—</span></td>
                      <td class="right strong" :class="{ neg: r.unknown.qty > 0 }" :data-label="t('kc.rp.g.col.unknown')" data-testid="gap-unknown-qty">{{ signed(r.unknown.qty, r.unit) }}</td>
                      <td v-if="costs" class="right ox-money" :data-label="t('kc.rp.g.col.amount')">{{ amt(r.unknown.amount) }}</td>
                      <td class="right" :data-label="t('kc.rp.g.col.pct')"><span :class="{ 'ox-pill bad': r.flag }" data-testid="gap-pct">{{ bpText(r.pct_bp) }}</span></td>
                    </tr>
                    <tr v-if="rest.length && !showAll" class="click others" @click="showAll = true">
                      <td>{{ t('kc.rp.g.others', { n: rest.length }) }}</td>
                      <td class="right">{{ costs ? amt(restSum('theory')) : '' }}</td><td class="right">{{ costs ? amt(restSum('actual')) : '' }}</td>
                      <td class="right">{{ costs ? amt(restSum('waste')) : '' }}</td><td></td><td v-if="costs" class="right">{{ amt(restSum('unknown')) }}</td><td></td>
                    </tr>
                    <tr v-if="costs" class="sum">
                      <td>{{ t('kc.rp.g.sum') }}</td><td class="right">{{ amt(gap.theory) }}</td><td class="right">{{ amt(gap.actual) }}</td>
                      <td class="right">{{ amt(gap.waste) }}</td><td></td><td class="right" data-testid="gap-sum">{{ amt(gap.unknown) }}</td><td></td>
                    </tr>
                  </tbody>
                </table>
              </div>
            </section>
            <section v-if="gap.top" class="ox-panel how" data-testid="gap-how">
              <div class="ox-panel-h row between"><h2>ⓘ {{ t('kc.rp.g.how', { name: gap.top.name }) }}</h2><span class="small muted">{{ t('kc.rp.g.how_s') }}</span></div>
              <ol>
                <li>{{ t('kc.rp.g.how1', { n: gap.top.receipts }) }}</li>
                <li>{{ t('kc.rp.g.how2', { n: gap.top.products }) }}</li>
                <li>{{ gap.top.sheets.length ? t('kc.rp.g.how3_in', { sheets: gap.top.sheets.join('、') }) : t('kc.rp.g.how3') }}</li>
              </ol>
              <div class="row acts">
                <button class="btn small" data-testid="gap-see-moves" @click="moves(gap.top.stock_item_id)">{{ t('kc.rp.g.see_moves') }}</button>
                <button class="btn small" @click="router.push('/merchant/stock/count')">{{ t('kc.rp.g.to_count') }}</button>
              </div>
            </section>
          </div>
          <div class="side">
            <section v-if="fall" class="ox-panel">
              <div class="ox-panel-h"><h2>{{ t('kc.rp.g.where') }}</h2></div>
              <svg class="fall" viewBox="0 0 300 200" role="img" :aria-label="t('kc.rp.g.where')" data-testid="gap-fall">
                <line x1="8" x2="292" y1="150" y2="150" class="base" />
                <g v-for="b in fall.bars" :key="b.key" :class="'b-' + b.key">
                  <title>{{ t('kc.rp.g.w.' + b.key).replace('\n', ' ') }}: {{ amt(b.v) }}</title>
                  <rect :x="b.x" :y="b.y" width="52" :height="b.h" rx="4" />
                  <text :x="b.x + 26" :y="b.y - 5" class="val">{{ amt(b.v) }}</text>
                  <text v-for="(ln, i) in t('kc.rp.g.w.' + b.key).split('\n')" :key="i" :x="b.x + 26" :y="166 + i * 13" class="lab">{{ ln }}</text>
                </g>
              </svg>
              <p class="small muted">{{ t('kc.rp.g.w.note', { base: amt(fall.base) }) }}</p>
            </section>
            <section v-if="gap.windows.length" class="ox-panel">
              <div class="ox-panel-h"><h2>{{ t('kc.rp.g.weeks') }}</h2></div>
              <table class="data compact" data-testid="gap-weeks">
                <thead><tr><th>{{ t('kc.rp.g.wk.span') }}</th><th class="right">{{ t('kc.rp.g.wk.theory') }}</th><th class="right">{{ t('kc.rp.g.wk.actual') }}</th><th class="right">{{ t('kc.rp.g.wk.diff') }}</th></tr></thead>
                <tbody>
                  <tr v-for="(w, i) in gap.windows" :key="w.to_no" :class="{ cur: i === 0 }">
                    <td class="small">{{ w.from_no }} → {{ w.to_no }}</td><td class="right">{{ bpText(w.theory_bp) }}</td><td class="right">{{ bpText(w.actual_bp) }}</td><td class="right">{{ gapDiff(w) }}</td>
                  </tr>
                </tbody>
              </table>
              <p class="small muted">{{ t('kc.rp.g.wk.note') }}</p>
            </section>
          </div>
        </div>
      </template>
    </template>

    <!-- 进销存汇总 -->
    <template v-else-if="view === 'flow' && flow">
      <div class="row tools">
        <select v-model="cat" data-testid="flow-cat"><option :value="0">{{ t('kc.rp.f.cat_all') }}</option>
          <option v-for="c in overview.categories" :key="c.id" :value="c.id">{{ c.name }}</option><option value="none">{{ t('kc.rp.f.cat_none') }}</option></select>
        <span class="small muted">{{ t('kc.rp.f.hint') }}</span>
      </div>
      <div class="ox-scroll">
        <table class="data" data-testid="flow-rows">
          <thead><tr><th>{{ t('kc.col.name') }}</th><th class="right">{{ t('kc.rp.f.open') }}</th>
            <th v-for="c in flowCols" :key="c" class="right">{{ t('kc.rp.f.c.' + c) }}</th><th class="right">{{ t('kc.rp.f.close') }}</th></tr></thead>
          <tbody>
            <tr v-for="r in flowRows" :key="r.stock_item_id" class="click" :data-stock="r.name" data-testid="flow-row" @click="moves(r.stock_item_id)">
              <td>{{ r.name }}<div class="small muted">{{ catName(r.category_id) }}</div></td>
              <td class="right" :data-label="t('kc.rp.f.open')">{{ qty(r.open.qty, r.unit) }}<div v-if="costs" class="small muted">{{ amt(r.open.amount) }}</div></td>
              <td v-for="c in flowCols" :key="c" class="right" :data-col="c" :data-label="t('kc.rp.f.c.' + c)">
                <template v-if="c !== 'cost'">{{ r.cols[c]?.qty ? signed(r.cols[c].qty, r.unit) : '' }}</template>
                <div v-if="costs && r.cols[c]?.amount" :class="c === 'cost' ? '' : 'small muted'">{{ amt(r.cols[c].amount) }}</div></td>
              <td class="right strong" :data-label="t('kc.rp.f.close')" data-testid="flow-close">{{ qty(r.close.qty, r.unit) }}<div v-if="costs" class="small muted">{{ amt(r.close.amount) }}</div></td>
            </tr>
            <tr v-if="!flowRows.length"><td :colspan="flowCols.length + 3" class="ox-empty">{{ t('kc.rp.f.none') }}</td></tr>
            <tr v-else-if="costs" class="sum">
              <td>{{ t('kc.rp.g.sum') }}</td><td class="right">{{ amt(flowSum(r => r.open.amount)) }}</td>
              <td v-for="c in flowCols" :key="c" class="right">{{ amt(flowSum(r => r.cols[c]?.amount ?? 0)) }}</td>
              <td class="right" data-testid="flow-sum">{{ amt(flowSum(r => r.close.amount)) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>

    <!-- 商品成本和毛利 -->
    <template v-else-if="view === 'margin' && margin">
      <div class="ox-stats">
        <div class="ox-stat"><span class="l">{{ t('kc.rp.m.col.sales') }}</span><b class="v" data-testid="margin-sales">{{ amt(margin.sales) }}</b></div>
        <div class="ox-stat"><span class="l">{{ t('kc.rp.m.col.sold_cost') }}</span><b class="v">{{ amt(margin.sold_cost + margin.extras) }}</b><span class="s">{{ t('kc.rp.m.col.rate') }} {{ bpText(margin.rate_bp) }}</span></div>
        <div class="ox-stat"><span class="l">{{ t('kc.rp.m.col.margin') }}</span><b class="v" data-testid="margin-margin">{{ amt(margin.margin) }}</b></div>
      </div>
      <p class="small muted">{{ t('kc.rp.m.hint') }}<template v-if="margin.untracked"> {{ t('kc.rp.m.untracked', { n: margin.untracked }) }}</template></p>
      <div class="ox-scroll">
        <table class="data" data-testid="margin-rows">
          <thead><tr><th>{{ t('kc.rp.m.col.item') }}</th><th class="right">{{ t('kc.rp.m.col.price') }}</th><th class="right">{{ t('kc.rp.m.col.cost') }}</th>
            <th class="right">{{ t('kc.rp.m.col.qty') }}</th><th class="right">{{ t('kc.rp.m.col.sales') }}</th><th class="right">{{ t('kc.rp.m.col.sold_cost') }}</th>
            <th class="right">{{ t('kc.rp.m.col.margin') }}</th><th class="right">{{ t('kc.rp.m.col.rate') }}</th></tr></thead>
          <tbody>
            <tr v-for="r in margin.rows" :key="r.item_id" :data-item="r.name" data-testid="margin-row">
              <td>{{ r.name }}</td>
              <td class="right" :data-label="t('kc.rp.m.col.price')">{{ r.item_id ? amt(r.price) : '' }}</td>
              <td class="right" :data-label="t('kc.rp.m.col.cost')"><template v-if="r.cost != null">{{ amt(r.cost) }} <span class="small muted">{{ bpText(r.cost_bp) }}</span></template><span v-else class="muted">—</span></td>
              <td class="right" :data-label="t('kc.rp.m.col.qty')">{{ r.qty }}</td>
              <td class="right ox-money" :data-label="t('kc.rp.m.col.sales')">{{ amt(r.sales) }}</td>
              <td class="right ox-money" :data-label="t('kc.rp.m.col.sold_cost')">{{ amt(r.sold_cost) }}</td>
              <td class="right ox-money strong" :data-label="t('kc.rp.m.col.margin')" data-testid="margin-row-margin">{{ amt(r.margin) }}</td>
              <td class="right" :data-label="t('kc.rp.m.col.rate')">{{ bpText(r.rate_bp) }}</td>
            </tr>
            <tr v-if="margin.extras"><td>{{ t('kc.rp.m.extras') }}</td><td></td><td></td><td></td><td></td><td class="right ox-money">{{ amt(margin.extras) }}</td><td class="right ox-money">{{ amt(-margin.extras) }}</td><td></td></tr>
            <tr v-if="!margin.rows.length"><td colspan="8" class="ox-empty">{{ t('kc.rp.m.none') }}</td></tr>
            <tr v-else class="sum"><td>{{ t('kc.rp.g.sum') }}</td><td></td><td></td><td></td><td class="right">{{ amt(margin.sales) }}</td>
              <td class="right">{{ amt(margin.sold_cost + margin.extras) }}</td><td class="right">{{ amt(margin.margin) }}</td><td class="right">{{ bpText(margin.rate_bp) }}</td></tr>
          </tbody>
        </table>
      </div>
    </template>

    <!-- 损耗 -->
    <template v-else-if="view === 'waste' && waste">
      <router-link v-if="storeShows('/merchant/stats')" to="/merchant/stats?tab=waste" class="small tostats" data-testid="rw-stats">{{ t('tj.w.from_stock') }}</router-link>
      <div class="ox-stats">
        <div class="ox-stat"><span class="l">{{ t('kc.rp.w.total') }}</span><b class="v red" data-testid="rw-total">{{ costs ? amt(waste.total) : waste.items.length }}</b>
          <span v-if="costs && waste.purchases" class="s">{{ t('kc.rp.w.share', { pct: (((waste.total ?? 0) * 100) / waste.purchases).toFixed(1) + '%' }) }}</span></div>
        <div v-if="costs" class="ox-stat"><span class="l">{{ t('kc.rp.w.before', { n: waste.days }) }}</span><b class="v">{{ amt(waste.last_total) }}</b></div>
        <div class="ox-stat"><span class="l">{{ t('kc.ws.voids') }}</span><b class="v">{{ t('kc.ws.voids_n', { n: waste.voids }) }}</b><span v-if="costs" class="s">{{ amt(waste.void_amount) }}</span></div>
      </div>
      <div v-if="!waste.reasons.length && !waste.items.length" class="ox-empty">{{ t('kc.rp.w.none') }}</div>
      <div v-else class="cols three">
        <section class="ox-panel" data-testid="rw-reasons"><div class="ox-panel-h"><h2>{{ t('kc.ws.by_reason') }}</h2></div>
          <div v-for="x in waste.reasons" :key="x.reason.id + x.reason.code" class="row between irow"><span>{{ reasonName(x.reason) }} <span class="small muted">× {{ x.n }}</span></span><b>{{ amt(x.amount) }}</b></div></section>
        <section class="ox-panel" data-testid="rw-items"><div class="ox-panel-h"><h2>{{ t('kc.ws.by_item') }}</h2></div>
          <div v-for="x in waste.items" :key="x.stock_item_id" class="row between irow" :data-stock="x.name"><span>{{ x.name }} <span class="small muted">{{ qty(x.qty, x.unit) }}</span></span><b>{{ amt(x.amount) }}</b></div></section>
        <section class="ox-panel" data-testid="rw-people"><div class="ox-panel-h"><h2>{{ t('kc.ws.by_person') }}</h2></div>
          <div v-for="x in waste.people" :key="x.name" class="row between irow"><span>{{ x.name }} <span class="small muted">× {{ x.n }}</span></span><b>{{ amt(x.amount) }}</b></div></section>
      </div>
    </template>

    <!-- 进货和进价 -->
    <template v-else-if="view === 'buy' && buy">
      <div class="ox-stats">
        <div class="ox-stat"><span class="l">{{ t('kc.rp.b.goods') }}</span><b class="v" data-testid="rb-goods">{{ amt(buy.goods) }}</b></div>
        <div class="ox-stat"><span class="l">{{ t('kc.rp.b.fees') }}</span><b class="v">{{ amt(buy.fees) }}</b></div>
        <div class="ox-stat"><span class="l">{{ t('kc.rp.b.returns') }}</span><b class="v">{{ amt(buy.returns) }}</b></div>
        <div class="ox-stat"><span class="l">{{ t('kc.rp.b.net') }}</span><b class="v">{{ amt(buy.goods + buy.fees - buy.returns) }}</b></div>
      </div>
      <div v-if="!buy.suppliers.length" class="ox-empty">{{ t('kc.rp.b.none') }}</div>
      <template v-else>
        <section class="ox-panel"><div class="ox-panel-h"><h2>{{ t('kc.rp.b.by_sup') }}</h2></div>
          <div class="ox-scroll"><table class="data" data-testid="rb-suppliers">
            <thead><tr><th>{{ t('kc.rc.supplier') }}</th><th class="right">{{ t('kc.rp.b.receipts') }}</th><th class="right">{{ t('kc.rp.b.goods') }}</th>
              <th class="right">{{ t('kc.rp.b.fees') }}</th><th class="right">{{ t('kc.rp.b.returns') }}</th>
              <th v-if="buy.return_diff" class="right" :title="t('kc.rp.b.return_diff_s')">{{ t('kc.rp.b.return_diff') }}</th><th class="right">{{ t('kc.rp.b.net') }}</th></tr></thead>
            <tbody><tr v-for="s in buy.suppliers" :key="(s.supplier_id ?? 0) + s.name" :data-supplier="s.market ? 'market' : s.name">
              <td>{{ s.market ? t('kc.b.market') : s.name || '—' }}</td><td class="right">{{ s.receipts }}</td><td class="right ox-money">{{ amt(s.goods) }}</td>
              <td class="right ox-money">{{ amt(s.fees) }}</td><td class="right ox-money">{{ amt(s.returns) }}</td>
              <td v-if="buy.return_diff" class="right ox-money">{{ amt(s.return_diff) }}</td><td class="right ox-money strong">{{ amt(s.net) }}</td></tr></tbody>
          </table></div></section>
        <section class="ox-panel"><div class="ox-panel-h row between"><h2>{{ t('kc.rp.b.prices') }}</h2><span class="small muted">{{ t('kc.rp.b.prices_hint') }}</span></div>
          <div class="ox-scroll"><table class="data" data-testid="rb-prices">
            <thead><tr><th>{{ t('kc.rp.b.col.item') }}</th><th>{{ t('kc.rp.b.col.trend') }}</th><th class="right">{{ t('kc.rp.b.col.last') }}</th>
              <th class="right">{{ t('kc.rp.b.col.range') }}</th><th class="right">{{ t('kc.rp.b.col.change') }}</th><th class="right">{{ t('kc.rp.b.col.spent') }}</th></tr></thead>
            <tbody><tr v-for="r in buy.items" :key="r.stock_item_id" class="click" :data-stock="r.name" data-testid="rb-price" @click="moves(r.stock_item_id)">
              <td>{{ r.name }}</td>
              <td><svg class="spark" :viewBox="`0 0 ${spark(r).W} ${spark(r).H}`" :width="spark(r).W" :height="spark(r).H" role="img" :aria-label="r.name">
                <polyline v-if="r.points.length > 1" :points="spark(r).line" />
                <circle v-for="(p, i) in spark(r).pts" :key="i" :cx="p.x" :cy="p.y" :r="i === r.points.length - 1 ? 3 : 2"><title>{{ pointText(r, i) }}</title></circle>
              </svg></td>
              <td class="right" :data-label="t('kc.rp.b.col.last')">{{ finePrice(r.last, cur) }}<span class="small muted"> / {{ unitLabel(r.unit) }}</span></td>
              <td class="right small" :data-label="t('kc.rp.b.col.range')">{{ finePrice(r.min, cur) }} – {{ finePrice(r.max, cur) }}</td>
              <td class="right" :class="{ neg: (r.change_bp ?? 0) > 0 }" :data-label="t('kc.rp.b.col.change')" data-testid="rb-change">{{ bpSigned(r.change_bp) }}</td>
              <td class="right ox-money" :data-label="t('kc.rp.b.col.spent')">{{ amt(r.spent) }}</td>
            </tr></tbody>
          </table></div></section>
      </template>
    </template>
    <div v-else-if="loading" class="ox-empty">…</div>
  </div>
</template>

<style scoped>
.rep { display: grid; gap: 12px; }
.ox-tabs.sub { margin-bottom: 0; }
.tools { gap: 8px; align-items: center; flex-wrap: wrap; }
.tools .export { margin-inline-start: auto; }
.tools select, .tools input { width: auto; max-width: 100%; }
.chips { display: flex; gap: 6px; flex-wrap: wrap; }
.chip { border: 1px solid var(--line); background: #fff; border-radius: 999px; padding: 4px 12px; font-size: 13px; cursor: pointer; }
.chip.on { border-color: var(--brand); color: var(--brand); font-weight: 700; }
.warnish { background: #fff8e6; color: #7a5b00; margin: 0; }
.cols { display: grid; grid-template-columns: minmax(0, 1fr) 320px; gap: 12px; align-items: start; }
.cols.three { grid-template-columns: repeat(3, minmax(0, 1fr)); }
.main, .side { display: grid; gap: 12px; min-width: 0; }
tr.click { cursor: pointer; }
tr.flag td { background: #fdeceb; }
tr.sum td { font-weight: 700; background: #f7efe3; }
tr.others td { color: var(--muted); }
td.strong { font-weight: 700; }
td.neg, .neg { color: var(--brand); }
.how ol { margin: 0; padding-inline-start: 20px; display: grid; gap: 4px; }
.acts { gap: 8px; }
.irow { padding: 6px 0; border-top: 1px solid var(--line); gap: 8px; }
.irow:first-of-type { border-top: 0; }
.fall { width: 100%; height: auto; }
.fall .base { stroke: var(--line); stroke-width: 1; }
.fall .val { font-size: 11px; font-weight: 700; text-anchor: middle; fill: #2f1810; }
.fall .lab { font-size: 10.5px; text-anchor: middle; fill: #6f5a4b; }
.fall .b-theory rect { fill: #bfae98; }
.fall .b-waste rect { fill: #c98a2b; }
.fall .b-unknown rect { fill: var(--brand); }
.fall .b-actual rect { fill: #2f1810; }
table.compact td, table.compact th { padding: 6px 8px; }
tr.cur td { background: #fff8e6; }
.spark polyline { fill: none; stroke: #6f5a4b; stroke-width: 2; stroke-linejoin: round; stroke-linecap: round; }
.spark circle { fill: #6f5a4b; stroke: #fff; stroke-width: 1; }
.spark circle:last-of-type { fill: var(--brand); }
@media (max-width: 900px) {
  .cols, .cols.three { grid-template-columns: minmax(0, 1fr); }
}
</style>

<script setup lang="ts">
// 竞价推广 → 数据 (docs/MALL_ADS_DESIGN.md §10, §18.6 points 4, 5; TG49,
// TG51; docs/LISTING_ADS_DESIGN.md §9.3, TG99): the store's ads over days,
// of a channel or all, a row a day, a place, a channel or a listing, with
// the orders and the asks they brought, and the month's bill below. Every
// number is the server's, the averages and the return rounded there; the
// page only writes them. Both export to Excel from the same address.
import { computed, onMounted, ref } from 'vue'
import { get } from '../api'
import { locale, money, t } from '../i18n'
import { latest } from '../retry'
import { TG_ASK_KINDS, type TgBill, type TgData, type TgDataBy, type TgDataRow, type TgPlansPage, tgTimes } from '../tg'
import { TG_CHANNELS, tgChannelName, tgChannelPlace } from '../tgChannel'
import { dayOf } from './staff/time'
import { useTgWhere } from '../tgWhere'

const where = useTgWhere()
const base = where.base
const MOST = 92
const brands = ref<TgPlansPage['advertised']>([])
const brand = ref(0), by = ref<TgDataBy>('day'), channel = ref(''), from = ref(''), to = ref('')
const BYS: TgDataBy[] = ['day', 'place', 'channel', 'item']
const CHANNELS = ['mall', ...TG_CHANNELS]
const data = ref<TgData | null>(null)
const error = ref('')
const today = ref('')

function shift(day: string, n: number): string {
  const d = new Date(day + 'T00:00:00Z')
  d.setUTCDate(d.getUTCDate() + n)
  return d.toISOString().slice(0, 10)
}
function last(n: number) { to.value = today.value; from.value = shift(today.value, 1 - n); load() }
const span = computed(() => from.value && to.value ? Math.round((Date.parse(to.value) - Date.parse(from.value)) / 86400000) + 1 : 0)

function query(): string {
  const p = new URLSearchParams()
  if (brand.value) p.set('brand', String(brand.value))
  if (from.value) p.set('from', from.value)
  if (to.value) p.set('to', to.value)
  if (channel.value) p.set('channel', channel.value)
  p.set('by', by.value)
  return p.toString()
}
const reads = latest()
async function load() {
  error.value = ''
  if (span.value < 1 || span.value > MOST) { error.value = t('tg.d.e_range', { n: MOST }); return }
  const fresh = reads.next()
  try {
    const d = await get<TgData>(`${base}/data?${query()}`)
    if (fresh()) data.value = d
  } catch (e) { if (fresh()) error.value = (e as Error).message }
}
const exportData = computed(() => `/api/v1${base}/data?${query()}&format=xlsx&lang=${locale.value}`)

// the month's bill
const month = ref('')
const bill = ref<TgBill | null>(null)
const billError = ref('')
const billReads = latest()
async function loadBill() {
  const fresh = billReads.next()
  billError.value = ''
  try {
    const b = await get<TgBill>(`${base}/bill?month=${month.value}`)
    if (fresh()) bill.value = b
  } catch (e) { if (fresh()) billError.value = (e as Error).message }
}
const exportBill = computed(() => `/api/v1${base}/bill?month=${month.value}&format=xlsx&lang=${locale.value}`)

onMounted(async () => {
  let tz = 'Asia/Manila'
  try {
    const p = await get<TgPlansPage>(`${base}/plans`)
    brands.value = p.advertised; tz = p.timezone
  } catch { /* the numbers still load, for every brand */ }
  today.value = dayOf(new Date().toISOString(), tz)
  month.value = today.value.slice(0, 7)
  to.value = today.value; from.value = shift(today.value, -6)
  await Promise.all([load(), loadBill()])
})

const m = (v: number) => money(v, data.value?.currency ?? bill.value?.currency)
const mb = (v: number) => money(v, bill.value?.currency)
function place(r: TgDataRow): string {
  const k = r.kind || 'nearby'
  if (k === 'search') return t('tg.d.search', { w: r.term ?? '' })
  if (k === 'nearby' || k === 'services') return t('tg.d.' + k)
  return tgChannelPlace(k) + (r.term ? ' · ' + t('tg.d.search', { w: r.term }) : '')
}
function name(r: TgDataRow): string {
  switch (data.value?.by) {
    case 'place': return place(r)
    case 'channel': return tgChannelName(r.channel)
    case 'item': return r.target ? `${tgChannelName(r.channel)} · ${r.ref ?? ''} ${r.item || t('tg.d.gone')}` : t('tg.d.mall_row')
  }
  return r.day ?? ''
}
// the rows' own column, not the button just pressed: the last numbers stay when the next could not be read
const head = computed(() => t('tg.d.c.' + (data.value?.by ?? by.value)))
// 看电话 2 · 约看房 1
const kinds = (r: TgDataRow) => TG_ASK_KINDS.filter(k => r.ask_kinds?.[k]).map(k => t('tg.d.ask.' + k, { n: r.ask_kinds?.[k] ?? 0 })).join(' · ')
</script>

<template>
  <div class="stack" data-testid="tg-data">
    <div class="row filters">
      <select v-model.number="brand" data-testid="tg-d-brand" @change="load()">
        <option :value="0">{{ t('tg.cl.brand_all') }}</option>
        <option v-for="b in brands" :key="b.brand_id" :value="b.brand_id">{{ b.brand_name }}</option>
      </select>
      <button class="chip" :class="{ on: span === 7 && to === today }" data-testid="tg-d-7" @click="last(7)">{{ t('tg.d.days', { n: 7 }) }}</button>
      <button class="chip" :class="{ on: span === 30 && to === today }" data-testid="tg-d-30" @click="last(30)">{{ t('tg.d.days', { n: 30 }) }}</button>
      <label class="day">{{ t('tg.d.from') }} <input v-model="from" type="date" data-testid="tg-d-from" @change="load()" /></label>
      <label class="day">{{ t('tg.d.to') }} <input v-model="to" type="date" data-testid="tg-d-to" @change="load()" /></label>
      <select v-model="channel" data-testid="tg-d-channel" @change="load()">
        <option value="">{{ t('tg.d.ch_all') }}</option>
        <option v-for="c in CHANNELS" :key="c" :value="c">{{ tgChannelName(c) }}</option>
      </select>
      <span class="byseg">
        <button v-for="b in BYS" :key="b" class="chip" :class="{ on: by === b }" :data-testid="'tg-d-by-' + b" @click="by = b; load()">{{ t('tg.d.by_' + b) }}</button>
      </span>
      <a class="btn small" :href="exportData" download data-testid="tg-d-export">{{ t('tg.d.export') }}</a>
    </div>
    <div v-if="error" class="banner bad" data-testid="tg-d-error">{{ error }}</div>
    <div class="ox-panel">
      <div class="ox-scroll">
        <table class="data" data-testid="tg-d-list">
          <thead><tr><th>{{ head }}</th><th class="r">{{ t('tg.d.c.shows') }}</th><th class="r">{{ t('tg.d.c.clicks') }}</th>
            <th class="r">{{ t('tg.d.c.paid') }}</th><th class="r">{{ t('tg.d.c.spent') }}</th><th class="r">{{ t('tg.d.c.avg') }}</th>
            <th class="r">{{ t('tg.d.c.orders') }}</th><th class="r">{{ t('tg.d.c.amount') }}</th><th class="r">{{ t('tg.d.c.return') }}</th>
            <th class="r">{{ t('tg.d.c.asks') }}</th><th class="r">{{ t('tg.d.c.per_ask') }}</th></tr></thead>
          <tbody v-if="data">
            <tr v-for="(r, i) in data.rows" :key="i" data-testid="tg-d-row" :data-day="r.day" :data-kind="r.kind" :data-channel="r.channel" :data-ref="r.ref"
              :class="{ empty: !r.shows && !r.clicks && !r.orders }">
              <td :class="{ nowrap: data.by !== 'item' }" class="name">{{ name(r) }}</td>
              <td class="r">{{ data.some ? '—' : r.shows }}</td><td class="r">{{ r.clicks }}</td><td class="r">{{ r.paid }}</td>
              <td class="r">{{ m(r.spent) }}</td><td class="r">{{ r.avg == null ? '—' : m(r.avg) }}</td>
              <td class="r">{{ r.orders }}</td><td class="r">{{ m(r.amount) }}</td><td class="r">{{ tgTimes(r.return) }}</td>
              <td class="r" data-testid="tg-d-asks">{{ r.asks }}<div v-if="r.asks" class="kinds">{{ kinds(r) }}</div></td>
              <td class="r" data-testid="tg-d-per-ask">{{ r.per_ask == null ? '—' : m(r.per_ask) }}</td>
            </tr>
            <tr v-if="!data.rows.length"><td colspan="11" class="ox-empty">{{ t('tg.d.none') }}</td></tr>
            <tr class="total" data-testid="tg-d-total">
              <td>{{ t('tg.d.total') }}</td>
              <td class="r">{{ data.some ? '—' : data.total.shows }}</td><td class="r">{{ data.total.clicks }}</td><td class="r">{{ data.total.paid }}</td>
              <td class="r" data-testid="tg-d-spent">{{ m(data.total.spent) }}</td><td class="r">{{ data.total.avg == null ? '—' : m(data.total.avg) }}</td>
              <td class="r" data-testid="tg-d-orders">{{ data.total.orders }}</td><td class="r" data-testid="tg-d-amount">{{ m(data.total.amount) }}</td>
              <td class="r" data-testid="tg-d-return">{{ tgTimes(data.total.return) }}</td>
              <td class="r" data-testid="tg-d-total-asks">{{ data.total.asks }}<div v-if="data.total.asks" class="kinds">{{ kinds(data.total) }}</div></td>
              <td class="r" data-testid="tg-d-total-per-ask">{{ data.total.per_ask == null ? '—' : m(data.total.per_ask) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
    <p class="rules">{{ t('tg.d.how') }}</p>
    <p class="rules">{{ t('tg.d.how_asks') }}</p>

    <div class="ox-panel" data-testid="tg-bill">
      <div class="ox-panel-h row between wrap">
        <h2>{{ t('tg.bl.title') }}</h2>
        <div class="row" style="gap:8px;align-items:center">
          <label class="day">{{ t('tg.bl.month') }} <input v-model="month" type="month" data-testid="tg-bl-month" @change="loadBill()" /></label>
          <a class="btn small" :href="exportBill" download data-testid="tg-bl-export">{{ t('tg.d.export') }}</a>
        </div>
      </div>
      <div v-if="billError" class="banner bad">{{ billError }}</div>
      <div v-if="bill?.open" class="s" style="padding:0 4px 8px">{{ t('tg.bl.open') }}</div>
      <div class="ox-scroll">
        <table class="data" data-testid="tg-bl-list">
          <thead><tr><th>{{ t('tg.d.c.day') }}</th><th>{{ t('tg.bl.c.brand') }}</th><th>{{ t('tg.bl.c.channel') }}</th><th class="r">{{ t('tg.d.c.shows') }}</th><th class="r">{{ t('tg.d.c.clicks') }}</th>
            <th class="r">{{ t('tg.d.c.paid') }}</th><th class="r">{{ t('tg.bl.c.taken') }}</th><th class="r">{{ t('tg.bl.c.back') }}</th><th class="r">{{ t('tg.bl.c.spent') }}</th></tr></thead>
          <tbody v-if="bill">
            <tr v-for="r in bill.rows" :key="r.day + ':' + r.brand_id + ':' + r.channel" data-testid="tg-bl-row" :data-channel="r.channel">
              <td class="nowrap">{{ r.day }}</td><td>{{ r.brand_name }}</td><td class="nowrap">{{ tgChannelName(r.channel) }}</td><td class="r">{{ bill.some ? '—' : r.shows }}</td><td class="r">{{ r.clicks }}</td><td class="r">{{ r.paid }}</td>
              <td class="r">{{ mb(r.taken) }}</td><td class="r">{{ r.back ? mb(r.back) : '—' }}</td><td class="r"><b>{{ mb(r.spent) }}</b></td>
            </tr>
            <tr v-if="!bill.rows.length"><td colspan="9" class="ox-empty">{{ t('tg.bl.none') }}</td></tr>
            <tr class="total" data-testid="tg-bl-total">
              <td colspan="3">{{ t('tg.d.total') }}</td><td class="r">{{ bill.some ? '—' : bill.total.shows }}</td><td class="r">{{ bill.total.clicks }}</td><td class="r">{{ bill.total.paid }}</td>
              <td class="r">{{ mb(bill.total.taken) }}</td><td class="r">{{ mb(bill.total.back) }}</td><td class="r" data-testid="tg-bl-spent"><b>{{ mb(bill.total.spent) }}</b></td>
            </tr>
          </tbody>
        </table>
      </div>
      <p class="s" style="margin:8px 4px 0">{{ t('tg.bl.how') }}</p>
    </div>
  </div>
</template>

<style scoped>
.filters { gap: 8px; flex-wrap: wrap; align-items: center; }
.filters select, .filters input { height: 34px; }
.filters select { width: auto; min-width: 160px; }
.day { display: inline-flex; gap: 6px; align-items: center; font-size: 13px; color: var(--muted); white-space: nowrap; }
.byseg { display: inline-flex; gap: 4px; }
.chip { border: 1px solid var(--line); background: #fff; border-radius: 16px; padding: 4px 12px; font: inherit; font-size: 13.5px; cursor: pointer; }
.chip.on { border-color: #c0634a; color: #8a1f17; background: #fdf1ec; font-weight: 600; }
.r { text-align: end; white-space: nowrap; font-variant-numeric: tabular-nums; }
.nowrap { white-space: nowrap; }
tr.empty td { color: #b3a698; }
td.name { min-width: 120px; max-width: 280px; }
.kinds { font-size: 11.5px; font-weight: 400; color: var(--muted); white-space: nowrap; }
tr.total td { font-weight: 700; border-top: 2px solid var(--line); }
.s { color: var(--muted); font-size: 12.5px; line-height: 1.6; }
.rules { margin: 0; font-size: 13px; color: #4a3428; background: #f3ece2; border-radius: 10px; padding: 10px 12px; line-height: 1.6; }
</style>

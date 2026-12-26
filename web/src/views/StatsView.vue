<script setup lang="ts">
// 店铺统计 (docs/FAIL_WASTE_STATS_DESIGN.md §4, 效果图 03–06): the store's
// takings, waste and failed deliveries over the store's days, against the
// days before (TJ1). Read only; each block downloads as Excel. The takings
// are the takings page's (TJ3); costs only for who may see them, money only
// for who reconciles: the server leaves them out.
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import '../officeStrings'
import { get } from '../api'
import { intlTag, locale, money, t } from '../i18n'
import { latest } from '../retry'
import { session } from '../session'
import { reasonName, unitLabel, wasteWhat } from '../stock'
import '../deliveryFail'
import '../hqSales'
import { changePct, sharePct, STATS_PERIODS, type StatsFailed, type StatsOverview, type StatsPeriod, type StatsPeriodKey, type StatsReasonRow,
  type StatsWaste, type StatsWasteDocs } from '../stats'
import Chart, { type ChartSeries } from './admin/charts/Chart.vue'

const route = useRoute(), router = useRouter()
const bid = session.branchId!
const base = `/merchant/branches/${bid}`

type Tab = 'overview' | 'waste' | 'failed'
const tab = computed<Tab>(() => (route.query.tab === 'failed' || route.query.tab === 'waste' ? route.query.tab : 'overview'))
const period = computed<StatsPeriodKey>(() => STATS_PERIODS.find(p => p === route.query.p) ?? (route.query.from ? 'custom' : 'month'))
const days = ref({ from: '', to: '' })
// a link with its own days opens with the days shown (review R11 F17-10)
const custom = ref(period.value === 'custom')
const query = (q: Record<string, string>) => router.replace({ query: Object.fromEntries(Object.entries(q).filter(([, v]) => v)) })
const setTab = (k: Tab) => query({ ...keep(), tab: k === 'overview' ? '' : k })
function keep(): Record<string, string> {
  const q = route.query
  return { tab: (q.tab as string) ?? '', p: (q.p as string) ?? '', from: (q.from as string) ?? '', to: (q.to as string) ?? '' }
}
function pick(p: StatsPeriodKey) {
  if (p === 'custom') { custom.value = true; return }
  custom.value = false
  query({ tab: keep().tab, p: p === 'month' ? '' : p })
}
function setDays() {
  if (days.value.from && days.value.to && days.value.from <= days.value.to) query({ tab: keep().tab, p: 'custom', from: days.value.from, to: days.value.to })
}
const q = computed(() => (period.value === 'custom' ? `period=custom&from=${route.query.from ?? ''}&to=${route.query.to ?? ''}` : `period=${period.value}`))
const exportHref = computed(() => `/api/v1${base}/stats/${tab.value}?${q.value}&format=xlsx&lang=${locale.value}`)

const error = ref('')
const loading = ref(false)
const overview = ref<StatsOverview | null>(null)
const waste = ref<StatsWaste | null>(null)
const failed = ref<StatsFailed | null>(null)
const per = computed<StatsPeriod | null>(() => ({ overview: overview.value, waste: waste.value, failed: failed.value })[tab.value]?.period ?? null)
const cur = computed(() => per.value?.currency ?? 'PHP')
const turn = latest()
async function load() {
  if (period.value === 'custom' && !(route.query.from && route.query.to)) { custom.value = true; return }
  loading.value = true
  const mine = turn.next()
  try {
    if (tab.value === 'overview') {
      const r = await get<StatsOverview>(`${base}/stats/overview?${q.value}`)
      if (!mine()) return
      overview.value = r
      days.value = { from: r.period.from, to: r.period.to }
    } else if (tab.value === 'waste') {
      const r = await get<StatsWaste>(`${base}/stats/waste?${q.value}`)
      if (!mine()) return
      waste.value = r
      days.value = { from: r.period.from, to: r.period.to }
    } else {
      const r = await get<StatsFailed>(`${base}/stats/failed?${q.value}`)
      if (!mine()) return
      failed.value = r
      days.value = { from: r.period.from, to: r.period.to }
    }
    opened.value = 0
    error.value = ''
  } catch (e) { if (mine()) error.value = t('tj.error', { msg: (e as Error).message }) } finally { if (mine()) loading.value = false }
}
watch(() => route.fullPath, () => { if (route.path === '/merchant/stats') void load() }, { immediate: true })
watch(period, p => { custom.value = p === 'custom' })

const amt = (v: number | null | undefined) => (v != null ? money(v, cur.value) : '—')
// TJ1: against the days before, worded by the period
const prevWord = computed(() => (per.value ? t('tj.prev.' + per.value.period, { n: per.value.days }) : ''))
function change(now: number, before: number) {
  const pct = changePct(now, before)
  if (pct == null) return null
  // tone: the same as before is neither better nor worse (review R11 F17-11)
  return { up: pct > 0, flat: pct === 0, text: pct === 0 ? t('tj.flat') : t(pct > 0 ? 'tj.up' : 'tj.down', { pct: Math.abs(pct).toFixed(1) }) }
}
// the store's time: 12-22 12:41
const at = (iso: string) => new Date(iso).toLocaleString('sv-SE', { timeZone: per.value?.timezone, hour12: false }).slice(5, 16)

// ---- 概况 ----
const ov = computed(() => overview.value)
const totalChange = computed(() => (ov.value && ov.value.total != null && ov.value.prev_total != null ? change(ov.value.total, ov.value.prev_total) : null))
const countChange = computed(() => (ov.value && !ov.value.money ? change(ov.value.count, ov.value.prev_count) : null))
const servesText = computed(() => (ov.value?.serves ?? []).map(x => `${t('tj.o.serve.' + x.key)} ${x.count}`).join(' · '))
const lostText = computed(() => {
  const o = ov.value
  if (!o) return ''
  const parts = o.lost != null ? [t('tj.o.lost_waste'), t('tj.o.lost_fail', { n: o.fail_orders })] : []
  if (o.refunds != null) parts.push(t('tj.o.lost_refund', { v: amt(o.refunds) }))
  return parts.join(' · ')
})
const daySeries = computed<ChartSeries[]>(() => {
  const o = ov.value
  const ds = o?.days ?? []
  return [{ key: 'takings', label: o?.money ? t('tj.o.chart') : t('tj.o.chart_n'), color: '#c9972b',
    values: ds.map(d => (o?.money ? d.amount ?? 0 : d.count)) }]
})
const dayTimes = computed(() => (ov.value?.days ?? []).map(d => d.key + 'T00:00:00'))
const dayFormat = (v: number) => (ov.value?.money ? money(Math.round(v), cur.value).replace(/[.,]00$/, '') : String(Math.round(v)))
const allItems = ref(false)
const shownItems = computed(() => (allItems.value ? ov.value?.items ?? [] : (ov.value?.items ?? []).slice(0, 10)))

// ---- 报损 ----
const costs = computed(() => !!waste.value?.costs)
const wasteChange = computed(() => (waste.value && waste.value.total != null && waste.value.prev_total != null ? change(waste.value.total, waste.value.prev_total) : null))
const docsN = computed(() => (waste.value?.reasons ?? []).filter(x => x.reason.id).reduce((s, x) => s + x.n, 0))
const ofBuys = computed(() => {
  const w = waste.value
  return w && w.total != null && w.purchases ? sharePct(w.total, w.purchases) : null
})
const transit = computed(() => (waste.value?.days ?? []).some(d => d.transit))
// gold, red, blue, green: checked for colour blindness against the white panel (dataviz validate_palette)
const series = computed<ChartSeries[]>(() => {
  const ds = waste.value?.days ?? []
  const s: ChartSeries[] = [
    { key: 'docs', label: t('tj.w.s.docs'), color: '#c9972b', values: ds.map(d => d.docs) },
    { key: 'fail', label: t('tj.w.s.fail'), color: '#d0583f', values: ds.map(d => d.fail) },
    { key: 'void', label: t('tj.w.s.void'), color: '#4f86c6', values: ds.map(d => d.void) },
  ]
  if (transit.value) s.push({ key: 'transit', label: t('tj.w.s.transit'), color: '#6f8f4a', values: ds.map(d => d.transit) })
  return s
})
const times = computed(() => (waste.value?.days ?? []).map(d => d.day + 'T00:00:00'))
const chartFormat = (v: number) => (costs.value ? money(Math.round(v), cur.value).replace(/[.,]00$/, '') : String(Math.round(v)))
const top = computed(() => Math.max(1, ...(waste.value?.reasons ?? []).map(x => Math.abs(costs.value ? x.amount ?? 0 : x.n))))
const width = (x: StatsReasonRow) => Math.max(2, Math.round((Math.abs(costs.value ? x.amount ?? 0 : x.n) * 100) / top.value)) + '%'
const barClass = (x: StatsReasonRow) => (x.reason.code === 'failed_delivery' ? 'fail' : x.reason.code === 'void' ? 'void' : x.reason.code === 'transit' ? 'transit' : '')
const countText = (x: StatsReasonRow) => t(x.reason.code === 'void' ? 'tj.w.n_portions' : x.reason.code === 'failed_delivery' || x.reason.code === 'swap_remake' ? 'tj.w.n_orders' : 'tj.w.n_docs', { n: x.n })
const othersText = computed(() => (waste.value?.others ?? []).map(x => `${reasonName(x.reason)} ${costs.value ? amt(x.amount) : t('tj.w.n_docs', { n: x.n })}`).join(' · '))
// a reason's row opened: its wastes of these days
const opened = ref(0)
const docs = ref<StatsWasteDocs | null>(null)
// why the opened row has no wastes to show (review R11 F17-12: it used to stay on "…")
const docsError = ref('')
const docsTurn = latest()
async function openReason(x: StatsReasonRow) {
  if (!x.reason.id) return
  if (opened.value === x.reason.id) { opened.value = 0; return }
  opened.value = x.reason.id
  docs.value = null; docsError.value = ''
  const mine = docsTurn.next()
  try {
    const r = await get<StatsWasteDocs>(`${base}/stats/waste/docs?reason=${x.reason.id}&${q.value}`)
    if (mine()) docs.value = r
  } catch (e) { if (mine()) docsError.value = t('tj.error', { msg: (e as Error).message }) }
}
// a quantity in its base unit, grouped: 7,200 ml
const qty = (milli: number, unit: string) => `${(milli / 1000).toLocaleString(intlTag(), { maximumFractionDigits: 3 })} ${unitLabel(unit)}`

// ---- 送失败 ----
const f = computed(() => failed.value)
const failShare = computed(() => (f.value ? sharePct(f.value.orders, f.value.out) : null))
const failChange = computed(() => (f.value ? change(f.value.fails, f.value.prev_fails) : null))
const failTop = computed(() => Math.max(1, ...(f.value?.reasons ?? []).map(x => x.n)))
const codeText = (code: string, words?: string) => {
  const c = code && code !== 'other' ? t('sb.code.' + code) : ''
  return [c, words].filter(Boolean).join(' · ') || t('sb.code.other')
}
const whoName = (w: { name: string; kind: string }) => (w.kind === 'courier' ? t('tj.f.courier', { name: w.name }) : w.name)
const resultText = (r: StatsFailed['rows'][number]) => r.result === 'closed' ? t(r.fault ? 'tj.f.r.closed_' + r.fault : 'tj.f.r.closed') : t('tj.f.r.' + r.result)
const resultPill = (r: StatsFailed['rows'][number]) => r.result === 'closed' ? (r.fault === 'store' ? 'warn' : 'bad') : r.result === 'delivered' ? 'ok' : r.result === 'again' ? 'info' : 'warn'
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page tj" data-testid="stats">
    <div class="ox-head">
      <div><h1>{{ t('tj.nav') }}</h1><p class="ox-sub">{{ t('tj.sub', { store: per?.store ?? '' }) }}</p></div>
      <div class="ox-acts tj-acts">
        <div class="ox-chips tj-chips">
          <button v-for="p in STATS_PERIODS" :key="p" :class="{ on: p === 'custom' ? custom : period === p && !custom }" :data-period="p" @click="pick(p)">{{ t('tj.p.' + p) }}</button>
        </div>
        <select class="tj-pick" :value="custom ? 'custom' : period" data-testid="stats-period" @change="pick(($event.target as HTMLSelectElement).value as StatsPeriodKey)">
          <option v-for="p in STATS_PERIODS" :key="p" :value="p">{{ t('tj.p.' + p) }}</option></select>
        <a data-help="stats-export" class="btn small" :href="exportHref" download data-testid="stats-export">⬇ {{ t('tj.excel') }}</a>
      </div>
    </div>
    <div v-if="custom" class="ox-tools tj-days">
      <input v-model="days.from" type="date" :max="days.to || undefined" data-testid="stats-from" @change="setDays" />
      <span class="muted">{{ t('tj.to') }}</span>
      <input v-model="days.to" type="date" :min="days.from || undefined" data-testid="stats-to" @change="setDays" />
    </div>
    <div class="ox-tabs" role="tablist">
      <button type="button" role="tab" :class="{ on: tab === 'overview' }" data-testid="stats-tab-overview" @click="setTab('overview')">{{ t('tj.tab.overview') }}</button>
      <button data-help="stats-waste" type="button" role="tab" :class="{ on: tab === 'waste' }" data-testid="stats-tab-waste" @click="setTab('waste')">{{ t('tj.tab.waste') }}</button>
      <button type="button" role="tab" :class="{ on: tab === 'failed' }" data-testid="stats-tab-failed" @click="setTab('failed')">{{ t('tj.tab.failed') }}</button>
      <span v-if="per" class="end small muted" data-testid="stats-days">{{ t('tj.days', { from: per.from, to: per.to }) }}</span>
    </div>
    <div v-if="error" class="banner bad" data-testid="stats-error">{{ error }}</div>

    <!-- 概况 -->
    <template v-if="tab === 'overview' && ov">
      <p v-if="!ov.money" class="banner warnish small">{{ t('tj.o.no_money') }}</p>
      <div class="ox-stats" data-testid="stats-overview-tiles">
        <div v-if="ov.money" class="ox-stat"><span class="l">{{ t('tj.o.total') }}</span>
          <b class="v" data-testid="stats-total">{{ amt(ov.total) }}</b>
          <span class="s"><template v-if="totalChange"><span :class="totalChange.flat ? '' : totalChange.up ? 'good' : 'bad'">{{ totalChange.text }}</span>
            {{ t('tj.before', { cmp: prevWord, v: amt(ov.prev_total) }) }} · </template>{{ t('tj.o.same') }}</span></div>
        <div class="ox-stat"><span class="l">{{ t('tj.o.orders') }}</span>
          <b class="v" data-testid="stats-orders">{{ t('tj.o.orders_v', { n: ov.count.toLocaleString(intlTag()) }) }}</b>
          <span v-if="servesText" class="s">{{ servesText }}</span>
          <span v-if="countChange" class="s"><span :class="countChange.flat ? '' : countChange.up ? 'good' : 'bad'">{{ countChange.text }}</span>
            {{ t('tj.before', { cmp: prevWord, v: t('tj.o.orders_v', { n: ov.prev_count }) }) }}</span></div>
        <div v-if="ov.money" class="ox-stat"><span class="l">{{ t('tj.o.average') }}</span>
          <b class="v" data-testid="stats-average">{{ amt(ov.average) }}</b><span class="s">{{ t('tj.o.average_s') }}</span></div>
        <div class="ox-stat"><span class="l">{{ t('tj.o.lost') }}</span>
          <b class="v" data-testid="stats-lost">{{ ov.lost != null ? amt(ov.lost) : t('tj.o.lost_fail', { n: ov.fail_orders }) }}</b>
          <span v-if="lostText" class="s">{{ lostText }}</span></div>
      </div>
      <section class="ox-panel tj-chart" data-testid="stats-overview-chart">
        <div class="ox-panel-h"><h2>{{ ov.money ? t('tj.o.chart') : t('tj.o.chart_n') }}</h2></div>
        <Chart kind="bars" :times="dayTimes" :step-seconds="86400" :series="daySeries" :format="dayFormat" :height="200" :min-max="ov.money ? 10000 : 4"
          :label="ov.money ? t('tj.o.chart') : t('tj.o.chart_n')" :empty-text="t('tj.o.none_days')" :time-head="t('tj.w.day')" />
      </section>
      <div class="tj-cols">
        <section class="ox-panel" data-testid="stats-overview-items">
          <div class="ox-panel-h"><h2>{{ t('tj.o.items') }}</h2><span v-if="ov.money" class="small muted">{{ t('tj.o.items_hint') }}</span></div>
          <div v-if="!ov.items.length" class="ox-empty">{{ t('tj.o.no_items') }}</div>
          <table v-else class="data">
            <thead><tr><th>{{ t('tj.o.col.good') }}</th><th class="right">{{ t('tj.o.col.qty') }}</th><th v-if="ov.money" class="right">{{ t('tj.o.col.sales') }}</th></tr></thead>
            <tbody><tr v-for="x in shownItems" :key="x.item_id + x.name" :data-item="x.name">
              <td><span v-if="x.code" class="ox-code">{{ x.code }}</span> {{ x.name }}</td>
              <td class="right" :data-label="t('tj.o.col.qty')">{{ x.qty.toLocaleString(intlTag()) }}</td>
              <td v-if="ov.money" class="right ox-money" :data-label="t('tj.o.col.sales')">{{ amt(x.amount) }}</td></tr></tbody>
          </table>
          <button v-if="ov.items.length > 10" type="button" class="btn link small" data-testid="stats-items-all" @click="allItems = !allItems">
            {{ allItems ? t('tj.o.items_less') : t('tj.o.items_all', { n: ov.items.length }) }}</button>
        </section>
        <section class="ox-panel" data-testid="stats-overview-channels">
          <div class="ox-panel-h"><h2>{{ t('tj.o.channels') }}</h2></div>
          <div v-if="!ov.channels.length" class="ox-empty">{{ t('tj.o.none_days') }}</div>
          <table v-else class="data">
            <thead><tr><th>{{ t('tj.o.col.channel') }}</th><th class="right">{{ t('tj.o.col.n') }}</th><th v-if="ov.money" class="right">{{ t('tj.o.col.total') }}</th></tr></thead>
            <tbody><tr v-for="x in ov.channels" :key="x.key" :data-channel="x.key"><td>{{ t('ls.sa.ch.' + x.key) }}</td>
              <td class="right" :data-label="t('tj.o.col.n')">{{ x.count.toLocaleString(intlTag()) }}</td>
              <td v-if="ov.money" class="right ox-money" :data-label="t('tj.o.col.total')">{{ amt(x.amount) }}</td></tr></tbody>
          </table>
        </section>
      </div>
      <p class="small muted">{{ t('tj.o.note') }}</p>
    </template>

    <!-- 报损 -->
    <template v-if="tab === 'waste' && waste">
      <p v-if="!waste.stock" class="banner warnish small" data-testid="stats-no-stock">{{ t('tj.w.no_stock') }}</p>
      <p v-else-if="!costs" class="banner warnish small">{{ t('tj.no_costs') }}</p>
      <div v-if="waste.stock" class="ox-stats" data-testid="stats-waste-tiles">
        <div class="ox-stat"><span class="l">{{ costs ? t('tj.w.total') : t('tj.w.total_n') }}</span>
          <b class="v" data-testid="stats-waste-total">{{ costs ? amt(waste.total) : docsN }}</b>
          <span v-if="wasteChange" class="s"><span :class="wasteChange.flat ? '' : wasteChange.up ? 'up' : 'dn'">{{ wasteChange.text }}</span> {{ t('tj.before', { cmp: prevWord, v: amt(waste.prev_total) }) }}</span></div>
        <div v-if="costs" class="ox-stat"><span class="l">{{ t('tj.w.share') }}</span>
          <b class="v" data-testid="stats-waste-share">{{ ofBuys != null ? ofBuys.toFixed(1) + '%' : '—' }}</b>
          <span class="s">{{ waste.purchases ? t('tj.w.share_s', { v: amt(waste.purchases) }) : t('tj.w.no_buy') }}</span></div>
        <div class="ox-stat"><span class="l">{{ t('tj.w.fail') }}</span>
          <b class="v" data-testid="stats-waste-fail">{{ costs ? amt(waste.fail.amount) : t('tj.w.n_orders', { n: waste.fail.n }) }}</b>
          <span class="s">{{ t('tj.w.fail_s', { n: waste.fail.n, w: waste.fail.wasted, b: waste.fail.back }) }}</span></div>
        <div class="ox-stat"><span class="l">{{ t('tj.w.void') }}</span>
          <b class="v" data-testid="stats-waste-void">{{ costs ? amt(waste.voids.amount) : t('tj.w.n_portions', { n: waste.voids.n }) }}</b>
          <span class="s">{{ t('tj.w.void_s', { n: waste.voids.n }) }}</span></div>
      </div>
      <div v-if="waste.goods" class="ox-stats" data-testid="stats-goods">
        <div class="ox-stat"><span class="l">{{ t('tj.w.g.fail') }}</span><b class="v">{{ amt(waste.goods.fail_value) }}</b>
          <span class="s">{{ t('tj.w.g.fail_s', { n: waste.goods.fail_orders, p: waste.goods.fail_portions }) }}<template v-if="waste.goods.fail_value != null"> · {{ t('tj.w.g.at_price') }}</template></span></div>
        <div class="ox-stat"><span class="l">{{ t('tj.w.g.void') }}</span><b class="v">{{ amt(waste.goods.void_value) }}</b>
          <span class="s">{{ t('tj.w.g.void_s', { p: waste.goods.void_portions }) }}<template v-if="waste.goods.void_value != null"> · {{ t('tj.w.g.at_price') }}</template></span></div>
      </div>

      <template v-if="waste.stock">
        <section class="ox-panel tj-chart" data-testid="stats-waste-chart">
          <div class="ox-panel-h"><h2>{{ costs ? t('tj.w.chart') : t('tj.w.chart_n') }}</h2></div>
          <Chart kind="bars" :times="times" :step-seconds="86400" :series="series" :format="chartFormat" :height="200" :min-max="costs ? 10000 : 4"
            :label="costs ? t('tj.w.chart') : t('tj.w.chart_n')" :empty-text="t('tj.w.none_days')" :time-head="t('tj.w.day')" />
        </section>

        <div class="tj-cols">
          <section class="ox-panel" data-testid="stats-waste-reasons">
            <div class="ox-panel-h"><h2>{{ t('tj.w.by_reason') }}</h2><span class="small muted">{{ t('tj.w.by_reason_hint') }}</span></div>
            <div v-if="!waste.reasons.length" class="ox-empty">{{ t('tj.w.none') }}</div>
            <table v-else class="data tj-reasons">
              <thead><tr><th>{{ t('tj.w.col.reason') }}</th><th class="right">{{ t('tj.w.col.n') }}</th><th v-if="costs" class="right">{{ t('tj.w.col.amount') }}</th><th class="barcol"></th></tr></thead>
              <tbody>
                <template v-for="x in waste.reasons" :key="x.reason.id + x.reason.code">
                  <tr :class="{ click: !!x.reason.id, hl: x.reason.code === 'failed_delivery', picked: opened && opened === x.reason.id }"
                    :data-reason="x.reason.code || x.reason.name" @click="openReason(x)">
                    <td><b v-if="x.reason.code === 'failed_delivery'">{{ reasonName(x.reason) }}</b><span v-else>{{ reasonName(x.reason) }}</span>
                      <span v-if="x.reason.code === 'failed_delivery' && (waste.fail.customer || waste.fail.store)" class="small muted gap">
                        {{ t('tj.w.fault', { c: waste.fail.customer, s: waste.fail.store }) }}</span></td>
                    <td class="right" :data-label="t('tj.w.col.n')">{{ countText(x) }}</td>
                    <td v-if="costs" class="right ox-money" :data-label="t('tj.w.col.amount')">{{ amt(x.amount) }}</td>
                    <td class="barcol"><span class="track"><i :class="barClass(x)" :style="{ width: width(x) }"></i></span></td>
                  </tr>
                  <tr v-if="opened && opened === x.reason.id" class="docs" data-testid="stats-waste-docs"><td :colspan="costs ? 4 : 3">
                    <div v-if="docsError" class="small" style="color: var(--bad)" data-testid="stats-waste-docs-error">{{ docsError }}</div>
                    <div v-else-if="!docs" class="small muted">…</div>
                    <div v-else-if="!docs.wastes.length" class="small muted">{{ t('tj.w.docs_none') }}</div>
                    <template v-else>
                      <router-link v-for="w in docs.wastes" :key="w.id" class="doc" :to="{ path: '/merchant/stock/waste', query: { doc: String(w.id) } }" :data-doc="w.no">
                        <span class="ox-code">{{ w.no }}</span><span class="grow">{{ wasteWhat(w) }}<span v-if="w.order" class="muted"> · {{ w.order.no }}</span></span>
                        <span v-if="w.status === 'voided'" class="ox-pill plain">{{ t('tj.w.voided') }}</span>
                        <span v-if="costs" class="ox-money">{{ amt(w.total) }}</span><span class="muted small">{{ at(w.posted_at ?? w.created_at) }} · {{ w.by }}</span></router-link>
                      <div v-if="docs.wastes.length >= 200" class="small muted">{{ t('tj.w.docs_more', { n: 200 }) }}</div>
                    </template>
                  </td></tr>
                </template>
              </tbody>
            </table>
            <p v-if="waste.others.length" class="small muted tj-others" data-testid="stats-waste-others">{{ t('tj.w.others', { list: othersText }) }}<br>{{ t('tj.w.others_stock') }}</p>
          </section>
          <div class="tj-side">
            <section class="ox-panel" data-testid="stats-waste-items">
              <div class="ox-panel-h"><h2>{{ t('tj.w.items') }}</h2></div>
              <div v-if="!waste.items.length" class="ox-empty">{{ t('tj.w.none') }}</div>
              <table v-else class="data">
                <thead><tr><th>{{ t('tj.w.col.item') }}</th><th class="right">{{ t('tj.w.col.qty') }}</th><th v-if="costs" class="right">{{ t('tj.w.col.amount') }}</th></tr></thead>
                <tbody><tr v-for="x in waste.items" :key="x.stock_item_id" :data-stock="x.name">
                  <td>{{ x.name }}</td><td class="right" :data-label="t('tj.w.col.qty')">{{ qty(x.qty, x.unit) }}</td>
                  <td v-if="costs" class="right ox-money" :data-label="t('tj.w.col.amount')">{{ amt(x.amount) }}</td></tr></tbody>
              </table>
            </section>
            <section class="ox-panel" data-testid="stats-waste-people">
              <div class="ox-panel-h"><h2>{{ t('tj.w.people') }}</h2></div>
              <div v-if="!waste.people.length" class="ox-empty">{{ t('tj.w.none') }}</div>
              <table v-else class="data">
                <thead><tr><th>{{ t('tj.w.col.person') }}</th><th class="right">{{ t('tj.w.col.docs') }}</th><th v-if="costs" class="right">{{ t('tj.w.col.amount') }}</th></tr></thead>
                <tbody><tr v-for="x in waste.people" :key="x.name"><td>{{ x.name || '—' }}</td><td class="right" :data-label="t('tj.w.col.docs')">{{ x.n }}</td>
                  <td v-if="costs" class="right ox-money" :data-label="t('tj.w.col.amount')">{{ amt(x.amount) }}</td></tr></tbody>
              </table>
            </section>
          </div>
        </div>
      </template>
    </template>

    <!-- 送失败 -->
    <template v-if="tab === 'failed' && f">
      <p v-if="!f.money" class="banner warnish small">{{ t('tj.no_money') }}</p>
      <div class="ox-stats" data-testid="stats-failed-tiles">
        <div class="ox-stat"><span class="l">{{ t('tj.f.fails') }}</span><b class="v" data-testid="stats-failed-n">{{ t('tj.f.fails_v', { n: f.fails }) }}</b>
          <span class="s">{{ failShare != null ? t('tj.f.fails_s', { n: f.orders, pct: failShare.toFixed(1), out: f.out }) : t('tj.f.fails_s0', { n: f.orders }) }}</span>
          <span v-if="failChange" class="s"><span :class="failChange.flat ? '' : failChange.up ? 'up' : 'dn'">{{ failChange.text }}</span> {{ t('tj.before', { cmp: prevWord, v: t('tj.f.fails_v', { n: f.prev_fails }) }) }}</span></div>
        <div class="ox-stat"><span class="l">{{ t('tj.f.delivered') }}</span><b class="v ok" data-testid="stats-failed-delivered">{{ t('tj.f.orders_v', { n: f.delivered }) }}</b>
          <span class="s">{{ t('tj.f.delivered_s', { a: f.again, o: f.open }) }}</span></div>
        <div class="ox-stat"><span class="l">{{ t('tj.f.closed') }}</span><b class="v red" data-testid="stats-failed-closed">{{ t('tj.f.orders_v', { n: f.closed }) }}</b>
          <span class="s">{{ t('tj.f.closed_s', { c: f.closed_customer, s: f.closed_store }) }}</span></div>
        <div v-if="f.money || f.costs" class="ox-stat"><span class="l">{{ t('tj.f.money') }}</span>
          <b class="v" data-testid="stats-failed-kept">{{ f.money ? amt(f.kept) : amt(f.wasted) }}</b>
          <span class="s">{{ f.money ? t('tj.f.money_s', { back: amt(f.gave_back), waste: amt(f.wasted) }) : t('tj.f.money_s_waste', { waste: amt(f.wasted) }) }}</span></div>
      </div>
      <div v-if="!f.fails" class="ox-empty ox-panel" data-testid="stats-failed-none">{{ t('tj.f.none') }}</div>
      <template v-else>
        <div class="tj-cols">
          <section class="ox-panel" data-testid="stats-failed-reasons">
            <div class="ox-panel-h"><h2>{{ t('tj.f.by_reason') }}</h2></div>
            <table class="data tj-reasons">
              <thead><tr><th>{{ t('tj.f.col.reason') }}</th><th class="right">{{ t('tj.f.col.times') }}</th><th class="barcol"></th></tr></thead>
              <tbody><tr v-for="x in f.reasons" :key="x.code" :data-code="x.code"><td>{{ codeText(x.code) }}</td><td class="right" :data-label="t('tj.f.col.times')">{{ x.n }}</td>
                <td class="barcol"><span class="track"><i class="fail" :style="{ width: Math.max(2, Math.round(x.n * 100 / failTop)) + '%' }"></i></span></td></tr></tbody>
            </table>
          </section>
          <section class="ox-panel" data-testid="stats-failed-who">
            <div class="ox-panel-h"><h2>{{ t('tj.f.by_who') }}</h2></div>
            <table class="data">
              <thead><tr><th>{{ t('tj.f.col.who') }}</th><th class="right">{{ t('tj.f.col.fails') }}</th><th class="right">{{ t('tj.f.col.out') }}</th><th class="right">{{ t('tj.f.col.rate') }}</th></tr></thead>
              <tbody><tr v-for="w in f.who" :key="w.kind + w.name" :data-who="w.name"><td>{{ whoName(w) }}</td><td class="right" :data-label="t('tj.f.col.fails')">{{ w.fails }}</td>
                <td class="right" :data-label="t('tj.f.col.out')">{{ w.out }}</td>
                <td class="right" :data-label="t('tj.f.col.rate')">{{ sharePct(w.fails, w.out) != null ? sharePct(w.fails, w.out)!.toFixed(1) + '%' : '—' }}</td></tr></tbody>
            </table>
          </section>
        </div>
        <section class="ox-panel" data-testid="stats-failed-rows">
          <div class="ox-panel-h"><h2>{{ t('tj.f.rows') }}</h2><span class="small muted">{{ t('tj.f.rows_hint') }}</span></div>
          <div class="ox-scroll"><table class="data">
            <thead><tr><th>{{ t('tj.f.col.at') }}</th><th>{{ t('tj.f.col.order') }}</th><th>{{ t('tj.f.col.who') }}</th><th>{{ t('tj.f.col.reason') }}</th>
              <th>{{ t('tj.f.col.result') }}</th><th v-if="f.money" class="right">{{ t('tj.f.col.kept') }}</th><th class="right">{{ t('tj.f.col.waste') }}</th></tr></thead>
            <tbody><tr v-for="(r, i) in f.rows" :key="i" :data-order="r.no" :data-result="r.result">
              <td class="nowrap">{{ at(r.at) }}</td>
              <td :data-label="t('tj.f.col.order')"><router-link class="ox-code" :to="`/merchant/orders?order=${r.order_id}`" data-testid="stats-failed-order">{{ r.no }}</router-link></td>
              <td :data-label="t('tj.f.col.who')">{{ whoName({ name: r.who, kind: r.kind }) }}</td>
              <td :data-label="t('tj.f.col.reason')">{{ codeText(r.code, r.words) }}</td>
              <td :data-label="t('tj.f.col.result')"><span class="ox-pill" :class="resultPill(r)">{{ resultText(r) }}</span></td>
              <td v-if="f.money" class="right ox-money" :data-label="t('tj.f.col.kept')">{{ r.kept != null ? amt(r.kept) : '—' }}</td>
              <td class="right" :data-label="t('tj.f.col.waste')"><template v-if="r.waste_id">
                <span v-if="r.waste != null" class="ox-money">{{ amt(r.waste) }}</span>
                <router-link class="small gap" :to="{ path: '/merchant/stock/waste', query: { doc: String(r.waste_id) } }" data-testid="stats-failed-waste">{{ r.waste_no }}</router-link></template>
                <span v-else>—</span></td>
            </tr></tbody>
          </table></div>
          <div v-if="f.rows.length >= 500" class="small muted">{{ t('tj.f.more', { n: 500 }) }}</div>
        </section>
      </template>
    </template>
    <div v-if="loading && !overview && !waste && !failed" class="ox-empty">…</div>
  </div>
  </div>
</template>

<style scoped>
.tj { display: grid; gap: 14px; }
.tj-acts { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.tj-pick { display: none; }
.tj-days { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.ox-stat .up { color: #b42318; font-weight: 700; }
.ox-stat .dn { color: #2f7a2a; font-weight: 700; }
.ox-stat .v.ok { color: #2f7a2a; }
/* takings and orders going up is good news, waste and failures going up is not */
.ox-stat .good { color: #2f7a2a; font-weight: 700; }
.ox-stat .bad { color: #b42318; font-weight: 700; }
.tj-cols { display: grid; grid-template-columns: minmax(0, 1.3fr) minmax(0, 1fr); gap: 14px; align-items: start; }
.tj-side { display: grid; gap: 14px; }
.tj-reasons .barcol { width: 32%; }
.tj-reasons tr.hl td { background: #fdf4dd; }
.tj-reasons tr.click { cursor: pointer; }
.track { display: block; height: 10px; background: #f1e8da; border-radius: 5px; overflow: hidden; }
.track i { display: block; height: 100%; background: #c9972b; border-radius: 5px; }
.track i.fail { background: #d0583f; }
.track i.void { background: #4f86c6; }
.track i.transit { background: #6f8f4a; }
tr.docs td { background: #fdfaf4; }
.doc { display: flex; flex-wrap: wrap; gap: 4px 10px; align-items: center; padding: 6px 0; border-bottom: 1px dashed #eadfce; color: inherit; text-decoration: none; }
.doc:last-child { border-bottom: 0; }
.doc .grow { flex: 1 1 160px; min-width: 0; }
.tj-others { margin: 10px 0 0; }
.gap { margin-inline-start: 6px; }
/* the chart: the admin's look, on the warm panel */
.tj-chart :deep(.chart) { position: relative; min-width: 0; }
.tj-chart :deep(svg) { display: block; max-width: 100%; outline: none; touch-action: pan-y; }
.tj-chart :deep(svg:focus-visible) { outline: 2px solid var(--brand); outline-offset: 2px; border-radius: 6px; }
.tj-chart :deep(.legend) { display: flex; flex-wrap: wrap; gap: 6px 14px; font-size: 12.5px; color: var(--muted); margin-bottom: 4px; }
.tj-chart :deep(.legend i) { display: inline-block; width: 10px; height: 10px; border-radius: 3px; margin-inline-end: 5px; vertical-align: -1px; }
.tj-chart :deep(.grid line) { stroke: #f0e6d8; stroke-width: 1; }
.tj-chart :deep(text) { font-size: 11px; fill: var(--muted); font-variant-numeric: tabular-nums; }
.tj-chart :deep(text.none) { font-size: 13px; }
.tj-chart :deep(.wash) { fill: #2f1810; fill-opacity: .06; }
.tj-chart :deep(.tip) { position: absolute; top: 26px; background: #fff; border: 1px solid var(--line); border-radius: 8px; box-shadow: 0 4px 14px rgba(0,0,0,.12);
  padding: 7px 10px; font-size: 12.5px; pointer-events: none; white-space: nowrap; z-index: 5; }
.tj-chart :deep(.tip .when) { color: var(--muted); margin-bottom: 3px; font-variant-numeric: tabular-nums; }
.tj-chart :deep(.tip .r) { display: flex; align-items: center; gap: 6px; }
.tj-chart :deep(.tip .r i) { width: 10px; height: 10px; border-radius: 3px; flex: none; }
.tj-chart :deep(.tip .r b) { font-variant-numeric: tabular-nums; min-width: 44px; }
.tj-chart :deep(.tip .r span) { color: var(--muted); }
@media (max-width: 860px) {
  .tj-cols { grid-template-columns: minmax(0, 1fr); }
  .tj-chips { display: none; }
  .tj-pick { display: block; flex: 1 1 auto; }
  .tj-acts > .btn { flex: 0 0 auto; }
  .tj-reasons .barcol { display: none; }
}
</style>

<script setup lang="ts">
// Finance → shift report (docs/SHIFT_DESIGN.md §6): one shift day with its
// shifts side by side, and a period's sales by shift. Sales go by when the
// order was placed, takings by when the money came in; the shifts (and the
// time outside them) add up to the day.
import '../packs'
import './parcel/parcelAftersale'
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import '../officeStrings'
import '../bills'
import '../orderTypes'
import '../stored'
import { get } from '../api'
import { latest } from '../retry'
import { channelName } from '../checkout'
import { locale, money, t } from '../i18n'
import { platformName } from '../platforms'
import { session } from '../session'
import type { PayChannel } from '../types'
import '../orderKind'
import { OUTSIDE_COLOR, loadWorkShifts, workShifts, type ShiftColumn, type ShiftDayReport, type ShiftRangeReport, type ShiftRangeShift, type ShiftTakingsRow } from '../workShifts'
import './staff/strings'
import './request/moneyStrings'
import '../stockPay'
import '../riderFloat'
import '../change'
import '../overpaid'
import { addDays, addMonths, clock, dayOf, hm, monthEnd, monthStart, weekday } from './staff/time'
import { brandsHere, multiBrand, useBrandPick } from '../brands'
import BrandSeg from './brands/BrandSeg.vue'
import ShiftCountSheet from './ShiftCountSheet.vue'

const route = useRoute(), router = useRouter()
const bid = session.branchId!
const tz = ref(workShifts.value?.timezone ?? 'Asia/Manila')
const mode = computed(() => route.query.mode === 'range' ? 'range' : 'day')
const day = ref(''), from = ref(''), to = ref('')
type Preset = 'week' | 'month' | 'last_month' | 'custom'
const preset = ref<Preset>('month')
const rep = ref<ShiftDayReport | null>(null)
const range = ref<ShiftRangeReport | null>(null)
const error = ref(''), sel = ref<number | null>(null)
const today = computed(() => dayOf(Date.now(), tz.value))

function choose(p: Preset) {
  const d = today.value
  preset.value = p
  if (p === 'week') { from.value = addDays(d, -6); to.value = d }
  else if (p === 'month') { from.value = monthStart(d); to.value = d }
  else if (p === 'last_month') { from.value = addMonths(d, -1); to.value = monthEnd(addMonths(d, -1)) }
}
const { pick: brandPick } = useBrandPick('shifts', brandsHere, true)
const bq = () => brandPick.value ? `&brand=${brandPick.value}` : ''
const base = `/merchant/branches/${bid}/shift-report`
// only the last read counts: an answer for the day or period picked before
// does not land under the one picked now (review 58fcf7d M15)
const reads = latest()
async function load() {
  error.value = ''
  const fresh = reads.next()
  try {
    if (mode.value === 'day') {
      if (!day.value) return
      const r = await get<ShiftDayReport>(`${base}/day?day=${day.value}${bq()}`)
      if (!fresh()) return
      tz.value = r.timezone
      rep.value = r
      if (sel.value !== null && !r.shifts.some(c => c.id === sel.value)) sel.value = null
    } else {
      if (!from.value || !to.value || from.value > to.value) return
      const r = await get<ShiftRangeReport>(`${base}/range?from=${from.value}&to=${to.value}${bq()}`)
      if (fresh()) range.value = r
    }
  } catch (e) { if (fresh()) error.value = (e as Error).message }
}
onMounted(async () => {
  // "today" is the store's day, so its time zone comes first
  if (!workShifts.value) await loadWorkShifts(bid)
  if (workShifts.value) tz.value = workShifts.value.timezone
  // before the first shift starts, the running shift day is still yesterday's
  day.value = typeof route.query.day === 'string' && /^\d{4}-\d\d-\d\d$/.test(route.query.day) ? route.query.day
    : workShifts.value?.now?.shift_day ?? today.value
  choose('month') // the days set, the watch below reads them
})
watch([day, from, to, mode, brandPick], () => { void load() })
const setMode = (k: 'day' | 'range') => router.replace({ query: k === 'range' ? { mode: k } : {} })
function seeDay(d: string) { day.value = d; sel.value = null; void router.replace({ query: {} }) }

const cur = computed(() => rep.value?.currency ?? range.value?.currency ?? 'PHP')
const m = (v: number) => money(v, cur.value)
const neg = (v: number) => v ? '−' + m(v) : m(0)
const exportHref = computed(() => mode.value === 'day'
  ? `/api/v1${base}/day?day=${day.value}${bq()}&format=xlsx&lang=${locale.value}`
  : `/api/v1${base}/range?from=${from.value}&to=${to.value}${bq()}&format=xlsx&lang=${locale.value}`)

// ---- one day ----
const cols = computed(() => rep.value?.shifts ?? [])
const colName = (c: { id: number; name: string }) => c.id === -1 ? t('ws.outside') : c.id === 0 ? t('wr.whole_day') : c.name
const colColor = (c: { id: number; color: string }) => c.id > 0 ? c.color : OUTSIDE_COLOR
const stamp = (iso: string) => `${dayOf(iso, tz.value).slice(5)} ${clock(iso, tz.value)}`
const avg = (c: ShiftColumn) => c.sales.orders ? m(Math.round(c.sales.total / c.sales.orders)) : '—'
const share = (v: number, all: number) => all > 0 ? Math.round(v * 1000 / all) / 10 : 0
const rowKey = (r: ShiftTakingsRow) => `${r.pay_type}-${r.channel_id}-${r.platform_id}`
const rowName = (r: ShiftTakingsRow) => r.pay_type === 'online' ? `${t('ck.pt.online')} · ${channelName({ name: r.name, names: r.names } as PayChannel)}`
  : r.pay_type === 'platform' ? `${t('ck.pt.platform')} · ${platformName(r)}` : t('ck.pt.' + r.pay_type)
const rowOf = (c: ShiftColumn, r: ShiftTakingsRow) => c.takings.rows.find(x => rowKey(x) === rowKey(r))
const typeOf = (c: ShiftColumn, k: string) => c.sales.types.find(x => x.type === k)
// a service order's type is svc_ and where it was booked (docs/ORDER_KIND_DESIGN.md §8.4)
const typeLabel = (k: string) => k.startsWith('svc_') ? t('ok.service_orders') + ' · ' + t('ok.src.' + k.slice(4)) : t('ot.t.' + k)
const picked = computed(() => cols.value.find(c => c.id === sel.value) ?? null)
const counting = ref(false)
const countDiff = (c: { counted: number; expected: number }) => c.counted === c.expected ? t('wc.even')
  : c.counted < c.expected ? t('wc.short', { v: m(c.expected - c.counted) }) : t('wc.over', { v: m(c.counted - c.expected) })
const staffTime = (p: { from: string | null; to: string | null }) => p.from ? `${clock(p.from, tz.value)} – ${p.to ? clock(p.to, tz.value) : t('wr.st.at_work')}` : t('wr.st.no_clock')
const drawerExtra = (c: ShiftColumn) => (c.takings.cash.stored_in ?? 0) - (c.takings.cash.stored_out ?? 0)
const packCash = (c: ShiftColumn) => (c.takings.cash.packs_in ?? 0) - (c.takings.cash.packs_out ?? 0)

// ---- a period ----
const shiftKey = (s: ShiftRangeShift) => s.outside ? '\u0000' : s.name
const rName = (s: ShiftRangeShift) => s.outside ? t('ws.outside') : s.name
const rColor = (s: ShiftRangeShift) => s.outside || !s.color ? OUTSIDE_COLOR : s.color
const daysOn = computed(() => (range.value?.days ?? []).filter(d => d.enabled))
const peak = computed(() => Math.max(1, ...daysOn.value.map(d => d.total)))
const cell = (d: { shifts: ShiftRangeShift[] }, s: ShiftRangeShift) => d.shifts.find(x => shiftKey(x) === shiftKey(s))
const perDay = (v: number) => range.value?.days_on ? m(Math.round(v / range.value.days_on)) : '—'
// the table lists the days that sold something, newest first; the chart has every day
const tableDays = computed(() => (range.value?.days ?? []).filter(d => d.enabled && d.orders > 0).reverse())
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page wr" data-testid="shift-report">
    <div class="ox-head">
      <div><h1>{{ t('wr.nav') }}</h1><p class="ox-sub">{{ t('wr.sub') }}</p></div>
      <div class="ox-acts"><a data-help="wr-export" class="btn" data-testid="wr-export" :href="exportHref" download>{{ t('bl.export') }}</a></div>
    </div>
    <div class="ox-tools ox-chips" style="margin:0">
      <div class="seg" role="tablist">
        <button type="button" role="tab" :class="{ on: mode === 'day' }" data-testid="wr-mode-day" @click="setMode('day')">{{ t('wr.mode_day') }}</button>
        <button type="button" role="tab" :class="{ on: mode === 'range' }" data-testid="wr-mode-range" @click="setMode('range')">{{ t('wr.mode_range') }}</button>
      </div>
      <template v-if="mode === 'day'">
        <span class="daynav">
          <button type="button" class="btn small" :aria-label="t('wr.prev')" data-testid="wr-prev" @click="day = addDays(day, -1)">◀</button>
          <input v-model="day" type="date" :max="today" data-testid="wr-day" />
          <button type="button" class="btn small" :aria-label="t('wr.next')" data-testid="wr-next" :disabled="day >= today" @click="day = addDays(day, 1)">▶</button>
        </span>
        <span v-if="rep?.enabled" class="muted small" data-testid="wr-stretch">{{ t('wr.stretch', { a: stamp(rep.total.from), b: stamp(rep.total.to) }) }}</span>
      </template>
      <template v-else>
        <button v-for="p in (['week', 'month', 'last_month', 'custom'] as Preset[])" :key="p" :class="{ on: preset === p }" :data-preset="p"
          @click="p === 'custom' ? preset = 'custom' : choose(p)">{{ t('bl.p.' + p) }}</button>
        <span v-if="preset === 'custom'" class="custom"><input v-model="from" type="date" :max="to"> ~ <input v-model="to" type="date" :min="from" :max="today"></span>
        <span v-else class="muted small">{{ from }} ~ {{ to }}</span>
      </template>
    </div>
    <div v-if="multiBrand()" class="ox-tools" style="margin:0"><BrandSeg v-model="brandPick" :brands="brandsHere()" all data-testid="wr-brand" /></div>
    <div v-if="error" class="banner bad">{{ error }}</div>

    <!-- one shift day -->
    <template v-if="mode === 'day' && rep">
      <div v-if="!rep.enabled" class="ox-panel ox-empty" data-testid="wr-off">
        <p style="margin:0 0 6px">{{ t(rep.first_day ? 'wr.no_shifts_day' : 'wr.never') }}</p>
        <p v-if="rep.first_day" class="muted small" style="margin:0">{{ t('wr.first_day', { d: rep.first_day }) }}
          <button type="button" class="btn link" @click="seeDay(rep.first_day)">{{ t('wr.see_day') }}</button></p>
        <router-link v-else class="btn small" to="/merchant/settings">{{ t('wr.to_settings') }}</router-link>
      </div>
      <template v-else>
        <div class="wrcards" data-testid="wr-cards">
          <div v-for="c in [...cols, rep.total]" :key="c.id" class="wrcard" :style="{ borderTopColor: colColor(c) }" :data-shift="c.id">
            <div class="row between"><b>{{ colName(c) }}</b>
              <span class="muted small">{{ c.id === 0 ? t('wr.n_shifts', { n: cols.filter(x => x.id > 0).length }) : c.id > 0 ? `${c.start}–${c.end}` : '' }}</span></div>
            <b class="big">{{ m(c.sales.total) }}</b>
            <span class="muted small">{{ t('wr.orders_n', { n: c.sales.orders }) }} · {{ t('wr.avg', { v: avg(c) }) }}<template v-if="c.id >= 0 && c.staff?.length"> · {{ t('wr.staff_n', { n: c.staff.length }) }}</template></span>
            <div class="bar"><i :style="{ width: (c.id === 0 ? 100 : share(c.sales.total, rep.total.sales.total)) + '%', background: colColor(c) }"></i></div>
          </div>
        </div>
        <div class="ox-panel">
          <div class="ox-scroll">
            <table class="data wrtable" data-testid="wr-table">
              <thead><tr><th></th>
                <th v-for="c in cols" :key="c.id" class="r"><i class="dot" :style="{ background: colColor(c) }"></i> {{ colName(c) }}</th>
                <th class="r">{{ t('wr.whole_day') }}</th></tr></thead>
              <tbody>
                <tr class="sec"><td :colspan="cols.length + 2">{{ t('wr.sales_h') }}</td></tr>
                <tr data-row="orders"><td>{{ t('wr.orders') }}</td><td v-for="c in cols" :key="c.id" class="r">{{ c.sales.orders }}</td><td class="r"><b>{{ rep.total.sales.orders }}</b></td></tr>
                <tr data-row="sales"><td>{{ t('wr.sales') }}</td><td v-for="c in cols" :key="c.id" class="r">{{ m(c.sales.total) }}</td><td class="r"><b>{{ m(rep.total.sales.total) }}</b></td></tr>
                <tr data-row="discount"><td>{{ t('wr.discount') }}</td><td v-for="c in cols" :key="c.id" class="r">{{ m(c.sales.discount) }}</td><td class="r"><b>{{ m(rep.total.sales.discount) }}</b></td></tr>
                <tr v-if="rep.total.sales.cancelled" data-row="cancelled"><td>{{ t('wr.cancelled') }}</td><td v-for="c in cols" :key="c.id" class="r">{{ c.sales.cancelled }}</td><td class="r"><b>{{ rep.total.sales.cancelled }}</b></td></tr>
                <tr class="sec"><td :colspan="cols.length + 2">{{ t('wr.takings_h') }}</td></tr>
                <tr v-for="r in rep.total.takings.rows" :key="rowKey(r)" class="sub" :data-row="'pay-' + r.pay_type"><td>{{ rowName(r) }}</td>
                  <td v-for="c in cols" :key="c.id" class="r">{{ m(rowOf(c, r)?.amount ?? 0) }}</td><td class="r">{{ m(r.amount) }}</td></tr>
                <tr data-row="takings"><td>{{ t('wr.takings') }}</td><td v-for="c in cols" :key="c.id" class="r">{{ m(c.takings.total) }}</td><td class="r"><b>{{ m(rep.total.takings.total) }}</b></td></tr>
                <tr data-row="refunds"><td>{{ t('wr.refunds') }}</td><td v-for="c in cols" :key="c.id" class="r" :class="{ neg: c.takings.refunds.total }">{{ neg(c.takings.refunds.total) }}</td>
                  <td class="r" :class="{ neg: rep.total.takings.refunds.total }"><b>{{ neg(rep.total.takings.refunds.total) }}</b></td></tr>
                <tr class="net" data-row="net"><td>{{ t('wr.net') }}</td><td v-for="c in cols" :key="c.id" class="r">{{ m(c.takings.net) }}</td><td class="r"><b>{{ m(rep.total.takings.net) }}</b></td></tr>
                <tr v-if="rep.whole" data-row="drawer"><td>{{ t('wr.expected') }}</td><td v-for="c in cols" :key="c.id" class="r">{{ m(c.takings.cash.expected) }}</td><td class="r"><b>{{ m(rep.total.takings.cash.expected) }}</b></td></tr>
                <tr v-if="rep.whole" data-row="count"><td>{{ t('wr.count_row') }}</td>
                  <td v-for="c in cols" :key="c.id" class="r"><template v-if="c.id > 0">
                    <span v-if="c.count" class="tag" :class="c.count.counted === c.count.expected ? 'ok' : 'warn'">{{ t('wc.counted') }} · {{ countDiff(c.count) }}</span>
                    <span v-else class="tag">{{ t('wc.not_counted') }}</span></template></td>
                  <td class="r"><button data-help="wr-count" type="button" class="btn small" data-testid="wr-count" @click="counting = true">{{ t('wc.count') }}</button></td></tr>
                <tr><td></td><td v-for="c in cols" :key="c.id" class="r"><button type="button" class="btn link" :data-testid="'wr-detail-' + c.id" @click="sel = sel === c.id ? null : c.id">{{ t('wr.detail') }}</button></td><td></td></tr>
              </tbody>
            </table>
          </div>
          <p class="muted small" style="margin:10px 0 0">{{ t('wr.note') }}</p>
        </div>

        <!-- one shift -->
        <div v-if="picked" class="ox-panel stack" data-testid="wr-detail">
          <div class="ox-panel-h" style="margin:0"><i class="dot" :style="{ background: colColor(picked) }"></i>
            <h2>{{ t('wr.detail_of', { name: colName(picked) }) }}</h2>
            <span v-if="picked.id > 0" class="muted small">{{ stamp(picked.from) }} – {{ stamp(picked.to) }}</span>
            <span class="grow"></span><button type="button" class="btn link" @click="sel = null">✕</button></div>
          <div class="ox-stats">
            <div class="ox-stat"><span class="l">{{ t('wr.sales') }}</span><b class="v">{{ m(picked.sales.total) }}</b><small class="s">{{ t('wr.orders_n', { n: picked.sales.orders }) }} · {{ t('wr.avg', { v: avg(picked) }) }}</small></div>
            <div class="ox-stat"><span class="l">{{ t('wr.subtotal') }}</span><b class="v">{{ m(picked.sales.subtotal) }}</b><small class="s">{{ t('wr.discount') }} {{ neg(picked.sales.discount) }}</small></div>
            <div class="ox-stat"><span class="l">{{ t('wr.takings') }}</span><b class="v">{{ m(picked.takings.total) }}</b><small class="s">{{ t('wr.paid_n', { n: picked.takings.count }) }}</small></div>
            <div class="ox-stat"><span class="l">{{ t('wr.net') }}</span><b class="v ok">{{ m(picked.takings.net) }}</b><small class="s">{{ t('wr.refunds') }} {{ neg(picked.takings.refunds.total) }}</small></div>
          </div>
          <div class="cols">
            <div>
              <h3>{{ t('wr.by_type') }}</h3>
              <table class="data"><tbody>
                <tr v-for="x in rep.total.sales.types" :key="x.type"><td>{{ typeLabel(x.type) }}</td><td class="r">{{ t('wr.orders_n', { n: typeOf(picked, x.type)?.orders ?? 0 }) }}</td><td class="r">{{ m(typeOf(picked, x.type)?.total ?? 0) }}</td></tr>
                <tr v-if="!rep.total.sales.types.length"><td class="ox-empty">—</td></tr>
                <tr v-if="picked.sales.cancelled"><td>{{ t('wr.cancelled') }}</td><td class="r">{{ t('wr.orders_n', { n: picked.sales.cancelled }) }}</td><td></td></tr>
              </tbody></table>
            </div>
            <div>
              <h3>{{ t('wr.by_method') }}</h3>
              <table class="data"><tbody>
                <tr v-for="r in picked.takings.rows" :key="rowKey(r)"><td>{{ rowName(r) }}</td><td class="r">{{ t('wr.paid_n', { n: r.count }) }}</td><td class="r">{{ m(r.amount) }}</td></tr>
                <tr v-if="!picked.takings.rows.length"><td class="ox-empty">—</td></tr>
                <tr v-if="picked.takings.stored?.paid"><td>{{ t('wr.stored') }}</td><td></td><td class="r">{{ m(picked.takings.stored.paid) }}</td></tr>
                <tr v-if="picked.takings.packs?.sold_paid" data-testid="wr-packs"><td>{{ t('pk.wr.sold') }}</td><td></td><td class="r">{{ m(picked.takings.packs.sold_paid) }}</td></tr>
                <tr v-if="picked.takings.tips?.total" data-testid="wr-tips"><td>{{ t('pk.wr.tips') }}</td><td></td><td class="r">{{ m(picked.takings.tips.total) }}</td></tr>
              </tbody></table>
            </div>
            <div v-if="rep.whole">
              <h3>{{ t('wr.drawer_h') }}</h3>
              <table class="data"><tbody>
                <tr><td>{{ t('wr.counter') }}</td><td class="r">{{ m(picked.takings.cash.counter) }}</td></tr>
                <tr><td>{{ t('wr.rider') }}</td><td class="r">{{ m(picked.takings.cash.rider_returned) }}</td></tr>
                <tr v-if="picked.takings.cash.change_in" data-testid="wr-change-in"><td>{{ t('zl.rc.change_in') }}</td><td class="r">{{ m(picked.takings.cash.change_in) }}</td></tr>
                <tr><td>{{ t('wr.cash_refund') }}</td><td class="r neg">{{ neg(picked.takings.cash.refunded) }}</td></tr>
                <tr v-if="drawerExtra(picked)"><td>{{ t('wr.stored_cash') }}</td><td class="r">{{ m(drawerExtra(picked)) }}</td></tr>
                <tr v-if="packCash(picked)"><td>{{ t('pk.rc.cash') }}</td><td class="r">{{ m(packCash(picked)) }}</td></tr>
                <tr v-if="picked.takings.cash.overpaid" data-testid="wr-overpaid"><td>{{ t('op.rc.cash') }}</td><td class="r" :class="{ neg: picked.takings.cash.overpaid < 0 }">{{ m(picked.takings.cash.overpaid) }}</td></tr>
                <tr v-if="picked.takings.cash.courier_over" data-testid="wr-courier-over"><td>{{ t('op.c.rc.cash') }}</td><td class="r" :class="{ neg: picked.takings.cash.courier_over < 0 }">{{ m(picked.takings.cash.courier_over) }}</td></tr>
                <tr v-if="picked.takings.cash.courier_fee" data-testid="wr-courier-fee"><td>{{ t('op.c.rc.fee_cash') }}</td><td class="r" :class="{ neg: picked.takings.cash.courier_fee > 0 }">{{ m(-picked.takings.cash.courier_fee) }}</td></tr>
                <tr v-if="picked.takings.cash.tips"><td>{{ t('pk.rc.cash_tips') }}</td><td class="r">{{ m(picked.takings.cash.tips) }}</td></tr>
                <tr v-if="picked.takings.cash.claims_out"><td>{{ t('jy.r.claims_cash') }}</td><td class="r neg">{{ neg(picked.takings.cash.claims_out) }}</td></tr>
                <tr v-if="picked.takings.cash.staff_out"><td>{{ t('jc.r.staff_out') }}</td><td class="r neg" data-testid="wr-staff-out">{{ neg(picked.takings.cash.staff_out) }}</td></tr>
                <tr v-if="picked.takings.cash.staff_in"><td>{{ t('jc.r.staff_in') }}</td><td class="r" data-testid="wr-staff-in">{{ m(picked.takings.cash.staff_in) }}</td></tr>
                <tr v-if="picked.takings.cash.supplier_out"><td>{{ t('jc.r.supplier_out') }}</td><td class="r neg" data-testid="wr-supplier-out">{{ neg(picked.takings.cash.supplier_out) }}</td></tr>
                <tr v-if="picked.takings.cash.supplier_in"><td>{{ t('kc.pr.supplier_in') }}</td><td class="r" data-testid="wr-supplier-in">{{ m(picked.takings.cash.supplier_in) }}</td></tr>
                <tr v-if="picked.takings.cash.float_out"><td>{{ t('rf.r.out') }}</td><td class="r neg" data-testid="wr-float-out">{{ neg(picked.takings.cash.float_out) }}</td></tr>
                <tr v-if="picked.takings.cash.float_in"><td>{{ t('rf.r.in') }}</td><td class="r" data-testid="wr-float-in">{{ m(picked.takings.cash.float_in) }}</td></tr>
                <tr class="net"><td>{{ t('wr.expected') }}</td><td class="r"><b>{{ m(picked.takings.cash.expected) }}</b></td></tr>
              </tbody></table>
            </div>
          </div>
          <div v-if="picked.id > 0" data-testid="wr-staff">
            <h3>{{ t('wr.staff_h') }}</h3>
            <p v-if="!picked.staff?.length" class="muted small" style="margin:0">{{ t('wr.staff_none') }}</p>
            <div v-else class="ox-scroll"><table class="data">
              <thead><tr><th>{{ t('wr.st.name') }}</th><th>{{ t('wr.st.time') }}</th><th class="r">{{ t('wr.st.hours') }}</th><th class="r">{{ t('wr.st.orders') }}</th>
                <th class="r">{{ t('wr.st.ready') }}</th><th class="r">{{ t('wr.st.delivered') }}</th></tr></thead>
              <tbody><tr v-for="p in picked.staff" :key="p.user_id"><td><b>{{ p.name }}</b></td><td>{{ staffTime(p) }}</td>
                <td class="r">{{ p.from ? hm(p.minutes) : '—' }}</td><td class="r">{{ p.orders || '—' }}</td><td class="r">{{ p.ready || '—' }}</td><td class="r">{{ p.delivered || '—' }}</td></tr></tbody>
            </table></div>
          </div>
        </div>
        <ShiftCountSheet v-if="counting" :day="rep.day" @close="counting = false" @saved="load" />
      </template>
    </template>

    <!-- a period -->
    <template v-if="mode === 'range' && range">
      <div v-if="!range.days_on" class="ox-panel ox-empty" data-testid="wr-off">
        <p style="margin:0 0 6px">{{ t(range.first_day ? 'wr.no_shifts_range' : 'wr.never') }}</p>
        <p v-if="range.first_day" class="muted small" style="margin:0">{{ t('wr.first_day', { d: range.first_day }) }}</p>
        <router-link v-else class="btn small" to="/merchant/settings">{{ t('wr.to_settings') }}</router-link>
      </div>
      <template v-else>
        <div class="wrcards" data-testid="wr-range-cards">
          <div v-for="s in range.shifts" :key="shiftKey(s)" class="wrcard" :style="{ borderTopColor: rColor(s) }">
            <div class="row between"><b>{{ rName(s) }}</b><span class="muted small">{{ t('wr.share', { p: share(s.total, range.total) }) }}</span></div>
            <b class="big">{{ m(s.total) }}</b>
            <span class="muted small">{{ t('wr.orders_n', { n: s.orders }) }} · {{ t('wr.per_day', { v: perDay(s.total) }) }}</span>
            <div class="bar"><i :style="{ width: share(s.total, range.total) + '%', background: rColor(s) }"></i></div>
          </div>
          <div class="wrcard" :style="{ borderTopColor: OUTSIDE_COLOR }">
            <div class="row between"><b>{{ t('wr.total') }}</b><span class="muted small">{{ t('wr.days_n', { n: range.days_on }) }}</span></div>
            <b class="big">{{ m(range.total) }}</b>
            <span class="muted small">{{ t('wr.orders_n', { n: range.orders }) }} · {{ t('wr.per_day', { v: perDay(range.total) }) }}</span>
            <div class="bar"><i :style="{ width: '100%', background: OUTSIDE_COLOR }"></i></div>
          </div>
        </div>
        <div class="ox-panel stack">
          <div class="row wrap between" style="gap:8px"><h2 style="margin:0">{{ t('wr.chart') }}</h2>
            <span class="legend"><span v-for="s in range.shifts" :key="shiftKey(s)"><i class="dot" :style="{ background: rColor(s) }"></i> {{ rName(s) }}</span></span></div>
          <div class="ox-scroll">
            <div class="chart" data-testid="wr-chart" :style="{ minWidth: range.days.length * 22 + 'px' }">
              <button v-for="d in range.days" :key="d.day" type="button" class="col" :title="d.enabled ? `${d.day} · ${m(d.total)}` : `${d.day} · ${t('wr.day_off')}`" :disabled="!d.enabled" @click="seeDay(d.day)">
                <span class="track"><span class="stack-bar" :style="{ height: (d.total * 100 / peak) + '%' }">
                  <i v-for="s in [...range.shifts].reverse()" :key="shiftKey(s)" :style="{ flex: cell(d, s)?.total ?? 0, background: rColor(s) }"></i>
                </span></span>
                <small>{{ +d.day.slice(8) }}</small>
              </button>
            </div>
          </div>
        </div>
        <div class="ox-panel ox-scroll">
          <table class="data wrtable" data-testid="wr-days">
            <thead><tr><th>{{ t('wr.day') }}</th>
              <th v-for="s in range.shifts" :key="shiftKey(s)" class="r"><i class="dot" :style="{ background: rColor(s) }"></i> {{ rName(s) }}</th>
              <th class="r">{{ t('wr.orders') }}</th><th class="r">{{ t('wr.total') }}</th><th></th></tr></thead>
            <tbody>
              <tr v-for="d in tableDays" :key="d.day">
                <td>{{ d.day.slice(5) }} <span class="muted small">{{ t('weekday.' + weekday(d.day)) }}</span></td>
                <td v-for="s in range.shifts" :key="shiftKey(s)" class="r">{{ m(cell(d, s)?.total ?? 0) }}<div class="muted small">{{ t('wr.orders_n', { n: cell(d, s)?.orders ?? 0 }) }}</div></td>
                <td class="r">{{ d.orders }}</td><td class="r"><b>{{ m(d.total) }}</b></td>
                <td class="r"><button type="button" class="btn link" @click="seeDay(d.day)">{{ t('wr.see_day') }}</button></td>
              </tr>
              <tr v-if="!tableDays.length"><td :colspan="range.shifts.length + 4" class="ox-empty">—</td></tr>
            </tbody>
            <tfoot><tr class="net"><td><b>{{ t('wr.total') }}</b></td>
              <td v-for="s in range.shifts" :key="shiftKey(s)" class="r"><b>{{ m(s.total) }}</b><div class="muted small">{{ t('wr.orders_n', { n: s.orders }) }}</div></td>
              <td class="r"><b>{{ range.orders }}</b></td><td class="r"><b>{{ m(range.total) }}</b></td><td></td></tr></tfoot>
          </table>
        </div>
      </template>
    </template>
  </div>
  </div>
</template>

<style scoped>
.seg { display: inline-flex; border: 1px solid var(--line); border-radius: 9px; overflow: hidden; background: #fff; }
.seg button { border: 0; border-radius: 0; background: none; padding: 7px 14px; font: inherit; cursor: pointer; color: inherit; }
.seg button.on { background: #2f1810; color: #fff; }
.daynav { display: inline-flex; align-items: center; gap: 6px; }
.daynav input, .custom input { width: auto; }
.wrcards { display: grid; grid-template-columns: repeat(auto-fit, minmax(190px, 1fr)); gap: 12px; }
.wrcard { background: var(--card, #fff); border: 1px solid var(--line); border-top: 4px solid; border-radius: 12px; padding: 12px 14px; display: flex; flex-direction: column; gap: 4px; min-width: 0; }
.wrcard .big { font-size: 22px; font-variant-numeric: tabular-nums; }
.bar { height: 6px; border-radius: 3px; background: #efe6da; overflow: hidden; margin-top: 4px; }
.bar i { display: block; height: 100%; border-radius: 3px; }
.dot { display: inline-block; width: 10px; height: 10px; border-radius: 3px; vertical-align: baseline; }
.r { text-align: end; white-space: nowrap; font-variant-numeric: tabular-nums; }
.wrtable td:first-child, .wrtable th:first-child { white-space: nowrap; }
.wrtable tr.sec td { background: #f7efe2; font-weight: 600; }
.wrtable tr.sub td:first-child { padding-inline-start: 26px; color: var(--muted); }
.wrtable tr.sub td { color: #6b5a4e; }
.wrtable tr.net td { background: #f7efe2; font-weight: 600; }
.wrtable tr.off td { color: var(--muted); }
.neg { color: #b8392a; }
.ox-stat .v.ok { color: var(--ok, #2f7a2a); }
.cols { display: grid; gap: 14px; grid-template-columns: repeat(auto-fit, minmax(240px, 1fr)); align-items: start; }
.cols h3, [data-testid=wr-staff] h3 { margin: 0 0 6px; font-size: 15px; }
.cols tr.net td { background: #f7efe2; }
.legend { display: inline-flex; flex-wrap: wrap; gap: 4px 12px; font-size: 12.5px; color: var(--muted); }
.chart { display: flex; align-items: flex-end; gap: 4px; height: 200px; padding-top: 6px; }
.chart .col { flex: 1 1 0; min-width: 14px; max-width: 46px; height: 100%; display: flex; flex-direction: column; align-items: stretch; gap: 4px;
  border: 0; background: none; padding: 0; cursor: pointer; font: inherit; color: var(--muted); }
.chart .col:disabled { cursor: default; opacity: .5; }
.chart .track { flex: 1 1 0; min-height: 0; display: flex; flex-direction: column; justify-content: flex-end; }
.chart .stack-bar { display: flex; flex-direction: column; min-height: 1px; border-radius: 3px 3px 0 0; overflow: hidden; }
.chart .stack-bar i { display: block; min-height: 0; }
.chart small { font-size: 10.5px; text-align: center; line-height: 1; }
</style>

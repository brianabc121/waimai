<script setup lang="ts">
// 开放平台 → 调用监控 (docs/OPEN_API_DESIGN.md §9.2): what the open API was
// asked, by whom and how it went — overview, callers (one opens with its
// week, its limits and what the platform may do to it), routes, and the
// request log, never with the bodies.
import './openAdminStrings'
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { get, post } from '../../api'
import { t } from '../../i18n'
import Pager from './Pager.vue'
import AdminOpenWebhooks from './AdminOpenWebhooks.vue'
import AdminOpenPushes from './AdminOpenPushes.vue'
import Chart from './charts/Chart.vue'
import type { ChartSeries } from './charts/Chart.vue'
import { monitor, poll } from './monitor'
import { COLORS, count, fmtDate, fmtDateTime, fmtTime, ms, pct, qs, rate } from './util'

interface Point { t: string; ok: number; c4: number; limited: number; c5: number; p50: number; p95: number }
interface Totals { calls: number; c4: number; limited: number; c5: number; p50: number; p95: number; max_ms: number }
interface Sum { key_id: number; name: string; merchant_id: number; merchant: string; calls: number; errors: number; limited: number }
interface Overview { range: string; step_seconds: number; series: Point[]; totals: Totals; active_keys: number; calling_keys: number; merchants: number
  top_calls: Sum[]; top_errors: Sum[]; top_limited: Sum[] }
interface CallerRow { key_id: number; merchant_id: number; merchant: string; name: string; mode: string; hint: string; state: string; pause_reason: string
  stores: number; calls: number; c4: number; limited: number; c5: number; p95: number; last_used_at: string | null; last_used_ip: string }
interface RouteRow { method: string; route: string; calls: number; c4: number; limited: number; c5: number; p50: number; p95: number; max_ms: number; callers: number }
interface Req { id: number; at: string; request_id: string; key_id: number; key_name: string; merchant_id: number; merchant: string; branch_id: number; store: string
  method: string; route: string; status: number; code: string; field: string; duration_ms: number; ip: string; idem_key: string; replayed: boolean
  limit_layer: string; remaining: number | null; message?: string; country: string }
interface Alert { id: number; kind: string; key_id: number; key_name: string; partner_id: number; partner: string; endpoint_id: number; merchant_id: number
  merchant: string; facts: Record<string, unknown>; opened_at: string; seen_at: string; closed_at: string | null; sent_at: string | null; noted_at: string | null
  read_at: string | null }
interface Alerts { open: Alert[]; recent: Alert[]; unread: number; webhook: boolean }
interface Limit { rate: number; burst: number }
type Limits = Record<'read' | 'write' | 'heavy' | 'quarter' | 'concurrent' | 'merchant' | 'merchant_heavy' | 'merchant_daily', Limit>
interface Key { id: number; merchant_id: number; name: string; mode: string; hint: string; all_branches: boolean; perms: string[]; money: boolean; money_caps: Record<string, number>
  pii: boolean; allowed_ips: string[]; expires_at: string | null; created_by: string; created_at: string; state: string; pause_reason?: string; revoke_reason?: string
  last_used_at: string | null; last_used_ip: string }
interface Detail { caller: { key: Key; merchant: string; stores: { id: number; name: string }[]; step_seconds: number; series: Point[]; totals: Totals
  routes: RouteRow[]; codes: { status: number; code: string; count: number; last: string }[] }
  use: { quarter_used: number; quarter_ends: string; merchant_day_used: number; limits: Limits; instances: number } }

const route = useRoute(), router = useRouter()
const TABS = ['overview', 'callers', 'routes', 'requests', 'webhooks', 'pushes'] as const
type Tab = typeof TABS[number]
const tab = computed<Tab>(() => (TABS as readonly string[]).includes(String(route.query.tab)) ? route.query.tab as Tab : 'overview')
function go(tb: Tab, extra: Record<string, string> = {}) { void router.replace({ query: { tab: tb, ...extra } }) }
const RANGES = ['1h', '24h', '7d', '30d']
const range = ref('24h')
const error = ref(''), loading = ref(false)

// ---- overview ----
const ov = ref<Overview | null>(null)
const times = computed(() => (ov.value?.series ?? []).map(p => p.t))
function callSeries(points: Point[], step: number): ChartSeries[] {
  const perMin = (v: number) => v / (step / 60)
  return [
    { key: 'c5', label: '5xx', color: COLORS.c5, values: points.map(p => perMin(p.c5)) },
    { key: 'limited', label: '429', color: '#8a5cf5', values: points.map(p => perMin(p.limited)) },
    { key: 'c4', label: '4xx', color: COLORS.c4, values: points.map(p => perMin(p.c4)) },
    { key: 'ok', label: '2xx', color: COLORS.ok, values: points.map(p => perMin(p.ok)) },
  ]
}
const latencySeries = (points: Point[]): ChartSeries[] => [
  { key: 'p95', label: 'P95', color: COLORS.p95, values: points.map(p => p.p95) },
  { key: 'p50', label: 'P50', color: COLORS.p50, values: points.map(p => p.p50) },
]
const calls = computed(() => callSeries(ov.value?.series ?? [], ov.value?.step_seconds ?? 60))
const latency = computed(() => latencySeries(ov.value?.series ?? []))
const c5Rate = computed(() => ov.value && ov.value.totals.calls ? ov.value.totals.c5 / ov.value.totals.calls : 0)

// ---- the alerts (§9.5) ----
const alerts = ref<Alerts | null>(null)
const num = (v: unknown) => typeof v === 'number' ? v : 0
const share = (part: unknown, whole: unknown) => pct(num(whole) ? num(part) / num(whole) : 0)
function alertWho(al: Alert): string {
  if (al.key_id) return t('ad.oa.al.who_key', { m: al.merchant, k: al.key_name })
  if (al.partner_id) return t('ad.oa.al.who_partner', { p: al.partner })
  if (al.endpoint_id) return t('ad.oa.al.who_hook', { m: al.merchant })
  return ''
}
function alertWhat(al: Alert): string {
  const f = al.facts
  switch (al.kind) {
    case 'errors': return t('ad.oa.al.d.errors', { n: num(f.c5), share: share(f.c5, f.calls) })
    case 'limited': return t('ad.oa.al.d.limited', { n: count(num(f.limited)) })
    case 'push_refused': return t('ad.oa.al.d.push_refused', { n: num(f.refused),
      codes: ((f.codes as { code: string; count: number }[] | undefined) ?? []).map(c => `${c.code} ×${c.count}`).join(', ') })
    case 'mismatch': return t('ad.oa.al.d.mismatch', { n: num(f.mismatch), pushed: num(f.pushed), share: share(f.mismatch, f.pushed) })
    case 'webhook_failing': return t('ad.oa.al.d.webhook_failing', { url: String(f.url ?? ''), since: fmtDateTime(String(f.failing_since ?? '')) })
    case 'key_countries': return t('ad.oa.al.d.key_countries', { n: ((f.countries as string[] | undefined) ?? []).length,
      list: ((f.countries as string[] | undefined) ?? []).join(', ') })
    case 'revoked_tried': return t('ad.oa.al.d.revoked_tried', { n: num(f.tries), ip: String(f.last_ip ?? '') })
    case 'busy': return t('ad.oa.al.d.busy', { n: num(f.refused) })
  }
  return al.kind
}
// where to look: the key, the partner's pushes or page, the merchant's webhooks
const alertGoes = (al: Alert) => !!(al.key_id || al.partner_id || al.endpoint_id)
function alertOpen(al: Alert) {
  if (al.key_id) void openCaller(al.key_id)
  else if (al.kind === 'push_refused' || al.kind === 'mismatch') go('pushes', { partner_id: String(al.partner_id) })
  else if (al.partner_id) void router.push({ path: '/admin/open-partners', query: { id: String(al.partner_id) } })
  else if (al.endpoint_id) go('webhooks', { merchant_id: String(al.merchant_id) })
}
const alertBusy = ref(0)
async function alertRead(al: Alert) {
  alertBusy.value = al.id
  try {
    await post(`/admin/open-api/alerts/${al.id}/read`, {})
    alerts.value = await get<Alerts>('/admin/open-api/alerts')
    monitor.openAlerts = alerts.value.unread
  } catch (e) { error.value = (e as Error).message }
  alertBusy.value = 0
}

// ---- callers ----
const SIZE = 20
const cf = reactive({ q: '', state: '', page: 1 })
const callers = reactive<{ items: CallerRow[]; total: number }>({ items: [], total: 0 })
const errRate = (r: { calls: number; c4: number; c5: number }) => r.calls ? (r.c4 + r.c5) / r.calls : 0
const stateTone = (s: string) => ({ active: 'ok', paused: 'warn', expired: '', revoked: 'bad' }[s] ?? '')

// ---- routes ----
const routes = ref<RouteRow[]>([])

// ---- requests ----
const rf = reactive({ request_id: '', key_id: '', merchant_id: '', route: '', method: '', code: '', status: '', range: '7d', page: 1 })
const reqs = reactive<{ items: Req[]; total: number; more: boolean }>({ items: [], total: 0, more: false })
const openReq = ref<number | null>(null)
function reqQuery() {
  return qs({ request_id: rf.request_id.trim(), key_id: Number(rf.key_id) || 0, merchant_id: Number(rf.merchant_id) || 0, route: rf.route.trim(),
    method: rf.method, code: rf.code.trim(), status: Number(rf.status) || 0, range: rf.range, page: rf.page, page_size: SIZE })
}

// Only the answer to what was asked last is shown: the 15 second poll and a
// new search cross, and a slow poll of the old filter would be drawn under
// the new one (review 21f1e0c F13-5).
let asked = 0
// what is on its way. The poll leaves it alone: with answers slower than its
// 15 seconds each was thrown away for the next, and the page stayed empty,
// saying nothing, just when it was needed (review d70f746 F13-6).
let waiting = 0
function again() { if (!waiting) void load() }
async function load() {
  if (tab.value === 'webhooks' || tab.value === 'pushes') return // the tab loads its own
  const n = ++asked
  waiting = n
  try {
    if (tab.value === 'overview') {
      const [o, al] = await Promise.all([get<Overview>('/admin/open-api/overview' + qs({ range: range.value })), get<Alerts>('/admin/open-api/alerts')])
      if (n !== asked) return
      ov.value = o; alerts.value = al; monitor.openAlerts = al.unread
    }
    else if (tab.value === 'callers') {
      const r = await get<typeof callers>('/admin/open-api/callers' + qs({ range: range.value, q: cf.q.trim(), state: cf.state, page: cf.page, page_size: SIZE }))
      if (n !== asked) return
      Object.assign(callers, r)
    }
    else if (tab.value === 'routes') {
      const r = (await get<{ routes: RouteRow[] }>('/admin/open-api/routes' + qs({ range: range.value }))).routes
      if (n !== asked) return
      routes.value = r
    }
    else {
      const r = await get<typeof reqs>('/admin/open-api/requests' + reqQuery())
      if (n !== asked) return
      Object.assign(reqs, r)
    }
    error.value = ''
  } catch (e) { if (n !== asked) return; error.value = (e as Error).message } finally { if (waiting === n) waiting = 0 }
  loading.value = false
}
let stop = () => {}
onMounted(() => {
  if (route.query.key_id) rf.key_id = String(route.query.key_id)
  stop = poll(again, 15)
  if (route.query.caller) void openCaller(Number(route.query.caller))
})
onUnmounted(() => stop())
watch(tab, () => { loading.value = true; void load() })
function pick(r: string) { range.value = r; cf.page = 1; loading.value = true; void load() }
function findCallers() { cf.page = 1; void load() }
function findReqs() { rf.page = 1; openReq.value = null; void load() }
// the request log for one caller or one route: a new search from page 1,
// not the old page or the other filters (review a8647ba G-3)
// A line of the routes table is a method and a route over the time the table
// shows: the log opens on exactly those (review 21f1e0c F13-7).
function reqsBy(f: { key_id?: string; route?: string; method?: string; range?: string }, extra: Record<string, string> = {}) {
  Object.assign(rf, { request_id: '', key_id: '', merchant_id: '', route: '', method: '', code: '', status: '', range: '7d', page: 1 }, f)
  openReq.value = null
  if (tab.value === 'requests') { loading.value = true; void load() }
  go('requests', extra)
}

// ---- one caller ----
const detail = ref<Detail | null>(null), dErr = ref(''), busy = ref(false), reason = ref('')
async function openCaller(id: number) {
  dErr.value = ''; reason.value = ''
  try { detail.value = await get<Detail>(`/admin/open-api/callers/${id}`) } catch (e) { error.value = (e as Error).message }
}
const dTimes = computed(() => (detail.value?.caller.series ?? []).map(p => p.t))
// an hour a point, its calls as they are
const dCalls = computed(() => callSeries(detail.value?.caller.series ?? [], 60))
async function act(action: 'pause' | 'resume' | 'revoke') {
  if (!detail.value) return
  if (action === 'revoke' && !confirm(t('ad.oa.d.revoke_confirm'))) return
  busy.value = true; dErr.value = ''
  try {
    await post(`/admin/open-api/callers/${detail.value.caller.key.id}/${action}`, { reason: reason.value })
    await openCaller(detail.value.caller.key.id)
    void load()
  } catch (e) { dErr.value = (e as Error).message }
  busy.value = false
}
const bar = (used: number, limit: number) => limit ? Math.min(100, Math.round(used / limit * 100)) : 0
// the 15 minutes and the merchant's day at 0 are not limited (review 21f1e0c F13-3)
const lim0 = (rate: number) => rate ? count(rate) : t('ad.ol.nolimit')
function webhooksOf(mid: number) { detail.value = null; go('webhooks', { merchant_id: String(mid) }) }
function requestsOf(id: number) { detail.value = null; reqsBy({ key_id: String(id) }, { key_id: String(id) }) }
const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape' && !busy.value) detail.value = null }
onMounted(() => window.addEventListener('keydown', onKey))
onUnmounted(() => window.removeEventListener('keydown', onKey))
</script>

<template>
  <div class="adm-page oa">
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="row wrap">
      <div class="tabs"><button v-for="x in TABS" :key="x" :class="{ on: tab === x }" :data-testid="'oa-tab-' + x" @click="go(x)">{{ t('ad.oa.tab.' + x) }}</button></div>
      <span class="grow"></span>
      <div v-if="tab !== 'requests' && tab !== 'webhooks' && tab !== 'pushes'" class="tabs"><button v-for="r in RANGES" :key="r" :class="{ on: range === r }" :data-range="r" @click="pick(r)">{{ t('ad.range.' + r) }}</button></div>
    </div>

    <template v-if="tab === 'overview' && ov">
      <div v-if="alerts" class="card oa-alerts" :class="{ hot: alerts.open.length }" data-testid="oa-alerts">
        <div class="head"><h2>{{ t('ad.oa.al.title') }}<span v-if="alerts.unread" class="badge" data-testid="oa-alerts-unread">{{ alerts.unread }}</span></h2>
          <span v-if="!alerts.webhook" class="small muted" data-testid="oa-alerts-no-hook">{{ t('ad.oa.al.no_hook') }}</span></div>
        <div v-if="!alerts.open.length" class="muted small" data-testid="oa-alerts-none">{{ t('ad.oa.al.none') }}</div>
        <div v-for="al in alerts.open" :key="al.id" class="al" :class="{ unread: !al.read_at }" :data-kind="al.kind" data-testid="oa-alert">
          <div class="al-main">
            <b>{{ t('ad.oa.al.k.' + al.kind) }}</b><span v-if="alertWho(al)" class="al-who">{{ alertWho(al) }}</span>
            <div class="small">{{ alertWhat(al) }}</div>
            <div class="small muted">{{ t('ad.oa.al.since', { t: fmtDateTime(al.opened_at) }) }}<template v-if="al.sent_at"> · {{ t('ad.oa.al.sent') }}</template>
              <template v-if="al.noted_at"> · {{ t('ad.oa.al.noted') }}</template></div>
          </div>
          <button v-if="alertGoes(al)" class="btn small link" data-testid="oa-alert-open" @click="alertOpen(al)">{{ t('ad.oa.al.open') }}</button>
          <button v-if="!al.read_at" class="btn small" :disabled="alertBusy === al.id" data-testid="oa-alert-read" @click="alertRead(al)">{{ t('ad.oa.al.read') }}</button>
        </div>
        <details v-if="alerts.recent.length" class="small" data-testid="oa-alerts-recent">
          <summary>{{ t('ad.oa.al.recent', { n: alerts.recent.length }) }}</summary>
          <div v-for="al in alerts.recent" :key="al.id" class="al closed" :data-kind="al.kind">
            <div class="al-main"><b>{{ t('ad.oa.al.k.' + al.kind) }}</b><span v-if="alertWho(al)" class="al-who">{{ alertWho(al) }}</span>
              <div class="muted">{{ alertWhat(al) }} · {{ t('ad.oa.al.span', { a: fmtDateTime(al.opened_at), b: fmtDateTime(al.closed_at) }) }}</div></div>
          </div>
        </details>
      </div>
      <div class="adm-grid5 stat" data-testid="oa-cards">
        <div class="card"><div class="muted small">{{ t('ad.oa.calls') }}</div><div class="v" data-testid="oa-calls">{{ count(ov.totals.calls) }}</div>
          <div class="small muted">4xx {{ count(ov.totals.c4) }}</div></div>
        <div class="card"><div class="muted small">{{ t('ad.oa.c5_rate') }}</div><div class="v" :style="ov.totals.c5 ? 'color:var(--bad)' : ''">{{ pct(c5Rate) }}</div>
          <div class="small muted">{{ t('ad.d.times', { n: count(ov.totals.c5) }) }}</div></div>
        <div class="card"><div class="muted small">{{ t('ad.oa.limited') }}</div><div class="v">{{ count(ov.totals.limited) }}</div></div>
        <div class="card"><div class="muted small">P95</div><div class="v">{{ ms(ov.totals.p95) }}</div><div class="small muted">P50 {{ ms(ov.totals.p50) }} · {{ t('ad.r.slowest') }} {{ ms(ov.totals.max_ms) }}</div></div>
        <div class="card"><div class="muted small">{{ t('ad.oa.keys') }}</div><div class="v" data-testid="oa-keys">{{ count(ov.active_keys) }}</div>
          <div class="small muted">{{ t('ad.oa.keys_sub', { n: ov.calling_keys, m: ov.merchants }) }}</div></div>
      </div>
      <div class="adm-grid2" :style="loading ? 'opacity:.5' : ''">
        <div class="card"><div class="head"><h2>{{ t('ad.oa.chart_calls') }}</h2></div>
          <Chart kind="bars" :times="times" :step-seconds="ov.step_seconds" :series="calls" :format="rate" :label="t('ad.oa.chart_calls')" :min-max="4" /></div>
        <div class="card"><div class="head"><h2>{{ t('ad.oa.chart_latency') }}</h2></div>
          <Chart kind="lines" :times="times" :step-seconds="ov.step_seconds" :series="latency" :format="ms" :label="t('ad.oa.chart_latency')" :min-max="100" /></div>
      </div>
      <div class="adm-grid3">
        <div v-for="top in ([['top_calls', 'calls'], ['top_errors', 'errors'], ['top_limited', 'limited']] as const)" :key="top[0]" class="card flush" :data-testid="'oa-' + top[0]">
          <div class="head"><h2>{{ t('ad.oa.' + top[0]) }}</h2></div>
          <table class="data">
            <tbody>
              <tr v-for="x in ov[top[0]]" :key="x.key_id" class="click" :data-key="x.key_id" @click="openCaller(x.key_id)">
                <td>{{ x.merchant }}<div class="small muted">{{ x.name }}</div></td>
                <td class="right num">{{ count(x[top[1]]) }}</td>
              </tr>
              <tr v-if="!ov[top[0]].length"><td class="muted">{{ t('ad.oa.none') }}</td></tr>
            </tbody>
          </table>
        </div>
      </div>
    </template>

    <template v-else-if="tab === 'callers'">
      <div class="card flush">
        <div class="head">
          <form class="row" @submit.prevent="findCallers">
            <input v-model="cf.q" :placeholder="t('ad.oa.q')" style="width:220px" data-testid="oa-callers-q" />
            <select v-model="cf.state" style="width:130px" data-testid="oa-callers-state" @change="findCallers">
              <option value="">{{ t('ad.oa.state.all') }}</option>
              <option v-for="s in ['active', 'paused', 'expired', 'revoked']" :key="s" :value="s">{{ t('ad.oa.state.' + s) }}</option>
            </select>
            <button class="btn small">{{ t('ad.oa.find') }}</button>
          </form>
        </div>
        <table class="data" data-testid="oa-callers">
          <thead><tr><th>{{ t('ad.oa.col.merchant') }}</th><th>{{ t('ad.oa.col.key') }}</th><th class="right">{{ t('ad.oa.col.stores') }}</th>
            <th class="right">{{ t('ad.oa.col.calls') }}</th><th class="right">{{ t('ad.oa.col.errors') }}</th><th class="right">429</th><th class="right">P95</th>
            <th>{{ t('ad.oa.col.last') }}</th><th>{{ t('ad.oa.col.state') }}</th></tr></thead>
          <tbody>
            <tr v-for="r in callers.items" :key="r.key_id" class="click" :data-key="r.key_id" @click="openCaller(r.key_id)">
              <td>{{ r.merchant }}</td>
              <td>{{ r.name }}<div class="mono small muted">{{ r.hint }}<span v-if="r.mode === 'test'"> · {{ t('ad.oa.test') }}</span></div></td>
              <td class="right num">{{ r.stores }}</td>
              <td class="right num">{{ count(r.calls) }}</td>
              <td class="right num"><b v-if="r.c5" style="color:var(--bad)">{{ pct(errRate(r)) }}</b><template v-else>{{ pct(errRate(r)) }}</template></td>
              <td class="right num">{{ count(r.limited) }}</td>
              <td class="right num">{{ r.calls ? ms(r.p95) : '—' }}</td>
              <td class="small">{{ fmtDateTime(r.last_used_at) }}<div class="mono muted">{{ r.last_used_ip }}</div></td>
              <td><span class="tag" :class="stateTone(r.state)" :title="r.pause_reason">{{ t('ad.oa.state.' + r.state) }}</span></td>
            </tr>
            <tr v-if="!callers.items.length"><td colspan="9" class="muted">{{ t('ad.oa.none') }}</td></tr>
          </tbody>
        </table>
      </div>
      <Pager :total="callers.total" :page="cf.page" :size="SIZE" @go="p => { cf.page = p; void load() }" />
    </template>

    <template v-else-if="tab === 'routes'">
      <div class="card flush">
        <table class="data" data-testid="oa-routes">
          <thead><tr><th>{{ t('ad.r.method') }}</th><th>{{ t('ad.r.route') }}</th><th class="right">{{ t('ad.oa.col.calls') }}</th><th class="right">4xx</th>
            <th class="right">429</th><th class="right">5xx</th><th class="right">P50</th><th class="right">P95</th><th class="right">{{ t('ad.r.slowest') }}</th>
            <th class="right">{{ t('ad.oa.col.callers') }}</th></tr></thead>
          <tbody>
            <tr v-for="r in routes" :key="r.method + r.route" class="click" :data-route="r.method + ' ' + r.route" @click="reqsBy({ route: r.route, method: r.method, range })">
              <td><span class="tag" :class="r.method === 'GET' ? 'info' : ''">{{ r.method }}</span></td>
              <td class="mono">{{ r.route }}</td>
              <td class="right num">{{ count(r.calls) }}</td><td class="right num">{{ count(r.c4) }}</td><td class="right num">{{ count(r.limited) }}</td>
              <td class="right num"><b v-if="r.c5" style="color:var(--bad)">{{ count(r.c5) }}</b><template v-else>0</template></td>
              <td class="right num">{{ ms(r.p50) }}</td><td class="right num">{{ ms(r.p95) }}</td><td class="right num">{{ ms(r.max_ms) }}</td>
              <td class="right num">{{ r.callers }}</td>
            </tr>
            <tr v-if="!routes.length"><td colspan="10" class="muted">{{ t('ad.oa.none') }}</td></tr>
          </tbody>
        </table>
      </div>
    </template>

    <template v-else-if="tab === 'requests'">
      <div class="card flush">
        <form class="head wrap" @submit.prevent="findReqs">
          <div class="row wrap">
            <input v-model="rf.request_id" :placeholder="t('ad.oa.r.request_id')" style="width:170px" data-testid="oa-req-id" />
            <input v-model="rf.key_id" :placeholder="t('ad.oa.r.key_id')" inputmode="numeric" style="width:100px" data-testid="oa-req-key" />
            <input v-model="rf.merchant_id" :placeholder="t('ad.oa.r.merchant_id')" inputmode="numeric" style="width:100px" />
            <select v-model="rf.method" style="width:100px" data-testid="oa-req-method" @change="findReqs">
              <option value="">{{ t('ad.oa.r.method.all') }}</option>
              <option v-for="m in ['GET', 'POST', 'PUT', 'PATCH', 'DELETE']" :key="m" :value="m">{{ m }}</option>
            </select>
            <input v-model="rf.route" :placeholder="t('ad.oa.r.route')" style="width:240px" data-testid="oa-req-route" />
            <input v-model="rf.code" :placeholder="t('ad.oa.r.code')" style="width:150px" data-testid="oa-req-code" />
            <select v-model="rf.status" style="width:140px" data-testid="oa-req-status" @change="findReqs">
              <option value="">{{ t('ad.oa.r.status.all') }}</option>
              <option v-for="s in ['2', '4', '429', '5']" :key="s" :value="s">{{ t('ad.oa.r.status.' + s) }}</option>
            </select>
            <select v-model="rf.range" style="width:110px" @change="findReqs">
              <option v-for="r in RANGES" :key="r" :value="r">{{ t('ad.range.' + r) }}</option>
            </select>
            <button class="btn small" data-testid="oa-req-find">{{ t('ad.oa.find') }}</button>
          </div>
        </form>
        <div v-if="reqs.more" class="banner warn small" style="margin:8px 16px">{{ t('ad.oa.r.more', { n: count(reqs.total) }) }}</div>
        <table class="data" data-testid="oa-requests">
          <thead><tr><th>{{ t('ad.time') }}</th><th>{{ t('ad.oa.col.merchant') }}</th><th>{{ t('ad.endpoint') }}</th><th>{{ t('ad.status') }}</th>
            <th class="right">{{ t('ad.duration') }}</th><th>request_id</th></tr></thead>
          <tbody>
            <template v-for="r in reqs.items" :key="r.id">
              <tr class="click" :data-status="r.status" @click="openReq = openReq === r.id ? null : r.id">
                <td class="num" :title="r.at">{{ fmtDate(r.at) }} {{ fmtTime(r.at) }}</td>
                <td>{{ r.merchant || '—' }}<div class="small muted">{{ r.key_name }}</div></td>
                <td class="mono">{{ r.method }} {{ r.route }}</td>
                <td><span class="tag" :class="r.status >= 500 ? 'bad' : r.status >= 400 ? 'warn' : 'ok'">{{ r.status }} {{ r.code }}</span></td>
                <td class="right num">{{ ms(r.duration_ms) }}</td>
                <td class="mono">{{ r.request_id }}</td>
              </tr>
              <tr v-if="openReq === r.id" class="oa-req"><td colspan="6">
                <dl class="kv" data-testid="oa-req-detail">
                  <dt>{{ t('ad.oa.r.at') }}</dt><dd class="num">{{ r.at }}</dd>
                  <dt>{{ t('ad.oa.r.took') }}</dt><dd>{{ ms(r.duration_ms) }}</dd>
                  <dt>{{ t('ad.oa.r.ip') }}</dt><dd class="mono">{{ r.ip || '—' }}<span v-if="r.country"> · {{ r.country }}</span></dd>
                  <dt>{{ t('ad.oa.col.key') }}</dt><dd><a href="#" @click.prevent="openCaller(r.key_id)">{{ r.key_name || '—' }}</a> <span class="muted">#{{ r.key_id }}</span></dd>
                  <dt>{{ t('ad.oa.r.store') }}</dt><dd>{{ r.store || '—' }}</dd>
                  <dt>{{ t('ad.oa.r.field') }}</dt><dd class="mono">{{ r.field || '—' }}</dd>
                  <dt>{{ t('ad.oa.r.idem') }}</dt><dd class="mono">{{ r.idem_key || '—' }}<span v-if="r.replayed"> · {{ t('ad.oa.r.replayed') }}</span></dd>
                  <dt>{{ t('ad.oa.r.layer') }}</dt><dd>{{ r.limit_layer || '—' }}<span v-if="r.remaining !== null"> · {{ t('ad.oa.r.left') }} {{ r.remaining }}</span></dd>
                  <template v-if="r.message"><dt>{{ t('ad.oa.r.message') }}</dt><dd class="small">{{ r.message }}</dd></template>
                </dl>
                <p class="small muted">{{ t('ad.oa.r.no_body') }}</p>
              </td></tr>
            </template>
            <tr v-if="!reqs.items.length"><td colspan="6" class="muted">{{ t('ad.oa.r.none') }}</td></tr>
          </tbody>
        </table>
      </div>
      <Pager :total="reqs.total" :page="rf.page" :size="SIZE" @go="p => { rf.page = p; void load() }"><span>{{ t('ad.auto_refresh') }}</span></Pager>
    </template>
    <AdminOpenWebhooks v-else-if="tab === 'webhooks'" />
    <AdminOpenPushes v-else-if="tab === 'pushes'" />
    <p v-if="tab !== 'webhooks' && tab !== 'pushes'" class="small muted">{{ t('ad.oa.foot') }}</p>

    <template v-if="detail">
      <div class="adm-mask" @click="!busy && (detail = null)"></div>
      <aside class="adm-drawer oa-drawer" role="dialog" aria-modal="true" data-testid="oa-caller">
        <div class="dh row"><b class="grow">{{ t('ad.oa.d.title', { m: detail.caller.merchant, k: detail.caller.key.name }) }}</b>
          <span class="tag" :class="stateTone(detail.caller.key.state)">{{ t('ad.oa.state.' + detail.caller.key.state) }}</span>
          <button class="btn small" :disabled="busy" @click="detail = null">×</button></div>
        <div class="db">
          <div v-if="dErr" class="banner bad">{{ dErr }}</div>
          <div v-if="detail.caller.key.pause_reason" class="banner warn small">{{ t('ad.oa.d.paused_why', { r: detail.caller.key.pause_reason }) }}</div>
          <div v-if="detail.caller.key.state === 'revoked'" class="banner bad small">{{ t('ad.oa.d.revoked_why', { r: detail.caller.key.revoke_reason || '—' }) }}</div>
          <h3>{{ t('ad.oa.d.use') }}</h3>
          <div class="use" data-testid="oa-caller-use">
            <div>{{ t('ad.oa.d.quarter') }}</div><div class="track"><i :style="{ width: bar(detail.use.quarter_used, detail.use.limits.quarter.rate) + '%' }"></i></div>
            <div class="num">{{ count(detail.use.quarter_used) }} / {{ lim0(detail.use.limits.quarter.rate) }}</div>
            <div>{{ t('ad.oa.d.day') }}</div><div class="track"><i :style="{ width: bar(detail.use.merchant_day_used, detail.use.limits.merchant_daily.rate) + '%' }"></i></div>
            <div class="num">{{ count(detail.use.merchant_day_used) }} / {{ lim0(detail.use.limits.merchant_daily.rate) }}</div>
          </div>
          <p class="small muted">{{ t('ad.oa.d.buckets', { r: detail.use.limits.read.rate, rb: detail.use.limits.read.burst, w: detail.use.limits.write.rate,
            wb: detail.use.limits.write.burst, h: detail.use.limits.heavy.rate, c: detail.use.limits.concurrent.rate, m: detail.use.limits.merchant.rate }) }}
            · {{ t('ad.oa.d.instances', { n: detail.use.instances }) }}</p>
          <h3>{{ t('ad.oa.d.week') }}</h3>
          <Chart kind="bars" :times="dTimes" :step-seconds="detail.caller.step_seconds" :series="dCalls" :format="count" :label="t('ad.oa.d.week')" :height="130" :min-max="4" />
          <h3>{{ t('ad.oa.d.routes') }}</h3>
          <table class="data small">
            <tbody>
              <tr v-for="r in detail.caller.routes" :key="r.method + r.route"><td class="mono">{{ r.method }} {{ r.route }}</td><td class="right num">{{ count(r.calls) }}</td>
                <td class="right num">{{ r.c4 + r.c5 ? count(r.c4 + r.c5) : '' }}</td><td class="right num">{{ ms(r.p95) }}</td></tr>
              <tr v-if="!detail.caller.routes.length"><td class="muted">{{ t('ad.oa.none') }}</td></tr>
            </tbody>
          </table>
          <template v-if="detail.caller.codes.length">
            <h3>{{ t('ad.oa.d.codes') }}</h3>
            <table class="data small" data-testid="oa-caller-codes">
              <tbody><tr v-for="c in detail.caller.codes" :key="c.status + c.code"><td><span class="tag" :class="c.status >= 500 ? 'bad' : 'warn'">{{ c.status }} {{ c.code }}</span></td>
                <td class="right num">{{ count(c.count) }}</td><td class="small muted">{{ fmtDateTime(c.last) }}</td></tr></tbody>
            </table>
          </template>
          <h3>{{ t('ad.oa.d.about') }}</h3>
          <dl class="kv">
            <dt>{{ t('ad.oa.col.key') }}</dt><dd class="mono">{{ detail.caller.key.hint }}</dd>
            <dt>{{ t('ad.oa.col.stores') }}</dt><dd>{{ detail.caller.stores.map(s => s.name).join('、') || '—' }}</dd>
            <dt>{{ t('ad.oa.d.perms') }}</dt><dd class="mono small">{{ detail.caller.key.perms.join(', ') }}</dd>
            <dt>{{ t('ad.oa.d.switches') }}</dt><dd>{{ t('ad.oa.d.money') }} {{ detail.caller.key.money ? '✓' : '—' }} · {{ t('ad.oa.d.pii') }} {{ detail.caller.key.pii ? '✓' : '—' }}</dd>
            <dt>{{ t('ad.oa.d.ips') }}</dt><dd class="mono small">{{ detail.caller.key.allowed_ips.join(', ') || t('ad.oa.d.anywhere') }}</dd>
            <dt>{{ t('ad.oa.d.expires') }}</dt><dd>{{ detail.caller.key.expires_at ? fmtDate(detail.caller.key.expires_at) : t('ad.oa.d.never') }}</dd>
            <dt>{{ t('ad.oa.d.created') }}</dt><dd>{{ detail.caller.key.created_by }} · {{ fmtDate(detail.caller.key.created_at) }}</dd>
            <dt>{{ t('ad.oa.col.last') }}</dt><dd>{{ fmtDateTime(detail.caller.key.last_used_at) }} <span class="mono muted">{{ detail.caller.key.last_used_ip }}</span></dd>
          </dl>
          <template v-if="detail.caller.key.state !== 'revoked'">
            <h3>{{ t('ad.oa.d.acts') }}</h3>
            <label class="small">{{ t('ad.oa.d.reason') }}<input v-model="reason" maxlength="200" data-testid="oa-caller-reason" /></label>
            <div class="row wrap" style="gap:8px;margin-top:8px">
              <button v-if="detail.caller.key.state !== 'paused'" class="btn" :disabled="busy || reason.trim().length < 2" data-testid="oa-caller-pause" @click="act('pause')">{{ t('ad.oa.d.pause') }}</button>
              <button v-else class="btn primary" :disabled="busy || reason.trim().length < 2" data-testid="oa-caller-resume" @click="act('resume')">{{ t('ad.oa.d.resume') }}</button>
              <button class="btn danger" :disabled="busy || reason.trim().length < 2" data-testid="oa-caller-revoke" @click="act('revoke')">{{ t('ad.oa.d.revoke') }}</button>
            </div>
          </template>
        </div>
        <div class="df">
          <router-link class="btn" :to="`/admin/open-limits?scope=key&id=${detail.caller.key.id}`" data-testid="oa-caller-limits">{{ t('ad.oa.d.limits') }}</router-link>
          <button class="btn" data-testid="oa-caller-requests" @click="requestsOf(detail.caller.key.id)">{{ t('ad.oa.d.requests') }}</button>
          <button class="btn" data-testid="oa-caller-webhooks" @click="webhooksOf(detail.caller.key.merchant_id)">{{ t('ad.oa.d.webhooks') }}</button>
        </div>
      </aside>
    </template>
  </div>
</template>

<style scoped>
.oa-drawer { width: 560px; }
.oa-drawer h3 { font-size: 14px; margin: 14px 0 6px; }
.oa-drawer label { display: grid; gap: 4px; }
.use { display: grid; grid-template-columns: max-content 1fr max-content; gap: 6px 10px; align-items: center; font-size: 13px; }
.track { height: 8px; background: #eceef0; border-radius: 999px; overflow: hidden; }
.track i { display: block; height: 100%; background: var(--brand, #b42318); }
.oa-req td { background: #fafafa; }
.head.wrap { flex-wrap: wrap; }
.oa-alerts { margin-bottom: 12px; }
.oa-alerts.hot { border-color: var(--bad, #b42318); }
.oa-alerts .head h2 .badge { margin-left: 6px; }
.al { display: flex; gap: 10px; align-items: center; padding: 8px 0; border-top: 1px solid #eceef0; }
.al:first-of-type { border-top: 0; }
.al.unread .al-main > b { color: var(--bad, #b42318); }
.al-main { flex: 1; min-width: 0; }
.al-who { margin-left: 8px; }
.al.closed { padding: 6px 0; }
details.small summary { cursor: pointer; margin-top: 6px; color: #667085; }
</style>

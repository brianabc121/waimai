<script setup lang="ts">
// Token usage (docs/AI_USAGE_DESIGN.md §5): what every merchant's model calls
// took, and for each call where it came from: the store, who, what for, the
// import and the picture, and the other requests of the same task; with the
// relay pool, which line each request went to and how a call moved on
// (docs/AI_RELAY_POOL_DESIGN.md §8.4).
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { blob, get } from '../../api'
import { has, t } from '../../i18n'
import Chart from './charts/Chart.vue'
import type { ChartSeries } from './charts/Chart.vue'
import Pager from './Pager.vue'
import type { AdminBranch } from './types'
import { fmtDateTime, ms, qs } from './util'
import { FEATURES, featureName, label, lineName, refLink, refLinkText, refText, tokens, usd } from './aiUsage'
import type { AICall, CallDetail, Group, Line, Summary } from './aiUsage'
import { routeText } from './aiRelays'

const route = useRoute(), router = useRouter()
const SIZE = 50
const ranges = ['today', '7d', '30d', 'month', 'custom'] as const
type Range = typeof ranges[number]
const q = (k: string) => (typeof route.query[k] === 'string' ? route.query[k] as string : '')
const f = reactive({
  range: (ranges as readonly string[]).includes(q('range')) ? q('range') as Range : '30d',
  from: q('from'), to: q('to'), // the custom range, YYYY-MM-DD
  merchant: q('merchant'), branch: Number(q('branch_id')) || 0,
  feature: q('feature'), model: q('model'), status: q('status'),
  refKind: q('ref_kind'), refId: Number(q('ref_id')) || 0,
  relay: Number(q('relay_id')) || 0, key: Number(q('key_id')) || 0, group: q('call_group'),
})
const page = ref(Number(q('page')) || 1)
const tz = Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'

const sum = ref<Summary | null>(null)
// the message assistant, step by step: "reply_m" is the reply at the normal tier
const steps = computed(() => [...(sum.value?.steps ?? [])].sort((a, b) => b.cost_usd - a.cost_usd || b.calls - a.calls))
const stepCost = computed(() => steps.value.reduce((s, g) => s + g.cost_usd, 0))
// the bars by cost; by calls while nothing has a price (the stand-in models)
const stepBy = (g: Group) => (steps.value.some(x => x.cost_usd > 0) ? g.cost_usd : g.calls)
const stepTop = computed(() => steps.value.reduce((m, g) => Math.max(m, stepBy(g)), 0))
function stepName(k: string) {
  const x = /^(.+)_([sml])$/.exec(k)
  return x ? label('ai.step.', x[1]) + ' · ' + t('ai.tier.' + x[2]) : label('ai.step.', k)
}
const gatedPct = computed(() => {
  const a = sum.value?.assistant
  return a && a.gated + a.inquiries ? Math.round(a.gated * 100 / (a.gated + a.inquiries)) + '%' : '—'
})
const calls = reactive<{ items: AICall[]; total: number }>({ items: [], total: 0 })
const branches = ref<AdminBranch[]>([])
const error = ref(''), loading = ref(false)
const seenModels = reactive(new Set<string>())
// the relays and keys the calls went through, as the usage page has seen them
const seenRelays = reactive(new Map<number, string>()), seenKeys = reactive(new Map<number, { relay: number; hint: string }>())

const pad = (v: number) => String(v).padStart(2, '0')
const ymd = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
const midnight = (s: string) => { const [y, m, d] = s.split('-').map(Number); return new Date(y, m - 1, d) }
// the period as local midnights: from is in it, to is the first moment after it
const period = computed<{ from: Date; to: Date | null }>(() => {
  const today = new Date(); today.setHours(0, 0, 0, 0)
  const back = (n: number) => { const d = new Date(today); d.setDate(d.getDate() - n); return d }
  switch (f.range) {
    case 'today': return { from: today, to: null }
    case '7d': return { from: back(6), to: null }
    case 'month': return { from: new Date(today.getFullYear(), today.getMonth(), 1), to: null }
    case 'custom': {
      const from = f.from ? midnight(f.from) : back(29)
      const to = f.to ? midnight(f.to) : null
      if (to) to.setDate(to.getDate() + 1)
      return { from, to }
    }
    default: return { from: back(29), to: null }
  }
})
function params(extra: Record<string, string | number> = {}) {
  return {
    from: period.value.from.toISOString(), to: period.value.to?.toISOString() ?? '', tz,
    merchant: f.merchant, branch_id: f.branch, feature: f.feature, model: f.model, status: f.status,
    ref_kind: f.refId ? f.refKind : '', ref_id: f.refId, relay_id: f.relay, key_id: f.key, call_group: f.group, ...extra,
  }
}

async function loadSummary() {
  sum.value = await get<Summary>('/admin/ai-usage' + qs(params()))
  for (const m of sum.value.models) seenModels.add(m.key)
  for (const l of sum.value.lines) {
    if (l.relay_id) seenRelays.set(l.relay_id, l.relay_name)
    if (l.key_id && l.relay_id) seenKeys.set(l.key_id, { relay: l.relay_id, hint: l.key_hint })
  }
}
async function loadCalls() {
  Object.assign(calls, await get<{ items: AICall[]; total: number }>('/admin/ai-usage/calls' + qs(params({ page: page.value }))))
}
async function reload(keepPage = false) {
  if (!keepPage) page.value = 1
  loading.value = true
  try { await Promise.all([loadSummary(), loadCalls()]); error.value = '' } catch (e) { error.value = (e as Error).message }
  loading.value = false
  remember()
}
async function go(p: number) {
  page.value = p
  try { await loadCalls(); error.value = '' } catch (e) { error.value = (e as Error).message }
  remember()
}
// the filters live in the address, so that a traced call can be sent on
function remember() {
  void router.replace({ query: Object.fromEntries(Object.entries({
    range: f.range === '30d' ? '' : f.range, from: f.range === 'custom' ? f.from : '', to: f.range === 'custom' ? f.to : '',
    merchant: f.merchant, branch_id: f.branch || '', feature: f.feature, model: f.model, status: f.status,
    ref_kind: f.refId ? f.refKind : '', ref_id: f.refId || '', relay_id: f.relay || '', key_id: f.key || '', call_group: f.group,
    page: page.value > 1 ? page.value : '', call: open.value?.call.id ?? '',
  }).filter(([, v]) => v !== '' && v != null).map(([k, v]) => [k, String(v)])) })
}

const merchants = computed(() => {
  const seen = new Map<number, string>()
  for (const b of branches.value) seen.set(b.merchant_id, b.merchant_name)
  return [...seen].map(([id, name]) => ({ id, name })).sort((a, b) => a.name.localeCompare(b.name))
})
const stores = computed(() => branches.value.filter(b => String(b.merchant_id) === f.merchant))
const models = computed(() => [...seenModels].sort())
const filtered = computed(() => !!(f.merchant || f.branch || f.feature || f.model || f.status || f.refId || f.relay || f.key || f.group))
const relays = computed(() => [...seenRelays].map(([id, name]) => ({ id, name })).sort((a, b) => a.name.localeCompare(b.name)))
const keys = computed(() => [...seenKeys].filter(([, k]) => k.relay === f.relay).map(([id, k]) => ({ id, hint: k.hint })))
function pickRelay(id: number) { f.relay = id; f.key = 0; void reload() }
function pickLine(l: Line) {
  if (!l.relay_id) return
  if (l.key_id && f.key === l.key_id) { f.key = 0 } else { f.relay = l.relay_id; f.key = l.key_id ?? 0 }
  void reload()
}
function onlyCall(c: AICall) { f.group = c.call_group; close(); void reload() }
// how a line answered, in a few words
const outcome = (c: AICall) => (c.status === 'ok' ? t('ai.ok') : label('ad.set.ai_err.', c.error_code) + (c.http_status ? ' ' + c.http_status : ''))
const hit = (l: Line) => { const p = l.input_tokens + l.cache_read_tokens + l.cache_write_tokens; return p ? Math.round((l.cache_read_tokens * 100) / p) + '%' : '—' }

function pickRange(r: Range) {
  f.range = r
  if (r === 'custom' && !f.from) { f.from = ymd(period.value.from); f.to = '' }
  void reload()
}
function pickMerchant(key: string) { f.merchant = key; f.branch = 0; void reload() }
function pickStore(id: number) { f.branch = id; void reload() }
function pickFeature(key: string) { f.feature = f.feature === key ? '' : key; void reload() }
function pickModel(key: string) { f.model = f.model === key ? '' : key; void reload() }
function onlyTask(c: AICall) {
  if (!c.ref_kind || !c.ref_id) return
  f.refKind = c.ref_kind; f.refId = c.ref_id
  close(); void reload()
}
function clearAll() {
  Object.assign(f, { merchant: '', branch: 0, feature: '', model: '', status: '', refKind: '', refId: 0, relay: 0, key: 0, group: '' })
  void reload()
}
const merchantName = (g: Group) => (g.key === 'platform' ? t('ai.platform') : g.name || '#' + g.id)
const callFor = (c: AICall) => (c.merchant_id ? c.merchant_name || '#' + c.merchant_id : t('ai.platform'))
const who = (c: AICall) => c.actor_name || label('ai.a.', c.actor_kind)
// the message assistant's calls are grouped by conversation, not by task
const isThread = (c: AICall) => c.ref_kind === 'chat_thread' || c.ref_kind === 'support_thread'

// tokens per day over every day of the period, the empty ones too
const days = computed(() => {
  const by = new Map((sum.value?.days ?? []).map(d => [d.day, d]))
  const out: { day: string; time: string; input: number; output: number }[] = []
  const end = period.value.to ?? new Date()
  for (let d = new Date(period.value.from); d < end && out.length < 400; d.setDate(d.getDate() + 1)) {
    const x = by.get(ymd(d))
    out.push({ day: ymd(d), time: d.toISOString(), input: x?.input_tokens ?? 0, output: x?.output_tokens ?? 0 })
  }
  return out
})
const series = computed<ChartSeries[]>(() => [
  { key: 'in', label: t('ai.chart_in'), color: '#257de0', values: days.value.map(d => d.input) },
  { key: 'out', label: t('ai.chart_out'), color: '#f47230', values: days.value.map(d => d.output) },
])

// the trace of one call
const open = ref<CallDetail | null>(null), opening = ref(0), detailErr = ref('')
const pictures = reactive<Record<number, string>>({})
async function show(id: number) {
  opening.value = id; detailErr.value = ''
  try { close(false); open.value = await get<CallDetail>('/admin/ai-usage/calls/' + id) } catch (e) { detailErr.value = (e as Error).message }
  opening.value = 0
  remember()
}
function close(save = true) {
  for (const k of Object.keys(pictures)) { URL.revokeObjectURL(pictures[+k]); delete pictures[+k] }
  open.value = null
  if (save) remember()
}
async function showPicture(img: number) {
  const imp = open.value?.import
  if (!imp || pictures[img]) return
  try { pictures[img] = await blob(`/admin/branches/${imp.branch_id}/image-imports/${imp.id}/images/${img}`) } catch (e) { detailErr.value = (e as Error).message }
}
const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape' && open.value) close() }

async function exportCSV() {
  try {
    const url = await blob('/admin/ai-usage/export' + qs(params()))
    const a = document.createElement('a')
    a.href = url
    a.download = `token-usage-${ymd(new Date())}.csv`
    a.click()
    setTimeout(() => URL.revokeObjectURL(url), 10000)
  } catch (e) { error.value = (e as Error).message }
}

watch(() => [f.from, f.to], () => { if (f.range === 'custom') void reload() })
onMounted(async () => {
  window.addEventListener('keydown', onKey)
  get<{ branches: AdminBranch[] }>('/admin/branches').then(r => { branches.value = r.branches }, () => {})
  await reload(true)
  const id = Number(q('call'))
  if (id) void show(id)
})
onUnmounted(() => { window.removeEventListener('keydown', onKey); close(false) })
</script>

<template>
  <div class="adm-page ai-usage">
    <div class="banner info">{{ t('ai.intro') }}
      <span v-if="sum" class="ai-service" data-testid="ai-service">
        <template v-if="sum.service.source === 'pool'">{{ t('ai.service_pool', { n: sum.service.lines }) }}</template>
        <template v-else-if="sum.service.source === 'relay'">{{ t('ai.service_relay', { h: sum.service.endpoint, p: t('ad.set.p_' + sum.service.protocol) }) }}</template>
        <template v-else-if="sum.service.source === 'anthropic'">{{ t('ai.service_anthropic') }}</template>
        <template v-else>{{ t('ai.service_off') }}</template>
        · <router-link to="/admin/ai-relays">{{ t('ai.service_set') }}</router-link>
      </span>
    </div>

    <div class="row wrap filters">
      <div class="tabs"><button v-for="r in ranges" :key="r" :class="{ on: f.range === r }" :data-range="r" @click="pickRange(r)">{{ t('ai.range.' + r) }}</button></div>
      <template v-if="f.range === 'custom'">
        <label class="row small muted">{{ t('ad.from') }} <input v-model="f.from" type="date" style="width:150px" /></label>
        <label class="row small muted">{{ t('ad.to') }} <input v-model="f.to" type="date" style="width:150px" /></label>
      </template>
      <select :value="f.merchant" style="width:180px" data-testid="ai-merchant" @change="pickMerchant(($event.target as HTMLSelectElement).value)">
        <option value="">{{ t('ai.all_merchants') }}</option>
        <option value="platform">{{ t('ai.platform') }}</option>
        <option v-for="m in merchants" :key="m.id" :value="String(m.id)">{{ m.name }}</option>
      </select>
      <select v-if="stores.length" :value="f.branch" style="width:170px" data-testid="ai-store" @change="pickStore(Number(($event.target as HTMLSelectElement).value))">
        <option :value="0">{{ t('ai.all_stores') }}</option>
        <option v-for="b in stores" :key="b.id" :value="b.id">{{ b.name }}</option>
      </select>
      <select v-model="f.feature" style="width:150px" data-testid="ai-feature" @change="reload()">
        <option value="">{{ t('ai.all_features') }}</option>
        <option v-for="x in FEATURES" :key="x" :value="x">{{ featureName(x) }}</option>
      </select>
      <select v-model="f.model" style="width:170px" data-testid="ai-model-filter" @change="reload()">
        <option value="">{{ t('ai.all_models') }}</option>
        <option v-for="m in models" :key="m" :value="m">{{ m }}</option>
      </select>
      <select v-model="f.status" style="width:110px" data-testid="ai-status" @change="reload()">
        <option value="">{{ t('ai.all_status') }}</option>
        <option value="ok">{{ t('ai.ok') }}</option>
        <option value="failed">{{ t('ai.failed') }}</option>
      </select>
      <select v-if="relays.length" :value="f.relay" style="width:150px" data-testid="ai-relay" @change="pickRelay(Number(($event.target as HTMLSelectElement).value))">
        <option :value="0">{{ t('ai.all_relays') }}</option>
        <option v-for="r in relays" :key="r.id" :value="r.id">{{ r.name }}</option>
      </select>
      <select v-if="f.relay && keys.length" v-model.number="f.key" style="width:130px" data-testid="ai-key" @change="reload()">
        <option :value="0">{{ t('ai.all_keys') }}</option>
        <option v-for="k in keys" :key="k.id" :value="k.id">…{{ k.hint }}</option>
      </select>
      <span v-if="f.group" class="tag info" data-testid="ai-group">{{ t('ai.call_group', { g: f.group.slice(0, 8) }) }}
        <button class="x" :aria-label="t('ai.reset')" @click="f.group = ''; reload()">×</button></span>
      <span v-if="f.refId" class="tag info" data-testid="ai-task">{{ has('ai.r.' + f.refKind) ? t('ai.r.' + f.refKind, { id: f.refId }) : `${f.refKind} #${f.refId}` }}
        <button class="x" :aria-label="t('ai.reset')" @click="f.refId = 0; reload()">×</button></span>
      <button v-if="filtered" class="btn small" data-testid="ai-reset" @click="clearAll">{{ t('ai.reset') }}</button>
      <span class="grow"></span>
      <button class="btn" data-testid="ai-export" @click="exportCSV">{{ t('ai.export') }}</button>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>

    <template v-if="sum">
      <div class="adm-grid5 stat" :style="loading ? 'opacity:.5' : ''">
        <div class="card"><div class="muted small">{{ t('ai.k.calls') }}</div><div class="v" data-testid="ai-calls">{{ sum.totals.calls.toLocaleString('en-US') }}</div>
          <div class="small" :class="sum.totals.failed ? 'bad-text' : 'muted'">{{ t('ai.k.failed', { n: sum.totals.failed }) }}</div></div>
        <div class="card"><div class="muted small">{{ t('ai.k.tokens') }}</div><div class="v" data-testid="ai-tokens" :title="sum.totals.tokens.toLocaleString('en-US')">{{ tokens(sum.totals.tokens) }}</div>
          <div class="small muted">{{ t('ai.k.io', { i: tokens(sum.totals.input_tokens), o: tokens(sum.totals.output_tokens) }) }}</div></div>
        <div class="card"><div class="muted small">{{ t('ai.k.cache') }}</div><div class="v">{{ tokens(sum.totals.cache_read_tokens + sum.totals.cache_write_tokens) }}</div>
          <div class="small muted">{{ t('ai.k.cache_rw', { r: tokens(sum.totals.cache_read_tokens), w: tokens(sum.totals.cache_write_tokens) }) }}</div></div>
        <div class="card"><div class="muted small">{{ t('ai.k.cost') }}</div><div class="v" data-testid="ai-cost">{{ usd(sum.totals.cost_usd) }}</div>
          <div v-if="sum.totals.unpriced" class="small muted">{{ t('ai.k.unpriced', { n: sum.totals.unpriced }) }}</div></div>
        <div class="card"><div class="muted small">{{ t('ai.k.last') }}</div><div class="v small-v">{{ sum.totals.last_at ? fmtDateTime(sum.totals.last_at) : t('ai.k.none') }}</div></div>
      </div>

      <div class="card" :style="loading ? 'opacity:.5' : ''">
        <div class="head"><h2>{{ t('ai.chart') }}</h2></div>
        <Chart kind="bars" :times="days.map(d => d.time)" :step-seconds="86400" :series="series" :format="tokens" :label="t('ai.chart')" :min-max="1000" />
      </div>

      <div class="card flush">
        <div class="head"><h2>{{ f.merchant ? t('ai.by_store') : t('ai.by_merchant') }}</h2><span class="small muted">{{ t('ai.by_hint') }}</span></div>
        <table class="data" :data-testid="f.merchant ? 'ai-by-store' : 'ai-by-merchant'">
          <thead><tr><th>{{ f.merchant ? t('ai.c.store') : t('ai.c.merchant') }}</th><th v-if="!f.merchant" class="right">{{ t('ai.c.stores') }}</th>
            <th class="right">{{ t('ai.c.calls') }}</th><th class="right">{{ t('ai.c.failed') }}</th><th class="right">{{ t('ai.c.input') }}</th><th class="right">{{ t('ai.c.output') }}</th>
            <th class="right">{{ t('ai.c.cache') }}</th><th class="right">{{ t('ai.c.tokens') }}</th><th class="right">{{ t('ai.c.cost') }}</th><th>{{ t('ai.c.last') }}</th></tr></thead>
          <tbody>
            <template v-if="!f.merchant">
              <tr v-for="g in sum.merchants" :key="g.key" class="click" :data-merchant="g.key" @click="pickMerchant(g.key)">
                <td :data-label="t('ai.c.merchant')"><b>{{ merchantName(g) }}</b></td>
                <td class="right num" :data-label="t('ai.c.stores')">{{ g.key === 'platform' ? '' : g.stores }}</td>
                <td class="right num" :data-label="t('ai.c.calls')">{{ g.calls }}</td>
                <td class="right num" :data-label="t('ai.c.failed')"><span :class="{ 'bad-text': g.failed }">{{ g.failed }}</span></td>
                <td class="right num" :data-label="t('ai.c.input')">{{ tokens(g.input_tokens) }}</td>
                <td class="right num" :data-label="t('ai.c.output')">{{ tokens(g.output_tokens) }}</td>
                <td class="right num" :data-label="t('ai.c.cache')">{{ tokens(g.cache_read_tokens + g.cache_write_tokens) }}</td>
                <td class="right num" :data-label="t('ai.c.tokens')"><b>{{ tokens(g.tokens) }}</b></td>
                <td class="right num" :data-label="t('ai.c.cost')">{{ usd(g.cost_usd) }}</td>
                <td class="small muted" :data-label="t('ai.c.last')">{{ g.last_at ? fmtDateTime(g.last_at) : '' }}</td>
              </tr>
              <tr v-if="!sum.merchants.length"><td colspan="10" class="muted">{{ t('ai.no_calls') }}</td></tr>
            </template>
            <template v-else>
              <tr v-for="g in sum.stores" :key="g.id" class="click" :class="{ picked: f.branch === g.id }" :data-store="g.id" @click="g.id && pickStore(f.branch === g.id ? 0 : g.id!)">
                <td :data-label="t('ai.c.store')"><b>{{ g.name || (f.merchant === 'platform' ? t('ai.platform') : '—') }}</b></td>
                <td class="right num" :data-label="t('ai.c.calls')">{{ g.calls }}</td>
                <td class="right num" :data-label="t('ai.c.failed')"><span :class="{ 'bad-text': g.failed }">{{ g.failed }}</span></td>
                <td class="right num" :data-label="t('ai.c.input')">{{ tokens(g.input_tokens) }}</td>
                <td class="right num" :data-label="t('ai.c.output')">{{ tokens(g.output_tokens) }}</td>
                <td class="right num" :data-label="t('ai.c.cache')">{{ tokens(g.cache_read_tokens + g.cache_write_tokens) }}</td>
                <td class="right num" :data-label="t('ai.c.tokens')"><b>{{ tokens(g.tokens) }}</b></td>
                <td class="right num" :data-label="t('ai.c.cost')">{{ usd(g.cost_usd) }}</td>
                <td class="small muted" :data-label="t('ai.c.last')">{{ g.last_at ? fmtDateTime(g.last_at) : '' }}</td>
              </tr>
              <tr v-if="!sum.stores.length"><td colspan="9" class="muted">{{ t('ai.no_calls') }}</td></tr>
            </template>
          </tbody>
        </table>
      </div>

      <div v-if="sum.assistant" class="card" data-testid="ai-steps">
        <div class="head"><h2>{{ t('ai.as.title') }}</h2><span class="small muted">{{ t('ai.as.hint') }}</span></div>
        <div class="as-kpis">
          <div><small>{{ t('ai.as.per') }}</small><b data-testid="ai-per-inquiry">{{ usd(sum.assistant.per_inquiry_usd) }}</b><span>{{ t('ai.as.inquiries', { n: sum.assistant.inquiries }) }}</span></div>
          <div><small>{{ t('ai.as.cost') }}</small><b>{{ usd(sum.assistant.cost_usd) }}</b></div>
          <div><small>{{ t('ai.as.gated') }}</small><b>{{ gatedPct }}</b><span>{{ t('ai.as.gated_n', { n: sum.assistant.gated }) }}</span></div>
          <div><small>{{ t('ai.as.cache') }}</small><b>{{ Math.round(sum.assistant.cache_ratio * 100) }}%</b><span>{{ t('ai.as.cache_hint') }}</span></div>
          <div><small>{{ t('ai.as.batch') }}</small><b>{{ sum.assistant.batch_calls }}</b><span>{{ t('ai.as.batch_n', { n: sum.assistant.batch_calls }) }}</span></div>
        </div>
        <div v-for="g in steps" :key="g.key" class="as-step" :data-step="g.key">
          <span>{{ stepName(g.key) }}</span>
          <i><em :style="{ width: (stepTop ? Math.max(1, stepBy(g) * 100 / stepTop) : 0) + '%' }"></em></i>
          <b class="num">{{ usd(g.cost_usd) }}<template v-if="stepCost"> · {{ Math.round(g.cost_usd * 100 / stepCost) }}%</template></b>
          <small class="muted num">{{ t('ai.as.calls', { n: g.calls }) }}</small>
        </div>
      </div>

      <div class="adm-grid2">
        <div v-for="part in (['features', 'models'] as const)" :key="part" class="card flush">
          <div class="head"><h2>{{ t(part === 'features' ? 'ai.by_feature' : 'ai.by_model') }}</h2></div>
          <table class="data" :data-testid="'ai-by-' + part">
            <thead><tr><th>{{ t(part === 'features' ? 'ai.c.feature' : 'ai.c.model') }}</th><th class="right">{{ t('ai.c.calls') }}</th>
              <th class="right">{{ t('ai.c.tokens') }}</th><th class="right">{{ t('ai.c.cost') }}</th></tr></thead>
            <tbody>
              <tr v-for="g in sum[part]" :key="g.key" class="click" :class="{ picked: (part === 'features' ? f.feature : f.model) === g.key }" :data-key="g.key"
                @click="part === 'features' ? pickFeature(g.key) : pickModel(g.key)">
                <td :data-label="t(part === 'features' ? 'ai.c.feature' : 'ai.c.model')" :class="{ mono: part === 'models' }">{{ part === 'features' ? featureName(g.key) : g.key }}</td>
                <td class="right num" :data-label="t('ai.c.calls')">{{ g.calls }}<span v-if="g.failed" class="bad-text small"> ({{ g.failed }})</span></td>
                <td class="right num" :data-label="t('ai.c.tokens')">{{ tokens(g.tokens) }}</td>
                <td class="right num" :data-label="t('ai.c.cost')">{{ g.cost_usd || !g.unpriced ? usd(g.cost_usd) : '—' }}</td>
              </tr>
              <tr v-if="!sum[part].length"><td colspan="4" class="muted">{{ t('ai.no_calls') }}</td></tr>
            </tbody>
          </table>
        </div>
      </div>

      <div v-if="sum.lines.length" class="card flush">
        <div class="head"><h2>{{ t('ai.by_line') }}</h2><span class="small muted">{{ t('ai.by_line_hint') }}</span></div>
        <table class="data" data-testid="ai-by-line">
          <thead><tr><th>{{ t('ai.c.relay') }}</th><th>{{ t('ai.c.key') }}</th><th class="right">{{ t('ai.c.calls') }}</th><th class="right">{{ t('ai.c.failed') }}</th>
            <th class="right">{{ t('ai.c.rate') }}</th><th class="right">{{ t('ai.c.switched') }}</th><th class="right">{{ t('ai.c.input') }}</th><th class="right">{{ t('ai.c.output') }}</th>
            <th class="right">{{ t('ai.c.hit') }}</th><th class="right">{{ t('ai.c.cost') }}</th><th class="right">{{ t('ai.c.millis') }}</th></tr></thead>
          <tbody>
            <tr v-for="l in sum.lines" :key="`${l.relay_id}-${l.key_id}-${l.endpoint}`" :class="{ click: !!l.relay_id, picked: !!l.key_id && f.key === l.key_id }"
              :data-line="l.relay_name + (l.key_hint ? '-' + l.key_hint : '')" @click="pickLine(l)">
              <td :data-label="t('ai.c.relay')"><b>{{ l.relay_name || t('ai.old_line', { h: l.endpoint || '—' }) }}</b></td>
              <td class="mono" :data-label="t('ai.c.key')">{{ l.key_hint ? '…' + l.key_hint : '' }}</td>
              <td class="right num" :data-label="t('ai.c.calls')">{{ l.calls }}</td>
              <td class="right num" :data-label="t('ai.c.failed')"><span :class="{ 'bad-text': l.failed }">{{ l.failed }}</span></td>
              <td class="right num" :data-label="t('ai.c.rate')">{{ l.rate }}</td>
              <td class="right num" :data-label="t('ai.c.switched')">{{ l.switched }}</td>
              <td class="right num" :data-label="t('ai.c.input')">{{ tokens(l.input_tokens + l.cache_read_tokens + l.cache_write_tokens) }}</td>
              <td class="right num" :data-label="t('ai.c.output')">{{ tokens(l.output_tokens) }}</td>
              <td class="right num" :data-label="t('ai.c.hit')">{{ hit(l) }}</td>
              <td class="right num" :data-label="t('ai.c.cost')">{{ usd(l.cost_usd) }}</td>
              <td class="right num" :data-label="t('ai.c.millis')">{{ ms(l.millis) }}</td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-if="sum.months.length" class="card flush" data-testid="ai-months">
        <div class="head"><h2>{{ t('ai.months') }}</h2><span class="small muted">{{ t('ai.months_hint') }}</span></div>
        <table class="data">
          <thead><tr><th>{{ t('ai.c.month') }}</th><th>{{ t('ai.c.merchant') }} / {{ t('ai.c.store') }}</th><th class="right">{{ t('ai.c.calls') }}</th>
            <th class="right">{{ t('ai.c.failed') }}</th><th class="right">{{ t('ai.c.tokens') }}</th><th class="right">{{ t('ai.c.cost') }}</th></tr></thead>
          <tbody>
            <tr v-for="m in sum.months" :key="`${m.month}-${m.merchant_id}-${m.branch_id}`" :data-month="m.month" :data-store="m.branch_id">
              <td class="num" :data-label="t('ai.c.month')">{{ m.month }}</td>
              <td :data-label="t('ai.c.merchant')"><b>{{ m.merchant_id ? m.merchant_name : t('ai.platform') }}</b><div v-if="m.branch_id" class="small muted">{{ m.branch_name }}</div></td>
              <td class="right num" :data-label="t('ai.c.calls')">{{ m.calls }}</td>
              <td class="right num" :data-label="t('ai.c.failed')"><span :class="{ 'bad-text': m.failed }">{{ m.failed }}</span></td>
              <td class="right num" :data-label="t('ai.c.tokens')">{{ tokens(m.tokens) }}</td>
              <td class="right num" :data-label="t('ai.c.cost')">{{ usd(m.cost_usd) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>

    <div class="card flush">
      <div class="head"><h2>{{ t('ai.calls') }}</h2><span class="small muted">{{ t('ai.calls_hint') }}</span></div>
      <table class="data" data-testid="ai-call-list">
        <thead><tr><th>{{ t('ai.c.time') }}</th><th>{{ t('ai.c.merchant') }} / {{ t('ai.c.store') }}</th><th>{{ t('ai.c.feature') }}</th><th>{{ t('ai.c.who') }}</th>
          <th>{{ t('ai.c.ref') }}</th><th>{{ t('ai.c.model') }}</th><th>{{ t('ai.c.line') }}</th><th class="right">{{ t('ai.c.input') }}</th><th class="right">{{ t('ai.c.output') }}</th>
          <th class="right">{{ t('ai.c.cost') }}</th><th class="right">{{ t('ai.c.millis') }}</th><th>{{ t('ai.c.status') }}</th></tr></thead>
        <tbody>
          <tr v-for="c in calls.items" :key="c.id" class="click" :class="{ picked: open?.call.id === c.id }" :data-call="c.id" @click="show(c.id)">
            <td class="num" :data-label="t('ai.c.time')">{{ fmtDateTime(c.created_at) }}</td>
            <td :data-label="t('ai.c.merchant')"><b>{{ callFor(c) }}</b><div v-if="c.branch_name" class="small muted">{{ c.branch_name }}</div></td>
            <td :data-label="t('ai.c.feature')">{{ featureName(c.feature) }}</td>
            <td :data-label="t('ai.c.who')">{{ who(c) }}<div class="small muted">{{ label('ai.a.', c.actor_kind) }}</div></td>
            <td class="small" :data-label="t('ai.c.ref')">{{ refText(c) }}<div v-if="c.detail" class="muted ellipsis" :title="c.detail">{{ c.detail }}</div></td>
            <td class="mono small nowrap" :data-label="t('ai.c.model')">{{ c.model }}<div v-if="c.served_model && c.served_model !== c.model" class="muted">→ {{ c.served_model }}</div></td>
            <td class="small nowrap" :data-label="t('ai.c.line')" data-testid="ai-call-line">{{ lineName(c) }}
              <div v-if="c.switches" class="muted">{{ t('ai.switches', { n: c.switches }) }}</div><div v-else-if="c.switched" class="muted">{{ t('ai.moved_on') }}</div></td>
            <td class="right num" :data-label="t('ai.c.input')">{{ tokens(c.input_tokens + c.cache_read_tokens + c.cache_write_tokens) }}</td>
            <td class="right num" :data-label="t('ai.c.output')">{{ tokens(c.output_tokens) }}</td>
            <td class="right num" :data-label="t('ai.c.cost')">{{ usd(c.cost_usd) }}</td>
            <td class="right num" :data-label="t('ai.c.millis')">{{ ms(c.millis) }}</td>
            <td :data-label="t('ai.c.status')">
              <span class="tag" :class="c.status === 'ok' ? 'ok' : 'bad'">{{ t(c.status === 'ok' ? 'ai.ok' : 'ai.failed') }}</span>
              <div v-if="c.status === 'failed' && (c.error_code || c.http_status)" class="small bad-text">{{ label('ad.set.ai_err.', c.error_code) }}<template v-if="c.http_status"> · {{ c.http_status }}</template></div>
              <div v-if="c.attempt > 1 || c.degraded" class="small muted">{{ t('ai.attempt', { n: c.attempt }) }}</div>
            </td>
          </tr>
          <tr v-if="!calls.items.length"><td colspan="12" class="muted">{{ t('ai.no_calls') }}</td></tr>
        </tbody>
      </table>
    </div>
    <Pager :total="calls.total" :page="page" :size="SIZE" @go="go" />
    <div v-if="detailErr && !open" class="banner bad">{{ detailErr }}</div>

    <div v-if="open" class="sheet-mask" @click.self="close()">
      <div class="sheet ai-sheet" role="dialog" aria-modal="true" data-testid="ai-detail">
        <div class="sheet-head row">
          <b>{{ t('ai.d.title', { id: open.call.id }) }}</b>
          <span class="tag" :class="open.call.status === 'ok' ? 'ok' : 'bad'">{{ t(open.call.status === 'ok' ? 'ai.ok' : 'ai.failed') }}</span>
          <span class="grow"></span>
          <button class="btn small" @click="close()">{{ t('ai.d.close') }}</button>
        </div>
        <div class="sheet-body">
          <div v-if="detailErr" class="banner bad">{{ detailErr }}</div>
          <dl class="kv">
            <dt>{{ t('ai.d.when') }}</dt><dd class="num">{{ fmtDateTime(open.call.started_at) }} → {{ fmtDateTime(open.call.created_at) }} · {{ ms(open.call.millis) }}</dd>
            <dt>{{ t('ai.d.for') }}</dt><dd>{{ callFor(open.call) }}<template v-if="open.call.branch_name"> · {{ open.call.branch_name }}</template> · {{ who(open.call) }}<template v-if="open.call.actor_name">（{{ label('ai.a.', open.call.actor_kind) }}）</template></dd>
            <dt>{{ t('ai.d.use') }}</dt><dd>{{ featureName(open.call.feature) }}<template v-if="refText(open.call)"> · {{ refText(open.call) }}</template>
              <template v-if="open.call.try"> · {{ t('ai.try', { n: open.call.try }) }}</template> · {{ t('ai.attempt', { n: open.call.attempt }) }}
              <div v-if="open.call.detail" class="small muted">{{ open.call.detail }}</div></dd>
            <dt>{{ t('ai.d.service') }}</dt><dd>{{ label('ai.s.', open.call.source) }}<template v-if="open.call.protocol"> · {{ t('ad.set.p_' + open.call.protocol) }}</template>
              <span v-if="open.call.endpoint" class="mono"> · {{ open.call.endpoint }}</span></dd>
            <template v-if="open.call.relay_name">
              <dt>{{ t('ai.d.line') }}</dt><dd data-testid="ai-line">{{ lineName(open.call) }}<template v-if="open.call.route"> · {{ routeText(open.call.route) }}</template>
                <template v-if="open.call.price_ratio != null && open.call.price_ratio !== 1"> · {{ t('ai.d.ratio', { n: open.call.price_ratio }) }}</template></dd>
            </template>
            <dt>{{ t('ai.d.model') }}</dt><dd class="mono">{{ open.call.model }}<template v-if="open.call.served_model && open.call.served_model !== open.call.model"> → {{ open.call.served_model }}</template></dd>
            <dt>{{ t('ai.d.tokens') }}</dt><dd class="num">
              {{ t('ai.c.input') }} {{ open.call.input_tokens.toLocaleString('en-US') }} · {{ t('ai.c.output') }} {{ open.call.output_tokens.toLocaleString('en-US') }}
              · {{ t('ai.d.cache_rw', { r: open.call.cache_read_tokens.toLocaleString('en-US'), w: open.call.cache_write_tokens.toLocaleString('en-US') }) }} · {{ usd(open.call.cost_usd) }}
              <div v-if="!open.call.usage_known" class="small muted">{{ t('ai.d.usage_unknown') }}</div></dd>
            <template v-if="open.call.response_id || open.call.request_id">
              <dt>{{ t('ai.d.ids') }}</dt><dd class="mono small" data-testid="ai-ids">{{ open.call.response_id || '—' }} / {{ open.call.request_id || '—' }}<div v-if="open.call.request_id" class="muted">{{ t('ai.d.ids_hint') }}</div></dd>
            </template>
            <template v-if="open.call.degraded">
              <dt>{{ t('ai.d.degraded') }}</dt><dd><span class="mono">{{ open.call.degraded }}</span><div class="small muted">{{ t('ai.d.degraded_hint') }}</div></dd>
            </template>
            <template v-if="open.call.status === 'failed' || open.call.stop_reason === 'max_tokens' || open.call.stop_reason === 'refusal'">
              <dt>{{ t('ai.d.error') }}</dt><dd class="bad-text">
                <b v-if="open.call.error_code">{{ label('ad.set.ai_err.', open.call.error_code) }}</b><span v-if="open.call.http_status"> · HTTP {{ open.call.http_status }}</span>
                <span v-if="open.call.stop_reason === 'max_tokens' || open.call.stop_reason === 'refusal'"> · {{ label('ai.stop.', open.call.stop_reason) }}</span>
                <div v-if="open.call.error" class="small mono">{{ open.call.error }}</div></dd>
            </template>
          </dl>

          <template v-if="open.trail.length > 1">
            <h3>{{ t('ai.d.trail') }}</h3>
            <ol class="trail" data-testid="ai-trail">
              <li v-for="r in open.trail" :key="r.id" class="click" :class="{ picked: r.id === open.call.id, bad: r.status !== 'ok' }" :data-step="r.attempt" @click="r.id !== open.call.id && show(r.id)">
                {{ t('ai.d.trail_step', { n: r.attempt, line: lineName(r), why: routeText(r.route) }) }} ·
                <b :class="r.status === 'ok' ? 'ok-text' : 'bad-text'">{{ outcome(r) }}</b> · {{ ms(r.millis) }}<template v-if="r.switched"> → </template>
              </li>
            </ol>
            <button v-if="f.group !== open.call.call_group" class="btn small" data-testid="ai-only-call" @click="onlyCall(open.call)">{{ t('ai.only_call') }}</button>
          </template>

          <template v-if="open.import">
            <h3>{{ t('ai.d.trace') }} · {{ t('ai.d.import', { id: open.import.id }) }}</h3>
            <div class="small" data-testid="ai-import">
              {{ t('ai.d.import_line', { who: open.import.uploader === 'platform' ? t('ai.a.admin') : open.import.uploader || '—', at: fmtDateTime(open.import.created_at), st: label('ai.st.', open.import.status) }) }}
              <template v-if="open.import.applied_at"> · {{ t('ai.d.import_applied', { at: fmtDateTime(open.import.applied_at) }) }} · {{ t('ai.d.import_done', { c: open.import.created_count, u: open.import.updated_count }) }}</template>
              <template v-if="open.import.undone_at"> · {{ t('ai.d.import_undone', { at: fmtDateTime(open.import.undone_at) }) }}</template>
            </div>
            <div class="small muted" style="margin-top:6px">{{ t('ai.d.pictures') }}</div>
            <div class="pics">
              <div v-for="img in open.import.images" :key="img.id" class="pic" :class="{ here: img.id === open.call.ref_item_id }" :data-picture="img.id">
                <img v-if="pictures[img.id]" :src="pictures[img.id]" :alt="img.filename" />
                <div class="small"><b>{{ t('ai.d.nth', { n: img.seq }) }}</b> · {{ t('ai.r.picture', { id: img.id }) }}<div class="muted">{{ img.filename }}</div><span v-if="img.id === open.call.ref_item_id" class="tag info">{{ t('ai.d.this') }}</span></div>
                <div class="small muted">{{ label('ai.st.', img.status) }} · {{ t('ai.d.picture_items', { n: img.item_count }) }}<template v-if="img.cached"> · {{ t('ai.d.cached') }}</template></div>
                <div v-if="img.error" class="small bad-text">{{ img.error }}</div>
                <button v-if="img.has_content && !pictures[img.id]" class="btn small" :data-testid="'ai-pic-' + img.id" @click="showPicture(img.id)">{{ t('ai.d.show') }}</button>
                <span v-else-if="!img.has_content" class="small muted">{{ t('ai.d.gone') }}</span>
              </div>
            </div>
            <router-link v-if="refLink(open.call)" :to="refLink(open.call)" class="small" data-testid="ai-ref-link">{{ refLinkText(open.call) }}</router-link>
          </template>
          <!-- the message assistant: the conversation the call answered, at the customer's message -->
          <template v-else-if="refLink(open.call)">
            <h3>{{ t('ai.d.trace') }}</h3>
            <div class="small" data-testid="ai-trace">{{ refText(open.call) }}<template v-if="open.call.detail"> · {{ open.call.detail }}</template></div>
            <router-link :to="refLink(open.call)" class="small" data-testid="ai-ref-link">{{ refLinkText(open.call) }}</router-link>
          </template>

          <!-- the floating helper: the question the call answered -->
          <template v-if="open.helper">
            <h3>{{ t('ai.d.trace') }} · {{ t('ai.r.helper_ask', { id: open.helper.id }) }}</h3>
            <dl class="kv" data-testid="ai-helper">
              <dt>{{ t('ai.h.text') }}</dt><dd>{{ open.helper.text || t('ai.h.gone') }}<span v-if="open.helper.follows" class="small muted"> · {{ t('ai.h.follows', { id: open.helper.follows }) }}</span></dd>
              <dt>{{ t('ai.h.page') }}</dt><dd>{{ open.helper.page_title || '—' }} <span class="mono small muted">{{ open.helper.page }}</span> · {{ open.helper.side }} · {{ open.helper.lang }}</dd>
              <dt>{{ t('ai.h.answer') }}</dt><dd>{{ open.helper.kind ? label('ai.h.kind.', open.helper.kind) : label('ai.h.why.', open.helper.why || 'none') }}
                <div v-if="open.helper.say">{{ open.helper.say }}</div>
                <div v-if="open.helper.entries.length" class="small muted">{{ open.helper.entries.map(e => e.title).join(' · ') }}</div></dd>
              <dt>{{ t('ai.h.then') }}</dt><dd>{{ label('ai.h.res.', open.helper.result || 'none') }}<template v-if="open.helper.feedback"> · {{ open.helper.feedback === 'up' ? '👍' : '👎' }}</template>
                <div v-if="open.helper.note" class="small">{{ open.helper.note }}</div></dd>
            </dl>
          </template>

          <template v-if="open.related.length > 1">
            <h3>{{ t(isThread(open.call) ? 'ai.d.related_thread' : 'ai.d.related', { n: open.related.length }) }}</h3>
            <div v-if="open.related_totals" class="small" data-testid="ai-related-sum">{{ t('ai.d.related_sum', { t: open.related_totals.tokens.toLocaleString('en-US'), c: usd(open.related_totals.cost_usd) }) }}</div>
            <table class="data small" data-testid="ai-related">
              <tbody>
                <tr v-for="r in open.related" :key="r.id" class="click" :class="{ picked: r.id === open.call.id }" @click="r.id !== open.call.id && show(r.id)">
                  <td class="num">#{{ r.id }}</td>
                  <td class="num">{{ fmtDateTime(r.created_at) }}</td>
                  <td>{{ refText(r) }}<template v-if="r.try"> · {{ t('ai.try', { n: r.try }) }}</template> · {{ t('ai.attempt', { n: r.attempt }) }}</td>
                  <td class="right num">{{ tokens(r.tokens) }}</td>
                  <td><span class="tag" :class="r.status === 'ok' ? 'ok' : 'bad'">{{ t(r.status === 'ok' ? 'ai.ok' : 'ai.failed') }}</span><span v-if="r.degraded" class="mono muted"> {{ r.degraded }}</span></td>
                </tr>
              </tbody>
            </table>
          </template>
          <button v-if="open.call.ref_kind && open.call.ref_id && f.refId !== open.call.ref_id" class="btn small" style="margin-top:10px" data-testid="ai-only-task" @click="onlyTask(open.call)">{{ t(isThread(open.call) ? 'ai.d.only_thread' : 'ai.d.only_this') }}</button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.card > .head { flex-wrap: wrap; } /* a long hint goes under the heading on a phone */
.filters { gap: 8px; }
.ai-service { display: block; margin-top: 4px; font-weight: 600; }
.small-v { font-size: 16px !important; }
.bad-text { color: var(--bad); } .ok-text { color: var(--ok); }
.trail { margin: 4px 0 8px; padding-inline-start: 20px; display: grid; gap: 4px; font-size: 13px; }
.trail li { cursor: pointer; padding: 3px 6px; border-radius: 6px; }
.trail li.picked { background: #f3f7fd; }
tr.picked td { background: #f3f7fd; }
table.data td.right { text-align: end; }
.nowrap { white-space: nowrap; }
.ellipsis { max-width: 240px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tag .x { border: 0; background: transparent; cursor: pointer; padding: 0 0 0 4px; font-size: 14px; line-height: 1; color: inherit; }
.ai-sheet { max-width: 860px !important; }
.kv { display: grid; grid-template-columns: 150px minmax(0, 1fr); gap: 6px 12px; margin: 0 0 12px; }
.kv dt { color: var(--muted); font-size: 12px; padding-top: 2px; }
.kv dd { margin: 0; word-break: break-word; }
h3 { font-size: 14px; margin: 14px 0 6px; }
.pics { display: grid; grid-template-columns: repeat(auto-fill, minmax(180px, 1fr)); gap: 8px; margin: 6px 0 8px; }
.pic { border: 1px solid var(--line); border-radius: 8px; padding: 8px; display: grid; gap: 4px; align-content: start; }
.pic.here { border-color: var(--brand, #2563eb); }
.pic img { width: 100%; max-height: 220px; object-fit: contain; background: #f6f6f6; border-radius: 6px; }
@media (max-width: 640px) { .kv { grid-template-columns: 1fr; } .kv dt { padding-top: 6px; } }
.as-kpis { display: grid; grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); gap: 10px; margin-bottom: 12px; }
.as-kpis > div { border: 1px solid var(--line); border-radius: 10px; padding: 10px 12px; display: grid; gap: 2px; }
.as-kpis small, .as-kpis span { color: var(--muted); font-size: 12px; } .as-kpis b { font-size: 20px; }
.as-step { display: grid; grid-template-columns: 170px minmax(0, 1fr) 130px 80px; gap: 10px; align-items: center; padding: 5px 0; font-size: 14px; }
.as-step i { display: block; height: 10px; border-radius: 5px; background: #eef1f4; overflow: hidden; } .as-step em { display: block; height: 100%; background: #3b82f6; border-radius: 5px; }
.as-step b { text-align: end; font-weight: 600; } .as-step small { text-align: end; }
@media (max-width: 640px) { .as-step { grid-template-columns: minmax(0, 1fr) auto; } .as-step i, .as-step small { display: none; } }
</style>

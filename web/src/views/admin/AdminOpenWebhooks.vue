<script setup lang="ts">
// 开放平台 › 调用监控 › Webhook (docs/OPEN_API_DESIGN.md §9.2): every
// merchant's addresses, those failing first, how the last 24 hours went;
// one address's deliveries with every try, the message (contacts always
// masked) and sending one again for the merchant, kept in the admin log.
import './openAdminStrings'
import { onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { get, post } from '../../api'
import { t } from '../../i18n'
import Pager from './Pager.vue'
import { poll } from './monitor'
import { count, fmtDateTime, ms, pct, qs } from './util'

interface Hook {
  id: number; merchant_id: number; merchant: string; key_id: number | null; key_name: string; url: string; note: string; hint: string
  types: string[]; all_branches: boolean; branch_ids: number[]; pii: boolean; status: string; disabled_at: string | null; disabled_reason: string
  failing_since: string | null; last_ok_at: string | null; sent_24h: number; failed_24h: number; waiting: number; avg_ms_24h: number
}
interface Summary { endpoints: number; active: number; failing: number; disabled: number; sent_24h: number; failed_24h: number; avg_ms_24h: number; waiting: number }
interface Delivery {
  id: number; event_id: number; type: string; object: string; object_id: number; status: string; attempts: number; next_at: string | null
  last_code: number; last_error: string; last_ms: number; last_at: string | null; created_at: string; can_resend: boolean
}
interface Attempt { n: number; ok: boolean; code: number; error: string; ms: number; at: string }
interface Detail { delivery: Delivery; attempts: Attempt[]; message: unknown; message_id: string; retry_waits: number[] }

const route = useRoute()
const SIZE = 20
const f = reactive({ q: '', status: '', merchant_id: route.query.merchant_id ? String(route.query.merchant_id) : '', page: 1 })
const data = reactive<{ items: Hook[]; total: number; summary: Summary | null }>({ items: [], total: 0, summary: null })
const error = ref('')

async function load() {
  try {
    Object.assign(data, await get('/admin/open-api/webhooks' + qs({ q: f.q.trim(), status: f.status, merchant_id: Number(f.merchant_id) || 0, page: f.page, page_size: SIZE })))
    error.value = ''
  } catch (e) { error.value = (e as Error).message }
}
let stop = () => {}
onMounted(() => { stop = poll(load, 15) })
onUnmounted(() => stop())
function find() { f.page = 1; void load() }
watch(() => route.query.merchant_id, v => { f.merchant_id = v ? String(v) : ''; find() })

const okRate = (s: { sent_24h: number; failed_24h: number }) => s.sent_24h + s.failed_24h ? s.sent_24h / (s.sent_24h + s.failed_24h) : 1
const tone = (h: Hook) => h.status === 'disabled' ? 'bad' : h.failing_since ? 'warn' : 'ok'
const stateKey = (h: Hook) => h.status === 'disabled' ? 'disabled' : h.failing_since ? 'failing' : 'active'
function typesText(types: string[]): string {
  const groups = new Map<string, number>()
  for (const x of types) groups.set(x.split('.')[0], (groups.get(x.split('.')[0]) ?? 0) + 1)
  return types.length > 4 ? [...groups.entries()].map(([g, n]) => `${g}.* (${n})`).join(' · ') : types.join(' · ')
}

// ---- one address ----
const dl = reactive<{ w: Hook | null; status: string; items: Delivery[]; more: boolean; page: number; detail: Detail | null; err: string; busy: boolean }>(
  { w: null, status: '', items: [], more: false, page: 1, detail: null, err: '', busy: false })
async function openHook(h: Hook) { dl.w = h; dl.status = ''; dl.detail = null; dl.err = ''; await loadDeliveries() }
async function loadDeliveries(more = false) {
  if (!dl.w) return
  dl.page = more ? dl.page + 1 : 1
  try {
    const r = await get<{ deliveries: Delivery[]; more: boolean }>(`/admin/open-api/webhooks/${dl.w.id}/deliveries` + qs({ status: dl.status, page: dl.page }))
    dl.items = more ? [...dl.items, ...r.deliveries] : r.deliveries
    dl.more = r.more
  } catch (e) { dl.err = (e as Error).message }
}
async function openDelivery(d: Delivery) {
  dl.err = ''
  try { dl.detail = await get<Detail>(`/admin/open-api/webhooks/${dl.w!.id}/deliveries/${d.id}`) } catch (e) { dl.err = (e as Error).message }
}
async function resend() {
  const d = dl.detail!.delivery
  if (!confirm(t('ad.oa.w.d.resend_confirm'))) return
  dl.busy = true; dl.err = ''
  try {
    await post(`/admin/open-api/webhooks/${dl.w!.id}/deliveries/${d.id}/resend`, {})
    await Promise.all([openDelivery(d), loadDeliveries()])
    dl.err = ''
  } catch (e) { dl.err = (e as Error).message }
  dl.busy = false
}
const dTone: Record<string, string> = { ok: 'ok', pending: 'warn', failed: 'bad' }
const waits = (m: number[]) => m.map(x => x < 60 ? `${x} min` : `${x / 60} h`).join(' → ')
const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape' && !dl.busy) dl.w = null }
onMounted(() => window.addEventListener('keydown', onKey))
onUnmounted(() => window.removeEventListener('keydown', onKey))
</script>

<template>
  <div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="data.summary" class="adm-grid4 stat" data-testid="oaw-cards">
      <div class="card"><div class="muted small">{{ t('ad.oa.w.endpoints') }}</div><div class="v" data-testid="oaw-endpoints">{{ count(data.summary.endpoints) }}</div>
        <div class="small muted">{{ t('ad.oa.w.endpoints_sub', { a: data.summary.active, f: data.summary.failing, d: data.summary.disabled }) }}</div></div>
      <div class="card"><div class="muted small">{{ t('ad.oa.w.ok_rate') }}</div>
        <div class="v" :style="data.summary.failed_24h ? 'color:var(--bad)' : ''">{{ pct(okRate(data.summary)) }}</div>
        <div class="small muted">{{ t('ad.oa.w.ok_sub', { n: count(data.summary.sent_24h), f: count(data.summary.failed_24h) }) }}</div></div>
      <div class="card"><div class="muted small">{{ t('ad.oa.w.avg') }}</div><div class="v">{{ ms(data.summary.avg_ms_24h) }}</div></div>
      <div class="card"><div class="muted small">{{ t('ad.oa.w.waiting') }}</div><div class="v">{{ count(data.summary.waiting) }}</div></div>
    </div>
    <div class="card flush">
      <div class="head">
        <form class="row wrap" @submit.prevent="find">
          <input v-model="f.q" :placeholder="t('ad.oa.w.q')" style="width:220px" data-testid="oaw-q" />
          <input v-model="f.merchant_id" :placeholder="t('ad.oa.w.merchant_id')" inputmode="numeric" style="width:110px" data-testid="oaw-merchant" />
          <select v-model="f.status" style="width:130px" data-testid="oaw-status" @change="find">
            <option value="">{{ t('ad.oa.w.st.all') }}</option>
            <option v-for="s in ['active', 'failing', 'disabled']" :key="s" :value="s">{{ t('ad.oa.w.st.' + s) }}</option>
          </select>
          <button class="btn small">{{ t('ad.oa.find') }}</button>
        </form>
      </div>
      <table class="data" data-testid="oaw-list">
        <thead><tr><th>{{ t('ad.oa.col.merchant') }}</th><th>{{ t('ad.oa.w.col.url') }}</th><th>{{ t('ad.oa.w.col.types') }}</th>
          <th class="right">{{ t('ad.oa.w.col.day') }}</th><th class="right">{{ t('ad.oa.w.avg') }}</th><th class="right">{{ t('ad.oa.w.waiting') }}</th>
          <th>{{ t('ad.oa.col.state') }}</th></tr></thead>
        <tbody>
          <tr v-for="h in data.items" :key="h.id" class="click" :data-webhook="h.id" :data-state="stateKey(h)" @click="openHook(h)">
            <td>{{ h.merchant }} <span class="muted small">#{{ h.merchant_id }}</span>
              <div class="small muted">{{ h.all_branches ? t('ad.oa.w.all_stores') : t('ad.oa.w.stores_n', { n: h.branch_ids.length }) }}</div></td>
            <td class="mono small oaw-url">{{ h.url }}<div class="muted">{{ h.hint }}<template v-if="h.key_id"> · {{ t('ad.oa.w.by_key', { name: h.key_name }) }}</template>
              <template v-if="h.note"> · {{ h.note }}</template></div></td>
            <td class="mono small" :title="h.types.join(', ')">{{ typesText(h.types) }}</td>
            <td class="right num">{{ h.sent_24h + h.failed_24h ? pct(okRate(h)) : '—' }}<div class="small muted">{{ count(h.sent_24h) }} / {{ count(h.sent_24h + h.failed_24h) }}</div></td>
            <td class="right num">{{ h.sent_24h ? ms(h.avg_ms_24h) : '—' }}</td>
            <td class="right num">{{ count(h.waiting) }}</td>
            <td><span class="tag" :class="tone(h)">{{ t('ad.oa.w.st.' + stateKey(h)) }}</span>
              <div v-if="h.failing_since" class="small muted">{{ t('ad.oa.w.since', { at: fmtDateTime(h.failing_since) }) }}</div>
              <div v-else-if="h.status === 'disabled'" class="small muted">{{ h.disabled_reason ? t('ad.oa.w.off_auto') : t('ad.oa.w.off_hand') }} · {{ fmtDateTime(h.disabled_at) }}</div></td>
          </tr>
          <tr v-if="!data.items.length"><td colspan="7" class="muted">{{ t('ad.oa.w.none') }}</td></tr>
        </tbody>
      </table>
    </div>
    <Pager :total="data.total" :page="f.page" :size="SIZE" @go="p => { f.page = p; void load() }"><span>{{ t('ad.auto_refresh') }}</span></Pager>
    <p class="small muted">{{ t('ad.oa.w.foot') }}</p>

    <template v-if="dl.w">
      <div class="adm-mask" @click="!dl.busy && (dl.w = null)"></div>
      <aside class="adm-drawer oaw-drawer" role="dialog" aria-modal="true" data-testid="oaw-hook">
        <div class="dh row"><b class="grow">{{ t('ad.oa.w.d.title', { m: dl.w.merchant }) }}</b>
          <span class="tag" :class="tone(dl.w)">{{ t('ad.oa.w.st.' + stateKey(dl.w)) }}</span>
          <button class="btn small" :disabled="dl.busy" @click="dl.w = null">×</button></div>
        <div class="db">
          <div class="mono small oaw-url">{{ dl.w.url }}</div>
          <div v-if="dl.err" class="banner bad small" data-testid="oaw-error">{{ dl.err }}</div>
          <div class="row" style="margin:10px 0 6px">
            <select v-model="dl.status" style="width:130px" data-testid="oaw-d-status" @change="loadDeliveries()">
              <option v-for="s in ['', 'ok', 'failed', 'pending']" :key="s" :value="s">{{ t('ad.oa.w.d.s.' + (s || 'all')) }}</option>
            </select>
          </div>
          <table class="data small" data-testid="oaw-deliveries">
            <thead><tr><th>{{ t('ad.time') }}</th><th>{{ t('ad.oa.w.col.types') }}</th><th>{{ t('ad.status') }}</th><th class="right">{{ t('ad.oa.w.d.tries') }}</th>
              <th>{{ t('ad.oa.w.d.reply') }}</th></tr></thead>
            <tbody>
              <tr v-for="d in dl.items" :key="d.id" class="click" :class="{ on: dl.detail?.delivery.id === d.id }" :data-delivery="d.id" :data-type="d.type" @click="openDelivery(d)">
                <td class="num">{{ fmtDateTime(d.created_at) }}</td>
                <td class="mono">{{ d.type }} <span class="muted">{{ d.object }} #{{ d.object_id }}</span></td>
                <td><span class="tag" :class="dTone[d.status]">{{ t('ad.oa.w.d.st.' + d.status) }}</span>
                  <div v-if="d.next_at" class="muted">{{ t('ad.oa.w.d.next', { at: fmtDateTime(d.next_at) }) }}</div></td>
                <td class="right num">{{ d.attempts }}</td>
                <td class="small">{{ d.last_error || (d.last_code ? 'HTTP ' + d.last_code : '—') }}<span v-if="d.attempts" class="muted"> · {{ ms(d.last_ms) }}</span></td>
              </tr>
              <tr v-if="!dl.items.length"><td colspan="5" class="muted">{{ t('ad.oa.w.d.none') }}</td></tr>
            </tbody>
          </table>
          <div v-if="dl.more" class="row center"><button class="btn small" @click="loadDeliveries(true)">{{ t('ad.oa.w.d.more') }}</button></div>

          <template v-if="dl.detail">
            <h3 class="row between">{{ t('ad.oa.w.d.one') }} <span class="mono small">{{ dl.detail.message_id }}</span></h3>
            <table class="data small" data-testid="oaw-attempts">
              <tbody>
                <tr v-for="a in dl.detail.attempts" :key="a.n + a.at" :data-ok="a.ok">
                  <td class="num">{{ fmtDateTime(a.at) }}</td><td>{{ t('ad.oa.w.d.n', { n: a.n }) }}</td>
                  <td><span class="tag" :class="a.ok ? 'ok' : 'bad'">{{ a.code || '—' }}</span></td>
                  <td>{{ ms(a.ms) }}<span v-if="a.error" class="muted"> · {{ a.error }}</span></td>
                </tr>
              </tbody>
            </table>
            <p class="small muted">{{ t('ad.oa.w.d.waits') }}: {{ waits(dl.detail.retry_waits) }}</p>
            <h3>{{ t('ad.oa.w.d.message') }}</h3>
            <pre class="oaw-pre" data-testid="oaw-message">{{ JSON.stringify(dl.detail.message, null, 2) }}</pre>
          </template>
        </div>
        <div class="df">
          <button v-if="dl.detail" class="btn primary" :disabled="dl.busy || !dl.detail.delivery.can_resend || dl.w.status === 'disabled'" data-testid="oaw-resend"
            @click="resend">{{ t('ad.oa.w.d.resend') }}</button>
        </div>
      </aside>
    </template>
  </div>
</template>

<style scoped>
[data-testid="oaw-cards"] { margin-bottom: 12px; }
.oaw-url { word-break: break-all; }
.oaw-drawer { width: 640px; }
.oaw-drawer h3 { font-size: 14px; margin: 14px 0 6px; }
.oaw-pre { background: #1f2328; color: #e8eaed; border-radius: 8px; padding: 10px 12px; font-size: 12px; white-space: pre-wrap; word-break: break-all; max-height: 360px; overflow: auto; margin: 0; }
tr.on td { background: #f5f7fa; }
</style>

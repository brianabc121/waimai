<script setup lang="ts">
// 开放平台 › 接入方 (docs/OPEN_API_DESIGN.md §5.3, §7, §9.1, mockup 12): the
// delivery platforms and aggregators that push orders — their client number
// and secret (shown once), the callback address and its secret, how their
// orders are accepted, where they may call from, their limits; pausing,
// resuming, turning one off with a reason; how its last 24 hours went, its
// 金额不符 orders and its callbacks, a failed one sent again.
import './openAdminStrings'
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { get, post, put } from '../../api'
import { money, t } from '../../i18n'
import { poll } from './monitor'
import { count, fmtDateTime, ms, pct, qs } from './util'

interface PPlatform { id: number; name: string; prefix: string }
interface Partner {
  id: number; name: string; contact: string; platform_ids: number[]; platforms: PPlatform[]; mode: string; client_id: string; secret_hint: string
  old_secret_hint?: string; old_until?: string | null; accept_mode: string; allowed_ips: string[]; callback_url: string; callback_hint: string
  old_callback_until?: string | null; callback_secret?: string; status: string; status_reason: string; status_at: string | null; created_at: string
  last_used_at: string | null; last_used_ip: string; shops: number
}
interface Summary { partner_id: number; pushed: number; mismatch: number; unmatched: number; cancelled: number; refused: number
  reasons: { code: string; count: number }[]; callbacks_ok: number; callbacks_failed: number; callbacks_pending: number }
interface Push { order_id: number; public_no: string; platform_order_no: string; store: string; platform_paid: number; our_total: number; difference: number
  currency: string; created_at: string }
interface Callback { id: number; type: string; shop_ref: string; platform: string; object_id: number | null; status: string; attempts: number
  next_at: string | null; last_code: number; last_error: string; last_ms: number; last_at: string | null; created_at: string }
interface Platform { id: number; name: string; prefix: string; active: boolean }
interface Limit { rate: number; burst: number }

const route = useRoute(), router = useRouter()
const list = ref<Partner[]>([]), mode = ref('live'), sums = ref<Summary[]>([]), error = ref('')
const platforms = ref<Platform[]>([]), limits = ref<Record<string, Limit>>({})
async function load() {
  try {
    const [p, s] = await Promise.all([get<{ partners: Partner[]; mode: string }>('/admin/open-api/partners'),
      get<{ partners: Summary[] }>('/admin/open-api/pushes/summary?hours=24')])
    list.value = p.partners; mode.value = p.mode; sums.value = s.partners; error.value = ''
  } catch (e) { error.value = (e as Error).message }
}
let stop = () => {}
onMounted(async () => {
  stop = poll(load, 30)
  try {
    platforms.value = (await get<{ platforms: Platform[] }>('/admin/platforms')).platforms
    limits.value = (await get<{ partner_defaults: Record<string, Limit> }>('/admin/open-limits')).partner_defaults
  } catch { /* the form still works with the platforms it was given */ }
  if (route.query.id) void pick(Number(route.query.id))
})
onUnmounted(() => stop())
const sumOf = (id: number) => sums.value.find(s => s.partner_id === id)
const okShare = (a: number, b: number) => a + b ? pct(a / (a + b)) : '—'
const live = computed(() => list.value.filter(p => p.mode === mode.value).length)
const tone = (s: string) => ({ active: 'ok', paused: 'warn', disabled: 'bad' }[s] ?? '')

// ---- one partner, or a new one ----
const sel = ref<Partner | null>(null), creating = ref(false)
const f = reactive({ name: '', contact: '', platform_ids: [] as number[], accept_mode: 'auto', allowed_ips: '', callback_url: '' })
const busy = ref(false), dErr = ref(''), saved = ref(''), reason = ref('')
// the secrets made, shown this once: made with its address, a partner has both
const shown = ref<{ what: 'client' | 'callback'; value: string }[]>([])
function fill(p: Partner | null) {
  Object.assign(f, p ? { name: p.name, contact: p.contact, platform_ids: [...p.platform_ids], accept_mode: p.accept_mode,
    allowed_ips: p.allowed_ips.join('\n'), callback_url: p.callback_url } : { name: '', contact: '', platform_ids: [], accept_mode: 'auto', allowed_ips: '', callback_url: '' })
  dErr.value = ''; saved.value = ''; reason.value = ''
}
async function pick(id: number) {
  creating.value = false; shown.value = []
  try { sel.value = (await get<{ partner: Partner }>(`/admin/open-api/partners/${id}`)).partner; fill(sel.value) } catch (e) { error.value = (e as Error).message; return }
  if (route.query.id !== String(id)) void router.replace({ query: { id: String(id) } })
  void loadMine()
}
function startNew() { sel.value = null; creating.value = true; shown.value = []; fill(null); void router.replace({ query: {} }) }
const body = () => ({ name: f.name, contact: f.contact, platform_ids: f.platform_ids, accept_mode: f.accept_mode, callback_url: f.callback_url,
  allowed_ips: f.allowed_ips.split(/[\s,]+/).map(x => x.trim()).filter(Boolean) })
async function save() {
  busy.value = true; dErr.value = ''; saved.value = ''
  try {
    if (creating.value) {
      const r = await post<{ partner: Partner; client_secret: string }>('/admin/open-api/partners', body())
      creating.value = false
      shown.value = [{ what: 'client', value: r.client_secret }]
      if (r.partner.callback_secret) shown.value.push({ what: 'callback', value: r.partner.callback_secret })
      sel.value = { ...r.partner, callback_secret: undefined }
      void router.replace({ query: { id: String(r.partner.id) } })
    } else if (sel.value) {
      sel.value = (await put<{ partner: Partner }>(`/admin/open-api/partners/${sel.value.id}`, body())).partner
      saved.value = t('saved')
    }
    fill(sel.value); void load(); void loadMine()
  } catch (e) { dErr.value = (e as Error).message }
  busy.value = false
}
async function renewSecret() {
  if (!sel.value || !confirm(t('ad.op.renew_q'))) return
  busy.value = true; dErr.value = ''
  try {
    const r = await post<{ partner: Partner; client_secret: string }>(`/admin/open-api/partners/${sel.value.id}/secret`, {})
    sel.value = r.partner; shown.value = [{ what: 'client', value: r.client_secret }]
  } catch (e) { dErr.value = (e as Error).message }
  busy.value = false
}
async function callbackSecret() {
  if (!sel.value || (sel.value.callback_hint && !confirm(t('ad.op.cb_renew_q')))) return
  busy.value = true; dErr.value = ''
  try {
    const r = await post<{ partner: Partner }>(`/admin/open-api/partners/${sel.value.id}/callback-secret`, {})
    shown.value = [{ what: 'callback', value: r.partner.callback_secret ?? '' }]
    sel.value = { ...r.partner, callback_secret: undefined }
  } catch (e) { dErr.value = (e as Error).message }
  busy.value = false
}
const tested = ref<{ ok: boolean; code: number; error: string; ms: number } | null>(null)
async function testCallback() {
  if (!sel.value) return
  busy.value = true; dErr.value = ''; tested.value = null
  try { tested.value = await post(`/admin/open-api/partners/${sel.value.id}/callback-test`, {}) } catch (e) { dErr.value = (e as Error).message }
  busy.value = false
}
async function act(action: 'pause' | 'resume' | 'disable') {
  if (!sel.value) return
  if (action === 'disable' && !confirm(t('ad.op.disable_q', { name: sel.value.name, n: sel.value.shops }))) return
  busy.value = true; dErr.value = ''
  try {
    sel.value = (await post<{ partner: Partner }>(`/admin/open-api/partners/${sel.value.id}/${action}`, { reason: reason.value })).partner
    reason.value = ''; void load()
  } catch (e) { dErr.value = (e as Error).message }
  busy.value = false
}
async function copy(v: string) { try { await navigator.clipboard.writeText(v) } catch { /* the text is on the page */ } }

// ---- its 金额不符 today and its callbacks ----
const mis = ref<Push[]>([])
const cb = reactive<{ status: string; items: Callback[]; more: boolean; page: number; waits: number[] }>({ status: '', items: [], more: false, page: 1, waits: [] })
// picking one partner and then another quickly can be answered out of
// order: only the last request's answer is shown (review a8647ba G-2)
let askedMine = 0
let askedCb = 0
async function loadMine() {
  if (!sel.value) return
  const n = ++askedMine
  const id = sel.value.id
  try {
    const l = (await get<{ pushes: Push[] }>('/admin/open-api/pushes' + qs({ partner_id: id, what: 'mismatch', hours: 24 }))).pushes
    if (n !== askedMine) return
    mis.value = l
    await loadCallbacks()
  } catch (e) { if (n === askedMine) dErr.value = (e as Error).message }
}
// The next page is asked only when nothing is on its way (its button is off
// then): asked while another filter's first page is coming, it would be
// joined to the old filter's rows and the new first page dropped (review
// 21f1e0c F13-4). A list that could not be read says so (F13-8).
const cbBusy = ref(false)
async function loadCallbacks(more = false) {
  if (!sel.value || more && cbBusy.value) return
  const n = ++askedCb
  const page = more ? cb.page + 1 : 1
  cbBusy.value = true
  try {
    const r = await get<{ callbacks: Callback[]; more: boolean; waits_seconds: number[] }>(`/admin/open-api/partners/${sel.value.id}/callbacks` + qs({ status: cb.status, page }))
    if (n !== askedCb) return
    cb.page = page
    cb.items = more ? [...cb.items, ...r.callbacks] : r.callbacks
    cb.more = r.more; cb.waits = r.waits_seconds
  } catch (e) { if (n === askedCb) dErr.value = (e as Error).message }
  if (n === askedCb) cbBusy.value = false
}
watch(() => cb.status, () => { void loadCallbacks() })
async function resend(c: Callback) {
  if (!sel.value) return
  dErr.value = ''
  try { await post(`/admin/open-api/partners/${sel.value.id}/callbacks/${c.id}/resend`, {}); await loadCallbacks() } catch (e) { dErr.value = (e as Error).message }
}
const cTone: Record<string, string> = { ok: 'ok', pending: 'warn', failed: 'bad' }
const waits = (l: number[]) => l.map(s => s < 60 ? `${s} s` : s < 3600 ? `${s / 60} min` : `${s / 3600} h`).join(' → ')
const misShare = computed(() => { const s = sel.value && sumOf(sel.value.id); return s && s.pushed ? pct(s.mismatch / s.pushed) : '' })
const limitText = computed(() => {
  const l = limits.value
  return l.push ? [t('ad.op.lim_push', { r: l.push.rate, s: l.push_store?.rate ?? 0 }), t('ad.op.lim_calls', { r: l.calls?.rate ?? 0 })] : []
})
</script>

<template>
  <div class="adm-page op">
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="card flush">
      <div class="head"><h2>{{ t('ad.op.title') }} <span class="muted small">{{ t('ad.op.sub', { n: live }) }}</span></h2>
        <button class="btn primary small" data-testid="op-new" @click="startNew">＋ {{ t('ad.op.new') }}</button></div>
      <table class="data" data-testid="op-list">
        <thead><tr><th>{{ t('ad.op.col.name') }}</th><th>{{ t('ad.op.col.platforms') }}</th><th>{{ t('ad.op.col.client') }}</th><th>{{ t('ad.op.col.accept') }}</th>
          <th class="right">{{ t('ad.op.col.shops') }}</th><th class="right">{{ t('ad.op.col.pushed') }}</th><th class="right">{{ t('ad.op.col.ok') }}</th>
          <th class="right">{{ t('ad.op.col.mismatch') }}</th><th class="right">{{ t('ad.op.col.callbacks') }}</th><th>{{ t('ad.oa.col.state') }}</th></tr></thead>
        <tbody>
          <tr v-for="p in list" :key="p.id" class="click" :class="{ on: sel?.id === p.id }" :data-partner="p.name" @click="pick(p.id)">
            <td><b>{{ p.name }}</b><span v-if="p.mode !== mode" class="muted small"> · {{ t('ad.op.other_mode') }}</span></td>
            <td class="small">{{ p.platforms.map(x => x.name).join(' · ') }}</td>
            <td class="mono small">{{ p.client_id }}</td>
            <td>{{ t('ad.op.accept.' + p.accept_mode) }}</td>
            <td class="right num">{{ count(p.shops) }}</td>
            <td class="right num">{{ count(sumOf(p.id)?.pushed ?? 0) }}</td>
            <td class="right num">{{ okShare(sumOf(p.id)?.pushed ?? 0, sumOf(p.id)?.refused ?? 0) }}</td>
            <td class="right num" :class="{ bad: (sumOf(p.id)?.mismatch ?? 0) > 0 }">{{ sumOf(p.id)?.pushed ? pct(sumOf(p.id)!.mismatch / sumOf(p.id)!.pushed) : '—' }}</td>
            <td class="right num">{{ okShare(sumOf(p.id)?.callbacks_ok ?? 0, sumOf(p.id)?.callbacks_failed ?? 0) }}</td>
            <td><span class="tag" :class="tone(p.status)" data-testid="op-state">{{ t('ad.op.st.' + p.status) }}</span></td>
          </tr>
          <tr v-if="!list.length"><td colspan="10" class="muted">{{ t('ad.op.none') }}</td></tr>
        </tbody>
      </table>
    </div>
    <p class="small muted">{{ t('ad.op.foot') }}</p>

    <div v-if="shown.length" class="banner warn op-shown" data-testid="op-shown">
      <template v-for="x in shown" :key="x.what">
        <b>{{ t(x.what === 'client' ? 'ad.op.shown_client' : 'ad.op.shown_callback') }}</b>
        <div class="row"><code class="mono grow" :data-testid="'op-secret-' + x.what">{{ x.value }}</code>
          <button class="btn small" @click="copy(x.value)">{{ t('ad.op.copy') }}</button></div>
      </template>
      <div class="row"><span class="small grow">{{ t('ad.op.shown_hint') }}</span>
        <button class="btn small" data-testid="op-shown-done" @click="shown = []">{{ t('ad.op.shown_done') }}</button></div>
    </div>

    <div v-if="sel || creating" class="adm-grid2 op-two">
      <div class="card">
        <div class="head"><h2>{{ creating ? t('ad.op.new') : t('ad.op.settings', { name: sel!.name }) }}</h2>
          <span v-if="sel" class="tag" :class="tone(sel.status)">{{ t('ad.op.st.' + sel.status) }}</span></div>
        <div v-if="sel && sel.status !== 'active'" class="banner small" :class="sel.status === 'disabled' ? 'bad' : 'warn'" data-testid="op-why">
          {{ t('ad.op.st_why', { why: sel.status_reason, at: fmtDateTime(sel.status_at) }) }}</div>
        <form class="opf" data-testid="op-form" @submit.prevent="save">
          <label>{{ t('ad.op.f.name') }}<input v-model="f.name" maxlength="60" required data-testid="op-name" /></label>
          <label>{{ t('ad.op.f.contact') }}<input v-model="f.contact" maxlength="200" data-testid="op-contact" /></label>
          <div class="lab">{{ t('ad.op.col.platforms') }}
            <div class="chips" data-testid="op-platforms">
              <label v-for="x in platforms" :key="x.id" class="chip" :class="{ on: f.platform_ids.includes(x.id) }" :data-platform="x.name">
                <input v-model="f.platform_ids" type="checkbox" :value="x.id" />{{ x.name }} <span class="muted">{{ x.prefix }}</span></label></div></div>
          <div v-if="sel" class="lab">{{ t('ad.op.col.client') }}
            <div class="row wrap"><code class="mono" data-testid="op-client-id">{{ sel.client_id }}</code><span class="muted small mono">{{ sel.secret_hint }}</span>
              <button type="button" class="btn small" :disabled="busy || sel.status === 'disabled'" data-testid="op-renew" @click="renewSecret">{{ t('ad.op.renew') }}</button>
              <span v-if="sel.old_until" class="muted small">{{ t('ad.op.old_until', { at: fmtDateTime(sel.old_until) }) }}</span></div></div>
          <label>{{ t('ad.op.f.callback') }}<input v-model="f.callback_url" type="url" maxlength="500" placeholder="https://" data-testid="op-callback" /></label>
          <div v-if="sel" class="lab">{{ t('ad.op.f.cb_secret') }}
            <div class="row wrap"><span v-if="sel.callback_hint" class="mono small">{{ sel.callback_hint }}</span><span v-else class="muted small">{{ t('ad.op.cb_none') }}</span>
              <button type="button" class="btn small" :disabled="busy || sel.status === 'disabled'" data-testid="op-cb-secret" @click="callbackSecret">{{ sel.callback_hint ? t('ad.op.cb_renew') : t('ad.op.cb_make') }}</button>
              <button type="button" class="btn small" :disabled="busy || !sel.callback_url || !sel.callback_hint" data-testid="op-cb-test" @click="testCallback">{{ t('ad.op.cb_test') }}</button>
              <span v-if="sel.old_callback_until" class="muted small">{{ t('ad.op.cb_old_until', { at: fmtDateTime(sel.old_callback_until) }) }}</span>
              <span v-if="tested" class="tag" :class="tested.ok ? 'ok' : 'bad'" data-testid="op-cb-tested">{{ tested.ok ? t('ad.op.cb_ok', { code: tested.code, ms: ms(tested.ms) }) : (tested.error || 'HTTP ' + tested.code) }}</span></div></div>
          <div class="lab">{{ t('ad.op.col.accept') }}
            <div class="row wrap"><div class="tabs">
              <button v-for="a in ['auto', 'store']" :key="a" type="button" :class="{ on: f.accept_mode === a }" :data-accept="a" @click="f.accept_mode = a">{{ t('ad.op.accept.' + a) }}</button></div>
              <span class="muted small">{{ t('ad.op.accept_hint.' + f.accept_mode) }}</span></div></div>
          <label>{{ t('ad.op.f.ips') }}<textarea v-model="f.allowed_ips" rows="2" class="mono" :placeholder="t('ad.op.f.ips_ph')" data-testid="op-ips"></textarea></label>
          <div v-if="sel" class="lab">{{ t('ad.op.f.limits') }}
            <div class="row wrap"><span v-for="x in limitText" :key="x" class="tag">{{ x }}</span>
              <router-link class="btn small" :to="{ path: '/admin/open-limits', query: { scope: 'partner', id: sel.id } }" data-testid="op-limits">{{ t('ad.op.own_limits') }}</router-link></div></div>
          <div v-if="dErr" class="banner bad small" data-testid="op-error">{{ dErr }}</div>
          <div v-if="saved" class="banner ok small" data-testid="op-saved">{{ saved }}</div>
          <div class="row"><span class="grow"></span><button class="btn primary" :disabled="busy || (!!sel && sel.status === 'disabled')" data-testid="op-save">{{ creating ? t('ad.op.create') : t('ad.ol.save') }}</button></div>
        </form>
        <div v-if="sel && sel.status !== 'disabled'" class="op-acts">
          <input v-model="reason" maxlength="200" :placeholder="t('ad.op.reason_ph')" data-testid="op-reason" />
          <button v-if="sel.status === 'active'" class="btn" :disabled="busy || reason.trim().length < 2" data-testid="op-pause" @click="act('pause')">{{ t('ad.op.pause') }}</button>
          <button v-else class="btn" :disabled="busy || reason.trim().length < 2" data-testid="op-resume" @click="act('resume')">{{ t('ad.op.resume') }}</button>
          <button class="btn bad" :disabled="busy || reason.trim().length < 2" data-testid="op-disable" @click="act('disable')">{{ t('ad.op.disable') }}</button>
        </div>
      </div>

      <div v-if="sel" class="stack">
        <div class="card flush">
          <div class="head"><h2>{{ t('ad.op.mis_title', { name: sel.name }) }} <span v-if="misShare" class="muted small">（{{ misShare }}）</span></h2>
            <router-link class="btn small" :to="{ path: '/admin/open-api', query: { tab: 'pushes', partner_id: sel.id } }" data-testid="op-pushes">{{ t('ad.op.see_pushes') }}</router-link></div>
          <table class="data small" data-testid="op-mismatch">
            <thead><tr><th>{{ t('ad.op.col.no') }}</th><th>{{ t('ad.op.col.store') }}</th><th class="right">{{ t('ad.op.col.theirs') }}</th><th class="right">{{ t('ad.op.col.ours') }}</th>
              <th class="right">{{ t('ad.op.col.diff') }}</th></tr></thead>
            <tbody>
              <tr v-for="x in mis" :key="x.order_id" class="click" :data-no="x.platform_order_no"
                @click="router.push({ path: '/admin/open-api', query: { tab: 'pushes', partner_id: sel!.id, push: x.order_id } })">
                <td class="mono">{{ x.platform_order_no }}</td><td>{{ x.store }}</td>
                <td class="right num">{{ money(x.platform_paid, x.currency) }}</td><td class="right num">{{ money(x.our_total, x.currency) }}</td>
                <td class="right num bad">{{ money(Math.abs(x.difference), x.currency) }}</td></tr>
              <tr v-if="!mis.length"><td colspan="5" class="muted">{{ t('ad.op.mis_none') }}</td></tr>
            </tbody>
          </table>
          <p class="small muted op-pad">{{ t('ad.op.mis_hint') }} · {{ t('ad.op.shops_n', { n: sel.shops }) }}
            <template v-if="sel.last_used_at"> · {{ t('ad.op.last_used', { at: fmtDateTime(sel.last_used_at), ip: sel.last_used_ip }) }}</template></p>
        </div>
        <div class="card flush">
          <div class="head"><h2>{{ t('ad.op.cb_title') }}</h2>
            <select v-model="cb.status" style="width:120px" data-testid="op-cb-status">
              <option v-for="s in ['', 'ok', 'failed', 'pending']" :key="s" :value="s">{{ t('ad.oa.w.d.s.' + (s || 'all')) }}</option></select></div>
          <table class="data small" data-testid="op-callbacks">
            <thead><tr><th>{{ t('ad.time') }}</th><th>{{ t('ad.oa.w.col.types') }}</th><th>{{ t('ad.status') }}</th><th class="right">{{ t('ad.oa.w.d.tries') }}</th>
              <th>{{ t('ad.oa.w.d.reply') }}</th><th></th></tr></thead>
            <tbody>
              <tr v-for="c in cb.items" :key="c.id" :data-type="c.type" :data-status="c.status">
                <td class="num">{{ fmtDateTime(c.created_at) }}</td>
                <td class="mono">{{ c.type }}<div class="muted">{{ c.platform }} {{ c.shop_ref }}<template v-if="c.object_id"> · #{{ c.object_id }}</template></div></td>
                <td><span class="tag" :class="cTone[c.status]">{{ t('ad.oa.w.d.st.' + c.status) }}</span>
                  <div v-if="c.next_at && c.status === 'pending'" class="muted">{{ t('ad.oa.w.d.next', { at: fmtDateTime(c.next_at) }) }}</div></td>
                <td class="right num">{{ c.attempts }}</td>
                <td>{{ c.last_error || (c.last_code ? 'HTTP ' + c.last_code : '—') }}<span v-if="c.attempts" class="muted"> · {{ ms(c.last_ms) }}</span></td>
                <td class="right"><button v-if="c.status === 'failed'" class="btn small" :disabled="sel.status === 'disabled'" data-testid="op-cb-resend" @click="resend(c)">{{ t('ad.oa.w.d.resend') }}</button></td>
              </tr>
              <tr v-if="!cb.items.length"><td colspan="6" class="muted">{{ t('ad.op.cb_empty') }}</td></tr>
            </tbody>
          </table>
          <div v-if="cb.more" class="row center"><button class="btn small" :disabled="cbBusy" data-testid="op-cb-more" @click="loadCallbacks(true)">{{ t('ad.oa.w.d.more') }}</button></div>
          <p class="small muted op-pad">{{ t('ad.oa.w.d.waits') }}: {{ waits(cb.waits) }} · {{ t('ad.op.cb_paused') }}</p>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.op tr.on td { background: #f5f7fa; }
td.bad, .bad.num { color: var(--bad); }
.op-two { align-items: start; margin-top: 12px; }
.opf { display: grid; gap: 12px; }
.opf label, .opf .lab { display: grid; gap: 4px; font-size: 13px; font-weight: 600; }
.opf .row { gap: 8px; align-items: center; }
.chips { display: flex; flex-wrap: wrap; gap: 6px; font-weight: 400; }
.chip { display: inline-flex !important; gap: 4px; align-items: center; border: 1px solid var(--line); border-radius: 999px; padding: 3px 10px; cursor: pointer; }
.chip.on { border-color: #222; background: #222; color: #fff; }
.chip.on .muted { color: #ccc; }
.chip input { display: none; }
.op-acts { display: flex; gap: 8px; flex-wrap: wrap; margin-top: 14px; border-top: 1px dashed var(--line); padding-top: 12px; }
.op-acts input { flex: 1 1 200px; }
.op-shown { display: grid; gap: 6px; margin-top: 12px; }
.op-shown code { word-break: break-all; font-size: 14px; }
.op-pad { padding: 0 14px 10px; }
.stack { display: grid; gap: 12px; }
</style>

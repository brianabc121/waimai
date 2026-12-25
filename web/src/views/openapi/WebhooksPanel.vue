<script setup lang="ts">
// 开放接口 › Webhook (docs/OPEN_API_DESIGN.md §6.8, mockup 04): the owner's
// addresses that hear of orders, items, members… as they change; what each
// one was sent, every try and what it answered; test, send again, a new
// secret, turn off and on. Making or changing an address needs two-step
// sign-in and the password again; the secret shows once.
import { computed, onMounted, reactive, ref } from 'vue'
import { ApiError, get, post, put } from '../../api'
import { t, whenText } from '../../i18n'
import './webhookStrings'

interface Store { branch_id: number; branch_name: string }
interface Webhook {
  id: number; merchant_id: number; key_id: number | null; key_name: string; url: string; note: string; hint: string; old_until: string | null
  types: string[]; all_branches: boolean; branch_ids: number[]; pii: boolean; status: string; disabled_at: string | null; disabled_reason: string
  failing_since: string | null; last_ok_at: string | null; last_fail_at: string | null; created_by: string; created_at: string
  sent_24h: number; failed_24h: number; waiting: number; avg_ms_24h: number; can_manage: boolean; stranded?: boolean
}
interface Delivery {
  id: number; event_id: number; type: string; branch_id: number; object: string; object_id: number; status: string; attempts: number
  next_at: string | null; last_code: number; last_error: string; last_ms: number; last_at: string | null; done_at: string | null; created_at: string
  can_resend: boolean
}
interface Attempt { n: number; ok: boolean; code: number; error: string; ms: number; at: string }
interface Detail { delivery: Delivery; attempts: Attempt[]; message: Record<string, unknown>; message_id: string; retry_waits: number[] }

const props = defineProps<{ bid: number; stores: Store[]; twoStep: boolean }>()
const emit = defineEmits<{ count: [n: number] }>()
const base = computed(() => `/merchant/branches/${props.bid}/webhooks`)

const list = ref<Webhook[]>([]), max = ref(10), types = ref<string[]>([]), loaded = ref(false)
const error = ref(''), notice = ref('')
// a row's test result, shown under it a while
const tested = reactive<Record<number, { ok: boolean; text: string }>>({})

function errText(e: unknown): string {
  if (e instanceof ApiError && e.code === 'TWO_STEP_REQUIRED') return t('oa.ts_need')
  return (e as Error).message
}

async function load() {
  try {
    const r = await get<{ webhooks: Webhook[]; max: number; types: string[] }>(base.value)
    list.value = r.webhooks; max.value = r.max; types.value = r.types; loaded.value = true
    emit('count', r.webhooks.length)
    error.value = ''
  } catch (e) { error.value = errText(e) }
}
onMounted(load)

// ---- how a row reads ----
const GROUPS = ['order', 'item', 'member', 'store', 'table', 'stock', 'review', 'wallet', 'export', 'merchant']
const groupOf = (typ: string) => typ.slice(0, typ.indexOf('.'))
const typesOfGroup = (g: string) => types.value.filter(x => groupOf(x) === g)
// a whole group reads as order.*
function typesText(w: Webhook): string {
  const out: string[] = []
  for (const g of GROUPS) {
    const all = typesOfGroup(g), have = w.types.filter(x => groupOf(x) === g)
    if (!have.length) continue
    if (all.length > 1 && have.length === all.length) out.push(g + '.*')
    else out.push(...have)
  }
  return out.join(' · ')
}
const storeName = (id: number) => props.stores.find(s => s.branch_id === id)?.branch_name ?? `#${id}`
const storesText = (w: Webhook) => w.stranded ? '—' : w.all_branches ? t('oa.w.all_stores') : w.branch_ids.map(storeName).join('、')
const msText = (n: number) => n >= 1000 ? t('oa.w.sec', { n: (n / 1000).toFixed(1) }) : t('oa.w.ms', { n })
function rate(w: Webhook): string {
  const tried = w.sent_24h + w.failed_24h
  return tried ? `${(Math.floor((w.sent_24h / tried) * 1000) / 10).toString()}%` : '—'
}
function leftText(until: number): string {
  const m = Math.max(0, Math.floor((until - Date.now()) / 60000))
  const d = Math.floor(m / 1440), h = Math.floor((m % 1440) / 60)
  return d ? t('oa.w.left.dh', { d, h }) : h ? t('oa.w.left.hm', { h, m: m % 60 }) : t('oa.w.left.m', { m })
}
const TRY_DAYS = 3
function state(w: Webhook): { tone: string; text: string } {
  if (w.status === 'disabled') return { tone: 'bad', text: t('oa.w.st.off') }
  if (w.failing_since) {
    return { tone: 'warn', text: t('oa.w.st.retrying', { left: leftText(new Date(w.failing_since).getTime() + TRY_DAYS * 86400000) }) }
  }
  return { tone: 'ok', text: t('oa.w.st.ok') }
}
// the sender's words for what went wrong, in the reader's
function whyText(code: number, err: string): string {
  if (!err) return code ? `HTTP ${code}` : '—'
  if (err.startsWith('no answer in')) return t('oa.w.err.timeout')
  if (err.startsWith('the address cannot be')) return t('oa.w.err.private')
  if (err.includes('connection refused')) return t('oa.w.err.refused')
  if (err.includes('no such host')) return t('oa.w.err.host')
  if (err.includes('redirects are not followed')) return `${t('oa.w.err.redirect')} (HTTP ${code})`
  return err
}

// ---- made or changed ----
interface Form { id: number; url: string; note: string; types: string[]; all: boolean; branches: number[]; pii: boolean; password: string }
const blank = (): Form => ({ id: 0, url: 'https://', note: '', types: [], all: false, branches: [props.bid], pii: false, password: '' })
const form = reactive<{ open: boolean; f: Form; busy: boolean; error: string }>({ open: false, f: blank(), busy: false, error: '' })
function edit(w: Webhook | null) {
  form.error = ''
  form.f = w ? { id: w.id, url: w.url, note: w.note, types: [...w.types], all: w.all_branches, branches: [...w.branch_ids], pii: w.pii, password: '' } : blank()
  form.open = true
}
function tickType(x: string) { const l = form.f.types; form.f.types = l.includes(x) ? l.filter(y => y !== x) : [...l, x] }
function tickGroup(g: string) {
  const all = typesOfGroup(g), on = all.every(x => form.f.types.includes(x))
  form.f.types = on ? form.f.types.filter(x => !all.includes(x)) : [...new Set([...form.f.types, ...all])]
}
function pickStore(id: number) {
  form.f.all = false
  const l = form.f.branches
  form.f.branches = l.includes(id) ? l.filter(x => x !== id) : [...l, id]
}
async function save() {
  const f = form.f
  form.busy = true; form.error = ''
  const body = { url: f.url.trim(), note: f.note.trim(), types: f.types, all_branches: f.all, branch_ids: f.all ? [] : f.branches, pii: f.pii, password: f.password }
  try {
    if (f.id) {
      await put(`${base.value}/${f.id}`, body)
      notice.value = t('saved')
    } else {
      const r = await post<{ webhook: Webhook; secret: string }>(base.value, body)
      shown.value = { w: r.webhook, secret: r.secret, rotated: false }
    }
    form.open = false
    await load()
  } catch (e) { form.error = errText(e) } finally { form.busy = false; form.f.password = '' }
}

// ---- the secret, this once ----
const shown = ref<{ w: Webhook; secret: string; rotated: boolean } | null>(null)
const copied = ref(false)
async function copy(s: string) {
  try { await navigator.clipboard.writeText(s); copied.value = true } catch {
    const el = document.createElement('textarea'); el.value = s; document.body.appendChild(el); el.select()
    copied.value = document.execCommand('copy'); el.remove()
  }
  setTimeout(() => (copied.value = false), 2000)
}
const verify = computed(() => shown.value ? `// Node.js: npm i standardwebhooks
import { Webhook } from 'standardwebhooks'
const wh = new Webhook(process.env.HIPPO_WEBHOOK_SECRET) // whsec_…
${t('oa.w.c.verify_note')}
const event = wh.verify(rawBody, {
  'webhook-id': req.headers['webhook-id'],
  'webhook-timestamp': req.headers['webhook-timestamp'],
  'webhook-signature': req.headers['webhook-signature'],
})` : '')

// ---- new secret, off, on, delete: the password again ----
type AskKind = 'rotate' | 'disable' | 'enable' | 'delete'
const ask = reactive<{ kind: '' | AskKind; w: Webhook | null; password: string; backfill: boolean; busy: boolean; error: string }>(
  { kind: '', w: null, password: '', backfill: true, busy: false, error: '' })
function askFor(kind: AskKind, w: Webhook) { Object.assign(ask, { kind, w, password: '', backfill: true, busy: false, error: '' }) }
async function confirmAsk() {
  const w = ask.w!
  ask.busy = true; ask.error = ''
  try {
    if (ask.kind === 'rotate') {
      const r = await post<{ webhook: Webhook; secret: string }>(`${base.value}/${w.id}/rotate`, { password: ask.password })
      shown.value = { w: r.webhook, secret: r.secret, rotated: true }
    } else {
      await post(`${base.value}/${w.id}/${ask.kind}`, { password: ask.password, backfill: ask.kind === 'enable' && ask.backfill })
      if (ask.kind === 'delete' && dl.w?.id === w.id) closeDeliveries()
    }
    ask.kind = ''
    await load()
    if (dl.w?.id === w.id) dl.w = list.value.find(x => x.id === w.id) ?? null
  } catch (e) { ask.error = errText(e) } finally { ask.busy = false; ask.password = '' }
}

async function test(w: Webhook) {
  delete tested[w.id]
  try {
    const r = await post<{ result: { OK: boolean; Code: number; Error: string; Ms: number } }>(`${base.value}/${w.id}/test`, {})
    const x = r.result
    tested[w.id] = x.OK ? { ok: true, text: t('oa.w.test_ok', { code: x.Code, ms: msText(x.Ms) }) }
      : { ok: false, text: t('oa.w.test_bad', { why: whyText(x.Code, x.Error) }) }
  } catch (e) { tested[w.id] = { ok: false, text: errText(e) } }
}

// ---- deliveries ----
const dl = reactive<{ w: Webhook | null; status: string; items: Delivery[]; more: boolean; page: number; busy: boolean; detail: Detail | null; dErr: string }>(
  { w: null, status: '', items: [], more: false, page: 1, busy: false, detail: null, dErr: '' })
async function openDeliveries(w: Webhook) {
  dl.w = w; dl.status = ''; dl.detail = null
  await loadDeliveries()
}
function closeDeliveries() { dl.w = null; dl.items = []; dl.detail = null }
async function loadDeliveries(more = false) {
  if (!dl.w) return
  dl.busy = true
  dl.page = more ? dl.page + 1 : 1
  const q = new URLSearchParams({ page: String(dl.page) })
  if (dl.status) q.set('status', dl.status)
  try {
    const r = await get<{ deliveries: Delivery[]; more: boolean }>(`${base.value}/${dl.w.id}/deliveries?${q}`)
    dl.items = more ? [...dl.items, ...r.deliveries] : r.deliveries
    dl.more = r.more
  } catch (e) { error.value = errText(e) } finally { dl.busy = false }
}
async function openDelivery(d: Delivery) {
  dl.dErr = ''
  try { dl.detail = await get<Detail>(`${base.value}/${dl.w!.id}/deliveries/${d.id}`) } catch (e) { dl.dErr = errText(e) }
}
async function resend() {
  const d = dl.detail!.delivery
  dl.dErr = ''
  try {
    await post(`${base.value}/${dl.w!.id}/deliveries/${d.id}/resend`, {})
    notice.value = t('oa.w.d.resent')
    await Promise.all([openDelivery(d), loadDeliveries()])
  } catch (e) { dl.dErr = errText(e) }
}
const deliveryTone: Record<string, string> = { ok: 'ok', pending: 'warn', failed: 'bad' }
const codeTone = (a: Attempt) => a.ok ? 'ok' : 'bad'
const objectText = (d: Delivery) => `${d.object} #${d.object_id}`
// the message as it goes: the three headers, then the body
const sample = computed(() => {
  const x = dl.detail
  if (!x || !dl.w) return ''
  const last = x.attempts.length ? x.attempts[x.attempts.length - 1].at : x.delivery.created_at
  return `POST ${dl.w.url}\nwebhook-id: ${x.message_id}\nwebhook-timestamp: ${Math.floor(new Date(last).getTime() / 1000)}\nwebhook-signature: ${t('oa.w.d.sig')}\n\n`
    + JSON.stringify(x.message, null, 2)
})

defineExpose({ load })
</script>

<template>
  <div class="wh">
    <div v-if="error" class="banner bad" data-testid="wh-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="wh-notice" @click="notice = ''">{{ notice }}</div>
    <section class="ox-panel">
      <div class="ox-panel-h row between wrap">
        <h2>{{ t('oa.w.h') }} <span class="muted small">{{ t('oa.w.n', { n: list.length, max }) }}</span></h2>
        <button class="btn primary" data-testid="wh-new" :disabled="!twoStep || list.length >= max" @click="edit(null)">＋ {{ t('oa.w.new') }}</button>
      </div>
      <p class="muted small wh-intro">{{ t('oa.w.intro') }}</p>
      <div class="ox-scroll">
        <table class="data" data-testid="wh-list">
          <thead><tr><th>{{ t('oa.w.col.url') }}</th><th>{{ t('oa.w.col.types') }}</th><th>{{ t('oa.w.col.stores') }}</th><th>{{ t('oa.w.col.day') }}</th>
            <th>{{ t('oa.w.col.state') }}</th><th class="right">{{ t('oa.col.ops') }}</th></tr></thead>
          <tbody v-for="w in list" :key="w.id">
            <tr :data-webhook="w.id" :data-state="w.status === 'disabled' ? 'off' : w.failing_since ? 'retrying' : 'ok'"
              :class="{ 'wh-on': dl.w?.id === w.id, 'wh-bad': w.status === 'disabled' || w.failing_since }">
              <td><code class="wh-url" data-testid="wh-url">{{ w.url }}</code>
                <div class="muted small">{{ t('oa.w.secret_hint', { hint: w.hint }) }}<template v-if="w.note"> · {{ w.note }}</template>
                  <template v-if="w.key_id"> · {{ t('oa.w.by_key', { name: w.key_name }) }}</template>
                  <span v-if="w.pii" class="ox-tag brand">{{ t('oa.pii_tag') }}</span></div></td>
              <td class="small" :title="w.types.map(x => t('oa.w.t.' + x)).join('、')" data-testid="wh-types">{{ typesText(w) }}</td>
              <td class="small">{{ storesText(w) }}</td>
              <td class="small" data-testid="wh-day">
                <b :class="w.failing_since ? 'wh-red' : 'wh-green'">{{ rate(w) }}</b>
                <span v-if="w.failing_since" class="wh-gap">{{ t('oa.w.day_since', { at: whenText(w.failing_since) }) }}</span>
                <span v-else-if="w.sent_24h" class="wh-gap">{{ t('oa.w.day_ok', { n: w.sent_24h.toLocaleString(), ms: msText(w.avg_ms_24h) }) }}</span>
                <div v-if="w.waiting" class="muted">{{ t('oa.w.waiting_n', { n: w.waiting }) }}</div></td>
              <td><span class="tag ox-pill" :class="state(w).tone" data-testid="wh-state">{{ state(w).text }}</span>
                <div v-if="w.status === 'disabled'" class="muted small" data-testid="wh-off-why">{{ w.disabled_reason ? t('oa.w.off_auto') : t('oa.w.off_hand') }}
                  <template v-if="w.disabled_at"> · {{ whenText(w.disabled_at) }}</template></div></td>
              <td class="right">
                <span class="ox-ops">
                  <button class="op" data-testid="wh-records" @click="openDeliveries(w)">{{ t('oa.w.records') }}</button>
                  <template v-if="w.can_manage">
                    <button v-if="w.status !== 'disabled'" class="op" data-testid="wh-test" @click="test(w)">{{ t('oa.w.test') }}</button>
                    <button class="op red" data-testid="wh-edit" :disabled="!twoStep" @click="edit(w)">{{ t('oa.w.edit') }}</button>
                    <button class="op" data-testid="wh-rotate" :disabled="!twoStep" @click="askFor('rotate', w)">{{ t('oa.w.rotate') }}</button>
                    <button v-if="w.status === 'disabled'" class="op" data-testid="wh-enable" :disabled="!twoStep" @click="askFor('enable', w)">{{ t('oa.w.enable') }}</button>
                    <button v-else class="op" data-testid="wh-disable" :disabled="!twoStep" @click="askFor('disable', w)">{{ t('oa.w.disable') }}</button>
                    <button class="op bad" data-testid="wh-delete" :disabled="!twoStep" @click="askFor('delete', w)">{{ t('oa.w.delete') }}</button>
                  </template>
                  <button v-else-if="w.stranded" class="op bad" data-testid="wh-delete" :disabled="!twoStep" @click="askFor('delete', w)">{{ t('oa.w.delete') }}</button>
                </span>
                <div v-if="w.stranded" class="muted small" data-testid="wh-stranded">{{ t('oa.w.stranded') }}</div>
                <div v-else-if="!w.can_manage" class="muted small">{{ t('oa.not_yours') }}</div>
              </td>
            </tr>
            <tr v-if="tested[w.id]" class="wh-tested"><td colspan="6">
              <span class="banner small" :class="tested[w.id].ok ? 'ok' : 'bad'" data-testid="wh-test-result">{{ tested[w.id].text }}</span></td></tr>
          </tbody>
          <tbody v-if="loaded && !list.length"><tr><td colspan="6" class="ox-empty">{{ t('oa.w.none') }}</td></tr></tbody>
        </table>
      </div>
    </section>

    <!-- one address's deliveries -->
    <section v-if="dl.w" class="ox-panel" data-testid="wh-deliveries">
      <div class="ox-panel-h row between wrap">
        <h2>{{ t('oa.w.d.h') }} <code class="small muted">{{ dl.w.url }}</code></h2>
        <span class="row">
          <select v-model="dl.status" data-testid="wh-d-status" @change="loadDeliveries()">
            <option v-for="s in ['', 'ok', 'failed', 'pending']" :key="s" :value="s">{{ t('oa.w.d.s.' + (s || 'all')) }}</option></select>
          <button class="btn" :disabled="dl.busy" data-testid="wh-d-refresh" @click="loadDeliveries()">{{ t('oa.rec.refresh') }}</button>
          <button class="btn link" @click="closeDeliveries">{{ t('oa.w.d.close') }}</button>
        </span>
      </div>
      <div class="ox-scroll">
        <table class="data" data-testid="wh-d-list">
          <thead><tr><th>{{ t('oa.w.d.col.time') }}</th><th>{{ t('oa.w.d.col.event') }}</th><th>{{ t('oa.w.d.col.state') }}</th>
            <th class="num">{{ t('oa.w.d.col.tries') }}</th><th>{{ t('oa.w.d.col.reply') }}</th><th class="num">{{ t('oa.w.d.col.ms') }}</th></tr></thead>
          <tbody>
            <tr v-for="d in dl.items" :key="d.id" class="wh-row" :class="{ 'wh-on': dl.detail?.delivery.id === d.id }" :data-delivery="d.id" :data-status="d.status"
              :data-type="d.type" @click="openDelivery(d)">
              <td class="small">{{ whenText(d.created_at) }}</td>
              <td class="small"><b>{{ d.type }}</b> <span class="muted">{{ objectText(d) }}</span></td>
              <td><span class="tag" :class="deliveryTone[d.status]">{{ t('oa.w.d.st.' + d.status) }}</span>
                <span v-if="d.status === 'pending' && d.next_at" class="muted small"> {{ t('oa.w.d.next', { at: whenText(d.next_at) }) }}</span></td>
              <td class="num small">{{ d.attempts }}</td>
              <td class="small">{{ d.attempts ? (d.last_code && !d.last_error ? `HTTP ${d.last_code}` : whyText(d.last_code, d.last_error)) : t('oa.w.d.no_try') }}</td>
              <td class="num small">{{ d.attempts ? msText(d.last_ms) : '' }}</td>
            </tr>
            <tr v-if="!dl.busy && !dl.items.length"><td colspan="6" class="ox-empty">{{ t('oa.w.d.none') }}</td></tr>
          </tbody>
        </table>
      </div>
      <div v-if="dl.more" class="row center"><button class="btn" :disabled="dl.busy" data-testid="wh-d-more" @click="loadDeliveries(true)">{{ t('oa.w.d.more') }}</button></div>

      <div v-if="dl.detail" class="wh-detail" data-testid="wh-d-detail">
        <div class="wh-card">
          <div class="row between wrap"><h3>{{ t('oa.w.d.one') }} <code>{{ dl.detail.message_id }}</code></h3>
            <button class="btn" data-testid="wh-resend" :disabled="!dl.detail.delivery.can_resend || dl.w.status === 'disabled'" @click="resend">↻ {{ t('oa.w.d.resend') }}</button></div>
          <div v-if="dl.dErr" class="banner bad small" data-testid="wh-d-error">{{ dl.dErr }}</div>
          <dl class="ox-kv small">
            <dt>{{ t('oa.w.d.event') }}</dt><dd><b>{{ dl.detail.delivery.type }}</b> · {{ objectText(dl.detail.delivery) }}</dd>
            <dt>{{ t('oa.w.d.to') }}</dt><dd><code>{{ dl.w.url }}</code></dd>
            <dt>{{ t('oa.w.d.made') }}</dt><dd>{{ whenText(dl.detail.delivery.created_at) }}</dd>
          </dl>
          <table class="data small" data-testid="wh-attempts">
            <thead><tr><th>{{ t('oa.w.d.col.time') }}</th><th>{{ t('oa.w.d.col.tries') }}</th><th>{{ t('oa.w.d.col.reply') }}</th><th>{{ t('oa.w.d.col.ms') }}</th></tr></thead>
            <tbody>
              <tr v-for="a in dl.detail.attempts" :key="a.n + a.at" :data-ok="a.ok">
                <td>{{ whenText(a.at) }}</td><td>{{ t('oa.w.d.n', { n: a.n }) }}</td>
                <td><span class="tag" :class="codeTone(a)">{{ a.code || '—' }}</span></td>
                <td>{{ msText(a.ms) }}<template v-if="a.error"> · {{ whyText(a.code, a.error) }}</template></td>
              </tr>
              <tr v-if="dl.detail.delivery.status === 'pending' && dl.detail.delivery.next_at" class="muted">
                <td>{{ whenText(dl.detail.delivery.next_at) }}</td><td>{{ t('oa.w.d.n', { n: dl.detail.delivery.attempts + 1 }) }}</td>
                <td><span class="tag">{{ t('oa.w.d.wait') }}</span></td><td></td>
              </tr>
            </tbody>
          </table>
          <p class="muted small">{{ t('oa.w.foot') }}</p>
        </div>
        <div class="wh-card">
          <h3>{{ t('oa.w.d.sample') }} <span class="muted small">{{ t('oa.w.d.sample_std') }}</span></h3>
          <pre class="wh-pre" data-testid="wh-sample">{{ sample }}</pre>
          <p class="muted small">{{ t('oa.w.d.sample_note') }}</p>
        </div>
      </div>
    </section>

    <!-- an address: made or changed -->
    <div v-if="form.open" class="sheet-mask side" @click.self="form.open = false">
      <form class="sheet side" data-testid="wh-form" @submit.prevent="save">
        <div class="sheet-head row between"><h2>{{ form.f.id ? t('oa.w.f.edit') : t('oa.w.f.new') }}</h2>
          <button type="button" class="btn link" :aria-label="t('oa.close')" @click="form.open = false">✕</button></div>
        <div class="sheet-body stack">
          <label class="stack">{{ t('oa.w.f.url') }}<input v-model="form.f.url" type="url" required maxlength="500" data-testid="wh-f-url" />
            <span class="muted small">{{ t('oa.w.f.url_hint') }}</span></label>
          <label class="stack">{{ t('oa.w.f.note') }}<input v-model="form.f.note" maxlength="60" :placeholder="t('oa.w.f.note_ph')" data-testid="wh-f-note" /></label>
          <div class="stack">
            <div class="row between"><b>{{ t('oa.w.f.types') }}</b><span class="muted small">{{ t('oa.w.f.types_n', { n: form.f.types.length }) }}</span></div>
            <div v-for="g in GROUPS.filter(g => typesOfGroup(g).length)" :key="g" class="wh-grp" :data-group="g">
              <label class="wh-grp-h"><input type="checkbox" :checked="typesOfGroup(g).every(x => form.f.types.includes(x))" @change="tickGroup(g)" />
                {{ t('oa.w.g.' + g) }}</label>
              <div class="wh-types">
                <label v-for="x in typesOfGroup(g)" :key="x" class="wh-type" :data-type="x">
                  <input type="checkbox" :checked="form.f.types.includes(x)" @change="tickType(x)" />
                  <span>{{ t('oa.w.t.' + x) }} <code class="muted">{{ x }}</code></span></label>
              </div>
            </div>
          </div>
          <div class="stack">{{ t('oa.w.f.stores') }}
            <div class="ox-chips" data-testid="wh-f-stores">
              <button type="button" :class="{ on: form.f.all }" data-testid="wh-f-all" @click="form.f.all = !form.f.all">{{ t('oa.f.all') }}</button>
              <button v-for="s in stores" :key="s.branch_id" type="button" :class="{ on: !form.f.all && form.f.branches.includes(s.branch_id) }"
                :data-store="s.branch_id" @click="pickStore(s.branch_id)">{{ s.branch_name }}</button>
            </div>
            <span class="muted small">{{ t('oa.w.f.stores_hint') }}</span>
          </div>
          <div class="oa-switch" :class="{ on: form.f.pii }">
            <label class="row"><input v-model="form.f.pii" type="checkbox" data-testid="wh-f-pii" /> <b>{{ t('oa.w.f.pii') }}</b></label>
            <p class="muted small">{{ t('oa.w.f.pii_hint') }}</p>
          </div>
          <div class="banner warn small">🔒 {{ t('oa.f.lock') }}</div>
          <label class="stack">{{ t('oa.f.password') }}<input v-model="form.f.password" type="password" autocomplete="current-password" required data-testid="wh-f-password" /></label>
          <div v-if="form.error" class="banner bad" data-testid="wh-f-error">{{ form.error }}</div>
        </div>
        <div class="sheet-foot row">
          <button type="button" class="btn grow" @click="form.open = false">{{ t('oa.cancel') }}</button>
          <button class="btn primary grow" :disabled="form.busy || !form.f.types.length || (!form.f.all && !form.f.branches.length)" data-testid="wh-f-save">
            {{ form.f.id ? t('oa.w.f.save') : t('oa.w.f.create') }}</button>
        </div>
      </form>
    </div>

    <!-- the secret, this once -->
    <div v-if="shown" class="sheet-mask">
      <div class="sheet center wh-shown" data-testid="wh-shown">
        <div class="sheet-head"><h2>🔑 {{ shown.rotated ? t('oa.w.a.rotate') : t('oa.w.c.title') }}</h2></div>
        <div class="sheet-body stack">
          <div class="banner warn small">⚠ {{ t('oa.w.c.warn') }}</div>
          <div class="row">
            <input class="grow wh-secret" readonly :value="shown.secret" data-testid="wh-secret" @focus="($event.target as HTMLInputElement).select()" />
            <button type="button" class="btn primary" data-testid="wh-copy" @click="copy(shown.secret)">{{ copied ? t('oa.c.copied') : t('oa.c.copy') }}</button>
          </div>
          <p v-if="shown.rotated && shown.w.old_until" class="small" data-testid="wh-rot-old">{{ t('oa.w.c.rot_old', { at: whenText(shown.w.old_until) }) }}</p>
          <dl class="ox-kv small">
            <dt>{{ t('oa.w.col.url') }}</dt><dd><code>{{ shown.w.url }}</code></dd>
            <dt>{{ t('oa.w.col.types') }}</dt><dd>{{ typesText(shown.w) }}</dd>
            <dt>{{ t('oa.w.col.stores') }}</dt><dd>{{ storesText(shown.w) }}</dd>
          </dl>
          <b class="small">{{ t('oa.w.c.verify') }}</b>
          <pre class="wh-pre" data-testid="wh-verify">{{ verify }}</pre>
        </div>
        <div class="sheet-foot row">
          <button type="button" class="btn primary grow" data-testid="wh-done" @click="shown = null">{{ t('oa.c.done') }}</button>
        </div>
      </div>
    </div>

    <!-- new secret, off, on, delete -->
    <div v-if="ask.kind" class="sheet-mask" @click.self="ask.kind = ''">
      <form class="sheet center" data-testid="wh-ask" @submit.prevent="confirmAsk">
        <div class="sheet-head"><h2>{{ t('oa.w.a.' + ask.kind) }}</h2></div>
        <div class="sheet-body stack">
          <code class="small">{{ ask.w?.url }}</code>
          <p class="small">{{ t('oa.w.a.' + ask.kind + '_hint') }}</p>
          <label v-if="ask.kind === 'enable'" class="row small"><input v-model="ask.backfill" type="checkbox" data-testid="wh-ask-backfill" /> {{ t('oa.w.a.backfill') }}</label>
          <label class="stack">{{ t('oa.f.password') }}<input v-model="ask.password" type="password" autocomplete="current-password" required data-testid="wh-ask-password" /></label>
          <div v-if="ask.error" class="banner bad" data-testid="wh-ask-error">{{ ask.error }}</div>
        </div>
        <div class="sheet-foot row">
          <button type="button" class="btn grow" @click="ask.kind = ''">{{ t('oa.cancel') }}</button>
          <button class="btn grow" :class="ask.kind === 'delete' || ask.kind === 'disable' ? 'danger' : 'primary'" :disabled="ask.busy" data-testid="wh-ask-go">
            {{ t('oa.w.a.go') }}</button>
        </div>
      </form>
    </div>
  </div>
</template>

<style scoped>
.wh-intro { margin: 0 0 8px; }
.wh-url { font-size: 13.5px; word-break: break-all; }
.wh-green { color: #2f7d4a; }
.wh-red { color: var(--bad, #b42318); }
tr.wh-bad td { background: #fff6f3; }
tr.wh-on td { background: #fdf2e4; }
.wh-tested td { border-top: 0; padding-top: 0; }
.wh-row { cursor: pointer; }
.wh-detail { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 14px; margin-top: 12px; }
@media (max-width: 900px) { .wh-detail { grid-template-columns: 1fr; } }
.wh-card { border: 1px solid var(--line); border-radius: 12px; padding: 12px 14px; background: #fff; display: grid; gap: 8px; align-content: start; }
.wh-card h3 { margin: 0; font-size: 15px; }
.wh-pre { background: #24201c; color: #f3ebdf; border-radius: 10px; padding: 12px 14px; font-size: 12.5px; white-space: pre-wrap; word-break: break-all; margin: 0; max-height: 420px; overflow: auto; }
.wh-gap { margin-left: 4px; }
.wh-grp { display: grid; gap: 4px; }
.wh-grp-h { font-weight: 700; font-size: 13.5px; border-bottom: 1px solid var(--line); padding-bottom: 2px; display: flex; gap: 6px; align-items: center; }
.wh-types { display: grid; grid-template-columns: repeat(auto-fill, minmax(220px, 1fr)); gap: 4px 10px; }
.wh-type { display: flex; gap: 6px; align-items: center; font-size: 13.5px; }
.wh-type code { font-size: 11.5px; }
.wh-shown { max-width: 720px; }
.wh-secret { font-family: ui-monospace, Menlo, monospace; font-size: 13px; }
.oa-switch { border: 1px solid var(--line); border-radius: 12px; padding: 10px 12px; }
.oa-switch.on { background: #fdf5e4; border-color: #ecd29a; }
.oa-switch p { margin: 4px 0; }
</style>

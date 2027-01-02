<script setup lang="ts">
// 设置 > 开放接口 (docs/OPEN_API_DESIGN.md §5.2, §9.1, mockups 02 and 03):
// the owner's keys to the open API, what each one called and the developer
// docs. Only the owner sees the page; making or changing a key needs
// two-step sign-in and the password again, and a new key shows only once.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, get, post, put } from '../../api'
import { currencySymbol, money, shown as readerLang, t, toMinor, whenText } from '../../i18n'
import { hqOfStore, reloadUser, session } from '../../session'
import { togglePerm } from '../../permToggle'
import TwoStepDialog from '../TwoStepDialog.vue'
import WebhooksPanel from './WebhooksPanel.vue'
import PlatformPanel from './PlatformPanel.vue'
import './openApiStrings'
// every module that names permissions (rp.p.*), as the role table loads them
import '../../perms'
import '../../credit'
import '../../checkout'
import '../../stored'
import '../../workShifts'
// the head office's permissions (ls.perm.hq.*)
import '../../hq'
import '../../hqPromos'
import '../../hqSettings'

interface Key {
  id: number; merchant_id: number; name: string; mode: string; hint: string; old_hint?: string; old_until?: string
  all_branches: boolean; branch_ids: number[]; perms: string[]; hq_perms: string[]; money: boolean; money_caps: Record<string, number>; money_today?: Record<string, number>; pii: boolean
  allowed_ips: string[]; expires_at: string | null; created_by: string; created_at: string; revoked_at?: string; revoke_reason?: string
  paused_at?: string; pause_reason?: string; last_used_at: string | null; last_used_ip: string; state: string; can_manage: boolean; stranded?: boolean
  // it expires within 14 days; nobody used it for 90 days (the owner is told of each once)
  expires_soon?: boolean; unused?: boolean
  // it only reads (GET), whatever its permissions
  read_only?: boolean
}
interface PermDef { code: string; group: string; requires?: string[] }
interface Limit { rate: number; burst: number }
interface Limits { read: Limit; write: Limit; heavy: Limit; quarter: Limit; concurrent: Limit; merchant: Limit; merchant_heavy: Limit; merchant_daily: Limit }
interface Use { quarter_used: number; quarter_ends: string; merchant_day_used: number; limits: Limits; instances: number }
interface CallerRow { key_id: number; calls: number; c4: number; limited: number; c5: number }
interface Usage { keys: CallerRow[]; use: Record<string, Use>; merchant_day_used: number; merchant_limits: Limits }
interface Req {
  id: number; at: string; request_id: string; key_id: number; key_name: string; branch_id: number; store: string; method: string; route: string
  status: number; code: string; field: string; duration_ms: number; ip: string; idem_key: string; replayed: boolean; limit_layer: string; remaining: number | null
}
// summaryZh: the summary in Chinese, which the description carries beside the English
interface DocRoute { method: string; path: string; summary: string; summaryZh: string; limit: string; perms: string[] }

const route = useRoute(), router = useRouter()
const bid = session.branchId!
const tab = ref<'keys' | 'webhooks' | 'platforms' | 'records' | 'docs'>((['keys', 'webhooks', 'platforms', 'records', 'docs'] as const).find(x => x === route.query.tab) ?? 'keys')
// the Webhook tab's count, before it is opened too
const hooks = ref<number | null>(null)
watch(tab, v => router.replace({ query: { ...route.query, tab: v === 'keys' ? undefined : v } }))

const error = ref(''), notice = ref('')
const keys = ref<Key[]>([]), max = ref(20), loaded = ref(false)
const usage = ref<Usage | null>(null)
const catalog = ref<PermDef[]>([])
const twoStepOpen = ref(false)
const twoStep = computed(() => !!session.user?.two_step)

const myRole = computed(() => session.user?.roles.find(r => r.branch_id === bid))
const merchantId = computed(() => myRole.value?.merchant_id)
// the stores of this merchant the person has a role in, and those they own
const stores = computed(() => (session.user?.roles ?? []).filter(r => r.merchant_id === merchantId.value))
const ownStores = computed(() => stores.value.filter(r => r.role === 'owner'))
const storeName = (id: number) => stores.value.find(r => r.branch_id === id)?.branch_name ?? `#${id}`
const currencyOf = (id: number) => stores.value.find(r => r.branch_id === id)?.currency ?? myRole.value?.currency ?? 'PHP'

// the head office's work a key may have: the chain's boss gives it (§5.2);
// never people, the stores' roles, opening and closing stores, the wallet
const HQ_PERMS = ['hq.stores', 'hq.items', 'hq.brands', 'hq.promos', 'hq.finance', 'hq.settings']
const hqBoss = computed(() => hqOfStore()?.role === 'boss')
const hqText = (k: Key) => (k.hq_perms ?? []).map(p => t('ls.perm.' + p)).join('、')

// the stores ticked whose 商家 API is off: the key does not reach them
// (docs/MERCHANT_FEATURES_DESIGN.md GJ32)
const apiOff = computed(() => ownStores.value.filter(r => r.features?.off.includes('open_api') && (form.f.all || form.f.branches.includes(r.branch_id))))

const working = computed(() => keys.value.filter(k => k.state === 'active' || k.state === 'paused').length)

function errText(e: unknown): string {
  if (e instanceof ApiError && e.code === 'TWO_STEP_REQUIRED') return t('oa.ts_need')
  return (e as Error).message
}

async function load() {
  error.value = ''
  try {
    const r = await get<{ keys: Key[]; max: number }>(`/merchant/branches/${bid}/open-keys`)
    keys.value = r.keys; max.value = r.max; loaded.value = true
  } catch (e) { error.value = errText(e) }
  get<Usage>(`/merchant/branches/${bid}/open-usage`).then(u => {
    usage.value = u
    if (!useKey.value || !u.use[useKey.value]) useKey.value = Number(Object.keys(u.use)[0] ?? 0)
  }).catch(() => {})
}
onMounted(() => {
  load()
  get<{ webhooks: unknown[] }>(`/merchant/branches/${bid}/webhooks`).then(r => (hooks.value = r.webhooks.length)).catch(() => {})
  get<{ catalog: PermDef[] }>(`/merchant/branches/${bid}/role-perms`).then(r => (catalog.value = r.catalog)).catch(() => {})
})

// ---- the list ----
const permText = (code: string) => t('rp.p.' + code)
function permsShort(k: Key): string {
  const names = k.perms.map(permText)
  return names.length <= 3 ? names.join('、') : `${names.slice(0, 3).join('、')} ${t('oa.perm_more', { n: names.length - 3 })}`
}
const storesText = (k: Key) => k.stranded ? '—' : k.all_branches ? t('oa.all_stores', { n: stores.value.length })
  : k.branch_ids.length <= 2 ? k.branch_ids.map(storeName).join('、') : t('oa.stores_n', { n: k.branch_ids.length })
const capsText = (k: Key) => Object.entries(k.money_caps).map(([cur, v]) => money(v, cur)).join(' + ')
// what the key moved today against its caps (KF6)
const usedText = (k: Key) => Object.keys(k.money_caps).map(cur => money(k.money_today?.[cur] ?? 0, cur)).join(' + ')
const stateTone: Record<string, string> = { active: 'ok', paused: 'warn', expired: 'plain', revoked: 'bad' }
const dateOf = (iso: string) => new Date(iso).toLocaleDateString('en-CA')
// the days a key has left, the last one counted whole
const daysLeft = (iso: string) => Math.max(1, Math.ceil((new Date(iso).getTime() - Date.now()) / 86400000))

// ---- the form ----
interface Form { id: number; name: string; all: boolean; branches: number[]; perms: string[]; hq: string[]; money: boolean; caps: Record<string, string>; pii: boolean; readOnly: boolean
  ips: string; expiry: 'year' | 'keep' | 'date' | 'none'; date: string; keptExpiry: string; password: string }
const form = reactive<{ open: boolean; f: Form; busy: boolean; error: string }>({ open: false, busy: false, error: '', f: blank() })
function blank(): Form {
  return { id: 0, name: '', all: false, branches: [bid], perms: [], hq: [], money: false, caps: {}, pii: false, readOnly: false, ips: '', expiry: 'year', date: '', keptExpiry: '', password: '' }
}
const yearOn = computed(() => dateOf(new Date(Date.now() + 365 * 86400000).toISOString()))
function edit(k: Key | null) {
  form.error = ''
  if (!k) { form.f = blank() } else {
    form.f = { id: k.id, name: k.name, all: k.all_branches, branches: [...k.branch_ids], perms: [...k.perms], hq: [...(k.hq_perms ?? [])], money: k.money,
      caps: Object.fromEntries(Object.entries(k.money_caps).map(([c, v]) => [c, String(v / 100)])), pii: k.pii, readOnly: !!k.read_only,
      ips: k.allowed_ips.join('\n'), expiry: k.expires_at ? 'keep' : 'none', date: '', keptExpiry: k.expires_at ?? '', password: '' }
  }
  form.open = true
}
const permGroups = computed(() => {
  const out: { group: string; defs: PermDef[] }[] = []
  for (const d of catalog.value) {
    const g = out.find(x => x.group === d.group)
    g ? g.defs.push(d) : out.push({ group: d.group, defs: [d] })
  }
  return out
})
function tick(code: string) { form.f.perms = togglePerm(catalog.value, 'manager', form.f.perms, code) }
function tickHQ(code: string) { const l = form.f.hq; form.f.hq = l.includes(code) ? l.filter(x => x !== code) : [...l, code] }
function pickStore(id: number) {
  form.f.all = false
  const l = form.f.branches
  form.f.branches = l.includes(id) ? l.filter(x => x !== id) : [...l, id]
}
// the currencies the money cap is asked in: one per currency of the stores reached
const capCurrencies = computed(() => [...new Set((form.f.all ? ownStores.value.map(r => r.branch_id) : form.f.branches).map(currencyOf))])

async function save() {
  form.busy = true; form.error = ''
  const f = form.f
  const body: Record<string, unknown> = {
    name: f.name.trim(), all_branches: f.all, branch_ids: f.all ? [] : f.branches, perms: f.perms, hq_perms: f.hq, money: f.money && !f.readOnly,
    money_caps: f.money && !f.readOnly ? Object.fromEntries(capCurrencies.value.map(c => [c, toMinor(f.caps[c] ?? 0)])) : {},
    pii: f.pii, read_only: f.readOnly, allowed_ips: f.ips.split(/[\s,]+/).map(s => s.trim()).filter(Boolean), password: f.password,
    no_expiry: f.expiry === 'none',
    expires_at: f.expiry === 'date' && f.date ? new Date(f.date + 'T23:59:59').toISOString() : f.expiry === 'keep' ? f.keptExpiry : null,
  }
  try {
    if (f.id) {
      await put(`/merchant/branches/${bid}/open-keys/${f.id}`, body)
      notice.value = t('saved')
    } else {
      const r = await post<{ key: Key; token: string }>(`/merchant/branches/${bid}/open-keys`, body)
      shown.value = { key: r.key, token: r.token, rotated: false }
    }
    form.open = false
    await load()
  } catch (e) { form.error = errText(e) } finally { form.busy = false; form.f.password = '' }
}

// ---- the key, shown once ----
const shown = ref<{ key: Key; token: string; rotated: boolean } | null>(null)
const copied = ref(false)
async function copy(s: string) {
  try { await navigator.clipboard.writeText(s); copied.value = true } catch {
    const el = document.createElement('textarea'); el.value = s; document.body.appendChild(el); el.select()
    copied.value = document.execCommand('copy'); el.remove()
  }
  setTimeout(() => (copied.value = false), 2000)
}
const origin = location.origin
const tryStore = computed(() => shown.value?.key.all_branches ? bid : shown.value?.key.branch_ids[0] ?? bid)
const curl = computed(() => shown.value
  ? `${t('oa.c.try_note')}\ncurl ${origin}/open/v1/stores/${tryStore.value}/orders \\\n  -H "Authorization: Bearer ${shown.value.token}"` : '')

// ---- replace and revoke ----
const ask = reactive<{ kind: '' | 'rotate' | 'revoke'; key: Key | null; reason: string; password: string; busy: boolean; error: string }>(
  { kind: '', key: null, reason: '', password: '', busy: false, error: '' })
function askFor(kind: 'rotate' | 'revoke', k: Key) { Object.assign(ask, { kind, key: k, reason: '', password: '', busy: false, error: '' }) }
async function confirmAsk() {
  const k = ask.key!
  ask.busy = true; ask.error = ''
  try {
    if (ask.kind === 'rotate') {
      const r = await post<{ key: Key; token: string }>(`/merchant/branches/${bid}/open-keys/${k.id}/rotate`, { password: ask.password })
      shown.value = { key: r.key, token: r.token, rotated: true }
    } else {
      await post(`/merchant/branches/${bid}/open-keys/${k.id}/revoke`, { reason: ask.reason.trim(), password: ask.password })
    }
    ask.kind = ''
    await load()
  } catch (e) { ask.error = errText(e) } finally { ask.busy = false; ask.password = '' }
}

// ---- how much of the limits a key used ----
const useKey = ref(0)
const use = computed(() => usage.value?.use[useKey.value] ?? null)
const used24 = computed(() => usage.value?.keys.find(r => r.key_id === useKey.value) ?? null)
const usedKeys = computed(() => keys.value.filter(k => usage.value?.use[k.id]))
const bar = (n: number, of: number) => `${Math.min(100, of > 0 ? (n / of) * 100 : 0).toFixed(1)}%`

// ---- the call log ----
const rec = reactive({ key: 0, status: '', range: '24h', items: [] as Req[], total: 0, more: false, page: 1, busy: false, open: 0 })
// a quick change of key, status or range can be answered out of order: only
// the last request's answer is shown (review a8647ba G-2)
let askedRecords = 0
async function loadRecords(more = false) {
  const n = ++askedRecords
  rec.busy = true
  const page = more ? rec.page + 1 : 1
  const q = new URLSearchParams({ range: rec.range, page: String(page) })
  if (rec.key) q.set('key_id', String(rec.key))
  if (rec.status) q.set('status', rec.status)
  try {
    const r = await get<{ items: Req[]; total: number; more: boolean }>(`/merchant/branches/${bid}/open-requests?${q}`)
    if (n !== askedRecords) return
    rec.page = page
    rec.items = more ? [...rec.items, ...r.items] : r.items
    rec.total = r.total; rec.more = r.more
  } catch (e) { if (n === askedRecords) error.value = errText(e) } finally { if (n === askedRecords) rec.busy = false }
}
watch(() => [rec.key, rec.status, rec.range], () => loadRecords())
const statusTone = (s: number) => s < 300 ? 'ok' : s === 429 ? 'warn' : s < 500 ? 'warn' : 'bad'
function seeCalls(k: Key) { rec.key = k.id; tab.value = 'records' }

// ---- the docs, from the description the server makes of its routes ----
const docs = ref<DocRoute[] | null>(null)
async function loadDocs() {
  try {
    const r = await fetch('/open/v1/openapi.json')
    const d = await r.json()
    const out: DocRoute[] = []
    for (const [path, ops] of Object.entries<Record<string, any>>(d.paths ?? {})) {
      for (const [method, op] of Object.entries<any>(ops)) {
        out.push({ method: method.toUpperCase(), path, summary: op.summary ?? '', summaryZh: op['x-hippo-summary-zh'] ?? '', limit: op['x-hippo-limit'] ?? '', perms: op['x-hippo-permissions'] ?? [] })
      }
    }
    out.sort((a, b) => a.path.localeCompare(b.path) || a.method.localeCompare(b.method))
    docs.value = out
  } catch (e) { error.value = (e as Error).message; docs.value = [] }
}
const limitText = (c: string) => t('oa.d.limit.' + (c || 'none'))
// a tab's data loads when it opens (the docs once)
watch(tab, (v, was) => {
  if (v === 'keys' && was) load()
  if (v === 'records') loadRecords()
  if (v === 'docs' && !docs.value) loadDocs()
}, { immediate: true })
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page oa">
    <div class="ox-head">
      <div><h1>{{ t('oa.nav') }}</h1><p class="ox-sub">{{ t('oa.sub') }}</p></div>
      <div class="ox-acts"><button v-if="tab === 'keys'" class="btn primary" data-testid="oa-new" :disabled="!twoStep || !catalog.length || working >= max" @click="edit(null)">＋ {{ t('oa.new') }}</button></div>
    </div>
    <div class="ox-tabs" role="tablist">
      <button type="button" role="tab" :class="{ on: tab === 'keys' }" data-testid="oa-tab-keys" @click="tab = 'keys'">{{ t('oa.tab.keys') }} <span class="muted">{{ working }}</span></button>
      <button type="button" role="tab" :class="{ on: tab === 'webhooks' }" data-testid="oa-tab-webhooks" @click="tab = 'webhooks'">{{ t('oa.tab.webhooks') }} <span v-if="hooks !== null" class="muted">{{ hooks }}</span></button>
      <button type="button" role="tab" :class="{ on: tab === 'platforms' }" data-testid="oa-tab-platforms" @click="tab = 'platforms'">{{ t('oa.tab.platforms') }}</button>
      <button type="button" role="tab" :class="{ on: tab === 'records' }" data-testid="oa-tab-records" @click="tab = 'records'">{{ t('oa.tab.records') }}</button>
      <button type="button" role="tab" :class="{ on: tab === 'docs' }" data-testid="oa-tab-docs" @click="tab = 'docs'">{{ t('oa.tab.docs') }}</button>
    </div>
    <div v-if="error" class="banner bad" data-testid="oa-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" @click="notice = ''">{{ notice }}</div>

    <template v-if="tab === 'keys'">
      <div v-if="!twoStep" class="banner warn row between wrap" data-testid="oa-two-step">
        <span>{{ t('oa.ts_need') }}</span>
        <button class="btn" data-testid="oa-two-step-open" @click="twoStepOpen = true">{{ t('oa.ts_open') }}</button>
      </div>
      <section class="ox-panel">
        <div class="ox-panel-h"><h2>{{ t('oa.keys_h') }} <span class="muted small">{{ t('oa.keys_n', { n: working, max }) }}</span></h2></div>
        <div class="ox-scroll">
          <table class="data" data-testid="oa-keys">
            <thead><tr><th>{{ t('oa.col.name') }}</th><th>{{ t('oa.col.key') }}</th><th>{{ t('oa.col.stores') }}</th><th>{{ t('oa.col.perms') }}</th>
              <th>{{ t('oa.col.switches') }}</th><th>{{ t('oa.col.state') }}</th><th>{{ t('oa.col.last') }}</th><th class="right">{{ t('oa.col.ops') }}</th></tr></thead>
            <tbody>
              <tr v-for="k in keys" :key="k.id" :data-key="k.id" :data-state="k.state">
                <td><b class="ox-strong">{{ k.name }}</b>
                  <div class="muted small">{{ k.expires_at ? t('oa.expires', { at: dateOf(k.expires_at) }) : t('oa.no_expiry') }}</div>
                  <span v-if="k.expires_soon && k.expires_at" class="ox-tag gold" data-testid="oa-expiring" :title="t('oa.expiring_tip')">{{ t('oa.expiring', { n: daysLeft(k.expires_at) }) }}</span></td>
                <td><code class="oa-hint" data-testid="oa-hint">{{ k.hint }}</code> <span class="ox-tag" :class="k.mode === 'test' ? 'blue' : 'brand'">{{ t('oa.mode.' + k.mode) }}</span>
                  <div v-if="k.old_hint" class="muted small" data-testid="oa-old">{{ t('oa.old_until', { hint: k.old_hint, at: whenText(k.old_until!) }) }}</div></td>
                <td class="small">{{ storesText(k) }}</td>
                <td class="small" :title="k.perms.map(permText).join('、')">{{ permsShort(k) }}</td>
                <td><span v-if="k.money" class="ox-tag gold" data-testid="oa-money">{{ t('oa.money_tag', { cap: capsText(k) }) }}</span>
                  <div v-if="k.money" class="muted small" data-testid="oa-money-used">{{ t('oa.money_used', { used: usedText(k) }) }}</div>
                  <span v-if="k.read_only" class="ox-tag blue" data-testid="oa-readonly" :title="t('oa.f.readonly_hint')">{{ t('oa.readonly_tag') }}</span>
                  <span v-if="k.pii" class="ox-tag brand" data-testid="oa-pii">{{ t('oa.pii_tag') }}</span>
                  <span v-if="k.hq_perms?.length" class="ox-tag blue" data-testid="oa-hq" :title="hqText(k)">{{ t('ls.hq') }}</span>
                  <span v-if="!k.money && !k.pii && !k.hq_perms?.length && !k.read_only" class="muted">—</span></td>
                <td><span class="tag ox-pill" :class="stateTone[k.state]" data-testid="oa-state">{{ t('oa.st.' + k.state) }}</span>
                  <div v-if="k.state === 'paused' && k.pause_reason" class="muted small" data-testid="oa-pause-why">{{ t('oa.paused_why', { why: k.pause_reason }) }}</div>
                  <div v-if="k.state === 'revoked' && k.revoke_reason" class="muted small">{{ t('oa.revoked_why', { why: k.revoke_reason }) }}</div></td>
                <td class="small">{{ k.last_used_at ? whenText(k.last_used_at) : t('oa.never') }}<div v-if="k.last_used_ip" class="muted">{{ k.last_used_ip }}</div>
                  <span v-if="k.unused" class="ox-tag gold" data-testid="oa-unused" :title="t('oa.unused_tip')">{{ t('oa.unused') }}</span></td>
                <td class="right">
                  <span class="ox-ops">
                    <button class="op" data-testid="oa-calls" @click="seeCalls(k)">{{ t('oa.tab.records') }}</button>
                    <template v-if="k.can_manage && k.state !== 'revoked'">
                      <button class="op red" data-testid="oa-edit" :disabled="!twoStep" @click="edit(k)">{{ t('oa.edit') }}</button>
                      <button class="op" data-testid="oa-rotate" :disabled="!twoStep" @click="askFor('rotate', k)">{{ t('oa.rotate') }}</button>
                      <button class="op bad" data-testid="oa-revoke" :disabled="!twoStep" @click="askFor('revoke', k)">{{ t('oa.revoke') }}</button>
                    </template>
                    <button v-else-if="k.stranded && k.state !== 'revoked'" class="op bad" data-testid="oa-revoke" :disabled="!twoStep"
                      @click="askFor('revoke', k)">{{ t('oa.revoke') }}</button>
                  </span>
                  <div v-if="k.stranded && k.state !== 'revoked'" class="muted small" data-testid="oa-stranded">{{ t('oa.stranded') }}</div>
                  <div v-else-if="!k.can_manage && k.state !== 'revoked'" class="muted small">{{ t('oa.not_yours') }}</div>
                </td>
              </tr>
              <tr v-if="loaded && !keys.length"><td colspan="8" class="ox-empty">{{ t('oa.none') }}</td></tr>
            </tbody>
          </table>
        </div>
        <p class="ox-tip small">{{ t('oa.note') }}</p>
      </section>

      <section v-if="use" class="ox-panel" data-testid="oa-usage">
        <div class="ox-panel-h row between wrap"><h2>{{ t('oa.use_h') }}</h2>
          <select v-model.number="useKey" data-testid="oa-use-key"><option v-for="k in usedKeys" :key="k.id" :value="k.id">{{ k.name }} · {{ k.hint }}</option></select></div>
        <div class="oa-bars">
          <span>{{ use.limits.quarter.rate ? t('oa.use.quarter', { n: use.limits.quarter.rate.toLocaleString() }) : t('oa.use.quarter_none') }}</span>
          <span class="oa-bar"><i :style="{ width: bar(use.quarter_used, use.limits.quarter.rate) }"></i></span>
          <b data-testid="oa-use-quarter">{{ use.quarter_used.toLocaleString() }}</b>
          <span>{{ use.limits.merchant_daily.rate ? t('oa.use.day', { n: use.limits.merchant_daily.rate.toLocaleString() }) : t('oa.use.day_none') }}</span>
          <span class="oa-bar"><i class="day" :style="{ width: bar(use.merchant_day_used, use.limits.merchant_daily.rate) }"></i></span>
          <b data-testid="oa-use-day">{{ use.merchant_day_used.toLocaleString() }}</b>
        </div>
        <p class="small">{{ t('oa.use.read', { n: use.limits.read.rate }) }} · {{ t('oa.use.write', { n: use.limits.write.rate }) }} · {{ t('oa.use.heavy', { n: use.limits.heavy.rate }) }}</p>
        <p v-if="used24" class="small" data-testid="oa-use-24h">{{ t('oa.use.calls24', { n: used24.calls, e: used24.c4 + used24.c5, l: used24.limited }) }}</p>
        <p class="muted small">{{ t('oa.use.hint') }}</p>
      </section>
    </template>

    <WebhooksPanel v-else-if="tab === 'webhooks'" :bid="bid" :stores="ownStores" :two-step="twoStep" @count="n => (hooks = n)" />

    <PlatformPanel v-else-if="tab === 'platforms'" :bid="bid" :two-step="twoStep" :currency="myRole?.currency ?? 'PHP'" />

    <section v-else-if="tab === 'records'" class="ox-panel">
      <div class="ox-tools">
        <select v-model.number="rec.key" data-testid="oa-rec-key"><option :value="0">{{ t('oa.rec.all_keys') }}</option>
          <option v-for="k in keys" :key="k.id" :value="k.id">{{ k.name }} · {{ k.hint }}</option></select>
        <select v-model="rec.status" data-testid="oa-rec-status">
          <option value="">{{ t('oa.rec.s.all') }}</option><option value="2">{{ t('oa.rec.s.2') }}</option><option value="4">{{ t('oa.rec.s.4') }}</option>
          <option value="429">{{ t('oa.rec.s.429') }}</option><option value="5">{{ t('oa.rec.s.5') }}</option></select>
        <select v-model="rec.range" data-testid="oa-rec-range"><option v-for="r in ['1h', '24h', '7d']" :key="r" :value="r">{{ t('oa.range.' + r) }}</option></select>
        <button type="button" class="btn" :disabled="rec.busy" data-testid="oa-rec-refresh" @click="loadRecords()">{{ t('oa.rec.refresh') }}</button>
        <span class="grow"></span>
        <span class="muted small" data-testid="oa-rec-total">{{ t('oa.rec.total', { n: rec.total }) }}</span>
      </div>
      <p class="muted small" style="margin:0 0 8px">{{ t('oa.rec.lag') }}</p>
      <div class="ox-scroll">
        <table class="data" data-testid="oa-records">
          <thead><tr><th>{{ t('oa.rec.col.time') }}</th><th>{{ t('oa.rec.col.key') }}</th><th>{{ t('oa.rec.col.route') }}</th><th>{{ t('oa.rec.col.status') }}</th><th class="num">{{ t('oa.rec.col.ms') }}</th></tr></thead>
          <tbody v-for="r in rec.items" :key="r.id">
            <tr class="oa-row" :data-status="r.status" @click="rec.open = rec.open === r.id ? 0 : r.id">
              <td class="small">{{ whenText(r.at) }}</td>
              <td class="small">{{ r.key_name }}</td>
              <td class="small"><code>{{ r.method }} {{ r.route }}</code></td>
              <td><span class="tag" :class="statusTone(r.status)">{{ r.status }}</span> <span v-if="r.code" class="small">{{ r.code }}</span>
                <span v-if="r.replayed" class="ox-tag blue">{{ t('oa.rec.replay') }}</span></td>
              <td class="num small">{{ r.duration_ms }} ms</td>
            </tr>
            <tr v-if="rec.open === r.id" class="oa-detail"><td colspan="5">
              <dl class="ox-kv small" data-testid="oa-rec-detail">
                <dt>{{ t('oa.rec.req_id') }}</dt><dd><code>{{ r.request_id }}</code></dd>
                <dt>{{ t('oa.rec.store') }}</dt><dd>{{ r.store || '—' }}</dd>
                <dt>{{ t('oa.rec.ip') }}</dt><dd>{{ r.ip }}</dd>
                <template v-if="r.code"><dt>{{ t('oa.rec.code') }}</dt><dd>{{ r.code }}</dd></template>
                <template v-if="r.field"><dt>{{ t('oa.rec.field') }}</dt><dd>{{ r.field }}</dd></template>
                <template v-if="r.limit_layer"><dt>{{ t('oa.rec.limited', { layer: r.limit_layer }) }}</dt><dd>429</dd></template>
                <template v-if="r.idem_key"><dt>{{ t('oa.rec.idem') }}</dt><dd><code>{{ r.idem_key }}</code></dd></template>
                <template v-if="r.remaining !== null"><dt>{{ t('oa.rec.left') }}</dt><dd>{{ r.remaining }}</dd></template>
              </dl>
            </td></tr>
          </tbody>
          <tbody v-if="!rec.busy && !rec.items.length"><tr><td colspan="5" class="ox-empty">{{ t('oa.rec.none') }}</td></tr></tbody>
        </table>
      </div>
      <div v-if="rec.more" class="row center"><button class="btn" :disabled="rec.busy" data-testid="oa-rec-more" @click="loadRecords(true)">{{ t('oa.rec.more') }}</button></div>
    </section>

    <section v-else class="ox-panel stack" data-testid="oa-docs">
      <p><a href="/developers" target="_blank" rel="noopener" data-testid="oa-devpage">{{ t('oa.d.devpage') }} ↗</a></p>
      <dl class="ox-kv">
        <dt>{{ t('oa.d.base') }}</dt><dd><code data-testid="oa-base">{{ origin }}/open/v1</code></dd>
        <dt>{{ t('oa.d.auth') }}</dt><dd>{{ t('oa.d.auth_hint') }} <code>Authorization: Bearer hm_live_…</code></dd>
        <dt>{{ t('oa.d.spec') }}</dt><dd><a href="/open/v1/openapi.json" target="_blank" rel="noopener">/open/v1/openapi.json</a></dd>
      </dl>
      <p class="ox-tip small">{{ t('oa.d.rules') }}</p>
      <h2>{{ t('oa.d.routes') }}</h2>
      <div class="ox-scroll">
        <table class="data" data-testid="oa-routes">
          <thead><tr><th>{{ t('oa.d.col.route') }}</th><th>{{ t('oa.d.col.what') }}</th><th>{{ t('oa.d.col.perm') }}</th><th>{{ t('oa.d.col.limit') }}</th></tr></thead>
          <tbody>
            <tr v-for="d in docs ?? []" :key="d.method + d.path">
              <td><code class="small">{{ d.method }} {{ d.path }}</code></td>
              <td class="small">{{ ((readerLang === 'zh' || readerLang === 'zh-Hant') && d.summaryZh) || d.summary }}</td>
              <td class="small">{{ d.perms.length ? d.perms.map(permText).join(' / ') : t('oa.d.any') }}</td>
              <td class="small">{{ limitText(d.limit) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </div>

  <!-- a key: made or changed -->
  <div v-if="form.open" class="sheet-mask side" @click.self="form.open = false">
    <form class="sheet side oa-form" data-testid="oa-form" @submit.prevent="save">
      <div class="sheet-head row between"><h2>{{ form.f.id ? t('oa.f.edit') : t('oa.f.new') }}</h2>
        <button type="button" class="btn link" :aria-label="t('oa.close')" @click="form.open = false">✕</button></div>
      <div class="sheet-body stack">
        <label class="stack">{{ t('oa.f.name') }}<input v-model="form.f.name" data-testid="oa-f-name" maxlength="60" required :placeholder="t('oa.f.name_ph')" /></label>
        <div class="stack">{{ t('oa.f.stores') }}
          <div class="ox-chips" data-testid="oa-f-stores">
            <button type="button" :class="{ on: form.f.all }" data-testid="oa-f-all" @click="form.f.all = !form.f.all">{{ t('oa.f.all') }}</button>
            <button v-for="s in ownStores" :key="s.branch_id" type="button" :class="{ on: !form.f.all && form.f.branches.includes(s.branch_id) }"
              :data-store="s.branch_id" @click="pickStore(s.branch_id)">{{ s.branch_name }}</button>
          </div>
          <span class="muted small">{{ t('oa.f.stores_hint') }}</span>
          <div v-if="apiOff.length" class="banner warn small" style="margin:0" data-testid="oa-f-api-off">{{ t('oa.f.api_off', { stores: apiOff.map(r => r.branch_name).join('、') }) }}</div>
        </div>
        <div class="stack">
          <div class="row between"><b>{{ t('oa.f.perms') }}</b><span class="muted small">{{ t('oa.f.perms_n', { n: form.f.perms.length }) }}</span></div>
          <div v-for="g in permGroups" :key="g.group" class="oa-grp">
            <div class="oa-grp-h">{{ t('rp.g.' + g.group) }}</div>
            <div class="oa-perms">
              <label v-for="d in g.defs" :key="d.code" class="oa-perm" :data-perm="d.code">
                <input type="checkbox" :checked="form.f.perms.includes(d.code)" @change="tick(d.code)" /> {{ permText(d.code) }}</label>
            </div>
          </div>
        </div>
        <div v-if="hqBoss || form.f.hq.length" class="stack" data-testid="oa-f-hq">
          <div class="row between"><b>{{ t('oa.f.hq') }}</b><span class="muted small">{{ t('oa.f.perms_n', { n: form.f.hq.length }) }}</span></div>
          <div class="oa-perms">
            <label v-for="p in HQ_PERMS" :key="p" class="oa-perm" :data-hq="p">
              <input type="checkbox" :checked="form.f.hq.includes(p)" @change="tickHQ(p)" /> {{ t('ls.perm.' + p) }}</label>
          </div>
          <span class="muted small">{{ t('oa.f.hq_hint') }}</span>
        </div>
        <div class="oa-switch" :class="{ on: form.f.readOnly }">
          <label class="row"><input v-model="form.f.readOnly" type="checkbox" data-testid="oa-f-readonly" /> <b>{{ t('oa.f.readonly') }}</b></label>
          <p class="muted small">{{ t('oa.f.readonly_hint') }}</p>
        </div>
        <div class="oa-switch" :class="{ on: form.f.money && !form.f.readOnly }">
          <label class="row"><input v-model="form.f.money" type="checkbox" data-testid="oa-f-money" :disabled="form.f.readOnly" /> <b>{{ t('oa.f.money') }}</b></label>
          <p class="muted small">{{ form.f.readOnly ? t('oa.f.money_readonly') : t('oa.f.money_hint') }}</p>
          <div v-if="form.f.money && !form.f.readOnly" class="row wrap">
            <label v-for="c in capCurrencies" :key="c" class="row">{{ t('oa.f.cap', { cur: currencySymbol(c) }) }}
              <input v-model="form.f.caps[c]" type="number" min="1" step="0.01" required :data-testid="'oa-f-cap-' + c" class="oa-cap" /></label>
          </div>
        </div>
        <div class="oa-switch" :class="{ on: form.f.pii }">
          <label class="row"><input v-model="form.f.pii" type="checkbox" data-testid="oa-f-pii" /> <b>{{ t('oa.f.pii') }}</b></label>
          <p class="muted small">{{ t('oa.f.pii_hint') }}</p>
        </div>
        <label class="stack">{{ t('oa.f.ips') }}<textarea v-model="form.f.ips" rows="2" data-testid="oa-f-ips" placeholder="112.204.8.13"></textarea>
          <span class="muted small">{{ t('oa.f.ips_hint') }}</span></label>
        <label class="stack">{{ t('oa.f.expiry') }}
          <select v-model="form.f.expiry" data-testid="oa-f-expiry">
            <option v-if="form.f.id && form.f.keptExpiry" value="keep">{{ t('oa.f.exp.keep', { d: dateOf(form.f.keptExpiry) }) }}</option>
            <option v-else value="year">{{ t('oa.f.exp.year', { d: yearOn }) }}</option>
            <option value="date">{{ t('oa.f.exp.date') }}</option>
            <option value="none">{{ t('oa.f.exp.none') }}</option>
          </select>
          <input v-if="form.f.expiry === 'date'" v-model="form.f.date" type="date" required data-testid="oa-f-date" /></label>
        <div class="banner warn small">🔒 {{ t('oa.f.lock') }}</div>
        <label class="stack">{{ t('oa.f.password') }}<input v-model="form.f.password" type="password" autocomplete="current-password" required data-testid="oa-f-password" /></label>
        <div v-if="form.error" class="banner bad" data-testid="oa-f-error">{{ form.error }}</div>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn grow" @click="form.open = false">{{ t('oa.cancel') }}</button>
        <button class="btn primary grow" :disabled="form.busy || !form.f.perms.length || (!form.f.all && !form.f.branches.length)" data-testid="oa-f-save">
          {{ form.f.id ? t('oa.f.save') : t('oa.f.create') }}</button>
      </div>
    </form>
  </div>

  <!-- the key, this once -->
  <div v-if="shown" class="sheet-mask">
    <div class="sheet center oa-shown" data-testid="oa-shown">
      <div class="sheet-head"><h2>🔑 {{ shown.rotated ? t('oa.rotate') : t('oa.c.title') }}</h2></div>
      <div class="sheet-body stack">
        <div class="banner warn small">⚠ {{ t('oa.c.warn') }}</div>
        <div class="row">
          <input class="grow oa-token" readonly :value="shown.token" data-testid="oa-token" @focus="($event.target as HTMLInputElement).select()" />
          <button type="button" class="btn primary" data-testid="oa-copy" @click="copy(shown.token)">{{ copied ? t('oa.c.copied') : t('oa.c.copy') }}</button>
        </div>
        <p v-if="shown.rotated && shown.key.old_until" class="small" data-testid="oa-rot-old">{{ t('oa.c.rot_old', { at: whenText(shown.key.old_until) }) }}</p>
        <dl class="ox-kv small">
          <dt>{{ t('oa.col.name') }}</dt><dd><b>{{ shown.key.name }}</b></dd>
          <dt>{{ t('oa.col.stores') }}</dt><dd>{{ storesText(shown.key) }}</dd>
          <dt>{{ t('oa.col.perms') }}</dt><dd>{{ shown.key.perms.map(permText).join('、') }}</dd>
          <dt>{{ t('oa.col.switches') }}</dt><dd><span v-if="shown.key.money" class="ox-tag gold">{{ t('oa.money_tag', { cap: capsText(shown.key) }) }}</span>
            <span v-if="shown.key.read_only" class="ox-tag blue">{{ t('oa.readonly_tag') }}</span>
            <span v-if="shown.key.pii" class="ox-tag brand">{{ t('oa.pii_tag') }}</span><span v-if="!shown.key.money && !shown.key.pii && !shown.key.read_only">—</span></dd>
          <template v-if="shown.key.allowed_ips.length"><dt>{{ t('oa.f.ips') }}</dt><dd>{{ shown.key.allowed_ips.join(', ') }}</dd></template>
          <dt>{{ t('oa.f.expiry') }}</dt><dd>{{ shown.key.expires_at ? dateOf(shown.key.expires_at) : t('oa.no_expiry') }}</dd>
        </dl>
        <b class="small">{{ t('oa.c.try') }}</b>
        <pre class="oa-curl" data-testid="oa-curl">{{ curl }}</pre>
        <p class="muted small">{{ t('oa.c.keep') }}</p>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn grow" @click="tab = 'docs'; shown = null">{{ t('oa.c.docs') }}</button>
        <button type="button" class="btn primary grow" data-testid="oa-done" @click="shown = null">{{ t('oa.c.done') }}</button>
      </div>
    </div>
  </div>

  <!-- replace or revoke: the password again -->
  <div v-if="ask.kind" class="sheet-mask" @click.self="ask.kind = ''">
    <form class="sheet center" data-testid="oa-ask" @submit.prevent="confirmAsk">
      <div class="sheet-head"><h2>{{ ask.kind === 'rotate' ? t('oa.r.title') : t('oa.v.title') }} · {{ ask.key?.name }}</h2></div>
      <div class="sheet-body stack">
        <p class="small">{{ ask.kind === 'rotate' ? t('oa.r.hint') : t('oa.v.hint') }}</p>
        <label v-if="ask.kind === 'revoke'" class="stack">{{ t('oa.v.reason') }}<input v-model="ask.reason" maxlength="200" data-testid="oa-ask-reason" /></label>
        <label class="stack">{{ t('oa.f.password') }}<input v-model="ask.password" type="password" autocomplete="current-password" required data-testid="oa-ask-password" /></label>
        <div v-if="ask.error" class="banner bad" data-testid="oa-ask-error">{{ ask.error }}</div>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn grow" @click="ask.kind = ''">{{ t('oa.cancel') }}</button>
        <button class="btn grow" :class="ask.kind === 'rotate' ? 'primary' : 'danger'" :disabled="ask.busy" data-testid="oa-ask-go">
          {{ ask.kind === 'rotate' ? t('oa.r.go') : t('oa.v.go') }}</button>
      </div>
    </form>
  </div>

  <TwoStepDialog v-if="twoStepOpen" @close="twoStepOpen = false; reloadUser()" />
  </div>
</template>

<style scoped>
.oa-hint { font-size: 13px; background: #f3ebdf; border-radius: 6px; padding: 1px 6px; white-space: nowrap; }
.oa-bars { display: grid; grid-template-columns: max-content minmax(80px, 1fr) max-content; gap: 8px 14px; align-items: center; font-size: 14px; }
.oa-bar { height: 8px; background: #f0e6d8; border-radius: 4px; overflow: hidden; }
.oa-bar i { display: block; height: 100%; background: #d9822b; }
.oa-bar i.day { background: #5b6b7a; }
.oa-row { cursor: pointer; }
.oa-detail td { background: #fbf6ee; }
.oa-grp { display: grid; gap: 4px; }
.oa-grp-h { font-weight: 700; font-size: 13.5px; border-bottom: 1px solid var(--line); padding-bottom: 2px; }
.oa-perms { display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); gap: 4px 10px; }
.oa-perm { display: flex; gap: 6px; align-items: center; font-size: 13.5px; }
.oa-switch { border: 1px solid var(--line); border-radius: 12px; padding: 10px 12px; }
.oa-switch.on { background: #fdf5e4; border-color: #ecd29a; }
.oa-switch p { margin: 4px 0; }
.oa-cap { width: 140px; }
.oa-token { font-family: ui-monospace, Menlo, monospace; font-size: 13px; }
.oa-shown { max-width: 720px; }
.oa-curl { background: #24201c; color: #f3ebdf; border-radius: 10px; padding: 12px 14px; font-size: 12.5px; white-space: pre-wrap; word-break: break-all; margin: 0; }
</style>

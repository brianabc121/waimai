<script setup lang="ts">
// 开放平台 › 运营密钥 (docs/OPS_API_DESIGN.md §5, mockup 02): the keys the
// platform's own scripts call /ops/v1 with. Only a platform administrator
// with two-step sign-in makes one, typing the password again; a key names
// what it may do, which accounts it may write as (all, some, those of some
// cities), where it may be called from and until when (90 days at most). The
// key is shown once; renewing keeps the old one 24 hours. Each key may have
// an address told of its batches done and its posts decided (the webhook,
// §9), and the page ends with what /ops/v1 offers, read from openapi.json.
import './opsAdmin'
import { computed, onMounted, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { get, post, put } from '../../api'
import { t } from '../../i18n'
import type { AdminPlaza } from './community/community'
import { allOpsAccounts, opsAccountName, type OpsAccount, type OpsCallback, type OpsKey } from './opsAdmin'
import { fmtDate, fmtDateTime } from './util'

const route = useRoute(), router = useRouter()
const list = ref<OpsKey[]>([]), perms = ref<string[]>([]), max = ref(10), error = ref('')
const plazas = ref<AdminPlaza[]>([]), accounts = ref<OpsAccount[]>([])
async function load() {
  try {
    const r = await get<{ keys: OpsKey[]; perms: string[]; max: number }>('/admin/ops/keys')
    list.value = r.keys; perms.value = r.perms; max.value = r.max; error.value = ''
  } catch (e) { error.value = (e as Error).message }
}
onMounted(async () => {
  await load()
  if (route.query.id) void pick(Number(route.query.id))
  const [p, a] = await Promise.allSettled([get<{ plazas: AdminPlaza[] }>('/admin/community/plazas'), allOpsAccounts()])
  if (p.status === 'fulfilled') plazas.value = p.value.plazas
  if (a.status === 'fulfilled') accounts.value = a.value
  /* without them the form still works with "all" */
})
const working = computed(() => list.value.filter(k => k.state === 'active' || k.state === 'paused').length)
const tone = (k: OpsKey) => k.state === 'active' ? (k.expires_soon ? 'warn' : 'ok') : k.state === 'paused' ? 'warn' : 'bad'
const stateText = (k: OpsKey) => k.state === 'active' && k.expires_soon ? t('ad.ops.st.soon') : t('ad.ops.st.' + k.state)
const daysLeft = (iso: string) => Math.max(0, Math.ceil((Date.parse(iso) - Date.now()) / 86400000))
const plazaName = (id: number) => plazas.value.find(p => p.id === id)?.name ?? '#' + id
const scopeText = (k: OpsKey) => k.account_ids.length ? t('ad.ops.k.n_accounts', { n: k.account_ids.length })
  : k.plaza_ids.length ? t('ad.ops.k.n_cities', { names: k.plaza_ids.map(plazaName).join('、') }) : t('ad.ops.k.all')

// ---- one key, or a new one ----
const sel = ref<OpsKey | null>(null), creating = ref(false)
type Scope = 'all' | 'some' | 'city'
const f = reactive({ name: '', perms: [] as string[], scope: 'all' as Scope, account_ids: [] as number[], plaza_ids: [] as number[],
  allowed_ips: '', days: 90, note: '', password: '' })
const busy = ref(false), dErr = ref(''), saved = ref(''), reason = ref('')
// the accounts to pick from: those that are not closed, and the key's own
// whatever became of them, so that one closed or not read can be taken off it
// (review bea0966 F29-4)
const pickable = computed(() => {
  const own = new Set([...(creating.value ? [] : sel.value?.account_ids ?? []), ...f.account_ids])
  const l = accounts.value.filter(a => a.state !== 'closed' || own.has(a.id))
  const known = new Set(l.map(a => a.id))
  return [...l.map(a => ({ id: a.id, handle: a.handle, name: opsAccountName(a.id, a.name), state: a.state })),
    ...[...own].filter(id => !known.has(id)).map(id => ({ id, handle: '', name: '#' + id, state: '' }))]
})
// the key made or renewed, shown this once
const shown = ref<{ token: string; renewed: boolean } | null>(null)
function fill(k: OpsKey | null) {
  Object.assign(f, k ? { name: k.name, perms: [...k.perms], scope: k.account_ids.length ? 'some' : k.plaza_ids.length ? 'city' : 'all',
    account_ids: [...k.account_ids], plaza_ids: [...k.plaza_ids], allowed_ips: k.allowed_ips.join('\n'), days: 0, note: k.note, password: '' }
    : { name: '', perms: [], scope: 'all', account_ids: [], plaza_ids: [], allowed_ips: '', days: 90, note: '', password: '' })
  dErr.value = ''; saved.value = ''; reason.value = ''
}
// The key asked for last is the one shown; and while something is being done
// to a key it stays open until the answer, which may hold a secret shown this
// once: that came under whichever key was open by then (review 1184f67 F26a-7)
let picks = 0
const begin = () => { picks++; busy.value = true }
async function pick(id: number) {
  if (busy.value) return
  const n = ++picks
  creating.value = false; shown.value = null
  let k: OpsKey
  try { k = (await get<{ key: OpsKey }>(`/admin/ops/keys/${id}`)).key } catch (e) { if (n === picks) error.value = (e as Error).message; return }
  if (n !== picks) return
  sel.value = k; fill(k)
  if (route.query.id !== String(id)) void router.replace({ query: { id: String(id) } })
  resetHook()
}

// ---- the key's webhook ----
const hook = reactive({ url: '' }), hookSecret = ref(''), hookErr = ref(''), callbacks = ref<OpsCallback[]>([])
// resetHook has the webhook's part show the key now open: another key's
// address, its secret or its deliveries never stay
function resetHook() {
  hook.url = sel.value?.webhook_url ?? ''; hookSecret.value = ''; hookErr.value = ''; callbacks.value = []
  void loadCallbacks()
}
async function loadCallbacks() {
  const id = sel.value?.id
  if (!id) return
  const list = await get<{ callbacks: OpsCallback[] }>(`/admin/ops/keys/${id}/callbacks`).then(r => r.callbacks, () => [])
  if (sel.value?.id === id) callbacks.value = list
}
async function saveHook(url: string, renew: boolean) {
  if (!sel.value) return
  if ((renew || !url) && !confirm(t(renew ? 'ad.ops.w.renew_q' : 'ad.ops.w.clear_q'))) return
  begin(); hookErr.value = ''
  try {
    const r = await put<{ key: OpsKey; secret: string }>(`/admin/ops/keys/${sel.value.id}/webhook`, { url, renew, password: f.password })
    sel.value = { ...sel.value, webhook_url: r.key.webhook_url, webhook_hint: r.key.webhook_hint }; hook.url = r.key.webhook_url ?? ''
    hookSecret.value = r.secret ?? ''; f.password = ''
  } catch (e) { hookErr.value = (e as Error).message }
  busy.value = false
}
const cbTone = (s: string) => ({ ok: 'ok', failed: 'bad', pending: 'warn' }[s] ?? '')

// ---- what /ops/v1 offers ----
interface DocRow { method: string; path: string; perm: string; summary: string }
const doc = ref<DocRow[] | null>(null), docOpen = ref(false)
async function openDoc() {
  docOpen.value = !docOpen.value
  if (!docOpen.value || doc.value) return
  try {
    const d = await get<{ paths: Record<string, Record<string, { summary: string; 'x-hippo-permission'?: string }>> }>('/admin/ops/openapi.json')
    doc.value = Object.entries(d.paths).flatMap(([path, ops]) => Object.entries(ops).map(([m, op]) =>
      ({ method: m.toUpperCase(), path: '/ops/v1' + path, perm: op['x-hippo-permission'] ?? '', summary: op.summary })))
  } catch (e) { error.value = (e as Error).message; docOpen.value = false }
}
function startNew() { picks++; sel.value = null; creating.value = true; shown.value = null; fill(null); resetHook(); void router.replace({ query: {} }) }
function close() { picks++; sel.value = null; creating.value = false; void router.replace({ query: {} }) }
const endsBy = computed(() => !creating.value && sel.value?.ends_by ? Date.parse(sel.value.ends_by) : Infinity)
const body = () => ({
  name: f.name, perms: f.perms, note: f.note, password: f.password, scope: f.scope,
  account_ids: f.scope === 'some' ? f.account_ids : [], plaza_ids: f.scope === 'city' ? f.plaza_ids : [],
  allowed_ips: f.allowed_ips.split(/[\s,]+/).map(x => x.trim()).filter(Boolean),
  // a change keeps the day it ends unless another length is picked; never
  // past 90 days from when it was made or renewed
  expires_at: f.days ? new Date(Math.min(Date.now() + f.days * 86400000 - 60000, endsBy.value)).toISOString() : sel.value?.expires_at,
})
async function save() {
  begin(); dErr.value = ''; saved.value = ''
  try {
    if (creating.value) {
      const r = await post<{ key: OpsKey; token: string }>('/admin/ops/keys', body())
      creating.value = false; sel.value = r.key; shown.value = { token: r.token, renewed: false }; resetHook()
      void router.replace({ query: { id: String(r.key.id) } })
    } else if (sel.value) {
      sel.value = (await put<{ key: OpsKey }>(`/admin/ops/keys/${sel.value.id}`, body())).key
      saved.value = t('ad.ops.saved')
    }
    fill(sel.value); void load()
  } catch (e) { dErr.value = (e as Error).message }
  busy.value = false
}
async function renew() {
  if (!sel.value) return
  // renewed within the day: the first key keeps its day, the one just made does not
  const { old_until, hint } = sel.value
  const twice = !!old_until && Date.parse(old_until) > Date.now()
  if (!confirm(twice ? t('ad.ops.renew2_q', { at: fmtDateTime(old_until!), hint }) : t('ad.ops.renew_q'))) return
  begin(); dErr.value = ''
  try {
    const r = await post<{ key: OpsKey; token: string }>(`/admin/ops/keys/${sel.value.id}/renew`, { password: f.password })
    sel.value = r.key; shown.value = { token: r.token, renewed: true }; f.password = ''; void load()
  } catch (e) { dErr.value = (e as Error).message }
  busy.value = false
}
async function act(action: 'pause' | 'resume' | 'revoke') {
  if (!sel.value) return
  if (action === 'revoke' && !confirm(t('ad.ops.revoke_q', { name: sel.value.name }))) return
  begin(); dErr.value = ''
  try {
    sel.value = (await post<{ key: OpsKey }>(`/admin/ops/keys/${sel.value.id}/${action}`, { reason: reason.value, password: f.password })).key
    reason.value = ''; f.password = ''; void load()
  } catch (e) { dErr.value = (e as Error).message }
  busy.value = false
}
async function copy(v: string) { try { await navigator.clipboard.writeText(v) } catch { /* the text is on the page */ } }
const gone = computed(() => !!sel.value && (sel.value.state === 'revoked' || sel.value.state === 'expired'))
// "some" or "of some cities" with none ticked is no scope: not taken for all
const unscoped = computed(() => f.scope === 'some' && !f.account_ids.length || f.scope === 'city' && !f.plaza_ids.length)
const toggle = (l: number[], id: number) => { const i = l.indexOf(id); if (i < 0) l.push(id); else l.splice(i, 1) }
</script>

<template>
  <div class="adm-page ok-page" data-testid="ops-keys">
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="card flush">
      <div class="head"><h2>{{ t('ad.ops.keys_nav') }} <span class="muted small">{{ t('ad.ops.keys_sub', { n: working, max }) }}</span></h2>
        <button class="btn primary small" :disabled="busy || working >= max" data-testid="ops-key-new" @click="startNew">＋ {{ t('ad.ops.new') }}</button></div>
      <table class="data" data-testid="ops-key-list">
        <thead><tr><th>{{ t('ad.ops.k.name') }}</th><th>{{ t('ad.ops.k.perms') }}</th><th>{{ t('ad.ops.k.scope') }}</th><th>{{ t('ad.ops.k.ips') }}</th>
          <th>{{ t('ad.ops.k.expires') }}</th><th>{{ t('ad.ops.k.last') }}</th><th>{{ t('ad.ops.k.state') }}</th></tr></thead>
        <tbody>
          <tr v-for="k in list" :key="k.id" :class="{ on: sel?.id === k.id, click: !busy }" :data-key="k.name" @click="pick(k.id)">
            <td><b>{{ k.name }}</b><div class="mono small muted">{{ k.hint }}</div></td>
            <td><span v-for="p in k.perms" :key="p" class="tag mono">{{ p }}</span></td>
            <td class="small">{{ scopeText(k) }}</td>
            <td class="mono small">{{ k.allowed_ips.join(' ') }}</td>
            <td class="small">{{ fmtDate(k.expires_at) }}<div v-if="k.state === 'active' || k.state === 'paused'" class="muted" :class="{ warnc: k.expires_soon }">{{ t('ad.ops.k.days_left', { n: daysLeft(k.expires_at) }) }}</div></td>
            <td class="small">{{ k.last_used_at ? fmtDateTime(k.last_used_at) : t('ad.ops.k.never') }}<div v-if="k.unused" class="muted">{{ t('ad.ops.k.unused') }}</div></td>
            <td><span class="tag" :class="tone(k)" data-testid="ops-key-state">{{ stateText(k) }}</span></td>
          </tr>
          <tr v-if="!list.length"><td colspan="7" class="muted">{{ t('ad.ops.k.none') }}</td></tr>
        </tbody>
      </table>
    </div>
    <p class="small muted">{{ t('ad.ops.foot') }}</p>

    <div v-if="shown" class="banner warn ok-shown" data-testid="ops-key-shown">
      <b>{{ t(shown.renewed ? 'ad.ops.shown_renew' : 'ad.ops.shown') }}</b>
      <div class="row"><code class="mono grow" data-testid="ops-key-token">{{ shown.token }}</code>
        <span class="small muted">{{ t('ad.ops.shown_len', { n: shown.token.length }) }}</span>
        <button class="btn small" @click="copy(shown.token)">{{ t('ad.ops.copy') }}</button></div>
      <div class="row"><span class="small grow">{{ t('ad.ops.shown_hint') }}</span>
        <button class="btn small" data-testid="ops-key-shown-done" @click="shown = null">{{ t('ad.ops.done') }}</button></div>
    </div>

    <div v-if="sel || creating" class="card ok-form-card">
      <div class="head"><h2>{{ creating ? t('ad.ops.new') : t('ad.ops.settings', { name: sel!.name }) }}</h2>
        <span v-if="sel" class="tag" :class="tone(sel)">{{ stateText(sel) }}</span>
        <span class="grow"></span><button class="btn small" :disabled="busy" @click="close">×</button></div>
      <div v-if="sel?.paused_at" class="banner warn small" data-testid="ops-key-why">{{ t('ad.ops.why_paused', { at: fmtDateTime(sel.paused_at), why: sel.pause_reason ?? '' }) }}</div>
      <div v-if="sel?.revoked_at" class="banner bad small" data-testid="ops-key-why">{{ t('ad.ops.why_revoked', { at: fmtDateTime(sel.revoked_at), why: sel.revoke_reason ?? '' }) }}</div>
      <form class="okf" data-testid="ops-key-form" @submit.prevent="save">
        <label>{{ t('ad.ops.k.name') }}<input v-model="f.name" maxlength="40" required :disabled="gone" data-testid="ops-key-name" /></label>
        <div class="lab">{{ t('ad.ops.k.perms') }} <span class="muted small">{{ t('ad.ops.f.perms_hint') }}</span>
          <div class="ok-perms" data-testid="ops-key-perms">
            <label v-for="p in perms" :key="p" :data-perm="p"><input v-model="f.perms" type="checkbox" :value="p" :disabled="gone" />
              <span class="mono">{{ p }}</span> <span class="muted small">{{ t('ad.ops.p.' + p) }}</span></label></div></div>
        <div class="lab">{{ t('ad.ops.k.scope') }}
          <div class="row wrap"><div class="tabs">
            <button v-for="s in (['all', 'some', 'city'] as const)" :key="s" type="button" :class="{ on: f.scope === s }" :data-scope="s" :disabled="gone"
              @click="f.scope = s">{{ t('ad.ops.f.scope_' + s) }}</button></div>
            <span v-if="f.scope === 'city'" class="muted small">{{ t('ad.ops.f.scope_city_hint') }}</span></div>
          <div v-if="f.scope === 'some'" class="chips" data-testid="ops-key-accounts">
            <label v-for="a in pickable" :key="a.id" class="chip" :class="{ on: f.account_ids.includes(a.id) }" :data-account="a.handle || a.id">
              <input type="checkbox" :checked="f.account_ids.includes(a.id)" :disabled="gone" @change="toggle(f.account_ids, a.id)" />{{ a.name }}
              <span v-if="a.handle" class="muted">@{{ a.handle }}</span><span v-if="a.state === 'paused' || a.state === 'closed'" class="muted" data-testid="ops-key-account-state">{{ t('ad.ops.a.st.' + a.state) }}</span></label>
            <span v-if="!pickable.length" class="muted small">{{ t('ad.ops.f.no_accounts') }}</span></div>
          <div v-if="f.scope === 'city'" class="chips" data-testid="ops-key-plazas">
            <label v-for="p in plazas" :key="p.id" class="chip" :class="{ on: f.plaza_ids.includes(p.id) }" :data-plaza="p.name">
              <input type="checkbox" :checked="f.plaza_ids.includes(p.id)" @change="toggle(f.plaza_ids, p.id)" />{{ p.name }} <span class="muted">{{ p.country }}</span></label></div></div>
        <label>{{ t('ad.ops.k.ips') }} <span class="muted small">{{ t('ad.ops.f.ips_hint') }}</span>
          <textarea v-model="f.allowed_ips" rows="2" class="mono" required :disabled="gone" placeholder="203.0.113.10" data-testid="ops-key-ips"></textarea></label>
        <div class="lab">{{ t('ad.ops.k.expires') }}
          <div class="row wrap"><div class="tabs">
            <button v-for="d in [30, 60, 90]" :key="d" type="button" :class="{ on: f.days === d }" :data-days="d" :disabled="gone" @click="f.days = d">
              {{ d === 90 ? t('ad.ops.f.days_max') : t('ad.ops.f.days', { n: d }) }}</button></div>
            <span v-if="sel" class="muted small">{{ fmtDate(sel.expires_at) }}<template v-if="!gone"> · {{ t('ad.ops.f.ends_by', { d: fmtDate(sel.ends_by) }) }}</template></span></div></div>
        <label>{{ t('ad.ops.f.note') }}<input v-model="f.note" maxlength="200" :disabled="gone" data-testid="ops-key-note" /></label>
        <div v-if="sel" class="small muted">{{ t('ad.ops.made_by', { who: sel.created_by, at: fmtDateTime(sel.created_at) }) }}
          <template v-if="sel.last_used_at"> · {{ t('ad.ops.last_at', { at: fmtDateTime(sel.last_used_at), ip: sel.last_used_ip }) }}</template>
          <template v-if="sel.old_until"> · {{ t('ad.ops.old_until', { at: fmtDateTime(sel.old_until) }) }}</template></div>
        <div v-if="!gone" class="ok-pw">
          <label>{{ t('ad.ops.f.password') }}<input v-model="f.password" type="password" autocomplete="current-password" data-testid="ops-key-password" /></label>
          <span class="small">🔒 {{ t('ad.ops.f.password_hint') }}</span></div>
        <div v-if="dErr" class="banner bad small" data-testid="ops-key-error">{{ dErr }}</div>
        <div v-if="saved" class="banner ok small" data-testid="ops-key-saved">{{ saved }}</div>
        <div v-if="unscoped && !gone" class="banner warn small" data-testid="ops-key-unscoped">{{ t(f.scope === 'some' ? 'ad.ops.f.none_some' : 'ad.ops.f.none_city') }}</div>
        <div v-if="!gone" class="row"><span class="grow"></span>
          <button type="button" class="btn" :disabled="busy" @click="close">{{ t('ad.ops.cancel') }}</button>
          <button class="btn primary" :disabled="busy || !f.password || unscoped" data-testid="ops-key-save">{{ creating ? t('ad.ops.create') : t('ad.ops.save') }}</button></div>
      </form>
      <div v-if="sel && !gone" class="ok-acts">
        <button class="btn" :disabled="busy || !f.password" data-testid="ops-key-renew" @click="renew">{{ t('ad.ops.renew') }}</button>
        <input v-model="reason" maxlength="200" :placeholder="t('ad.ops.reason_ph')" data-testid="ops-key-reason" />
        <button v-if="sel.state === 'active'" class="btn" :disabled="busy || reason.trim().length < 2" data-testid="ops-key-pause" @click="act('pause')">{{ t('ad.ops.pause') }}</button>
        <button v-else class="btn" :disabled="busy || !f.password" data-testid="ops-key-resume" @click="act('resume')">{{ t('ad.ops.resume') }}</button>
        <button class="btn bad" :disabled="busy || reason.trim().length < 2 || !f.password" data-testid="ops-key-revoke" @click="act('revoke')">{{ t('ad.ops.revoke') }}</button>
      </div>
      <div v-if="sel && !gone" class="ok-hook" data-testid="ops-key-webhook">
        <h3>{{ t('ad.ops.w.title') }}</h3>
        <p class="small muted">{{ t('ad.ops.w.hint') }}</p>
        <p v-if="!f.password" class="small muted" data-testid="ops-hook-pw">🔒 {{ t('ad.ops.w.password') }}</p>
        <div class="row"><input v-model="hook.url" class="grow mono" maxlength="300" placeholder="https://" data-testid="ops-hook-url" />
          <button class="btn" :disabled="busy || !f.password || !hook.url.trim() || hook.url === sel.webhook_url" data-testid="ops-hook-save" @click="saveHook(hook.url.trim(), false)">{{ t('ad.ops.w.save') }}</button>
          <button v-if="sel.webhook_url" class="btn" :disabled="busy || !f.password" data-testid="ops-hook-renew" @click="saveHook(sel.webhook_url, true)">{{ t('ad.ops.w.renew') }}</button>
          <button v-if="sel.webhook_url" class="btn" :disabled="busy || !f.password" data-testid="ops-hook-clear" @click="saveHook('', false)">{{ t('ad.ops.w.clear') }}</button></div>
        <div v-if="sel.webhook_hint && !hookSecret" class="small muted">{{ t('ad.ops.w.hint_secret', { hint: sel.webhook_hint }) }}</div>
        <div v-if="hookSecret" class="banner warn small" data-testid="ops-hook-secret"><b>{{ t('ad.ops.w.secret') }}</b>
          <div class="row"><code class="mono grow">{{ hookSecret }}</code><button class="btn small" @click="copy(hookSecret)">{{ t('ad.ops.copy') }}</button></div></div>
        <div v-if="hookErr" class="banner bad small" data-testid="ops-hook-error">{{ hookErr }}</div>
        <template v-if="sel.webhook_url || callbacks.length">
          <div class="small"><b>{{ t('ad.ops.w.recent') }}</b></div>
          <table class="data small" data-testid="ops-hook-callbacks">
            <tbody>
              <tr v-for="c in callbacks.slice(0, 10)" :key="c.id"><td class="mono">{{ c.type }}</td><td>{{ fmtDateTime(c.created_at) }}</td>
                <td><span class="tag" :class="cbTone(c.status)">{{ t('ad.ops.w.st.' + c.status) }}</span></td>
                <td class="muted">{{ t('ad.ops.w.attempts', { n: c.attempts }) }}<template v-if="c.last_code"> · HTTP {{ c.last_code }}</template>
                  <template v-if="c.last_error"> · {{ c.last_error }}</template></td></tr>
              <tr v-if="!callbacks.length"><td class="muted">{{ t('ad.ops.w.none') }}</td></tr>
            </tbody>
          </table>
        </template>
      </div>
    </div>

    <div class="card flush ok-doc" data-testid="ops-doc">
      <div class="head click" @click="openDoc"><h2>{{ t('ad.ops.doc') }}</h2>
        <span v-if="doc" class="muted small">{{ t('ad.ops.doc_hint', { n: doc.length }) }}</span><span class="grow"></span>
        <span class="muted">{{ docOpen ? '▾' : '▸' }}</span></div>
      <table v-if="docOpen && doc" class="data" data-testid="ops-doc-routes">
        <thead><tr><th>{{ t('ad.ops.doc_route') }}</th><th>{{ t('ad.ops.doc_perm') }}</th><th>{{ t('ad.ops.doc_what') }}</th></tr></thead>
        <tbody><tr v-for="r in doc" :key="r.method + r.path"><td class="mono small"><b>{{ r.method }}</b> {{ r.path }}</td>
          <td class="mono small">{{ r.perm }}</td><td class="small">{{ r.summary }}</td></tr></tbody>
      </table>
    </div>
  </div>
</template>

<style scoped>
.ok-page tr.on td { background: #f5f7fa; }
.ok-page .tag.mono { margin: 0 4px 2px 0; }
.warnc { color: var(--warn, #b26a00); }
.ok-shown { display: grid; gap: 6px; margin-top: 12px; }
.ok-shown code { word-break: break-all; font-size: 14px; }
.ok-form-card { margin-top: 12px; max-width: 760px; }
.ok-form-card .head { display: flex; gap: 8px; align-items: center; }
.okf { display: grid; gap: 12px; }
.okf label, .okf .lab { display: grid; gap: 4px; font-size: 13px; font-weight: 600; }
.okf .row { gap: 8px; align-items: center; }
.ok-perms { display: grid; grid-template-columns: repeat(auto-fill, minmax(280px, 1fr)); gap: 4px 16px; font-weight: 400; }
.ok-perms label { display: flex !important; gap: 6px; align-items: center; font-weight: 400; }
.chips { display: flex; flex-wrap: wrap; gap: 6px; font-weight: 400; }
.chip { display: inline-flex !important; gap: 4px; align-items: center; border: 1px solid var(--line); border-radius: 999px; padding: 3px 10px; cursor: pointer; font-weight: 400; }
.chip.on { border-color: #222; background: #222; color: #fff; }
.chip.on .muted { color: #ccc; }
.chip input { display: none; }
.ok-pw { display: grid; gap: 6px; background: #f3f0fb; border: 1px solid #ddd3f3; border-radius: 8px; padding: 10px 12px; }
.ok-acts { display: flex; gap: 8px; flex-wrap: wrap; margin-top: 14px; border-top: 1px dashed var(--line); padding-top: 12px; }
.ok-acts input { flex: 1 1 200px; }
.ok-hook { display: grid; gap: 8px; margin-top: 14px; border-top: 1px dashed var(--line); padding-top: 12px; }
.ok-hook h3 { margin: 0; font-size: 14px; }
.ok-hook p { margin: 0; }
.ok-hook .row { display: flex; gap: 8px; align-items: center; }
.ok-hook code { word-break: break-all; }
.ok-doc { margin-top: 12px; }
.ok-doc .head { display: flex; gap: 8px; align-items: center; cursor: pointer; }
</style>

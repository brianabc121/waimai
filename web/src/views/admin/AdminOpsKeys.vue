<script setup lang="ts">
// 开放平台 › 运营密钥 (docs/OPS_API_DESIGN.md §5, mockup 02): the keys the
// platform's own scripts call /ops/v1 with. Only a platform administrator
// with two-step sign-in makes one, typing the password again; a key names
// what it may do, which accounts it may write as (all, some, those of some
// cities), where it may be called from and until when (90 days at most). The
// key is shown once; renewing keeps the old one 24 hours.
import './opsAdmin'
import { computed, onMounted, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { get, post, put } from '../../api'
import { t } from '../../i18n'
import type { AdminPlaza } from './community/community'
import type { OpsAccount, OpsKey } from './opsAdmin'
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
  try {
    const [p, a] = await Promise.all([get<{ plazas: AdminPlaza[] }>('/admin/community/plazas'), get<{ accounts: OpsAccount[] }>('/admin/ops/accounts?state=active')])
    plazas.value = p.plazas; accounts.value = a.accounts
  } catch { /* the form still works with "all" */ }
  if (route.query.id) void pick(Number(route.query.id))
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
// the key made or renewed, shown this once
const shown = ref<{ token: string; renewed: boolean } | null>(null)
function fill(k: OpsKey | null) {
  Object.assign(f, k ? { name: k.name, perms: [...k.perms], scope: k.account_ids.length ? 'some' : k.plaza_ids.length ? 'city' : 'all',
    account_ids: [...k.account_ids], plaza_ids: [...k.plaza_ids], allowed_ips: k.allowed_ips.join('\n'), days: 0, note: k.note, password: '' }
    : { name: '', perms: [], scope: 'all', account_ids: [], plaza_ids: [], allowed_ips: '', days: 90, note: '', password: '' })
  dErr.value = ''; saved.value = ''; reason.value = ''
}
async function pick(id: number) {
  creating.value = false; shown.value = null
  try { sel.value = (await get<{ key: OpsKey }>(`/admin/ops/keys/${id}`)).key; fill(sel.value) } catch (e) { error.value = (e as Error).message; return }
  if (route.query.id !== String(id)) void router.replace({ query: { id: String(id) } })
}
function startNew() { sel.value = null; creating.value = true; shown.value = null; fill(null); void router.replace({ query: {} }) }
function close() { sel.value = null; creating.value = false; void router.replace({ query: {} }) }
const body = () => ({
  name: f.name, perms: f.perms, note: f.note, password: f.password,
  account_ids: f.scope === 'some' ? f.account_ids : [], plaza_ids: f.scope === 'city' ? f.plaza_ids : [],
  allowed_ips: f.allowed_ips.split(/[\s,]+/).map(x => x.trim()).filter(Boolean),
  // a change keeps the day it ends unless another length is picked
  expires_at: f.days ? new Date(Date.now() + f.days * 86400000 - 60000).toISOString() : sel.value?.expires_at,
})
async function save() {
  busy.value = true; dErr.value = ''; saved.value = ''
  try {
    if (creating.value) {
      const r = await post<{ key: OpsKey; token: string }>('/admin/ops/keys', body())
      creating.value = false; sel.value = r.key; shown.value = { token: r.token, renewed: false }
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
  if (!sel.value || !confirm(t('ad.ops.renew_q'))) return
  busy.value = true; dErr.value = ''
  try {
    const r = await post<{ key: OpsKey; token: string }>(`/admin/ops/keys/${sel.value.id}/renew`, { password: f.password })
    sel.value = r.key; shown.value = { token: r.token, renewed: true }; f.password = ''; void load()
  } catch (e) { dErr.value = (e as Error).message }
  busy.value = false
}
async function act(action: 'pause' | 'resume' | 'revoke') {
  if (!sel.value) return
  if (action === 'revoke' && !confirm(t('ad.ops.revoke_q', { name: sel.value.name }))) return
  busy.value = true; dErr.value = ''
  try {
    sel.value = (await post<{ key: OpsKey }>(`/admin/ops/keys/${sel.value.id}/${action}`, { reason: reason.value, password: f.password })).key
    reason.value = ''; f.password = ''; void load()
  } catch (e) { dErr.value = (e as Error).message }
  busy.value = false
}
async function copy(v: string) { try { await navigator.clipboard.writeText(v) } catch { /* the text is on the page */ } }
const gone = computed(() => !!sel.value && (sel.value.state === 'revoked' || sel.value.state === 'expired'))
const toggle = (l: number[], id: number) => { const i = l.indexOf(id); if (i < 0) l.push(id); else l.splice(i, 1) }
</script>

<template>
  <div class="adm-page ok-page" data-testid="ops-keys">
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="card flush">
      <div class="head"><h2>{{ t('ad.ops.keys_nav') }} <span class="muted small">{{ t('ad.ops.keys_sub', { n: working, max }) }}</span></h2>
        <button class="btn primary small" :disabled="working >= max" data-testid="ops-key-new" @click="startNew">＋ {{ t('ad.ops.new') }}</button></div>
      <table class="data" data-testid="ops-key-list">
        <thead><tr><th>{{ t('ad.ops.k.name') }}</th><th>{{ t('ad.ops.k.perms') }}</th><th>{{ t('ad.ops.k.scope') }}</th><th>{{ t('ad.ops.k.ips') }}</th>
          <th>{{ t('ad.ops.k.expires') }}</th><th>{{ t('ad.ops.k.last') }}</th><th>{{ t('ad.ops.k.state') }}</th></tr></thead>
        <tbody>
          <tr v-for="k in list" :key="k.id" class="click" :class="{ on: sel?.id === k.id }" :data-key="k.name" @click="pick(k.id)">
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
        <span class="grow"></span><button class="btn small" @click="close">×</button></div>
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
            <label v-for="a in accounts" :key="a.id" class="chip" :class="{ on: f.account_ids.includes(a.id) }" :data-account="a.handle">
              <input type="checkbox" :checked="f.account_ids.includes(a.id)" @change="toggle(f.account_ids, a.id)" />{{ a.name }} <span class="muted">@{{ a.handle }}</span></label>
            <span v-if="!accounts.length" class="muted small">{{ t('ad.ops.f.no_accounts') }}</span></div>
          <div v-if="f.scope === 'city'" class="chips" data-testid="ops-key-plazas">
            <label v-for="p in plazas" :key="p.id" class="chip" :class="{ on: f.plaza_ids.includes(p.id) }" :data-plaza="p.name">
              <input type="checkbox" :checked="f.plaza_ids.includes(p.id)" @change="toggle(f.plaza_ids, p.id)" />{{ p.name }} <span class="muted">{{ p.country }}</span></label></div></div>
        <label>{{ t('ad.ops.k.ips') }} <span class="muted small">{{ t('ad.ops.f.ips_hint') }}</span>
          <textarea v-model="f.allowed_ips" rows="2" class="mono" required :disabled="gone" placeholder="203.0.113.10" data-testid="ops-key-ips"></textarea></label>
        <div class="lab">{{ t('ad.ops.k.expires') }}
          <div class="row wrap"><div class="tabs">
            <button v-for="d in [30, 60, 90]" :key="d" type="button" :class="{ on: f.days === d }" :data-days="d" :disabled="gone" @click="f.days = d">
              {{ d === 90 ? t('ad.ops.f.days_max') : t('ad.ops.f.days', { n: d }) }}</button></div>
            <span v-if="sel" class="muted small">{{ fmtDate(sel.expires_at) }}</span></div></div>
        <label>{{ t('ad.ops.f.note') }}<input v-model="f.note" maxlength="200" :disabled="gone" data-testid="ops-key-note" /></label>
        <div v-if="sel" class="small muted">{{ t('ad.ops.made_by', { who: sel.created_by, at: fmtDateTime(sel.created_at) }) }}
          <template v-if="sel.last_used_at"> · {{ t('ad.ops.last_at', { at: fmtDateTime(sel.last_used_at), ip: sel.last_used_ip }) }}</template>
          <template v-if="sel.old_until"> · {{ t('ad.ops.old_until', { at: fmtDateTime(sel.old_until) }) }}</template></div>
        <div v-if="!gone" class="ok-pw">
          <label>{{ t('ad.ops.f.password') }}<input v-model="f.password" type="password" autocomplete="current-password" data-testid="ops-key-password" /></label>
          <span class="small">🔒 {{ t('ad.ops.f.password_hint') }}</span></div>
        <div v-if="dErr" class="banner bad small" data-testid="ops-key-error">{{ dErr }}</div>
        <div v-if="saved" class="banner ok small" data-testid="ops-key-saved">{{ saved }}</div>
        <div v-if="!gone" class="row"><span class="grow"></span>
          <button type="button" class="btn" @click="close">{{ t('ad.ops.cancel') }}</button>
          <button class="btn primary" :disabled="busy || !f.password" data-testid="ops-key-save">{{ creating ? t('ad.ops.create') : t('ad.ops.save') }}</button></div>
      </form>
      <div v-if="sel && !gone" class="ok-acts">
        <button class="btn" :disabled="busy || !f.password" data-testid="ops-key-renew" @click="renew">{{ t('ad.ops.renew') }}</button>
        <input v-model="reason" maxlength="200" :placeholder="t('ad.ops.reason_ph')" data-testid="ops-key-reason" />
        <button v-if="sel.state === 'active'" class="btn" :disabled="busy || reason.trim().length < 2" data-testid="ops-key-pause" @click="act('pause')">{{ t('ad.ops.pause') }}</button>
        <button v-else class="btn" :disabled="busy" data-testid="ops-key-resume" @click="act('resume')">{{ t('ad.ops.resume') }}</button>
        <button class="btn bad" :disabled="busy || reason.trim().length < 2 || !f.password" data-testid="ops-key-revoke" @click="act('revoke')">{{ t('ad.ops.revoke') }}</button>
      </div>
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
</style>

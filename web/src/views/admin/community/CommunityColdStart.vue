<script setup lang="ts">
// 社区管理 › 冷启动 (docs/OPS_API_DESIGN.md §6, §14, mockup 03): the
// platform's own accounts — the label each carries (everywhere, or on its
// page and card only, YY12) and its words, its name and about, pausing and
// closing one; what was done as them (YY7); and the limits with the
// emergency switch (YY102). The accounts are made by the scripts through
// /ops/v1. The second batch's tabs (overview, batch jobs, posts, sources,
// takedowns), the third's messages and the fourth's directory and news are
// their own files, loaded when opened.
import '../opsAdmin'
import { computed, defineAsyncComponent, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { get, patch, post, put } from '../../../api'
import { t } from '../../../i18n'
import { opsText } from '../../../ops'
import { addPage } from '../../../im/pageMerge'
import OpsBadge from '../../ops/OpsBadge.vue'
import type { AdminPlaza } from './community'
import { opsAccountName, opsRuleRows, type OpsAccount, type OpsAction, type OpsRules, type OpsWatchRow } from '../opsAdmin'
import { fmtDate, fmtDateTime } from '../util'

const OverviewTab = defineAsyncComponent(() => import('./coldstart/OpsOverviewTab.vue'))
const JobsTab = defineAsyncComponent(() => import('./coldstart/OpsJobsTab.vue'))
const PostsTab = defineAsyncComponent(() => import('./coldstart/OpsPostsTab.vue'))
const SourcesTab = defineAsyncComponent(() => import('./coldstart/OpsSourcesTab.vue'))
const TakedownsTab = defineAsyncComponent(() => import('./coldstart/OpsTakedownsTab.vue'))
const ChatsTab = defineAsyncComponent(() => import('./coldstart/OpsChatsTab.vue'))
const DirectoryTab = defineAsyncComponent(() => import('./coldstart/OpsDirectoryTab.vue'))
const NewsTab = defineAsyncComponent(() => import('./coldstart/OpsNewsTab.vue'))

const route = useRoute(), router = useRouter()
const TABS = ['overview', 'accounts', 'jobs', 'posts', 'directory', 'news', 'chats', 'sources', 'takedowns', 'log', 'rules'] as const
type Tab = typeof TABS[number]
const tab = ref<Tab>(TABS.includes(route.query.tab as Tab) ? route.query.tab as Tab : 'overview')
// the accounts and the record are read again each time they are opened
watch(tab, v => {
  void router.replace({ query: { ...route.query, tab: v } })
  if (v === 'accounts') { void loadAccounts(); void loadWeek() } else if (v === 'log') void loadLog()
})
const error = ref(''), note = ref('')
const plazas = ref<AdminPlaza[]>([])

// ---- the accounts ----
const accounts = ref<OpsAccount[]>([]), more = ref(false), rules = ref<OpsRules | null>(null), labelTexts = ref<string[]>([])
// how many the platform has, whatever the list is narrowed to (review bea0966 F29-18)
const total = ref(0)
// 'all': the closed too; the empty state is every account not closed (F29-19)
const af = reactive({ plaza_id: 0, state: 'all', q: '' })
let asked = 0
async function loadAccounts(next = false) {
  const n = ++asked
  try {
    const qs = new URLSearchParams({ state: af.state, q: af.q.trim(), offset: String(next ? accounts.value.length : 0) })
    if (af.plaza_id) qs.set('plaza_id', String(af.plaza_id))
    const r = await get<{ accounts: OpsAccount[]; more: boolean; total: number; rules: OpsRules; label_texts: string[] }>('/admin/ops/accounts?' + qs)
    if (n !== asked) return
    accounts.value = next ? addPage(accounts.value, r.accounts, x => x.id) : r.accounts; total.value = r.total
    more.value = r.more; rules.value = r.rules; labelTexts.value = r.label_texts; error.value = ''
  } catch (e) { if (n === asked) error.value = (e as Error).message }
}
watch(() => [af.plaza_id, af.state], () => { void loadAccounts() })
// each account's week: reported, blocked, what it wrote (YY24)
const week = ref<Record<number, OpsWatchRow>>({})
async function loadWeek() {
  try { week.value = Object.fromEntries((await get<{ accounts: OpsWatchRow[] }>('/admin/ops/watch')).accounts.map(w => [w.account_id, w])) }
  catch { /* the columns stay empty */ }
}
const perMille = (w: OpsWatchRow) => w.views ? (w.blocks * 1000 / w.views).toFixed(1) : '0'
const tone = (s: string) => ({ active: 'ok', paused: 'warn', closed: 'bad' }[s] ?? '')

const sel = ref<OpsAccount | null>(null)
const ef = reactive({ name: '', intro: '', topic: '', note: '', plaza_id: 0, label: 'everywhere' as 'everywhere' | 'profile', text: '', own: '' })
const busy = ref(false), dErr = ref(''), reason = ref('')
function pick(a: OpsAccount) {
  sel.value = a; dErr.value = ''; reason.value = ''
  const preset = !a.label_text || labelTexts.value.includes(a.label_text)
  Object.assign(ef, { name: a.name, intro: a.intro, topic: a.topic, note: a.note, plaza_id: a.plaza_id, label: a.label,
    text: preset ? a.label_text || labelTexts.value[0] : '', own: preset ? '' : a.label_text })
}
function replace(a: OpsAccount) {
  sel.value = a
  const i = accounts.value.findIndex(x => x.id === a.id)
  if (i >= 0) accounts.value[i] = a
}
// a label of one's own is words, not left empty: empty is the platform's usual
// one, and that is picked as such (review bea0966 F29-20)
const ownShort = computed(() => { const n = [...ef.own.trim()].length; return !ef.text && (n < 2 || n > 6) })
async function saveAccount() {
  if (!sel.value || ownShort.value) return
  busy.value = true; dErr.value = ''
  const s = sel.value
  const text = ef.text || ef.own.trim()
  const body: Record<string, unknown> = { label: ef.label, label_text: text }
  if (ef.name.trim() !== s.name) body.name = ef.name.trim()
  if (ef.intro !== s.intro) body.intro = ef.intro
  if (ef.topic !== s.topic) body.topic = ef.topic
  if (ef.note !== s.note) body.note = ef.note
  if (ef.plaza_id !== s.plaza_id) body.plaza_id = ef.plaza_id
  try {
    const a = (await patch<{ account: OpsAccount }>(`/admin/ops/accounts/${s.id}`, body)).account
    replace(a); pick(a); note.value = t('ad.ops.saved')
  } catch (e) { dErr.value = (e as Error).message }
  busy.value = false
}
async function setState(action: 'pause' | 'resume' | 'close') {
  if (!sel.value) return
  if (action === 'close' && !confirm(t('ad.ops.a.close_q', { name: sel.value.name }))) return
  busy.value = true; dErr.value = ''
  try {
    const a = (await post<{ account: OpsAccount }>(`/admin/ops/accounts/${sel.value.id}/${action}`, { reason: reason.value })).account
    replace(a); pick(a); void loadWeek()
    if (action === 'close') void loadAccounts() // one fewer
  } catch (e) { dErr.value = (e as Error).message }
  busy.value = false
}
// the label as it will show, for the preview beside the choice
const preview = computed(() => ({ label: ef.label, text: ef.text || ef.own.trim() }))

// ---- what was done ----
const log = ref<OpsAction[]>([]), logMore = ref(false)
const lf = reactive({ action: '', account_id: 0, account: '' })
let askedLog = 0
async function loadLog(next = false) {
  const n = ++askedLog
  try {
    const qs = new URLSearchParams({ action: lf.action })
    if (lf.account_id) qs.set('account_id', String(lf.account_id))
    if (next && log.value.length) qs.set('before', String(log.value[log.value.length - 1].id))
    const r = await get<{ actions: OpsAction[]; more: boolean }>('/admin/ops/actions?' + qs)
    if (n !== askedLog) return
    log.value = next ? [...log.value, ...r.actions] : r.actions; logMore.value = r.more
  } catch (e) { if (n === askedLog) error.value = (e as Error).message }
}
watch(() => [lf.action, lf.account_id], () => { void loadLog() })
function logOf(a: OpsAccount) { lf.account_id = a.id; lf.account = opsAccountName(a.id, a.name); tab.value = 'log' }
const actText = (a: string) => { const k = 'ad.ops.act.' + a; const s = t(k); return s === k ? a : s }
const objText = (x: OpsAction) => { const k = 'ad.ops.obj.' + x.object_kind; const s = t(k, { id: x.object_id }); return s === k ? `${x.object_kind} #${x.object_id}` : s }
const detailText = (x: OpsAction) => Object.entries(x.detail ?? {}).filter(([, v]) => v !== '' && v != null)
  .map(([k, v]) => `${k}: ${typeof v === 'object' ? JSON.stringify(v) : String(v)}`).join(' · ')

// ---- the limits ----
const rf = reactive<Partial<OpsRules>>({})
const rBusy = ref(false), rErr = ref('')
// the numbers as they were read: only those changed here are sent, so that
// what someone else changed meanwhile stands, the switch above all (YY102)
let read: Partial<OpsRules> = {}
const gotRules = (r: OpsRules) => { read = { ...r }; Object.assign(rf, r); rules.value = r }
async function loadRules() {
  try { gotRules((await get<{ rules: OpsRules }>('/admin/ops/rules')).rules); rErr.value = '' } catch (e) { rErr.value = (e as Error).message }
}
// what was changed here and not saved stays, as 推荐规则's does (review
// 1184f67 F26a-11)
const rulesTyped = () => !!rules.value && Object.entries(rf).some(([k, v]) => v !== read[k as keyof OpsRules])
watch(tab, v => { if (v === 'rules' && !rulesTyped()) void loadRules() })
async function saveRules() {
  rBusy.value = true; rErr.value = ''
  try {
    const changed = Object.fromEntries(Object.entries(rf).filter(([k, v]) => v !== read[k as keyof OpsRules]))
    gotRules((await put<{ rules: OpsRules }>('/admin/ops/rules', changed)).rules); note.value = t('ad.ops.saved')
  } catch (e) { rErr.value = (e as Error).message }
  rBusy.value = false
}
const groups: { g: string; keys: string[] }[] = [
  { g: 'accounts', keys: ['max', 'city_max'] }, { g: 'comments', keys: ['comment_day', 'comment_city_day', 'comment_gap', 'comment_post'] },
  { g: 'follows', keys: ['follow_day', 'follow_max'] },
  { g: 'posts', keys: ['post_day', 'city_post_day', 'cap_from', 'cap_share', 'cap_info'] },
  { g: 'checks', keys: ['check_first', 'check_share', 'check_day'] },
  { g: 'videos', keys: ['video_day', 'video_mins', 'render_mins'] },
  { g: 'chats', keys: ['chat_day', 'chat_key_day', 'chat_all_day', 'chat_first'] },
  { g: 'directory', keys: ['yp_day', 'yp_trial', 'yp_trial_days', 'yp_trial_flags'] },
  { g: 'news', keys: ['news_lead_day', 'news_draft_day'] },
  { g: 'calls', keys: ['read', 'write', 'running', 'daily'] },
]
const rowOf = (k: string) => opsRuleRows.find(r => r.k === k)!

onMounted(async () => {
  void loadAccounts(); void loadLog(); void loadRules(); void loadWeek()
  try { plazas.value = (await get<{ plazas: AdminPlaza[] }>('/admin/community/plazas')).plazas } catch { /* the city filter just stays empty */ }
})
</script>

<template>
  <div class="page ocs" data-testid="cold-start">
    <div class="ocs-head">
      <h2>{{ t('ad.ops.cold_nav') }}</h2>
      <span v-if="rules" class="muted small">{{ t('ad.ops.cold_sub', { n: total, max: rules.max, city: rules.city_max }) }}</span>
      <span class="grow"></span>
      <router-link to="/admin/ops-keys" class="btn small" data-testid="ocs-keys">{{ t('ad.ops.keys_nav') }}</router-link>
    </div>
    <div class="tabs ocs-tabs">
      <button v-for="k in TABS" :key="k" type="button" :class="{ on: tab === k }" :data-testid="'ocs-t-' + k" @click="tab = k">{{ t('ad.ops.tab.' + k) }}</button>
    </div>
    <div v-if="rules?.off" class="banner bad" data-testid="ocs-off">{{ t('ad.ops.off_banner') }}</div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="ocs-note" @click="note = ''">{{ note }}</div>

    <template v-if="tab === 'accounts'">
      <div class="row wrap ocs-filter">
        <select v-model.number="af.plaza_id" data-testid="ocs-city"><option :value="0">{{ t('ad.ops.a.all_cities') }}</option>
          <option v-for="p in plazas" :key="p.id" :value="p.id">{{ p.name }}</option></select>
        <select v-model="af.state" data-testid="ocs-state"><option value="all">{{ t('ad.ops.a.all_states') }}</option>
          <option v-for="s in ['active', 'paused', 'closed']" :key="s" :value="s">{{ t('ad.ops.a.st.' + s) }}</option></select>
        <input v-model="af.q" :placeholder="t('ad.ops.a.q')" data-testid="ocs-q" @keyup.enter="loadAccounts()" />
      </div>
      <div class="ocs-two">
        <div class="card flush">
          <table class="data" data-testid="ocs-accounts">
            <thead><tr><th>{{ t('ad.ops.a.account') }}</th><th>{{ t('ad.ops.a.city') }}</th><th>{{ t('ad.ops.a.topic') }}</th><th>{{ t('ad.ops.a.owner') }}</th>
              <th>{{ t('ad.ops.a.label') }}</th><th class="right">{{ t('ad.ops.a.fans') }}</th><th class="right">{{ t('ad.ops.a.week') }}</th>
              <th class="right">{{ t('ad.ops.a.watch') }}</th><th>{{ t('ad.ops.a.state') }}</th></tr></thead>
            <tbody>
              <tr v-for="a in accounts" :key="a.id" class="click" :class="{ on: sel?.id === a.id }" :data-account="a.handle" @click="pick(a)">
                <td><b>{{ opsAccountName(a.id, a.name) }}</b> <OpsBadge v-if="a.state !== 'closed'" :tag="{ label: a.label, text: a.label_text }" page /><div v-if="a.handle" class="muted small">@{{ a.handle }}</div></td>
                <td class="small">{{ a.plaza_name }}</td>
                <td class="small">{{ a.topic }}</td>
                <td class="small">{{ a.owner }}</td>
                <td><span class="tag" :class="a.label === 'everywhere' ? 'info' : ''" data-testid="ocs-label">{{ t('ad.ops.a.lb.' + a.label) }}</span></td>
                <td class="right num">{{ a.followers }} / {{ a.following }}</td>
                <td class="right num">{{ week[a.id]?.posts ?? 0 }} / {{ week[a.id]?.comments ?? 0 }}</td>
                <td class="right num" data-testid="ocs-account-watch" :title="week[a.id] ? t('ad.ops.a.watch_tip', { r: week[a.id].reporters, b: week[a.id].blocks, v: week[a.id].views, rate: perMille(week[a.id]) }) : ''">
                  {{ week[a.id]?.reporters ?? 0 }} / {{ week[a.id]?.blocks ?? 0 }}</td>
                <td><span class="tag" :class="tone(a.state)" data-testid="ocs-account-state">{{ t('ad.ops.a.st.' + a.state) }}</span>
                  <span v-if="a.watched" class="tag bad" data-testid="ocs-account-watched">{{ t('ad.ops.a.watched') }}</span>
                  <div v-if="a.pause_reason" class="muted small">{{ a.pause_reason }}</div></td>
              </tr>
              <tr v-if="!accounts.length"><td colspan="9" class="muted">{{ t('ad.ops.a.none') }}</td></tr>
            </tbody>
          </table>
          <div v-if="more" class="row center"><button class="btn small" data-testid="ocs-more" @click="loadAccounts(true)">{{ t('ad.ops.a.more') }}</button></div>
        </div>

        <div class="stack">
          <div v-if="sel" class="card" data-testid="ocs-account">
            <div class="head"><h2>{{ opsAccountName(sel.id, sel.name) }} <span v-if="sel.handle" class="muted small">@{{ sel.handle }}</span></h2>
              <span class="tag" :class="tone(sel.state)">{{ t('ad.ops.a.st.' + sel.state) }}</span></div>
            <div v-if="sel.pause_reason" class="banner warn small">{{ t('ad.ops.a.paused_why', { why: sel.pause_reason }) }}</div>
            <div v-if="sel.watched" class="banner bad small" data-testid="ocs-watched-hint">{{ t('ad.ops.a.watched_hint') }}</div>
            <form class="ocf" @submit.prevent="saveAccount">
              <div class="lab">{{ t('ad.ops.a.label') }}
                <div class="row wrap"><div class="tabs">
                  <button v-for="l in (['everywhere', 'profile'] as const)" :key="l" type="button" :class="{ on: ef.label === l }" :data-label="l" :disabled="sel.state === 'closed'"
                    data-testid="ocs-label-pick" @click="ef.label = l">{{ t('ad.ops.a.lb.' + l) }}</button></div>
                  <OpsBadge :tag="preview" page /></div>
                <span class="muted small">{{ t('ad.ops.a.lb_hint.' + ef.label) }}</span></div>
              <div class="lab">{{ t('ad.ops.a.lb_text') }}
                <div class="row wrap">
                  <label v-for="x in labelTexts" :key="x" class="radio"><input v-model="ef.text" type="radio" :value="x" :disabled="sel.state === 'closed'" />{{ opsText(x) }}</label>
                  <label class="radio"><input v-model="ef.text" type="radio" value="" :disabled="sel.state === 'closed'" />{{ t('ad.ops.a.lb_own') }}</label>
                  <input v-if="!ef.text" v-model="ef.own" maxlength="6" class="own" data-testid="ocs-label-own" /></div>
                <span v-if="!ef.text" class="small" :class="ownShort ? 'warnc' : 'muted'" data-testid="ocs-label-own-hint">{{ t('ad.ops.a.lb_own_hint') }}</span></div>
              <label>{{ t('ad.ops.a.name') }}<input v-model="ef.name" maxlength="20" :disabled="sel.state === 'closed'" data-testid="ocs-name" />
                <span class="muted small">{{ t('ad.ops.a.name_hint') }}</span></label>
              <label>{{ t('ad.ops.a.city') }}<select v-model.number="ef.plaza_id" :disabled="sel.state === 'closed'" data-testid="ocs-plaza">
                <option v-for="p in plazas" :key="p.id" :value="p.id">{{ p.name }}</option></select></label>
              <label>{{ t('ad.ops.a.topic') }}<input v-model="ef.topic" maxlength="40" data-testid="ocs-topic" :disabled="sel.state === 'closed'" /></label>
              <label>{{ t('ad.ops.a.intro') }}<textarea v-model="ef.intro" rows="2" maxlength="120" data-testid="ocs-intro" :disabled="sel.state === 'closed'"></textarea></label>
              <label>{{ t('ad.ops.a.note') }}<input v-model="ef.note" maxlength="200" :disabled="sel.state === 'closed'" /></label>
              <dl class="ocs-dl small">
                <dt>{{ t('ad.ops.a.owner') }}</dt><dd>{{ sel.owner }}</dd>
                <template v-if="sel.key_id"><dt>{{ t('ad.ops.a.key') }}</dt><dd><router-link :to="{ path: '/admin/ops-keys', query: { id: sel.key_id } }">#{{ sel.key_id }}</router-link></dd></template>
                <dt>{{ t('ad.ops.a.created') }}</dt><dd>{{ fmtDate(sel.created_at) }}</dd>
                <template v-if="sel.old_name"><dt>{{ t('ad.ops.a.old_name') }}</dt><dd>{{ sel.old_name }}<template v-if="sel.named_at"> · {{ fmtDate(sel.named_at) }}</template></dd></template>
              </dl>
              <div v-if="dErr" class="banner bad small" data-testid="ocs-error">{{ dErr }}</div>
              <div class="row wrap">
                <a v-if="sel.handle" class="btn small" :href="'/u/' + sel.handle" data-testid="ocs-see" target="_blank" rel="noopener">{{ t('ad.ops.a.see') }}</a>
                <button type="button" class="btn small" data-testid="ocs-log-of" @click="logOf(sel)">{{ t('ad.ops.a.log') }}</button>
                <span class="grow"></span>
                <button v-if="sel.state !== 'closed'" class="btn primary" :disabled="busy || ownShort" data-testid="ocs-save">{{ t('ad.ops.save') }}</button></div>
            </form>
            <div v-if="sel.state !== 'closed'" class="ocs-acts">
              <input v-model="reason" maxlength="200" :placeholder="t('ad.ops.a.reason_ph')" data-testid="ocs-reason" />
              <button v-if="sel.state === 'active'" class="btn" :disabled="busy || reason.trim().length < 2" data-testid="ocs-pause" @click="setState('pause')">{{ t('ad.ops.a.pause') }}</button>
              <button v-else class="btn" :disabled="busy" data-testid="ocs-resume" @click="setState('resume')">{{ t('ad.ops.a.resume') }}</button>
              <button class="btn bad" :disabled="busy || reason.trim().length < 2" data-testid="ocs-close" @click="setState('close')">{{ t('ad.ops.a.close') }}</button>
            </div>
          </div>
          <div class="card small">
            <h3>{{ t('ad.ops.a.can') }}</h3>
            <p>✓ {{ t('ad.ops.a.can_yes') }}</p>
            <p>✗ {{ t('ad.ops.a.can_no') }}</p>
          </div>
        </div>
      </div>
    </template>

    <OverviewTab v-else-if="tab === 'overview'" />
    <JobsTab v-else-if="tab === 'jobs'" />
    <PostsTab v-else-if="tab === 'posts'" :plazas="plazas" />
    <SourcesTab v-else-if="tab === 'sources'" />
    <TakedownsTab v-else-if="tab === 'takedowns'" />
    <ChatsTab v-else-if="tab === 'chats'" />
    <DirectoryTab v-else-if="tab === 'directory'" />
    <NewsTab v-else-if="tab === 'news'" />

    <template v-else-if="tab === 'log'">
      <div class="row wrap ocs-filter">
        <div class="tabs">
          <button v-for="a in ['', 'account', 'comment', 'follow', 'post', 'job', 'chat', 'support', 'yp', 'news', 'fx', 'takedown']" :key="a" type="button" :class="{ on: lf.action === a }" :data-action="a" @click="lf.action = a">
            {{ a ? t('ad.ops.act.' + a) : t('ad.ops.l.all') }}</button></div>
        <template v-if="lf.account_id"><span class="tag">{{ t('ad.ops.l.filter_account', { name: lf.account }) }}</span>
          <button class="btn small" @click="lf.account_id = 0; lf.account = ''">{{ t('ad.ops.l.clear') }}</button></template>
      </div>
      <div class="card flush">
        <table class="data small" data-testid="ocs-log">
          <thead><tr><th>{{ t('ad.ops.l.time') }}</th><th>{{ t('ad.ops.l.who') }}</th><th>{{ t('ad.ops.a.account') }}</th><th>{{ t('ad.ops.l.what') }}</th><th>{{ t('ad.ops.l.object') }}</th></tr></thead>
          <tbody>
            <tr v-for="x in log" :key="x.id" :data-action="x.action" :data-account="x.account_id ?? 0">
              <td class="num">{{ fmtDateTime(x.at) }}</td>
              <td>{{ x.admin_name ? t('ad.ops.l.by_admin', { name: x.admin_name }) : x.key_name ? t('ad.ops.l.by_key', { name: x.key_name }) : '—' }}</td>
              <td>{{ x.account || (x.account_id ? t('ad.ops.l.closed', { id: x.account_id }) : '—') }}</td>
              <td><b>{{ actText(x.action) }}</b><div v-if="detailText(x)" class="muted ocs-detail">{{ detailText(x) }}</div></td>
              <td class="mono">{{ objText(x) }}<span v-if="x.ref" class="muted"> · {{ x.ref }}</span></td>
            </tr>
            <tr v-if="!log.length"><td colspan="5" class="muted">{{ t('ad.ops.l.none') }}</td></tr>
          </tbody>
        </table>
        <div v-if="logMore" class="row center"><button class="btn small" data-testid="ocs-log-more" @click="loadLog(true)">{{ t('ad.ops.l.more') }}</button></div>
      </div>
    </template>

    <template v-else>
      <form class="card ocr" data-testid="ocs-rules" @submit.prevent="saveRules">
        <label class="ocr-off" :class="{ on: rf.off }"><input v-model="rf.off" type="checkbox" data-testid="ocs-off-switch" />
          <span><b>{{ t('ad.ops.r.off') }}</b><br /><span class="muted small">{{ t('ad.ops.r.off_hint') }}</span></span></label>
        <div v-for="g in groups" :key="g.g" class="ocr-g">
          <h3>{{ t('ad.ops.r.g_' + g.g) }}</h3>
          <label v-for="k in g.keys" :key="k"><span>{{ t('ad.ops.r.' + k) }}</span>
            <input v-model.number="(rf as Record<string, number>)[k]" type="number" :min="rowOf(k).min" :max="rowOf(k).max" required :data-rule="k" /></label>
        </div>
        <p class="small muted">{{ t('ad.ops.r.foot') }}</p>
        <div v-if="rErr" class="banner bad small" data-testid="ocs-rules-error">{{ rErr }}</div>
        <div class="row"><span class="grow"></span><button class="btn primary" :disabled="rBusy" data-testid="ocs-rules-save">{{ t('ad.ops.save') }}</button></div>
      </form>
    </template>
  </div>
</template>

<style scoped>
/* table.data td says start, which a td.right loses to */
.data td.right { text-align: end; }
.ocs { display: grid; gap: 12px; }
.ocs-tabs { justify-self: start; }
.ocs-head { display: flex; gap: 10px; align-items: baseline; }
.ocs-head h2 { margin: 0; }
.ocs-filter { gap: 8px; align-items: center; }
.ocs-filter input { width: 200px; }
.ocs-filter select { width: 180px; }
.ocs-two { display: grid; grid-template-columns: minmax(0, 1fr) 380px; gap: 12px; align-items: start; }
@media (max-width: 1100px) { .ocs-two { grid-template-columns: 1fr; } }
.ocs tr.on td { background: #f5f7fa; }
.stack { display: grid; gap: 12px; }
.ocf { display: grid; gap: 10px; }
.ocf label, .ocf .lab { display: grid; gap: 4px; font-size: 13px; font-weight: 600; }
.ocf .row { gap: 8px; align-items: center; }
.ocf .radio { display: inline-flex; gap: 4px; align-items: center; font-weight: 400; }
.ocf .own { width: 110px; }
.warnc { color: var(--warn, #b26a00); }
.ocs-dl { display: grid; grid-template-columns: auto 1fr; gap: 4px 12px; margin: 0; }
.ocs-dl dt { color: var(--muted); }
.ocs-dl dd { margin: 0; }
.ocs-acts { display: flex; gap: 8px; flex-wrap: wrap; margin-top: 12px; border-top: 1px dashed var(--line); padding-top: 10px; }
.ocs-acts input { flex: 1 1 160px; }
.ocs-detail { max-width: 420px; overflow-wrap: anywhere; }
.ocr { display: grid; gap: 14px; max-width: 720px; }
.ocr-off { display: flex; gap: 10px; align-items: flex-start; border: 1px solid var(--line); border-radius: 8px; padding: 10px 12px; }
.ocr-off.on { border-color: var(--bad); background: #fdf0ef; }
.ocr-g { display: grid; gap: 6px; }
.ocr-g h3 { margin: 0; font-size: 14px; }
.ocr-g label { display: flex; justify-content: space-between; gap: 12px; align-items: center; font-size: 13px; }
.ocr-g input { width: 120px; }
</style>

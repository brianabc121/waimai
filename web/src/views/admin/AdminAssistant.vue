<script setup lang="ts">
// The platform's message assistant page: the switches and caps, the platform
// FAQ the support assistant answers from, and how well it receives
// (docs/MESSAGE_ASSISTANT_DESIGN.md §9). Opening a request is audited.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { t } from '../../i18n'
import { day } from '../../chat'
import { orderNoText } from '../../orderNo'
import { intentName, type AssistCase, type AssistFAQ, type AssistStats, type AssistTryOut } from '../../assist'
import { adminAssistant, adminAssistCase, adminAssistCases, adminAssistStats, adminAssistTry, adminFAQs, deleteAdminFAQ, saveAdminAssistant, saveAdminFAQ,
  supportIntent, type AdminAssistant, type AdminCase } from './assistAdmin'
import Pager from './Pager.vue'
import LinkText from '../im/LinkText.vue'
import { fmtDateTime } from './util'
import { tokens } from './aiUsage'
import AssistModelsTab from './AssistModelsTab.vue'
import AssistDebugTab from './AssistDebugTab.vue'
import KBLimitsTab from './KBLimitsTab.vue'
import AssistLearningTab from './AssistLearningTab.vue'
import type { AssistModels } from './assistModels'
import '../chat/chatpane.css'

const route = useRoute(), router = useRouter()
type Tab = 'settings' | 'faqs' | 'quality' | 'learning' | 'kb' | 'models' | 'debug'
const TABS: Tab[] = ['settings', 'faqs', 'quality', 'learning', 'kb', 'models', 'debug']
const tab = ref<Tab>(route.query.case ? 'quality' : TABS.includes(route.query.tab as Tab) ? route.query.tab as Tab : 'settings')
// a comparison opened from the token usage page (?tab=debug&run=12) or from an evaluation
const debugRunId = ref(Number(route.query.run) || 0)
function openDebug(id: number) { debugRunId.value = id; tab.value = 'debug' }
// a store's learning (?tab=learning&branch=3) or its tidy-ups (?tab=kb&branch=3), from the usage page
const branchQ = ref(Number(route.query.branch) || 0)
// "use this set" on the debug page: filled into the models tab, saved there
const preset = ref<{ models: AssistModels; label: string; n: number } | null>(null)
function useSet(models: AssistModels, label: string) { preset.value = { models, label, n: (preset.value?.n ?? 0) + 1 }; tab.value = 'models' }
watch(tab, v => { if (route.query.tab && route.query.tab !== v) void router.replace({ query: {} }) })
const error = ref(''), note = ref('')

// ---- settings ----
const view = ref<AdminAssistant | null>(null)
const form = reactive<Record<string, string>>({})
const KEYS = ['ASSISTANT_DAILY_CASES', 'ASSISTANT_DAILY_TOKENS', 'ASSISTANT_MONTHLY_TOKENS', 'ASSISTANT_MAX_TURNS', 'SUPPORT_MEMORY_MAX_PEOPLE']
// learning, memory and the offers' default are switched on the learning tab
const on = reactive({ store: false, support: false })
function fill(v: AdminAssistant) {
  view.value = v
  for (const k of KEYS) form[k] = v.settings[k] ?? ''
  on.store = (v.settings.ASSISTANT_ON || v.defaults.ASSISTANT_ON) === 'true'
  on.support = (v.settings.SUPPORT_ASSISTANT_ON || v.defaults.SUPPORT_ASSISTANT_ON) === 'true'
}
async function loadSettings() { try { fill(await adminAssistant()) } catch (e) { error.value = (e as Error).message } }
async function save() {
  error.value = ''; note.value = ''
  try {
    fill(await saveAdminAssistant({ ...form, ASSISTANT_ON: String(on.store), SUPPORT_ASSISTANT_ON: String(on.support) }))
    note.value = t('aa.saved')
  } catch (e) { error.value = (e as Error).message }
}

// ---- the platform FAQ, and a box to try the support assistant ----
const faqs = ref<AssistFAQ[]>([]), editing = ref<Partial<AssistFAQ> | null>(null)
async function loadFaqs() { try { faqs.value = (await adminFAQs()).faqs ?? [] } catch (e) { error.value = (e as Error).message } }
async function saveFaq() {
  if (!editing.value) return
  error.value = ''
  try {
    const f = await saveAdminFAQ(editing.value)
    const i = faqs.value.findIndex(x => x.id === f.id)
    if (i >= 0) faqs.value[i] = f; else faqs.value.push(f)
    editing.value = null
  } catch (e) { error.value = (e as Error).message }
}
async function removeFaq(id: number) {
  if (!confirm(t('aa.faq_del'))) return
  try { await deleteAdminFAQ(id); faqs.value = faqs.value.filter(f => f.id !== id); editing.value = null } catch (e) { error.value = (e as Error).message }
}
const lines = ref<{ from: 'customer' | 'assistant'; text: string; out?: AssistTryOut }[]>([]), ask = ref(''), trying = ref(false)
async function tryIt(text = ask.value) {
  text = text.trim()
  if (!text || trying.value) return
  lines.value.push({ from: 'customer', text }); ask.value = ''; trying.value = true; error.value = ''
  try {
    const out = await adminAssistTry(lines.value.map(l => ({ from: l.from, text: l.text })))
    lines.value.push({ from: 'assistant', text: out.reply, out })
  } catch (e) { error.value = (e as Error).message }
  trying.value = false
}
const lastOut = computed(() => { const l = lines.value[lines.value.length - 1]; return l?.from === 'assistant' ? l.out : undefined })

// ---- quality ----
const q = reactive({ kind: 'store', days: 30, rating: 'bad', page: 1 })
const stats = ref<AssistStats | null>(null), cases = ref<{ cases: AssistCase[]; total: number } | null>(null)
async function loadQuality() {
  error.value = ''
  try {
    ;[stats.value, cases.value] = await Promise.all([adminAssistStats(q.kind, q.days), adminAssistCases(q.kind, q.rating, q.page)])
  } catch (e) { error.value = (e as Error).message }
}
watch(() => [q.kind, q.days, q.rating], () => { q.page = 1; void loadQuality() })
const pct = (a: number, b: number) => (b ? Math.round(a * 100 / b) + '%' : '—')
const kindName = (c: { kind: string }, k: string) => (c.kind === 'support' ? supportIntent(k) : intentName(k))
const reasons = computed(() => Object.entries(stats.value?.reasons ?? {}).sort((a, b) => b[1] - a[1]))
const reasonTotal = computed(() => reasons.value.reduce((s, [, n]) => s + n, 0))
const usageLink = computed(() => `/admin/ai-usage?feature=${q.kind === 'support' ? 'support_assistant' : 'chat_assistant'}`)

// one request, read-only
const open = ref<AdminCase | null>(null)
async function openCase(id: number) {
  try { open.value = await adminAssistCase(id) } catch (e) { error.value = (e as Error).message }
}
watch(() => route.query.case, v => { if (Number(v)) { tab.value = 'quality'; void openCase(Number(v)) } }, { immediate: true })
function closeCase() { open.value = null; if (route.query.case) void router.replace({ query: {} }) }
const fromName = (s: string) => t('aa.from.' + s)

watch(tab, v => { if (v === 'quality' && !stats.value) void loadQuality(); if (v === 'faqs' && !faqs.value.length) void loadFaqs() }, { immediate: true })
onMounted(loadSettings)
</script>

<template>
  <div class="adm-page adm-ast" data-testid="admin-assistant">
    <p class="muted small" style="margin:0">{{ t('aa.sub') }}</p>
    <div class="row wrap">
      <div class="tabs">
        <button :class="{ on: tab === 'settings' }" data-testid="aa-tab-settings" @click="tab = 'settings'">{{ t('aa.tab.settings') }}</button>
        <button :class="{ on: tab === 'faqs' }" data-testid="aa-tab-faqs" @click="tab = 'faqs'">{{ t('aa.tab.faqs') }}</button>
        <button :class="{ on: tab === 'quality' }" data-testid="aa-tab-quality" @click="tab = 'quality'">{{ t('aa.tab.quality') }}</button>
        <button :class="{ on: tab === 'learning' }" data-testid="aa-tab-learning" @click="tab = 'learning'">{{ t('aa.tab.learning') }}</button>
        <button :class="{ on: tab === 'kb' }" data-testid="aa-tab-kb" @click="tab = 'kb'">{{ t('kb.a.tab') }}</button>
        <button :class="{ on: tab === 'models' }" data-testid="aa-tab-models" @click="tab = 'models'">{{ t('aa.tab.models') }}</button>
        <button :class="{ on: tab === 'debug' }" data-testid="aa-tab-debug" @click="tab = 'debug'">{{ t('aa.tab.debug') }}</button>
      </div>
    </div>
    <div v-if="error" class="banner bad" data-testid="aa-error">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="aa-note">{{ note }}</div>

    <template v-if="tab === 'settings' && view">
      <div v-if="!view.model_service" class="banner warn">{{ t('aa.no_model') }} <router-link to="/admin/ai-usage">{{ t('aa.to_model') }}</router-link></div>
      <div v-else-if="!view.chat_line" class="banner warn" data-testid="aa-no-chat-line">{{ t('aa.no_chat_line') }} <router-link to="/admin/ai-relays">{{ t('aa.to_relays') }}</router-link></div>
      <div class="card aa-set">
        <label class="aa-row"><span><b>{{ t('aa.store_on') }}</b><small>{{ t('aa.store_on_hint') }}</small></span>
          <input v-model="on.store" type="checkbox" class="as-switch" data-testid="aa-store-on" /></label>
        <label class="aa-row"><span><b>{{ t('aa.support_on') }}</b><small>{{ t('aa.support_on_hint') }}</small></span>
          <input v-model="on.support" type="checkbox" class="as-switch" data-testid="aa-support-on" /></label>
        <div class="aa-row"><span><b>{{ t('aa.tab.learning') }}</b><small>{{ t('aa.learning_moved') }}</small></span>
          <button type="button" class="btn small" style="justify-self:end" data-testid="aa-to-learning" @click="tab = 'learning'">{{ t('aa.tab.learning') }}</button></div>
        <label class="aa-row"><span><b>{{ t('aa.support_people') }}</b><small>{{ t('aa.support_people_hint', { v: view.defaults.SUPPORT_MEMORY_MAX_PEOPLE }) }}</small></span>
          <input v-model.trim="form.SUPPORT_MEMORY_MAX_PEOPLE" inputmode="numeric" :placeholder="view.defaults.SUPPORT_MEMORY_MAX_PEOPLE" data-testid="aa-support-people" /></label>
        <div class="aa-row"><span><b>{{ t('aa.model') }}</b><small>{{ t('aa.models_moved') }}</small></span>
          <button type="button" class="btn small" style="justify-self:end" data-testid="aa-to-models" @click="tab = 'models'">{{ t('aa.tab.models') }}</button></div>
        <label class="aa-row"><span><b>{{ t('aa.daily_cases') }}</b><small>{{ t('aa.default', { v: view.defaults.ASSISTANT_DAILY_CASES }) }}</small></span>
          <input v-model.trim="form.ASSISTANT_DAILY_CASES" inputmode="numeric" :placeholder="view.defaults.ASSISTANT_DAILY_CASES" data-testid="aa-daily-cases" /></label>
        <label class="aa-row"><span><b>{{ t('aa.daily_tokens') }}</b><small>{{ t('aa.default', { v: view.defaults.ASSISTANT_DAILY_TOKENS }) }}</small></span>
          <input v-model.trim="form.ASSISTANT_DAILY_TOKENS" inputmode="numeric" :placeholder="view.defaults.ASSISTANT_DAILY_TOKENS" data-testid="aa-daily-tokens" /></label>
        <label class="aa-row"><span><b>{{ t('aa.monthly_tokens') }}</b><small>{{ t('aa.monthly_hint') }}</small></span>
          <input v-model.trim="form.ASSISTANT_MONTHLY_TOKENS" inputmode="numeric" :placeholder="view.defaults.ASSISTANT_MONTHLY_TOKENS" data-testid="aa-monthly-tokens" /></label>
        <label class="aa-row"><span><b>{{ t('aa.max_turns') }}</b><small>{{ t('aa.default', { v: view.defaults.ASSISTANT_MAX_TURNS }) }}</small></span>
          <input v-model.trim="form.ASSISTANT_MAX_TURNS" inputmode="numeric" :placeholder="view.defaults.ASSISTANT_MAX_TURNS" data-testid="aa-max-turns" /></label>
        <div class="row"><button class="btn primary" data-testid="aa-save" @click="save">{{ t('save') }}</button></div>
      </div>
    </template>

    <KBLimitsTab v-else-if="tab === 'kb'" :branch="branchQ" />
    <AssistLearningTab v-else-if="tab === 'learning'" :branch="branchQ" @tab="v => tab = v" @debug="openDebug" />
    <AssistModelsTab v-else-if="tab === 'models'" :preset="preset" @debug="tab = 'debug'" />
    <AssistDebugTab v-else-if="tab === 'debug'" :run="debugRunId" @use="useSet" />

    <div v-else-if="tab === 'faqs'" class="adm-grid2 aa-faqs">
      <div class="card">
        <div class="row between"><span class="small muted">{{ t('aa.faq_hint') }}</span>
          <button v-if="faqs.length < 200" class="btn small" data-testid="aa-faq-add" @click="editing = { question: '', answer: '' }">+ {{ t('aa.faq_add') }}</button></div>
        <form v-if="editing" class="aa-faq-edit" @submit.prevent="saveFaq">
          <input v-model="editing.question" maxlength="200" :placeholder="t('aa.faq_q')" data-testid="aa-faq-q" />
          <textarea v-model="editing.answer" rows="3" maxlength="1000" :placeholder="t('aa.faq_a')" data-testid="aa-faq-a"></textarea>
          <div class="row" style="gap:8px"><button class="btn primary small" :disabled="!editing.question?.trim() || !editing.answer?.trim()" data-testid="aa-faq-save">{{ t('save') }}</button>
            <button type="button" class="btn small" @click="editing = null">{{ t('cancel') }}</button>
            <button v-if="editing.id" type="button" class="btn small bad" @click="removeFaq(editing.id!)">{{ t('delete') }}</button></div>
        </form>
        <p v-if="!faqs.length" class="small muted">{{ t('aa.faq_none') }}</p>
        <div v-for="f in faqs" :key="f.id" class="aa-faq" data-testid="aa-faq"><b>{{ f.question }}</b><span>{{ f.answer }}</span>
          <button class="btn link small" @click="editing = { ...f }">{{ t('edit') }}</button></div>
      </div>
      <div class="card aa-try" data-testid="aa-try">
        <b>{{ t('aa.try') }}</b>
        <div class="aa-try-list">
          <template v-for="(l, i) in lines" :key="i">
            <div v-if="l.from === 'assistant'" class="cp-who">{{ t('sp.title') }} · {{ t('ast.default_name') }}<i>{{ t('ast.ai') }}</i></div>
            <div class="aa-bub" :class="l.from">{{ l.text }}</div>
            <div v-if="l.out?.handed" class="small muted">{{ t('ast.s.try_handed', { r: t('ast.r.' + l.out.handed) }) }}</div>
          </template>
          <div v-if="lastOut?.choices?.length" class="cp-choices"><button v-for="c in lastOut.choices" :key="c.t" type="button" @click="tryIt(c.t)">{{ c.t }}</button></div>
        </div>
        <form class="row" style="gap:8px" @submit.prevent="tryIt()">
          <input v-model="ask" class="grow" maxlength="500" :placeholder="t('aa.try_ph')" :disabled="trying" data-testid="aa-try-input" />
          <button class="btn primary" :disabled="!ask.trim() || trying">{{ t('ch.send') }}</button>
        </form>
      </div>
    </div>

    <template v-else-if="tab === 'quality'">
      <div class="row wrap aa-filters" style="gap:10px">
        <select v-model="q.kind" data-testid="aa-kind"><option value="store">{{ t('aa.k.store') }}</option><option value="support">{{ t('aa.k.support') }}</option></select>
        <select v-model.number="q.days"><option v-for="n in [7, 30, 90]" :key="n" :value="n">{{ t('aa.days', { n }) }}</option></select>
      </div>
      <div v-if="stats" class="adm-grid4 aa-kpis" data-testid="aa-stats">
        <div class="card"><small>{{ t('aa.q.cases') }}</small><b>{{ stats.cases }}</b></div>
        <div class="card"><small>{{ t('aa.q.handed') }}</small><b>{{ pct(stats.handed, stats.cases) }}</b></div>
        <div class="card"><small>{{ t('aa.q.asked') }}</small><b>{{ pct(stats.asked_staff, stats.cases) }}</b></div>
        <div class="card"><small>{{ t('aa.q.answered') }}</small><b>{{ pct(stats.answered, stats.cases) }}</b></div>
        <div class="card"><small>{{ t('aa.q.turns') }}</small><b>{{ stats.avg_turns ? stats.avg_turns.toFixed(1) : '—' }}</b></div>
        <div class="card"><small>{{ t('aa.q.good') }}</small><b>{{ pct(stats.good, stats.rated) }}</b></div>
        <div class="card"><small>{{ t('aa.q.first') }}</small><b>{{ stats.avg_first_reply_ms ? t('aa.ms', { n: (stats.avg_first_reply_ms / 1000).toFixed(1) }) : '—' }}</b></div>
        <div class="card"><small>{{ t('aa.q.tokens') }}</small><b>{{ tokens(stats.tokens ?? 0) }}</b>
          <router-link class="small" :to="usageLink" data-testid="aa-usage">{{ t('aa.q.to_usage') }}</router-link>
          <small v-if="stats.stores_at_cap">{{ t('aa.q.at_cap') }}：{{ stats.stores_at_cap }}</small></div>
      </div>
      <div v-if="stats" class="adm-grid3">
        <div class="card"><h3>{{ t('aa.reasons') }}</h3>
          <div v-for="[r, n] in reasons" :key="r" class="aa-bar"><span>{{ t('ast.r.' + r) }}</span><i :style="{ width: (n * 100 / (reasonTotal || 1)) + '%' }"></i><b>{{ n }}</b></div>
          <p v-if="!reasons.length" class="small muted">{{ t('aa.no_cases') }}</p></div>
        <div class="card"><h3>{{ t('aa.by_day') }}</h3>
          <table class="data"><thead><tr><th>{{ t('aa.day') }}</th><th>{{ t('aa.q.cases') }}</th><th>{{ t('aa.handed_n') }}</th></tr></thead>
            <tbody><tr v-for="d in stats.days ?? []" :key="d.day"><td>{{ d.day }}</td><td>{{ d.cases }}</td><td>{{ d.handed }}</td></tr></tbody></table></div>
        <div class="card"><h3>{{ t('aa.stores') }}</h3>
          <table class="data"><thead><tr><th>{{ t('aa.store') }}</th><th>{{ t('aa.q.cases') }}</th><th>{{ t('aa.bad') }}</th><th>{{ t('aa.tokens') }}</th></tr></thead>
            <tbody><tr v-for="s in stats.stores ?? []" :key="s.branch_id"><td>{{ s.store }}<div class="small muted">{{ s.merchant }}</div></td><td>{{ s.cases }}</td><td>{{ s.bad }}</td><td>{{ tokens(s.tokens) }}</td></tr></tbody></table></div>
      </div>
      <div class="card">
        <div class="row between"><h3>{{ t(q.rating === 'bad' ? 'aa.cases' : 'aa.cases_all') }}</h3>
          <select v-model="q.rating" class="aa-auto" data-testid="aa-rating"><option value="bad">{{ t('aa.cases') }}</option><option value="">{{ t('aa.cases_all') }}</option></select></div>
        <table class="data" data-testid="aa-cases">
          <tbody>
            <tr v-for="c in cases?.cases ?? []" :key="c.id" class="aa-case-row" data-testid="aa-case" @click="openCase(c.id)">
              <td>#{{ c.id }}</td><td>{{ fmtDateTime(c.started_at) }}</td><td>{{ c.store || c.party }}</td>
              <td>{{ c.summary?.title || kindName(c, c.intent || 'other') }}</td>
              <td>{{ c.handoff_reason ? t('ast.r.' + c.handoff_reason) : t('ast.st.' + (c.status === 'answered' ? 'answered' : 'done')) }}</td>
              <td>{{ c.rating ? t(c.rating === 'good' ? 'ast.good' : 'ast.bad') : '' }}</td>
            </tr>
          </tbody>
        </table>
        <p v-if="cases && !cases.cases.length" class="small muted">{{ t('aa.no_cases') }}</p>
        <Pager v-if="cases && cases.total > 20" :total="cases.total" :page="q.page" :size="20" @go="p => { q.page = p; loadQuality() }" />
      </div>
    </template>

    <template v-if="open">
      <div class="adm-mask" @click="closeCase"></div>
      <aside class="adm-drawer" data-testid="aa-case-open">
        <div class="dh row between"><b>{{ t('aa.case', { id: open.id }) }} · {{ open.store || open.party }}</b><button class="btn link" @click="closeCase">×</button></div>
        <div class="db aa-case">
          <p class="small muted">{{ t('aa.case_note') }}</p>
          <router-link v-if="open.kind === 'store' && open.thread_id" :to="{ path: '/admin/chats', query: { id: open.thread_id } }" class="small">{{ t('aa.open_chat') }}</router-link>
          <router-link v-if="open.kind === 'support' && open.party" :to="{ path: '/admin/support', query: { party: open.party } }" class="small">{{ t('aa.open_support') }}</router-link>
          <h4>{{ open.summary?.title || kindName(open, open.intent || 'other') }}</h4>
          <div class="small">{{ kindName(open, open.intent || 'other') }}<template v-if="open.handoff_reason"> · {{ t('ast.reason', { r: t('ast.r.' + open.handoff_reason) }) }}</template>
            <template v-if="open.rating"> · {{ t(open.rating === 'good' ? 'ast.good' : 'ast.bad') }}</template></div>
          <div v-for="f in open.summary?.fields ?? open.fields" :key="f.key" class="small"><span class="muted">{{ f.label || f.key }}：</span>{{ f.value }}<em v-if="!f.verified" class="muted"> · {{ t('ast.inferred') }}</em></div>
          <div class="aa-lines">
            <div v-for="m in open.messages" :key="m.id" class="aa-line" :class="m.sender"><small>{{ fromName(m.sender) }} · {{ day(m.sent_at) }}</small>
              <span v-if="m.kind === 'image'"><a :href="m.body" target="_blank" rel="noopener">[{{ t('ch.kind_image') }}]</a></span>
              <span v-else-if="m.kind === 'quick'">{{ t('ch.q.' + m.body) }}</span>
              <span v-else-if="m.kind === 'voice' || m.kind === 'video'"><a :href="m.body" target="_blank" rel="noopener">{{ t('ch.kind_' + m.kind) }}</a></span>
              <span v-else-if="m.kind === 'order'">{{ t('ch.order_card', { no: m.public_no }) }}
                <router-link v-if="m.order_no" class="mono" :to="{ path: '/admin/orders', query: { no: m.order_no } }">{{ orderNoText(m.order_no) }}</router-link></span>
              <LinkText v-else :text="m.body" orders /></div>
          </div>
        </div>
      </aside>
    </template>
  </div>
</template>

<style>
.adm-ast .aa-set { max-width: 860px; display: grid; gap: 0; }
/* seven tabs: on a phone they scroll sideways instead of widening the page */
.adm-ast > .row { min-width: 0; } .adm-ast .tabs { max-width: 100%; overflow-x: auto; scrollbar-width: none; } .adm-ast .tabs button { flex: none; }
.aa-row { display: grid; grid-template-columns: minmax(0, 1fr) 260px; gap: 16px; align-items: center; padding: 12px 0; border-bottom: 1px solid var(--line); }
.aa-row span { display: grid; gap: 2px; } .aa-row small { color: var(--muted); font-size: 12.5px; }
.aa-row .as-switch { justify-self: end; }
.adm-ast .as-switch { appearance: none; width: 42px; height: 24px; border-radius: 12px; background: #cfd4da; position: relative; cursor: pointer; margin: 0; }
.adm-ast .as-switch::after { content: ''; position: absolute; top: 3px; inset-inline-start: 3px; width: 18px; height: 18px; border-radius: 50%; background: #fff; transition: inset-inline-start .15s; }
.adm-ast .as-switch:checked { background: var(--brand); } .adm-ast .as-switch:checked::after { inset-inline-start: 21px; }
.aa-faqs { align-items: start; }
.aa-faq { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1.5fr) auto; gap: 10px; padding: 8px 0; border-top: 1px solid var(--line); font-size: 14px; }
.aa-faq span { overflow-wrap: anywhere; }
.aa-faq-edit { display: grid; gap: 8px; padding: 10px 0; }
.aa-try { display: grid; gap: 10px; }
.aa-try-list { background: #f3ece1; border-radius: 10px; padding: 10px; display: flex; flex-direction: column; gap: 8px; min-height: 240px; max-height: 420px; overflow-y: auto; }
.aa-bub { max-width: 85%; padding: 8px 12px; border-radius: 12px; background: #fff; white-space: pre-wrap; overflow-wrap: anywhere; font-size: 14px; }
.aa-bub.customer { align-self: flex-end; background: var(--brand); color: #fff; }
.aa-filters { margin-bottom: 12px; } .aa-filters select, .adm-ast select.aa-auto { width: auto; }
.aa-kpis .card { display: grid; gap: 4px; } .aa-kpis small { color: var(--muted); } .aa-kpis b { font-size: 22px; }
.adm-ast h3 { margin: 0 0 8px; font-size: 15px; }
.aa-bar { display: grid; grid-template-columns: 120px minmax(0, 1fr) 40px; gap: 8px; align-items: center; font-size: 13px; padding: 3px 0; }
.aa-bar i { display: block; height: 8px; border-radius: 4px; background: var(--brand); min-width: 2px; } .aa-bar b { text-align: end; }
.aa-case-row { cursor: pointer; } .aa-case-row:hover { background: #fafafa; }
.aa-case { display: grid; gap: 8px; align-content: start; } .aa-case h4 { margin: 6px 0 0; }
.aa-lines { display: grid; gap: 8px; margin-top: 8px; }
.aa-line { display: grid; gap: 2px; background: #f6f7f8; border-radius: 10px; padding: 6px 10px; font-size: 14px; white-space: pre-wrap; overflow-wrap: anywhere; }
.aa-line.assistant { background: #fffaf0; border: 1px dashed #e6c36a; } .aa-line.store, .aa-line.platform { background: #fde8e3; }
.aa-line small { color: var(--muted); }
@media (max-width: 767px) { .aa-row { grid-template-columns: minmax(0, 1fr); } .aa-row .as-switch { justify-self: start; } }
</style>

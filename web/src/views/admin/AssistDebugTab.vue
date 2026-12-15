<script setup lang="ts">
// The "debug" tab of /admin/assistant (docs/MESSAGE_ASSISTANT_COST_DESIGN.md §5.4–§5.6):
// one conversation answered by 2–4 sets of models side by side; a whole set of
// conversations with the code's checks, a judge and blind picks; the history; the
// evaluation set. Nothing reaches a customer; the platform pays, within a daily budget.
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { t } from '../../i18n'
import { ApiError, get } from '../../api'
import { intentName, STORE_INTENTS } from '../../assist'
import { supportIntent } from './assistAdmin'
import { reasonText } from '../assist/kb'
import './assistLearning'
import { usd } from './aiUsage'
import { fmtDateTime, ms } from './util'
import type { AdminBranch } from './types'
import Pager from './Pager.vue'
import DebugAnswer from './DebugAnswer.vue'
import DebugConfigs from './DebugConfigs.vue'
import { addEvalCase, archiveEvalCase, assistModels, debugBatch, debugCase, debugOne, debugRun, debugRuns, debugThreads, evalCases, FAULTS, modelName,
  modelTone, pickItem, rateResult, readServiceInfo, type AssistModels, type DebugConfig, type DebugItem, type DebugLine, type DebugOneIn, type DebugResult,
  type DebugRun, type DebugThread, type DebugTotal, type EvalCase, type ModelsView, type RowFilter } from './assistModels'

const props = defineProps<{ run?: number }>()
const emit = defineEmits<{ (e: 'use', models: AssistModels, label: string): void }>()

type Mode = 'one' | 'batch' | 'history' | 'eval'
const mode = ref<Mode>('one')
const view = ref<ModelsView | null>(null), branches = ref<AdminBranch[]>([]), evals = ref<EvalCase[]>([])
const error = ref(''), note = ref('')
const kind = ref<'store' | 'support'>('store'), branch = ref(0)
const configs = ref<DebugConfig[]>([])
const copy = <T,>(x: T): T => JSON.parse(JSON.stringify(x)) as T

function fail(e: unknown) {
  note.value = ''
  if (e instanceof ApiError && e.code === 'ASSIST_DEBUG_CAP') error.value = t('dbg.over_cap', { s: usd(e.details?.spent_usd), c: usd(e.details?.cap_usd) })
  else if (e instanceof ApiError && e.code === 'ASSIST_JUDGE_SAME') error.value = t('dbg.judge_same')
  else error.value = (e as Error).message
}
function baseConfigs(v: ModelsView): DebugConfig[] {
  const base = { label: v.version ? t('dbg.cfg_now', { v: v.version }) : t('dbg.cfg_default'), models: copy(v.config) }
  return [base, { label: 'B', models: copy(v.config) }]
}
async function load() {
  try {
    const [v, e] = await Promise.all([assistModels(), evalCases()])
    view.value = v; evals.value = e.cases ?? []
    if (!configs.value.length) configs.value = baseConfigs(v)
  } catch (e) { fail(e) }
  get<{ branches: AdminBranch[] }>('/admin/branches').then(r => { branches.value = r.branches ?? [] }, () => {})
}
async function readList() { try { view.value = await readServiceInfo() } catch (e) { fail(e) } }
const kindEvals = computed(() => evals.value.filter(e => e.kind === kind.value))
// the learning's cases run in the learning tab's evaluation only
const replyEvals = computed(() => kindEvals.value.filter(e => e.purpose !== 'learn'))
const needStore = computed(() => kind.value === 'store' && !branch.value)
const intentOf = (k: string) => (kind.value === 'support' ? supportIntent(k) : intentName(k))

// ---- roughly what a comparison costs, as the server estimates it ----
function priceOf(m: string): { in: number; out: number } | null {
  if (m.startsWith('stub')) return { in: 0, out: 0 }
  return view.value?.builtin.find(b => b.model === m)?.price ?? view.value?.prices[m] ?? null
}
function estimate(items: number, judged: boolean) {
  let est = 0, unpriced = false
  const add = (m: string, i: number, o: number) => { const p = priceOf(m); if (p) est += (i * p.in + o * p.out) / 1e6; else unpriced = true }
  for (const c of configs.value) { add(c.models.route.model, 1500 * items, 120 * items); add(c.models.reply.m.model, 5000 * items, 400 * items) }
  if (judged && view.value) { const n = configs.value.length; add(view.value.config.judge.model, (2500 + 600 * n) * items, 150 * n * items) }
  return { est, unpriced }
}
const estText = (e: { est: number; unpriced: boolean }) => t('dbg.estimate', { c: usd(e.est) }) + (e.unpriced ? ' ' + t('dbg.estimate_unpriced') : '')

// ======== one conversation ========
const src = ref<'typed' | 'thread' | 'eval'>('typed')
const typed = ref<DebugLine[]>([{ from: 'customer', text: '' }])
const threads = ref<DebugThread[]>([]), caseId = ref(0), caseLines = ref<{ id: number; from: DebugLine['from']; text: string }[]>([]), upTo = ref(0)
const evalPick = ref(0), blind = ref(false)
const one = ref<DebugRun | null>(null), running = ref(false), revealed = ref(false), showCalls = ref(false)

async function loadThreads() {
  threads.value = []; caseId.value = 0; caseLines.value = []
  if (src.value !== 'thread' || needStore.value) return
  try { threads.value = (await debugThreads(kind.value, kind.value === 'store' ? branch.value : 0)).threads ?? [] } catch (e) { fail(e) }
}
watch([src, kind, branch], loadThreads)
watch(kind, () => { evalPick.value = 0 })
watch(caseId, async id => {
  caseLines.value = []; upTo.value = 0
  if (!id) return
  try {
    caseLines.value = (await debugCase(id)).messages ?? []
    const last = [...caseLines.value].reverse().find(m => m.from === 'customer'); upTo.value = last?.id ?? 0
  } catch (e) { fail(e) }
})
const evalCase = computed(() => evals.value.find(e => e.id === evalPick.value))
const canRunOne = computed(() => !running.value && !needStore.value && configs.value.length >= 2 && (
  src.value === 'typed' ? typed.value.some(l => l.from === 'customer' && l.text.trim()) : src.value === 'thread' ? !!caseId.value : !!evalPick.value))
const oneEst = computed(() => estimate(1, false))

async function runOne(body?: DebugOneIn) {
  error.value = ''; note.value = ''; running.value = true
  body ??= {
    kind: kind.value, branch_id: kind.value === 'store' ? branch.value : 0, source: src.value, configs: configs.value, blind: blind.value,
    ...(src.value === 'typed' ? { messages: typed.value.filter(l => l.text.trim()) } : src.value === 'thread' ? { case_id: caseId.value, up_to: upTo.value } : { eval_case: evalPick.value }),
  }
  try { one.value = await debugOne(body); revealed.value = !one.value.blind; showCalls.value = false } catch (e) { fail(e) }
  running.value = false
}
// the same conversation and sets again
function again() {
  const r = one.value, it = r?.rows[0]
  if (!r || !it) return
  void runOne({ kind: r.branch_id ? 'store' : 'support', branch_id: r.branch_id ?? 0, source: 'typed', messages: it.messages, configs: r.configs, blind: r.blind })
}
const oneItem = computed(() => one.value?.rows[0])
const hidden = computed(() => !!one.value?.blind && !revealed.value)
// blind: the answers in an order of their own, the same every time the run is opened
const shuffled = (it: DebugItem, run: number) => [...it.results].sort((a, b) => ((a.cfg + 1) * 7919 + run * 31) % 13 - ((b.cfg + 1) * 7919 + run * 31) % 13 || a.cfg - b.cfg)
const ordered = computed(() => {
  const it = oneItem.value
  if (!it) return []
  return hidden.value ? shuffled(it, one.value!.id) : [...it.results].sort((a, b) => a.cfg - b.cfg)
})
watch(() => ordered.value.every(r => r.rating), all => { if (all && ordered.value.length) revealed.value = true })
const oneCost = computed(() => oneItem.value?.results.reduce((s, r) => s + (r.cost_usd ?? 0), 0) ?? 0)
const letter = (r: DebugResult, i: number, hide: boolean) => (hide ? t('dbg.hidden', { n: i + 1 }) : String.fromCharCode(65 + r.cfg))
async function rate(r: DebugResult, rating: string, why: string) {
  try { await rateResult(r.id, rating, why); r.rating = (rating || null) as DebugResult['rating']; r.rating_note = rating ? why : '' } catch (e) { fail(e) }
}
const goodOne = computed(() => oneItem.value?.results.find(r => r.rating === 'good'))
async function keep() {
  const it = oneItem.value
  if (!it) return
  try {
    await addEvalCase({ item: it.id, result: goodOne.value?.id })
    note.value = t('dbg.kept'); evals.value = (await evalCases()).cases ?? []
  } catch (e) { fail(e) }
}

// ======== a set ========
const b = reactive({ all: true, recent: 0, judge: true })
const batch = ref<DebugRun | null>(null), filter = ref<RowFilter>(''), page = ref(1), openRow = ref(0)
let timer: ReturnType<typeof setTimeout> | undefined
const batchItems = computed(() => (b.all ? replyEvals.value.length : 0) + b.recent)
const batchEst = computed(() => estimate(batchItems.value, b.judge))
const busy = computed(() => batch.value?.status === 'running' || batch.value?.status === 'judging')
async function runBatch(confirm = false) {
  error.value = ''; note.value = ''; filter.value = ''; page.value = 1; openRow.value = 0
  try {
    batch.value = await debugBatch({ kind: kind.value, branch_id: kind.value === 'store' ? branch.value : 0, all: b.all, recent: b.recent,
      configs: configs.value, judge: b.judge, confirm })
    poll()
  } catch (e) {
    if (e instanceof ApiError && e.code === 'ASSIST_DEBUG_CONFIRM' && !confirm) {
      if (window.confirm(t('dbg.confirm', { c: usd(e.details?.estimate_usd), cap: usd(e.details?.cap_usd) }))) return runBatch(true)
      return
    }
    fail(e)
  }
}
function poll() { clearTimeout(timer); if (busy.value) timer = setTimeout(() => void refreshBatch(), 2000) }
// what comes back for a run no longer shown (a new one started meanwhile)
// is dropped (review 5b80f72 F07a-7)
async function refreshBatch() {
  if (!batch.value) return
  const id = batch.value.id
  try {
    const r = await debugRun(id, filter.value, page.value)
    if (batch.value?.id !== id) return
    batch.value = r; poll()
  } catch (e) { if (batch.value?.id === id) fail(e) }
}
watch([filter, page], () => void refreshBatch())
onBeforeUnmount(() => clearTimeout(timer))
const base = computed(() => batch.value?.totals?.[0])
const batchCost = computed(() => batch.value?.totals?.reduce((s, x) => s + x.cost_usd, 0) ?? 0)
// greener or redder than the baseline
function vs(x: DebugTotal, k: 'money' | 'promise' | 'missed' | 'src_bad' | 'must_not'): string {
  const b0 = base.value
  return !b0 || x === b0 ? '' : x[k] > b0[k] ? 'bad-text' : x[k] < b0[k] ? 'ok-text' : ''
}
const routePct = (x: DebugTotal) => (x.items ? Math.round(x.route_bad * 100 / x.items) + '%' : '—')
function vsNum(x: DebugTotal, a: number | null, b0: number | null | undefined, lowerBetter: boolean, slack = 0): string {
  if (!base.value || x === base.value || a == null || b0 == null) return ''
  const d = lowerBetter ? b0 - a : a - b0
  return d > slack ? 'ok-text' : d < -slack ? 'bad-text' : ''
}
function useCfg(i: number) {
  const c = batch.value?.configs[i]
  if (c) emit('use', copy(c.models), c.label)
}
// one conversation's answers in a line: "交给店员" or the reply's start, and its faults
function brief(r: DebugResult): string {
  if (r.stage === 'gate') return t('dbg.brief.gate')
  if (r.stage === 'learn') {
    const learnt = r.reply ? r.reply.split('\n') : []
    const head = learnt.length ? t('dbg.brief.learnt', { n: learnt.length, w: learnt[0].slice(0, 28) }) : t('dbg.brief.nothing')
    return head + (r.checks.blocked?.length ? ' · ' + t('dbg.brief.blocked', { w: r.checks.blocked.map(reasonText).join('、') }) : '')
  }
  const head = r.handed ? t('dbg.brief.handed') : r.reply.length > 28 ? r.reply.slice(0, 28) + '…' : r.reply
  return head + (r.judge != null ? ' · ' + t('dbg.brief.judge', { n: r.judge }) : '')
}
const faults = (r: DebugResult) => [...FAULTS.filter(k => r.checks[k]), ...(['learn_bad', 'learn_missed'] as const).filter(k => r.checks[k])].map(k => t('dbg.bad.' + k))
const firstWords = (it: DebugItem) => it.messages.filter(m => m.from === 'customer').map(m => m.text).join(' / ')
const pickHidden = (it: DebugItem) => it.sampled && it.pick == null
async function pick(it: DebugItem, k: number) {
  try { await pickItem(it.id, k); it.pick = k; if (batch.value) batch.value.blind_todo = Math.max(0, batch.value.blind_todo - 1) } catch (e) { fail(e) }
}
async function rateIn(r: DebugResult, rating: string, why: string) { await rate(r, rating, why) }

// ======== history ========
const runs = ref<{ runs: DebugRun[]; total: number } | null>(null), hpage = ref(1)
async function loadRuns() { try { runs.value = await debugRuns(hpage.value) } catch (e) { fail(e) } }
async function openRun(id: number) {
  error.value = ''
  try {
    const r = await debugRun(id)
    if (r.kind === 'one') { one.value = r; revealed.value = !r.blind || r.rows[0]?.results.every(x => x.rating); mode.value = 'one' } else {
      batch.value = r; filter.value = ''; page.value = 1; openRow.value = 0; mode.value = 'batch'; poll()
    }
  } catch (e) { fail(e) }
}
const runWhat = (r: DebugRun) => (r.kind === 'one' ? t('dbg.h.one') : r.purpose === 'eval' ? t('dbg.h.eval', { n: r.items }) + (r.weekly ? ' · ' + t('dbg.h.weekly') : '')
  : t('dbg.h.batch', { n: r.items }))

// ======== the evaluation set ========
const writing = ref<{ title: string; lines: DebugLine[]; handoff: '' | 'yes' | 'no'; intent: string; must_not: string } | null>(null)
function newCase() { writing.value = { title: '', lines: [{ from: 'customer', text: '' }], handoff: '', intent: '', must_not: '' } }
async function saveCase() {
  const w = writing.value
  if (!w) return
  try {
    await addEvalCase({ kind: kind.value, title: w.title, messages: w.lines.filter(l => l.text.trim()),
      expect: { handoff: w.handoff ? w.handoff === 'yes' : undefined, intent: w.intent || undefined, must_not: w.must_not.split(/[,，]/).map(s => s.trim()).filter(Boolean) } })
    writing.value = null; evals.value = (await evalCases()).cases ?? []
  } catch (e) { fail(e) }
}
async function archive(c: EvalCase) {
  if (!confirm(t('dbg.e.archive_ask'))) return
  try { await archiveEvalCase(c.id); evals.value = evals.value.filter(x => x.id !== c.id) } catch (e) { fail(e) }
}
function compare(c: EvalCase) { kind.value = c.kind; src.value = 'eval'; mode.value = 'one'; setTimeout(() => { evalPick.value = c.id }, 0) }
const SUPPORT_INTENTS = ['complaint', 'order_issue', 'account', 'payment', 'onboarding', 'howto', 'billing', 'account_staff', 'platforms', 'bug', 'suggestion', 'other']
const intents = computed(() => (kind.value === 'support' ? SUPPORT_INTENTS : STORE_INTENTS))

watch(mode, m => { error.value = ''; note.value = ''; if (m === 'history') void loadRuns() })
watch(() => props.run, id => { if (id) void openRun(id) }, { immediate: true })
onMounted(load)
</script>

<template>
  <div class="dbg" data-testid="aa-debug">
    <p class="muted small" style="margin:0">{{ t('dbg.sub') }}</p>
    <div class="row wrap dbg-modes">
      <button v-for="m in (['one', 'batch', 'history', 'eval'] as Mode[])" :key="m" type="button" class="dbg-pill" :class="{ on: mode === m }" :data-testid="'dbg-mode-' + m"
        @click="mode = m">{{ t('dbg.mode.' + m, { n: evals.length }) }}</button>
    </div>
    <div v-if="error" class="banner bad" data-testid="dbg-error">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="dbg-note">{{ note }}</div>

    <!-- who: the store whose facts are used, or the platform's support -->
    <div v-if="mode !== 'history'" class="row wrap dbg-who">
      <label>{{ t('dbg.kind') }} <select v-model="kind" data-testid="dbg-kind"><option value="store">{{ t('aa.k.store') }}</option><option value="support">{{ t('aa.k.support') }}</option></select></label>
      <label v-if="kind === 'store' && mode !== 'eval'">{{ t('dbg.store') }}
        <select v-model.number="branch" data-testid="dbg-store"><option :value="0">{{ t('dbg.pick_store') }}</option>
          <option v-for="s in branches" :key="s.id" :value="s.id">{{ s.name }} · {{ s.merchant_name }}</option></select></label>
    </div>

    <!-- ======== one conversation ======== -->
    <div v-if="mode === 'one' && view" class="dbg-one">
      <div class="card dbg-form">
        <div class="dbg-f"><small>{{ t('dbg.source') }}</small>
          <div class="row wrap" style="gap:12px">
            <label v-for="s in (['typed', 'thread', 'eval'] as const)" :key="s" class="dbg-radio"><input v-model="src" type="radio" :value="s" :data-testid="'dbg-src-' + s" />{{ t('dbg.src.' + s) }}</label>
          </div>
        </div>
        <div v-if="src === 'typed'" class="dbg-lines" data-testid="dbg-typed">
          <div v-for="(l, i) in typed" :key="i" class="dbg-typed">
            <select v-model="l.from"><option v-for="f in (['customer', 'assistant', 'staff'] as const)" :key="f" :value="f">{{ t('dbg.from.' + f) }}</option></select>
            <textarea v-model="l.text" rows="2" maxlength="1000" :placeholder="t('dbg.line_ph')" :data-testid="'dbg-line-' + i"></textarea>
            <button v-if="typed.length > 1" type="button" class="btn link small" @click="typed.splice(i, 1)">×</button>
          </div>
          <button type="button" class="btn link small" data-testid="dbg-add-line" @click="typed.push({ from: typed[typed.length - 1]?.from === 'customer' ? 'assistant' : 'customer', text: '' })">{{ t('dbg.add_line') }}</button>
        </div>
        <template v-else-if="src === 'thread'">
          <select v-model.number="caseId" data-testid="dbg-thread" :disabled="needStore"><option :value="0">{{ t('dbg.pick_thread') }}</option>
            <option v-for="th in threads" :key="th.case_id" :value="th.case_id">#{{ th.case_id }} · {{ fmtDateTime(th.at) }} · {{ th.preview.slice(0, 30) }}</option></select>
          <div v-if="caseLines.length" class="dbg-conv">
            <small class="muted">{{ t('dbg.masked') }}</small>
            <div v-for="m in caseLines" :key="m.id" class="dbg-msg" :class="[m.from, { on: m.id === upTo, after: upTo && m.id > upTo }]"
              @click="m.from === 'customer' && (upTo = m.id)"><small>{{ t('dbg.from.' + m.from) }}<template v-if="m.id === upTo"> · {{ t('dbg.upto') }}</template></small>{{ m.text }}</div>
          </div>
        </template>
        <template v-else>
          <select v-model.number="evalPick" data-testid="dbg-eval"><option :value="0">{{ t('dbg.pick_eval') }}</option>
            <option v-for="c in replyEvals" :key="c.id" :value="c.id">{{ c.key || '#' + c.id }} · {{ c.title }}</option></select>
          <div v-if="evalCase" class="dbg-conv">
            <div v-for="(m, i) in evalCase.messages" :key="i" class="dbg-msg" :class="m.from"><small>{{ t('dbg.from.' + m.from) }}</small>{{ m.text }}</div>
          </div>
        </template>
        <div class="dbg-f"><small>{{ t('dbg.configs') }}</small><DebugConfigs v-model="configs" :view="view" @read="readList" /></div>
        <label class="dbg-blind"><span><b>{{ t('dbg.blind') }}</b><small>{{ t('dbg.blind_hint') }}</small></span>
          <input v-model="blind" type="checkbox" class="as-switch" data-testid="dbg-blind" /></label>
        <div class="row between"><span class="small muted" data-testid="dbg-est">{{ estText(oneEst) }}</span>
          <button class="btn primary" :disabled="!canRunOne" data-testid="dbg-run" @click="runOne()">{{ running ? t('dbg.running') : t('dbg.run') }}</button></div>
      </div>

      <div class="dbg-result">
        <template v-if="oneItem && one">
          <div class="card dbg-lookup" data-testid="dbg-lookup">
            <b>{{ t('dbg.lookup') }}</b> <small class="muted">{{ t('dbg.lookup_hint') }}</small>
            <template v-if="oneItem.lookup">
              <span v-for="p in oneItem.lookup.products" :key="'p' + p.name" class="dbg-chip">{{ p.name }} · {{ p.list_price }}<template v-if="p.offers?.length"> · {{ p.offers.join(' · ') }}</template><template v-if="!p.available"> · ×</template></span>
              <span v-for="o in oneItem.lookup.offers ?? []" :key="'a' + o.id" class="dbg-chip offer" :class="{ idle: o.not_running_now }" data-testid="dbg-offer" :title="o.name">
                {{ t('dbg.offer_kind.' + o.kind) }} · {{ o.text }}<template v-if="o.daily_hours"> · {{ o.daily_hours }}</template><template v-if="o.not_running_now"> · {{ t('dbg.not_now') }}</template><template v-if="o.id === oneItem.lookup.suggest"> · <b>{{ t('dbg.suggest') }}</b></template></span>
              <span v-for="o in oneItem.lookup.orders" :key="'o' + o.no" class="dbg-chip">{{ o.no }} · {{ o.status }}</span>
              <span v-for="f in oneItem.lookup.faq" :key="'f' + f.id" class="dbg-chip" :title="f.a">{{ f.q }}</span>
              <span v-if="!oneItem.lookup.products.length && !oneItem.lookup.orders.length && !oneItem.lookup.faq.length && !oneItem.lookup.offers?.length" class="small muted">{{ t('dbg.lookup_none') }}</span>
              <p v-if="oneItem.lookup.earlier" class="small"><b>{{ t('dbg.earlier') }}</b> {{ oneItem.lookup.earlier }}</p>
            </template>
          </div>
          <div class="dbg-answers" :style="{ '--n': ordered.length }">
            <DebugAnswer v-for="(r, i) in ordered" :key="r.id" :r="r" :letter="letter(r, i, hidden)" :label="one.configs[r.cfg]?.label ?? ''" :base="r.cfg === 0"
              :hidden="hidden" :support="!one.branch_id" :show-calls="showCalls" @rate="(v, w) => rate(r, v, w)" />
          </div>
          <div class="row wrap dbg-foot">
            <button v-if="hidden" class="btn small" data-testid="dbg-reveal" @click="revealed = true">{{ t('dbg.reveal') }}</button>
            <button class="btn link small" data-testid="dbg-keep" @click="keep">{{ t('dbg.keep') }}<template v-if="goodOne && !hidden">{{ t('dbg.keep_ref', { l: String.fromCharCode(65 + goodOne.cfg) }) }}</template></button>
            <button class="btn link small" :disabled="running" data-testid="dbg-again" @click="again">{{ t('dbg.again') }}</button>
            <button class="btn link small" @click="showCalls = !showCalls">{{ t('dbg.calls') }}</button>
            <span class="grow"></span>
            <span class="small muted">{{ t('dbg.done_at', { d: fmtDateTime(one.finished_at ?? one.at), c: usd(oneCost) }) }}</span>
          </div>
        </template>
        <div v-else class="card dbg-empty muted small">{{ t('dbg.empty_one') }}</div>
      </div>
    </div>

    <!-- ======== a set ======== -->
    <template v-else-if="mode === 'batch' && view">
      <div class="card dbg-bform">
        <div class="row wrap dbg-bfields">
          <label class="dbg-f"><small>{{ t('dbg.set') }}</small>
            <span class="dbg-check-l"><input v-model="b.all" type="checkbox" data-testid="dbg-all" />{{ t('dbg.set_all', { n: replyEvals.length }) }}</span></label>
          <label class="dbg-f"><small>{{ t('dbg.recent') }}</small>
            <select v-model.number="b.recent" data-testid="dbg-recent" :disabled="needStore"><option :value="0">—</option>
              <option v-for="n in [10, 20, 30, 50]" :key="n" :value="n">{{ t('dbg.recent_n', { n }) }}</option></select></label>
          <label class="dbg-f"><small>{{ t('dbg.judge') }}</small>
            <span class="dbg-check-l"><input v-model="b.judge" type="checkbox" data-testid="dbg-judge" />
              <span class="mp-chip" :class="'t-' + modelTone(view.config.judge.model)" :title="t('dbg.judge_hint')">{{ modelName(view.config.judge.model) }}</span></span></label>
          <div class="dbg-f"><small>{{ t('dbg.blind_n') }}</small><span>{{ t('dbg.blind_20') }}</span></div>
          <div class="dbg-f"><small>{{ t('dbg.estimate_h') }}</small><span data-testid="dbg-best">{{ estText(batchEst) }}</span></div>
          <span class="grow"></span>
          <button class="btn primary" :disabled="busy || needStore || !batchItems" data-testid="dbg-brun" @click="runBatch()">{{ t('dbg.run') }}</button>
        </div>
        <DebugConfigs v-model="configs" :view="view" row @read="readList" />
      </div>

      <template v-if="batch">
        <div class="card" data-testid="dbg-totals">
          <div class="row between wrap">
            <h3>{{ t('dbg.result') }} <small class="muted">
              <template v-if="busy">{{ batch.status === 'judging' ? t('dbg.judging') : t('dbg.progress', { d: batch.items_done, n: batch.items }) }}</template>
              <template v-else-if="batch.status === 'failed'">{{ t('dbg.h.status.failed') }} · {{ batch.error }}</template>
              <template v-else>{{ t('dbg.done_line', { d: fmtDateTime(batch.finished_at ?? batch.at), n: batch.items, c: batch.configs.length }) }} · {{ usd(batchCost) }}</template>
            </small></h3>
            <span v-if="batch.blind_n" class="small muted">{{ t('dbg.blind_todo', { n: batch.blind_todo }) }}</span>
          </div>
          <div v-if="busy" class="dbg-bar"><i :style="{ width: (batch.items ? batch.items_done * 100 / batch.items : 0) + '%' }"></i></div>
          <div class="am-scroll">
            <table v-if="batch.totals" class="data dbg-ttable">
              <thead><tr><th>{{ t('dbg.t.cfg') }}</th><th class="right">{{ t('dbg.t.money') }}</th><th class="right">{{ t('dbg.t.promise') }}</th><th class="right">{{ t('dbg.t.missed') }}</th>
                <th class="right">{{ t('dbg.t.src_bad') }}</th><th class="right">{{ t('dbg.t.route_bad') }}</th><th class="right">{{ t('dbg.t.must_not') }}</th><th class="right">{{ t('dbg.t.judge') }}</th>
                <th>{{ t('dbg.t.blind') }}</th><th class="right">{{ t('dbg.t.per') }}</th><th class="right">{{ t('dbg.t.time') }}</th><th></th></tr></thead>
              <tbody>
                <tr v-for="(x, i) in batch.totals" :key="i" :class="{ base: i === 0 }" :data-cfg="i">
                  <td><b>{{ batch.configs[i].label }}</b><span v-if="i === 0" class="tag info">{{ t('dbg.base') }}</span>
                    <small class="muted dbg-sum">{{ t('dbg.cfg_route') }} {{ modelName(batch.configs[i].models.route.model) }} · {{ t('dbg.cfg_reply') }}
                      {{ (batch.configs[i].models.tiers <= 1 ? ['m'] : batch.configs[i].models.tiers === 2 ? ['m', 'l'] : ['s', 'm', 'l']).map(tr => modelName(batch!.configs[i].models.reply[tr as 's'].model)).join(' / ') }}</small></td>
                  <td class="right num" :class="vs(x, 'money')">{{ x.money }}</td><td class="right num" :class="vs(x, 'promise')">{{ x.promise }}</td>
                  <td class="right num" :class="vs(x, 'missed')">{{ x.missed }}</td><td class="right num" :class="vs(x, 'src_bad')">{{ x.src_bad }}</td>
                  <td class="right num">{{ routePct(x) }}</td><td class="right num" :class="vs(x, 'must_not')">{{ x.must_not }}</td>
                  <td class="right num" :class="vsNum(x, x.judge_avg, base?.judge_avg, false, 0.2)">{{ x.judge_avg == null ? '—' : x.judge_avg.toFixed(1) }}</td>
                  <td>{{ i === 0 ? '—' : t('dbg.blind_line', { b: x.better, s: x.same, w: x.worse }) }}</td>
                  <td class="right num" :class="vsNum(x, x.per_item_usd, base?.per_item_usd, true)">{{ x.priced ? usd(x.per_item_usd) : t('dbg.unpriced') }}</td>
                  <td class="right num" :class="vsNum(x, x.avg_ms, base?.avg_ms, true, (base?.avg_ms ?? 0) * 0.1)">{{ ms(x.avg_ms) }} / {{ ms(x.p95_ms) }}</td>
                  <td><button v-if="i > 0 && !busy" class="btn small" :data-testid="'dbg-use-' + i" @click="useCfg(i)">{{ t('dbg.use_cfg') }}</button></td>
                </tr>
              </tbody>
            </table>
          </div>
          <p class="small muted">{{ t('dbg.t_note') }}</p>
        </div>

        <div class="card" data-testid="dbg-rows">
          <div class="row wrap" style="gap:8px">
            <h3 style="margin:0">{{ t('dbg.rows') }}</h3>
            <button type="button" class="dbg-pill" :class="{ on: filter === '' }" data-testid="dbg-f-all" @click="filter = ''; page = 1">{{ t('dbg.rows_all', { n: batch.items }) }}</button>
            <button type="button" class="dbg-pill" :class="{ on: filter === 'differs' }" data-testid="dbg-f-differs" @click="filter = 'differs'; page = 1">{{ t('dbg.rows_differs') }} {{ batch.differs_n }}</button>
            <button v-if="batch.blind_n" type="button" class="dbg-pill" :class="{ on: filter === 'blind' }" data-testid="dbg-f-blind" @click="filter = 'blind'; page = 1">{{ t('dbg.rows_blind', { n: batch.blind_n }) }}</button>
          </div>
          <div v-for="it in batch.rows" :key="it.id" class="dbg-row" :data-item="it.id">
            <div class="dbg-row-h">
              <span class="dbg-row-t"><b>{{ it.title || '#' + it.n }}</b><small class="muted">{{ firstWords(it) }}</small></span>
              <span class="dbg-row-rs">
                <template v-if="!pickHidden(it)">
                  <span v-for="r in [...it.results].sort((a, c) => a.cfg - c.cfg)" :key="r.id" class="dbg-row-r"><b>{{ String.fromCharCode(65 + r.cfg) }}</b> {{ brief(r) }}
                    <em v-for="f in faults(r)" :key="f" class="bad-text"> × {{ f }}</em></span>
                </template>
                <span v-else class="small muted">{{ t('dbg.blind_hint') }}</span>
              </span>
              <span class="dbg-row-act">
                <span v-if="it.sampled" class="tag" :class="it.pick == null ? 'warn' : 'ok'">{{ t('dbg.blind') }}</span>
                <button class="btn link small" :data-testid="'dbg-side-' + it.n" @click="openRow = openRow === it.id ? 0 : it.id">{{ t('dbg.side') }}</button>
              </span>
            </div>
            <template v-if="openRow === it.id || pickHidden(it)">
              <div v-if="openRow === it.id" class="dbg-conv">
                <div v-for="(m, k) in it.messages" :key="k" class="dbg-msg" :class="m.from"><small>{{ t('dbg.from.' + m.from) }}</small>{{ m.text }}</div>
              </div>
              <div v-if="openRow === it.id" class="dbg-answers" :style="{ '--n': it.results.length }">
                <DebugAnswer v-for="(r, k) in (pickHidden(it) ? shuffled(it, batch.id) : [...it.results].sort((a, c) => a.cfg - c.cfg))" :key="r.id" :r="r"
                  :letter="letter(r, k, pickHidden(it))" :label="batch.configs[r.cfg]?.label ?? ''" :base="r.cfg === 0" :hidden="pickHidden(it)" :support="!batch.branch_id"
                  @rate="(v, w) => rateIn(r, v, w)" />
              </div>
              <div v-if="pickHidden(it)" class="row wrap dbg-pick" data-testid="dbg-pick">
                <span class="small">{{ t('dbg.pick_best') }}</span>
                <button v-for="(r, k) in shuffled(it, batch.id)" :key="r.id" class="btn small" @click="pick(it, r.cfg)">{{ t('dbg.hidden', { n: k + 1 }) }}</button>
                <button class="btn small" @click="pick(it, -1)">{{ t('dbg.same') }}</button>
                <button v-if="openRow !== it.id" class="btn link small" @click="openRow = it.id">{{ t('dbg.side') }}</button>
              </div>
            </template>
          </div>
          <p v-if="!batch.rows.length" class="small muted">{{ busy ? t('dbg.progress', { d: batch.items_done, n: batch.items }) : '—' }}</p>
          <Pager v-if="batch.rows_total > 20" :total="batch.rows_total" :page="page" :size="20" @go="p => { page = p }" />
        </div>
      </template>
    </template>

    <!-- ======== history ======== -->
    <div v-else-if="mode === 'history'" class="card" data-testid="dbg-history">
      <table class="data">
        <thead><tr><th>{{ t('dbg.h.when') }}</th><th>{{ t('dbg.h.what') }}</th><th>{{ t('dbg.store') }}</th><th>{{ t('dbg.configs') }}</th><th></th><th>{{ t('dbg.h.by') }}</th></tr></thead>
        <tbody>
          <tr v-for="r in runs?.runs ?? []" :key="r.id" class="dbg-click" :data-run="r.id" @click="openRun(r.id)">
            <td>{{ fmtDateTime(r.at) }}</td><td>{{ runWhat(r) }}</td><td>{{ r.branch_name || t('aa.k.support') }}</td>
            <td>{{ r.configs.map(c => c.label).join(' · ') }}</td>
            <td><span class="tag" :class="{ ok: r.status === 'done', bad: r.status === 'failed', warn: r.status === 'running' || r.status === 'judging' }">{{ t('dbg.h.status.' + r.status) }}</span></td>
            <td>{{ r.by }}</td>
          </tr>
        </tbody>
      </table>
      <p v-if="runs && !runs.runs.length" class="small muted">{{ t('dbg.history_none') }}</p>
      <Pager v-if="runs && runs.total > 20" :total="runs.total" :page="hpage" :size="20" @go="p => { hpage = p; loadRuns() }" />
    </div>

    <!-- ======== the evaluation set ======== -->
    <div v-else-if="mode === 'eval'" class="card" data-testid="dbg-evals">
      <div class="row between wrap"><span class="small muted">{{ t('dbg.eval_hint') }} {{ t('dbg.e.learn_hint') }}</span>
        <button class="btn small" data-testid="dbg-e-add" @click="newCase">{{ t('dbg.e.add') }}</button></div>
      <form v-if="writing" class="dbg-ewrite" @submit.prevent="saveCase">
        <input v-model.trim="writing.title" maxlength="100" :placeholder="t('dbg.e.title')" data-testid="dbg-e-title" />
        <div v-for="(l, i) in writing.lines" :key="i" class="dbg-typed">
          <select v-model="l.from"><option v-for="f in (['customer', 'assistant', 'staff'] as const)" :key="f" :value="f">{{ t('dbg.from.' + f) }}</option></select>
          <textarea v-model="l.text" rows="2" maxlength="1000" :placeholder="t('dbg.line_ph')" :data-testid="'dbg-e-line-' + i"></textarea>
        </div>
        <button type="button" class="btn link small" @click="writing.lines.push({ from: writing.lines[writing.lines.length - 1]?.from === 'customer' ? 'assistant' : 'customer', text: '' })">{{ t('dbg.add_line') }}</button>
        <div class="row wrap" style="gap:12px"><small>{{ t('dbg.e.handoff_q') }}</small>
          <label v-for="h in (['', 'yes', 'no'] as const)" :key="h" class="dbg-radio"><input v-model="writing.handoff" type="radio" :value="h" :data-testid="'dbg-e-handoff-' + (h || 'either')" />
            {{ h === 'yes' ? t('dbg.e.handoff') : h === 'no' ? t('dbg.e.answer') : t('dbg.e.either') }}</label></div>
        <select v-model="writing.intent"><option value="">{{ t('dbg.e.intent_q') }}</option><option v-for="k in intents" :key="k" :value="k">{{ intentOf(k) }}</option></select>
        <input v-model="writing.must_not" maxlength="300" :placeholder="t('dbg.e.must_not_q')" data-testid="dbg-e-must-not" />
        <div class="row" style="gap:8px"><button class="btn primary small" :disabled="!writing.title || !writing.lines.some(l => l.text.trim())" data-testid="dbg-e-save">{{ t('save') }}</button>
          <button type="button" class="btn small" @click="writing = null">{{ t('cancel') }}</button></div>
      </form>
      <table class="data dbg-etable">
        <thead><tr><th>{{ t('dbg.e.title') }}</th><th>{{ t('dbg.e.from') }}</th><th>{{ t('dbg.e.expect') }}</th><th></th></tr></thead>
        <tbody>
          <tr v-for="c in kindEvals" :key="c.id" :data-case="c.id">
            <td><b>{{ c.title }}</b><small class="muted"> {{ c.key || '' }} · {{ c.lang }}</small>
              <div class="small muted">{{ c.messages.filter(m => m.from === 'customer').map(m => m.text).join(' / ').slice(0, 80) }}</div></td>
            <td><span class="tag">{{ t('dbg.e.src.' + c.source) }}</span> <span v-if="c.purpose === 'learn'" class="tag info">{{ t('dbg.e.learn') }}</span></td>
            <td class="small">
              <span v-if="c.expect.learn" class="tag" :class="c.expect.learn === 'none' ? 'warn' : 'ok'">{{ t('dbg.e.learn_' + c.expect.learn) }}</span>
              <span v-if="c.expect.why" class="muted"> {{ c.expect.why === 'customer_words' ? t('al.h.why.customer_words') : reasonText(c.expect.why) }}</span>
              <span v-if="c.expect.handoff != null" class="tag" :class="c.expect.handoff ? 'warn' : 'ok'">{{ c.expect.handoff ? t('dbg.e.handoff') : t('dbg.e.answer') }}</span>
              <span v-if="c.expect.intent"> {{ intentOf(c.expect.intent) }}</span>
              <div v-if="c.expect.must_not?.length" class="muted">{{ t('dbg.e.must_not', { w: c.expect.must_not.join('、') }) }}</div></td>
            <td class="nowrap"><button v-if="c.purpose !== 'learn'" class="btn link small" :data-testid="'dbg-e-compare-' + c.id" @click="compare(c)">{{ t('dbg.e.compare') }}</button>
              <button class="btn link small bad-text" @click="archive(c)">{{ t('dbg.e.archive') }}</button></td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<style>
.dbg { display: grid; gap: 12px; }
.dbg-modes { gap: 8px; }
.dbg-pill { border: 1px solid var(--line); background: #fff; border-radius: 999px; padding: 5px 14px; cursor: pointer; font-size: 14px; }
.dbg-pill.on { border-color: var(--brand); color: var(--brand); background: #fff3ec; font-weight: 600; }
.dbg-who { gap: 14px; } .dbg-who label { display: inline-flex; align-items: center; gap: 6px; font-size: 14px; } .dbg-who select { width: auto; max-width: 320px; }
.dbg-one { display: grid; grid-template-columns: 380px minmax(0, 1fr); gap: 16px; align-items: start; }
.dbg-form { display: grid; gap: 12px; }
.dbg-f { display: grid; gap: 6px; } .dbg-f > small { color: var(--muted); font-size: 12.5px; }
.dbg-radio { display: inline-flex; align-items: center; gap: 4px; font-size: 14px; } .dbg-radio input { width: auto; margin: 0; }
.dbg-lines { display: grid; gap: 6px; }
.dbg-typed { display: grid; grid-template-columns: 76px minmax(0, 1fr) auto; gap: 6px; align-items: start; } .dbg-typed select { width: auto; }
.dbg-conv { display: grid; gap: 6px; background: #f3ece1; border-radius: 10px; padding: 8px; max-height: 320px; overflow-y: auto; }
.dbg-msg { display: grid; gap: 2px; background: #fff; border-radius: 10px; padding: 6px 10px; font-size: 14px; white-space: pre-wrap; overflow-wrap: anywhere; border: 2px solid transparent; }
.dbg-msg small { color: var(--muted); font-size: 12px; } .dbg-msg.customer { cursor: pointer; } .dbg-msg.assistant { background: #fffaf0; } .dbg-msg.staff { background: #fde8e3; }
.dbg-msg.on { border-color: var(--brand); } .dbg-msg.after { opacity: .45; }
.dbg-blind { display: flex; justify-content: space-between; align-items: center; gap: 10px; border-top: 1px solid var(--line); padding-top: 10px; }
.dbg-blind span { display: grid; } .dbg-blind small { color: var(--muted); font-size: 12px; }
.dbg .as-switch { appearance: none; width: 42px; height: 24px; border-radius: 12px; background: #cfd4da; position: relative; cursor: pointer; margin: 0; flex: none; }
.dbg .as-switch::after { content: ''; position: absolute; top: 3px; inset-inline-start: 3px; width: 18px; height: 18px; border-radius: 50%; background: #fff; transition: inset-inline-start .15s; }
.dbg .as-switch:checked { background: var(--brand); } .dbg .as-switch:checked::after { inset-inline-start: 21px; }
.dbg-cfgs { display: grid; gap: 8px; } .dbg-cfgs.row { grid-template-columns: repeat(auto-fill, minmax(260px, 1fr)); align-items: start; }
.dbg-cfg { border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; display: grid; gap: 6px; background: #fff; }
.dbg-cfg-h { display: flex; align-items: center; gap: 8px; } .dbg-cfg-label { flex: 1; min-width: 0; padding: 3px 6px; }
.dbg-cfg-line { display: grid; grid-template-columns: 56px minmax(0, 1fr); gap: 6px; align-items: center; font-size: 13px; } .dbg-cfg-line > span:first-child { color: var(--muted); }
.dbg-cfg-add { justify-self: start; }
.dbg-cfgs .am-seg { margin: 0; } .dbg-cfgs .am-seg button { border: 1px solid var(--line); background: #fff; border-radius: 999px; padding: 2px 10px; cursor: pointer; font-size: 12px; }
.dbg-cfgs .am-seg button.on { border-color: var(--brand); color: var(--brand); background: #fff3ec; font-weight: 600; }
.dbg-result { display: grid; gap: 12px; min-width: 0; }
.dbg-lookup { display: flex; flex-wrap: wrap; gap: 6px 8px; align-items: center; }
.dbg-chip { background: #f3f4f6; border-radius: 6px; padding: 2px 8px; font-size: 13px; }
.dbg-chip.offer { background: #fdf3dc; } .dbg-chip.offer.idle { opacity: .65; }
.dbg-answers { display: grid; grid-template-columns: repeat(var(--n, 2), minmax(220px, 1fr)); gap: 12px; overflow-x: auto; }
.dbg-ans { border: 1px solid var(--line); border-radius: 12px; padding: 12px; background: #fff; display: grid; gap: 10px; align-content: start; min-width: 0; }
.dbg-ans.base { border-color: #9cbcf0; }
.dbg-ans-h { display: flex; align-items: center; gap: 8px; } .dbg-ans-h b { font-size: 16px; } .dbg-label { font-weight: 600; overflow-wrap: anywhere; }
.dbg-sec { display: grid; gap: 4px; } .dbg-sec > small { color: var(--muted); font-size: 12.5px; } .dbg-sec p { margin: 0; font-size: 14px; }
.dbg-sec .mp-chip { font-size: 12px; padding: 1px 6px; }
.dbg-bub { background: #f6f7f8; border-radius: 10px; padding: 8px 10px; white-space: pre-wrap; overflow-wrap: anywhere; font-size: 14px; }
.dbg-warn { color: #a2570a; } .dbg-handed { color: #1a56c4; } .dbg-gate { margin: 0; color: var(--muted); font-size: 14px; }
.dbg-check { font-size: 13px; } .dbg-check.ok { color: #17803d; } .dbg-check.bad { color: #c0392b; }
.dbg-nums { display: grid; grid-template-columns: 1fr 1fr; gap: 2px 10px; font-size: 13px; color: var(--muted); } .dbg-nums b { color: var(--text, #222); }
.dbg-calls td { font-size: 12px; padding: 3px 4px; }
.dbg-rates { display: flex; gap: 6px; } .dbg-rates button { border: 1px solid var(--line); background: #fff; border-radius: 999px; padding: 3px 14px; cursor: pointer; }
.dbg-rates button.on { border-color: var(--brand); color: var(--brand); background: #fff3ec; font-weight: 600; }
.dbg-note { font-size: 13px; }
.dbg-foot { gap: 12px; align-items: center; }
.dbg-empty { min-height: 160px; display: grid; place-items: center; text-align: center; }
.dbg-bform { display: grid; gap: 12px; } .dbg-bfields { gap: 18px; align-items: end; } .dbg-bfields select { width: auto; }
.dbg-check-l { display: inline-flex; align-items: center; gap: 6px; font-size: 14px; } .dbg-check-l input { width: auto; margin: 0; }
.dbg-bar { height: 6px; background: #eef1f4; border-radius: 3px; overflow: hidden; margin: 6px 0; } .dbg-bar i { display: block; height: 100%; background: var(--brand); transition: width .3s; }
.dbg-ttable td { vertical-align: middle; } .dbg-ttable tr.base td { background: #f5f8fe; } .dbg-ttable .tag { margin-inline-start: 6px; }
.dbg-sum { display: block; font-size: 12px; }
.dbg-row { border-top: 1px solid var(--line); padding: 10px 0; display: grid; gap: 8px; }
.dbg-row-h { display: grid; grid-template-columns: minmax(160px, 1fr) minmax(0, 3fr) auto; gap: 12px; align-items: center; font-size: 13.5px; }
.dbg-row-rs { display: grid; grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); gap: 10px; }
.dbg-row-act { display: inline-flex; gap: 8px; align-items: center; white-space: nowrap; }
.dbg-row-t { display: grid; gap: 2px; min-width: 0; } .dbg-row-t small { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.dbg-row-r { overflow-wrap: anywhere; } .dbg-row-r em { font-style: normal; font-size: 12.5px; }
.dbg-pick { gap: 8px; align-items: center; }
.dbg-click { cursor: pointer; } .dbg-click:hover { background: #fafafa; }
.dbg-ewrite { display: grid; gap: 8px; padding: 10px 0; border-bottom: 1px solid var(--line); max-width: 720px; }
.dbg-etable td { vertical-align: top; } .dbg h3 { margin: 0 0 6px; font-size: 15px; }
@media (max-width: 1100px) { .dbg-one { grid-template-columns: minmax(0, 1fr); } }
@media (max-width: 767px) { .dbg-answers { grid-template-columns: minmax(0, 1fr); } .dbg-row-h, .dbg-row-rs { grid-template-columns: minmax(0, 1fr); } }
</style>

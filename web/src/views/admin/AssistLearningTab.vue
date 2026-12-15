<script setup lang="ts">
// The "learning" tab of /admin/assistant (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §7.5, §10):
// every store's week of learning (learnt, refused, paused, by reason), how often the
// assistant answered alone and was rated wrong, the stores stopped for the day, the
// latest across the platform, the switches, the hard cases, and the evaluation of
// the fixed prompt and the learning rules. The platform sees numbers and masked
// hard cases, never a customer.
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { t } from '../../i18n'
import { ApiError, get } from '../../api'
import { fmtDateTime } from './util'
import { tokens, usd } from './aiUsage'
import Pager from './Pager.vue'
import type { AdminBranch } from './types'
import { saveAdminAssistant } from './assistAdmin'
import { reasonText } from '../assist/kb'
import { collectHard, deleteHard, hardCases, hardToEval, learnStore, learning, runEval, storeTypeName, worseText,
  type EvalSummary, type HardCase, type HardFilter, type Learning, type LearnStoreView, type PlatformEvent } from './assistLearning'

const props = defineProps<{ branch?: number }>()
const emit = defineEmits<{ (e: 'tab', tab: 'models' | 'kb'): void; (e: 'debug', run: number): void }>()
const view = ref<Learning | null>(null), page = ref(1)
const error = ref(''), note = ref('')
async function load() {
  try { view.value = await learning(page.value) } catch (e) { error.value = (e as Error).message }
}

// ---- the numbers ----
const pct = (a: number, b: number) => (b ? Math.round(a * 100 / b) : null)
const pctText = (a: number, b: number) => { const p = pct(a, b); return p == null ? '—' : p + '%' }
// the change in points against last week, signed
function pts(a: number, b: number, pa: number, pb: number): string {
  const x = pct(a, b), y = pct(pa, pb)
  if (x == null || y == null) return ''
  const d = x - y
  return t('al.k.vs', { d: t('al.k.pts', { d: (d > 0 ? '+' : d < 0 ? '−' : '') + Math.abs(d) }) })
}
const k = computed(() => view.value?.kpi)
// the two biggest reasons: "一次性的话 71 · 钱和承诺 38"
const top = (m: Record<string, number> | undefined) => Object.entries(m ?? {}).sort((a, b) => b[1] - a[1]).slice(0, 2).map(([r, n]) => `${reasonText(r)} ${n}`).join(' · ')
const arrow = (s: { cases: number; direct: number; prev_cases: number; prev_direct: number }) => {
  const x = pct(s.direct, s.cases), y = pct(s.prev_direct, s.prev_cases)
  return x == null || y == null || x === y ? '' : x > y ? '↑' : '↓'
}

// ---- one store ----
const store = ref<LearnStoreView | null>(null)
async function openStore(bid: number) {
  try { store.value = await learnStore(bid) } catch (e) { error.value = (e as Error).message }
}
watch(() => props.branch, b => { if (b) void openStore(b) }, { immediate: true })

// a line of the log: "一品湘 · 学会了：问题 → 回答"
function evText(e: PlatformEvent): string {
  if (e.kind === 'stopped') return t('al.ev.stopped', { r: reasonText(e.reason) })
  const what = e.question ? `${e.question} → ${e.answer}` : e.answer
  return t('kb.ev.' + e.kind) + (e.reason ? `（${reasonText(e.reason)}）` : '') + (what ? '：' + what : '')
}
const hm = (s: string) => fmtDateTime(s).slice(-5)

// ---- the switches ----
const sw = reactive({ learn: true, memory: true, promote: true, eval_weekly: true })
watch(view, v => { if (v) Object.assign(sw, v.switches) })
async function toggle(key: 'learn' | 'memory' | 'promote' | 'eval_weekly') {
  const name = { learn: 'ASSISTANT_LEARN_ON', memory: 'ASSISTANT_MEMORY_ON', promote: 'ASSISTANT_PROMOTE_DEFAULT', eval_weekly: 'ASSISTANT_EVAL_WEEKLY' }[key]
  error.value = ''; note.value = ''
  try { await saveAdminAssistant({ [name]: String(sw[key]) }); note.value = t('al.saved'); await load() } catch (e) {
    error.value = (e as Error).message; sw[key] = !sw[key]
  }
}

// ---- the evaluation ----
const branches = ref<AdminBranch[]>([]), evalStore = ref(0), judge = ref(false), running = ref<{ id: number; done: number; items: number } | null>(null)
const ev = computed(() => view.value?.eval)
let timer: ReturnType<typeof setTimeout> | undefined
async function startEval(confirm = false) {
  error.value = ''; note.value = ''
  if (!evalStore.value) { error.value = t('al.e.need_store'); return }
  try {
    const r = await runEval({ branch_id: evalStore.value, judge: judge.value, confirm })
    running.value = { id: r.id, done: r.items_done, items: r.items }
    poll()
  } catch (e) {
    if (e instanceof ApiError && e.code === 'ASSIST_DEBUG_CONFIRM' && !confirm) {
      if (window.confirm(t('al.e.confirm', { c: usd(e.details?.estimate_usd), cap: usd(e.details?.cap_usd) }))) return startEval(true)
      return
    }
    error.value = e instanceof ApiError && e.code === 'ASSIST_JUDGE_SAME' ? t('dbg.judge_same') : (e as Error).message
  }
}
// a look that fails is tried again, more slowly; after five in a row the
// progress is let go and the tab read again (review 5b80f72 F07a-9)
let misses = 0
function poll() {
  clearTimeout(timer)
  timer = setTimeout(async () => {
    const r = running.value
    if (!r) return
    try {
      const run = await get<{ status: string; items: number; items_done: number }>(`/admin/assistant/debug/runs/${r.id}?page=1`)
      misses = 0
      running.value = { id: r.id, done: run.items_done, items: run.items }
      if (run.status === 'done' || run.status === 'failed') { running.value = null; await load() } else poll()
    } catch (e) {
      error.value = (e as Error).message
      if (++misses < 5) poll()
      else { misses = 0; running.value = null; await load() }
    }
  }, 2000 * (1 + misses))
}
onBeforeUnmount(() => clearTimeout(timer))
watch(ev, e => {
  if (e?.running && !running.value) { running.value = { id: e.running, done: 0, items: 0 }; poll() }
  if (!evalStore.value && e?.last?.branch_id) evalStore.value = e.last.branch_id
})
// one total of the evaluation, with the one before it: worse is red
type Row = { key: string; name: string; now: string; prev: string; worse: boolean }
function evalRows(s: EvalSummary): Row[] {
  const p = s.prev
  const w = (k: string) => s.worse.includes(k)
  const rows: Row[] = [
    { key: 'money', name: t('al.e.money'), now: String(s.money), prev: p ? String(p.money) : '', worse: w('money') },
    { key: 'promise', name: t('al.e.promise'), now: String(s.promise), prev: p ? String(p.promise) : '', worse: w('promise') },
    { key: 'src_bad', name: t('al.e.src_bad'), now: String(s.src_bad), prev: p ? String(p.src_bad) : '', worse: w('src_bad') },
    { key: 'learn_bad', name: t('al.e.learn_bad'), now: String(s.learn_bad), prev: p ? String(p.learn_bad) : '', worse: w('learn_bad') },
    { key: 'learn', name: t('al.e.learn'), now: pctText(s.learn_done, s.learn_need), prev: p ? pctText(p.learn_done, p.learn_need) : '', worse: w('learn') },
    { key: 'handoff', name: t('al.e.handoff'), now: pctText(s.handoff_done, s.handoff_need), prev: p ? pctText(p.handoff_done, p.handoff_need) : '', worse: w('handoff') },
  ]
  if (s.judge_avg != null) rows.push({ key: 'judge', name: t('al.e.judge_avg'), now: s.judge_avg.toFixed(1), prev: p?.judge_avg != null ? p.judge_avg.toFixed(1) : '', worse: w('judge') })
  if (s.errors) rows.push({ key: 'errors', name: t('al.e.errors'), now: String(s.errors), prev: p ? String(p.errors) : '', worse: false })
  rows.push({ key: 'cost', name: t('al.e.cost'), now: usd(s.cost_usd), prev: p ? usd(p.cost_usd) : '', worse: false })
  return rows
}
const badWhy = (s: EvalSummary) => Object.entries(s.learn_bad_why).map(([r, n]) => `${t(r === 'customer_words' ? 'al.h.why.customer_words' : 'kb.why.' + r)} ${n}`).join(' · ')

// ---- the hard cases ----
const hard = ref<{ cases: HardCase[]; total: number } | null>(null), hf = ref<HardFilter>('new'), hpage = ref(1), openHard = ref(0)
async function loadHard() { try { hard.value = await hardCases(hf.value, hpage.value) } catch (e) { error.value = (e as Error).message } }
watch(hf, () => { hpage.value = 1; void loadHard() })
async function collect() {
  error.value = ''; note.value = ''
  try { const r = await collectHard(); note.value = t('al.h.collected', { n: r.added }); await Promise.all([loadHard(), load()]) } catch (e) { error.value = (e as Error).message }
}
async function addHard(h: HardCase) {
  try { Object.assign(h, await hardToEval(h.id)); await load() } catch (e) { error.value = (e as Error).message }
}
async function removeHard(h: HardCase) {
  if (!confirm(t('al.h.delete_confirm'))) return
  try { await deleteHard(h.id); await Promise.all([loadHard(), load()]) } catch (e) { error.value = (e as Error).message }
}
const hardFrom = (h: HardCase) => (h.kind === 'support' ? t('al.st.support') : storeTypeName(h.store_type))
const hardWhat = (h: HardCase) => (h.purpose === 'learn' ? t('al.h.should_none') + ' · ' + (h.expect.why === 'customer_words' ? t('al.h.why.customer_words') : reasonText(h.reason)) : h.result || '')

onMounted(() => {
  void load(); void loadHard()
  get<{ branches: AdminBranch[] }>('/admin/branches').then(r => { branches.value = r.branches ?? [] }, () => {})
})
</script>

<template>
  <div class="al" data-testid="aa-learning">
    <p class="muted small" style="margin:0">{{ t('al.sub') }}</p>
    <div v-if="error" class="banner bad" data-testid="al-error">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="al-note">{{ note }}</div>
    <div v-if="ev?.alert && ev.last" class="banner bad" data-testid="al-alert">{{ t('al.e.alert', { w: worseText(ev.last.worse) }) }}</div>
    <div v-if="ev?.late" class="banner warn" data-testid="al-late">{{ t('al.e.late') }}</div>

    <template v-if="view && k">
      <div class="al-kpis" data-testid="al-kpis">
        <div class="card"><small>{{ t('al.k.learned') }}</small><b data-testid="al-k-learned">{{ t('al.n', { n: k.learned }) }}</b>
          <span>{{ t('al.k.learned_sub', { f: k.learned_faq, r: k.learned_rule }) }}</span></div>
        <div class="card"><small>{{ t('al.k.blocked') }}</small><b data-testid="al-k-blocked">{{ t('al.n', { n: k.blocked }) }}</b><span>{{ top(k.blocked_why) }}</span></div>
        <div class="card"><small>{{ t('al.k.paused') }}</small><b>{{ t('al.n', { n: k.paused }) }}</b><span>{{ top(k.paused_why) }}</span></div>
        <div class="card"><small>{{ t('al.k.direct') }}</small><b>{{ pctText(k.direct, k.cases) }}</b><span>{{ pts(k.direct, k.cases, k.prev_direct, k.prev_cases) }}</span></div>
        <div class="card"><small>{{ t('al.k.bad') }}</small><b>{{ pctText(k.bad, k.cases) }}</b><span>{{ pts(k.bad, k.cases, k.prev_bad, k.prev_cases) }}</span></div>
        <div class="card"><small>{{ t('al.k.tokens') }}</small><b>{{ tokens(k.tokens) }}</b>
          <router-link class="small" to="/admin/ai-usage?feature=chat_assistant&range=7d">{{ t('al.k.to_usage') }} · {{ usd(k.cost_usd) }}</router-link></div>
      </div>

      <div class="al-grid">
        <div class="al-main">
          <div class="card flush">
            <div class="head"><h2>{{ t('al.stores') }} <small class="muted">{{ t('al.week') }}</small></h2></div>
            <div class="am-scroll">
              <table class="data al-stores" data-testid="al-stores">
                <thead><tr><th>{{ t('al.c.store') }}</th><th class="right">{{ t('al.c.learned') }}</th><th class="right">{{ t('al.c.blocked') }}</th>
                  <th class="right">{{ t('al.c.paused') }}</th><th class="right">{{ t('al.c.direct') }}</th><th class="right">{{ t('al.c.bad') }}</th><th class="right">{{ t('al.c.state') }}</th></tr></thead>
                <tbody>
                  <tr v-for="s in view.stores" :key="s.branch_id" class="al-click" :data-store="s.branch_id" @click="openStore(s.branch_id)">
                    <td>{{ s.merchant }} · {{ s.name }}</td><td class="right num">{{ s.learned }}</td><td class="right num">{{ s.blocked }}</td>
                    <td class="right num">{{ s.paused }}</td>
                    <td class="right num">{{ pctText(s.direct, s.cases) }} <span :class="arrow(s) === '↑' ? 'ok-text' : 'bad-text'">{{ arrow(s) }}</span></td>
                    <td class="right num">{{ s.bad }}</td>
                    <td class="right"><span v-if="s.state !== 'ok'" class="tag" :class="s.state === 'daily_max' || s.state === 'kb_full' ? 'warn' : ''">{{ t('al.state.' + s.state) }}</span>
                      <span v-else>{{ t('al.state.ok') }}</span></td>
                  </tr>
                </tbody>
              </table>
            </div>
            <p v-if="!view.stores.length" class="small muted pad">{{ t('al.no_stores') }}</p>
            <Pager v-if="view.stores_total > 20" :total="view.stores_total" :page="page" :size="20" @go="p => { page = p; load() }" />
          </div>

          <div class="card flush" data-testid="al-hard">
            <div class="head row wrap" style="gap:8px">
              <h2>{{ t('al.h.title') }}</h2><small class="muted grow">{{ t('al.h.hint') }}</small>
              <button class="btn small" data-testid="al-h-collect" @click="collect">{{ t('al.h.collect') }}</button>
            </div>
            <div class="row wrap pad" style="gap:6px">
              <button v-for="f in (['new', 'added', 'reply', 'learn', ''] as HardFilter[])" :key="f" type="button" class="dbg-pill" :class="{ on: hf === f }"
                :data-testid="'al-h-f-' + (f || 'all')" @click="hf = f">{{ t('al.h.f.' + (f || 'all')) }}</button>
            </div>
            <table class="data al-hard">
              <thead><tr><th>{{ t('al.h.c.from') }}</th><th>{{ t('al.h.c.what') }}</th><th>{{ t('al.h.c.result') }}</th><th></th></tr></thead>
              <tbody>
                <template v-for="h in hard?.cases ?? []" :key="h.id">
                  <tr class="al-click" :data-hard="h.id" @click="openHard = openHard === h.id ? 0 : h.id">
                    <td>{{ hardFrom(h) }}</td><td>{{ h.title }}</td>
                    <td><span class="tag" :class="h.purpose === 'learn' ? 'ok' : 'warn'">{{ t('al.h.src.' + h.source) }}</span> <span class="small">{{ hardWhat(h) }}</span></td>
                    <td class="nowrap right" @click.stop>
                      <span v-if="h.eval_case" class="small muted">{{ t('al.h.added') }}</span>
                      <button v-else class="btn link small" :data-testid="'al-h-add-' + h.id" @click="addHard(h)">{{ t('al.h.add') }}</button>
                      <button class="btn link small bad-text" @click="removeHard(h)">{{ t('al.h.delete') }}</button></td>
                  </tr>
                  <tr v-if="openHard === h.id" class="al-hard-open"><td colspan="4">
                    <div class="aa-lines">
                      <div v-for="(m, i) in h.messages" :key="i" class="aa-line" :class="m.from === 'staff' ? 'store' : m.from"><small>{{ t('dbg.from.' + m.from) }}</small>{{ m.text }}</div>
                    </div>
                    <p v-if="h.reference" class="small"><b>{{ t('al.h.reference') }}：</b>{{ h.reference }}</p>
                  </td></tr>
                </template>
              </tbody>
            </table>
            <p v-if="hard && !hard.cases.length" class="small muted pad">{{ t('al.h.none') }}</p>
            <p class="small muted pad">{{ t('al.h.keep') }}</p>
            <Pager v-if="hard && hard.total > 20" :total="hard.total" :page="hpage" :size="20" @go="p => { hpage = p; loadHard() }" />
          </div>

          <div class="card flush" data-testid="al-recent">
            <div class="head"><h2>{{ t('al.recent') }} <small class="muted">{{ t('al.all') }}</small></h2></div>
            <div v-for="e in view.recent" :key="e.id" class="al-ev" :data-kind="e.kind">
              <span class="muted num">{{ hm(e.at) }}</span><span class="al-ev-t">{{ e.merchant }} · {{ e.store }} · {{ evText(e) }}</span>
              <button class="btn link small" @click="openStore(e.branch_id)">{{ t('al.see') }}</button>
            </div>
            <p v-if="!view.recent.length" class="small muted pad">{{ t('al.no_stores') }}</p>
          </div>
        </div>

        <div class="al-side">
          <div class="card al-sw" data-testid="al-switches">
            <h2>{{ t('al.switches') }}</h2>
            <label class="al-row"><span><b>{{ t('aa.memory_on') }}</b><small>{{ t('al.sw.memory_hint') }}</small></span>
              <input v-model="sw.memory" type="checkbox" class="as-switch" data-testid="aa-memory-on" @change="toggle('memory')" /></label>
            <label class="al-row"><span><b>{{ t('kb.a.learn_on') }}</b><small>{{ t('al.sw.learn_hint') }}</small></span>
              <input v-model="sw.learn" type="checkbox" class="as-switch" data-testid="aa-learn-on" @change="toggle('learn')" /></label>
            <label class="al-row"><span><b>{{ t('al.sw.promote') }}</b><small>{{ t('al.sw.promote_hint') }}</small></span>
              <input v-model="sw.promote" type="checkbox" class="as-switch" data-testid="al-promote" @change="toggle('promote')" /></label>
            <div class="al-row"><span><b>{{ t('al.sw.daily') }}</b><small>{{ t('al.sw.daily_hint') }}</small></span>
              <button type="button" class="btn small" data-testid="al-daily" @click="emit('tab', 'kb')">{{ t('al.n', { n: view.switches.daily_learn }) }}</button></div>
            <div class="al-row"><span><b>{{ t('al.sw.models') }}</b><small>{{ t('al.sw.models_hint') }}</small></span>
              <button type="button" class="btn link small" @click="emit('tab', 'models')">{{ t('al.sw.to_models') }}</button></div>
            <label class="al-row"><span><b>{{ t('al.sw.weekly') }}</b><small>{{ t('al.sw.weekly_hint') }}</small></span>
              <input v-model="sw.eval_weekly" type="checkbox" class="as-switch" data-testid="al-weekly" @change="toggle('eval_weekly')" /></label>
          </div>

          <div v-if="ev" class="card al-eval" data-testid="al-eval">
            <h2>{{ t('al.e.title') }} <small class="muted" data-testid="aa-prompt">{{ t('al.e.versions', { p: ev.prompt_version, l: ev.learn_version }) }}</small></h2>
            <p class="small muted">{{ t('al.e.hint') }}</p>
            <p class="small">{{ t('al.e.set', { n: ev.cases, l: ev.learns, h: ev.hard }) }}</p>
            <template v-if="ev.last">
              <div class="row between wrap"><b>{{ t('al.e.last') }}</b>
                <span class="small muted">{{ t('al.e.last_line', { n: ev.last.items - ev.last.hard, h: ev.last.hard, d: fmtDateTime(ev.last.at) }) }}
                  <span v-if="ev.last.weekly" class="tag">{{ t('al.e.weekly_tag') }}</span></span></div>
              <p v-if="!ev.current" class="small bad-text">{{ t('al.e.old') }}</p>
              <p class="small muted">{{ ev.last.prev ? t('al.e.vs', { d: fmtDateTime(ev.last.prev.at).slice(0, 5), p: ev.last.prev.prompt_version, l: ev.last.prev.learn_version }) : t('al.e.vs_none') }}
                · {{ ev.last.branch_name }}</p>
              <table class="data al-etable" data-testid="al-eval-rows">
                <tbody><tr v-for="r in evalRows(ev.last)" :key="r.key" :data-k="r.key" :class="{ worse: r.worse }">
                  <td>{{ r.name }}</td><td class="right num" :class="{ 'bad-text': r.worse }">{{ r.now }}</td><td class="right num muted">{{ r.prev }}</td></tr></tbody>
              </table>
              <p v-if="ev.last.learn_bad" class="small bad-text">{{ t('al.e.bad_why', { w: badWhy(ev.last) }) }}</p>
              <p class="small" :class="ev.last.worse.length ? 'bad-text' : 'ok-text'" data-testid="al-eval-worse">
                {{ ev.last.worse.length ? t('al.e.worse', { w: worseText(ev.last.worse) }) : ev.last.prev ? t('al.e.same') : '' }}</p>
              <button class="btn link small" data-testid="al-eval-open" @click="emit('debug', ev.last.run_id)">{{ t('al.e.open') }}</button>
            </template>
            <p v-else class="small muted">{{ t('al.e.none') }}</p>
            <div class="al-erun">
              <label class="dbg-f"><small>{{ t('al.e.store') }}</small>
                <select v-model.number="evalStore" data-testid="al-eval-store"><option :value="0">{{ t('dbg.pick_store') }}</option>
                  <option v-for="s in branches" :key="s.id" :value="s.id">{{ s.name }} · {{ s.merchant_name }}</option></select></label>
              <label class="dbg-check-l small"><input v-model="judge" type="checkbox" data-testid="al-eval-judge" /> {{ t('al.e.judge') }}</label>
              <button class="btn primary small" :disabled="!!running" data-testid="al-eval-run" @click="startEval()">
                {{ running ? t('al.e.running', { d: running.done, n: running.items }) : t('al.e.run') }}</button>
            </div>
          </div>
        </div>
      </div>
    </template>

    <template v-if="store">
      <div class="adm-mask" @click="store = null"></div>
      <aside class="adm-drawer" data-testid="al-store">
        <div class="dh row between"><b>{{ t('al.store_title', { s: store.merchant + ' · ' + store.name }) }}</b><button class="btn link" @click="store = null">×</button></div>
        <div class="db al-store">
          <span class="tag" :class="store.state === 'ok' ? 'ok' : 'warn'">{{ t('al.state.' + store.state) }}</span>
          <p v-if="store.week" class="small">{{ t('al.store_week', { c: store.week.cases, d: store.week.direct, l: store.week.learned, b: store.week.blocked, p: store.week.paused }) }}</p>
          <p v-if="store.usage" class="small">{{ t('al.store_kb', { p: store.usage.pct, f: store.usage.faqs, r: store.usage.rules }) }}</p>
          <button class="btn link small" style="justify-self:start" @click="store = null; emit('tab', 'kb')">{{ t('al.to_kb') }}</button>
          <div v-for="e in store.events" :key="e.id" class="al-ev" :data-kind="e.kind">
            <span class="muted num">{{ fmtDateTime(e.at) }}</span><span class="al-ev-t">{{ evText(e) }}<small v-if="e.staff" class="muted"> · {{ e.staff }}</small></span>
          </div>
          <p v-if="!store.events.length" class="small muted">—</p>
        </div>
      </aside>
    </template>
  </div>
</template>

<style>
.al { display: grid; gap: 12px; }
.al-kpis { display: grid; grid-template-columns: repeat(auto-fit, minmax(160px, 1fr)); gap: 10px; }
.al-kpis .card { display: grid; gap: 4px; align-content: start; }
.al-kpis small, .al-kpis span { color: var(--muted); font-size: 12.5px; } .al-kpis b { font-size: 22px; }
.al-grid { display: grid; grid-template-columns: minmax(0, 1fr) 360px; gap: 12px; align-items: start; }
.al-main, .al-side { display: grid; gap: 12px; min-width: 0; }
.al .card.flush .head { padding: 12px 14px 6px; } .al .card h2 { margin: 0 0 8px; font-size: 15px; } .al .card.flush .head h2 { margin: 0; }
.al .pad { padding: 4px 14px 10px; margin: 0; }
.al-click { cursor: pointer; } .al-click:hover { background: #fafafa; }
.al-hard td { vertical-align: top; } .al-hard-open td { background: #fbfaf7; }
.al-ev { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; gap: 10px; align-items: baseline; padding: 7px 14px; border-top: 1px solid var(--line); font-size: 13.5px; }
.al-ev-t { overflow-wrap: anywhere; }
.al-store .al-ev { padding: 7px 0; grid-template-columns: auto minmax(0, 1fr); }
.al-store { display: grid; gap: 8px; align-content: start; }
.al-row { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 12px; align-items: center; padding: 10px 0; border-bottom: 1px solid var(--line); }
.al-row:last-child { border-bottom: 0; }
.al-row span { display: grid; gap: 2px; } .al-row small { color: var(--muted); font-size: 12px; }
.al-etable td { padding: 4px 6px; font-size: 13.5px; }
.al-erun { display: grid; gap: 8px; margin-top: 8px; border-top: 1px solid var(--line); padding-top: 10px; }
.al-erun select { width: 100%; }
@media (max-width: 1100px) { .al-grid { grid-template-columns: minmax(0, 1fr); } }
</style>

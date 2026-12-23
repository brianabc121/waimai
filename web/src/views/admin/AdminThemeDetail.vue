<script setup lang="ts">
// One template on the platform (docs/STORE_THEME_DESIGN.md §8.5, §8.6, §10,
// §17.11; mockup 15): the version this build carries and its review — ① the
// automatic checks' report uploaded (what failed, suggestions, quality
// scores against classic), ② the screenshot wall with its filters and the
// changes from before, ③ the six things a person looks at, then pass or
// return —; the stores trying it; listing and blocking; the colour schemes
// the platform added (AdminThemePresets); the versions before.
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { del, get, post, upload } from '../../api'
import { has, intlTag, t } from '../../i18n'
import { latest } from '../../retry'
import { themeName, themeShot, themeAuthor } from '../themes/catalog'
import { industryOf } from '../themes/market'
import { monitor } from './monitor'
import { alertText, bad, badLine, failures, mix, notesBy, pct, pctDown, problems, seconds, stateTag, trialChecks, waiting, wall, type AdminThemeDetail, type AdminThemeRow, type Quality, type ThemeAlert, type ThemeReport, type TrialCandidate } from './themeAdmin'
import './themeAdminStrings'
import './newStoreStrings'
import '../themes/themeStrings'
import AdminThemePresets from './AdminThemePresets.vue'

const route = useRoute()
const key = computed(() => String(route.params.key))
const d = ref<AdminThemeDetail | null>(null), checks = ref<string[]>([]), trialDays = ref(7)
const error = ref(''), done = ref(''), busy = ref(false)
// What the reviewer has marked and written in ③ is theirs until it is sent:
// the server's fill it the first time, when the version or its review is
// another, and after pass or return. Every other reading (a report uploaded
// again, an alert read, a store added to the trial, a colour scheme) left
// the six marks empty and the note gone (review 21f1e0c F06+F07a+F07b-1).
let filled = ''
async function load() {
  error.value = ''
  try {
    const [one, all] = await Promise.all([get<AdminThemeDetail>(`/admin/themes/${key.value}`),
      get<{ checks: string[]; trial_days: number; themes: AdminThemeRow[]; alerts: ThemeAlert[] }>('/admin/themes')])
    d.value = one; checks.value = all.checks; trialDays.value = all.trial_days
    // the number on the menu, as the list page keeps it (F06+F07a+F07b-11:
    // it stayed for up to a minute after a pass, a return or an alert read)
    monitor.themesWaiting = waiting(all.themes, all.alerts)
    const v = live.value
    const of = v ? `${key.value}|${v.version}|${v.review}` : ''
    if (v && of !== filled) {
      for (const c of checks.value) { const x = v.checks[c] ?? ''; review.mark[c] = x === '' ? '' : x === 'ok' ? 'ok' : 'problem'; review.what[c] = x === 'ok' ? '' : x }
      review.note = v.note
    }
    filled = of
  } catch (e) { error.value = (e as Error).message }
}
onMounted(load)
async function run(fn: () => Promise<unknown>, ok = '') {
  busy.value = true; error.value = ''; done.value = ''
  try { await fn(); done.value = ok; await load() } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
const fmt = (x: string | null) => (x ? new Date(x).toLocaleString(intlTag(), { dateStyle: 'medium', timeStyle: 'short' }) : '')
const day = (x: string) => new Date(x).toLocaleDateString(intlTag())

const live = computed(() => d.value?.versions.find(v => v.live) ?? null)
const report = computed<ThemeReport | null>(() => live.value?.report ?? null)
const passed = computed(() => live.value?.review === 'passed')
const isClassic = computed(() => key.value === 'classic')

// ---- listing and blocking ----
const list = () => { if (d.value && confirm(t('ad.th.list_q', { n: themeName(key.value) }))) void run(() => post(`/admin/themes/${key.value}/list`), t('ad.th.done.list')) }
const blocking = ref(false), reason = ref('')
const block = () => run(() => post(`/admin/themes/${key.value}/block`, { reason: reason.value }), t('ad.th.done.block')).then(() => { if (!error.value) { blocking.value = false; reason.value = '' } })
const unblock = () => run(() => post(`/admin/themes/${key.value}/unblock`), t('ad.th.done.unblock'))

// ---- ① the report ----
const file = ref<HTMLInputElement | null>(null)
async function sendReport(e: Event) {
  const f = (e.target as HTMLInputElement).files?.[0]
  if (!f || !live.value) return
  const v = live.value.version
  let n = 0
  // back: the version had passed review and the new report's checks did
  // not all pass, so it waits for review again (review 21f1e0c B39-5)
  let back = false
  await run(async () => {
    const r = await upload<{ shots: number; review_back?: boolean }>(`/admin/themes/${key.value}/versions/${encodeURIComponent(v)}/report`, f, { 'Content-Type': 'application/zip' })
    n = r.shots; back = !!r.review_back
  })
  if (!error.value) done.value = t('ad.th.done.report', { n }) + (back ? ' ' + t('ad.th.done.review_back') : '')
  if (file.value) file.value.value = ''
}
const fails = computed(() => (report.value ? failures(report.value) : []))
const notes = computed(() => (report.value ? notesBy(report.value) : []))
const devices = ['mobile', 'desktop'] as const
const scores = ['perf', 'a11y', 'bp'] as const
const below = (q: Quality | undefined, c: Quality | undefined, k: typeof scores[number]) => !!q && !!c && q[k] < c[k] - 10
const ms = (n: number | undefined) => (n == null ? '' : `${(n / 1000).toFixed(1)} s`)

// ---- ② the wall ----
const filter = reactive({ device: '', fixture: '', preset: '', bad: false })
const showDiff = ref(false)
const runs = computed(() => (report.value ? wall(report.value, filter) : []))
const opts = (k: 'device' | 'fixture' | 'preset') => [...new Set((report.value?.runs ?? []).map(r => r[k]))]
const shotURL = (p: string) => (live.value ? `/api/v1/admin/themes/${key.value}/versions/${encodeURIComponent(live.value.version)}/shot?path=${encodeURIComponent(p)}` : '')
const deviceName = (k: string) => t('ad.th.w.' + k)
const whereText = (w: string) => w.split(' · ').map(x => (['phone', 'tablet', 'desktop'].includes(x) ? deviceName(x) : x)).join(' · ')

// ---- ③ a person's look ----
const review = reactive<{ mark: Record<string, '' | 'ok' | 'problem'>; what: Record<string, string>; note: string }>({ mark: {}, what: {}, note: '' })
const sent = computed<Record<string, string>>(() => Object.fromEntries(checks.value.map(c => [c, review.mark[c] === 'ok' ? 'ok' : review.mark[c] === 'problem' ? (review.what[c]?.trim() || '?') : ''])))
const nProblems = computed(() => problems(sent.value))
const canPass = computed(() => !!report.value?.pass && checks.value.every(c => review.mark[c] === 'ok'))
const canReturn = computed(() => nProblems.value > 0 || !!review.note.trim())
const decide = (pass: boolean) => run(async () => {
  await post(`/admin/themes/${key.value}/versions/${encodeURIComponent(live.value!.version)}/review`,
    { pass, checks: Object.fromEntries(Object.entries(sent.value).filter(([, v]) => v)), note: review.note })
  filled = '' // sent: the page shows what the server kept
}, t(pass ? 'ad.th.done.pass' : 'ad.th.done.return'))

// ---- trial ----
// The stores ticked are kept whole, not by id: one ticked under another
// search is still shown (and can be taken off), and the count on the button
// and the "N stores of T trades" beside it are of the same stores (review
// 21f1e0c F06+F07a+F07b-4: the button said 3, the line said 1, and two of
// the three could not be seen or unticked).
const q = ref(''), found = ref<TrialCandidate[]>([]), picked = ref<TrialCandidate[]>([])
let timer = 0
// only the last search counts: a slower answer to an earlier word came
// after and took the list (F06+F07a+F07b-5)
const findTurn = latest()
watch(q, () => { clearTimeout(timer); timer = window.setTimeout(find, 300) })
onUnmounted(() => { clearTimeout(timer); findTurn.next() })
async function find() {
  const mine = findTurn.next()
  try {
    const r = await get<{ stores: TrialCandidate[] }>(`/admin/themes/${key.value}/stores?q=${encodeURIComponent(q.value)}`)
    if (mine()) found.value = r.stores
  } catch (e) { if (mine()) error.value = (e as Error).message }
}
const isPicked = (id: number) => picked.value.some(c => c.branch_id === id)
function pick(c: TrialCandidate) {
  picked.value = isPicked(c.branch_id) ? picked.value.filter(x => x.branch_id !== c.branch_id) : [...picked.value, c]
}
// ticked, and not in the list the search shows now
const pickedElsewhere = computed(() => picked.value.filter(c => !found.value.some(x => x.branch_id === c.branch_id)))
const trade = (bt: string) => { const i = industryOf(bt); return i ? t('tm.mk.ind.' + i) : '' }
// "适合 …": the kinds of business by name, not by their codes ("tea,
// bakery" in a Chinese page; F06+F07a+F07b-17)
const fitText = computed(() => [...new Set((d.value?.def.fit ?? []).map(f => (has('nsa.t.' + f) ? t('nsa.t.' + f) : trade(f) || f)))].join(t('ad.th.sep')))
const pickedMix = computed(() => mix([...(d.value?.trials ?? []).map(x => industryOf(x.business_type)),
  ...picked.value.map(c => industryOf(c.business_type))]))
const addTrial = () => run(() => post(`/admin/themes/${key.value}/trial`, { branch_ids: picked.value.map(c => c.branch_id) }), t('ad.th.done.trial')).then(() => {
  if (!error.value) { picked.value = []; void find() }
})
function endTrial(id: number, name: string) {
  if (confirm(t('ad.th.tr_end_q', { n: name }))) void run(() => del(`/admin/themes/${key.value}/trial/${id}`), t('ad.th.done.trial_end'))
}
// ---- since it went live (§9, §17.13) ----
const readAlert = (a: ThemeAlert) => run(() => post(`/admin/theme-alerts/${a.id}/read`))
const tc = computed(() => (d.value ? trialChecks(d.value.week, d.value.classic_week) : null))
const mark = (ok: boolean | null) => (ok == null ? '·' : ok ? '✓' : '✗')
// ---- the colour schemes (§17.15): the card does the work, the page reads again ----
const presetChanged = (ok: string) => { done.value = ok; void load() }
const canTrial = computed(() => passed.value && d.value?.state !== 'listed' && d.value?.state !== 'blocked')
</script>

<template>
  <div class="adm-page" data-testid="theme-admin">
    <router-link to="/admin/themes" class="small">{{ t('ad.th.back') }}</router-link>
    <div v-if="error" class="banner bad" data-testid="theme-error">{{ error }}</div>
    <div v-else-if="done" class="banner ok" data-testid="theme-done">{{ done }}</div>

    <template v-if="d">
      <div class="card row wrap" style="gap:16px;align-items:flex-start">
        <img v-if="themeShot(d.key)" :src="themeShot(d.key)" alt="" class="th-shot" />
        <div class="stack grow" style="gap:6px;min-width:240px">
          <div class="row wrap" style="gap:8px"><h2 style="margin:0">{{ themeName(d.key) }}</h2><span class="muted">{{ d.key }} · {{ d.version }}</span>
            <span class="tag" :class="stateTag(d.state)" data-testid="theme-state">{{ t('ad.th.st.' + d.state, { n: d.trials.length }) }}</span></div>
          <div class="small muted"><span data-testid="theme-fit">{{ t('ad.th.by', { a: themeAuthor(d.key), f: fitText || '—' }) }}</span>
            · {{ t('ad.th.col.stores') }} {{ d.stores }}<template v-if="d.listed_version"> · {{ t('ad.th.listed_v', { v: d.listed_version }) }}</template></div>
          <div v-if="d.state === 'blocked'" class="banner bad" data-testid="theme-blocked"><span v-if="d.blocked_auto" class="tag bad" style="margin-right:6px">{{ t('ad.th.auto') }}</span>{{ t('ad.th.blocked', { r: d.blocked_reason ?? '' }) }}</div>
          <div class="row wrap" style="gap:8px">
            <button v-if="d.state !== 'listed' && d.state !== 'blocked'" class="btn primary" :disabled="busy || !passed" :title="passed ? '' : t('ad.th.list_need')"
              data-testid="theme-list" @click="list">{{ t('ad.th.list') }}</button>
            <button v-if="d.state === 'blocked'" class="btn" :disabled="busy" data-testid="theme-unblock" @click="unblock">{{ t('ad.th.unblock') }}</button>
            <button v-else-if="!isClassic" class="btn danger-line" :disabled="busy" data-testid="theme-block" @click="blocking = !blocking">{{ t('ad.th.block') }}</button>
            <span v-else class="small muted">{{ t('ad.th.classic') }}</span>
          </div>
          <form v-if="blocking" class="stack" style="gap:6px" data-testid="theme-block-form" @submit.prevent="block">
            <small class="muted">{{ t('ad.th.block_hint', { n: d.stores }) }}</small>
            <textarea v-model="reason" rows="2" maxlength="500" :placeholder="t('ad.th.block_q')" data-testid="theme-block-reason"></textarea>
            <div><button class="btn danger" :disabled="busy || !reason.trim()" data-testid="theme-block-go">{{ t('ad.th.block') }}</button></div>
          </form>
        </div>
      </div>

      <!-- since it went live -->
      <div v-if="d.days.length || d.alerts.length || d.state !== 'new'" class="card stack" data-testid="theme-live">
        <h2 style="margin:0">{{ t('ad.th.live') }}</h2>
        <small class="muted">{{ t('ad.th.live_hint') }}</small>
        <div v-for="a in d.alerts" :key="a.id" class="banner" :class="a.kind === 'blocked' ? 'bad' : 'warn'" data-testid="theme-live-alert">
          {{ alertText(a, themeName(a.theme), t) }} <span class="small muted">· {{ fmt(a.at) }}</span>
          <button v-if="!a.read_at" class="btn small" style="margin-left:8px" :disabled="busy" @click="readAlert(a)">{{ t('ad.th.al.read') }}</button>
        </div>
        <table v-if="d.days.length" class="data small" data-testid="theme-days">
          <thead><tr><th>{{ t('ad.th.d.day') }}</th><th class="num">{{ t('ad.th.d.opens') }}</th><th class="num">{{ t('ad.th.d.bad') }}</th>
            <th class="num">{{ t('ad.th.d.conv') }}</th><th class="num">{{ t('ad.th.d.p75') }}</th></tr></thead>
          <tbody><tr v-for="x in d.days" :key="x.day">
            <td>{{ x.day }}</td><td class="num">{{ x.opens }}</td>
            <td class="num" :class="{ 'bad-t': badLine(x) }">{{ bad(x) }}<span class="muted"> · {{ pct(bad(x), x.opens) }}</span></td>
            <td class="num">{{ x.adds ? `${x.checkouts} / ${x.adds} · ${pct(x.checkouts, x.adds)}` : '' }}</td>
            <td class="num">{{ seconds(x.p75_ms) }}</td></tr></tbody>
        </table>
        <div v-else class="small muted">{{ t('ad.th.d.none') }}</div>
      </div>

      <template v-if="live">
        <!-- ① the automatic checks -->
        <div class="card stack" data-testid="theme-report">
          <div class="row between wrap"><h2 style="margin:0">{{ t('ad.th.s1') }}</h2>
            <label class="btn small" :class="{ primary: !report }">{{ report ? t('ad.th.upload_again') : t('ad.th.upload') }}
              <input ref="file" type="file" accept=".zip,application/zip" hidden :disabled="busy" data-testid="theme-report-file" @change="sendReport" /></label></div>
          <small class="muted">{{ t('ad.th.s1_hint') }}</small>
          <template v-if="report">
            <div class="small muted">{{ t('ad.th.rep_at', { at: fmt(report.at), n: report.runs.length }) }}</div>
            <div class="banner" :class="report.pass ? 'ok' : 'bad'" data-testid="theme-report-pass">
              {{ report.pass ? t('ad.th.rep_pass') : t('ad.th.rep_fail', { n: fails.length }) }}</div>
            <div v-if="fails.length" class="stack" style="gap:2px" data-testid="theme-fails">
              <b class="small">{{ t('ad.th.findings') }}</b>
              <div v-for="(f, i) in fails" :key="i" class="small"><span class="tag bad">{{ f.rule }}</span> {{ f.text }}
                <span class="muted">· {{ f.where === 'file' ? t('ad.th.where.file') : whereText(f.where) }}</span></div>
            </div>
            <details v-if="notes.length" class="small">
              <summary>{{ t('ad.th.notes') }} ({{ notes.length }})</summary>
              <div v-for="(n, i) in notes" :key="i"><span class="tag">{{ n.rule }}</span> {{ n.text }}<span v-if="n.n > 1" class="muted"> × {{ n.n }}</span></div>
            </details>
            <b class="small">{{ t('ad.th.q.title') }}</b>
            <div v-if="!report.quality" class="small muted">{{ t('ad.th.q.none') }}</div>
            <table v-else class="data small" data-testid="theme-quality">
              <thead><tr><th>{{ t('ad.th.q.device') }}</th><th v-for="s in scores" :key="s" class="num">{{ t('ad.th.q.' + s) }}</th>
                <th class="num">{{ t('ad.th.q.lcp') }}</th><th class="num">{{ t('ad.th.q.cls') }}</th></tr></thead>
              <tbody>
                <template v-for="dv in devices" :key="dv">
                  <tr v-if="report.quality[dv]"><td>{{ t('ad.th.q.' + dv) }}</td>
                    <td v-for="s in scores" :key="s" class="num" :class="{ 'bad-t': below(report.quality[dv], report.classic?.[dv], s) }">{{ report.quality[dv]![s] }}</td>
                    <td class="num">{{ ms(report.quality[dv]!.lcp) }}</td><td class="num">{{ report.quality[dv]!.cls }}</td></tr>
                  <tr v-if="report.classic?.[dv] && key !== 'classic'" class="muted"><td>{{ t('ad.th.q.classic') }}</td>
                    <td v-for="s in scores" :key="s" class="num">{{ report.classic[dv]![s] }}</td>
                    <td class="num">{{ ms(report.classic[dv]!.lcp) }}</td><td class="num">{{ report.classic[dv]!.cls }}</td></tr>
                </template>
              </tbody>
            </table>
          </template>
        </div>

        <!-- ② the wall -->
        <div v-if="report" class="card stack" data-testid="theme-wall">
          <h2 style="margin:0">{{ t('ad.th.s2') }}</h2>
          <div class="row wrap" style="gap:8px">
            <select v-model="filter.device" class="th-pick" data-testid="wall-device"><option value="">{{ t('ad.th.w.device') }} · {{ t('ad.th.w.all') }}</option>
              <option v-for="o in opts('device')" :key="o" :value="o">{{ deviceName(o) }}</option></select>
            <select v-model="filter.fixture" class="th-pick" data-testid="wall-store"><option value="">{{ t('ad.th.w.store') }} · {{ t('ad.th.w.all') }}</option>
              <option v-for="o in opts('fixture')" :key="o" :value="o">{{ o }}</option></select>
            <select v-model="filter.preset" class="th-pick"><option value="">{{ t('ad.th.w.preset') }} · {{ t('ad.th.w.all') }}</option>
              <option v-for="o in opts('preset')" :key="o" :value="o">{{ o }}</option></select>
            <label class="row small" style="gap:4px"><input v-model="filter.bad" type="checkbox" data-testid="wall-bad" />{{ t('ad.th.w.bad') }}</label>
            <label class="row small" style="gap:4px"><input v-model="showDiff" type="checkbox" data-testid="wall-diff" />{{ t('ad.th.w.diff') }}</label>
          </div>
          <div v-if="!runs.length" class="muted small">{{ t('ad.th.w.none') }}</div>
          <div class="th-wall">
            <figure v-for="r in runs" :key="r.shot" :class="{ bad: r.found.length }" data-testid="wall-shot">
              <a :href="shotURL(showDiff && r.diffShot ? r.diffShot : r.shot)" target="_blank" rel="noopener">
                <img :src="shotURL(showDiff && r.diffShot ? r.diffShot : r.shot)" :alt="`${r.fixture} ${r.device} ${r.preset}`" loading="lazy" /></a>
              <figcaption class="small">{{ r.fixture }} · {{ deviceName(r.device) }} · {{ r.preset }}<template v-if="r.blocks"> · {{ t('ad.th.w.blocks') }}</template>
                <span v-if="r.diff != null && r.diff > 0" class="tag warn">{{ t('ad.th.w.diff_n', { p: r.diff }) }}</span>
                <span v-for="(f, i) in r.found" :key="i" class="tag bad" :title="f.text">{{ f.rule }}</span></figcaption>
            </figure>
          </div>
        </div>

        <!-- ③ a person's look -->
        <div class="card stack" data-testid="theme-review">
          <h2 style="margin:0">{{ t('ad.th.s3') }}</h2>
          <small class="muted">{{ t('ad.th.s3_hint') }}</small>
          <div v-if="live.reviewed_at" class="small" data-testid="theme-reviewed">
            {{ t('ad.th.reviewed', { who: live.reviewed_by, at: fmt(live.reviewed_at), r: t('ad.th.rv.' + live.review) }) }}</div>
          <div v-for="c in checks" :key="c" class="th-check" :data-check="c" data-testid="theme-check">
            <div><span class="tag">{{ c }}</span> {{ t('ad.th.c.' + c) }}</div>
            <div class="row wrap" style="gap:10px">
              <label class="row small" style="gap:4px"><input v-model="review.mark[c]" type="radio" value="ok" :name="'ck-' + c" data-testid="check-ok" />{{ t('ad.th.c.ok') }}</label>
              <label class="row small" style="gap:4px"><input v-model="review.mark[c]" type="radio" value="problem" :name="'ck-' + c" data-testid="check-problem" />{{ t('ad.th.c.problem') }}</label>
              <input v-if="review.mark[c] === 'problem'" v-model="review.what[c]" class="grow" maxlength="500" :placeholder="t('ad.th.c.what')" data-testid="check-what" />
            </div>
          </div>
          <label class="stack" style="gap:2px"><small>{{ t('ad.th.note') }}</small><textarea v-model="review.note" rows="3" maxlength="2000" data-testid="review-note"></textarea></label>
          <div v-if="nProblems >= 3" class="banner warn" data-testid="review-three">{{ t('ad.th.three', { n: nProblems }) }}</div>
          <div class="row wrap" style="gap:8px">
            <button class="btn primary" :disabled="busy || !canPass" :title="canPass ? '' : t('ad.th.pass_need')" data-testid="review-pass" @click="decide(true)">{{ t('ad.th.pass') }}</button>
            <button class="btn" :disabled="busy || !canReturn" data-testid="review-return" @click="decide(false)">{{ t('ad.th.return') }}</button>
            <small v-if="!canPass" class="muted">{{ t('ad.th.pass_need') }}</small>
          </div>
        </div>
      </template>

      <!-- trial -->
      <div class="card stack" data-testid="theme-trial">
        <h2 style="margin:0">{{ t('ad.th.tr') }}</h2>
        <small class="muted">{{ t('ad.th.tr_hint', { d: trialDays }) }}</small>
        <table v-if="d.trials.length" class="data small">
          <thead><tr><th>{{ t('ad.th.tr_store') }}</th><th>{{ t('ad.th.tr_trade') }}</th><th>{{ t('ad.th.tr_from') }}</th>
            <th>{{ t('ad.th.tr_until', { d: trialDays }) }}</th><th></th><th></th></tr></thead>
          <tbody><tr v-for="s in d.trials" :key="s.branch_id" data-testid="trial-store">
            <td>{{ s.name }}</td><td>{{ trade(s.business_type) }}</td><td>{{ day(s.started_at) }}</td><td>{{ day(s.ends_at) }}</td>
            <td><span class="tag" :class="s.uses ? 'ok' : ''">{{ s.uses ? t('ad.th.tr_uses') : t('ad.th.tr_not_yet') }}</span></td>
            <td><button class="btn link small" :disabled="busy" data-testid="trial-end" @click="endTrial(s.branch_id, s.name)">{{ t('ad.th.tr_end') }}</button></td></tr></tbody>
        </table>
        <div v-else class="small muted">{{ t('ad.th.tr_none') }}</div>
        <div v-if="d.state === 'trial' && tc" class="th-tc small" data-testid="trial-checks">
          <b>{{ t('ad.th.tc.title') }}</b>
          <template v-if="d.week.opens">
            <div :class="{ 'bad-t': tc.bad === false }">{{ mark(tc.bad) }} {{ t('ad.th.tc.bad', { p: (tc.bad ? pctDown : pct)(bad(d.week), d.week.opens) }) }}</div>
            <div :class="{ 'bad-t': tc.conv === false }">{{ mark(tc.conv) }} {{ t('ad.th.tc.conv', { p: pct(d.week.checkouts, d.week.adds) || '—', c: pct(d.classic_week.checkouts, d.classic_week.adds) || '—' }) }}</div>
            <div :class="{ 'bad-t': tc.p75 === false }">{{ mark(tc.p75) }} {{ t('ad.th.tc.p75', { s: seconds(d.week.p75_ms) || '—' }) }}</div>
          </template>
          <div v-else class="muted">{{ t('ad.th.tc.none') }}</div>
          <div class="muted">{{ t('ad.th.tc.hint') }}</div>
        </div>
        <div v-if="d.state === 'listed'" class="small muted">{{ t('ad.th.tr_listed') }}</div>
        <div v-else-if="d.state === 'blocked'" class="small muted" data-testid="trial-blocked">{{ t('ad.th.tr_blocked') }}</div>
        <div v-else-if="!canTrial" class="small muted">{{ t('ad.th.tr_need') }}</div>
        <template v-else>
          <input v-model="q" :placeholder="t('ad.th.tr_find')" data-testid="trial-find" @focus="!found.length && find()" />
          <div v-if="found.length" class="th-found">
            <label v-for="c in found" :key="c.branch_id" class="row small" style="gap:6px" :class="{ muted: !c.fits || c.trial }" data-testid="trial-candidate">
              <input type="checkbox" :checked="isPicked(c.branch_id)" :disabled="!c.fits || c.trial" @change="pick(c)" />
              <span class="grow">{{ c.name }} <span class="muted">· {{ c.merchant_name }}</span></span>
              <span class="muted">{{ trade(c.business_type) }}</span>
              <span v-if="c.volunteer" class="tag ok" data-testid="trial-volunteer">{{ t('ad.th.tr_vol') }}</span>
              <span v-if="c.trial" class="tag info">{{ t('ad.th.tr_on') }}</span>
              <span v-else-if="!c.fits" class="tag">{{ t('ad.th.tr_unfit') }}</span></label>
          </div>
          <div v-if="pickedElsewhere.length" class="row wrap small" style="gap:6px" data-testid="trial-picked">
            <span class="muted">{{ t('ad.th.tr_picked') }}</span>
            <span v-for="c in pickedElsewhere" :key="c.branch_id" class="tag">{{ c.name }}
              <button type="button" class="btn link small" :title="t('ad.th.tr_unpick')" :aria-label="t('ad.th.tr_unpick')" data-testid="trial-unpick" @click="pick(c)">×</button></span>
          </div>
          <div class="row wrap" style="gap:8px">
            <button class="btn primary small" :disabled="busy || !picked.length" data-testid="trial-add" @click="addTrial">{{ t('ad.th.tr_add', { n: picked.length }) }}</button>
            <small class="muted">{{ t('ad.th.tr_mix', pickedMix) }}</small></div>
        </template>
      </div>

      <AdminThemePresets :d="d" @changed="presetChanged" />

      <!-- versions -->
      <div class="card stack" data-testid="theme-versions">
        <h2 style="margin:0">{{ t('ad.th.versions') }}</h2>
        <div v-for="v in d.versions" :key="v.id" class="row wrap small" style="gap:8px" data-testid="theme-version">
          <b>{{ v.version }}</b><span v-if="v.live" class="tag info">{{ t('ad.th.v.live') }}</span>
          <span class="tag" :class="v.review === 'passed' ? 'ok' : v.review === 'returned' ? 'bad' : 'warn'">{{ t('ad.th.rv.' + v.review) }}</span>
          <span class="muted">{{ t('ad.th.v.seen', { at: fmt(v.seen_at) }) }}</span>
          <span v-if="v.reviewed_by" class="muted">· {{ v.reviewed_by }}</span>
          <span v-if="v.note" class="th-note">“{{ v.note }}”</span>
        </div>
        <div v-if="!live" class="small muted">{{ t('ad.th.old', { v: d.version }) }}</div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.th-shot { width: 240px; max-width: 100%; aspect-ratio: 4 / 3; object-fit: cover; border-radius: 8px; border: 1px solid var(--line, #e5e7eb); }
.th-wall { display: grid; grid-template-columns: repeat(auto-fill, minmax(180px, 1fr)); gap: 12px; }
.th-wall figure { margin: 0; border: 1px solid var(--line, #e5e7eb); border-radius: 8px; overflow: hidden; background: #fff; }
.th-wall figure.bad { border-color: #c92a2a; box-shadow: 0 0 0 1px #c92a2a; }
.th-wall img { display: block; width: 100%; height: 220px; object-fit: cover; object-position: top; background: #f1f3f5; }
.th-wall figcaption { padding: 6px 8px; display: flex; flex-wrap: wrap; gap: 4px; align-items: center; }
.th-check { display: grid; gap: 6px; padding: 8px 0; border-top: 1px solid var(--line, #eef0f2); }
.th-found { max-height: 260px; overflow: auto; border: 1px solid var(--line, #e5e7eb); border-radius: 8px; padding: 6px 10px; display: grid; gap: 4px; }
.th-note { color: #495057; }
.th-tc { display: grid; gap: 4px; padding: 8px 10px; background: #f8f9fa; border-radius: 8px; }
.bad-t { color: #c92a2a; font-weight: 600; }
.grow { flex: 1; }
.th-pick { width: auto; min-width: 140px; }
</style>

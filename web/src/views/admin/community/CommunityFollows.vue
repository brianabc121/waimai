<script setup lang="ts">
// "社区 → 关注" (docs/FOLLOW_DESIGN.md §15, mockup 09). Three tabs:
// 可疑: accounts whose new followers look made up (没问题 / 认定刷粉, taken
// back later), those reported for following to pester (不处理 / 7 or 30 days
// without following), and who is kept out of "推荐关注";
// 设置: the limits, what "推荐" mixes in, what looks made up, the switch
// "暂停新的关注", and the record of every change;
// 数据: how much is followed and what it brings. The platform reads the
// numbers and never writes them (GS84).
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { t } from '../../../i18n'
import { communityError } from '../../../posts'
import { latest } from '../../../retry'
import TrendLines from '../../feed/TrendLines.vue'
import { loadCommunity } from '../monitor'
import { ago, fmtDateTime } from '../util'
import { fullDays, lastPart, typedSince } from './heatForm'
import {
  FOLLOW_STOP_DAYS, RULE_FIELDS, decideFollowReport, decideSuspect, followData, followReports, followRules, followScan, followSuspect, followSuspects, followSweep,
  saveFollowRules, setUnsuggested, undoSuspect, unsuggested,
  type FollowChange, type FollowData, type FollowDiff, type FollowReport, type FollowRules, type FollowRulesPage, type FollowSuspect, type SuspectFan, type Unsuggested,
} from './followAdmin'

const tab = ref<'suspect' | 'rules' | 'data'>('suspect')
const error = ref(''), note = ref(''), busy = ref(false)
const fail = (e: unknown) => { error.value = communityError(e) }
// what went wrong reading a part of the page: said until that part is read (review bea0966 F30b-22)
const unread = reactive({ sus: '', rest: '', rules: '', data: '' })
const shownError = computed(() => error.value || unread.sus || unread.rest || unread.rules || unread.data)
async function reading(part: keyof typeof unread, f: () => Promise<void>) {
  try { await f(); unread[part] = '' } catch (e) { unread[part] = communityError(e) }
}
async function run(f: () => Promise<string | void>) {
  busy.value = true; error.value = ''; note.value = ''
  try { const msg = await f(); if (msg) note.value = msg } catch (e) { fail(e) } finally { busy.value = false }
}
const face = (f: { name: string; handle?: string; slug?: string }) => f.name || f.handle || f.slug || '—'
const link = (f: { kind: string; handle?: string; slug?: string }) => f.kind === 'brand' ? (f.slug ? '/mall/s/' + f.slug : '') : f.handle ? '/u/' + f.handle : ''
const daysSince = (iso: string) => Math.max(0, Math.floor((Date.now() - new Date(iso).getTime()) / 86400000))
const joined = (iso: string, store = false) => { const n = daysSince(iso); return n ? t(store ? 'ad.fo.opened_days' : 'ad.fo.joined_days', { n }) : t(store ? 'ad.fo.opened_today' : 'ad.fo.joined_today') }
const pct = (a: number, b: number) => b > 0 ? (Math.round(a * 1000 / b) / 10) + '%' : '—'

// ---- 数据: read once for the line under the title, again when the tab opens ----
const data = ref<FollowData | null>(null)
const loadData = () => reading('data', async () => { data.value = await followData() })
const week = computed(() => fullDays(data.value?.days ?? [], 7))
const avg = (k: 'new' | 'gone' | 'opens') => { const w = week.value; return w.length ? Math.round(w.reduce((s, d) => s + d[k], 0) / w.length) : 0 }
const trend = computed(() => (data.value?.days ?? []).map(d => ({ day: d.day, a: d.new, b: d.gone })))
const byDay = ref(false)

// ---- 可疑 ----
const view = ref<'open' | 'done'>('open')
const sus = ref<FollowSuspect[]>([]), waiting = ref(0)
const reports = ref<FollowReport[]>([]), out = ref<Unsuggested[]>([])
const notes = reactive<Record<number, string>>({})
const turn = latest()
async function loadSus() {
  const mine = turn.next()
  try {
    const l = await followSuspects(view.value)
    if (!mine()) return
    sus.value = l.rows ?? []; waiting.value = l.open; unread.sus = ''
  } catch (e) { if (mine()) unread.sus = communityError(e) }
}
const loadRest = () => reading('rest', async () => { [reports.value, out.value] = await Promise.all([followReports(), unsuggested()]) })
// what the menu's number counts changed
const recount = () => { void loadCommunity().catch(() => {}) }
watch(view, () => { shown.value = 0; void loadSus() })

const shown = ref(0), sample = ref<SuspectFan[]>([])
async function toggle(s: FollowSuspect) {
  if (shown.value === s.id) { shown.value = 0; return }
  error.value = ''
  try {
    const one = await followSuspect(s.id)
    sample.value = one.sample ?? []; shown.value = s.id
  } catch (e) { fail(e) }
}
const fakeDays = computed(() => page.value?.rules.fake_days ?? 30)
const whyText = (s: FollowSuspect) => s.why === 'mutual' ? t('ad.fo.why_mutual', { n: s.fresh + 1 })
  : t('ad.fo.why_surge', { pct: Math.round(s.hollow * 100 / Math.max(1, s.fresh)), hollow: s.hollow, fresh: s.fresh, young: s.young, days: page.value?.rules.new_days ?? 7 })
const usual = (s: FollowSuspect) => s.usual > 0 ? t('ad.fo.usual', { n: s.usual < 10 ? Math.round(s.usual * 10) / 10 : Math.round(s.usual) }) : t('ad.fo.usual_none')
const decide = (s: FollowSuspect, verdict: 'ok' | 'fake') => {
  if (verdict === 'fake' && !confirm(t('ad.fo.fake_confirm', { name: face(s.face), n: s.fans, days: fakeDays.value }))) return
  void run(async () => { await decideSuspect(s.id, verdict, (notes[s.id] ?? '').trim()); delete notes[s.id]; shown.value = 0; await loadSus(); await loadRest(); recount() })
}
const undo = (s: FollowSuspect) => {
  if (!confirm(t('ad.fo.undo_confirm', { name: face(s.face) }))) return
  // an appeal that waited is over with it: the menu's number too
  void run(async () => { await undoSuspect(s.id); await loadSus(); await loadRest(); recount() })
}
const scan = () => run(async () => { const r = await followScan(); await loadSus(); recount(); return t('ad.fo.scan_done', { n: r.found }) })
const decideReport = (r: FollowReport, days: number) => {
  if (days && !confirm(t('ad.fo.rep_confirm', { name: face(r.face), n: days }))) return
  void run(async () => { await decideFollowReport(r.case_id, days, ''); await loadRest(); recount() })
}
const add = reactive({ kind: 'person' as 'person' | 'store', key: '' })
const keepOut = () => run(async () => { await setUnsuggested(add.kind, lastPart(add.key), true); add.key = ''; await loadRest() })
const letBack = (u: Unsuggested) => run(async () => { await setUnsuggested(u.kind, (u.kind === 'store' ? u.face.slug : u.face.handle) ?? '', false, u.brand_id || u.customer_id); await loadRest() })

// ---- 设置 ----
const page = ref<FollowRulesPage | null>(null), r = ref<FollowRules | null>(null)
const savedJSON = ref(''), saved = ref(false)
const dirty = computed(() => !!r.value && JSON.stringify(r.value) !== savedJSON.value)
function take(p: FollowRulesPage) {
  page.value = p
  r.value = JSON.parse(JSON.stringify(p.rules))
  savedJSON.value = JSON.stringify(p.rules)
}
const loadRules = () => reading('rules', async () => { take(await followRules()) })
const fields = (part: 'limit' | 'feed' | 'guard') => RULE_FIELDS.filter(f => f.part === part)
// what the server would refuse is said here first, by the field's own name
function wrong(x: FollowRules): string {
  for (const f of RULE_FIELDS) {
    const v = x[f.k]
    if (!Number.isInteger(v) || v < f.min || v > f.max) return t('ad.fo.err_number', { name: t('ad.fo.f.' + f.k), min: f.min, max: f.max })
  }
  return x.new_day > x.day ? t('ad.fo.err_new_day') : ''
}
async function save() {
  if (!r.value) return
  saved.value = false; note.value = ''
  const bad = wrong(r.value)
  if (bad) { error.value = bad; return }
  // nobody follows anyone new from the moment it is saved: asked first
  if (r.value.paused && !page.value?.rules.paused && !confirm(t('ad.fo.paused_confirm'))) return
  busy.value = true; error.value = ''
  const sent: FollowRules = JSON.parse(JSON.stringify(r.value))
  try {
    await saveFollowRules(sent)
    const p = await followRules(), now: FollowRules = JSON.parse(JSON.stringify(r.value))
    take(p)
    // what was typed while it was saving stays, and is to be saved yet (review bea0966 F30b-25)
    r.value = typedSince(now, sent, r.value)
    saved.value = true
  } catch (e) { fail(e) } finally { busy.value = false }
}
const reset = () => { if (r.value && page.value) r.value = { ...JSON.parse(JSON.stringify(page.value.defaults)), paused: r.value.paused } }
const val = (d: FollowDiff, v: unknown) => d.k === 'paused' ? (v ? t('ad.fo.on') : t('ad.fo.off')) : String(v)
const logLine = (c: FollowChange) => c.changes.map(d => t('ad.fo.log_line', { name: d.k === 'paused' ? t('ad.fo.paused') : t('ad.fo.f.' + d.k), from: val(d, d.from), to: val(d, d.to) })).join('；')
// only when it last went out is read again: what is on the form and not saved
// was thrown away (review bea0966 F30b-1)
const sweep = () => run(async () => {
  const n = (await followSweep()).sent, p = await followRules()
  if (page.value) page.value.swept_at = p.swept_at
  return t('ad.fo.sweep_done', { n })
})

watch(tab, v => {
  error.value = ''; note.value = ''; saved.value = false
  if (v === 'data') void loadData()
  if (v === 'suspect') { void loadSus(); void loadRest() }
})
onMounted(() => { void loadSus(); void loadRest(); void loadRules(); void loadData() })
</script>

<template>
  <div class="page cyf" data-testid="community-follows">
    <p v-if="data" class="muted small sum" data-testid="cyf-sum">{{ t('ad.fo.sum', { n: (data.people + data.stores).toLocaleString(), stores: data.stores.toLocaleString(), people: data.people.toLocaleString(), who: data.followers.toLocaleString() }) }}</p>
    <div class="head">
      <div class="seg light tabs">
        <button type="button" :class="{ on: tab === 'suspect' }" data-testid="cyf-tab-suspect" @click="tab = 'suspect'">{{ t('ad.fo.tab_suspect') }}<span v-if="waiting + reports.length" class="n" data-testid="cyf-waiting">{{ waiting + reports.length }}</span></button>
        <button type="button" :class="{ on: tab === 'rules' }" data-testid="cyf-tab-rules" @click="tab = 'rules'">{{ t('ad.fo.tab_rules') }}</button>
        <button type="button" :class="{ on: tab === 'data' }" data-testid="cyf-tab-data" @click="tab = 'data'">{{ t('ad.fo.tab_data') }}</button>
      </div>
      <span v-if="page?.rules.paused" class="tag bad" data-testid="cyf-paused-now">{{ t('ad.fo.paused_on') }}</span>
      <span v-if="tab === 'rules' && dirty" class="tag warn" data-testid="cyf-dirty">{{ t('ad.fo.dirty') }}</span>
      <span class="grow"></span>
      <template v-if="tab === 'rules' && r">
        <span v-if="saved && !dirty" class="small ok" data-testid="cyf-saved">✓ {{ t('ad.fo.saved') }}</span>
        <button type="button" class="btn primary" :disabled="busy || !dirty" data-testid="cyf-save" @click="save">{{ t('ad.fo.save') }}</button>
      </template>
    </div>
    <div v-if="shownError" class="banner bad" data-testid="cyf-error">{{ shownError }}</div>
    <div v-if="note" class="banner ok" data-testid="cyf-note">{{ note }}</div>

    <!-- 可疑 -->
    <template v-if="tab === 'suspect'">
      <div class="card" data-testid="cyf-suspects">
        <div class="chead">
          <h3>{{ t('ad.fo.sus') }}</h3>
          <span v-if="waiting" class="tag warn">{{ t('ad.fo.sus_wait', { n: waiting }) }}</span>
          <small class="muted">{{ t('ad.fo.sus_hint') }}</small>
          <span class="grow"></span>
          <div class="seg light">
            <button type="button" :class="{ on: view === 'open' }" data-testid="cyf-view-open" @click="view = 'open'">{{ t('ad.fo.sus_open') }}</button>
            <button type="button" :class="{ on: view === 'done' }" data-testid="cyf-view-done" @click="view = 'done'">{{ t('ad.fo.sus_done') }}</button>
          </div>
          <button type="button" class="btn small" :disabled="busy" :title="t('ad.fo.scan_hint')" data-testid="cyf-scan" @click="scan">{{ t('ad.fo.scan') }}</button>
        </div>
        <p v-if="!sus.length" class="muted small none" data-testid="cyf-sus-none">{{ view === 'open' ? t('ad.fo.none') : t('ad.fo.none_done') }}</p>
        <div v-else class="scroll">
          <table class="tbl">
            <thead><tr><th>{{ t('ad.fo.c_who') }}</th><th>{{ t('ad.fo.c_change') }}</th><th>{{ t('ad.fo.c_why') }}</th><th>{{ view === 'open' ? '' : t('ad.fo.c_state') }}</th></tr></thead>
            <tbody>
              <template v-for="s in sus" :key="s.id">
                <tr data-testid="cyf-sus" :data-id="s.id" :data-kind="s.kind" :data-why="s.why" :data-status="s.status" :data-who="s.kind === 'store' ? s.face.slug : s.face.handle">
                  <td>
                    <span class="who"><a v-if="link(s.face)" :href="link(s.face)" target="_blank" rel="noopener"><b>{{ face(s.face) }}</b></a><b v-else>{{ face(s.face) }}</b>
                      <span v-if="s.kind === 'store'" class="tag">{{ t('ad.fo.store') }}</span></span>
                    <small class="muted">{{ joined(s.joined, s.kind === 'store') }} · {{ t('ad.fo.now', { n: s.followers }) }}</small>
                  </td>
                  <td><b data-testid="cyf-sus-fresh">{{ t('ad.fo.fresh', { n: s.fresh }) }}</b><!-- what a day brings before was not counted of one listed for following each other (review bea0966 F30b-4) -->
                    <small v-if="s.why === 'surge'" class="muted" data-testid="cyf-sus-usual">{{ usual(s) }}</small></td>
                  <td class="wrap"><span data-testid="cyf-sus-why">{{ whyText(s) }}</span>
                    <small><button type="button" class="lk" data-testid="cyf-sus-sample" @click="toggle(s)">{{ shown === s.id ? t('ad.fo.sample_hide') : t('ad.fo.sample') }}</button></small></td>
                  <td v-if="s.status === 'open'">
                    <div class="ops">
                      <input v-model="notes[s.id]" maxlength="300" :placeholder="t('ad.fo.note_ph')" :aria-label="t('ad.fo.note_ph')" data-testid="cyf-sus-note" />
                      <button type="button" class="btn small" :disabled="busy" data-testid="cyf-sus-ok" @click="decide(s, 'ok')">{{ t('ad.fo.ok') }}</button>
                      <button type="button" class="btn small primary" :disabled="busy" data-testid="cyf-sus-fake" @click="decide(s, 'fake')">{{ t('ad.fo.fake') }}</button>
                    </div>
                  </td>
                  <td v-else class="wrap">
                    <span class="tag" :class="s.status === 'fake' ? 'bad' : s.status === 'ok' ? 'ok' : ''" data-testid="cyf-sus-state">{{ t('ad.fo.st.' + s.status, { n: s.fans }) }}</span>
                    <small class="muted">{{ t('ad.fo.st_by', { who: s.by || '—', t: fmtDateTime(s.decided_at ?? null) }) }}<template v-if="s.note"> · {{ s.note }}</template></small>
                    <small v-if="s.appeal" data-testid="cyf-sus-appeal">{{ t('ad.fo.appeal.' + s.appeal) }}</small>
                    <button v-if="s.status === 'fake'" type="button" class="btn small" :disabled="busy" data-testid="cyf-sus-undo" @click="undo(s)">{{ t('ad.fo.undo') }}</button>
                  </td>
                </tr>
                <tr v-if="shown === s.id" class="sub" data-testid="cyf-sample">
                  <td colspan="4" class="wrap">
                    <p class="muted small">{{ t('ad.fo.sample_hint') }}</p>
                    <p v-if="!sample.length" class="muted small">{{ t('ad.fo.sample_none') }}</p>
                    <div class="fans">
                      <span v-for="(f, i) in sample" :key="i" class="fan" data-testid="cyf-fan" :data-hollow="f.hollow">
                        <a v-if="link(f.face)" :href="link(f.face)" target="_blank" rel="noopener">{{ face(f.face) }}</a><template v-else>{{ face(f.face) }}</template>
                        <small class="muted">{{ joined(f.joined) }} · {{ f.hollow ? t('ad.fo.fan_hollow') : t('ad.fo.fan_real') }} · {{ f.at ? t('ad.fo.fan_at', { t: ago(f.at) }) : t('ad.fo.fan_gone') }}</small>
                      </span>
                    </div>
                  </td>
                </tr>
              </template>
            </tbody>
          </table>
        </div>
        <p class="note small">{{ t('ad.fo.fake_hint', { days: fakeDays }) }}</p>
      </div>

      <div class="card" data-testid="cyf-reports">
        <div class="chead"><h3>{{ t('ad.fo.rep') }}</h3><span v-if="reports.length" class="tag warn">{{ reports.length }}</span></div>
        <p v-if="!reports.length" class="muted small none" data-testid="cyf-rep-none">{{ t('ad.fo.rep_none') }}</p>
        <div v-else class="scroll">
          <table class="tbl">
            <thead><tr><th>{{ t('ad.fo.c_who') }}</th><th>{{ t('ad.fo.c_did') }}</th><th></th></tr></thead>
            <tbody>
              <tr v-for="x in reports" :key="x.case_id" data-testid="cyf-rep" :data-case="x.case_id" :data-who="x.face.handle">
                <td>
                  <span class="who"><a v-if="link(x.face)" :href="link(x.face)" target="_blank" rel="noopener"><b>{{ face(x.face) }}</b></a><b v-else>{{ face(x.face) }}</b></span>
                  <small><router-link :to="{ path: '/admin/community/people', query: { id: String(x.customer_id) } }">{{ t('ad.fo.person') }}</router-link></small>
                </td>
                <td class="wrap">
                  <span data-testid="cyf-rep-line">{{ t('ad.fo.rep_line', { again: x.again, follows: x.follows, n: x.reports }) }}</span>
                  <small v-for="(n, i) in x.notes" :key="i" class="muted">“{{ n }}”</small>
                  <small v-if="x.stopped_until" class="warnt">{{ t('ad.fo.rep_stopped', { t: fmtDateTime(x.stopped_until) }) }}</small>
                  <small v-if="x.others" class="muted">{{ t('ad.fo.rep_others', { n: x.others }) }}</small>
                </td>
                <td>
                  <div class="ops">
                    <button type="button" class="btn small" :disabled="busy" data-testid="cyf-rep-keep" @click="decideReport(x, 0)">{{ t('ad.fo.rep_keep') }}</button>
                    <button v-for="n in FOLLOW_STOP_DAYS" :key="n" type="button" class="btn small" :class="{ primary: n === 30 }" :disabled="busy" :data-testid="'cyf-rep-stop-' + n" @click="decideReport(x, n)">{{ t('ad.fo.rep_stop', { n }) }}</button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <div class="card" data-testid="cyf-unsuggested">
        <div class="chead"><h3>{{ t('ad.fo.uns') }}</h3><small class="muted">{{ t('ad.fo.uns_hint') }}</small></div>
        <form class="addrow" @submit.prevent="keepOut">
          <select v-model="add.kind" data-testid="cyf-uns-kind"><option value="person">{{ t('ad.fo.uns_person') }}</option><option value="store">{{ t('ad.fo.uns_store') }}</option></select>
          <input v-model="add.key" maxlength="80" :placeholder="add.kind === 'store' ? t('ad.fo.uns_key_store') : t('ad.fo.uns_key_person')" :aria-label="add.kind === 'store' ? t('ad.fo.uns_key_store') : t('ad.fo.uns_key_person')" data-testid="cyf-uns-key" />
          <button class="btn small" :disabled="busy || !add.key.trim()" data-testid="cyf-uns-add">{{ t('ad.fo.uns_add') }}</button>
        </form>
        <p v-if="!out.length" class="muted small none" data-testid="cyf-uns-none">{{ t('ad.fo.uns_none') }}</p>
        <div v-for="(u, i) in out" :key="i" class="urow" data-testid="cyf-uns" :data-who="u.kind === 'store' ? u.face.slug : u.face.handle">
          <span class="who"><a v-if="link(u.face)" :href="link(u.face)" target="_blank" rel="noopener"><b>{{ face(u.face) }}</b></a><b v-else>{{ face(u.face) }}</b>
            <span v-if="u.kind === 'store'" class="tag">{{ t('ad.fo.store') }}</span></span>
          <small class="muted">{{ u.until ? t('ad.fo.uns_until', { t: fmtDateTime(u.until) }) : t('ad.fo.uns_forever') }}</small>
          <span class="grow"></span>
          <button type="button" class="btn small" :disabled="busy" data-testid="cyf-uns-back" @click="letBack(u)">{{ t('ad.fo.uns_back') }}</button>
        </div>
      </div>
    </template>

    <!-- 设置 -->
    <template v-if="tab === 'rules' && r && page">
      <div class="cols">
        <div class="col">
          <div class="card" data-testid="cyf-limits">
            <h3>{{ t('ad.fo.rules') }} <small class="muted">{{ t('ad.fo.rules_hint') }}</small></h3>
            <label v-for="f in fields('limit')" :key="f.k" class="fld">
              <span>{{ t('ad.fo.f.' + f.k) }}<small v-if="f.hint" class="muted">{{ t('ad.fo.h.' + f.k) }}</small></span>
              <input v-model.number="r[f.k]" type="number" :min="f.min" :max="f.max" step="1" :data-testid="'cyf-r-' + f.k" /><em>{{ t('ad.fo.u.' + f.unit) }}</em>
            </label>
          </div>
          <div class="card" data-testid="cyf-pause">
            <label class="fld tick"><span>{{ t('ad.fo.paused') }}<small class="muted">{{ t('ad.fo.paused_hint') }}</small></span>
              <input v-model="r.paused" type="checkbox" data-testid="cyf-r-paused" /></label>
          </div>
        </div>
        <div class="col">
          <div class="card" data-testid="cyf-feed">
            <h3>{{ t('ad.fo.feed') }}</h3>
            <label v-for="f in fields('feed')" :key="f.k" class="fld">
              <span>{{ t('ad.fo.f.' + f.k) }}<small v-if="f.hint" class="muted">{{ t('ad.fo.h.' + f.k) }}</small></span>
              <input v-model.number="r[f.k]" type="number" :min="f.min" :max="f.max" step="1" :data-testid="'cyf-r-' + f.k" /><em>{{ t('ad.fo.u.' + f.unit) }}</em>
            </label>
          </div>
          <div class="card" data-testid="cyf-guard">
            <h3>{{ t('ad.fo.guard') }}</h3>
            <label v-for="f in fields('guard')" :key="f.k" class="fld">
              <span>{{ t('ad.fo.f.' + f.k) }}<small v-if="f.hint" class="muted">{{ t('ad.fo.h.' + f.k) }}</small></span>
              <input v-model.number="r[f.k]" type="number" :min="f.min" :max="f.max" step="1" :data-testid="'cyf-r-' + f.k" /><em>{{ t('ad.fo.u.' + f.unit) }}</em>
            </label>
          </div>
          <div class="card" data-testid="cyf-sweep-card">
            <h3>{{ t('ad.fo.sweep') }}</h3>
            <div class="sweep">
              <span class="small muted">{{ t('ad.fo.sweep_hint') }} <span data-testid="cyf-swept">{{ page.swept_at ? t('ad.fo.sweep_at', { t: ago(page.swept_at) }) : t('ad.fo.sweep_never') }}</span></span>
              <button type="button" class="btn small" :disabled="busy" data-testid="cyf-sweep" @click="sweep">{{ t('ad.fo.sweep_btn') }}</button>
            </div>
          </div>
        </div>
      </div>
      <div class="card" data-testid="cyf-log-card">
        <div class="chead"><h3>{{ t('ad.fo.log') }}</h3><span class="grow"></span>
          <button type="button" class="btn small" :disabled="busy" data-testid="cyf-reset" @click="reset">{{ t('ad.fo.reset') }}</button></div>
        <p v-if="!page.log.length" class="muted small none">{{ t('ad.fo.log_none') }}</p>
        <div v-for="(c, i) in page.log" :key="i" class="logline small" data-testid="cyf-log"><span class="muted">{{ fmtDateTime(c.at) }}</span><span><b>{{ c.by }}</b> {{ logLine(c) }}</span></div>
      </div>
    </template>

    <!-- 数据 -->
    <template v-if="tab === 'data' && data">
      <div class="tiles" data-testid="cyf-tiles">
        <div class="tile" data-testid="cyf-t-total"><b>{{ (data.people + data.stores).toLocaleString() }}</b><span>{{ t('ad.fo.d.total') }}</span>
          <small>{{ t('ad.fo.d.total_sub', { stores: data.stores.toLocaleString(), people: data.people.toLocaleString() }) }}</small></div>
        <div class="tile" data-testid="cyf-t-new"><b>{{ avg('new').toLocaleString() }}</b><span>{{ t('ad.fo.d.new') }}</span>
          <small>{{ t('ad.fo.d.new_sub', { gone: avg('gone').toLocaleString() }) }}</small></div>
        <div class="tile" data-testid="cyf-t-opens"><b>{{ avg('opens').toLocaleString() }}</b><span>{{ t('ad.fo.d.opens') }}</span>
          <small>{{ t('ad.fo.d.opens_sub') }}</small></div>
        <div class="tile" data-testid="cyf-t-rate"><b>{{ pct(data.mix_opens, data.mix_views) }}</b><span>{{ t('ad.fo.d.rate') }}</span>
          <small>{{ data.mix_views ? t('ad.fo.d.rate_n', { views: data.mix_views.toLocaleString(), opens: data.mix_opens.toLocaleString() }) : t('ad.fo.d.none') }}</small>
          <small>{{ t('ad.fo.d.rate_sub', { pct: pct(data.other_opens, data.other_views) }) }}</small></div>
        <div class="tile" data-testid="cyf-t-ordered"><b>{{ data.ordered.toLocaleString() }}</b><span>{{ t('ad.fo.d.ordered') }}</span>
          <small>{{ data.store_follows ? t('ad.fo.d.ordered_sub', { n: data.store_follows.toLocaleString(), pct: pct(data.ordered, data.store_follows) }) : t('ad.fo.d.none') }}</small></div>
      </div>
      <div class="card chart" data-testid="cyf-chart">
        <h3>{{ t('ad.fo.d.chart') }} <small class="muted">{{ t('ad.fo.d.days') }}</small></h3>
        <TrendLines :days="trend" :a-label="t('ad.fo.d.c_new')" :b-label="t('ad.fo.d.c_gone')" :day-label="t('ad.fo.d.c_day')"
          :table-label="t('ad.fo.d.table')" :chart-label="t('ad.fo.d.as_chart')" :title="t('ad.fo.d.chart')" />
      </div>
      <div class="card">
        <div class="chead"><h3>{{ t('ad.fo.d.by_day') }}</h3><small class="muted">{{ t('ad.fo.d.days') }}</small><span class="grow"></span>
          <button type="button" class="btn small" data-testid="cyf-by-day" @click="byDay = !byDay">{{ byDay ? t('ad.fo.sample_hide') : t('ad.fo.d.table') }}</button></div>
        <div v-if="byDay" class="scroll">
          <table class="tbl nums" data-testid="cyf-days">
            <thead><tr><th>{{ t('ad.fo.d.c_day') }}</th><th>{{ t('ad.fo.d.c_new') }}</th><th>{{ t('ad.fo.d.c_gone') }}</th><th>{{ t('ad.fo.d.c_opens') }}</th><th>{{ t('ad.fo.d.c_views') }}</th><th>{{ t('ad.fo.d.c_mix') }}</th></tr></thead>
            <tbody><tr v-for="d in [...data.days].reverse()" :key="d.day" :data-day="d.day"><td>{{ d.day }}</td><td>{{ d.new }}</td><td>{{ d.gone }}</td><td>{{ d.opens }}</td><td>{{ d.mix_views }}</td><td>{{ d.mix_opens }}</td></tr></tbody>
          </table>
        </div>
        <p class="small muted fk" data-testid="cyf-fake-n">{{ t('ad.fo.d.fake', { n: data.fake.toLocaleString(), stopped: data.stopped.toLocaleString() }) }}</p>
      </div>
      <p class="note small" data-testid="cyf-lock">{{ t('ad.fo.d.lock') }}</p>
    </template>
  </div>
</template>

<style scoped>
.cyf { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; max-width: 1280px; }
.sum { margin: 0; }
.head, .chead { display: flex; flex-wrap: wrap; gap: 8px 12px; align-items: center; }
.chead { margin-bottom: 8px; }
.grow { flex: 1; min-width: 0; }
.ok { color: var(--ok); }
h3 { margin: 0; font-size: 15px; }
h3 small { font-weight: 400; font-size: 12px; margin-inline-start: 6px; }
.card > h3 { margin-bottom: 10px; }
.tabs .n { display: inline-block; min-width: 18px; margin-inline-start: 6px; padding: 0 5px; border-radius: 9px; background: #b42318; color: #fff; font-size: 11px; line-height: 18px; text-align: center; }
.none { margin: 6px 0; }
.scroll { overflow-x: auto; }
.tbl { width: 100%; border-collapse: collapse; font-size: 14px; font-variant-numeric: tabular-nums; }
.tbl th, .tbl td { text-align: start; padding: 8px; border-bottom: 1px solid var(--line); white-space: nowrap; vertical-align: top; }
.tbl th { font-weight: 500; color: var(--muted); font-size: 12px; }
.tbl td.wrap { white-space: normal; min-width: 220px; }
.tbl td small { display: block; font-size: 12px; margin-top: 2px; }
.tbl.nums th:not(:first-child), .tbl.nums td:not(:first-child) { text-align: end; }
.tbl tr.sub td { background: #faf8f3; }
.who { display: inline-flex; gap: 6px; align-items: center; }
.who a { color: inherit; }
.ops { display: flex; gap: 6px; justify-content: flex-end; align-items: center; flex-wrap: wrap; }
.ops input { font: inherit; font-size: 13px; padding: 5px 8px; border: 1px solid var(--line); border-radius: 6px; width: 180px; }
.lk { border: 0; background: none; padding: 0; font: inherit; color: var(--brand, #a02c20); cursor: pointer; }
.warnt { color: #8a5a00; }
.fans { display: grid; grid-template-columns: repeat(auto-fill, minmax(260px, 1fr)); gap: 6px 14px; }
.fan { display: grid; gap: 1px; min-width: 0; }
.fan small { font-size: 12px; }
.note { background: #f6f4ee; border-radius: 8px; padding: 8px 10px; margin: 10px 0 0; color: #5d5646; }
.addrow { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; margin-bottom: 8px; }
.addrow select, .addrow input { font: inherit; font-size: 13px; padding: 5px 8px; border: 1px solid var(--line); border-radius: 6px; background: #fff; }
.addrow select { width: auto; flex: none; }
.addrow input { flex: 1; min-width: 200px; max-width: 360px; }
.urow { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; padding: 7px 0; border-top: 1px solid var(--line); }
.cols { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 420px), 1fr)); gap: 12px; align-items: start; }
.col { display: grid; gap: 12px; min-width: 0; }
.fld { display: grid; grid-template-columns: minmax(0, 1fr) 92px 34px; gap: 8px; align-items: center; padding: 8px 0; border-bottom: 1px solid var(--line); }
.fld:last-child { border-bottom: 0; }
.fld span { display: grid; gap: 2px; }
.fld small { font-size: 12px; }
.fld em { font-style: normal; color: var(--muted); font-size: 13px; white-space: nowrap; }
.fld input[type='number'] { font: inherit; padding: 5px 8px; border: 1px solid var(--line); border-radius: 6px; width: 100%; box-sizing: border-box; background: #fff; text-align: end; }
.fld.tick { grid-template-columns: minmax(0, 1fr) auto; }
.fld.tick input { width: 18px; height: 18px; accent-color: var(--brand, #a02c20); }
.sweep { display: flex; flex-wrap: wrap; gap: 8px 12px; align-items: center; justify-content: space-between; }
.logline { display: grid; grid-template-columns: 120px minmax(0, 1fr); gap: 8px; padding: 4px 0; }
.tiles { display: grid; grid-template-columns: repeat(auto-fit, minmax(190px, 1fr)); gap: 10px; }
.tile { background: #fff; border: 1px solid var(--line); border-radius: 12px; padding: 14px 16px; display: grid; gap: 3px; align-content: start; min-width: 0; }
.tile b { font-size: 26px; font-weight: 600; font-variant-numeric: tabular-nums; }
.tile span { font-size: 13px; }
.tile small { font-size: 12px; color: var(--muted); }
.chart { --card: #fff; }
.fk { margin: 8px 0 0; }
</style>

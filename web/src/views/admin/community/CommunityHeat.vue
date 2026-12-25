<script setup lang="ts">
// "热度和跨地区" (docs/PLAZA_HEAT_DESIGN.md §9): the heat's rules, their
// "试算" on the last 30 days by the numbers on the page, saved or not, and
// the posts with a heat taken apart. With the switch on "打开" hot posts are
// read in cities further away (§6): "热门动态" then also says how far each is
// read, lists those waiting for the platform first, and the drawer has the
// platform's hand on a post: let through, hold, keep local, push further
// for a time, give back to its heat, or find its heat made up (§9.3).
// The third part: what each country sets apart (its own tiers, whether hot
// posts cross its border, §6.5), and the posts the platform should look at
// before they go further ("可疑", §10).
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ApiError } from '../../../api'
import { countryName } from '../../../coupons'
import { t } from '../../../i18n'
import { communityError } from '../../../posts'
import { latest } from '../../../retry'
import { loadCommunity } from '../monitor'
import { ago, fmtDateTime } from '../util'
import {
  HEAT_ALL_KM, HEAT_KINDS, HEAT_TOPICS, cleanRules, flagNote, heatPost, heatPosts, heatRules, runHeat, saveHeatRules, setReach, tryHeatRules,
  type HeatChange, type HeatDiff, type HeatPostDetail, type HeatPostList, type HeatPostRow, type HeatRules, type HeatRulesPage, type HeatState, type HeatTry, type ReachIn,
} from './heat'
import { blank, blanks, firstPush, handDays, pushKms, tiersOf } from './heatForm'
import HeatTiers from './HeatTiers.vue'

const tab = ref<'rules' | 'try' | 'posts'>('rules')
const page = ref<HeatRulesPage | null>(null), r = ref<HeatRules | null>(null)
const error = ref(''), saved = ref(false), busy = ref(false)
const savedJSON = ref('')
const dirty = computed(() => !!r.value && JSON.stringify(cleanRules(r.value)) !== savedJSON.value)

// every country with a city has its row on the page; one that sets nothing
// apart is not sent (cleanRules)
function withCountries(rules: HeatRules, list: string[]): HeatRules {
  const out: HeatRules = JSON.parse(JSON.stringify(rules))
  out.countries ??= {}
  for (const cc of list) out.countries[cc] = { tiers: [], out: false, in: false, ...out.countries[cc] }
  return out
}
function take(p: HeatRulesPage) {
  page.value = p
  r.value = withCountries(p.rules, p.countries ?? [])
  savedJSON.value = JSON.stringify(cleanRules(p.rules))
}
async function load() {
  try { take(await heatRules()) } catch (e) { error.value = communityError(e) }
}
onMounted(load)

// boxes emptied and not filled again: nothing is saved or tried until they are
const missing = computed(() => r.value ? blanks(r.value) : 0)

async function save() {
  if (!r.value || missing.value) return
  // switching it on shows posts in other cities at once: asked first
  if (r.value.mode === 'on' && page.value?.rules.mode !== 'on' && !confirm(t('cy.ht.on_confirm'))) return
  busy.value = true; error.value = ''; saved.value = false
  try {
    await saveHeatRules(cleanRules(r.value))
    take(await heatRules())
    saved.value = true
  } catch (e) { error.value = communityError(e) } finally { busy.value = false }
}
function reset() {
  if (!r.value || !page.value) return
  const mode = r.value.mode
  r.value = withCountries(page.value.defaults, page.value.countries ?? [])
  r.value!.mode = mode
  saved.value = false
}
// ---- by country (§6.5) ----
const countryCodes = computed(() => Object.keys(r.value?.countries ?? {}).sort())
const ownTiers = (cc: string) => (r.value?.countries[cc]?.tiers?.length ?? 0) > 0
// its own table starts as a copy of the platform's
function setOwnTiers(cc: string, own: boolean) {
  const c = r.value!.countries[cc]
  c.tiers = own ? JSON.parse(JSON.stringify(r.value!.tiers.length ? r.value!.tiers : page.value!.defaults.tiers)) : []
}
// the borders hot posts cross as the page stands: out of the one, into the other
const crossing = computed(() => {
  const cs = r.value?.countries ?? {}, out: string[] = []
  for (const from of countryCodes.value) for (const to of countryCodes.value) {
    if (from !== to && cs[from].out && cs[to].in) out.push(t('cy.ht.cc_pair', { from: countryName(from), to: countryName(to) }))
  }
  return out
})
function toggleTopic(k: string) {
  const list = r.value!.topics, i = list.indexOf(k)
  if (i >= 0) list.splice(i, 1); else list.push(k)
}
// "第 1 档 = 离这条动态 200 公里内的城市能看到"
const reachNote = computed(() => (r.value?.tiers ?? []).map((x, i) =>
  x.all ? t('cy.ht.reach_all', { n: i + 1 }) : t('cy.ht.reach_km', { n: i + 1, km: 100 + (Number(x.km) || 0) })).join('；'))

// a change of the log in words
function diffText(d: HeatDiff): string {
  const [head, kind] = d.k.split('.')
  if (head === 'countries') return t('cy.ht.d.changed', { k: t('cy.ht.d.countries', { name: countryName(kind) }) })
  const k = head === 'points' ? t('cy.ht.d.points', { k: t('cy.ht.k.' + kind) }) : t('cy.ht.d.' + head)
  if (head === 'tiers' || head === 'topics') return t('cy.ht.d.changed', { k })
  const v = (x: unknown) => head === 'mode' ? t('cy.ht.mode_' + x) : typeof x === 'boolean' ? t(x ? 'cy.ht.d.yes' : 'cy.ht.d.no') : String(x)
  return t('cy.ht.d.fromto', { k, from: v(d.from), to: v(d.to) })
}
const logLine = (c: HeatChange) => c.changes.map(diffText).join('；')

// ---- 试算 ----
const out = ref<HeatTry | null>(null), trying = ref(false), triedJSON = ref(''), allCities = ref(false)
async function runTry() {
  if (!r.value || trying.value || missing.value) return
  const rules = cleanRules(r.value)
  trying.value = true; error.value = ''
  try { out.value = await tryHeatRules(rules); triedJSON.value = JSON.stringify(rules) } catch (e) { out.value = null; triedJSON.value = ''; error.value = communityError(e) } finally { trying.value = false }
}
// the tab tries by itself when the numbers are others (it was tried twice at once)
function goTry() { tab.value = 'try' }
watch(tab, v => {
  error.value = ''
  if (v === 'try' && r.value && triedJSON.value !== JSON.stringify(cleanRules(r.value))) void runTry()
  if (v === 'posts') void loadPosts()
})
const bandTop = computed(() => Math.max(1, ...(out.value?.bands ?? []).map(b => b.posts)))
const bandLabel = (b: { from: number; to: number }) => b.to ? `${b.from}–${b.to - 1}` : t('cy.ht.band_up', { n: b.from })
const share = (n: number) => out.value?.posts ? (n * 100 / out.value.posts).toFixed(n * 100 / out.value.posts < 10 ? 1 : 0) + '%' : '0%'
// the tiers' own numbers, on the rules too once tried with what is on the page
const tierPosts = computed(() => {
  if (!out.value || !r.value || triedJSON.value !== JSON.stringify(cleanRules(r.value))) return null
  return out.value.bands.filter(b => b.tier > 0).map(b => b.posts)
})
const triedTiers = computed(() => triedJSON.value ? (JSON.parse(triedJSON.value) as HeatRules).tiers : [])
const cities = computed(() => allCities.value ? out.value?.cities ?? [] : (out.value?.cities ?? []).slice(0, 12))

// ---- 热门动态 ----
const list = ref<HeatPostList | null>(null), tier = ref(0), country = ref(''), pageNo = ref(1), state = ref<HeatState>('')
// the chip, and the post, picked last win, however late an earlier one answers (review d70f746 F06…F09b-7)
const reads = latest(), opens = latest()
async function loadPosts() {
  const mine = reads.next()
  try {
    const l = await heatPosts(tier.value, country.value, pageNo.value, state.value)
    if (!mine()) return
    list.value = l
    // the last post of the last page was dealt with: the page before it
    if (pageNo.value > lastPage.value) pageNo.value = lastPage.value
  } catch (e) { if (mine()) error.value = communityError(e) }
}
// the chips: all, past the first tier, and (once posts are read further away) by state
const pickAll = () => { tier.value = 0; state.value = '' }
const pickTier = () => { tier.value = 1; state.value = '' }
const pickState = (x: HeatState) => { tier.value = 0; state.value = x }
const on = computed(() => list.value?.rules.mode === 'on')
// the heat worked out now instead of at the worker's next turn
const running = ref(false), ran = ref(-1)
async function runNow() {
  running.value = true; error.value = ''; ran.value = -1
  try { ran.value = (await runHeat()).changed; await loadPosts() } catch (e) { error.value = communityError(e) } finally { running.value = false }
}
watch([tier, country, state], () => { pageNo.value = 1; void loadPosts() })
watch(pageNo, loadPosts)
const lastPage = computed(() => Math.max(1, Math.ceil((list.value?.total ?? 0) / 20)))
// the tier a post is at, of its own country's table
const tierOf = (p: { tier: number; country: string }, rules: HeatRules) => tiersOf(rules, p.country)[p.tier - 1]
function tierText(p: { tier: number; country: string }, rules: HeatRules): string {
  const x = tierOf(p, rules)
  if (!x) return t('cy.ht.below')
  return x.all ? t('cy.ht.would_all') : t('cy.ht.would_km', { km: x.km })
}
const signed = (n: number) => (n > 0 ? '+' : '') + n
// how far a post is read now, in words
function reachText(p: { reach_km: number; reach_all?: boolean }): string {
  return p.reach_all || p.reach_km >= HEAT_ALL_KM ? t('cy.ht.r_all') : p.reach_km > 0 ? t('cy.ht.r_km', { km: p.reach_km }) : t('cy.ht.r_home')
}
// a post the platform is asked about: one that waits to go further, and one
// marked doubtful that nobody looked at yet
const doubtful = (p: { flag?: string; flag_ok?: boolean }) => !!p.flag && !p.flag_ok
const waiting = (p: { wait?: string; flag?: string; flag_ok?: boolean }) => p.wait === 'review' || p.wait === 'new' || p.wait === 'suspect' || doubtful(p)
// "放行" where it waits at a tier; "没问题" where it is only doubtful
const passText = (p: { wait?: string; mode?: string }) => t(p.wait === 'review' || p.wait === 'new' || p.mode === 'held' ? 'cy.ht.pass' : 'cy.ht.pass_ok')
function heatError(e: unknown): string {
  if (e instanceof ApiError) {
    if (e.code === 'HEAT_NOT_WAITING') return t('cy.ht.e_not_waiting')
    if (e.code === 'HEAT_NOT_LIVE') return t('cy.ht.e_not_live')
    if (e.code === 'HEAT_GAMED') return t('cy.ht.e_gamed')
    if (e.code === 'HEAT_FAR_OFF') return t('cy.ht.e_far_off')
    if (e.code === 'HEAT_OFF') return t('cy.ht.e_off')
    if (e.code === 'HEAT_STAYS') return t('cy.ht.e_stays')
  }
  return communityError(e)
}

const cur = ref<HeatPostDetail | null>(null)
async function open(id: number) {
  const mine = opens.next()
  // "done" is of the post it was done to, not of the next one opened
  error.value = ''; closeAct(); act.done = false
  try {
    const p = await heatPost(id)
    if (mine()) cur.value = p
  } catch (e) { if (mine()) error.value = communityError(e) }
}
// a post that is not in the list (no heat yet): by its number, to push it by hand
const findID = ref('')
function find() {
  const id = Number(findID.value)
  if (Number.isInteger(id) && id > 0) void open(id)
}

// ---- the platform's hand on a post (§9.3) ----
// act: the form open in the drawer, or over a row of the list for "不放"
const act = reactive({ id: 0, what: '' as '' | ReachIn['do'], km: 0, all: false, days: 7, date: '', note: '', busy: false, error: '', done: false })
function closeAct() { Object.assign(act, { id: 0, what: '', note: '', error: '', busy: false }) }
function openAct(id: number, what: ReachIn['do'], rules: HeatRules) {
  Object.assign(act, { id, what, ...firstPush(rules.tiers), days: what === 'local' ? 0 : 7, date: '', note: '', error: '', done: false })
}
const dates = computed(() => { void act.what; return handDays(new Date()) })
const needsNote = computed(() => act.what === 'hold' || act.what === 'local' || act.what === 'gamed')
const actReady = computed(() => (!needsNote.value || act.note.trim().length >= 2) && ((act.what !== 'manual' && act.what !== 'local') || act.days !== -1 || !!act.date))
async function doReach(id: number, r: ReachIn) {
  act.busy = true; act.error = ''; error.value = ''
  try {
    const d = await setReach(id, r)
    if (cur.value?.id === id) cur.value = d
    closeAct(); act.done = true
    // the menu's number of posts that wait follows at once
    void loadCommunity().catch(() => { /* the next poll reads it */ })
    if (tab.value === 'posts') await loadPosts()
  } catch (e) { const m = heatError(e); act.error = m; if (!cur.value) error.value = m } finally { act.busy = false }
}
function sendAct() {
  if (!act.id || !act.what || !actReady.value) return
  const r: ReachIn = { do: act.what, note: act.note.trim() }
  if (act.what === 'manual') { r.all = act.all; r.km = act.all ? 0 : act.km }
  if (act.what === 'manual' || act.what === 'local') {
    // a date lasts to the end of that day here
    if (act.days === -1) r.until = new Date(act.date + 'T23:59:59').toISOString(); else r.days = act.days
  }
  void doReach(act.id, r)
}
// a line of the post's record in words
function logText(l: HeatPostDetail['log'][number]): string {
  const by = l.by ?? ''
  switch (l.what) {
    case 'up': return t('cy.ht.d_up', { heat: l.heat, tier: l.tier })
    case 'down': return t(l.tier ? 'cy.ht.d_down' : 'cy.ht.d_down0', { heat: l.heat, tier: l.tier })
    case 'out': return l.reach_km >= HEAT_ALL_KM ? t('cy.ht.l.out_all') : t('cy.ht.l.out', { km: l.reach_km })
    case 'in': return l.reach_km > 0 ? t('cy.ht.l.in', { km: l.reach_km }) : t('cy.ht.l.in0')
    case 'flag': {
      const f = flagNote(l.note ?? '')
      return f.kind ? t('cy.ht.l.flag_' + f.kind, { a: f.a, b: f.b, word: f.word }) : t('cy.ht.l.flag')
    }
    default: return t('cy.ht.l.' + l.what, { by, note: l.note ?? '' })
  }
}
// the last days as a line, 0 at the bottom
const curve = computed(() => {
  const pts = cur.value?.curve ?? []
  if (pts.length < 2) return ''
  const top = Math.max(1, ...pts.map(p => p.heat))
  return pts.map((p, i) => `${(i * 300 / (pts.length - 1)).toFixed(1)},${(56 - p.heat * 52 / top).toFixed(1)}`).join(' ')
})
const num = (v: number) => Number.isInteger(v) ? String(v) : v.toFixed(1)
const who = (p: HeatPostRow | { store: boolean }) => p.store ? t('cy.ht.store') : t('cy.ht.customer')
</script>

<template>
  <div class="page cyh" data-testid="community-heat">
    <div class="head">
      <div class="seg light tabs">
        <button type="button" :class="{ on: tab === 'rules' }" data-testid="cyh-tab-rules" @click="tab = 'rules'">{{ t('cy.ht.tab_rules') }}</button>
        <button type="button" :class="{ on: tab === 'try' }" data-testid="cyh-tab-try" @click="tab = 'try'">{{ t('cy.ht.tab_try') }}</button>
        <button type="button" :class="{ on: tab === 'posts' }" data-testid="cyh-tab-posts" @click="tab = 'posts'">{{ t('cy.ht.tab_posts') }}</button>
      </div>
      <span v-if="dirty" class="tag warn" data-testid="cyh-dirty">{{ t('cy.ht.dirty') }}</span>
      <span class="grow"></span>
      <template v-if="tab !== 'posts' && r">
        <span v-if="saved && !dirty" class="small ok" data-testid="cyh-saved">✓ {{ t('cy.ht.saved') }}</span>
        <button v-if="tab === 'rules'" type="button" class="btn" :disabled="trying || missing > 0" data-testid="cyh-try" @click="goTry">{{ t('cy.ht.try_btn') }}</button>
        <button type="button" class="btn primary" :disabled="busy || !dirty || missing > 0" data-testid="cyh-save" @click="save">{{ tab === 'try' ? t('cy.ht.try_save') : t('cy.ht.save') }}</button>
      </template>
    </div>
    <div v-if="error" class="banner bad" data-testid="cyh-error">{{ error }}</div>
    <div v-if="missing && tab !== 'posts'" class="banner warn" data-testid="cyh-missing">{{ t('cy.ht.missing', { n: missing }) }}</div>

    <!-- 规则 -->
    <template v-if="tab === 'rules' && r && page">
      <p class="muted small intro">{{ t('cy.ht.intro') }}</p>
      <div class="card modebar">
        <b>{{ t('cy.ht.mode') }}</b>
        <div class="seg light">
          <button type="button" :class="{ on: r.mode === 'off' }" data-testid="cyh-mode-off" @click="r.mode = 'off'">{{ t('cy.ht.mode_off') }}</button>
          <button type="button" :class="{ on: r.mode === 'watch' }" data-testid="cyh-mode-watch" @click="r.mode = 'watch'">{{ t('cy.ht.mode_watch') }}</button>
          <button type="button" :class="{ on: r.mode === 'on' }" data-testid="cyh-mode-on" @click="r.mode = 'on'">{{ t('cy.ht.mode_on') }}</button>
        </div>
        <span class="grow"></span>
        <span class="small muted" data-testid="cyh-now">{{ t('cy.ht.now', { n: page.hot }) }} · {{ page.ran_at ? t('cy.ht.ran', { t: ago(page.ran_at) }) : t('cy.ht.never') }}</span>
        <p class="small muted wide" data-testid="cyh-mode-hint">{{ r.mode === 'off' ? t('cy.ht.mode_off_hint') : r.mode === 'on' ? t('cy.ht.mode_on_hint') : t('cy.ht.mode_watch_hint') }}
          <template v-if="page.rules.mode !== 'on'"> {{ t('cy.ht.mode_try_first') }}</template></p>
      </div>

      <div class="cols">
        <div class="col">
          <div class="card">
            <h3>{{ t('cy.ht.how') }} <small class="muted">{{ t('cy.ht.how_hint') }}</small></h3>
            <label v-for="k in HEAT_KINDS" :key="k" class="fld">
              <span>{{ t('cy.ht.k.' + k) }}<small class="muted">{{ t('cy.ht.kh.' + k) }}</small></span>
              <input v-model.number="r.points[k]" type="number" :class="{ blank: blank(r.points[k]) }" min="0" max="20" step="0.1" :data-testid="'cyh-pt-' + k" /><em>{{ t('cy.ht.per_person') }}</em>
            </label>
            <label class="fld">
              <span>{{ t('cy.ht.k.report') }}<small class="muted">{{ t('cy.ht.kh.report') }}</small></span>
              <input v-model.number="r.points.report" type="number" :class="{ blank: blank(r.points.report) }" min="-50" max="0" step="1" data-testid="cyh-pt-report" /><em>{{ t('cy.ht.per_report') }}</em>
            </label>
            <label class="fld">
              <span>{{ t('cy.ht.window') }}<small class="muted">{{ t('cy.ht.window_hint') }}</small></span>
              <input v-model.number="r.window_days" type="number" :class="{ blank: blank(r.window_days) }" min="1" max="30" data-testid="cyh-window" /><em>{{ t('cy.ht.days') }}</em>
            </label>
            <label class="fld">
              <span>{{ t('cy.ht.new') }}<small class="muted">{{ t('cy.ht.new_hint', { n: 7 }) }}</small></span>
              <input v-model.number="r.new_factor" type="number" :class="{ blank: blank(r.new_factor) }" min="0" max="1" step="0.1" data-testid="cyh-new" /><em>{{ t('cy.ht.people') }}</em>
            </label>
            <p class="note small">{{ t('cy.ht.fixed') }}</p>
          </div>
          <div class="card" data-testid="cyh-show">
            <h3>{{ t('cy.ht.show') }}</h3>
            <label class="fld">
              <span>{{ t('cy.ht.far_max') }}<small class="muted">{{ t('cy.ht.far_max_hint') }}</small></span>
              <input v-model.number="r.far_max" type="number" :class="{ blank: blank(r.far_max) }" min="0" max="3" data-testid="cyh-far-max" /><em>{{ t('cy.ht.per_six') }}</em>
            </label>
            <label class="fld tick"><span>{{ t('cy.ht.hot_tab') }}<small class="muted">{{ t('cy.ht.hot_tab_hint') }}</small></span>
              <input v-model="r.hot_tab" type="checkbox" data-testid="cyh-hot-tab" /></label>
            <label class="fld tick"><span>{{ t('cy.ht.show_heat') }}<small class="muted">{{ t('cy.ht.show_heat_hint') }}</small></span>
              <input v-model="r.show_heat" type="checkbox" data-testid="cyh-show-heat" /></label>
          </div>
          <div class="card" data-testid="cyh-safe">
            <h3>{{ t('cy.ht.safe') }}</h3>
            <label class="fld tick"><span>{{ t('cy.ht.hold_reports') }}<small class="muted">{{ t('cy.ht.hold_reports_hint') }}</small></span>
              <input v-model="r.hold_reports" type="checkbox" data-testid="cyh-hold-reports" /></label>
            <label class="fld">
              <span>{{ t('cy.ht.new_share') }}<small class="muted">{{ t('cy.ht.new_share_hint') }}</small></span>
              <input v-model.number="r.new_share" type="number" :class="{ blank: blank(r.new_share) }" min="0" max="100" data-testid="cyh-new-share" /><em>%</em>
            </label>
            <label class="fld tick"><span>{{ t('cy.ht.edit_back') }}<small class="muted">{{ t('cy.ht.edit_back_hint') }}</small></span>
              <input v-model="r.edit_back" type="checkbox" data-testid="cyh-edit-back" /></label>
            <label class="fld">
              <span>{{ t('cy.ht.gamed_days') }}<small class="muted">{{ t('cy.ht.gamed_days_hint') }}</small></span>
              <input v-model.number="r.gamed_days" type="number" :class="{ blank: blank(r.gamed_days) }" min="1" max="365" data-testid="cyh-gamed-days" /><em>{{ t('cy.ht.days') }}</em>
            </label>
            <p class="note small">{{ t('cy.ht.fixed2') }}</p>
          </div>
          <div class="card" data-testid="cyh-guard">
            <h3>{{ t('cy.ht.guard') }}</h3>
            <p class="muted small lead">{{ t('cy.ht.guard_hint') }}</p>
            <label class="fld">
              <span>{{ t('cy.ht.surge_people') }}<small class="muted">{{ t('cy.ht.surge_people_hint') }}</small></span>
              <input v-model.number="r.surge_people" type="number" :class="{ blank: blank(r.surge_people) }" min="0" max="100000" data-testid="cyh-surge-people" /><em>{{ t('cy.ht.persons') }}</em>
            </label>
            <label class="fld" :class="{ dim: !r.surge_people }">
              <span>{{ t('cy.ht.surge_cold') }}<small class="muted">{{ t('cy.ht.surge_cold_hint') }}</small></span>
              <input v-model.number="r.surge_cold" type="number" :class="{ blank: blank(r.surge_cold) }" min="0" max="100" :disabled="!r.surge_people" data-testid="cyh-surge-cold" /><em>%</em>
            </label>
            <label class="fld">
              <span>{{ t('cy.ht.mutual_people') }}<small class="muted">{{ t('cy.ht.mutual_people_hint') }}</small></span>
              <input v-model.number="r.mutual_people" type="number" :class="{ blank: blank(r.mutual_people) }" min="0" max="100000" data-testid="cyh-mutual-people" /><em>{{ t('cy.ht.persons') }}</em>
            </label>
            <label class="fld" :class="{ dim: !r.mutual_people }">
              <span>{{ t('cy.ht.mutual_share') }}<small class="muted">{{ t('cy.ht.mutual_share_hint') }}</small></span>
              <input v-model.number="r.mutual_share" type="number" :class="{ blank: blank(r.mutual_share) }" min="0" max="100" :disabled="!r.mutual_people" data-testid="cyh-mutual-share" /><em>%</em>
            </label>
            <p class="note small">{{ t('cy.ht.bait_words') }} <router-link to="/admin/community/words">{{ t('cy.words') }}</router-link></p>
          </div>
          <div class="card">
            <h3>{{ t('cy.ht.log') }}</h3>
            <p v-if="!page.log.length" class="muted small">{{ t('cy.ht.log_none') }}</p>
            <div v-for="(c, i) in page.log" :key="i" class="logline small" data-testid="cyh-log"><span class="muted">{{ fmtDateTime(c.at) }}</span><span><b>{{ c.by }}</b> {{ logLine(c) }}</span></div>
          </div>
        </div>

        <div class="col">
          <div class="card">
            <h3>{{ t('cy.ht.tiers') }}</h3>
            <HeatTiers :tiers="r.tiers" :posts="tierPosts" />
            <p class="note small" data-testid="cyh-reach-note">{{ r.tiers.length ? t('cy.ht.reach_note', { list: reachNote }) : t('cy.ht.no_tiers') }}</p>
          </div>
          <div class="card">
            <h3>{{ t('cy.ht.topics') }}</h3>
            <div class="row wrap">
              <label v-for="k in HEAT_TOPICS" :key="k" class="chk pill"><input type="checkbox" :checked="r.topics.includes(k)" :data-testid="'cyh-topic-' + k" @change="toggleTopic(k)" /> {{ t('cy.ht.topic.' + k) }}</label>
            </div>
            <p class="note small">{{ t('cy.ht.topics_hint') }}</p>
          </div>
          <div class="card" data-testid="cyh-countries">
            <h3>{{ t('cy.ht.by_country') }}</h3>
            <p class="muted small lead">{{ t('cy.ht.by_country_hint') }}</p>
            <p v-if="!countryCodes.length" class="muted small">{{ t('cy.ht.cc_none') }}</p>
            <div v-for="cc in countryCodes" :key="cc" class="cc" data-testid="cyh-cc" :data-cc="cc">
              <div class="row wrap">
                <b class="ccname">{{ countryName(cc) }} <small class="muted">{{ cc }}</small></b>
                <span class="grow"></span>
                <label class="chk small"><input v-model="r.countries[cc].out" type="checkbox" :data-testid="'cyh-cc-out-' + cc" /> {{ t('cy.ht.cc_out') }}</label>
                <label class="chk small"><input v-model="r.countries[cc].in" type="checkbox" :data-testid="'cyh-cc-in-' + cc" /> {{ t('cy.ht.cc_in') }}</label>
              </div>
              <div class="row wrap small">
                <span class="muted">{{ t('cy.ht.cc_tiers') }}</span>
                <div class="seg light">
                  <button type="button" :class="{ on: !ownTiers(cc) }" :data-testid="'cyh-cc-same-' + cc" @click="setOwnTiers(cc, false)">{{ t('cy.ht.cc_same') }}</button>
                  <button type="button" :class="{ on: ownTiers(cc) }" :data-testid="'cyh-cc-own-' + cc" @click="ownTiers(cc) || setOwnTiers(cc, true)">{{ t('cy.ht.cc_own') }}</button>
                </div>
              </div>
              <HeatTiers v-if="ownTiers(cc)" :tiers="r.countries[cc].tiers!" :tid="'cyh-cc-' + cc + '-tier'" />
            </div>
            <p v-if="countryCodes.length" class="note small" data-testid="cyh-cc-cross">{{ crossing.length ? t('cy.ht.cc_cross', { list: crossing.join('、') }) : t('cy.ht.cc_cross_none') }} {{ t('cy.ht.cc_city') }}</p>
          </div>
          <div class="row wrap foot">
            <button type="button" class="btn small" data-testid="cyh-reset" @click="reset">{{ t('cy.ht.reset') }}</button>
            <span class="muted small">{{ t('cy.ht.save_hint') }}</span>
          </div>
        </div>
      </div>
    </template>

    <!-- 试算 -->
    <template v-if="tab === 'try'">
      <div class="card row wrap">
        <span class="small grow" data-testid="cyh-try-intro">{{ out ? t('cy.ht.try_intro', { days: out.days, n: out.posts }) : trying ? t('cy.ht.try_running') : t('cy.ht.try_nothing') }}
          <template v-if="out?.capped"> {{ t('cy.ht.try_capped', { n: out.posts }) }}</template></span>
        <button type="button" class="btn small" :disabled="trying || missing > 0" data-testid="cyh-try-again" @click="runTry">{{ trying ? t('cy.ht.try_running') : t('cy.ht.try_run') }}</button>
      </div>
      <div v-if="out && !out.posts" class="card muted small">{{ t('cy.ht.try_none') }}</div>
      <div v-else-if="out" class="cols" data-testid="cyh-try-out">
        <div class="col">
          <div class="card">
            <h3>{{ t('cy.ht.bands') }} <small class="muted">{{ t('cy.ht.bands_hint') }}</small></h3>
            <div class="bands" :style="{ gridTemplateColumns: `repeat(${out.bands.length}, minmax(0, 1fr))` }">
              <div v-for="b in out.bands" :key="b.from" class="band" :class="{ hot: b.tier > 0 }" data-testid="cyh-band" :data-tier="b.tier" :data-posts="b.posts">
                <b>{{ t('cy.ht.n_posts', { n: b.posts }) }}</b>
                <i :style="{ height: Math.max(2, b.posts * 100 / bandTop) + '%' }"></i>
              </div>
            </div>
            <div class="bands axis" :style="{ gridTemplateColumns: `repeat(${out.bands.length}, minmax(0, 1fr))` }">
              <span v-for="b in out.bands" :key="b.from">{{ bandLabel(b) }}<small v-if="b.tier">{{ t('cy.ht.tier', { n: b.tier }) }}</small></span>
            </div>
            <div class="tiles">
              <div class="tile" data-testid="cyh-far" :data-n="out.far"><b>{{ t('cy.ht.n_posts', { n: out.far }) }}</b><small>{{ t('cy.ht.far', { pct: share(out.far) }) }}</small>
                <small v-if="out.review">{{ t('cy.ht.far_review', { n: out.review }) }}</small></div>
              <div v-for="(x, i) in triedTiers" :key="i" class="tile hot"><b>{{ t('cy.ht.n_posts', { n: out.bands.find(b => b.tier === i + 1)?.posts ?? 0 }) }}</b>
                <small>{{ x.all ? t('cy.ht.far_tier_all', { n: i + 1 }) : t('cy.ht.far_tier', { n: i + 1, km: x.km }) }}</small></div>
            </div>
            <p class="muted small">{{ t('cy.ht.far_topic') }}</p>
          </div>
          <div v-if="out.alts.length" class="card">
            <h3>{{ t('cy.ht.alts') }} <small class="muted">{{ t('cy.ht.alts_hint') }}</small></h3>
            <table class="tbl" data-testid="cyh-alts">
              <thead><tr><th>{{ t('cy.ht.alt_heat') }}</th><th>{{ t('cy.ht.alt_posts') }}</th><th>{{ t('cy.ht.alt_pct') }}</th><th>{{ t('cy.ht.alt_day') }}</th></tr></thead>
              <tbody>
                <tr v-for="(x, i) in out.alts" :key="x.heat" :class="{ near: i === 1 }">
                  <td><b>{{ x.heat }}</b>{{ i === 1 ? t('cy.ht.alt_now') : '' }}</td><td>{{ t('cy.ht.n_posts', { n: x.posts }) }}</td><td>{{ share(x.posts) }}</td><td>{{ t('cy.ht.n_posts', { n: x.per_day }) }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
        <div class="col">
          <div class="card">
            <h3>{{ t('cy.ht.cities') }}</h3>
            <div class="scroll">
              <table class="tbl" data-testid="cyh-cities">
                <thead><tr><th>{{ t('cy.ht.c_city') }}</th><th>{{ t('cy.ht.c_own') }}</th><th>{{ t('cy.ht.c_gain') }}</th><th>{{ t('cy.ht.c_from') }}</th></tr></thead>
                <tbody>
                  <tr v-if="!out.cities.length"><td colspan="4" class="muted">{{ t('cy.ht.c_none') }}</td></tr>
                  <tr v-for="c in cities" :key="c.id" data-testid="cyh-city" :data-id="c.id" :data-gain="c.gain">
                    <td>{{ c.name }} <small class="muted">{{ c.country }}</small></td><td>{{ c.own }}</td><td><b v-if="c.gain" class="ok">+{{ c.gain }}</b><span v-else class="muted">0</span></td>
                    <td class="wrap">{{ c.from.map(f => t('cy.ht.c_from_n', { name: f.name, n: f.posts })).join('、') }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
            <button v-if="!allCities && out.cities.length > 12" type="button" class="btn link" @click="allCities = true">{{ t('cy.ht.c_more', { n: out.cities.length }) }}</button>
          </div>
          <div class="card">
            <h3>{{ t('cy.ht.top') }}</h3>
            <p v-if="!out.top.length" class="muted small" data-testid="cyh-top-none">{{ t('cy.ht.top_none') }}</p>
            <div v-for="p in out.top" :key="p.id" class="toprow" data-testid="cyh-top" :data-id="p.id">
              <div class="grow"><div class="body">{{ p.body }}</div><small class="muted">{{ p.author }} · {{ who(p) }} · {{ p.city }}</small></div>
              <b class="heat">🔥 {{ p.peak }}</b>
              <span class="tag" :class="p.takes ? 'brand' : ''">{{ p.takes ? t('cy.ht.tier', { n: p.tier }) : t('cy.ht.stays') }}</span>
              <button type="button" class="btn small" @click="open(p.id)">{{ t('cy.ht.detail') }}</button>
            </div>
          </div>
        </div>
      </div>
    </template>

    <!-- 热门动态 -->
    <template v-if="tab === 'posts' && list">
      <p class="muted small intro" data-testid="cyh-posts-intro" :data-mode="list.rules.mode">{{ on ? t('cy.ht.p_intro_on') : t('cy.ht.p_intro') }} {{ list.ran_at ? t('cy.ht.ran', { t: ago(list.ran_at) }) : t('cy.ht.never') }}</p>
      <div class="card">
        <div class="row wrap filters">
          <div class="seg light">
            <button type="button" :class="{ on: tier === 0 && !state }" data-testid="cyh-f-all" @click="pickAll">{{ t('cy.ht.f_all', { n: list.all }) }}</button>
            <button type="button" :class="{ on: tier === 1 }" data-testid="cyh-f-tier" @click="pickTier">{{ t('cy.ht.f_tier', { n: list.tiered }) }}</button>
            <template v-if="on">
              <button type="button" :class="{ on: state === 'wait', hot: list.waiting > 0 }" data-testid="cyh-f-wait" :data-n="list.waiting" @click="pickState('wait')">{{ t('cy.ht.f_wait', { n: list.waiting }) }}</button>
              <button type="button" :class="{ on: state === 'suspect', hot: list.suspect > 0 }" data-testid="cyh-f-suspect" :data-n="list.suspect" @click="pickState('suspect')">{{ t('cy.ht.f_suspect', { n: list.suspect }) }}</button>
              <button type="button" :class="{ on: state === 'far' }" data-testid="cyh-f-far" :data-n="list.far" @click="pickState('far')">{{ t('cy.ht.f_far', { n: list.far }) }}</button>
              <button type="button" :class="{ on: state === 'manual' }" data-testid="cyh-f-manual" :data-n="list.hand" @click="pickState('manual')">{{ t('cy.ht.f_manual', { n: list.hand }) }}</button>
              <button type="button" :class="{ on: state === 'local' }" data-testid="cyh-f-local" :data-n="list.local" @click="pickState('local')">{{ t('cy.ht.f_local', { n: list.local }) }}</button>
              <button type="button" :class="{ on: state === 'held' }" data-testid="cyh-f-held" :data-n="list.held" @click="pickState('held')">{{ t('cy.ht.f_held', { n: list.held }) }}</button>
            </template>
          </div>
          <label class="small">{{ t('cy.ht.f_country') }}
            <select v-model="country" data-testid="cyh-f-country"><option value="">{{ t('cy.ht.f_any') }}</option><option v-for="c in list.countries" :key="c" :value="c">{{ c }}</option></select></label>
          <form v-if="on" class="find" @submit.prevent="find"><input v-model="findID" type="text" inputmode="numeric" :placeholder="t('cy.ht.find')" data-testid="cyh-find" />
            <button type="submit" class="btn small" :disabled="!(Number(findID) > 0)" data-testid="cyh-find-go">{{ t('cy.ht.find_go') }}</button></form>
          <span class="grow"></span>
          <span v-if="ran >= 0" class="small ok" data-testid="cyh-ran" :data-n="ran">✓ {{ t('cy.ht.run_done', { n: ran }) }}</span>
          <button type="button" class="btn small" :disabled="running" data-testid="cyh-run" @click="runNow">{{ running ? t('cy.ht.try_running') : t('cy.ht.run') }}</button>
        </div>
        <div class="scroll">
          <table class="tbl posts" data-testid="cyh-posts">
            <thead><tr><th>{{ t('cy.ht.h_post') }}</th><th>{{ t('cy.ht.h_from') }}</th><th>{{ t('cy.ht.h_heat') }}</th><th>{{ on ? t('cy.ht.h_reach') : t('cy.ht.h_tier') }}</th><th>{{ t('cy.ht.h_note') }}</th><th></th></tr></thead>
            <tbody>
              <tr v-if="!list.posts.length"><td colspan="6" class="muted" data-testid="cyh-posts-none">{{ t(state || tier || country ? 'cy.ht.p_none_f' : 'cy.ht.p_none') }}</td></tr>
              <tr v-for="p in list.posts" :key="p.id" data-testid="cyh-post" :data-id="p.id" :data-heat="p.heat" :data-reach="p.reach_km" :data-mode="p.mode" :data-wait="p.wait || undefined" :data-flag="doubtful(p) ? p.flag : undefined">
                <td class="pcell"><img v-if="p.thumb" :src="p.thumb" alt="" /><div><div class="body">{{ p.body }}</div><small class="muted">{{ p.author }} · {{ who(p) }}</small></div></td>
                <td>{{ p.city }} <small class="muted">{{ p.country }}</small></td>
                <td><b class="heat">🔥 {{ p.heat }}</b><small v-if="p.today" :class="p.today > 0 ? 'ok' : 'muted'">{{ t('cy.ht.today', { n: signed(p.today) }) }}</small></td>
                <td v-if="on" data-testid="cyh-post-reach"><template v-if="p.tier">{{ t('cy.ht.tier', { n: p.tier }) }} · </template><b v-if="p.reach_km > 0" class="far">{{ reachText(p) }}</b><span v-else class="muted">{{ reachText(p) }}</span>
                  <small class="muted"><template v-if="p.reach_km > 0">{{ t('cy.ht.r_cities', { n: p.cities }) }}</template><template v-if="p.until"> · {{ t('cy.ht.r_until', { t: fmtDateTime(p.until) }) }}</template></small></td>
                <td v-else><template v-if="p.tier">{{ t('cy.ht.tier', { n: p.tier }) }}<small class="muted">{{ tierText(p, list.rules) }}</small></template><span v-else class="muted">{{ t('cy.ht.below') }}</span></td>
                <td class="notes">
                  <template v-if="on">
                    <span v-if="p.gamed" class="tag bad">{{ t('cy.ht.s_gamed') }}</span>
                    <span v-if="p.mode !== 'auto'" class="tag" :class="p.mode === 'manual' ? 'brand' : 'warn'">{{ t('cy.ht.s_' + p.mode) }}</span>
                    <span v-if="p.wait && p.wait !== 'suspect'" class="tag" :class="p.wait === 'reports' ? 'bad' : 'warn'" data-testid="cyh-post-wait">{{ t('cy.ht.s_wait_' + p.wait) }}</span>
                    <span v-if="doubtful(p)" class="tag warn" data-testid="cyh-post-flag">{{ t('cy.ht.s_flag_' + p.flag) }}</span>
                  </template>
                  <span v-if="!p.takes" class="tag">{{ t('cy.ht.n_stays') }}</span>
                  <span v-else-if="p.tier && !on" class="tag" :class="tierOf(p, list.rules)?.gate === 'review' ? 'warn' : 'info'">{{ tierOf(p, list.rules)?.gate === 'review' ? t('cy.ht.n_review') : t('cy.ht.n_auto') }}</span>
                  <span v-if="p.reports && p.wait !== 'reports'" class="tag bad">{{ t('cy.ht.n_reports') }}</span>
                  <span v-if="p.new_pct >= 60 && p.wait !== 'new'" class="tag warn">{{ t('cy.ht.n_new', { pct: p.new_pct }) }}</span>
                </td>
                <td class="ops">
                  <template v-if="on && waiting(p)">
                    <button type="button" class="btn small primary" :disabled="act.busy" data-testid="cyh-post-pass" @click="doReach(p.id, { do: 'pass' })">{{ passText(p) }}</button>
                    <button type="button" class="btn small" data-testid="cyh-post-hold" @click="open(p.id).then(() => openAct(p.id, 'hold', list!.rules))">{{ t('cy.ht.hold') }}</button>
                  </template>
                  <button type="button" class="btn small" data-testid="cyh-post-open" @click="open(p.id)">{{ t('cy.ht.detail') }}</button></td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-if="lastPage > 1" class="row pager">
          <button type="button" class="btn small" :disabled="pageNo <= 1" @click="pageNo--">{{ t('cy.ht.prev') }}</button><span class="small muted">{{ pageNo }} / {{ lastPage }}</span>
          <button type="button" class="btn small" :disabled="pageNo >= lastPage" @click="pageNo++">{{ t('cy.ht.next') }}</button>
        </div>
      </div>
    </template>

    <!-- 明细 -->
    <div v-if="cur" class="shade" @click.self="cur = null">
      <aside class="drawer" data-testid="cyh-detail" :data-id="cur.id">
        <div class="row between"><h3>🔥 {{ t('cy.ht.d_title') }} <span v-if="cur.tier" class="tag brand">{{ t('cy.ht.tier', { n: cur.tier }) }}</span></h3>
          <button type="button" class="btn link" :aria-label="t('cy.ht.close')" data-testid="cyh-detail-close" @click="cur = null">✕</button></div>
        <div class="pcell box"><img v-if="cur.thumb" :src="cur.thumb" alt="" /><div><div class="body">{{ cur.body }}</div>
          <small class="muted">{{ cur.author }} · {{ who(cur) }} · {{ cur.city }} · {{ t('cy.ht.d_sent', { t: fmtDateTime(cur.at) }) }}</small>
          <div><a class="small" :href="'/p/' + cur.id" target="_blank" rel="noopener">{{ t('cy.ht.open_post') }}</a></div></div></div>
        <p v-if="!cur.live" class="note small">{{ t('cy.ht.d_gone') }}</p>
        <!-- how far it is read, and the platform's hand on it -->
        <div v-if="cur.rules.mode === 'on'" class="reach" data-testid="cyh-reach" :data-km="cur.reach_km" :data-mode="cur.mode" :data-wait="cur.wait || undefined">
          <div class="row between"><b>{{ t('cy.ht.x_title') }}</b>
            <span class="small">{{ t('cy.ht.x_now', { what: reachText(cur) }) }}<template v-if="cur.reach_km > 0"> · {{ t('cy.ht.r_cities', { n: cur.cities }) }}</template></span></div>
          <div class="notes">
            <span v-if="cur.gamed" class="tag bad">{{ t('cy.ht.s_gamed') }}</span>
            <span v-if="cur.mode !== 'auto'" class="tag" :class="cur.mode === 'manual' ? 'brand' : 'warn'">{{ t('cy.ht.s_' + cur.mode) }}<template v-if="cur.until"> · {{ t('cy.ht.r_until', { t: fmtDateTime(cur.until) }) }}</template></span>
            <span v-if="cur.wait && cur.wait !== 'suspect'" class="tag" :class="cur.wait === 'reports' ? 'bad' : 'warn'">{{ t('cy.ht.s_wait_' + cur.wait) }}</span>
            <span v-if="doubtful(cur)" class="tag warn" data-testid="cyh-x-flag">{{ t('cy.ht.s_flag_' + cur.flag) }}</span>
            <span v-else-if="cur.flag" class="tag">{{ t('cy.ht.s_flag_ok') }}</span>
            <span v-if="!cur.takes" class="tag">{{ t('cy.ht.n_stays') }}</span>
            <span v-if="!cur.far_ok" class="tag">{{ t('cy.ht.s_far_off') }}</span>
            <span v-if="cur.ok_km > 0" class="tag info">{{ cur.ok_km >= HEAT_ALL_KM ? t('cy.ht.x_ok_all') : t('cy.ht.x_ok', { km: cur.ok_km }) }}</span>
          </div>
          <p v-if="doubtful(cur) && !act.what" class="small muted flaghint">{{ t('cy.ht.x_flag_hint') }}</p>
          <div v-if="act.done && !act.what" class="small ok" data-testid="cyh-act-done">✓ {{ t('cy.ht.x_done') }}</div>
          <div v-if="!act.what" class="row wrap acts">
            <button v-if="waiting(cur) || cur.mode === 'held'" type="button" class="btn small primary" :disabled="act.busy" data-testid="cyh-x-pass" @click="doReach(cur.id, { do: 'pass' })">{{ passText(cur) }}</button>
            <button v-if="cur.mode !== 'held' && (waiting(cur) || cur.reach_km > 0 || cur.tier > 0)" type="button" class="btn small" data-testid="cyh-x-hold" @click="openAct(cur.id, 'hold', cur.rules)">{{ t('cy.ht.hold') }}</button>
            <button v-if="cur.mode !== 'auto'" type="button" class="btn small" :disabled="act.busy" data-testid="cyh-x-auto" @click="doReach(cur.id, { do: 'auto' })">{{ t('cy.ht.x_auto') }}</button>
            <button v-if="cur.mode !== 'local'" type="button" class="btn small" data-testid="cyh-x-local" @click="openAct(cur.id, 'local', cur.rules)">{{ t('cy.ht.x_local') }}</button>
            <button v-if="cur.live && !cur.gamed" type="button" class="btn small" data-testid="cyh-x-push" @click="openAct(cur.id, 'manual', cur.rules)">{{ t('cy.ht.x_push') }}</button>
            <button v-if="!cur.gamed" type="button" class="btn small danger" data-testid="cyh-x-gamed" @click="openAct(cur.id, 'gamed', cur.rules)">{{ t('cy.ht.x_gamed') }}</button>
          </div>
          <form v-else-if="act.id === cur.id" class="actform" data-testid="cyh-act" :data-what="act.what" @submit.prevent="sendAct">
            <b class="small">{{ act.what === 'hold' ? t('cy.ht.hold') : act.what === 'local' ? t('cy.ht.x_local') : act.what === 'manual' ? t('cy.ht.x_push') : t('cy.ht.x_gamed') }}</b>
            <p class="small muted">{{ act.what === 'hold' ? t('cy.ht.x_hold_hint') : act.what === 'local' ? t('cy.ht.x_local_hint') : act.what === 'manual' ? t('cy.ht.x_push_hint') : t('cy.ht.x_gamed_hint', { n: cur.rules.gamed_days }) }}</p>
            <label v-if="act.what === 'manual'" class="small">{{ t('cy.ht.x_km') }}
              <select :value="act.all ? 'all' : String(act.km)" data-testid="cyh-act-km" @change="e => { const v = (e.target as HTMLSelectElement).value; act.all = v === 'all'; if (!act.all) act.km = Number(v) }">
                <option v-for="k in pushKms(cur.rules.tiers)" :key="k" :value="String(k)">{{ t('cy.ht.r_km', { km: k }) }}</option>
                <option value="all">{{ t('cy.ht.r_all') }}</option>
              </select></label>
            <label v-if="act.what === 'manual' || act.what === 'local'" class="small">{{ t('cy.ht.x_days') }}
              <select v-model.number="act.days" data-testid="cyh-act-days">
                <option v-if="act.what === 'local'" :value="0">{{ t('cy.ht.x_always') }}</option>
                <option v-for="d in [1, 3, 7, 30]" :key="d" :value="d">{{ t('cy.ht.x_day_n', { n: d }) }}</option>
                <option :value="-1">{{ t('cy.ht.x_date') }}</option>
              </select>
              <input v-if="act.days === -1" v-model="act.date" type="date" :min="dates.min" :max="dates.max" data-testid="cyh-act-date" /></label>
            <label v-if="needsNote" class="small">{{ t('cy.ht.x_note') }}
              <textarea v-model="act.note" rows="2" maxlength="300" :placeholder="t('cy.ht.x_note_ph')" data-testid="cyh-act-note"></textarea></label>
            <div v-if="act.error" class="banner bad small" data-testid="cyh-act-error">{{ act.error }}</div>
            <div class="row"><button type="submit" class="btn small primary" :disabled="act.busy || !actReady" data-testid="cyh-act-send">{{ t('cy.ht.x_do') }}</button>
              <button type="button" class="btn small" @click="closeAct">{{ t('cy.ht.x_cancel') }}</button></div>
          </form>
          <div v-if="act.error && !act.what" class="banner bad small" data-testid="cyh-act-error">{{ act.error }}</div>
        </div>
        <template v-if="curve">
          <div class="small muted">{{ t('cy.ht.d_curve') }}</div>
          <svg class="curve" viewBox="0 0 300 60" preserveAspectRatio="none" aria-hidden="true"><polyline :points="curve" /></svg>
        </template>
        <div v-for="l in cur.lines" :key="l.kind" class="line" data-testid="cyh-line" :data-kind="l.kind" :data-heat="l.heat">
          <span>{{ t('cy.ht.k.' + l.kind) }} <small class="muted">{{ t('cy.ht.d_people', { n: l.people }) }}<template v-if="l.new">，{{ t('cy.ht.d_new', { n: l.new }) }}</template></small></span>
          <span class="muted">{{ t('cy.ht.d_calc', { n: num(l.counted), p: l.points }) }}</span><b>{{ num(l.heat) }}</b>
        </div>
        <div class="line"><span>{{ t('cy.ht.k.report') }}</span><span class="muted">{{ t('cy.ht.d_reports', { n: num(cur.reports), p: cur.rules.points.report }) }}</span><b>{{ num(cur.report_heat) }}</b></div>
        <div class="line total"><span>{{ t('cy.ht.d_total') }} <small class="muted">{{ t('cy.ht.d_round') }}</small></span><span></span><b class="heat" data-testid="cyh-detail-heat">🔥 {{ cur.heat }}</b></div>
        <template v-if="cur.rules.mode === 'on' && cur.city_list.length">
          <div class="small muted">{{ t('cy.ht.c_title') }}<template v-if="cur.far_pct"> · {{ t('cy.ht.c_far_pct', { pct: cur.far_pct }) }}</template></div>
          <table class="tbl cities" data-testid="cyh-city-list">
            <thead><tr><th>{{ t('cy.ht.c_city') }}</th><th>{{ t('cy.ht.c_views') }}</th><th>{{ t('cy.ht.c_opens') }}</th><th>{{ t('cy.ht.c_enters') }}</th></tr></thead>
            <tbody>
              <tr v-for="c in cur.city_list" :key="c.id" :class="{ past: !c.home && !c.now }" :data-city="c.id" :data-now="c.now ? '1' : undefined">
                <td>{{ c.name }} <small class="muted inline">{{ c.home ? t('cy.ht.c_home') : c.now ? t('cy.ht.c_km', { km: c.km ?? 0 }) : t('cy.ht.c_past') }}</small></td>
                <td>{{ c.views }}</td><td>{{ c.opens }}</td><td>{{ c.enters }}</td>
              </tr>
            </tbody>
          </table>
        </template>
        <div class="small muted">{{ t('cy.ht.d_log') }}</div>
        <div v-for="(l, i) in cur.log" :key="i" class="logline small" data-testid="cyh-logline" :data-what="l.what"><span class="muted">{{ fmtDateTime(l.at) }}</span>
          <span>{{ logText(l) }}</span></div>
        <div class="logline small"><span class="muted">{{ fmtDateTime(cur.at) }}</span><span>{{ t('cy.ht.d_out') }}</span></div>
      </aside>
    </div>
  </div>
</template>

<style scoped>
.cyh { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; max-width: 1280px; }
.head { display: flex; flex-wrap: wrap; gap: 8px 12px; align-items: center; }
.grow { flex: 1; min-width: 0; }
.intro { margin: 0; }
.ok { color: var(--ok); }
h3 { margin: 0 0 10px; font-size: 15px; }
h3 small { font-weight: 400; font-size: 12px; margin-inline-start: 6px; }
.modebar { display: flex; flex-wrap: wrap; gap: 8px 14px; align-items: center; }
.modebar .wide { flex-basis: 100%; margin: 0; }
.seg.light button:disabled { opacity: .45; cursor: not-allowed; }
.cols { display: grid; grid-template-columns: minmax(0, 4fr) minmax(0, 5fr); gap: 12px; align-items: start; }
.col { display: grid; gap: 12px; min-width: 0; }
.fld { display: grid; grid-template-columns: minmax(0, 1fr) 84px 56px; gap: 8px; align-items: center; padding: 8px 0; border-bottom: 1px solid var(--line); }
.fld span { display: grid; gap: 2px; }
.fld small { font-size: 12px; }
.fld em { font-style: normal; color: var(--muted); font-size: 13px; white-space: nowrap; }
input[type='number'], select { font: inherit; padding: 5px 8px; border: 1px solid var(--line); border-radius: 6px; width: 100%; box-sizing: border-box; background: #fff; }
input.blank { border-color: #c0392b; outline: 1px solid #c0392b; }
select { width: auto; }
.note { background: #f6f4ee; border-radius: 8px; padding: 8px 10px; margin: 10px 0 0; color: #5d5646; }
.logline { display: grid; grid-template-columns: 92px minmax(0, 1fr); gap: 8px; padding: 4px 0; }
.scroll { overflow-x: auto; }
.tbl { width: 100%; border-collapse: collapse; font-size: 14px; font-variant-numeric: tabular-nums; }
.tbl th, .tbl td { text-align: start; padding: 7px 8px; border-bottom: 1px solid var(--line); white-space: nowrap; vertical-align: middle; }
.tbl th { font-weight: 500; color: var(--muted); font-size: 12px; }
.tbl td.wrap { white-space: normal; min-width: 140px; }
.tbl td small { display: block; font-size: 12px; }
.tbl tr.near td { background: #fff8e8; }
.chk { display: inline-flex; gap: 6px; align-items: center; white-space: nowrap; }
.chk.pill { border: 1px solid var(--line); border-radius: 8px; padding: 5px 10px; }
.foot { justify-content: flex-end; }
.lead { margin: -4px 0 6px; }
.fld.dim span { opacity: .55; }
.cc { display: grid; gap: 8px; padding: 10px 0; border-top: 1px solid var(--line); }
.ccname small { font-weight: 400; margin-inline-start: 4px; }
.flaghint { margin: 0; }
.bands { display: grid; gap: 8px; height: 150px; align-items: end; border-bottom: 1px solid var(--line); }
.band { display: flex; flex-direction: column; justify-content: flex-end; align-items: center; height: 100%; gap: 4px; min-width: 0; }
.band b { font-size: 13px; white-space: nowrap; }
.band i { display: block; width: 70%; background: #d9cfbf; border-radius: 6px 6px 0 0; }
.band.hot i { background: #e8893a; }
.bands.axis { height: auto; border: 0; margin-top: 4px; align-items: start; }
.bands.axis span { text-align: center; font-size: 12px; color: var(--muted); }
.bands.axis small { display: block; color: #c0561b; }
.tiles { display: grid; grid-template-columns: repeat(auto-fit, minmax(130px, 1fr)); gap: 8px; margin: 12px 0 6px; }
.tile { background: #f6f4ee; border-radius: 10px; padding: 10px 12px; display: grid; gap: 2px; min-width: 0; }
.tile.hot { background: #fdebd8; }
.tile b { font-size: 20px; font-variant-numeric: tabular-nums; }
.tile small { font-size: 12px; color: #5d5646; }
.toprow { display: flex; gap: 10px; align-items: center; padding: 8px 0; border-bottom: 1px solid var(--line); }
.body { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 340px; font-weight: 500; }
.heat { color: #c0561b; white-space: nowrap; font-variant-numeric: tabular-nums; }
.filters { margin-bottom: 8px; }
.filters select { margin-inline-start: 6px; }
.pcell { display: flex; gap: 10px; align-items: center; min-width: 0; }
.pcell img { width: 40px; height: 40px; border-radius: 8px; object-fit: cover; flex: none; }
.notes .tag { margin-inline-end: 4px; }
.fld.tick { grid-template-columns: minmax(0, 1fr) auto; }
.fld.tick input { width: 18px; height: 18px; accent-color: var(--brand, #a02c20); }
.seg.light button.hot:not(.on) { color: #b3401f; font-weight: 600; }
.find { display: inline-flex; gap: 6px; align-items: center; }
.find input { font: inherit; padding: 5px 8px; border: 1px solid var(--line); border-radius: 6px; width: 150px; }
.far { color: #b3401f; }
.ops { display: flex; gap: 6px; justify-content: flex-end; }
.reach { display: grid; gap: 8px; border: 1px solid #f0d9c2; background: #fff8f0; border-radius: 10px; padding: 10px 12px; }
.reach .acts { gap: 6px; }
.btn.danger { color: var(--bad, #b42318); border-color: #f0c4be; }
.actform { display: grid; gap: 8px; }
.actform p { margin: 0; }
.actform label { display: grid; gap: 4px; }
.actform select, .actform input[type='date'] { width: 100%; font: inherit; padding: 5px 8px; border: 1px solid var(--line); border-radius: 6px; box-sizing: border-box; background: #fff; }
.actform textarea { font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 6px 8px; resize: vertical; }
.cities td:not(:first-child), .cities th:not(:first-child) { text-align: end; width: 52px; }
.cities tr.past td { color: var(--muted); }
.tbl td small.inline { display: inline; }
.pager { justify-content: center; margin-top: 10px; }
.shade { position: fixed; inset: 0; background: rgba(0, 0, 0, .35); z-index: 60; display: flex; justify-content: flex-end; }
.drawer { width: min(420px, 100vw); height: 100%; overflow-y: auto; background: var(--card, #fff); padding: 16px; display: grid; gap: 10px; align-content: start; box-shadow: -8px 0 24px rgba(0, 0, 0, .15); }
.drawer h3 { margin: 0; }
.box { background: #f6f4ee; border-radius: 10px; padding: 10px; }
.box .body { white-space: normal; max-width: none; display: -webkit-box; -webkit-line-clamp: 3; -webkit-box-orient: vertical; }
.curve { width: 100%; height: 64px; }
.curve polyline { fill: none; stroke: #e8893a; stroke-width: 2; vector-effect: non-scaling-stroke; }
.line { display: grid; grid-template-columns: minmax(0, 1fr) auto 56px; gap: 10px; align-items: baseline; padding: 6px 0; border-bottom: 1px solid var(--line); font-size: 14px; }
.line b { text-align: end; font-variant-numeric: tabular-nums; }
.line.total { border-bottom: 0; font-weight: 600; }
@media (max-width: 1100px) { .cols { grid-template-columns: minmax(0, 1fr); } }
@media (max-width: 600px) { .fld { grid-template-columns: minmax(0, 1fr) 76px 48px; } .body { max-width: 180px; } }
</style>

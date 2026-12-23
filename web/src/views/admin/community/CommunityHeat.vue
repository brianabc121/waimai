<script setup lang="ts">
// "热度和跨地区" (docs/PLAZA_HEAT_DESIGN.md §9): the heat's rules, their
// "试算" on the last 30 days by the numbers on the page, saved or not, and
// the posts with a heat taken apart. Reading posts further away is the next
// part: until then the switch stops at "只算热度，先不扩".
import { computed, onMounted, ref, watch } from 'vue'
import { t } from '../../../i18n'
import { communityError } from '../../../posts'
import { ago, fmtDateTime } from '../util'
import {
  HEAT_KINDS, HEAT_TIERS_MAX, HEAT_TOPICS, cleanRules, heatPost, heatPosts, heatRules, runHeat, saveHeatRules, tryHeatRules,
  type HeatChange, type HeatDiff, type HeatPostDetail, type HeatPostList, type HeatPostRow, type HeatRules, type HeatRulesPage, type HeatTry,
} from './heat'

const tab = ref<'rules' | 'try' | 'posts'>('rules')
const page = ref<HeatRulesPage | null>(null), r = ref<HeatRules | null>(null)
const error = ref(''), saved = ref(false), busy = ref(false)
const savedJSON = ref('')
const dirty = computed(() => !!r.value && JSON.stringify(cleanRules(r.value)) !== savedJSON.value)

function take(p: HeatRulesPage) {
  page.value = p
  r.value = JSON.parse(JSON.stringify(p.rules))
  savedJSON.value = JSON.stringify(cleanRules(p.rules))
}
async function load() {
  try { take(await heatRules()) } catch (e) { error.value = communityError(e) }
}
onMounted(load)

async function save() {
  if (!r.value) return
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
  r.value = JSON.parse(JSON.stringify(page.value.defaults))
  r.value!.mode = mode
  saved.value = false
}
function addTier() {
  if (!r.value || r.value.tiers.length >= HEAT_TIERS_MAX) return
  const last = r.value.tiers[r.value.tiers.length - 1]
  r.value.tiers.push(last && !last.all ? { heat: last.heat * 2, km: last.km * 2, gate: 'review' } : { heat: 100, km: 100, gate: 'auto' })
}
function setAll(i: number, all: boolean) {
  const x = r.value!.tiers[i]
  x.all = all
  if (!all && !x.km) x.km = (r.value!.tiers[i - 1]?.km ?? 50) * 2
}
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
  const k = head === 'points' ? t('cy.ht.d.points', { k: t('cy.ht.k.' + kind) }) : t('cy.ht.d.' + head)
  if (head === 'tiers' || head === 'topics') return t('cy.ht.d.changed', { k })
  const v = (x: unknown) => head === 'mode' ? t('cy.ht.mode_' + x) : String(x)
  return t('cy.ht.d.fromto', { k, from: v(d.from), to: v(d.to) })
}
const logLine = (c: HeatChange) => c.changes.map(diffText).join('；')

// ---- 试算 ----
const out = ref<HeatTry | null>(null), trying = ref(false), triedJSON = ref(''), allCities = ref(false)
async function runTry() {
  if (!r.value) return
  const rules = cleanRules(r.value)
  trying.value = true; error.value = ''
  try { out.value = await tryHeatRules(rules); triedJSON.value = JSON.stringify(rules) } catch (e) { out.value = null; error.value = communityError(e) } finally { trying.value = false }
}
function goTry() { tab.value = 'try'; void runTry() }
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
const list = ref<HeatPostList | null>(null), tier = ref(0), country = ref(''), pageNo = ref(1)
async function loadPosts() {
  try { list.value = await heatPosts(tier.value, country.value, pageNo.value) } catch (e) { error.value = communityError(e) }
}
// the heat worked out now instead of at the worker's next turn
const running = ref(false), ran = ref(-1)
async function runNow() {
  running.value = true; error.value = ''; ran.value = -1
  try { ran.value = (await runHeat()).changed; await loadPosts() } catch (e) { error.value = communityError(e) } finally { running.value = false }
}
watch([tier, country], () => { pageNo.value = 1; void loadPosts() })
watch(pageNo, loadPosts)
const lastPage = computed(() => Math.max(1, Math.ceil((list.value?.total ?? 0) / 20)))
function tierText(p: { tier: number }, rules: HeatRules): string {
  const x = rules.tiers[p.tier - 1]
  if (!x) return t('cy.ht.below')
  return x.all ? t('cy.ht.would_all') : t('cy.ht.would_km', { km: x.km })
}
const signed = (n: number) => (n > 0 ? '+' : '') + n

const cur = ref<HeatPostDetail | null>(null)
async function open(id: number) {
  error.value = ''
  try { cur.value = await heatPost(id) } catch (e) { error.value = communityError(e) }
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
        <button v-if="tab === 'rules'" type="button" class="btn" :disabled="trying" data-testid="cyh-try" @click="goTry">{{ t('cy.ht.try_btn') }}</button>
        <button type="button" class="btn primary" :disabled="busy || !dirty" data-testid="cyh-save" @click="save">{{ tab === 'try' ? t('cy.ht.try_save') : t('cy.ht.save') }}</button>
      </template>
    </div>
    <div v-if="error" class="banner bad" data-testid="cyh-error">{{ error }}</div>

    <!-- 规则 -->
    <template v-if="tab === 'rules' && r && page">
      <p class="muted small intro">{{ t('cy.ht.intro') }}</p>
      <div class="card modebar">
        <b>{{ t('cy.ht.mode') }}</b>
        <div class="seg light">
          <button type="button" :class="{ on: r.mode === 'off' }" data-testid="cyh-mode-off" @click="r.mode = 'off'">{{ t('cy.ht.mode_off') }}</button>
          <button type="button" :class="{ on: r.mode === 'watch' }" data-testid="cyh-mode-watch" @click="r.mode = 'watch'">{{ t('cy.ht.mode_watch') }}</button>
          <button type="button" disabled :title="t('cy.ht.mode_on_soon')" data-testid="cyh-mode-on">{{ t('cy.ht.mode_on') }}</button>
        </div>
        <span class="grow"></span>
        <span class="small muted" data-testid="cyh-now">{{ t('cy.ht.now', { n: page.hot }) }} · {{ page.ran_at ? t('cy.ht.ran', { t: ago(page.ran_at) }) : t('cy.ht.never') }}</span>
        <p class="small muted wide">{{ r.mode === 'off' ? t('cy.ht.mode_off_hint') : t('cy.ht.mode_watch_hint') }} {{ t('cy.ht.mode_on_soon') }}</p>
      </div>

      <div class="cols">
        <div class="col">
          <div class="card">
            <h3>{{ t('cy.ht.how') }} <small class="muted">{{ t('cy.ht.how_hint') }}</small></h3>
            <label v-for="k in HEAT_KINDS" :key="k" class="fld">
              <span>{{ t('cy.ht.k.' + k) }}<small class="muted">{{ t('cy.ht.kh.' + k) }}</small></span>
              <input v-model.number="r.points[k]" type="number" min="0" max="20" step="0.1" :data-testid="'cyh-pt-' + k" /><em>{{ t('cy.ht.per_person') }}</em>
            </label>
            <label class="fld">
              <span>{{ t('cy.ht.k.report') }}<small class="muted">{{ t('cy.ht.kh.report') }}</small></span>
              <input v-model.number="r.points.report" type="number" min="-50" max="0" step="1" data-testid="cyh-pt-report" /><em>{{ t('cy.ht.per_report') }}</em>
            </label>
            <label class="fld">
              <span>{{ t('cy.ht.window') }}<small class="muted">{{ t('cy.ht.window_hint') }}</small></span>
              <input v-model.number="r.window_days" type="number" min="1" max="30" data-testid="cyh-window" /><em>{{ t('cy.ht.days') }}</em>
            </label>
            <label class="fld">
              <span>{{ t('cy.ht.new') }}<small class="muted">{{ t('cy.ht.new_hint', { n: 7 }) }}</small></span>
              <input v-model.number="r.new_factor" type="number" min="0" max="1" step="0.1" data-testid="cyh-new" /><em>{{ t('cy.ht.people') }}</em>
            </label>
            <p class="note small">{{ t('cy.ht.fixed') }}</p>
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
            <div class="scroll">
              <table class="tbl tiers" data-testid="cyh-tiers">
                <thead><tr><th></th><th>{{ t('cy.ht.t_heat') }}</th><th>{{ t('cy.ht.t_km') }}</th><th>{{ t('cy.ht.t_gate') }}</th><th>{{ t('cy.ht.t_posts') }}</th><th></th></tr></thead>
                <tbody>
                  <tr v-for="(x, i) in r.tiers" :key="i" data-testid="cyh-tier">
                    <td><span class="tag brand">{{ t('cy.ht.tier', { n: i + 1 }) }}</span></td>
                    <td><input v-model.number="x.heat" type="number" min="1" max="1000000" :data-testid="'cyh-tier-heat-' + i" /></td>
                    <td class="km">
                      <input v-if="!x.all" v-model.number="x.km" type="number" min="1" max="5000" :data-testid="'cyh-tier-km-' + i" />
                      <span v-if="!x.all">{{ t('cy.ht.km') }}</span>
                      <label v-if="i === r.tiers.length - 1" class="chk"><input type="checkbox" :checked="!!x.all" :data-testid="'cyh-tier-all-' + i" @change="setAll(i, ($event.target as HTMLInputElement).checked)" /> {{ t('cy.ht.all') }}</label>
                    </td>
                    <td><select v-model="x.gate" :data-testid="'cyh-tier-gate-' + i"><option value="auto">{{ t('cy.ht.gate.auto') }}</option><option value="review">{{ t('cy.ht.gate.review') }}</option></select></td>
                    <td class="muted">{{ tierPosts ? t('cy.ht.n_posts', { n: tierPosts[i] ?? 0 }) : t('cy.ht.try_first') }}</td>
                    <td><button type="button" class="btn link" :title="t('cy.ht.drop_tier')" :data-testid="'cyh-tier-drop-' + i" @click="r.tiers.splice(i, 1)">✕</button></td>
                  </tr>
                </tbody>
              </table>
            </div>
            <div class="row wrap">
              <button type="button" class="btn link" :disabled="r.tiers.length >= HEAT_TIERS_MAX || !!r.tiers[r.tiers.length - 1]?.all" data-testid="cyh-tier-add" @click="addTier">{{ t('cy.ht.add_tier') }}</button>
              <span class="muted small">{{ t('cy.ht.tiers_max') }}</span>
            </div>
            <p class="note small" data-testid="cyh-reach-note">{{ r.tiers.length ? t('cy.ht.reach_note', { list: reachNote }) : t('cy.ht.no_tiers') }}</p>
          </div>
          <div class="card">
            <h3>{{ t('cy.ht.topics') }}</h3>
            <div class="row wrap">
              <label v-for="k in HEAT_TOPICS" :key="k" class="chk pill"><input type="checkbox" :checked="r.topics.includes(k)" :data-testid="'cyh-topic-' + k" @change="toggleTopic(k)" /> {{ t('cy.ht.topic.' + k) }}</label>
            </div>
            <p class="note small">{{ t('cy.ht.topics_hint') }}</p>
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
        <span class="small grow" data-testid="cyh-try-intro">{{ out ? t('cy.ht.try_intro', { days: out.days, n: out.posts }) : t('cy.ht.try_running') }}
          <template v-if="out?.capped"> {{ t('cy.ht.try_capped', { n: out.posts }) }}</template></span>
        <button type="button" class="btn small" :disabled="trying" data-testid="cyh-try-again" @click="runTry">{{ trying ? t('cy.ht.try_running') : t('cy.ht.try_run') }}</button>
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
      <p class="muted small intro">{{ t('cy.ht.p_intro') }} {{ list.ran_at ? t('cy.ht.ran', { t: ago(list.ran_at) }) : t('cy.ht.never') }}</p>
      <div class="card">
        <div class="row wrap filters">
          <div class="seg light">
            <button type="button" :class="{ on: tier === 0 }" data-testid="cyh-f-all" @click="tier = 0">{{ t('cy.ht.f_all', { n: list.all }) }}</button>
            <button type="button" :class="{ on: tier === 1 }" data-testid="cyh-f-tier" @click="tier = 1">{{ t('cy.ht.f_tier', { n: list.tiered }) }}</button>
          </div>
          <label class="small">{{ t('cy.ht.f_country') }}
            <select v-model="country" data-testid="cyh-f-country"><option value="">{{ t('cy.ht.f_any') }}</option><option v-for="c in list.countries" :key="c" :value="c">{{ c }}</option></select></label>
          <span class="grow"></span>
          <span v-if="ran >= 0" class="small ok" data-testid="cyh-ran" :data-n="ran">✓ {{ t('cy.ht.run_done', { n: ran }) }}</span>
          <button type="button" class="btn small" :disabled="running" data-testid="cyh-run" @click="runNow">{{ running ? t('cy.ht.try_running') : t('cy.ht.run') }}</button>
        </div>
        <div class="scroll">
          <table class="tbl posts" data-testid="cyh-posts">
            <thead><tr><th>{{ t('cy.ht.h_post') }}</th><th>{{ t('cy.ht.h_from') }}</th><th>{{ t('cy.ht.h_heat') }}</th><th>{{ t('cy.ht.h_tier') }}</th><th>{{ t('cy.ht.h_note') }}</th><th></th></tr></thead>
            <tbody>
              <tr v-if="!list.posts.length"><td colspan="6" class="muted">{{ t('cy.ht.p_none') }}</td></tr>
              <tr v-for="p in list.posts" :key="p.id" data-testid="cyh-post" :data-id="p.id" :data-heat="p.heat">
                <td class="pcell"><img v-if="p.thumb" :src="p.thumb" alt="" /><div><div class="body">{{ p.body }}</div><small class="muted">{{ p.author }} · {{ who(p) }}</small></div></td>
                <td>{{ p.city }} <small class="muted">{{ p.country }}</small></td>
                <td><b class="heat">🔥 {{ p.heat }}</b><small v-if="p.today" :class="p.today > 0 ? 'ok' : 'muted'">{{ t('cy.ht.today', { n: signed(p.today) }) }}</small></td>
                <td><template v-if="p.tier">{{ t('cy.ht.tier', { n: p.tier }) }}<small class="muted">{{ tierText(p, list.rules) }}</small></template><span v-else class="muted">{{ t('cy.ht.below') }}</span></td>
                <td class="notes">
                  <span v-if="!p.takes" class="tag">{{ t('cy.ht.n_stays') }}</span>
                  <span v-else-if="p.tier" class="tag" :class="list.rules.tiers[p.tier - 1]?.gate === 'review' ? 'warn' : 'info'">{{ list.rules.tiers[p.tier - 1]?.gate === 'review' ? t('cy.ht.n_review') : t('cy.ht.n_auto') }}</span>
                  <span v-if="p.reports" class="tag bad">{{ t('cy.ht.n_reports') }}</span>
                  <span v-if="p.new_pct >= 60" class="tag warn">{{ t('cy.ht.n_new', { pct: p.new_pct }) }}</span>
                </td>
                <td><button type="button" class="btn small" data-testid="cyh-post-open" @click="open(p.id)">{{ t('cy.ht.detail') }}</button></td>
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
        <div class="small muted">{{ t('cy.ht.d_log') }}</div>
        <div v-for="(l, i) in cur.log" :key="i" class="logline small"><span class="muted">{{ fmtDateTime(l.at) }}</span>
          <span>{{ t(l.what === 'up' ? 'cy.ht.d_up' : l.tier ? 'cy.ht.d_down' : 'cy.ht.d_down0', { heat: l.heat, tier: l.tier }) }}</span></div>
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
.tiers th, .tiers td { padding: 7px 5px; }
.tiers input[type='number'] { width: 76px; }
.tiers td.km { display: flex; gap: 6px; align-items: center; }
.chk { display: inline-flex; gap: 6px; align-items: center; white-space: nowrap; }
.chk.pill { border: 1px solid var(--line); border-radius: 8px; padding: 5px 10px; }
.foot { justify-content: flex-end; }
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

<script setup lang="ts">
// The jobs channel (docs/SECONDHAND_JOBS_DESIGN.md §7.3, screen 06), one of
// the plaza's three channels since 2026-12-01 (PlazaFrame: the mall's place
// and the search are in the plaza's bar): nearest / newest / best paid, a
// filter, the industries in a row and the kinds of job of the one chosen
// (docs/OPEN_HIRING_DESIGN.md §5.2), and the jobs of stores and businesses
// near the mall's place, "发招聘" at the corner (§6.1). No guessing what
// someone likes. It is read in the plaza's city
// (docs/PLAZA_RADIUS_DESIGN.md §6.5): "全城" is the city's 100 km, then
// what is farther in its country; 3–10 km are from where the customer is.
// On a computer (docs/PLAZA_PC_DESIGN.md §10, 效果图 08) the list is on the
// left and a job on the right: one picked on the left comes in beside it and
// the address becomes /jobs/<id>, the list staying as it was (App.vue keeps
// it under that address, as for a window over a list). "发招聘" is in the
// plaza's first row; the industries, their kinds of job and the filter are
// buttons of its second row, each with a small panel, and take effect at
// once (§21); the hint to fill in one's seeker card heads the list. With no
// job at all, near or farther, the page is one wide card that says so, with
// 看看全城, 重置 or 发招聘 (2026-12-29, §22), not a narrow column and an
// empty right.
import { computed, onActivated, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter, type RouteLocationRaw } from 'vue-router'
import { loadCustomer, loginRoute } from '../../customer'
import { t } from '../../i18n'
import { FILTER_PERKS, catName, hireTree, indIcon, indName, jobError, jobs, langName, loadHireTree, myApplications, mySeekerCard, perkName, type JobCard } from '../../jobs'
import { mall, regionName, shortPlace, start } from '../../mall'
import { channelCity, type PlazaCity } from '../../plaza'
import { overFrom, overTo } from '../../plazaOverlay'
import { adMoreBy, adSeenBy } from '../../tgAd'
import { wide } from '../../wide'
import CityLinks from '../mall/CityLinks.vue'
import MallLocation from '../mall/MallLocation.vue'
import PlazaCities from '../plaza/PlazaCities.vue'
import PlazaFrame from '../plaza/PlazaFrame.vue'
import PzPick from '../plaza/PzPick.vue'
import JobBody from './JobBody.vue'
import JobItem from './JobItem.vue'

const route = useRoute(), router = useRouter()
const FILTER_LANGS = ['zh', 'yue', 'nan', 'en', 'tl'] as const
const KMS = [3, 5, 10, 0] as const

const ask = reactive({ ind: '', cat: '', q: '', sort: 'near', kind: '', poster: '', perks: [] as string[], lang: '', minPay: '', minUnit: 'day', km: 10 as number })
const typed = ref('')
const list = ref<JobCard[] | null>(null)
const cats = ref<string[]>([])
// the industries with jobs here, the most first, and how many
const inds = ref<{ code: string; n: number }[]>([])
const showInds = ref(false), showPost = ref(false)
const more = ref(false), busy = ref(false), error = ref(''), on = ref(true)
const showLoc = ref(false), showFilter = ref(false)
const { list: cityList, city, choosing, init: initCity, pick } = channelCity()
// past the city's 100 km, once "全城" is all shown
const far = ref<JobCard[]>([]), farMore = ref(false)
const applied = ref(new Set<number>())
const noCard = ref(false)

const spot = computed(() => {
  const l = mall.loc
  return l && l.lat != null && l.lng != null ? { lat: l.lat, lng: l.lng } : null
})
const place = computed(() => city.value?.name ?? (mall.loc ? shortPlace(mall.loc.name || regionName(mall.loc.region)) : t('jb.choose_loc')))
const ranged = computed(() => !!(spot.value || city.value))
const rangeName = computed(() => ask.km ? t('jb.range', { km: ask.km }) : city.value ? t('jb.city_km', { km: city.value.radius_km }) : t('jb.city'))
const filters = computed(() => (ask.kind ? 1 : 0) + (ask.poster ? 1 : 0) + ask.perks.length + (ask.lang ? 1 : 0) + (Number(ask.minPay) > 0 ? 1 : 0))
const narrowed = computed(() => !!(ask.ind || ask.cat || ask.q || filters.value))
// the row: the industries with jobs here (§5.2), the chosen one kept in it
const indRow = computed(() => {
  const row = inds.value.map(i => i.code)
  if (ask.ind && !row.includes(ask.ind)) row.unshift(ask.ind)
  return row
})
// every industry on offer for "全部行业", with its count here
const allInds = computed(() => (hireTree.value?.industries ?? []).filter(i => i.active).map(i => ({ code: i.code, n: inds.value.find(x => x.code === i.code)?.n ?? 0 })))
// the kinds of job of the industry chosen, on offer
const indCats = computed(() => !ask.ind ? [] : (hireTree.value?.cats ?? []).filter(c => c.industry === ask.ind && c.active && cats.value.includes(c.code)).map(c => c.code))
function pickInd(i: string) { ask.ind = i; ask.cat = ''; showInds.value = false }

let seq = 0
const asked = (offset: number, isFar = false) => ({
  lat: spot.value?.lat, lng: spot.value?.lng, ind: ask.ind, cat: ask.cat, q: ask.q, sort: ask.sort, kind: ask.kind, poster: ask.poster, perks: ask.perks, lang: ask.lang,
  min_pay: Number(ask.minPay) > 0 ? Math.round(Number(ask.minPay) * 100) : undefined, min_unit: Number(ask.minPay) > 0 ? ask.minUnit : undefined,
  km: ranged.value ? ask.km : undefined, plaza: city.value?.id, far: isFar ? 1 as const : undefined, offset,
  // ads by 附近 in the city's circle, and in a search there (docs/LISTING_ADS_DESIGN.md TG63, §20.7); the ads of the pages before (TG67)
  ads: !isFar && ask.sort === 'near' && city.value ? 1 as const : undefined,
  seen: !isFar && offset ? adSeenBy(list.value, j => j.id) : undefined,
})
// where the next page starts: an ad from further down makes a page longer (TG66)
let next = 0
// what the filter asks, and what the list on the page was read for
function filterKey() { return [ask.kind, ask.poster, ask.perks.join(','), ask.lang, ask.minPay, ask.minUnit].join('|') }
let listedFilter = ''
async function load(reset = true) {
  const n = ++seq
  busy.value = true; error.value = ''
  if (reset) { far.value = []; farMore.value = false; listedFilter = filterKey() }
  try {
    const p = await jobs(asked(reset ? 0 : next))
    if (n !== seq) return
    list.value = reset ? p.jobs : adMoreBy(list.value ?? [], p.jobs, j => j.id)
    next = p.next ?? list.value.length
    more.value = p.more; on.value = p.on; cats.value = p.cats
    if (reset) inds.value = p.inds ?? []
    if (!p.more && !ask.km && city.value) {
      const f = await jobs(asked(0, true))
      if (n !== seq) return
      far.value = f.jobs; farMore.value = f.more
    }
  } catch (e) { if (n === seq) error.value = jobError(e) }
  if (n === seq) busy.value = false
}
async function loadFar() {
  const n = seq
  busy.value = true
  try {
    const f = await jobs(asked(far.value.length, true))
    if (n === seq) { far.value = [...far.value, ...f.jobs]; farMore.value = f.more }
  } catch (e) { if (n === seq) error.value = jobError(e) }
  if (n === seq) busy.value = false
}
watch(() => [spot.value?.lat, spot.value?.lng, ask.ind, ask.cat, ask.q, ask.sort, ask.km, city.value?.id].join('|'), () => void load())
function pickCity(c: PlazaCity) { pick(c) }
// On a computer a filter takes effect at once. The sheet of a phone waits
// for "看职位", but however it closes (a tap beside it, "重置" on the page),
// the list is read again when what is asked is not what it shows (F11b-7).
watch(() => [filterKey(), showFilter.value] as const, ([k, open]) => { if ((wide.value || !open) && k !== listedFilter) void load() })
// how many of "更多条件" (the least pay, the language) are asked
const moreN = computed(() => (ask.lang ? 1 : 0) + (Number(ask.minPay) > 0 ? 1 : 0))
// what is asked, in a few words, at the end of the second row on a computer
const asking = computed(() => [ranged.value ? rangeName.value : '', ask.ind ? indName(ask.ind) : '', ask.kind ? t('jb.kind.' + ask.kind) : '', ask.poster ? t('jb.f.poster_' + ask.poster) : '', ...ask.perks.map(perkName),
  ask.lang ? langName(ask.lang) : ''].filter(Boolean).join(' · '))

// the job beside the list on a computer: the one at the address, else the first
const picked = computed(() => {
  const m = /^\/jobs\/(\d+)$/.exec(route.path)
  return wide.value && m ? Number(m[1]) : 0
})
const beside = computed(() => picked.value || list.value?.[0]?.id || far.value[0]?.id || 0)
// no job to show at all: one wide card on a computer, not the list and the job beside it
const nothing = computed(() => !!list.value && !list.value.length && !far.value.length)
function jobTo(id: number): RouteLocationRaw {
  if (!wide.value) return `/jobs/${id}`
  if (!picked.value) return overTo(route, `/jobs/${id}`)
  // from one job to another the list stays, and back goes to where the list was opened from
  const from = overFrom()
  return from ? { path: `/jobs/${id}`, state: { over: from }, replace: true } : { path: `/jobs/${id}`, replace: true }
}

function search() { ask.q = typed.value.trim() }
function toggle(list: string[], v: string) { const i = list.indexOf(v); if (i >= 0) list.splice(i, 1); else list.push(v) }
function resetFilter() { ask.kind = ''; ask.poster = ''; ask.perks = []; ask.lang = ''; ask.minPay = '' }
// nothing found: the industry, the words and the filters off
function resetAll() { resetFilter(); pickInd(''); ask.q = ''; typed.value = '' }
function applyFilter() { showFilter.value = false }
const kmText = (k: number) => k ? `${k} km` : city.value ? t('jb.city_km', { km: city.value.radius_km }) : t('jb.city')

async function goCard() {
  if (!(await loadCustomer())) { void router.push(loginRoute('/me/jobs/card')); return }
  void router.push('/me/jobs/card')
}

// "发招聘" (§6.1): a store posts in its back office; a company or shop not
// on the platform signs up free as a business that only hires
function postAsStore() { showPost.value = false; void router.push('/merchant/hiring') }
function postAsCompany() { showPost.value = false; void router.push('/signup?from=jobs') }
// a person, for their home or a one-off job (docs/OPEN_HIRING_DESIGN.md §6.1): signed in first
async function postAsPerson() {
  showPost.value = false
  if (!(await loadCustomer())) { void router.push(loginRoute('/me/hiring/new')); return }
  void router.push('/me/hiring/new')
}

async function mine() {
  if (await loadCustomer()) {
    const [apps, card] = await Promise.all([myApplications().catch(() => null), mySeekerCard().catch(() => null)])
    applied.value = new Set((apps?.applications ?? []).filter(a => a.status !== 'withdrawn').map(a => a.job.id))
    noCard.value = !!card && !card.card
  } else noCard.value = true
}
onMounted(async () => {
  void start()
  void loadHireTree().catch(() => {})
  if (!(await initCity())) void load()
  await mine()
})
// kept while a job is looked at (App.vue): back here, what was just sent shows as sent
let shown = false
onActivated(() => { if (shown) void mine(); shown = true })
</script>

<template>
  <PlazaFrame channel="jobs" data-testid="jobs-home" :where="place" where-id="jobs-loc" :country="city?.country"
    v-model="typed" :query="ask.q" :placeholder="t('jb.search_ph')" search-id="jobs-search" @search="search" @clear="typed = ''; ask.q = ''"
    @where="cityList ? choosing = true : showLoc = true">
    <template v-if="wide" #sort>
      <div class="pz-seg" role="tablist">
        <button v-for="s in ['near', 'new', 'pay']" :key="s" type="button" role="tab" :aria-selected="ask.sort === s" :class="{ on: ask.sort === s }" :data-sort="s" @click="ask.sort = s">{{ t('jb.sort.' + s) }}</button>
      </div>
    </template>
    <!-- "发招聘" in the plaza's first row on a computer, at the corner of a phone -->
    <template v-if="on" #act>
      <button type="button" class="pz-fab" data-testid="jobs-post" @click="showPost = true">
        <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="2.8" stroke-linecap="round"><path d="M12 5v14M5 12h14" /></svg>{{ t('jb.post') }}</button>
    </template>
    <!-- the filters as buttons of the second row on a computer (docs/PLAZA_PC_DESIGN.md §21, 效果图 plaza-simple-screens/05) -->
    <template v-if="wide" #tools>
      <PzPick :label="ask.ind ? indName(ask.ind) : t('jb.f.ind')" :on="!!ask.ind" tid="jobs-f-ind" :width="320">
        <template #default="{ close }">
          <nav class="k-list" data-testid="jobs-inds">
            <button type="button" :class="{ on: !ask.ind }" @click="pickInd(''); close()">{{ t('jb.all') }}</button>
            <button v-for="i in indRow" :key="i" type="button" :class="{ on: ask.ind === i }" :data-ind="i" @click="pickInd(i); close()">
              <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path :d="indIcon(i)" /></svg>{{ indName(i) }}</button>
            <button type="button" class="k-all" data-testid="jobs-all-inds" @click="showInds = true; close()">{{ t('jb.all_inds') }} ›</button>
          </nav>
        </template>
      </PzPick>
      <PzPick v-if="indCats.length" :label="ask.cat ? catName(ask.cat) : t('jb.f.cat')" :on="!!ask.cat" tid="jobs-f-cat" :width="300">
        <template #default="{ close }">
          <nav class="k-list" data-testid="jobs-cats">
            <button type="button" :class="{ on: !ask.cat }" @click="ask.cat = ''; close()">{{ t('jb.all') }}</button>
            <button v-for="c in indCats" :key="c" type="button" :class="{ on: ask.cat === c }" :data-cat="c" @click="ask.cat = c; close()">{{ catName(c) }}</button>
          </nav>
        </template>
      </PzPick>
      <PzPick :label="ask.kind ? t('jb.kind.' + ask.kind) : t('jb.f.kind')" :on="!!ask.kind" tid="jobs-f-kind">
        <template #default="{ close }">
          <div class="k-chips"><button v-for="k in ['full', 'part', 'hourly', 'gig']" :key="k" type="button" :class="{ on: ask.kind === k }" :data-fkind="k" @click="ask.kind = ask.kind === k ? '' : k; close()">{{ t('jb.kind.' + k) }}</button></div>
        </template>
      </PzPick>
      <PzPick :label="ask.poster ? t('jb.f.poster_' + ask.poster) : t('jb.f.poster')" :on="!!ask.poster" tid="jobs-f-poster" :width="220">
        <template #default="{ close }">
          <div class="k-chips"><button v-for="p in ['merchant', 'person']" :key="p" type="button" :class="{ on: ask.poster === p }" :data-fposter="p" @click="ask.poster = ask.poster === p ? '' : p; close()">{{ t('jb.f.poster_' + p) }}</button></div>
        </template>
      </PzPick>
      <PzPick :label="ask.perks.length === 1 ? perkName(ask.perks[0]) : ask.perks.length ? `${t('jb.f.perks')} · ${ask.perks.length}` : t('jb.f.perks')" :on="ask.perks.length > 0" tid="jobs-f-perks">
        <template #default="{ close }">
          <div class="k-chips"><button v-for="p in FILTER_PERKS" :key="p" type="button" :class="{ on: ask.perks.includes(p) }" :data-fperk="p" @click="toggle(ask.perks, p)">{{ perkName(p) }}</button></div>
          <div class="k-foot"><button type="button" @click="ask.perks = []">{{ t('jb.f.reset') }}</button><button type="button" class="k-done" @click="close()">{{ t('jb.sc.done') }}</button></div>
        </template>
      </PzPick>
      <PzPick v-if="ranged" :label="kmText(ask.km)" tid="jobs-f-km" :width="260">
        <template #default="{ close }">
          <div class="k-chips"><button v-for="k in KMS" :key="k" type="button" :class="{ on: ask.km === k }" :data-km="k" @click="ask.km = k; close()">{{ kmText(k) }}</button></div>
        </template>
      </PzPick>
      <PzPick :label="moreN ? `${t('jb.f.more')} · ${moreN}` : t('jb.f.more')" :on="moreN > 0" tid="jobs-more-ask" :width="300">
        <template #default="{ close }">
          <h4>{{ t('jb.f.min_pay') }}</h4>
          <div class="k-range"><input v-model.lazy="ask.minPay" type="number" min="0" inputmode="decimal" :aria-label="t('jb.f.min_pay')" data-testid="jobs-min-pay" @keydown.enter="close()" /></div>
          <div class="k-chips"><button v-for="u in ['hour', 'day', 'month']" :key="u" type="button" :class="{ on: ask.minUnit === u }" @click="ask.minUnit = u">{{ t('jb.unit.' + u) }}</button></div>
          <h4>{{ t('jb.f.lang') }}</h4>
          <div class="k-chips"><button v-for="l in FILTER_LANGS" :key="l" type="button" :class="{ on: ask.lang === l }" @click="ask.lang = ask.lang === l ? '' : l">{{ langName(l) }}</button></div>
          <div class="k-foot"><button type="button" @click="ask.minPay = ''; ask.lang = ''">{{ t('jb.f.reset') }}</button><button type="button" class="k-done" @click="close()">{{ t('jb.sc.done') }}</button></div>
        </template>
      </PzPick>
    </template>
    <template v-if="wide" #info>
      <span data-testid="jobs-range">{{ asking }}</span>
      <button v-if="filters || ask.ind" type="button" class="pz-reset" data-testid="jobs-reset" @click="resetFilter(); pickInd('')">{{ t('jb.f.reset') }}</button>
    </template>

    <template v-if="!wide">
      <div v-if="noCard" class="cardtip" data-testid="jobs-card-tip">
        <span class="ic"><svg viewBox="0 0 24 24" width="19" height="19" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="5" width="18" height="14" rx="2" /><circle cx="9" cy="11" r="2.2" /><path d="M5.8 16.2c.7-1.6 1.8-2.4 3.2-2.4s2.5.8 3.2 2.4M14.5 10h4M14.5 13.5h3" /></svg></span>
        <span class="grow"><b>{{ t('jb.card_prompt') }}</b><small>{{ t('jb.card_prompt_sub') }}</small></span>
        <button type="button" class="btn gold small" data-testid="jobs-card-go" @click="goCard">{{ t('jb.card_go') }}</button>
      </div>
      <div class="pz-sub">
        <div class="pz-seg" role="tablist">
          <button v-for="s in ['near', 'new', 'pay']" :key="s" type="button" role="tab" :aria-selected="ask.sort === s" :class="{ on: ask.sort === s }" :data-sort="s" @click="ask.sort = s">{{ t('jb.sort.' + s) }}</button>
        </div>
        <div class="pz-end">
          <span v-if="ranged" data-testid="jobs-range">{{ rangeName }}</span>
          <button type="button" class="pz-filter" :class="{ on: filters }" data-testid="jobs-filter" @click="showFilter = true">{{ t('jb.filter') }}<template v-if="filters"> {{ filters }}</template>
            <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M4 8h9M19 8h1M4 16h1M11 16h9" /><circle cx="16" cy="8" r="2.4" /><circle cx="8" cy="16" r="2.4" /></svg></button>
        </div>
      </div>
      <nav class="pz-chips" data-testid="jobs-inds">
        <button type="button" :class="{ on: !ask.ind }" @click="pickInd('')">{{ t('jb.all') }}</button>
        <button v-for="i in indRow" :key="i" type="button" :class="{ on: ask.ind === i }" :data-ind="i" @click="pickInd(i)">
          <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path :d="indIcon(i)" /></svg>{{ indName(i) }}</button>
        <button type="button" data-testid="jobs-all-inds" @click="showInds = true">{{ t('jb.all_inds') }} ›</button>
      </nav>
      <nav v-if="indCats.length" class="jcats" data-testid="jobs-cats">
        <button type="button" :class="{ on: !ask.cat }" @click="ask.cat = ''">{{ t('jb.all') }}</button>
        <button v-for="c in indCats" :key="c" type="button" :class="{ on: ask.cat === c }" :data-cat="c" @click="ask.cat = c">{{ catName(c) }}</button>
      </nav>
    </template>

    <div :class="{ jsplit: wide && !nothing }">
      <div class="jleft">
        <button v-if="wide && noCard" type="button" class="cardtip slim" data-testid="jobs-card-tip" @click="goCard">
          <span class="ic"><svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="5" width="18" height="14" rx="2" /><circle cx="9" cy="11" r="2.2" /><path d="M5.8 16.2c.7-1.6 1.8-2.4 3.2-2.4s2.5.8 3.2 2.4M14.5 10h4M14.5 13.5h3" /></svg></span>
          <span class="grow"><b>{{ t('jb.card_prompt') }}</b><small>{{ t('jb.card_prompt_sub') }}</small></span>
          <span class="go">›</span>
        </button>
        <div v-if="error" class="banner bad">{{ error }}</div>
        <div v-else-if="!on" class="card empty">{{ t('jb.off') }}</div>
        <div v-else-if="!list" class="muted">{{ t('loading') }}</div>
        <template v-else>
          <div class="jlist" :class="{ dim: busy }" data-testid="jobs-list">
            <JobItem v-for="j in list" :key="j.id" :job="j" :applied="applied.has(j.id)" :to="jobTo(j.id)" :on="wide && beside === j.id" />
          </div>
          <div v-if="!list.length" class="card empty" data-testid="jobs-none">
            <span class="em-art" aria-hidden="true"><svg viewBox="0 0 48 48" width="44" height="44" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linejoin="round" stroke-linecap="round"><rect x="6" y="14" width="36" height="26" rx="4" /><path d="M17 14v-3a3 3 0 0 1 3-3h8a3 3 0 0 1 3 3v3M6 25h36" /><path d="M21 25v4h6v-4" /></svg></span>
            <b>{{ narrowed ? t('jb.none_filtered') : t('jb.none') }}</b>
            <span v-if="ranged && ask.km || narrowed || on" class="em-acts">
              <button v-if="ranged && ask.km" type="button" class="btn primary" data-testid="jobs-city" @click="ask.km = 0">{{ t('jb.see_city') }}</button>
              <button v-if="narrowed" type="button" class="btn" data-testid="jobs-none-reset" @click="resetAll">{{ t('jb.f.reset') }}</button>
              <button v-else-if="on && !(ranged && ask.km)" type="button" class="btn primary" data-testid="jobs-none-post" @click="showPost = true">{{ t('jb.post') }}</button>
            </span>
          </div>
          <button v-if="more" type="button" class="btn block" :disabled="busy" data-testid="jobs-more" @click="load(false)">{{ t('jb.more') }}</button>
          <template v-else-if="far.length && city">
            <div class="farline" data-testid="jobs-far">{{ t('pz.far_line', { km: city.radius_km }) }}</div>
            <div class="jlist" :class="{ dim: busy }" data-testid="jobs-far-list">
              <JobItem v-for="j in far" :key="j.id" :job="j" :applied="applied.has(j.id)" :to="jobTo(j.id)" :on="wide && beside === j.id" />
            </div>
            <button v-if="farMore" type="button" class="btn block" :disabled="busy" data-testid="jobs-far-more" @click="loadFar">{{ t('jb.more') }}</button>
          </template>
          <p v-else-if="ranged && ask.km && list.length" class="end">{{ t('jb.end_near', { km: ask.km }) }} · <button type="button" class="linkish" data-testid="jobs-city" @click="ask.km = 0">{{ t('jb.see_city') }} ›</button></p>
        </template>
      </div>
      <JobBody v-if="wide && beside" :id="beside" pane @applied="id => applied.add(id)" />
    </div>
    <CityLinks kind="jobs" />

    <template #cities><PlazaCities v-if="choosing && cityList" :list="cityList" :chosen="city?.id ?? 0" @pick="pickCity" @close="choosing = false" /></template>
    <template #after>
      <div v-if="showPost" class="sheet-mask jfilt" @click.self="showPost = false">
        <div class="sheet" data-testid="jobs-post-sheet">
          <div class="sheet-head"><b>{{ t('jb.post_title') }}</b></div>
          <div class="sheet-body posts">
            <button type="button" class="pick" data-testid="jobs-post-store" @click="postAsStore">
              <span class="pi"><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M4 10h16l-1.5-5h-13zM5 10v10h14V10M10 20v-5h4v5" /></svg></span>
              <span class="grow"><b>{{ t('jb.post.store') }}</b><small>{{ t('jb.post.store_sub') }}</small></span><span class="go">›</span></button>
            <button type="button" class="pick" data-testid="jobs-post-company" @click="postAsCompany">
              <span class="pi"><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path :d="indIcon('office')" /></svg></span>
              <span class="grow"><b>{{ t('jb.post.company') }}</b><small>{{ t('jb.post.company_sub') }}</small></span><span class="go">›</span></button>
            <button type="button" class="pick" data-testid="jobs-post-person" @click="postAsPerson">
              <span class="pi"><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path :d="indIcon('domestic')" /></svg></span>
              <span class="grow"><b>{{ t('jb.post.person') }}</b><small>{{ t('jb.post.person_sub') }}</small></span><span class="go">›</span></button>
            <p class="noagent">{{ t('jb.post.no_agent') }}</p>
          </div>
        </div>
      </div>
      <div v-if="showInds" class="sheet-mask jfilt" @click.self="showInds = false">
        <div class="sheet" data-testid="jobs-inds-sheet">
          <div class="sheet-head"><b>{{ t('jb.all_inds') }}</b><button type="button" class="linkish" @click="showInds = false">{{ t('jb.sc.done') }}</button></div>
          <div class="sheet-body">
            <small class="muted">{{ t('jb.all_inds_sub') }}</small>
            <div class="igrid">
              <button v-for="i in allInds" :key="i.code" type="button" class="itile" :class="{ on: ask.ind === i.code }" :data-ind="i.code" @click="pickInd(i.code)">
                <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path :d="indIcon(i.code)" /></svg>
                <span class="tn">{{ indName(i.code) }}</span><small>{{ t('jb.ind_n', { n: i.n }) }}</small></button>
            </div>
          </div>
        </div>
      </div>
      <div v-if="showFilter" class="sheet-mask jfilt" @click.self="showFilter = false">
        <form class="sheet" data-testid="jobs-filter-sheet" @submit.prevent="applyFilter">
          <div class="sheet-head"><b>{{ t('jb.filter') }}</b></div>
          <div class="sheet-body">
            <h4>{{ t('jb.f.kind') }}</h4>
            <div class="chips"><button v-for="k in ['full', 'part', 'hourly', 'gig']" :key="k" type="button" :class="{ on: ask.kind === k }" :data-fkind="k" @click="ask.kind = ask.kind === k ? '' : k">{{ t('jb.kind.' + k) }}</button></div>
            <h4>{{ t('jb.f.poster') }}</h4>
            <div class="chips"><button v-for="p in ['merchant', 'person']" :key="p" type="button" :class="{ on: ask.poster === p }" :data-fposter="p" @click="ask.poster = ask.poster === p ? '' : p">{{ t('jb.f.poster_' + p) }}</button></div>
            <h4>{{ t('jb.f.min_pay') }}</h4>
            <div class="pay"><input v-model="ask.minPay" type="number" min="0" inputmode="decimal" data-testid="jobs-min-pay" />
              <div class="seg"><button v-for="u in ['hour', 'day', 'month']" :key="u" type="button" :class="{ on: ask.minUnit === u }" @click="ask.minUnit = u">{{ t('jb.unit.' + u) }}</button></div></div>
            <small class="muted">{{ t('jb.f.pay_hint') }}</small>
            <h4>{{ t('jb.f.perks') }}</h4>
            <div class="chips"><button v-for="p in FILTER_PERKS" :key="p" type="button" :class="{ on: ask.perks.includes(p) }" :data-fperk="p" @click="toggle(ask.perks, p)">{{ perkName(p) }}</button></div>
            <h4>{{ t('jb.f.lang') }}</h4>
            <div class="chips"><button v-for="l in FILTER_LANGS" :key="l" type="button" :class="{ on: ask.lang === l }" @click="ask.lang = ask.lang === l ? '' : l">{{ langName(l) }}</button></div>
            <template v-if="ranged"><h4>{{ t('jb.f.km') }}</h4>
              <div class="chips"><button v-for="k in KMS" :key="k" type="button" :class="{ on: ask.km === k }" @click="ask.km = k">{{ kmText(k) }}</button></div></template>
          </div>
          <div class="sheet-foot two">
            <button type="button" class="btn" @click="resetFilter">{{ t('jb.f.reset') }}</button>
            <button class="btn primary" data-testid="jobs-filter-go">{{ t('jb.f.show') }}</button>
          </div>
        </form>
      </div>
      <MallLocation v-if="showLoc" @close="showLoc = false" />
    </template>
  </PlazaFrame>
</template>

<style scoped>
.cardtip { display: flex; align-items: center; gap: 10px; padding: 10px 12px; border: 1px solid #efd29a; border-radius: 12px; background: linear-gradient(120deg, #fff3d6, #fde2b0); }
.cardtip .ic { flex: none; width: 34px; height: 34px; border-radius: 10px; background: var(--red); color: var(--gold); display: grid; place-items: center; }
.cardtip .btn { flex: none; }
.cardtip b { display: block; font-size: 14px; }
.cardtip small { display: block; color: #8a6d4f; font-size: 12px; }
.grow { flex: 1; min-width: 0; }
/* the card's hint at the head of the list on a computer */
.cardtip.slim { width: 100%; text-align: start; cursor: pointer; font: inherit; color: var(--ink); padding: 9px 10px; gap: 8px; }
.cardtip.slim .ic { width: 30px; height: 30px; border-radius: 8px; }
.cardtip.slim b { font-size: 13.5px; }
.cardtip.slim:hover { border-color: #e2b862; }
.cardtip.slim .go { flex: none; color: var(--red); font-size: 18px; }
/* the list on the left, the job beside it (效果图 08) */
.jsplit { display: grid; grid-template-columns: 400px minmax(0, 1fr); gap: 20px; align-items: start; }
.jleft { display: grid; gap: 10px; align-content: start; min-width: 0; }
@media (max-width: 1279px) { .jsplit { grid-template-columns: 320px minmax(0, 1fr); gap: 14px; } }
.jlist { display: grid; gap: 10px; }
.farline { display: flex; align-items: center; gap: 10px; color: #6f5a4b; font-size: 12.5px; font-weight: 600; padding: 4px 2px; }
.farline::before, .farline::after { content: ""; flex: 1; height: 1px; background: #dccbb4; }
.jlist.dim { opacity: .6; }
.empty { display: grid; justify-items: center; gap: 12px; text-align: center; color: var(--muted); padding: 36px 16px 32px; font-size: 14.5px; }
.empty b { font-weight: 500; color: #6f5a4b; }
.em-art { display: grid; place-items: center; width: 76px; height: 76px; border-radius: 50%; background: var(--gold-soft, #fbe7b3); color: #c9962b; }
.em-acts { display: flex; flex-wrap: wrap; justify-content: center; gap: 10px; }
.em-acts .btn { min-width: 132px; }
@media (min-width: 1024px) { .empty { padding: 64px 16px 60px; font-size: 15.5px; } .em-art { width: 92px; height: 92px; } }
.end { text-align: center; color: var(--muted); font-size: 13px; margin: 6px 0; }
.linkish { border: 0; background: none; color: var(--red, #9b1c1c); cursor: pointer; font: inherit; padding: 0; }
.jfilt { z-index: 80; }
.jfilt h4 { margin: 12px 0 6px; font-size: 14px; }
.jfilt h4:first-child { margin-top: 0; }
.chips { display: flex; flex-wrap: wrap; gap: 8px; }
.chips button { border: 1px solid #e3d5c0; background: #fff; color: #5b4636; border-radius: 999px; padding: 5px 14px; font-size: 14px; cursor: pointer; }
.chips button.on { border-color: var(--red, #9b1c1c); color: var(--red, #9b1c1c); background: #fff3ee; }
.pay { display: flex; gap: 8px; }
.pay input { flex: 1; min-width: 0; font: inherit; font-size: 15px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; }
.seg { display: flex; background: #f2ebe0; border-radius: 10px; padding: 3px; }
.seg button { border: 0; background: none; border-radius: 8px; padding: 4px 10px; cursor: pointer; font-size: 13px; color: #6b5a48; }
.seg button.on { background: #fff; color: var(--red, #9b1c1c); }
.sheet-foot.two { display: grid; grid-template-columns: 1fr 2fr; gap: 10px; }
.pz-chips svg { flex: none; margin-inline-end: 3px; vertical-align: -2px; }
.jcats { display: flex; gap: 4px; overflow-x: auto; scrollbar-width: none; margin-top: -4px; }
.jcats::-webkit-scrollbar { display: none; }
.jcats button { flex: none; border: 0; background: none; color: #6b5a48; font: inherit; font-size: 13px; padding: 4px 10px; border-radius: 8px; cursor: pointer; white-space: nowrap; }
.jcats button.on { background: #fff; color: var(--red, #9b1c1c); font-weight: 600; box-shadow: 0 1px 4px rgba(90, 40, 15, .08); }
.sheet-head { display: flex; align-items: center; justify-content: space-between; }
.igrid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 8px; margin-top: 10px; }
.itile { display: grid; justify-items: center; gap: 3px; padding: 10px 4px; border: 1px solid #eadbc6; border-radius: 12px; background: #fff; color: #5b4636; font: inherit; font-size: 13.5px; cursor: pointer; }
.itile svg { color: #b07d2a; }
.itile .tn { text-align: center; line-height: 1.25; overflow-wrap: anywhere; }
.itile small { color: var(--muted); font-size: 12px; }
.itile.on { border: 1.5px solid var(--red, #9b1c1c); background: #fff3ee; color: var(--red, #9b1c1c); }
.itile.on svg { color: var(--red, #9b1c1c); }
.posts { display: grid; gap: 10px; }
.pick { display: flex; align-items: center; gap: 12px; text-align: start; padding: 12px; border: 1px solid #eadbc6; border-radius: 12px; background: #fff; font: inherit; color: var(--ink); cursor: pointer; }
.pick .pi { flex: none; width: 38px; height: 38px; border-radius: 10px; background: #fbf1df; color: #b07d2a; display: grid; place-items: center; }
.pick b { display: block; font-size: 15px; }
.pick small { display: block; color: #8a6d4f; font-size: 12.5px; line-height: 1.4; }
.pick .go { flex: none; color: var(--muted); font-size: 20px; }
.noagent { margin: 2px 0 0; text-align: center; color: var(--muted); font-size: 12px; }
</style>

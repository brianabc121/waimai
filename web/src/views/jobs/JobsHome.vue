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
// plaza's first row; the filters are buttons of its second row, each with a
// small panel, and take effect at once (§21). With no job at all, near or
// farther, the page is one wide card that says so, with 看看全城, 重置 or
// 发招聘 (2026-12-29, §22), not a narrow column and an empty right.
// Since 2027-01-02 (docs/JOBS_PAGE_DESIGN.md §3): from 1600 the page is up to
// 1680 wide; the industries with how many are in the second row (JobInds);
// and with no place known the order is 最新, which is what there is, 附近
// asking for a place first. Laid out anew the same day after how others show
// jobs (docs/JOBS_RESEARCH_DESIGN.md §3): 适合我的 first for one with a job
// card, those that match all of it, a line, then those that miss one thing;
// over them what one asks for and 有新的告诉我 (JobWant), or the hint to fill
// in a card; each job a card of its own with ♡, and "投递" on a phone; 短工日历
// (JobsCalendar) instead of the list, and 地图 (JobsMap) instead of the job
// beside it, or of the list on a phone.
import { computed, defineAsyncComponent, onActivated, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter, type RouteLocationRaw } from 'vue-router'
import { loadCustomer, loginRoute } from '../../customer'
import { t } from '../../i18n'
import type { LatLng } from '../../geo'
import { FILTER_PERKS, catName, hasApplied, hireTree, indIcon, indName, jobDetail, jobError, jobGigs, jobMap, jobs, langName, loadHireTree, myApplications, mySeekerCard, perkName, type JobAsk, type JobCard, type JobDetail, type JobInd, type JobMapOut, type SeekerCard } from '../../jobs'
import { byDay, groupFits, onDay } from '../../jobFit'
import { mall, regionName, shortPlace, start } from '../../mall'
import { mapsKey } from '../../maps'
import { channelCity, type PlazaCity } from '../../plaza'
import { overFrom, overTo } from '../../plazaOverlay'
import { adMoreBy, adSeenBy } from '../../tgAd'
import { wide } from '../../wide'
import CityLinks from '../mall/CityLinks.vue'
import MallLocation from '../mall/MallLocation.vue'
import PlazaCities from '../plaza/PlazaCities.vue'
import PlazaFrame from '../plaza/PlazaFrame.vue'
import PzPick from '../plaza/PzPick.vue'
import ApplySheet from './ApplySheet.vue'
import JobBody from './JobBody.vue'
import JobInds from './JobInds.vue'
import JobItem from './JobItem.vue'
import JobsCalendar from './JobsCalendar.vue'
import JobWant from './JobWant.vue'
import { useSay } from './say'

// only once 地图 is asked for
const JobsMap = defineAsyncComponent(() => import('./JobsMap.vue'))

const route = useRoute(), router = useRouter()
const FILTER_LANGS = ['zh', 'yue', 'nan', 'en', 'tl'] as const
const KMS = [3, 5, 10, 0] as const
const SORTS = ['fit', 'near', 'new', 'pay'] as const

const ask = reactive({ ind: '', cat: '', q: '', sort: 'near', kind: '', poster: '', perks: [] as string[], lang: '', minPay: '', minUnit: 'day', km: 10 as number })
const typed = ref('')
const list = ref<JobCard[] | null>(null)
const cats = ref<string[]>([])
// the industries with jobs here, the most first, and how many
const inds = ref<JobInd[]>([])
const showInds = ref(false), showPost = ref(false)
const more = ref(false), busy = ref(false), error = ref(''), on = ref(true)
const showLoc = ref(false), showFilter = ref(false)
const { list: cityList, city, choosing, init: initCity, pick } = channelCity()
// past the city's 100 km, once "全城" is all shown
const far = ref<JobCard[]>([]), farMore = ref(false)
const applied = ref(new Set<number>())
// the reader's job card; undefined while not known. With one the list opens on 适合我的
const card = ref<SeekerCard | null | undefined>(undefined)
// how many jobs here match all of it, and all but one thing
const fits = ref<{ all: number; near: number } | null>(null)
const { note, say } = useSay()

const spot = computed(() => {
  const l = mall.loc
  return l && l.lat != null && l.lng != null ? { lat: l.lat, lng: l.lng } : null
})
const place = computed(() => city.value?.name ?? (mall.loc ? shortPlace(mall.loc.name || regionName(mall.loc.region)) : t('jb.choose_loc')))
const ranged = computed(() => !!(spot.value || city.value))
// the order the list is in: with no place to be near to, the newest first
const sort = computed(() => ask.sort === 'near' && !ranged.value ? 'new' : ask.sort)
// the order picked by hand stays, whatever it holds
let sorted = false
function pickSort(s: string) {
  sorted = true
  if (s === 'fit' && !card.value) { void goCard(); return }
  cal.value = false
  ask.sort = s
  if (s === 'near' && !ranged.value) askPlace()
}
function askPlace() { if (cityList.value) choosing.value = true; else showLoc.value = true }
const filters = computed(() => (ask.kind ? 1 : 0) + (ask.poster ? 1 : 0) + ask.perks.length + (ask.lang ? 1 : 0) + (Number(ask.minPay) > 0 ? 1 : 0))
const narrowed = computed(() => !!(ask.ind || ask.cat || ask.q || filters.value))
// the row: the industries with jobs here (§5.2), the chosen one kept in it
const indRow = computed(() => ask.ind && !inds.value.some(i => i.code === ask.ind) ? [{ code: ask.ind, n: 0 }, ...inds.value] : inds.value)
const indTotal = computed(() => inds.value.reduce((a, i) => a + i.n, 0))
// every industry on offer for "全部行业", with its count here
const allInds = computed(() => (hireTree.value?.industries ?? []).filter(i => i.active).map(i => ({ code: i.code, n: inds.value.find(x => x.code === i.code)?.n ?? 0 })))
// the kinds of job of the industry chosen, on offer
const indCats = computed(() => !ask.ind ? [] : (hireTree.value?.cats ?? []).filter(c => c.industry === ask.ind && c.active && cats.value.includes(c.code)).map(c => c.code))
function pickInd(i: string) { ask.ind = i; ask.cat = ''; showInds.value = false; cal.value = false }

// 短工日历: the one-off jobs with a day to come, instead of the list; the day picked
const cal = ref(false), gigsN = ref(0), gigs = ref<{ today: string; jobs: JobCard[] } | null>(null), day = ref('')
function pickCal() { cal.value = !cal.value; day.value = ''; ask.ind = ''; ask.cat = '' }
// what the calendar shows first stands beside it
const calFirst = computed(() => {
  const g = gigs.value
  return !g ? undefined : day.value ? onDay(g.jobs, day.value, g.today)[0] : byDay(g.jobs, g.today)[0]?.jobs[0]
})

// what stands beside the list ends where the window ends, however far the page
// has gone down: under the two rows at first, the whole height after
const split = ref<HTMLElement>(), paneH = ref('')
let asking = 0
function measure() {
  cancelAnimationFrame(asking)
  asking = requestAnimationFrame(() => {
    const e = split.value
    if (e && wide.value) paneH.value = Math.max(420, Math.round(innerHeight - Math.max(16, e.getBoundingClientRect().top) - 16)) + 'px'
  })
}
watch(split, measure)
onMounted(() => { addEventListener('scroll', measure, { passive: true }); addEventListener('resize', measure) })
onBeforeUnmount(() => { removeEventListener('scroll', measure); removeEventListener('resize', measure); cancelAnimationFrame(asking) })

// 地图: only with the platform's map key. box: the part of it asked for with "搜这一片"
const key = ref(''), showMap = ref(false), pins = ref<JobMapOut | null>(null), box = ref(''), focus = ref<JobCard | null>(null)
const mapOn = computed(() => !!key.value && showMap.value)
const mapCenter = computed<LatLng | null>(() => spot.value ? [spot.value.lat, spot.value.lng] : city.value?.center ?? null)
let mapSeq = 0
async function loadMap() {
  const n = ++mapSeq
  try {
    const m = await jobMap({ ...asked(0), kind: cal.value ? 'gig' : ask.kind, offset: undefined, sort: undefined, ads: undefined })
    if (n === mapSeq) pins.value = m
  } catch (e) { if (n === mapSeq) say(jobError(e)) }
}
watch(mapOn, on => { focus.value = null; if (on) void loadMap() })
// out of the map: one of its jobs, beside the list or on its page
function mapOpen(id: number) { if (wide.value) showMap.value = false; void router.push(jobTo(id)) }

let seq = 0
const asked = (offset: number, isFar = false): JobAsk => ({
  lat: spot.value?.lat, lng: spot.value?.lng, ind: ask.ind, cat: ask.cat, q: ask.q, sort: sort.value, kind: ask.kind, poster: ask.poster, perks: ask.perks, lang: ask.lang,
  min_pay: Number(ask.minPay) > 0 ? Math.round(Number(ask.minPay) * 100) : undefined, min_unit: Number(ask.minPay) > 0 ? ask.minUnit : undefined,
  km: ranged.value ? ask.km : undefined, plaza: city.value?.id, far: isFar ? 1 as const : undefined, offset, box: box.value || undefined,
  // ads by 附近 in the city's circle, and in a search there (docs/LISTING_ADS_DESIGN.md TG63, §20.7); the ads of the pages before (TG67)
  ads: !isFar && sort.value === 'near' && city.value && !box.value ? 1 as const : undefined,
  seen: !isFar && offset ? adSeenBy(list.value, j => j.id) : undefined,
})
// where the next page starts: an ad from further down makes a page longer (TG66)
let next = 0
// what the filter asks, and what the list on the page was read for
function filterKey() { return [ask.kind, ask.poster, ask.perks.join(','), ask.lang, ask.minPay, ask.minUnit].join('|') }
let listedFilter = ''
// the first list waits for the reader's card: it is in another order with one
let ready = false
async function load(reset = true) {
  if (!ready) return
  const n = ++seq
  busy.value = true; error.value = ''
  if (reset) { far.value = []; farMore.value = false; listedFilter = filterKey(); if (mapOn.value) void loadMap() }
  try {
    if (cal.value) { const g = await jobGigs({ ...asked(0), sort: undefined, offset: undefined, ads: undefined }); if (n === seq) { gigs.value = g; gigsN.value = g.jobs.length; busy.value = false } return }
    const p = await jobs(asked(reset ? 0 : next))
    if (n !== seq) return
    // nothing here is for them: what is near, unless they asked for this
    if (reset && ask.sort === 'fit' && !p.jobs.length && !sorted && !narrowed.value) { fits.value = p.fits ?? null; ask.sort = 'near'; return }
    list.value = reset ? p.jobs : adMoreBy(list.value ?? [], p.jobs, j => j.id)
    next = p.next ?? list.value.length
    more.value = p.more; on.value = p.on; cats.value = p.cats
    if (reset) { inds.value = p.inds ?? []; gigsN.value = p.gigs ?? 0; fits.value = p.fits ?? null }
    if (!p.more && !ask.km && city.value && !box.value) {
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
watch(() => [spot.value?.lat, spot.value?.lng, ask.ind, ask.cat, ask.q, sort.value, ask.km, city.value?.id, box.value, cal.value].join('|'), () => void load())
// elsewhere: the part of the map asked for is left
watch(() => [spot.value?.lat, spot.value?.lng, city.value?.id].join('|'), () => { box.value = ''; day.value = '' })
function pickCity(c: PlazaCity) { pick(c) }
// On a computer a filter takes effect at once. The sheet of a phone waits
// for "看职位", but however it closes (a tap beside it, "重置" on the page),
// the list is read again when what is asked is not what it shows (F11b-7).
watch(() => [filterKey(), showFilter.value] as const, ([k, open]) => { if ((wide.value || !open) && k !== listedFilter) void load() })
// how many of "更多条件" (who posts, the least pay, the language) are asked
const moreN = computed(() => (ask.poster ? 1 : 0) + (ask.lang ? 1 : 0) + (Number(ask.minPay) > 0 ? 1 : 0))

// the job beside the list on a computer: the one at the address, else the first
const picked = computed(() => {
  const m = /^\/jobs\/(\d+)$/.exec(route.path)
  return wide.value && m ? Number(m[1]) : 0
})
const beside = computed(() => picked.value || (cal.value ? calFirst.value?.id : list.value?.[0]?.id || far.value[0]?.id) || 0)
// no job to show at all: one wide card on a computer, not the list and the job beside it
const nothing = computed(() => cal.value ? !!gigs.value && !gigs.value.jobs.length : !!list.value && !list.value.length && !far.value.length)
// 适合我的: those that match all of the card, then those that miss one thing
const groups = computed(() => sort.value === 'fit' ? groupFits(list.value ?? []) : [{ miss: -1, jobs: list.value ?? [] }])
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

// "投递" on a card: the job card to look over first, then it is sent
const applying = ref<JobDetail | null>(null)
let opening = false
async function applyTo(j: JobCard) {
  if (opening) return
  opening = true
  try {
    if (!(await loadCustomer())) { void router.push(loginRoute(`/jobs/${j.id}?apply=1`)); return }
    const d = await jobDetail(j.id, spot.value?.lat, spot.value?.lng)
    if (d.applied) { applied.value.add(j.id); void router.push(`/me/jobs/${d.applied.id}`) } else if (d.phase !== 'open') say(t('jb.e.closed')); else applying.value = d
  } catch (e) { say(jobError(e)) } finally { opening = false }
}
function sent(id: number) { applying.value = null; applied.value.add(id); say(t('jb.apply_done')); void mine() }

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
  if (!(await loadCustomer())) { card.value = null; return }
  const [apps, c] = await Promise.all([myApplications().catch(() => null), mySeekerCard().catch(() => null)])
  applied.value = new Set((apps?.applications ?? []).filter(a => hasApplied(a.status)).map(a => a.job.id))
  if (c) card.value = c.card
}
onMounted(async () => {
  void start()
  void loadHireTree().catch(() => {})
  void mapsKey().then(k => { key.value = k })
  await Promise.all([initCity(), mine()])
  if (card.value && !sorted) ask.sort = 'fit'
  ready = true
  void load()
})
// kept while a job is looked at (App.vue): back here, what was just sent shows
// as sent, and a card made or changed meanwhile puts the jobs in its order
let shown = false
onActivated(async () => {
  if (!shown) { shown = true; return }
  const was = card.value?.updated_at
  await mine()
  if (!ready || card.value?.updated_at === was) return
  if (!was && card.value && !sorted) ask.sort = 'fit'
  if (!card.value && ask.sort === 'fit') ask.sort = 'near'
  void load()
})
</script>

<template>
  <PlazaFrame channel="jobs" data-testid="jobs-home" :where="place" where-id="jobs-loc" :country="city?.country"
    v-model="typed" :query="ask.q" :placeholder="t('jb.search_ph')" search-id="jobs-search" @search="search" @clear="typed = ''; ask.q = ''"
    @where="askPlace">
    <template v-if="wide" #sort>
      <div class="pz-seg" role="tablist">
        <button v-for="s in SORTS" :key="s" type="button" role="tab" :aria-selected="sort === s && !cal" :class="{ on: sort === s && !cal, fit: s === 'fit' }" :data-sort="s" @click="pickSort(s)">{{ t('jb.sort.' + s) }}<small v-if="s === 'fit' && card && fits?.all">{{ fits.all }}</small></button>
      </div>
    </template>
    <!-- "发招聘" in the plaza's first row on a computer, at the corner of a phone -->
    <template v-if="on" #act>
      <button type="button" class="pz-fab" :class="{ plus: !wide }" :aria-label="wide ? undefined : t('jb.post')" data-testid="jobs-post" @click="showPost = true">
        <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="2.8" stroke-linecap="round"><path d="M12 5v14M5 12h14" /></svg><template v-if="wide">{{ t('jb.post') }}</template></button>
    </template>
    <!-- the second row on a computer (docs/JOBS_PAGE_DESIGN.md §3): the industries with how many, then the filters as buttons at its end -->
    <template v-if="wide" #tools>
      <JobInds :inds="indRow" :model-value="ask.ind" :gigs="gigsN" :cal="cal" @update:model-value="pickInd" @cal="pickCal" @more="showInds = true" />
    </template>
    <template v-if="wide" #info>
      <button v-if="filters || ask.ind" type="button" class="pz-reset" data-testid="jobs-reset" @click="resetFilter(); pickInd('')">{{ t('jb.f.reset') }}</button>
      <PzPick v-if="indCats.length" :label="ask.cat ? catName(ask.cat) : t('jb.f.cat')" :on="!!ask.cat" tid="jobs-f-cat" :width="300">
        <template #default="{ close }">
          <nav class="k-list" data-testid="jobs-cats">
            <button type="button" :class="{ on: !ask.cat }" @click="ask.cat = ''; close()">{{ t('jb.all') }}</button>
            <button v-for="c in indCats" :key="c" type="button" :class="{ on: ask.cat === c }" :data-cat="c" @click="ask.cat = c; close()">{{ catName(c) }}</button>
          </nav>
        </template>
      </PzPick>
      <PzPick v-if="!cal" :label="ask.kind ? t('jb.kind.' + ask.kind) : t('jb.f.kind')" :on="!!ask.kind" tid="jobs-f-kind">
        <template #default="{ close }">
          <div class="k-chips"><button v-for="k in ['full', 'part', 'hourly', 'gig']" :key="k" type="button" :class="{ on: ask.kind === k }" :data-fkind="k" @click="ask.kind = ask.kind === k ? '' : k; close()">{{ t('jb.kind.' + k) }}</button></div>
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
          <h4>{{ t('jb.f.poster') }}</h4>
          <div class="k-chips"><button v-for="p in ['merchant', 'person']" :key="p" type="button" :class="{ on: ask.poster === p }" :data-fposter="p" @click="ask.poster = ask.poster === p ? '' : p">{{ t('jb.f.poster_' + p) }}</button></div>
          <h4>{{ t('jb.f.min_pay') }}</h4>
          <div class="k-range"><input v-model.lazy="ask.minPay" type="number" min="0" inputmode="decimal" :aria-label="t('jb.f.min_pay')" data-testid="jobs-min-pay" @keydown.enter="close()" /></div>
          <div class="k-chips"><button v-for="u in ['hour', 'day', 'month']" :key="u" type="button" :class="{ on: ask.minUnit === u }" @click="ask.minUnit = u">{{ t('jb.unit.' + u) }}</button></div>
          <h4>{{ t('jb.f.lang') }}</h4>
          <div class="k-chips"><button v-for="l in FILTER_LANGS" :key="l" type="button" :class="{ on: ask.lang === l }" @click="ask.lang = ask.lang === l ? '' : l">{{ langName(l) }}</button></div>
          <div class="k-foot"><button type="button" @click="ask.poster = ''; ask.minPay = ''; ask.lang = ''">{{ t('jb.f.reset') }}</button><button type="button" class="k-done" @click="close()">{{ t('jb.sc.done') }}</button></div>
        </template>
      </PzPick>
      <button v-if="key" type="button" class="pzk-b tog mapb" :class="{ on: showMap }" :aria-pressed="showMap" :title="t('jb.map.show')" data-testid="jobs-map-toggle" data-help="jobs-map" @click="showMap = !showMap">
        <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round" aria-hidden="true"><path d="m3.5 6.5 5-2 7 2.5 5-2v13l-5 2-7-2.5-5 2z" /><path d="M8.5 4.5v13M15.5 7v13" /></svg><span class="mt">{{ t('jb.map.show') }}</span></button>
    </template>

    <template v-if="!wide">
      <div class="pz-sub">
        <div class="pz-seg" role="tablist">
          <button v-for="s in SORTS" :key="s" type="button" role="tab" :aria-selected="sort === s && !cal" :class="{ on: sort === s && !cal, fit: s === 'fit' }" :data-sort="s" @click="pickSort(s)">{{ t('jb.sort.' + s) }}</button>
        </div>
        <div class="pz-end jend">
          <button v-if="key" type="button" class="pz-filter" :class="{ on: showMap }" :aria-pressed="showMap" data-testid="jobs-map-toggle" data-help="jobs-map" @click="showMap = !showMap">
            <svg v-if="!showMap" viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round" aria-hidden="true"><path d="m3.5 6.5 5-2 7 2.5 5-2v13l-5 2-7-2.5-5 2z" /><path d="M8.5 4.5v13M15.5 7v13" /></svg>
            <svg v-else viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><path d="M9 6h11M9 12h11M9 18h11M4.5 6h.01M4.5 12h.01M4.5 18h.01" /></svg>
            {{ t(showMap ? 'jb.map.list' : 'jb.map.show') }}</button>
          <button type="button" class="pz-filter" :class="{ on: filters }" data-testid="jobs-filter" @click="showFilter = true">{{ t('jb.filter') }}<template v-if="filters"> {{ filters }}</template>
            <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M4 8h9M19 8h1M4 16h1M11 16h9" /><circle cx="16" cy="8" r="2.4" /><circle cx="8" cy="16" r="2.4" /></svg></button>
        </div>
      </div>
      <nav class="pz-chips" data-testid="jobs-inds">
        <button type="button" :class="{ on: !ask.ind && !cal }" @click="pickInd('')">{{ t('jb.all') }}<small v-if="indTotal">{{ indTotal }}</small></button>
        <button v-if="gigsN || cal" type="button" class="calp" :class="{ on: cal }" :aria-pressed="cal" data-testid="jobs-cal" data-help="jobs-cal" @click="pickCal">
          <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M4 6h16v14H4zM4 10.5h16M8 3.5v4M16 3.5v4" /></svg>{{ t('jb.cal') }}<small v-if="gigsN">{{ gigsN }}</small></button>
        <button v-for="i in indRow" :key="i.code" type="button" :class="{ on: ask.ind === i.code }" :data-ind="i.code" @click="pickInd(i.code)">
          <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path :d="indIcon(i.code)" /></svg>{{ indName(i.code) }}<small v-if="i.n">{{ i.n }}</small></button>
        <button type="button" data-testid="jobs-all-inds" @click="showInds = true">{{ t('jb.all_inds') }} ›</button>
      </nav>
      <nav v-if="indCats.length" class="jcats" data-testid="jobs-cats">
        <button type="button" :class="{ on: !ask.cat }" @click="ask.cat = ''">{{ t('jb.all') }}</button>
        <button v-for="c in indCats" :key="c" type="button" :class="{ on: ask.cat === c }" :data-cat="c" @click="ask.cat = c">{{ catName(c) }}</button>
      </nav>
    </template>

    <div ref="split" :class="{ jsplit: wide && (!nothing || mapOn) }" :style="wide && paneH ? { '--pane-h': paneH } : undefined">
      <div v-show="wide || !mapOn" class="jleft">
        <button v-if="box" type="button" class="boxed" data-testid="jobs-box" @click="box = ''">{{ t('jb.map.only') }} ✕</button>
        <div v-if="error" class="banner bad">{{ error }}</div>
        <div v-else-if="!on" class="card empty">{{ t('jb.off') }}</div>
        <div v-else-if="cal ? !gigs : !list" class="muted">{{ t('loading') }}</div>
        <JobsCalendar v-else-if="cal && gigs" v-model:day="day" :jobs="gigs.jobs" :today="gigs.today" :class="{ dim: busy }">
          <template #item="{ job }"><JobItem cal act :job="job" :applied="applied.has(job.id)" :to="jobTo(job.id)" :on="wide && (mapOn ? focus?.id === job.id : beside === job.id)" :pick="wide && mapOn" @pick="focus = job" @apply="applyTo(job)" @say="say" /></template>
        </JobsCalendar>
        <template v-else-if="list">
          <JobWant v-if="card === null || card && sort === 'fit'" :card="card" :plaza="city?.id" @say="say" @city="askPlace" />
          <template v-for="g in groups" :key="g.miss">
            <h2 v-if="g.miss >= 0" class="grp" :class="{ near: g.miss }" data-testid="jobs-group" :data-miss="g.miss"><b>{{ t(g.miss ? 'jb.fit.near' : 'jb.fit.all') }}</b><small v-if="fits">{{ t('jb.cal.n', { n: g.miss ? fits.near : fits.all }) }}</small></h2>
            <div class="jlist" :class="{ dim: busy, none: !g.jobs.length }" data-testid="jobs-list">
              <JobItem v-for="j in g.jobs" :key="j.id" act :job="j" :applied="applied.has(j.id)" :to="jobTo(j.id)" :on="wide && (mapOn ? focus?.id === j.id : beside === j.id)" :pick="wide && mapOn" @pick="focus = j" @apply="applyTo(j)" @say="say" />
            </div>
          </template>
          <div v-if="!list.length" class="card empty" data-testid="jobs-none">
            <span class="em-art" aria-hidden="true"><svg viewBox="0 0 48 48" width="44" height="44" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linejoin="round" stroke-linecap="round"><rect x="6" y="14" width="36" height="26" rx="4" /><path d="M17 14v-3a3 3 0 0 1 3-3h8a3 3 0 0 1 3 3v3M6 25h36" /><path d="M21 25v4h6v-4" /></svg></span>
            <b>{{ narrowed ? t('jb.none_filtered') : sort === 'fit' ? t('jb.fit.none') : t('jb.none') }}</b>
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
              <JobItem v-for="j in far" :key="j.id" act :job="j" :applied="applied.has(j.id)" :to="jobTo(j.id)" :on="wide && (mapOn ? focus?.id === j.id : beside === j.id)" :pick="wide && mapOn" @pick="focus = j" @apply="applyTo(j)" @say="say" />
            </div>
            <button v-if="farMore" type="button" class="btn block" :disabled="busy" data-testid="jobs-far-more" @click="loadFar">{{ t('jb.more') }}</button>
          </template>
          <p v-else-if="sort === 'fit' && !narrowed" class="end">{{ t('jb.fit.end') }} · <button type="button" class="linkish" data-testid="jobs-fit-rest" @click="pickSort('near')">{{ t('jb.fit.rest') }} ›</button></p>
          <p v-else-if="ranged && ask.km && list.length" class="end">{{ t('jb.end_near', { km: ask.km }) }} · <button type="button" class="linkish" data-testid="jobs-city" @click="ask.km = 0">{{ t('jb.see_city') }} ›</button></p>
        </template>
      </div>
      <div v-if="mapOn" :class="wide ? 'side-map' : 'phone-map'" data-testid="jobs-map-side">
        <JobsMap :maps-key="key" :out="pins" :center="mapCenter" :boxed="!!box" :focus="focus" :applied="applied" :card="!!card" @search="b => { box = b }" @apply="applyTo" @open="mapOpen" @say="say" /></div>
      <JobBody v-else-if="wide && beside" :id="beside" pane :to="jobTo" @applied="id => applied.add(id)" />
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
      <ApplySheet v-if="applying" :job="applying" @close="applying = null" @done="sent(applying!.id)" />
      <div v-if="note" class="jnote" role="status" data-testid="jobs-note">{{ note }}</div>
      <MallLocation v-if="showLoc" @close="showLoc = false" />
    </template>
  </PlazaFrame>
</template>

<style scoped>
/* long words (French, Spanish): the orders scroll, 地图 and 筛选 stay in sight */
.pz-sub .jend { flex: none; }
.pz-sub .pz-seg { flex: 0 1 auto; min-width: 0; overflow-x: auto; scrollbar-width: none; }
.pz-sub .pz-seg::-webkit-scrollbar { display: none; }
.pz-sub .pz-seg button { flex: none; }
@media (max-width: 379px) { .pz-sub .pz-seg button { padding-inline: 8px; } }
.grow { flex: 1; min-width: 0; }
/* the list on the left, the job beside it */
.jsplit { display: grid; grid-template-columns: 400px minmax(0, 1fr); gap: 20px; align-items: start; }
.jleft { display: grid; grid-template-columns: minmax(0, 1fr); gap: 10px; align-content: start; min-width: 0; }
@media (max-width: 1279px) { .jsplit { grid-template-columns: 340px minmax(0, 1fr); gap: 16px; } }
@media (min-width: 1600px) { .jsplit { grid-template-columns: 440px minmax(0, 1fr); } }
/* each job a card of its own; two to a row on an iPad */
.jlist { display: grid; grid-template-columns: minmax(0, 1fr); gap: 10px; }
.jlist.none { display: none; }
@media (min-width: 768px) and (max-width: 1023px) { .jlist { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
@media (min-width: 1024px) { .jleft, .jlist { gap: 8px; } }
/* 都对得上 · 差一项 */
.grp { display: flex; align-items: center; gap: 8px; margin: 2px 2px -2px; font-size: 13px; font-weight: 400; color: var(--muted); }
.grp b { font-size: 14px; color: #1f7a4a; }
.grp.near b { color: #8a6a2e; }
.grp small { font-size: 13px; }
.grp::after { content: ""; flex: 1; height: 1px; background: var(--line); }
.boxed { justify-self: start; min-height: 0; padding: 5px 13px; border: 0; border-radius: 999px; background: #fff3ee; box-shadow: inset 0 0 0 1.5px var(--red); color: var(--red); font: inherit; font-size: 13px; font-weight: 600; cursor: pointer; }
/* the map: beside the list, in view as the list goes down; instead of it on a phone */
.side-map { position: sticky; top: 16px; height: var(--pane-h, calc(100vh - 32px)); }
.phone-map { height: max(360px, calc(100dvh - var(--tabbar-h, 56px) - 240px)); margin: 0 -12px; }
.phone-map :deep(.jmap) { border-radius: 0; }
@media (min-width: 768px) { .phone-map { margin: 0; } .phone-map :deep(.jmap) { border-radius: 16px; } }
.mapb { gap: 6px; }
@media (max-width: 1279px) { .mapb .mt { display: none; } .pzk-b.mapb { padding: 0 10px; } }
.pz-seg small { margin-inline-start: 4px; font-size: 12px; }
.pzf .pz-seg .fit.on { color: #1f7a4a; }
/* "发招聘" at the corner of a phone: a plus alone, it covers less */
.pz-fab.plus { justify-content: center; width: 50px; height: 50px; padding: 0; }
.pz-fab.plus svg { width: 22px; height: 22px; }
.jnote { position: fixed; left: 50%; bottom: calc(var(--tabbar-h, 0px) + 26px + env(safe-area-inset-bottom)); transform: translateX(-50%); z-index: 95; width: max-content; max-width: calc(100% - 32px); background: rgba(30, 20, 14, .88); color: #fff; padding: 9px 16px; border-radius: 10px; font-size: 14px; }
.farline { display: flex; align-items: center; gap: 10px; color: #6f5a4b; font-size: 12.5px; font-weight: 600; padding: 4px 2px; }
.farline::before, .farline::after { content: ""; flex: 1; height: 1px; background: #dccbb4; }
.dim { opacity: .6; }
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
.pz-chips small { margin-inline-start: 4px; font-size: 12px; font-weight: 400; color: #8a7462; }
.pz-chips .on small { color: inherit; }
.pz-chips svg { flex: none; margin-inline-end: 3px; vertical-align: -2px; }
.pzf .pz-chips .calp { border: 1px solid #e3cfb3; background: #fff; color: var(--red); font-weight: 600; padding: 3px 11px; }
.pzf .pz-chips .calp.on { border-color: transparent; background: var(--gold-soft); color: var(--red-deep); }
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

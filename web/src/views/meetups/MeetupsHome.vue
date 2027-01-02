<script setup lang="ts">
// The plaza's channel 活动 (docs/MEETUP_DESIGN.md §7, HZ25–HZ28, 效果图 03
// and 04): the public meetups to come in the plaza's city, grouped by their
// day (今天 · 明天 · 周五 12月25日), soonest first, recommended or nearest;
// today, tomorrow, this weekend, free, a kind, who hosts, still open; 往期
// for those over. "发起活动" at the corner (on a computer in the first row).
// A country that turned meetups off has no channel; one where only stores
// start them shows them without the button. The map (HZ29), when the
// platform has a map key: 地图 at the corner on a phone (in place of the
// list), at the second row's end on a computer (beside the list). It is off
// until asked for, on a computer too (brian 2026-12-29: "默认不需要显示地图"),
// and a computer lays the meetups out as cards with their covers (MeetupTile,
// 效果图 03). /events/ph/makati is a city's channel (HZ68).
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { loadCustomer, loginRoute } from '../../customer'
import { intlTag, t } from '../../i18n'
import { onBack } from '../../kept'
import { mall, mallCountry, regionName, shortPlace, start } from '../../mall'
import { mapsKey } from '../../maps'
import { MEETUP_CATS, MEETUP_DAYS, MEETUP_SORTS, catName, eventsCityPath, meetupList, meetupReads, type MeetupAsk, type MeetupCard, type MeetupDot } from '../../meetups'
import { byDay, dateOf, weekdayOf } from '../../meetupWhen'
import { plazaError, channelCity, type PlazaCity } from '../../plaza'
import { freshen } from '../../visits'
import { wide } from '../../wide'
import MallLocation from '../mall/MallLocation.vue'
import PlazaCities from '../plaza/PlazaCities.vue'
import PlazaFrame from '../plaza/PlazaFrame.vue'
import PzPick from '../plaza/PzPick.vue'
import MeetupItem from './MeetupItem.vue'
import MeetupMap from './MeetupMap.vue'
import MeetupTile from './MeetupTile.vue'

const props = defineProps<{ cc?: string; city?: string }>()
const router = useRouter(), route = useRoute()
const WHO = ['', 'store', 'people'] as const
const ask = reactive({ sort: 'soon' as string, day: '' as string, cat: '', free: false, who: '' as string, open: false, past: false, q: '' })
const typed = ref('')
const list = ref<MeetupCard[] | null>(null)
const more = ref(false), busy = ref(false), error = ref(''), mode = ref<'open' | 'stores' | 'off'>('open')
const showLoc = ref(false), showFilter = ref(false)
const { list: cityList, city, choosing, init: initCity, pick } = channelCity()
// the map: its key ('' for none), shown (once asked for), its pins, the one the list points at
const key = ref(''), showMap = ref(false), pins = ref<MeetupDot[]>([]), hot = ref(0)
const mapOn = computed(() => !!key.value && showMap.value)
const mapCenter = computed<[number, number] | null>(() => city.value?.center ?? (spot.value ? [spot.value.lat, spot.value.lng] : null))

const spot = computed(() => {
  const l = mall.loc
  return l && l.lat != null && l.lng != null ? { lat: l.lat, lng: l.lng } : null
})
const place = computed(() => city.value?.name ?? (mall.loc ? shortPlace(mall.loc.name || regionName(mall.loc.region)) : t('jb.choose_loc')))
const filters = computed(() => (ask.cat ? 1 : 0) + (ask.who ? 1 : 0) + (ask.open ? 1 : 0))
const narrowed = computed(() => !!(ask.day || ask.q || ask.free || filters.value))
// by their days on a phone; a computer's cards say their day themselves (MeetupTile), in one grid
const groups = computed(() => ask.past || ask.sort !== 'soon' || wide.value ? null : byDay(list.value ?? []))

const asked = (): MeetupAsk => ({
  lat: spot.value?.lat, lng: spot.value?.lng, plaza: city.value?.id, sort: ask.sort, day: ask.day, cat: ask.cat, free: ask.free,
  who: ask.who, open: ask.open, past: ask.past, q: ask.q, country: city.value ? undefined : mallCountry() || undefined,
})
let seq = 0
async function load(reset = true) {
  const n = ++seq
  busy.value = true; error.value = ''
  try {
    const p = await meetupList({ ...asked(), offset: reset ? 0 : list.value?.length ?? 0 })
    if (n !== seq) return
    list.value = reset ? p.meetups : [...(list.value ?? []), ...p.meetups]
    more.value = p.more; mode.value = p.mode
  } catch (e) { if (n === seq) error.value = plazaError(e) }
  if (n === seq) busy.value = false
  if (reset) void loadPins()
}
// the map's own list: the first 150 the same ask gives, read while it shows
let pinSeq = 0
async function loadPins() {
  if (!mapOn.value) return
  const n = ++pinSeq
  try {
    const p = await meetupList({ ...asked(), map: true })
    if (n === pinSeq) pins.value = p.pins ?? []
  } catch { /* the list says what went wrong */ }
}
// the cards of the pins tapped: those the list has, the others asked for
async function cardsOf(codes: string[]): Promise<MeetupCard[]> {
  const got = new Map((list.value ?? []).map(m => [m.code, m]))
  const miss = codes.filter(c => !got.has(c))
  if (miss.length) for (const m of (await meetupList({ ...asked(), codes: miss.join(',') })).meetups) got.set(m.code, m)
  return codes.flatMap(c => got.get(c) ?? [])
}
watch(() => [spot.value?.lat, spot.value?.lng, city.value?.id, ask.sort, ask.day, ask.cat, ask.free, ask.who, ask.open, ask.past, ask.q].join('|'), () => void load())
watch(mapOn, on => { if (on) void loadPins() })
// kept while a meetup is read (App.vue): who signs up there shows here, one called off is gone
onBack(t => {
  hot.value = 0
  if (!list.value) return
  const n = list.value.length
  list.value = freshen(list.value, meetupReads, t, ['going', 'interested', 'waiting', 'phase', 'on', 'mine', 'faces', 'class', 'closes_at', 'went', 'shot_count'],
    m => ['cancelled', 'removed', 'folded'].includes(m.phase))
  if (list.value.length < n) void loadPins()
}, () => void load(), meetupReads.madeSince)

// a day's heading: "明天 12月24日 周四", "周五 12月25日"
function dayName(g: { d: number; first: MeetupCard }): [string, string] {
  const tag = intlTag(), m = g.first
  const date = dateOf(m.starts_at, m.tz, tag), wd = weekdayOf(m.starts_at, m.tz, tag)
  if (g.d < 0) return [t('hz.ph.started'), `${date} ${wd}`]
  if (g.d === 0) return [t('hz.today'), `${date} ${wd}`]
  if (g.d === 1) return [t('hz.tomorrow'), `${date} ${wd}`]
  return [wd, date]
}
// those over have no day to come and take no sign-ups: the two filters that
// ask for it go, or nothing would be there (review d70f746 F20-29)
function toPast() { Object.assign(ask, { past: true, day: '', open: false }) }
function search() { ask.q = typed.value.trim() }
function resetFilter() { Object.assign(ask, { cat: '', who: '', open: false }) }
// nothing found: back to all of them, the search too
function resetAll() { resetFilter(); Object.assign(ask, { free: false, day: '', q: '' }); typed.value = '' }
// a city's address keeps the city chosen: another one leads to its own
function pickCity(c: PlazaCity) {
  pick(c)
  if (props.cc && c.slug) void router.replace({ path: eventsCityPath(c), query: route.query })
}
// the city the address names, when customers see it
function named(): PlazaCity | null {
  const l = cityList.value
  if (!l || !props.cc || !props.city) return null
  return l.countries.flatMap(c => c.cities).find(x => x.open && x.country.toLowerCase() === props.cc && x.slug === props.city) ?? null
}
watch(() => [props.cc, props.city].join('/'), () => { const c = named(); if (c && c.id !== city.value?.id) pick(c) })
// the session is read first, as "发闲置" does
async function create() { void router.push((await loadCustomer()) ? '/events/new' : loginRoute('/events/new')) }

onMounted(async () => {
  void start()
  void mapsKey().then(k => { key.value = k })
  const c = await initCity(), at = named()
  if (at && at.id !== c?.id) pick(at)
  else if (!c) void load()
})
</script>

<template>
  <PlazaFrame channel="events" data-testid="meetups-home" :where="place" where-id="meetups-loc" :country="city?.country"
    v-model="typed" :query="ask.q" :placeholder="t('hz.search_ph')" search-id="meetups-search" @search="search" @clear="typed = ''; ask.q = ''"
    @where="cityList ? choosing = true : showLoc = true">
    <template v-if="wide" #sort>
      <div class="pz-seg" role="tablist">
        <button v-for="s in MEETUP_SORTS" :key="s" type="button" role="tab" :aria-selected="ask.sort === s && !ask.past" :class="{ on: ask.sort === s && !ask.past }" :data-sort="s" @click="ask.sort = s; ask.past = false">{{ t('hz.sort.' + s) }}</button>
        <button type="button" role="tab" :aria-selected="ask.past" :class="{ on: ask.past }" data-sort="past" data-testid="meetups-past" @click="toPast">{{ t('hz.past') }}</button>
      </div>
    </template>
    <template v-if="wide" #tools>
      <nav v-if="!ask.past" class="pz-chips" data-testid="meetups-days">
        <button v-for="d in MEETUP_DAYS" :key="d" type="button" :class="{ on: ask.day === d }" :data-day="d || 'all'" @click="ask.day = d">{{ t('hz.day.' + (d || 'all')) }}</button>
      </nav>
      <button type="button" class="pzk-b tog" :class="{ on: ask.free }" :aria-pressed="ask.free" data-testid="meetups-free" @click="ask.free = !ask.free">{{ t('hz.f.free') }}</button>
      <PzPick :label="ask.cat ? catName(ask.cat) : t('hz.f.cat')" :on="!!ask.cat" tid="meetups-f-cat" :width="300">
        <template #default="{ close }">
          <nav class="k-list" data-testid="meetups-cats">
            <button type="button" :class="{ on: !ask.cat }" @click="ask.cat = ''; close()">{{ t('hz.day.all') }}</button>
            <button v-for="c in MEETUP_CATS" :key="c" type="button" :class="{ on: ask.cat === c }" :data-cat="c" @click="ask.cat = c; close()">{{ catName(c) }}</button>
          </nav>
        </template>
      </PzPick>
      <PzPick :label="ask.who ? t('hz.who.' + ask.who) : t('hz.f.who')" :on="!!ask.who" tid="meetups-f-who" :width="220">
        <template #default="{ close }">
          <div class="k-chips"><button v-for="w in WHO" :key="w" type="button" :class="{ on: ask.who === w }" :data-who="w || 'all'" @click="ask.who = w; close()">{{ t('hz.who.' + (w || 'all')) }}</button></div>
        </template>
      </PzPick>
      <button v-if="!ask.past" type="button" class="pzk-b tog" :class="{ on: ask.open }" :aria-pressed="ask.open" data-testid="meetups-open" @click="ask.open = !ask.open">{{ t('hz.f.open') }}</button>
    </template>
    <template v-if="wide" #info>
      <small v-if="city" data-testid="meetups-range">{{ t('jb.city_km', { km: city.radius_km }) }}</small>
      <button v-if="filters || ask.free || ask.day" type="button" class="pz-reset" data-testid="meetups-reset" @click="resetFilter(); ask.free = false; ask.day = ''">{{ t('jb.f.reset') }}</button>
      <button v-if="key" type="button" class="pzk-b tog mapb" :class="{ on: showMap }" :aria-pressed="showMap" data-testid="meetups-map-toggle" @click="showMap = !showMap">
        <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round"><path d="m3.5 6.5 5-2 7 2.5 5-2v13l-5 2-7-2.5-5 2z" /><path d="M8.5 4.5v13M15.5 7v13" /></svg>{{ t('hz.to_map') }}</button>
    </template>

    <div v-if="!wide" class="pz-sub">
      <div class="pz-seg" role="tablist">
        <button v-for="s in MEETUP_SORTS" :key="s" type="button" role="tab" :aria-selected="ask.sort === s && !ask.past" :class="{ on: ask.sort === s && !ask.past }" :data-sort="s" @click="ask.sort = s; ask.past = false">{{ t('hz.sort.' + s) }}</button>
        <button type="button" role="tab" :aria-selected="ask.past" :class="{ on: ask.past }" data-sort="past" data-testid="meetups-past" @click="toPast">{{ t('hz.past') }}</button>
      </div>
      <div class="pz-end">
        <button v-if="key" type="button" class="pz-filter" :class="{ on: showMap }" :aria-pressed="showMap" data-testid="meetups-map-toggle" @click="showMap = !showMap">
          <svg v-if="!showMap" viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round"><path d="m3.5 6.5 5-2 7 2.5 5-2v13l-5 2-7-2.5-5 2z" /><path d="M8.5 4.5v13M15.5 7v13" /></svg>
          <svg v-else viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M8 6h12M8 12h12M8 18h12M4 6h.01M4 12h.01M4 18h.01" /></svg>
          {{ showMap ? t('hz.to_list') : t('hz.to_map') }}</button>
        <button type="button" class="pz-filter" :class="{ on: filters }" data-testid="meetups-filter" @click="showFilter = true">{{ t('jb.filter') }}<template v-if="filters"> {{ filters }}</template>
          <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M4 8h9M19 8h1M4 16h1M11 16h9" /><circle cx="16" cy="8" r="2.4" /><circle cx="8" cy="16" r="2.4" /></svg></button>
      </div>
    </div>
    <nav v-if="!wide" class="pz-chips" data-testid="meetups-days">
      <template v-if="!ask.past"><button v-for="d in MEETUP_DAYS" :key="d" type="button" :class="{ on: ask.day === d }" :data-day="d || 'all'" @click="ask.day = d">{{ t('hz.day.' + (d || 'all')) }}</button></template>
      <button type="button" :class="{ on: ask.free }" data-testid="meetups-free" @click="ask.free = !ask.free">{{ t('hz.f.free') }}</button>
    </nav>

    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-else-if="mode === 'off'" class="card empty" data-testid="meetups-off">{{ t('hz.off') }}</div>
    <div v-else-if="!list" class="muted">{{ t('loading') }}</div>
    <template v-else>
      <p v-if="mode === 'stores'" class="pz-note">{{ t('hz.stores_only') }}</p>
      <div class="mh" :class="{ split: mapOn && wide, maponly: mapOn && !wide }">
        <div v-show="!(mapOn && !wide)" class="mh-list">
          <div class="ml" :class="{ dim: busy, tiles: wide }" data-testid="meetups-list">
            <template v-if="groups">
              <section v-for="g in groups" :key="g.day" class="day" :data-day="g.day">
                <h3><b>{{ dayName(g)[0] }}</b><small>{{ dayName(g)[1] }}</small></h3>
                <div class="grid"><MeetupItem v-for="m in g.items" :key="m.id" :m="m" @mouseenter="hot = m.id" @mouseleave="hot = 0" /></div>
              </section>
            </template>
            <div v-else class="grid"><component :is="wide ? MeetupTile : MeetupItem" v-for="m in list" :key="m.id" :m="m" @mouseenter="hot = m.id" @mouseleave="hot = 0" /></div>
          </div>
          <div v-if="!list.length" class="card empty" data-testid="meetups-none">
            <span class="em-art" aria-hidden="true"><svg viewBox="0 0 48 48" width="44" height="44" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linejoin="round" stroke-linecap="round"><rect x="7" y="10" width="34" height="31" rx="5" /><path d="M7 19h34M16 6v8M32 6v8" /><path d="m19.5 30 3.2 3.2 6.8-6.8" /></svg></span>
            <b>{{ ask.past ? t('hz.none_past') : narrowed ? t('hz.none_filtered') : t('hz.none') }}</b>
            <button v-if="narrowed" type="button" class="btn" data-testid="meetups-none-reset" @click="resetAll">{{ t('jb.f.reset') }}</button>
            <button v-else-if="mode === 'open' && !ask.past" type="button" class="btn primary" data-testid="meetups-none-new" @click="create">{{ t('hz.new') }}</button>
          </div>
          <button v-if="more" type="button" class="btn block" :disabled="busy" data-testid="meetups-more" @click="load(false)">{{ t('hz.more') }}</button>
        </div>
        <div v-if="mapOn" class="mh-map"><MeetupMap :maps-key="key" :list="pins" :cards="cardsOf" :center="mapCenter" :hot="hot" /></div>
      </div>
    </template>

    <template v-if="mode === 'open'" #act>
      <button type="button" class="pz-fab" data-testid="meetups-new" @click="create">
        <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="2.8" stroke-linecap="round"><path d="M12 5v14M5 12h14" /></svg>{{ t('hz.new') }}</button>
    </template>
    <template #cities><PlazaCities v-if="choosing && cityList" :list="cityList" :chosen="city?.id ?? 0" @pick="pickCity" @close="choosing = false" /></template>
    <template #after>
      <div v-if="showFilter" class="sheet-mask mfilt" @click.self="showFilter = false">
        <form class="sheet" data-testid="meetups-filter-sheet" @submit.prevent="showFilter = false">
          <div class="sheet-head"><b>{{ t('jb.filter') }}</b></div>
          <div class="sheet-body">
            <h4>{{ t('hz.f.cat') }}</h4>
            <div class="chips"><button type="button" :class="{ on: !ask.cat }" @click="ask.cat = ''">{{ t('hz.day.all') }}</button>
              <button v-for="c in MEETUP_CATS" :key="c" type="button" :class="{ on: ask.cat === c }" :data-cat="c" @click="ask.cat = c">{{ catName(c) }}</button></div>
            <h4>{{ t('hz.f.who') }}</h4>
            <div class="chips"><button v-for="w in WHO" :key="w" type="button" :class="{ on: ask.who === w }" @click="ask.who = w">{{ t('hz.who.' + (w || 'all')) }}</button></div>
            <label v-if="!ask.past" class="sw"><span>{{ t('hz.f.open') }}</span><input v-model="ask.open" type="checkbox" data-testid="meetups-open" /></label>
          </div>
          <div class="sheet-foot two">
            <button type="button" class="btn" @click="resetFilter">{{ t('jb.f.reset') }}</button>
            <button class="btn primary" data-testid="meetups-filter-go">{{ t('hz.m.done') }}</button>
          </div>
        </form>
      </div>
      <MallLocation v-if="showLoc" @close="showLoc = false" />
    </template>
  </PlazaFrame>
</template>

<style scoped>
.dim { opacity: .6; }
.mh-list { display: grid; gap: 10px; align-content: start; min-width: 0; }
.maponly .mh-map { height: max(360px, calc(100dvh - var(--tabbar-h, 56px) - 250px)); }
/* a computer, the map asked for: the list, and the map beside it all the way down (HZ29) */
.split { display: grid; grid-template-columns: minmax(0, 1fr) minmax(320px, 40%); gap: 18px; align-items: start; }
.split .mh-map { position: sticky; top: 12px; height: calc(100vh - 160px); min-height: 420px; }
.ml { display: grid; gap: 6px; }
.day h3 { display: flex; align-items: baseline; gap: 8px; margin: 10px 2px 8px; font-size: 15px; }
.day h3 small { font-size: 12.5px; color: var(--muted); font-weight: 400; }
.grid { display: grid; gap: 10px; grid-template-columns: minmax(0, 1fr); }
@media (min-width: 768px) { .grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
/* a computer: cards with their covers, as many across as fit (four on 1440, two beside the map) */
.tiles .grid { gap: 18px 16px; grid-template-columns: repeat(auto-fill, minmax(250px, 1fr)); padding-top: 4px; }
.mapb { margin-inline-start: 4px; }
.empty { display: grid; justify-items: center; gap: 12px; text-align: center; color: var(--muted); padding: 36px 16px 32px; font-size: 14.5px; }
.empty b { font-weight: 500; color: #6f5a4b; }
.em-art { display: grid; place-items: center; width: 76px; height: 76px; border-radius: 50%; background: var(--gold-soft, #fbe7b3); color: #c9962b; }
.empty .btn { min-width: 132px; }
@media (min-width: 1024px) { .empty { padding: 64px 16px 60px; font-size: 15.5px; } .em-art { width: 92px; height: 92px; } }
.mfilt { z-index: 80; }
.mfilt h4 { margin: 12px 0 6px; font-size: 14px; }
.mfilt h4:first-child { margin-top: 0; }
.chips { display: flex; flex-wrap: wrap; gap: 8px; }
.chips button { border: 1px solid #e3d5c0; background: #fff; color: #5b4636; border-radius: 999px; padding: 5px 14px; font-size: 14px; cursor: pointer; }
.chips button.on { border-color: var(--red, #9b1c1c); color: var(--red, #9b1c1c); background: #fff3ee; }
.sw { display: flex; align-items: center; justify-content: space-between; gap: 10px; padding: 12px 0 0; margin-top: 12px; border-top: 1px solid #f0e6d8; font-size: 15px; }
.sw input { width: 20px; height: 20px; accent-color: var(--red, #9b1c1c); }
.sheet-foot.two { display: grid; grid-template-columns: 1fr 2fr; gap: 10px; }
.pz-chips { padding-bottom: 2px; }
</style>

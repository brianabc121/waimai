<script setup lang="ts">
// The plaza's channel 活动 (docs/MEETUP_DESIGN.md §7, HZ25–HZ28, 效果图 03
// and 04): the public meetups to come in the plaza's city, grouped by their
// day (今天 · 明天 · 周五 12月25日), soonest first, recommended or nearest;
// today, tomorrow, this weekend, free, a kind, who hosts, still open; 往期
// for those over. "发起活动" at the corner (on a computer in the first row).
// A country that turned meetups off has no channel; one where only stores
// start them shows them without the button.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { loadCustomer, loginRoute } from '../../customer'
import { intlTag, t } from '../../i18n'
import { mall, mallCountry, regionName, shortPlace, start } from '../../mall'
import { MEETUP_CATS, MEETUP_DAYS, MEETUP_SORTS, catName, meetupError, meetupList, type MeetupCard } from '../../meetups'
import { byDay, dateOf, weekdayOf } from '../../meetupWhen'
import { channelCity, type PlazaCity } from '../../plaza'
import { wide } from '../../wide'
import MallLocation from '../mall/MallLocation.vue'
import PlazaCities from '../plaza/PlazaCities.vue'
import PlazaFrame from '../plaza/PlazaFrame.vue'
import PzPick from '../plaza/PzPick.vue'
import MeetupItem from './MeetupItem.vue'

const router = useRouter()
const WHO = ['', 'store', 'people'] as const
const ask = reactive({ sort: 'soon' as string, day: '' as string, cat: '', free: false, who: '' as string, open: false, past: false, q: '' })
const typed = ref('')
const list = ref<MeetupCard[] | null>(null)
const more = ref(false), busy = ref(false), error = ref(''), mode = ref<'open' | 'stores' | 'off'>('open')
const showLoc = ref(false), showFilter = ref(false)
const { list: cityList, city, choosing, init: initCity, pick } = channelCity()

const spot = computed(() => {
  const l = mall.loc
  return l && l.lat != null && l.lng != null ? { lat: l.lat, lng: l.lng } : null
})
const place = computed(() => city.value?.name ?? (mall.loc ? shortPlace(mall.loc.name || regionName(mall.loc.region)) : t('jb.choose_loc')))
const filters = computed(() => (ask.cat ? 1 : 0) + (ask.who ? 1 : 0) + (ask.open ? 1 : 0))
const narrowed = computed(() => !!(ask.day || ask.q || ask.free || filters.value))
const groups = computed(() => ask.past || ask.sort !== 'soon' ? null : byDay(list.value ?? []))

let seq = 0
async function load(reset = true) {
  const n = ++seq
  busy.value = true; error.value = ''
  try {
    const p = await meetupList({
      lat: spot.value?.lat, lng: spot.value?.lng, plaza: city.value?.id, sort: ask.sort, day: ask.day, cat: ask.cat, free: ask.free,
      who: ask.who, open: ask.open, past: ask.past, q: ask.q, offset: reset ? 0 : list.value?.length ?? 0,
      country: city.value ? undefined : mallCountry() || undefined,
    })
    if (n !== seq) return
    list.value = reset ? p.meetups : [...(list.value ?? []), ...p.meetups]
    more.value = p.more; mode.value = p.mode
  } catch (e) { if (n === seq) error.value = meetupError(e) }
  if (n === seq) busy.value = false
}
watch(() => [spot.value?.lat, spot.value?.lng, city.value?.id, ask.sort, ask.day, ask.cat, ask.free, ask.who, ask.open, ask.past, ask.q].join('|'), () => void load())

// a day's heading: "明天 12月24日 周四", "周五 12月25日"
function dayName(g: { d: number; first: MeetupCard }): [string, string] {
  const tag = intlTag(), m = g.first
  const date = dateOf(m.starts_at, m.tz, tag), wd = weekdayOf(m.starts_at, m.tz, tag)
  if (g.d <= 0) return [t('hz.today'), `${date} ${wd}`]
  if (g.d === 1) return [t('hz.tomorrow'), `${date} ${wd}`]
  return [wd, date]
}
function search() { ask.q = typed.value.trim() }
function resetFilter() { Object.assign(ask, { cat: '', who: '', open: false }) }
function pickCity(c: PlazaCity) { pick(c) }
// the session is read first, as "发闲置" does
async function create() { void router.push((await loadCustomer()) ? '/events/new' : loginRoute('/events/new')) }

onMounted(async () => { void start(); if (!(await initCity())) void load() })
</script>

<template>
  <PlazaFrame channel="events" data-testid="meetups-home" :where="place" where-id="meetups-loc" :country="city?.country"
    v-model="typed" :query="ask.q" :placeholder="t('hz.search_ph')" search-id="meetups-search" @search="search" @clear="typed = ''; ask.q = ''"
    @where="cityList ? choosing = true : showLoc = true">
    <template v-if="wide" #sort>
      <div class="pz-seg" role="tablist">
        <button v-for="s in MEETUP_SORTS" :key="s" type="button" role="tab" :aria-selected="ask.sort === s && !ask.past" :class="{ on: ask.sort === s && !ask.past }" :data-sort="s" @click="ask.sort = s; ask.past = false">{{ t('hz.sort.' + s) }}</button>
        <button type="button" role="tab" :aria-selected="ask.past" :class="{ on: ask.past }" data-sort="past" data-testid="meetups-past" @click="ask.past = true">{{ t('hz.past') }}</button>
      </div>
    </template>
    <template v-if="wide" #tools>
      <nav class="pz-chips" data-testid="meetups-days">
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
      <button type="button" class="pzk-b tog" :class="{ on: ask.open }" :aria-pressed="ask.open" data-testid="meetups-open" @click="ask.open = !ask.open">{{ t('hz.f.open') }}</button>
    </template>
    <template v-if="wide" #info>
      <small v-if="city" data-testid="meetups-range">{{ t('jb.city_km', { km: city.radius_km }) }}</small>
      <button v-if="filters || ask.free || ask.day" type="button" class="pz-reset" data-testid="meetups-reset" @click="resetFilter(); ask.free = false; ask.day = ''">{{ t('jb.f.reset') }}</button>
    </template>

    <div v-if="!wide" class="pz-sub">
      <div class="pz-seg" role="tablist">
        <button v-for="s in MEETUP_SORTS" :key="s" type="button" role="tab" :aria-selected="ask.sort === s && !ask.past" :class="{ on: ask.sort === s && !ask.past }" :data-sort="s" @click="ask.sort = s; ask.past = false">{{ t('hz.sort.' + s) }}</button>
        <button type="button" role="tab" :aria-selected="ask.past" :class="{ on: ask.past }" data-sort="past" data-testid="meetups-past" @click="ask.past = true">{{ t('hz.past') }}</button>
      </div>
      <div class="pz-end">
        <button type="button" class="pz-filter" :class="{ on: filters }" data-testid="meetups-filter" @click="showFilter = true">{{ t('jb.filter') }}<template v-if="filters"> {{ filters }}</template>
          <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M4 8h9M19 8h1M4 16h1M11 16h9" /><circle cx="16" cy="8" r="2.4" /><circle cx="8" cy="16" r="2.4" /></svg></button>
      </div>
    </div>
    <nav v-if="!wide" class="pz-chips" data-testid="meetups-days">
      <button v-for="d in MEETUP_DAYS" :key="d" type="button" :class="{ on: ask.day === d }" :data-day="d || 'all'" @click="ask.day = d">{{ t('hz.day.' + (d || 'all')) }}</button>
      <button type="button" :class="{ on: ask.free }" data-testid="meetups-free" @click="ask.free = !ask.free">{{ t('hz.f.free') }}</button>
    </nav>

    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-else-if="mode === 'off'" class="card empty" data-testid="meetups-off">{{ t('hz.off') }}</div>
    <div v-else-if="!list" class="muted">{{ t('loading') }}</div>
    <template v-else>
      <p v-if="mode === 'stores'" class="pz-note">{{ t('hz.stores_only') }}</p>
      <div class="ml" :class="{ dim: busy }" data-testid="meetups-list">
        <template v-if="groups">
          <section v-for="g in groups" :key="g.day" class="day" :data-day="g.day">
            <h3><b>{{ dayName(g)[0] }}</b><small>{{ dayName(g)[1] }}</small></h3>
            <div class="grid"><MeetupItem v-for="m in g.items" :key="m.id" :m="m" /></div>
          </section>
        </template>
        <div v-else class="grid"><MeetupItem v-for="m in list" :key="m.id" :m="m" /></div>
      </div>
      <div v-if="!list.length" class="card empty" data-testid="meetups-none">{{ ask.past ? t('hz.none_past') : narrowed ? t('hz.none_filtered') : t('hz.none') }}</div>
      <button v-if="more" type="button" class="btn block" :disabled="busy" data-testid="meetups-more" @click="load(false)">{{ t('hz.more') }}</button>
    </template>

    <template v-if="mode === 'open'" #act>
      <button type="button" class="pz-fab" data-testid="meetups-new" @click="create">
        <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="2.8" stroke-linecap="round"><path d="M12 5v14M5 12h14" /></svg>{{ t('hz.new') }}</button>
    </template>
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
            <label class="sw"><span>{{ t('hz.f.open') }}</span><input v-model="ask.open" type="checkbox" data-testid="meetups-open" /></label>
          </div>
          <div class="sheet-foot two">
            <button type="button" class="btn" @click="resetFilter">{{ t('jb.f.reset') }}</button>
            <button class="btn primary" data-testid="meetups-filter-go">{{ t('hz.m.done') }}</button>
          </div>
        </form>
      </div>
      <MallLocation v-if="showLoc" @close="showLoc = false" />
      <PlazaCities v-if="choosing && cityList" :list="cityList" :chosen="city?.id ?? 0" @pick="pickCity" @close="choosing = false" />
    </template>
  </PlazaFrame>
</template>

<style scoped>
.dim { opacity: .6; }
.ml { display: grid; gap: 6px; }
.day h3 { display: flex; align-items: baseline; gap: 8px; margin: 10px 2px 8px; font-size: 15px; }
.day h3 small { font-size: 12.5px; color: var(--muted); font-weight: 400; }
.grid { display: grid; gap: 10px; grid-template-columns: minmax(0, 1fr); }
@media (min-width: 768px) { .grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
@media (min-width: 1280px) { .grid { grid-template-columns: repeat(3, minmax(0, 1fr)); } }
.empty { text-align: center; color: var(--muted); padding: 28px 12px; }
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

<script setup lang="ts">
// The plaza's channel 房屋 (docs/HOMES_DESIGN.md §5, FY1–FY10, 效果图 01 and
// 03): homes to rent and to buy in the city's circle, newest first by the day
// each first went out (nothing pays to come first), then what is further in
// the country. Three tabs, 租房, 买房 and 商铺写字楼 (/homes, /homes/sale,
// /homes/biz; the last one is remembered; shops are the stores', FY17); filters: how it is let, the price, bedrooms,
// furniture, pets, cooking, a short stay, when one can move in, a video, a
// foreigner may buy. On a computer the homes in tiles, a photo over the
// words (2026-12-29, §24: three a row on a wide screen), and on the right
// "我的房源" and the advice against scams; on a phone a big card each and the
// filters in a sheet. A country that turned homes off has no channel; one
// that made them read-only shows them without "发布房源". A fourth tab,
// 求租求购, is its own page (/homes/wanted, HomesWanted.vue); "有新房源提醒我"
// keeps the filters as a search one hears of (FY9), and ?alert=<id> from its
// notice opens them again. The map (FY8, HomesMap.vue) only once 地图 is
// tapped, on a computer too (2026-12-29, §24): there on the right of the
// list, on a phone instead of it; "搜这一片" lists what that part of the map
// shows. 离公司近 orders by a place one often goes (FY78,
// HousePlaces.vue), and the cards say how far from it. A city's address
// (/homes/rent/ph/makati, /homes/sale/ph/makati/2br, §23.9; what search
// engines are given) opens this with that city, tab and bedrooms chosen.
// It is kept while one looks at a home: the way back finds it as it was
// (App.vue, docs/POST_PAGE_DESIGN.md §9).
import { computed, defineAsyncComponent, nextTick, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { customer, loadCustomer, loginRoute } from '../../customer'
import { t } from '../../i18n'
import { onBack } from '../../kept'
import { mall, regionName, shortPlace, start } from '../../mall'
import { mapsKey } from '../../maps'
import { channelCity, type PlazaCity } from '../../plaza'
import { wide } from '../../wide'
import {
  HOUSE_BEDS, HOUSE_BIZ_DEALS, HOUSE_BIZ_KINDS, HOUSE_FURNISH, HOUSE_RENT_KINDS, HOUSE_SALE_KINDS, HOUSE_SORTS, HOUSE_TABS, favHouse, homesCityPath, homesError,
  houseBedsOfSlug, houseCode, houseMadeSince, homesFresh, homesOff, homesTotal, houseList, housesHome,
  type HouseAsk, type HouseCard, type HouseDeal, type HousesHome,
} from '../../homes'
import { adMore, adSeenCodes } from '../../tgAd'
import MallLocation from '../mall/MallLocation.vue'
import PlazaCities from '../plaza/PlazaCities.vue'
import PlazaFrame from '../plaza/PlazaFrame.vue'
import PzPick from '../plaza/PzPick.vue'
import HomeCard from './HomeCard.vue'
import HomesMap from './HomesMap.vue'
import { boxParam, houseMap, housePlaces, placeName, type HouseBox, type HouseMapOut, type HousePlace } from '../../homesMap'
const HousePlaces = defineAsyncComponent(() => import('./HousePlaces.vue'))

const props = defineProps<{ tab?: string; deal?: string; cc?: string; city?: string; beds?: string }>()
const router = useRouter(), route = useRoute()
const TAB_KEY = 'homes-tab'
const kept = (() => { try { return localStorage.getItem(TAB_KEY) } catch { return null } })()
// a third tab, 商铺写字楼 (/homes/biz), for what stores list (FY17)
const tabOf = (s?: string | null): HouseDeal | '' => s === 'sale' || s === 'biz' ? s : ''
const given = props.deal ?? props.tab
const tab = ref<HouseDeal>(tabOf(given) || (given === undefined && tabOf(kept)) || 'rent')
const home = ref<HousesHome | null>(null)
const list = ref<HouseCard[] | null>(null), more = ref(false), total = ref<{ total: number; over?: boolean }>({ total: 0 }), mode = ref('open'), currency = ref('')
const far = ref<HouseCard[]>([]), farMore = ref(false)
const error = ref(''), busy = ref(false), typed = ref(''), q = ref(''), note = ref('')
const showLoc = ref(false), showFilter = ref(false)
const { list: cityList, city, choosing, init: initCity, pick } = channelCity()
const place = computed(() => city.value?.name ?? (mall.loc ? shortPlace(mall.loc.name || regionName(mall.loc.region)) : t('jb.choose_loc')))
const blank = () => ({ sort: 'new', kind: '', biz: '', min: '', max: '', beds: [] as number[], furnish: '', pets: false, cook: false, short: false, move: '', video: false, foreign: false, checked: false })
const f = reactive(blank())
if (houseBedsOfSlug(props.beds) >= 0 && tab.value !== 'biz') f.beds = [houseBedsOfSlug(props.beds)]
const cur = computed(() => currency.value || home.value?.currency || '')
// the map: its key ('' none), shown (地图 tapped, on a computer too: §24), its pins, the part of it asked for
const key = ref(''), showMap = ref(false), pins = ref<HouseMapOut | null>(null), box = ref<HouseBox | null>(null)
const mapOn = computed(() => !!key.value && showMap.value)
// the places one often goes (FY78): f.sort near1 / near2 orders by one
const places = ref<HousePlace[]>([]), showPlaces = ref(false)
const fromSlot = computed(() => f.sort === 'near1' ? 1 : f.sort === 'near2' ? 2 : 0)
const fromName = ref('')
const sorts = computed(() => [...HOUSE_SORTS.map(s => ({ v: s as string, name: t('fy.sort.' + s) })),
  ...places.value.map(p => ({ v: 'near' + p.slot, name: t('fy.pl.sort', { name: placeName(p) }) }))])
const mapCenter = computed(() => city.value?.center ?? null)
const perMonth = computed(() => tab.value === 'rent' || tab.value === 'biz' && f.biz !== 'sale')
// how many filters are on, beside the tab and the order: those of another tab are not
const rentOnly = computed(() => tab.value === 'rent' ? [f.furnish, f.cook, f.short, f.move] : [])
const filters = computed(() => [f.kind, tab.value === 'biz' && f.biz, f.min || f.max, tab.value !== 'biz' && f.beds.length, ...rentOnly.value, tab.value === 'rent' && f.pets,
  f.video, tab.value === 'sale' && f.foreign, f.checked].filter(Boolean).length)
// the kinds of each tab: how it is let, built or not, a shop, an office or a warehouse
const kinds = computed<readonly string[]>(() => tab.value === 'rent' ? HOUSE_RENT_KINDS : tab.value === 'sale' ? HOUSE_SALE_KINDS : HOUSE_BIZ_KINDS)
const kindLabel = computed(() => t(tab.value === 'rent' ? 'fy.fl.kind' : tab.value === 'sale' ? 'fy.fl.sale_kind' : 'fy.fl.biz_kind'))
const priceLabel = computed(() => t(tab.value === 'rent' || tab.value === 'biz' && f.biz !== 'sale' ? 'fy.fl.price_rent' : 'fy.fl.price_sale'))
watch(tab, () => { f.kind = ''; f.biz = '' })
// those only the sheet holds on a computer
const extra = computed(() => [...rentOnly.value, tab.value === 'sale' && f.foreign, f.checked].filter(Boolean).length)
const minor = (s: string) => { const n = Number(s); return s !== '' && n > 0 ? Math.round(n * 100) : undefined }
const ask = (offset: number, isFar = false): HouseAsk => ({
  plaza: city.value?.id, far: isFar, tab: tab.value, sort: f.sort === 'new' ? undefined : fromSlot.value ? 'near' : f.sort, q: q.value || undefined,
  box: boxParam(box.value), from: fromSlot.value || undefined,
  kind: f.kind || undefined, biz_deal: tab.value === 'biz' ? f.biz || undefined : undefined, min_price: minor(f.min), max_price: minor(f.max),
  beds: f.beds.length && tab.value !== 'biz' ? f.beds.join(',') : undefined, furnish: tab.value === 'rent' ? f.furnish || undefined : undefined,
  pets: tab.value === 'rent' && f.pets, cook: tab.value === 'rent' && f.cook, short: tab.value === 'rent' && f.short,
  move: tab.value === 'rent' ? f.move || undefined : undefined, video: f.video, foreign: tab.value === 'sale' && f.foreign, checked: f.checked, offset,
  // ads by the default order in the circle (docs/LISTING_ADS_DESIGN.md TG63, TG64); the ads of the pages before (TG67)
  ads: !isFar && f.sort === 'new', seen: !isFar && offset ? adSeenCodes(list.value) : undefined,
})

let seq = 0
// where the next page starts: an ad from further down makes a page longer (TG66)
let next = 0
async function load(reset = true) {
  const n = ++seq
  busy.value = true; error.value = ''
  if (reset) { far.value = []; farMore.value = false }
  try {
    const r = await houseList(ask(reset ? 0 : next))
    if (n !== seq) return
    list.value = reset ? r.homes : adMore(list.value ?? [], r.homes)
    next = r.next ?? list.value.length
    more.value = r.more; mode.value = r.mode; currency.value = r.currency ?? ''
    if (reset) total.value = { total: r.total, over: r.over }
    fromName.value = r.from ? placeName(r.from) : ''
    // a map not shown now reads its pins again when it is: these are of the last search
    if (reset && mapOn.value) void loadMap()
    else if (reset) { mapSeq++; pins.value = null }
    // the circle is all read, at once or page by page: what is further in the
    // country (FY2); not past a part of the map
    if (!r.more && city.value && !box.value) {
      const fr = await houseList(ask(0, true))
      if (n === seq) { far.value = fr.homes; farMore.value = fr.more }
    }
  } catch (e) { if (n === seq) error.value = searchError(e) }
  if (n === seq) busy.value = false
}
// a part of the map too large to search says so
const searchError = (e: unknown) => box.value && houseCode(e) === 'VALIDATION' ? t('fy.map.too_big') : homesError(e)
async function loadFar() {
  const n = ++seq
  busy.value = true
  try {
    const fr = await houseList(ask(far.value.length, true))
    if (n === seq) { far.value = [...far.value, ...fr.homes]; farMore.value = fr.more }
  } catch (e) { if (n === seq) error.value = homesError(e) }
  if (n === seq) busy.value = false
}
let mapSeq = 0
async function loadMap() {
  if (!mapOn.value) return
  const n = ++mapSeq
  try {
    const r = await houseMap(ask(0))
    if (n === mapSeq) pins.value = r
  } catch (e) { if (n === mapSeq) error.value = searchError(e) }
}
watch(mapOn, on => { if (on && !pins.value) void loadMap() })
// 搜这一片: the list and the map of what that part shows
function searchHere(b: HouseBox) { box.value = b; void load() }
function clearBox() { box.value = null; void load() }
async function loadPlaces() {
  if (!customer.verified) { places.value = []; return }
  places.value = await housePlaces().catch(() => [])
  if (fromSlot.value && !places.value.some(p => p.slot === fromSlot.value)) f.sort = 'near'
}
async function openPlaces() {
  if (!customer.verified && !(await loadCustomer())) { void router.push(loginRoute('/homes')); return }
  showPlaces.value = true
}
function placesSaved() { void loadPlaces().then(() => { if (fromSlot.value) void load() }) }
async function loadHome() {
  try { home.value = await housesHome(city.value?.id) } catch { home.value = null }
}
const filterKey = () => JSON.stringify([f, tab.value])
let listed = ''
watch(() => [filterKey(), showFilter.value] as const, ([k, open]) => { if (!open && k !== listed) { listed = k; void load() } })
watch(() => [city.value?.id, mall.loc?.lat, mall.loc?.lng].join('|'), () => { listed = filterKey(); box.value = null; void loadHome(); void load() })
watch(tab, d => {
  try { localStorage.setItem(TAB_KEY, d) } catch { /* not allowed */ }
  void router.replace(homesCityPath(d, props.cc && city.value ? city.value : { country: '' }, f.beds.length === 1 ? f.beds[0] : -1))
})
function search() { q.value = typed.value.trim(); listed = filterKey(); void load() }
function clear() { typed.value = ''; q.value = ''; void load() }
function reset() { Object.assign(f, blank(), { sort: f.sort }) }
// nothing found: the words and the filters off, read once
function resetAll() { reset(); typed.value = ''; q.value = ''; listed = filterKey(); void load() }
const toggleBeds = (b: number) => { f.beds = f.beds.includes(b) ? f.beds.filter(x => x !== b) : [...f.beds, b].sort() }
const priceName = computed(() => f.min || f.max ? `${f.min || '0'}–${f.max || '∞'}` : '')
const bedsName = computed(() => f.beds.map(b => t('fy.beds.' + b)).join('、'))

async function fav(h: HouseCard, on: boolean) {
  if (!customer.verified && !(await loadCustomer())) { void router.push(loginRoute('/homes/' + h.code)); return }
  h.fav = on
  try { await favHouse(h.code, on) } catch (e) { h.fav = !on; note.value = homesError(e) }
}
async function create() {
  const to = '/homes/new'
  void router.push((await loadCustomer()) ? to : loginRoute(to))
}
// a city's address keeps the city chosen: another one leads to its own
function pickCity(c: PlazaCity) {
  pick(c)
  if (props.cc && c.slug) void router.replace({ path: homesCityPath(tab.value, c, f.beds.length === 1 ? f.beds[0] : -1), query: route.query })
}
// the city the address names, when customers see it
function named(): PlazaCity | null {
  const l = cityList.value
  if (!l || !props.cc || !props.city) return null
  return l.countries.flatMap(c => c.cities).find(x => x.open && x.country.toLowerCase() === props.cc && x.slug === props.city) ?? null
}
watch(() => [props.cc, props.city].join('/'), () => { const c = named(); if (c && c.id !== city.value?.id) pick(c) })
// 有新房源提醒我 (FY9): these filters in this city (homesMore.ts, read when tapped)
async function keepSearch() {
  if (!customer.verified && !(await loadCustomer())) { void router.push(loginRoute('/homes' + (tab.value === 'rent' ? '' : '/' + tab.value))); return }
  if (!city.value) { note.value = t('fy.al.no_city'); return }
  const m = await import('../../homesMore')
  try {
    await m.keepAlert(city.value.id, {
      tab: tab.value, biz_deal: tab.value === 'biz' ? f.biz || undefined : undefined, kinds: f.kind ? [f.kind] : undefined,
      min_price: minor(f.min), max_price: minor(f.max), beds: f.beds.length && tab.value !== 'biz' ? [...f.beds] : undefined,
      furnish: tab.value === 'rent' ? f.furnish || undefined : undefined, pets: tab.value === 'rent' && f.pets || undefined,
      cook: tab.value === 'rent' && f.cook || undefined, short: tab.value === 'rent' && f.short || undefined,
      move_by: tab.value === 'rent' ? f.move || undefined : undefined, video: f.video || undefined, foreign_ok: tab.value === 'sale' && f.foreign || undefined,
      checked: f.checked || undefined, q: q.value || undefined,
    })
    note.value = t('fy.al.kept')
  } catch (e) { note.value = m.moreError(e) }
}
// ?alert=<id>: the search its notice is of, its filters on again
async function openAlert(id: number) {
  const m = await import('../../homesMore')
  const a = (await m.houseAlerts().catch(() => [])).find(x => x.id === id)
  void m.seeAlert(id).catch(() => null)
  if (!a) return
  const c = cityList.value?.countries.flatMap(k => k.cities).find(x => x.id === a.plaza_id)
  if (c && c.id !== city.value?.id) pick(c)
  const s = a.query
  tab.value = s.tab === 'sale' || s.tab === 'biz' ? s.tab : 'rent'
  await nextTick()
  Object.assign(f, blank(), {
    kind: s.kinds?.[0] ?? '', biz: s.biz_deal ?? '', min: s.min_price ? String(s.min_price / 100) : '', max: s.max_price ? String(s.max_price / 100) : '',
    beds: s.beds ?? [], furnish: s.furnish ?? '', pets: !!s.pets, cook: !!s.cook, short: !!s.short, move: s.move_by ?? '', video: !!s.video, foreign: !!s.foreign_ok,
    checked: !!s.checked,
  })
  typed.value = q.value = s.q ?? ''
  note.value = t('fy.al.from', { name: a.name })
  // the words are not among the filters watched: read once with all of it
  listed = filterKey()
  void load()
}
onMounted(async () => {
  void start()
  void mapsKey().then(k => { key.value = k })
  void loadCustomer().then(() => loadPlaces())
  if (typeof route.query.q === 'string') typed.value = q.value = route.query.q
  listed = filterKey()
  const c = await initCity(), at = named()
  if (at && at.id !== c?.id) pick(at)
  else if (!c) { void loadHome(); void load() }
  const aid = Number(route.query.alert)
  if (aid && (customer.verified || await loadCustomer())) void openAlert(aid)
})
// back from a home: the hearts given there, one's own as it is now (谈着呢,
// 已租出), without those taken off; read again when one signed in or out meanwhile
// or listed one
onBack(() => {
  if (!list.value) return
  // the server's list is as much shorter: so is where its next page starts
  const gone = list.value.filter(h => homesOff(h) && !h.ad).length
  next -= gone; total.value.total -= gone
  list.value = homesFresh(list.value); far.value = homesFresh(far.value)
}, () => { void loadPlaces(); void load() }, houseMadeSince)
const wanted = () => router.push('/homes/wanted')
</script>

<template>
  <PlazaFrame channel="homes" data-testid="homes-home" :where="place" where-id="homes-loc" :country="home?.country || city?.country"
    v-model="typed" :query="q" :placeholder="t('fy.search_ph')" search-id="homes-search" @search="search" @clear="clear"
    @where="cityList ? choosing = true : showLoc = true">
    <template v-if="wide" #sort>
      <div class="pz-seg" role="tablist">
        <button v-for="d in HOUSE_TABS" :key="d" type="button" role="tab" :aria-selected="tab === d" :class="{ on: tab === d }" :data-tab="d" data-testid="homes-tab" @click="tab = d">
          {{ t('fy.tab.' + d) }} <small v-if="home">{{ home[d] }}</small></button>
        <button type="button" role="tab" :aria-selected="false" data-tab="want" data-testid="homes-tab" @click="wanted">{{ t('fy.tab.want') }}</button>
      </div>
    </template>
    <template v-if="wide" #tools>
      <PzPick v-if="tab === 'biz'" :label="f.biz ? t('fy.biz.' + f.biz) : t('fy.fl.biz_deal')" :on="!!f.biz" tid="homes-f-biz" :width="220">
        <template #default="{ close }">
          <div class="k-chips"><button v-for="k in ['', ...HOUSE_BIZ_DEALS]" :key="k" type="button" :class="{ on: f.biz === k }" :data-biz="k" @click="f.biz = k; close()">{{ k ? t('fy.biz.' + k) : t('fy.fl.any') }}</button></div>
        </template>
      </PzPick>
      <PzPick :label="f.kind ? t('fy.kind.' + f.kind) : kindLabel" :on="!!f.kind" tid="homes-f-kind" :width="220">
        <template #default="{ close }">
          <div class="k-chips"><button v-for="k in ['', ...kinds]" :key="k" type="button" :class="{ on: f.kind === k }" :data-kind="k" @click="f.kind = k; close()">{{ k ? t('fy.kind.' + k) : t('fy.fl.any') }}</button></div>
        </template>
      </PzPick>
      <PzPick :label="priceName || priceLabel" :on="!!priceName" tid="homes-f-price">
        <template #default="{ close }">
          <div class="k-range"><input v-model.lazy="f.min" type="number" min="0" inputmode="decimal" :placeholder="t('fy.fl.min')" :aria-label="t('fy.fl.min')" data-testid="homes-min" @keydown.enter="close()" />
            <span>—</span><input v-model.lazy="f.max" type="number" min="0" inputmode="decimal" :placeholder="t('fy.fl.max')" :aria-label="t('fy.fl.max')" data-testid="homes-max" @keydown.enter="close()" /></div>
          <div class="k-foot"><button type="button" @click="f.min = ''; f.max = ''">{{ t('fy.fl.reset') }}</button><button type="button" class="k-done" @click="close()">{{ t('fy.fl.done') }}</button></div>
        </template>
      </PzPick>
      <PzPick v-if="tab !== 'biz'" :label="bedsName || t('fy.fl.beds')" :on="!!f.beds.length" tid="homes-f-beds" :width="260">
        <div class="k-chips"><button v-for="b in HOUSE_BEDS" :key="b" type="button" :class="{ on: f.beds.includes(b) }" :data-beds="b" @click="toggleBeds(b)">{{ t('fy.beds.' + b) }}</button></div>
      </PzPick>
      <button v-if="tab === 'rent'" type="button" class="pzk-b tog" :class="{ on: f.pets }" :aria-pressed="f.pets" data-testid="homes-pets" @click="f.pets = !f.pets">{{ t('fy.fl.pets') }}</button>
      <button type="button" class="pzk-b tog" :class="{ on: f.video }" :aria-pressed="f.video" data-testid="homes-video" @click="f.video = !f.video">{{ t('fy.fl.video') }}</button>
      <button type="button" class="pzk-b" :class="{ on: extra }" data-testid="homes-filter" @click="showFilter = true">{{ t('fy.filters') }}<template v-if="extra"> {{ extra }}</template></button>
    </template>
    <template v-if="wide" #info>
      <span class="h-total" data-testid="homes-total">{{ homesTotal(total) }}<template v-if="city"> · {{ t('jb.city_km', { km: city.radius_km }) }}</template></span>
      <select v-model="f.sort" class="h-sort" :aria-label="t('fy.sort.new')" data-testid="homes-sort">
        <option v-for="s in sorts" :key="s.v" :value="s.v">{{ s.name }}</option>
      </select>
      <button v-if="key" type="button" class="pzk-b tog mapb" :class="{ on: showMap }" :aria-pressed="showMap" :title="t('fy.map.show')" data-testid="homes-map-toggle" @click="showMap = !showMap">
        <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round"><path d="m3.5 6.5 5-2 7 2.5 5-2v13l-5 2-7-2.5-5 2z" /><path d="M8.5 4.5v13M15.5 7v13" /></svg><span class="mt">{{ t('fy.map.show') }}</span></button>
    </template>

    <template v-if="!wide">
      <div class="h-tabs" role="tablist">
        <button v-for="d in HOUSE_TABS" :key="d" type="button" role="tab" :aria-selected="tab === d" :class="{ on: tab === d }" :data-tab="d" data-testid="homes-tab" @click="tab = d">{{ t('fy.tab.' + d) }}</button>
        <button type="button" role="tab" :aria-selected="false" data-tab="want" data-testid="homes-tab" @click="wanted">{{ t('fy.tab.want_short') }}</button>
      </div>
      <div class="pz-sub">
        <select v-model="f.sort" class="h-sort" :aria-label="t('fy.sort.new')" data-testid="homes-sort">
          <option v-for="s in sorts" :key="s.v" :value="s.v">{{ s.name }}</option>
        </select>
        <div class="pz-end">
          <span data-testid="homes-total">{{ homesTotal(total) }}</span>
          <button v-if="key" type="button" class="pz-filter" :class="{ on: showMap }" :aria-pressed="showMap" data-testid="homes-map-toggle" @click="showMap = !showMap">
            <svg v-if="!showMap" viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round"><path d="m3.5 6.5 5-2 7 2.5 5-2v13l-5 2-7-2.5-5 2z" /><path d="M8.5 4.5v13M15.5 7v13" /></svg>
            {{ showMap ? t('fy.map.list') : t('fy.map.show') }}</button>
          <button type="button" class="pz-filter" :class="{ on: filters }" data-testid="homes-filter" @click="showFilter = true">{{ t('fy.filters') }}<template v-if="filters"> {{ filters }}</template>
            <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M4 8h9M19 8h1M4 16h1M11 16h9" /><circle cx="16" cy="8" r="2.4" /><circle cx="8" cy="16" r="2.4" /></svg></button>
        </div>
      </div>
    </template>

    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="note" class="banner" data-testid="homes-note" @click="note = ''">{{ note }}</div>
    <div v-if="mode === 'off' || home?.mode === 'off'" class="card empty" data-testid="homes-off">{{ t('fy.off') }}</div>
    <div v-else-if="!list" class="muted">{{ error ? '' : t('loading') }}</div>
    <div v-else class="hh" :class="{ pc: wide, map: mapOn }">
      <div v-show="!(mapOn && !wide)" class="hh-main" :class="{ dim: busy }">
        <p v-if="mode === 'view'" class="pz-note" data-testid="homes-view-only">{{ t('fy.view_only') }}</p>
        <div class="h-tools">
          <button v-if="box" type="button" class="h-box" data-testid="homes-box" @click="clearBox">{{ t('fy.map.only') }} ✕</button>
          <button type="button" class="h-alert" data-testid="homes-places" data-help="homes-places" @click="openPlaces">📍 {{ t('fy.pl.set') }}</button>
          <button v-if="mode !== 'off' && city" type="button" class="h-alert" data-testid="homes-keep-search" data-help="homes-keep-search" @click="keepSearch">🔔 {{ t('fy.al.keep') }}</button>
        </div>
        <div class="hh-list" :class="{ tiles: wide }" data-testid="homes-list">
          <HomeCard v-for="h in list" :key="h.code" :h="h" :from="fromName" @fav="on => fav(h, on)" />
        </div>
        <div v-if="!list.length && !far.length" class="card empty" data-testid="homes-none">
          <span class="em-art" aria-hidden="true"><svg viewBox="0 0 48 48" width="44" height="44" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linejoin="round" stroke-linecap="round"><path d="M6 22 24 7l18 15" /><path d="M11 18v22h26V18" /><path d="M20 40V29h8v11" /></svg></span>
          <b>{{ q ? t('fy.none_q', { q }) : filters ? t('fy.none_filtered') : t('fy.none') }}</b>
          <button v-if="q || filters" type="button" class="btn" data-testid="homes-none-reset" @click="resetAll">{{ t('fy.fl.reset') }}</button>
          <button v-else-if="mode === 'open' && tab !== 'biz'" type="button" class="btn primary" data-testid="homes-none-new" @click="create">{{ t('fy.new') }}</button>
        </div>
        <button v-if="more" type="button" class="btn block" :disabled="busy" data-testid="homes-more" @click="load(false)">{{ t('fy.more') }}</button>
        <template v-else-if="far.length && city">
          <div class="farline" data-testid="homes-far">{{ t('pz.far_line', { km: city.radius_km }) }}</div>
          <div class="hh-list" :class="{ tiles: wide }" data-testid="homes-far-list">
            <HomeCard v-for="h in far" :key="h.code" :h="h" :from="fromName" @fav="on => fav(h, on)" />
          </div>
          <button v-if="farMore" type="button" class="btn block" :disabled="busy" data-testid="homes-far-more" @click="loadFar">{{ t('fy.more') }}</button>
        </template>
      </div>
      <div v-if="mapOn && !wide" class="hh-map" data-testid="homes-map-phone">
        <HomesMap :maps-key="key" :pins="pins?.pins ?? []" :currency="cur" :month="perMonth" :center="mapCenter" :cut="pins?.cut" :homes="pins?.homes" :boxed="!!box" @search="searchHere" />
      </div>
      <aside v-if="wide" class="hh-side">
        <div v-if="mapOn" class="side-map">
          <HomesMap :maps-key="key" :pins="pins?.pins ?? []" :currency="cur" :month="perMonth" :center="mapCenter" :cut="pins?.cut" :homes="pins?.homes" :boxed="!!box" @search="searchHere" />
        </div>
        <router-link :to="customer.verified ? '/me/homes' : loginRoute('/me/homes')" class="card side-mine" data-testid="homes-side-mine"><b>{{ t('fy.mine') }}</b><small>{{ t('fy.mine_intro') }} ›</small></router-link>
        <div class="card side-safe" data-testid="homes-safety">
          <h4>🛡 {{ t('fy.safety_h') }}</h4>
          <p>{{ t('fy.safety') }}</p>
        </div>
      </aside>
      <div v-else class="card side-safe" data-testid="homes-safety"><h4>🛡 {{ t('fy.safety_h') }}</h4><p>{{ t('fy.safety') }}</p></div>
    </div>

    <template v-if="mode === 'open' && home?.mode !== 'off'" #act>
      <button type="button" class="pz-fab" data-testid="homes-new" @click="create">
        <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="2.8" stroke-linecap="round"><path d="M12 5v14M5 12h14" /></svg>{{ t('fy.new') }}</button>
    </template>
    <template #cities><PlazaCities v-if="choosing && cityList" :list="cityList" :chosen="city?.id ?? 0" @pick="pickCity" @close="choosing = false" /></template>
    <template #after>
      <MallLocation v-if="showLoc" @close="showLoc = false" />
      <HousePlaces v-if="showPlaces" @close="showPlaces = false" @saved="placesSaved" />
      <div v-if="showFilter" class="sheet-mask hfilt" @click.self="showFilter = false">
        <form class="sheet" data-testid="homes-filter-sheet" @submit.prevent="showFilter = false">
          <div class="sheet-head"><b>{{ t('fy.filters') }}</b><button type="button" class="btn link small" data-testid="homes-f-reset" @click="reset">{{ t('fy.fl.reset') }}</button></div>
          <div class="sheet-body hf">
            <section v-if="tab === 'biz'"><h4>{{ t('fy.fl.biz_deal') }}</h4>
              <div class="seg"><button v-for="k in ['', ...HOUSE_BIZ_DEALS]" :key="k" type="button" :class="{ on: f.biz === k }" :data-biz="k" data-testid="homes-sf-biz" @click="f.biz = k">{{ k ? t('fy.biz.' + k) : t('fy.fl.any') }}</button></div></section>
            <section><h4>{{ kindLabel }}</h4>
              <div class="seg"><button v-for="k in ['', ...kinds]" :key="k" type="button" :class="{ on: f.kind === k }" :data-kind="k" data-testid="homes-sf-kind" @click="f.kind = k">{{ k ? t('fy.kind.' + k) : t('fy.fl.any') }}</button></div></section>
            <section><h4>{{ priceLabel }}<small v-if="cur"> {{ cur }}</small></h4>
              <div class="k-range"><input v-model="f.min" type="number" min="0" inputmode="decimal" :placeholder="t('fy.fl.min')" data-testid="homes-sf-min" /><span>—</span>
                <input v-model="f.max" type="number" min="0" inputmode="decimal" :placeholder="t('fy.fl.max')" data-testid="homes-sf-max" /></div></section>
            <section v-if="tab !== 'biz'"><h4>{{ t('fy.fl.beds') }}</h4>
              <div class="chips"><button v-for="b in HOUSE_BEDS" :key="b" type="button" :class="{ on: f.beds.includes(b) }" :data-beds="b" data-testid="homes-sf-beds" @click="toggleBeds(b)">{{ t('fy.beds.' + b) }}</button></div></section>
            <template v-if="tab === 'rent'">
              <section><h4>{{ t('fy.fl.furnish') }}</h4>
                <div class="chips"><button v-for="x in HOUSE_FURNISH" :key="x" type="button" :class="{ on: f.furnish === x }" :data-furnish="x" @click="f.furnish = f.furnish === x ? '' : x">{{ t('fy.furnish.' + x) }}</button></div></section>
              <section><h4>{{ t('fy.fl.move') }}</h4>
                <div class="chips"><button v-for="m in ['now', 'month', 'next']" :key="m" type="button" :class="{ on: f.move === m }" :data-move="m" @click="f.move = f.move === m ? '' : m">{{ t('fy.fl.move.' + m) }}</button></div></section>
              <section><h4>{{ t('fy.fl.more') }}</h4>
                <label class="tg"><span>{{ t('fy.fl.pets') }}</span><input v-model="f.pets" type="checkbox" data-testid="homes-sf-pets" /></label>
                <label class="tg"><span>{{ t('fy.fl.cook') }}</span><input v-model="f.cook" type="checkbox" /></label>
                <label class="tg"><span>{{ t('fy.fl.short') }}</span><input v-model="f.short" type="checkbox" /></label>
              </section>
            </template>
            <label v-else-if="tab === 'sale'" class="tg"><span>{{ t('fy.fl.foreign') }}</span><input v-model="f.foreign" type="checkbox" data-testid="homes-sf-foreign" /></label>
            <label class="tg"><span>{{ t('fy.fl.video') }}</span><input v-model="f.video" type="checkbox" /></label>
            <label class="tg"><span>{{ t('fy.fl.checked') }}<small>{{ t('fy.fl.checked_d') }}</small></span><input v-model="f.checked" type="checkbox" data-testid="homes-sf-checked" /></label>
          </div>
          <div class="sheet-foot"><button class="btn primary block" data-testid="homes-sf-done">{{ t('fy.fl.done') }}</button></div>
        </form>
      </div>
    </template>
  </PlazaFrame>
</template>

<style scoped>
.empty { display: grid; justify-items: center; gap: 12px; text-align: center; color: var(--muted); padding: 36px 16px 32px; font-size: 14.5px; line-height: 1.6; }
.empty b { font-weight: 500; color: #6f5a4b; }
.em-art { display: grid; place-items: center; width: 76px; height: 76px; border-radius: 50%; background: var(--gold-soft, #fbe7b3); color: #c9962b; }
.empty .btn { min-width: 132px; }
@media (min-width: 1024px) { .empty { padding: 64px 16px 60px; font-size: 15.5px; } .em-art { width: 92px; height: 92px; } }
.mapb { margin-inline-start: 4px; }
/* the second row on a computer: the count on one line, the order and 地图 never squeezed; below 1280 no count
   (the tabs have it) and 地图 is its picture only */
.h-total { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.pz-info .h-sort, .mapb { flex: none; }
@media (max-width: 1279px) { .h-total, .mapb .mt { display: none; } .pzk-b.mapb { padding: 0 10px; } :deep(.pz-info) { min-width: auto; } }
.hh { display: grid; gap: 14px; }
.hh.pc { grid-template-columns: minmax(0, 1fr) 300px; align-items: start; gap: 20px; }
.hh.pc.map { grid-template-columns: minmax(0, 1fr) minmax(340px, 38%); }
.side-map { height: max(360px, calc(100vh - 360px)); }
.hh-map { height: max(360px, calc(100dvh - var(--tabbar-h, 56px) - 250px)); }
.h-tools { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 8px; }
.h-box { border: 1px solid var(--red); background: #fbeee9; color: var(--red); border-radius: 999px; min-height: 0; padding: 4px 12px; font: inherit; font-size: 13px; cursor: pointer; margin-inline-end: auto; }
.hh-main { display: grid; gap: 14px; min-width: 0; }
.hh-main.dim { opacity: .6; }
.hh-list { display: grid; gap: 14px; }
@media (min-width: 640px) and (max-width: 1023px) { .hh-list { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
/* a computer: tiles, as many a row as fit (§24) */
.hh-list.tiles { grid-template-columns: repeat(auto-fill, minmax(250px, 1fr)); gap: 18px 16px; }
@media (hover: hover) {
  .tiles :deep(.hc) { transition: box-shadow .15s ease, transform .15s ease; }
  .tiles :deep(.hc:hover) { box-shadow: 0 8px 22px rgba(90, 40, 15, .14); transform: translateY(-2px); }
}
.hh-side { display: grid; gap: 14px; position: sticky; top: 12px; }
.side-mine { display: grid; gap: 2px; text-decoration: none; color: var(--ink); }
.side-mine small { color: var(--muted); }
.side-safe { background: #fff8e6; }
.side-safe h4 { margin: 0 0 6px; font-size: 15px; }
.side-safe p { margin: 0; font-size: 13px; line-height: 1.7; color: #8a5a24; }
.farline { display: flex; align-items: center; gap: 10px; color: #6f5a4b; font-size: 12.5px; font-weight: 600; padding: 4px 2px; }
.farline::before, .farline::after { content: ""; flex: 1; height: 1px; background: #dccbb4; }
.h-tabs { display: flex; border-bottom: 1px solid #ecdcc4; margin: -4px 0 0; }
.h-tabs button { flex: 1; border: 0; background: none; min-height: 0; padding: 10px 0; font: inherit; font-size: 15px; color: #6f5a4b; cursor: pointer; position: relative; }
.h-tabs button.on { color: var(--red); font-weight: 700; }
.h-tabs button.on::after { content: ""; position: absolute; left: 30%; right: 30%; bottom: -1px; height: 3px; border-radius: 2px; background: var(--red); }
.pz-seg small { font-size: 11.5px; color: var(--muted); font-weight: 400; margin-inline-start: 2px; }
.h-sort { width: auto; font: inherit; font-size: 13.5px; border: 1px solid #e3d2bb; border-radius: 999px; padding: 4px 10px; background: var(--paper); color: #6f5a4b; }
.hfilt { z-index: 80; }
.h-alert { border: 1px solid #e3d2bb; background: #fff; border-radius: 999px; min-height: 0; padding: 4px 12px; font: inherit; font-size: 13px; color: var(--red); cursor: pointer; }
.hf { display: grid; gap: 14px; }
.hf section { display: grid; gap: 8px; }
.hf h4 { margin: 0; font-size: 14px; }
.hf h4 small { color: var(--muted); font-weight: 400; }
.seg { display: grid; grid-auto-flow: column; grid-auto-columns: 1fr; border: 1px solid #e3d2bb; border-radius: 10px; overflow: hidden; }
.seg button { border: 0; border-inline-end: 1px solid #e3d2bb; background: #fff; min-height: 0; padding: 8px 4px; font: inherit; font-size: 14px; cursor: pointer; }
.seg button:last-child { border-inline-end: 0; }
.seg button.on { background: #fbeee9; color: var(--red); font-weight: 700; }
.chips { display: flex; flex-wrap: wrap; gap: 8px; }
.chips button { border: 1px solid #e3d2bb; background: #fff; border-radius: 999px; min-height: 0; padding: 5px 14px; font: inherit; font-size: 14px; cursor: pointer; }
.chips button.on { border-color: var(--red); background: #fbeee9; color: var(--red); }
.tg { display: flex; align-items: center; justify-content: space-between; gap: 10px; font-size: 14px; padding: 4px 0; }
.tg input { width: 20px; height: 20px; accent-color: var(--red); }
.k-range { display: flex; align-items: center; gap: 8px; }
.k-range input { flex: 1; min-width: 0; font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 6px 10px; }
</style>

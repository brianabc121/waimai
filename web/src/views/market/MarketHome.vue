<script setup lang="ts">
// The second-hand channel (docs/SECONDHAND_JOBS_DESIGN.md §6.1, screen 02),
// one of the plaza's three channels since 2026-12-01 (PlazaFrame: the mall's
// place and the search are in the plaza's bar): nearest / newest / free, a
// filter, the kinds in a row, the listings in two columns, and "发闲置" at
// the corner. No guessing what someone likes. It is read in the plaza's city
// (docs/PLAZA_RADIUS_DESIGN.md §6.5): "全城" is the city's 100 km, then
// what is farther in its country; 1–10 km are from where the customer is.
// On a computer (docs/PLAZA_PC_DESIGN.md §9, §21) the switch, then the kinds
// and the filter as buttons, each with a small panel, are the plaza's second
// row and take effect at once; what is asked is at its end; the listings go
// five to a row. One opens as its own page (docs/POST_PAGE_DESIGN.md §8).
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { loadCustomer, loginRoute } from '../../customer'
import { currencySymbol, t } from '../../i18n'
import { keepOrder } from '../../listOrder'
import { LISTING_KMS, LISTING_TABS, catName, condName, listings, marketError, type ListingCard } from '../../market'
import { mall, regionName, shortPlace, start } from '../../mall'
import { channelCity, type PlazaCity } from '../../plaza'
import { wide } from '../../wide'
import CityLinks from '../mall/CityLinks.vue'
import MallLocation from '../mall/MallLocation.vue'
import PlazaCities from '../plaza/PlazaCities.vue'
import PlazaFrame from '../plaza/PlazaFrame.vue'
import PzPick from '../plaza/PzPick.vue'
import { adMoreBy, adSeenBy } from '../../tgAd'
import ListingGrid from './ListingGrid.vue'

const router = useRouter()
const CONDS = ['new', 'like_new', 'light', 'worn', 'broken'] as const
const ask = reactive({ cat: '', q: '', tab: 'near', condition: '', min: '', max: '', km: 5 as number, deliver: false, leaving: false })
const typed = ref('')
const list = ref<ListingCard[] | null>(null)
const cats = ref<string[]>([])
const more = ref(false), busy = ref(false), error = ref(''), market = ref('open')
const showLoc = ref(false), showFilter = ref(false)
const { list: cityList, city, choosing, init: initCity, pick } = channelCity()
// past the city's 100 km, once "全城" is all shown
const far = ref<ListingCard[]>([]), farMore = ref(false)

const spot = computed(() => {
  const l = mall.loc
  return l && l.lat != null && l.lng != null ? { lat: l.lat, lng: l.lng } : null
})
const place = computed(() => city.value?.name ?? (mall.loc ? shortPlace(mall.loc.name || regionName(mall.loc.region)) : t('jb.choose_loc')))
const ranged = computed(() => !!(spot.value || city.value))
const rangeName = computed(() => ask.km ? t('jb.range', { km: ask.km }) : city.value ? t('jb.city_km', { km: city.value.radius_km }) : t('jb.city'))
const filters = computed(() => (ask.condition ? 1 : 0) + (Number(ask.min) > 0 || Number(ask.max) > 0 ? 1 : 0) + (ask.deliver ? 1 : 0) + (ask.leaving ? 1 : 0))
const narrowed = computed(() => !!(ask.cat || ask.q || filters.value || ask.tab === 'free'))
const cur = computed(() => currencySymbol(list.value?.[0]?.currency ?? ''))
const minor = (s: string) => Number(s) > 0 ? Math.round(Number(s) * 100) : undefined

let seq = 0
const asked = (offset: number, isFar = false) => ({
  lat: spot.value?.lat, lng: spot.value?.lng, cat: ask.cat, q: ask.q, tab: ask.tab, condition: ask.condition,
  min_price: minor(ask.min), max_price: minor(ask.max), km: ranged.value ? ask.km : undefined, deliver: ask.deliver, leaving: ask.leaving,
  plaza: city.value?.id, far: isFar ? 1 as const : undefined, offset,
  // ads by 附近 in the city's circle (docs/LISTING_ADS_DESIGN.md TG63, §20.4); the ads of the pages before (TG67)
  ads: !isFar && ask.tab === 'near' && city.value ? 1 as const : undefined,
  seen: !isFar && offset ? adSeenBy(list.value, l => l.id) : undefined,
})
// where the next page starts: an ad from further down makes a page longer (TG66)
let next = 0
// what the filter asks, and what the list on the page was read for
function filterKey() { return [ask.condition, ask.min, ask.max, ask.deliver, ask.leaving].join('|') }
let listedFilter = ''
async function load(reset = true) {
  const n = ++seq
  busy.value = true; error.value = ''
  if (reset) { far.value = []; farMore.value = false; listedFilter = filterKey() }
  try {
    const p = await listings(asked(reset ? 0 : next))
    if (n !== seq) return
    list.value = reset ? p.listings : adMoreBy(list.value ?? [], p.listings, l => l.id)
    next = p.next ?? list.value.length
    more.value = p.more; cats.value = p.cats; market.value = p.market
    if (!p.more && !ask.km && city.value) {
      const f = await listings(asked(0, true))
      if (n !== seq) return
      far.value = f.listings; farMore.value = f.more
    }
  } catch (e) { if (n === seq) error.value = marketError(e) }
  if (n === seq) busy.value = false
}
async function loadFar() {
  const n = seq
  busy.value = true
  try {
    const f = await listings(asked(far.value.length, true))
    if (n === seq) { far.value = [...far.value, ...f.listings]; farMore.value = f.more }
  } catch (e) { if (n === seq) error.value = marketError(e) }
  if (n === seq) busy.value = false
}
watch(() => [spot.value?.lat, spot.value?.lng, ask.cat, ask.q, ask.tab, ask.km, city.value?.id].join('|'), () => void load())
// On a computer a filter takes effect at once. The sheet of a phone waits
// for "看闲置", but however it closes (a tap beside it, "重置" on the page),
// the list is read again when what is asked is not what it shows (F11b-7).
watch(() => [filterKey(), showFilter.value] as const, ([k, open]) => { if ((wide.value || !open) && k !== listedFilter) void load() })
// a listing's page goes to the one before and after in this order (docs/POST_PAGE_DESIGN.md §8)
const listed = () => keepOrder('market', [...(list.value ?? []), ...far.value].map(l => l.id), more.value ? () => load(false) : farMore.value ? loadFar : undefined)
// the ids themselves: a filter can bring back as many listings as before, in another order
watch(() => [...(list.value ?? []), ...far.value].map(l => l.id).join(',') + `|${more.value}|${farMore.value}`, listed)
// the price asked, on its button on a computer
const priceName = computed(() => Number(ask.min) > 0 || Number(ask.max) > 0 ? `${cur.value}${ask.min || 0}–${ask.max ? cur.value + ask.max : ''}` : '')
// what is asked, in a few words, at the end of the second row on a computer
const asking = computed(() => [ranged.value ? rangeName.value : '', ask.condition ? condName(ask.condition) : '',
  priceName.value,
  ask.deliver ? t('xz.deliver') : '', ask.leaving ? t('xz.leaving') : ''].filter(Boolean).join(' · '))
function pickCity(c: PlazaCity) { pick(c) }

function search() { ask.q = typed.value.trim() }
function resetFilter() { Object.assign(ask, { condition: '', min: '', max: '', deliver: false, leaving: false }) }
function applyFilter() { showFilter.value = false }
const kmName = (k: number) => k ? `${k} km` : city.value ? t('jb.city_km', { km: city.value.radius_km }) : t('jb.city')
// the session is read first: one signed in is not sent to sign in because it
// had not come back yet (F11b-26)
async function sell() { void router.push((await loadCustomer()) ? '/market/new' : loginRoute('/market/new')) }

onMounted(async () => { void start(); if (!(await initCity())) void load() })
</script>

<template>
  <PlazaFrame channel="market" data-testid="market-home" :where="place" where-id="market-loc" :country="city?.country"
    v-model="typed" :query="ask.q" :placeholder="t('xz.search_ph')" search-id="market-search" @search="search" @clear="typed = ''; ask.q = ''"
    @where="cityList ? choosing = true : showLoc = true">
    <template v-if="wide" #sort>
      <div class="pz-seg" role="tablist">
        <button v-for="s in LISTING_TABS" :key="s" type="button" role="tab" :aria-selected="ask.tab === s" :class="{ on: ask.tab === s }" :data-tab="s" @click="ask.tab = s">{{ t('xz.tab.' + s) }}</button>
      </div>
    </template>
    <!-- the filters as buttons of the second row on a computer (docs/PLAZA_PC_DESIGN.md §21, 效果图 plaza-simple-screens/04) -->
    <template v-if="wide" #tools>
      <PzPick :label="ask.cat ? catName(ask.cat) : t('xz.f_cat')" :on="!!ask.cat" tid="market-f-cat" :width="300">
        <template #default="{ close }">
          <nav class="k-list" data-testid="market-cats">
            <button type="button" :class="{ on: !ask.cat }" @click="ask.cat = ''; close()">{{ t('jb.all') }}</button>
            <button v-for="c in cats" :key="c" type="button" :class="{ on: ask.cat === c }" :data-cat="c" @click="ask.cat = c; close()">{{ catName(c) }}</button>
          </nav>
        </template>
      </PzPick>
      <PzPick :label="priceName || t('xz.f_price')" :on="!!priceName" tid="market-f-price">
        <template #default="{ close }">
          <h4>{{ cur ? t('xz.f.price', { cur }) : t('xz.f_price') }}</h4>
          <div class="k-range"><input v-model.lazy="ask.min" type="number" min="0" inputmode="decimal" :placeholder="t('xz.f.min')" :aria-label="t('xz.f.min')" data-testid="market-min" @keydown.enter="close()" />
            <span>—</span><input v-model.lazy="ask.max" type="number" min="0" inputmode="decimal" :placeholder="t('xz.f.max')" :aria-label="t('xz.f.max')" data-testid="market-max" @keydown.enter="close()" /></div>
          <div class="k-foot"><button type="button" @click="ask.min = ''; ask.max = ''">{{ t('jb.f.reset') }}</button><button type="button" class="k-done" @click="close()">{{ t('jb.sc.done') }}</button></div>
        </template>
      </PzPick>
      <PzPick :label="ask.condition ? condName(ask.condition) : t('xz.f.cond')" :on="!!ask.condition" tid="market-f-cond">
        <template #default="{ close }">
          <div class="k-chips"><button v-for="c in CONDS" :key="c" type="button" :class="{ on: ask.condition === c }" :data-cond="c" @click="ask.condition = ask.condition === c ? '' : c; close()">{{ condName(c) }}</button></div>
        </template>
      </PzPick>
      <PzPick v-if="ranged" :label="kmName(ask.km)" tid="market-f-km" :width="240">
        <template #default="{ close }">
          <div class="k-chips"><button v-for="k in LISTING_KMS" :key="k" type="button" :class="{ on: ask.km === k }" :data-km="k" @click="ask.km = k; close()">{{ kmName(k) }}</button></div>
        </template>
      </PzPick>
      <button type="button" class="pzk-b tog" :class="{ on: ask.deliver }" :aria-pressed="ask.deliver" data-testid="market-deliver" @click="ask.deliver = !ask.deliver">{{ t('xz.deliver') }}</button>
      <button type="button" class="pzk-b tog" :class="{ on: ask.leaving }" :aria-pressed="ask.leaving" data-testid="market-leaving" @click="ask.leaving = !ask.leaving">{{ t('xz.leaving') }}</button>
    </template>
    <template v-if="wide" #info>
      <span data-testid="market-range">{{ asking }}</span>
      <button v-if="filters || ask.cat" type="button" class="pz-reset" data-testid="market-reset" @click="resetFilter(); ask.cat = ''">{{ t('jb.f.reset') }}</button>
    </template>
    <div v-if="!wide" class="pz-sub">
      <div class="pz-seg" role="tablist">
        <button v-for="s in LISTING_TABS" :key="s" type="button" role="tab" :aria-selected="ask.tab === s" :class="{ on: ask.tab === s }" :data-tab="s" @click="ask.tab = s">{{ t('xz.tab.' + s) }}</button>
      </div>
      <div class="pz-end">
        <span v-if="ranged" data-testid="market-range">{{ rangeName }}</span>
        <button type="button" class="pz-filter" :class="{ on: filters }" data-testid="market-filter" @click="showFilter = true">{{ t('jb.filter') }}<template v-if="filters"> {{ filters }}</template>
          <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M4 8h9M19 8h1M4 16h1M11 16h9" /><circle cx="16" cy="8" r="2.4" /><circle cx="8" cy="16" r="2.4" /></svg></button>
      </div>
    </div>
    <nav v-if="!wide" class="pz-chips" data-testid="market-cats">
      <button type="button" :class="{ on: !ask.cat }" @click="ask.cat = ''">{{ t('jb.all') }}</button>
      <button v-for="c in cats" :key="c" type="button" :class="{ on: ask.cat === c }" :data-cat="c" @click="ask.cat = c">{{ catName(c) }}</button>
    </nav>

    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-else-if="market === 'off'" class="card empty" data-testid="market-off">{{ t('xz.off') }}</div>
    <div v-else-if="!list" class="muted">{{ t('loading') }}</div>
    <template v-else>
      <p v-if="market === 'view'" class="pz-note">{{ t('xz.view_only') }}</p>
      <ListingGrid :items="list" :class="{ dim: busy }" list="market" data-testid="market-list" />
      <div v-if="!list.length" class="card empty" data-testid="market-none">{{ narrowed ? t('xz.none_filtered') : t('xz.none') }}</div>
      <button v-if="more" type="button" class="btn block" :disabled="busy" data-testid="market-more" @click="load(false)">{{ t('jb.more') }}</button>
      <template v-else-if="far.length && city">
        <div class="farline" data-testid="market-far">{{ t('pz.far_line', { km: city.radius_km }) }}</div>
        <ListingGrid :items="far" class="farlist" list="market" data-testid="market-far-list" />
        <button v-if="farMore" type="button" class="btn block" :disabled="busy" data-testid="market-far-more" @click="loadFar">{{ t('jb.more') }}</button>
      </template>
      <p v-else-if="ranged && ask.km && list.length" class="end">{{ t('xz.end_near', { km: ask.km }) }} · <button type="button" class="linkish" data-testid="market-city" @click="ask.km = 0">{{ t('jb.see_city') }} ›</button></p>
    </template>
    <CityLinks v-if="market !== 'off'" kind="market" />

    <template v-if="market === 'open'" #act>
      <button type="button" class="pz-fab" data-testid="market-sell" @click="sell">
        <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="2.8" stroke-linecap="round"><path d="M12 5v14M5 12h14" /></svg>{{ t('xz.post') }}</button>
    </template>
    <template #cities><PlazaCities v-if="choosing && cityList" :list="cityList" :chosen="city?.id ?? 0" @pick="pickCity" @close="choosing = false" /></template>
    <template #after>

      <div v-if="showFilter" class="sheet-mask mfilt" @click.self="showFilter = false">
        <form class="sheet" data-testid="market-filter-sheet" @submit.prevent="applyFilter">
          <div class="sheet-head"><b>{{ t('jb.filter') }}</b></div>
          <div class="sheet-body">
            <h4>{{ t('xz.f.price', { cur: cur || '—' }) }}</h4>
            <div class="range"><input v-model="ask.min" type="number" min="0" inputmode="decimal" :placeholder="t('xz.f.min')" data-testid="market-min" />
              <span>—</span><input v-model="ask.max" type="number" min="0" inputmode="decimal" :placeholder="t('xz.f.max')" data-testid="market-max" /></div>
            <h4>{{ t('xz.f.cond') }}</h4>
            <div class="chips"><button v-for="c in CONDS" :key="c" type="button" :class="{ on: ask.condition === c }" :data-cond="c" @click="ask.condition = ask.condition === c ? '' : c">{{ condName(c) }}</button></div>
            <template v-if="ranged"><h4>{{ t('xz.f.km') }}</h4>
              <div class="chips"><button v-for="k in LISTING_KMS" :key="k" type="button" :class="{ on: ask.km === k }" @click="ask.km = k">{{ kmName(k) }}</button></div></template>
            <label class="sw"><span>{{ t('xz.f.deliver') }}</span><input v-model="ask.deliver" type="checkbox" data-testid="market-deliver" /></label>
            <label class="sw"><span>{{ t('xz.f.leaving') }}</span><input v-model="ask.leaving" type="checkbox" data-testid="market-leaving" /></label>
          </div>
          <div class="sheet-foot two">
            <button type="button" class="btn" @click="resetFilter">{{ t('jb.f.reset') }}</button>
            <button class="btn primary" data-testid="market-filter-go">{{ t('xz.f.show') }}</button>
          </div>
        </form>
      </div>
      <MallLocation v-if="showLoc" @close="showLoc = false" />
    </template>
  </PlazaFrame>
</template>

<style scoped>
.dim { opacity: .6; }
.farline { display: flex; align-items: center; gap: 10px; color: #6f5a4b; font-size: 12.5px; font-weight: 600; padding: 4px 2px; }
.farline::before, .farline::after { content: ""; flex: 1; height: 1px; background: #dccbb4; }
.empty { text-align: center; color: var(--muted); padding: 28px 12px; }
.end { text-align: center; color: var(--muted); font-size: 13px; margin: 6px 0 64px; }
.linkish { border: 0; background: none; color: var(--red, #9b1c1c); cursor: pointer; font: inherit; padding: 0; }
.mfilt { z-index: 80; }
.mfilt h4 { margin: 12px 0 6px; font-size: 14px; }
.mfilt h4:first-child { margin-top: 0; }
.range { display: flex; align-items: center; gap: 8px; }
.range input { flex: 1; min-width: 0; font: inherit; font-size: 15px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; }
.chips { display: flex; flex-wrap: wrap; gap: 8px; }
.chips button { border: 1px solid #e3d5c0; background: #fff; color: #5b4636; border-radius: 999px; padding: 5px 14px; font-size: 14px; cursor: pointer; }
.chips button.on { border-color: var(--red, #9b1c1c); color: var(--red, #9b1c1c); background: #fff3ee; }
.sw { display: flex; align-items: center; justify-content: space-between; gap: 10px; padding: 12px 0 0; margin-top: 12px; border-top: 1px solid #f0e6d8; font-size: 15px; }
.sw input { width: 20px; height: 20px; accent-color: var(--red, #9b1c1c); }
.sheet-foot.two { display: grid; grid-template-columns: 1fr 2fr; gap: 10px; }
</style>

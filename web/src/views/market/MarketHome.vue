<script setup lang="ts">
// The second-hand channel (docs/SECONDHAND_JOBS_DESIGN.md §6.1, screen 02),
// one of the plaza's three channels since 2026-12-01 (PlazaFrame: the mall's
// place and the search are in the plaza's bar): nearest / newest / free, a
// filter, the kinds in a row, the listings in two columns, and "发闲置" at
// the corner. No guessing what someone likes.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { customer, loginRoute } from '../../customer'
import { currencySymbol, t } from '../../i18n'
import { LISTING_KMS, LISTING_TABS, catName, condName, listings, marketError, type ListingCard } from '../../market'
import { mall, regionName, shortPlace, start } from '../../mall'
import CityLinks from '../mall/CityLinks.vue'
import MallLocation from '../mall/MallLocation.vue'
import PlazaFrame from '../plaza/PlazaFrame.vue'
import ListingGrid from './ListingGrid.vue'

const router = useRouter()
const CONDS = ['new', 'like_new', 'light', 'worn', 'broken'] as const
const ask = reactive({ cat: '', q: '', tab: 'near', condition: '', min: '', max: '', km: 5 as number, deliver: false, leaving: false })
const typed = ref('')
const list = ref<ListingCard[] | null>(null)
const cats = ref<string[]>([])
const more = ref(false), busy = ref(false), error = ref(''), market = ref('open')
const showLoc = ref(false), showFilter = ref(false)

const spot = computed(() => {
  const l = mall.loc
  return l && l.lat != null && l.lng != null ? { lat: l.lat, lng: l.lng } : null
})
const place = computed(() => mall.loc ? shortPlace(mall.loc.name || regionName(mall.loc.region)) : t('jb.choose_loc'))
const filters = computed(() => (ask.condition ? 1 : 0) + (Number(ask.min) > 0 || Number(ask.max) > 0 ? 1 : 0) + (ask.deliver ? 1 : 0) + (ask.leaving ? 1 : 0))
const narrowed = computed(() => !!(ask.cat || ask.q || filters.value || ask.tab === 'free'))
const cur = computed(() => currencySymbol(list.value?.[0]?.currency ?? ''))
const minor = (s: string) => Number(s) > 0 ? Math.round(Number(s) * 100) : undefined

let seq = 0
async function load(reset = true) {
  const n = ++seq
  busy.value = true; error.value = ''
  try {
    const p = await listings({
      lat: spot.value?.lat, lng: spot.value?.lng, cat: ask.cat, q: ask.q, tab: ask.tab, condition: ask.condition,
      min_price: minor(ask.min), max_price: minor(ask.max), km: spot.value ? ask.km : undefined, deliver: ask.deliver, leaving: ask.leaving,
      offset: reset ? 0 : list.value?.length ?? 0,
    })
    if (n !== seq) return
    list.value = reset ? p.listings : [...(list.value ?? []), ...p.listings]
    more.value = p.more; cats.value = p.cats; market.value = p.market
  } catch (e) { if (n === seq) error.value = marketError(e) }
  if (n === seq) busy.value = false
}
watch(() => [spot.value?.lat, spot.value?.lng, ask.cat, ask.q, ask.tab, ask.km].join('|'), () => void load())

function search() { ask.q = typed.value.trim() }
function resetFilter() { Object.assign(ask, { condition: '', min: '', max: '', deliver: false, leaving: false }) }
function applyFilter() { showFilter.value = false; void load() }
const kmName = (k: number) => k ? `${k} km` : t('jb.city')
function sell() { void router.push(customer.verified ? '/market/new' : loginRoute('/market/new')) }

onMounted(() => { void load(); void start() })
</script>

<template>
  <PlazaFrame channel="market" data-testid="market-home" :where="place" where-id="market-loc"
    v-model="typed" :query="ask.q" :placeholder="t('xz.search_ph')" search-id="market-search" @search="search" @clear="typed = ''; ask.q = ''" @where="showLoc = true">
    <div class="pz-sub">
      <div class="pz-seg" role="tablist">
        <button v-for="s in LISTING_TABS" :key="s" type="button" role="tab" :aria-selected="ask.tab === s" :class="{ on: ask.tab === s }" :data-tab="s" @click="ask.tab = s">{{ t('xz.tab.' + s) }}</button>
      </div>
      <div class="pz-end">
        <span v-if="spot">{{ ask.km ? t('jb.range', { km: ask.km }) : t('jb.city') }}</span>
        <button type="button" class="pz-filter" :class="{ on: filters }" data-testid="market-filter" @click="showFilter = true">{{ t('jb.filter') }}<template v-if="filters"> {{ filters }}</template>
          <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M4 8h9M19 8h1M4 16h1M11 16h9" /><circle cx="16" cy="8" r="2.4" /><circle cx="8" cy="16" r="2.4" /></svg></button>
      </div>
    </div>
    <nav class="pz-chips" data-testid="market-cats">
      <button type="button" :class="{ on: !ask.cat }" @click="ask.cat = ''">{{ t('jb.all') }}</button>
      <button v-for="c in cats" :key="c" type="button" :class="{ on: ask.cat === c }" :data-cat="c" @click="ask.cat = c">{{ catName(c) }}</button>
    </nav>

    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-else-if="market === 'off'" class="card empty" data-testid="market-off">{{ t('xz.off') }}</div>
    <div v-else-if="!list" class="muted">{{ t('loading') }}</div>
    <template v-else>
      <p v-if="market === 'view'" class="pz-note">{{ t('xz.view_only') }}</p>
      <ListingGrid :items="list" :class="{ dim: busy }" data-testid="market-list" />
      <div v-if="!list.length" class="card empty" data-testid="market-none">{{ narrowed ? t('xz.none_filtered') : t('xz.none') }}</div>
      <button v-if="more" type="button" class="btn block" :disabled="busy" data-testid="market-more" @click="load(false)">{{ t('jb.more') }}</button>
      <p v-else-if="spot && ask.km && list.length" class="end">{{ t('xz.end_near', { km: ask.km }) }} · <button type="button" class="linkish" data-testid="market-city" @click="ask.km = 0">{{ t('jb.see_city') }} ›</button></p>
    </template>
    <CityLinks v-if="market !== 'off'" kind="market" />

    <template #after>
      <button v-if="market === 'open'" type="button" class="pz-fab" data-testid="market-sell" @click="sell">
        <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="2.8" stroke-linecap="round"><path d="M12 5v14M5 12h14" /></svg>{{ t('xz.post') }}</button>

      <div v-if="showFilter" class="sheet-mask mfilt" @click.self="showFilter = false">
        <form class="sheet" data-testid="market-filter-sheet" @submit.prevent="applyFilter">
          <div class="sheet-head"><b>{{ t('jb.filter') }}</b></div>
          <div class="sheet-body">
            <h4>{{ t('xz.f.price', { cur: cur || '—' }) }}</h4>
            <div class="range"><input v-model="ask.min" type="number" min="0" inputmode="decimal" :placeholder="t('xz.f.min')" data-testid="market-min" />
              <span>—</span><input v-model="ask.max" type="number" min="0" inputmode="decimal" :placeholder="t('xz.f.max')" data-testid="market-max" /></div>
            <h4>{{ t('xz.f.cond') }}</h4>
            <div class="chips"><button v-for="c in CONDS" :key="c" type="button" :class="{ on: ask.condition === c }" :data-cond="c" @click="ask.condition = ask.condition === c ? '' : c">{{ condName(c) }}</button></div>
            <template v-if="spot"><h4>{{ t('xz.f.km') }}</h4>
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

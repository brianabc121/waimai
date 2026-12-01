<script setup lang="ts">
// The second-hand channel (docs/SECONDHAND_JOBS_DESIGN.md §6.1, screen 02):
// the mall's place, search, the kinds in a row, nearest / newest / free, a
// filter, the listings in two columns, and "发闲置" at the corner. No
// guessing what someone likes.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { customer, loginRoute } from '../../customer'
import { currencySymbol, t } from '../../i18n'
import { LISTING_KMS, LISTING_TABS, catName, condName, listings, marketError, type ListingCard } from '../../market'
import { mall, regionName, shortPlace, start } from '../../mall'
import CityLinks from '../mall/CityLinks.vue'
import MallLocation from '../mall/MallLocation.vue'
import MePage from '../me/MePage.vue'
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
  <MePage :title="t('xz.title')" open back="/plaza" active="plaza">
    <template #right><router-link :to="customer.verified ? '/me/listings' : loginRoute('/me/listings')" class="mine" :title="t('xz.mine')" :aria-label="t('xz.mine')" data-testid="market-mine">
      <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"><path d="M5 8h14l-1.2 11.5H6.2zM9 8V6.5a3 3 0 0 1 6 0V8" /></svg><span class="lbl">{{ t('xz.mine') }}</span></router-link></template>
    <div class="mhead">
      <button type="button" class="where" data-testid="market-loc" @click="showLoc = true">
        <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M12 21.5s7-6.2 7-11.5a7 7 0 1 0-14 0c0 5.3 7 11.5 7 11.5z" /><circle cx="12" cy="10" r="2.6" /></svg>
        <span>{{ t('xz.near') }} · {{ place }}</span><span class="chev">▾</span>
      </button>
      <span v-if="spot" class="muted small">{{ ask.km ? t('jb.range', { km: ask.km }) : t('jb.city') }}</span>
    </div>
    <form class="msearch" role="search" @submit.prevent="search">
      <input v-model="typed" type="search" enterkeyhint="search" :placeholder="t('xz.search_ph')" data-testid="market-search" />
      <button v-if="ask.q" type="button" class="btn link small" @click="typed = ''; ask.q = ''">✕</button>
    </form>
    <div class="mcats" data-testid="market-cats">
      <button type="button" :class="{ on: !ask.cat }" @click="ask.cat = ''">{{ t('jb.all') }}</button>
      <button v-for="c in cats" :key="c" type="button" :class="{ on: ask.cat === c }" :data-cat="c" @click="ask.cat = c">{{ catName(c) }}</button>
    </div>
    <div class="mtabs">
      <button v-for="s in LISTING_TABS" :key="s" type="button" :class="{ on: ask.tab === s }" :data-tab="s" @click="ask.tab = s">{{ t('xz.tab.' + s) }}</button>
      <button type="button" class="filt" :class="{ on: filters }" data-testid="market-filter" @click="showFilter = true">{{ t('jb.filter') }}<template v-if="filters"> {{ filters }}</template> ▿</button>
    </div>

    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-else-if="market === 'off'" class="card empty" data-testid="market-off">{{ t('xz.off') }}</div>
    <div v-else-if="!list" class="muted">{{ t('loading') }}</div>
    <template v-else>
      <p v-if="market === 'view'" class="banner info small">{{ t('xz.view_only') }}</p>
      <ListingGrid :items="list" :class="{ dim: busy }" data-testid="market-list" />
      <div v-if="!list.length" class="card empty" data-testid="market-none">{{ narrowed ? t('xz.none_filtered') : t('xz.none') }}</div>
      <button v-if="more" type="button" class="btn block" :disabled="busy" data-testid="market-more" @click="load(false)">{{ t('jb.more') }}</button>
      <p v-else-if="spot && ask.km && list.length" class="end">{{ t('xz.end_near', { km: ask.km }) }} · <button type="button" class="linkish" data-testid="market-city" @click="ask.km = 0">{{ t('jb.see_city') }} ›</button></p>
    </template>
    <CityLinks v-if="market !== 'off'" kind="market" />

    <button v-if="market === 'open'" type="button" class="fab" data-testid="market-sell" @click="sell">
      <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round"><path d="M4 8.5h3l1.5-2h7l1.5 2h3v10H4z" /><circle cx="12" cy="13.2" r="3.2" /></svg>{{ t('xz.post') }}</button>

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
  </MePage>
</template>

<style scoped>
.mhead { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.where { display: flex; align-items: center; gap: 4px; border: 0; background: none; padding: 0; color: var(--ink); cursor: pointer; font-size: 14px; min-width: 0; }
.where span:first-of-type { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.chev { color: var(--muted); }
.mine { display: flex; align-items: center; justify-content: center; gap: 4px; min-width: 40px; height: 40px; color: #fff; text-decoration: none; }
.mine .lbl { display: none; }
@media (min-width: 768px) { .mine { color: var(--red); } .mine .lbl { display: inline; font-size: 14px; } }
.msearch { display: flex; align-items: center; gap: 6px; background: var(--paper); border: 1px solid #e8dcc8; border-radius: 12px; padding: 0 6px 0 12px; }
.msearch input { flex: 1; min-width: 0; border: 0; background: none; height: 40px; font-size: 15px; outline: none; }
.msearch input::-webkit-search-cancel-button { -webkit-appearance: none; appearance: none; }
.mcats { display: flex; gap: 8px; overflow-x: auto; scrollbar-width: none; padding-bottom: 2px; }
.mcats::-webkit-scrollbar { display: none; }
.mcats button { flex: none; border: 1px solid #e3d5c0; background: var(--paper); color: #5b4636; border-radius: 999px; padding: 5px 14px; font-size: 14px; cursor: pointer; }
.mcats button.on { background: #3b2416; border-color: #3b2416; color: #fff; }
.mtabs { display: flex; align-items: center; gap: 18px; font-size: 15px; }
.mtabs button { border: 0; background: none; padding: 4px 0; color: var(--muted); cursor: pointer; font: inherit; }
.mtabs button.on { color: var(--ink); font-weight: 700; box-shadow: inset 0 -3px 0 var(--red, #9b1c1c); }
.mtabs .filt { margin-inline-start: auto; box-shadow: none !important; }
.mtabs .filt.on { color: var(--red, #9b1c1c); }
.dim { opacity: .6; }
.empty { text-align: center; color: var(--muted); padding: 28px 12px; }
.end { text-align: center; color: var(--muted); font-size: 13px; margin: 6px 0 64px; }
.linkish { border: 0; background: none; color: var(--red, #9b1c1c); cursor: pointer; font: inherit; padding: 0; }
.fab { position: fixed; right: 16px; bottom: calc(76px + env(safe-area-inset-bottom)); z-index: 40; display: flex; align-items: center; gap: 6px; border: 0; border-radius: 999px; padding: 11px 18px; background: var(--red, #9b1c1c); color: #fff; font-size: 15px; font-weight: 700; box-shadow: 0 6px 18px rgba(120, 20, 10, .3); cursor: pointer; }
@media (min-width: 768px) { .fab { right: max(24px, calc(50% - 560px)); bottom: 32px; } }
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

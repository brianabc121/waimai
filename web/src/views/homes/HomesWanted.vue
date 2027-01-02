<script setup lang="ts">
// 求租求购, /homes/wanted (docs/HOMES_DESIGN.md FY41–FY45, 效果图 01's fourth
// tab): what people look for in the city's circle, newest first, then what is
// further. No numbers: a landlord or an agent answers with a home they list
// (WantPage.vue), and the one who looks decides in the chat. The other three
// tabs are the channel's (HomesHome.vue).
import { computed, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { customer, loadCustomer, loginRoute } from '../../customer'
import { t } from '../../i18n'
import { onBack } from '../../kept'
import { mall, regionName, shortPlace, start } from '../../mall'
import { channelCity, type PlazaCity } from '../../plaza'
import { wide } from '../../wide'
import { HOUSE_TABS } from '../../homes'
import { daysAgo, houseWants, moreError, wantBudget, wantReads, wantShape, wantsFresh, type HouseWant } from '../../homesMore'
import MallLocation from '../mall/MallLocation.vue'
import PlazaCities from '../plaza/PlazaCities.vue'
import PlazaFrame from '../plaza/PlazaFrame.vue'

const router = useRouter()
const deal = ref<'' | 'rent' | 'sale'>('')
const list = ref<HouseWant[] | null>(null), more = ref(false), mode = ref('open')
const far = ref<HouseWant[]>([]), farMore = ref(false)
const error = ref(''), busy = ref(false), typed = ref('')
const showLoc = ref(false)
const { list: cityList, city, choosing, init: initCity, pick } = channelCity()
const place = computed(() => city.value?.name ?? (mall.loc ? shortPlace(mall.loc.name || regionName(mall.loc.region)) : t('jb.choose_loc')))

let seq = 0
async function load(reset = true) {
  const n = ++seq, id = city.value?.id ?? 0
  if (!id) { list.value = []; return }
  busy.value = true; error.value = ''
  if (reset) { far.value = []; farMore.value = false }
  try {
    const r = await houseWants(id, deal.value, reset ? 0 : list.value?.length ?? 0)
    if (n !== seq) return
    list.value = reset ? r.wants : [...(list.value ?? []), ...r.wants]
    more.value = r.more; mode.value = r.mode
    if (!r.more) {
      const fr = await houseWants(id, deal.value, 0, true)
      if (n === seq) { far.value = fr.wants; farMore.value = fr.more }
    }
  } catch (e) { if (n === seq) error.value = moreError(e) }
  if (n === seq) busy.value = false
}
async function loadFar() {
  const n = ++seq
  busy.value = true
  try {
    const fr = await houseWants(city.value?.id ?? 0, deal.value, far.value.length, true)
    if (n === seq) { far.value = [...far.value, ...fr.wants]; farMore.value = fr.more }
  } catch (e) { if (n === seq) error.value = moreError(e) }
  if (n === seq) busy.value = false
}
watch(() => city.value?.id, () => { void load() })
watch(deal, () => { void load() })
// kept while one is read (App.vue): answered now, or found and gone from here
onBack(t => {
  if (!list.value) return
  list.value = wantsFresh(list.value, t); far.value = wantsFresh(far.value, t)
}, () => void load(), wantReads.madeSince)
// the search is the homes': it goes to the channel's first tab with the words
// (/homes with no tab opens the last one read: here it is 租房 that is meant)
function toRent() { try { localStorage.setItem('homes-tab', 'rent') } catch { /* not allowed */ } }
function search() { const q = typed.value.trim(); toRent(); void router.push(q ? { path: '/homes', query: { q } } : '/homes') }
function tabTo(d: string) { if (d === 'rent') toRent(); void router.push(d === 'rent' ? '/homes' : '/homes/' + d) }
async function create() {
  const to = '/homes/wanted/new'
  void router.push(customer.verified || (await loadCustomer()) ? to : loginRoute(to))
}
function pickCity(c: PlazaCity) { pick(c) }
onMounted(async () => {
  void start()
  const c = await initCity()
  if (!c) void load()
})
</script>

<template>
  <PlazaFrame channel="homes" data-testid="homes-wanted" :where="place" where-id="homes-loc" :country="city?.country"
    v-model="typed" query="" :placeholder="t('fy.search_ph')" search-id="homes-search" @search="search" @clear="typed = ''"
    @where="cityList ? choosing = true : showLoc = true">
    <template v-if="wide" #sort>
      <div class="pz-seg" role="tablist">
        <button v-for="d in HOUSE_TABS" :key="d" type="button" role="tab" :aria-selected="false" :data-tab="d" data-testid="homes-tab" @click="tabTo(d)">{{ t('fy.tab.' + d) }}</button>
        <button type="button" role="tab" aria-selected="true" class="on" data-tab="want" data-testid="homes-tab">{{ t('fy.tab.want') }}</button>
      </div>
    </template>
    <template v-if="wide" #tools>
      <button v-for="d in ['', 'rent', 'sale']" :key="d" type="button" class="pzk-b tog" :class="{ on: deal === d }" :data-deal="d" data-testid="wants-deal" @click="deal = d as '' | 'rent' | 'sale'">
        {{ d ? t('fy.w.' + d) : t('fy.w.all') }}</button>
    </template>

    <template v-if="!wide">
      <div class="h-tabs" role="tablist">
        <button v-for="d in HOUSE_TABS" :key="d" type="button" role="tab" :aria-selected="false" :data-tab="d" data-testid="homes-tab" @click="tabTo(d)">{{ t('fy.tab.' + d) }}</button>
        <button type="button" role="tab" aria-selected="true" class="on" data-tab="want" data-testid="homes-tab">{{ t('fy.tab.want_short') }}</button>
      </div>
      <div class="w-deals">
        <button v-for="d in ['', 'rent', 'sale']" :key="d" type="button" :class="{ on: deal === d }" :data-deal="d" data-testid="wants-deal" @click="deal = d as '' | 'rent' | 'sale'">
          {{ d ? t('fy.w.' + d) : t('fy.w.all') }}</button>
      </div>
    </template>

    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="mode === 'off'" class="card empty" data-testid="homes-off">{{ t('fy.off') }}</div>
    <div v-else-if="!list" class="muted">{{ error ? '' : t('loading') }}</div>
    <div v-else class="hw" :class="{ pc: wide, dim: busy }">
      <div class="hw-main">
        <p class="pz-note">{{ t('fy.w.no_phone') }}</p>
        <div class="hw-list" data-testid="wants-list">
          <router-link v-for="w in list" :key="w.code" :to="`/homes/wanted/${w.code}`" class="card wc" data-testid="want-card" :data-code="w.code" :data-deal="w.deal">
            <span class="top"><i class="dl" :class="w.deal">{{ t('fy.w.' + w.deal) }}</i><b>{{ wantBudget(w) }}</b></span>
            <span class="pl">📍 {{ t('fy.w.places', { p: w.places.join('、') }) }}</span>
            <span v-if="wantShape(w)" class="sh">{{ wantShape(w) }}</span>
            <span v-if="w.note" class="nt">“{{ w.note }}”</span>
            <span class="ft"><span>{{ w.face.name }} · {{ daysAgo(w.created_at) }}</span>
              <small v-if="!w.agents_ok" class="na">{{ t('fy.w.no_agents') }}</small>
              <small v-if="w.answered?.length" class="done">{{ t('fy.w.answered') }}</small>
              <small v-else-if="!w.mine" class="go">{{ t('fy.w.answer') }} ›</small></span>
          </router-link>
        </div>
        <div v-if="!list.length && !far.length" class="card empty" data-testid="wants-none">
          {{ deal ? t('fy.w.none_deal', { d: t('fy.w.' + deal) }) : t('fy.w.none') }}
          <template v-if="mode === 'open'"><br /><button type="button" class="lnk" @click="create">{{ t('fy.w.new') }} ›</button></template>
        </div>
        <button v-if="more" type="button" class="btn block" :disabled="busy" data-testid="wants-more" @click="load(false)">{{ t('fy.more') }}</button>
        <template v-else-if="far.length && city">
          <div class="farline">{{ t('pz.far_line', { km: city.radius_km }) }}</div>
          <div class="hw-list">
            <router-link v-for="w in far" :key="w.code" :to="`/homes/wanted/${w.code}`" class="card wc" data-testid="want-card" :data-code="w.code" :data-deal="w.deal">
              <span class="top"><i class="dl" :class="w.deal">{{ t('fy.w.' + w.deal) }}</i><b>{{ wantBudget(w) }}</b></span>
              <span class="pl">📍 {{ t('fy.w.places', { p: w.places.join('、') }) }}</span>
              <span class="ft"><span>{{ w.face.name }} · {{ daysAgo(w.created_at) }}</span></span>
            </router-link>
          </div>
          <button v-if="farMore" type="button" class="btn block" :disabled="busy" @click="loadFar">{{ t('fy.more') }}</button>
        </template>
      </div>
      <aside v-if="wide" class="hw-side">
        <router-link :to="customer.verified ? '/me/homes?tab=wants' : loginRoute('/me/homes?tab=wants')" class="card side-mine" data-testid="wants-side-mine"><b>{{ t('fy.w.mine') }}</b><small>{{ t('fy.w.new') }} ›</small></router-link>
        <div class="card side-safe"><h4>🛡 {{ t('fy.safety_h') }}</h4><p>{{ t('fy.safety') }}</p></div>
      </aside>
    </div>

    <template v-if="mode === 'open'" #act>
      <button type="button" class="pz-fab" data-testid="wants-new" data-help="homes-want-new" @click="create">
        <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="2.8" stroke-linecap="round"><path d="M12 5v14M5 12h14" /></svg>{{ t('fy.w.new') }}</button>
    </template>
    <template #cities><PlazaCities v-if="choosing && cityList" :list="cityList" :chosen="city?.id ?? 0" @pick="pickCity" @close="choosing = false" /></template>
    <template #after>
      <MallLocation v-if="showLoc" @close="showLoc = false" />
    </template>
  </PlazaFrame>
</template>

<style scoped>
.empty { text-align: center; color: var(--muted); padding: 28px 12px; line-height: 1.8; }
.lnk { border: 0; background: none; padding: 0; color: var(--red); font: inherit; font-weight: 600; cursor: pointer; min-height: 0; }
.hw { display: grid; gap: 14px; }
.hw.pc { grid-template-columns: minmax(0, 1fr) 320px; align-items: start; gap: 20px; }
.hw.dim .hw-main { opacity: .6; }
.hw-main { display: grid; gap: 12px; min-width: 0; }
.hw-list { display: grid; gap: 12px; }
@media (min-width: 640px) and (max-width: 1023px), (min-width: 1600px) { .hw-list { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
.hw-side { display: grid; gap: 14px; position: sticky; top: 12px; }
.wc { display: grid; gap: 5px; text-decoration: none; color: var(--ink); }
.wc .top { display: flex; align-items: center; gap: 8px; }
.wc .top b { font-size: 17px; color: var(--red); }
.dl { font-style: normal; font-size: 12px; color: #fff; border-radius: 4px; padding: 0 6px; background: #2f7d5a; }
.dl.sale { background: #a5532a; }
.wc .pl, .wc .sh { font-size: 14px; color: #5b4636; }
.wc .nt { font-size: 14px; color: #6b5444; line-height: 1.6; }
.wc .ft { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 10px; font-size: 12.5px; color: var(--muted); }
.wc .ft > span { flex: 1 1 auto; }
.na { border: 1px solid #e3c9a3; border-radius: 4px; padding: 0 5px; color: #8a5a24; }
.done { color: #23784b; }
.go { color: var(--red); font-weight: 600; }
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
.w-deals { display: flex; gap: 8px; padding: 8px 0 0; }
.w-deals button { border: 1px solid #e3d2bb; background: #fff; border-radius: 999px; min-height: 0; padding: 4px 14px; font: inherit; font-size: 13.5px; cursor: pointer; color: #5b4636; }
.w-deals button.on { border-color: var(--red); background: #fbeee9; color: var(--red); font-weight: 600; }
</style>

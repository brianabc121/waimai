<script setup lang="ts">
// A category's list, and the search (docs/YELLOW_PAGES_DESIGN.md HY4–HY8,
// 效果图 02 and 03): where it is (黄页 › 生活服务 › 搬家货运) with the other
// categories of its group to switch to; nearest, most recommended or newest;
// speaks Chinese, open now, comes to you, online, verified, the type. One
// line each (YpItem). A number searched finds the business or organisation it
// is of, never a person's (HY8); nothing found offers "推荐一家" and asking the
// plaza with the words searched. /directory/ph/makati/movers is a city's
// category (HY63); without a city's address, /directory/search?cat=movers.
// On a computer the map beside it follows the list (效果图 02, YpMap).
import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { loadCustomer, loginRoute } from '../../customer'
import { t } from '../../i18n'
import { onBack } from '../../kept'
import { mall, regionName, shortPlace, start } from '../../mall'
import { mapsKey } from '../../maps'
import { channelCity, type PlazaCity } from '../../plaza'
import { wide } from '../../wide'
import { YP_KINDS, YP_SORTS, catName, ypCategories, ypError, ypFresh, ypList, ypListTo, ypReads, type YpCard, type YpCategory, type YpMode } from '../../yp'
import MallLocation from '../mall/MallLocation.vue'
import PlazaCities from '../plaza/PlazaCities.vue'
import PlazaFrame from '../plaza/PlazaFrame.vue'
import PzPick from '../plaza/PzPick.vue'
import YpItem from './YpItem.vue'
import { adMore, adSeenCodes } from '../../tgAd'
import YpMap from './YpMap.vue'

// cat, q, sort: the address's (router.ts); as props they are this list's own, and
// stay when it is kept and another page's address is the one shown
const props = defineProps<{ cc?: string; city?: string; cat?: string; q?: string; sort?: string }>()
const route = useRoute(), router = useRouter()
const ask = reactive({ sort: YP_SORTS.includes(props.sort as never) ? props.sort as string : 'near', q: props.q ?? '', zh: false, open: false, visit: false, online: false, marked: false, kind: '' })
const typed = ref(ask.q)
const list = ref<YpCard[] | null>(null), more = ref(false), busy = ref(false), error = ref(''), mode = ref<YpMode>('open')
const cats = ref<YpCategory[]>([])
const showLoc = ref(false), showFilter = ref(false)
const { list: cityList, city, choosing, init: initCity, pick } = channelCity()
const place = computed(() => city.value?.name ?? (mall.loc ? shortPlace(mall.loc.name || regionName(mall.loc.region)) : t('jb.choose_loc')))
// the map: its key ('' for none), on a computer only; the line it and the list point at
const key = ref(''), hot = ref('')
const mapOn = computed(() => !!key.value && wide.value)
const mapCenter = computed<[number, number] | null>(() => city.value?.center ?? (mall.loc?.lat != null && mall.loc.lng != null ? [mall.loc.lat, mall.loc.lng] : null))
// a pin tapped: its line lit, and brought into view
async function pickPin(code: string) {
  hot.value = code
  await nextTick()
  document.querySelector(`[data-testid="yp-item"][data-code="${code}"]`)?.scrollIntoView({ block: 'nearest', behavior: 'smooth' })
}

const catSlug = computed(() => props.cat ?? '')
// the category asked for, its group, and the group's categories
const found = computed(() => {
  for (const top of cats.value) {
    if (top.slug === catSlug.value) return { top, sub: null as YpCategory | null }
    const sub = top.subs?.find(s => s.slug === catSlug.value)
    if (sub) return { top, sub }
  }
  return null
})
const heading = computed(() => found.value ? catName(found.value.sub ?? found.value.top) : ask.q ? `“${ask.q}”` : t('yp.all'))
const isNumber = computed(() => /^\+?[\d\s\-()]{6,20}$/.test(ask.q))
const filters = computed(() => [ask.zh, ask.open, ask.visit, ask.online, ask.marked, !!ask.kind].filter(Boolean).length)
const to = (slug: string) => ypListTo(city.value, slug, { q: ask.q || undefined, sort: ask.sort !== 'near' ? ask.sort : undefined })

let seq = 0
// where the next page starts: an ad from further down makes a page longer (TG66)
let next = 0
async function load(reset = true) {
  const n = ++seq
  busy.value = true; error.value = ''
  try {
    // ads by 离我近 (docs/LISTING_ADS_DESIGN.md TG63, TG64), the ads of the pages before kept out (TG67)
    const p = await ypList({ plaza: city.value?.id, cat: catSlug.value, sort: ask.sort, q: ask.q, zh: ask.zh, open: ask.open, visit: ask.visit,
      online: ask.online, marked: ask.marked, kind: ask.kind, offset: reset ? 0 : next, ads: ask.sort === 'near', seen: reset ? undefined : adSeenCodes(list.value) })
    if (n !== seq) return
    list.value = reset ? p.entries : adMore(list.value ?? [], p.entries)
    next = p.next ?? list.value.length
    more.value = p.more; mode.value = p.mode
  } catch (e) { if (n === seq) { error.value = ypError(e); list.value = list.value ?? [] } }
  if (n === seq) busy.value = false
}
watch(() => [city.value?.id, mall.loc?.lat, mall.loc?.lng, catSlug.value, ask.sort, ask.q, ask.zh, ask.open, ask.visit, ask.online, ask.marked, ask.kind].join('|'), () => void load())
watch(() => props.q ?? '', v => { if (v !== ask.q) { ask.q = v; typed.value = v } })
// kept while an entry is read (App.vue)
onBack(t => {
  hot.value = ''
  if (!list.value) return
  const own = () => list.value!.filter(e => !e.ad).length, n = own()
  list.value = ypFresh(list.value, t)
  next -= n - own()
}, () => void load(), ypReads.madeSince)
function search() {
  ask.q = typed.value.trim()
  void router.replace({ query: { ...route.query, q: ask.q || undefined } })
}
function resetFilter() { Object.assign(ask, { zh: false, open: false, visit: false, online: false, marked: false, kind: '' }) }
function pickCity(c: PlazaCity) {
  pick(c)
  if (props.cc && c.slug) void router.replace(ypListTo(c, catSlug.value, { q: ask.q || undefined }))
}
// the city the address names, when customers see it
function named(): PlazaCity | null {
  const l = cityList.value
  if (!l || !props.cc || !props.city) return null
  return l.countries.flatMap(c => c.cities).find(x => x.open && x.country.toLowerCase() === props.cc && x.slug === props.city) ?? null
}
watch(() => [props.cc, props.city].join('/'), () => { const c = named(); if (c && c.id !== city.value?.id) pick(c) })
async function create(own = true) {
  const p = own ? '/directory/new' : '/directory/new?add=1'
  void router.push((await loadCustomer()) ? p : loginRoute(p))
}
async function askPlaza() {
  const p = '/plaza/write?ask=' + encodeURIComponent(t('yp.ask_plaza_body', { q: ask.q })) + (city.value ? '&city=' + city.value.id : '')
  void router.push((await loadCustomer()) ? p : loginRoute(p))
}
onMounted(async () => {
  void start()
  void mapsKey().then(k => { key.value = k }).catch(() => null)
  void ypCategories().then(c => { cats.value = c }).catch(() => null)
  const c = await initCity(), at = named()
  if (at && at.id !== c?.id) pick(at)
  else if (!c) void load()
})
</script>

<template>
  <PlazaFrame channel="yp" data-testid="yp-list-page" :where="place" where-id="yp-loc" :country="city?.country"
    v-model="typed" :query="ask.q" :placeholder="found ? t('yp.search_in', { cat: heading }) : t('yp.search_ph')" search-id="yp-search"
    @search="search" @clear="typed = ''; ask.q = ''; search()" @where="cityList ? choosing = true : showLoc = true">
    <template v-if="wide" #sort>
      <div class="pz-seg" role="tablist">
        <button v-for="s in YP_SORTS" :key="s" type="button" role="tab" :aria-selected="ask.sort === s" :class="{ on: ask.sort === s }" :data-sort="s" @click="ask.sort = s">{{ t('yp.sort.' + s) }}</button>
      </div>
    </template>
    <template v-if="wide" #tools>
      <button v-for="k in (['zh', 'open', 'visit', 'online', 'marked'] as const)" :key="k" type="button" class="pzk-b tog" :class="{ on: ask[k] }" :aria-pressed="ask[k]" :data-testid="'yp-f-' + k" @click="ask[k] = !ask[k]">{{ t('yp.f.' + k) }}</button>
      <PzPick :label="ask.kind ? t('yp.kind.' + ask.kind) : t('yp.f.kind')" :on="!!ask.kind" tid="yp-f-kind" :width="220">
        <template #default="{ close }">
          <div class="k-chips">
            <button type="button" :class="{ on: !ask.kind }" @click="ask.kind = ''; close()">{{ t('yp.kind.all') }}</button>
            <button v-for="k in YP_KINDS" :key="k" type="button" :class="{ on: ask.kind === k }" :data-kind="k" @click="ask.kind = k; close()">{{ t('yp.kind.' + k) }}</button>
          </div>
        </template>
      </PzPick>
    </template>
    <template v-if="wide" #info>
      <button v-if="filters" type="button" class="pz-reset" data-testid="yp-reset" @click="resetFilter">{{ t('yp.f.reset') }}</button>
    </template>

    <nav class="yl-crumb" data-testid="yp-crumb">
      <router-link to="/directory">{{ t('yp.crumb') }}</router-link>
      <template v-if="found"><span>›</span><router-link :to="to(found.top.slug)">{{ catName(found.top) }}</router-link></template>
      <template v-if="found?.sub"><span>›</span><b>{{ catName(found.sub) }}</b></template>
      <template v-if="!found && ask.q"><span>›</span><b>{{ heading }}</b></template>
    </nav>
    <nav v-if="found?.top.subs?.length" class="pz-chips yl-subs" data-testid="yp-siblings">
      <router-link v-for="s in found.top.subs" :key="s.slug" :to="to(s.slug)" :class="{ on: s.slug === catSlug }" :data-cat="s.slug">{{ catName(s) }}</router-link>
    </nav>
    <template v-if="!wide">
      <div class="pz-sub">
        <div class="pz-seg" role="tablist">
          <button v-for="s in YP_SORTS" :key="s" type="button" role="tab" :aria-selected="ask.sort === s" :class="{ on: ask.sort === s }" :data-sort="s" @click="ask.sort = s">{{ t('yp.sort.' + s) }}</button>
        </div>
        <div class="pz-end">
          <button type="button" class="pz-filter" :class="{ on: filters }" data-testid="yp-filter" @click="showFilter = true">{{ t('yp.f.title') }}<template v-if="filters"> {{ filters }}</template>
            <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M4 8h9M19 8h1M4 16h1M11 16h9" /><circle cx="16" cy="8" r="2.4" /><circle cx="8" cy="16" r="2.4" /></svg></button>
        </div>
      </div>
      <nav class="pz-chips">
        <button type="button" :class="{ on: ask.zh }" data-testid="yp-f-zh" @click="ask.zh = !ask.zh">{{ t('yp.f.zh') }}</button>
        <button type="button" :class="{ on: ask.open }" data-testid="yp-f-open" @click="ask.open = !ask.open">{{ t('yp.f.open') }}</button>
        <button type="button" :class="{ on: ask.visit }" @click="ask.visit = !ask.visit">{{ t('yp.f.visit') }}</button>
        <button type="button" :class="{ on: ask.marked }" @click="ask.marked = !ask.marked">{{ t('yp.f.marked') }}</button>
      </nav>
    </template>

    <div class="yl-body" :class="{ split: mapOn }">
      <div class="yl-main">
        <div v-if="error" class="banner bad">{{ error }}</div>
        <div v-if="mode === 'off'" class="card empty" data-testid="yp-off">{{ t('yp.off') }}</div>
        <div v-else-if="!list" class="muted">{{ t('loading') }}</div>
        <template v-else>
          <div v-if="ask.q && isNumber" class="card yl-num" data-testid="yp-number">
            <h4>📞 {{ t('yp.phone_hit') }}</h4>
            <small class="muted">{{ t('yp.phone_note') }}</small>
          </div>
          <div class="yl-list" :class="{ dim: busy }" data-testid="yp-list">
            <YpItem v-for="(e, i) in list" :key="e.code" :e="e" :n="mapOn && e.pin ? i + 1 : undefined" :lit="hot === e.code"
              @mouseenter="hot = e.code" @mouseleave="hot = ''" />
          </div>
          <p v-if="ask.q && isNumber" class="yl-tip" data-testid="yp-scam-tip">ⓘ {{ t('yp.scam_tip') }}</p>
          <div v-if="!list.length && !busy" class="card yl-none" data-testid="yp-none">
            <h3>{{ ask.q ? t('yp.none_q', { q: ask.q }) : filters ? t('yp.none_filtered') : t('yp.none') }}</h3>
            <div class="acts">
              <button v-if="mode === 'open'" type="button" class="btn" data-testid="yp-none-add" @click="create(false)">+ {{ t('yp.add') }}</button>
              <button v-if="ask.q" type="button" class="btn" data-testid="yp-ask-plaza" @click="askPlaza">💬 {{ t('yp.ask_plaza') }}</button>
            </div>
            <small v-if="ask.q" class="muted">{{ t('yp.ask_plaza_note') }}</small>
          </div>
          <button v-if="more" type="button" class="btn block" :disabled="busy" data-testid="yp-more" @click="load(false)">{{ t('yp.more') }}</button>
        </template>
      </div>
      <div v-if="mapOn && mode !== 'off'" class="yl-map"><YpMap :maps-key="key" :list="list ?? []" :center="mapCenter" :hot="hot" @pick="pickPin" /></div>
    </div>

    <template v-if="mode === 'open'" #act>
      <button type="button" class="pz-fab" data-testid="yp-new" @click="create(true)">
        <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="2.8" stroke-linecap="round"><path d="M12 5v14M5 12h14" /></svg>{{ t('yp.new') }}</button>
    </template>
    <template #cities><PlazaCities v-if="choosing && cityList" :list="cityList" :chosen="city?.id ?? 0" @pick="pickCity" @close="choosing = false" /></template>
    <template #after>
      <div v-if="showFilter" class="sheet-mask yfilt" @click.self="showFilter = false">
        <form class="sheet" data-testid="yp-filter-sheet" @submit.prevent="showFilter = false">
          <div class="sheet-head"><b>{{ t('yp.f.title') }}</b></div>
          <div class="sheet-body">
            <label v-for="k in (['zh', 'open', 'visit', 'online', 'marked'] as const)" :key="k" class="sw"><span>{{ t('yp.f.' + k) }}</span><input v-model="ask[k]" type="checkbox" /></label>
            <h4>{{ t('yp.f.kind') }}</h4>
            <div class="chips"><button type="button" :class="{ on: !ask.kind }" @click="ask.kind = ''">{{ t('yp.kind.all') }}</button>
              <button v-for="k in YP_KINDS" :key="k" type="button" :class="{ on: ask.kind === k }" @click="ask.kind = k">{{ t('yp.kind.' + k) }}</button></div>
          </div>
          <div class="sheet-foot two">
            <button type="button" class="btn" @click="resetFilter">{{ t('yp.f.reset') }}</button>
            <button class="btn primary">{{ t('yp.f.done') }}</button>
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
.yl-crumb { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; font-size: 14px; color: var(--muted); }
.yl-crumb a { color: #6b5444; text-decoration: none; }
.yl-crumb a:hover { color: var(--red); }
.yl-crumb b { color: var(--ink); font-size: 15px; }
.yl-subs a { flex: none; display: inline-flex; gap: 4px; align-items: baseline; color: #6f5a4b; font-size: 14px; padding: 4px 12px; border-radius: 999px; border: 1px solid #ead9c4; background: #fff; text-decoration: none; white-space: nowrap; }
.yl-subs a small { font-size: 11.5px; color: #b39a86; }
.yl-subs a.on { background: var(--red); border-color: var(--red); color: #fff; font-weight: 600; }
.yl-subs a.on small { color: #ffd9cf; }
.yl-list { display: grid; gap: 8px; }
.yl-body, .yl-main { display: grid; gap: inherit; align-content: start; min-width: 0; }
/* a computer: the list, and the map beside it all the way down (效果图 02) */
.yl-body.split { grid-template-columns: minmax(0, 1fr) minmax(300px, 38%); column-gap: 16px; align-items: start; }
.yl-map { position: sticky; top: 12px; height: calc(100vh - 220px); min-height: 420px; }
.yl-num h4 { margin: 0 0 4px; font-size: 15px; }
.yl-tip { margin: 0; font-size: 13px; color: #31588a; background: #eef4fb; border: 1px solid #cddcf0; border-radius: 10px; padding: 8px 12px; line-height: 1.6; }
.yl-none { display: grid; gap: 10px; justify-items: center; text-align: center; padding: 22px 14px; }
.yl-none h3 { margin: 0; font-size: 16px; }
.yl-none .acts { display: flex; flex-wrap: wrap; justify-content: center; gap: 10px; }
.yfilt { z-index: 80; }
.yfilt h4 { margin: 12px 0 6px; font-size: 14px; }
.chips { display: flex; flex-wrap: wrap; gap: 8px; }
.chips button { border: 1px solid #e3d5c0; background: #fff; color: #5b4636; border-radius: 999px; padding: 5px 14px; font-size: 14px; cursor: pointer; }
.chips button.on { border-color: var(--red); color: var(--red); background: #fff3ee; }
.sw { display: flex; align-items: center; justify-content: space-between; gap: 10px; padding: 10px 0; border-bottom: 1px solid #f0e6d8; font-size: 15px; }
.sw input { width: 20px; height: 20px; accent-color: var(--red); }
.sheet-foot.two { display: grid; grid-template-columns: 1fr 2fr; gap: 10px; }
</style>

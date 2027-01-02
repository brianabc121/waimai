<script setup lang="ts">
// 到店服务 (/services, docs/MALL_LISTS_DESIGN.md §2, §3; docs/BOOKING_DESIGN.md
// §13): the stores that take bookings and the places one walks into, on a
// page of their own. What is picked (the kind of store, the switches, the
// order, the search) is in the address, so that going back from a store
// finds the list as it was, and a link sent to someone opens the same.
import { computed, onActivated, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter, type LocationQueryRaw } from 'vue-router'
import { get } from '../../api'
import { t, locale } from '../../i18n'
import { catName, mall, mallHome, mallName, start, type MallHome } from '../../mall'
import { pageTitle } from '../../seo'
import CustomerTabs from '../me/CustomerTabs.vue'
import { loadProfile } from '../me/me'
import MallLocation from './MallLocation.vue'
import MallTop from './MallTop.vue'
import ServiceCard from './ServiceCard.vue'
import { kindIcon, type MallServiceList } from './serviceList'
import '../parcel/parcelBrief'
import '../service/homeStrings'
import '../signup/signupStrings'

const route = useRoute(), router = useRouter()
// ---- what is asked, as the address says ----
const SWITCHES = ['today', 'home', 'licensed'] as const
const ask = reactive({ industry: '', q: '', sort: '', today: false, home: false, licensed: false })
const mine = () => /^\/services\/?$/.test(route.path)
function read() {
  const of = (k: string) => typeof route.query[k] === 'string' ? route.query[k] as string : ''
  Object.assign(ask, { industry: of('industry'), q: of('q').trim(), sort: of('sort') === 'rating' ? 'rating' : '',
    today: of('today') === '1', home: of('home') === '1', licensed: of('licensed') === '1' })
}
read()
watch(() => route.fullPath, () => { if (mine()) read() })
function params(a: Partial<typeof ask>): Record<string, string> {
  const q: Record<string, string> = {}
  for (const k of ['industry', 'q', 'sort'] as const) if (a[k]) q[k] = a[k]
  for (const k of SWITCHES) if (a[k]) q[k] = '1'
  return q
}
function set(patch: Partial<typeof ask>, top = false) {
  void router.replace({ path: '/services', query: params({ ...ask, ...patch }) as LocationQueryRaw })
  if (top) window.scrollTo({ top: 0 })
}
const search = (q: string) => set({ q }, true)

// ---- where ----
const loc = computed(() => mall.loc)
const byRegion = computed(() => loc.value?.source === 'region')
const showLoc = ref<false | 'list' | 'cities'>(false)
const place = computed(() => {
  const l = loc.value
  if (!l) return mall.locating ? t('ml.locating') : t('ml.choose_loc')
  // a spot without a name goes by the nearest store's city
  const s = list.value?.stores[0]
  return l.name || (s ? [s.district, s.city].filter(Boolean).join(', ') : '') || t('ml.here')
})
watch(() => mall.denied, d => { if (d && !loc.value && mine()) showLoc.value = 'list' })

// ---- the list ----
const home = ref<MallHome | null>(null)
const list = ref<MallServiceList | null>(null), others = ref<MallServiceList | null>(null)
const loading = ref(false), failed = ref(false)
let seq = 0, readAt = 0
async function load() {
  const l = loc.value
  if (!l) { list.value = null; return }
  const where: Record<string, string> = byRegion.value && l.region ? { country: l.region.country_code, city: l.region.city }
    : { lat: String(l.lat), lng: String(l.lng) }
  const of = (a: Partial<typeof ask>) => get<MallServiceList>('/mall/services?' + new URLSearchParams({ ...where, ...params(a) }).toString())
  const n = ++seq
  loading.value = true; failed.value = false
  try {
    const r = await of(ask)
    // nothing of this kind: what else there is, free today when that was asked
    const more = !r.stores.length && ask.industry && !ask.q ? await of({ today: ask.today }) : null
    if (n !== seq) return
    list.value = r; others.value = more; readAt = Date.now()
  } catch { if (n === seq) failed.value = true }
  if (n === seq) loading.value = false
}
// the country too: a city of the same name elsewhere is another place (review 5b80f72 F11a-18)
watch(() => [loc.value?.source, loc.value?.lat, loc.value?.lng, loc.value?.region?.country_code, loc.value?.region?.city,
  ask.industry, ask.q, ask.sort, ask.today, ask.home, ask.licensed, locale.value].join('|'), () => void load())

const kinds = computed(() => list.value?.industries ?? [])
const all = computed(() => kinds.value.reduce((n, k) => n + k.n, 0))
// the kind asked for stays among them though there is none around
const shown = computed(() => !ask.industry || kinds.value.some(k => k.key === ask.industry) ? kinds.value : [...kinds.value, { key: ask.industry, n: 0 }])
const kindName = (k: string) => t('su.t.' + k)
const none = computed(() => {
  if (ask.q) return { title: t('ml.found_none', { q: ask.q }) }
  const later = list.value?.later ?? 0
  if (ask.today && later) {
    return { title: ask.industry ? t('bk.ms.none_today', { kind: kindName(ask.industry) }) : t('bk.ms.none_today_any'), sub: t('bk.ms.later_n', { n: later }), any: true }
  }
  if (ask.today || ask.home || ask.licensed) return { title: t('ml.none_filtered'), clear: true }
  return { title: t(ask.industry ? 'bk.ms.none_kind' : 'bk.ms.none') }
})

const title = () => pageTitle(t('bk.ms.title'))
const back = () => { if (window.history.state?.back) router.back(); else void router.push('/') }
function loadHome() { void mallHome().then(h => { home.value = h }).catch(() => null) }
watch(locale, loadHome)
onMounted(async () => {
  title(); loadHome(); void loadProfile()
  if (loc.value) void load()
  await start()
  if (mall.denied && !loc.value) showLoc.value = 'list'
})
// back from a store: the list as it was; the times again once they are a minute old
onActivated(() => { title(); if (readAt && Date.now() - readAt > 60000) void load() })
</script>

<template>
  <div class="sv-page warm" data-testid="mall-services">
    <MallTop :name="mallName(home)" :place="place" :q="ask.q" :title="t('bk.ms.title')" :placeholder="t('bk.ms.search_ph')"
      @search="search" @loc="showLoc = 'list'" @brand="router.push('/')" @back="back" />
    <div class="mbody">
      <aside class="mside">
        <router-link to="/"><span>🍽️</span>{{ t('bk.ms.goods') }}</router-link>
        <router-link v-for="c in home?.categories ?? []" :key="c.id" :to="{ path: '/', query: { category: c.code } }"><span>{{ c.icon }}</span>{{ catName(c) }}</router-link>
        <hr />
        <b class="on"><span>💆</span>{{ t('bk.ms.title') }}</b>
        <button class="kd" :class="{ on: !ask.industry }" @click="set({ industry: '' }, true)">{{ t('ml.all') }}<u>{{ all }}</u></button>
        <button v-for="k in shown" :key="k.key" class="kd" :class="{ on: ask.industry === k.key }" :data-kind="k.key" @click="set({ industry: k.key }, true)">{{ kindName(k.key) }}<u>{{ k.n }}</u></button>
        <hr />
        <router-link to="/ship"><span>📦</span>{{ t('jy.sh.entry') }}</router-link>
      </aside>

      <main>
        <nav v-if="!ask.q && shown.length" class="inds" data-testid="svc-kinds">
          <button :class="{ on: !ask.industry }" data-industry="" @click="set({ industry: '' }, true)"><i>✨</i><em data-fit>{{ t('ml.all') }}</em></button>
          <button v-for="k in shown" :key="k.key" :class="{ on: ask.industry === k.key }" :data-industry="k.key" @click="set({ industry: k.key }, true)"><i>{{ kindIcon(k.key) }}</i><em data-fit>{{ kindName(k.key) }}</em></button>
        </nav>

        <div v-if="!loc" class="state" data-testid="mall-nowhere">
          <div class="em">📍</div>
          <template v-if="mall.locating"><h2>{{ t('ml.first_title') }}</h2><p>{{ t('ml.first_hint') }}</p></template>
          <template v-else>
            <p>{{ t('ml.denied') }}</p>
            <div class="acts"><button class="btn primary" @click="showLoc = 'list'">{{ t('ml.choose_loc') }}</button><button class="btn" @click="showLoc = 'cities'">{{ t('ml.browse') }}</button></div>
          </template>
        </div>

        <template v-else>
          <div class="head" :class="{ q: ask.q }">
            <h2 v-if="ask.q" class="found" data-testid="svc-found">{{ list ? t('bk.ms.found', { n: list.stores.length }) : '' }}</h2>
            <h2 v-else class="pc">{{ t('bk.ms.title') }} <small v-if="all">{{ t(byRegion ? 'bk.ms.sub_city' : 'bk.ms.sub', { n: all }) }}</small></h2>
            <div class="tools">
              <template v-if="!ask.q">
                <button class="so" :class="{ on: !ask.sort }" data-sort="" @click="set({ sort: '' })">{{ t(byRegion ? 'bk.ms.sort_reviews' : 'bk.ms.sort_near') }}</button>
                <button class="so" :class="{ on: ask.sort === 'rating' }" data-sort="rating" @click="set({ sort: 'rating' })">{{ t('ml.sort_rating') }}</button>
              </template>
              <span class="sws"><button v-for="k in SWITCHES" :key="k" class="swi" :class="{ on: ask[k] }" :aria-pressed="ask[k]" :data-testid="'svc-' + k" @click="set({ [k]: !ask[k] })">{{ t('bk.ms.f_' + k) }}</button></span>
            </div>
          </div>

          <p v-if="failed" class="state small">{{ t('ml.load_failed') }} <button class="btn link" @click="load">{{ t('retry') }}</button></p>
          <div v-else-if="!list" class="grid"><div v-for="i in 3" :key="i" class="skel"></div></div>
          <template v-else>
            <div v-if="list.stores.length" class="grid" :class="{ dim: loading }">
              <ServiceCard v-for="s in list.stores" :key="s.slug" :store="s" :q="ask.q" />
            </div>
            <div v-else class="state" data-testid="mall-services-none">
              <div class="em">{{ ask.industry ? kindIcon(ask.industry) : ask.q ? '🔍' : '💆' }}</div>
              <h2>{{ none.title }}</h2><p v-if="none.sub">{{ none.sub }}</p>
              <div class="acts">
                <button v-if="none.any" class="btn soft" data-testid="svc-any-day" @click="set({ today: false })">{{ t('bk.ms.any_day') }}</button>
                <button v-if="none.clear" class="btn soft" data-testid="svc-clear" @click="set({ today: false, home: false, licensed: false })">{{ t('ml.clear_filters') }}</button>
                <button v-if="!ask.industry && !ask.q && !none.any && !none.clear" class="btn soft" @click="showLoc = 'list'">{{ t('ml.change') }}</button>
              </div>
            </div>
            <template v-if="others?.stores.length">
              <h3 class="oth">{{ t(ask.today ? 'bk.ms.others_today' : 'bk.ms.others') }}</h3>
              <div class="grid" data-testid="svc-others"><ServiceCard v-for="s in others.stores" :key="s.slug" :store="s" /></div>
            </template>
            <router-link v-if="ask.q && list.goods" class="goods" :to="{ path: '/', query: { q: ask.q } }" data-testid="svc-goods">{{ t('bk.ms.goods_found', { n: list.goods, q: ask.q }) }} ›</router-link>
          </template>
        </template>
      </main>
    </div>
    <CustomerTabs active="home" class="mtabs" />
    <MallLocation v-if="showLoc" :start-at="showLoc === 'cities' ? 'cities' : undefined" @close="showLoc = false" />
  </div>
</template>

<style scoped>
.sv-page { min-height: 100vh; padding-bottom: calc(var(--tabbar-h) + env(safe-area-inset-bottom) + 16px); }
.mbody { padding: 0 12px; }
.mside { display: none; }
main { min-width: 0; display: grid; gap: 10px; grid-template-columns: minmax(0, 1fr); align-content: start; padding-top: 10px; }
.inds { display: flex; gap: 2px; margin: 0 -12px; padding: 2px 8px 0; overflow-x: auto; scrollbar-width: none; }
.inds::-webkit-scrollbar { display: none; }
.inds button { flex: none; min-width: 62px; max-width: 92px; border: 0; background: none; padding: 0 4px; display: grid; justify-items: center; gap: 4px; font-size: 12px; color: var(--ink); cursor: pointer; }
.inds i { font-style: normal; width: 44px; height: 44px; border-radius: 14px; background: var(--paper); display: grid; place-items: center; font-size: 23px; line-height: 1; box-shadow: 0 2px 8px rgba(90, 40, 15, .07); }
.inds em { font-style: normal; max-width: 100%; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.inds .on { color: var(--red); font-weight: 700; }
.inds .on i { background: var(--gold-soft); box-shadow: inset 0 0 0 1.5px var(--gold); }
.head { display: flex; align-items: center; gap: 10px 14px; min-width: 0; }
.head h2 { margin: 0; }
.head .pc { display: none; }
.found { flex: 1; min-width: 0; font-size: 14px; font-weight: 400; color: var(--muted); }
/* one line; where a language runs long it goes sideways */
.tools { flex: 1; min-width: 0; display: flex; align-items: center; gap: 14px; margin: 0 -12px; padding: 1px 12px; overflow-x: auto; scrollbar-width: none; white-space: nowrap; }
.head.q .tools { flex: none; max-width: 75%; }
.tools::-webkit-scrollbar { display: none; }
.so { flex: none; border: 0; background: none; padding: 5px 0; font-size: 13.5px; color: var(--muted); cursor: pointer; }
.so.on { color: var(--red); font-weight: 700; }
.sws { display: flex; gap: 6px; margin-inline-start: auto; }
.swi { flex: none; border: 1px solid #e2cfb2; background: #fff; color: var(--ink); border-radius: 999px; padding: 4px 11px; font-size: 12.5px; cursor: pointer; }
.swi.on { background: #fdecea; border-color: var(--red); color: var(--red); font-weight: 600; }
.grid { display: grid; gap: 10px; grid-template-columns: minmax(0, 1fr); align-items: start; }
.grid.dim { opacity: .6; }
.skel { height: 168px; border-radius: 14px; background: var(--paper); border: 1px solid var(--line); }
.state { text-align: center; padding: 34px 12px; display: grid; gap: 8px; justify-items: center; }
.state h2 { font-size: 17px; margin: 0; }
.state .em { font-size: 46px; line-height: 1; }
.state p { color: var(--muted); margin: 0; }
.state .acts { display: flex; gap: 10px; margin-top: 4px; flex-wrap: wrap; justify-content: center; }
.state.small { padding: 16px; display: block; }
.soft { background: #fdecea; border-color: var(--red); color: var(--red); font-weight: 600; }
.oth { font-size: 15px; margin: 4px 2px 0; }
.goods { text-align: center; color: var(--muted); font-size: 13px; padding: 10px 0; }

@media (min-width: 768px) {
  .sv-page { padding-bottom: 32px; }
  .mtabs { display: none; }
  .mbody { max-width: var(--page-max); margin: 0 auto; padding: 20px var(--page-pad) 0; display: grid; grid-template-columns: 212px minmax(0, 1fr); gap: 22px; align-items: start; }
  .mside { display: grid; gap: 1px; background: var(--paper); border: 1px solid var(--line); border-radius: 14px; padding: 10px; position: sticky; top: 16px; max-height: calc(100vh - 32px); overflow-y: auto; }
  .mside > a, .mside > b, .mside > button { border: 0; background: none; border-radius: 10px; padding: 8px 12px; text-align: start; cursor: pointer; display: flex; gap: 10px; align-items: center; font-weight: 600; color: var(--ink); text-decoration: none; font-size: inherit; }
  .mside > a:hover, .mside > button:hover { background: var(--bg); }
  .mside > * > span { font-size: 20px; line-height: 1; }
  .mside > b.on { background: var(--gold-soft); color: var(--red); }
  .mside > .kd { font-weight: 400; font-size: 13.5px; padding: 6px 12px 6px 42px; }
  [dir=rtl] .mside > .kd { padding: 6px 42px 6px 12px; }
  .kd u { margin-inline-start: auto; text-decoration: none; color: var(--muted); font-size: 12px; }
  .mside > .kd.on { color: var(--red); font-weight: 700; }
  .mside hr { border: 0; border-top: 1px solid var(--line); margin: 7px 6px; width: auto; }
  main { padding-top: 0; gap: 14px; }
  .inds { display: none; }
  .head { flex-wrap: wrap; justify-content: space-between; }
  .head .pc { display: flex; align-items: baseline; gap: 12px; font-size: 22px; }
  .pc small { font-size: 13.5px; font-weight: 400; color: var(--muted); }
  .tools, .head.q .tools { flex: none; max-width: 100%; margin: 0; padding: 0; }
  .grid { grid-template-columns: repeat(auto-fill, minmax(min(100%, 380px), 1fr)); gap: 16px; }
}
</style>

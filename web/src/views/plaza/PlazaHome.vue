<script setup lang="ts">
// The plaza (docs/FEED_PLAZA_DESIGN.md §7): a city's posts of stores and
// customers in two columns (three on an iPad, four on a computer). The top
// says the city (tap to change it), the three tabs 推荐 · 最新 · 关注 and a
// search; under it the topics. "发言" writes in this city. A city has its
// own address too, /plaza/<country>/<city> (docs/SEO_DESIGN.md §8.7): it
// opens that city, and changing the city there changes the address.
// Above the posts, the two channels 二手闲置 and 求职招聘 (they moved here from
// the mall's home, brian 2026-12-01).
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { t } from '../../i18n'
import { chooseCity, plaza, plazaCities, plazaError, plazaFeed, plazaPath, PLAZA_TOPICS, topicName, type PlazaCity, type PlazaCityList } from '../../plaza'
import type { FeedPost } from '../../posts'
import FeedDialogs from '../feed/FeedDialogs.vue'
import { fx, note, signedIn } from '../feed/feed'
import CustomerNav from '../me/CustomerNav.vue'
import CustomerTabs from '../me/CustomerTabs.vue'
import { loadProfile } from '../me/me'
import JobsChannel from './JobsChannel.vue'
import MarketChannel from './MarketChannel.vue'
import PlazaCards from './PlazaCards.vue'
import PlazaCities from './PlazaCities.vue'

const props = defineProps<{ cc?: string; city?: string }>()
const router = useRouter(), route = useRoute()
const cities = ref<PlazaCityList | null>(null)
const city = ref<PlazaCity | null>(null)
const choosing = ref(false)
const ask = reactive({ tab: String(route.query.tab || 'rec'), topic: String(route.query.topic || ''), q: '' })
const typed = ref(''), searching = ref(false)
const state = reactive({ posts: [] as FeedPost[], more: false, busy: false, error: '', needLogin: false, paused: false, done: false })

const tabs = ['rec', 'new', 'follow'] as const
const banner = computed(() => {
  const c = city.value
  if (!c) return ''
  if (state.paused || cities.value?.paused) return t('pz.paused')
  if (c.mode === 'stores') return t('pz.stores_only')
  if (c.state === 'readonly') return t('pz.readonly', { city: c.name })
  if (c.state === 'slow') return t('pz.slow', { city: c.name })
  return ''
})

let seq = 0
async function load(reset: boolean) {
  const c = city.value
  if (!c) return
  const n = ++seq
  state.busy = true; state.error = ''
  try {
    const p = await plazaFeed(c.id, { ...ask, offset: reset ? 0 : state.posts.length })
    if (n !== seq) return
    state.posts = reset ? p.posts : [...state.posts, ...p.posts.filter(x => !state.posts.some(y => y.id === x.id))]
    state.more = p.more; state.needLogin = !!p.need_login; state.paused = !!p.paused; state.done = true
    city.value = { ...c, ...p.city }
  } catch (e) { if (n === seq) state.error = plazaError(e) }
  if (n === seq) state.busy = false
}
watch(() => [ask.tab, ask.topic, ask.q].join('|'), () => { window.scrollTo({ top: 0 }); void load(true) })

function pickCity(c: PlazaCity) {
  choosing.value = false
  chooseCity(c.id)
  city.value = c
  if (props.cc && c.slug) void router.replace({ path: plazaPath(c), query: route.query })
  void load(true)
}

// the city the address names, if customers see it
function named(l: PlazaCityList) {
  if (!props.cc || !props.city) return null
  return l.countries.flatMap(c => c.cities).find(x => x.open && x.country.toLowerCase() === props.cc && x.slug === props.city) ?? null
}
watch(() => [props.cc, props.city].join('/'), () => {
  const c = cities.value && named(cities.value)
  if (c && c.id !== city.value?.id) { chooseCity(c.id); city.value = c; void load(true) }
})

onMounted(async () => {
  document.title = t('pz.title')
  void loadProfile()
  try {
    const l = await plazaCities()
    cities.value = l
    const all = l.countries.flatMap(c => c.cities).filter(c => c.open)
    // the city in the address, else the one chosen here before, else
    // where the customer is (§10.3)
    const at = named(l)
    if (at) chooseCity(at.id)
    const c = at ?? all.find(x => x.id === plaza.city) ?? (l.current?.open ? l.current : null)
    if (c) { city.value = c; await load(true) } else choosing.value = true
  } catch (e) { state.error = plazaError(e) }
})

// more as the end comes near
const end = ref<HTMLElement | null>(null)
let watcher: IntersectionObserver | null = null
onMounted(async () => {
  await nextTick()
  if (!('IntersectionObserver' in window) || !end.value) return
  watcher = new IntersectionObserver(es => { if (es.some(e => e.isIntersecting) && state.more && !state.busy) void load(false) }, { rootMargin: '600px' })
  watcher.observe(end.value)
})
onBeforeUnmount(() => watcher?.disconnect())

// someone blocked from a post's sheet goes from the list too
watch(() => fx.blocked, h => { if (h) state.posts = state.posts.filter(p => p.author.handle !== h) })

function search() { ask.q = typed.value.trim() }
function closeSearch() { searching.value = false; typed.value = ''; ask.q = '' }
async function write() {
  const c = city.value
  if (!c) { choosing.value = true; return }
  if (state.paused || cities.value?.paused) { note(t('pz.e_paused')); return }
  if (c.mode === 'stores') { note(t('pz.e_stores_only')); return }
  if (!(await signedIn(router))) return
  void router.push({ path: '/plaza/write', query: { city: String(c.id) } })
}
const login = () => signedIn(router)
</script>

<template>
  <div class="plaza warm" data-testid="plaza" :data-city="city?.id">
    <CustomerNav active="plaza" />
    <header class="ptop">
      <div class="ptop-in">
        <button type="button" class="city" data-testid="plaza-city" @click="choosing = true">
          <b>{{ city?.name ?? t('pz.choose_city') }}</b>
          <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9 6 6 6-6" /></svg>
        </button>
        <nav class="tabs" role="tablist">
          <button v-for="k in tabs" :key="k" type="button" role="tab" :aria-selected="ask.tab === k" :class="{ on: ask.tab === k }" :data-tab="k" @click="ask.tab = k">{{ t('pz.t.' + k) }}</button>
        </nav>
        <button type="button" class="find" :aria-label="t('pz.search')" data-testid="plaza-search-open" @click="searching ? closeSearch() : (searching = true)">
          <svg v-if="!searching" viewBox="0 0 24 24" width="21" height="21" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="10.5" cy="10.5" r="6.5" /><path d="m15.5 15.5 5 5" /></svg>
          <span v-else>✕</span>
        </button>
      </div>
      <form v-if="searching" class="psearch" role="search" @submit.prevent="search">
        <input v-model="typed" type="search" enterkeyhint="search" autofocus :placeholder="t('pz.search_ph')" :aria-label="t('pz.search_ph')" data-testid="plaza-search" />
        <button type="submit" class="go">{{ t('pz.search') }}</button>
      </form>
    </header>
    <nav class="topics">
      <button v-for="k in PLAZA_TOPICS" :key="k" type="button" :class="{ on: ask.topic === k }" :data-topic="k || 'all'" @click="ask.topic = k">{{ topicName(k) }}</button>
    </nav>

    <main class="pbody">
      <div v-if="!ask.q && !ask.topic" class="chans" data-testid="plaza-channels"><MarketChannel :country="city?.country" /><JobsChannel :country="city?.country" /></div>
      <div v-if="banner" class="pnote" data-testid="plaza-banner">{{ banner }}</div>
      <div v-if="state.error" class="banner bad" data-testid="plaza-error">{{ state.error }}</div>
      <div v-if="!city && !choosing && !state.error" class="empty">{{ t('pz.pick_hint') }}
        <button type="button" class="btn primary" @click="choosing = true">{{ t('pz.choose_city') }}</button></div>
      <div v-else-if="state.needLogin" class="empty">{{ t('pz.follow_login') }}
        <button type="button" class="btn primary" @click="login">{{ t('me.login') }}</button></div>
      <p v-else-if="state.done && !state.busy && !state.posts.length" class="empty" data-testid="plaza-empty">
        {{ ask.q ? t('pz.none_q') : ask.tab === 'follow' ? t('pz.none_follow') : t('pz.none') }}</p>
      <PlazaCards :posts="state.posts" />
      <div ref="end" class="end">
        <button v-if="state.more" type="button" class="btn" :disabled="state.busy" data-testid="plaza-more" @click="load(false)">{{ t('fd.more') }}</button>
        <span v-else-if="state.posts.length > 6" class="muted small">{{ t('pz.end') }}</span>
      </div>
    </main>

    <button type="button" class="fab" data-testid="plaza-write" @click="write">
      <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round"><path d="M12 5v14M5 12h14" /></svg>{{ t('pz.write') }}</button>
    <CustomerTabs active="plaza" />
    <PlazaCities v-if="choosing && cities" :list="cities" :chosen="city?.id ?? 0" @pick="pickCity" @close="choosing = false" />
    <FeedDialogs />
  </div>
</template>

<style scoped>
.plaza { min-height: 100vh; padding-bottom: calc(var(--tabbar-h) + 24px); }
.ptop { position: sticky; top: 0; z-index: 20; background: var(--red-bg); color: #fff; }
.ptop-in { display: grid; grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr); align-items: center; height: 52px; padding: 0 8px 0 12px; max-width: 1240px; margin: 0 auto; }
.city { justify-self: start; display: inline-flex; align-items: center; gap: 2px; border: 0; background: none; color: #fff; cursor: pointer; padding: 0; min-width: 0; max-width: 100%; }
.city b { font-size: 18px; font-weight: 700; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tabs { display: flex; gap: 18px; }
.tabs button { border: 0; background: none; color: rgba(255, 255, 255, .78); font-size: 16px; cursor: pointer; padding: 6px 0; position: relative; white-space: nowrap; }
.tabs button.on { color: #fff; font-weight: 700; font-size: 17px; }
.tabs button.on::after { content: ""; position: absolute; left: 50%; bottom: 0; width: 18px; height: 3px; margin-left: -9px; border-radius: 2px; background: var(--gold); }
.find { justify-self: end; border: 0; background: none; color: #fff; width: 40px; height: 40px; cursor: pointer; display: grid; place-items: center; font-size: 16px; }
.psearch { display: flex; gap: 8px; padding: 0 12px 10px; max-width: 1240px; margin: 0 auto; }
.psearch input { flex: 1; min-width: 0; height: 38px; border: 0; border-radius: 10px; padding: 0 12px; font-size: 16px; background: var(--paper); color: var(--ink); outline: none; }
.psearch .go { border: 0; border-radius: 10px; background: var(--gold); color: var(--red-deep); font-weight: 700; padding: 0 16px; cursor: pointer; }
.topics { display: flex; gap: 8px; overflow-x: auto; padding: 10px 12px; scrollbar-width: none; max-width: 1240px; margin: 0 auto; }
.topics::-webkit-scrollbar { display: none; }
.topics button { flex: none; border: 1px solid #ddc9ad; background: var(--paper); color: var(--ink); border-radius: 999px; padding: 5px 14px; font-size: 14px; cursor: pointer; }
.topics button.on { background: #3b1f14; border-color: #3b1f14; color: #fff; }
.pbody { max-width: 1240px; margin: 0 auto; padding: 0 10px; }
.chans { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; margin-bottom: 10px; }
.chans:empty { display: none; }
.pnote { background: var(--gold-soft); color: var(--ink); border-radius: 10px; padding: 9px 12px; font-size: 13px; margin-bottom: 10px; }
.banner { margin-bottom: 10px; }
.empty { display: grid; justify-items: center; gap: 14px; text-align: center; color: var(--muted); padding: 60px 20px; font-size: 14px; margin: 0; }
.end { display: grid; place-items: center; padding: 18px 0 8px; min-height: 20px; }
.fab { position: fixed; inset-inline-end: 16px; bottom: calc(var(--tabbar-h) + 18px + env(safe-area-inset-bottom)); z-index: 24; display: inline-flex; align-items: center; gap: 4px; border: 0; border-radius: 999px; background: var(--red); color: #fff; font-size: 16px; font-weight: 700; padding: 12px 20px; box-shadow: 0 8px 22px rgba(143, 37, 27, .38); cursor: pointer; }
@media (min-width: 768px) {
  .plaza { padding-bottom: 40px; }
  .ptop { position: static; background: none; color: var(--ink); }
  .ptop-in { padding: 18px 20px 4px; height: auto; }
  .city, .find { color: var(--ink); }
  .tabs button { color: var(--muted); }
  .tabs button.on { color: var(--red); }
  .tabs button.on::after { background: var(--red); }
  .psearch { padding: 6px 20px 0; }
  .psearch input { border: 1px solid var(--line); }
  .topics, .pbody { padding-inline: 20px; }
  .chans { grid-template-columns: repeat(2, minmax(0, 340px)); gap: 14px; margin-bottom: 14px; }
  .fab { bottom: 32px; inset-inline-end: max(24px, calc((100vw - 1240px) / 2 + 24px)); }
}
</style>

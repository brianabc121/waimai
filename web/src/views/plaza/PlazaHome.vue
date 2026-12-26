<script setup lang="ts">
// The plaza (docs/FEED_PLAZA_DESIGN.md §7): a city's posts of stores and
// customers in two columns (three on an iPad, four on a computer). The top
// says the city (tap to change it), the tabs 推荐 · 最新 (· 热门) and a
// search; under it the topics. What the accounts one follows wrote is a
// channel of its own, 关注 (FollowingHome, docs/FOLLOW_DESIGN.md GS38). "发言" writes in this city. A city has its
// own address too, /plaza/<country>/<city> (docs/SEO_DESIGN.md §8.7): it
// opens that city, and changing the city there changes the address.
// Since 2026-12-01 the plaza has three channels in one bar (PlazaFrame):
// this is 动态; 二手闲置 and 求职招聘 are /market and /jobs. A city is read
// 100 km around its middle; once that is all, what is farther in its country
// follows under a line (docs/PLAZA_RADIUS_DESIGN.md §6.2, §6.4).
// Hot posts of cities further away are among the city's own, marked "热门";
// those left over follow under a line "外地热门", before what is farther; a
// tab "热门" lists the hottest the city reads (docs/PLAZA_HEAT_DESIGN.md §7).
import { computed, nextTick, onActivated, onBeforeUnmount, onDeactivated, onMounted, reactive, ref, watch } from 'vue'
import { addPage } from '../../im/pageMerge'
import { useRoute, useRouter } from 'vue-router'
import { t } from '../../i18n'
import { chooseCity, plaza, plazaCities, plazaError, plazaFeed, plazaPath, PLAZA_TOPICS, topicName, type PlazaCity, type PlazaCityList } from '../../plaza'
import { over, overList } from '../../plazaOverlay'
import type { FeedPost } from '../../posts'
import FeedDialogs from '../feed/FeedDialogs.vue'
import { fx, gonePost, note, signedIn } from '../feed/feed'
import { loadProfile } from '../me/me'
import { goneOf, keptOf } from './listKeep'
import { customer } from '../../customer'
import { followingStrip, type StripEntry } from '../../follows'
import FollowFresh from './FollowFresh.vue'
import FollowFound from './FollowFound.vue'
import PlazaFrame from './PlazaFrame.vue'
import PlazaCards from './PlazaCards.vue'
import PlazaCities from './PlazaCities.vue'

const props = defineProps<{ cc?: string; city?: string }>()
const router = useRouter(), route = useRoute()
const cities = ref<PlazaCityList | null>(null)
const city = ref<PlazaCity | null>(null)
const choosing = ref(false)
// q: a search sent here from another channel's bar (关注)
const ask = reactive({ tab: String(route.query.tab || 'rec'), topic: String(route.query.topic || ''), q: String(route.query.q || '').trim().slice(0, 40) })
const typed = ref(ask.q)
const state = reactive({ posts: [] as FeedPost[], more: false, busy: false, error: '', paused: false, done: false })
// "更远的动态": past the city's circle, once what is in it is all shown
const far = reactive({ posts: [] as FeedPost[], more: false, busy: false, on: false })

// "热门" when the platform has hot posts read further away and keeps the tab
const hotTab = ref(false)
const tabs = computed(() => hotTab.value ? ['rec', 'new', 'hot'] : ['rec', 'new'])
// the city's list ends with the hot posts from afar that found no place among its own
const headAt = computed(() => state.posts.findIndex(p => p.far_head))
const own = computed(() => headAt.value < 0 ? state.posts : state.posts.slice(0, headAt.value))
const hotFar = computed(() => headAt.value < 0 ? [] : state.posts.slice(headAt.value))
const banner = computed(() => {
  const c = city.value
  if (!c) return ''
  if (state.paused || cities.value?.paused) return t('pz.paused')
  if (c.mode === 'stores') return t('pz.stores_only')
  if (c.state === 'readonly') return t('pz.readonly', { city: c.name })
  if (c.state === 'slow') return t('pz.slow', { city: c.name })
  return ''
})

// given, farGiven: how many the server gave of each list so far, which is
// where its next page starts. The pages were asked for by how many are
// shown: a page of posts all shown already (a page's worth came in at the
// top meanwhile) added none, so the next one was the same page again, and
// with the list's end still in reach it was asked for round after round,
// without a pause (review 21f1e0c F11a+F11b-3). A page that brings nothing
// at all ends the list.
// Posts gone from the lists meanwhile no longer count (listKeep.ts); nearAll
// and farAll are all the server gave of each.
let seq = 0, given = 0, farGiven = 0, nearAll: FeedPost[] = [], farAll: FeedPost[] = []
async function load(reset: boolean) {
  const c = city.value
  if (!c) return
  const n = ++seq
  state.busy = true; state.error = ''
  if (reset) { Object.assign(far, { posts: [], more: false, busy: false, on: false }); farGiven = 0; farAll = [] }
  try {
    const p = await plazaFeed(c.id, { ...ask, offset: reset ? 0 : given })
    if (n !== seq) return
    hotTab.value = !!p.hot_tab
    // the tab was taken away, or a link names it where there is none
    if (ask.tab === 'hot' && !p.hot_tab) { state.busy = false; ask.tab = 'rec'; return }
    // read before the last one was blocked, a page may still have their posts
    const got = keptOf(p.posts, gonePost)
    given = (reset ? 0 : given) + got.length
    nearAll = reset ? got : [...nearAll, ...got]
    state.posts = reset ? got : addPage(state.posts, got, x => x.id)
    state.more = p.more && p.posts.length > 0; state.paused = !!p.paused; state.done = true
    city.value = { ...c, ...p.city }
  } catch (e) { if (n === seq) state.error = plazaError(e) }
  if (n !== seq) return
  state.busy = false
  if (!state.more && !state.error && ask.tab !== 'hot' && !far.on) void loadFar()
  else if (!state.error) void stillNear()
}
async function loadFar() {
  const c = city.value
  if (!c || far.busy) return
  const n = seq
  far.busy = true
  try {
    const p = await plazaFeed(c.id, { ...ask, offset: farGiven, far: true })
    if (n !== seq) return
    const got = keptOf(p.posts, gonePost)
    farGiven += got.length; farAll = [...farAll, ...got]
    far.posts = addPage(far.posts, got.filter(x => !state.posts.some(y => y.id === x.id)), x => x.id)
    far.more = p.more && p.posts.length > 0; far.on = true
    far.busy = false
    void stillNear()
  } catch { /* the city's own list stands */ }
  if (n === seq) far.busy = false
}
const next = () => state.more ? load(false) : far.more ? loadFar() : undefined
// the window over the list goes through it in this order (docs/PLAZA_PC_DESIGN.md §7)
const listed = () => overList('p', [...state.posts, ...far.posts].map(p => p.id), state.more || far.more ? next : undefined)
watch(() => [...state.posts, ...far.posts].map(p => p.id).join(',') + `|${state.more}|${far.more}`, listed)
// under the city's name on a computer: what the city takes in
const cityNote = computed(() => {
  const c = city.value
  if (!c) return ''
  const parts = [t('pz.radius', { km: c.radius_km }), t('pz.stores_n', { n: c.stores })]
  if (c.places && c.places.length > 1) parts.unshift(t('pz.places', { list: c.places.slice(0, 3).join(t('pz.sep')), n: c.places.length }))
  return parts.join(' · ')
})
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
  watcher = new IntersectionObserver(es => { if (es.some(e => e.isIntersecting) && !state.busy && !far.busy) void next() }, { rootMargin: '600px' })
  watcher.observe(end.value)
})
onBeforeUnmount(() => watcher?.disconnect())
// The watcher only speaks when the end comes into reach: a page that still
// leaves it in reach (a tall screen) reads the next one itself (F11a-19).
async function stillNear() {
  await nextTick()
  const el = end.value
  if (!el || !el.isConnected || state.busy || far.busy || !(state.more || far.more)) return
  if (el.getBoundingClientRect().top < window.innerHeight + 600) void next()
}

// kept while one looks at a post (App.vue): back here it is as it was. After
// ten minutes away the first page is read again; what is new is offered on
// top rather than pushing the list down (docs/PLAZA_PC_DESIGN.md §13)
let left = 0, seenAt = ''
const fresh = ref(0)
onDeactivated(() => { left = Date.now() })
onActivated(async () => {
  document.title = t('pz.title')
  listed()
  // come back by a link that asks for a topic or a tab: that one
  const q = route.query
  if (seenAt && route.fullPath !== seenAt) {
    if (typeof q.topic === 'string' && q.topic !== ask.topic) ask.topic = q.topic
    if (typeof q.tab === 'string' && q.tab !== ask.tab) ask.tab = q.tab
    if (typeof q.q === 'string' && q.q.trim() && q.q.trim() !== ask.q) { typed.value = q.q.trim().slice(0, 40); ask.q = typed.value }
  }
  seenAt = route.fullPath
  const c = city.value
  if (!left || Date.now() - left < 10 * 60e3 || !c || state.busy) return
  left = 0
  try {
    const p = await plazaFeed(c.id, { ...ask, offset: 0 })
    fresh.value = p.posts.filter(x => !state.posts.some(y => y.id === x.id)).length
  } catch { /* the list stands */ }
})
// "关注的人有新动态" over the plain 推荐 (docs/FOLLOW_DESIGN.md GS43): asked
// when the page is opened or come back to, by one signed in
const freshFaces = ref<StripEntry[]>([])
// the people and stores the search found: with some, "没有找到相关内容" is not said
const accounts = ref(0)
function askFaces() {
  if (!customer.verified) { freshFaces.value = []; return }
  void followingStrip().then(s => { freshFaces.value = s.dot ? s.accounts : [] }).catch(() => null)
}
onMounted(askFaces)
onActivated(askFaces)
watch(() => customer.verified, askFaces)
function showFresh() { fresh.value = 0; window.scrollTo({ top: 0 }); void load(true) }

// someone blocked from a post's sheet goes from both lists too, and so do a
// post deleted and a store hidden from the window over the list (F11a-8)
watch(() => [fx.blocked, fx.dropped.length, fx.hiddenBrands.length], () => {
  given = Math.max(0, given - goneOf(nearAll, gonePost)); nearAll = nearAll.filter(p => !gonePost(p))
  farGiven = Math.max(0, farGiven - goneOf(farAll, gonePost)); farAll = farAll.filter(p => !gonePost(p))
  state.posts = keptOf(state.posts, gonePost)
  far.posts = keptOf(far.posts, gonePost)
})

function search() { ask.q = typed.value.trim() }
function clearSearch() { typed.value = ''; ask.q = '' }
async function write() {
  const c = city.value
  if (!c) { choosing.value = true; return }
  if (state.paused || cities.value?.paused) { note(t('pz.e_paused')); return }
  if (c.mode === 'stores') { note(t('pz.e_stores_only')); return }
  if (!(await signedIn(router))) return
  void router.push({ path: '/plaza/write', query: { city: String(c.id) } })
}
</script>

<template>
  <PlazaFrame channel="feed" data-testid="plaza" :data-city="city?.id" :where="city?.name ?? t('pz.choose_city')" where-id="plaza-city" :where-note="cityNote" :country="city?.country"
    v-model="typed" :query="ask.q" :placeholder="t('pz.search_ph')" search-id="plaza-search" @search="search" @clear="clearSearch" @where="choosing = true">
    <template #sort>
      <div class="pz-seg" role="tablist">
        <button v-for="k in tabs" :key="k" type="button" role="tab" :aria-selected="ask.tab === k" :class="{ on: ask.tab === k }" :data-tab="k" @click="ask.tab = k">{{ t('pz.t.' + k) }}</button>
      </div>
    </template>
    <template #tools>
      <nav class="pz-chips">
        <button v-for="k in PLAZA_TOPICS" :key="k" type="button" :class="{ on: ask.topic === k }" :data-topic="k || 'all'" @click="ask.topic = k">{{ topicName(k) }}</button>
      </nav>
    </template>
    <button v-if="fresh" type="button" class="fresh" data-testid="plaza-fresh" @click="showFresh">{{ t('pz.fresh', { n: fresh }) }}</button>

    <div v-if="banner" class="pz-note" data-testid="plaza-banner">
      <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="9" /><path d="M12 11v5M12 8h.01" /></svg>{{ banner }}</div>
    <div v-if="state.error" class="banner bad" data-testid="plaza-error">{{ state.error }}</div>
    <!-- the people and the stores a search finds, over the posts it finds (GS47) -->
    <FollowFound v-if="ask.q && city" :q="ask.q" @found="accounts = $event" />
    <div v-if="!city && !choosing && !state.error" class="pz-empty">{{ t('pz.pick_hint') }}
      <div class="acts"><button type="button" class="btn primary" @click="choosing = true">{{ t('pz.choose_city') }}</button></div></div>
    <div v-else-if="state.done && !state.busy && !state.posts.length && !(ask.q && accounts)" class="pz-empty" data-testid="plaza-empty">
      <template v-if="ask.q || ask.tab === 'hot'"><p class="quiet">{{ ask.q ? t('pz.none_q') : t('pz.none_hot') }}</p></template>
      <template v-else>
        <svg class="ill" viewBox="0 0 120 104" width="120" height="104" aria-hidden="true"><ellipse cx="60" cy="94" rx="46" ry="7" fill="#efdcc0" /><path d="M18 52h84c0 22-18.8 36-42 36S18 74 18 52z" fill="#a02c20" /><path d="M18 52h84" stroke="#f4cf73" stroke-width="4" stroke-linecap="round" /><path d="M30 62c8 10 18 14 30 14s22-4 30-14" fill="none" stroke="#f4cf73" stroke-opacity=".55" stroke-width="2" /><path d="M44 40c-4-6 4-10 0-17M60 38c-4-6 4-10 0-17M76 40c-4-6 4-10 0-17" fill="none" stroke="#d9b98a" stroke-width="3" stroke-linecap="round" /></svg>
        <h3>{{ t('pz.empty_t') }}</h3>
        <p>{{ t('pz.empty_s') }}</p>
        <div class="acts"><router-link to="/" class="btn primary">{{ t('pz.go_mall') }}</router-link><button type="button" class="btn" @click="choosing = true">{{ t('pz.cities') }}</button></div>
      </template>
    </div>
    <FollowFresh v-if="ask.tab === 'rec' && !ask.topic && !ask.q && own.length" :accounts="freshFaces" />
    <PlazaCards :posts="own" />
    <template v-if="hotFar.length">
      <div class="farline hot" data-testid="plaza-far-hot">{{ t('pz.far_hot') }}</div>
      <PlazaCards :posts="hotFar" data-testid="plaza-far-hot-cards" />
    </template>
    <template v-if="far.on && far.posts.length && city">
      <div class="farline" data-testid="plaza-far">{{ t('pz.far_line', { km: city.radius_km }) }}</div>
      <PlazaCards :posts="far.posts" far data-testid="plaza-far-cards" />
    </template>
    <div ref="end" class="end">
      <button v-if="state.more || far.more" type="button" class="btn" :disabled="state.busy || far.busy" data-testid="plaza-more" @click="next()">{{ t('fd.more') }}</button>
      <span v-else-if="state.posts.length + far.posts.length > 6" class="muted small">{{ t('pz.end') }}</span>
    </div>

    <template #act>
      <button type="button" class="pz-fab" data-testid="plaza-write" @click="write">
        <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M4 20h4L19 9l-4-4L4 16z" /><path d="m13.5 6.5 4 4" /></svg>{{ t('pz.write') }}</button>
    </template>
    <template #after>
      <PlazaCities v-if="choosing && cities" :list="cities" :chosen="city?.id ?? 0" @pick="pickCity" @close="choosing = false" />
      <FeedDialogs v-if="!over.open" />
    </template>
  </PlazaFrame>
</template>

<style scoped>
.farline { display: flex; align-items: center; gap: 10px; color: #6f5a4b; font-size: 12.5px; font-weight: 600; padding: 4px 2px; }
.farline::before, .farline::after { content: ""; flex: 1; height: 1px; background: #dccbb4; }
.farline.hot { color: #b3401f; }
.end { display: grid; place-items: center; padding: 18px 0 8px; min-height: 20px; }
.quiet { padding: 34px 0; }
.fresh { justify-self: center; border: 0; border-radius: 999px; background: var(--red); color: #fff; font-size: 13px; font-weight: 600; padding: 6px 16px; cursor: pointer; box-shadow: 0 3px 10px rgba(143, 37, 27, .25); }
.ill { margin-bottom: 2px; }
</style>

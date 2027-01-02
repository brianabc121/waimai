<script setup lang="ts">
// 新闻频道 (docs/NEWS_DESIGN.md §5.2, 效果图 01): one of the plaza's channels.
// The sections in a row (推荐 first); under 推荐 the top story, the briefs
// of the last day and then the list, pinned first and then by weight, place
// and freshness. The city is the plaza's: choosing one here chooses it there
// too. A title read before turns grey (on this phone only). The topics
// running slide across under the briefs; a link opens its original.
// On a computer (docs/PLAZA_PC_DESIGN.md §8, 效果图 04), as Google News: the
// sections in the row on top, the top story with its picture on the left
// and its words on the right, the topics three to a row, the list; the
// briefs and Google's button in a column on the right that stays in view.
import { computed, defineAsyncComponent, nextTick, onActivated, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { addPage } from '../../im/pageMerge'
import { useRoute, useRouter } from 'vue-router'
import { intlTag, t } from '../../i18n'
import { chooseCity, plaza, plazaCities, type PlazaCity, type PlazaCityList } from '../../plaza'
import { newsAgo, newsError, newsHome, newsPath, newsTime, seenNews, type NewsCard, type NewsHome } from '../../news'
import PlazaFrame from '../plaza/PlazaFrame.vue'
import PlazaCities from '../plaza/PlazaCities.vue'
import { wide } from '../../wide'
import NewsGoogle from './NewsGoogle.vue'
import NewsRow from './NewsRow.vue'
// 今日汇率 (docs/EXCHANGE_RATE_DESIGN.md HL44), loaded apart so its texts stay out of the news' bundle
const RateStrip = defineAsyncComponent(() => import('../rates/RateStrip.vue'))

const router = useRouter(), route = useRoute()
const ask = reactive({ section: String(route.query.s || ''), kind: '', q: '' })
const typed = ref('')
const home = ref<NewsHome | null>(null)
const state = reactive({ items: [] as NewsCard[], more: false, busy: false, error: '', done: false })
const cities = ref<PlazaCityList | null>(null)
const choosing = ref(false)
const seen = ref(seenNews())

const regions = (() => { try { return new Intl.DisplayNames([intlTag()], { type: 'region' }) } catch { return null } })()
const countryName = (cc?: string) => { if (!cc) return ''; try { return regions?.of(cc) ?? cc } catch { return cc } }
// by the name of the city chosen, as on the other channels (docs/PLAZA_RADIUS_DESIGN.md §14.4)
const where = computed(() => (home.value?.city && plaza.spot?.id === home.value.plaza_id && plaza.spot.name) || home.value?.city || countryName(home.value?.country) || t('pz.choose_city'))
const rec = computed(() => !ask.section && !ask.kind && !ask.q)

// given: how many the server gave so far, which is where the next page
// starts (not how many are shown: a page of stories all shown already was
// asked for again and again, review 21f1e0c F11a+F11b-3); a page that
// brings nothing ends the list
let seq = 0, given = 0
async function load(reset: boolean) {
  const n = ++seq
  state.busy = true; state.error = ''
  try {
    const h = await newsHome({ ...ask, offset: reset ? 0 : given })
    if (n !== seq) return
    given = (reset ? 0 : given) + h.items.length
    const more = h.more && h.items.length > 0
    if (reset) home.value = h
    else if (home.value) home.value.more = more
    state.items = reset ? h.items : addPage(state.items, h.items, x => x.id)
    state.more = more; state.done = true
  } catch (e) { if (n === seq) state.error = newsError(e) }
  if (n !== seq) return
  state.busy = false
  if (!state.error) void stillNear()
}
watch(() => [ask.section, ask.kind, ask.q].join('|'), () => {
  window.scrollTo({ top: 0 })
  void router.replace({ query: { ...route.query, s: ask.section || undefined } })
  void load(true)
})

function pickCity(c: PlazaCity) {
  choosing.value = false
  chooseCity(c)
  void load(true)
}
async function openCities() {
  if (!cities.value) {
    try { cities.value = await plazaCities() } catch (e) { state.error = newsError(e); return }
  }
  choosing.value = true
}

onMounted(() => {
  document.title = t('nw.title')
  void load(true)
})
// the plaza's city chosen on another channel
watch(() => plaza.city, () => void load(true))
// kept while a story is read (App.vue, docs/PLAZA_PC_DESIGN.md §13): back
// here, what was just read turns grey; a link to another section opens it
let seenAt = ''
onActivated(() => {
  document.title = t('nw.title')
  seen.value = seenNews()
  const s = String(route.query.s || '')
  if (seenAt && route.fullPath !== seenAt && s !== ask.section) { ask.section = s; ask.kind = '' }
  seenAt = route.fullPath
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
// The watcher only speaks when the end comes into reach: a page that still
// leaves it in reach (a tall screen) reads the next one itself (F11a-19).
async function stillNear() {
  await nextTick()
  const el = end.value
  if (!el || !el.isConnected || state.busy || !state.more) return
  if (el.getBoundingClientRect().top < window.innerHeight + 600) void load(false)
}

function search() { ask.q = typed.value.trim() }
function clearSearch() { typed.value = ''; ask.q = '' }
function briefs() { ask.section = ''; ask.kind = 'brief' }
const title = (c: NewsCard) => c.title + (c.unconfirmed ? t('nw.unconfirmed') : '')
const place = (c: NewsCard) => c.city || (c.scope === 'country' ? countryName(c.country) : '')
const country = computed(() => (home.value?.country || '').toLowerCase())
</script>

<template>
  <PlazaFrame channel="news" data-testid="news-home" :where="where" where-id="news-city" :country="home?.country"
    v-model="typed" :query="ask.q" :placeholder="t('nw.search_ph')" search-id="news-search" @search="search" @clear="clearSearch" @where="openCities">
    <template v-if="wide" #tools>
      <nav class="pz-chips nw-secs" data-testid="news-sections">
        <button type="button" :class="{ on: !ask.section && !ask.kind }" data-sec="rec" @click="ask.section = ''; ask.kind = ''">{{ t('nw.rec') }}</button>
        <button v-for="s in home?.sections ?? []" :key="s.code" type="button" :class="{ on: ask.section === s.code, alert: s.alert }" :data-sec="s.code"
          @click="ask.section = s.code; ask.kind = ''">{{ s.name }}</button>
        <button v-if="ask.kind === 'brief'" type="button" class="on" data-sec="brief">{{ t('nw.flash') }}</button>
      </nav>
    </template>
    <nav v-if="!wide" class="pz-chips nw-secs" data-testid="news-sections">
      <button type="button" :class="{ on: !ask.section && !ask.kind }" data-sec="rec" @click="ask.section = ''; ask.kind = ''">{{ t('nw.rec') }}</button>
      <button v-for="s in home?.sections ?? []" :key="s.code" type="button" :class="{ on: ask.section === s.code, alert: s.alert }" :data-sec="s.code"
        @click="ask.section = s.code; ask.kind = ''">{{ s.name }}</button>
      <button v-if="ask.kind === 'brief'" type="button" class="on" data-sec="brief">{{ t('nw.flash') }}</button>
    </nav>

    <div v-if="state.error" class="banner bad" data-testid="news-error">{{ state.error }}</div>
    <div v-if="home && !home.on" class="pz-empty" data-testid="news-off"><h3>{{ t('nw.off') }}</h3>
      <div class="acts"><button type="button" class="btn" @click="openCities">{{ t('pz.cities') }}</button></div></div>

    <div v-else-if="home" class="nw-two" :class="{ on: wide }">
     <div class="nw-main">
      <!-- 今日汇率 (docs/EXCHANGE_RATE_DESIGN.md HL44) -->
      <RateStrip v-if="rec && !wide" class="nw-rates" />
      <!-- 头条 -->
      <router-link v-if="rec && home.top" :to="newsPath(home.top.id)" class="card nw-top" data-testid="news-top" :class="{ seen: seen.has(home.top.id) }">
        <img v-if="home.top.cover" :src="home.top.cover" alt="" width="1200" height="675" />
        <span class="nw-top-in">
          <i class="tag">{{ t('nw.top') }}</i>
          <b>{{ title(home.top) }}</b>
          <small v-if="home.top.dek">{{ home.top.dek }}</small>
          <small class="meta">{{ [home.top.section, place(home.top), newsAgo(home.top.at)].filter(Boolean).join(' · ') }}</small>
        </span>
      </router-link>
      <!-- 快讯 -->
      <section v-if="rec && home.flash.length && !wide" class="card nw-flash" data-testid="news-flash">
        <header><b>{{ t('nw.flash') }}</b><button type="button" class="link" @click="briefs">{{ t('nw.flash_more') }} ›</button></header>
        <router-link v-for="c in home.flash" :key="c.id" :to="newsPath(c.id)" :class="{ seen: seen.has(c.id) }" data-testid="news-brief">
          <time>{{ newsTime(c.at).split(' ').pop() }}</time><span><i v-if="c.alert" class="al">{{ t('nw.alert') }}</i>{{ title(c) }}</span></router-link>
      </section>

      <!-- 专题 -->
      <section v-if="rec && home.topics?.length" class="nw-topics" data-testid="news-topics">
        <header><b>{{ t('nw.topics') }}</b></header>
        <div class="row-scroll">
          <router-link v-for="tp in home.topics" :key="tp.slug" :to="`/news/topic/${tp.slug}`" class="card" data-testid="news-topic" :data-slug="tp.slug">
            <img v-small="240" v-if="tp.pic" :src="tp.pic" alt="" loading="lazy" width="240" height="135" /><span v-else class="ph"></span>
            <b>{{ tp.name }}</b><small>{{ t('nw.topic_n', { n: tp.articles }) }}</small>
          </router-link>
        </div>
      </section>

      <div v-if="state.done && !state.busy && !state.items.length && !(rec && (home.top || home.flash.length))" class="pz-empty" data-testid="news-empty">
        <p>{{ ask.q ? t('nw.none_q') : t('nw.none') }}</p></div>
      <ul class="card nw-list">
        <NewsRow v-for="c in state.items" :key="c.id" :c="c" :seen="seen.has(c.id)" @opened="id => seen.add(id)" />
      </ul>
      <p v-if="rec && country && state.items.length" class="nw-more-lists">
        <router-link :to="`/news/${country}`" data-testid="news-country-list">{{ t('nw.all_news') }} ›</router-link></p>
     </div>
      <aside v-if="wide" class="nw-side">
        <RateStrip v-if="rec" card />
        <section v-if="rec && home.flash.length" class="card nw-flash" data-testid="news-flash">
          <header><b>{{ t('nw.flash') }}</b><button type="button" class="link" @click="briefs">{{ t('nw.flash_more') }} ›</button></header>
          <router-link v-for="c in home.flash" :key="c.id" :to="newsPath(c.id)" :class="{ seen: seen.has(c.id) }" data-testid="news-brief">
            <time>{{ newsTime(c.at).split(' ').pop() }}</time><span><i v-if="c.alert" class="al">{{ t('nw.alert') }}</i>{{ title(c) }}</span></router-link>
        </section>
        <NewsGoogle class="nw-g" />
      </aside>
    </div>
    <div ref="end" class="end">
      <button v-if="state.more" type="button" class="btn" :disabled="state.busy" data-testid="news-more" @click="load(false)">{{ t('fd.more') }}</button>
      <span v-else-if="state.items.length > 8" class="muted small">{{ t('nw.end') }}</span>
    </div>
    <template #cities><PlazaCities v-if="choosing && cities" :list="cities" :chosen="home?.plaza_id ?? plaza.city" @pick="pickCity" @close="choosing = false" /></template>
  </PlazaFrame>
</template>

<style scoped>
.end { display: grid; place-items: center; padding: 18px 0 8px; min-height: 20px; }
.nw-secs button.alert::before { content: ""; display: inline-block; width: 6px; height: 6px; border-radius: 50%; background: #e0a100; margin-inline-end: 4px; vertical-align: 2px; }
.nw-top { display: block; padding: 0; overflow: hidden; color: var(--ink); text-decoration: none; }
.nw-top img { display: block; width: 100%; height: auto; aspect-ratio: 16 / 9; object-fit: cover; background: #efe3d0; }
.nw-top-in { display: grid; gap: 4px; padding: 10px 14px 12px; }
.nw-top-in b { font-size: 18px; line-height: 1.4; }
.nw-top-in small { color: var(--muted); font-size: 13px; line-height: 1.5; }
.nw-top .tag { font-style: normal; width: fit-content; font-size: 11px; font-weight: 700; color: #fff; background: var(--red); border-radius: 4px; padding: 1px 6px; }
.nw-flash { display: grid; gap: 2px; padding: 10px 14px; }
.nw-flash header { display: flex; align-items: center; justify-content: space-between; margin-bottom: 4px; }
.nw-flash header b { color: var(--red); font-size: 15px; }
.nw-flash header .link { border: 0; background: none; color: var(--muted); font-size: 13px; cursor: pointer; padding: 0; }
.nw-flash a { display: flex; gap: 10px; color: var(--ink); text-decoration: none; font-size: 14px; line-height: 1.5; padding: 5px 0; border-top: 1px dashed var(--line); }
.nw-flash a:first-of-type { border-top: 0; }
.nw-flash time { flex: none; color: var(--red); font-variant-numeric: tabular-nums; font-size: 13px; padding-top: 1px; }
.nw-list { list-style: none; margin: 0; padding: 0 14px; }
.nw-list:empty { display: none; }
.nw-list li + li { border-top: 1px solid var(--line); }
.seen b, .seen span, a.seen b { color: #9b8b7d; }
.al { font-style: normal; font-size: 11px; font-weight: 700; border-radius: 4px; padding: 0 5px; margin-inline-end: 5px; vertical-align: 2px; background: #fbe7a6; color: #7a5200; }
.nw-topics header { display: flex; align-items: center; justify-content: space-between; margin: 2px 2px 8px; }
.nw-topics header b { font-size: 15px; color: var(--ink); }
.nw-topics .row-scroll { display: flex; gap: 10px; overflow-x: auto; scroll-snap-type: x mandatory; padding-bottom: 4px; scrollbar-width: none; }
.nw-topics .row-scroll::-webkit-scrollbar { display: none; }
.nw-topics a { flex: none; width: 200px; padding: 0; overflow: hidden; display: grid; gap: 2px; color: var(--ink); text-decoration: none; scroll-snap-align: start; padding-bottom: 8px; }
.nw-topics img, .nw-topics .ph { display: block; width: 100%; aspect-ratio: 16 / 9; height: auto; object-fit: cover; background: linear-gradient(135deg, #b8322a, #7d1d14); }
.nw-topics b { font-size: 14px; line-height: 1.4; padding: 4px 10px 0; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.nw-topics small { font-size: 12px; color: var(--muted); padding: 0 10px; }
.nw-more-lists { text-align: center; margin: 4px 0 0; font-size: 13px; }
.nw-more-lists a { color: var(--red); }
/* a phone, an iPad: one column; a computer: the main column and one of 300 on the right */
.nw-two, .nw-main { display: contents; }
.nw-two.on { display: grid; grid-template-columns: minmax(0, 1fr) 300px; gap: 20px; align-items: start; }
.on .nw-main { display: grid; grid-template-columns: minmax(0, 1fr); gap: 14px; align-content: start; min-width: 0; }
.nw-rates { margin: 0 0 10px; }
.nw-side { position: sticky; top: 16px; display: grid; gap: 14px; align-content: start; min-width: 0; }
.nw-side .nw-g { justify-self: stretch; width: auto; border-radius: 14px; }
.on .nw-top { display: grid; grid-template-columns: minmax(0, 340px) minmax(0, 1fr); gap: 18px; padding: 16px; align-items: start; }
.on .nw-top img { border-radius: 10px; }
.on .nw-top-in { padding: 0; gap: 8px; }
.on .nw-top-in b { font-size: 22px; line-height: 1.35; }
.on .nw-top-in small { font-size: 14px; }
.on .nw-top-in small.meta { font-size: 12.5px; }
.on .nw-topics .row-scroll { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); overflow: visible; }
.on .nw-topics a { width: auto; }
.on .nw-list { padding: 0 18px; }
@media (max-width: 1279px) {
  .nw-two.on { grid-template-columns: minmax(0, 1fr) 250px; gap: 16px; }
  .on .nw-top { grid-template-columns: minmax(0, 1fr); }
}
/* an iPad held upright: the top story's picture on the left too, not 780 wide */
@media (min-width: 768px) and (max-width: 1023px) {
  .nw-top { display: grid; grid-template-columns: minmax(0, 320px) minmax(0, 1fr); gap: 16px; padding: 14px; align-items: start; }
  .nw-top img { border-radius: 10px; }
  .nw-top-in { padding: 0; gap: 6px; }
  .nw-top-in b { font-size: 20px; line-height: 1.35; }
}
</style>

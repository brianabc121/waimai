<script setup lang="ts">
// A customer's page (docs/FEED_PLAZA_DESIGN.md §9.1, 效果图 05): picture,
// name, city (if they show it), posts and likes, their posts as a grid, and
// "吃过的店" if they turned it on. A page kept to oneself shows the picture
// and the name only. "…" reports the page or blocks them; one's own page
// leads to the profile and the privacy settings.
// On a computer the picture, name and numbers are a card on the left, and
// the posts the plaza's cards in four columns on the right, which open over
// the page (docs/PLAZA_PC_DESIGN.md §11, 效果图 09).
import { computed, onActivated, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { t } from '../../i18n'
import { blockPerson, coverOf, personPage, plazaError, type PersonPage as Page } from '../../plaza'
import { over, overList, overTo } from '../../plazaOverlay'
import { wide } from '../../wide'
import PlazaCards from './PlazaCards.vue'
import { avatarOf } from '../../posts'
import { vPostSeen } from '../../postStats'
import { storePath } from '../../site'
import FeedDialogs from '../feed/FeedDialogs.vue'
import { fx, gonePost, note, reportIt, signedIn } from '../feed/feed'
import CustomerNav from '../me/CustomerNav.vue'
import CustomerTabs from '../me/CustomerTabs.vue'
import { personListings, type ListingCard } from '../../market'
import { mall } from '../../mall'
import ListingGrid from '../market/ListingGrid.vue'

const props = defineProps<{ handle: string }>()
const router = useRouter()
const page = ref<Page | null>(null)
const error = ref(''), busy = ref(false), menu = ref(false)
const route = useRoute()
const tab = ref<'posts' | 'stores' | 'selling'>(route.query.tab === 'selling' ? 'selling' : 'posts')
// what they sell in the second-hand channel (docs/SECONDHAND_JOBS_DESIGN.md §13)
const sells = ref<ListingCard[] | null>(null)
async function loadSells() {
  if (sells.value) return
  try { sells.value = (await personListings(props.handle, mall.loc?.lat ?? undefined, mall.loc?.lng ?? undefined)).listings } catch { sells.value = [] }
}
watch(() => [tab.value, page.value?.selling ?? 0, page.value?.hidden] as const, ([tb, n, hid]) => { if (n && (tb === 'selling' || hid)) void loadSells() })

// Each load knows which person and which turn it was for: an answer for
// another page, or an older one, is dropped. "更多" that fails keeps the page
// and says so in a note; the error bar is only for the page itself (F11a-16).
let seq = 0
async function load(more = false) {
  const n = ++seq, who = props.handle
  busy.value = true
  if (!more) error.value = ''
  try {
    const p = await personPage(who, more && page.value ? page.value.grid.length : 0)
    if (n !== seq || who !== props.handle) return
    page.value = more && page.value ? { ...p, grid: [...page.value.grid, ...p.grid] } : p
    document.title = p.name
  } catch (e) {
    if (n !== seq) return
    if (more && page.value) note(plazaError(e))
    else error.value = plazaError(e)
  } finally { if (n === seq) busy.value = false }
}
onMounted(() => load())
watch(() => props.handle, () => { page.value = null; sells.value = null; void load() })
// the window over the page goes through the posts in this order
function listed() {
  const p = page.value
  if (p) overList('p', p.grid.map(x => x.id), p.more ? () => load(true) : undefined)
}
watch(() => [page.value?.grid.length, page.value?.more], listed)
onActivated(() => { if (page.value) document.title = page.value.name; listed() })

const face = computed(() => page.value ? { kind: 'customer' as const, name: page.value.name, handle: page.value.handle, avatar: page.value.avatar } : null)
const pic = computed(() => face.value ? avatarOf(face.value) : '')
const initial = computed(() => [...(page.value?.name ?? '')][0] ?? '')
const fmt = (n: number) => n >= 10000 ? (n / 10000).toFixed(1).replace(/\.0$/, '') + 'w' : n >= 1000 ? (n / 1000).toFixed(1).replace(/\.0$/, '') + 'k' : String(n)

function back() { if (window.history.state?.back) router.back(); else void router.replace('/plaza') }
const postTo = (id: number) => overTo(route, `/p/${id}`, { from: 'person' })
function report() { menu.value = false; void reportIt(router, 'person', 0, '', props.handle) }
async function block(on: boolean) {
  menu.value = false
  if (!(await signedIn(router))) return
  if (on && !confirm(t('pz.block_confirm'))) return
  try {
    await blockPerson(props.handle, on)
    note(t(on ? 'pz.blocked' : 'pz.unblocked'))
    await load()
  } catch (e) { note(plazaError(e)) }
}
// blocked from the report sheet: the page says so
watch(() => fx.blocked, h => { if (h === props.handle) void load() })
// a post deleted in the window over the page leaves the grid too (F11a-8)
watch(() => fx.dropped.length, () => {
  const p = page.value
  if (p && p.grid.some(x => gonePost(x))) p.grid = p.grid.filter(x => !gonePost(x))
})
</script>

<template>
  <div class="person warm" data-testid="person-page" :data-handle="handle">
    <CustomerNav active="plaza" />
    <div class="ph-wrap">
    <div class="ph-side">
    <router-link v-if="wide" to="/plaza" class="ph-back" data-testid="person-back">
      <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg>{{ t('pz.back_plaza') }}</router-link>
    <header class="ph-top">
      <div v-if="!wide" class="bar">
        <button type="button" :aria-label="t('back')" data-testid="person-back" @click="back">
          <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg></button>
        <span class="grow"></span>
        <span v-if="page && !page.mine" class="menu-wrap">
          <button type="button" :aria-label="t('fd.report')" data-testid="person-more" @click="menu = !menu">⋯</button>
          <span v-if="menu" class="menu">
            <button type="button" data-testid="person-report" @click="report">{{ t('pz.report_page') }}</button>
            <button type="button" data-testid="person-block" @click="block(!page.blocked)">{{ page.blocked ? t('pz.unblock') : t('pz.block') }}</button>
          </span>
        </span>
      </div>
      <div v-if="page" class="who">
        <span class="av"><img v-if="pic" :src="pic" alt="" /><template v-else>{{ initial }}</template></span>
        <div class="nm"><b data-testid="person-name">{{ page.name }}</b><small v-if="page.city" data-testid="person-city">{{ page.city }}</small></div>
      </div>
      <div v-if="page && !page.hidden" class="stats">
        <span><b>{{ fmt(page.posts) }}</b><small>{{ t('pz.posts_n') }}</small></span>
        <span><b>{{ fmt(page.likes) }}</b><small>{{ t('pz.likes_n') }}</small></span>
        <span v-if="page.stores.length"><b>{{ page.stores.length }}</b><small>{{ t('pz.stores_eaten') }}</small></span>
      </div>
      <div v-if="page?.mine" class="mine">
        <router-link to="/me/profile" class="btn small">{{ t('pz.edit_profile') }}</router-link>
        <router-link to="/me/privacy" class="btn small" data-testid="person-privacy">{{ t('pz.privacy') }}</router-link>
      </div>
      <div v-else-if="page && wide" class="mine acts">
        <button type="button" class="btn small" data-testid="person-block" @click="block(!page.blocked)">{{ page.blocked ? t('pz.unblock') : t('pz.block') }}</button>
        <button type="button" class="btn small" data-testid="person-report" @click="report">{{ t('pz.report_page') }}</button>
      </div>
    </header>
    </div>

    <main class="ph-body">
      <div v-if="error" class="banner bad" data-testid="person-error">{{ error }}</div>
      <template v-else-if="page">
        <div v-if="page.blocked" class="blocked" data-testid="person-blocked">{{ t('pz.you_blocked') }}
          <button type="button" class="btn small" @click="block(false)">{{ t('pz.unblock') }}</button></div>
        <!-- kept to oneself (Q14) -->
        <div v-if="page.hidden" class="closed" data-testid="person-hidden">
          <span class="lock"><svg viewBox="0 0 24 24" width="30" height="30" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M7 10.5V8a5 5 0 0 1 10 0v2.5M5.5 10.5h13v10h-13zM12 14.5v2.5" /></svg></span>
          <b>{{ t('pz.no_page') }}</b>
          <small>{{ t('pz.no_page_sub') }}</small>
          <div class="rows">
            <button type="button" @click="report">⚑ {{ t('pz.report_page') }}</button>
            <button type="button" @click="block(!page.blocked)">⦸ {{ page.blocked ? t('pz.unblock') : t('pz.block') }}<small>{{ t('pz.block_sub') }}</small></button>
          </div>
        </div>
        <div v-if="page.hidden && page.selling && sells?.length" data-testid="person-selling">
          <h3 class="sellh">{{ t('xz.my.selling') }} {{ page.selling }}</h3>
          <ListingGrid :items="sells" :seller="false" over />
        </div>
        <!-- the tabs only on a page that is not kept to oneself (F11a-4) -->
        <template v-if="!page.hidden">
          <nav class="tabs">
            <button type="button" :class="{ on: tab === 'posts' }" data-testid="person-tab-posts" @click="tab = 'posts'">{{ t('pz.posts_n') }} {{ page.posts }}</button>
            <button v-if="page.stores.length" type="button" :class="{ on: tab === 'stores' }" data-testid="person-tab-stores" @click="tab = 'stores'">{{ t('pz.stores_eaten') }} {{ page.stores.length }}</button>
            <button v-if="page.selling" type="button" :class="{ on: tab === 'selling' }" data-testid="person-tab-selling" @click="tab = 'selling'">{{ t('xz.my.selling') }} {{ page.selling }}</button>
          </nav>
          <p v-if="page.visibility === 'month' && !page.mine" class="muted small month">{{ t('pz.month_only') }}</p>
          <template v-if="tab === 'posts'">
            <p v-if="!page.grid.length" class="muted none">{{ t('pz.no_posts') }}</p>
            <PlazaCards v-if="wide" :posts="page.grid" src="person" class="pgrid" data-testid="person-grid" />
            <div v-else class="grid" data-testid="person-grid">
              <router-link v-for="p in page.grid" :key="p.id" v-post-seen="[p.id, 'person']" :to="postTo(p.id)" class="cell" data-testid="person-post" :data-id="p.id">
                <img v-if="coverOf(p)" :src="coverOf(p)!.url" alt="" loading="lazy" />
                <span v-else class="tx">{{ p.body }}</span>
                <span class="lk">♡ {{ p.likes }}</span>
                <span v-if="p.status !== 'published'" class="wait">{{ t('ps.st.checking') }}</span>
              </router-link>
            </div>
            <div v-if="page.more" class="more"><button type="button" class="btn" :disabled="busy" @click="load(true)">{{ t('fd.more') }}</button></div>
          </template>
          <div v-else-if="tab === 'selling'" data-testid="person-selling">
            <p v-if="!sells" class="muted none">{{ t('loading') }}</p>
            <ListingGrid v-else :items="sells" :seller="false" over />
          </div>
          <div v-else class="stores" data-testid="person-stores">
            <router-link v-for="s in page.stores" :key="s.slug" :to="storePath(s.slug ?? '')" class="st">
              <span class="lg" :style="s.color && !s.logo ? { background: s.color } : {}"><img v-if="s.logo" :src="s.logo" alt="" /><template v-else>{{ [...s.name][0] }}</template></span>
              <b>{{ s.name }}</b></router-link>
          </div>
        </template>
      </template>
      <p v-else class="muted none">{{ t('loading') }}</p>
    </main>
    </div>
    <CustomerTabs active="plaza" />
    <FeedDialogs v-if="!over.open" />
  </div>
</template>

<style scoped>
.sellh { margin: 16px 0 8px; font-size: 15px; }
.person { min-height: 100vh; padding-bottom: calc(var(--tabbar-h) + 24px); }
.ph-top { background: var(--red-bg); color: #fff; padding-bottom: 16px; }
.bar { display: flex; align-items: center; height: 48px; padding: 0 4px; max-width: 960px; margin: 0 auto; }
.bar button { border: 0; background: none; color: #fff; width: 44px; height: 44px; cursor: pointer; font-size: 20px; display: grid; place-items: center; }
.grow { flex: 1; }
.menu-wrap { position: relative; }
.menu { position: absolute; inset-inline-end: 4px; top: 40px; z-index: 5; background: #fff; border-radius: 8px; box-shadow: 0 6px 20px rgba(0, 0, 0, .18); padding: 4px; display: grid; }
.menu button { color: var(--ink); width: auto; height: auto; padding: 9px 18px; white-space: nowrap; font-size: 14px; display: block; text-align: start; }
.who { display: flex; align-items: center; gap: 14px; padding: 0 18px; max-width: 960px; margin: 0 auto; }
.av { width: 72px; height: 72px; border-radius: 50%; border: 3px solid var(--gold); background: #c98b4a; color: #fff; display: grid; place-items: center; font-size: 30px; font-weight: 700; overflow: hidden; flex: none; }
.av img { width: 100%; height: 100%; object-fit: cover; }
.nm { display: grid; gap: 4px; min-width: 0; }
.nm b { font-size: 21px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.nm small { color: #fde9c4; font-size: 13px; }
.stats { display: flex; gap: 28px; padding: 14px 20px 0; max-width: 960px; margin: 0 auto; }
.stats span { display: grid; gap: 2px; }
.stats b { font-size: 18px; }
.stats small { font-size: 12px; color: #fde9c4; }
.mine { display: flex; gap: 8px; padding: 14px 18px 0; max-width: 960px; margin: 0 auto; }
.mine .btn { border-color: rgba(255, 255, 255, .7); color: #fff; background: none; border-radius: 999px; }
.ph-body { max-width: 960px; margin: 0 auto; }
.tabs { display: flex; gap: 24px; padding: 0 18px; background: var(--paper); border-bottom: 1px solid var(--line); }
.tabs button { border: 0; background: none; padding: 12px 0; cursor: pointer; color: var(--muted); font-size: 15px; position: relative; }
.tabs button.on { color: var(--ink); font-weight: 600; }
.tabs button.on::after { content: ""; position: absolute; left: 50%; bottom: 4px; width: 18px; height: 3px; margin-left: -9px; border-radius: 2px; background: var(--red); }
.month { padding: 8px 18px 0; margin: 0; }
.grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 3px; padding: 3px; }
.cell { position: relative; aspect-ratio: 3 / 4; background: linear-gradient(180deg, #fbefdc, #f6e6cc); overflow: hidden; color: var(--ink); }
.cell img { width: 100%; height: 100%; object-fit: cover; display: block; }
.cell .tx { display: -webkit-box; -webkit-line-clamp: 6; line-clamp: 6; -webkit-box-orient: vertical; overflow: hidden; padding: 10px; font-size: 13px; line-height: 1.5; overflow-wrap: anywhere; }
.cell .lk { position: absolute; inset-inline-start: 6px; bottom: 5px; color: #fff; font-size: 12px; text-shadow: 0 1px 3px rgba(0, 0, 0, .6); }
.cell .wait { position: absolute; top: 5px; inset-inline-start: 5px; background: rgba(183, 121, 31, .92); color: #fff; font-size: 11px; padding: 0 5px; border-radius: 4px; }
.more { display: grid; place-items: center; padding: 14px; }
.none { text-align: center; padding: 40px 0; }
.stores { display: grid; gap: 8px; padding: 12px; }
.st { display: flex; align-items: center; gap: 10px; background: var(--paper); border-radius: 12px; padding: 10px 12px; color: var(--ink); }
.lg { width: 40px; height: 40px; border-radius: 10px; background: var(--red); color: #fff; display: grid; place-items: center; overflow: hidden; font-weight: 700; }
.lg img { width: 100%; height: 100%; object-fit: cover; }
.blocked { display: flex; align-items: center; justify-content: space-between; gap: 10px; margin: 12px; padding: 10px 14px; background: var(--gold-soft); border-radius: 10px; }
.closed { display: grid; justify-items: center; gap: 8px; padding: 48px 20px; text-align: center; }
.lock { width: 76px; height: 76px; border-radius: 50%; background: #efe3d1; color: var(--muted); display: grid; place-items: center; }
.closed b { font-size: 17px; }
.closed small { color: var(--muted); }
.rows { width: 100%; max-width: 420px; margin-top: 20px; background: var(--paper); border-radius: 12px; padding: 0 14px; text-align: start; }
.rows button { display: flex; align-items: center; gap: 8px; width: 100%; border: 0; border-bottom: 1px solid var(--line); background: none; padding: 14px 0; cursor: pointer; font-size: 15px; color: var(--ink); }
.rows button:last-child { border-bottom: 0; }
.rows small { margin-inline-start: auto; color: var(--muted); font-size: 12px; }
@media (min-width: 768px) {
  .person { padding-bottom: 40px; }
  .ph-top { border-radius: 0 0 16px 16px; }
  .grid { grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 6px; padding: 6px 0; }
}
/* a computer: the card on the left, the posts beside it, as wide as the red bar */
@media (min-width: 1024px) {
  .ph-wrap { max-width: 1240px; margin: 0 auto; padding: 20px 24px 0; display: grid; grid-template-columns: 300px minmax(0, 1fr); gap: 24px; align-items: start; }
  .ph-side { position: sticky; top: 16px; display: grid; gap: 10px; }
  .ph-back { display: inline-flex; align-items: center; gap: 4px; color: var(--muted); font-size: 14px; text-decoration: none; justify-self: start; }
  .ph-back:hover { color: var(--red); }
  .ph-top { background: var(--paper); color: var(--ink); border-radius: 16px; padding: 24px 20px 20px; box-shadow: 0 3px 12px rgba(90, 40, 15, .08); }
  .who { flex-direction: column; text-align: center; padding: 0; max-width: none; }
  .av { width: 96px; height: 96px; font-size: 38px; }
  .nm { justify-items: center; }
  .nm b { font-size: 20px; white-space: normal; overflow-wrap: anywhere; }
  .nm small, .stats small { color: var(--muted); }
  .stats { justify-content: center; padding: 18px 0 0; max-width: none; }
  .stats span { justify-items: center; }
  .mine { justify-content: center; flex-wrap: wrap; padding: 18px 0 0; max-width: none; }
  .mine .btn { border-color: #d9c7ae; color: var(--ink); }
  .mine.acts .btn { color: var(--muted); }
  .ph-body { max-width: none; margin: 0; min-width: 0; }
  .tabs { background: none; padding: 0 2px; margin-bottom: 12px; }
  .pgrid { padding: 0; }
}
</style>

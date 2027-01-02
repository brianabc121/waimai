<script setup lang="ts">
// A page inside the plaza (a post, a listing, a job, a news story, writing,
// one's own lists): on a phone the customer's page as before (MePage, its red bar and
// the way back); on an iPad the red top bar with "广场" lit and the page in
// the middle; on a computer the plaza's first row over it (the city, the
// channels, "我的"), as on the channels, and no column on the left
// (docs/PLAZA_PC_DESIGN.md §7, §11, §21). It is no longer framed as
// "个人中心", whose list of orders and coupons it had on the left.
// open: anyone may see it; else whoever is not signed in goes to sign in
// first, as with MePage. On a computer it is as wide as every page
// (pageWidth.css, docs/PAGE_WIDTH.md). narrow: a form, 640 wide in the middle
// (§11). list: a list of one's own, its cards in an .own-list: the whole width
// on a computer, as many in a row as fit; 640 below it. #right: the page's
// buttons, in the bar of a phone and an iPad, above the page on a computer.
// backed: "返回" above the page on a computer too, where the page of one thing
// is opened from a list; opened by a link it starts at its top, not where the
// list had been read to (docs/POST_PAGE_DESIGN.md §9).
import { onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { loginRoute } from '../../customer'
import { t } from '../../i18n'
import { chosenCity } from '../../plaza'
import { tablet, wide } from '../../wide'
import CustomerNav from '../me/CustomerNav.vue'
import MePage from '../me/MePage.vue'
import { loadProfile } from '../me/me'
import PageNav from './PageNav.vue'
import PlazaTop from './PlazaTop.vue'

const props = withDefaults(defineProps<{
  channel: 'feed' | 'events' | 'news' | 'market' | 'homes' | 'jobs' | 'yp'
  title: string; back: string; open?: boolean; narrow?: boolean; list?: boolean; backed?: boolean
  // the bottom tab lit on a phone: one's own pages stay under "我的" there
  tab?: 'plaza' | 'me'
}>(), { open: true, tab: 'plaza' })
const route = useRoute(), router = useRouter()
const HOME = { feed: '/plaza', events: '/events', news: '/news', market: '/market', jobs: '/jobs', yp: '/directory', homes: '/homes' } as const
const city = ref('')
const ready = ref(props.open)
// Run when the iPad or computer layout shows, also after a window turned or
// grew past 768 px once the page was open: the sign-in check and the city
// then, not only on the first look (F11a-12).
let checked = false, cityRead = false
watch([tablet, wide], async ([tab, w]) => {
  if (!tab) return
  if (!props.open && !checked) {
    checked = true
    if (!(await loadProfile())) { await router.replace(loginRoute(route.fullPath)); return }
    ready.value = true
  }
  if (!w || cityRead) return
  cityRead = true
  try { city.value = (await chosenCity())?.name ?? '' } catch { /* the column goes without the city */ }
}, { immediate: true })
// vue-router writes where a page was left in its entry: gone back to, it scrolls there itself
onMounted(() => { if (props.backed && !window.history.state?.scroll) window.scrollTo(0, 0) })
function goBack() { if (window.history.state?.back) router.back(); else void router.replace(props.back) }
</script>

<template>
  <MePage v-if="!tablet" :title="title" :open="open" :back="back" :active="tab">
    <template v-if="$slots.right" #right><slot name="right" /></template>
    <slot />
  </MePage>
  <div v-else class="pzp pzf mepage warm" :class="{ pzpc: wide }" :data-channel="channel">
    <CustomerNav active="plaza" />
    <div v-if="wide" class="pzp-pc">
      <PlazaTop :channel="channel" :where="city || t('pz.choose_city')" where-id="page-city" @where="router.push(HOME[channel])" />
      <main class="pzp-body" :class="{ narrow, list }">
        <div v-if="backed || narrow || list || $slots.right" class="pzp-head">
          <PageNav v-if="backed" :near="{ prev: false, next: false }" tid="page" back @back="goBack" />
          <b v-if="narrow || list">{{ title }}</b>
          <span class="pzp-right"><slot name="right" /></span>
        </div>
        <slot v-if="ready" /><div v-else class="muted">{{ t('loading') }}</div>
      </main>
    </div>
    <div v-else class="pzp-mid">
      <header class="pzp-bar">
        <button type="button" :aria-label="t('back')" data-testid="me-back" @click="goBack">
          <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg></button>
        <b>{{ title }}</b>
        <span class="pzp-right"><slot name="right" /></span>
      </header>
      <main class="pzp-body" :class="{ narrow, list }"><slot v-if="ready" /><div v-else class="muted">{{ t('loading') }}</div></main>
    </div>
  </div>
</template>

<style scoped>
.pzp { min-height: 100vh; padding-bottom: 40px; }
.pzp-pc { max-width: var(--page-max); margin: 0 auto; padding: 10px var(--page-pad) 0; display: grid; gap: 18px; align-items: start; }
.pzp-body { min-width: 0; display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; align-content: start; }
.pzp-mid { max-width: 900px; margin: 0 auto; padding: 14px 20px 0; }
.pzp-bar { display: flex; align-items: center; gap: 4px; padding-bottom: 12px; }
.pzp-bar button { border: 0; background: none; width: 36px; height: 36px; margin-inline-start: -8px; border-radius: 50%; display: grid; place-items: center; cursor: pointer; color: var(--ink); }
.pzp-bar button:hover { background: var(--gold-soft); }
.pzp-bar b { flex: 1; min-width: 0; font-size: 20px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.pzp-right { margin-inline-start: auto; display: flex; align-items: center; gap: 4px; flex: none; }
.pzp-head { display: flex; align-items: center; gap: 8px; min-height: 36px; }
.pzp-head b { font-size: 20px; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
/* a form or a list of one's own: 640 wide in the middle (docs/PLAZA_PC_DESIGN.md §11) */
.pzp-body.narrow { width: 100%; max-width: 640px; justify-self: center; margin: 0 auto; }
@media (max-width: 1279px) { .pzp-body.list { width: 100%; max-width: 640px; justify-self: center; margin: 0 auto; } }
@media (max-width: 1279px) {
  .pzp-pc { padding-top: 6px; }
}
</style>

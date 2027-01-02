<script setup lang="ts">
// The gallery template's store page (the delivery channel): the cover across
// the top with the search, favourite and language buttons on it, the logo
// standing on the cover's foot, the name and a line of numbers under it, then
// the owner's blocks (offers and coupons, picks, pictures, the goods,
// reviews) and the cart floating at the foot.
import { computed, onMounted } from 'vue'
import {
  money, pickOutlet, t, useChannel, useCustomer, useMedia, useStore,
  HmCartBar, HmImg, HmLangButton, HmLink, HmPage, HmReportLink, HmSections, HmSkipLink, HmStatusBar,
} from '@hm/theme'
import Deals from './sections/Deals.vue'
import Goods from './sections/Goods.vue'
import Media from './sections/Media.vue'
import Picks from './sections/Picks.vue'
import Reviews from './sections/Reviews.vue'
import { shelf } from './state'

const store = useStore()
const channel = useChannel()
const customer = useCustomer()
const media = useMedia()
const blocks = { deals: Deals, picks: Picks, media: Media, goods: Goods, reviews: Reviews }
// the cover: the store's own, else its first picture
const cover = computed(() => {
  if (store.value.cover) return store.value.cover
  const m = media.value.find(x => x.kind !== 'video' || x.poster)
  return m ? (m.kind === 'video' ? m.poster : m.url) : ''
})
const rating = computed(() => store.value.rating)
onMounted(() => { shelf.q = ''; shelf.searching = false })
function search() {
  shelf.searching = true
  document.getElementById('gl-goods')?.scrollIntoView({ behavior: 'smooth', block: 'start' })
}
</script>

<template>
  <HmPage look="brand" class="gl">
    <HmSkipLink to="gl-goods" />
    <header class="gl-hero">
      <div class="gl-cover">
        <HmImg v-if="cover" :src="cover" alt="" ratio="16/9" eager />
        <div class="gl-tools">
          <HmLink v-if="channel.inMall" to="mall" class="gl-round" :aria-label="t('ml.back_mall')">
            <svg viewBox="0 0 24 24" width="20" height="20" aria-hidden="true"><path d="M15 5l-7 7 7 7" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" /></svg>
          </HmLink>
          <span class="gl-grow"></span>
          <button type="button" class="gl-round" :aria-label="t('sf.search')" @click="search">
            <svg viewBox="0 0 24 24" width="20" height="20" aria-hidden="true"><circle cx="11" cy="11" r="6.5" fill="none" stroke="currentColor" stroke-width="2" /><path d="m16 16 4 4" stroke="currentColor" stroke-width="2" stroke-linecap="round" /></svg>
          </button>
          <button type="button" class="gl-round" :class="{ on: customer.favorite }" :aria-pressed="customer.favorite" :aria-label="t('gallery.fav')" @click="customer.toggleFavorite()">
            <svg viewBox="0 0 24 24" width="20" height="20" aria-hidden="true"><path d="M12 20s-7-4.4-7-10a4 4 0 0 1 7-2.6A4 4 0 0 1 19 10c0 5.6-7 10-7 10z" :fill="customer.favorite ? 'currentColor' : 'none'" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" /></svg>
          </button>
          <HmLangButton class="gl-lang" />
        </div>
      </div>
      <div class="gl-id">
        <HmImg v-if="store.logo" class="gl-logo" :src="store.logo" alt="" ratio="1" eager />
        <h1>{{ store.name }}</h1>
        <p class="gl-facts">
          <span v-if="rating">★ {{ rating.average.toFixed(1) }}<template v-if="rating.count"> ({{ rating.count }})</template></span>
          <span v-else>{{ t('sf.no_rating') }}</span>
          <span v-if="store.sales">{{ t('sf.sales', { n: store.sales }) }}</span>
          <span v-if="store.minOrder">{{ t('gallery.min', { amt: money(store.minOrder) }) }}</span>
        </p>
        <button v-if="store.chain" type="button" class="gl-outlet" @click="pickOutlet()">{{ store.chain.outlet }} · {{ t('ls.os.switch') }}</button>
      </div>
    </header>
    <HmStatusBar />

    <HmSections :blocks="blocks" />

    <footer class="gl-foot"><HmReportLink /></footer>
    <HmCartBar place="bottom" />
  </HmPage>
</template>

<style scoped>
.gl { min-height: 100vh; background: var(--hm-bg); color: var(--hm-ink); font-family: var(--hm-font); padding-bottom: calc(96px + var(--tabs, 0px)); }
.gl-hero { background: var(--hm-bg); }
.gl-cover { position: relative; max-height: 46vh; overflow: hidden; background: var(--hm-line); min-height: 96px; }
.gl-cover > :deep(.hm-img) { display: block; width: 100%; max-height: 46vh; }
.gl-cover::after { content: ''; position: absolute; inset: auto 0 0; height: 40%; background: linear-gradient(transparent, var(--hm-bg)); pointer-events: none; }
.gl-tools { position: absolute; inset: 0 0 auto; z-index: 2; display: flex; align-items: center; gap: 10px; padding: 14px max(14px, calc((100% - var(--hm-page-w)) / 2)); }
.gl-grow { flex: 1; }
.gl-round { flex: none; width: 44px; height: 44px; border-radius: 999px; border: 0; display: grid; place-items: center; background: var(--hm-surface); color: var(--hm-ink); box-shadow: 0 2px 10px rgba(0, 0, 0, .14); cursor: pointer; padding: 0; }
.gl-round.on { color: var(--hm-brand); }
.gl-lang { min-height: 44px; padding: 0 14px; border: 0; border-radius: 999px; background: var(--hm-surface); color: var(--hm-ink); box-shadow: 0 2px 10px rgba(0, 0, 0, .14); font: inherit; font-size: 14px; cursor: pointer; }
.gl-id { position: relative; z-index: 3; display: flex; flex-direction: column; align-items: center; gap: 6px; padding: 0 16px 8px; margin-top: -44px; text-align: center; }
.gl-logo { width: 88px; height: 88px; border-radius: 999px; border: 4px solid var(--hm-surface); background: var(--hm-surface); box-shadow: 0 4px 14px rgba(0, 0, 0, .12); }
.gl-id h1 { font-size: 26px; line-height: 1.25; margin: 4px 0 0; overflow-wrap: anywhere; max-width: 100%; }
.gl-facts { display: flex; flex-wrap: wrap; justify-content: center; gap: 4px 12px; margin: 0; color: var(--hm-muted); font-size: 14px; }
.gl-outlet { border: 1px solid var(--hm-line); background: var(--hm-surface); color: var(--hm-ink); border-radius: 999px; min-height: 36px; padding: 0 14px; font: inherit; font-size: 13px; cursor: pointer; }
.gl-foot { text-align: center; padding: 28px 16px 8px; color: var(--hm-muted); }
.gl-foot :deep(button) { background: none; border: 0; color: inherit; text-decoration: underline; cursor: pointer; font: inherit; min-height: 32px; }
@media (min-width: 768px) {
  .gl-cover, .gl-cover > :deep(.hm-img) { max-height: 40vh; }
  .gl-logo { width: 104px; height: 104px; }
  .gl-id { margin-top: -52px; }
  .gl-id h1 { font-size: 32px; }
}
</style>

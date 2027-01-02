<script setup lang="ts">
// The night template's store page (the delivery channel): a dark head with
// the logo in a neon ring, the name, the rating, until when it is open and
// the language, then the owner's blocks (tonight's offer, the goods…) and
// the cart: along the foot on a phone, beside the goods on a computer. The
// platform's sheets and the cart keep the marketplace's light colours
// (look "warm"): they are drawn for a light page.
import { computed } from 'vue'
import {
  money, pickOutlet, t, useChannel, useStore,
  HmCartBar, HmImg, HmLangButton, HmLink, HmPage, HmReportLink, HmSections, HmSkipLink, HmStatusBar,
} from '@hm/theme'
import Goods from './sections/Goods.vue'
import Media from './sections/Media.vue'
import Reviews from './sections/Reviews.vue'
import Tonight from './sections/Tonight.vue'

const store = useStore()
const channel = useChannel()
const blocks = { tonight: Tonight, media: Media, goods: Goods, reviews: Reviews }
const open = computed(() => store.value.status === 'open' && store.value.openNow)
const allDay = computed(() => store.value.hours.open === store.value.hours.close)
const initial = computed(() => Array.from(store.value.name.trim())[0] ?? '')
</script>

<template>
  <HmPage class="nt">
    <HmSkipLink to="nt-goods" />
    <div class="nt-wrap">
      <div class="nt-main">
        <header class="nt-head">
          <HmLink v-if="channel.inMall" to="mall" class="nt-back" :aria-label="t('ml.back_mall')">
            <svg viewBox="0 0 24 24" width="20" height="20" aria-hidden="true"><path d="M15 5l-7 7 7 7" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" /></svg>
          </HmLink>
          <div class="nt-logo">
            <HmImg v-if="store.logo" :src="store.logo" alt="" ratio="1" eager />
            <span v-else aria-hidden="true">{{ initial }}</span>
          </div>
          <div class="nt-who">
            <h1>{{ store.name }}</h1>
            <p class="nt-facts">
              <span v-if="store.rating">★ {{ store.rating.average.toFixed(1) }}</span>
              <span v-if="open">{{ allDay ? t('night.all_day') : t('night.until', { time: store.hours.close }) }}</span>
              <span v-if="store.minOrder">{{ t('night.min', { amt: money(store.minOrder) }) }}</span>
            </p>
            <button v-if="store.chain" type="button" class="nt-outlet" @click="pickOutlet()">{{ store.chain.outlet }} · {{ t('ls.os.switch') }}</button>
          </div>
          <HmLangButton class="nt-lang" />
        </header>
        <HmStatusBar />
        <HmSections :blocks="blocks" />
        <footer class="nt-foot"><HmReportLink /></footer>
      </div>
      <aside class="nt-side"><HmCartBar place="side" /></aside>
    </div>
    <div class="nt-bar"><HmCartBar place="bottom" /></div>
  </HmPage>
</template>

<style scoped>
/* the light words go on the template's own parts only: the platform's sheets
   and cart inside the page are drawn light and keep their own dark words */
.nt { min-height: 100vh; background: var(--hm-bg); font-family: var(--hm-font); padding-bottom: calc(96px + var(--tabs, 0px)); }
.nt-wrap { max-width: calc(var(--hm-page-w) + 32px); margin: 0 auto; }
.nt-main { min-width: 0; color: var(--hm-ink); color-scheme: dark; }
.nt-head { display: flex; align-items: center; gap: 12px; padding: 16px 16px 8px; }
.nt-back { flex: none; display: grid; place-items: center; width: 36px; height: 36px; margin-inline-start: -8px; color: var(--hm-ink); border-radius: 999px; }
.nt-logo { flex: none; width: 60px; height: 60px; border-radius: 16px; overflow: hidden; border: 2px solid var(--hm-brand); background: var(--hm-surface); box-shadow: 0 0 16px color-mix(in srgb, var(--hm-brand) 55%, transparent); display: grid; place-items: center; color: var(--hm-brand); font-size: 26px; font-weight: 800; }
.nt-logo :deep(.hm-img) { display: block; width: 100%; }
.nt-who { flex: 1; min-width: 0; }
.nt-who h1 { margin: 0; font-size: 21px; line-height: 1.3; overflow-wrap: anywhere; }
.nt-facts { display: flex; flex-wrap: wrap; gap: 2px 10px; margin: 4px 0 0; color: var(--hm-muted); font-size: 13px; }
.nt-outlet { margin-top: 6px; min-height: 30px; padding: 0 10px; border: 1px solid var(--hm-line); border-radius: 999px; background: none; color: var(--hm-ink); font: inherit; font-size: 13px; cursor: pointer; }
.nt-lang { flex: none; align-self: flex-start; min-height: 36px; padding: 0 12px; border: 1px solid var(--hm-line); border-radius: 999px; background: var(--hm-surface); color: var(--hm-ink); font: inherit; font-size: 14px; cursor: pointer; }
.nt-foot { text-align: center; padding: 24px 16px 8px; color: var(--hm-muted); }
.nt-foot :deep(button) { background: none; border: 0; color: inherit; text-decoration: underline; cursor: pointer; font: inherit; min-height: 32px; }
.nt-side { display: none; }
@media (min-width: 1100px) {
  .nt { padding-bottom: 24px; }
  .nt-wrap { display: grid; grid-template-columns: minmax(0, 1fr) 340px; gap: 20px; padding: 0 16px; }
  .nt-side { display: block; position: sticky; top: calc(12px + var(--hm-top, 0px)); align-self: start; margin-top: 16px; }
  .nt-bar { display: none; }
}
@media (min-width: 1600px) { .nt-wrap { grid-template-columns: minmax(0, 1fr) 400px; gap: 24px; } }
</style>

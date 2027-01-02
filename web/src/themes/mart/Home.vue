<script setup lang="ts">
// The mart template's store page (the delivery channel): the head in the
// main colour with the name, the language and the search over every good,
// then the owner's blocks (the category grid, today's deals, the usual buys,
// the owner's shelves, every good) and the cart: along the foot on a phone,
// beside the goods on a computer.
import { computed, onMounted } from 'vue'
import {
  money, pickOutlet, showDeals, t, useCatalog, useChannel, useDeals, useStore,
  HmCartBar, HmLangButton, HmLink, HmPage, HmReportLink, HmSections, HmSkipLink, HmStatusBar,
} from '@hm/theme'
import Cats from './sections/Cats.vue'
import Deals from './sections/Deals.vue'
import Goods from './sections/Goods.vue'
import Picks from './sections/Picks.vue'
import Usual from './sections/Usual.vue'
import { bump, readUsual, shop } from './state'

const store = useStore()
const channel = useChannel()
const catalog = useCatalog()
const deals = useDeals()
const blocks = { cats: Cats, deals: Deals, usual: Usual, picks: Picks, goods: Goods }
const count = computed(() => catalog.categories.reduce((n, c) => n + c.items.length, 0))
const firstDeal = computed(() => deals.orderDeals.find(d => d.liveNow) ?? null)
onMounted(() => { shop.q = ''; readUsual() })
// a "+" tapped anywhere counts for its good's usual buys
function noted(e: Event) {
  const row = (e.target as HTMLElement).closest('[data-hm="add"]')?.closest<HTMLElement>('[data-hm="item"]')
  if (row) bump(Number(row.dataset.id))
}
</script>

<template>
  <HmPage look="brand" class="mt">
    <HmSkipLink to="mt-goods" />
    <header class="mt-head">
      <div class="mt-line">
        <HmLink v-if="channel.inMall" to="mall" class="mt-back" :aria-label="t('ml.back_mall')">
          <svg viewBox="0 0 24 24" width="20" height="20" aria-hidden="true"><path d="M15 5l-7 7 7 7" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" /></svg>
        </HmLink>
        <h1>{{ store.name }}</h1>
        <HmLangButton class="mt-lang" />
      </div>
      <p v-if="store.minOrder || firstDeal || store.chain" class="mt-facts">
        <span v-if="store.minOrder">{{ t('mart.min', { amt: money(store.minOrder) }) }}</span>
        <button v-if="firstDeal" type="button" class="mt-chip" @click="showDeals()">{{ firstDeal.label }}</button>
        <button v-if="store.chain" type="button" class="mt-chip" @click="pickOutlet()">{{ store.chain.outlet }} · {{ t('ls.os.switch') }}</button>
      </p>
      <div class="mt-find">
        <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true"><circle cx="11" cy="11" r="6.5" fill="none" stroke="currentColor" stroke-width="2" /><path d="m16 16 4 4" stroke="currentColor" stroke-width="2" stroke-linecap="round" /></svg>
        <input v-model="shop.q" type="search" :placeholder="count ? t('mart.search_n', { n: count }) : t('sf.search')" :aria-label="t('sf.search')" />
      </div>
    </header>
    <HmStatusBar />
    <div class="mt-wrap" @click.capture="noted">
      <div class="mt-main">
        <HmSections :blocks="blocks" />
        <footer class="mt-foot"><HmReportLink /></footer>
      </div>
      <aside class="mt-side"><HmCartBar place="side" /></aside>
    </div>
    <div class="mt-bar"><HmCartBar place="bottom" /></div>
  </HmPage>
</template>

<style scoped>
.mt { min-height: 100vh; background: var(--hm-bg); color: var(--hm-ink); font-family: var(--hm-font); padding-bottom: calc(96px + var(--tabs, 0px)); }
.mt-head { padding: 14px max(16px, calc((100% - var(--hm-page-w)) / 2)) 16px; background: var(--hm-brand); color: var(--hm-on-brand); }
.mt-line { display: flex; align-items: center; gap: 10px; }
.mt-back { flex: none; display: grid; place-items: center; width: 36px; height: 36px; margin-inline-start: -6px; color: inherit; border-radius: 999px; }
.mt-line h1 { flex: 1; min-width: 0; margin: 0; font-size: 21px; line-height: 1.3; overflow-wrap: anywhere; }
.mt-lang { flex: none; min-height: 34px; padding: 0 12px; border: 1px solid currentColor; border-radius: 999px; background: none; color: inherit; font: inherit; font-size: 14px; cursor: pointer; }
.mt-facts { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 10px; margin: 8px 0 0; font-size: 13px; }
.mt-chip { min-height: 30px; padding: 0 10px; border: 1px solid currentColor; border-radius: 999px; background: none; color: inherit; font: inherit; font-size: 13px; cursor: pointer; }
.mt-find { display: flex; align-items: center; gap: 8px; margin-top: 12px; min-height: 46px; padding: 0 16px; border-radius: 999px; background: var(--hm-surface); color: var(--hm-muted); }
.mt-find input { flex: 1; min-width: 0; min-height: 44px; border: 0; background: none; color: var(--hm-ink); font: inherit; font-size: 16px; }
.mt-find input:focus-visible { outline: 2px solid var(--hm-brand); outline-offset: 2px; border-radius: 4px; }
.mt-wrap { max-width: calc(var(--hm-page-w) + 32px); margin: 0 auto; }
.mt-main { min-width: 0; }
.mt-foot { text-align: center; padding: 24px 16px 8px; color: var(--hm-muted); }
.mt-foot :deep(button) { background: none; border: 0; color: inherit; text-decoration: underline; cursor: pointer; font: inherit; min-height: 32px; }
.mt-side { display: none; }
@media (min-width: 1100px) {
  .mt { padding-bottom: 24px; }
  .mt-wrap { display: grid; grid-template-columns: minmax(0, 1fr) 340px; gap: 20px; padding: 0 16px; }
  .mt-side { display: block; position: sticky; top: calc(12px + var(--hm-top, 0px)); align-self: start; margin-top: 10px; }
  .mt-bar { display: none; }
}
@media (min-width: 1600px) { .mt-wrap { grid-template-columns: minmax(0, 1fr) 400px; gap: 24px; } }
</style>

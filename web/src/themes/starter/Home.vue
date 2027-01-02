<script setup lang="ts">
// The starter template (make theme-new copies this folder to begin a new
// one): the smallest store page with everything the platform asks of a page
// (docs/STORE_THEME_API.md §7) — the store's name and state, the language,
// "skip to the goods", the categories and the goods with their prices,
// offers, "+" and sold out, the cart bar and the way to report the store —
// painted only with the colour scheme's variables (--hm-*). Between the
// header and the foot are the owner's blocks (theme.json sections, §6.2),
// in the owner's order: a word from the store, picks, a picture, the goods.
// Replace the layout and the styles; keep the platform's pieces and the
// data-hm marks.
import {
  useStore,
  HmCartBar, HmImg, HmLangButton, HmPage, HmReportLink, HmSections, HmSkipLink, HmStatusBar,
} from '@hm/theme'
import Banner from './sections/Banner.vue'
import Goods from './sections/Goods.vue'
import Hello from './sections/Hello.vue'
import Picks from './sections/Picks.vue'

const store = useStore()
// the template's component for each kind of block in theme.json
const blocks = { hello: Hello, picks: Picks, banner: Banner, goods: Goods }
</script>

<template>
  <HmPage look="brand" class="st">
    <HmSkipLink to="st-goods" />
    <header class="st-head">
      <HmImg v-if="store.logo" class="st-logo" :src="store.logo" alt="" ratio="1" eager />
      <h1>{{ store.name }}</h1>
      <HmLangButton />
    </header>
    <HmStatusBar />

    <HmSections :blocks="blocks" />

    <footer class="st-foot"><HmReportLink /></footer>
    <HmCartBar place="bottom" />
  </HmPage>
</template>

<style scoped>
.st { min-height: 100vh; background: var(--hm-bg); color: var(--hm-ink); font-family: var(--hm-font); padding-bottom: calc(96px + var(--tabs, 0px)); }
.st-head { display: flex; align-items: center; gap: 12px; padding: 16px max(16px, calc((100% - var(--hm-page-w)) / 2)); background: var(--hm-surface); border-bottom: 1px solid var(--hm-line); }
.st-head h1 { flex: 1; min-width: 0; font-size: 20px; overflow-wrap: anywhere; }
.st-logo { width: 48px; height: 48px; border-radius: var(--hm-radius); }
.st-foot { text-align: center; padding: 24px 16px; color: var(--hm-muted); }
.st-foot :deep(button) { background: none; border: 0; color: inherit; text-decoration: underline; cursor: pointer; font: inherit; }
</style>

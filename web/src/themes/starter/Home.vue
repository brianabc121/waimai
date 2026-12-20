<script setup lang="ts">
// The starter template (make theme-new copies this folder to begin a new
// one): the smallest store page with everything the platform asks of a page
// (docs/STORE_THEME_API.md §7) — the store's name and state, the language,
// "skip to the goods", the categories and the goods with their prices,
// offers, "+" and sold out, the cart bar and the way to report the store —
// painted only with the colour scheme's variables (--hm-*). Replace the
// layout and the styles; keep the platform's pieces and the data-hm marks.
import { computed, ref } from 'vue'
import {
  openItem, t, useCatalog, useSettings, useStore,
  HmAdd, HmCartBar, HmDealTag, HmImg, HmLangButton, HmMoney, HmPage, HmReportLink, HmSkipLink, HmStatusBar,
} from '@hm/theme'

const store = useStore()
const catalog = useCatalog()
const settings = useSettings()
// the owner's setting: one item a row or two
const columns = computed(() => settings.value.columns === '1' ? 1 : 2)
// the category last tapped
const current = ref(0)
function go(id: number) {
  current.value = id
  document.getElementById('st-cat-' + id)?.scrollIntoView({ behavior: 'smooth', block: 'start' })
}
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

    <nav class="st-cats">
      <button v-for="c in catalog.categories" :key="c.id" type="button" data-hm="cat" :data-id="c.id" :class="{ on: current === c.id }" @click="go(c.id)">
        {{ c.name }}<small v-if="c.required"> · {{ t('required') }}</small></button>
    </nav>

    <main id="st-goods" class="st-goods">
      <p v-if="!catalog.categories.length" class="st-empty">{{ t('starter.empty') }}</p>
      <section v-for="c in catalog.categories" :id="'st-cat-' + c.id" :key="c.id" data-hm="cat-items" :data-id="c.id">
        <h2>{{ c.name }}</h2>
        <div class="st-grid" :style="{ '--cols': columns }">
          <article v-for="it in c.items" :key="it.id" class="st-item" :class="{ off: !it.available }" data-hm="item" :data-id="it.id" @click="openItem(it.id)">
            <HmImg :src="it.image" :alt="it.name" ratio="4/3" />
            <h3>{{ it.name }}</h3>
            <HmDealTag :item="it" />
            <div class="st-row"><HmMoney :value="it.price" /><HmAdd :item="it" /></div>
          </article>
        </div>
      </section>
    </main>

    <footer class="st-foot"><HmReportLink /></footer>
    <HmCartBar place="bottom" />
  </HmPage>
</template>

<style scoped>
.st { min-height: 100vh; background: var(--hm-bg); color: var(--hm-ink); font-family: var(--hm-font); padding-bottom: calc(96px + var(--tabs, 0px)); }
.st-head { display: flex; align-items: center; gap: 12px; padding: 16px; background: var(--hm-surface); border-bottom: 1px solid var(--hm-line); }
.st-head h1 { flex: 1; min-width: 0; font-size: 20px; overflow-wrap: anywhere; }
.st-logo { width: 48px; height: 48px; border-radius: var(--hm-radius); }
.st-cats { position: sticky; top: 0; z-index: 5; display: flex; gap: 8px; overflow-x: auto; padding: 10px 16px; background: var(--hm-bg); }
/* the header and the categories line up with the goods on a wide screen */
.st-head, .st-cats { padding-inline: max(16px, calc((100% - 1048px) / 2)); }
.st-cats button { flex: none; min-height: 40px; padding: 0 14px; border: 1px solid var(--hm-line); border-radius: 999px; background: var(--hm-surface); color: var(--hm-ink); font: inherit; cursor: pointer; }
.st-cats button.on { background: var(--hm-brand); border-color: var(--hm-brand); color: var(--hm-on-brand); }
.st-cats small { color: inherit; opacity: .8; }
.st-goods { padding: 0 16px; max-width: 1080px; margin: 0 auto; }
.st-goods section { scroll-margin-top: 64px; }
.st-goods h2 { font-size: 16px; margin: 18px 0 10px; }
.st-empty { color: var(--hm-muted); text-align: center; padding: 48px 0; }
.st-grid { display: grid; grid-template-columns: repeat(var(--cols), minmax(0, 1fr)); gap: calc(12px * var(--hm-density, 1)); }
.st-item { background: var(--hm-surface); border: 1px solid var(--hm-line); border-radius: var(--hm-radius); padding: 10px; cursor: pointer; display: flex; flex-direction: column; gap: 6px; min-width: 0; }
.st-item :deep(.hm-img) { width: 100%; border-radius: calc(var(--hm-radius) - 4px); }
.st-item h3 { font-size: 15px; font-weight: 600; overflow-wrap: anywhere; }
.st-item.off { opacity: .6; }
.st-row { display: flex; align-items: center; justify-content: space-between; gap: 8px; margin-top: auto; font-weight: 600; color: var(--hm-brand); }
.st-foot { text-align: center; padding: 24px 16px; color: var(--hm-muted); }
.st-foot :deep(button) { background: none; border: 0; color: inherit; text-decoration: underline; cursor: pointer; font: inherit; }
@media (min-width: 768px) { .st-grid { grid-template-columns: repeat(calc(var(--cols) * 2), minmax(0, 1fr)); } }
@media (prefers-reduced-motion: reduce) { .st-cats button { transition: none; } }
</style>

<script setup lang="ts">
// The goods (block "goods", required): the categories to jump between and
// every category's goods with their prices, offers, "+" and sold out, in
// one or two a row (the page's setting columns).
import { computed, ref } from 'vue'
import { openItem, t, useCatalog, useSettings, HmAdd, HmDealTag, HmImg, HmMoney, type PageSection } from '@hm/theme'

// every block is handed its section; one that does not take it gets it
// written on its element as an attribute (review 21f1e0c F15-10)
defineProps<{ section: PageSection }>()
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
  <div class="st-block">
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
  </div>
</template>

<style scoped>
.st-cats { position: sticky; top: var(--hm-top, 0px); z-index: 5; display: flex; gap: 8px; overflow-x: auto; padding: 10px max(16px, calc((100% - var(--hm-page-w)) / 2)); background: var(--hm-bg); }
.st-cats button { flex: none; min-height: 40px; padding: 0 14px; border: 1px solid var(--hm-line); border-radius: 999px; background: var(--hm-surface); color: var(--hm-ink); font: inherit; cursor: pointer; }
.st-cats button.on { background: var(--hm-brand); border-color: var(--hm-brand); color: var(--hm-on-brand); }
.st-cats small { color: inherit; opacity: .8; }
.st-goods { padding: 0 16px; max-width: calc(var(--hm-page-w) + 32px); margin: 0 auto; }
.st-goods section { scroll-margin-top: calc(64px + var(--hm-top, 0px)); }
.st-goods h2 { font-size: 16px; margin: 18px 0 10px; }
.st-empty { color: var(--hm-muted); text-align: center; padding: 48px 0; }
.st-grid { display: grid; grid-template-columns: repeat(var(--cols), minmax(0, 1fr)); gap: calc(12px * var(--hm-density, 1)); }
.st-item { background: var(--hm-surface); border: 1px solid var(--hm-line); border-radius: var(--hm-radius); padding: 10px; cursor: pointer; display: flex; flex-direction: column; gap: 6px; min-width: 0; }
.st-item :deep(.hm-img) { width: 100%; border-radius: calc(var(--hm-radius) - 4px); }
.st-item h3 { font-size: 15px; font-weight: 600; overflow-wrap: anywhere; }
.st-item.off { opacity: .6; }
.st-row { display: flex; align-items: center; justify-content: space-between; gap: 8px; margin-top: auto; font-weight: 600; color: var(--hm-brand); }
@media (min-width: 768px) { .st-grid { grid-template-columns: repeat(calc(var(--cols) * 2), minmax(0, 1fr)); } }
@media (min-width: 1600px) { .st-grid { grid-template-columns: repeat(calc(var(--cols) * 2 + 1), minmax(0, 1fr)); } }
@media (prefers-reduced-motion: reduce) { .st-cats button { transition: none; } }
</style>

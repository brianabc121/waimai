<script setup lang="ts">
// The owner's picks (block "picks"): the goods the owner chose (items), else
// a category's (category), else the best sellers, at most `count` of them,
// in a strip that scrolls sideways.
import { computed } from 'vue'
import { openItem, t, useCatalog, HmAdd, HmImg, HmMoney, type PageSection, type ThemeItem } from '@hm/theme'

const props = defineProps<{ section: PageSection }>()
const catalog = useCatalog()
const s = computed(() => props.section.settings)
const count = computed(() => Number(s.value.count) || 4)
const goods = computed<ThemeItem[]>(() => {
  const chosen = catalog.pick(s.value.items)
  if (chosen.length) return chosen.slice(0, count.value)
  const cat = catalog.category(s.value.category)
  const all = cat ? cat.items : catalog.categories.flatMap(c => c.items)
  return [...all].filter(i => i.available).sort((a, b) => b.sold - a.sold).slice(0, count.value)
})
const title = computed(() => String(s.value.title || '') || t('starter.picks.title'))
</script>

<template>
  <section v-if="goods.length" class="st-picks">
    <h2>{{ title }}</h2>
    <div class="st-strip">
      <article v-for="it in goods" :key="it.id" class="st-pick" data-hm="item" :data-id="it.id" @click="openItem(it.id)">
        <HmImg :src="it.image" :alt="it.name" ratio="1" />
        <h3>{{ it.name }}</h3>
        <div class="st-row"><HmMoney :value="it.price" /><HmAdd :item="it" /></div>
      </article>
    </div>
  </section>
</template>

<style scoped>
.st-picks { max-width: calc(var(--hm-page-w) + 32px); margin: 0 auto; padding: 0 16px; }
.st-picks h2 { font-size: 16px; margin: 18px 0 10px; }
.st-strip { display: flex; gap: calc(12px * var(--hm-density, 1)); overflow-x: auto; padding-bottom: 6px; }
.st-pick { flex: none; width: 150px; background: var(--hm-surface); border: 1px solid var(--hm-line); border-radius: var(--hm-radius); padding: 8px; cursor: pointer; display: flex; flex-direction: column; gap: 6px; }
.st-pick :deep(.hm-img) { width: 100%; border-radius: calc(var(--hm-radius) - 4px); }
.st-pick h3 { font-size: 14px; font-weight: 600; overflow-wrap: anywhere; }
.st-row { display: flex; align-items: center; justify-content: space-between; gap: 6px; margin-top: auto; font-weight: 600; color: var(--hm-brand); }
</style>

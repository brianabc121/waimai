<script setup lang="ts">
// The signature goods (block "signature"): the goods the owner chose, else
// the best sellers with pictures, as big pictures: in a row that scrolls
// sideways on a phone, side by side on a computer.
import { computed } from 'vue'
import { openItem, t, useCatalog, HmAdd, HmImg, HmMoney, type PageSection, type ThemeItem } from '@hm/theme'

const props = defineProps<{ section: PageSection }>()
const catalog = useCatalog()
const s = computed(() => props.section.settings)
const count = computed(() => Number(s.value.count) || 3)
const goods = computed<ThemeItem[]>(() => {
  const chosen = catalog.pick(s.value.items)
  if (chosen.length) return chosen.slice(0, count.value)
  return catalog.categories.flatMap(c => c.items).filter(i => i.available && i.image).sort((a, b) => b.sold - a.sold).slice(0, count.value)
})
const title = computed(() => String(s.value.title || '') || t('story.signature.title'))
</script>

<template>
  <section v-if="goods.length" class="sy-sig">
    <h2>{{ title }}</h2>
    <div class="sy-strip">
      <article v-for="it in goods" :key="it.id" class="sy-one" :class="{ off: !it.available }" data-hm="item" :data-id="it.id" @click="openItem(it.id)">
        <HmImg :src="it.image" :alt="it.name" ratio="4/3" />
        <h3><button type="button" @click.stop="openItem(it.id)">{{ it.name }}</button></h3>
        <p v-if="it.description">{{ it.description }}</p>
        <div class="sy-row"><HmMoney class="sy-price" :value="it.price" /><HmAdd :item="it" /></div>
      </article>
    </div>
  </section>
</template>

<style scoped>
.sy-sig { max-width: calc(var(--hm-page-w) + 40px); margin: 0 auto; padding: calc(36px * var(--hm-density, 1)) 20px 0; }
.sy-sig h2 { margin: 0 0 16px; font-size: clamp(24px, 5.5vw, 32px); font-weight: 600; overflow-wrap: anywhere; }
.sy-strip { display: flex; gap: 16px; overflow-x: auto; padding-bottom: 8px; scroll-snap-type: x mandatory; }
.sy-one { flex: none; width: min(78vw, 340px); scroll-snap-align: start; display: flex; flex-direction: column; gap: 6px; cursor: pointer; min-width: 0; }
.sy-one :deep(.hm-img) { width: 100%; border-radius: var(--hm-radius); }
.sy-one h3 { margin: 6px 0 0; font-size: 18px; font-weight: 600; }
.sy-one h3 button { padding: 0; border: 0; background: none; color: inherit; font: inherit; text-align: start; cursor: pointer; overflow-wrap: anywhere; }
.sy-one p { margin: 0; color: var(--hm-muted); font-size: 14px; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.sy-row { display: flex; align-items: center; justify-content: space-between; gap: 8px; margin-top: auto; }
.sy-price { font-size: 17px; font-weight: 600; color: var(--hm-brand); font-variant-numeric: tabular-nums; }
.sy-one.off { opacity: .6; }
@media (min-width: 900px) { .sy-strip { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); overflow: visible; } .sy-one { width: auto; } }
@media (min-width: 1600px) { .sy-strip { grid-template-columns: repeat(auto-fit, minmax(380px, 1fr)); gap: 24px; } }
</style>

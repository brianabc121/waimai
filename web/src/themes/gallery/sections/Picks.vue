<script setup lang="ts">
// The owner's picks (block "picks"): the goods the owner chose, else the
// best sellers, in big pictures in a row that scrolls sideways.
import { computed } from 'vue'
import { t, useCatalog, useSettings, type PageSection, type ThemeItem } from '@hm/theme'
import Card from '../Card.vue'

const props = defineProps<{ section: PageSection }>()
const catalog = useCatalog()
const settings = useSettings()
const shape = computed(() => settings.value.shape === 'tall' ? 'tall' : 'square')
const s = computed(() => props.section.settings)
const count = computed(() => Number(s.value.count) || 6)
const goods = computed<ThemeItem[]>(() => {
  const chosen = catalog.pick(s.value.items)
  if (chosen.length) return chosen.slice(0, count.value)
  return catalog.categories.flatMap(c => c.items).filter(i => i.available && i.image).sort((a, b) => b.sold - a.sold).slice(0, count.value)
})
const title = computed(() => String(s.value.title || '') || t('gallery.picks.title'))
</script>

<template>
  <section v-if="goods.length" class="gl-picks">
    <h2>{{ title }}</h2>
    <div class="gl-strip">
      <Card v-for="it in goods" :key="it.id" class="gl-one" :item="it" :shape="shape" />
    </div>
  </section>
</template>

<style scoped>
.gl-picks { max-width: calc(var(--hm-page-w) + 32px); margin: 0 auto; padding: 0 16px; }
.gl-picks h2 { font-size: 18px; margin: 20px 0 10px; overflow-wrap: anywhere; }
.gl-strip { display: flex; gap: calc(12px * var(--hm-density, 1)); overflow-x: auto; padding-bottom: 6px; scroll-snap-type: x mandatory; }
.gl-one { flex: none; width: min(46vw, 220px); scroll-snap-align: start; }
@media (min-width: 1600px) { .gl-one { width: 260px; } }
</style>

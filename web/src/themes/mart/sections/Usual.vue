<script setup lang="ts">
// The customer's usual buys (block "usual"): what they added most on this device.
import { computed } from 'vue'
import { t, useCatalog, type PageSection, type ThemeItem } from '@hm/theme'
import Shelf from '../Shelf.vue'
import { shop } from '../state'

defineProps<{ section: PageSection }>()
const catalog = useCatalog()
const usual = computed<ThemeItem[]>(() => {
  const here = new Map(catalog.categories.flatMap(c => c.items).map(i => [i.id, i]))
  return [...shop.counts].sort((a, b) => b[1] - a[1]).map(([id]) => here.get(id)).filter((i): i is ThemeItem => !!i && i.available).slice(0, 12)
})
</script>

<template>
  <Shelf :title="t('mart.usual.title')" :items="usual" />
</template>

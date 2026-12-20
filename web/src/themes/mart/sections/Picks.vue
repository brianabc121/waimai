<script setup lang="ts">
// The owner's shelf (block "picks", up to three): the goods the owner chose,
// else a category's; "all" goes to the category.
import { computed } from 'vue'
import { t, useCatalog, type PageSection, type ThemeItem } from '@hm/theme'
import Shelf from '../Shelf.vue'
import { toCategory } from '../state'

const props = defineProps<{ section: PageSection }>()
const catalog = useCatalog()
const s = computed(() => props.section.settings)
const cat = computed(() => catalog.category(s.value.category))
const goods = computed<ThemeItem[]>(() => {
  const chosen = catalog.pick(s.value.items)
  return (chosen.length ? chosen : cat.value?.items ?? []).slice(0, 24)
})
const title = computed(() => String(s.value.title || '') || cat.value?.name || t('mart.picks.title'))
</script>

<template>
  <Shelf :title="title" :items="goods" :more="cat ? t('mart.n', { n: cat.items.length }) : ''" @more="cat && toCategory(cat.id)" />
</template>

<script setup lang="ts">
// Today's deals (block "deals"): the goods with an offer of their own now.
import { computed } from 'vue'
import { t, useCatalog, useDeals, type PageSection, type ThemeItem } from '@hm/theme'
import Shelf from '../Shelf.vue'

const props = defineProps<{ section: PageSection }>()
const catalog = useCatalog()
const deals = useDeals()
const dealt = computed<ThemeItem[]>(() => catalog.categories.flatMap(c => c.items).filter(i => i.available && deals.itemDeal(i.id)))
const title = computed(() => String(props.section.settings.title || '') || t('mart.deals.title'))
</script>

<template>
  <Shelf :title="title" :mark="t('mart.deals.mark')" :items="dealt.slice(0, 24)" />
</template>

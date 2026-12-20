<script setup lang="ts">
// An item's offers as one tag (推荐): its dish promotion, what comes with it, its limits.
import { computed } from 'vue'
import { useDeals } from '../index'
import type { ThemeItem } from '../types'

const props = defineProps<{ item: ThemeItem }>()
const deals = useDeals()
const text = computed(() => deals.tags(props.item.id).join(' · '))
</script>

<template>
  <span v-if="text" class="hm-deal" data-testid="dish-deal">{{ text }}</span>
</template>

<style scoped>
.hm-deal { display: inline-block; width: fit-content; padding: 0 6px; border: 1px solid var(--hm-accent, #c2410c); border-radius: 4px; color: var(--hm-accent, #c2410c); font-size: 11px; line-height: 16px; }
</style>

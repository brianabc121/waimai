<script setup lang="ts">
// One good as a small card: its picture, its name in two lines, the line
// about it (its size: 1 L, 12 pieces), its offer as a tag, its price and
// "+" (the stepper goes under the price when the card is narrow). A good
// with no picture shows its name's first letter.
import { computed } from 'vue'
import { openItem, HmAdd, HmDealTag, HmImg, HmMoney, type ThemeItem } from '@hm/theme'

const props = defineProps<{ item: ThemeItem }>()
const initial = computed(() => Array.from(props.item.name.trim())[0] ?? '')
</script>

<template>
  <article class="mt-card" :class="{ off: !item.available }" data-hm="item" :data-id="item.id" @click="openItem(item.id)">
    <div class="mt-pic">
      <HmImg v-if="item.image" :src="item.image" :alt="item.name" ratio="1" />
      <span v-else class="mt-none" aria-hidden="true">{{ initial }}</span>
    </div>
    <h3><button type="button" @click.stop="openItem(item.id)">{{ item.name }}</button></h3>
    <p v-if="item.description" class="mt-spec">{{ item.description }}</p>
    <HmDealTag :item="item" />
    <div class="mt-foot"><HmMoney class="mt-price" :value="item.price" /><HmAdd class="mt-add" :item="item" /></div>
  </article>
</template>

<style scoped>
.mt-card { display: flex; flex-direction: column; gap: 3px; min-width: 0; cursor: pointer; }
.mt-pic { border-radius: var(--hm-radius); overflow: hidden; background: var(--hm-surface); border: 1px solid var(--hm-line); }
.mt-pic > :deep(.hm-img) { display: block; width: 100%; }
.mt-none { display: grid; place-items: center; aspect-ratio: 1; color: var(--hm-brand); font-size: 32px; font-weight: 700; background: var(--hm-bg); }
.mt-foot { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 4px; margin-top: auto; }
.mt-add { gap: 6px; margin-inline-start: auto; }
.mt-add :deep(.hm-step) { width: 30px; height: 30px; font-size: 18px; }
.mt-add :deep(.hm-choose) { height: 30px; padding: 0 10px; font-size: 13px; }
.mt-card h3 { margin: 4px 0 0; font-size: 14px; font-weight: 600; line-height: 1.35; }
.mt-card h3 button { display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; overflow-wrap: anywhere; padding: 0; border: 0; background: none; color: inherit; font: inherit; text-align: start; cursor: pointer; }
.mt-spec { margin: 0; font-size: 12px; color: var(--hm-muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.mt-card :deep(.hm-deal) { max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.mt-price { font-size: 16px; font-weight: 700; color: var(--hm-ink); font-variant-numeric: tabular-nums; }
.mt-card.off .mt-pic > :deep(.hm-img), .mt-card.off h3 { opacity: .6; }
</style>

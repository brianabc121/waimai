<script setup lang="ts">
// One good as a big picture card for a finger on a tablet: the picture
// (the name's first letter when it has none), the name, a line about it,
// its offer, its price and a big "+".
import { computed } from 'vue'
import { openItem, HmAdd, HmDealTag, HmImg, HmMoney, type ThemeItem } from '@hm/theme'

const props = defineProps<{ item: ThemeItem }>()
const initial = computed(() => Array.from(props.item.name.trim())[0] ?? '')
</script>

<template>
  <article class="tb-card" :class="{ off: !item.available }" data-hm="item" :data-id="item.id" @click="openItem(item.id)">
    <div class="tb-pic">
      <HmImg v-if="item.image" :src="item.image" :alt="item.name" ratio="4/3" />
      <span v-else class="tb-none" aria-hidden="true">{{ initial }}</span>
    </div>
    <div class="tb-info">
      <h3><button type="button" @click.stop="openItem(item.id)">{{ item.name }}</button></h3>
      <p v-if="item.description" class="tb-desc">{{ item.description }}</p>
      <HmDealTag :item="item" />
      <div class="tb-foot"><HmMoney class="tb-price" :value="item.price" /><HmAdd :item="item" /></div>
    </div>
  </article>
</template>

<style scoped>
.tb-card { display: flex; flex-direction: column; min-width: 0; overflow: hidden; border-radius: var(--hm-radius); background: var(--hm-surface); box-shadow: 0 1px 3px rgba(0, 0, 0, .06); cursor: pointer; }
.tb-card.off { opacity: .6; }
.tb-pic { background: var(--hm-bg); }
.tb-pic > :deep(.hm-img) { display: block; width: 100%; }
.tb-none { display: grid; place-items: center; aspect-ratio: 4 / 3; color: var(--hm-brand); font-size: 40px; font-weight: 700; }
.tb-info { flex: 1; display: flex; flex-direction: column; gap: 4px; padding: 10px 12px 12px; }
.tb-info h3 { margin: 0; font-size: 17px; line-height: 1.35; }
.tb-info h3 button { padding: 0; border: 0; background: none; color: var(--hm-ink); font: inherit; font-weight: 700; text-align: start; cursor: pointer; overflow-wrap: anywhere; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.tb-desc { margin: 0; color: var(--hm-muted); font-size: 13px; line-height: 1.4; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tb-foot { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 8px; margin-top: auto; padding-top: 6px; }
.tb-price { color: var(--hm-ink); font-size: 20px; font-weight: 800; }
/* big enough for a finger */
.tb-foot :deep(.hm-step) { width: 44px; height: 44px; font-size: 22px; }
.tb-foot :deep(.hm-choose) { height: 44px; padding: 0 16px; }
</style>

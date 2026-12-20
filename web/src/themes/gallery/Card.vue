<script setup lang="ts">
// One good as a big picture: its offer on the picture's corner, its name,
// price and "+" under it. A good with no picture gets a block of the
// scheme's colours with its name's first letter. shape: the picture square
// or taller than wide (the page's setting).
import { computed } from 'vue'
import { openItem, HmAdd, HmDealTag, HmImg, HmMoney, type ThemeItem } from '@hm/theme'

const props = defineProps<{ item: ThemeItem; shape: 'square' | 'tall'; eager?: boolean }>()
const ratio = computed(() => props.shape === 'tall' ? '3/4' : '1')
const initial = computed(() => Array.from(props.item.name.trim())[0] ?? '')
</script>

<template>
  <article class="gl-card" :class="{ off: !item.available }" data-hm="item" :data-id="item.id" @click="openItem(item.id)">
    <div class="gl-pic">
      <HmImg v-if="item.image" :src="item.image" :alt="item.name" :ratio="ratio" :eager="eager" />
      <span v-else class="gl-none" :style="{ aspectRatio: ratio }" aria-hidden="true">{{ initial }}</span>
      <HmDealTag class="gl-tag" :item="item" />
    </div>
    <div class="gl-body">
      <h3><button type="button" class="gl-name" @click.stop="openItem(item.id)">{{ item.name }}</button></h3>
      <div class="gl-row"><HmMoney class="gl-price" :value="item.price" /><HmAdd :item="item" /></div>
    </div>
  </article>
</template>

<style scoped>
.gl-card { display: flex; flex-direction: column; min-width: 0; background: var(--hm-surface); border: 1px solid var(--hm-line); border-radius: var(--hm-radius); overflow: hidden; cursor: pointer; }
.gl-pic { position: relative; }
.gl-pic > :deep(.hm-img), .gl-none { display: block; width: 100%; }
.gl-none { display: grid; place-items: center; background: var(--hm-bg); color: var(--hm-brand); font-size: 44px; font-weight: 700; }
.gl-tag { position: absolute; top: 8px; inset-inline-start: 8px; max-width: calc(100% - 16px); overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
  background: var(--hm-surface); border-radius: 999px; padding: 2px 8px; font-weight: 600; }
.gl-body { display: flex; flex-direction: column; gap: 8px; padding: calc(10px * var(--hm-density, 1)) 12px 12px; flex: 1; }
.gl-body h3 { margin: 0; font-size: 15px; font-weight: 600; line-height: 1.35; }
.gl-name { display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; overflow-wrap: anywhere; padding: 0; border: 0; background: none; color: inherit; font: inherit; text-align: start; cursor: pointer; }
.gl-row { display: flex; align-items: center; justify-content: space-between; gap: 6px; margin-top: auto; flex-wrap: wrap; }
.gl-price { font-size: 17px; font-weight: 700; color: var(--hm-ink); font-variant-numeric: tabular-nums; }
.gl-row :deep(.hm-plus) { width: 38px; height: 38px; font-size: 22px; }
.gl-row :deep(.hm-step) { width: 34px; height: 34px; }
.gl-card.off { opacity: .62; }
</style>

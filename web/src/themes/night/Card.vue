<script setup lang="ts">
// One good as a dark card: its picture on the start side (the name's first
// letter when it has none) with "hot" over it for a best seller, its name,
// a line about it, its offer, its price glowing in the main colour and "+".
import { computed } from 'vue'
import { openItem, t, HmAdd, HmDealTag, HmImg, HmMoney, type ThemeItem } from '@hm/theme'

const props = defineProps<{ item: ThemeItem; hot?: boolean }>()
const initial = computed(() => Array.from(props.item.name.trim())[0] ?? '')
</script>

<template>
  <article class="nt-card" :class="{ off: !item.available }" data-hm="item" :data-id="item.id" @click="openItem(item.id)">
    <div class="nt-pic">
      <HmImg v-if="item.image" :src="item.image" :alt="item.name" ratio="1" />
      <span v-else class="nt-none" aria-hidden="true">{{ initial }}</span>
      <span v-if="hot" class="nt-hot">{{ t('night.hot_tag') }}</span>
    </div>
    <div class="nt-body">
      <h3><button type="button" @click.stop="openItem(item.id)">{{ item.name }}</button></h3>
      <p v-if="item.description" class="nt-desc">{{ item.description }}</p>
      <HmDealTag :item="item" />
      <div class="nt-foot"><HmMoney class="nt-price" :value="item.price" /><HmAdd :item="item" /></div>
    </div>
  </article>
</template>

<style scoped>
.nt-card { display: flex; gap: 12px; min-width: 0; padding: 10px; border: 1px solid var(--hm-line); border-radius: var(--hm-radius); background: var(--hm-surface); cursor: pointer; }
.nt-card.off { opacity: .6; }
.nt-pic { position: relative; flex: none; width: 104px; border-radius: calc(var(--hm-radius) - 4px); overflow: hidden; background: var(--hm-bg); align-self: flex-start; }
.nt-pic > :deep(.hm-img) { display: block; width: 100%; }
.nt-none { display: grid; place-items: center; aspect-ratio: 1; color: var(--hm-brand); font-size: 34px; font-weight: 800; text-shadow: 0 0 14px var(--hm-brand); }
.nt-hot { position: absolute; top: 6px; inset-inline-start: 6px; padding: 0 7px; border-radius: 6px; background: var(--hm-brand); color: var(--hm-on-brand); font-size: 12px; font-weight: 700; line-height: 20px; }
.nt-body { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 4px; }
.nt-body h3 { margin: 0; font-size: 16px; line-height: 1.35; }
.nt-body h3 button { padding: 0; border: 0; background: none; color: var(--hm-ink); font: inherit; font-weight: 700; text-align: start; cursor: pointer; overflow-wrap: anywhere; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.nt-desc { margin: 0; color: var(--hm-muted); font-size: 13px; line-height: 1.4; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.nt-foot { display: flex; align-items: center; justify-content: space-between; gap: 8px; margin-top: auto; padding-top: 4px; flex-wrap: wrap; }
.nt-price { color: var(--hm-brand); font-size: 19px; font-weight: 800; text-shadow: 0 0 12px color-mix(in srgb, var(--hm-brand) 45%, transparent); }
.nt-foot :deep(.hm-plus) { box-shadow: 0 0 12px color-mix(in srgb, var(--hm-brand) 55%, transparent); }
</style>

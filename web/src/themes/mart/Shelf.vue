<script setup lang="ts">
// A shelf: a title, maybe a mark and a count, and small cards in a row that
// scrolls sideways. Nothing while the customer searches, nor when empty.
import type { ThemeItem } from '@hm/theme'
import Card from './Card.vue'
import { shop } from './state'

defineProps<{ title: string; items: ThemeItem[]; mark?: string; more?: string }>()
defineEmits<{ more: [] }>()
</script>

<template>
  <section v-if="items.length && !shop.q.trim()" class="mt-shelf">
    <div class="mt-top">
      <h2><span v-if="mark" class="mt-mark">{{ mark }}</span>{{ title }}</h2>
      <button v-if="more" type="button" class="mt-more" @click="$emit('more')">{{ more }} ›</button>
    </div>
    <div class="mt-row">
      <Card v-for="it in items" :key="it.id" class="mt-one" :item="it" />
    </div>
  </section>
</template>

<style scoped>
.mt-shelf { margin-top: 10px; padding: 14px 0 12px; background: var(--hm-surface); }
.mt-top { display: flex; align-items: center; gap: 8px; padding: 0 16px 10px; }
.mt-top h2 { flex: 1; min-width: 0; margin: 0; font-size: 17px; overflow-wrap: anywhere; }
.mt-mark { display: inline-block; margin-inline-end: 8px; padding: 0 6px; border-radius: 6px; background: var(--hm-bg); color: var(--hm-accent); font-size: 13px; line-height: 22px; vertical-align: 2px; }
.mt-more { flex: none; min-height: 32px; border: 0; background: none; color: var(--hm-muted); font: inherit; font-size: 13px; cursor: pointer; }
.mt-row { display: flex; gap: 10px; overflow-x: auto; padding: 0 16px 4px; scrollbar-width: none; }
.mt-row::-webkit-scrollbar { display: none; }
.mt-one { flex: none; width: 124px; }
@media (min-width: 768px) { .mt-one { width: 148px; } }
@media (min-width: 1600px) { .mt-one { width: 176px; } }
</style>

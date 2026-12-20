<script setup lang="ts">
// The categories as a grid of round pictures (block "cats"): each the
// picture of its first good that has one, else its first letter; ten at
// first, the rest behind "all categories".
import { computed, ref } from 'vue'
import { t, useCatalog, HmImg, type PageSection } from '@hm/theme'
import { shop, toCategory } from '../state'

defineProps<{ section: PageSection }>()
const catalog = useCatalog()
const all = ref(false)
const FIRST = 10
const tiles = computed(() => (all.value ? catalog.categories : catalog.categories.slice(0, FIRST)).map(c => ({
  id: c.id, name: c.name, picture: c.items.find(i => i.image)?.image ?? '', initial: Array.from(c.name.trim())[0] ?? '' })))
</script>

<template>
  <section v-if="catalog.categories.length > 1 && !shop.q.trim()" class="mt-cats">
    <div class="mt-grid">
      <button v-for="c in tiles" :key="c.id" type="button" class="mt-tile" @click="toCategory(c.id)">
        <HmImg v-if="c.picture" class="mt-icon" :src="c.picture" alt="" ratio="1" />
        <span v-else class="mt-icon mt-letter" aria-hidden="true">{{ c.initial }}</span>
        <span class="mt-name">{{ c.name }}</span>
      </button>
    </div>
    <button v-if="catalog.categories.length > FIRST" type="button" class="mt-all" @click="all = !all">{{ all ? t('mart.cats.less') : t('mart.cats.all', { n: catalog.categories.length }) }}</button>
  </section>
</template>

<style scoped>
.mt-cats { padding: 14px 12px 8px; background: var(--hm-surface); }
.mt-grid { display: grid; grid-template-columns: repeat(5, minmax(0, 1fr)); gap: 12px 6px; }
.mt-tile { display: flex; flex-direction: column; align-items: center; gap: 6px; min-width: 0; padding: 2px; border: 0; background: none; color: var(--hm-ink); font: inherit; cursor: pointer; }
.mt-icon { width: 56px; height: 56px; border-radius: 18px; object-fit: cover; background: var(--hm-bg); }
.mt-letter { display: grid; place-items: center; color: var(--hm-brand); font-size: 22px; font-weight: 700; }
.mt-name { max-width: 100%; font-size: 13px; line-height: 1.3; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.mt-all { display: block; margin: 10px auto 0; min-height: 34px; padding: 0 16px; border: 1px solid var(--hm-line); border-radius: 999px; background: var(--hm-bg); color: var(--hm-ink); font: inherit; font-size: 13px; cursor: pointer; }
@media (min-width: 768px) { .mt-grid { grid-template-columns: repeat(10, minmax(0, 1fr)); } }
</style>

<script setup lang="ts">
// The listings in columns, each going to the shorter column so that the
// order (nearest, newest) reads left to right, top to bottom. Two columns on
// a phone, three on a tablet, four to six on a computer (5 at 1440, 4 at
// 1024): by the room the list has, not the window (docs/PLAZA_PC_DESIGN.md §21).
// list: the name of the list they are, which a listing's page goes along (listOrder.ts).
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { coverRatio, type ListingCard } from '../../market'
import ListingItem from './ListingItem.vue'

const props = defineProps<{ items: ListingCard[]; seller?: boolean; list?: string }>()
const el = ref<HTMLElement | null>(null)
const width = ref(typeof window === 'undefined' ? 390 : window.innerWidth)
let ro: ResizeObserver | null = null
onMounted(() => {
  if (el.value) width.value = el.value.clientWidth
  if ('ResizeObserver' in window && el.value) {
    // kept out of sight it has no width: the columns stay as they are (PlazaCards)
    ro = new ResizeObserver(es => { width.value = es[0].contentRect.width || width.value })
    ro.observe(el.value)
  }
})
onBeforeUnmount(() => ro?.disconnect())
const n = computed(() => width.value >= 1400 ? 6 : width.value >= 1100 ? 5 : width.value >= 840 ? 4 : width.value >= 600 ? 3 : 2)
const cols = computed(() => {
  const out: ListingCard[][] = Array.from({ length: n.value }, () => [])
  const h = new Array(n.value).fill(0)
  for (const it of props.items) {
    let i = 0
    for (let k = 1; k < n.value; k++) if (h[k] < h[i] - 0.01) i = k
    out[i].push(it)
    h[i] += 1 / coverRatio(it.cover) + 0.6 // the cover, then the words under it
  }
  return out
})
</script>

<template>
  <div ref="el" class="grid" :style="{ gridTemplateColumns: `repeat(${n}, minmax(0, 1fr))` }" data-testid="listing-grid">
    <div v-for="(c, i) in cols" :key="i" class="col">
      <ListingItem v-for="it in c" :key="it.id" :item="it" :seller="seller" :list="list" />
    </div>
  </div>
</template>

<style scoped>
.grid { display: grid; gap: 10px; align-items: start; }
@media (min-width: 1024px) { .grid { gap: 14px; } }
.col { min-width: 0; }
</style>

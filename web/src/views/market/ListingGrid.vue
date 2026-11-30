<script setup lang="ts">
// The listings in columns, each going to the shorter column so that the
// order (nearest, newest) reads left to right, top to bottom. Two columns on
// a phone, three on a tablet, four on a wide screen.
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { coverRatio, type ListingCard } from '../../market'
import ListingItem from './ListingItem.vue'

const props = defineProps<{ items: ListingCard[]; seller?: boolean }>()
const width = ref(typeof window === 'undefined' ? 390 : window.innerWidth)
const onResize = () => { width.value = window.innerWidth }
onMounted(() => window.addEventListener('resize', onResize))
onBeforeUnmount(() => window.removeEventListener('resize', onResize))
const n = computed(() => width.value >= 1100 ? 4 : width.value >= 768 ? 3 : 2)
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
  <div class="grid" :style="{ gridTemplateColumns: `repeat(${n}, minmax(0, 1fr))` }" data-testid="listing-grid">
    <div v-for="(c, i) in cols" :key="i" class="col">
      <ListingItem v-for="it in c" :key="it.id" :item="it" :seller="seller" />
    </div>
  </div>
</template>

<style scoped>
.grid { display: grid; gap: 10px; align-items: start; }
.col { min-width: 0; }
</style>

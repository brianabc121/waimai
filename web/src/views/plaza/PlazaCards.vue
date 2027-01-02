<script setup lang="ts">
// The plaza's waterfall (docs/FEED_PLAZA_DESIGN.md §7.3): two columns on a
// phone, three on an iPad, four or five on a computer. Each card goes under the
// column that is shortest so far, in the order of the list, so cards added
// at the end never move the ones above.
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { coverOf } from '../../plaza'
import type { FeedPost } from '../../posts'
import PlazaCard from './PlazaCard.vue'

// far: the cards past the city's circle (docs/PLAZA_RADIUS_DESIGN.md §6.4);
// reco: the cards of "推荐", which take "不感兴趣" (PlazaCard); list: the name
// of the list they are, which a post's page goes along (listOrder.ts)
const props = defineProps<{ posts: FeedPost[]; src?: 'plaza' | 'person'; far?: boolean; reco?: boolean; list?: string }>()
const el = ref<HTMLElement | null>(null)
const width = ref(window.innerWidth)
let ro: ResizeObserver | null = null
onMounted(() => {
  if (el.value) width.value = el.value.clientWidth
  if ('ResizeObserver' in window && el.value) {
    // kept out of sight while a post is looked at, it has no width: the
    // columns stay as they are, or the way back would find the list elsewhere
    ro = new ResizeObserver(es => { width.value = es[0].contentRect.width || width.value })
    ro.observe(el.value)
  }
})
onBeforeUnmount(() => ro?.disconnect())

// by the room the list has, not the window: on a computer the list has the
// whole width, 5 at 1440 and 4 at 1024 (docs/PLAZA_PC_DESIGN.md §21); under a
// post on a wide screen 6 (docs/POST_PAGE_DESIGN.md §3)
const n = computed(() => width.value >= 1400 ? 6 : width.value >= 1100 ? 5 : width.value >= 840 ? 4 : width.value >= 600 ? 3 : 2)
// a card's height, in widths of a column: the picture, or the cream of text, and the lines under it
const tall = (p: FeedPost) => {
  const c = coverOf(p)
  return (c ? 1 / c.ratio + (p.body ? 0.42 : 0.2) : 0.62 + Math.min(1, p.body.length / 60) * 0.3) + (p.area ? 0.1 : 0)
}
const cols = computed(() => {
  const out: FeedPost[][] = Array.from({ length: n.value }, () => [])
  const h = Array(n.value).fill(0)
  for (const p of props.posts) {
    const i = h.indexOf(Math.min(...h))
    out[i].push(p)
    h[i] += tall(p) + 0.06
  }
  return out
})
</script>

<template>
  <div ref="el" class="pcols" :style="{ gridTemplateColumns: `repeat(${n}, minmax(0, 1fr))` }" data-testid="plaza-cards">
    <div v-for="(c, i) in cols" :key="i" class="pcol">
      <PlazaCard v-for="p in c" :key="p.id" :post="p" :src="src" :far="far" :reco="reco" :list="list" />
    </div>
  </div>
</template>

<style scoped>
.pcols { display: grid; gap: 8px; align-items: start; }
/* one column no wider than its share: a long line that may not wrap is cut, not the card widened */
.pcol { display: grid; grid-template-columns: minmax(0, 1fr); gap: 8px; align-content: start; min-width: 0; }
@media (min-width: 768px) { .pcols, .pcol { gap: 14px; } }
</style>

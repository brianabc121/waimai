<script setup lang="ts">
// "更多推荐" under a listing on an iPad or a computer (docs/POST_PAGE_DESIGN.md
// §8), as under a post: the same kind of thing for sale in the city, the
// nearest first, then the nearest of any kind; two rows of the channel's cards.
import { ref, watch } from 'vue'
import { t } from '../../i18n'
import { mall } from '../../mall'
import { listings, type ListingCard } from '../../market'
import { chosenCity } from '../../plaza'
import ListingGrid from './ListingGrid.vue'

const props = defineProps<{ id: number; cat: string }>()
const SHOWN = 12
const list = ref<ListingCard[]>([])
// the listing changes under the page: an answer for the old one is dropped
let seq = 0
watch(() => props.id, async id => {
  const n = ++seq
  list.value = []
  try {
    const city = await chosenCity().catch(() => null), l = mall.loc
    const ask = { lat: l?.lat ?? undefined, lng: l?.lng ?? undefined, tab: 'near', km: city || l ? 0 : undefined, plaza: city?.id }
    const got = new Map<number, ListingCard>()
    for (const cat of [props.cat, '']) {
      if (got.size >= SHOWN) break
      const page = await listings({ ...ask, cat })
      if (n !== seq) return
      for (const x of page.listings) if (x.id !== id && !got.has(x.id)) got.set(x.id, x)
    }
    list.value = [...got.values()].slice(0, SHOWN)
  } catch { /* the page is the listing; it goes without them */ }
}, { immediate: true })
</script>

<template>
  <section v-if="list.length" class="lm" data-testid="more-listings">
    <h3>{{ t('fd.more_title') }}</h3>
    <ListingGrid :items="list" />
  </section>
</template>

<style scoped>
.lm { display: grid; gap: 14px; margin-top: 14px; min-width: 0; }
.lm h3 { margin: 0; font-size: 18px; font-weight: 700; color: #3b2a1f; }
</style>

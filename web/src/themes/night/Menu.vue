<script setup lang="ts">
// Every good, for the store page and the table's page alike: the
// categories as neon chips that stay at the top (the best sellers first,
// unless the owner turned them off), each category's goods as dark cards.
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { onShowCategory, t, useCatalog, useSettings, useSight, type ThemeItem } from '@hm/theme'
import Card from './Card.vue'

const catalog = useCatalog()
const settings = useSettings()
// the best sellers: up to six that sold, most first (three or more, or none)
const hot = computed<ThemeItem[]>(() => {
  if (settings.value.hot === false) return []
  const once = new Set<number>()
  const sold = catalog.categories.flatMap(c => c.items).filter(i => i.available && i.sold > 0 && !once.has(i.id) && once.add(i.id))
  const top = sold.sort((a, b) => b.sold - a.sold).slice(0, 6)
  return top.length >= 3 ? top : []
})
const hotIds = computed(() => new Set(hot.value.slice(0, 3).map(i => i.id)))
const HOT = -1
const current = ref(0)
const row = ref<HTMLElement | null>(null)
function to(id: number) {
  current.value = id
  document.getElementById(id === HOT ? 'nt-hot' : 'nt-cat-' + id)?.scrollIntoView({ behavior: 'smooth', block: 'start' })
}
onShowCategory(id => nextTick(() => to(id)))
// keeps the chip of the category in view by scrolling its own row only:
// scrollIntoView would also move where Tab starts (Chrome 153) and the page
function showChip(row: HTMLElement | null | undefined, chip: HTMLElement | null | undefined) {
  if (!row || !chip) return
  const r = row.getBoundingClientRect(), c = chip.getBoundingClientRect()
  if (c.left < r.left) row.scrollLeft -= r.left - c.left + 8
  else if (c.right > r.right) row.scrollLeft += c.right - r.right + 8
}
// The category in sight is looked for under the platform's own bar, when the
// page has it on top: from a line inside the bar the category before the one
// tapped was still in sight, and its tab lit (review d70f746 F15+F16-5)
const sight = useSight(70, 70)
let seen: IntersectionObserver | null = null
onMounted(() => {
  current.value = hot.value.length ? HOT : catalog.categories[0]?.id ?? 0
  watchGroups()
})
function watchGroups() {
  seen?.disconnect()
  if (typeof IntersectionObserver === 'undefined') return
  seen = new IntersectionObserver(es => {
    const hit = es.filter(e => e.isIntersecting).sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top)[0]
    if (hit) current.value = Number((hit.target as HTMLElement).dataset.id)
  }, { rootMargin: sight.value })
  document.querySelectorAll('.nt-goods .nt-group').forEach(el => seen?.observe(el))
}
// the sections there are change (delivery to pickup, the store read again):
// the new ones are watched too, or their chip never lit (review 21f1e0c F15-15)
watch(() => [sight.value, hot.value.length > 0, ...catalog.categories.map(c => c.id)].join(), () => nextTick(watchGroups))
onBeforeUnmount(() => seen?.disconnect())
watch(current, id => showChip(row.value, row.value?.querySelector<HTMLElement>(`[data-chip="${id}"]`)))
</script>

<template>
  <div class="nt-menu">
    <nav v-if="catalog.categories.length" ref="row" class="nt-chips" :aria-label="t('night.cats')">
      <button v-if="hot.length" type="button" class="nt-chip" :class="{ on: current === HOT }" :data-chip="HOT" @click="to(HOT)">
        <svg viewBox="0 0 24 24" width="16" height="16" aria-hidden="true"><path d="M12 2c1 4 5 5.5 5 10.5A5 5 0 0 1 7 12.5c0-2 1-3.5 2-4.5.3 2 1.3 3 2.5 3C11 8 11 5 12 2Z" fill="currentColor" /></svg>{{ t('night.hot') }}</button>
      <button v-for="c in catalog.categories" :key="c.id" type="button" class="nt-chip" :class="{ on: current === c.id }" data-hm="cat" :data-id="c.id" :data-chip="c.id" @click="to(c.id)">
        {{ c.name }}<small v-if="c.required"> · {{ t('required') }}</small></button>
    </nav>
    <main id="nt-goods" class="nt-goods">
      <p v-if="!catalog.categories.length" class="nt-empty">{{ t('night.empty') }}</p>
      <section v-if="hot.length" id="nt-hot" class="nt-group" :data-id="HOT">
        <h2>{{ t('night.hot') }}</h2>
        <div class="nt-list"><Card v-for="it in hot" :key="it.id" :item="it" :hot="hotIds.has(it.id)" /></div>
      </section>
      <section v-for="c in catalog.categories" :id="'nt-cat-' + c.id" :key="c.id" class="nt-group" data-hm="cat-items" :data-id="c.id">
        <h2>{{ c.name }}<small v-if="c.required"> · {{ t('required') }}</small></h2>
        <div class="nt-list"><Card v-for="it in c.items" :key="it.id" :item="it" :hot="hotIds.has(it.id)" /></div>
      </section>
    </main>
  </div>
</template>

<style scoped>
.nt-chips { position: sticky; top: var(--hm-top, 0px); z-index: 5; display: flex; gap: 8px; overflow-x: auto; scrollbar-width: none; padding: 10px 16px; background: var(--hm-bg); }
.nt-chips::-webkit-scrollbar { display: none; }
.nt-chip { flex: none; display: inline-flex; align-items: center; gap: 4px; min-height: 38px; padding: 0 16px; border: 1px solid var(--hm-line); border-radius: 999px; background: var(--hm-surface); color: var(--hm-muted); font: inherit; font-size: 14px; cursor: pointer; white-space: nowrap; }
.nt-chip.on { border-color: var(--hm-accent); color: var(--hm-accent); box-shadow: 0 0 10px color-mix(in srgb, var(--hm-accent) 45%, transparent), inset 0 0 8px color-mix(in srgb, var(--hm-accent) 20%, transparent); font-weight: 700; }
.nt-chip small { font-size: 12px; }
.nt-goods { padding: 0 16px; }
.nt-group { scroll-margin-top: calc(64px + var(--hm-top, 0px)); padding-top: 8px; }
.nt-group h2 { margin: 10px 0 10px; font-size: 17px; letter-spacing: .02em; }
.nt-group h2 small { color: var(--hm-muted); font-size: 13px; font-weight: 500; }
.nt-list { display: grid; gap: 10px; }
.nt-empty { padding: 48px 0; text-align: center; color: var(--hm-muted); }
@media (min-width: 720px) { .nt-list { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
@media (min-width: 1600px) { .nt-list { grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 14px; } }
</style>

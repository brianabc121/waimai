<script setup lang="ts">
// Every good (block "goods", required): the categories in a row that stays
// at the top, each category's goods in small cards (three or two a row on a
// phone, more on wider screens), or what the customer searched for.
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { onShowCategory, t, useCatalog, useSettings, useSight, type PageSection, type ThemeCategory } from '@hm/theme'
import Card from '../Card.vue'
import { shop, toCategory } from '../state'

defineProps<{ section: PageSection }>()
const catalog = useCatalog()
const settings = useSettings()
const two = computed(() => settings.value.columns === '2')
const shown = computed<ThemeCategory[]>(() => {
  const s = shop.q.trim().toLowerCase()
  if (!s) return catalog.categories
  const named = new Set(catalog.search(s).flatMap(c => c.items.map(i => i.id)))
  return catalog.categories.map(c => ({ ...c, items: c.items.filter(i => named.has(i.id) || i.code.toLowerCase() === s) })).filter(c => c.items.length)
})
const current = ref(0)
const row = ref<HTMLElement | null>(null)
function go(id: number) { current.value = id; toCategory(id) }
onShowCategory(id => nextTick(() => go(id)))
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
const sight = useSight(60, 70)
let seen: IntersectionObserver | null = null
function watchCats() {
  seen?.disconnect()
  if (typeof IntersectionObserver === 'undefined') return
  seen = new IntersectionObserver(es => {
    const hit = es.filter(e => e.isIntersecting).sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top)[0]
    if (hit) current.value = Number((hit.target as HTMLElement).dataset.id)
  }, { rootMargin: sight.value })
  document.querySelectorAll('.mt-goods [data-hm="cat-items"]').forEach(el => seen!.observe(el))
}
onMounted(() => { current.value = catalog.categories[0]?.id ?? 0; watchCats() })
watch([shown, sight], () => nextTick(watchCats))
onBeforeUnmount(() => seen?.disconnect())
watch(current, id => showChip(row.value, row.value?.querySelector<HTMLElement>(`[data-hm="cat"][data-id="${id}"]`)))
</script>

<template>
  <div class="mt-all-goods">
    <nav v-if="catalog.categories.length" ref="row" class="mt-tabs" :aria-label="t('mart.cats')">
      <button v-for="c in catalog.categories" :key="c.id" type="button" :class="{ on: current === c.id }" data-hm="cat" :data-id="c.id" @click="go(c.id)">
        {{ c.name }}<small v-if="c.required"> · {{ t('required') }}</small></button>
    </nav>
    <main id="mt-goods" class="mt-goods">
      <p v-if="!catalog.categories.length" class="mt-empty">{{ t('mart.empty') }}</p>
      <p v-else-if="!shown.length" class="mt-empty">{{ t('sf.search_none') }}</p>
      <section v-for="c in shown" :id="'mt-cat-' + c.id" :key="c.id" data-hm="cat-items" :data-id="c.id">
        <h2>{{ c.name }}<small> · {{ t('mart.n', { n: c.items.length }) }}</small><small v-if="c.required"> · {{ t('required') }}</small></h2>
        <div class="mt-grid" :class="{ two }">
          <Card v-for="it in c.items" :key="it.id" :item="it" />
        </div>
      </section>
    </main>
  </div>
</template>

<style scoped>
.mt-all-goods { margin-top: 10px; background: var(--hm-surface); }
.mt-tabs { position: sticky; top: var(--hm-top, 0px); z-index: 5; display: flex; gap: 6px; overflow-x: auto; scrollbar-width: none; padding: 8px 12px; background: var(--hm-surface); border-bottom: 1px solid var(--hm-line); }
.mt-tabs::-webkit-scrollbar { display: none; }
.mt-tabs button { flex: none; min-height: 36px; padding: 0 12px; border: 0; border-radius: 999px; background: var(--hm-bg); color: var(--hm-ink); font: inherit; font-size: 14px; cursor: pointer; white-space: nowrap; }
.mt-tabs button.on { background: var(--hm-brand); color: var(--hm-on-brand); font-weight: 600; }
.mt-tabs small { font-size: 12px; }
.mt-goods { padding: 0 12px 12px; }
.mt-goods section { scroll-margin-top: calc(56px + var(--hm-top, 0px)); }
.mt-goods h2 { margin: 16px 4px 10px; font-size: 16px; }
.mt-goods h2 small { font-size: 12px; font-weight: 400; color: var(--hm-muted); }
.mt-empty { color: var(--hm-muted); text-align: center; padding: 48px 16px; }
.mt-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 14px 10px; }
.mt-grid.two { grid-template-columns: repeat(2, minmax(0, 1fr)); }
@media (min-width: 640px) { .mt-grid, .mt-grid.two { grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); } }
@media (min-width: 1600px) { .mt-grid, .mt-grid.two { grid-template-columns: repeat(auto-fill, minmax(176px, 1fr)); gap: 18px 14px; } }
</style>

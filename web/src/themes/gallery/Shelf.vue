<script setup lang="ts">
// The goods: a row of categories that stays at the top while the page
// scrolls (the search behind its first button), and every category's goods
// in big pictures, two a row on a phone, three on a tablet, four on a
// computer. The category in sight is marked in the row.
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { onShowCategory, t, useCatalog, useSettings, useSight, type ThemeCategory } from '@hm/theme'
import Card from './Card.vue'
import { shelf } from './state'

const catalog = useCatalog()
const settings = useSettings()
const shape = computed(() => settings.value.shape === 'tall' ? 'tall' : 'square')
const shown = computed<ThemeCategory[]>(() => shelf.q.trim() ? catalog.search(shelf.q) : catalog.categories)
const current = ref(0)
const field = ref<HTMLInputElement | null>(null)
const row = ref<HTMLElement | null>(null)

function go(id: number) {
  current.value = id
  document.getElementById('gl-cat-' + id)?.scrollIntoView({ behavior: 'smooth', block: 'start' })
}
function top() {
  current.value = 0
  document.getElementById('gl-goods')?.scrollIntoView({ behavior: 'smooth', block: 'start' })
}
onShowCategory(id => { shelf.q = ''; nextTick(() => go(id)) })
watch(() => shelf.searching, on => { if (on) nextTick(() => field.value?.focus()) })
function close() { shelf.q = ''; shelf.searching = false }

// the category in sight: the highest one whose goods cross the top third
// (counted from under the platform's own bar, when the page has it on top)
const sight = useSight(80, 66)
let seen: IntersectionObserver | null = null
function watchCats() {
  seen?.disconnect()
  if (typeof IntersectionObserver === 'undefined') return
  seen = new IntersectionObserver(es => {
    const hit = es.filter(e => e.isIntersecting).sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top)[0]
    if (hit) current.value = Number((hit.target as HTMLElement).dataset.id)
  }, { rootMargin: sight.value })
  document.querySelectorAll('.gl-shelf [data-hm="cat-items"]').forEach(el => seen!.observe(el))
}
// keeps the chip of the category in view by scrolling its own row only:
// scrollIntoView would also move where Tab starts (Chrome 153) and the page
function showChip(row: HTMLElement | null | undefined, chip: HTMLElement | null | undefined) {
  if (!row || !chip) return
  const r = row.getBoundingClientRect(), c = chip.getBoundingClientRect()
  if (c.left < r.left) row.scrollLeft -= r.left - c.left + 8
  else if (c.right > r.right) row.scrollLeft += c.right - r.right + 8
}
onMounted(watchCats)
watch([shown, sight], () => nextTick(watchCats))
onBeforeUnmount(() => seen?.disconnect())
watch(current, id => {
  const chip = row.value?.querySelector<HTMLElement>(`[data-hm="cat"][data-id="${id}"]`)
  showChip(row.value, chip)
})
</script>

<template>
  <div class="gl-shelf">
    <nav class="gl-cats" :aria-label="t('gallery.cats')">
      <div v-if="shelf.searching" class="gl-find">
        <input ref="field" v-model="shelf.q" type="search" :placeholder="t('sf.search')" :aria-label="t('sf.search')" />
        <button type="button" class="gl-x" :aria-label="t('gallery.search_close')" @click="close">×</button>
      </div>
      <div v-else ref="row" class="gl-row">
        <button type="button" class="gl-chip gl-icon" :aria-label="t('sf.search')" @click="shelf.searching = true">
          <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true"><circle cx="11" cy="11" r="6.5" fill="none" stroke="currentColor" stroke-width="2" /><path d="m16 16 4 4" stroke="currentColor" stroke-width="2" stroke-linecap="round" /></svg>
        </button>
        <button type="button" class="gl-chip" :class="{ on: current === 0 }" @click="top">{{ t('sf.f_all') }}</button>
        <button v-for="c in catalog.categories" :key="c.id" type="button" class="gl-chip" :class="{ on: current === c.id }" data-hm="cat" :data-id="c.id" @click="go(c.id)">
          {{ c.name }}<small v-if="c.required"> · {{ t('required') }}</small></button>
      </div>
    </nav>

    <main id="gl-goods" class="gl-goods">
      <p v-if="!catalog.categories.length" class="gl-empty">{{ t('gallery.empty') }}</p>
      <p v-else-if="!shown.length" class="gl-empty">{{ t('sf.search_none') }}</p>
      <section v-for="(c, ci) in shown" :id="'gl-cat-' + c.id" :key="c.id" data-hm="cat-items" :data-id="c.id">
        <h2>{{ c.name }}<small v-if="c.required"> · {{ t('required') }}</small></h2>
        <div class="gl-grid">
          <Card v-for="(it, i) in c.items" :key="it.id" :item="it" :shape="shape" :eager="ci === 0 && i < 2" />
        </div>
      </section>
    </main>
  </div>
</template>

<style scoped>
.gl-cats { position: sticky; top: var(--hm-top, 0px); z-index: 5; background: var(--hm-bg); padding: 10px 0; }
.gl-row { display: flex; gap: 8px; overflow-x: auto; scrollbar-width: none; padding: 2px max(16px, calc((100% - var(--hm-page-w)) / 2)); }
.gl-row::-webkit-scrollbar { display: none; }
.gl-chip { flex: none; min-height: 40px; padding: 0 16px; border: 1px solid var(--hm-line); border-radius: 999px; background: var(--hm-surface); color: var(--hm-ink); font: inherit; font-size: 15px; cursor: pointer; white-space: nowrap; }
.gl-chip.on { background: var(--hm-ink); border-color: var(--hm-ink); color: var(--hm-surface); }
.gl-chip small { font-size: 12px; opacity: .85; }
.gl-icon { width: 40px; padding: 0; display: grid; place-items: center; }
.gl-find { display: flex; gap: 8px; padding: 2px max(16px, calc((100% - var(--hm-page-w)) / 2)); }
.gl-find input { flex: 1; min-width: 0; min-height: 42px; border: 1px solid var(--hm-line); border-radius: 999px; padding: 0 16px; background: var(--hm-surface); color: var(--hm-ink); font: inherit; font-size: 16px; }
.gl-x { flex: none; width: 42px; height: 42px; border-radius: 999px; border: 1px solid var(--hm-line); background: var(--hm-surface); color: var(--hm-ink); font-size: 22px; cursor: pointer; }
.gl-goods { max-width: calc(var(--hm-page-w) + 32px); margin: 0 auto; padding: 0 16px; }
.gl-goods section { scroll-margin-top: calc(68px + var(--hm-top, 0px)); }
.gl-goods h2 { font-size: 18px; margin: 18px 0 10px; }
.gl-goods h2 small { font-size: 13px; color: var(--hm-muted); font-weight: 400; }
.gl-empty { color: var(--hm-muted); text-align: center; padding: 48px 0; }
.gl-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: calc(12px * var(--hm-density, 1)); }
@media (min-width: 700px) { .gl-grid { grid-template-columns: repeat(3, minmax(0, 1fr)); gap: calc(16px * var(--hm-density, 1)); } }
@media (min-width: 1100px) { .gl-grid { grid-template-columns: repeat(4, minmax(0, 1fr)); } }
@media (min-width: 1600px) { .gl-grid { grid-template-columns: repeat(5, minmax(0, 1fr)); } }
@media (prefers-reduced-motion: reduce) { .gl-goods section { scroll-behavior: auto; } }
</style>

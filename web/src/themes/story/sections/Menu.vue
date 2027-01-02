<script setup lang="ts">
// The goods (block "menu", required): the categories in a row under the
// top bar, and each category's goods as lines with a picture beside them,
// in two columns on a computer.
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { onShowCategory, openItem, t, useCatalog, useSight, HmAdd, HmDealTag, HmImg, HmMoney, type PageSection } from '@hm/theme'

defineProps<{ section: PageSection }>()
const catalog = useCatalog()
const current = ref(0)
const row = ref<HTMLElement | null>(null)
function go(id: number) {
  current.value = id
  document.getElementById('sy-cat-' + id)?.scrollIntoView({ behavior: 'smooth', block: 'start' })
}
onShowCategory(id => nextTick(() => go(id)))
// The category in sight is looked for under the platform's own bar, when the
// page has it on top: from a line inside the bar the category before the one
// tapped was still in sight, and its tab lit (review d70f746 F15+F16-5)
const sight = useSight(130, 65)
let seen: IntersectionObserver | null = null
// keeps the chip of the category in view by scrolling its own row only:
// scrollIntoView would also move where Tab starts (Chrome 153) and the page
function showChip(row: HTMLElement | null | undefined, chip: HTMLElement | null | undefined) {
  if (!row || !chip) return
  const r = row.getBoundingClientRect(), c = chip.getBoundingClientRect()
  if (c.left < r.left) row.scrollLeft -= r.left - c.left + 8
  else if (c.right > r.right) row.scrollLeft += c.right - r.right + 8
}
onMounted(() => {
  current.value = catalog.categories[0]?.id ?? 0
  watchGroups()
})
function watchGroups() {
  seen?.disconnect()
  if (typeof IntersectionObserver === 'undefined') return
  seen = new IntersectionObserver(es => {
    const hit = es.filter(e => e.isIntersecting).sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top)[0]
    if (!hit) return
    current.value = Number((hit.target as HTMLElement).dataset.id)
    showChip(row.value, row.value?.querySelector<HTMLElement>(`[data-hm="cat"][data-id="${current.value}"]`))
  }, { rootMargin: sight.value })
  document.querySelectorAll('.sy-menu [data-hm="cat-items"]').forEach(el => seen?.observe(el))
}
// the sections there are change (delivery to pickup, the store read again):
// the new ones are watched too, or their chip never lit (review 21f1e0c F15-15)
watch(() => [sight.value, ...catalog.categories.map(c => c.id)].join(), () => nextTick(watchGroups))
onBeforeUnmount(() => seen?.disconnect())
</script>

<template>
  <section id="sy-menu" class="sy-menu">
    <h2>{{ t('menu') }}</h2>
    <nav ref="row" class="sy-cats" :aria-label="t('story.cats')">
      <button v-for="c in catalog.categories" :key="c.id" type="button" :class="{ on: current === c.id }" data-hm="cat" :data-id="c.id" @click="go(c.id)">
        {{ c.name }}<small v-if="c.required"> · {{ t('required') }}</small></button>
    </nav>
    <main id="sy-goods" class="sy-goods">
      <p v-if="!catalog.categories.length" class="sy-empty">{{ t('story.empty') }}</p>
      <section v-for="c in catalog.categories" :id="'sy-cat-' + c.id" :key="c.id" data-hm="cat-items" :data-id="c.id">
        <h3>{{ c.name }}<small v-if="c.required"> · {{ t('required') }}</small></h3>
        <div class="sy-list">
          <article v-for="it in c.items" :key="it.id" class="sy-item" :class="{ off: !it.available }" data-hm="item" :data-id="it.id" @click="openItem(it.id)">
            <div class="sy-text">
              <h4><button type="button" @click.stop="openItem(it.id)">{{ it.name }}</button></h4>
              <p v-if="it.description">{{ it.description }}</p>
              <HmDealTag :item="it" />
              <div class="sy-row"><HmMoney class="sy-price" :value="it.price" /><HmAdd :item="it" /></div>
            </div>
            <HmImg v-if="it.image" class="sy-pic" :src="it.image" :alt="it.name" ratio="1" />
          </article>
        </div>
      </section>
    </main>
  </section>
</template>

<style scoped>
.sy-menu { max-width: calc(var(--hm-page-w) + 40px); margin: 0 auto; padding: calc(36px * var(--hm-density, 1)) 0 0; scroll-margin-top: calc(60px + var(--hm-top, 0px)); }
.sy-menu > h2 { margin: 0 20px 10px; font-size: clamp(24px, 5.5vw, 32px); font-weight: 600; }
.sy-cats { position: sticky; top: calc(60px + var(--hm-top, 0px)); z-index: 6; display: flex; gap: 4px; overflow-x: auto; scrollbar-width: none; padding: 0 12px; background: var(--hm-bg); border-bottom: 1px solid var(--hm-line); }
.sy-cats button { flex: none; min-height: 48px; padding: 0 10px; border: 0; border-bottom: 2px solid transparent; background: none; color: var(--hm-muted); font: inherit; font-size: 15px; cursor: pointer; white-space: nowrap; }
.sy-cats button.on { color: var(--hm-ink); border-bottom-color: var(--hm-accent); }
.sy-cats small { font-size: 12px; }
.sy-goods { padding: 0 20px; }
.sy-goods > section { scroll-margin-top: calc(120px + var(--hm-top, 0px)); }
.sy-goods h3 { margin: 28px 0 6px; font-size: 20px; font-weight: 600; }
.sy-goods h3 small { font-size: 13px; color: var(--hm-muted); font-weight: 400; }
.sy-empty { color: var(--hm-muted); text-align: center; padding: 48px 0; }
.sy-list { display: grid; column-gap: 40px; }
.sy-item { display: flex; gap: 14px; padding: calc(16px * var(--hm-density, 1)) 0; border-bottom: 1px solid var(--hm-line); cursor: pointer; min-width: 0; }
.sy-text { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 4px; }
.sy-text h4 { margin: 0; font-size: 17px; font-weight: 600; }
.sy-text h4 button { padding: 0; border: 0; background: none; color: inherit; font: inherit; text-align: start; cursor: pointer; overflow-wrap: anywhere; }
.sy-text p { margin: 0; color: var(--hm-muted); font-size: 14px; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; overflow-wrap: anywhere; }
.sy-row { display: flex; align-items: center; justify-content: space-between; gap: 8px; margin-top: auto; padding-top: 6px; }
.sy-price { font-size: 16px; font-weight: 600; color: var(--hm-brand); font-variant-numeric: tabular-nums; }
.sy-pic { flex: none; width: 96px; height: 96px; border-radius: var(--hm-radius); }
.sy-item.off { opacity: .6; }
@media (min-width: 900px) { .sy-list { grid-template-columns: 1fr 1fr; } .sy-pic { width: 112px; height: 112px; } }
@media (min-width: 1600px) { .sy-list { grid-template-columns: repeat(3, minmax(0, 1fr)); } }
</style>

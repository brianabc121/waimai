<script setup lang="ts">
// The tablet template's page (theme.json pages.home): only at a table (the
// ipad and qr channels). On a tablet held sideways or a big screen the
// categories run down the start side, the goods in big pictures fill the
// middle and this round stays open on the end side, sent to the kitchen from
// there; on a phone the categories go along the top and the round is the bar
// along the foot.
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  onShowCategory, setTableView, t, useCatalog, useDeals, useSettings, useStore, useTable,
  HmBill, HmCartBar, HmImg, HmLangButton, HmPage, HmStatusBar, type ThemeItem,
} from '@hm/theme'
import Card from './Card.vue'

const store = useStore()
const table = useTable()
const catalog = useCatalog()
const deals = useDeals()
const settings = useSettings()
// the best sellers: up to eight that sold, most first (three or more, or none)
const hot = computed<ThemeItem[]>(() => {
  if (settings.value.hot === false) return []
  const once = new Set<number>()
  const sold = catalog.categories.flatMap(c => c.items).filter(i => i.available && i.sold > 0 && !once.has(i.id) && once.add(i.id))
  const top = sold.sort((a, b) => b.sold - a.sold).slice(0, 8)
  return top.length >= 3 ? top : []
})
const HOT = -1
const current = ref(0)
const nav = ref<HTMLElement | null>(null)
function to(id: number) {
  current.value = id
  document.getElementById(id === HOT ? 'tb-hot' : 'tb-cat-' + id)?.scrollIntoView({ behavior: 'smooth', block: 'start' })
}
onShowCategory(id => nextTick(() => to(id)))
// keeps the chip of the category in view by scrolling its own row only:
// scrollIntoView would also move where Tab starts (Chrome 153) and the page
function showChip(row: HTMLElement | null | undefined, chip: HTMLElement | null | undefined) {
  if (!row || !chip) return
  const r = row.getBoundingClientRect(), c = chip.getBoundingClientRect()
  if (c.left < r.left) row.scrollLeft -= r.left - c.left + 8
  else if (c.right > r.right) row.scrollLeft += c.right - r.right + 8
  if (c.top < r.top) row.scrollTop -= r.top - c.top + 8
  else if (c.bottom > r.bottom) row.scrollTop += c.bottom - r.bottom + 8
}
let seen: IntersectionObserver | null = null
onMounted(() => {
  current.value = hot.value.length ? HOT : catalog.categories[0]?.id ?? 0
  if (typeof IntersectionObserver === 'undefined') return
  seen = new IntersectionObserver(es => {
    const hit = es.filter(e => e.isIntersecting).sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top)[0]
    if (hit) current.value = Number((hit.target as HTMLElement).dataset.id)
  }, { rootMargin: '-80px 0px -65% 0px' })
  watchGroups()
})
function watchGroups() {
  seen?.disconnect()
  document.querySelectorAll('.tb-goods .tb-group').forEach(el => seen?.observe(el))
}
// the sections there are change (delivery to pickup, the store read again):
// the new ones are watched too, or their chip never lit (review 21f1e0c F15-15)
watch(() => [hot.value.length > 0, ...catalog.categories.map(c => c.id)].join(), () => nextTick(watchGroups))
onBeforeUnmount(() => seen?.disconnect())
watch(current, id => showChip(nav.value, nav.value?.querySelector<HTMLElement>(`[data-nav="${id}"]`)))
</script>

<template>
  <HmPage look="brand" class="tb">
    <header class="tb-top">
      <HmImg v-if="store.logo" class="tb-logo" :src="store.logo" alt="" ratio="1" eager />
      <h1>{{ store.name }}</h1>
      <span v-if="table" class="tb-seat">{{ t('table') }} {{ table.name }}<template v-if="table.guests"> · {{ t('tablet.guests', { n: table.guests }) }}</template></span>
      <span v-if="table?.sent" class="tb-sent">{{ t('tablet.sent', { n: table.sent }) }}</span>
      <span class="tb-gap"></span>
      <HmLangButton class="tb-lang" />
      <div v-if="table" class="tb-views" role="tablist">
        <button type="button" role="tab" :aria-selected="table.view === 'menu'" :class="{ on: table.view === 'menu' }" @click="setTableView('menu')">{{ t('menu') }}</button>
        <button type="button" role="tab" :aria-selected="table.view === 'bill'" :class="{ on: table.view === 'bill' }" data-test="tab-bill" @click="setTableView('bill')">{{ t('ordered') }} · {{ table.sent }}</button>
      </div>
    </header>
    <HmStatusBar part="state" />
    <div v-show="!table || table.view === 'menu'" class="tb-body">
      <nav v-if="catalog.categories.length" ref="nav" class="tb-cats" :aria-label="t('tablet.cats')">
        <button v-if="hot.length" type="button" :class="{ on: current === HOT }" :data-nav="HOT" @click="to(HOT)">{{ t('tablet.hot') }}</button>
        <button v-for="c in catalog.categories" :key="c.id" type="button" :class="{ on: current === c.id }" data-hm="cat" :data-id="c.id" :data-nav="c.id" @click="to(c.id)">
          {{ c.name }}<small v-if="c.required"> · {{ t('required') }}</small></button>
      </nav>
      <main id="tb-goods" class="tb-goods">
        <HmStatusBar part="note" />
        <p v-if="deals.all.length" class="tb-offers" data-test="dine-promos"><b>{{ t('ck.dine_offers') }}</b> · {{ deals.all.map(d => d.label).join(' · ') }}</p>
        <p v-if="!catalog.categories.length" class="tb-empty">{{ t('tablet.empty') }}</p>
        <section v-if="hot.length" id="tb-hot" class="tb-group" :data-id="HOT">
          <h2>{{ t('tablet.hot') }}</h2>
          <div class="tb-grid"><Card v-for="it in hot" :key="it.id" :item="it" /></div>
        </section>
        <section v-for="c in catalog.categories" :id="'tb-cat-' + c.id" :key="c.id" class="tb-group" data-hm="cat-items" :data-id="c.id">
          <h2>{{ c.name }}<small v-if="c.required"> · {{ t('required') }}</small></h2>
          <div class="tb-grid"><Card v-for="it in c.items" :key="it.id" :item="it" /></div>
        </section>
      </main>
      <aside class="tb-side"><HmCartBar place="side" /></aside>
      <div class="tb-bar"><HmCartBar /></div>
    </div>
    <div v-show="table?.view === 'bill'" class="tb-bill"><HmBill /></div>
  </HmPage>
</template>

<style scoped>
.tb { min-height: 100vh; background: var(--hm-bg); color: var(--hm-ink); font-family: var(--hm-font); padding-bottom: 0; }
.tb-top { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; padding: 12px 16px; background: var(--hm-surface); border-bottom: 1px solid var(--hm-line); }
.tb-logo { flex: none; width: 44px; height: 44px; border-radius: 10px; overflow: hidden; }
.tb-top h1 { margin: 0; min-width: 0; font-size: 20px; line-height: 1.3; overflow-wrap: anywhere; }
.tb-seat { flex: none; padding: 4px 12px; border-radius: 999px; background: var(--hm-brand); color: var(--hm-on-brand); font-size: 14px; font-weight: 700; }
.tb-sent { color: var(--hm-muted); font-size: 14px; }
.tb-gap { flex: 1; }
.tb-lang { flex: none; min-height: 40px; padding: 0 14px; border: 1px solid var(--hm-line); border-radius: 999px; background: var(--hm-bg); color: var(--hm-ink); font: inherit; font-size: 14px; cursor: pointer; }
.tb-views { display: flex; gap: 6px; }
.tb-views button { min-height: 40px; padding: 0 16px; border-radius: var(--hm-radius); border: 1px solid var(--hm-line); background: var(--hm-bg); color: var(--hm-ink); font: inherit; font-weight: 600; cursor: pointer; }
.tb-views button.on { background: var(--hm-brand); border-color: var(--hm-brand); color: var(--hm-on-brand); }
.tb-cats { position: sticky; top: 0; z-index: 5; display: flex; gap: 8px; overflow-x: auto; scrollbar-width: none; padding: 10px 12px; background: var(--hm-bg); border-bottom: 1px solid var(--hm-line); }
.tb-cats::-webkit-scrollbar { display: none; }
.tb-cats button { flex: none; min-height: 40px; padding: 0 14px; border: 1px solid var(--hm-line); border-radius: 999px; background: var(--hm-surface); color: var(--hm-ink); font: inherit; font-size: 15px; cursor: pointer; white-space: nowrap; }
.tb-cats button.on { background: var(--hm-brand); border-color: var(--hm-brand); color: var(--hm-on-brand); font-weight: 700; }
.tb-cats small { font-size: 12px; }
.tb-goods { min-width: 0; padding: 4px 12px 120px; }
.tb-offers { margin: 12px 0 0; padding: 8px 12px; border-radius: var(--hm-radius); background: var(--hm-surface); color: var(--hm-accent); font-size: 14px; overflow-wrap: anywhere; }
.tb-empty { padding: 48px 0; text-align: center; color: var(--hm-muted); }
.tb-group { scroll-margin-top: 70px; }
.tb-group h2 { margin: 18px 4px 10px; font-size: 18px; }
.tb-group h2 small { color: var(--hm-muted); font-size: 13px; font-weight: 500; }
.tb-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
.tb-side { display: none; }
/* on a phone the bar sticks to the foot of the goods (it is the body's own) */
.tb-bar { display: contents; }
.tb-bill { max-width: 760px; margin: 0 auto; }
@media (min-width: 700px) { .tb-grid { grid-template-columns: repeat(auto-fill, minmax(200px, 1fr)); gap: 16px; } }
/* sideways: categories down the start side, the round open on the end side */
@media (min-width: 900px) {
  .tb-body { display: grid; grid-template-columns: 180px minmax(0, 1fr) 320px; align-items: start; }
  .tb-cats { flex-direction: column; gap: 0; height: 100vh; overflow-y: auto; overflow-x: hidden; padding: 8px 0; border-bottom: 0; border-inline-end: 1px solid var(--hm-line); background: var(--hm-surface); }
  .tb-cats button { min-height: 56px; padding: 8px 16px; border: 0; border-inline-start: 4px solid transparent; border-radius: 0; background: none; text-align: start; white-space: normal; overflow-wrap: anywhere; }
  .tb-cats button.on { background: var(--hm-bg); border-inline-start-color: var(--hm-brand); color: var(--hm-brand); }
  .tb-goods { padding: 4px 20px 32px; }
  .tb-side { display: block; position: sticky; top: 12px; padding: 12px 12px 12px 0; }
  .tb-bar { display: none; }
}
@media (min-width: 1280px) { .tb-body { grid-template-columns: 220px minmax(0, 1fr) 360px; } }
</style>

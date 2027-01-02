<script setup lang="ts">
// The goods, quick to order: the search (names and codes), the customer's
// usual goods (counted on this device as they add them), the categories as
// tabs that stay at the top, and one good a line: its code, name, a line
// about it, price and stepper. No pictures unless the owner turns them on.
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  oftenBump, oftenOrder, oftenRead, oftenText, onShowCategory, openItem, remember, t, useCart, useCatalog, useSettings, useSight, useStore,
  HmAdd, HmDealTag, HmImg, HmMoney, type ThemeCategory, type ThemeItem,
} from '@hm/theme'

const catalog = useCatalog()
const settings = useSettings()
const cart = useCart()
const store = useStore()
const q = ref('')
const pictures = computed(() => settings.value.pictures === true)
// the code column, when the owner shows codes and the store has them
const codes = computed(() => settings.value.codes !== false && catalog.categories.some(c => c.items.some(i => i.code)))
const shown = computed<ThemeCategory[]>(() => {
  const s = q.value.trim().toLowerCase()
  if (!s) return catalog.categories
  const named = new Set(catalog.search(s).flatMap(c => c.items.map(i => i.id)))
  return catalog.categories.map(c => ({ ...c, items: c.items.filter(i => named.has(i.id) || i.code.toLowerCase().startsWith(s)) })).filter(c => c.items.length)
})

// ---- the first screen first ----
// A phone shows a dozen lines; the page draws those at once and the rest
// right after it has shown, a growing batch a frame, so the search and the
// first goods come without waiting for every line of a long list (MB9: the
// largest content on a phone within 2.5 s). A search, a tab or the platform
// asking for a category draws them all at once.
const FIRST = 16
const drawn = ref(FIRST)
const total = computed(() => catalog.categories.reduce((n, c) => n + c.items.length, 0))
const all = computed(() => drawn.value >= total.value)
// the categories drawn so far, each with its goods drawn so far
const listed = computed<{ cat: ThemeCategory; items: ThemeItem[] }[]>(() => {
  const out: { cat: ThemeCategory; items: ThemeItem[] }[] = []
  let left = q.value.trim() ? Infinity : drawn.value
  for (const c of shown.value) {
    if (left <= 0) break
    out.push({ cat: c, items: left >= c.items.length ? c.items : c.items.slice(0, left) })
    left -= c.items.length
  }
  return out
})
let frame = 0, timer = 0
// after the next frame is drawn: a timer set in a frame's callback runs once that frame is on the screen
function afterPaint(f: () => void) { frame = requestAnimationFrame(() => { timer = window.setTimeout(f, 0) }) }
function more() {
  // all of them drawn: whatever the store has when it is read again is too
  // (a number left standing hid the goods past it; review d70f746 F15+F16-7)
  if (all.value) { drawn.value = Infinity; return }
  drawn.value *= 2
  afterPaint(more)
}
function drawAll() {
  cancelAnimationFrame(frame)
  clearTimeout(timer)
  drawn.value = Infinity
}

// ---- the usual goods: how often each was added here ----
const MOST = 24
const counts = ref<Map<number, number>>(oftenRead(remember('often')))
// one more of a good: when 24 are kept, the one ordered least and longest
// ago makes room for a new one
function bump(id: number) {
  counts.value = oftenBump(counts.value, id, MOST)
  remember('often', oftenText(counts.value))
}
// a "+" tapped anywhere in the list counts for its good
function noted(e: Event) {
  const add = (e.target as HTMLElement).closest('[data-hm="add"]')
  const row = add?.closest<HTMLElement>('[data-hm="item"]')
  if (row) bump(Number(row.dataset.id))
}
const often = computed<ThemeItem[]>(() => {
  // (nor where the store takes no orders online: a tap adds)
  if (settings.value.often === false || store.value.lookOnly) return []
  const here = new Map(catalog.categories.flatMap(c => c.items).map(i => [i.id, i]))
  return oftenOrder(counts.value).map(id => here.get(id)).filter((i): i is ThemeItem => !!i && i.available).slice(0, 6)
})
function again(it: ThemeItem) { bump(it.id); cart.add(it.id) }

// ---- the tabs ----
const current = ref(0)
const tabs = ref<HTMLElement | null>(null)
function to(id: number) {
  current.value = id
  document.getElementById('qk-cat-' + id)?.scrollIntoView({ behavior: 'smooth', block: 'start' })
}
// a tab leaves the search: the category may have nothing of what was
// searched for, and was then not on the page to go to (review 21f1e0c F15-21);
// and it draws every line first, so the category is there to go to
function go(id: number) {
  if (!q.value && all.value) { to(id); return }
  q.value = ''
  drawAll()
  nextTick(() => to(id))
}
onShowCategory(go)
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
  document.querySelectorAll('.qk-list [data-hm="cat-items"]').forEach(el => seen!.observe(el))
}
onMounted(() => { current.value = catalog.categories[0]?.id ?? 0; watchCats(); afterPaint(more) })
// a search draws its finds all at once, and the list after it every line
watch(q, s => { if (s.trim()) drawAll() })
watch(() => listed.value.length, () => nextTick(watchCats))
watch([shown, sight], () => nextTick(watchCats))
onBeforeUnmount(() => { seen?.disconnect(); cancelAnimationFrame(frame); clearTimeout(timer) })
watch(current, id => showChip(tabs.value, tabs.value?.querySelector<HTMLElement>(`[data-hm="cat"][data-id="${id}"]`)))
</script>

<template>
  <div class="qk-list" @click.capture="noted">
    <div class="qk-find">
      <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true"><circle cx="11" cy="11" r="6.5" fill="none" stroke="currentColor" stroke-width="2" /><path d="m16 16 4 4" stroke="currentColor" stroke-width="2" stroke-linecap="round" /></svg>
      <input v-model="q" type="search" :placeholder="t(codes ? 'quick.search_code' : 'sf.search')" :aria-label="t('sf.search')" />
    </div>

    <section v-if="often.length && !q" class="qk-often" :aria-label="t('quick.often')">
      <h2>{{ t('quick.often') }}</h2>
      <div class="qk-chips">
        <button v-for="it in often" :key="it.id" type="button" class="qk-chip" @click.stop="again(it)">
          {{ it.name }}<b v-if="cart.qtyOf(it.id)"> ×{{ cart.qtyOf(it.id) }}</b></button>
      </div>
    </section>

    <nav ref="tabs" class="qk-tabs" :aria-label="t('quick.cats')">
      <button v-for="c in catalog.categories" :key="c.id" type="button" :class="{ on: current === c.id }" data-hm="cat" :data-id="c.id" @click="go(c.id)">
        {{ c.name }}<small v-if="c.required"> · {{ t('required') }}</small></button>
    </nav>

    <main id="qk-goods" class="qk-goods">
      <p v-if="!catalog.categories.length" class="qk-empty">{{ t('quick.empty') }}</p>
      <p v-else-if="!shown.length" class="qk-empty">{{ t('sf.search_none') }}</p>
      <section v-for="{ cat: c, items } in listed" :id="'qk-cat-' + c.id" :key="c.id" data-hm="cat-items" :data-id="c.id">
        <h2>{{ c.name }} · {{ c.items.length }}<small v-if="c.required"> · {{ t('required') }}</small></h2>
        <article v-for="it in items" :key="it.id" class="qk-item" :class="{ off: !it.available, coded: codes, pic: pictures }" data-hm="item" :data-id="it.id">
          <span v-if="codes" class="qk-code" :class="{ none: !it.code }">{{ it.code }}</span>
          <HmImg v-if="pictures" class="qk-pic" :src="it.image" :alt="it.name" ratio="1" />
          <div class="qk-text">
            <h3><button type="button" class="qk-name" @click="openItem(it.id)">{{ it.name }}</button></h3>
            <p v-if="it.description">{{ it.description }}</p>
            <HmDealTag :item="it" />
          </div>
          <HmMoney class="qk-price" :value="it.price" />
          <HmAdd class="qk-add" :item="it" />
        </article>
      </section>
    </main>
  </div>
</template>

<style scoped>
.qk-find { display: flex; align-items: center; gap: 8px; margin: 0 16px 12px; padding: 0 14px; min-height: 46px; border-radius: var(--hm-radius); background: var(--hm-surface); border: 1px solid var(--hm-line); color: var(--hm-muted); }
.qk-find input { flex: 1; min-width: 0; border: 0; background: none; color: var(--hm-ink); font: inherit; font-size: 16px; min-height: 44px; }
.qk-find input:focus-visible { outline: 2px solid var(--hm-brand); outline-offset: 2px; border-radius: 4px; }
.qk-often { margin: 0 0 4px; padding: 12px 16px; background: var(--hm-surface); border-block: 1px solid var(--hm-line); }
.qk-often h2 { margin: 0 0 8px; font-size: 14px; color: var(--hm-accent); }
.qk-chips { display: flex; gap: 8px; overflow-x: auto; scrollbar-width: none; }
.qk-chip { flex: none; min-height: 38px; padding: 0 14px; border-radius: 999px; border: 1px solid var(--hm-line); background: var(--hm-bg); color: var(--hm-ink); font: inherit; font-size: 14px; cursor: pointer; white-space: nowrap; }
.qk-chip b { color: var(--hm-brand); }
.qk-tabs { position: sticky; top: var(--hm-top, 0px); z-index: 5; display: flex; gap: 4px; overflow-x: auto; scrollbar-width: none; padding: 0 8px; background: var(--hm-surface); border-bottom: 1px solid var(--hm-line); }
.qk-tabs button { flex: none; min-height: 48px; padding: 0 10px; border: 0; border-bottom: 3px solid transparent; background: none; color: var(--hm-muted); font: inherit; font-size: 15px; cursor: pointer; white-space: nowrap; }
.qk-tabs button.on { color: var(--hm-brand); border-bottom-color: var(--hm-brand); font-weight: 700; }
.qk-tabs small { font-size: 12px; }
.qk-goods section { scroll-margin-top: calc(50px + var(--hm-top, 0px)); }
.qk-goods h2 { margin: 0; padding: 8px 16px; font-size: 13px; font-weight: 500; color: var(--hm-muted); background: var(--hm-bg); border-bottom: 1px solid var(--hm-line); }
.qk-goods h2 small { font-size: 12px; }
.qk-empty { color: var(--hm-muted); text-align: center; padding: 48px 16px; }
.qk-item { display: grid; grid-template-columns: minmax(0, 1fr) auto auto; align-items: center; column-gap: 10px; padding: calc(12px * var(--hm-density, 1)) 16px; background: var(--hm-surface); border-bottom: 1px solid var(--hm-line); }
.qk-item.coded { grid-template-columns: 40px minmax(0, 1fr) auto auto; }
.qk-item.pic { grid-template-columns: 52px minmax(0, 1fr) auto auto; }
.qk-item.coded.pic { grid-template-columns: 40px 52px minmax(0, 1fr) auto auto; }
.qk-code { align-self: start; margin-top: 2px; min-height: 26px; display: grid; place-items: center; padding: 0 4px; border-radius: 6px; background: var(--hm-bg); color: var(--hm-muted); font-size: 12px; font-weight: 600; overflow-wrap: anywhere; text-align: center; }
.qk-code.none { background: none; }
.qk-pic { width: 52px; height: 52px; border-radius: calc(var(--hm-radius) - 2px); }
.qk-text { min-width: 0; }
.qk-text h3 { margin: 0; font-size: 16px; font-weight: 600; line-height: 1.35; }
.qk-name { padding: 0; border: 0; background: none; color: inherit; font: inherit; text-align: start; cursor: pointer; overflow-wrap: anywhere; }
.qk-text p { margin: 2px 0 0; font-size: 13px; color: var(--hm-muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.qk-text :deep(.hm-deal) { margin-top: 4px; }
.qk-price { font-size: 16px; font-weight: 700; font-variant-numeric: tabular-nums; white-space: nowrap; }
.qk-add :deep(.hm-step) { width: 40px; height: 40px; border-radius: var(--hm-radius); font-size: 22px; }
.qk-add :deep(.hm-choose) { height: 40px; border-radius: var(--hm-radius); }
.qk-add :deep(.hm-off) { padding: 4px 8px; border-radius: 6px; background: var(--hm-bg); }
.qk-item.off .qk-text, .qk-item.off .qk-price { opacity: .6; }
@media (max-width: 380px) { .qk-add :deep(.hm-step) { width: 34px; height: 34px; } .qk-item { column-gap: 8px; } }
/* two goods to a row where there is room: a name and its price stay near each other */
@media (min-width: 1600px) {
  .qk-goods section { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); column-gap: 16px; }
  .qk-goods h2 { grid-column: 1 / -1; }
}
</style>

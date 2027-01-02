<script setup lang="ts">
// The goods in one of the three layouts the owner picks (the classic
// template's "layout" setting). Only the arrangement differs: every layout
// shows the same items and raises the same add / remove / show events.
//   list     - category rail on the left, one item per row
//   featured - signature items in a large strip, then the full list
//   grid     - cards in columns with the picture on top
// The store page (StorePage.vue) and the table's page (TablePage.vue) both
// use it. (The back office's preview of the layouts keeps its own copy,
// views/MenuList.vue, until the owner's pages of the second batch.)
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { money, t, useStore, type ThemeCategory, type ThemeItem } from '@hm/theme'

const props = defineProps<{ categories: ThemeCategory[]; layout: string; qtyOf: (id: number) => number
  // Show how many of an item were sold and how many are left.
  stats?: boolean
  // dealOf is an item's offers, as a short label ("" for none).
  dealOf?: (it: ThemeItem) => string }>()
defineEmits<{ add: [item: ThemeItem]; dec: [item: ThemeItem]; show: [item: ThemeItem] }>()

// the store takes no orders online (SDK 1.6): the goods to look at, nothing to add
const store = useStore()
const lookOnly = computed(() => store.value.lookOnly)
const cats = computed(() => props.categories.filter(c => c.items.length))
const mode = computed(() => ['list', 'featured', 'grid'].includes(props.layout) ? props.layout : 'list')
// Signature strip: the first items of the first category that can be ordered.
const featured = computed(() => (cats.value[0]?.items ?? []).filter(it => it.available).slice(0, 4))
// How many items of a category are in the cart, for the badge on the rail.
const inCart = (c: ThemeCategory) => c.items.reduce((n, it) => n + props.qtyOf(it.id), 0)

// The rail marks the category that is being read.
const root = ref<HTMLElement | null>(null)
const active = ref(0)
let jumping = 0
function spy() {
  if (Date.now() < jumping || !root.value) return
  const line = (root.value.querySelector('.cats') as HTMLElement | null)?.getBoundingClientRect().top ?? 0
  let cur = cats.value[0]?.id ?? 0
  for (const c of cats.value) {
    const el = document.getElementById('cat-' + c.id)
    if (el && el.getBoundingClientRect().top <= Math.max(line, 0) + 48) cur = c.id
  }
  active.value = cur
}
function scrollTo(id: number) {
  active.value = id
  jumping = Date.now() + 700
  document.getElementById('cat-' + id)?.scrollIntoView({ behavior: 'smooth', block: 'start' })
}
// capture: the goods may sit inside a scrolling box
onMounted(() => { addEventListener('scroll', spy, { capture: true, passive: true }); spy() })
onBeforeUnmount(() => removeEventListener('scroll', spy, { capture: true }))
defineExpose({ scrollTo })
</script>

<template>
  <div ref="root" class="menu" :class="mode" :data-layout="mode">
    <div v-if="mode === 'featured' && featured.length" class="hero">
      <h2>{{ t('signature') }}</h2>
      <div class="strip">
        <button v-for="it in featured" :key="it.id" class="hcard" data-hm="add" @click="lookOnly ? $emit('show', it) : $emit('add', it)">
          <img v-if="it.image" v-small="150" :src="it.image" :alt="it.name" decoding="async" /><div v-else class="ph">{{ it.name.slice(0, 1) }}</div>
          <div class="bold clamp2" :title="it.name">{{ it.name }}</div>
          <div class="row between"><span class="price">{{ money(it.price) }}</span><span v-if="!lookOnly" class="plus">+<template v-if="qtyOf(it.id)"> {{ qtyOf(it.id) }}</template></span></div>
        </button>
      </div>
    </div>

    <div class="body">
      <nav class="cats">
        <button v-for="c in cats" :key="c.id" :class="{ on: active === c.id }" :data-cat="c.id" data-hm="cat" :data-id="c.id" @click="scrollTo(c.id)">
          {{ c.name }}<span v-if="c.required" class="must">{{ t('required') }}</span>
          <span v-if="inCart(c)" class="badge">{{ inCart(c) }}</span>
        </button>
      </nav>
      <div class="lists">
        <div v-for="c in cats" :key="c.id" :id="'cat-' + c.id" class="cat" data-hm="cat-items" :data-id="c.id">
          <h2>{{ c.name }}<span v-if="c.required" class="must">{{ t('required') }}</span></h2>
          <div class="items">
            <div v-for="it in c.items" :key="it.id" class="card item" :class="{ off: !it.available }" :data-item="it.id" data-hm="item" :data-id="it.id" @click="$emit('show', it)">
              <img v-if="it.image" v-small="mode === 'grid' ? 200 : 104" :src="it.image" :alt="it.name" loading="lazy" decoding="async" />
              <div v-else class="ph">{{ it.name.slice(0, 1) }}</div>
              <div class="grow">
                <div class="bold clamp2" :title="it.name">{{ it.name }}</div>
                <span v-if="dealOf?.(it)" class="deal" data-testid="dish-deal">{{ dealOf(it) }}</span>
                <div class="stats" v-if="stats">
                  <span>{{ t('sold_n', { n: it.sold }) }}</span>
                  <span v-if="it.left != null">{{ t('stock_n', { n: it.left }) }}</span>
                </div>
                <div class="row between buy">
                  <span class="price bold">{{ money(it.price) }}</span>
                  <span v-if="!it.available" class="tag">{{ t('sold_out') }}</span>
                  <template v-else-if="lookOnly" />
                  <button v-else-if="it.hasOptions" class="btn small primary" data-testid="choose" data-hm="add" @click.stop="$emit('add', it)">
                    {{ t('choose') }}<span v-if="qtyOf(it.id)"> · {{ qtyOf(it.id) }}</span></button>
                  <span v-else class="stepper">
                    <template v-if="qtyOf(it.id)">
                      <button @click.stop="$emit('dec', it)" :aria-label="t('ax.less', { name: it.name })">−</button>
                      <span>{{ qtyOf(it.id) }}</span>
                    </template>
                    <button class="fill" data-hm="add" @click.stop="$emit('add', it)" :aria-label="t('ax.add', { name: it.name })">+</button>
                  </span>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.deal { display: inline-block; align-self: flex-start; width: fit-content; margin-top: 2px; padding: 0 6px; border: 1px solid #c2410c; border-radius: 4px; color: #c2410c; font-size: 11px; line-height: 16px; }
.cats { display: flex; gap: 8px; overflow-x: auto; padding: 10px 14px; position: sticky; top: calc(var(--menu-top, 0px) + var(--hm-top, 0px)); background: var(--bg); z-index: 10; }
.cats button { position: relative; border: 1px solid var(--line); background: #fff; border-radius: 999px; padding: 6px 14px; white-space: nowrap; cursor: pointer; }
.cats button.on { border-color: var(--brand); color: var(--brand-dark); }
.badge { display: inline-block; margin-inline-start: 5px; vertical-align: 1px; min-width: 16px; height: 16px; padding: 0 4px; border-radius: 999px; background: #e5352b; color: #fff; font-size: 11px; font-weight: 700; line-height: 16px; text-align: center; }
.must { display: inline-block; margin-inline-start: 4px; padding: 0 5px; border-radius: 4px; background: var(--brand-soft); color: var(--brand-dark); font-size: 11px; font-weight: 600; line-height: 16px; vertical-align: middle; white-space: nowrap; }
.body { padding-bottom: var(--menu-pad, 0px); }
.lists { padding: 4px 14px 14px; display: flex; flex-direction: column; gap: 14px; }
.cat { display: flex; flex-direction: column; gap: 10px; scroll-margin-top: calc(var(--menu-top, 0px) + 60px + var(--hm-top, 0px)); }
.items { display: flex; flex-direction: column; gap: 10px; }
.item { display: flex; gap: 12px; cursor: pointer; }
.item img, .item .ph { width: 84px; height: 84px; object-fit: cover; border-radius: 8px; flex: none; }
.item.off { opacity: .55; }
.item > .grow { min-width: 0; display: flex; flex-direction: column; }
.buy { margin-top: auto; padding-top: 8px; flex-wrap: wrap; gap: 6px 10px; }
.buy .btn { margin-inline-start: auto; }
/* "options" outlined in red on white, like the + beside it */
.buy .btn.primary { background: #fff; color: var(--brand); border: 1.5px solid var(--brand); font-weight: 600; }
.buy .btn.primary:hover:not(:disabled) { background: #fdf1ee; }
.buy .stepper button.fill { background: #fff; color: var(--brand); border: 1.5px solid var(--brand); }
.stats { display: flex; flex-direction: column; color: #8a94a3; font-size: 12px; line-height: 1.5; margin-top: 2px; }
.ph { display: grid; place-items: center; background: var(--brand-soft); color: var(--brand-dark); font-size: 28px; font-weight: 700; border-radius: 8px; }

/* list: a grey category rail on the left, items with a large picture on the right */
/* the grey of the rail runs down the whole list, however short the rail is */
.menu.list { display: flex; flex-direction: column; }
.list .body { flex: 1; --rail: 92px; display: flex; align-items: flex-start; background: linear-gradient(to right, var(--rail-bg, #f4f4f4) var(--rail), var(--menu-bg, #fff) 0); }
.list .cats { flex: none; width: var(--rail); flex-direction: column; gap: 0; padding: 0 0 var(--menu-pad, 96px); max-height: calc(100vh - var(--menu-top, 0px) - var(--hm-top, 0px)); overflow-y: auto; background: none; align-self: flex-start; scrollbar-width: none; }
.list .cats::-webkit-scrollbar { display: none; }
.list .cats button { border: 0; border-radius: 0; background: transparent; color: var(--muted); padding: 16px 8px; white-space: normal; font-size: 13px; line-height: 1.35; }
.list .cats button.on { background: var(--menu-bg, #fff); color: var(--brand); font-weight: 600; }
/* a red bar marks the category being read */
.list .cats button.on::before { content: ''; position: absolute; inset-inline-start: 0; top: 0; bottom: 0; width: 3px; background: var(--brand); }
.list .cats .badge { position: absolute; top: 4px; inset-inline-end: 4px; margin: 0; }
.list .cats .must { display: block; width: fit-content; margin: 3px auto 0; }
.list .lists { flex: 1; min-width: 0; padding: 0 12px 14px; gap: 6px; }
.list .cat { scroll-margin-top: calc(var(--menu-top, 0px) + var(--hm-top, 0px)); gap: 0; }
.list .cat > h2 { font-size: 13px; font-weight: 600; color: var(--muted); padding: 12px 0 2px; }
.list .items { gap: 0; }
.list .item { border: 0; border-radius: 0; box-shadow: none; background: none; padding: 10px 0; gap: 12px; }
.list .item img, .list .item .ph { width: 104px; height: 104px; }
.list .item .bold { font-size: 16px; line-height: 1.3; }
.list .item .price { color: var(--price, #e5462b); font-size: 17px; }

/* featured: signature strip */
.hero { padding: 12px 14px 0; }
.strip { display: flex; gap: 10px; overflow-x: auto; padding: 10px 0 4px; }
.hcard { flex: none; width: 150px; text-align: start; border: 1px solid var(--line); background: #fff; border-radius: 12px; padding: 8px; cursor: pointer; display: flex; flex-direction: column; gap: 4px; }
.hcard img, .hcard .ph { width: 100%; height: 96px; object-fit: cover; border-radius: 8px; }
.plus { background: var(--brand); color: #fff; border-radius: 999px; padding: 0 9px; font-weight: 700; }

/* grid: cards in columns */
.grid .items { display: grid; grid-template-columns: repeat(auto-fill, minmax(158px, 1fr)); }
.grid .item { flex-direction: column; gap: 8px; }
.grid .item img, .grid .item .ph { width: 100%; height: 104px; }

/* where the list has room (a tablet, a computer): items side by side, a roomier category rail */
.menu { container: menu / inline-size; }
@container menu (min-width: 640px) {
  .featured .items { display: grid; grid-template-columns: repeat(auto-fill, minmax(300px, 1fr)); gap: 12px; }
  .list .items { display: grid; grid-template-columns: repeat(auto-fill, minmax(280px, 1fr)); gap: 4px 28px; }
  .list .body { --rail: 132px; }
  .list .cats button { font-size: 14px; padding: 15px 12px; }
  .list .cats button:hover { color: var(--ink); }
  .list .lists { padding: 0 20px 20px; }
  .list .item img, .list .item .ph { width: 120px; height: 120px; }
  .item img, .item .ph { width: 96px; height: 96px; }
  .hcard { width: 190px; } .hcard img, .hcard .ph { height: 120px; }
  .grid .items { grid-template-columns: repeat(auto-fill, minmax(220px, 1fr)); gap: 12px; }
  .grid .item img, .grid .item .ph { height: 132px; }
  .cats button:hover { border-color: var(--brand); color: var(--brand-dark); }
}
</style>

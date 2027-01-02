<script setup lang="ts">
// The root of a template's page (必用): the template's own layout goes in its
// slot; the platform's layers come with it: the bar of an order being added
// to here, and over the page (HmPlatformLayers.vue) the item page, the
// choices sheet, the cart sheet, the offers, the outlets, the address book,
// the report form, the toast and the customer's tabs on a phone. Keeping
// them inside the page keeps them in its colours.
// At a table (the qr and ipad channels) the cart sheet is the round to be
// sent to the kitchen, and there are no customer's tabs.
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { t } from '../../../i18n'
import { brandVars } from '../../../theme'
import { topBar, useShell } from '../shell'
import HmPlatformParts from '../guard'
import HmPlatformLayers from './HmPlatformLayers.vue'

// look: "warm" is the marketplace's deep red and cream (the classic store
// page); "brand" paints the platform's sheets and buttons in the colour
// scheme's main colour (a table's page, a template of its own colours)
const props = withDefaults(defineProps<{ look?: 'warm' | 'brand' }>(), { look: 'warm' })
const sh = useShell()
const router = useRouter()
const store = computed(() => sh.store.value)
const appendTok = sh.append.tok
const appendOrder = sh.append.order
const gorder = sh.gorder
// a store's 拼单 (SDK 1.2.4): the bar while ordering in one, the runs the page shows otherwise
const run = sh.run
// the colour scheme as variables a template paints with (docs/STORE_THEME_API.md §6.3):
// a font group becomes the fonts the device has for it (no font is
// downloaded), a density a number to multiply spaces by
// (system is the platform's own, which has Burmese and Khmer)
const BASE = '-apple-system, BlinkMacSystemFont, "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Segoe UI", Roboto, "Noto Sans Myanmar", "Noto Sans Khmer", sans-serif'
const FONTS: Record<string, string> = {
  system: BASE,
  rounded: 'ui-rounded, "SF Pro Rounded", "Hiragino Maru Gothic ProN", "Arial Rounded MT Bold", ' + BASE,
  serif: 'ui-serif, "Songti SC", "Noto Serif SC", "Noto Serif", Georgia, "Noto Sans Myanmar", "Noto Sans Khmer", serif',
  condensed: '"Roboto Condensed", "Arial Narrow", ' + BASE,
}
const DENSITY: Record<string, string> = { compact: '0.85', normal: '1', airy: '1.2' }
const vars = computed(() => {
  const out: Record<string, string> = {}
  for (const [k, v] of Object.entries(store.value.theme?.tokens ?? {})) {
    if (k === 'font') out['--hm-font'] = FONTS[String(v)] ?? FONTS.system
    else if (k === 'density') out['--hm-density'] = DENSITY[String(v)] ?? '1'
    else if (typeof v === 'string' && /^[#\w\s(),.%-]+$/.test(v)) out['--hm-' + k.replace(/_/g, '-')] = v
    else if (typeof v === 'number') out['--hm-' + k] = k === 'radius' ? `${v}px` : String(v)
  }
  out['--hm-top'] = `${barTall.value}px`
  return props.look === 'brand' ? { ...out, ...brandVars(store.value.theme?.tokens?.brand) } : out
})

// --hm-top is how much of the page's top the platform's own bar takes (the
// bar of an order being added to, which stays in view; 0px without it): a
// template's own sticky bars stand under it with top: var(--hm-top, 0px).
// Both stood at 0 and covered each other (review 21f1e0c F15-17).
// The height is shared (shell.ts topBar): what a template works out in code
// from it, the category in sight, has it from useTopBar().
const bar = ref<HTMLElement | null>(null)
const barTall = topBar
barTall.value = 0
let barSeen: ResizeObserver | null = null
watch(bar, el => {
  barSeen?.disconnect(); barSeen = null
  if (!el) { barTall.value = 0; return }
  barTall.value = Math.round(el.getBoundingClientRect().height)
  if (typeof ResizeObserver !== 'undefined') {
    barSeen = new ResizeObserver(() => { barTall.value = Math.round(el.getBoundingClientRect().height) })
    barSeen.observe(el)
  }
}, { flush: 'post' })
onBeforeUnmount(() => { barSeen?.disconnect(); barTall.value = 0 })

function exitAppend() { router.replace(`/o/${appendTok}`) }
function exitGOrder() { router.replace(`/group-orders/${gorder.id}`) }
function exitRun(to: string) { router.push(to) }
</script>

<template>
  <div class="hm-page" :class="{ warm: look === 'warm', 'hm-brand': look === 'brand', tabbed: !sh.table }" :style="vars">
    <div v-if="appendTok" ref="bar" class="addbanner" data-testid="addon-banner">
      <span class="grow">{{ t(appendOrder?.service_type === 'pickup' ? 'ao.c.banner_p' : 'ao.c.banner', { no: appendOrder?.public_no ?? '' }) }}</span>
      <button class="btn small" data-testid="addon-exit" @click="exitAppend">{{ t('ao.c.exit') }}</button>
    </div>
    <!-- adding to a group order of a group customers made: the same bar, the way back to it -->
    <div v-else-if="gorder.id" ref="bar" class="addbanner" data-testid="gorder-banner">
      <span class="grow">{{ !gorder.read.value ? t('loading') : gorder.open.value ? t('ug.go.banner', { group: gorder.group.value }) : t('ug.go.banner_closed') }}</span>
      <button class="btn small" data-testid="gorder-exit" @click="exitGOrder">{{ t('ug.go.exit') }}</button>
    </div>
    <!-- ordering in a store's 拼单: where, when, the deadline, and the way back to its page -->
    <div v-else-if="run?.code && run.banner.value" ref="bar" class="addbanner" data-testid="run-banner">
      <span class="grow">{{ run.banner.value.text }}</span>
      <button class="btn small" data-testid="run-exit" @click="exitRun(run.banner.value.to)">{{ run.banner.value.back }}</button>
    </div>
    <!-- the store's 拼单 still taking orders: a line each at the top of the page, not kept in view -->
    <nav v-else-if="run?.strips.value.length" class="runstrips" data-testid="run-strips">
      <router-link v-for="x in run.strips.value" :key="x.to" :to="x.to" class="runstrip" data-testid="run-strip">
        <span class="grow">{{ x.text }}</span><span aria-hidden="true">›</span></router-link>
    </nav>
    <slot />

    <!-- the platform's own layers: what breaks in them is not the template's fault -->
    <HmPlatformParts><HmPlatformLayers /></HmPlatformParts>
  </div>
</template>

<style scoped>
.runstrips { display: grid; grid-template-columns: minmax(0, 1fr); }
.runstrip { display: flex; align-items: center; gap: 8px; padding: 9px 14px; background: linear-gradient(90deg, #f6e2a8, #e9c46a); color: #5a1010;
  font-weight: 700; font-size: 14px; text-decoration: none; border-bottom: 1px solid rgba(90, 16, 16, .12); }
.runstrip .grow { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.addbanner { position: sticky; top: 0; z-index: 20; display: flex; align-items: center; gap: 10px; padding: 10px 14px;
  background: linear-gradient(90deg, #f6e2a8, #e9c46a); color: #5a1010; font-weight: 700; font-size: 14px; }

/* A template of its own colours (look="brand"): the platform's parts (the
   cart bar, the cart beside the goods, the offers) take the colour scheme's
   main colour where the marketplace's look has its red, gold and paper.
   They were left with no colour at all there: a white checkout button on a
   white bar, no count on the basket, sheets with no background (review
   21f1e0c F15-1). --on-red is what is written on the main colour. The cart
   beside the goods is white (--side): it is written in the page's own dark
   ink, which could not be read on a dark scheme's surface (review d70f746
   F15+F16-3). */
.hm-brand { --red: var(--brand); --red-deep: var(--brand-dark); --red-light: var(--brand); --soft-red: var(--brand-soft);
  --gold: var(--brand-soft); --gold-soft: var(--brand-soft); --paper: var(--hm-surface, #fff); --red-bg: var(--brand);
  --on-red: var(--hm-on-brand, #fff); --side: #fff; }
/* the sheets are white too, and lie inside the page: the light ink a dark
   scheme writes its own page in is not theirs */
.hm-brand :deep(.sheet) { color: var(--ink); }

/* on a phone the customer's navigation lies under the cart bar, and the
   sheets and the toast stand above both. --tabs is its height in every
   look (0 at a table, which has none): set on the marketplace's look only,
   a template of its own colours lost its toast off the screen and had its
   foot under the cart bar (review 21f1e0c F15-2) */
.hm-page { --tabs: 0px; }
/* --hm-page-w: how wide a template's page is on a computer, as every page of
   the customer's (pageWidth.css, docs/PAGE_WIDTH.md); the bars above it start
   where it does */
.hm-page { --hm-page-w: var(--page-w); }
@media (min-width: 1280px) { .runstrip, .addbanner { padding-inline: var(--page-gut); } }
@media (max-width: 767.98px) {
  .hm-page.tabbed { --tabs: calc(var(--tabbar-h) + env(safe-area-inset-bottom)); }
}
</style>

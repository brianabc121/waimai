<script setup lang="ts">
// The merchant's menu page (商品管理), in the customer pages' deep red, paper
// and gold. Three tabs: the dishes (a category rail with counts, search and
// filters, the dishes grouped by category as a list or a grid, paging, drag
// to reorder) and the option templates (OptionTemplates.vue).
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { get, patch, post, put } from '../api'
import { mn, money, t, whenText } from '../i18n'
import { can, currentRole, sellsGoods, sellsServices, session } from '../session'
import './service/svcStrings'
import type { Category, Item, Station } from '../types'
import type { BranchPlatform } from '../platforms'
import ItemForm from './ItemForm.vue'
import BulkImport from './BulkImport.vue'
import '../bulkImport'
import LangsButton from './LangsButton.vue'
import './langsStrings'
import './translateStrings'
import '../notes'
import OptionTemplates from './OptionTemplates.vue'
import '../optionTemplates'
import { BULK_MAX, bulkResultText, bulkWhyText, type BulkAction, type BulkResult } from '../menuPage'
import { limitInput } from '../limitInput'
import MenuSaleLog from './MenuSaleLog.vue'
import MenuStationSale from './MenuStationSale.vue'
import '../stationSale'
import MxIcon from './MxIcon.vue'
import SendTo from './chat/SendTo.vue'
import type { CardRef } from '../cards'
import '../cardSends'
import { useRoute, useRouter } from 'vue-router'
import '../views/training/itemStrings'
import { hqErr, ruleText, upcomingText, type StoreHQMenu } from '../hqMenu'
import StoreLocalPrice from './StoreLocalPrice.vue'
import StoreHQStock from './StoreHQStock.vue'

const bid = session.branchId!
const base = `/merchant/branches/${bid}`
const cur = currentRole()?.currency ?? 'PHP'
const manager = computed(() => can('menu.edit'))
const soldOut = computed(() => can('menu.soldout', 'menu.edit', 'kitchen'))
// a head office good's 用料 (docs/CHAIN_DESIGN.md §7.7): the head office's, locked; the store sets how many it has
const stockCan = computed(() => can('menu.edit', 'inventory.manage'))
const hs = ref<Item | null>(null)
// "发给顾客" (docs/CARD_MESSAGE_DESIGN.md §7.1): a product on sale goes out as a card.
const canSend = computed(() => can('chat.reply'))
const sendRefs = ref<CardRef[] | null>(null)
const cats = ref<Category[]>([])
const loaded = ref(false)
const route = useRoute(), router = useRouter()
type Tab = 'items' | 'templates' | 'import' | 'log' | 'stations'
// the old links to the flavour and topping tabs open the templates tab
const tab = computed<Tab>(() => ['templates', 'notes', 'toppings'].includes(String(route.query.tab)) ? 'templates'
  : route.query.tab === 'import' || route.query.tab === 'log' || route.query.tab === 'stations' ? route.query.tab : 'items')
const setTab = (x: Tab) => router.replace({ query: { ...route.query, tab: x === 'items' ? undefined : x } })
const tplName = (id: number) => tpls.value.find(x => x.id === id)?.name ?? ''
const tpls = ref<{ id: number; name: string }[]>([])
async function loadTpls() { tpls.value = (await get<{ templates: { id: number; name: string }[] }>(`${base}/option-templates`).catch(() => ({ templates: [] }))).templates }
onMounted(loadTpls)
const stations = ref<Station[]>([])
const platforms = ref<BranchPlatform[]>([])
const error = ref('')
// the head office's goods at this store (docs/CHAIN_DESIGN.md §7.8): which
// they are, the store's own price, whether the store may add its own
const hqm = ref<StoreHQMenu | null>(null)
const canNew = computed(() => !hqm.value || hqm.value.local_items)
const lp = ref<Item | null>(null)
const srcSel = ref<'' | 'hq' | 'local'>('')

async function load() {
  const m = await get(`${base}/menu`)
  cats.value = m.categories; stations.value = m.stations; platforms.value = m.platforms ?? []; hqm.value = m.hq ?? null; loaded.value = true
  void loadManuals()
}
onMounted(load)

// The training manuals on each good (docs/TRAINING_DESIGN.md §7.2): a book
// with how many, a filter to find the goods without, a recipe card for many
// at once. Only for those who manage manuals.
const trn = computed(() => can('training.manage'))
const manualCount = ref<Record<number, number>>({})
async function loadManuals() {
  if (!trn.value) return
  manualCount.value = (await get<{ counts: Record<number, number> }>(`${base}/training/items`).catch(() => ({ counts: {} }))).counts ?? {}
}
const books = (it: Item) => manualCount.value[it.id] ?? 0
const manualsSel = ref<'' | 'has' | 'none'>('')
const trnNote = ref('')
async function bulkRecipes() {
  const ids = [...picked.value]
  trnNote.value = ''
  const ok = await run(async () => {
    const r = await post<{ made: number; full: number[] }>(`${base}/training/recipes`, { items: ids })
    trnNote.value = [t('trn.mx.bulk_done', { n: r.made }), r.full.length ? t('trn.mx.bulk_full', { n: r.full.length }) : ''].filter(Boolean).join(' ')
  })
  if (ok) picked.value = new Set()
}
const stationOf = (it: Item) => stations.value.find(s => s.id === it.station_id)

async function run(fn: () => Promise<unknown>) {
  error.value = ''
  try { await fn(); await load(); return true } catch (e) { error.value = hqErr(e, cur); await load().catch(() => {}); return false } finally { keepLive() }
}
// goods no longer listed (deleted on their own row) leave the picked ones
// (review 5b80f72 F04-4)
function keepLive() {
  const live = new Set(allItems.value.map(it => it.id))
  if ([...picked.value].some(id => !live.has(id))) picked.value = new Set([...picked.value].filter(id => live.has(id)))
}

const quick = (it: Item, body: Record<string, unknown>) => run(() => patch(`${base}/items/${it.id}`, body))

// 限量 (by the piece, docs/INVENTORY_DESIGN.md §6.4): how many there are now;
// an item taken by recipe is changed in its 用料
function setStock(it: Item) {
  // a head office good: the server says whether the store may limit it (HQ_STOCK)
  if (it.stock_mode === 'recipe' && !it.hq) { alert(t('kc.mx.recipe_edit')); return }
  const v = prompt(`${t('stock')} (${t('unlimited')}: ${t('clear')})`, it.stock_mode === 'count' && it.left != null ? String(it.left) : '')
  if (v === null) return
  const n = limitInput(v)
  if (!n.ok) { error.value = t('mx.limit_bad', { typed: v.trim() }); return }
  void quick(it, { limit_set: true, limit: n.limit })
}

function archive(it: Item) { if (confirm(t('mx.del_confirm', { name: it.name }))) void bulk('archive', [it.id]) }

async function newCategory() {
  const name = prompt(t('lg.name'))
  if (!name?.trim()) return
  await run(() => post(`${base}/categories`, { name, name_en: '', sort: cats.value.length }))
}
async function renameCategory(c: Category) {
  const name = prompt(t('lg.name'), c.name)
  if (!name?.trim()) return
  await run(() => put(`${base}/categories/${c.id}`, { name, name_en: c.name_en, sort: c.sort }))
}

// A required category: every delivery or pickup order must contain something from it.
const setRequired = (c: Category) => run(() => put(`${base}/categories/${c.id}`,
  { name: c.name, name_en: c.name_en, sort: c.sort, required: !c.required }))


// ---- item editor (ItemForm.vue) ----
const form = reactive<{ open: boolean; item: Item | null; categoryId: number }>({ open: false, item: null, categoryId: 0 })
function edit(it: Item | null, categoryId = 0) { Object.assign(form, { open: true, item: it, categoryId }) }
async function saved() { form.open = false; await load() }

// ---- the dish list: rail, filters, paging ----
const allItems = computed(() => cats.value.flatMap(c => c.items))
const catSel = ref(0)
const q = ref('')
const status = ref<'' | 'on' | 'draft' | 'sold' | 'limited' | 'deleted'>('')
const station = ref<string>('')
// goods or services (docs/ORDER_KIND_DESIGN.md §8.1), for a store that sells services
// ?kind=service from the opening guide's "services" step
const kindSel = ref<'' | 'goods' | 'service'>(route.query.kind === 'service' || route.query.kind === 'goods' ? route.query.kind : '')
const kindOf = (it: Item) => it.kind ?? 'goods'
const svcMin = (it: Item) => it.service ? it.service.dur_do + it.service.dur_wait + it.service.dur_do2 : 0
const VIEW_KEY = 'menu-view'
const view = ref<'list' | 'grid'>((() => { try { return localStorage.getItem(VIEW_KEY) === 'grid' ? 'grid' : 'list' } catch { return 'list' } })())
watch(view, v => { try { localStorage.setItem(VIEW_KEY, v) } catch { /* private mode */ } })
const PAGE = 20
const pageNo = ref(1)
// the goods picked for a bulk action, and 只看已选 (§4.1)
const picked = ref<Set<number>>(new Set())
const pickedOnly = ref(false)
const filtering = computed(() => !!(q.value.trim() || status.value || station.value || kindSel.value || manualsSel.value || srcSel.value))
// what is picked stays picked through categories, searches, filters and pages
// (docs/BULK_OFFSALE_DESIGN.md §4.1): only 取消, leaving the page or an action clears it
watch([catSel, q, status, station, view, kindSel, manualsSel, srcSel], () => { pageNo.value = 1; pickedOnly.value = false })

function matches(it: Item) {
  const s = q.value.trim().toLowerCase()
  if (s && ![it.name, it.name_en, it.code ?? ''].some(x => x.toLowerCase().includes(s))) return false
  if (kindSel.value && kindOf(it) !== kindSel.value) return false
  if (status.value === 'on' && !it.published) return false
  if (status.value === 'draft' && it.published) return false
  if (status.value === 'sold' && !it.sold_out) return false
  if (status.value === 'limited' && it.left == null) return false
  if (station.value === 'none' && it.needs_prep) return false
  if (station.value === 'unassigned' && !(it.needs_prep && !it.station_id)) return false
  if (/^\d+$/.test(station.value) && !(it.needs_prep && it.station_id === Number(station.value))) return false
  if (manualsSel.value === 'has' && !books(it)) return false
  if (manualsSel.value === 'none' && books(it)) return false
  if (srcSel.value === 'hq' && !it.hq) return false
  if (srcSel.value === 'local' && it.hq) return false
  return true
}
const shownCats = computed(() => pickedOnly.value
  ? cats.value.map(c => ({ c, items: c.items.filter(it => picked.value.has(it.id)) })).filter(x => x.items.length)
  : cats.value.filter(c => !catSel.value || c.id === catSel.value)
    .map(c => ({ c, items: c.items.filter(matches) })).filter(x => x.items.length || (!filtering.value && catSel.value)))
const shownCount = computed(() => shownCats.value.reduce((n, x) => n + x.items.length, 0))
const pages = computed(() => Math.max(1, Math.ceil(shownCount.value / PAGE)))
watch(pages, n => { if (pageNo.value > n) pageNo.value = n })
// this page's slice of the dishes, still under their category headings
const pageCats = computed(() => {
  const from = (pageNo.value - 1) * PAGE, to = from + PAGE
  let i = 0
  const out: { c: Category; items: Item[]; total: number }[] = []
  for (const x of shownCats.value) {
    const items = x.items.filter(() => { const k = i++; return k >= from && k < to })
    if (items.length || (!x.items.length && i >= from && i <= to)) out.push({ c: x.c, items, total: x.items.length })
  }
  return out
})
const pageList = computed(() => {
  const n = pages.value, p = pageNo.value
  const set = new Set([1, n, p - 1, p, p + 1].filter(x => x >= 1 && x <= n))
  const out: (number | 0)[] = []
  let last = 0
  for (const x of [...set].sort((a, b) => a - b)) { if (x - last > 1) out.push(0); out.push(x); last = x }
  return out
})
function clearFilters() { q.value = ''; status.value = ''; station.value = ''; kindSel.value = ''; manualsSel.value = ''; srcSel.value = '' }

// ---- picking several goods (docs/BULK_OFFSALE_DESIGN.md §4) ----
watch(() => picked.value.size, n => { if (!n) pickedOnly.value = false })
const pageIds = computed(() => pageCats.value.flatMap(x => x.items.map(it => it.id)))
const shownIds = computed(() => shownCats.value.flatMap(x => x.items.map(it => it.id)))
const allPicked = computed(() => pageIds.value.length > 0 && pageIds.value.every(id => picked.value.has(id)))
function togglePick(id: number) { const s = new Set(picked.value); s.has(id) ? s.delete(id) : s.add(id); picked.value = s }
function togglePage() {
  const s = new Set(picked.value)
  if (allPicked.value) pageIds.value.forEach(id => s.delete(id)); else pageIds.value.forEach(id => s.add(id))
  picked.value = s
}
// 其中 N 件不在当前列表: picked in another category or filtered out
const pickedOut = computed(() => { const on = new Set(shownIds.value); return [...picked.value].filter(id => !on.has(id)).length })
// 选中全部 N 件 (按现在的分类和筛选), like a mailbox, once the page is picked
const canPickAll = computed(() => !pickedOnly.value && allPicked.value && shownIds.value.some(id => !picked.value.has(id)))
function pickAll() { const s = new Set(picked.value); shownIds.value.forEach(id => s.add(id)); picked.value = s }
function clearPicks() { picked.value = new Set(); pickedOnly.value = false }
const pickedItems = computed(() => allItems.value.filter(it => picked.value.has(it.id)))
// told before the button: what will be skipped (§4.2)
const namesOf = (xs: Item[]) => xs.slice(0, 3).map(it => [it.code, it.name].filter(Boolean).join(' ')).join('、') + (xs.length > 3 ? t('mx.and_more', { n: xs.length }) : '')
const mustPicked = computed(() => pickedItems.value.filter(it => it.hq?.must_sell && it.published))
const hqPicked = computed(() => pickedItems.value.filter(it => it.hq))
// taken off sale here by the head office: "上架" skips them (docs/BULK_OFFSALE_DESIGN.md §6.3)
const offPicked = computed(() => pickedItems.value.filter(it => it.hq?.off))
// the line on top: 总部在 … 让本店下架了 N 件：……
const hqOffText = computed(() => {
  const off = hqm.value?.off ?? []
  if (!off.length) return ''
  const names = off.slice(0, 5).map(x => [x.code, x.name].filter(Boolean).join(' ')).join('、') + (off.length > 5 ? t('mx.and_more', { n: off.length }) : '')
  return t('ls.mi.off_banner', { at: whenText(off[0].at), n: off.length, names })
})
const allHQ = computed(() => pickedItems.value.length > 0 && hqPicked.value.length === pickedItems.value.length)

// one request, one transaction; the result says what changed and what was
// skipped and why; the skipped stay picked (§4.3)
const result = ref<BulkResult | null>(null)
const MAX = BULK_MAX
async function bulk(action: BulkAction, only?: number[]) {
  const ids = only ?? [...picked.value]
  if (!ids.length) return
  if (ids.length > MAX) { error.value = t('mx.pick_max', { n: MAX }); return }
  if (action === 'archive' && !only && !confirm(t('mx.bulk_archive_confirm', { n: ids.length }))) return
  result.value = null
  const got: { r?: BulkResult } = {}
  const ok = await run(async () => { got.r = await post<BulkResult>(`${base}/items/bulk`, { ids, action }) })
  if (!ok || !got.r) return
  result.value = got.r
  if (only) return
  const live = new Set(allItems.value.map(it => it.id))
  picked.value = new Set(got.r.skipped.map(x => x.id).filter(id => live.has(id)))
}
const resultText = bulkResultText, whyText = bulkWhyText
function onlySkipped() { pickedOnly.value = true; pageNo.value = 1 }

// ---- 已删除: the store's own deleted goods, brought back off sale (§4.4) ----
interface Deleted { id: number; category_name: string; code: string; name: string; name_en: string; image_url: string; price: number; at: string | null; by: string; by_platform: boolean }
const deleted = ref<Deleted[]>([])
const dPicked = ref<Set<number>>(new Set())
const showDeleted = computed(() => status.value === 'deleted')
async function loadDeleted() {
  if (!manager.value) return
  deleted.value = (await get<{ items: Deleted[] }>(`${base}/items/deleted`).catch(() => ({ items: [] }))).items
}
watch(showDeleted, on => { dPicked.value = new Set(); if (on) void loadDeleted() })
const deletedShown = computed(() => {
  const s = q.value.trim().toLowerCase()
  return deleted.value.filter(d => !s || [d.name, d.name_en, d.code].some(x => x.toLowerCase().includes(s)))
})
const dAll = computed(() => deletedShown.value.length > 0 && deletedShown.value.every(d => dPicked.value.has(d.id)))
function dToggle(id: number) { const s = new Set(dPicked.value); s.has(id) ? s.delete(id) : s.add(id); dPicked.value = s }
function dToggleAll() { dPicked.value = dAll.value ? new Set() : new Set(deletedShown.value.slice(0, MAX).map(d => d.id)) }
async function restore(ids: number[]) {
  await bulk('restore', ids)
  if (result.value) dPicked.value = new Set(result.value.skipped.map(x => x.id))
  await loadDeleted()
}
const delWhen = (d: Deleted) => d.at ? whenText(d.at) : ''
const delWho = (d: Deleted) => d.by_platform ? t('mx.del_platform') : d.by
const delText = (d: Deleted) => { const w = delWhen(d), who = delWho(d); return w || who ? t('mx.del_by', { at: w, who }) : t('mx.del_long_ago') }

// ---- the little "more" menu of a dish or a category ----
const menu = reactive<{ kind: '' | 'item' | 'cat'; id: number; x: number; y: number }>({ kind: '', id: 0, x: 0, y: 0 })
function openMenu(kind: 'item' | 'cat', id: number, e: MouseEvent) {
  if (menu.kind === kind && menu.id === id) { menu.kind = ''; return }
  const r = (e.currentTarget as HTMLElement).getBoundingClientRect()
  const w = 180
  Object.assign(menu, { kind, id, x: Math.max(8, Math.min(r.right - w, window.innerWidth - w - 8)), y: r.bottom + 4 })
}
const closeMenu = () => { menu.kind = '' }
onMounted(() => { window.addEventListener('scroll', closeMenu, true); window.addEventListener('resize', closeMenu) })
onBeforeUnmount(() => { window.removeEventListener('scroll', closeMenu, true); window.removeEventListener('resize', closeMenu) })
const menuItem = computed(() => menu.kind === 'item' ? allItems.value.find(i => i.id === menu.id) ?? null : null)
const menuCat = computed(() => menu.kind === 'cat' ? cats.value.find(c => c.id === menu.id) ?? null : null)
function act(fn: () => unknown) { const r = fn(); closeMenu(); void r }

// ---- reordering: drag on a PC, "move up / down" in the menu anywhere ----
async function saveOrder() {
  await run(() => put(`${base}/menu-order`, { categories: cats.value.map(c => ({ id: c.id, item_ids: c.items.map(i => i.id) })) }))
}
const canDrag = computed(() => manager.value && !filtering.value)
const drag = ref<{ kind: 'item' | 'cat'; id: number } | null>(null)
const over = ref('')
function moveItem(id: number, toCat: number, beforeId: number | null) {
  const from = cats.value.find(c => c.items.some(i => i.id === id))
  const to = cats.value.find(c => c.id === toCat)
  if (!from || !to || id === beforeId) return false
  const [it] = from.items.splice(from.items.findIndex(i => i.id === id), 1)
  const at = beforeId === null ? -1 : to.items.findIndex(i => i.id === beforeId)
  to.items.splice(at < 0 ? to.items.length : at, 0, { ...it, category_id: to.id })
  return true
}
function moveCat(id: number, beforeId: number | null) {
  if (id === beforeId) return false
  const i = cats.value.findIndex(c => c.id === id)
  const [c] = cats.value.splice(i, 1)
  const at = beforeId === null ? -1 : cats.value.findIndex(x => x.id === beforeId)
  cats.value.splice(at < 0 ? cats.value.length : at, 0, c)
  return true
}
function dropOnItem(target: Item) {
  const d = drag.value
  drag.value = null; over.value = ''
  if (d?.kind === 'item' && moveItem(d.id, target.category_id, target.id)) void saveOrder()
}
function dropOnCat(c: Category) {
  const d = drag.value
  drag.value = null; over.value = ''
  if (d?.kind === 'item' && moveItem(d.id, c.id, null)) void saveOrder()
  else if (d?.kind === 'cat' && moveCat(d.id, c.id)) void saveOrder()
}
function step(it: Item, d: number) {
  const c = cats.value.find(x => x.id === it.category_id)
  if (!c) return
  const i = c.items.findIndex(x => x.id === it.id), j = i + d
  if (j < 0 || j >= c.items.length) return
  c.items.splice(j, 0, c.items.splice(i, 1)[0])
  void saveOrder()
}
function stepCat(c: Category, d: number) {
  const i = cats.value.findIndex(x => x.id === c.id), j = i + d
  if (j < 0 || j >= cats.value.length) return
  cats.value.splice(j, 0, cats.value.splice(i, 1)[0])
  void saveOrder()
}

// 还能做: by the piece or by recipe; what ran out when it sold out by itself
const stockText = (it: Item) => it.auto_out && it.out_why ? t('kc.mx.out', { why: it.out_why })
  : it.left == null ? (it.stock_mode === 'recipe' ? t('kc.mx.recipe') : t('mx.unlimited')) : it.left > 0 ? t('mx.left', { n: it.left }) : t('mx.none_left')
const stockCls = (it: Item) => ({ lim: it.left != null && it.left > 0, none: it.auto_out || it.left === 0 })
</script>

<template>
  <div class="mx warm" :class="{ 'mx-template-workbench': tab === 'templates' }" @click="closeMenu">
    <div class="page mx-page">
      <div class="mx-head">
        <div><h1>{{ t('mx.title') }}</h1><p class="mx-sub">{{ t('mx.sub') }}</p></div>
        <div class="mx-acts" v-if="manager">
          <template v-if="manager">
            <button class="btn" data-testid="open-bulk" @click="setTab('import')">{{ t('bi.tab') }}</button>
            <button class="btn" data-help="cat-new" @click="newCategory">{{ t('new_category') }}</button>
            <button v-if="canNew" class="btn primary" :disabled="cats.length === 0" data-help="item-new" @click="edit(null)">＋ {{ t('new_item') }}</button>
          </template>
        </div>
      </div>
      <div class="mx-tabs" data-testid="menu-tabs">
        <button :class="{ on: tab === 'items' }" data-testid="tab-items" @click="setTab('items')">{{ t('mx.tab_items') }} <span class="n">{{ allItems.length }}</span></button>
        <button data-help="menu-tab-tpl" :class="{ on: tab === 'templates' }" data-testid="tab-templates" @click="setTab('templates')">{{ t('ot.tab') }}</button>
        <button v-if="manager" :class="{ on: tab === 'import' }" data-testid="tab-import" @click="setTab('import')">{{ t('bi.tab') }}</button>
        <button v-if="manager" :class="{ on: tab === 'log' }" data-testid="tab-log" @click="setTab('log')">{{ t('mx.tab_log') }}</button>
        <button v-if="manager && (stations.length || tab === 'stations')" :class="{ on: tab === 'stations' }" data-testid="tab-stations" @click="setTab('stations')">{{ t('mx.tab_stations') }}</button>
      </div>
      <div v-if="error" class="banner bad">{{ error }}</div>
      <div v-if="hqm && tab === 'items'" class="banner info mx-hq" data-testid="menu-hq">
        <span>{{ t('ls.mi.banner', { n: hqm.items, m: hqm.local }) }}<template v-if="hqm.published_at"> {{ t('ls.mi.last', { at: whenText(hqm.published_at) }) }}</template></span>
        <span v-if="!hqm.local_items" class="small">{{ t('ls.mi.local_off') }}</span>
        <ul v-if="hqm.upcoming?.length" class="mx-hq-up" data-testid="menu-hq-upcoming">
          <li v-for="(u, i) in hqm.upcoming" :key="i" :data-item="u.item_id">{{ upcomingText(u, cur) }}</li></ul></div>
      <div v-if="hqm?.off?.length && tab === 'items'" class="banner warn" data-testid="menu-hq-off">{{ hqOffText }}</div>
      <div v-if="result && tab === 'items'" class="banner mx-result" :class="result.skipped.length ? 'warn' : 'ok'" data-testid="menu-bulk-result">
        <div><b>{{ resultText(result) }}</b>
          <ul v-if="result.skipped.length" class="mx-skips">
            <li v-for="x in result.skipped.slice(0, 5)" :key="x.id" :data-why="x.why"><b>{{ [x.code, x.name].filter(Boolean).join(' ') || '#' + x.id }}</b> —— {{ whyText(x) }}</li>
            <li v-if="result.skipped.length > 5" class="muted">{{ t('mx.more_n', { n: result.skipped.length - 5 }) }}</li>
          </ul></div>
        <span class="grow"></span>
        <button v-if="result.skipped.length && picked.size && !showDeleted" class="btn small" data-testid="menu-only-skipped" @click="onlySkipped">{{ t('mx.only_skipped') }}</button>
        <button class="mx-x" :aria-label="t('close')" @click="result = null">×</button>
      </div>
      <div v-if="trnNote" class="banner ok" data-testid="menu-trn-note">{{ trnNote }} <router-link to="/merchant/training">{{ t('trn.nav') }} ›</router-link></div>

      <OptionTemplates v-if="tab === 'templates'" merchant-layout :base="base" :cats="cats" :can-edit="manager" :cur="cur" @changed="load(); loadTpls()" />
      <BulkImport v-else-if="tab === 'import' && manager" :base="base" :cur="cur" :cats="cats.map(c => c.name)" :can-edit="manager" @changed="load" />
      <MenuSaleLog v-else-if="tab === 'log' && manager" :base="base" @changed="load" @deleted="setTab('items'); status = 'deleted'" />
      <MenuStationSale v-else-if="tab === 'stations' && manager" :base="base" @changed="load" />

      <div v-else class="mx-body" data-testid="menu-items">
        <!-- the category rail -->
        <aside class="mx-rail" data-testid="cats-rail">
          <div class="mx-rail-h"><b>{{ t('mx.cats') }}</b>
            <button v-if="manager" class="mx-ico" :title="t('mx.new_cat')" :aria-label="t('mx.new_cat')" @click="newCategory"><MxIcon name="plus" :size="20" /></button></div>
          <div class="mx-rail-list">
            <button class="mx-cat" :class="{ on: catSel === 0 }" data-testid="cat-all" @click="catSel = 0">
              <span class="fi"><MxIcon name="folder" /></span><span class="grow">{{ t('mx.all') }}</span><span class="n">{{ allItems.length }}</span></button>
            <div v-for="c in cats" :key="c.id" class="mx-cat" :class="{ on: catSel === c.id, over: over === 'c' + c.id }" role="button" tabindex="0"
              :data-testid="'cat-' + c.name" :draggable="canDrag" @click="catSel = c.id" @keydown.enter="catSel = c.id"
              @dragstart="drag = { kind: 'cat', id: c.id }" @dragend="drag = null; over = ''"
              @dragover.prevent="over = 'c' + c.id" @dragleave="over = ''" @drop.prevent="dropOnCat(c)">
              <span class="fi"><MxIcon name="folder" /></span><span class="grow nm">{{ mn(c) }}</span>
              <span v-if="c.required" class="req" :title="t('cat_required_hint')">{{ t('cat_required') }}</span>
              <span class="n">{{ c.items.length }}</span>
              <button v-if="manager" class="mx-dots" :aria-label="t('mx.more')" :data-testid="'cat-more-' + c.name" @click.stop="openMenu('cat', c.id, $event)"><MxIcon name="dots" /></button>
            </div>
          </div>
          <template v-if="manager">
            <button class="mx-rail-add" @click="newCategory"><MxIcon name="plus" /> {{ t('mx.new_cat') }}</button>
            <div class="mx-rail-tip"><MxIcon name="sliders" :size="16" /> {{ t('mx.drag_hint') }}</div>
          </template>
        </aside>

        <section class="mx-main">
          <div class="mx-tools">
            <label class="mx-search"><MxIcon name="search" class="si" /><input v-model="q" :placeholder="t('mx.search')" data-testid="menu-search" /></label>
            <select v-if="sellsServices()" v-model="kindSel" data-testid="menu-kind">
              <option value="">{{ t('bk.it.all_kinds') }}</option><option value="goods">{{ t('bk.it.goods') }}</option><option value="service">{{ t('bk.it.service') }}</option>
            </select>
            <select data-help="menu-status" v-model="status" data-testid="menu-status">
              <option value="">{{ t('mx.st_all') }}</option><option value="on">{{ t('mx.st_on') }}</option><option value="draft">{{ t('mx.st_draft') }}</option>
              <option value="sold">{{ t('mx.st_sold') }}</option><option value="limited">{{ t('mx.st_limited') }}</option>
              <option v-if="manager" value="deleted">{{ t('mx.st_deleted') }}</option>
            </select>
            <select v-model="station" data-testid="menu-station">
              <option value="">{{ t('mx.stn_all') }}</option>
              <option v-for="s in stations" :key="s.id" :value="String(s.id)">{{ mn(s) }}</option>
              <option value="none">{{ t('mx.stn_none') }}</option>
              <option v-if="stations.length" value="unassigned">{{ t('mx.stn_unassigned') }}</option>
            </select>
            <select v-if="trn" v-model="manualsSel" data-testid="menu-manuals">
              <option value="">{{ t('trn.mx.f_all') }}</option><option value="has">{{ t('trn.mx.f_has') }}</option><option value="none">{{ t('trn.mx.f_none') }}</option>
            </select>
            <select v-if="hqm" v-model="srcSel" data-testid="menu-source">
              <option value="">{{ t('ls.mi.src_all') }}</option><option value="hq">{{ t('ls.mi.hq') }}</option><option value="local">{{ t('ls.mi.local') }}</option>
            </select>
            <span class="grow"></span>
            <span class="mx-views">
              <button :class="{ on: view === 'list' }" :title="t('mx.view_list')" :aria-label="t('mx.view_list')" data-testid="view-list" @click="view = 'list'"><MxIcon name="list" :size="20" /></button>
              <button :class="{ on: view === 'grid' }" :title="t('mx.view_grid')" :aria-label="t('mx.view_grid')" data-testid="view-grid" @click="view = 'grid'"><MxIcon name="grid" :size="20" /></button>
            </span>
          </div>

          <div data-help="menu-bulk" v-if="picked.size && !showDeleted" class="mx-bulk" data-testid="menu-bulk">
            <div class="mx-bulk-row">
              <b data-testid="menu-picked">{{ t('mx.picked', { n: picked.size }) }}</b>
              <span v-if="pickedOut && !pickedOnly" class="muted" data-testid="menu-picked-out">{{ t('mx.picked_out', { n: pickedOut }) }} ·
                <button class="btn link small" data-testid="menu-only-picked" @click="pickedOnly = true; pageNo = 1">{{ t('mx.only_picked') }}</button></span>
              <button v-else-if="!pickedOnly && picked.size > pageIds.length" class="btn link small" data-testid="menu-only-picked" @click="pickedOnly = true; pageNo = 1">{{ t('mx.only_picked') }}</button>
              <button v-if="pickedOnly" class="btn link small" data-testid="menu-show-all" @click="pickedOnly = false">{{ t('mx.show_all') }}</button>
              <button v-if="canPickAll" class="btn link small" data-testid="menu-pick-all" @click="pickAll">{{ t('mx.pick_all', { n: shownIds.length }) }}</button>
            </div>
            <div class="mx-bulk-row">
              <template v-if="manager">
                <button class="btn small" data-act="publish" @click="bulk('publish')">{{ t('mx.bulk_publish') }}</button>
                <button class="btn small" data-act="unpublish" @click="bulk('unpublish')">{{ t('mx.bulk_draft') }}</button>
              </template>
              <template v-if="soldOut">
                <button class="btn small" data-act="sold" @click="bulk('sold_out')">{{ t('mx.bulk_sold') }}</button>
                <button class="btn small" data-act="restore" @click="bulk('in_stock')">{{ t('mx.bulk_restore') }}</button>
              </template>
              <button v-if="trn" class="btn small" data-act="bulk-recipes" @click="bulkRecipes">📖 {{ t('trn.mx.bulk') }}</button>
              <button v-if="manager" class="btn small danger" data-act="archive" :disabled="allHQ" :title="allHQ ? t('mx.hint_hq_all') : ''" @click="bulk('archive')">{{ t('mx.bulk_archive') }}</button>
              <span class="grow"></span>
              <button class="btn link small" data-testid="menu-pick-clear" @click="clearPicks">{{ t('cancel') }}</button>
            </div>
            <div v-if="manager && (mustPicked.length || hqPicked.length)" class="mx-hints" data-testid="menu-bulk-hints">
              <div v-if="mustPicked.length" data-hint="must">⚠ {{ t('mx.hint_must', { names: namesOf(mustPicked) }) }}</div>
              <div v-if="offPicked.length" data-hint="hq_off">⚠ {{ t('mx.hint_hq_off', { n: offPicked.length }) }}</div>
              <div v-if="allHQ" data-hint="hq">⚠ {{ t('mx.hint_hq_all') }}</div>
              <div v-else-if="hqPicked.length" data-hint="hq">⚠ {{ t('mx.hint_hq_some', { n: hqPicked.length }) }}</div>
            </div>
          </div>

          <!-- 已删除 -->
          <template v-if="showDeleted">
            <p class="mx-deltip muted">{{ t('mx.del_tip') }}</p>
            <div v-if="dPicked.size" class="mx-bulk" data-testid="menu-del-bulk">
              <div class="mx-bulk-row"><b>{{ t('mx.picked', { n: dPicked.size }) }}</b>
                <button class="btn small primary" data-act="undelete" @click="restore([...dPicked])">{{ t('mx.undelete') }}</button>
                <span class="grow"></span><button class="btn link small" @click="dPicked = new Set()">{{ t('cancel') }}</button></div>
            </div>
            <table class="data mx-table" data-testid="menu-deleted">
              <thead><tr><th class="c-ck"><input type="checkbox" :checked="dAll" :aria-label="t('mx.all')" @change="dToggleAll" /></th>
                <th class="c-info" colspan="2">{{ t('mx.col_info') }}</th><th class="c-price">{{ t('mx.col_price') }}</th>
                <th>{{ t('mx.col_deleted') }}</th><th class="c-ops">{{ t('mx.col_ops') }}</th></tr></thead>
              <tbody>
                <tr v-for="d in deletedShown" :key="d.id" class="mx-row off" :class="{ picked: dPicked.has(d.id) }" :data-testid="'del-row-' + d.id">
                  <td class="c-ck"><input type="checkbox" :checked="dPicked.has(d.id)" :aria-label="d.name" @change="dToggle(d.id)" /></td>
                  <td class="c-img"><img v-small="84" v-if="d.image_url" :src="d.image_url" alt="" loading="lazy" /><span v-else class="mx-noimg">{{ t('mx.no_pic') }}</span></td>
                  <td class="c-info"><div class="mx-nm"><span v-if="d.code" class="code">{{ d.code }}</span><b>{{ d.name }}</b></div>
                    <div class="mx-en">{{ d.category_name }}</div></td>
                  <td class="c-price price">{{ money(d.price, cur) }}</td>
                  <td class="muted" data-testid="del-when">{{ delText(d) }}</td>
                  <td class="c-ops"><div class="mx-ops"><button class="op red" data-act="undelete-one" @click="restore([d.id])">{{ t('mx.undelete') }}</button></div></td>
                </tr>
                <tr v-if="!deletedShown.length"><td colspan="6" class="muted mx-emptyrow">{{ t('mx.del_empty') }}</td></tr>
              </tbody>
            </table>
          </template>

          <!-- list -->
          <table v-else-if="view === 'list'" class="data mx-table">
            <thead><tr>
              <th class="c-h"></th>
              <th class="c-ck"><input type="checkbox" :checked="allPicked" :aria-label="t('mx.all')" @change="togglePage" /></th>
              <th class="c-info" colspan="2">{{ t('mx.col_info') }}</th><th class="c-price">{{ t('mx.col_price') }}</th>
              <th class="c-stock">{{ t('mx.col_stock') }}</th><th class="c-stn">{{ t('mx.col_station') }}</th>
              <th class="c-st">{{ t('mx.col_status') }}</th><th class="c-ops">{{ t('mx.col_ops') }}</th></tr></thead>
            <tbody v-for="x in pageCats" :key="x.c.id" class="mx-grp" :data-cat="x.c.name">
              <tr class="mx-gh" :class="{ over: over === 'g' + x.c.id }" @dragover.prevent="over = 'g' + x.c.id" @dragleave="over = ''" @drop.prevent="dropOnCat(x.c)">
                <td colspan="9"><div class="mx-gh-in">
                  <h2>{{ x.c.name }} <span class="cnt">({{ x.total }})</span>
                    <span v-if="x.c.required" class="tag brand" :title="t('cat_required_hint')" data-testid="cat-required">{{ t('cat_required') }}</span></h2>
                  <span class="grow"></span>
                  <LangsButton small :base="base" :scope="`category/${x.c.id}`" :name="x.c.name" />
                  <template v-if="manager">
                    <button data-help="cat-required" class="btn small" :title="t('cat_required_hint')" data-testid="toggle-required" @click="setRequired(x.c)">{{ x.c.required ? t('cat_required_off') : t('cat_required_on') }}</button>
                    <button v-if="canNew" class="btn small" @click="edit(null, x.c.id)">＋ {{ t('new_item') }}</button>
                  </template>
                </div></td></tr>
              <tr v-for="it in x.items" :key="it.id" class="mx-row" :class="{ off: !it.published || it.sold_out, over: over === 'i' + it.id, picked: picked.has(it.id) }"
                :data-testid="'item-row-' + it.id" @dragover.prevent="drag?.kind === 'item' && (over = 'i' + it.id)" @dragleave="over = ''" @drop.prevent="dropOnItem(it)">
                <td class="c-h"><span v-if="manager" class="mx-handle" :class="{ dis: !canDrag }" :draggable="canDrag" :title="canDrag ? t('mx.drag') : t('mx.drag_off')"
                  @dragstart="drag = { kind: 'item', id: it.id }" @dragend="drag = null; over = ''"><MxIcon name="grip" /></span></td>
                <td data-help="item-pick" class="c-ck"><input type="checkbox" :checked="picked.has(it.id)" :aria-label="it.name" @change="togglePick(it.id)" /></td>
                <td class="c-img"><img v-small="160" v-if="it.image_url" :src="it.image_url" alt="" loading="lazy" /><span v-else class="mx-noimg">{{ t('mx.no_pic') }}</span></td>
                <td class="c-info">
                  <div class="mx-nm"><span v-if="it.code" class="code" data-testid="item-code-tag">{{ it.code }}</span><b>{{ it.name }}</b>
                    <span v-if="hqm" class="src" :class="it.hq ? 'hq' : 'loc'" :title="it.hq ? t('ls.mi.lock') : ''" data-testid="item-src">{{ it.hq ? '🔒 ' + t('ls.mi.hq') : t('ls.mi.local') }}</span>
                    <span v-if="it.kind === 'service'" class="svc" data-testid="item-svc-tag">{{ t('bk.it.service') }} · {{ t('bk.minutes', { n: svcMin(it) }) }}</span>
                    <span v-if="books(it)" class="mx-book" :title="t('trn.mx.book', { n: books(it) })" data-testid="item-books"><MxIcon name="book" :size="15" />{{ books(it) }}</span></div>
                  <div class="mx-en">{{ [it.code, it.name_en].filter(Boolean).join(' / ') }}</div>
                  <div v-if="it.template_ids?.length" class="mx-tpls">
                    <span class="tag warn" data-testid="item-templates-tag">{{ t('ot.on', { names: it.template_ids.map(tplName).join('、') }) }}</span>
                  </div>
                </td>
                <td class="c-price price">{{ money(it.price, cur) }}
                  <span v-if="it.hq?.local_price != null" class="tag warn" data-testid="item-own-price">{{ t('ls.mi.own_price') }}</span>
                  <div v-if="it.hq" class="hqp" data-testid="item-plan">{{ t('ls.mi.plan', { p: money(it.hq.plan_price, cur) }) }} · {{ ruleText(it.hq.price_rule, it.hq.range_bp) }}</div>
                  <div v-for="p in platforms" :key="p.id" class="pfline" :data-platform="p.prefix" :class="{ own: it.platform_prices?.[p.id] != null }">
                    <i :style="{ background: p.color }"></i>{{ p.prefix }} {{ money(it.platform_prices?.[p.id] ?? it.platform_auto?.[p.id] ?? it.price, cur) }}</div></td>
                <td class="c-stock"><span :class="stockCls(it)" data-testid="item-left">{{ stockText(it) }}</span></td>
                <td class="c-stn"><span v-if="!it.needs_prep" class="muted">{{ t('no_prep') }}</span><template v-else-if="stationOf(it)">{{ mn(stationOf(it)!) }}</template>
                  <span v-else-if="stations.length" class="tag warn">{{ t('unassigned') }}</span><span v-else class="muted">—</span></td>
                <td class="c-st"><span class="pill" :class="it.sold_out ? 'sold' : it.published ? 'on' : 'draft'">{{ it.sold_out ? t('sold_out') : it.published ? t('mx.st_on') : t('mx.st_draft') }}</span>
                  <span v-if="it.sold_out && !it.published" class="pill draft">{{ t('mx.st_draft') }}</span>
                  <span v-if="it.hq?.off" class="pill must" :title="t('ls.mi.off_hint')" data-testid="item-hq-off">🔒 {{ t('ls.mi.off') }}</span>
                  <span v-else-if="it.hq?.must_sell" class="pill must" :title="t('ls.mi.must_hint')" data-testid="item-must">{{ t('ls.mi.must') }}</span></td>
                <td class="c-ops"><div class="mx-ops">
                  <button data-help="item-edit" v-if="manager && !it.hq" class="op red" @click="edit(it)">{{ t('edit') }}</button>
                  <button v-else-if="manager && it.hq && it.hq.price_rule !== 'locked'" class="op red" data-testid="item-local-price" @click="lp = it">{{ t('ls.mi.price_btn') }}</button>
                  <button data-help="item-sold" v-if="soldOut && !it.hq?.off" class="op" @click="quick(it, { sold_out: !it.sold_out })">{{ it.sold_out ? t('restore') : t('mx.sold_out') }}</button>
                  <LangsButton small :base="base" :scope="`item/${it.id}`" :name="it.name" />
                  <button data-help="item-more" v-if="manager || soldOut || canSend || (it.hq && stockCan)" class="op dots" :aria-label="t('mx.more')" :data-testid="'item-more-' + it.id" @click.stop="openMenu('item', it.id, $event)"><MxIcon name="dots" /></button>
                </div></td>
              </tr>
              <tr v-if="!x.items.length"><td colspan="9" class="muted mx-emptyrow">{{ t('mx.empty_cat') }}</td></tr>
            </tbody>
          </table>

          <!-- grid -->
          <div v-else class="mx-gridwrap">
            <div v-if="manager" class="mx-gridall"><label class="check"><input type="checkbox" :checked="allPicked" @change="togglePage" /> {{ t('mx.all') }}</label></div>
            <template v-for="x in pageCats" :key="x.c.id">
              <div class="mx-gh-in mx-ggh"><h2>{{ x.c.name }} <span class="cnt">({{ x.total }})</span>
                  <span v-if="x.c.required" class="tag brand">{{ t('cat_required') }}</span></h2><span class="grow"></span>
                <LangsButton small :base="base" :scope="`category/${x.c.id}`" :name="x.c.name" />
                <button v-if="manager && canNew" class="btn small" @click="edit(null, x.c.id)">＋ {{ t('new_item') }}</button></div>
              <div class="mx-grid">
                <div v-for="it in x.items" :key="it.id" class="mx-card" :class="{ off: !it.published || it.sold_out, picked: picked.has(it.id) }" :data-testid="'item-card-' + it.id">
                  <div class="pic"><img v-small="160" v-if="it.image_url" :src="it.image_url" alt="" loading="lazy" /><span v-else class="mx-noimg">{{ t('mx.no_pic') }}</span>
                    <input type="checkbox" class="ck" :checked="picked.has(it.id)" :aria-label="it.name" @change="togglePick(it.id)" />
                    <span class="pill" :class="it.sold_out ? 'sold' : it.published ? 'on' : 'draft'">{{ it.sold_out ? t('sold_out') : it.published ? t('mx.st_on') : t('mx.st_draft') }}</span>
                    <span v-if="it.hq?.off" class="pill must hqoff" :title="t('ls.mi.off_hint')">🔒 {{ t('ls.mi.off') }}</span></div>
                  <div class="bd">
                    <div class="mx-nm"><span v-if="it.code" class="code">{{ it.code }}</span><b>{{ it.name }}</b>
                      <span v-if="hqm" class="src" :class="it.hq ? 'hq' : 'loc'">{{ it.hq ? '🔒 ' + t('ls.mi.hq') : t('ls.mi.local') }}</span>
                      <span v-if="it.kind === 'service'" class="svc">{{ t('bk.it.service') }}</span>
                      <span v-if="books(it)" class="mx-book" :title="t('trn.mx.book', { n: books(it) })"><MxIcon name="book" :size="15" />{{ books(it) }}</span></div>
                    <div class="mx-en">{{ it.name_en }}</div>
                    <div class="row between"><span class="price">{{ money(it.price, cur) }}</span>
                      <small :class="stockCls(it)">{{ stockText(it) }}</small></div>
                    <div class="mx-ops">
                      <button data-help="item-edit" v-if="manager && !it.hq" class="op red" @click="edit(it)">{{ t('edit') }}</button>
                      <button v-else-if="manager && it.hq && it.hq.price_rule !== 'locked'" class="op red" @click="lp = it">{{ t('ls.mi.price_btn') }}</button>
                      <button data-help="item-sold" v-if="soldOut && !it.hq?.off" class="op" @click="quick(it, { sold_out: !it.sold_out })">{{ it.sold_out ? t('restore') : t('mx.sold_out') }}</button>
                      <LangsButton small :base="base" :scope="`item/${it.id}`" :name="it.name" />
                      <button data-help="item-more" v-if="manager || soldOut || canSend || (it.hq && stockCan)" class="op dots" :aria-label="t('mx.more')" @click.stop="openMenu('item', it.id, $event)"><MxIcon name="dots" /></button>
                    </div>
                  </div>
                </div>
              </div>
            </template>
          </div>

          <div v-if="loaded && !showDeleted && !shownCount && (filtering || !catSel)" class="mx-none">{{ t('mx.empty') }}
            <button v-if="filtering" class="btn small" @click="clearFilters">{{ t('mx.clear') }}</button></div>

          <div v-if="!showDeleted" class="mx-foot">
            <span class="muted">{{ t('mx.total', { n: shownCount }) }}</span>
            <span class="grow"></span>
            <nav v-if="pages > 1" class="mx-pager" data-testid="menu-pager">
              <button :disabled="pageNo === 1" aria-label="‹" @click="pageNo--"><span class="rtl-flip">‹</span></button>
              <template v-for="(p, i) in pageList" :key="i">
                <span v-if="p === 0" class="gap">…</span>
                <button v-else :class="{ on: p === pageNo }" @click="pageNo = p">{{ p }}</button>
              </template>
              <button :disabled="pageNo === pages" aria-label="›" @click="pageNo++"><span class="rtl-flip">›</span></button>
            </nav>
          </div>
        </section>
      </div>
    </div>

    <!-- the "more" menu -->
    <div v-if="menuItem" class="mx-pop" :style="{ left: menu.x + 'px', top: menu.y + 'px' }" data-testid="item-menu" @click.stop>
      <button v-if="canSend && menuItem.published && !menuItem.sold_out" data-testid="item-send" @click="act(() => { sendRefs = [{ k: 'item', id: menuItem!.id }] })">{{ t('sd.send_to') }}</button>
      <button data-help="item-left" v-if="soldOut" @click="act(() => setStock(menuItem!))">{{ t('mx.stock_set') }}</button>
      <template v-if="manager">
        <button data-help="item-onoff" v-if="(!menuItem.hq?.must_sell || !menuItem.published) && !menuItem.hq?.off" @click="act(() => quick(menuItem!, { published: !menuItem!.published }))">{{ menuItem.published ? t('mx.bulk_draft') : t('mx.bulk_publish') }}</button>
        <button data-help="item-up" :disabled="filtering" data-act="up" @click="act(() => step(menuItem!, -1))">{{ t('mx.move_up') }}</button>
        <button :disabled="filtering" data-act="down" @click="act(() => step(menuItem!, 1))">{{ t('mx.move_down') }}</button>
        <button data-help="item-del" v-if="!menuItem.hq" class="bad" data-act="archive-one" @click="act(() => archive(menuItem!))">{{ t('mx.bulk_archive') }}</button>
      </template>
      <template v-if="menuItem.hq && stockCan">
        <button data-testid="item-hq-stock" @click="act(() => { hs = menuItem })">{{ t('kc.us.title') }}</button>
      </template>
    </div>
    <div v-if="menuCat" class="mx-pop" :style="{ left: menu.x + 'px', top: menu.y + 'px' }" data-testid="cat-menu" @click.stop>
      <button @click="act(() => renameCategory(menuCat!))">{{ t('mx.rename') }}</button>
      <button @click="act(() => setRequired(menuCat!))">{{ menuCat.required ? t('cat_required_off') : t('cat_required_on') }}</button>
      <button v-if="canNew" @click="act(() => edit(null, menuCat!.id))">＋ {{ t('new_item') }}</button>
      <button @click="act(() => stepCat(menuCat!, -1))">{{ t('mx.move_up') }}</button>
      <button @click="act(() => stepCat(menuCat!, 1))">{{ t('mx.move_down') }}</button>
    </div>


    <StoreLocalPrice v-if="lp" :item="lp" :base="base" :cur="cur" @close="lp = null" @saved="lp = null; load()" />
    <StoreHQStock v-if="hs" :item="hs" :base="base" :cur="cur" @close="hs = null" @saved="hs = null; load()" />
    <SendTo v-if="sendRefs" :bid="bid" :refs="sendRefs" @close="sendRefs = null" />
    <ItemForm v-if="form.open" tabbed :item="form.item" :category-id="form.categoryId" :cats="cats" :stations="stations" :cur="cur"
      :platforms="platforms" :base="base" :services="sellsServices()" :kind="kindSel === 'service' || !sellsGoods() ? 'service' : 'goods'" @saved="saved" @changed="load()" @close="form.open = false; loadManuals()" @manage-templates="form.open = false; setTab('templates')" />
  </div>
</template>

<style scoped>
.mx-hq { display: flex; flex-wrap: wrap; gap: 4px 12px; align-items: center; }
.mx-hq-up { flex-basis: 100%; margin: 2px 0 0; padding-inline-start: 18px; font-size: 13px; color: #2556a8; }
.mx-nm .src { font-size: 11.5px; font-weight: 700; border-radius: 5px; padding: 0 6px; margin-inline-start: 6px; vertical-align: middle; white-space: nowrap; }
.mx-nm .src.hq { background: #fbecc8; color: #8a5a00; } .mx-nm .src.loc { background: #e7eefb; color: #2556a8; }
.hqp { font-size: 12px; color: var(--muted); font-weight: 400; white-space: nowrap; }
.pill.must { background: #fbe3df; color: #b42318; }
.mx-nm .mx-book { display: inline-flex; align-items: center; gap: 2px; margin-inline-start: 6px; color: #8a6a12; font-size: 12px; font-weight: 600; vertical-align: middle; }
.mx-nm .svc { font-size: 12px; color: var(--brand); border: 1px solid currentColor; border-radius: 999px; padding: 0 7px; margin-inline-start: 6px; white-space: nowrap; font-weight: 500; }
.mx { --pink: #fbeae3; --pink-line: #efb9a8; --card: #fffdf9; --line: #eadfce; --bg: #f7f1e7;
  min-height: 100%; background: var(--bg); }
.mx-page { display: grid; gap: 14px; grid-template-columns: minmax(0, 1fr); }
.mx-body > *, .mx-page > * { min-width: 0; }
@media (min-width: 1024px) and (min-height: 640px) {
  :global(.shell-main:has(> .mx-template-workbench)) {
    display: flex; flex-direction: column; height: calc(100dvh - var(--shell-top, 0px));
  }
  .mx.mx-template-workbench { display: flex; flex: 1; min-height: 0; }
  .mx-template-workbench > .mx-page { display: flex; flex-direction: column; width: 100%; min-height: 0; }
  .mx-template-workbench > .mx-page > :not(.merchant-templates) { flex: none; }
}
.mx-head { display: flex; flex-wrap: wrap; gap: 12px; align-items: flex-start; justify-content: space-between; }
.mx-head h1 { font-size: 26px; letter-spacing: .5px; color: #2f1810; }
.mx-sub { color: var(--muted); font-size: 13.5px; margin-top: 2px; }
.mx-acts { display: flex; flex-wrap: wrap; gap: 10px; }
.mx-acts .btn { background: var(--card); border-color: var(--line); }
.mx-acts .btn.primary { background: var(--brand); border-color: var(--brand); color: #fff; }
.mx-tabs { display: flex; gap: 8px; border-bottom: 1px solid var(--line); overflow-x: auto; }
.mx-tabs button { border: 0; background: none; padding: 10px 18px; font: inherit; font-size: 16px; font-weight: 600; color: #5b4636; border-bottom: 3px solid transparent;
  margin-bottom: -1px; cursor: pointer; white-space: nowrap; }
.mx-tabs button.on { color: var(--brand); border-bottom-color: var(--brand); }
.mx-tabs .n { font-variant-numeric: tabular-nums; }

.mx-body { display: grid; grid-template-columns: 230px minmax(0, 1fr); gap: 14px; align-items: start; }
.mx-rail { background: var(--card); border: 1px solid var(--line); border-radius: 12px; padding: 12px 0; position: sticky; top: 12px; }
.mx-rail-h { display: flex; align-items: center; justify-content: space-between; padding: 0 14px 10px; font-size: 16px; }
.mx-ico { border: 0; background: none; font-size: 20px; color: #5b4636; cursor: pointer; line-height: 1; padding: 2px 4px; }
.mx-rail-list { display: grid; }
.mx-cat { display: flex; align-items: center; gap: 8px; width: 100%; border: 0; background: none; font: inherit; color: var(--ink); text-align: start;
  padding: 10px 14px; cursor: pointer; border-inline-start: 3px solid transparent; }
.mx-cat:hover { background: #fbf4ea; }
.mx-cat.on { background: var(--pink); border-inline-start-color: var(--brand); color: var(--brand); font-weight: 700; }
.mx-cat.over { outline: 2px dashed var(--brand); outline-offset: -3px; }
.mx-cat .fi { color: #8a7464; display: inline-flex; } .mx-cat.on .fi { color: var(--brand); }
.mx-cat .nm { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.mx-cat .n { color: var(--muted); font-variant-numeric: tabular-nums; font-weight: 500; } .mx-cat.on .n { color: var(--brand); }
.mx-cat .req { font-size: 11px; color: var(--brand); border: 1px solid var(--pink-line); border-radius: 4px; padding: 0 4px; }
.mx-dots { border: 0; background: none; color: #8a7464; cursor: pointer; padding: 0 2px; line-height: 0; opacity: 0; }
.mx-cat:hover .mx-dots, .mx-cat.on .mx-dots, .mx-dots:focus-visible { opacity: 1; }
@media (hover: none) { .mx-dots { opacity: 1; } }
.mx-rail-add { display: flex; align-items: center; gap: 6px; width: calc(100% - 28px); margin: 8px 14px 0; padding: 12px 0 10px; border: 0; border-top: 1px solid var(--line); background: none;
  color: var(--brand); font: inherit; font-weight: 700; text-align: start; cursor: pointer; }
.mx-rail-tip { margin: 0 14px; padding-top: 10px; border-top: 1px solid var(--line); color: var(--muted); font-size: 12.5px; }

.mx-main { background: var(--card); border: 1px solid var(--line); border-radius: 12px; padding: 12px; min-width: 0; }
.mx-tools { display: flex; flex-wrap: wrap; gap: 10px; align-items: center; margin-bottom: 10px; }
.mx-tools select { width: 180px; background: #fff; }
.mx-search { position: relative; flex: 1 1 260px; max-width: 440px; }
.mx-search .si { position: absolute; inset-inline-start: 11px; top: 50%; transform: translateY(-50%); color: #8a7464; font-size: 17px; pointer-events: none; }
.mx-search input { padding-inline-start: 34px; background: #fff; }
.mx-views { display: inline-flex; border: 1px solid var(--line); border-radius: 8px; overflow: hidden; background: #fff; }
.mx-views button { border: 0; background: none; width: 42px; height: 38px; cursor: pointer; color: #5b4636; display: inline-grid; place-items: center; }
.mx-views button.on { background: var(--pink); color: var(--brand); }
.mx-bulk { display: grid; gap: 6px; background: var(--pink); border: 1px solid var(--pink-line); border-radius: 10px; padding: 8px 12px; margin-bottom: 10px;
  position: sticky; top: 0; z-index: 5; box-shadow: 0 2px 6px rgba(60, 30, 10, .08); }
.mx-bulk-row { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.mx-bulk b { color: var(--brand); }
.mx-hints { color: #8a5a00; font-size: 13px; display: grid; gap: 2px; }
.mx-result { display: flex; gap: 10px; align-items: flex-start; }
.mx-skips { margin: 4px 0 0; padding-inline-start: 18px; font-size: 13.5px; }
.mx-x { border: 0; background: none; font-size: 20px; line-height: 1; cursor: pointer; color: inherit; opacity: .6; }
.mx-deltip { margin: 0 0 8px; font-size: 13.5px; }

.mx-table { width: 100%; border-collapse: separate; border-spacing: 0; }
.mx-table thead th { background: #f4ebde; color: #3b2418; font-weight: 600; font-size: 14px; padding: 11px 10px; text-align: start; border: 0; }
.mx-table thead th:first-child { border-start-start-radius: 8px; border-end-start-radius: 8px; }
.mx-table thead th:last-child { border-start-end-radius: 8px; border-end-end-radius: 8px; }
.mx-table td { padding: 10px; border-bottom: 1px solid #f0e6d8; vertical-align: middle; background: transparent; }
.mx-gh td { padding: 14px 10px 10px; border-bottom: 1px solid var(--line); }
.mx-gh.over td { background: var(--pink); }
.mx-gh-in { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.mx-gh-in h2 { font-size: 18px; color: #2f1810; display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.mx-gh-in .cnt { font-weight: 500; color: #5b4636; }
.mx-gh-in .btn { background: #fff; border-color: var(--line); }
.mx-row:hover td { background: #fdf8f1; }
.mx-row.over td { box-shadow: inset 0 2px 0 var(--brand); }
.mx-row.picked td { background: #fdf1ec; }
.mx-row.off .c-img img { filter: grayscale(.6); opacity: .7; }
.c-h { width: 22px; padding-inline: 4px 0 !important; } .c-ck { width: 34px; } .c-img { width: 84px; }
.c-price { width: 100px; } .c-stock { width: 110px; } .c-stn { width: 110px; } .c-st { width: 110px; } .c-ops { width: 250px; }
.pfline { font-size: 11.5px; color: var(--muted); font-weight: 400; white-space: nowrap; } .pfline i { display: inline-block; width: 7px; height: 7px; border-radius: 50%; margin-inline-end: 4px; } .pfline.own { color: var(--ink, #222); }
.mx-handle { cursor: grab; color: #a8927f; user-select: none; display: inline-flex; }
.mx-handle.dis { cursor: not-allowed; opacity: .35; }
.c-img img, .mx-noimg { width: 76px; height: 56px; border-radius: 8px; object-fit: cover; display: block; }
.mx-noimg { background: #f3e9da; color: #a8927f; font-size: 12px; display: grid; place-items: center; }
.mx-nm { display: flex; align-items: baseline; gap: 8px; flex-wrap: wrap; font-size: 16px; }
.mx-nm .code { color: var(--brand); font-weight: 700; }
.mx-nm b { color: #2f1810; overflow-wrap: anywhere; }
.mx-en { color: #6f5a4b; font-size: 13.5px; margin-top: 2px; overflow-wrap: anywhere; }
.mx-tpls { display: flex; flex-wrap: wrap; gap: 4px; margin-top: 4px; }
.price { font-weight: 700; font-size: 17px; color: #2f1810; font-variant-numeric: tabular-nums; white-space: nowrap; }
.lim { color: #c56a12; font-weight: 700; } .none { color: var(--bad); font-weight: 700; }
.pill { display: inline-flex; align-items: center; gap: 5px; border-radius: 999px; padding: 3px 11px; font-size: 13px; font-weight: 700; white-space: nowrap; margin: 1px 4px 1px 0; }
.pill::before { content: ''; width: 6px; height: 6px; border-radius: 50%; background: currentColor; }
.pill.on { background: #e6f2e2; color: #2f7a2a; } .pill.draft { background: #efe9e1; color: #7b6657; } .pill.sold { background: #fbe3df; color: #b42318; }
.mx-ops { display: flex; flex-wrap: wrap; align-items: center; justify-content: flex-end; row-gap: 4px; }
.mx-ops .langs-btn { margin-inline: 6px 2px; }
.mx-ops .op { border: 0; background: none; font: inherit; font-weight: 600; color: #6f5a4b; padding: 4px 10px; cursor: pointer; white-space: nowrap; }
.mx-ops .op + .op { border-inline-start: 1px solid var(--line); }
.mx-ops .op.red { color: var(--brand); }
.mx-ops .op.dots { line-height: 0; color: #5b4636; }
.mx-emptyrow { text-align: center; padding: 18px !important; }

.mx-gridwrap { display: grid; gap: 10px; }
.mx-gridall { color: var(--muted); }
.mx-ggh { padding: 10px 2px 2px; border-bottom: 1px solid var(--line); }
.mx-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(200px, 1fr)); gap: 12px; padding-bottom: 8px; }
.mx-card { border: 1px solid var(--line); border-radius: 12px; overflow: hidden; background: #fff; display: flex; flex-direction: column; }
.mx-card.picked { border-color: var(--brand); box-shadow: 0 0 0 1px var(--brand); }
.mx-card .pic { position: relative; aspect-ratio: 4 / 3; background: #f3e9da; }
.mx-card .pic img, .mx-card .pic .mx-noimg { width: 100%; height: 100%; border-radius: 0; }
.mx-card.off .pic img { filter: grayscale(.6); opacity: .75; }
.mx-card .ck { position: absolute; top: 8px; inset-inline-start: 8px; background: #fff; }
.mx-card .pic .pill { position: absolute; top: 8px; inset-inline-end: 4px; }
.mx-card .bd { padding: 10px 12px; display: grid; gap: 6px; flex: 1; align-content: start; }
.mx-card .mx-ops { justify-content: flex-start; margin-inline-start: -10px; }

.mx-none { text-align: center; padding: 28px; color: var(--muted); display: grid; gap: 10px; justify-items: center; }
.mx-foot { display: flex; align-items: center; gap: 10px; padding: 14px 6px 4px; flex-wrap: wrap; }
.mx-pager { display: flex; gap: 8px; align-items: center; }
.mx-pager button { min-width: 38px; height: 36px; border: 1px solid var(--line); background: #fff; border-radius: 8px; font: inherit; font-weight: 600; cursor: pointer; color: #3b2418; }
.mx-pager button.on { background: var(--brand); border-color: var(--brand); color: #fff; }
.mx-pager button:disabled { opacity: .4; cursor: default; }
.mx-pager .gap { color: var(--muted); }

.mx-pop { position: fixed; z-index: 70; width: 180px; background: #fff; border: 1px solid var(--line); border-radius: 10px; box-shadow: 0 10px 28px rgba(60, 30, 10, .18); padding: 4px; display: grid; }
.mx-pop button { border: 0; background: none; font: inherit; text-align: start; padding: 9px 12px; border-radius: 7px; cursor: pointer; color: var(--ink); }
.mx-pop button:hover:not(:disabled) { background: #fbf4ea; }
.mx-pop button:disabled { opacity: .4; cursor: default; }
.mx-pop button.bad { color: var(--bad); }

/* the dish list follows the room it has (a container query): the station
   column goes first, then each dish turns into a card */
.mx-main { container-type: inline-size; }
@container (max-width: 980px) {
  .c-stn { display: none; }
  .c-ops { width: 200px; }
  /* the globe alone where the row is short of room */
  .mx-row .mx-ops :deep(.langs-btn span) { display: none; }
  .mx-row .mx-ops :deep(.langs-btn) { padding: 3px 6px; }
}
@container (max-width: 720px) {
  .mx-tools select { flex: 1 1 140px; width: auto; }
  .mx-search { flex-basis: 100%; max-width: none; }
  .mx-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; }
  .mx-foot { justify-content: center; }
}
/* an upright iPad too: long words in other languages do not fit the table there */
@container (max-width: 800px) {
  .mx-table thead { display: none; }
  .mx-table, .mx-table tbody { display: block; }
  .mx-gh, .mx-gh td { display: block; }
  .mx-row { display: grid; grid-template-columns: 26px 72px minmax(0, 1fr) fit-content(110px); grid-template-areas: "ck img info price" "ck img stock st" "ops ops ops ops";
    column-gap: 10px; row-gap: 4px; padding: 10px 2px; border-bottom: 1px solid #f0e6d8; }
  .mx-row td { padding: 0; border: 0; width: auto; }
  .mx-row .c-h, .mx-row .c-stn { display: none; }
  .mx-row .c-ck { grid-area: ck; } .mx-row .c-img { grid-area: img; } .mx-row .c-info { grid-area: info; }
  .mx-row .c-price { grid-area: price; text-align: end; } .mx-row .c-stock { grid-area: stock; font-size: 13px; } .mx-row .c-st { grid-area: st; text-align: end; }
  .mx-row .c-ops { grid-area: ops; border-top: 1px dashed #efe3d2; padding-top: 4px; }
  .c-img img, .mx-noimg { width: 72px; height: 60px; }
  .mx-nm { font-size: 15px; } .price { font-size: 16px; }
  /* a long status wraps instead of squeezing the name */
  .mx-row .pill { white-space: normal; text-align: start; border-radius: 12px; }
}
@media (max-width: 1180px) {
  .mx-body { grid-template-columns: 200px minmax(0, 1fr); }
}
/* phone and narrow iPad: the rail turns into a row of chips */
@media (max-width: 860px) {
  .mx-head h1 { font-size: 22px; }
  .mx-acts { width: 100%; }
  .mx-acts .btn { flex: 1 1 auto; }
  .mx-body { grid-template-columns: minmax(0, 1fr); }
  .mx-rail { position: static; padding: 8px; min-width: 0; }
  .mx-rail-h, .mx-rail-tip { display: none; }
  .mx-rail-list { display: flex; overflow-x: auto; gap: 6px; scrollbar-width: none; }
  .mx-cat { width: auto; flex: none; border: 1px solid var(--line); border-radius: 999px; padding: 6px 12px; white-space: nowrap; }
  .mx-cat.on { border-color: var(--brand); }
  .mx-rail-add { display: none; }
  .mx-main { padding: 10px; }
}
</style>

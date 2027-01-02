<script setup lang="ts">
// Order for a customer: the customer sent their order over WeChat, LINE,
// WhatsApp or the phone, and staff put it in here (docs/MANUAL_ORDER_DESIGN.md).
// Left: the dishes as a table. Right: the store member, the address and the
// dish search. The store's own members are found by number, phone or name;
// "new member" holds the next number for an hour.
import FailRecordTag from './FailRecordTag.vue'
import { seqText } from '../seq'
import { computed, defineAsyncComponent, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { imeKey } from '../ime'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, get, post, put } from '../api'
import { latest, stableKey } from '../retry'
import { has, mn, money, pick, promoLabel, t, whenText } from '../i18n'
import { shopPhone } from '../phoneText'
import { cashKeys, cashRule, type CashRule } from '../cash'
import { apiChangeError, changeChoices, planError, wayOut, type ChangeTo } from '../change'
import { can, currentRole, session } from '../session'
import '../stockForce'
import { isPhoneCheck, phoneApiText } from '../phoneMsg'
import type { AddonQuote, AddressHint, Adjust, DinePresets, Item, NoteGroup, Option, OptionGroup, Order, OrderItem, PayOptions, Quote, Storefront, StoreMember, Totals, Zone } from '../types'
import AdjustSheet from './checkout/AdjustSheet.vue'
import ApproveDialog from './ApproveDialog.vue'
import { channelName, pctText } from '../checkout'
import { addonErr, addonNo, batchSource, batchTitle, itemsByBatch } from '../addon'
import { presetList } from './dine/strings'
import type { Picked } from '../picked'
import { googleMapsLink, joined, mapsKey, placeName as streetAt, suggestPlaces, type Place } from '../maps'
import { addrParts, addrText, keepsName } from '../place'
import { AUTO_WAIT, hintPlace, ownAddresses } from '../addressSuggest'
import { googleWhen, notOurs } from '../placeList'
import { changedFields, noteWith, pointOf, type PasteResult } from '../paste'
import { deskPaste, deskPasteSaved, unicode, type Changed } from '../pasteAsk'
import { buildingIn, inStreet, keptUnit, splitUnit, unechoed, withBuilding, withoutBuilding, type UnitSpan } from '../unitSplit'
import UnitMark from './UnitMark.vue'
import { titled } from '../addresses'
import { farLimit, metres, pinTag, zoneAt, type PinSource } from '../manualAddress'
import { fmtDist, type LatLng } from '../geo'
import AddrText from './AddrText.vue'
import ZoneTag from './ZoneTag.vue'
import PhoneInput from './PhoneInput.vue'
import './manualStrings'
import '../officeStrings'
import './manual/strings'
import './dine/strings'
import NotePicker from './NotePicker.vue'
import LineChoiceGroup from './manual/LineChoiceGroup.vue'
import ItemRows from './ItemRows.vue'
import { pickedRows, savedRows, type ItemRow } from '../itemRows'
import { staffWords } from '../itemWords'
import ChangingAmount from './manual/ChangingAmount.vue'
import SummaryDiscountTip from './manual/SummaryDiscountTip.vue'
import { useLineReorder } from './manual/useLineReorder'
import { copyPicture, drawOrderPicture, pictureFile, stamp, totalLines, type PicLine, type PicRow } from './manual/orderImage'
import { itemNote, notePlaceholder, presets, rule, tagRule, tagsMissing, toggleTag } from '../notes'
import { memSections, memShown } from '../noteMemory'
import { forgetStaffNote, loadStaffMemory, staffMemory } from '../staffMemory'
import NoteMemoryChips from './NoteMemoryChips.vue'
import NoteMemoryManage from './NoteMemoryManage.vue'
import '../optionTemplates'
import { deliveryBrands, useBrandPick } from '../brands'
import { brandMemberNo } from '../brandNo'
import { keepGet, keepSet } from '../keep'
import BrandSeg from './brands/BrandSeg.vue'
import { balanceLine, creditPending, deskBalance, deskCreditCode, forgetBalances, type DeskBalance } from '../deskCredit'
import { creditErr } from '../credit'
import ShopLevel from '../level/ShopLevel.vue'

const PlaceDesk = defineAsyncComponent(() => import('./PlaceDesk.vue'))
const router = useRouter()
const route = useRoute()

// 点单 · 外卖下单: delivery and pickup. Dine-in has its own page
// (DineOrderView); this one is remembered for old "order for a customer" links.
// ?append=<order id> adds dishes to that order (docs/ADD_ON_ORDER_DESIGN.md §6.2).
const appendId = Number(route.query.append) || 0
try { localStorage.setItem('mo-mode', 'delivery') } catch { /* private window */ }
const bid = session.branchId!
const base = `/merchant/branches/${bid}`
const SOURCES = ['wechat', 'line', 'whatsapp', 'phone', 'other']
// The brand the order is placed under (docs/MULTI_BRAND_DESIGN.md §7): the
// member, the order number (HCD000223) and the order follow it.
const { pick: brandPick, brand } = useBrandPick('delivery', deliveryBrands)
const bq = () => `brand=${brandPick.value}`
// With more than one delivery brand the brand is named wherever the order is
// checked: on the bar at the top of the form, the summary and the button.
const brandName = computed(() => !appendId && deliveryBrands().length > 1 ? brand.value?.name ?? '' : '')

const store = ref<Storefront | null>(null)
const loadError = ref('')
const cur = computed(() => store.value?.branch.currency ?? currentRole()?.currency ?? 'PHP')
const m = (v: number) => money(v, cur.value)
const items = computed<Item[]>(() => (store.value?.categories ?? []).flatMap(c => c.items))
// The menu is the brand's (docs/MULTI_BRAND_DESIGN.md §5): its dishes, names
// and prices; dishes the brand does not sell leave the cart when it changes,
// and the page says which (dropped) until the cart changes again.
// Only the menu asked for last is used: a late answer for the brand picked
// before does not replace it (review 58fcf7d J9).
const storeTurn = latest()
const dropped = ref<{ brand: string; items: string } | null>(null)
async function loadStore(brandId: number) {
  const slug = currentRole()?.slug
  if (!slug) return
  const mine = storeTurn.next()
  try {
    const s = await get<Storefront>(`/stores/${slug}` + (brandId ? `?brand=${brandId}` : ''))
    if (!mine()) return
    store.value = s; loadError.value = ''
  } catch (e) { if (mine()) loadError.value = (e as Error).message; return }
  const sold = new Map(items.value.map(i => [i.id, i]))
  const gone = lines.value.filter(l => !sold.has(l.item.id)).map(l => mn(l.item))
  dropped.value = gone.length ? { brand: store.value.brand?.name || store.value.branch.name, items: [...new Set(gone)].join('、') } : null
  lines.value = lines.value.filter(l => sold.has(l.item.id)).map(l => ({ ...l, item: sold.get(l.item.id)! }))
}
onMounted(async () => {
  // adding to an order loads the order's brand's menu once the order is in (loadTarget)
  if (!appendId) await loadStore(brandPick.value)
  if (store.value && !store.value.branch.delivery_enabled && store.value.branch.pickup_enabled) service.value = 'pickup'
  try { payOpts.value = await get<PayOptions>(`${base}/pay-options`) } catch { /* only cash on delivery */ }
  // the areas with their outlines, for the map and the check card (staff only)
  if (!appendId) deskZones.value = await get<{ zones: Zone[] }>(`${base}/desk-zones`).then(r => r.zones).catch(() => [])
})
// Members belong to a brand (docs/MULTI_BRAND_DESIGN.md §8): the number of
// the brand left is not the same customer in this one, so it goes; what was
// typed about the customer stays.
watch(brandPick, v => {
  if (appendId) return
  void loadStore(v)
  if (!f.no) return
  Object.assign(f, { no: 0, status: '', expires: null })
  stats.value = null; memberLv.value = 0; pastedMember.value = 0
  if (memberMsg.value === 'found') memberMsg.value = ''
})

// ---------- adding to an order ----------
// The order's own dishes are shown locked above the ones being added; the
// customer, the address and the fees stay as they are on the order.
const target = ref<Order | null>(null)
const targetErr = ref('')
const roundPresets = ref<string[]>(presetList(null, 'round_tags'))
const roundTags = ref<string[]>([])
const aq = ref<AddonQuote | null>(null)
async function loadTarget() {
  try { target.value = await get<Order>(`/merchant/orders/${appendId}`) } catch { targetErr.value = t('ao.m.missing') }
  // dishes are added at the order's brand's names and prices
  if (target.value && (!store.value || (target.value.brand_id ?? 0) !== (store.value.brand?.id ?? 0))) void loadStore(target.value.brand_id ?? 0)
}
if (appendId) {
  void loadTarget()
  if (can('table.use')) void get<{ presets: DinePresets }>(`/merchant/branches/${session.branchId}/dine-desk`)
    .then(r => { roundPresets.value = presetList(r.presets, 'round_tags') }).catch(() => {})
}
function toggleRound(tag: string) {
  roundTags.value = roundTags.value.includes(tag) ? roundTags.value.filter(x => x !== tag) : [...roundTags.value, tag]
}
const targetState = computed(() => {
  const o = target.value
  if (!o) return ''
  const parts = [t('a.' + o.acceptance_status)]
  if (o.acceptance_status === 'accepted') parts.push(t('p.' + o.packing_status))
  if (o.delivery) parts.push(`${t('rider')} ${o.delivery.rider_name}`)
  return parts.join(' · ')
})

// ---------- the dishes ----------
// A template's purpose decides which editor it belongs to. Older item-local
// groups have no purpose, so their standard taste and add-on names stay inline.
interface Line { key: number; item: Item; qty: number; picks: Record<number, number>; note: string; tags: number[]; openChoiceGroup?: string }
let nextKey = 1
const lines = ref<Line[]>([])
const detailKey = ref(0)
function setOpenChoiceGroup(line: Line, group: string, open: boolean) {
  if (open) line.openChoiceGroup = group
  else if (line.openChoiceGroup === group) line.openChoiceGroup = undefined
}
const lineReorder = useLineReorder(moveLine)
const { liftedKey, dropHint } = lineReorder

function moveLine(key: number, target: number, after: boolean) {
  const from = lines.value.findIndex(l => l.key === key)
  const to = lines.value.findIndex(l => l.key === target)
  if (placing.value || from < 0 || to < 0 || from === to) return
  const reordered = [...lines.value]
  const [line] = reordered.splice(from, 1)
  reordered.splice(to - Number(from < to) + Number(after), 0, line)
  lines.value = reordered
}

async function moveLineBy(event: KeyboardEvent, key: number, step: -1 | 1) {
  const target = lines.value[lines.value.findIndex(l => l.key === key) + step]
  if (!target || liftedKey.value) return
  const product = event.currentTarget as HTMLElement
  moveLine(key, target.key, step > 0)
  await nextTick()
  product.focus({ preventScroll: true })
  product.scrollIntoView({ block: 'nearest' })
}

// Where the press starts, not where the click ends: pressing in the item note
// while the add-on list is open closes that list, the note moves up and the
// click would land on the rows around it.
function closeOutsideLineDetails(event: MouseEvent) {
  const target = event.target
  if (!detailKey.value || !(target instanceof Element) || target.closest('dialog')) return
  if (target.closest('.order-line')?.getAttribute('data-line-key') !== String(detailKey.value)) detailKey.value = 0
}

function highlightBlankRow(event: MouseEvent) {
  const grid = event.currentTarget as HTMLElement
  const rowHeight = Number.parseFloat(getComputedStyle(grid).getPropertyValue('--line-height'))
  const rowTop = Math.floor(event.offsetY / rowHeight) * rowHeight
  grid.style.setProperty('--blank-hover-top', `${rowTop}px`)
}

const isSingleChoice = (g: OptionGroup) => g.max_select === 1 && !g.qty
const addonTitle = /加料|加项|加配|加菜|加购|\b(?:toppings?|extras?|add[ -]?ons?)\b/i
const flavorTitle = /口味|辣度|辣味|甜度|糖度|冰量|冰度|温度|忌口|备注|\b(?:spice|spiciness|spicy|flavou?r|taste|sweetness|sugar|ice|temperature|notes?)\b/i
function isDialogSpec(g: OptionGroup) {
  if (g.template_purpose) return g.template_purpose === 'spec'
  const title = `${g.name} ${g.name_en}`
  return !g.qty && !addonTitle.test(title) && !flavorTitle.test(title) && (g.min_select > 0 || g.max_select === 1)
}
function searchesAddons(g: OptionGroup) {
  if (g.template_purpose) {
    return g.template_purpose === 'addon' ||
      (g.template_purpose === 'flavor' && (g.qty || g.options.some(o => o.code?.trim())))
  }
  const title = `${g.name} ${g.name_en}`
  return addonTitle.test(title) || (!isSingleChoice(g) && !flavorTitle.test(title))
}
const specGroups = (it: Item) => it.groups.filter(isDialogSpec)
const inlineGroups = (it: Item) => it.groups.filter(g => !isDialogSpec(g))
const specTags = (it: Item) => (it.notes ?? []).filter(g => g.template_purpose === 'spec' && g.tags.length)
const inlineTags = (it: Item) => (it.notes ?? []).filter(g => g.template_purpose !== 'spec' && g.tags.length)
const hasSpecs = (it: Item) => specGroups(it).length > 0 || specTags(it).length > 0
const optionsOf = (l: Line) => l.item.groups.flatMap(g => g.options.map(o => ({ g, o, n: l.picks[o.id] ?? 0 })))
const addonAmount = (o: Option, qty: number) => m(o.price_delta * qty)
// a line's choices as every page writes them (itemRows.ts): specs and tags,
// then the extras with their codes and prices, the item note last
const rowWords = () => staffWords(cur.value)
function lineOptionRows(l: Line): ItemRow[] {
  return pickedRows(l.item, l.picks, l.tags, l.note, rowWords(), { option: mn, code: true }).map(r => ({ ...r, animate: true }))
}
function savedOptionRows(it: OrderItem, menuItem?: Item): ItemRow[] {
  const codes = new Map((menuItem?.groups ?? []).flatMap(g => g.options).map(o => [o.id, o.code]))
  return savedRows(it, rowWords(), o => o.option_id ? codes.get(o.option_id) : undefined)
}
const menuItemsById = computed(() => new Map(items.value.map(item => [item.id, item])))
const savedBatches = computed(() => target.value ? itemsByBatch(target.value).map(batch => ({
  ...batch,
  items: batch.items.map(item => {
    const menuItem = menuItemsById.value.get(item.item_id)
    return { item, code: menuItem?.code, rows: savedOptionRows(item, menuItem) }
  }),
})) : [])
const unit = (l: Line) => l.item.price + optionsOf(l).reduce((s, x) => s + x.o.price_delta * x.n, 0)
// how many different options of the group are picked: the group's limit is on kinds, not portions
const groupCount = (l: Line, g: OptionGroup) => g.options.reduce((s, o) => s + (l.picks[o.id] ? 1 : 0), 0)
const missingChoices = computed(() => new Map(lines.value.map(l => [l.key,
  l.item.groups.find(g => groupCount(l, g) < g.min_select) ?? tagsMissing(l.item, l.tags)])))
const incompleteLine = computed(() => lines.value.find(l => missingChoices.value.get(l.key)))
const count = computed(() => lines.value.reduce((s, l) => s + l.qty, 0))
const subtotal = computed(() => lines.value.reduce((s, l) => s + unit(l) * l.qty, 0))

// 仍然卖 (docs/INVENTORY_DESIGN.md §7.3): something sold out by its stock is
// sold anyway on this order, by those who may set items sold out
const force = ref(false)
const mayForce = (x: { sold_out?: boolean; auto_out?: boolean }) => !!x.sold_out && !!x.auto_out && can('menu.soldout')
function forceOK(x: { name: string; name_en?: string; sold_out?: boolean; auto_out?: boolean }): boolean {
  if (!x.sold_out) return true
  if (!mayForce(x) || !confirm(t('kc.force.ask', { name: mn(x) }))) return false
  force.value = true
  return true
}
watch(() => lines.value.length, n => { if (!n) force.value = false })

function copyLine(l: Line) {
  const c: Line = { ...l, key: nextKey++, picks: { ...l.picks }, tags: [...l.tags], openChoiceGroup: undefined }
  lines.value.splice(lines.value.indexOf(l) + 1, 0, c)
}
// Free choices and the item note can both be edited in the line's details.
const noteMax = (it: Item) => itemNote(it)?.max_chars ?? 50
// 常用 (docs/NOTE_MEMORY_DESIGN.md §6.2): this staff member's own words, the
// same list as at the dine-in desk; the store's tags are chips of their own
const freeTagNames = (it: Item) => inlineTags(it).filter(g => g.free).flatMap(g => g.tags.flatMap(x => [x.name, mn(x)]))
const lineMine = (l: Line) => memShown(staffMemory.value, 'item', { itemId: l.item.id, skip: freeTagNames(l.item) })
const orderMine = computed(() => memShown(staffMemory.value, 'order', { skip: manualNotes.value.flatMap(g => g.tags.flatMap(x => [x.name, mn(x)])) }))
const innerMine = computed(() => memShown(staffMemory.value, 'inner'))
const memItem = ref<Item | null>(null)
const memOpen = ref(false)
const memList = computed(() => memSections(staffMemory.value, ['item', 'round', 'table', 'order', 'inner'], memItem.value?.id))
function openMem(it: Item | null) { memItem.value = it; memOpen.value = true }
onMounted(() => { void loadStaffMemory() })
function noteMatch(l: Line) {
  const q = l.note.trim().toLowerCase()
  if (!q) return null
  for (const g of inlineTags(l.item)) for (const x of g.tags) if (mn(x).toLowerCase().includes(q) || x.name.toLowerCase().includes(q)) return { g, x }
  return null
}
function noteEnter(l: Line, e: KeyboardEvent) {
  // the Enter that picks a word in an input method is not ours (review R11 F02-11)
  if (imeKey(e)) return
  e.preventDefault()
  const hit = noteMatch(l)
  if (hit) { if (!l.tags.includes(hit.x.id)) l.tags = toggleTag(l.tags, hit.g, hit.x.id); l.note = '' }
}
function removeLine(l: Line) {
  lines.value = lines.value.filter(x => x !== l)
  if (detailKey.value === l.key) detailKey.value = 0
}
const removeLineDialog = ref<HTMLDialogElement>()
const pendingRemoval = ref<Line | null>(null)
function askRemoveLine(line: Line) {
  const dialog = removeLineDialog.value
  if (!dialog || pendingRemoval.value) return
  pendingRemoval.value = line
  dialog.returnValue = ''
  dialog.showModal()
}
function finishRemoveLine() {
  const line = pendingRemoval.value
  pendingRemoval.value = null
  if (line && removeLineDialog.value?.returnValue === 'remove') removeLine(line)
}
function setQty(l: Line, d: number) { l.qty = Math.max(1, Math.min(999, l.qty + d)) }
function setAddon(l: Line, g: OptionGroup, o: Option, d: number) {
  const n = (l.picks[o.id] ?? 0) + d
  if (n > 20) return
  if (d > 0 && !l.picks[o.id] && (groupCount(l, g) >= g.max_select || !forceOK(o))) return
  if (n <= 0) delete l.picks[o.id]
  else l.picks[o.id] = n
}
function toggleLineOption(l: Line, g: OptionGroup, o: Option) {
  if (l.picks[o.id]) {
    if (!isSingleChoice(g) || !g.min_select) delete l.picks[o.id]
  } else if (!isSingleChoice(g)) {
    setAddon(l, g, o, 1)
  } else if (forceOK(o)) {
    for (const choice of g.options) delete l.picks[choice.id]
    l.picks[o.id] = 1
  }
}
function inlineOptionChoices(l: Line, g: OptionGroup) {
  const atLimit = !isSingleChoice(g) && groupCount(l, g) >= g.max_select
  return g.options.map(o => ({
    id: o.id, label: mn(o), code: o.code, searchText: `${o.code ?? ''} ${o.name} ${o.name_en} ${mn(o)}`,
    selected: !!l.picks[o.id], disabled: !l.picks[o.id] && (atLimit || (o.sold_out && !mayForce(o))),
    price: o.price_delta ? `${o.price_delta > 0 ? '+' : ''}${m(o.price_delta)}` : '',
    status: o.sold_out ? t(mayForce(o) ? 'kc.force.tag' : 'vo.sold_out') : '',
  }))
}
function chooseInlineOption(l: Line, g: OptionGroup, id: number, addFromSearch = false) {
  const option = g.options.find(o => o.id === id)
  if (!option) return
  if (addFromSearch && !isSingleChoice(g)) setAddon(l, g, option, 1)
  else if (!addFromSearch || !l.picks[id]) toggleLineOption(l, g, option)
}
function inlineTagChoices(l: Line, g: NoteGroup) {
  return g.tags.map(tag => ({ id: tag.id, label: mn(tag), searchText: `${tag.name} ${tag.name_en} ${mn(tag)}`, selected: l.tags.includes(tag.id) }))
}

// ---------- choosing a dish ----------
const pickQ = ref(''), pickAt = ref(0), pickOpen = ref(false)
const pickInput = ref<HTMLInputElement>()
const hits = computed(() => {
  const q = pickQ.value.trim().toLowerCase()
  if (!q) return []
  const code = items.value.filter(i => (i.code ?? '').toLowerCase().startsWith(q))
  // a dish the brand renamed is found by the store's name too (base_name)
  const name = items.value.filter(i => !code.includes(i) && [i.name, i.name_en, i.base_name ?? ''].some(s => s.toLowerCase().includes(q)))
  return [...code, ...name].slice(0, 8)
})
watch(pickQ, () => { pickAt.value = 0; pickOpen.value = true })
// On a phone the list of dishes opens under the box: bring the box to the top first.
function pickFocus(e: FocusEvent) {
  pickOpen.value = true
  if (window.matchMedia('(max-width: 1000px)').matches) (e.target as HTMLElement).closest('.pick')?.scrollIntoView({ block: 'start', behavior: 'smooth' })
}
// leaving the box closes the list a moment later, so a click on it still
// counts; back in the box by then (a quick click elsewhere), it stays open
function pickBlur() {
  later(() => { if (document.activeElement !== pickInput.value) pickOpen.value = false })
}
function pickKey(e: KeyboardEvent) {
  if (imeKey(e)) return
  if (e.key === 'ArrowDown') { pickAt.value = Math.min(pickAt.value + 1, hits.value.length - 1); e.preventDefault() }
  else if (e.key === 'ArrowUp') { pickAt.value = Math.max(pickAt.value - 1, 0); e.preventDefault() }
  else if (e.key === 'Enter') { e.preventDefault(); const it = hits.value[pickAt.value]; if (it) choose(it) }
  else if (e.key === 'Escape') pickOpen.value = false
}
function choose(it: Item) {
  if (!forceOK(it)) return
  pickQ.value = ''; pickOpen.value = false; dropped.value = null
  const needsChoices = it.groups.some(g => isSingleChoice(g) || g.min_select > 0 || isDialogSpec(g))
  const picks: Record<number, number> = needsChoices ? presets(it) : {}
  // Keep the quick default for free required choices such as spice level.
  // A paid choice without a configured default needs the staff member's selection.
  for (const g of it.groups) if (isSingleChoice(g) && g.min_select > 0 && !g.options.some(o => picks[o.id])) {
    const o = g.options.find(o => !o.sold_out && o.price_delta === 0)
    if (o) picks[o.id] = 1
  }
  const line: Line = { key: nextKey++, item: it, qty: 1, picks, note: '', tags: [] }
  if (hasSpecs(it)) { void openSpecs(line, true); return }
  insertLine(line)
  void nextTick(() => pickInput.value?.focus())
}

function insertLine(line: Line) {
  lines.value.push(line)
  detailKey.value = 0
}

const specDialog = ref<HTMLDialogElement | null>(null)
const specDraft = ref<{ line: Line; adding: boolean } | null>(null)
function missingSpecs(l: Line) {
  return specGroups(l.item).some(g => groupCount(l, g) < g.min_select) ||
    specTags(l.item).some(g => g.tags.filter(tag => l.tags.includes(tag.id)).length < (g.min_select ?? 0))
}
const specMissing = computed(() => !!specDraft.value && missingSpecs(specDraft.value.line))
async function openSpecs(line: Line, adding = false) {
  specDraft.value = { line: { ...line, picks: { ...line.picks }, tags: [...line.tags] }, adding }
  await nextTick()
  specDialog.value?.showModal()
}
function closeSpecs() {
  const adding = specDraft.value?.adding
  specDraft.value = null
  if (adding) void nextTick(() => pickInput.value?.focus())
}
function saveSpecs() {
  const draft = specDraft.value
  if (!draft || specMissing.value) return
  if (draft.adding) insertLine(draft.line)
  else {
    const line = lines.value.find(l => l.key === draft.line.key)
    if (line) { line.picks = draft.line.picks; line.tags = draft.line.tags }
  }
  specDialog.value?.close()
}

// ---------- the member ----------
const f = reactive({ no: 0, status: '' as '' | 'temp' | 'active', expires: null as string | null, phone: '', name: '', source: '',
  contact: '', line: '', unit: '', addrNote: '', lat: null as number | null, lng: null as number | null, note: '',
  // The place the address is, when it is one known by name: the leading part of the line, and Google's id of it
  // ("View" opens that place). The id goes with the pin once the address is retyped; the name stays while the
  // line still starts with it.
  placeName: '', placeId: '',
  // who put the pin where it is (docs/MANUAL_ADDRESS_DESIGN.md 14.1)
  pin: '' as PinSource })
const stats = ref<StoreMember['stats'] | null>(null)
// the level on the platform of the account with the member's number (docs/USER_LEVEL_DESIGN.md §10)
const memberLv = ref(0)
const memberInput = ref<HTMLInputElement | null>(null)
const memberQ = ref(''), memberHits = ref<StoreMember[]>([]), memberAt = ref(0), memberOpen = ref(false)
// brand_new: another brand was picked and has no member with the phone typed
const memberMsg = ref<'' | 'found' | 'not_found' | 'multiple' | 'brand_new'>('')
const creatingMember = ref(false)
const pad = (n: number) => String(n).padStart(6, '0')
let memberTimer = 0, memberTurn = 0, memberFocused = false
let memberSearch: { query: string; brand: string; results: Promise<StoreMember[]> } | null = null
let memberLookup: { query: string; brand: string; no?: number } | null = null

function searchMemberHits(query: string, brand: string) {
  if (memberSearch?.query === query && memberSearch.brand === brand) return memberSearch.results
  const results = get<{ members: StoreMember[] }>(`${base}/members?q=${encodeURIComponent(query)}&${brand}`).then(r => r.members)
  const search = { query, brand, results }
  memberSearch = search
  void results.catch(() => { if (memberSearch === search) memberSearch = null })
  return results
}

// the number put in the box by the page itself is not a search
function showNo(n: number) {
  memberLookup = null
  memberSearch = null
  memberOpen.value = false
  memberHits.value = []
  memberMsg.value = ''
  memberQ.value = pad(n)
}
watch(memberQ, q => {
  clearTimeout(memberTimer)
  const query = q.trim()
  const brand = bq()
  if (memberLookup?.query !== query) memberLookup = null
  if (memberSearch?.query !== query) memberSearch = null
  memberAt.value = 0; memberHits.value = []; memberOpen.value = false
  if (f.no || creatingMember.value) return
  memberMsg.value = ''
  // a number with a brand's code is looked up on Enter or on leaving the box
  if (!query || !memberFocused || coded(query)) return
  memberTimer = window.setTimeout(async () => {
    const search = searchMemberHits(query, brand)
    const hits = await search.catch(() => [])
    if (memberSearch?.results === search && memberFocused && memberQ.value === q && bq() === brand && !memberLookup && !f.no && !creatingMember.value) {
      memberHits.value = hits
      memberOpen.value = true
    }
  }, 200)
})
function memberFocus() {
  memberFocused = true
  memberOpen.value = !f.no && !!memberHits.value.length
}
// A lookup that finds no member leaves the draft available for another query.
function memberBlur() {
  memberFocused = false
  memberOpen.value = false
  if (!memberMsg.value) void findMember(undefined, true)
}
function memberKey(e: KeyboardEvent) {
  if (imeKey(e) || f.no || creatingMember.value) return
  if ((e.key === 'ArrowDown' || e.key === 'ArrowUp') && !memberHits.value.length) return
  if (e.key === 'ArrowDown') { memberAt.value = Math.min(memberAt.value + 1, memberHits.value.length - 1); e.preventDefault() }
  else if (e.key === 'ArrowUp') { memberAt.value = Math.max(memberAt.value - 1, 0); e.preventDefault() }
  else if (e.key === 'Enter') { e.preventDefault(); void findMember(memberOpen.value ? memberHits.value[memberAt.value]?.no : undefined) }
  else if (e.key === 'Escape') memberOpen.value = false
}
// fill shows member x. The delivery fee the staff set by hand goes with the
// customer it was agreed with: another member starts from the worked-out fee,
// the same member saved (same) keeps it (review 5b80f72 F02-11: "save the
// member" dropped a fee of 15 back to the zone's 49 without a word).
function fill(x: StoreMember, same = false) {
  resetUnit()
  Object.assign(f, { no: x.no, status: x.status, expires: x.expires_at, name: x.name, source: x.source, contact: x.contact,
    line: x.address_line, unit: x.address_unit, addrNote: x.address_note, lat: x.lat, lng: x.lng, note: x.note, placeName: x.place_name ?? '', placeId: x.place_id ?? '',
    pin: x.lat != null ? (x.pin_source || 'mine') as PinSource : '',
    phone: x.phone })
  savedLine()
  rememberAddressPin()
  wrongAddr.value = false
  stats.value = x.stats ?? null; memberLv.value = x.lv ?? 0
  showNo(x.no)
  if (f.line && !same) feeOverride.value = null
}
// A number as on the customer's order, HCD000002: that brand's member, the
// page going over to the brand (deliveryBrands are the ones this person may use).
const coded = (q: string) => appendId ? null : brandMemberNo(q, deliveryBrands())
// With several brands the member box says whose members it finds.
const notFoundText = computed(() => brandName.value ? t('vo.not_found_brand', { brand: brandName.value }) : t('vo.not_found'))
const memberHint = computed(() => {
  if (memberMsg.value === 'not_found') return notFoundText.value
  if (memberMsg.value === 'brand_new') return t('vo.brand_new_member', { brand: brandName.value })
  const other = brandName.value ? deliveryBrands().find(b => b.id !== brandPick.value && /[A-Za-z]/.test(b.code)) : null
  return other ? t('vo.member_hint_brand', { eg: other.code + '000001' }) : t('vo.member_hint')
})
async function findMember(selectedNo?: number, quiet = false) {
  // a member already shown is locked: the × starts over (next)
  if (f.no || creatingMember.value) return
  const hit = selectedNo == null ? coded(memberQ.value) : null
  if (hit) {
    if (hit.brand !== brandPick.value) brandPick.value = hit.brand
    selectedNo = hit.no
  }
  const query = memberQ.value.trim(), brand = bq()
  if (!query) return
  if (memberLookup?.query === query && memberLookup.brand === brand && (selectedNo == null || memberLookup.no === selectedNo)) return
  const lookup = { query, brand, no: selectedNo }
  memberLookup = lookup
  const isCurrent = () => memberLookup === lookup && memberQ.value.trim() === query && bq() === brand
  clearTimeout(memberTimer)
  memberOpen.value = false
  try {
    let no = selectedNo
    // Enter on 1 to 8 digits asks for that member number; leaving the box
    // reads them as the hint says, a number, a phone or a name: a member's
    // number only as it is written (002046), otherwise the members whose
    // phone or name has them (review 4985cb9 E-1: a phone's last digits,
    // 2046, filled the form with member 002046)
    const digits = /^\d{1,8}$/.test(query)
    if (no == null && digits && !quiet) no = Number(query)
    if (no == null) {
      let hits = await searchMemberHits(query, brand)
      if (!isCurrent()) return
      if (digits) {
        const own = hits.find(h => pad(h.no) === query)
        hits = own ? [own] : hits.filter(h => (query.length >= 3 && h.phone.replace(/\D/g, '').includes(query)) || h.name.includes(query))
      }
      memberHits.value = hits
      memberAt.value = 0
      if (hits.length > 1) {
        memberOpen.value = memberFocused
        memberMsg.value = 'multiple'
        return
      }
      no = hits[0]?.no
    }
    if (no) {
      lookup.no = no
      const member = await get<StoreMember>(`${base}/members/${no}?${brand}`)
      if (!isCurrent()) return
      fill(member)
    } else memberMsg.value = 'not_found'
  } catch (e) {
    if (!isCurrent()) return
    if (e instanceof ApiError && e.status === 404) memberMsg.value = 'not_found'
    else error.value = errText(e)
  } finally {
    if (memberLookup === lookup) memberLookup = null
  }
}
// Staff picked another brand: the member box starts over (the watch on
// brandPick has let the old number go) and the phone typed is looked up among
// this brand's members. One with exactly this phone gives the number, the
// typed details staying; their saved address fills an empty one. None: the
// order makes a new member of this brand, and the page says so.
async function brandClicked() {
  memberLookup = null; memberSearch = null; clearTimeout(memberTimer)
  memberHits.value = []; memberOpen.value = false; memberMsg.value = ''
  memberQ.value = ''
  await nextTick()
  const ph = phoneE164.value, brand = bq()
  if (!ph || f.no) return
  const same = (await searchMemberHits(ph, brand).catch(() => [] as StoreMember[])).filter(h => h.phone === ph)
  const current = () => bq() === brand && phoneE164.value === ph && !f.no && !memberQ.value.trim()
  if (!current()) return
  if (same.length !== 1) { memberMsg.value = 'brand_new'; return }
  let x: StoreMember
  try { x = await get<StoreMember>(`${base}/members/${same[0].no}?${brand}`) } catch { return }
  if (!current()) return
  if (!f.line.trim() && f.lat == null) {
    const typed = { name: f.name, source: f.source, contact: f.contact, note: f.note }
    fill(x)
    for (const [k, v] of Object.entries(typed)) if (v.trim()) f[k as keyof typeof typed] = v
  } else {
    Object.assign(f, { no: x.no, status: x.status, expires: x.expires_at })
    stats.value = x.stats ?? null; memberLv.value = x.lv ?? 0
    showNo(x.no)
  }
  memberMsg.value = 'found'
}
async function newMember() {
  if (f.no || creatingMember.value) return
  const turn = memberTurn, brand = bq()
  clearTimeout(memberTimer)
  memberLookup = null
  memberOpen.value = false
  creatingMember.value = true
  error.value = ''
  try {
    const x = await post<StoreMember>(`${base}/members?${brand}`)
    if (turn !== memberTurn || brand !== bq()) return
    // a new number for the customer being typed in: keep what is already filled
    Object.assign(f, { no: x.no, status: x.status, expires: x.expires_at })
    stats.value = null; memberLv.value = 0; memberMsg.value = ''
    showNo(x.no)
  } catch (e) { if (turn === memberTurn && brand === bq()) error.value = errText(e) }
  finally { creatingMember.value = false }
}
function clearMember(resetCart = !!f.no) {
  memberTurn++
  if (resetCart) {
    lines.value = []
    dropped.value = null
    detailKey.value = 0
    feeOverride.value = null
    zoneId.value = null
  }
  memberLookup = null
  memberSearch = null
  clearTimeout(memberTimer)
  clearTimeout(hintTimer); clearTimeout(autoTimer)
  hintSeq++; addrTurn++; pasteSeq++
  hints.value = []; hintsFor.value = ''; hintsOpen.value = false
  gq.list = []; gq.asked = ''; gq.weak = false; gq.loading = false
  pasting.value = false
  deskPasted = null
  resetUnit()
  Object.assign(f, { no: 0, status: '', expires: null, phone: '', name: '', source: '', contact: '', line: '', unit: '', addrNote: '', lat: null, lng: null, note: '', placeName: '', placeId: '', pin: '' })
  rememberAddressPin()
  saved.value = false
  stats.value = null; memberLv.value = 0; memberQ.value = ''; memberMsg.value = ''
  wrongAddr.value = false; chatLoc.value = null; pastedMember.value = 0
}
const now = ref(Date.now())
const clock = window.setInterval(() => (now.value = Date.now()), 20000)
onBeforeUnmount(() => { memberLookup = null; clearTimeout(memberTimer); clearInterval(clock); clearTimeout(hintTimer); clearTimeout(autoTimer); clearTimeout(chatTimer) })
const minutesLeft = computed(() => f.expires ? Math.max(0, Math.ceil((new Date(f.expires).getTime() - now.value) / 60000)) : 0)

// the number box gives the number whole (+639171234567), checked as the server does (PhoneInput)
const phoneBox = ref<InstanceType<typeof PhoneInput> | null>(null)
const phoneE164 = computed(() => f.phone.trim())
const memberBody = () => ({ no: f.no, phone: phoneE164.value, name: f.name, source: f.source, contact: f.contact,
  // the address without the unit typed in it: the unit is in its own box (docs/ADDRESS_UNIT_DESIGN.md §5)
  address_line: service.value === 'delivery' || f.line ? lineFree.value : '', address_unit: f.unit.trim(), address_note: f.addrNote,
  place_name: f.placeName, place_id: f.placeId,
  lat: f.lat, lng: f.lng, note: f.note, pin_source: f.lat != null ? f.pin : '' })
const saved = ref(false)
async function saveMember() {
  const turn = memberTurn
  error.value = ''
  if (phoneBox.value && !phoneBox.value.check()) return
  try {
    const x = await put<StoreMember>(`${base}/members/${f.no}?${bq()}`, memberBody())
    if (turn !== memberTurn) return
    fill(x, true)
    saved.value = true; setTimeout(() => (saved.value = false), 2500)
  } catch (e) { if (turn === memberTurn) error.value = errText(e) }
}

// ---------- the address ----------
const service = ref<'delivery' | 'pickup'>('delivery')
const zoneId = ref<number | null>(null)
const listMode = computed(() => store.value?.branch.zone_mode === 'list')
const feeOverride = ref<number | null>(null)
const feeDialog = ref<HTMLDialogElement>()
const feeDraft = ref('')
const feeInvalid = ref(false)
const picking = ref(false)
const hintsOpen = ref(false), hints = ref<AddressHint[]>([])
let hintTimer = 0, hintSeq = 0, autoTimer = 0
// The address box offers, in order: this number's own addresses, the
// platform's address book (this store's region), the store's past deliveries,
// and below them Google's suggestions, which come by themselves: nothing says
// "more" or "loading" (brian 2027-01-02, docs/ADDRESS_BOOK_DESIGN.md section 12).
// Every Google lookup is paid for, so with enough of our own listed Google is
// asked only when staff reach the end of them (googleWhen).
const mapKey = ref('')
onMounted(() => { void mapsKey().then(k => (mapKey.value = k)) })
// weak: Places could not be asked, so the list is the geocoder's (streets, not named places)
const gq = reactive({ list: [] as Place[], loading: false, asked: '', weak: false })
// first: where Google's begin, below the line that says whose they are
type Row = { k: 'hint'; h: AddressHint; head?: string } | { k: 'google'; p: Place; first: boolean }
const HEADS: Record<string, string> = { mine: 'vo.hints_mine', book: 'vo.hints_book', store: 'vo.hints_store' }
const rows = computed<Row[]>(() => {
  const out: Row[] = []
  for (const kind of ['mine', 'book', 'store']) {
    hints.value.filter(h => (h.kind ?? (h.mine ? 'mine' : 'store')) === kind)
      .forEach((h, i) => out.push({ k: 'hint', h, head: i === 0 ? t(HEADS[kind]) : undefined }))
  }
  notOurs(hints.value.map(hintPlace), gq.list).forEach((p, i) => out.push({ k: 'google', p, first: i === 0 }))
  return out
})
const hintAt = ref(-1)
// ---------- the unit typed in the address (docs/ADDRESS_UNIT_DESIGN.md §5) ----------
// "4001 trump tower makati": 4001 is marked where it was typed and put in the unit
// box too; the address is looked up, and kept, without it.
const unitSkip = ref<string[]>([]) // units staff said are not (a click on the mark, or taken out of the unit box)
const unitKeep = ref('') // a unit put in front of a place chosen for it (Q10)
const unitAuto = ref('') // the part of the unit box filled from the address
const addrBox = ref<HTMLTextAreaElement>()
const unitPlaces = computed(() => { const b = store.value?.branch; return b ? [b.city, b.province, b.district] : [] })
const unitOpts = computed(() => ({ places: unitPlaces.value, skip: unitSkip.value, keep: unitKeep.value, country: store.value?.branch.country_code }))
// the unit the rules find: what is filled into the unit box
const ruleSpan = computed(() => service.value === 'delivery' ? splitUnit(f.line, unitOpts.value) : null)
// what staff wrote in the unit box themselves (not filled from the address)
const unitOwn = computed(() => unitAuto.value && hasUnit(f.unit, unitAuto.value) ? spaced(f.unit).replace(spaced(unitAuto.value), ' ').trim() : f.unit.trim())
// the unit marked in the address: the rules' one, or what staff wrote in the unit box
// where the address has it word for word, when the rules missed it (§17)
const uspan = computed(() => service.value === 'delivery' ? splitUnit(f.line, { ...unitOpts.value, typed: unitOwn.value }) : null)
// the address without the unit: what is looked up, shown beside the order and kept
const lineFree = computed(() => uspan.value ? uspan.value.address : f.line)
// the building of a compound in the address ("5棟"): part of the address, kept with a place chosen for it (§20)
const building = computed(() => service.value === 'delivery' ? (uspan.value?.building ?? buildingIn(f.line))?.s ?? '' : '')
const unitGot = computed(() => !!unitAuto.value && hasUnit(f.unit, unitAuto.value))
const spaced = (s: string) => ' ' + s.toLowerCase().replace(/\s+/g, ' ').trim() + ' '
const hasUnit = (box: string, u: string) => spaced(box).includes(spaced(u))
// the unit box with `was` (a whole word, any case or spacing) changed for `now`; the rest as written
const swapUnit = (box: string, was: string, now: string) => {
  const w = was.trim().split(/\s+/).map(x => x.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('\\s+')
  return box.replace(new RegExp(`(^|\\s)${w}(?=\\s|$)`, 'i'), (_, a: string) => a + now).replace(/\s+/g, ' ').trim()
}
let ownUnit = false
function setAddressUnit(unit: string) {
  const next = unit.slice(0, 100)
  if (next === f.unit) return
  ownUnit = true
  f.unit = next
}
// the unit box follows the address: what was filled from it changes with it (Q3: after what staff wrote).
// While the location is the same, keep what staff wrote in the unit box.
watch(() => ruleSpan.value?.unit ?? '', u => {
  const was = unitAuto.value
  let box = f.unit
  if (was && hasUnit(box, was)) box = swapUnit(box, was, u)
  else if (u && !hasUnit(box, u)) box = [box.trim(), u].filter(Boolean).join(' ')
  unitAuto.value = u
  setAddressUnit(box)
})
// staff took it out of the unit box: it is not a unit (Q8)
watch(() => f.unit, v => {
  if (ownUnit) { ownUnit = false; return }
  if (unitAuto.value && !hasUnit(v, unitAuto.value)) notUnit(ruleSpan.value)
})
// not a unit: the mark clicked (all of it, also what staff wrote, which stays in the
// unit box), or the rules' unit taken out of the unit box (that alone)
function notUnit(span = uspan.value) {
  const said = [span?.unit || unitAuto.value, ...(span?.parts ?? [])].filter(Boolean).map(x => x.toLowerCase())
  if (said.length) unitSkip.value = [...unitSkip.value, ...said]
  unitKeep.value = ''
}
// Staff wrote, in the unit box, another unit the address has ("4001" written, "ave 1563"
// found): theirs is the unit, the rules' one goes back into the address and out of the
// unit box. Once they are done writing, not at each key.
function unitDone() {
  for (let i = 0; i < 5; i++) {
    const r = ruleSpan.value, u = uspan.value
    if (!r || !u || (r.from < u.to && u.from < r.to)) return
    notUnit(r)
  }
}
// A saved address (a member's, or one from the address book) was kept without its unit:
// what the rules find in it was left there on purpose ("4005" said not to be one), and stays.
function savedLine() {
  for (let i = 0; i < 5; i++) {
    const r = ruleSpan.value
    if (!r) return
    notUnit(r)
  }
}
function resetUnit() { unitSkip.value = []; unitKeep.value = ''; unitAuto.value = ''; ownUnit = false }
// A place chosen for an address typed with its unit: the unit stays, in front,
// unless it was the place's own house number ("6750 Ayala Avenue"); so does what
// was typed after a Chinese house number that the place does not say (§14).
function withUnit(kept: string, line: string): string {
  if (!kept) return line
  unitKeep.value = kept
  return `${kept} ${line}`.slice(0, 300)
}
// chosenLine: the address box as the last place chosen left it. Only words staff
// typed are kept after a house number; not what an earlier place said (§14).
let chosenLine = ''
const keptFor = (typed: string, span: UnitSpan | null, line: string) =>
  typed === chosenLine ? (span && !inStreet(span.unit, line) ? span.unit : '') : keptUnit(typed, span, line)
// addrTurn counts what changed the address: a Google place or a street name
// that comes back after staff typed or chose another is dropped (review
// 5b80f72 F02-24)
let addrTurn = 0

// Keep the last confirmed pin through partial edits. It is usable when the
// address after unit recognition still describes the confirmed location.
const addressKey = (line: string) => line.normalize('NFKC').trim().replace(/\s+/g, ' ').toLowerCase()
let addressPin: { line: string; point: { lat: number; lng: number; placeId: string; placeName: string; pin: PinSource } } | null = null
function rememberAddressPin() {
  addressPin = f.lat != null && f.lng != null ? {
    line: addressKey(lineFree.value),
    point: { lat: f.lat, lng: f.lng, placeId: f.placeId, placeName: f.placeName, pin: f.pin },
  } : null
}
function matchAddressPin() {
  if (addressPin?.line === addressKey(lineFree.value)) {
    Object.assign(f, addressPin.point)
    return
  }
  f.lat = f.lng = null; f.placeId = ''; f.pin = ''
  if (!keepsName(lineFree.value, f.placeName)) f.placeName = ''
}
watch(lineFree, () => {
  // Unit corrections can change the physical address without editing its box.
  if (addressPin && service.value === 'delivery') matchAddressPin()
})
// A pasted new address brings its own unit: the unit box takes the one found in it.
function useRecognizedUnit() {
  unitAuto.value = ruleSpan.value?.unit ?? ''
  setAddressUnit(unitAuto.value)
}
// Typing in the address box never touches what staff wrote in the unit box
// themselves (docs/ADDRESS_UNIT_DESIGN.md Q3): only the part filled from the
// address follows it, through the watcher on ruleSpan above.
function lineInput() {
  addrTurn++
  // a typed address is no longer where the pin is, unless typed back to the confirmed one
  matchAddressPin()
  pastedMember.value = 0
  // Google's places of the last words go at once (review 5b80f72 F02-23)
  gq.list = []; gq.asked = ''; gq.weak = false; gq.loading = false; hintAt.value = -1
  clearTimeout(hintTimer); clearTimeout(autoTimer)
  hintTimer = window.setTimeout(loadHints, 250)
}
async function loadHints() {
  const n = ++hintSeq, asked = f.line
  const addresses = await ownAddresses({ q: lineFree.value, desk: bid, brand: brandPick.value, phone: phoneE164.value })
  if (n !== hintSeq) return
  hints.value = addresses; hintsFor.value = asked
  // only while the address is still being typed in
  hintsOpen.value = document.activeElement?.getAttribute('data-testid') === 'mo-address'
  clearTimeout(autoTimer)
  if (!hintsOpen.value) return
  await nextTick()
  if (n !== hintSeq) return
  const when = askWhen()
  // a list short enough to be seen whole is at its end already
  if (when === 'soon' || (when === 'end' && atEnd())) {
    autoTimer = window.setTimeout(() => { if (n === hintSeq && hintsOpen.value) void loadGoogle() }, AUTO_WAIT)
  }
}
// An address with its pin needs no Google; words our own list has not answered yet wait for it.
const askWhen = () => mapKey.value && f.lat == null && hintsFor.value === f.line ? googleWhen(hints.value.length, f.line) : 'no'
const dropBox = ref<HTMLElement>()
// the last address listed is in view (not the note below it)
function atEnd() {
  const d = dropBox.value, last = d ? [...d.querySelectorAll<HTMLElement>('.it')].pop() : undefined
  return !!d && !!last && last.offsetTop + last.offsetHeight <= d.scrollTop + d.clientHeight + 4
}
function dropScroll() { if (askWhen() === 'end' && atEnd()) void loadGoogle() }
// Ask Google once for what is typed now, all of it as typed, the unit too
// (brian 2026-12-22: "6789 tower" is a building's name, "tower" alone finds nothing).
// Our own addresses are still looked up without the unit, as they are kept.
async function loadGoogle() {
  const q = f.line.trim(), free = lineFree.value.trim()
  if (!mapKey.value || !q || gq.asked === q) return
  gq.asked = q; gq.loading = true
  const b = store.value?.branch
  const near = b?.lat != null && b?.lng != null ? [b.lat, b.lng] as [number, number] : undefined
  const ask = (x: string) => suggestPlaces(mapKey.value, x, { country: b?.country_code || undefined, near }).catch(() => ({ places: [] as Place[], weak: false }))
  let r = await ask(q)
  // Only when Google finds nothing for all of it: Google seldom knows the buildings of a
  // compound, the compound without it (§20, Q8); then the address without the unit
  const tried = new Set([q])
  for (const again of [withoutBuilding(q), free]) {
    if (r.places.length || gq.asked !== q) break
    if (again && !tried.has(again)) { tried.add(again); r = await ask(again) }
  }
  if (gq.asked !== q) return
  gq.list = r.places; gq.weak = r.weak; gq.loading = false
}
function useHint(h: AddressHint) {
  addrTurn++
  // the building typed stays: an address without it is its compound, whose pin is not the building's (§20)
  const line = withBuilding(h.line, building.value), compound = line !== h.line
  const sameAddress = addressKey(line) === addressKey(lineFree.value)
  // Another place than the confirmed one: the unit box was that place's and
  // starts again. While the address is still being typed (no pin yet), what
  // staff wrote in the unit box stays theirs (docs/ADDRESS_UNIT_DESIGN.md Q3).
  const moved = !sameAddress && f.lat != null
  const kept = moved ? '' : keptFor(f.line, uspan.value, line)
  const unit = kept ? f.unit : h.unit || (moved ? '' : f.unit)
  if (moved) resetUnit()
  setAddressUnit(unit)
  Object.assign(f, { line: withUnit(kept, line), addrNote: h.note || f.addrNote, lat: h.lat, lng: h.lng,
    placeName: h.place_name ?? '', placeId: h.place_id ?? '',
    pin: h.lat != null ? (compound ? 'compound' : (h.pin || h.kind || 'store')) as PinSource : '' })
  if (!kept) savedLine()
  rememberAddressPin()
  chosenLine = f.line
  hintsOpen.value = false
  if (deskPasted) deskPasted.hinted = true
}
async function useGoogle(p: Place) {
  const mine = ++addrTurn
  hintsOpen.value = false
  const typed = f.line, span = uspan.value, bld = building.value
  const previousPin = addressPin
  // The place's name first, then its full street address (house number,
  // street, district), which only comes once it is chosen. What the list
  // showed beside the name is just enough to tell two places apart.
  const full = p.at ? null : await p.open?.() ?? null
  if (mine !== addrTurn || f.line !== typed || addressPin !== previousPin) return
  const at = p.at ?? full?.at ?? null
  // asked for all that was typed: a name that says it back is the place without the unit (§22)
  const label = unechoed(p.label, typed, span)
  const place = joined(label, full?.address || p.detail || '').slice(0, 300)
  // the building typed stays with the place; the place's pin is then its compound's (§20)
  const line = withBuilding(place, bld).slice(0, 300)
  const sameAddress = addressKey(line) === addressKey(lineFree.value)
  // as in useHint: only a move away from a confirmed place empties the unit box
  const moved = !sameAddress && f.lat != null
  const kept = moved ? '' : keptFor(typed, span, line)
  if (moved) {
    resetUnit()
    setAddressUnit('')
  }
  f.lat = at ? at[0] : null; f.lng = at ? at[1] : null
  f.placeId = at ? full?.id || p.id || '' : ''
  f.pin = at ? (line !== place ? 'compound' : 'google') : ''
  // a suggestion with a second line is a place by name; a bare street address is not
  f.placeName = (full?.address || p.detail) && keepsName(line, label) ? label : ''
  f.line = chosenLine = withUnit(kept, line)
  rememberAddressPin()
  gq.list = []; gq.asked = ''; gq.weak = false; gq.loading = false
}
function pickRow(r: Row) {
  if (r.k === 'hint') useHint(r.h)
  else void useGoogle(r.p)
}
// keyed: when the keyboard last moved the highlight. The list may scroll with
// it under a mouse at rest, which does not choose then.
let keyed = 0
function hover(i: number) { if (performance.now() - keyed > 200) hintAt.value = i }
function addrKey(e: KeyboardEvent) {
  if (!hintsOpen.value || !rows.value.length) return
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault()
    const n = rows.value.length
    // at the end while Google is being asked: its places come next, not the first again
    if (e.key === 'ArrowDown' && gq.loading && hintAt.value === n - 1) return
    keyed = performance.now()
    hintAt.value = e.key === 'ArrowDown' ? (hintAt.value + 1) % n : (hintAt.value - 1 + n) % n
    void nextTick(() => dropBox.value?.querySelector('.it.on')?.scrollIntoView({ block: 'nearest' }))
  } else if (e.key === 'Enter' && hintAt.value >= 0 && !imeKey(e)) {
    e.preventDefault()
    const r = rows.value[hintAt.value]
    if (r) pickRow(r)
  } else if (e.key === 'Escape') hintsOpen.value = false
}
// A place known by name is nearly always a building or a compound: the rider
// needs the tower, floor and unit. Staff are reminded, never stopped: some
// customers do meet the rider in the lobby.
const askUnit = computed(() => service.value === 'delivery' && !!f.placeName && !f.unit.trim())
const hintParts = (h: AddressHint) => addrParts({ address_line: h.line, place_name: h.place_name })
const viewLink = (lat: number | null, lng: number | null, placeId = '') => lat != null && lng != null ? googleMapsLink(lat, lng, placeId) : ''
const later = (fn: () => void) => setTimeout(fn, 150)
const closeHints = () => later(() => (hintsOpen.value = false))
function picked(p: Picked) {
  // the map opened on the pin and was confirmed as it was: it is still whoever's it was
  const same = f.lat != null && f.lng != null && !!f.pin && metres([f.lat, f.lng], [p.lat, p.lng]) < 3
  if (!same) {
    f.lat = p.lat; f.lng = p.lng; f.placeId = ''
    // staff put it there; a place Google named is still Google's guess
    f.pin = p.place_id ? 'google' : 'staff'
  }
  if (!f.line.trim()) {
    f.line = joined(p.name, p.address)
    f.placeName = p.address && keepsName(f.line, p.name) ? p.name : ''
  }
  rememberAddressPin()
  picking.value = false
}

// ---------- an address nobody here knows (docs/MANUAL_ADDRESS_DESIGN.md) ----------
const deskZones = ref<Zone[]>([])
const shopAt = computed<LatLng | null>(() => store.value?.branch.lat != null && store.value.branch.lng != null ? [store.value.branch.lat, store.value.branch.lng] : null)
// hintsFor: the words the list was last asked for; wrongAddr: staff said none of it is right
const hintsFor = ref(''), wrongAddr = ref(false)
// §4: four letters typed, and nothing of ours knows them; or staff said so
const newAddr = computed(() => service.value === 'delivery' && !appendId && !listMode.value && f.lat == null && (wrongAddr.value || !!chatLoc.value ||
  ([...f.line.trim()].length >= 4 && hintsFor.value === f.line && !hints.value.length)))
// The map opens where the pin is, else where this number had it last, else at the store.
const mapStart = computed(() => {
  if (f.lat != null && f.lng != null) return { lat: f.lat, lng: f.lng }
  const h = hints.value.find(x => x.kind === 'mine' && x.lat != null && x.lng != null)
  return h ? { lat: h.lat!, lng: h.lng! } : null
})
function notThese() { hintsOpen.value = false; wrongAddr.value = true }
function openMap() { hintsOpen.value = false; picking.value = true }

// The location the customer sent the store in its chat today (§6, Q6).
interface ChatLoc { lat: number; lng: number; acc?: number; name?: string; addr?: string; note?: string; at: string }
const chatLoc = ref<ChatLoc | null>(null)
// The number is a customer's account: the order goes into that account's
// "My orders", so the staff check they typed it right (brian 2026-12-16).
const phoneAccount = ref(false)
let chatTimer = 0
watch(phoneE164, ph => {
  clearTimeout(chatTimer)
  chatLoc.value = null
  phoneAccount.value = false
  if (appendId || ph.replace(/\D/g, '').length < 7) return
  chatTimer = window.setTimeout(async () => {
    const q = encodeURIComponent(ph)
    const [r, acct] = await Promise.all([
      get<{ location: ChatLoc | null }>(`${base}/chat-location?phone=${q}`).catch(() => ({ location: null })),
      get<{ account: boolean }>(`${base}/phone-account?phone=${q}`).catch(() => ({ account: false }))])
    if (phoneE164.value === ph) { chatLoc.value = r.location; phoneAccount.value = acct.account }
  }, 400)
})
const chatAgo = computed(() => chatLoc.value ? Math.max(1, Math.round((now.value - new Date(chatLoc.value.at).getTime()) / 60000)) : 0)
function useChat() {
  const l = chatLoc.value
  if (!l) return
  void pinTo([l.lat, l.lng], 'chat', l.name || l.addr || '')
  if (!f.addrNote && l.note) f.addrNote = l.note
  chatLoc.value = null
}

// pinTo puts the pin where the customer said: the words typed stay; with
// none, the place's name, else the street there (asked of Google once).
async function pinTo(at: LatLng, pin: PinSource, name = '') {
  const mine = ++addrTurn
  // a list still on its way would open again over the check card
  clearTimeout(hintTimer); clearTimeout(autoTimer); hintSeq++
  hintsOpen.value = false; wrongAddr.value = false; picking.value = false
  f.lat = at[0]; f.lng = at[1]; f.placeId = ''; f.pin = pin
  rememberAddressPin()
  if (!f.line.trim()) {
    if (name) { f.line = name.slice(0, 300); f.placeName = keepsName(f.line, name) ? name : '' }
    else {
      const k = mapKey.value
      const placed = addressPin
      const street = k ? await streetAt(k, at).catch(() => '') : ''
      // staff typed or chose another address meanwhile: theirs stays
      if (mine !== addrTurn || addressPin !== placed || f.line.trim() || f.lat == null || f.lng == null) return
      f.line = street || `${at[0].toFixed(5)}, ${at[1].toFixed(5)}`
    }
    rememberAddressPin()
  }
}

// "改用送达点": the place where the rider handed the last order over (§11.2)
function useDrop(h: AddressHint) {
  useHint(h)
  Object.assign(f, { lat: h.drop_lat ?? f.lat, lng: h.drop_lng ?? f.lng, placeId: '', pin: 'rider' })
  rememberAddressPin()
}

// §6: what staff paste into the address box is read by the server, the same
// reading as a customer's (docs/ADDRESS_PASTE_DESIGN.md §7): a location (a map
// link, coordinates, a Plus Code) puts the pin there; a whole message also gives
// the name, number, unit and note; a number of the brand's member gives the
// member's name, and an address of theirs the same as the one pasted is chosen
// with its pin (Q6). A plain line pasted is just the address, as typed.
const pasting = ref(false)
// pastedMember: the member whose saved address the paste chose ("会员 100023 存过这个地址")
const pastedMember = ref(0)
// a message, not an address: more than one line, a link, coordinates, a Plus Code or a number
const aMessage = (s: string) => /\n|https?:\/\/|-?\d{1,3}\.\d{3,}\s*,\s*-?\d{1,3}\.\d{3,}|[23456789CFGHJMPQRVWX]{4,8}\+[23456789CFGHJMPQRVWX]{2,}|(?:\d[\s.-]?){7,}/i.test(s.trim())
// deskPasted: what the last paste put in each box (its number, for what staff
// changed before placing the order, docs/ADDRESS_PASTE_DESIGN.md section 9);
// hinted: staff chose one of the places offered after it
let deskPasted: { id: number; name: string; phone: string; unit: string; note: string; line: string; hinted: boolean } | null = null
let pasteSeq = 0
async function addrPaste(e: ClipboardEvent) {
  if (service.value !== 'delivery' || pasting.value) return
  const text = e.clipboardData?.getData('text') ?? ''
  if (!aMessage(text)) return
  e.preventDefault()
  pasting.value = true
  const n = ++pasteSeq
  let r: PasteResult
  const body = await unicode(text)
  try { r = await deskPaste(bid, body, brandPick.value) } catch (x) {
    if (n !== pasteSeq) return
    pasting.value = false
    flash(t(x instanceof ApiError && x.code === 'RATE_LIMITED' ? 'mad.paste_often' : 'mad.paste_failed'))
    return
  }
  if (n !== pasteSeq) return
  pasting.value = false
  deskPasted = null
  await fillPaste(r, false, n)
  // the rules are not sure: the model is asked; what it says fills in the boxes staff have not changed since (section 8)
  if (r.more && r.parse_id) {
    try {
      const m = await deskPaste(bid, body, brandPick.value, [], { parse_id: r.parse_id, model: true })
      if (n === pasteSeq && m.model === 'ok') { await fillPaste(m, true, n); flash(t('mad.model_done')) }
    } catch { /* the rules' reading stands */ }
  }
}
async function fillPaste(r: PasteResult, again: boolean, seq: number) {
  const was = deskPasted
  // a box is filled when empty, and again (the model) when it still has what the paste put there
  const free = (now: string, k: 'name' | 'phone' | 'unit' | 'note' | 'line') => !now.trim() || (again && !!was && now === was[k])
  const fl = r.fields, got: string[] = []
  if (fl.phone?.v && free(f.phone, 'phone')) { f.phone = fl.phone.v; got.push(t('mad.got.phone')) }
  if (fl.name?.v && free(f.name, 'name')) { f.name = fl.name.by === 'member' && r.member?.name ? r.member.name : titled(fl.name.v, fl.name.title || undefined); got.push(t('mad.got.name')) }
  const addr = fl.address?.v ?? '', unit = fl.unit?.v ?? ''
  const replaceLine = !!addr && (!again || free(f.line, 'line'))
  const at = pointOf(r), point = fl.point
  const newAddress = replaceLine && addressKey(addr) !== addressKey(lineFree.value)
  const newPoint = !again && !!(at || point?.name)
  // a unit with the address stays in it, marked, and goes into the unit box from there (§5)
  const unitIn = !!unit && replaceLine
  if (unit && (unitIn || free(f.unit, 'unit') || newPoint)) {
    if (!unitIn) setAddressUnit(unit)
    got.push(t('mad.got.unit'))
  } else if (newPoint && !addr) setAddressUnit('')
  const note = noteWith(r, t('mad.alt'))
  if (note && free(f.addrNote, 'note')) f.addrNote = note.slice(0, 300)
  if (replaceLine) {
    resetUnit()
    f.line = unitIn ? withUnit(inStreet(unit, addr) ? '' : unit, addr) : addr.slice(0, 300)
    if (newAddress || unitIn) useRecognizedUnit()
    // the model's second look fills the street; the pin the first one took
    // from a map link stays (review 5b80f72 F02-10)
    if (again) rememberAddressPin()
    else matchAddressPin()
  }
  const remember = () => {
    if (r.parse_id) deskPasted = { id: r.parse_id, name: f.name, phone: f.phone, unit: f.unit, note: f.addrNote, line: f.line, hinted: was?.hinted ?? false }
  }
  if (again) { remember(); if (addr && f.line === deskPasted?.line && f.lat == null) void nextTick(() => { addrBox.value?.focus(); lineInput() }); return }
  if (at) {
    f.line = addr ? f.line : ''
    await pinTo(at, 'paste', point?.name ?? '')
    if (seq !== pasteSeq) return
    got.unshift(t(point?.plus ? 'mad.got.plus' : point?.link ? 'mad.got.link' : 'mad.got.point'))
  } else if (point) {
    // a link with only a name, or one that could not be opened: look it up, for staff to choose (§6)
    f.lat = f.lng = null; f.placeId = ''; f.pin = ''
    rememberAddressPin()
    if (!addr && point.name) f.line = point.name.slice(0, 300)
    flash(t('mad.link_no_point'))
    remember()
    void nextTick(() => { addrBox.value?.focus(); lineInput() })
    return
  } else if (r.member?.saved && r.places?.[0]) {
    useHint(r.places[0])
    pastedMember.value = r.member.no
    got.push(t('mad.got.saved'))
  } else if (addr) void nextTick(() => { addrBox.value?.focus(); lineInput() })
  remember()
  if (got.length) flash(t('mad.got', { s: got.join(t('mad.sep')) }))
}
// the order placed after a paste: which boxes staff changed (their names only)
function tellPasted() {
  const p = deskPasted
  if (!p) return
  const changed: Changed = changedFields(p, { name: f.name, phone: f.phone, unit: f.unit, note: f.addrNote }, ['name', 'phone', 'unit', 'note'])
  if (!p.hinted && changedFields(p, { line: f.line }, ['line']).length) changed.push('address')
  void deskPasteSaved(bid, p.id, changed)
  deskPasted = null
}

// One line under the address (§9): placed, or what is wrong with the pin (the wrong town, no area).
const pinZone = computed(() => f.lat != null && f.lng != null && !listMode.value
  ? zoneAt(deskZones.value, [f.lat, f.lng], store.value?.branch.zone_tolerance_m) : null)
const fromShop = computed(() => f.lat != null && f.lng != null && shopAt.value ? metres(shopAt.value, [f.lat, f.lng]) : null)
const tooFar = computed(() => {
  const lim = shopAt.value && !listMode.value ? farLimit(deskZones.value, shopAt.value) : null
  return lim != null && fromShop.value != null && fromShop.value > lim
})
// the server's price has the last word: it takes a pin just outside an area's
// outline as that area's (the store's tolerance)
const outZone = computed(() => f.lat != null && !listMode.value && feeOverride.value == null && deskZones.value.length > 0 && !pinZone.value && !deliveryQuote.value?.zone_name)
const hintOut = (h: AddressHint) => h.lat != null && !h.zone_name && !listMode.value
// "距店 1.2 公里 · B 区 · 送过 3 次", or "不在配送区" where no area takes it
function hintFacts(h: AddressHint): { text: string; id?: string; zone?: string }[] {
  const out: { text: string; id?: string; zone?: string }[] = []
  if (h.store_m != null) out.push({ text: t('mad.from_store', { d: fmtDist(h.store_m) }) })
  if (h.zone_name) out.push({ text: h.zone_name, zone: h.zone_color ?? '' })
  else if (hintOut(h)) out.push({ text: t('mad.out'), id: 'mo-hint-out' })
  if (h.uses) out.push({ text: t('mad.uses', { n: h.uses }) })
  return out
}
function adjustFee() {
  if (service.value !== 'delivery' || feeDialog.value?.open) return
  feeDraft.value = feeOverride.value == null ? '' : String(feeOverride.value / 100)
  feeInvalid.value = false
  feeDialog.value?.showModal()
}
function saveFee() {
  const input = feeDraft.value.trim()
  const value = Number(input)
  const amount = Math.round(value * 100)
  if (!Number.isSafeInteger(amount) || value < 0 || amount > 100_000_000) {
    feeInvalid.value = true
    return
  }
  feeOverride.value = input ? amount : null
  feeDialog.value?.close()
}

// ---------- when, notes ----------
const when = ref('')
const orderNote = ref(''), staffNote = ref('')
// the store's notes for the whole order offered to orders staff take (整单备注)
const orderTags = ref<number[]>([])
const manualNotes = computed(() => (store.value?.order_notes ?? []).filter(n => n.modes.includes('manual')))
// storage off (a private window): the page still opens (review 5b80f72 F02-26)
const accept = ref(keepGet('mo-accept') !== 'off')
watch(accept, v => keepSet('mo-accept', v ? 'on' : 'off'))

// ---------- the price ----------
const quote = ref<Quote | null>(null)
const quoteError = ref('')
const error = ref('')
const optionError = computed(() => {
  const l = incompleteLine.value
  const g = l && missingChoices.value.get(l.key)
  return l && g ? `${t('vo.err.OPTIONS_INVALID')} · ${mn(l.item)} · ${mn(g)}` : ''
})
function showIncompleteLine() {
  const l = incompleteLine.value
  if (!l) return false
  if (missingSpecs(l)) { void openSpecs(l); return true }
  const toggle = document.getElementById('mo-line-toggle-' + l.key)
  toggle?.scrollIntoView({ block: 'nearest' })
  toggle?.focus({ preventScroll: true })
  return true
}
const orderItem = (l: Line) => ({ item_id: l.item.id, qty: l.qty, note: l.note, note_tag_ids: l.tags,
  option_ids: Object.entries(l.picks).flatMap(([id, n]) => Array(n).fill(Number(id))) })
const orderBody = () => ({
  brand_id: brandPick.value, member: memberBody(), service_type: service.value, zone_id: listMode.value ? zoneId.value : null,
  items: lines.value.map(orderItem),
  scheduled_for: when.value || null, delivery_fee: service.value === 'delivery' ? feeOverride.value : null,
  note: orderNote.value, note_tag_ids: orderTags.value, staff_note: staffNote.value, accept: accept.value,
  adjust: adjust.value, pay: payChannel.value ? { type: 'online', channel_id: payChannel.value } : null,
  force_stock: force.value, cash_tender: service.value === 'delivery' && !payChannel.value && tender.value && (collect.value ?? 0) > 0 ? tender.value : null,
  // how the change of that note is given, when the desk had the three buttons (below)
  change_to: changeWay.value?.to,
})

// ---------- discount at checkout, paid online (docs/CHECKOUT_DISCOUNT_DESIGN.md §5, §6.2) ----------
const adjust = ref<Adjust | null>(null)
const adjOpen = ref(false)
const approval = ref('')
const approving = ref(false)
const approvedNote = ref('')
const payOpts = ref<PayOptions | null>(null)
const payChannel = ref(0)
// what the customer says they will pay the rider with (docs/CASH_CHANGE_DESIGN.md §5.3, Q13): asked, may be skipped
const tender = ref(0)
const cashTable = ref<CashRule | null>(null)
watch(() => store.value?.branch.id, async b => { if (b) cashTable.value = await cashRule(b) }, { immediate: true })
const tenderKeys = computed(() => cashKeys(collect.value ?? 0, cashTable.value))
// The change of that note may go into the customer's balance at the store (docs/CHANGE_TO_BALANCE_DESIGN.md §4.4):
// the desk taps for them what they said on the phone or in the chat, three buttons with what each comes to. No
// code is asked (money goes in, none comes out) and the customer is told, by the order's number. The quote says
// whether it can be done (quote.change: the country and the store allow it, and the number is a whole one, which
// the balance is kept under); the server works it out again from what is handed over at the door.
const changeTo = ref<ChangeTo>('cash')
const tenderChange = computed(() => { const d = collect.value ?? 0; return service.value === 'delivery' && !payChannel.value && d > 0 && tender.value > d ? tender.value - d : 0 })
const changeWays = computed(() => changeChoices(tenderChange.value, quote.value?.change))
// the way tapped while it can be done, cash otherwise (the first)
const changeWay = computed(() => changeWays.value.find(c => c.to === changeTo.value && !c.err) ?? changeWays.value[0] ?? null)
// a note with change and no whole number: said why the buttons are not there
const changeNeedsPhone = computed(() => tenderChange.value > 0 && !!quote.value?.change && !quote.value.change.allowed && quote.value.change.why === 'customer')

// ---------- the store balance first (docs/BALANCE_FIRST_DESIGN.md §4.6, Q1, Q3) ----------
// The number's balance shows under the member once it is a whole number (or
// the member is found); with one, the balance pays first by default and the
// rest at the door or counter. The customer's OK is the code texted to them
// before the order exists; placed with it, the balance is taken in the same
// step. Not yet read out: the order goes, marked 余额待确认. Or the customer
// shows the balance pay code on their phone, or let the store use it without
// a code up to a cap an order (第三批 §4.7, Q7, Q8).
const phoneOk = ref(false)
const bal = ref<DeskBalance | null>(null)
const useBal = ref(false)
const code = reactive({ how: 'code' as 'code' | 'pay' | 'auto', id: 0, sentTo: '', digits: '', pay: '', later: false, sending: false, error: '' })
let balFor = '', balTimer = 0
function resetCredit() {
  bal.value = null; balFor = ''; useBal.value = false
  Object.assign(code, { how: 'code', id: 0, sentTo: '', digits: '', pay: '', later: false, sending: false, error: '' })
}
watch([() => f.phone, phoneOk, () => f.no], () => {
  clearTimeout(balTimer)
  const p = f.phone.trim()
  if (p !== balFor && balFor) resetCredit()
  if (appendId || !p || p === balFor || (!phoneOk.value && !f.no) || !can('order.handle', 'table.use', 'order.manual')) return
  balTimer = window.setTimeout(async () => {
    try {
      const b = await deskBalance(bid, p)
      if (f.phone.trim() !== p) return
      bal.value = b; balFor = p
      useBal.value = b.balance > 0 && !payChannel.value
      code.how = b.auto_cap ? 'auto' : 'code'
    } catch { /* no balance shown */ }
  }, 400)
})
// shown once there is one, and to a registered customer also when it is nothing (brian 2026-12-28)
const balShown = computed(() => !!bal.value && !appendId && (bal.value.balance > 0 || !!phoneAccount.value))
// pressed, it opens what they topped up, spent and were refunded, as 余额 on the order details (brian 2026-12-29).
// Only looked at: what the order pays from the balance stays as it was worked out
const balanceSheet = () => import('./CustomerBalanceSheet.vue')
const CustomerBalanceSheet = defineAsyncComponent(balanceSheet)
const balOpen = ref(false)
let balOpener: HTMLElement | null = null
watch(balShown, on => { if (!on) balOpen.value = false; else if (can('wallet.view')) void balanceSheet().catch(() => {}) }) // there by the time it is pressed
// The press leaves the cursor in the number (mousedown.prevent): left, the box may say something under it (no number
// begins with 0982), the line of the balance moved down from under the finger and nothing opened.
function openBalance(e: MouseEvent) { balOpener = e.currentTarget as HTMLElement; balOpen.value = true }
function closeBalance() { balOpen.value = false; balOpener?.focus({ preventScroll: true }) }
const creditOn = computed(() => useBal.value && !!bal.value && bal.value.balance > 0 && !appendId)
// the pay list: -1 is the store balance first, then the rest at the door or counter
const paySel = computed({
  get: () => creditOn.value ? -1 : payChannel.value,
  set: (v: number) => { useBal.value = v === -1; payChannel.value = v === -1 ? 0 : v },
})
// How the balance the desk looked up is to pay, as the quote is asked: the
// quote answers what it pays and what is left to collect (desk), and this
// page shows those numbers and works out none (PRICING_CHECK §5 point 6;
// review 21f1e0c F02-16: it subtracted on its own, and "the rider collects"
// was not the cash the rider takes where cash is rounded).
const creditPlan = computed(() => creditOn.value && bal.value
  ? { how: code.how === 'auto' ? 'auto' : code.how === 'code' && code.later ? 'later' : 'now', balance: bal.value.balance, cap: bal.value.auto_cap ?? 0 }
  : null)
const desk = computed(() => quote.value?.desk ?? null)
// what the balance pays as the order is placed; what it is to pay once the code comes (余额待确认)
const creditNow = computed(() => creditOn.value ? desk.value?.credit_pays ?? 0 : 0)
const creditWanted = computed(() => creditOn.value ? desk.value?.credit_wanted ?? 0 : 0)
// what is left to collect: a rider takes cash, to the smallest unit of the country's money
const collect = computed(() => desk.value ? service.value === 'delivery' ? desk.value.cash_collect : desk.value.collect : null)
async function sendCode() {
  code.error = ''; code.sending = true
  try {
    const r = await deskCreditCode(bid, f.phone.trim())
    code.id = r.id; code.sentTo = r.phone; code.digits = r.dev_code ?? ''
    if (bal.value) bal.value = { ...bal.value, balance: r.balance, bonus: r.bonus ?? 0, chain: r.chain }
  } catch (e) { code.error = creditErr(e) }
  code.sending = false
}
// what placing the order says of the balance, or null when the code is missing
function creditBody(): Record<string, unknown> | null {
  if (!creditOn.value) return {}
  if (code.how === 'auto') return { credit: { auto: true }, credit_expected: creditNow.value }
  if (code.how === 'pay') return /^\d{6}$/.test(code.pay) ? { credit: { pay_code: code.pay }, credit_expected: creditNow.value } : null
  if (code.later) return { credit_later: true, credit: code.id ? { id: code.id } : null }
  if (!code.id || !/^\d{6}$/.test(code.digits)) return null
  return { credit: { id: code.id, code: code.digits }, credit_expected: creditNow.value }
}
function openAdjust() {
  if (showIncompleteLine()) return
  if (can('checkout.discount') || approval.value) adjOpen.value = true
  else approving.value = true
}
function approved(token: string, name: string) {
  approving.value = false; approval.value = token
  approvedNote.value = t('ck.approved', { name }); adjOpen.value = true
}
const previewAdj = async (a: Adjust): Promise<Totals> => (await post<Quote>(`${base}/staff-quotes`, { ...orderBody(), adjust: a.percent_bp || a.mode ? a : null })).totals
const isNarrow = () => window.matchMedia('(max-width: 700px)').matches
function setAdjust(a: Adjust | null) { adjOpen.value = false; adjust.value = a }
// a round-off or a typed amount no longer fits once the dishes change (§5.4)
// Compare by creation order so moving a line keeps the checkout adjustment.
watch(() => JSON.stringify([...lines.value].sort((a, b) => a.key - b.key).map(orderItem)), () => {
  const a = adjust.value
  if (a?.mode) adjust.value = a.percent_bp ? { ...a, mode: '', amount: 0 } : null
})
const adjLabel = computed(() => {
  const a = adjust.value, x = totals.value
  if (!a) return t('ck.adj_none')
  const parts: string[] = []
  if (a.percent_bp) parts.push(pctText(a.percent_bp) + (x?.staff_discount ? ` −${m(x.staff_discount)}` : ''))
  if (a.mode === 'round') parts.push(t('ck.round_off') + (x?.round_off ? ` −${m(x.round_off)}` : ''))
  if (a.mode === 'set_total') parts.push(a.amount === 0 ? t('ck.free') : t('ck.set_off') + (x?.round_off ? ` −${m(x.round_off)}` : ''))
  return parts.join(' · ') + (a.reason ? ` · ${a.reason}` : '')
})
let quoteTimer = 0, quoteSeq = 0
// what the amounts on screen were worked out for: placing checks against a
// quote of what is on screen now, never one for an earlier cart (J8)
const quoteInputs = () => JSON.stringify([brandPick.value, orderBody().items, service.value, zoneId.value, f.lat, f.lng, feeOverride.value, when.value, phoneE164.value, roundTags.value, adjust.value, force.value, payChannel.value, creditPlan.value])
let quotedFor = ''
watch(quoteInputs, () => {
  clearTimeout(quoteTimer)
  if (!lines.value.length || incompleteLine.value) { void requote(); return }
  quoteTimer = window.setTimeout(requote, 300)
})
async function requote() {
  const seq = ++quoteSeq, key = quoteInputs()
  if (!lines.value.length || incompleteLine.value) { quote.value = null; aq.value = null; quoteError.value = ''; return }
  if (appendId) return requoteAddon(seq, key)
  try {
    const q = await post<Quote>(`${base}/staff-quotes`, { ...orderBody(), credit_plan: creditPlan.value })
    if (seq === quoteSeq && key === quoteInputs()) { quote.value = q; quoteError.value = ''; quotedFor = key }
  } catch (e) {
    if (seq !== quoteSeq || key !== quoteInputs()) return
    quote.value = null
    // a delivery not yet located is the usual state while typing: say nothing
    quoteError.value = e instanceof ApiError && e.code === 'OUT_OF_ZONE' && f.lat == null && !listMode.value ? '' : errText(e)
  }
}
async function requoteAddon(seq: number, key: string) {
  try {
    const q = await post<AddonQuote>(`/merchant/orders/${appendId}/append/quote`, { items: orderBody().items, round_tags: roundTags.value, force_stock: force.value })
    if (seq === quoteSeq && key === quoteInputs()) { aq.value = q; quoteError.value = ''; quotedFor = key }
  } catch (e) {
    if (seq !== quoteSeq || key !== quoteInputs()) return
    aq.value = null; quoteError.value = addonErr(e)
  }
}
const totals = computed(() => quote.value?.totals ?? null)
const currentQuote = computed(() => {
  const q = quote.value
  return q && quotedFor === quoteInputs() ? q : null
})
const deliveryQuote = computed(() => currentQuote.value?.service_type === 'delivery' ? currentQuote.value : null)
// Before the cart has a quote, the address still has the area's base fee.
const deliveryZone = computed(() => listMode.value
  ? store.value?.zones.find(z => z.id === zoneId.value) : pinZone.value)
const deliveryZoneName = computed(() => deliveryQuote.value?.zone_name ?? (deliveryZone.value ? mn(deliveryZone.value) : ''))
const deliveryZoneColor = computed(() => deliveryQuote.value ? deliveryQuote.value.zone_color : deliveryZone.value?.color)
const summaryContact = computed(() => {
  const order = appendId ? target.value : null
  return order
    ? { no: order.member_no, name: order.customer_name, phone: order.contact_phone || order.customer_phone }
    : { no: f.no, name: f.name, phone: phoneE164.value }
})
const summaryAddress = computed(() => {
  const order = appendId ? target.value : null
  if (order?.service_type === 'pickup') return [t('vo.pickup'), seqText(order) || order.public_no].filter(Boolean).join(' · ')
  if (!appendId && service.value === 'pickup') return t('vo.pickup')
  const parts = order
    ? [order.address_unit, order.address_line, order.zone_name]
    : [f.unit, lineFree.value, deliveryZoneName.value]
  return parts.map(part => part.trim()).filter(Boolean).join(' · ') || '—'
})
// freshQuote makes sure the amounts shown are the server's for what is on
// screen, asking again when they are not; false when it cannot be priced.
async function freshQuote(): Promise<boolean> {
  const have = appendId ? aq.value : quote.value
  if (have && quotedFor === quoteInputs()) return true
  clearTimeout(quoteTimer)
  await requote()
  const now = appendId ? aq.value : quote.value
  if (!now || quotedFor !== quoteInputs()) { error.value = quoteError.value || t('vo.quote_wait'); return false }
  return true
}
// what the lines come with for free (买赠), as the server priced them
const giftRows = computed(() => ((appendId ? aq.value?.lines : quote.value?.lines) ?? []).filter(l => l.gift))
const giftMark = (on?: boolean) => on ? `【${t('gf.tag')}】` : ''
// Only the server's figure: before the cart is priced (a line still missing a
// choice, or the first quote on its way) the total is not shown, so it never
// sits beside a delivery fee it does not include (AGENTS.md: amounts come from
// the pricing path).
const total = computed(() => totals.value?.total ?? null)
const extra = computed(() => aq.value?.extra ?? subtotal.value)
const appliedPromoName = computed(() => {
  const tt = totals.value
  return tt?.promotion_id ? pick(tt.promotion_name, tt.promotion_name_en) : ''
})
const promo = computed(() => {
  // the offer this order gets, else the one it could get
  if (totals.value?.promotion_id) return appliedPromoName.value
  const p = store.value?.promotions?.find(p => p.live_now && (service.value === 'delivery' ? p.applies_delivery : p.applies_pickup))
  return p ? promoLabel(p, cur.value) : ''
})
const feeText = computed(() => {
  if (service.value === 'pickup') return '—'
  const ready = listMode.value ? deliveryZone.value != null : f.lat != null && f.lng != null
  const fee = deliveryQuote.value?.totals.delivery_fee ?? (ready ? feeOverride.value ?? deliveryZone.value?.fee : null)
  if (fee == null) return t('vo.unknown')
  return fee ? m(fee) : t('vo.free')
})
const summaryOffers = computed(() => {
  const q = currentQuote.value
  const deliveryDiscount = deliveryQuote.value?.delivery_discount ?? 0
  // the promotion's two parts as the quote gives them (desk): none worked out here
  const otherDiscount = q?.desk?.other_discount ?? 0
  const originalFee = deliveryQuote.value?.totals.delivery_fee ?? 0
  return [
    { key: 'fee', label: t('vo.delivery_fee'), original: deliveryDiscount ? m(originalFee) : '',
      value: deliveryDiscount ? m(deliveryQuote.value?.desk?.fee_due ?? 0) : feeText.value,
      discounted: !!deliveryDiscount, name: deliveryDiscount ? appliedPromoName.value : '' },
    { key: 'discount', label: t('vo.discount'), original: '',
      value: otherDiscount ? '−' + m(otherDiscount) : '—', discounted: !!otherDiscount,
      name: deliveryDiscount ? q?.dish_discounts?.map(d => pick(d.name, d.name_en)).filter(Boolean).join(' · ') : appliedPromoName.value },
  ]
})

function errText(e: unknown): string {
  if (e instanceof ApiError && isPhoneCheck(e.code) && e.details?.field === 'contact') {
    // a WhatsApp written as the contact is a number too
    return `${t('vo.contact')}：${phoneApiText(e, 'whatsapp', store.value?.branch.country_code)}`
  }
  if (e instanceof ApiError && isPhoneCheck(e.code)) {
    phoneBox.value?.showError(e.code, e.details)
    return phoneApiText(e, 'contact', store.value?.branch.country_code)
  }
  if (e instanceof ApiError) {
    const k = `vo.err.${e.code}`
    if (has(k)) return t(k, { s: e.details?.minimum != null ? m(e.details.minimum) : '' })
  }
  return (e as Error).message
}

// ---------- copying ----------
async function copy(text: string): Promise<boolean> {
  try { await navigator.clipboard.writeText(text); return true } catch { /* fall back below */ }
  const ta = document.createElement('textarea')
  ta.value = text; document.body.appendChild(ta); ta.select()
  try { return document.execCommand('copy') } catch { return false } finally { ta.remove() }
}
const toast = ref('')
function flash(s: string) { toast.value = s; setTimeout(() => { if (toast.value === s) toast.value = '' }, 2200) }

// whose order it is, on the message and on the picture: the brand where the
// store has more than one for delivery
const sender = () => brand.value && deliveryBrands().length > 1 ? brand.value.name : store.value ? store.value.branch.name : ''
const codeOf = (id: number) => items.value.find(x => x.id === id)?.code ?? ''

// The popup once the order is placed (brian 2026-12-20, only these): its
// title is whose order and its number; what is copied for the customer is the
// total, where it goes (or the pickup code) and the link to the order online.
// The lines, fees and payment are on that page.
function doneTitle(o: Order): string { return t('vo.msg.head', { store: sender(), no: o.public_no }) }
function message(o: Order, token?: string): string {
  const out = [t('vo.msg.total', { s: m(o.totals.total) })]
  if (o.credit_paid) out.push(t('bf.mo.msg', { s: m(o.credit_paid), r: m(Math.max(0, o.totals.total - o.credit_paid)) }))
  if (o.service_type === 'pickup') out.push(t('vo.msg.pickup', { s: seqText(o) || o.public_no }))
  else out.push(t('vo.msg.addr', { s: addrText(o, '，') }))
  if (token) out.push(t('vo.msg.link', { s: `${location.origin}/o/${token}` }))
  return out.join('\n')
}

// The order before it is placed, as a picture for the customer (复制订单图片,
// brian 2026-12-19): the table of what was put in, the amounts, who it is for.
// The lines and amounts are the server's quote for what is on screen, asked
// again first when it is not; an order not yet priced (a delivery without its
// place) shows its lines as the table above does and the total as "—".
async function draftPicture(): Promise<Blob> {
  if (lines.value.length && !incompleteLine.value && quotedFor !== quoteInputs()) { clearTimeout(quoteTimer); await requote() }
  const q = quote.value && quotedFor === quoteInputs() ? quote.value : null
  // the choices as on the table above (no codes: the customer reads it)
  const plain = (rows: ItemRow[]) => rows.map(r => typeof r.value === 'string' ? r : { ...r, value: r.value.map(a => ({ ...a, code: undefined })) })
  const rows: PicRow[] = q
    ? q.lines.map(l => ({ code: codeOf(l.item_id), name: giftMark(l.gift) + l.name, qty: l.qty, sum: m(l.line_total),
      // the server's name of several portions already says "×2"
      opts: savedRows(l, rowWords()) }))
    : lines.value.map(l => ({ code: l.item.code ?? '', name: l.item.name, qty: l.qty, sum: m(unit(l) * l.qty),
      opts: plain(lineOptionRows(l)) }))
  const delivery = service.value === 'delivery'
  const tz = store.value?.branch.timezone
  const note = [...manualNotes.value.flatMap(g => g.tags).filter(x => orderTags.value.includes(x.id)).map(x => x.name), orderNote.value.trim()].filter(Boolean).join('，')
  const info: PicLine[] = [
    { label: t('vo.f.name'), value: f.name.trim() },
    { label: t('vo.f.phone'), value: phoneE164.value },
    { label: t('vo.f.address'), value: delivery ? f.line.trim() ? addrText({ address_line: lineFree.value, address_unit: f.unit, place_name: f.placeName }, '，') : '' : t('vo.pickup') },
    { label: t('vo.when'), value: when.value ? whenText(when.value, tz) : '' },
    { label: t('vo.order_note'), value: note },
  ].filter(l => l.value)
  return drawOrderPicture({
    ...picHead(), sub: `${t('vo.pic.title')} · ${stamp(new Date(), tz)}`,
    rows,
    fees: q ? [...totalLines(q.totals, delivery, m, t, appliedPromoName.value), ...creditLines(creditNow.value, collect.value ?? 0, delivery),
      ...changeLines(tender.value, changeWay.value)]
      : delivery ? [{ label: t('delivery_fee'), value: feeText.value }] : [],
    total: { label: t('vo.total'), value: q ? m(q.totals.total) : '—' },
    pay: t(payChannel.value ? 'ck.paid_online' : delivery ? 'cod' : 'pay_at_pickup'),
    info,
  })
}
// the balance's lines under the amounts: what it paid, what is left to collect
function creditLines(paid: number, left: number, delivery: boolean) {
  return paid > 0 ? [{ label: t('bf.balance'), value: '−' + m(paid) }, { label: t(delivery ? 'bf.mo.rider' : 'bf.mo.counter'), value: m(left) }] : []
}
// the change kept as a balance, under them (docs/CHANGE_TO_BALANCE_DESIGN.md
// §4.4): the note the customer pays with, what comes back, what is kept.
// Nothing when all of it comes back in cash, as before.
function changeLines(given: number | null | undefined, c: { back: number; store: number } | null | undefined) {
  if (!given || !c || c.store <= 0) return []
  return [{ label: t('zl.pic.tender'), value: m(given) }, ...(c.back ? [{ label: t('zl.pic.back'), value: m(c.back) }] : []),
    { label: t('zl.pic.store'), value: m(c.store) }]
}
// whose picture it is: the store with its logo (a brand of several: its
// name's first character in the circle), the columns
function picHead() {
  const multi = brand.value && deliveryBrands().length > 1
  return {
    title: sender(), logo: (multi ? '' : store.value?.logo) || undefined,
    head: [t('vo.col.no'), t('vo.col.item'), t('vo.col.qty'), t('vo.col.sum')] as [string, string, string, string],
  }
}
// The placed order as a picture (复制告诉客户, brian 2026-12-20): the same
// card from the order itself (its lines and amounts as saved), with the QR
// code of its page under it, where the customer follows it as it goes.
function placedPicture(o: Order, token: string): Promise<Blob> {
  const delivery = o.service_type === 'delivery'
  const paid = o.pay_type === 'online' || o.payment_status === 'paid'
  const info: PicLine[] = [
    { label: t('vo.f.name'), value: o.customer_name.trim() },
    { label: t('vo.f.phone'), value: o.contact_phone || o.customer_phone },
    { label: t('vo.f.address'), value: delivery ? addrText(o, '，') : t('vo.msg.pickup', { s: seqText(o) || o.public_no }) },
    { label: t('vo.when'), value: o.scheduled_for ? whenText(o.scheduled_for, o.timezone) : '' },
    { label: t('vo.order_note'), value: (o.note ?? '').trim() },
  ].filter(l => l.value)
  return drawOrderPicture({
    ...picHead(), sub: `${t('vo.pic.done')} · ${stamp(new Date(o.created_at), o.timezone)}`, no: t('vo.pic.no', { no: o.public_no }),
    rows: o.items.filter(i => i.prep_status !== 'cancelled').map(i => ({ code: codeOf(i.item_id), name: giftMark(i.gift) + i.name, qty: i.qty, sum: m(i.line_total),
      opts: savedRows(i, rowWords()) })),
    fees: [...totalLines(o.totals, delivery, m, t, pick(o.totals.promotion_name, o.totals.promotion_name_en)),
      ...creditLines(o.credit_paid ?? 0, Math.max(0, o.totals.total - (o.credit_paid ?? 0)), delivery),
      ...(creditPending(o) ? [{ label: t('bf.pending', { s: '' }).trim(), value: m(o.credit_wanted ?? 0) }] : []),
      ...changeLines(o.cash_tender, o.tender_change && !o.tender_change.why ? o.tender_change : null)],
    total: { label: t('vo.total'), value: m(o.totals.total) },
    pay: t(paid ? 'ck.paid_online' : delivery ? 'cod' : 'pay_at_pickup'),
    info,
    qr: { link: `${location.origin}/o/${token}`, title: t('vo.pic.qr'), hint: t('vo.pic.qr_hint') },
  })
}
// copyDraft is the press of 复制订单图片: the picture goes on the clipboard
// (downloaded where the browser cannot), started in the click for Safari.
function copyDraft() {
  copyPicture(draftPicture(), pictureFile(new Date(), store.value?.branch.timezone))
    .then(how => flash(t(how === 'copied' ? 'vo.pic.copied' : 'vo.pic.saved')))
    .catch(() => flash(t('vo.pic.failed')))
}

// ---------- replies (话术) ----------
const scriptsOpen = ref(false), scriptsEditing = ref(false), scriptsText = ref('')
const scriptsDialog = ref<HTMLDialogElement | null>(null)
const scriptsEditor = ref<HTMLTextAreaElement | null>(null)
// the replies are read again once saved: scriptsVer is read where they are
// worked out, so a save shows at once (review 5b80f72 F02-9)
const scriptsVer = ref(0)
const scriptList = computed(() => {
  void scriptsVer.value
  return (keepGet('mo-scripts') ?? t('vo.scripts_default', { store: (deliveryBrands().length > 1 ? brand.value?.name : '') || store.value?.branch.name || '' }))
    .split('\n').map(s => s.trim()).filter(Boolean)
})
async function openScripts() {
  scriptsOpen.value = true
  await nextTick()
  scriptsDialog.value?.showModal()
}
function closeScripts() { scriptsOpen.value = false }
async function editScripts() {
  scriptsText.value = scriptList.value.join('\n')
  scriptsEditing.value = true
  await nextTick()
  scriptsEditor.value?.focus()
}
function saveScripts() {
  keepSet('mo-scripts', scriptsText.value)
  scriptsVer.value++
  scriptsEditing.value = false
}
async function copyScript(s: string) {
  scriptsDialog.value?.close()
  await copy(s)
  flash(t('vo.copied'))
}

// ---------- placing ----------
const placing = ref(false)
// Pressing again with nothing changed is the same request: after a lost
// answer it finds the order the first try made instead of making another.
const placeKeys = stableKey(), addonKeys = stableKey()
// text: what is copied for the customer; title: the new order's popup title
const done = ref<{ order: Order; token: string; text: string; title?: string; pic?: Promise<Blob>; note?: string } | null>(null)
// placing stays on through a second try (sold anyway): the button is not
// pressable again half way (review 5b80f72 F02-25)
async function place() {
  error.value = ''
  if (!lines.value.length) { error.value = t('vo.need_items'); return }
  if (placing.value || asking.value) return
  if (showIncompleteLine()) return
  // a number that cannot be called is said under it (an add-on keeps the order's)
  if (!appendId && phoneBox.value && !phoneBox.value.check()) return
  if (appendId) {
    placing.value = true
    try { await placeAddon() } finally { placing.value = false }
    return
  }
  // the customer's OK for the balance is asked for on the page, before the popup
  if (!creditBody()) { code.error = t(code.how === 'pay' ? 'bf.mo.need_pay' : 'bf.mo.need_code'); return }
  // the popup's amounts are the server's for what is on screen
  if (quotedFor !== quoteInputs()) { clearTimeout(quoteTimer); await requote() }
  asking.value = true
  await nextTick()
  askDialog.value?.showModal()
}

// Asked before a new order is placed (brian 2026-12-22: 确认下单 placed it at
// once, easy to press by mistake): the same popup as once it is placed, with
// what is about to go: the total, how it is paid, where, when, who, how many.
// Only 确认下单 in it places the order; 返回修改 or Esc goes back to the page.
// Once placed, the popup becomes the placed order's (订单确认, 复制告诉客户).
const asking = ref(false)
const askDialog = ref<HTMLDialogElement | null>(null)
const askLines = computed(() => {
  const delivery = service.value === 'delivery'
  const ch = payChannel.value ? payOpts.value?.channels.find(c => c.id === payChannel.value) : null
  const rest = t(delivery ? 'ck.cod' : 'ck.pay_store')
  const pay = ch ? `${t('ck.paid_online')} · ${channelName(ch)}`
    : creditNow.value > 0 ? [`${t('bf.balance')} −${m(creditNow.value)}`, collect.value ? `${t(delivery ? 'bf.mo.rider' : 'bf.mo.counter')} ${m(collect.value)}` : ''].filter(Boolean).join('，')
      : creditWanted.value ? `${t('bf.pending', { s: m(creditWanted.value) })}，${rest}`
        : rest
  const tz = store.value?.branch.timezone
  return [
    t('vo.msg.total', { s: total.value != null ? m(total.value) : '—' }),
    t('vo.ask.pay', { s: pay }),
    delivery ? t('vo.msg.addr', { s: f.line.trim() ? addrText({ address_line: lineFree.value, address_unit: f.unit, place_name: f.placeName }, '，') : '—' }) : t('vo.pickup'),
    t(delivery ? 'vo.ask.when' : 'vo.ask.when_p', { s: when.value ? whenText(when.value, tz) : t(delivery ? 'vo.asap' : 'vo.asap_pickup') }),
    t('vo.ask.who', { s: [f.name.trim(), phoneE164.value].filter(Boolean).join(' · ') || '—' }),
    t('vo.ask.items', { n: count.value }),
  ]
})
// Esc or 返回修改: back to the page, nothing placed (not while it is being placed)
function closeAsk() { if (!placing.value) asking.value = false }
async function confirmPlace() {
  if (placing.value) return
  placing.value = true
  try { await placeNew() } finally { placing.value = false; asking.value = false }
}
async function placeNew(): Promise<void> {
  try {
    // a discount, a payment taken now or the balance is checked against the amount the staff saw
    const credit = creditBody()
    if (!credit) { code.error = t(code.how === 'pay' ? 'bf.mo.need_pay' : 'bf.mo.need_code'); return }
    if ((adjust.value || payChannel.value || creditOn.value) && !await freshQuote()) return
    const body = { ...orderBody(), ...creditBody(), expected_total: adjust.value || payChannel.value || creditOn.value ? totals.value!.total : null }
    const r = await post<{ order: Order; member: StoreMember; access_token: string; credit_note?: string }>(`${base}/staff-orders`, body,
      { 'Idempotency-Key': placeKeys.for(body), ...(adjust.value && approval.value ? { 'X-Approval': approval.value } : {}) })
    placeKeys.done()
    await placedNew(r)
  } catch (e) {
    if (forceAgain(e)) return placeNew()
    if (e instanceof ApiError && (e.code === 'CREDIT_CHANGED' || e.code === 'CREDIT_NONE')) {
      // the balance is not what the page had: read again, not after a minute
      error.value = e.code === 'CREDIT_NONE' ? creditErr(e) : t('bf.mo.changed', { s: m(Number(e.details?.credit ?? 0)) })
      try { bal.value = await deskBalance(bid, balFor, true) } catch { /* as it was */ }
    } else if (e instanceof ApiError && /^(CREDIT_|OTP_)/.test(e.code)) error.value = creditErr(e)
    // the change cannot go into the balance the way tapped any more (the store or the platform turned it off meanwhile)
    else if (e instanceof ApiError && apiChangeError(e.code, e.details, cur.value)) error.value = apiChangeError(e.code, e.details, cur.value)
    else error.value = errText(e)
  }
}
// The order is saved: nothing after that may read as "not placed", or the next tap on 确认下单 places it a second
// time under a new key (review R11 F02-10). The words, the picture and the copy each fail on their own; the panel
// with the order's number always shows.
const quiet = <T>(f: () => T, or: T): T => { try { return f() } catch (e) { console.error(e); return or } }
async function placedNew(r: { order: Order; access_token: string; credit_note?: string }): Promise<void> {
  quiet(() => {
    // the balance paid of it: the number's balance as looked up is old (review 21f1e0c F01-7)
    if (r.order.credit_paid) forgetBalances()
    tellPasted()
    void loadStaffMemory() // what was written just now is a tap away next time
  }, undefined)
  if (adjust.value) approval.value = ''
  const text = quiet(() => message(r.order, r.access_token), r.order.public_no)
  const pic = quiet<Promise<Blob> | undefined>(() => placedPicture(r.order, r.access_token), undefined)
  pic?.catch(() => {}) // a picture that cannot be drawn: the words are copied
  done.value = { order: r.order, token: r.access_token, text, title: quiet(() => doneTitle(r.order), r.order.public_no), pic,
    note: r.credit_note === 'CREDIT_NO_CONSENT' ? t('bf.mo.no_consent') : '' }
  // copied at once: the picture with its QR code, else the words as before
  // (a browser that copies a picture only inside a click); 复制告诉客户 copies it again
  try {
    if (pic && await copyPicture(pic, '', false).catch(() => null)) flash(t('vo.pic.copied_qr'))
    else if (await copy(text)) flash(t('vo.copied'))
  } catch (e) { console.error(e) }
}
// something just sold out by its stock: sold anyway, asked once
function forceAgain(e: unknown): boolean {
  if (!(e instanceof ApiError) || e.code !== 'ITEM_UNAVAILABLE' || force.value || !can('menu.soldout') || !confirm(t('kc.force.again'))) return false
  force.value = true
  return true
}
const doneSeq = ref(0)
async function placeAddon(): Promise<void> {
  try {
    if (!await freshQuote()) return
    const body = { items: orderBody().items, round_tags: roundTags.value, expected_total: aq.value!.after.total, force_stock: force.value }
    const r = await post<{ order: Order; seq: number; access_token: string }>(`/merchant/orders/${appendId}/append`,
      body, { 'Idempotency-Key': addonKeys.for(body) })
    addonKeys.done()
    // saved: what follows fails on its own, never as "not added" (review R11 F02-10)
    const text = quiet(() => addonMessage(r.order, r.seq, r.access_token), r.order.public_no)
    doneSeq.value = r.seq
    done.value = { order: r.order, token: r.access_token, text }
    target.value = r.order
    // the dishes are on the order now, shown with it above
    lines.value = []; aq.value = null; roundTags.value = []
    await copy(text).catch(() => false)
  } catch (e) {
    if (forceAgain(e)) return placeAddon()
    error.value = addonErr(e)
    if (e instanceof ApiError && e.code === 'QUOTE_CHANGED') void requote()
    if (e instanceof ApiError && e.code === 'ADDON_CLOSED') void loadTarget()
  }
}
// The message for the customer after an add-on: what was added and the new total.
function addonMessage(o: Order, seq: number, token: string): string {
  const b = o.batches?.find(x => x.seq === seq)
  const out = [o.customer_name ? t('ao.msg.head', { name: o.customer_name, no: o.public_no }) : t('ao.msg.head0', { no: o.public_no })]
  for (const i of o.items.filter(i => i.batch_seq === seq)) {
    const code = items.value.find(x => x.id === i.item_id)?.code ?? ''
    const extra = [...i.options.map(x => x.name), ...(i.note_tags ?? []).map(x => x.name), i.note].filter(Boolean).join(' ')
    out.push(`${code ? code + ' ' : ''}${giftMark(i.gift)}${i.name} ×${i.qty}${extra ? `（${extra}）` : ''} ${m(i.line_total)}`)
  }
  if (aq.value?.promo_up && o.totals.promotion_name) out.push(t('ao.m.promo_up', { s: pick(o.totals.promotion_name, o.totals.promotion_name_en) }))
  out.push(t(o.service_type === 'pickup' ? 'ao.msg.total_p' : 'ao.msg.total_d', { s: m(o.totals.total), o: m(b?.total_before ?? o.totals.total) }))
  if (token) out.push(t('ao.msg.link', { s: `${location.origin}/o/${token}` }))
  return out.join('\n')
}
// 复制告诉客户: the picture with the QR code (downloaded where the browser
// cannot copy one), the words when there is no picture
function copyTell() {
  const d = done.value
  if (!d) return
  if (!d.pic) { void copy(d.text).then(ok => ok && flash(t('vo.copied'))); return }
  copyPicture(d.pic, pictureFile(new Date(), d.order.timezone))
    .then(how => flash(t(how === 'copied' ? 'vo.pic.copied_qr' : 'vo.pic.saved')))
    .catch(() => void copy(d.text).then(ok => ok && flash(t('vo.copied'))))
}
// what the rider collects grew past what the customer pays with: not said any more
watch(() => collect.value ?? 0, d => { if (tender.value && tender.value < d) tender.value = 0 })
function next() {
  done.value = null
  clearMember(true)
  when.value = ''; orderNote.value = ''; orderTags.value = []; staffNote.value = ''
  adjust.value = null; payChannel.value = 0; tender.value = 0; changeTo.value = 'cash'; approvedNote.value = ''
  resetCredit()
  // An approval only applies to the previous customer's order.
  approval.value = ''
  quote.value = null; quoteError.value = ''; error.value = ''
  void nextTick(() => memberInput.value?.focus())
}
// Enter goes on from the placed order, once it has been on the screen a moment: the Enter that confirmed 确认下单,
// held down or pressed twice, arrived right after the order was placed and cleared it before anyone saw its number
// (review R11 F02-8)
const DONE_QUIET = 400
const doneEnter = ref(false)
let doneTimer: ReturnType<typeof setTimeout> | undefined
watch(done, d => {
  clearTimeout(doneTimer)
  doneEnter.value = false
  if (d) doneTimer = setTimeout(() => { doneEnter.value = true }, DONE_QUIET)
})
function onKey(e: KeyboardEvent) {
  if (!done.value || e.key !== 'Enter') return
  e.preventDefault()
  if (e.repeat || imeKey(e) || !doneEnter.value) return
  if (appendId) router.push('/merchant/orders'); else next()
}
onMounted(() => window.addEventListener('keydown', onKey))
onBeforeUnmount(() => { window.removeEventListener('keydown', onKey); clearTimeout(doneTimer) })

</script>

<template>
  <div class="mo warm" data-testid="manual-order" @pointerdown="closeOutsideLineDetails">
    <div v-if="appendId" class="mo-top">
      <button class="back" @click="router.push('/merchant/orders')"><span class="rtl-flip">‹</span> {{ t('vo.back') }}</button>
      <h1 data-testid="ao-title">{{ t('ao.m.title', { no: target?.public_no ?? '' }) }}</h1>
      <span v-if="target" class="tstate">{{ targetState }}</span>
      <span class="store">{{ store?.branch.name }}</span>
    </div>
    <h1 v-else class="sr-only" data-testid="mo-title">{{ t('pos.delivery') }}</h1>
    <div v-if="loadError || targetErr" class="banner bad" style="margin:12px">{{ loadError || targetErr }}</div>
    <div v-if="target?.addon && !target.addon.open" class="banner bad" style="margin:12px" data-testid="ao-closed">{{ t('ao.closed') }}</div>
    <div class="mo-body">
      <!-- the dishes -->
      <section class="order">
        <PlaceDesk v-if="picking && store" class="mo-picker" autocomplete="off" :slug="store.branch.slug" :currency="cur" :start="mapStart"
          :name="f.lat != null ? lineFree : ''" :query="f.lat == null ? lineFree : ''" :zones="listMode ? undefined : deskZones" side firm
          :shop="store.branch.lat != null && store.branch.lng != null ? { lat: store.branch.lat, lng: store.branch.lng, name: store.branch.name, country: store.branch.country_code } : null"
          keepable @done="picked" @close="picking = false" />
        <div class="rows" data-testid="mo-lines" :class="{ 'can-reorder': lines.length > 1 && !placing }"
          @pointerdown="lines.length > 1 && !placing && lineReorder.begin($event)"
          @pointermove="lineReorder.follow" @pointerup="lineReorder.finish" @pointerleave="lineReorder.leave"
          @pointercancel="lineReorder.cancelPointer" @lostpointercapture="lineReorder.cancelPointer"
          @touchmove="lineReorder.preventPan" @contextmenu="lineReorder.preventMenu">
          <div class="line-grid-head">
            <span>{{ t('vo.col.item') }}</span>
            <span class="line-quantity">{{ t('vo.col.qty') }}</span>
            <span class="line-amount">{{ t('vo.col.sum') }}</span>
            <span class="line-controls">{{ t('ox.ops') }}</span>
          </div>
          <template v-if="target">
            <template v-for="g in savedBatches" :key="'b' + g.seq">
              <div class="bh" data-testid="ao-batch">🔒 {{ batchTitle(g.seq) }}<template v-if="g.batch"> · {{ whenText(g.batch.at, target.timezone).split(' ').pop() }} · {{ batchSource(target, g.batch) }}</template>
                <template v-if="g.batch?.round_tags?.length"> · {{ g.batch.round_tags.join(' · ') }}</template></div>
              <div v-for="{ item: it, code, rows } in g.items" :key="it.id" class="order-line" data-testid="ao-orig">
                <div class="line-row">
                  <div class="line-product">
                    <div class="line-name">
                      <span v-if="code" class="line-code">{{ code }}</span>
                      <span v-if="it.gift" class="gift-tag" data-testid="gift-tag">{{ t('gf.tag') }}</span>
                      <b>{{ pick(it.name, it.name_en) }}</b>
                    </div>
                    <ItemRows :rows="rows" />
                  </div>
                  <div class="line-quantity line-saved-qty">{{ it.qty }}</div>
                  <div class="line-amount"><b class="line-subtotal">{{ m(it.line_total) }}</b></div>
                  <span aria-hidden="true"></span>
                </div>
              </div>
            </template>
            <div class="bh add" data-testid="ao-this">＋ {{ t('ao.m.this') }} · {{ batchTitle((target.batches?.length ?? 1) + 1) }}</div>
          </template>
          <div v-for="l in lines" :key="l.key" class="order-line" :data-line-key="l.key"
            :class="{ 'line-drop-before': dropHint?.key === l.key && !dropHint.after, 'line-drop-after': dropHint?.key === l.key && dropHint.after }">
            <div class="line-row" :class="{ 'line-lifted': liftedKey === l.key }" data-testid="mo-line">
              <div class="line-product" :tabindex="lines.length > 1 ? 0 : undefined"
                :title="lines.length > 1 ? t('vo.reorder_line') : undefined"
                :aria-keyshortcuts="lines.length > 1 ? 'Alt+ArrowUp Alt+ArrowDown' : undefined"
                @keydown.alt.up.prevent="moveLineBy($event, l.key, -1)" @keydown.alt.down.prevent="moveLineBy($event, l.key, 1)">
                <div class="line-name">
                  <span v-if="l.item.code" class="line-code"><Transition name="option-text" appear appear-active-class="option-text-enter-active option-text-grow">
                    <span>{{ l.item.code }}</span>
                  </Transition></span>
                  <Transition name="option-text" appear appear-active-class="option-text-enter-active option-text-grow">
                    <b>{{ mn(l.item) }}</b>
                  </Transition>
                  <span v-if="missingChoices.get(l.key)" class="line-required" data-testid="mo-options-required">{{ t('required') }}</span>
                </div>
                <ItemRows :rows="lineOptionRows(l)" />
              </div>
              <div class="line-quantity">
                <span class="qty">
                  <button type="button" aria-label="−" @click="setQty(l, -1)">−</button>
                  <b data-testid="mo-qty">{{ l.qty }}</b>
                  <button type="button" aria-label="+" data-testid="mo-plus" @click="setQty(l, 1)">+</button>
                </span>
              </div>
              <div class="line-amount"><b class="line-subtotal"><ChangingAmount :value="unit(l) * l.qty" :currency="cur" /></b></div>
              <div class="line-controls">
                <button :id="'mo-line-toggle-' + l.key" type="button" class="line-toggle" data-testid="mo-line-toggle" :aria-label="t('vo.line_details')" :aria-expanded="detailKey === l.key"
                  :aria-controls="detailKey === l.key ? 'mo-line-detail-' + l.key : undefined"
                  @click="detailKey = detailKey === l.key ? 0 : l.key">
                  <span class="line-toggle-label">{{ t('vo.line_details') }}</span>
                  <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path d="m4 6 4 4 4-4" /></svg>
                </button>
                <button type="button" class="line-remove" :title="t('vo.remove')" :aria-label="t('vo.remove')" data-testid="mo-remove" @click="askRemoveLine(l)">
                  <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path d="m4 4 8 8m0-8-8 8" /></svg>
                </button>
              </div>
            </div>
            <Transition name="line-detail-slide" @before-enter="el => el.removeAttribute('inert')" @before-leave="el => el.setAttribute('inert', '')">
              <div v-if="detailKey === l.key" class="line-detail-fold">
                <div :id="'mo-line-detail-' + l.key" class="line-detail" data-testid="mo-line-detail">
                  <div class="line-detail-top">
                    <div class="line-unit"><span>{{ t('vo.col.price') }}</span>{{ m(unit(l)) }}</div>
                    <button v-if="hasSpecs(l.item)" type="button" class="btn small" data-testid="mo-edit-spec" @click="openSpecs(l)">{{ t('vo.spec_title') }}</button>
                  </div>
                  <LineChoiceGroup v-for="g in inlineGroups(l.item)" :key="g.id" data-testid="mo-option-group"
                    :open="l.openChoiceGroup === 'option-' + g.id" @update:open="setOpenChoiceGroup(l, 'option-' + g.id, $event)"
                    :title="mn(g)" :rule="rule(g.min_select, g.max_select)"
                    :choices="inlineOptionChoices(l, g)" :incomplete="groupCount(l, g) < g.min_select" :addon-search="searchesAddons(g)" :single-choice="isSingleChoice(g)"
                    @choose="chooseInlineOption(l, g, $event)" @add-from-search="chooseInlineOption(l, g, $event, true)">
                    <template v-if="!isSingleChoice(g)" #selected>
                      <TransitionGroup name="addon-row" @before-leave="el => el.setAttribute('inert', '')">
                        <div v-for="o in g.options.filter(o => l.picks[o.id])" :key="o.id" class="addon" data-testid="mo-addon">
                          <Transition name="option-text" appear>
                            <span :key="l.picks[o.id]" class="addon-name">{{ mn(o) }}</span>
                          </Transition>
                          <span class="qty sm">
                            <button type="button" aria-label="−" @click="setAddon(l, g, o, -1)">−</button>
                            <Transition name="option-text" appear>
                              <span :key="l.picks[o.id]" class="addon-qty-value">{{ l.picks[o.id] }}</span>
                            </Transition>
                            <button type="button" aria-label="+" :disabled="l.picks[o.id] >= 20" @click="setAddon(l, g, o, 1)">+</button>
                          </span>
                          <Transition name="option-text" appear>
                            <span :key="l.picks[o.id]" class="r addon-price">{{ addonAmount(o, l.picks[o.id]) }}</span>
                          </Transition>
                        </div>
                      </TransitionGroup>
                    </template>
                  </LineChoiceGroup>
                  <LineChoiceGroup v-for="g in inlineTags(l.item).filter(g => !g.free)" :key="g.id"
                    :open="l.openChoiceGroup === 'tag-' + g.id" @update:open="setOpenChoiceGroup(l, 'tag-' + g.id, $event)" :title="mn(g)"
                    :rule="tagRule(g)" :choices="inlineTagChoices(l, g)" :incomplete="missingChoices.get(l.key) === g" :addon-search="g.template_purpose === 'addon'"
                    :single-choice="!g.multi || g.max_select === 1"
                    @choose="l.tags = toggleTag(l.tags, g, $event)" @add-from-search="!l.tags.includes($event) && (l.tags = toggleTag(l.tags, g, $event))" />
                  <div class="line-note">
                    <div class="line-note-heading"><label :for="'mo-item-note-' + l.key">{{ t('vo.item_note') }}</label>
                      <span :id="'mo-item-note-hint-' + l.key">{{ t('vo.item_note_hint') }}</span></div>
                    <LineChoiceGroup v-for="g in inlineTags(l.item).filter(g => g.free)" :key="g.id" :title="t('ot.tags')"
                      :open="l.openChoiceGroup === 'tag-' + g.id" @update:open="setOpenChoiceGroup(l, 'tag-' + g.id, $event)"
                      :rule="tagRule(g)" :choices="inlineTagChoices(l, g)" :single-choice="!g.multi || g.max_select === 1" @choose="l.tags = toggleTag(l.tags, g, $event)" />
                    <NoteMemoryChips v-model="l.note" manage :mine="lineMine(l)" :max="noteMax(l.item)" data-testid="mo-item-mem" @manage="openMem(l.item)" />
                    <input :id="'mo-item-note-' + l.key" v-model="l.note" class="note-in" autocomplete="off" :placeholder="notePlaceholder(itemNote(l.item))" :maxlength="noteMax(l.item)"
                      :aria-describedby="'mo-item-note-hint-' + l.key"
                      data-testid="mo-note-in" @keydown.enter="noteEnter(l, $event)" />
                  </div>
                  <div class="line-actions">
                    <button type="button" class="btn small" data-testid="mo-copy-line" @click="copyLine(l)">
                      <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true"><rect x="8" y="8" width="12" height="12" rx="2" /><path d="M16 8V5a1 1 0 0 0-1-1H5a1 1 0 0 0-1 1v10a1 1 0 0 0 1 1h3" /></svg>
                      {{ t('vo.copy_line') }}
                    </button>
                  </div>
                </div>
              </div>
            </Transition>
          </div>
          <div v-for="(g, gi) in giftRows" :key="'g' + gi" class="line-row line-gift" data-testid="mo-gift">
            <div class="line-product"><span class="line-name"><span v-if="items.find(x => x.id === g.item_id)?.code" class="line-code">{{ items.find(x => x.id === g.item_id)?.code }}</span><span class="gift-tag">{{ t('gf.tag') }}</span><b>{{ pick(g.name, g.name_en) }}</b></span></div>
            <div class="line-quantity">×{{ g.qty }}</div>
            <div class="line-amount"><b class="line-subtotal">{{ m(0) }}</b></div>
            <span aria-hidden="true"></span>
          </div>
          <p v-if="!lines.length && !giftRows.length" class="line-grid-empty">{{ t('vo.empty') }}</p>
          <div class="line-grid-fill" aria-hidden="true" @mousemove="highlightBlankRow"></div>
        </div>
        <div class="foot order-summary">
          <div v-if="appendId" class="summary-main" data-testid="ao-bar">
            <dl class="summary-fees">
              <div><dt>{{ t('vo.count') }}</dt><dd>{{ count }}</dd></div>
              <div><dt>{{ t('ao.m.before') }}</dt><dd>{{ target ? m(target.totals.total) : '—' }}</dd></div>
              <div><dt>{{ t('ao.m.extra') }}</dt><dd data-testid="ao-extra">{{ aq ? '+' + m(aq.extra) : '—' }}</dd></div>
            </dl>
            <dl class="summary-total">
              <dt>{{ t('ao.m.after') }}</dt>
              <dd data-testid="ao-after"><ChangingAmount v-if="aq" :value="aq.after.total" :currency="cur" /><template v-else>—</template></dd>
            </dl>
            <span v-if="aq?.promo_up" class="tag summary-promo" data-testid="ao-promo-up">{{ t('ao.m.promo_up', { s: pick(aq.after.promotion_name, aq.after.promotion_name_en) }) }}</span>
          </div>
          <div v-else class="summary-main">
            <dl class="summary-fees">
              <div><dt>{{ t('vo.count') }}</dt><dd>{{ count }}</dd></div>
              <div><dt>{{ t('vo.packaging') }}</dt><dd>{{ totals ? m(totals.packaging_fee) : '—' }}</dd></div>
              <div v-for="offer in summaryOffers" :key="offer.key">
                <dt :class="{ 'summary-fee-label': offer.key === 'fee' }">
                  {{ offer.label }}
                  <SummaryDiscountTip v-if="offer.key === 'fee' && offer.discounted && offer.name" id="mo-discount-name-fee" :name="offer.name" />
                </dt>
                <dd class="summary-offer" :data-testid="'mo-summary-' + offer.key">
                  <del v-if="offer.original" class="summary-fee-original">{{ offer.original }}</del>
                  <span :class="{ 'summary-discount': offer.discounted }">{{ offer.value }}</span>
                  <SummaryDiscountTip v-if="offer.key === 'discount' && offer.discounted && offer.name" id="mo-discount-name-discount" :name="offer.name" />
                </dd>
              </div>
              <div v-if="totals?.staff_discount || totals?.round_off" data-testid="mo-adj-amt">
                <dt>{{ t('ck.staff_disc') }}</dt>
                <dd class="summary-discount">−{{ m((totals.staff_discount ?? 0) + (totals.round_off ?? 0)) }}</dd>
              </div>
              <template v-if="creditNow > 0">
                <div data-testid="mo-sum-credit"><dt>{{ t('bf.balance') }}</dt><dd class="summary-discount">−{{ m(creditNow) }}</dd></div>
                <div data-testid="mo-sum-collect"><dt>{{ t(service === 'delivery' ? 'bf.mo.rider' : 'bf.mo.counter') }}</dt><dd>{{ m(collect ?? 0) }}</dd></div>
              </template>
              <div v-else-if="creditWanted" data-testid="mo-sum-pending"><dt>{{ t('bf.pending', { s: '' }) }}</dt>
                <dd>{{ m(creditWanted) }}</dd></div>
            </dl>
            <dl class="summary-total">
              <dt>{{ t('vo.total') }}</dt>
              <dd data-testid="mo-total"><ChangingAmount v-if="total != null" :value="total" :currency="cur" /><template v-else>—</template></dd>
            </dl>
          </div>
          <div v-if="quoteError" class="qerr" data-testid="mo-quote-error">{{ quoteError }}</div>
          <div v-if="!appendId || target" class="summary-customer">
            <dl class="summary-customer-fields">
              <div v-if="brandName" class="summary-brand" data-testid="mo-sum-brand"><dt>{{ t('br.pick') }}</dt>
                <dd><i class="brand-dot" :style="{ background: brand?.color }"></i>{{ brandName }}</dd></div>
              <div><dt>{{ t('vo.f.member') }}</dt><dd>{{ summaryContact.no ? pad(summaryContact.no) : '—' }}<template v-if="!appendId && f.status === 'temp'">（{{ t('vo.temp') }}）</template></dd></div>
              <div><dt>{{ t('vo.f.name') }}</dt><dd>{{ summaryContact.name || '—' }}</dd></div>
              <div><dt>{{ t('vo.f.phone') }}</dt><dd>{{ summaryContact.phone || '—' }}</dd></div>
              <div class="summary-address">
                <dt>{{ t('vo.f.address') }}</dt>
                <dd>{{ summaryAddress }}</dd>
              </div>
            </dl>
            <button v-if="!appendId" class="btn summary-copy" type="button" :disabled="!lines.length" data-testid="mo-copy-pic" @click="copyDraft">
              <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                <rect x="8" y="8" width="12" height="12" rx="2" /><path d="M16 8V5a1 1 0 0 0-1-1H5a1 1 0 0 0-1 1v10a1 1 0 0 0 1 1h3" />
              </svg>{{ t('vo.copy_pic') }}
            </button>
          </div>
        </div>
      </section>

      <!-- the member, the address, the dish search -->
      <section class="panel">
        <div class="pscroll">
          <div v-if="brandName" class="form-group brand-group">
            <BrandSeg v-model="brandPick" :brands="deliveryBrands()" data-testid="mo-brands" @update:model-value="brandClicked()" />
          </div>
          <div v-if="appendId" class="form-group">
            <div class="memberbox" data-testid="ao-ro">
              <div class="row between"><b>{{ target?.public_no }} · {{ target ? t(target.service_type) : '' }}</b>
                <span v-if="target?.member_no" class="muted">#{{ pad(target.member_no) }}</span></div>
              <div>{{ target?.customer_name }} · {{ shopPhone(target?.contact_phone || target?.customer_phone) }}</div>
              <div v-if="target?.service_type === 'delivery'"><AddrText :o="target" /></div>
              <div v-if="target?.service_type === 'delivery'" class="small">{{ t('vo.delivery_fee') }}: {{ t('ao.m.fee_same', { s: target.totals.delivery_fee ? m(target.totals.delivery_fee) : t('vo.free') }) }}</div>
              <div class="muted small">{{ t('ao.m.ro') }}</div>
            </div>
            <div class="sec top"><span class="k">{{ t('ao.m.round_tags') }}</span>
              <div class="srcs"><button v-for="r in roundPresets" :key="r" :class="{ on: roundTags.includes(r) }" data-testid="ao-round" @click="toggleRound(r)">{{ r }}</button></div></div>
          </div>
          <template v-else>
            <div class="form-group">
              <div class="sec">
                <label class="k" for="mo-member-id">{{ t('vo.member_id') }}</label>
                <div class="member-lookup grow rel">
                  <div class="inp member-field" :class="{ ro: f.no }">
                    <input data-help="mo-member" id="mo-member-id" ref="memberInput" v-model="memberQ" data-testid="mo-member" autocomplete="off" :placeholder="t('vo.member_ph')"
                      :readonly="!!f.no || creatingMember" @keydown="memberKey" @focus="memberFocus" @blur="memberBlur" />
                    <button v-if="f.no" type="button" class="member-clear" data-testid="mo-clear-member" :disabled="placing"
                      :aria-label="`${t('clear')} · ${t('vo.member_id')}`" @click="next">×</button>
                  </div>
                  <button data-help="mo-new-member" type="button" class="btn panel-action accent-action" data-testid="mo-new-member" :disabled="!!f.no || creatingMember" @click="newMember">{{ t('vo.new_member') }}</button>
                  <div v-if="memberOpen && memberQ" class="drop">
                    <div v-for="(x, i) in memberHits" :key="x.id" class="it" :class="{ on: i === memberAt }" @mousedown.prevent="findMember(x.no)">
                      <em>{{ pad(x.no) }}</em>　{{ x.name }}　{{ x.phone }}<span class="grow"></span><span v-if="x.status === 'temp'" class="tag warn">{{ t('vo.temp') }}</span>
                    </div>
                    <div v-if="!memberHits.length" class="it muted">{{ t('vo.no_match') }}</div>
                    <div class="hint">{{ brandName ? t('vo.lookup_hint_brand', { brand: brandName }) : t('vo.lookup_hint') }}</div>
                  </div>
                </div>
              </div>
              <div v-if="f.status === 'temp'" class="memberbox temp" data-testid="mo-temp">
                <div class="row between"><span class="row"><b>#{{ pad(f.no) }}</b><span class="tag warn">{{ t('vo.temp') }}</span></span>
                  <span class="muted small">⏱ {{ t('vo.temp_left', { n: minutesLeft }) }}</span></div>
                <div class="muted small">{{ t('vo.temp_hint') }}</div>
              </div>
              <div v-else-if="f.no" class="memberbox" data-testid="mo-found">
                <!-- the balance beside the number; no "found" tag, last visit or usual dishes (brian 2026-12-29, 2027-01-02).
                     The sum alone, so it stays on that line: cash and bonus are in the records it opens -->
                <div class="row wrap"><b>#{{ pad(f.no) }} {{ f.name }}</b>
                  <template v-if="balShown && bal">
                    <button v-if="can('wallet.view')" type="button" class="small balline" data-testid="mo-balance" :title="balanceLine(bal, cur)" @mousedown.prevent @click="openBalance">{{ t('bf.m.balance', { s: m(bal.balance) }) }}<span aria-hidden="true">›</span></button>
                    <div v-else class="small balline" data-testid="mo-balance">{{ balanceLine(bal, cur) }}</div>
                  </template>
                  <ShopLevel :lv="memberLv" /></div>
                <div v-if="stats" class="stats"><span class="k">{{ t('vo.stats') }}</span><span>{{ t('vo.week') }} <b>{{ stats.week }}</b></span>
                  <span>{{ t('vo.month') }} <b>{{ stats.month }}</b></span><span>{{ t('vo.quarter') }} <b>{{ stats.quarter }}</b></span>
                  <span class="muted small">{{ t('vo.spent', { s: m(stats.spent) }) }}</span>
                  <FailRecordTag :record="stats.failed" :tz="store?.branch.timezone" /></div>
              </div>
              <div v-else-if="memberMsg !== 'multiple'" class="member-hint muted small" :class="{ red: memberMsg === 'not_found' }" role="status" data-testid="mo-member-hint">
                {{ memberHint }}</div>
              <div v-if="memberMsg === 'multiple'" class="member-hint muted small" role="status">{{ t('vo.member_multiple') }}</div>

              <div class="sec"><span class="k">{{ t('vo.phone') }} <i class="req">*</i></span>
                <PhoneInput ref="phoneBox" v-model="f.phone" class="mo-pinp" required :country="store?.branch.country_code || 'PH'" :first="store?.branch.country_code"
                  :label="t('vo.phone')" testid="mo-phone" :input-attrs="{ autocomplete: 'off' }" @result="r => phoneOk = !!r && !r.error" /></div>
              <!-- a found member has it on their card above -->
              <div v-if="balShown && bal && !(f.no && f.status !== 'temp')" class="sec"><span class="k"></span>
                <button v-if="can('wallet.view')" type="button" class="small balline" data-testid="mo-balance" :title="t('sc.p.entries')" @mousedown.prevent @click="openBalance">{{ balanceLine(bal, cur) }}<span aria-hidden="true">›</span></button>
                <div v-else class="small balline" data-testid="mo-balance">{{ balanceLine(bal, cur) }}</div></div>
              <div v-if="phoneAccount" class="sec"><span class="k"></span><div class="small acctc" data-testid="mo-phone-account">ⓘ {{ t('vo.phone_account') }}</div></div>
              <div class="sec"><span class="k">{{ t('vo.name') }}</span><input v-model="f.name" class="inp" data-testid="mo-name" autocomplete="off" maxlength="80" :placeholder="t('vo.name_ph')" /></div>
              <div class="sec"><span class="k">{{ t('vo.source') }} <i class="req">*</i></span>
                <div class="srcs"><button v-for="s in SOURCES" :key="s" type="button" :class="{ on: f.source === s }" :aria-pressed="f.source === s"
                  :data-testid="'mo-src-' + s" @click="f.source = f.source === s ? '' : s">{{ t('vo.src.' + s) }}</button></div></div>
              <div class="sec"><span class="k">{{ t('vo.contact') }}</span><input v-model="f.contact" class="inp" autocomplete="off" maxlength="80" :placeholder="t('vo.contact_ph')" /></div>
            </div>

            <div class="form-group address-group">
              <div class="sec"><span class="k">{{ t('vo.address') }} <i v-if="service === 'delivery'" class="req">*</i></span>
                <div class="btnrow">
                  <button data-help="mo-map" class="btn panel-action accent-action" :disabled="service === 'pickup'" data-testid="mo-map" @click="openMap">
                    <svg viewBox="0 0 16 16" class="pin-icon" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.3">
                      <path d="M12.5 6.5c0 3-4.5 6.5-4.5 6.5S3.5 9.5 3.5 6.5a4.5 4.5 0 1 1 9 0Z" /><circle cx="8" cy="6.5" r="1.5" />
                    </svg>{{ t('mad.find_map') }}
                  </button>
                  <button data-help="mo-fee" type="button" class="btn panel-action" :class="{ on: feeOverride != null }" :disabled="service === 'pickup'" aria-haspopup="dialog" data-testid="mo-fee" @click="adjustFee">{{ t('vo.fee_adjust') }}</button>
                  <button data-help="mo-pickup" class="btn panel-action" :class="{ on: service === 'pickup' }" data-testid="mo-pickup"
                    @click="service = service === 'pickup' ? 'delivery' : 'pickup'">{{ service === 'pickup' ? t('vo.delivery') : t('vo.pickup') }}</button>
                  <button data-help="mo-scripts" class="btn panel-action" aria-haspopup="dialog" data-testid="mo-scripts" @click="openScripts">{{ t('vo.scripts') }}</button>
                </div>
              </div>
              <template v-if="service === 'delivery'">
                <div class="sec"><span class="k"></span>
                  <div class="chips">
                    <span class="chip-pair">{{ t('vo.zone') }}
                      <select v-if="listMode" v-model="zoneId" class="zsel" data-testid="mo-zone" autocomplete="off">
                        <option :value="null">{{ t('vo.unknown') }}</option>
                        <option v-for="z in store?.zones ?? []" :key="z.id" :value="z.id">{{ mn(z) }} · {{ m(z.fee) }}</option>
                      </select>
                      <ZoneTag v-else-if="deliveryZoneName" :name="deliveryZoneName" :color="deliveryZoneColor" data-testid="mo-zone" />
                      <span v-else class="tag" data-testid="mo-zone">{{ t('vo.unknown') }}</span>
                    </span>
                    <span class="chip-pair">{{ t('vo.delivery_fee') }}
                      <span class="tag" data-testid="mo-address-fee">{{ feeText }}<template v-if="feeOverride != null"> · {{ t('vo.fee_set') }}</template></span>
                    </span>
                    <span v-if="promo" class="chip-pair">{{ t('vo.promo') }} <span class="tag bad">{{ promo }}</span></span>
                  </div>
                </div>
                <div class="sec"><span class="k kt"></span>
                  <div class="grow stack0">
                    <div class="addrbox">
                      <textarea data-help="mo-address" ref="addrBox" v-model="f.line" class="inp ta" rows="3" data-testid="mo-address" autocomplete="off" maxlength="300" :placeholder="t('vo.addr_ph')"
                        @input="lineInput" @focus="loadHints" @blur="closeHints" @keydown="addrKey" @paste="addrPaste"></textarea>
                      <a class="btn addrview" :class="{ off: f.lat == null }" data-testid="mo-view" target="_blank" rel="noopener"
                        :href="viewLink(f.lat, f.lng, f.placeId) || undefined" :title="f.lat == null ? t('vo.view_none') : t('vo.view_hint')"
                        @mousedown.prevent @click="f.lat == null && $event.preventDefault()">
                        <span class="search-icon" aria-hidden="true"></span>{{ t('vo.view_short') }}
                      </a>
                      <UnitMark v-if="uspan" :box="addrBox" :text="f.line" :from="uspan.from" :to="uspan.to" :spans="uspan.spans" :title="t('mad.unit_mark')" @cancel="notUnit()" />
                      <!-- mousedown anywhere in it (its scroll bar too) leaves the address box focused, or the list would close -->
                      <div v-if="hintsOpen && (rows.length || gq.weak)" ref="dropBox" class="drop" data-testid="mo-hints" @scroll.passive="dropScroll" @mousedown.prevent>
                        <template v-for="(r, i) in rows" :key="i">
                          <div v-if="r.k === 'hint' && r.head" class="grp">{{ r.head }}</div>
                          <template v-if="r.k === 'google' && r.first">
                            <div v-if="gq.weak" class="weak" data-testid="mo-weak">⚠ {{ t('vo.more_weak') }}</div>
                            <!-- Google's rule for its places shown without a map: these words, not translated, 12px at least, apart from our own -->
                            <div class="gsep" :class="{ alone: i === 0 }" data-testid="mo-google-by"><span translate="no">Google Maps</span></div>
                          </template>
                          <div v-if="r.k === 'hint'" class="it" :class="{ on: i === hintAt, off: hintOut(r.h) }" :data-kind="r.h.kind" data-testid="mo-hint"
                            @mousedown.prevent="pickRow(r)" @mouseenter="hover(i)">
                            <span class="grow gplace">
                              <span v-if="r.h.place_name"><b>{{ hintParts(r.h).name }}</b><span v-if="r.h.unit" class="muted">，{{ r.h.unit }}</span></span>
                              <span v-else>{{ r.h.line }}<span v-if="r.h.unit" class="muted">，{{ r.h.unit }}</span></span>
                              <span v-if="r.h.place_name && hintParts(r.h).street" class="muted small">{{ hintParts(r.h).street }}</span>
                              <!-- how far, which area, how often, and who put the pin there (§10) -->
                              <span class="hmeta" data-testid="mo-hint-meta">
                                <span v-for="(x, j) in hintFacts(r.h)" :key="j" :data-testid="x.id"><ZoneTag v-if="x.zone != null" :name="x.text" :color="x.zone" /><template v-else>{{ x.text }}</template></span>
                                <span v-if="pinTag(r.h.pin)" class="tag" :class="pinTag(r.h.pin)!.tone" data-testid="mo-hint-pin">{{ t(pinTag(r.h.pin)!.key) }}</span>
                              </span>
                              <span v-if="r.h.drop_m != null" class="hdrop" data-testid="mo-hint-drop">⚠ {{ t('mad.drop', { d: fmtDist(r.h.drop_m) }) }}
                                <button type="button" class="btn link small" data-testid="mo-use-drop" @mousedown.prevent.stop="useDrop(r.h)">{{ t('mad.use_drop') }}</button></span>
                            </span>
                            <a v-if="r.h.lat != null" class="look" :href="viewLink(r.h.lat, r.h.lng, r.h.place_id)" target="_blank" rel="noopener"
                              @mousedown.stop @click.stop>{{ t('vo.view_short') }}</a>
                          </div>
                          <div v-else class="it" :class="{ on: i === hintAt }" data-testid="mo-google" @mousedown.prevent="pickRow(r)" @mouseenter="hover(i)">
                            <span class="grow gplace"><b>{{ r.p.label }}</b><span v-if="r.p.detail" class="muted small">{{ r.p.detail }}</span></span>
                          </div>
                        </template>
                        <div v-if="gq.weak && !gq.list.length" class="weak" data-testid="mo-weak">⚠ {{ t('vo.more_weak') }}</div>
                        <div class="hint row between">{{ t('vo.hints_map') }}
                          <button v-if="!listMode" type="button" class="btn link small" data-testid="mo-not-these" @mousedown.prevent="notThese">{{ t('mad.not_these') }}</button></div>
                      </div>
                    </div>
                    <div v-if="pasting" class="small muted" data-testid="mo-link-opening">{{ t('mad.reading') }}</div>
                    <div v-if="newAddr && !pasting" class="newc" data-testid="mo-new-addr">
                      <b class="nc-h">⚠ {{ t('mad.new_title') }}</b>
                      <button v-if="chatLoc" type="button" class="btn primary small nc-chat" data-testid="mo-use-chat" @click="useChat">📍 {{ t('mad.use_chat', { n: chatAgo }) }}</button>
                      <div class="nc-acts">
                        <button type="button" class="btn small" :class="{ primary: !chatLoc }" data-testid="mo-new-map" @click="openMap">🗺 {{ t('mad.find_map') }}</button>
                      </div>
                      <div class="small nc-hint">{{ t('mad.paste_hint') }}</div>
                    </div>
                    <div v-else-if="f.lat != null && f.lng != null" class="small pinline" :class="tooFar || outZone ? 'red' : 'okc'" data-testid="mo-pinned" :data-pin="f.pin">
                      <template v-if="tooFar && fromShop != null">⚠ {{ t('mad.far', { d: fmtDist(fromShop) }) }}</template>
                      <template v-else-if="outZone">⚠ {{ t('mad.out_fee') }}</template>
                      <template v-else-if="f.pin === 'compound' && building">📍 {{ t('mad.pinned_compound', { b: building }) }}</template>
                      <span v-else-if="pastedMember" data-testid="mo-member-saved">📍 {{ t('mad.member_saved', { no: pad(pastedMember) }) }}</span>
                      <template v-else>📍 {{ t('vo.pinned') }}</template>
                    </div>
                    <label class="inp" :class="{ ask: askUnit }"><input v-model="f.unit" autocomplete="off" maxlength="100" :placeholder="t('vo.unit_ph')" data-testid="mo-unit" @blur="unitDone" />
                      <i v-if="unitGot" class="got" data-testid="mo-unit-got">{{ t('mad.unit_got') }}</i></label>
                    <div v-if="askUnit" class="small askc" data-testid="mo-unit-ask">{{ t('vo.unit_ask') }}</div>
                    <div v-if="f.lat == null && !newAddr && !listMode" class="small muted">{{ t('vo.not_pinned') }}</div>
                  </div>
                </div>
              </template>
            </div>
            <div class="form-group">
              <div class="sec"><span class="k">{{ t('vo.member_note') }}</span><input v-model="f.note" class="inp" autocomplete="off" maxlength="300" :placeholder="t('vo.member_note_ph')" /></div>
              <div v-if="f.status === 'temp'" class="sec"><span class="k"></span>
                <button class="btn grow" data-testid="mo-save-member" @click="saveMember">{{ saved ? '✓ ' + t('vo.member_saved') : t('vo.save_member') }}</button></div>
              <div class="sec"><span class="k">{{ t('vo.when') }}</span>
                <select v-model="when" class="inp" autocomplete="off">
                  <option value="">{{ service === 'pickup' ? t('vo.asap_pickup') : t('vo.asap') }}</option>
                  <option v-for="s in store?.slots ?? []" :key="s" :value="s">{{ whenText(s, store?.branch.timezone) }}</option>
                </select>
                <span class="k auto">{{ t('vo.pay') }}</span>
                <select v-model="paySel" class="inp" data-testid="mo-pay" autocomplete="off">
                  <option v-if="bal && bal.balance > 0 && !appendId" :value="-1">{{ t(service === 'pickup' ? 'bf.mo.pay_first_store' : 'bf.mo.pay_first_cod') }}</option>
                  <option :value="0">{{ t(service === 'pickup' ? 'ck.pay_store' : 'ck.cod') }}</option>
                  <option v-for="c in payOpts?.channels ?? []" :key="c.id" :value="c.id">{{ t('ck.paid_online') }} · {{ channelName(c) }}</option>
                </select>
              </div>
              <div v-if="creditOn" class="sec top" data-testid="mo-credit"><span class="k">{{ t('bf.mo.ok') }}</span>
                <div class="grow credit-ok">
                  <select v-model="code.how" class="inp" data-testid="mo-credit-how" autocomplete="off" :aria-label="t('bf.mo.ok')">
                    <option value="code">{{ t('bf.how.code') }}</option>
                    <option value="pay">{{ t('bf.how.pay') }}</option>
                    <option v-if="bal?.auto_cap" value="auto">{{ t('bf.how.auto', { s: m(bal.auto_cap) }) }}</option>
                  </select>
                  <div v-if="code.how === 'code'" class="row wrap">
                    <button class="btn small" type="button" data-testid="mo-credit-send" :disabled="code.sending || code.later" @click="sendCode">{{ t(code.id ? 'sc.r.resend' : 'sc.r.send') }}</button>
                    <input v-model="code.digits" class="inp credit-code" inputmode="numeric" maxlength="6" autocomplete="off" data-testid="mo-credit-code"
                      :placeholder="t('sc.r.code')" :aria-label="t('sc.r.code')" :disabled="code.later" />
                    <label class="small row"><input v-model="code.later" type="checkbox" autocomplete="off" data-testid="mo-credit-later" /> {{ t('bf.mo.later') }}</label>
                  </div>
                  <div v-else-if="code.how === 'pay'" class="row wrap">
                    <input v-model="code.pay" class="inp credit-code" inputmode="numeric" maxlength="6" autocomplete="off" data-testid="mo-credit-paycode"
                      :placeholder="t('bf.how.pay_ph')" :aria-label="t('bf.how.pay_ph')" />
                    <span class="muted small">{{ t('bf.how.pay_hint') }}</span>
                  </div>
                  <div v-else class="muted small" data-testid="mo-credit-auto">{{ t('bf.how.auto_line', { s: m(bal?.auto_cap ?? 0) }) }}</div>
                  <div v-if="code.how === 'code' && code.sentTo" class="muted small" data-testid="mo-credit-sent">{{ t('sc.r.sent', { p: code.sentTo }) }}</div>
                  <div v-if="code.error" class="red small" role="alert" data-testid="mo-credit-error">{{ code.error }}</div>
                </div>
              </div>
              <div v-if="service === 'delivery' && !payChannel && quote && (collect ?? 0) > 0" class="sec"><span class="k">{{ t('cc.tender_staff') }}</span>
                <select v-model.number="tender" class="inp" data-testid="mo-tender" autocomplete="off">
                  <option :value="0">{{ t('cc.none') }}</option>
                  <option :value="collect">{{ t('cc.exact', { s: m(collect ?? 0) }) }}</option>
                  <option v-for="v in tenderKeys" :key="v" :value="v">{{ m(v) }}</option>
                </select>
              </div>
              <div v-if="changeWays.length && changeWay" class="sec top" data-testid="mo-change" :data-change="tenderChange"><span class="k">{{ t('zl.mo.label', { s: m(tenderChange) }) }}</span>
                <div class="grow mo-change">
                  <div class="mo-cways">
                    <button v-for="c in changeWays" :key="c.to" type="button" class="mo-cway" :class="{ on: changeWay.to === c.to }" :disabled="!!c.err"
                      :data-testid="'mo-change-' + c.to" :data-store="c.store" :data-back="c.back" @click="changeTo = c.to">
                      {{ c.to === 'cash' ? t('zl.mo.cash') : c.to === 'credit' ? t('zl.mo.credit') : t('zl.mo.notes', { b: m(wayOut('notes', tenderChange, quote?.change).back) }) }}</button>
                  </div>
                  <div v-for="c in changeWays.filter(x => x.err)" :key="c.to" class="muted small" data-testid="mo-change-why">{{ planError(c, cur) }}</div>
                  <div v-if="changeWay.store" class="small mo-csum" data-testid="mo-change-sum">
                    {{ changeWay.back ? t('zl.mo.sum_notes', { p: phoneE164, b: m(changeWay.back), s: m(changeWay.store) }) : t('zl.mo.sum', { p: phoneE164, s: m(changeWay.store) }) }}</div>
                  <div v-else class="muted small" data-testid="mo-change-sum">{{ t('zl.mo.sum_cash', { s: m(tenderChange) }) }}</div>
                </div>
              </div>
              <div v-else-if="changeNeedsPhone" class="sec"><span class="k"></span><span class="muted small" data-testid="mo-change-phone">{{ t('zl.mo.need_phone') }}</span></div>
              <div class="sec"><span class="k">{{ t('ck.adj') }}</span>
                <button data-help="mo-adj" class="inp adjbtn" :class="{ set: !!adjust }" data-testid="mo-adj" @click="openAdjust"><span>{{ adjLabel }}</span><span class="field-chevron" aria-hidden="true"></span></button>
              </div>
              <div v-if="approvedNote && adjust" class="sec"><span class="k"></span><span class="muted small">{{ approvedNote }}</span></div>
              <div class="sec"><span class="k">{{ t('vo.order_note') }}</span><input v-model="orderNote" class="inp" autocomplete="off" maxlength="300" :placeholder="t('vo.order_note_ph')" /></div>
              <div v-if="manualNotes.length" class="sec top"><span class="k"></span>
                <NotePicker v-model="orderTags" class="grow" :groups="manualNotes" data-testid="mo-order-notes" /></div>
              <div v-if="orderMine.length" class="sec top" data-testid="mo-order-mem"><span class="k"></span>
                <NoteMemoryChips v-model="orderNote" class="grow" manage :mine="orderMine" :max="300" @manage="openMem(null)" /></div>
              <div class="sec"><span class="k">{{ t('vo.staff_note') }}</span><input v-model="staffNote" class="inp" autocomplete="off" maxlength="300" data-testid="mo-staff-note" :placeholder="t('vo.staff_note_ph')" /></div>
              <div v-if="innerMine.length" class="sec top" data-testid="mo-staff-mem"><span class="k"></span>
                <NoteMemoryChips v-model="staffNote" class="grow" manage :mine="innerMine" :max="300" @manage="openMem(null)" /></div>
            </div>
          </template>
          <div class="form-group pick-area">
            <div class="sec pick"><label class="k" for="mo-item-search">{{ t('vo.pick') }}</label>
              <div class="pick-field grow rel">
                <span class="search-icon" aria-hidden="true"></span>
                <input id="mo-item-search" ref="pickInput" v-model="pickQ" class="inp" data-testid="mo-pick" :placeholder="t('promo.dish_search')"
                  autocomplete="off" @keydown="pickKey" @focus="pickFocus" @blur="pickBlur" />
                <div v-if="pickOpen && pickQ.trim()" class="drop" data-testid="mo-pick-drop">
                  <div v-for="(it, i) in hits" :key="it.id" class="it" :class="{ on: i === pickAt, off: it.sold_out }" @mousedown.prevent="choose(it)">
                    <em>{{ it.code }}</em> {{ mn(it) }}<span v-if="it.base_name" class="muted small" data-testid="mo-pick-base">（{{ it.base_name }}）</span><span class="grow"></span>
                    <span v-if="it.sold_out" class="tag">{{ mayForce(it) ? t('kc.force.tag') : t('vo.sold_out') }}</span>{{ m(it.price) }}
                  </div>
                  <div v-if="!hits.length" class="it muted">{{ t('vo.no_match') }}</div>
                </div>
              </div>
            </div>
            <div class="muted small pickhint">{{ t('vo.pick_hint') }}</div>
          </div>
        </div>
        <div class="confirmbar">
          <div v-if="error || optionError" class="banner bad" data-testid="mo-error">{{ error || optionError }}</div>
          <div v-if="force" class="banner warn small" data-testid="mo-forced">{{ t('kc.force.on') }}</div>
          <div v-if="dropped && !appendId" class="banner warn small row between" role="status" data-testid="mo-dropped">
            <span>{{ t('vo.brand_dropped', dropped) }}</span><button class="btn small" :aria-label="t('close')" @click="dropped = null">✕</button></div>
          <label v-if="!appendId" class="row small"><input v-model="accept" type="checkbox" /> {{ t('vo.accept') }}</label>
          <button v-if="appendId" class="btn primary confirm" data-testid="ao-place" :disabled="placing || !target?.addon?.open" @click="place">
            {{ placing ? t('vo.placing') : t('ao.m.confirm', { s: m(extra) }) }}</button>
          <button data-help="mo-place" v-else class="btn primary confirm" data-testid="mo-place" :disabled="placing" @click="place">
            {{ placing ? t('vo.placing') : creditNow > 0 ? (collect ? t(service === 'delivery' ? 'bf.mo.confirm_rider' : 'bf.mo.confirm_counter', { s: m(collect) }) : t('bf.mo.confirm_paid'))
              : brandName ? t('vo.confirm_brand', { brand: brandName, s: total != null ? m(total) : '—' }) : t('vo.confirm', { s: total != null ? m(total) : '—' }) }}</button>
        </div>
      </section>

    </div>

    <dialog v-if="scriptsOpen" ref="scriptsDialog" class="huashu" aria-labelledby="mo-scripts-title" data-testid="mo-scripts-dialog" @close="closeScripts">
      <header class="huashu-head">
        <h2 id="mo-scripts-title">{{ t('vo.scripts_title') }}</h2>
        <button v-if="!scriptsEditing" type="button" class="btn small" @click="editScripts">{{ t('vo.scripts_edit') }}</button>
        <button type="button" class="btn small huashu-close" :aria-label="t('close')" autofocus @click="scriptsDialog?.close()">×</button>
      </header>
      <div class="huashu-body">
        <template v-if="scriptsEditing">
          <textarea ref="scriptsEditor" v-model="scriptsText" class="huashu-editor" rows="6" autocomplete="off" :aria-label="t('vo.scripts_edit')" aria-describedby="mo-scripts-hint"></textarea>
          <div id="mo-scripts-hint" class="muted small">{{ t('vo.scripts_hint') }}</div>
        </template>
        <template v-else>
          <button v-for="(s, i) in scriptList" :key="i" type="button" class="huashu-reply" @click="copyScript(s)">{{ s }}</button>
        </template>
      </div>
      <footer v-if="scriptsEditing" class="huashu-foot">
        <button type="button" class="btn small" @click="scriptsEditing = false">{{ t('vo.cancel') }}</button>
        <button type="button" class="btn small primary" @click="saveScripts">{{ t('vo.save') }}</button>
      </footer>
    </dialog>

    <dialog v-if="specDraft" ref="specDialog" class="spec-dialog" data-testid="mo-spec" aria-labelledby="mo-spec-title"
      @close="closeSpecs" @click.self="specDialog?.close()">
      <header class="sheet-head spec-dialog-head">
        <b id="mo-spec-title">{{ t('vo.spec_title') }} · {{ mn(specDraft.line.item) }}</b>
        <button type="button" class="btn small" :aria-label="t('vo.cancel')" @click="specDialog?.close()">✕</button>
      </header>
      <div class="sheet-body">
        <div v-for="g in specGroups(specDraft.line.item)" :key="g.id" class="line-option-group" data-testid="mo-spec-group">
          <div class="line-option-head"><b>{{ mn(g) }}</b>
            <span :class="{ red: groupCount(specDraft.line, g) < g.min_select }">{{ rule(g.min_select, g.max_select) }}</span></div>
          <div class="line-option-chips">
            <button v-for="o in g.options" :key="o.id" type="button" class="chip" :class="{ on: specDraft.line.picks[o.id] }"
              :aria-pressed="!!specDraft.line.picks[o.id]" :disabled="!specDraft.line.picks[o.id] && ((o.sold_out && !mayForce(o)) || (!isSingleChoice(g) && groupCount(specDraft.line, g) >= g.max_select))"
              @click="toggleLineOption(specDraft.line, g, o)">
              {{ mn(o) }}<template v-if="o.price_delta"> {{ o.price_delta > 0 ? '+' : '' }}{{ m(o.price_delta) }}</template>
              <template v-if="o.sold_out"> · {{ mayForce(o) ? t('kc.force.tag') : t('vo.sold_out') }}</template>
            </button>
          </div>
        </div>
        <NotePicker v-if="specTags(specDraft.line.item).length" v-model="specDraft.line.tags" :groups="specTags(specDraft.line.item)" />
      </div>
      <footer class="sheet-foot">
        <button type="button" class="btn primary spec-confirm" data-testid="mo-spec-add" :disabled="!!specMissing" @click="saveSpecs">
          {{ t(specDraft.adding ? 'vo.spec_add' : 'vo.save') }}
        </button>
      </footer>
    </dialog>

    <dialog ref="removeLineDialog" class="spec-dialog remove-line-dialog" data-testid="mo-remove-dialog"
      aria-labelledby="mo-remove-title" aria-describedby="mo-remove-question" @close="finishRemoveLine"
      @click.self="removeLineDialog?.close('cancel')" @keydown.enter.self.prevent="removeLineDialog?.close('remove')">
      <form method="dialog">
        <header class="sheet-head"><b id="mo-remove-title">{{ t('vo.remove_title') }}</b></header>
        <div id="mo-remove-question" class="sheet-body">{{ pendingRemoval ? t('vo.remove_confirm', { name: mn(pendingRemoval.item) }) : '' }}</div>
        <footer class="sheet-foot remove-line-actions">
          <button type="submit" class="btn" value="cancel" data-testid="mo-remove-cancel">{{ t('vo.cancel') }}</button>
          <button type="submit" class="btn primary" value="remove" autofocus data-testid="mo-remove-confirm">{{ t('vo.remove') }}</button>
        </footer>
      </form>
    </dialog>

    <dialog ref="feeDialog" class="spec-dialog fee-dialog" data-testid="mo-fee-dialog" aria-labelledby="mo-fee-title" @click.self="feeDialog?.close()">
      <form @submit.prevent="saveFee">
        <header class="sheet-head"><b id="mo-fee-title">{{ t('vo.fee_adjust') }}</b></header>
        <div class="sheet-body">
          <label for="mo-fee-amount">{{ t('vo.delivery_fee') }} · {{ cur }}</label>
          <input id="mo-fee-amount" v-model="feeDraft" class="inp" type="text" inputmode="decimal" autocomplete="off" autofocus data-testid="mo-fee-amount"
            :aria-invalid="feeInvalid" aria-describedby="mo-fee-hint" @input="feeInvalid = false" />
          <span id="mo-fee-hint" class="small muted">{{ t('vo.fee_prompt') }}</span>
          <span v-if="feeInvalid" class="small red" role="alert">{{ t('vo.fee_invalid') }}</span>
        </div>
        <footer class="sheet-foot fee-dialog-actions">
          <button type="button" class="btn" @click="feeDialog?.close()">{{ t('vo.cancel') }}</button>
          <button type="submit" class="btn primary" data-testid="mo-fee-save">{{ t('vo.save') }}</button>
        </footer>
      </form>
    </dialog>

    <AdjustSheet v-if="adjOpen" autocomplete="off" :currency="cur" :reasons="payOpts?.reasons" :initial="adjust" :bottom="isNarrow()" :preview="previewAdj"
      @close="adjOpen = false" @apply="setAdjust" />
    <CustomerBalanceSheet v-if="balOpen && bal" :bid="bid" :balance="bal" :currency="cur" :timezone="store?.branch.timezone ?? 'UTC'" @close="closeBalance" />
    <ApproveDialog v-if="approving" autocomplete="off" :branch-id="bid" perm="checkout.discount" :what="t('ck.approve_what')" @approved="approved" @close="approving = false" />
    <div v-if="toast" class="toast">✓ {{ toast }}</div>
    <div v-if="done && appendId" class="sheet-mask center">
      <div class="modal" data-testid="ao-done">
        <h2>{{ t('ao.m.done', { no: done.order.public_no }) }}</h2>
        <div class="muted">{{ t('ao.m.done_hint') }}</div>
        <pre class="copytext" data-testid="ao-done-text">{{ done.text }}</pre>
        <div class="row wrap" style="justify-content:flex-end;margin-top:14px">
          <a class="btn" :href="`/ticket/${done.order.id}?batch=${doneSeq}`" target="_blank" data-testid="ao-print">{{ t('ao.print_batch') }} · {{ t('ao.n', { n: addonNo(doneSeq) }) }}</a>
          <button class="btn" @click="copy(done.text); flash(t('vo.copied'))">{{ t('vo.copy_again') }}</button>
          <button class="btn primary" data-testid="ao-back" @click="router.push('/merchant/orders')">{{ t('ao.m.back') }}</button>
        </div>
      </div>
    </div>
    <!-- asked before the order is placed (brian 2026-12-22): what goes, and 返回修改 / 确认下单 -->
    <dialog v-else-if="asking && !done" ref="askDialog" class="modal ask" data-testid="mo-ask" aria-labelledby="mo-ask-title"
      @cancel.prevent="closeAsk" @close="closeAsk">
      <h2 id="mo-ask-title">{{ t('vo.ask.head', { store: sender() }) }}</h2>
      <div class="copytext" data-testid="mo-ask-text">
        <div v-for="(l, i) in askLines" :key="i" :class="{ total: i === 0 }">{{ l }}</div>
      </div>
      <div class="row wrap" style="justify-content:flex-end;margin-top:14px">
        <button class="btn" type="button" data-testid="mo-ask-back" :disabled="placing" @click="closeAsk">{{ t('vo.ask.back') }}</button>
        <button class="btn primary" type="button" autofocus data-testid="mo-ask-ok" :disabled="placing" @click="confirmPlace">
          {{ placing ? t('vo.placing') : t('vo.ask.ok') }}</button>
      </div>
    </dialog>
    <div v-else-if="done" class="sheet-mask center">
      <!-- only the title, what the customer is told, and two buttons (brian 2026-12-20) -->
      <div class="modal" data-testid="mo-done" :data-enter="doneEnter ? 'on' : 'wait'">
        <h2>{{ done.title }}</h2>
        <div v-if="done.note" class="banner warn small" data-testid="mo-done-note">{{ done.note }}</div>
        <!-- the link carries on after its label rather than starting a line of its own -->
        <div class="copytext" data-testid="mo-done-text">
          <div v-for="(l, i) in done.text.split('\n')" :key="i" :class="{ link: l.includes('://') }">{{ l }}</div>
        </div>
        <div class="row wrap" style="justify-content:flex-end;margin-top:14px">
          <button class="btn" data-testid="mo-copy-tell" @click="copyTell">{{ t('vo.copy_tell') }}</button>
          <!-- clears the page for the next order, nothing else (Enter does the same) -->
          <button class="btn primary" data-testid="mo-next" @click="next">{{ t('vo.done_ok') }}</button>
        </div>
      </div>
    </div>
    <!-- this staff member's own 常用备注 (docs/NOTE_MEMORY_DESIGN.md §7) -->
    <NoteMemoryManage v-if="memOpen" :title="t('nm.title_staff')" :sub="t('nm.sub_staff')" :foot="t('nm.foot_staff')" :sections="memList"
      :item-name="memItem ? mn(memItem) : ''" @close="memOpen = false" @forget="forgetStaffNote" />
  </div>
</template>

<style scoped>
/* the customer pages' deep red, paper and gold (.warm in styles.css) */
.mo { --dark: #5a1a12; --dark2: #8f251b; --edge: #dccbb2; --row: #f3e9d8; --addon-line: #ecc96b;
  --workspace-radius: 12px;
  display: flex; flex-direction: column; height: calc(100vh - var(--shell-top, 0px)); padding: 16px;
  background: #cd933c; position: relative; font-size: 14px; }
.mo button { font: inherit; cursor: pointer; }
.mo-top { background: var(--red-bg); color: #fff; display: flex; align-items: center; gap: 12px; padding: 10px 16px; flex: none;
  border-radius: var(--workspace-radius) var(--workspace-radius) 0 0; }
.mo-top .back { background: none; border: 0; color: var(--gold-soft); font-weight: 600; }
.mo-top h1 { font-size: 17px; margin: 0; }
@media (max-width: 760px) { .mo-top { flex-wrap: wrap; } }
.mo-top .store { color: var(--gold); }
.mo-body { flex: 1; display: grid; grid-template-columns: minmax(0, 1fr) 470px; min-height: 0;
  border-radius: var(--workspace-radius); background: var(--bg); overflow: clip; }
.mo-top + .mo-body { border-start-start-radius: 0; border-start-end-radius: 0; }
.r { text-align: right; } .red { color: #b42318; }
.small { font-size: 12.5px; } .grow { flex: 1; min-width: 0; } .wrap { flex-wrap: wrap; }
.rel { position: relative; }
.tstate { color: var(--gold-soft); font-size: 13px; }
.bh { padding: 6px 12px; font-size: 12.5px; color: #7a5b3a; background: #efe4d0; border-bottom: 1px solid var(--edge); }
.bh.add { background: #fff3dc; color: #b45309; font-weight: 700; }
.sec.top { align-items: flex-start; }

.order { display: flex; flex-direction: column; min-height: 0; background: var(--paper); border-right: 1px solid var(--line); }
.rows { --line-surface: #fff; --line-stripe: #f9f9f9; --line-hover: #f5f5f5; --line-rule: #ddd; --line-height: 44px;
  --scrollbar-track: #f6eddf; --scrollbar-thumb: #9c805c;
  container: manual-lines / inline-size; display: flex; flex: 1; flex-direction: column; min-height: 0; overflow: auto; }
@supports not selector(::-webkit-scrollbar) {
  .rows { scrollbar-width: thin; scrollbar-color: var(--scrollbar-thumb) var(--scrollbar-track); }
}
@media (forced-colors: none) {
  .rows::-webkit-scrollbar { width: 8px; height: 8px; }
  .rows::-webkit-scrollbar-track { background: var(--scrollbar-track); }
  .rows::-webkit-scrollbar-thumb { background: var(--scrollbar-thumb); border: 1px solid var(--scrollbar-track); border-radius: 999px; }
  .rows::-webkit-scrollbar-thumb:hover { background: #795e3d; }
  .rows::-webkit-scrollbar-button { display: none; }
}
.rows > :not(.line-grid-fill) { flex: none; }
:is(.line-grid-head, .line-row) { display: grid; grid-template-columns: minmax(0, 1fr) 104px 96px 130px; }
:is(.line-grid-head, .line-row) > * { display: flex; flex-direction: column; justify-content: center; min-width: 0; padding: 6px 12px; }
.line-grid-head { position: sticky; top: 0; z-index: 1; min-height: 38px; border-block-end: 1px solid var(--line-rule);
  color: var(--ink); background: #ead9bf; font-size: 12px; font-weight: 650; overflow-wrap: anywhere; }
.order-line, .line-gift { background: var(--line-surface); }
:nth-child(even of .order-line, .line-gift) { background: var(--line-stripe); }
.line-row { min-height: var(--line-height); border-block-end: 1px solid var(--line-rule); }
.can-reorder .order-line[data-line-key] > .line-row {
  cursor: grab; user-select: none; -webkit-touch-callout: none;
}
.can-reorder .line-product:focus-visible { outline: 2px solid var(--brand); outline-offset: -2px; }
.rows .line-row.line-lifted {
  position: relative; z-index: 2; cursor: grabbing; border-radius: 7px;
  background: #fff7e7; box-shadow: 0 6px 18px #5a1a1233, inset 0 0 0 1px #cd933c;
  transform: translateY(var(--line-drag-y, 0px)); scale: .985 1.035;
}
.line-drop-before, .line-drop-after { position: relative; }
:is(.line-drop-before, .line-drop-after)::after {
  content: ''; position: absolute; z-index: 1; inset-inline: 8px; height: 3px;
  border-radius: 3px; background: #a97123; pointer-events: none;
}
.line-drop-before::after { inset-block-start: 0; }
.line-drop-after::after { inset-block-end: 0; }
@media (prefers-reduced-motion: no-preference) {
  .line-row.line-lifted { animation: line-lift 160ms ease-out; }
  @keyframes line-lift { from { scale: 1; box-shadow: none; } }
}
:is(.line-grid-head, .line-row) > .line-quantity { align-items: center; text-align: center; }
:is(.line-grid-head, .line-row) > .line-amount { align-items: end; text-align: end; overflow-wrap: anywhere; }
:is(.line-grid-head, .line-row) > .line-controls { flex-direction: row; align-items: center; gap: 6px; text-align: center; }
.line-grid-empty { display: flex; align-items: center; min-height: var(--line-height); margin: 0; padding: 8px 12px;
  border-block-end: 1px solid var(--line-rule); background: var(--line-surface); color: var(--muted); font-size: 13px; }
.line-grid-fill { --blank-first: var(--line-surface); --blank-second: var(--line-stripe); flex: 1 0 auto;
  background:
    repeating-linear-gradient(to bottom, transparent 0 calc(var(--line-height) - 1px), var(--line-rule) calc(var(--line-height) - 1px) var(--line-height)),
    linear-gradient(var(--blank-hover-color, transparent), var(--blank-hover-color, transparent))
      0 var(--blank-hover-top, calc(-1 * var(--line-height))) / 100% var(--line-height) no-repeat,
    repeating-linear-gradient(to bottom, var(--blank-first) 0 var(--line-height), var(--blank-second) var(--line-height) calc(2 * var(--line-height))); }
.line-grid-empty + .line-grid-fill { min-height: calc(2 * var(--line-height)); }
:is(.line-grid-empty, :nth-child(odd of .order-line, .line-gift)) + .line-grid-fill { --blank-first: var(--line-stripe); --blank-second: var(--line-surface); }
@media (any-hover: hover) {
  :is(.line-row, .line-grid-empty):hover { background: var(--line-hover); }
  .line-grid-fill:hover { --blank-hover-color: var(--line-hover); }
}
.line-name { display: flex; align-items: baseline; flex-wrap: wrap; gap: 2px 7px; overflow-wrap: anywhere; }
.line-name b { font-size: 14px; font-weight: 650; }
.line-code, .line-product :deep(.line-addon-list .line-code) { flex: none; padding: 1px 5px; border-radius: 4px; background: #fae9e5;
  color: var(--red); font-size: 11.5px; font-weight: 700; line-height: 1.35; }
.line-required { color: var(--brand-dark); background: var(--gold-soft); padding-inline: 5px; border-radius: 4px; font-size: 11px; }
.line-saved-qty { font-size: 13px; font-variant-numeric: tabular-nums; }
.line-subtotal { text-align: end; font-size: 15px; font-weight: 650; font-variant-numeric: tabular-nums; }
.line-row button:focus-visible { outline: 2px solid var(--brand); outline-offset: 2px; }
.qty { display: inline-grid; grid-template-columns: 23px minmax(18px, auto) 23px; align-items: center; padding: 1px; border: 1px solid var(--line);
  border-radius: 6px; background: #fffdf9; text-align: center; font-size: 13px; font-variant-numeric: tabular-nums; }
.qty b { font-weight: 500; }
.qty button { display: grid; place-items: center; min-height: 23px; padding: 0; border: 0; border-radius: 4px; background: transparent; color: var(--brand-dark); line-height: 1; }
.qty button:hover { background: #f8e8df; }
.line-toggle { display: inline-flex; align-items: center; justify-content: center; gap: 2px; padding: 5px 3px; border: 0; border-radius: 4px; background: transparent; }
.line-toggle-label { min-width: 0; overflow-wrap: anywhere; }
.line-row .line-toggle { color: var(--muted); font-size: 12px; }
.line-row .line-toggle[aria-expanded="true"] { color: var(--brand-dark); }
.line-toggle svg, .line-remove svg { width: 14px; height: 14px; flex: none; }
.line-toggle[aria-expanded="true"] svg { transform: rotate(180deg); }
.line-remove { display: grid; flex: none; place-items: center; width: 27px; height: 27px; padding: 0; border: 0; border-radius: 5px; background: #f8eae1; color: var(--brand-dark); }
.line-remove:hover { background: #f3dbcf; }
.line-detail-fold { display: grid; grid-template-rows: minmax(0, 1fr); }
.line-detail { display: grid; min-block-size: 0; gap: 9px; padding: 10px 13px; padding-inline-start: 10px;
  background: var(--gold-soft); border-inline-start: 3px solid #b07924; border-block-end: 1px solid var(--addon-line); }
@media (prefers-reduced-motion: no-preference) {
  .line-detail-slide-enter-active, .line-detail-slide-leave-active { overflow: clip; transition: grid-template-rows 240ms ease, opacity 200ms ease; }
  .line-detail-slide-enter-from, .line-detail-slide-leave-to { grid-template-rows: minmax(0, 0fr); opacity: 0; }
}
.line-detail-top, .spec-dialog-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.spec-dialog { width: min(560px, calc(100% - 28px)); max-height: 85vh; padding: 0; border: 1px solid var(--line); border-radius: 14px; background: var(--paper); color: var(--ink); }
.spec-dialog::backdrop { background: rgba(0, 0, 0, .45); }
.spec-dialog .sheet-body { display: grid; gap: 12px; }
.spec-dialog .line-option-group { border-color: var(--line); }
.remove-line-dialog, .fee-dialog { width: min(360px, calc(100% - 28px)); overflow-wrap: anywhere; }
.remove-line-actions, .fee-dialog-actions { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; }
.spec-confirm { width: 100%; }
.line-unit, .line-note-heading { display: flex; align-items: baseline; flex-wrap: wrap; gap: 4px 7px; min-width: 0; }
.line-unit { font-size: 13px; font-variant-numeric: tabular-nums; }
.line-unit > span, .line-note-heading > span { color: var(--muted); font-size: 12px; }
.line-note { display: grid; gap: 6px; min-width: 0; padding-block-start: 8px; border-block-start: 1px solid var(--addon-line); }
.line-note-heading > label { font-size: 13px; font-weight: 650; }
.line-option-group { display: grid; gap: 6px; padding-block-end: 8px; border-block-end: 1px solid var(--addon-line); }
.line-option-head { display: flex; align-items: baseline; flex-wrap: wrap; gap: 3px 8px; font-size: 13px; }
.line-option-head span { color: var(--muted); font-size: 12px; }
.line-option-head span.red { color: var(--brand-dark); font-weight: 600; }
.line-option-chips { display: flex; flex-wrap: wrap; gap: 5px; }
.line-option-chips .chip:disabled { opacity: .5; cursor: default; }
.line-option-chips .chip.on .ocode { color: inherit; }
.line-actions { display: flex; justify-content: flex-end; }
.line-actions .btn { color: var(--muted); background: #fffdf9; font-size: 12px; }
@container manual-lines (max-width: 460px) {
  :is(.line-grid-head, .line-row) { grid-template-columns: minmax(0, 1fr) 96px 66px 76px; }
  :is(.line-grid-head, .line-row) > * { padding-inline: 5px; }
  :is(.line-grid-head, .line-row) > .line-controls { gap: 2px; }
  .line-subtotal { font-size: 13px; }
  .line-toggle { min-width: 26px; }
  .line-toggle-label { display: none; }
}
.note-in { border: 1px solid var(--edge); background: #fff; border-radius: 6px; padding: 4px 8px; font-size: 12.5px; min-height: 28px; width: 100%; min-width: 0; }
.addon { display: grid; grid-template-columns: minmax(0, 1fr) auto minmax(38px, auto); align-items: center; gap: 9px;
  min-height: 34px; padding-block: 4px; font-size: 13px; }
.addon + .addon { border-block-start: 1px solid var(--line); }
.addon-name { overflow-wrap: anywhere; }
.addon-price { color: var(--muted); font-size: 12px; font-variant-numeric: tabular-nums; }
.addon-row-leave-active { transition: opacity 200ms ease-out; pointer-events: none; }
.addon-row-leave-to { opacity: 0; }
.option-text-leave-active, :deep(.amount-number.option-text-leave-active), .line-product :deep(.line-spec .option-text-leave-active) { display: none; }
@media (prefers-reduced-motion: no-preference) {
  .option-text-enter-active, :deep(.amount-number.option-text-enter-active), .line-product :deep(.line-spec .option-text-enter-active) { animation: option-text-highlight 650ms ease-out; }
  .option-text-enter-active.option-text-grow, :deep(.amount-number.option-text-enter-active.option-text-grow),
  .line-product :deep(.line-spec .option-text-enter-active.option-text-grow) {
    display: inline-block; animation-name: option-text-grow;
  }
  .addon-row-enter-active { animation: option-text-highlight 650ms ease-out; }
  .addon-row-enter-active :is(.addon-name, .addon-qty-value, .addon-price) {
    --option-text-scale: 1.22; animation: option-text-grow 650ms ease-out;
  }
  .addon-row-enter-active .addon-name, .addon-row-enter-active .addon-price:dir(rtl) { transform-origin: left center; }
  .addon-row-enter-active .addon-price, .addon-row-enter-active .addon-name:dir(rtl) { transform-origin: right center; }
  .addon-row-enter-active .qty button { text-shadow: none; }
}
@keyframes option-text-highlight {
  0%, 20% { color: #c43e19; text-shadow: 0 0 .6px currentColor; }
}
@keyframes option-text-grow {
  from { color: #c43e19; transform: scale(1); }
  25% { color: #c43e19; text-shadow: 0 0 .6px currentColor; transform: scale(var(--option-text-scale, 1.18)); }
  to { transform: scale(1); }
}
@media (prefers-reduced-motion: reduce) {
  .addon-row-leave-active { transition: none; }
}
.qty.sm button { min-height: 20px; }
.ocode { font-size: 11px; font-weight: 700; color: var(--red, #b3261e); margin-inline-end: 4px; }
.chip { border: 1px solid var(--edge); background: #fff; color: var(--ink); border-radius: 999px; padding: 3px 10px; font-size: 12.5px; }
.chip.on { background: var(--brand); border-color: var(--brand); color: #fff; }
.chip:disabled { opacity: .45; }

.foot { flex: none; }
.order-summary { container-type: inline-size; border-block-start: 1px solid var(--line); background: var(--paper); color: var(--ink); }
.order-summary dl, .order-summary dd { margin: 0; }
.order-summary dt { color: var(--muted); font-size: 12px; }
.order-summary dd { font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
.summary-main { display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: center; gap: 14px; padding: 13px 15px; }
.summary-fees { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(64px, 100%), 1fr)); gap: 6px; min-width: 0; }
.summary-fees dd { margin-top: 2px; font-size: 16px; font-weight: 650; line-height: 1.3; }
.summary-discount { color: var(--red); }
.summary-fee-original { color: var(--muted); font-size: 13px; font-weight: 500; }
.summary-fee-label { display: flex; align-items: center; gap: 4px; --discount-info-padding: 1px; }
.summary-offer { display: flex; align-items: center; flex-wrap: wrap; gap: 4px; }
.summary-total { display: grid; gap: 1px; padding-inline-start: 16px; border-inline-start: 1px solid var(--line); }
.summary-total dd { color: var(--red); font-size: 25px; line-height: 1.15; font-weight: 700; }
.summary-promo { grid-column: 1 / -1; justify-self: start; white-space: normal; background: #fdf3d6; color: #8a5a12; border-color: #e8c97a; }
.btn.summary-copy { gap: 6px; min-height: 35px; padding: 6px 11px; border-color: #ecd1c2; border-radius: 7px; background: #f8e8df; color: var(--brand-dark); font-size: 13px; font-weight: 600; }
.summary-copy svg { flex: none; }
.btn.summary-copy:hover:not(:disabled) { background: #f3dbcf; }
.summary-customer { display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: start; gap: 12px; padding: 10px 15px max(5%, 40px);
  border-block-start: 1px solid var(--line); background: #f6eddf; font-size: 13px; }
.summary-customer-fields { display: flex; flex-wrap: wrap; align-items: baseline; gap: 6px 16px; }
.summary-customer-fields > div { display: inline-flex; align-items: baseline; gap: 5px; min-width: 0; }
.summary-customer dt { flex: none; }
.summary-customer .summary-address { flex: 0 0 100%; }
.qerr { margin: 0; padding: 5px 15px 9px; color: var(--bad); font-size: 13px; }
@container (max-width: 420px) {
  .summary-main { grid-template-columns: minmax(0, 1fr) auto; gap: 9px 12px; }
  .summary-fees { grid-column: 1 / -1; padding-block-end: 9px; border-block-end: 1px solid var(--line); }
  .summary-total { grid-column: 2; padding-inline-start: 0; border-inline-start: 0; }
  .summary-customer-fields { gap: 5px 11px; }
}

.panel {
  --form-label: 70px;
  --form-gap: 8px;
  --form-pad: 14px;
  --field-bg: #fffdf9;
  --field-line: #e6d8c8;
  --form-rule: #ecdfd0;
  --action-bg: #f4eadc;
  --action-red: #f8e7df;
  --action-red-line: #edcfbf;
  display: flex; flex-direction: column; min-width: 0; min-height: 0;
  background: var(--paper); border-inline-end: 1px solid var(--line);
}
/* no scrollbar beside the form (brian 2026-12-21): it still scrolls with the
   wheel, touch and the keyboard */
.pscroll { flex: 1; min-height: 0; overflow: auto; scrollbar-width: none; }
.pscroll::-webkit-scrollbar { display: none; }
/* the brand stays in sight while the form scrolls under it */
.brand-group { position: sticky; inset-block-start: 0; z-index: 4; background: var(--paper); }
.balline { color: var(--brand-dark); font-weight: 600; }
/* the order details' green 余额 button */
button.balline { display: inline-flex; align-items: center; align-self: flex-start; gap: 6px; max-width: 100%; margin-block-start: 3px; padding: 2px 11px; border: 1px solid #c9e6d5; border-radius: 14px;
  background: #eef8f2; color: #166345; font-family: inherit; font-weight: 700; line-height: 1.5; text-align: start; cursor: pointer; font-variant-numeric: tabular-nums; }
.memberbox button.balline { align-self: center; margin-block-start: 0; }
button.balline:hover { border-color: #24734a; background: #e1f2e8; }
button.balline:focus-visible { outline: 2px solid #24734a; outline-offset: 2px; }
.credit-ok { display: grid; gap: 4px; min-width: 0; }
.credit-ok .row.wrap { flex-wrap: wrap; gap: 8px; }
.inp.credit-code { width: 9em; flex: none; letter-spacing: .12em; }
.summary-brand dd { display: inline-flex; align-items: center; gap: 5px; font-weight: 700; }
.brand-dot { width: 9px; height: 9px; border-radius: 50%; display: inline-block; }
.form-group { display: flex; flex-direction: column; gap: 8px; padding: 12px var(--form-pad); }
.form-group + .form-group { border-block-start: 1px solid var(--form-rule); }
.address-group { gap: 6px; }
.sec { display: flex; align-items: center; gap: var(--form-gap); min-width: 0; }
.sec .k { width: var(--form-label); flex: none; color: #624838; font-size: 13px; line-height: 1.35; font-weight: 600; overflow-wrap: anywhere; }
.sec .k.kt { align-self: flex-start; }
.sec .k.auto { width: auto; }
.inp { flex: 1; border: 1px solid var(--field-line); border-radius: 7px; padding: 6px 9px; background: var(--field-bg); min-height: 34px; display: flex; align-items: center; gap: 6px; min-width: 0; font: inherit; }
.inp::placeholder, .inp input::placeholder { color: var(--muted); opacity: 1; }
.mo-change { display: flex; flex-direction: column; gap: 5px; min-width: 0; }
.mo-cways { display: flex; flex-wrap: wrap; gap: 6px; }
.mo-cway { border: 1px solid var(--line); background: #fff; color: var(--ink); border-radius: 8px; padding: 6px 12px; font-size: 13px; cursor: pointer; }
.mo-cway.on { border-color: #e8c97a; background: #fdf3d6; color: #8a5a12; font-weight: 600; }
.mo-cway:disabled { opacity: .5; cursor: not-allowed; }
.mo-csum { color: var(--brand-dark); font-weight: 600; }
.adjbtn { justify-content: space-between; cursor: pointer; color: var(--muted); text-align: start; }
.adjbtn.set { border-style: solid; border-color: #e8c97a; background: #fdf3d6; color: #8a5a12; font-weight: 600; }
.field-chevron { width: 6px; height: 6px; flex: none; margin-inline-end: 3px; border-block-start: 1px solid; border-inline-end: 1px solid; transform: rotate(45deg); }
.field-chevron:dir(rtl) { transform: rotate(-45deg); }
.inp:focus, .inp:focus-within { outline: none; border-color: var(--brand); box-shadow: 0 0 0 3px rgba(160, 44, 32, .15); }
.inp input { border: 0; outline: 0; flex: 1; min-width: 0; font: inherit; padding: 0; background: transparent; }
.inp .cc { flex: none; min-width: 37px; padding-inline-end: 6px; border-inline-end: 1px solid var(--form-rule); color: #624838; font-weight: 600; }
/* the number box (PhoneInput) dressed as the other boxes, its code as .cc */
.mo-pinp { flex: 1; min-width: 0; }
.mo-pinp :deep(.pi-row) { border: 1px solid var(--field-line); border-radius: 7px; padding: 0 9px 0 0; background: var(--field-bg); min-height: 34px; gap: 6px; }
.mo-pinp :deep(.pi-row:focus-within) { border-color: var(--brand); box-shadow: 0 0 0 3px rgba(160, 44, 32, .15); }
.mo-pinp :deep(.pi-row input) { height: 32px; font-size: inherit; }
.mo-pinp :deep(.dp-btn) { background: none; border-radius: 0; padding: 0 6px 0 9px; border-inline-end: 1px solid var(--form-rule); color: #624838; font-weight: 600; }
.mo-pinp.bad :deep(.pi-row), .mo-pinp :deep(.pi.bad .pi-row) { border-color: #b42318; }
.inp.ta { min-block-size: calc(3lh + 14px); resize: vertical; }
.inp.ro { background: var(--row); color: var(--ink); }
.member-lookup { display: flex; flex-wrap: wrap; gap: 5px; }
.member-lookup > .inp { flex: 1 1 130px; }
.member-lookup > .btn { min-height: 34px; }
.member-field { --member-field-bg: var(--field-bg); padding-block: 0; padding-inline-end: 3px; }
.member-field.ro { --member-field-bg: var(--row); }
.member-field input { min-block-size: 32px; }
.member-field input:is(:autofill, :-webkit-autofill) {
  box-shadow: inset 0 0 0 100px var(--member-field-bg);
  -webkit-text-fill-color: var(--ink);
}
.member-field .member-clear {
  flex: none; width: 30px; height: 30px; padding: 0; display: grid; place-items: center;
  border: 0; border-radius: 5px; background: var(--brand); color: #fff;
  font-size: 22px; font-weight: 700; line-height: 1; cursor: pointer;
}
.member-clear:hover:not(:disabled) { background: var(--brand-dark); }
.member-clear:focus-visible { outline: 2px solid var(--brand-dark); outline-offset: 1px; }
.member-hint, .pickhint { margin-inline-start: calc(var(--form-label) + var(--form-gap)); font-size: 12px; line-height: 1.45; }
.stack0 { display: flex; flex-direction: column; gap: 6px; }
.memberbox { border: 1px solid var(--field-line); border-radius: 8px; padding: 9px 11px; display: flex; flex-direction: column; gap: 6px; background: var(--field-bg); }
.memberbox.temp { background: #fdf3dc; border-color: var(--addon-line); }
.stats { display: flex; flex-wrap: wrap; gap: 6px 10px; font-size: 13px; align-items: center; }
.stats .k { color: var(--muted); font-weight: 600; }
.btnrow { display: flex; gap: 5px; flex-wrap: wrap; min-width: 0; }
.btn.panel-action { min-height: 30px; padding: 4px 8px; border-radius: 7px; border-color: var(--field-line); background: var(--field-bg); color: #624838; font-size: 12px; }
.btn.accent-action, .btn.panel-action.on { background: var(--action-red); border-color: var(--action-red-line); color: var(--brand-dark); font-weight: 600; }
.btn.panel-action:hover:not(:disabled) { border-color: #cd9c83; }
.pin-icon { width: 14px; height: 14px; flex: none; }
.search-icon { display: inline-block; width: 13px; height: 13px; flex: none; position: relative; }
.search-icon::before { content: ''; position: absolute; top: 1px; left: 1px; width: 8px; height: 8px; border: 1px solid; border-radius: 50%; }
.search-icon::after { content: ''; position: absolute; top: 8px; left: 8px; width: 4px; border-top: 1px solid; transform: rotate(45deg); transform-origin: left center; }
.chips { display: flex; gap: 4px 9px; align-items: center; flex-wrap: wrap; font-size: 12px; color: var(--muted); min-width: 0; }
.chip-pair { display: inline-flex; gap: 4px; align-items: center; flex-wrap: wrap; min-width: 0; max-width: 100%; }
.chips .tag { background: var(--action-bg); color: #624838; border: 0; border-radius: 5px; padding: 1px 6px; white-space: normal; }
.chips .tag.bad { background: var(--action-red); color: var(--brand-dark); }
.zsel { border: 1px solid var(--field-line); background: var(--field-bg); border-radius: 5px; padding: 2px 6px; font: inherit; max-width: 100%; }
.srcs { display: flex; gap: 5px; flex-wrap: wrap; }
.srcs button { padding: 3px 9px; border-radius: 999px; border: 1px solid var(--field-line); background: var(--field-bg); font-size: 12px; color: var(--ink); }
.srcs button.on { background: var(--action-red); border-color: #d69a88; color: var(--brand-dark); }
.req { color: #b42318; font-style: normal; }
.drop { position: absolute; inset-inline: 0; inset-block-start: calc(100% + 4px); background: var(--field-bg); border: 1px solid var(--field-line); border-radius: 8px; box-shadow: 0 10px 28px rgba(0,0,0,.16); max-height: min(50vh, 340px); overflow: auto; z-index: 5; }
.drop .it { padding: 7px 12px; border-bottom: 1px solid var(--row); display: flex; align-items: center; gap: 8px; font-size: 13.5px; cursor: pointer; }
.drop .it.on, .drop .it:hover { background: var(--brand-soft); }
.drop .it.off { opacity: .5; }
.drop .it em { font-style: normal; color: var(--brand-dark); font-weight: 700; }
.drop .grp { padding: 4px 12px; background: var(--row); font-size: 11.5px; color: var(--muted); font-weight: 700; }
.drop .gsep { display: flex; align-items: center; gap: 10px; padding: 5px 12px 0; }
.drop .gsep::before { content: ''; flex: 1; border-top: 1px solid var(--field-line); }
.drop .gsep.alone::before { border-top: 0; }
.drop .gsep span { font: 400 12px/16px Roboto, Arial, sans-serif; letter-spacing: normal; white-space: nowrap; color: #5e5e5e; }
.drop .it .look { font-size: 12px; white-space: nowrap; }
/* "View" sits inside the address box, at its end, so it is one tap from the address */
.addrbox { position: relative; display: flex; }
.addrbox .ta { flex: 1; min-width: 0; padding-inline-end: 80px; }
.addrbox .addrview { position: absolute; inset-inline-end: 7px; inset-block-start: 7px; gap: 3px; min-height: 25px; max-width: 72px; padding: 3px 6px; border: 0; border-radius: 5px; background: var(--action-bg); color: var(--brand-dark); font-size: 12px; text-decoration: none; }
.addrbox .addrview.off { color: var(--muted); opacity: .7; cursor: not-allowed; }
.drop .it .gplace { display: flex; flex-direction: column; min-width: 0; }
.placetag { display: flex; flex-wrap: wrap; align-items: baseline; gap: 6px; font-size: 13.5px; }
.inp.ask { border-color: #d59a00; background: #fff4d6; }
.inp .got { font-size: 11px; background: #e3f2e8; color: #2f7d4f; border-radius: 5px; padding: 0 6px; font-weight: 600; font-style: normal; white-space: nowrap; }
.askc { color: #7a5200; }
.acctc { color: #7a5200; line-height: 1.4; }
.drop .weak { padding: 6px 12px; font-size: 12px; color: #7a5200; background: #fff4d6; border-bottom: 1px solid var(--row); }
.drop .hint { padding: 6px 12px; font-size: 12px; color: var(--muted); background: var(--paper); }
.pick-area { background: #f8efe3; gap: 5px; }
.pick .k { color: var(--brand-dark); }
.pick-field > .search-icon { position: absolute; top: 50%; inset-inline-start: 9px; transform: translateY(-50%); color: var(--brand-dark); pointer-events: none; }
.pick-field .inp { width: 100%; border-color: #ce9a83; padding-inline-start: 27px; }
.pick-field .inp:focus { border-color: var(--brand); }
.huashu { width: min(460px, calc(100% - 28px)); max-height: 85vh; max-height: 85dvh; margin: auto; padding: 0; overflow: hidden;
  background: var(--paper); color: var(--ink); border: 1px solid var(--line); border-radius: 14px; box-shadow: 0 12px 32px rgba(59,31,20,.24); }
.huashu[open] { display: flex; flex-direction: column; }
.huashu::backdrop { background: rgba(39,24,18,.38); }
.huashu-head, .huashu-foot { display: flex; align-items: center; gap: 6px; padding: 10px 14px; flex: none; }
.huashu-head { border-block-end: 1px solid var(--line); }
.huashu-head h2 { flex: 1; min-width: 0; margin: 0; font-size: 15px; overflow-wrap: anywhere; }
.huashu-head .huashu-close { flex: none; width: 32px; padding: 0; font-size: 20px; color: var(--muted); }
.huashu-body { min-height: 0; overflow-y: auto; overscroll-behavior: contain; display: flex; flex-direction: column; gap: 7px; padding: 12px 14px; }
.huashu-reply, .huashu-editor { background: #fffdf9; color: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 9px 10px; }
.huashu-reply { flex: none; width: 100%; text-align: start; white-space: pre-wrap; overflow-wrap: anywhere; }
.huashu-reply:hover { background: var(--brand-soft); }
.huashu-editor { flex: none; width: 100%; resize: vertical; }
.huashu-foot { justify-content: flex-end; border-block-start: 1px solid var(--line); }
.confirmbar { padding: 11px var(--form-pad) 13px; display: flex; flex-direction: column; gap: 8px; flex: none; background: var(--paper); border-block-start: 1px solid var(--field-line); }
.confirmbar label { gap: 7px; color: #624838; font-size: 12px; }
.confirmbar label input { width: 14px; height: 14px; margin: 0; }
.confirmbar .confirm { min-height: 42px; padding: 8px 12px; font-size: 14px; font-weight: 650; border-radius: 8px; width: 100%; }


.sheet-mask.center { display: grid; place-items: center; }
.modal { width: 520px; max-width: calc(100vw - 32px); background: var(--paper); border-radius: 14px; padding: 22px 24px; box-shadow: 0 20px 50px rgba(0,0,0,.25); }
.modal h2 { margin: 0 0 4px; font-size: 19px; }
.copytext .link { word-break: break-all; }
/* the popup before placing looks as the one after (brian 2026-12-22) */
.modal.ask { margin: auto; border: 0; color: var(--ink); overflow-wrap: anywhere; }
.modal.ask::backdrop { background: rgba(0,0,0,.45); }
.copytext .total { font-weight: 700; font-size: 15px; }
.copytext { background: #fff; border: 1px solid var(--edge); border-radius: 10px; padding: 12px 14px; line-height: 1.7; font-size: 13.5px; margin: 12px 0 0; white-space: pre-wrap; font-family: inherit; max-height: 50vh; overflow: auto; }
.toast { position: fixed; left: 50%; top: 60px; transform: translateX(-50%); background: #18794e; color: #fff; padding: 8px 18px; border-radius: 999px; font-weight: 700; z-index: 61; box-shadow: 0 6px 16px rgba(0,0,0,.18); }
/* the map opens over the items, the customer stays in sight (docs/MANUAL_ADDRESS_DESIGN.md §8) */
.order { position: relative; }
.mo-picker { position: absolute; inset: 0; z-index: 8; background: #fff; }
@media (max-width: 1000px) { .mo-picker { position: fixed; z-index: 50; } }
.newc { border: 1px solid #ecc96b; background: #fff8e6; border-radius: 10px; padding: 9px 11px; display: flex; flex-direction: column; gap: 7px; }
.newc .nc-h { color: #7a4a00; font-size: 13.5px; }
.newc .nc-acts { display: flex; gap: 8px; }
.newc .nc-acts .btn { flex: 1; }
.newc .nc-hint { color: #8a6d55; }
.drop .it .hdrop { display: block; font-size: 12px; color: #8a5a00; margin-top: 2px; }
.drop .it .hdrop .btn { padding: 0 4px; font-size: 12px; }
.drop .it .hmeta { display: flex; align-items: center; gap: 2px 0; flex-wrap: wrap; font-size: 12px; color: var(--muted); margin-top: 2px; }
.drop .it .hmeta > span:not(.tag) + span:not(.tag)::before { content: '·'; margin: 0 5px; }
.drop .it .hmeta .tag { font-size: 11px; padding: 0 6px; margin-inline-start: 6px; }
.drop .it .hmeta:empty { display: none; }
.drop .it .hmeta .tag.ok { background: #dff3e7; color: #18794e; border-color: #b9dcc6; }
.drop .it .hmeta .tag.warn { background: #fdecc8; color: #8a5a00; border-color: #ecc96b; }

@media (max-width: 1700px) {
  .mo-body { grid-template-columns: minmax(0, 1fr) 440px; }
}
@media (max-width: 1300px) {
  .mo-body { grid-template-columns: minmax(0, 1fr) 400px; }
}
/* Tablet and phone (H5): one column in the order staff work in: the
   customer, then the dish search and the dishes, with the total and "place
   order" kept at the bottom of the screen. */
@media (max-width: 1000px) {
  .mo { height: auto; min-height: calc(100vh - var(--shell-top, 0px)); padding: 8px; }
  .mo-body { display: flex; flex-direction: column; gap: 8px; }
  .panel, .pscroll { display: contents; }
  .brand-group { position: static; }
  .form-group { padding-block: 8px; }
  .pick-area { order: 2; margin-top: 4px; }
  .order { order: 3; border-right: 0; border-top: 1px solid var(--line); }
  .confirmbar { order: 4; position: sticky; bottom: 0; z-index: 6;
    box-shadow: 0 -6px 16px rgba(59, 31, 20, .08); padding-bottom: calc(12px + env(safe-area-inset-bottom)); }
  /* fields stay clear of the bar at the bottom while typing */
  .inp, .note-in { scroll-margin-bottom: 150px; }
  .pick { scroll-margin-top: calc(var(--shell-top, 0px) + 4px); }
  .drop { z-index: 7; }
  .rows { overflow: visible; }
  .line-grid-head { position: static; }
  .line-note .note-in { min-height: 34px; }
  .qty { grid-template-columns: 32px minmax(18px, auto) 32px; }
  .qty button { min-height: 32px; }
  .qty.sm button { min-height: 28px; }
  .line-remove { width: 34px; height: 34px; }
  .line-toggle { min-height: 34px; }
  .chip { padding: 6px 12px; }
  .sec { flex-wrap: wrap; }
}
@media (pointer: coarse) { .pickhint { display: none; } }
/* Phone: each label above its field, fields full width and taller. */
@media (max-width: 767px) {
  .sec { flex-direction: column; align-items: stretch; gap: 4px; }
  .sec .k { width: auto; }
  .sec .k:empty { display: none; }
  .sec .k.kt { display: none; }
  .inp { min-height: 42px; }
  .member-hint, .pickhint { margin-inline-start: 0; }
  .member-lookup > .btn { min-height: 42px; }
  .member-clear { width: 38px; height: 38px; }
  .btnrow .btn.panel-action { flex: 1 1 auto; min-height: 40px; }
  .srcs button { padding: 7px 13px; }
  .confirmbar .confirm { font-size: 16px; }
}
</style>

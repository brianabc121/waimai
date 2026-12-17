<script setup lang="ts">
// Order for a customer: the customer sent their order over WeChat, LINE,
// WhatsApp or the phone, and staff put it in here (docs/MANUAL_ORDER_DESIGN.md).
// Left: the dishes as a table. Right: the store member, the address and the
// dish search. The store's own members are found by number, phone or name;
// "new member" holds the next number for an hour.
import { seqText } from '../seq'
import { computed, defineAsyncComponent, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, get, post, put } from '../api'
import { latest, stableKey } from '../retry'
import { has, mn, money, pick, promoLabel, t, whenText } from '../i18n'
import { cashKeys, cashRule, type CashRule } from '../cash'
import { can, currentRole, session } from '../session'
import '../stockForce'
import { dialOf, e164, localDigits, splitPhone } from '../dial'
import type { AddonQuote, AddressHint, Adjust, DinePresets, Item, OptionGroup, Order, PayOptions, Quote, Storefront, StoreMember, Totals, Zone } from '../types'
import AdjustSheet from './checkout/AdjustSheet.vue'
import ApproveDialog from './ApproveDialog.vue'
import { channelName, pctText } from '../checkout'
import { addonErr, addonNo, batchSource, batchTitle, itemsByBatch } from '../addon'
import { presetList } from './dine/strings'
import type { Picked } from '../picked'
import { googleMapsLink, joined, mapsKey, placeName as streetAt, suggestPlaces, type Place } from '../maps'
import { addrParts, addrText, keepsName } from '../place'
import { AUTO_WAIT, googleNext, ownAddresses } from '../addressSuggest'
import { changedFields, noteWith, pointOf, type PasteResult } from '../paste'
import { deskPaste, deskPasteSaved, unicode, type Changed } from '../pasteAsk'
import { buildingIn, inStreet, keptUnit, splitUnit, withBuilding, withoutBuilding, type UnitSpan } from '../unitSplit'
import UnitMark from './UnitMark.vue'
import { titled } from '../addresses'
import { farLimit, metres, pinTag, zoneAt, type PinSource } from '../manualAddress'
import { fmtDist, type LatLng } from '../geo'
import AddrText from './AddrText.vue'
import './manualStrings'
import './manual/strings'
import './dine/strings'
import NotePicker from './NotePicker.vue'
import { cartTagChips, cartTags, itemNote, presets, toggleTag } from '../notes'
import { deliveryBrands, useBrandPick } from '../brands'
import { keepGet, keepSet } from '../keep'
import BrandSeg from './brands/BrandSeg.vue'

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

const store = ref<Storefront | null>(null)
const loadError = ref('')
const cur = computed(() => store.value?.branch.currency ?? currentRole()?.currency ?? 'PHP')
const m = (v: number) => money(v, cur.value)
const items = computed<Item[]>(() => (store.value?.categories ?? []).flatMap(c => c.items))
const dial = computed(() => dialOf(store.value?.branch.country_code))
// The menu is the brand's (docs/MULTI_BRAND_DESIGN.md §5): its dishes, names
// and prices; dishes the brand does not sell leave the cart when it changes.
// Only the menu asked for last is used: a late answer for the brand picked
// before does not replace it (review 58fcf7d J9).
const storeTurn = latest()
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
watch(brandPick, v => { if (!appendId) void loadStore(v) })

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
// Options of a group that takes one (大碗/小碗) are the dish's spec, shown
// after its name; the others are add-ons, each with a count, in the yellow block.
interface Line { key: number; item: Item; qty: number; picks: Record<number, number>; note: string; tags: number[] }
let nextKey = 1
const lines = ref<Line[]>([])
const selKey = ref(0)
const isSpec = (g: OptionGroup) => g.max_select === 1
const optionsOf = (l: Line) => l.item.groups.flatMap(g => g.options.map(o => ({ g, o, n: l.picks[o.id] ?? 0 })))
const specText = (l: Line) => optionsOf(l).filter(x => x.n && isSpec(x.g)).map(x => mn(x.o)).join('、')
const addonsOf = (l: Line) => optionsOf(l).filter(x => x.n && !isSpec(x.g))
const hasAddons = (l: Line) => l.item.groups.some(g => !isSpec(g))
const unit = (l: Line) => l.item.price + optionsOf(l).reduce((s, x) => s + x.o.price_delta * x.n, 0)
// how many different options of the group are picked: the group's limit is on kinds, not portions
const groupCount = (l: Line, g: OptionGroup) => g.options.reduce((s, o) => s + (l.picks[o.id] ? 1 : 0), 0)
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

function addLine(item: Item, picks: Record<number, number> = {}) {
  const l: Line = { key: nextKey++, item, qty: 1, picks, note: '', tags: [] }
  lines.value.push(l)
  selKey.value = l.key
}
function copyLine(l: Line) {
  const c: Line = { ...l, key: nextKey++, picks: { ...l.picks }, tags: [...l.tags] }
  lines.value.splice(lines.value.indexOf(l) + 1, 0, c)
  selKey.value = c.key
}
// The note cell (docs/OPTION_TEMPLATE_DESIGN.md §4.5): every item has its
// item note; on an item with tags (its free templates, the item note's own)
// it opens a panel of them under the cell (from the bottom on a phone). What is typed filters the tags; Enter picks the first match, or
// keeps the words as the note when nothing matches. Tab or Esc closes it.
const noteKey = ref(0)
const notePos = ref<Record<string, string>>({})
const hasNotes = (it: Item) => (it.notes ?? []).some(n => n.tags.length > 0)
const noteMax = (it: Item) => itemNote(it)?.max_chars ?? 50
const noteLine = computed(() => lines.value.find(x => x.key === noteKey.value && hasNotes(x.item)) ?? null)
const noteTagsOf = (l: Line) => cartTags(l.item, l.tags)
function openNote(l: Line, e: Event) {
  selKey.value = l.key
  if (!hasNotes(l.item)) return
  const r = ((e.target as HTMLElement).closest('.note-cell') as HTMLElement).getBoundingClientRect()
  const w = Math.max(r.width, 300), left = Math.min(r.left, window.innerWidth - w - 8)
  notePos.value = { top: `${r.bottom + 4}px`, left: `${Math.max(8, left)}px`, width: `${w}px` }
  noteKey.value = l.key
  // a phone: the panel covers the row, so it has its own box to type in
  if (window.matchMedia('(max-width: 1000px)').matches) void nextTick(() => notePopIn.value?.focus())
}
const notePopIn = ref<HTMLInputElement>()
function noteMatch(l: Line) {
  const q = l.note.trim().toLowerCase()
  if (!q) return null
  for (const g of l.item.notes ?? []) for (const x of g.tags) if (mn(x).toLowerCase().includes(q) || x.name.toLowerCase().includes(q)) return { g, x }
  return null
}
function noteEnter(l: Line) {
  const hit = noteMatch(l)
  if (hit) { if (!l.tags.includes(hit.x.id)) l.tags = toggleTag(l.tags, hit.g, hit.x.id); l.note = '' }
  else noteKey.value = 0
}
function dropTag(l: Line, id: number) { l.tags = l.tags.filter(x => x !== id) }
function removeLine(l: Line) { lines.value = lines.value.filter(x => x !== l) }
function setQty(l: Line, d: number) { l.qty = Math.max(1, Math.min(999, l.qty + d)) }
function setAddon(l: Line, g: OptionGroup, id: number, d: number) {
  const n = (l.picks[id] ?? 0) + d
  if (d > 0 && !l.picks[id] && groupCount(l, g) >= g.max_select) return
  if (n > 20) return
  if (n <= 0) delete l.picks[id]
  else l.picks[id] = n
}

// The add-on box under the selected dish: type a code or a name, Enter adds one.
const addonQ = ref('')
const addonHits = computed(() => {
  const l = lines.value.find(x => x.key === selKey.value)
  const q = addonQ.value.trim().toLowerCase()
  if (!l || !q) return []
  // an exact topping code (AC02) comes first, then codes and names that contain the text
  const rank = (o: { code?: string; name: string; name_en: string }) => (o.code ?? '').toLowerCase() === q ? 0
    : (o.code ?? '').toLowerCase().startsWith(q) ? 1 : o.name.toLowerCase().includes(q) || o.name_en.toLowerCase().includes(q) ? 2 : 9
  return optionsOf(l).filter(x => !isSpec(x.g) && !x.o.sold_out && rank(x.o) < 9)
    .sort((x, y) => rank(x.o) - rank(y.o)).slice(0, 6)
})
function addAddon(l: Line) {
  const x = addonHits.value[0]
  if (!x) return
  setAddon(l, x.g, x.o.id, 1)
  addonQ.value = ''
}

// ---------- choosing a dish ----------
const pickQ = ref(''), pickAt = ref(0), pickOpen = ref(false)
const pickInput = ref<HTMLInputElement>()
const hits = computed(() => {
  const q = pickQ.value.trim().toLowerCase()
  if (!q) return []
  const code = items.value.filter(i => (i.code ?? '').toLowerCase().startsWith(q))
  const name = items.value.filter(i => !code.includes(i) && (i.name.toLowerCase().includes(q) || i.name_en.toLowerCase().includes(q)))
  return [...code, ...name].slice(0, 8)
})
watch(pickQ, () => { pickAt.value = 0; pickOpen.value = true })
// On a phone the list of dishes opens under the box: bring the box to the top first.
function pickFocus(e: FocusEvent) {
  pickOpen.value = true
  if (window.matchMedia('(max-width: 1000px)').matches) (e.target as HTMLElement).closest('.pick')?.scrollIntoView({ block: 'start', behavior: 'smooth' })
}
function pickKey(e: KeyboardEvent) {
  if (e.key === 'ArrowDown') { pickAt.value = Math.min(pickAt.value + 1, hits.value.length - 1); e.preventDefault() }
  else if (e.key === 'ArrowUp') { pickAt.value = Math.max(pickAt.value - 1, 0); e.preventDefault() }
  else if (e.key === 'Enter') { e.preventDefault(); const it = hits.value[pickAt.value]; if (it) choose(it) }
  else if (e.key === 'Escape') pickOpen.value = false
}
function choose(it: Item) {
  if (!forceOK(it)) return
  pickQ.value = ''; pickOpen.value = false
  if (it.groups.some(g => isSpec(g) || g.min_select > 0)) { openSpec(it); return }
  addLine(it)
  void nextTick(() => pickInput.value?.focus())
}

// The spec sheet: shown for a dish with a size or a choice it must have.
const spec = ref<{ item: Item; picks: Record<number, number> } | null>(null)
function openSpec(it: Item) {
  // the choices the store picked to start with (中杯), else the first of a size the dish must have
  const picks: Record<number, number> = presets(it)
  for (const g of it.groups) if (isSpec(g) && g.min_select > 0 && !g.options.some(o => picks[o.id])) {
    const o = g.options.find(o => !o.sold_out)
    if (o) picks[o.id] = 1
  }
  spec.value = { item: it, picks }
}
function specToggle(g: OptionGroup, id: number) {
  const p = spec.value!.picks
  const o = g.options.find(x => x.id === id)
  if (o && !p[id] && !forceOK(o)) return
  if (isSpec(g)) { for (const o of g.options) delete p[o.id]; p[id] = 1; return }
  if (p[id]) delete p[id]
  else if (g.options.reduce((s, o) => s + (p[o.id] ? 1 : 0), 0) < g.max_select) p[id] = 1
}
const specMissing = computed(() => spec.value?.item.groups.find(g => g.options.reduce((s, o) => s + (spec.value!.picks[o.id] ?? 0), 0) < g.min_select) ?? null)
function specAdd() {
  if (!spec.value || specMissing.value) return
  addLine(spec.value.item, { ...spec.value.picks })
  spec.value = null
  void nextTick(() => pickInput.value?.focus())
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
const memberQ = ref(''), memberHits = ref<StoreMember[]>([]), memberAt = ref(0), memberOpen = ref(false)
const memberMsg = ref<'' | 'found' | 'not_found'>('')
const pad = (n: number) => String(n).padStart(6, '0')
let memberTimer = 0, quietQ = false
// the number put in the box by the page itself is not a search
function showNo(n: number) { quietQ = true; memberQ.value = pad(n); void nextTick(() => { quietQ = false; memberOpen.value = false }) }
watch(memberQ, q => {
  clearTimeout(memberTimer)
  // hits of what was typed before must not be taken for this
  memberAt.value = 0; memberHits.value = []
  if (!q.trim() || quietQ) return
  memberTimer = window.setTimeout(async () => {
    const r = await get<{ members: StoreMember[] }>(`${base}/members?q=${encodeURIComponent(q.trim())}&${bq()}`).catch(() => ({ members: [] }))
    if (memberQ.value === q) { memberHits.value = r.members; memberOpen.value = true }
  }, 200)
})
function memberKey(e: KeyboardEvent) {
  if (e.key === 'ArrowDown') { memberAt.value = Math.min(memberAt.value + 1, memberHits.value.length - 1); e.preventDefault() }
  else if (e.key === 'ArrowUp') { memberAt.value = Math.max(memberAt.value - 1, 0); e.preventDefault() }
  else if (e.key === 'Enter') { e.preventDefault(); void findMember() }
  else if (e.key === 'Escape') memberOpen.value = false
}
// fill shows member x. The delivery fee the staff set by hand goes with the
// customer it was agreed with: another member starts from the worked-out fee,
// the same member saved (same) keeps it (review 5b80f72 F02-11: "save the
// member" dropped a fee of 15 back to the zone's 49 without a word).
function fill(x: StoreMember, same = false) {
  const sp = splitPhone(x.phone)
  resetUnit()
  Object.assign(f, { no: x.no, status: x.status, expires: x.expires_at, name: x.name, source: x.source, contact: x.contact,
    line: x.address_line, unit: x.address_unit, addrNote: x.address_note, lat: x.lat, lng: x.lng, note: x.note, placeName: x.place_name ?? '', placeId: x.place_id ?? '',
    pin: x.lat != null ? (x.pin_source || 'mine') as PinSource : '',
    phone: sp && sp.dial === dial.value ? sp.local : x.phone })
  savedLine()
  wrongAddr.value = false
  stats.value = x.stats ?? null
  showNo(x.no)
  if (f.line && !same) feeOverride.value = null
}
async function openMember(no: number) {
  try {
    fill(await get<StoreMember>(`${base}/members/${no}?${bq()}`))
    memberMsg.value = 'found'
  } catch {
    // another customer is being looked for: forget the one shown
    const q = memberQ.value
    if (f.no) clearMember()
    memberQ.value = q; memberMsg.value = 'not_found'
  }
}
async function findMember() {
  const hit = memberOpen.value ? memberHits.value[memberAt.value] : undefined
  if (hit) return openMember(hit.no)
  const q = memberQ.value.trim()
  if (/^\d{1,8}$/.test(q)) return openMember(Number(q))
  if (memberHits.value.length === 1) return openMember(memberHits.value[0].no)
  memberMsg.value = q ? 'not_found' : ''
}
async function newMember() {
  error.value = ''
  try {
    const x = await post<StoreMember>(`${base}/members?${bq()}`)
    // a new number for the customer being typed in: keep what is already filled
    Object.assign(f, { no: x.no, status: x.status, expires: x.expires_at })
    stats.value = null; memberMsg.value = ''
    showNo(x.no)
  } catch (e) { error.value = errText(e) }
}
function clearMember() {
  resetUnit()
  Object.assign(f, { no: 0, status: '', expires: null, phone: '', name: '', source: '', contact: '', line: '', unit: '', addrNote: '', lat: null, lng: null, note: '', placeName: '', placeId: '', pin: '' })
  stats.value = null; memberQ.value = ''; memberMsg.value = ''
  wrongAddr.value = false; chatLoc.value = null; pastedMember.value = 0
}
const now = ref(Date.now())
const clock = window.setInterval(() => (now.value = Date.now()), 20000)
onBeforeUnmount(() => { clearInterval(clock); clearTimeout(hintTimer); clearTimeout(autoTimer); clearTimeout(chatTimer) })
const minutesLeft = computed(() => f.expires ? Math.max(0, Math.ceil((new Date(f.expires).getTime() - now.value) / 60000)) : 0)

const phoneE164 = computed(() => f.phone.trim().startsWith('+') ? '+' + f.phone.replace(/\D/g, '') : f.phone.trim() ? e164(dial.value, f.phone) : '')
const memberBody = () => ({ no: f.no, phone: phoneE164.value, name: f.name, source: f.source, contact: f.contact,
  // the address without the unit typed in it: the unit is in its own box (docs/ADDRESS_UNIT_DESIGN.md §5)
  address_line: service.value === 'delivery' || f.line ? lineFree.value : '', address_unit: f.unit.trim(), address_note: f.addrNote,
  place_name: f.placeName, place_id: f.placeId,
  lat: f.lat, lng: f.lng, note: f.note, pin_source: f.lat != null ? f.pin : '' })
const saved = ref(false)
async function saveMember() {
  error.value = ''
  try {
    fill(await put<StoreMember>(`${base}/members/${f.no}?${bq()}`, memberBody()), true)
    saved.value = true; setTimeout(() => (saved.value = false), 2500)
  } catch (e) { error.value = errText(e) }
}

// ---------- the address ----------
const service = ref<'delivery' | 'pickup'>('delivery')
const zoneId = ref<number | null>(null)
const listMode = computed(() => store.value?.branch.zone_mode === 'list')
const feeOverride = ref<number | null>(null)
const picking = ref(false)
const hintsOpen = ref(false), hints = ref<AddressHint[]>([])
let hintTimer = 0, hintSeq = 0, autoTimer = 0
// The address box offers, in order: this number's own addresses, the
// platform's address book (this store's region), the store's past deliveries,
// and last "More": Google's suggestions. While our own data has something to
// offer, Google is asked only once staff move onto "More", since every Google
// lookup is paid for. When it has nothing for what is typed, there is nothing
// to choose from, so Google is asked without waiting to be told: once typing
// has paused, and for three letters or more.
const mapKey = ref('')
onMounted(() => { void mapsKey().then(k => (mapKey.value = k)) })
// weak: Places could not be asked, so the list is the geocoder's (streets, not named places)
const gq = reactive({ list: [] as Place[], loading: false, asked: '', weak: false })
type Row = { k: 'hint'; h: AddressHint; head?: string } | { k: 'more' } | { k: 'google'; p: Place; head?: string }
const HEADS: Record<string, string> = { mine: 'vo.hints_mine', book: 'vo.hints_book', store: 'vo.hints_store' }
const rows = computed<Row[]>(() => {
  const out: Row[] = []
  for (const kind of ['mine', 'book', 'store']) {
    hints.value.filter(h => (h.kind ?? (h.mine ? 'mine' : 'store')) === kind)
      .forEach((h, i) => out.push({ k: 'hint', h, head: i === 0 ? t(HEADS[kind]) : undefined }))
  }
  if (mapKey.value && f.line.trim()) {
    out.push({ k: 'more' })
    gq.list.forEach((p, i) => out.push({ k: 'google', p, head: i === 0 ? t('vo.hints_google') : undefined }))
  }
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
// the unit box follows the address: what was filled from it changes with it (Q3: after what staff wrote).
// Only the rules' unit: what staff wrote is theirs, and never changed from here.
watch(() => ruleSpan.value?.unit ?? '', u => {
  const was = unitAuto.value
  let box = f.unit
  if (was && hasUnit(box, was)) box = swapUnit(box, was, u)
  else if (u && !hasUnit(box, u)) box = [box.trim(), u].filter(Boolean).join(' ')
  unitAuto.value = u
  if (box !== f.unit) { ownUnit = true; f.unit = box.slice(0, 100) }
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
function lineInput() {
  addrTurn++
  // a typed address is no longer where the pin is
  f.lat = f.lng = null; f.placeId = ''; f.pin = ''; pastedMember.value = 0
  if (!keepsName(lineFree.value, f.placeName)) f.placeName = ''
  // the "more" row of the last words is not still loading (review 5b80f72 F02-23)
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
  if (hintsOpen.value && mapKey.value && f.lat == null && googleNext(addresses, lineFree.value)) {
    autoTimer = window.setTimeout(() => { if (n === hintSeq && hintsOpen.value) void loadGoogle() }, AUTO_WAIT)
  }
}
// "More" was reached: ask Google once for what is typed now.
async function loadGoogle() {
  const q = lineFree.value.trim()
  if (!mapKey.value || !q || gq.asked === q) return
  gq.asked = q; gq.loading = true
  const b = store.value?.branch
  const near = b?.lat != null && b?.lng != null ? [b.lat, b.lng] as [number, number] : undefined
  const ask = (x: string) => suggestPlaces(mapKey.value, x, { country: b?.country_code || undefined, near }).catch(() => ({ places: [] as Place[], weak: false }))
  let r = await ask(q)
  // Google seldom knows the buildings of a compound: nothing with it, the compound without it (§20, Q8)
  const bare = withoutBuilding(q)
  if (!r.places.length && bare !== q && gq.asked === q) r = await ask(bare)
  if (gq.asked !== q) return
  gq.list = r.places; gq.weak = r.weak; gq.loading = false
}
function useHint(h: AddressHint) {
  addrTurn++
  // the building typed stays: an address without it is its compound, whose pin is not the building's (§20)
  const line = withBuilding(h.line, building.value), compound = line !== h.line
  // the unit typed now is the one the customer just said (Q4)
  const kept = keptFor(f.line, uspan.value, line)
  Object.assign(f, { line: withUnit(kept, line), unit: kept ? f.unit : h.unit || f.unit, addrNote: h.note || f.addrNote, lat: h.lat, lng: h.lng,
    placeName: h.place_name ?? '', placeId: h.place_id ?? '',
    pin: h.lat != null ? (compound ? 'compound' : (h.pin || h.kind || 'store')) as PinSource : '' })
  if (!kept) savedLine()
  chosenLine = f.line
  hintsOpen.value = false
  if (deskPasted) deskPasted.hinted = true
}
async function useGoogle(p: Place) {
  const mine = ++addrTurn
  hintsOpen.value = false
  const typed = f.line, span = uspan.value, bld = building.value
  // The place's name first, then its full street address (house number,
  // street, district), which only comes once it is chosen. What the list
  // showed beside the name is just enough to tell two places apart.
  const full = p.at ? null : await p.open?.() ?? null
  if (mine !== addrTurn) return
  const at = p.at ?? full?.at ?? null
  const place = joined(p.label, full?.address || p.detail || '').slice(0, 300)
  // the building typed stays with the place; the place's pin is then its compound's (§20)
  const line = withBuilding(place, bld).slice(0, 300)
  f.lat = at ? at[0] : null; f.lng = at ? at[1] : null
  f.placeId = at ? full?.id || p.id || '' : ''
  f.pin = at ? (line !== place ? 'compound' : 'google') : ''
  // a suggestion with a second line is a place by name; a bare street address is not
  f.placeName = (full?.address || p.detail) && keepsName(line, p.label) ? p.label : ''
  f.line = chosenLine = withUnit(keptFor(typed, span, line), line)
  gq.list = []; gq.asked = ''; gq.weak = false; gq.loading = false
}
function pickRow(r: Row) {
  if (r.k === 'hint') useHint(r.h)
  else if (r.k === 'google') void useGoogle(r.p)
  else void loadGoogle()
}
function hover(i: number) {
  hintAt.value = i
  if (rows.value[i]?.k === 'more') void loadGoogle()
}
function addrKey(e: KeyboardEvent) {
  if (!hintsOpen.value || !rows.value.length) return
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault()
    const n = rows.value.length
    hover(e.key === 'ArrowDown' ? (hintAt.value + 1) % n : (hintAt.value - 1 + n) % n)
  } else if (e.key === 'Enter' && hintAt.value >= 0 && !e.isComposing) {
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
const origin = location.origin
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
  if (!f.line.trim()) {
    if (name) { f.line = name.slice(0, 300); f.placeName = keepsName(f.line, name) ? name : '' }
    else {
      const k = mapKey.value
      const street = k ? await streetAt(k, at).catch(() => '') : ''
      // staff typed or chose another address meanwhile: theirs stays
      if (mine !== addrTurn || f.line.trim()) return
      f.line = street || `${at[0].toFixed(5)}, ${at[1].toFixed(5)}`
    }
  }
}

// "改用送达点": the place where the rider handed the last order over (§11.2)
function useDrop(h: AddressHint) {
  useHint(h)
  Object.assign(f, { lat: h.drop_lat ?? f.lat, lng: h.drop_lng ?? f.lng, placeId: '', pin: 'rider' })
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
    pasting.value = false
    flash(t(x instanceof ApiError && x.code === 'RATE_LIMITED' ? 'mad.paste_often' : 'mad.paste_failed'))
    return
  }
  pasting.value = false
  deskPasted = null
  await fillPaste(r, false)
  // the rules are not sure: the model is asked; what it says fills in the boxes staff have not changed since (section 8)
  if (r.more && r.parse_id) {
    try {
      const m = await deskPaste(bid, body, brandPick.value, [], { parse_id: r.parse_id, model: true })
      if (n === pasteSeq && m.model === 'ok') { await fillPaste(m, true); flash(t('mad.model_done')) }
    } catch { /* the rules' reading stands */ }
  }
}
async function fillPaste(r: PasteResult, again: boolean) {
  const was = deskPasted
  // a box is filled when empty, and again (the model) when it still has what the paste put there
  const free = (now: string, k: 'name' | 'phone' | 'unit' | 'note' | 'line') => !now.trim() || (again && !!was && now === was[k])
  const fl = r.fields, got: string[] = []
  if (fl.phone?.v && free(f.phone, 'phone')) { const sp = splitPhone(fl.phone.v); f.phone = sp && sp.dial === dial.value ? sp.local : fl.phone.v; got.push(t('mad.got.phone')) }
  if (fl.name?.v && free(f.name, 'name')) { f.name = fl.name.by === 'member' && r.member?.name ? r.member.name : titled(fl.name.v, fl.name.title || undefined); got.push(t('mad.got.name')) }
  const addr = fl.address?.v ?? '', unit = fl.unit?.v ?? ''
  // a unit with the address stays in it, marked, and goes into the unit box from there (§5)
  const unitIn = !!unit && !!addr
  if (unit && (unitIn || free(f.unit, 'unit'))) { if (!unitIn) f.unit = unit.slice(0, 100); got.push(t('mad.got.unit')) }
  const note = noteWith(r, t('mad.alt'))
  if (note && free(f.addrNote, 'note')) f.addrNote = note.slice(0, 300)
  if (addr && (!again || free(f.line, 'line'))) {
    resetUnit(); f.line = unitIn ? withUnit(inStreet(unit, addr) ? '' : unit, addr) : addr.slice(0, 300)
    // the model's second look fills the street; the pin the first one took
    // from a map link stays (review 5b80f72 F02-10)
    if (!again) { f.placeName = ''; f.placeId = ''; f.lat = f.lng = null; f.pin = '' }
  }
  const remember = () => {
    if (r.parse_id) deskPasted = { id: r.parse_id, name: f.name, phone: f.phone, unit: f.unit, note: f.addrNote, line: f.line, hinted: was?.hinted ?? false }
  }
  if (again) { remember(); if (addr && f.line === deskPasted?.line && f.lat == null) void nextTick(() => { addrBox.value?.focus(); lineInput() }); return }
  const at = pointOf(r), point = fl.point
  if (at) {
    f.line = addr ? f.line : ''
    await pinTo(at, 'paste', point?.name ?? '')
    got.unshift(t(point?.plus ? 'mad.got.plus' : point?.link ? 'mad.got.link' : 'mad.got.point'))
  } else if (point) {
    // a link with only a name, or one that could not be opened: look it up, for staff to choose (§6)
    f.lat = f.lng = null; f.pin = ''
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
const pinZone = computed(() => f.lat != null && f.lng != null && !listMode.value ? zoneAt(deskZones.value, [f.lat, f.lng]) : null)
const fromShop = computed(() => f.lat != null && f.lng != null && shopAt.value ? metres(shopAt.value, [f.lat, f.lng]) : null)
const tooFar = computed(() => {
  const lim = shopAt.value && !listMode.value ? farLimit(deskZones.value, shopAt.value) : null
  return lim != null && fromShop.value != null && fromShop.value > lim
})
// the server's price has the last word: it takes a pin just outside an area's
// outline as that area's (the store's tolerance)
const outZone = computed(() => f.lat != null && !listMode.value && feeOverride.value == null && deskZones.value.length > 0 && !pinZone.value && !quote.value?.zone_name)
const hintOut = (h: AddressHint) => h.lat != null && !h.zone_name && !listMode.value
// "距店 1.2 公里 · B 区 · 送过 3 次", or "不在配送区" where no area takes it
function hintFacts(h: AddressHint): { text: string; id?: string }[] {
  const out: { text: string; id?: string }[] = []
  if (h.store_m != null) out.push({ text: t('mad.from_store', { d: fmtDist(h.store_m) }) })
  if (h.zone_name) out.push({ text: h.zone_name })
  else if (hintOut(h)) out.push({ text: t('mad.out'), id: 'mo-hint-out' })
  if (h.uses) out.push({ text: t('mad.uses', { n: h.uses }) })
  return out
}
function adjustFee() {
  const v = prompt(t('vo.fee_prompt'), feeOverride.value != null ? String(feeOverride.value / 100) : '')
  if (v === null) return
  feeOverride.value = v.trim() === '' || isNaN(Number(v)) ? null : Math.max(0, Math.round(Number(v) * 100))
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
const orderBody = () => ({
  brand_id: brandPick.value, member: memberBody(), service_type: service.value, zone_id: listMode.value ? zoneId.value : null,
  items: lines.value.map(l => ({ item_id: l.item.id, qty: l.qty, note: l.note, note_tag_ids: l.tags,
    option_ids: Object.entries(l.picks).flatMap(([id, n]) => Array(n).fill(Number(id))) })),
  scheduled_for: when.value || null, delivery_fee: service.value === 'delivery' ? feeOverride.value : null,
  note: orderNote.value, note_tag_ids: orderTags.value, staff_note: staffNote.value, accept: accept.value,
  adjust: adjust.value, pay: payChannel.value ? { type: 'online', channel_id: payChannel.value } : null,
  force_stock: force.value, cash_tender: service.value === 'delivery' && !payChannel.value && tender.value ? tender.value : null,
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
const tenderKeys = computed(() => cashKeys(quote.value?.totals.total ?? 0, cashTable.value))
// the amount grew past it: not said any more
watch(() => quote.value?.totals.total ?? 0, d => { if (tender.value && tender.value < d) tender.value = 0 })
function openAdjust() {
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
watch(() => JSON.stringify(orderBody().items), () => {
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
const quoteInputs = () => JSON.stringify([brandPick.value, orderBody().items, service.value, zoneId.value, f.lat, f.lng, feeOverride.value, when.value, phoneE164.value, roundTags.value, adjust.value, force.value])
let quotedFor = ''
watch(quoteInputs, () => {
  clearTimeout(quoteTimer)
  quoteTimer = window.setTimeout(requote, 300)
})
async function requote() {
  const seq = ++quoteSeq, key = quoteInputs()
  if (appendId) return requoteAddon(seq, key)
  if (!lines.value.length) { quote.value = null; quoteError.value = ''; return }
  try {
    const q = await post<Quote>(`${base}/staff-quotes`, orderBody())
    if (seq === quoteSeq) { quote.value = q; quoteError.value = ''; quotedFor = key }
  } catch (e) {
    if (seq !== quoteSeq) return
    quote.value = null
    // a delivery not yet located is the usual state while typing: say nothing
    quoteError.value = e instanceof ApiError && e.code === 'OUT_OF_ZONE' && f.lat == null && !listMode.value ? '' : errText(e)
  }
}
async function requoteAddon(seq: number, key: string) {
  if (!lines.value.length) { aq.value = null; quoteError.value = ''; return }
  try {
    const q = await post<AddonQuote>(`/merchant/orders/${appendId}/append/quote`, { items: orderBody().items, round_tags: roundTags.value, force_stock: force.value })
    if (seq === quoteSeq) { aq.value = q; quoteError.value = ''; quotedFor = key }
  } catch (e) {
    if (seq !== quoteSeq) return
    aq.value = null; quoteError.value = addonErr(e)
  }
}
const totals = computed(() => quote.value?.totals ?? null)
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
const total = computed(() => totals.value?.total ?? (lines.value.length ? subtotal.value + (store.value?.branch.packaging_fee ?? 0) : 0))
const extra = computed(() => aq.value?.extra ?? subtotal.value)
const promo = computed(() => {
  // the offer this order gets, else the one it could get
  const tt = totals.value
  if (tt?.promotion_id) return pick(tt.promotion_name, tt.promotion_name_en)
  const p = store.value?.promotions?.find(p => p.live_now && (service.value === 'delivery' ? p.applies_delivery : p.applies_pickup))
  return p ? promoLabel(p, cur.value) : ''
})
const feeText = computed(() => {
  if (service.value === 'pickup') return '—'
  if (!totals.value) return t('vo.unknown')
  return totals.value.delivery_fee ? m(totals.value.delivery_fee) : t('vo.free')
})

function errText(e: unknown): string {
  if (e instanceof ApiError) {
    const k = `vo.err.${e.code}`
    if (has(k)) return t(k, { s: e.details?.minimum != null ? m(e.details.minimum) : '' })
  }
  return (e as Error).message
}

// ---------- copying ----------
async function copy(text: string) {
  try { await navigator.clipboard.writeText(text); return } catch { /* fall back below */ }
  const ta = document.createElement('textarea')
  ta.value = text; document.body.appendChild(ta); ta.select()
  try { document.execCommand('copy') } finally { ta.remove() }
}
const toast = ref('')
function flash(s: string) { toast.value = s; setTimeout(() => { if (toast.value === s) toast.value = '' }, 2200) }

// The message for the customer. Before ordering it lists what was put in; after, it is the order itself.
function message(o?: Order, token?: string): string {
  const name = brand.value && deliveryBrands().length > 1 ? brand.value.name : store.value ? store.value.branch.name : ''
  const out: string[] = []
  if (o) out.push(t('vo.msg.head', { store: name, no: o.public_no }))
  const rows = o ? o.items.filter(i => i.prep_status !== 'cancelled').map(i => ({ code: items.value.find(x => x.id === i.item_id)?.code ?? '', name: giftMark(i.gift) + i.name, qty: i.qty, sum: i.line_total,
    opts: [...i.options.map(x => x.name), ...(i.note_tags ?? []).map(x => x.name)], note: i.note }))
    : lines.value.map(l => ({ code: l.item.code ?? '', name: l.item.name, qty: l.qty, sum: unit(l) * l.qty,
      opts: [...optionsOf(l).filter(x => x.n).map(x => x.n > 1 ? `${x.o.name} ×${x.n}` : x.o.name), ...noteTagsOf(l)], note: l.note }))
      .concat(giftRows.value.map(g => ({ code: items.value.find(x => x.id === g.item_id)?.code ?? '', name: giftMark(true) + g.name, qty: g.qty, sum: 0, opts: [], note: '' })))
  for (const r of rows) {
    const extra = [...r.opts, r.note].filter(Boolean).join('，')
    out.push(`${r.code ? r.code + ' ' : ''}${r.name}${extra ? `（${extra}）` : ''} ×${r.qty}　${m(r.sum)}`)
  }
  const tt = o?.totals ?? totals.value
  if (tt) {
    const svc = o?.service_type ?? service.value
    out.push(t('vo.msg.fees', { p: m(tt.packaging_fee), d: tt.discount ? '−' + m(tt.discount) : '—',
      f: svc === 'pickup' ? '—' : tt.delivery_fee ? m(tt.delivery_fee) : t('vo.free') }))
    // paid online already: the message says so, not "cash on delivery" (review 5b80f72 F02-12)
    const paid = o ? o.pay_type === 'online' || o.payment_status === 'paid' : !!payChannel.value
    out.push(t('vo.msg.total', { s: m(tt.total), pay: t(paid ? 'ck.paid_online' : svc === 'pickup' ? 'pay_at_pickup' : 'cod') }))
  }
  if (o) {
    if (o.service_type === 'pickup') out.push(t('vo.msg.pickup', { s: seqText(o) || o.public_no }))
    else out.push(t('vo.msg.addr', { s: addrText(o, '，') }))
    if (o.scheduled_for) out.push(t('vo.msg.when', { s: whenText(o.scheduled_for, o.timezone) }))
    if (token) out.push(t('vo.msg.link', { s: `${location.origin}/o/${token}` }))
  } else if (service.value === 'delivery' && f.line) out.push(t('vo.msg.addr', { s: addrText({ address_line: lineFree.value, address_unit: f.unit, place_name: f.placeName }, '，') }))
  return out.join('\n')
}
async function copyDraft() { await copy(message()); flash(t('vo.copied')) }

// ---------- replies (话术) ----------
const scriptsOpen = ref(false), scriptsEditing = ref(false), scriptsText = ref('')
// the replies are read again once saved: scriptsVer is read where they are
// worked out, so a save shows at once (review 5b80f72 F02-9)
const scriptsVer = ref(0)
const scriptList = computed(() => {
  void scriptsVer.value
  return (keepGet('mo-scripts') ?? t('vo.scripts_default', { store: (deliveryBrands().length > 1 ? brand.value?.name : '') || store.value?.branch.name || '' }))
    .split('\n').map(s => s.trim()).filter(Boolean)
})
function editScripts() { scriptsText.value = scriptList.value.join('\n'); scriptsEditing.value = true }
function saveScripts() { keepSet('mo-scripts', scriptsText.value); scriptsVer.value++; scriptsEditing.value = false }
async function copyScript(s: string) { await copy(s); flash(t('vo.copied')); scriptsOpen.value = false }

// ---------- placing ----------
const placing = ref(false)
// Pressing again with nothing changed is the same request: after a lost
// answer it finds the order the first try made instead of making another.
const placeKeys = stableKey(), addonKeys = stableKey()
const done = ref<{ order: Order; token: string; text: string } | null>(null)
// placing stays on through a second try (sold anyway): the button is not
// pressable again half way (review 5b80f72 F02-25)
async function place() {
  error.value = ''
  if (!lines.value.length) { error.value = t('vo.need_items'); return }
  if (placing.value) return
  placing.value = true
  try { await (appendId ? placeAddon() : placeNew()) } finally { placing.value = false }
}
async function placeNew(): Promise<void> {
  try {
    // a discount or a payment taken now is checked against the amount the staff saw
    if ((adjust.value || payChannel.value) && !await freshQuote()) return
    const body = { ...orderBody(), expected_total: adjust.value || payChannel.value ? totals.value!.total : null }
    const r = await post<{ order: Order; member: StoreMember; access_token: string }>(`${base}/staff-orders`, body,
      { 'Idempotency-Key': placeKeys.for(body), ...(adjust.value && approval.value ? { 'X-Approval': approval.value } : {}) })
    placeKeys.done()
    tellPasted()
    if (adjust.value) approval.value = ''
    const text = message(r.order, r.access_token)
    done.value = { order: r.order, token: r.access_token, text }
    await copy(text)
    void loadRecent()
  } catch (e) {
    if (forceAgain(e)) return placeNew()
    error.value = errText(e)
  }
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
    const text = addonMessage(r.order, r.seq, r.access_token)
    doneSeq.value = r.seq
    done.value = { order: r.order, token: r.access_token, text }
    target.value = r.order
    // the dishes are on the order now, shown with it above
    lines.value = []; aq.value = null; roundTags.value = []
    await copy(text)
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
function next() {
  done.value = null
  lines.value = []; clearMember()
  feeOverride.value = null; zoneId.value = null; when.value = ''; orderNote.value = ''; orderTags.value = []; staffNote.value = ''
  adjust.value = null; payChannel.value = 0; tender.value = 0; approvedNote.value = ''
  // nothing of the last customer's: not their addresses (where the map
  // starts), nor the manager's approval given for their order (review
  // 5b80f72 F02-27)
  hints.value = []; hintsFor.value = ''; hintsOpen.value = false; approval.value = ''; addrTurn++
  quote.value = null; quoteError.value = ''; error.value = ''
  void nextTick(() => document.querySelector<HTMLInputElement>('[data-testid="mo-member"]')?.focus())
}
function onKey(e: KeyboardEvent) { if (done.value && e.key === 'Enter') { e.preventDefault(); if (appendId) router.push('/merchant/orders'); else next() } }
onMounted(() => window.addEventListener('keydown', onKey))
onBeforeUnmount(() => window.removeEventListener('keydown', onKey))

// ---------- the column on the right: waiting and recent orders by staff ----------
const recent = ref<Order[]>([])
async function loadRecent() {
  const r = await get<{ orders: Order[] }>(`${base}/orders?scope=active`).catch(() => ({ orders: [] as Order[] }))
  recent.value = r.orders
}
void loadRecent()
const waiting = computed(() => recent.value.filter(o => o.acceptance_status === 'pending'))
const byStaff = computed(() => recent.value.filter(o => o.order_source).slice(0, 8))
const srcText = (s: string) => has(`vo.src.${s}`) ? t(`vo.src.${s}`) : s
</script>

<template>
  <div class="mo warm" data-testid="manual-order">
    <div class="mo-top">
      <button class="back" @click="router.push('/merchant/orders')"><span class="rtl-flip">‹</span> {{ t('vo.back') }}</button>
      <h1 v-if="appendId" data-testid="ao-title">{{ t('ao.m.title', { no: target?.public_no ?? '' }) }}</h1>
      <h1 v-else data-testid="mo-title">{{ t('pos.delivery') }}</h1>
      <span v-if="appendId && target" class="tstate">{{ targetState }}</span>
      <BrandSeg v-if="!appendId && deliveryBrands().length > 1" v-model="brandPick" :brands="deliveryBrands()" class="mo-brands" data-testid="mo-brands"
        @update:model-value="clearMember()" />
      <span class="store">{{ store?.branch.name }}</span>
    </div>
    <div v-if="loadError || targetErr" class="banner bad" style="margin:12px">{{ loadError || targetErr }}</div>
    <div v-if="target?.addon && !target.addon.open" class="banner bad" style="margin:12px" data-testid="ao-closed">{{ t('ao.closed') }}</div>
    <div class="mo-body">
      <!-- the dishes -->
      <div v-if="noteLine" class="note-mask" @click="noteKey = 0"></div>
      <div v-if="noteLine" class="note-pop" :style="notePos" data-testid="mo-note-pop" @mousedown.prevent>
        <div class="np-head"><b>{{ mn(noteLine.item) }}</b><span class="muted small">{{ t('nt.free') }}</span>
          <button type="button" class="np-done" @click="noteKey = 0">{{ t('nt.done') }}</button></div>
        <input ref="notePopIn" v-model="noteLine.note" class="note-in np-in" :maxlength="noteMax(noteLine.item)" :placeholder="t('vo.note_ph')" data-testid="mo-note-pop-in"
          @keydown.enter.prevent="noteEnter(noteLine)" @keydown.esc="noteKey = 0" />
        <NotePicker v-model="noteLine.tags" :groups="noteLine.item.notes ?? []" :filter="noteLine.note.trim()" />
        <div v-if="noteLine.note.trim() && !noteMatch(noteLine)" class="muted small np-foot">{{ t('nt.enter_note', { s: noteLine.note.trim() }) }}</div>
      </div>
      <section class="order">
        <PlaceDesk v-if="picking && store" class="mo-picker" :slug="store.branch.slug" :currency="cur" :start="mapStart"
          :name="f.lat != null ? lineFree : ''" :query="f.lat == null ? lineFree : ''" :zones="listMode ? undefined : deskZones" side firm
          :shop="store.branch.lat != null && store.branch.lng != null ? { lat: store.branch.lat, lng: store.branch.lng, name: store.branch.name, country: store.branch.country_code } : null"
          keepable @done="picked" @close="picking = false" />
        <div class="thead"><span>{{ t('vo.col.no') }}</span><span>{{ t('vo.col.item') }}</span><span class="c">{{ t('vo.col.qty') }}</span>
          <span class="r">{{ t('vo.col.price') }}</span><span class="r">{{ t('vo.col.sum') }}</span><span>{{ t('vo.col.note') }}</span><span></span></div>
        <div class="rows" data-testid="mo-lines">
          <template v-if="target">
            <template v-for="g in itemsByBatch(target)" :key="'b' + g.seq">
              <div class="bh" data-testid="ao-batch">🔒 {{ batchTitle(g.seq) }}<template v-if="g.batch"> · {{ whenText(g.batch.at, target.timezone).split(' ').pop() }} · {{ batchSource(target, g.batch) }}</template>
                <template v-if="g.batch?.round_tags?.length"> · {{ g.batch.round_tags.join(' · ') }}</template></div>
              <div v-for="it in g.items" :key="it.id" class="tr lock" data-testid="ao-orig">
                <span class="no"></span>
                <span class="name"><span v-if="items.find(x => x.id === it.item_id)?.code" class="code">{{ items.find(x => x.id === it.item_id)?.code }}</span><span v-if="it.gift" class="gift-tag" data-testid="gift-tag">{{ t('gf.tag') }}</span><b>{{ pick(it.name, it.name_en) }}</b>
                  <span v-if="it.options.length" class="spec">{{ it.options.map(o => pick(o.name, o.name_en)).join('、') }}</span></span>
                <span class="c">{{ it.qty }}</span><span class="r">{{ m(it.unit_price) }}</span><span class="r b">{{ m(it.line_total) }}</span>
                <span class="muted small">{{ [...(it.note_tags ?? []).map(x => x.name), it.note].filter(Boolean).join(' · ') }}</span><span></span>
              </div>
            </template>
            <div class="bh add" data-testid="ao-this">＋ {{ t('ao.m.this') }} · {{ batchTitle((target.batches?.length ?? 1) + 1) }}</div>
          </template>
          <div v-if="!lines.length" class="empty muted">{{ t('vo.empty') }}</div>
          <template v-for="(l, i) in lines" :key="l.key">
            <div class="tr" :class="{ sel: l.key === selKey }" data-testid="mo-line" @click="selKey = l.key">
              <span class="no">{{ i + 1 }}</span>
              <span class="name"><span v-if="l.item.code" class="code">{{ l.item.code }}</span><b>{{ mn(l.item) }}</b>
                <span v-if="specText(l)" class="spec">{{ specText(l) }}</span></span>
              <span class="c"><span class="qty"><button :aria-label="'−'" @click.stop="setQty(l, -1)">−</button><b data-testid="mo-qty">{{ l.qty }}</b><button class="f" data-testid="mo-plus" @click.stop="setQty(l, 1)">+</button></span></span>
              <span class="r">{{ m(unit(l)) }}</span><span class="r b">{{ m(unit(l) * l.qty) }}</span>
              <div class="note-cell" :class="{ open: noteKey === l.key && hasNotes(l.item), tpl: hasNotes(l.item) }" data-testid="mo-note" @click.stop="openNote(l, $event)">
                <span v-for="n in cartTagChips(l.item, l.tags)" :key="n.id" class="nchip">{{ n.name }}<button type="button" aria-label="✕" @click.stop="dropTag(l, n.id)">✕</button></span>
                <input v-model="l.note" class="note-in" :placeholder="l.tags.length ? '' : hasNotes(l.item) ? t('nt.choose') + ' / ' + t('vo.note_ph') : t('vo.note_ph')" :maxlength="noteMax(l.item)"
                  data-testid="mo-note-in" @focus="openNote(l, $event)" @keydown.enter.prevent="noteEnter(l)" @keydown.esc="noteKey = 0" @keydown.tab="noteKey = 0" />
              </div>
              <span class="ops"><button :title="t('vo.copy_line')" @click.stop="copyLine(l)">⧉</button><button class="del" :title="t('vo.remove')" data-testid="mo-remove" @click.stop="removeLine(l)">✕</button></span>
            </div>
            <div v-if="hasAddons(l) && (addonsOf(l).length || l.key === selKey)" class="tr sub">
              <span></span>
              <div class="addons">
                <div v-for="a in addonsOf(l)" :key="a.o.id" class="addon" data-testid="mo-addon">
                  <span>+ {{ mn(a.o) }}</span>
                  <span class="qty sm"><button @click="setAddon(l, a.g, a.o.id, -1)">−</button>{{ a.n }}<button class="f" @click="setAddon(l, a.g, a.o.id, 1)">+</button></span>
                  <span class="r">{{ m(a.o.price_delta * a.n) }}</span>
                </div>
                <div v-if="l.key === selKey" class="addon-add">
                  <input v-model="addonQ" :placeholder="'＋ ' + t('vo.addon_ph')" data-testid="mo-addon-q" @keydown.enter.prevent="addAddon(l)" />
                  <span class="addon-hits">
                    <button v-for="x in (addonQ ? addonHits : optionsOf(l).filter(x => !isSpec(x.g) && !x.o.sold_out).slice(0, 8))" :key="x.o.id" class="chip"
                      @click="setAddon(l, x.g, x.o.id, 1); addonQ = ''"><small v-if="x.o.code" class="ocode">{{ x.o.code }}</small>{{ mn(x.o) }} {{ x.o.price_delta ? '+' + m(x.o.price_delta) : '' }}</button>
                  </span>
                </div>
              </div>
            </div>
          </template>
          <div v-for="(g, gi) in giftRows" :key="'g' + gi" class="tr lock" data-testid="mo-gift">
            <span class="no"></span>
            <span class="name"><span class="gift-tag">{{ t('gf.tag') }}</span><span v-if="items.find(x => x.id === g.item_id)?.code" class="code">{{ items.find(x => x.id === g.item_id)?.code }}</span><b>{{ pick(g.name, g.name_en) }}</b></span>
            <span class="c">{{ g.qty }}</span><span class="r">{{ m(0) }}</span><span class="r b">{{ m(0) }}</span>
            <span></span><span></span>
          </div>
        </div>
        <div class="foot">
          <div v-if="appendId" class="tot ao-tot" data-testid="ao-bar">
            <span><span class="k">{{ t('vo.count') }}</span><b class="n">{{ count }}</b></span>
            <span><span class="k">{{ t('ao.m.before') }}</span>{{ target ? m(target.totals.total) : '—' }}</span>
            <span>→</span>
            <span><span class="k">{{ t('ao.m.after') }}</span><b data-testid="ao-after">{{ aq ? m(aq.after.total) : '—' }}</b></span>
            <span><span class="k">{{ t('ao.m.extra') }}</span><b class="n" data-testid="ao-extra">{{ aq ? '+' + m(aq.extra) : '—' }}</b></span>
            <span v-if="aq?.promo_up" class="tag gold" data-testid="ao-promo-up">{{ t('ao.m.promo_up', { s: pick(aq.after.promotion_name, aq.after.promotion_name_en) }) }}</span>
            <span class="grow"></span>
          </div>
          <div v-else class="tot">
            <span><span class="k">{{ t('vo.count') }}</span><b class="n">{{ count }}</b></span>
            <span><span class="k">{{ t('vo.packaging') }}</span>{{ totals ? m(totals.packaging_fee) : '—' }}</span>
            <span><span class="k">{{ t('vo.delivery_fee') }}</span>{{ feeText }}</span>
            <span><span class="k">{{ t('vo.discount') }}</span>{{ totals?.discount ? '−' + m(totals.discount) : '—' }}</span>
            <span v-if="totals?.staff_discount || totals?.round_off" class="gold-k" data-testid="mo-adj-amt"><span class="k">{{ t('ck.staff_disc') }}</span>−{{ m((totals.staff_discount ?? 0) + (totals.round_off ?? 0)) }}</span>
            <span><span class="k">{{ t('vo.total') }}</span><b data-testid="mo-total">{{ m(total) }}</b></span>
            <span class="grow"></span>
            <button class="btn copy" :disabled="!lines.length" @click="copyDraft">{{ t('vo.copy_order') }}</button>
          </div>
          <div v-if="target" class="cust">
            <span>{{ t('vo.f.name') }}</span><span>{{ target.customer_name || '—' }}</span>
            <span>{{ t('vo.f.phone') }}</span><span>{{ target.contact_phone || target.customer_phone || '—' }}</span>
            <span>{{ t('vo.f.address') }}</span><span>{{ target.service_type === 'pickup' ? t('vo.pickup') + ' · ' + (seqText(target) || target.public_no) : addrText(target) }}</span>
          </div>
          <div v-else class="cust">
            <span>{{ t('vo.f.member') }}</span><span>{{ f.no ? pad(f.no) : '—' }}<template v-if="f.status === 'temp'">（{{ t('vo.temp') }}）</template></span>
            <span>{{ t('vo.f.name') }}</span><span>{{ f.name || '—' }}</span>
            <span>{{ t('vo.f.source') }}</span><span>{{ f.source ? srcText(f.source) : '—' }}</span>
            <span>{{ t('vo.f.phone') }}</span><span>{{ phoneE164 || '—' }}</span>
            <span>{{ t('vo.f.address') }}</span><span>{{ service === 'pickup' ? t('vo.pickup') : [lineFree, f.unit, quote?.zone_name].filter(Boolean).join(' · ') || '—' }}</span>
          </div>
          <div v-if="quoteError" class="qerr" data-testid="mo-quote-error">{{ quoteError }}</div>
        </div>
      </section>

      <!-- the member, the address, the dish search -->
      <section class="panel">
        <div class="pscroll">
          <template v-if="appendId">
            <div class="memberbox" data-testid="ao-ro">
              <div class="row between"><b>{{ target?.public_no }} · {{ target ? t(target.service_type) : '' }}</b>
                <span v-if="target?.member_no" class="muted">#{{ pad(target.member_no) }}</span></div>
              <div>{{ target?.customer_name }} · {{ target?.contact_phone || target?.customer_phone }}</div>
              <div v-if="target?.service_type === 'delivery'"><AddrText :o="target" /></div>
              <div v-if="target?.service_type === 'delivery'" class="small">{{ t('vo.delivery_fee') }}: {{ t('ao.m.fee_same', { s: target.totals.delivery_fee ? m(target.totals.delivery_fee) : t('vo.free') }) }}</div>
              <div class="muted small">{{ t('ao.m.ro') }}</div>
            </div>
            <div class="sec top"><span class="k">{{ t('ao.m.round_tags') }}</span>
              <div class="srcs"><button v-for="r in roundPresets" :key="r" :class="{ on: roundTags.includes(r) }" data-testid="ao-round" @click="toggleRound(r)">{{ r }}</button></div></div>
          </template>
          <template v-else>
          <div class="sec rel idrow">
            <span class="k">{{ t('vo.member_id') }}</span>
            <input v-model="memberQ" class="inp idin" data-testid="mo-member" :placeholder="t('vo.member_ph')" @keydown="memberKey"
              @focus="memberOpen = !!memberHits.length" @blur="later(() => (memberOpen = false))" />
            <button class="btn" data-testid="mo-find" @click="findMember">🔍 {{ t('vo.find') }}</button>
            <span class="grow"></span>
            <button class="btn primary" data-testid="mo-new-member" @click="newMember">{{ t('vo.new_member') }}</button>
            <div v-if="memberOpen && memberQ" class="drop" style="left:80px;right:0;top:40px">
              <div v-for="(x, i) in memberHits" :key="x.id" class="it" :class="{ on: i === memberAt }" @mousedown.prevent="openMember(x.no)">
                <em>{{ pad(x.no) }}</em>　{{ x.name }}　{{ x.phone }}<span class="grow"></span><span v-if="x.status === 'temp'" class="tag warn">{{ t('vo.temp') }}</span>
              </div>
              <div v-if="!memberHits.length" class="it muted">{{ t('vo.no_match') }}</div>
              <div class="hint">{{ t('vo.lookup_hint') }}</div>
            </div>
          </div>
          <div v-if="f.status === 'temp'" class="memberbox temp" data-testid="mo-temp">
            <div class="row between"><span class="row"><b>#{{ pad(f.no) }}</b><span class="tag warn">{{ t('vo.temp') }}</span></span>
              <span class="muted small">⏱ {{ t('vo.temp_left', { n: minutesLeft }) }}</span></div>
            <div class="muted small">{{ t('vo.temp_hint') }}</div>
          </div>
          <div v-else-if="f.no" class="memberbox" data-testid="mo-found">
            <div class="row between"><span class="row"><b>#{{ pad(f.no) }} {{ f.name }}</b><span class="tag ok">{{ t('vo.found') }}</span></span>
              <button class="btn small" @click="clearMember">✕</button></div>
            <div v-if="stats" class="stats"><span class="k">{{ t('vo.stats') }}</span><span>{{ t('vo.week') }} <b>{{ stats.week }}</b></span>
              <span>{{ t('vo.month') }} <b>{{ stats.month }}</b></span><span>{{ t('vo.quarter') }} <b>{{ stats.quarter }}</b></span>
              <span class="muted small">{{ t('vo.spent', { s: m(stats.spent) }) }}</span></div>
            <div v-if="stats && (stats.last_at || stats.favorites.length)" class="muted small">
              <template v-if="stats.last_at">{{ t('vo.last', { d: whenText(stats.last_at, store?.branch.timezone) }) }}</template>
              <template v-if="stats.favorites.length"> · {{ t('vo.fav', { s: stats.favorites.join('、') }) }}</template></div>
          </div>
          <div v-else class="memberbox"><div class="muted small" :class="{ red: memberMsg === 'not_found' }" data-testid="mo-member-hint">
            {{ memberMsg === 'not_found' ? t('vo.not_found') : t('vo.member_hint') }}</div></div>

          <div class="sec"><span class="k">{{ t('vo.phone') }} <i class="req">*</i></span>
            <label class="inp"><span class="cc">+{{ dial }}</span><input v-model="f.phone" data-testid="mo-phone" inputmode="tel" @blur="f.phone = f.phone.trim().startsWith('+') ? f.phone : localDigits(dial, f.phone)" /></label></div>
          <div v-if="phoneAccount" class="sec"><span class="k"></span><div class="small acctc" data-testid="mo-phone-account">ⓘ {{ t('vo.phone_account') }}</div></div>
          <div class="sec"><span class="k">{{ t('vo.name') }}</span><input v-model="f.name" class="inp" data-testid="mo-name" maxlength="80" :placeholder="t('vo.name_ph')" /></div>
          <div class="sec"><span class="k">{{ t('vo.source') }} <i class="req">*</i></span>
            <div class="srcs"><button v-for="s in SOURCES" :key="s" :class="{ on: f.source === s }" :data-testid="'mo-src-' + s" @click="f.source = s">{{ t('vo.src.' + s) }}</button></div></div>
          <div class="sec"><span class="k">{{ t('vo.contact') }}</span><input v-model="f.contact" class="inp" maxlength="80" :placeholder="t('vo.contact_ph')" /></div>

          <div class="sec"><span class="k">{{ t('vo.address') }} <i v-if="service === 'delivery'" class="req">*</i></span>
            <div class="btnrow rel">
              <button class="btn blue" :disabled="service === 'pickup'" data-testid="mo-map" @click="openMap">{{ t('mad.find_map') }}</button>
              <button class="btn blue" :class="{ on: feeOverride != null }" :disabled="service === 'pickup'" data-testid="mo-fee" @click="adjustFee">{{ t('vo.fee_adjust') }}</button>
              <button class="btn blue" :class="{ on: service === 'pickup' }" data-testid="mo-pickup"
                @click="service = service === 'pickup' ? 'delivery' : 'pickup'">{{ service === 'pickup' ? t('vo.delivery') : t('vo.pickup') }}</button>
              <button class="btn blue" @click="scriptsOpen = !scriptsOpen">{{ t('vo.scripts') }}</button>
              <div v-if="scriptsOpen" class="huashu">
                <div class="row between"><b>{{ t('vo.scripts_title') }}</b>
                  <button v-if="!scriptsEditing" class="btn small" @click="editScripts">{{ t('vo.scripts_edit') }}</button></div>
                <template v-if="scriptsEditing">
                  <textarea v-model="scriptsText" rows="6" class="inp" style="width:100%;margin-top:6px"></textarea>
                  <div class="muted small">{{ t('vo.scripts_hint') }}</div>
                  <div class="row" style="justify-content:flex-end;margin-top:6px"><button class="btn small" @click="scriptsEditing = false">{{ t('vo.cancel') }}</button>
                    <button class="btn small primary" @click="saveScripts">{{ t('vo.save') }}</button></div>
                </template>
                <button v-for="s in scriptList" v-else :key="s" class="it" @click="copyScript(s)">{{ s }}</button>
              </div>
            </div>
          </div>
          <template v-if="service === 'delivery'">
            <div class="sec"><span class="k"></span>
              <div class="chips">
                {{ t('vo.zone') }}
                <select v-if="listMode" v-model="zoneId" class="zsel" data-testid="mo-zone">
                  <option :value="null">{{ t('vo.unknown') }}</option>
                  <option v-for="z in store?.zones ?? []" :key="z.id" :value="z.id">{{ mn(z) }} · {{ m(z.fee) }}</option>
                </select>
                <span v-else class="tag" :class="{ bad: quote?.zone_name }" data-testid="mo-zone">{{ quote?.zone_name || t('vo.unknown') }}</span>
                {{ t('vo.delivery_fee') }} <span class="tag">{{ feeText }}<template v-if="feeOverride != null"> · {{ t('vo.fee_set') }}</template></span>
                <template v-if="promo">{{ t('vo.promo') }} <span class="tag bad">{{ promo }}</span></template>
              </div>
            </div>
            <div class="sec rel"><span class="k kt"></span>
              <div class="grow stack0">
                <div class="addrbox">
                  <textarea ref="addrBox" v-model="f.line" class="inp ta" rows="2" data-testid="mo-address" maxlength="300" :placeholder="t('vo.addr_ph')"
                    @input="lineInput" @focus="loadHints" @blur="closeHints" @keydown="addrKey" @paste="addrPaste"></textarea>
                  <a class="btn blue addrview" :class="{ off: f.lat == null }" data-testid="mo-view" target="_blank" rel="noopener"
                    :href="viewLink(f.lat, f.lng, f.placeId) || undefined" :title="f.lat == null ? t('vo.view_none') : t('vo.view_hint')"
                    @mousedown.prevent @click="f.lat == null && $event.preventDefault()">{{ t('vo.view') }}</a>
                  <UnitMark v-if="uspan" :box="addrBox" :text="f.line" :from="uspan.from" :to="uspan.to" :spans="uspan.spans" :title="t('mad.unit_mark')" @cancel="notUnit()" />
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
                <label class="inp" :class="{ ask: askUnit }"><input v-model="f.unit" maxlength="100" :placeholder="t('vo.unit_ph')" data-testid="mo-unit" @blur="unitDone" />
                  <i v-if="unitGot" class="got" data-testid="mo-unit-got">{{ t('mad.unit_got') }}</i></label>
                <div v-if="askUnit" class="small askc" data-testid="mo-unit-ask">{{ t('vo.unit_ask') }}</div>
                <div v-if="f.lat == null && !newAddr && !listMode" class="small muted">{{ t('vo.not_pinned') }}</div>
              </div>
              <div v-if="hintsOpen && rows.length" class="drop" style="left:80px;right:0;top:64px" data-testid="mo-hints">
                <template v-for="(r, i) in rows" :key="i">
                  <div v-if="r.k !== 'more' && r.head" class="grp">{{ r.head }}</div>
                  <div v-if="r.k === 'hint'" class="it" :class="{ on: i === hintAt, off: hintOut(r.h) }" :data-kind="r.h.kind" data-testid="mo-hint"
                    @mousedown.prevent="pickRow(r)" @mouseenter="hover(i)">
                    <span class="grow gplace">
                      <span v-if="r.h.place_name"><b>{{ hintParts(r.h).name }}</b><span v-if="r.h.unit" class="muted">，{{ r.h.unit }}</span></span>
                      <span v-else>{{ r.h.line }}<span v-if="r.h.unit" class="muted">，{{ r.h.unit }}</span></span>
                      <span v-if="r.h.place_name && hintParts(r.h).street" class="muted small">{{ hintParts(r.h).street }}</span>
                      <!-- how far, which area, how often, and who put the pin there (§10) -->
                      <span class="hmeta" data-testid="mo-hint-meta">
                        <span v-for="(x, j) in hintFacts(r.h)" :key="j" :data-testid="x.id">{{ x.text }}</span>
                        <span v-if="pinTag(r.h.pin)" class="tag" :class="pinTag(r.h.pin)!.tone" data-testid="mo-hint-pin">{{ t(pinTag(r.h.pin)!.key) }}</span>
                      </span>
                      <span v-if="r.h.drop_m != null" class="hdrop" data-testid="mo-hint-drop">⚠ {{ t('mad.drop', { d: fmtDist(r.h.drop_m) }) }}
                        <button type="button" class="btn link small" data-testid="mo-use-drop" @mousedown.prevent.stop="useDrop(r.h)">{{ t('mad.use_drop') }}</button></span>
                    </span>
                    <a v-if="r.h.lat != null" class="look" :href="viewLink(r.h.lat, r.h.lng, r.h.place_id)" target="_blank" rel="noopener"
                      @mousedown.stop @click.stop>{{ t('vo.view_short') }}</a>
                  </div>
                  <div v-else-if="r.k === 'more'" class="it more" :class="{ on: i === hintAt }" data-testid="mo-more"
                    @mousedown.prevent="pickRow(r)" @mouseenter="hover(i)">
                    <span class="grow">{{ t('vo.more') }}</span>
                    <span class="muted small">{{ gq.loading ? t('vo.more_loading') : gq.asked && !gq.list.length ? t('vo.more_none') : t('vo.more_hint') }}</span>
                  </div>
                  <div v-else class="it" :class="{ on: i === hintAt }" data-testid="mo-google" @mousedown.prevent="pickRow(r)" @mouseenter="hover(i)">
                    <span class="grow gplace"><b>{{ r.p.label }}</b><span v-if="r.p.detail" class="muted small">{{ r.p.detail }}</span></span>
                  </div>
                  <div v-if="r.k === 'more' && gq.weak" class="weak" data-testid="mo-weak">⚠ {{ t('vo.more_weak') }}</div>
                </template>
                <div class="hint row between">{{ t('vo.hints_map') }}
                  <button v-if="!listMode" type="button" class="btn link small" data-testid="mo-not-these" @mousedown.prevent="notThese">{{ t('mad.not_these') }}</button></div>
              </div>
            </div>
          </template>
          <div class="sec"><span class="k">{{ t('vo.member_note') }}</span><input v-model="f.note" class="inp" maxlength="300" :placeholder="t('vo.member_note_ph')" /></div>
          <div v-if="f.status === 'temp'" class="sec"><span class="k"></span>
            <button class="btn grow" data-testid="mo-save-member" @click="saveMember">{{ saved ? '✓ ' + t('vo.member_saved') : t('vo.save_member') }}</button></div>
          <div class="sec"><span class="k">{{ t('vo.when') }}</span>
            <select v-model="when" class="inp">
              <option value="">{{ service === 'pickup' ? t('vo.asap_pickup') : t('vo.asap') }}</option>
              <option v-for="s in store?.slots ?? []" :key="s" :value="s">{{ whenText(s, store?.branch.timezone) }}</option>
            </select>
            <span class="k auto">{{ t('vo.pay') }}</span>
            <select v-model="payChannel" class="inp" data-testid="mo-pay">
              <option :value="0">{{ t(service === 'pickup' ? 'ck.pay_store' : 'ck.cod') }}</option>
              <option v-for="c in payOpts?.channels ?? []" :key="c.id" :value="c.id">{{ t('ck.paid_online') }} · {{ channelName(c) }}</option>
            </select>
          </div>
          <div v-if="service === 'delivery' && !payChannel && quote" class="sec"><span class="k">{{ t('cc.tender_staff') }}</span>
            <select v-model.number="tender" class="inp" data-testid="mo-tender">
              <option :value="0">{{ t('cc.none') }}</option>
              <option :value="quote.totals.total">{{ t('cc.exact', { s: m(quote.totals.total) }) }}</option>
              <option v-for="v in tenderKeys" :key="v" :value="v">{{ m(v) }}</option>
            </select>
          </div>
          <div class="sec"><span class="k">{{ t('ck.adj') }}</span>
            <button class="inp adjbtn" :class="{ set: !!adjust }" data-testid="mo-adj" @click="openAdjust">{{ adjLabel }}</button>
          </div>
          <div v-if="approvedNote && adjust" class="sec"><span class="k"></span><span class="muted small">{{ approvedNote }}</span></div>
          <div class="sec"><span class="k">{{ t('vo.order_note') }}</span><input v-model="orderNote" class="inp" maxlength="300" :placeholder="t('vo.order_note_ph')" /></div>
          <div v-if="manualNotes.length" class="sec top"><span class="k"></span>
            <NotePicker v-model="orderTags" class="grow" :groups="manualNotes" data-testid="mo-order-notes" /></div>
          <div class="sec"><span class="k">{{ t('vo.staff_note') }}</span><input v-model="staffNote" class="inp" maxlength="300" data-testid="mo-staff-note" :placeholder="t('vo.staff_note_ph')" /></div>
          </template>
          <div class="sec pick rel"><span class="k brandc">{{ t('vo.pick') }}</span>
            <input ref="pickInput" v-model="pickQ" class="inp" data-testid="mo-pick" autocomplete="off" @keydown="pickKey" @focus="pickFocus" @blur="later(() => (pickOpen = false))" />
            <div v-if="pickOpen && pickQ.trim()" class="drop" style="left:80px;right:0;top:44px" data-testid="mo-pick-drop">
              <div v-for="(it, i) in hits" :key="it.id" class="it" :class="{ on: i === pickAt, off: it.sold_out }" @mousedown.prevent="choose(it)">
                <em>{{ it.code }}</em> {{ mn(it) }}<span class="grow"></span>
                <span v-if="it.sold_out" class="tag">{{ mayForce(it) ? t('kc.force.tag') : t('vo.sold_out') }}</span>{{ m(it.price) }}
              </div>
              <div v-if="!hits.length" class="it muted">{{ t('vo.no_match') }}</div>
            </div>
          </div>
          <div class="muted small pickhint">{{ t('vo.pick_hint') }}</div>
        </div>
        <div class="confirmbar">
          <div v-if="error" class="banner bad" data-testid="mo-error">{{ error }}</div>
          <div v-if="force" class="banner warn small" data-testid="mo-forced">{{ t('kc.force.on') }}</div>
          <label v-if="!appendId" class="row small"><input v-model="accept" type="checkbox" /> {{ t('vo.accept') }}</label>
          <button v-if="appendId" class="btn primary confirm" data-testid="ao-place" :disabled="placing || !target?.addon?.open" @click="place">
            {{ placing ? t('vo.placing') : t('ao.m.confirm', { s: m(extra) }) }}</button>
          <button v-else class="btn primary confirm" data-testid="mo-place" :disabled="placing" @click="place">
            {{ placing ? t('vo.placing') : t('vo.confirm', { s: m(total) }) }}</button>
        </div>
      </section>

      <!-- waiting and recent -->
      <aside class="queue">
        <h3>{{ t('vo.waiting') }} <span v-if="waiting.length" class="pill-num">{{ waiting.length }}</span></h3>
        <router-link v-for="o in waiting.slice(0, 5)" :key="o.id" class="qi" to="/merchant/orders"><b>{{ o.public_no }}</b>
          <span>{{ t(o.service_type === 'pickup' ? 'vo.pickup' : 'vo.delivery') }} · {{ o.customer_name || o.customer_phone }} · {{ money(o.totals.total, o.currency) }}</span></router-link>
        <div v-if="!waiting.length" class="qi muted">—</div>
        <h3>{{ t('vo.recent') }}</h3>
        <router-link v-for="o in byStaff" :key="o.id" class="qi" to="/merchant/orders"><b>{{ o.public_no }}</b>
          <span>{{ o.customer_name || o.customer_phone }} · {{ money(o.totals.total, o.currency) }}</span>
          <span class="muted">{{ srcText(o.order_source ?? '') }} · {{ o.placed_by }}</span></router-link>
        <div v-if="!byStaff.length" class="qi muted">—</div>
      </aside>
    </div>

    <!-- options of a dish -->
    <div v-if="spec" class="sheet-mask" @click.self="spec = null">
      <div class="sheet" data-testid="mo-spec">
        <div class="sheet-head"><b>{{ t('vo.spec_title') }} · {{ mn(spec.item) }}</b><button class="btn small" @click="spec = null">✕</button></div>
        <div class="sheet-body">
          <div v-for="g in spec.item.groups" :key="g.id" class="sgroup">
            <div class="row between"><b>{{ mn(g) }}</b>
              <span class="muted small">{{ g.min_select ? t('vo.spec_need', { n: g.min_select }) : t('vo.spec_upto', { n: g.max_select }) }}</span></div>
            <div class="row wrap">
              <button v-for="o in g.options" :key="o.id" class="chip" :class="{ on: spec.picks[o.id] }" :disabled="o.sold_out && !mayForce(o)" @click="specToggle(g, o.id)">
                <small v-if="o.code" class="ocode">{{ o.code }}</small>{{ mn(o) }}<template v-if="o.price_delta"> +{{ m(o.price_delta) }}</template><template v-if="o.sold_out"> · {{ mayForce(o) ? t('kc.force.tag') : t('vo.sold_out') }}</template></button>
            </div>
          </div>
        </div>
        <div class="sheet-foot"><button class="btn primary" style="width:100%" data-testid="mo-spec-add" :disabled="!!specMissing" @click="specAdd">{{ t('vo.spec_add') }}</button></div>
      </div>
    </div>


    <AdjustSheet v-if="adjOpen" :currency="cur" :reasons="payOpts?.reasons" :initial="adjust" :bottom="isNarrow()" :preview="previewAdj"
      @close="adjOpen = false" @apply="setAdjust" />
    <ApproveDialog v-if="approving" :branch-id="bid" perm="checkout.discount" :what="t('ck.approve_what')" @approved="approved" @close="approving = false" />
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
    <div v-else-if="done" class="sheet-mask center">
      <div class="modal" data-testid="mo-done">
        <h2>{{ t('vo.done_title', { no: done.order.public_no }) }}</h2>
        <div class="muted">{{ done.order.acceptance_status === 'accepted' ? t('vo.done_accepted') : t('vo.done_pending') }}</div>
        <pre class="copytext" data-testid="mo-done-text">{{ done.text }}</pre>
        <div class="row wrap" style="justify-content:flex-end;margin-top:14px">
          <a class="btn" :href="`/ticket/${done.order.id}`" target="_blank">{{ t('vo.print') }}</a>
          <button class="btn" @click="copy(`${origin}/o/${done.token}`); flash(t('vo.copied'))">{{ t('vo.copy_link') }}</button>
          <button class="btn" @click="copy(done.text); flash(t('vo.copied'))">{{ t('vo.copy_again') }}</button>
          <button class="btn primary" data-testid="mo-next" @click="next">{{ t('vo.next') }}</button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
/* the customer pages' deep red, paper and gold (.warm in styles.css) */
.mo { --dark: #5a1a12; --dark2: #8f251b; --edge: #dccbb2; --row: #f3e9d8;
  --addon: #fbe7b3; --addon-line: #ecc96b;
  display: flex; flex-direction: column; height: calc(100vh - var(--shell-top, 0px)); background: var(--bg); position: relative; font-size: 14px; }
.mo button { font: inherit; cursor: pointer; }
.mo-top { background: var(--red-bg); color: #fff; display: flex; align-items: center; gap: 12px; padding: 10px 16px; flex: none; }
.mo-top .back { background: none; border: 0; color: var(--gold-soft); font-weight: 600; }
.mo-top h1 { font-size: 17px; margin: 0; }
.mo-top .mo-brands { color: var(--ink, #3b1f14); }
@media (max-width: 760px) { .mo-top { flex-wrap: wrap; } .mo-top .mo-brands { order: 9; width: 100%; } }
.mo-top .store { color: var(--gold); }
.mo-body { flex: 1; display: grid; grid-template-columns: minmax(0, 1fr) 470px 190px; min-height: 0; }
.c { text-align: center; } .r { text-align: right; } .b { font-weight: 700; } .red { color: #b42318; }
.small { font-size: 12.5px; } .grow { flex: 1; min-width: 0; } .wrap { flex-wrap: wrap; }
.rel { position: relative; }
.tstate { color: var(--gold-soft); font-size: 13px; }
.bh { padding: 6px 12px; font-size: 12.5px; color: #7a5b3a; background: #efe4d0; border-bottom: 1px solid var(--edge); }
.bh.add { background: #fff3dc; color: #b45309; font-weight: 700; }
.tr.lock { background: #f4efe6; color: #6b5d4d; }
.tr.lock .name b { font-weight: 600; }
.ao-tot .tag.gold { background: var(--gold); color: #5a1010; border: 0; }
.sec.top { align-items: flex-start; }

.order { display: flex; flex-direction: column; min-height: 0; background: var(--paper); border-right: 1px solid var(--line); }
.thead, .tr { display: grid; grid-template-columns: 30px minmax(140px, 1fr) 92px 70px 78px minmax(90px, 160px) 62px; gap: 10px; align-items: center; padding: 0 14px; }
.thead { background: var(--dark2); color: var(--gold-soft); font-size: 12.5px; font-weight: 600; height: 36px; flex: none; }
.rows { flex: 1; overflow: auto; }
.empty { padding: 40px 20px; text-align: center; }
.tr { min-height: 48px; border-bottom: 1px solid var(--row); background: var(--paper); }
.tr.sel { background: #fdf0d2; box-shadow: inset 3px 0 0 var(--brand); }
.tr .no { color: var(--muted); }
.name b { font-size: 14.5px; }
.code { display: inline-block; min-width: 26px; font-size: 11.5px; font-weight: 700; color: var(--brand-dark); background: var(--brand-soft); border-radius: 4px; padding: 0 4px; margin-inline-end: 6px; text-align: center; }
.spec { color: var(--muted); font-size: 12.5px; margin-inline-start: 6px; }
.qty { display: inline-flex; align-items: center; gap: 8px; font-weight: 700; }
.qty button { width: 24px; height: 24px; border-radius: 6px; border: 0; display: grid; place-items: center; background: var(--gold-soft); color: var(--brand-dark); font-weight: 700; padding: 0; }
.qty button.f { background: var(--brand); color: #fff; }
.qty.sm button { width: 20px; height: 20px; font-size: 12px; }
.qty.sm button:not(.f) { background: #fff; }
.note-in { border: 1px solid var(--edge); background: #fff; border-radius: 6px; padding: 4px 8px; font-size: 12.5px; min-height: 28px; width: 100%; min-width: 0; }
.note-cell { display: flex; flex-wrap: wrap; align-items: center; gap: 4px; min-width: 0; }
.note-cell .note-in { flex: 1 1 60px; }
.note-cell.tpl:has(.nchip) { border: 1px solid var(--edge); background: #fff; border-radius: 6px; padding: 3px; }
.note-cell.tpl:has(.nchip) .note-in { border: 0; padding: 1px 4px; min-height: 22px; }
.note-cell.open { outline: 2px solid var(--brand); outline-offset: 1px; border-radius: 6px; }
.nchip { display: inline-flex; align-items: center; gap: 2px; background: var(--gold-soft); color: var(--brand-dark); border-radius: 5px; padding: 1px 2px 1px 7px;
  font-size: 12px; font-weight: 600; max-width: 100%; overflow-wrap: anywhere; }
.nchip button { border: 0; background: none; color: inherit; font-size: 10px; padding: 0 4px; cursor: pointer; opacity: .7; }
.note-mask { position: fixed; inset: 0; z-index: 40; }
.note-pop { position: fixed; z-index: 41; background: var(--paper, #fff); border: 1px solid var(--line); border-radius: 10px; box-shadow: 0 10px 28px rgba(59, 31, 20, .18);
  padding: 12px; max-height: min(60vh, 420px); overflow-y: auto; }
.np-head { display: flex; align-items: baseline; gap: 8px; margin-bottom: 10px; }
.np-head b { font-size: 14px; }
.np-done { margin-inline-start: auto; border: 1px solid var(--brand); color: var(--brand); background: #fff; border-radius: 6px; padding: 3px 12px; font: inherit; font-size: 13px; cursor: pointer; }
.np-foot { margin-top: 10px; }
.np-in { display: none; }
.ops { display: flex; gap: 6px; justify-content: flex-end; }
.ops button { width: 26px; height: 26px; border-radius: 6px; border: 0; background: var(--row); color: var(--muted); font-weight: 700; padding: 0; }
.ops button.del { color: #b42318; }
.tr.sub { min-height: 0; border-bottom: 0; }
.addons { grid-column: 2 / 6; background: var(--addon); border: 1px solid var(--addon-line); border-radius: 10px; padding: 6px 10px; margin: 0 0 8px; display: flex; flex-direction: column; gap: 4px; }
.addon { display: grid; grid-template-columns: 1fr 90px 70px; align-items: center; font-size: 13.5px; }
.addon-add { display: flex; flex-direction: column; gap: 4px; }
.addon-add input { border: 1px dashed #c9a24a; border-radius: 6px; padding: 3px 8px; font-size: 12.5px; background: rgba(255,255,255,.7); max-width: 360px; }
.addon-hits { display: flex; flex-wrap: wrap; gap: 4px; }
.ocode { font-size: 11px; font-weight: 700; color: var(--red, #b3261e); margin-inline-end: 4px; }
.chip { border: 1px solid var(--edge); background: #fff; color: var(--ink); border-radius: 999px; padding: 3px 10px; font-size: 12.5px; }
.chip.on { background: var(--brand); border-color: var(--brand); color: #fff; }
.chip:disabled { opacity: .45; }

.foot { background: var(--dark); color: #f3e6d0; padding: 10px 16px 12px; flex: none; }
.tot { display: flex; align-items: baseline; gap: 22px; flex-wrap: wrap; }
.tot b { color: #fff; font-size: 22px; } .tot b.n { font-size: 17px; } .tot .k { color: #d9b98a; font-size: 12.5px; margin-inline-end: 4px; }
.cust { margin-top: 6px; display: grid; grid-template-columns: 130px 1fr; row-gap: 2px; font-size: 13px; color: #f3e6d0; }
.cust span:nth-child(odd) { color: #d9b98a; }
.btn.copy { background: var(--gold); color: var(--dark); border: none; }
.qerr { margin-top: 6px; color: #fecaca; font-size: 13px; }

.panel { background: var(--paper); display: flex; flex-direction: column; min-height: 0; border-right: 1px solid var(--line); }
.pscroll { flex: 1; overflow: auto; padding: 12px 14px; display: flex; flex-direction: column; gap: 7px; }
.sec { display: flex; align-items: center; gap: 8px; }
.sec .k { width: 72px; flex: none; color: var(--muted); font-size: 13px; font-weight: 600; }
.sec .k.kt { align-self: flex-start; }
.sec .k.auto { width: auto; }
.brandc { color: var(--brand-dark) !important; }
.inp { flex: 1; border: 1px solid var(--edge); border-radius: 8px; padding: 6px 10px; background: #fff; min-height: 34px; display: flex; align-items: center; gap: 6px; min-width: 0; font: inherit; }
.adjbtn { cursor: pointer; color: var(--muted, #8a7a70); text-align: start; border-style: dashed; }
.adjbtn.set { border-style: solid; border-color: #e8c97a; background: #fdf3d6; color: #8a5a12; font-weight: 600; }
.gold-k { color: #8a5a12; font-weight: 600; }
.inp:focus, .inp:focus-within { outline: none; border-color: var(--brand); box-shadow: 0 0 0 3px rgba(160, 44, 32, .15); }
.inp input { border: 0; outline: 0; flex: 1; min-width: 0; font: inherit; padding: 0; }
.inp .cc { background: var(--row); border-radius: 5px; padding: 0 6px; font-weight: 600; }
.inp.ta { min-height: 56px; resize: vertical; }
.inp.ro { background: var(--row); color: var(--ink); }
.idin { flex: 0 0 130px; font-weight: 700; font-size: 15px; }
.stack0 { display: flex; flex-direction: column; gap: 6px; }
.memberbox { border: 1px solid var(--line); border-radius: 10px; padding: 10px 12px; display: flex; flex-direction: column; gap: 6px; background: #fff; }
.memberbox.temp { background: #fdf3dc; border-color: var(--addon-line); }
.stats { display: grid; grid-template-columns: 72px repeat(4, auto); gap: 6px; font-size: 13px; align-items: center; }
.stats .k { color: var(--muted); font-weight: 600; }
.btnrow { display: flex; gap: 5px; flex-wrap: wrap; }
.btn.blue { background: #fff; border-color: var(--red); color: var(--red); padding: 5px 9px; font-size: 13px; }
.btn.blue.on { background: var(--red); color: #fff; }
.chips { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; font-size: 12.5px; color: var(--muted); }
.zsel { border: 1px solid var(--edge); background: #fff; border-radius: 6px; padding: 2px 6px; font: inherit; }
.srcs { display: flex; gap: 5px; flex-wrap: wrap; }
.srcs button { padding: 4px 11px; border-radius: 999px; border: 1px solid var(--edge); background: #fff; font-size: 13px; font-weight: 600; color: var(--ink); }
.srcs button.on { background: var(--brand); border-color: var(--brand); color: #fff; }
.req { color: #b42318; font-style: normal; }
.drop { position: absolute; background: #fff; border: 1px solid var(--edge); border-radius: 10px; box-shadow: 0 10px 28px rgba(0,0,0,.16); overflow: hidden; z-index: 5; }
.drop .it { padding: 7px 12px; border-bottom: 1px solid var(--row); display: flex; align-items: center; gap: 8px; font-size: 13.5px; cursor: pointer; }
.drop .it.on, .drop .it:hover { background: var(--brand-soft); }
.drop .it.off { opacity: .5; }
.drop .it em { font-style: normal; color: var(--brand-dark); font-weight: 700; }
.drop .grp { padding: 4px 12px; background: var(--row); font-size: 11.5px; color: var(--muted); font-weight: 700; }
.drop .it.more { color: var(--brand-dark); font-weight: 700; border-top: 1px dashed var(--edge); }
.drop .it .look { font-size: 12px; white-space: nowrap; }
a.btn.off { opacity: .45; cursor: not-allowed; }
/* "View" sits inside the address box, at its end, so it is one tap from the address */
.addrbox { position: relative; display: flex; }
.addrbox .ta { flex: 1; min-width: 0; padding-inline-end: 84px; }
.addrbox .addrview { position: absolute; inset-inline-end: 8px; top: 8px; white-space: nowrap; text-decoration: none; }
.drop .it .gplace { display: flex; flex-direction: column; min-width: 0; }
.placetag { display: flex; flex-wrap: wrap; align-items: baseline; gap: 6px; font-size: 13.5px; }
.inp.ask { border-color: #d59a00; background: #fff4d6; }
.inp .got { font-size: 11px; background: #e3f2e8; color: #2f7d4f; border-radius: 5px; padding: 0 6px; font-weight: 600; font-style: normal; white-space: nowrap; }
.askc { color: #7a5200; }
.acctc { color: #7a5200; line-height: 1.4; }
.drop .weak { padding: 6px 12px; font-size: 12px; color: #7a5200; background: #fff4d6; border-bottom: 1px solid var(--row); }
.drop .hint { padding: 6px 12px; font-size: 12px; color: var(--muted); background: var(--paper); }
.pick .inp { background: #fff; border-color: var(--brand); font-weight: 700; font-size: 15px; }
.pickhint { padding-inline-start: 80px; }
.huashu { position: absolute; top: 38px; right: 0; width: 380px; max-width: 90vw; background: #fff; border: 1px solid var(--edge); border-radius: 12px; box-shadow: 0 10px 28px rgba(0,0,0,.18); z-index: 6; padding: 10px; }
.huashu .it { display: block; width: 100%; text-align: start; padding: 7px 9px; border-radius: 8px; font-size: 13px; border: 1px solid var(--line); margin-top: 6px; background: #fff; white-space: pre-wrap; }
.huashu .it:hover { background: var(--brand-soft); }
.confirmbar { padding: 8px 14px 14px; display: flex; flex-direction: column; gap: 6px; flex: none; }
.confirm { padding: 12px; font-size: 17px; border-radius: 10px; width: 100%; }

.queue { background: var(--bg); display: flex; flex-direction: column; min-height: 0; overflow: auto; }
.queue h3 { margin: 0; font-size: 13.5px; background: var(--dark2); color: var(--gold-soft); padding: 9px 12px; display: flex; justify-content: space-between; }
.qi { padding: 9px 12px; border-bottom: 1px solid var(--line); font-size: 12.5px; display: flex; flex-direction: column; gap: 2px; background: var(--paper); color: inherit; text-decoration: none; }
.qi b { font-size: 13.5px; }
.pill-num { background: var(--gold); color: var(--dark); border-radius: 999px; padding: 0 8px; font-weight: 700; font-size: 12px; }

.sgroup { display: flex; flex-direction: column; gap: 6px; margin-bottom: 12px; }
.sheet-mask.center { display: grid; place-items: center; }
.modal { width: 520px; max-width: calc(100vw - 32px); background: var(--paper); border-radius: 14px; padding: 22px 24px; box-shadow: 0 20px 50px rgba(0,0,0,.25); }
.modal h2 { margin: 0 0 4px; font-size: 19px; }
.copytext { background: #fff; border: 1px solid var(--edge); border-radius: 10px; padding: 12px 14px; line-height: 1.7; font-size: 13.5px; margin: 12px 0 0; white-space: pre-wrap; font-family: inherit; max-height: 50vh; overflow: auto; }
.toast { position: fixed; left: 50%; top: 60px; transform: translateX(-50%); background: #18794e; color: #fff; padding: 8px 18px; border-radius: 999px; font-weight: 700; z-index: 60; box-shadow: 0 6px 16px rgba(0,0,0,.18); }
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

/* the column of waiting orders only where the dishes still have room */
@media (max-width: 1700px) {
  .mo-body { grid-template-columns: minmax(0, 1fr) 440px; }
  .queue { display: none; }
}
@media (max-width: 1300px) {
  .mo-body { grid-template-columns: minmax(0, 1fr) 400px; }
}
/* Tablet and phone (H5): one column in the order staff work in: the
   customer, then the dish search and the dishes, with the total and "place
   order" kept at the bottom of the screen. */
@media (max-width: 1000px) {
  .mo { height: auto; min-height: calc(100vh - var(--shell-top, 0px)); }
  .mo-body { display: flex; flex-direction: column; gap: 8px; padding-top: 12px; }
  .panel, .pscroll { display: contents; }
  .pscroll > * { margin-inline: 14px; }
  .pick { order: 2; margin-top: 8px; padding-top: 14px; border-top: 6px solid var(--row); margin-inline: 0; padding-inline: 14px; }
  .pickhint { order: 2; margin-top: -4px; padding-inline-start: 0; }
  .order { order: 3; border-right: 0; border-top: 1px solid var(--line); }
  .confirmbar { order: 4; position: sticky; bottom: 0; z-index: 6; background: var(--paper); border-top: 1px solid var(--line);
    box-shadow: 0 -6px 16px rgba(59, 31, 20, .08); padding-bottom: calc(12px + env(safe-area-inset-bottom)); }
  .queue { display: none; }
  /* fields stay clear of the bar at the bottom while typing */
  .inp, .note-in, .addon-add input { scroll-margin-bottom: 150px; }
  .pick { scroll-margin-top: calc(var(--shell-top, 0px) + 4px); }
  .drop { z-index: 7; max-height: 50vh; overflow-y: auto; }
  .sec.rel > .drop { left: 0 !important; right: 0 !important; top: 100% !important; margin-top: 4px; }
  .sec.pick > .drop { left: 14px !important; right: 14px !important; }
  .rows { overflow: visible; }
  .thead { display: none; }
  .tr { grid-template-columns: 24px minmax(0, 1fr) auto auto; row-gap: 6px; padding: 10px 12px; }
  .tr > .r:not(.b) { display: none; }
  .tr .note-cell { grid-column: 2 / 4; }
  .tr .note-in { min-height: 34px; }
  .note-pop { top: auto !important; left: 0 !important; width: auto !important; right: 0; bottom: 0; border-radius: 14px 14px 0 0; max-height: 60vh;
    padding-bottom: calc(14px + env(safe-area-inset-bottom)); }
  .note-mask { background: rgba(0, 0, 0, .3); }
  .np-in { display: block; min-height: 40px; font-size: 15px; margin-bottom: 12px; }
  .addons { grid-column: 1 / -1; }
  .qty { gap: 10px; }
  .qty button { width: 32px; height: 32px; border-radius: 8px; font-size: 16px; }
  .qty.sm button { width: 28px; height: 28px; }
  .ops button { width: 34px; height: 34px; }
  .chip { padding: 6px 12px; }
  .foot .cust { display: none; }
  .foot { padding: 10px 14px; }
  .tot { gap: 6px 16px; }
  .sec { flex-wrap: wrap; }
  .idin { flex: 1 0 130px; }
}
@media (pointer: coarse) { .pickhint { display: none; } }
/* Phone: each label above its field, fields full width and taller. */
@media (max-width: 767px) {
  .sec:not(.idrow) { flex-direction: column; align-items: stretch; gap: 4px; }
  .sec .k { width: auto; }
  .sec .k:empty { display: none; }
  .sec .k.kt { display: none; }
  .inp { min-height: 42px; }
  .idrow .grow { display: none; }
  .idrow .btn { min-height: 42px; }
  .btnrow .btn.blue { flex: 1 1 auto; min-height: 40px; }
  .srcs button { padding: 7px 13px; }
  .confirm { font-size: 16px; }
}
</style>

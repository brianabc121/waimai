<script setup lang="ts">
// The map of a customer's address (docs/ADDRESS_PICK_DESIGN.md sections 5,
// 6, 13): ① the map with the pin in its middle and, under it, the places
// around the pin, the address book's first (places other customers had
// orders delivered to), Google's only where the book has too few, and the
// pin's own street last. Choosing a place takes the pin to it. ② Typing in
// the search box turns the page into the search: the book's places first,
// Google's suggestions after them; one picked goes back to the map, the pin
// on it, to look once more before confirming.
//
// What is kept is the pin's position: the name is only what people read.
// The store's delivery areas are never drawn or named here; the customer is
// only told whether the spot can be delivered to and what it costs.
//
// Staff and the platform choose spots with PlaceDesk.vue, which keeps its look.
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { listAddresses, termsAt, type DeliveryTerms } from '../addresses'
import { customer } from '../customer'
import { extend, money, t } from '../i18n'
import { mapsKey, parseLatLng, storeScope, type Place, type Scope } from '../maps'
import { AUTO_WAIT, hintPlace, nearbyAddresses, ownAddresses, reportPlace } from '../addressSuggest'
import { around as aroundList, chooseFirst, far, marks, NEARBY_FEW, searched } from '../placeList'
import { plazaCities, type PlazaCity } from '../plaza'
import type { LatLng, View } from '../geo'
import type { Picked } from '../picked'
import { ApiError } from '../api'
import MapCanvas from './MapCanvas.vue'
import UnitMark from './UnitMark.vue'
import { buildingIn, keptUnit, splitUnit, unechoed, withBuilding, withoutBuilding } from '../unitSplit'


const props = defineProps<{
  // the store whose delivery is asked about; without one nothing is said about delivery
  slug?: string; currency?: string
  // where to start: a saved pin, else the store, else wherever the map opens
  start?: { lat: number; lng: number } | null; name?: string; shop?: { lat: number; lng: number; name: string; country?: string } | null
  pickup?: boolean
  // keepable: an out-of-range spot may still be chosen (for the address book)
  keepable?: boolean
  // region: also say which country and region the point is in
  region?: boolean
  // what the spot is for: a delivery address (with the tip to pick the very
  // building, and "this place is wrong"), a store's own place, anything else
  kind?: 'address' | 'shop' | 'spot'
  // resting: the address form stands beside the map (a wide screen), which
  // then only shows the place chosen; a tap on it asks to choose again (wake)
  resting?: boolean
  // heading: what the page is called, where the caller knows better ("修改收货地址")
  heading?: string
}>()
const emit = defineEmits<{ done: [p: Picked, terms: DeliveryTerms | null]; close: []; pickup: []; wake: [] }>()
const kind = computed(() => props.kind ?? 'spot')

const key = ref<string | null>(null)
const map = ref<InstanceType<typeof MapCanvas>>()
const initial = computed<View>(() => ({
  center: props.start ? [props.start.lat, props.start.lng] : props.shop ? [props.shop.lat, props.shop.lng] : [14.5547, 121.0244], zoom: 17 }))

// ---- ① the map and the places around the pin ----
const at = ref<LatLng | null>(null)
const terms = ref<DeliveryTerms | null>(null)
const checking = ref(false), failed = ref(false), note = ref('')
const list = ref<Place[]>([]), looking = ref(false)
const pin = ref<Place | null>(null)
const chosen = ref<Place | null>(null)
// the city at the pin, as the map names it
const city = ref(''), country = ref(props.shop?.country ?? '')
// tall: the list pulled up over most of the map
const tall = ref(false)
// A place picked in the search (or the saved one): when the map settles on
// it, it is listed first and chosen.
let kept: Place | null = props.name ? { label: props.name } : null
// following: the map is being taken to a place chosen from the list, which stays as it is
let following = false
let settleTimer = 0, typeTimer = 0, seq = 0, listSeq = 0, findSeq = 0
// stale: the map came to rest while the form was in front, and the list is not of this spot
let stale = false

onMounted(async () => { key.value = await mapsKey() })
onBeforeUnmount(() => { clearTimeout(settleTimer); clearTimeout(typeTimer) })

// Searches stay in the store's country and look near the store first: nobody
// orders from a store in Manila to an address in New York.
let scoped: Scope | null = null
async function mapReady() {
  if (waiting) { const w = waiting; waiting = null; map.value?.setView({ center: w, zoom: Math.max(17, map.value.view.zoom) }) }
  moved()
  if (!props.shop || !map.value) return
  scoped = await storeScope(props.shop, p => map.value?.resolve(p) ?? Promise.resolve(null))
  if (scoped.country) country.value = scoped.country
  map.value?.scope(scoped)
}

// Every time the map comes to rest, the pin is somewhere new.
function moved() {
  const c = map.value?.view.center
  if (!c) return
  if (at.value && Math.abs(at.value[0] - c[0]) < 1e-7 && Math.abs(at.value[1] - c[1]) < 1e-7) return
  at.value = [c[0], c[1]]
  if (props.slug) checking.value = true
  clearTimeout(settleTimer)
  settleTimer = window.setTimeout(settled, 500)
}
watch(() => map.value?.view, moved)

async function settled() {
  const p = at.value
  if (!p) return
  void check(p)
  // nothing is listed while the form is in front: Google's nearby places cost money
  if (props.resting) { stale = true; return }
  if (following) {
    // taken to a place from the list: the list stays, only the pin's own street is the new spot's
    following = false
    void pinStreet(p)
    return
  }
  await around(p)
}
async function check(p: LatLng) {
  if (!props.slug) return
  const n = ++seq
  try {
    const r = await termsAt(props.slug, p[0], p[1])
    if (n !== seq) return
    terms.value = r; failed.value = false
  } catch {
    if (n !== seq) return
    terms.value = null; failed.value = true
  }
  checking.value = false
}
const pinRow = (p: LatLng, line?: string): Place => ({ label: t('adp.pin'), detail: line || `${p[0].toFixed(5)}, ${p[1].toFixed(5)}`, at: p, distance_m: 0 })
async function pinStreet(p: LatLng) {
  const n = listSeq
  const s = await map.value?.street(p).catch(() => null)
  if (n !== listSeq || !pin.value) return
  const was = chosen.value === pin.value
  pin.value = pinRow(p, s?.line)
  if (was) chosen.value = pin.value
}
// The address book's places within a kilometre first (Q2); Google's nearby
// places only while there are fewer than five; the pin's own street last.
async function around(p: LatLng) {
  const n = ++listSeq
  looking.value = true
  const [ours, street] = await Promise.all([nearbyAddresses(p), map.value!.street(p).catch(() => null)])
  const google = ours.length < NEARBY_FEW ? await map.value!.places(p).catch(() => [] as Place[]) : []
  if (n !== listSeq) return
  looking.value = false
  if (street?.region) { city.value = street.region.city || street.region.province; country.value ||= street.region.country_code }
  const head = kept ? { ...kept, at: p, distance_m: 0 } : null
  list.value = aroundList(ours, google, head)
  pin.value = pinRow(p, street?.line)
  chosen.value = chooseFirst(list.value, head) ?? pin.value
  kept = null
}
// Back from the form to choosing: the list of where the pin is now.
watch(() => props.resting, r => {
  if (r) { if (searching.value) closeSearch(); return }
  if ((stale || !list.value.length) && at.value) { stale = false; void around(at.value) }
})

// Choosing a place takes the pin to it, the list staying as it is (5.3).
function choose(p: Place) {
  chosen.value = p
  const c = map.value?.view.center
  if (!p.at || !c || (Math.abs(p.at[0] - c[0]) < 1e-7 && Math.abs(p.at[1] - c[1]) < 1e-7)) return
  following = true
  if (props.slug) checking.value = true
  map.value!.setView({ center: p.at, zoom: Math.max(17, map.value!.view.zoom) })
}

function locateMe() {
  note.value = ''
  if (!navigator.geolocation) { note.value = t('pp.me_denied'); return }
  navigator.geolocation.getCurrentPosition(
    p => map.value?.setView({ center: [p.coords.latitude, p.coords.longitude], zoom: Math.max(17, map.value.view.zoom) }),
    () => { note.value = t('pp.me_denied') }, { enableHighAccuracy: true, timeout: 10000 })
}

// The drawer: dragged (or tapped) up, the list takes most of the page.
let grab = 0
function grabStart(e: PointerEvent) { grab = e.clientY; window.addEventListener('pointerup', grabEnd, { once: true }) }
function grabEnd(e: PointerEvent) {
  const dy = e.clientY - grab
  tall.value = Math.abs(dy) < 8 ? !tall.value : dy < 0
  void nextTick(() => map.value?.setView(map.value.view))
}

// ---- the city beside the search box (5.5, Q6): the plaza's cities of the same country ----
const cities = ref<PlazaCity[] | null>(null), citiesOpen = ref(false)
async function openCities() {
  citiesOpen.value = true
  if (cities.value) return
  const l = await plazaCities().catch(() => null)
  cities.value = (l?.countries ?? []).filter(c => !country.value || c.code === country.value).flatMap(c => c.cities).filter(c => c.center)
}
function toCity(c: PlazaCity) {
  citiesOpen.value = false
  if (!c.center) return
  city.value = c.name
  scoped = { country: country.value || scoped?.country, near: c.center }
  map.value?.scope(scoped)
  map.value?.setView({ center: c.center, zoom: 15 })
}

// ---- ② the search ----
const searching = ref(false), q = ref('')
// "4001 trump tower": the unit is marked in the box, looked up in our addresses without it, and
// goes to the form's unit box with the place picked (docs/ADDRESS_UNIT_DESIGN.md §6); Google is
// asked for all of it, as typed (§22, brian 2026-12-22)
const qSkip = ref<string[]>([])
const qspan = computed(() => kind.value === 'address' ? splitUnit(q.value, { places: [city.value], skip: qSkip.value, country: country.value }) : null)
// the unit of the place picked in the search, given back with it
let pickedUnit = ''
const found = ref<Place[]>([]), moreAt = ref(0), finding = ref(false), searchedFor = ref('')
const input = ref<HTMLInputElement>()
// the customer's own saved places, offered before anything is typed (6.2)
const mine = ref<Place[]>([])
let mineLoaded = false
function openSearch() {
  if (searching.value) return
  searching.value = true
  told.value = ''
  if (!mineLoaded && kind.value === 'address' && customer.phone) {
    mineLoaded = true
    listAddresses().then(r => {
      mine.value = r.addresses.filter(a => a.lat != null && a.lng != null).slice(0, 5)
        .map(a => ({ label: a.place_name, detail: a.place_address || undefined, at: [a.lat!, a.lng!] as LatLng, id: a.place_id || undefined, own: true }))
    }).catch(() => { /* nothing of theirs to offer */ })
  }
}
function closeSearch() {
  searching.value = false; q.value = ''; found.value = []; searchedFor.value = ''; searchNote.value = ''; qSkip.value = []
  // the dropped search is not still looking (review 5b80f72 F02-8)
  clearTimeout(typeTimer); findSeq++; finding.value = false
  input.value?.blur()
}
const popular = computed(() => list.value.filter(p => p.popular).slice(0, 5))
// At least two letters, and a pause, before anything is asked (6.3).
function onType() {
  openSearch()
  clearTimeout(typeTimer)
  // text: all that is typed, for Google; free: without the unit, for our addresses, kept without it
  const text = q.value.trim(), free = (qspan.value?.address ?? q.value).trim()
  const n = ++findSeq
  if ([...text].length < 2) { found.value = []; searchedFor.value = ''; finding.value = false; return }
  finding.value = true
  typeTimer = window.setTimeout(async () => {
    // typed coordinates are a point, not words to look up
    const direct = parseLatLng(text)
    if (direct) { found.value = [{ label: text, at: direct }]; moreAt.value = 1; finding.value = false; searchedFor.value = text; return }
    const ours = [...free].length >= 2 ? (await ownAddresses({ q: free, slug: props.slug, near: at.value })).map(hintPlace).filter(p => p.at) : []
    if (n !== findSeq) return
    found.value = ours; moreAt.value = ours.length; searchedFor.value = free
    // Google's suggestions follow by themselves, those already ours left out (Q5)
    let google = await map.value!.suggest(text).catch(() => [] as Place[])
    // Only when Google finds nothing for all of it: Google seldom knows a compound's buildings,
    // without "5棟" (§20, Q8); then without the unit (§22)
    const tried = new Set([text])
    for (const again of [withoutBuilding(text), free]) {
      if (google.length || n !== findSeq) break
      if ([...again].length >= 2 && !tried.has(again)) { tried.add(again); google = await map.value!.suggest(again).catch(() => [] as Place[]) }
    }
    if (n !== findSeq) return
    const r = searched(ours, google)
    found.value = r.list; moreAt.value = r.more; finding.value = false
  }, AUTO_WAIT)
}
const googled = computed(() => found.value.length > moreAt.value)
// searchNote: said over the search when it was opened with words from elsewhere (a pasted message)
const searchNote = ref('')
// openSearchWith opens the search with these words already typed (section 9).
async function openSearchWith(text: string, note = '') {
  openSearch()
  q.value = text.slice(0, 120)
  searchNote.value = note
  await nextTick()
  input.value?.focus()
  onType()
}
// goTo takes the pin to a place found elsewhere (a pasted message: a place
// of the book, a map link), listed first and chosen, to be looked at once and
// confirmed (docs/ADDRESS_PASTE_DESIGN.md 5.4, 5.6); why is said over the list.
let waiting: LatLng | null = null
function goTo(p: Place, why = '') {
  if (!p.at) return
  if (searching.value) closeSearch()
  kept = { label: p.label, detail: p.detail, id: p.id, book: p.book, popular: p.popular }
  pickedUnit = ''
  told.value = why
  if (!map.value) { waiting = p.at; return }
  const c = map.value.view.center
  if (c && Math.abs(p.at[0] - c[0]) < 1e-7 && Math.abs(p.at[1] - c[1]) < 1e-7) { void around(p.at); return }
  following = false
  map.value.setView({ center: p.at, zoom: Math.max(17, map.value.view.zoom) })
}
// told: why the pin is where it is ("the map link you pasted"), until it is confirmed or searched
const told = ref('')
defineExpose({ openSearchWith, goTo })
// A place picked in the search: back to the map, the pin on it (6.4).
async function pickFound(p: Place) {
  const typed = q.value, span = qspan.value
  const where = p.at ?? await p.locate?.() ?? null
  if (!where) return
  // the building typed is the address's: a place without it (the compound,
  // Google's place) keeps it in its name, as the desk does (§20, Q6)
  const bld = kind.value !== 'address' ? '' : (span ? span.building : buildingIn(typed))?.s ?? ''
  // Google is asked for all that was typed: a name that says it back is the place without the unit (§22)
  const label = unechoed(p.label, typed, span)
  kept = { label: bld ? withBuilding(label, bld) : label, detail: p.detail, id: p.id, book: p.book, popular: p.popular }
  // what was typed after a Chinese house number and the place does not say goes with it (§14)
  pickedUnit = keptUnit(typed, span, [label, p.detail].join(' '))
  closeSearch()
  const c = map.value?.view.center
  if (c && Math.abs(where[0] - c[0]) < 1e-7 && Math.abs(where[1] - c[1]) < 1e-7) { void around(where); return }
  following = false
  map.value!.setView({ center: where, zoom: Math.max(17, map.value!.view.zoom) })
}
function enter() { if (found.value.length) void pickFound(found.value[0]) }
const pieces = (s: string) => marks(s, searchedFor.value)

// ---- "this place is wrong" (10.4) ----
const reporting = ref(false), reportOf = ref<Place | null>(null), reason = ref(''), reportNote = ref(''), reportMsg = ref(''), sending = ref(false), thanks = ref(false)
const bookRows = computed(() => list.value.filter(p => p.book))
function openReport() {
  reportOf.value = chosen.value?.book ? chosen.value : bookRows.value[0] ?? null
  reason.value = ''; reportNote.value = ''; reportMsg.value = ''
  reporting.value = true
}
async function sendReport() {
  const p = reportOf.value
  if (!p?.book || !reason.value || sending.value) return
  if (!customer.phone) { reportMsg.value = t('adp.r.login'); return }
  sending.value = true
  try {
    // "it is somewhere else": where the pin is now is where the customer says it is
    const there = reason.value === 'place' && at.value ? { lat: at.value[0], lng: at.value[1] } : {}
    await reportPlace(p.book, { reason: reason.value, note: reportNote.value.trim(), ...there })
    reporting.value = false; thanks.value = true
    setTimeout(() => { thanks.value = false }, 2500)
  } catch (e) {
    reportMsg.value = e instanceof ApiError && e.code === 'REPORT_LIMIT' ? t('adp.r.limit') : e instanceof ApiError && e.code === 'NOT_FOUND' ? t('adp.r.gone_now') : t('adp.r.failed')
  } finally { sending.value = false }
}

// ---- confirm ----
const blocked = computed(() => !!props.slug && !props.keepable && (!terms.value || !terms.value.deliverable))
const ready = computed(() => !!at.value && !!chosen.value && !searching.value && !checking.value && !blocked.value)
const resolving = ref(false)
async function done() {
  if (!ready.value || !at.value || !chosen.value || resolving.value) return
  const c = chosen.value, p = at.value
  const pinOnly = c === pin.value
  const out: Picked = { lat: p[0], lng: p[1], name: pinOnly ? (c.detail || c.label) : c.label, address: pinOnly ? '' : (c.detail ?? ''),
    place_id: pinOnly ? '' : c.id ?? '' }
  if (pickedUnit) out.unit = pickedUnit
  if (props.region) {
    resolving.value = true
    out.region = await (map.value?.resolve(p) ?? Promise.resolve(null)).catch(() => null)
    resolving.value = false
  }
  told.value = ''
  emit('done', out, terms.value)
}
function back() { if (searching.value) closeSearch(); else emit('close') }
const state = computed(() => checking.value || !terms.value ? 'checking' : terms.value.deliverable ? 'in' : 'out')
const bubble = computed(() => !chosen.value ? '' : chosen.value === pin.value ? (chosen.value.detail ?? '') : chosen.value.label)
const title = computed(() => searching.value ? t('adp.search_title') : props.heading ? props.heading : kind.value === 'address' ? t('adp.title') : kind.value === 'shop' ? t('adp.shop_title') : t('pp.title'))
const confirmText = computed(() => kind.value === 'address' ? t('adp.confirm') : kind.value === 'shop' ? t('adp.confirm_shop') : t('adp.confirm_spot'))
const distance = (m: number) => { const d = far(m); return t(d.km ? 'adp.km' : 'adp.m', { n: d.n }) }

extend({
  'adp.title': ['新增收货地址', 'Add an address'], 'adp.shop_title': ['店铺位置', 'Where your store is'], 'adp.search_title': ['搜索地址', 'Search'],
  'adp.search': ['搜索小区、写字楼、学校', 'Search a building, compound or school'],
  'adp.unit_mark': ['门牌号，点一下取消', 'Unit number. Tap to undo'],
  'adp.tip': ['为了骑手准确送达，请选到具体哪栋楼，如 1 号楼、A 座', 'So the rider finds you, pick the very building, e.g. Tower 1'],
  'adp.pin': ['图钉所在位置', 'Where the pin is'], 'adp.popular': ['常用', 'Popular'],
  'adp.m': ['{n} 米', '{n} m'], 'adp.km': ['{n} 公里', '{n} km'],
  'adp.confirm': ['确认地址', 'Confirm address'], 'adp.confirm_shop': ['确认店铺位置', 'Confirm the location'], 'adp.confirm_spot': ['就选这里', 'Use this spot'],
  'adp.grab': ['拉高或放下地点列表', 'Pull the list up or down'], 'adp.city': ['换城市', 'Change city'], 'adp.no_cities': ['暂时没有可选的城市', 'No cities to choose yet'],
  'adp.search_tip': ['请选择精确的收货地址，如 1 号楼、A 座', 'Pick the exact place, e.g. Tower 1'],
  'adp.mine': ['我的地址', 'My addresses'], 'adp.near_popular': ['附近常用', 'Popular nearby'], 'adp.more': ['更多地点', 'More places'],
  'adp.none': ['没有找到“{q}”', 'Nothing found for "{q}"'], 'adp.none_hint': ['换个说法试试，比如小区名、大楼名、街道名', 'Try other words: a compound, a building, a street'],
  'adp.drag': ['在地图上拖动选点', 'Pick on the map instead'], 'adp.cancel': ['取消', 'Cancel'],
  'adp.report': ['地点位置不对？告诉我们', 'Is a place wrong? Tell us'], 'adp.r.title': ['哪个地点不对？', 'Which place is wrong?'],
  'adp.r.name': ['名字不对', 'The name is wrong'], 'adp.r.place': ['位置不对', 'It is somewhere else'], 'adp.r.gone': ['这个地方不存在', 'There is no such place'],
  'adp.r.other': ['其他', 'Something else'], 'adp.r.note': ['补充一句（选填）', 'Anything to add (optional)'],
  'adp.r.place_hint': ['先把图钉拖到它真正的位置再提交', 'Move the pin to where it really is before you send'],
  'adp.r.send': ['提交', 'Send'], 'adp.r.thanks': ['谢谢，我们会尽快核对', 'Thank you, we will check it'],
  'adp.r.login': ['请先登录再反馈', 'Log in to tell us'], 'adp.r.limit': ['今天反馈得太多了，明天再试', 'That is enough reports for today. Try again tomorrow.'],
  'adp.r.gone_now': ['这个地点已经在核对了', 'This place is already being checked'], 'adp.r.failed': ['没有提交成功，请稍后再试', 'Could not send. Please try again.'],
  'adp.here': ['骑手将送到这里', 'The rider comes here'], 'adp.change': ['重新选择地点', 'Choose the place again'],
})
</script>

<template>
  <div class="ppick warm" :class="{ searching, tall, resting }" data-testid="picker" :data-resting="resting ? '1' : undefined">
   <div class="pk-frame">
    <div class="pk-head">
      <button class="pk-back" :aria-label="t('back')" data-testid="pin-back" @click="back"><span class="rtl-flip">‹</span></button>
      <b>{{ title }}</b>
    </div>
    <div class="pk-body">
      <form class="pk-search" @submit.prevent="enter">
        <button type="button" class="pk-city" :title="t('adp.city')" data-testid="pin-city" @click="openCities">
          <span>{{ city || '…' }}</span><svg viewBox="0 0 24 24" width="14" height="14" aria-hidden="true"><path d="M6 9l6 6 6-6" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" /></svg>
        </button>
        <span class="pk-q">
          <svg viewBox="0 0 24 24" width="17" height="17" aria-hidden="true"><circle cx="11" cy="11" r="6.5" fill="none" stroke="currentColor" stroke-width="2" /><path d="M16 16l4.5 4.5" stroke="currentColor" stroke-width="2" stroke-linecap="round" /></svg>
          <input ref="input" v-model="q" :placeholder="t('adp.search')" data-testid="pin-search" enterkeyhint="search" autocomplete="off" @focus="openSearch" @input="onType" />
          <UnitMark v-if="qspan" :box="input" :text="q" :from="qspan.from" :to="qspan.to" :spans="qspan.spans" :title="t('adp.unit_mark')" @cancel="qSkip = [...qSkip, ...[qspan.unit, ...(qspan.parts ?? [])].map(x => x.toLowerCase())]; onType()" />
        </span>
        <button v-if="q" type="button" class="pk-x" :aria-label="t('adp.cancel')" @click="q = ''; onType()">×</button>
        <button v-if="searching" type="button" class="pk-cancel" data-testid="pin-search-cancel" @click="closeSearch">{{ t('adp.cancel') }}</button>
      </form>

      <div class="pk-map">
        <MapCanvas v-if="key" ref="map" class="pk-canvas" :maps-key="key" :initial="initial" data-testid="pin-map" @ready="mapReady">
          <template #default="{ px }">
            <g v-if="shop" :transform="`translate(${px([shop.lat, shop.lng]).x} ${px([shop.lat, shop.lng]).y})`">
              <path d="M0 0C-3 -9 -11 -13 -11 -22A11 11 0 1 1 11 -22C11 -13 3 -9 0 0Z" fill="#d9480f" stroke="#fff" stroke-width="2" />
              <text y="15" text-anchor="middle" font-size="11.5" font-weight="700" fill="#b93a08" stroke="#fff" stroke-width="3" paint-order="stroke">{{ shop.name }}</text>
            </g>
          </template>
          <template #ui>
            <div v-if="resting && name" class="pk-bubble two" data-testid="pin-bubble"><small>{{ t('adp.here') }}</small>{{ name }}</div>
            <div v-else-if="bubble" class="pk-bubble" :class="{ out: state === 'out' }" data-testid="pin-bubble">{{ bubble }}</div>
            <svg class="pinmap-pin" width="34" height="44" viewBox="-17 -40 34 44">
              <ellipse cx="0" cy="1" rx="9" ry="3" fill="#000" opacity="0.25" />
              <path d="M0 0C-4 -12 -15 -17 -15 -26A15 15 0 1 1 15 -26C15 -17 4 -12 0 0Z" :fill="state === 'out' ? '#9a8f86' : '#a02c20'" stroke="#fff" stroke-width="2" /><circle cy="-26" r="5" fill="#fff" />
            </svg>
            <button type="button" class="mapc-float pk-me" :title="t('pp.me')" :aria-label="t('pp.me')" data-testid="pin-me" @click="locateMe">
              <svg viewBox="0 0 24 24" width="20" height="20" aria-hidden="true"><circle cx="12" cy="12" r="4" fill="none" stroke="currentColor" stroke-width="2" /><path d="M12 2v4M12 18v4M2 12h4M18 12h4" stroke="currentColor" stroke-width="2" stroke-linecap="round" /></svg>
            </button>
          </template>
        </MapCanvas>
        <div v-else class="pk-canvas muted" style="display:grid;place-items:center">{{ t('loading') }}</div>
        <!-- beside the form: the map only shows the place; a tap goes back to choosing -->
        <button v-if="resting" type="button" class="pk-wake" :aria-label="t('adp.change')" data-testid="pin-wake" @click="emit('wake')"></button>
      </div>

      <div class="pk-sheet">
        <button type="button" class="pk-grab" :aria-label="t('adp.grab')" data-testid="pin-grab" @pointerdown="grabStart"><i></i></button>
        <div v-if="kind === 'address'" class="pk-tip" data-testid="pin-tip">
          <svg viewBox="0 0 24 24" width="16" height="16" aria-hidden="true"><path d="M6 16V11a6 6 0 0112 0v5l1.5 2h-15zM10 20.5a2 2 0 004 0" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" /></svg>
          <span>{{ t('adp.tip') }}</span>
        </div>
        <div v-if="note" class="banner warn small pk-note">{{ note }}</div>
        <div v-if="told" class="pk-told" data-testid="pin-told">{{ told }}</div>
        <template v-if="slug">
          <div v-if="failed" class="pk-terms out">{{ t('pp.failed') }} <button class="btn link" @click="at && check(at)">{{ t('retry') }}</button></div>
          <div v-else-if="!terms" class="pk-terms muted">{{ t('pp.checking') }}</div>
          <div v-else-if="terms.deliverable" class="pk-terms in" :style="{ opacity: checking ? 0.55 : 1 }" data-testid="pin-result" :data-state="state">
            <b>{{ t('pp.can') }}</b>
            <span>{{ t('pp.terms', { fee: money(terms.fee, currency), min: money(terms.min_order, currency) }) }}<template v-if="terms.eta_minutes">{{ t('pp.eta', { n: terms.eta_minutes }) }}</template></span>
          </div>
          <div v-else class="pk-terms out" :style="{ opacity: checking ? 0.55 : 1 }" data-testid="pin-result" :data-state="state">
            <b>{{ t('pp.cannot') }}</b>
            <span>{{ t(keepable ? 'pp.cannot_keep' : 'pp.cannot_hint') }}</span>
            <button v-if="pickup" type="button" class="btn small" style="margin-top:8px" data-testid="pin-pickup" @click="emit('pickup')">{{ t('pp.to_pickup') }}</button>
          </div>
        </template>
        <div v-if="!searching" class="pk-list" data-testid="pin-list">
          <div v-if="looking && !list.length" class="muted pk-empty">{{ t('pp.looking') }}</div>
          <button v-for="(p, i) in [...list, ...(pin ? [pin] : [])]" :key="i" type="button" class="pk-place" :class="{ on: chosen === p, pinrow: p === pin }"
            data-testid="pin-place" :data-own="p.own ? '1' : undefined" :data-book="p.book || undefined" @click="choose(p)">
            <svg class="pi" viewBox="0 0 24 24" width="18" height="18" aria-hidden="true"><path d="M12 21s-6.5-6.1-6.5-11a6.5 6.5 0 0113 0c0 4.9-6.5 11-6.5 11z" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" /><circle cx="12" cy="10" r="2.3" fill="none" stroke="currentColor" stroke-width="1.8" /></svg>
            <span class="grow">
              <span class="n"><span class="nm">{{ p.label }}</span><i v-if="p.popular" class="pk-pop" data-testid="pin-popular">{{ t('adp.popular') }}</i></span>
              <span class="d" v-if="p.detail || (p.distance_m && p !== pin)">{{ p.detail }}<template v-if="p.distance_m && p !== pin"><template v-if="p.detail"> · </template>{{ distance(p.distance_m) }}</template></span>
            </span>
            <span class="rd"></span>
          </button>
          <button v-if="kind === 'address' && bookRows.length" type="button" class="pk-report" data-testid="pin-report" @click="openReport">{{ t('adp.report') }}</button>
        </div>
      </div>
      <div class="pk-foot">
        <button type="button" class="pk-confirm" :disabled="!ready || resolving" data-testid="pin-confirm" @click="done">{{ confirmText }}</button>
      </div>

      <!-- ② the search: over the map, under the search box -->
      <div v-if="searching" class="pk-results" data-testid="pin-results">
        <div v-if="kind === 'address'" class="pk-tip flat" data-testid="pin-search-tip">
          <svg viewBox="0 0 24 24" width="16" height="16" aria-hidden="true"><path d="M6 16V11a6 6 0 0112 0v5l1.5 2h-15zM10 20.5a2 2 0 004 0" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" /></svg>
          <span>{{ searchNote || t('adp.search_tip') }}</span>
        </div>
        <template v-if="!searchedFor && !finding">
          <template v-if="mine.length">
            <div class="pk-sec">{{ t('adp.mine') }}</div>
            <button v-for="(p, i) in mine" :key="'m' + i" type="button" class="pk-place" data-testid="pin-place" data-mine="1" @click="pickFound(p)">
              <svg class="pi" viewBox="0 0 24 24" width="18" height="18" aria-hidden="true"><path d="M4 11l8-7 8 7v9H4z" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" /></svg>
              <span class="grow"><span class="n"><span class="nm">{{ p.label }}</span></span><span class="d" v-if="p.detail">{{ p.detail }}</span></span>
            </button>
          </template>
          <template v-if="popular.length">
            <div class="pk-sec">{{ t('adp.near_popular') }}</div>
            <button v-for="(p, i) in popular" :key="'p' + i" type="button" class="pk-place" data-testid="pin-place" data-own="1" @click="pickFound(p)">
              <svg class="pi" viewBox="0 0 24 24" width="18" height="18" aria-hidden="true"><path d="M12 21s-6.5-6.1-6.5-11a6.5 6.5 0 0113 0c0 4.9-6.5 11-6.5 11z" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" /><circle cx="12" cy="10" r="2.3" fill="none" stroke="currentColor" stroke-width="1.8" /></svg>
              <span class="grow"><span class="n"><span class="nm">{{ p.label }}</span><i class="pk-pop">{{ t('adp.popular') }}</i></span><span class="d" v-if="p.detail">{{ p.detail }}</span></span>
            </button>
          </template>
        </template>
        <template v-else>
          <template v-for="(p, i) in found" :key="'f' + i">
            <div v-if="i === moreAt && moreAt > 0" class="pk-sec" data-testid="pin-more-head">{{ t('adp.more') }}</div>
            <button type="button" class="pk-place" data-testid="pin-place" :data-own="p.own ? '1' : undefined" @click="pickFound(p)">
              <svg class="pi" viewBox="0 0 24 24" width="18" height="18" aria-hidden="true"><path d="M12 21s-6.5-6.1-6.5-11a6.5 6.5 0 0113 0c0 4.9-6.5 11-6.5 11z" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" /><circle cx="12" cy="10" r="2.3" fill="none" stroke="currentColor" stroke-width="1.8" /></svg>
              <span class="grow">
                <span class="n"><span class="nm"><template v-for="(x, j) in pieces(p.label)" :key="j"><mark v-if="x.on">{{ x.s }}</mark><template v-else>{{ x.s }}</template></template></span><i v-if="p.popular" class="pk-pop">{{ t('adp.popular') }}</i></span>
                <span class="d" v-if="p.detail || p.distance_m">{{ p.detail }}<template v-if="p.distance_m"><template v-if="p.detail"> · </template>{{ distance(p.distance_m) }}</template></span>
              </span>
            </button>
          </template>
          <div v-if="finding" class="muted pk-empty">{{ t('pp.looking') }}</div>
          <div v-else-if="!found.length" class="pk-none" data-testid="pin-none">
            <b>{{ t('adp.none', { q: searchedFor }) }}</b>
            <span>{{ t('adp.none_hint') }}</span>
            <button type="button" class="pk-hollow" data-testid="pin-drag" @click="closeSearch">{{ t('adp.drag') }}</button>
          </div>
          <!-- Google's own words, where its places are listed without its map -->
          <div v-if="googled" class="pk-attr" data-testid="pin-google">Google Maps</div>
        </template>
      </div>

      <!-- the city list -->
      <div v-if="citiesOpen" class="pk-mask" @click.self="citiesOpen = false">
        <div class="pk-panel" data-testid="pin-cities">
          <div class="pk-panel-hd"><b>{{ t('adp.city') }}</b><button type="button" class="pk-x" @click="citiesOpen = false">×</button></div>
          <div v-if="cities && !cities.length" class="muted pk-empty">{{ t('adp.no_cities') }}</div>
          <div v-else-if="!cities" class="muted pk-empty">{{ t('loading') }}</div>
          <button v-for="c in cities ?? []" :key="c.id" type="button" class="pk-cityrow" :class="{ on: c.name === city }" data-testid="pin-city-row" @click="toCity(c)">{{ c.name }}</button>
        </div>
      </div>

      <!-- this place is wrong -->
      <div v-if="reporting" class="pk-mask" @click.self="reporting = false">
        <div class="pk-panel" data-testid="pin-report-sheet">
          <div class="pk-panel-hd"><b>{{ t('adp.r.title') }}</b><button type="button" class="pk-x" @click="reporting = false">×</button></div>
          <div class="pk-chips">
            <button v-for="p in bookRows" :key="p.book" type="button" :class="{ on: reportOf === p }" data-testid="pin-report-place" @click="reportOf = p">{{ p.label }}</button>
          </div>
          <div class="pk-reasons">
            <label v-for="r in ['name', 'place', 'gone', 'other']" :key="r" :class="{ on: reason === r }"><input v-model="reason" type="radio" name="pk-reason" :value="r" data-testid="pin-report-reason" /><i></i>{{ t('adp.r.' + r) }}</label>
          </div>
          <div v-if="reason === 'place'" class="pk-hint">{{ t('adp.r.place_hint') }}</div>
          <input v-model="reportNote" class="pk-note-in" maxlength="200" :placeholder="t('adp.r.note')" data-testid="pin-report-note" />
          <div v-if="reportMsg" class="banner bad small">{{ reportMsg }}</div>
          <button type="button" class="pk-confirm" :disabled="!reason || !reportOf || sending" data-testid="pin-report-send" @click="sendReport">{{ t('adp.r.send') }}</button>
        </div>
      </div>
      <div v-if="thanks" class="pk-toast" data-testid="pin-report-thanks">{{ t('adp.r.thanks') }}</div>
    </div>
   </div>
  </div>
</template>

<style scoped>
.ppick { height: 100%; min-height: 0; background: var(--bg); color: var(--ink); position: relative; container-type: inline-size; }
.pk-frame { display: flex; flex-direction: column; height: 100%; min-height: 0; position: relative; }
.pk-head { flex: none; height: 52px; display: grid; grid-template-columns: 48px 1fr 48px; align-items: center; background: var(--red-bg); color: #fff; }
.pk-head b { text-align: center; font-size: 17px; font-weight: 600; }
.pk-back { border: 0; background: none; color: #fff; font-size: 30px; line-height: 1; height: 52px; cursor: pointer; }
.pk-body { flex: 1; min-height: 0; display: flex; flex-direction: column; position: relative; }

/* the search box: over the map, and at the top of the search */
.pk-search { position: absolute; left: 12px; right: 12px; top: 12px; z-index: 6; height: 44px; display: flex; align-items: center; background: #fff; border-radius: 22px;
  box-shadow: 0 4px 14px rgba(60, 30, 10, .16); font-size: 15px; }
.ppick.searching .pk-search { box-shadow: none; background: #f3ebde; }
.pk-city { display: flex; align-items: center; gap: 3px; height: 22px; padding: 0 10px 0 16px; border: 0; border-inline-end: 1px solid var(--line); background: none;
  font: inherit; font-weight: 600; color: var(--ink); cursor: pointer; max-width: 40%; }
.pk-city span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.pk-q { position: relative; flex: 1; min-width: 0; display: flex; align-items: center; gap: 7px; padding: 0 10px; color: #a8968a; }
.pk-q input { flex: 1; min-width: 0; border: 0; outline: 0 !important; background: none; font-size: 15px; padding: 0; height: 40px; color: var(--ink); }
.pk-q input::placeholder { color: #a8968a; }
.pk-x { border: 0; background: none; color: #a8968a; font-size: 22px; cursor: pointer; padding: 0 8px; line-height: 1; }
.pk-cancel { border: 0; background: none; color: var(--red); font: inherit; font-weight: 600; padding: 0 14px 0 6px; cursor: pointer; white-space: nowrap; }

/* the map */
.pk-map { flex: none; height: 52%; min-height: 150px; position: relative; transition: height .2s; }
.ppick.tall .pk-map { height: 150px; }
.ppick.tall .pk-me { display: none; }
.pk-canvas { position: absolute; inset: 0; }
.pk-bubble { position: absolute; left: 50%; top: 50%; transform: translate(-50%, calc(-100% - 50px)); z-index: 2; pointer-events: none; background: #fff; border-radius: 10px;
  padding: 6px 12px; box-shadow: 0 4px 14px rgba(60, 30, 10, .2); font-size: 13.5px; font-weight: 600; white-space: nowrap; max-width: 78%; overflow: hidden; text-overflow: ellipsis; }
.pk-bubble.two { display: grid; justify-items: center; gap: 1px; padding: 6px 14px 7px; }
.pk-bubble.two small { font-size: 11.5px; font-weight: 400; color: var(--muted); }
.pk-wake { position: absolute; inset: 0; z-index: 4; border: 0; background: transparent; cursor: pointer; padding: 0; }
.pk-bubble::after { content: ""; position: absolute; left: 50%; bottom: -6px; margin-left: -6px; border: 6px solid transparent; border-bottom: 0; border-top-color: #fff; }
/* above the map's zoom buttons (Google's and the stand-in's sit at the bottom corner) */
.pk-me { inset-inline-end: 12px; bottom: 112px; width: 42px; height: 42px; border-radius: 12px; border: 0; display: grid; place-items: center; cursor: pointer; color: var(--ink); }

/* the drawer under the map */
.pk-sheet { flex: 1; min-height: 0; margin-top: -16px; position: relative; z-index: 3; background: var(--paper); border-radius: 16px 16px 0 0; display: flex; flex-direction: column;
  box-shadow: 0 -4px 14px rgba(60, 30, 10, .08); overflow: hidden; }
.pk-grab { flex: none; border: 0; background: none; padding: 7px 0 3px; cursor: grab; touch-action: none; }
.pk-grab i { display: block; width: 36px; height: 4px; border-radius: 2px; background: #e0d3c0; margin: 0 auto; }
.pk-tip { flex: none; display: flex; align-items: center; gap: 7px; margin: 4px 12px 2px; padding: 8px 12px; border-radius: 9px; background: linear-gradient(90deg, #fdf0d2, #fbe7b3);
  color: var(--red-deep); font-size: 12.5px; line-height: 1.4; }
.pk-tip.flat { margin: 0; border-radius: 0; }
.pk-note { margin: 6px 12px 0; }
.pk-told { flex: none; margin: 6px 12px 0; padding: 7px 11px; border-radius: 9px; font-size: 12.5px; line-height: 1.4; background: #fff6dc; color: #7a5200; border: 1px solid #f0d58c; }
.pk-terms { flex: none; margin: 6px 12px 0; padding: 7px 11px; border-radius: 9px; font-size: 12.5px; display: grid; gap: 2px; }
.pk-terms.in { background: #e6f2ea; color: #2f7d4f; }
.pk-terms.out { background: var(--bad-soft); color: var(--bad); }
.pk-terms.muted { background: #f6ecdc; }
.pk-list { flex: 1; min-height: 0; overflow-y: auto; padding-top: 2px; }
.pk-empty { padding: 14px 16px; font-size: 14px; }
.pk-place { display: flex; align-items: flex-start; gap: 10px; width: 100%; text-align: start; border: 0; border-bottom: 1px solid #f1e8da; background: none; padding: 11px 14px 10px;
  cursor: pointer; font: inherit; color: inherit; }
.pk-place .pi { color: #a8968a; margin-top: 2px; flex: none; }
.pk-place .grow { flex: 1; min-width: 0; display: block; }
.pk-place .n { display: flex; align-items: center; gap: 6px; min-width: 0; font-size: 15px; font-weight: 600; }
.pk-place .nm { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.pk-place .d { display: block; font-size: 12.5px; color: var(--muted); margin-top: 2px; overflow-wrap: anywhere; }
.pk-place .rd { width: 20px; height: 20px; border-radius: 50%; border: 1.5px solid #cdbfac; flex: none; margin-top: 2px; display: grid; place-items: center; }
.pk-place.on { background: #fff3e6; }
.pk-place.on .pi { color: var(--red); }
.pk-place.on .rd { border-color: var(--red); background: var(--red); }
.pk-place.on .rd::after { content: ""; width: 8px; height: 8px; border-radius: 50%; background: #fff; }
.pk-place.pinrow .n { font-weight: 500; }
.pk-place mark { background: none; color: var(--red); font-weight: 700; }
.pk-pop { font-style: normal; font-size: 11px; line-height: 17px; padding: 0 6px; border-radius: 5px; white-space: nowrap; flex: none; font-weight: 600; border: 1px solid #e3b75a;
  color: #9a6a12; background: #fff8e6; }
.pk-report { display: block; border: 0; background: none; padding: 10px 14px 14px; font: inherit; font-size: 12.5px; color: var(--red); cursor: pointer; }
.pk-foot { flex: none; padding: 10px 14px calc(14px + env(safe-area-inset-bottom)); background: var(--paper); border-top: 1px solid #f1e8da; position: relative; z-index: 3; }
.pk-confirm { width: 100%; height: 48px; border: 0; border-radius: 24px; background: var(--red); color: #fff; font-size: 16px; font-weight: 700; letter-spacing: .1em; cursor: pointer;
  box-shadow: 0 4px 12px rgba(160, 44, 32, .25); }
.pk-confirm:disabled { background: #d9a59e; box-shadow: none; cursor: not-allowed; }

/* ② the search */
.pk-results { position: absolute; inset: 0; z-index: 5; background: var(--paper); padding-top: 68px; overflow-y: auto; }
.pk-sec { padding: 12px 14px 4px; font-size: 12.5px; color: var(--muted); display: flex; align-items: center; gap: 6px; }
.pk-sec::after { content: ""; flex: 1; height: 1px; background: var(--line); }
.pk-attr { text-align: end; padding: 8px 14px; font-family: Roboto, Arial, sans-serif; font-size: 12px; color: #5f6368; }
.pk-none { display: grid; justify-items: center; gap: 6px; text-align: center; padding: 40px 26px 20px; color: var(--muted); }
.pk-none b { color: var(--ink); font-size: 15px; }
.pk-hollow { margin-top: 10px; height: 34px; padding: 0 16px; border-radius: 17px; border: 1px solid var(--red); color: var(--red); background: #fff; font: inherit; font-weight: 600; cursor: pointer; }

/* sheets over the page: the cities, "this place is wrong" */
.pk-mask { position: absolute; inset: 0; z-index: 8; background: rgba(31, 20, 12, .42); display: flex; align-items: flex-end; }
.pk-panel { width: 100%; max-height: 80%; overflow-y: auto; background: var(--paper); border-radius: 16px 16px 0 0; padding: 4px 14px calc(16px + env(safe-area-inset-bottom)); display: grid; gap: 10px; }
.pk-panel-hd { display: flex; align-items: center; justify-content: space-between; padding: 10px 0 0; font-size: 16px; }
.pk-cityrow { border: 0; border-bottom: 1px solid #f1e8da; background: none; text-align: start; padding: 12px 2px; font: inherit; font-size: 15px; cursor: pointer; color: inherit; }
.pk-cityrow.on { color: var(--red); font-weight: 700; }
.pk-chips { display: flex; flex-wrap: wrap; gap: 7px; }
.pk-chips button { border: 0; border-radius: 8px; padding: 5px 12px; background: #f6ecdc; color: #5d4a3d; font: inherit; font-size: 13.5px; cursor: pointer; }
.pk-chips button.on { background: #fff1dc; color: var(--red); box-shadow: inset 0 0 0 1px var(--red); font-weight: 600; }
.pk-reasons { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
.pk-reasons label { display: flex; align-items: center; gap: 7px; padding: 9px 10px; border-radius: 10px; background: #fff; border: 1px solid var(--line); cursor: pointer; font-size: 14px; }
.pk-reasons input { position: absolute; opacity: 0; width: 1px; height: 1px; }
.pk-reasons i { width: 17px; height: 17px; border-radius: 50%; border: 1.5px solid #cdbfac; display: grid; place-items: center; flex: none; }
.pk-reasons label.on { border-color: var(--red); color: var(--red); font-weight: 600; }
.pk-reasons label.on i { border-color: var(--red); }
.pk-reasons label.on i::after { content: ""; width: 8px; height: 8px; border-radius: 50%; background: var(--red); }
.pk-hint { font-size: 12.5px; color: #9a6a12; }
.pk-note-in { border: 1px solid var(--line); border-radius: 10px; padding: 10px 12px; font-size: 15px; background: #fff; }
.pk-toast { position: absolute; left: 50%; bottom: 90px; transform: translateX(-50%); z-index: 9; background: rgba(31, 35, 40, .92); color: #fff; font-size: 13px; padding: 8px 14px;
  border-radius: 10px; white-space: nowrap; }

/* Wide (an address form on a computer, a big sheet): the place list in a
   column on the left, the map filling the rest (section 12). */
@container (min-width: 760px) {
  .pk-frame { display: grid; grid-template-columns: 420px minmax(0, 1fr); grid-template-rows: auto auto minmax(0, 1fr) auto; }
  .pk-body { display: contents; }
  .pk-head { grid-area: 1 / 1; background: var(--paper); color: var(--ink); border-bottom: 1px solid #f1e8da; }
  .pk-back { color: var(--ink); }
  .pk-search { grid-area: 2 / 1; position: relative; left: auto; right: auto; top: auto; margin: 12px; box-shadow: none; background: #f3ebde; }
  .pk-map { grid-column: 2; grid-row: 1 / -1; height: auto; min-height: 0; border-inline-start: 1px solid var(--line); }
  .ppick.tall .pk-map { height: auto; }
  .ppick.tall .pk-me { display: grid; }
  .pk-sheet { grid-area: 3 / 1; margin-top: 0; border-radius: 0; box-shadow: none; }
  .pk-grab { display: none; }
  .pk-foot { grid-area: 4 / 1; }
  .pk-results { grid-area: 3 / 1 / 5 / 2; position: relative; inset: auto; padding-top: 0; }
  .pk-mask { inset: 0; inset-inline-end: auto; width: 420px; }
  .pk-toast { left: 210px; }
  [dir="rtl"] .pk-toast { left: auto; right: 210px; transform: translateX(50%); }
}
</style>

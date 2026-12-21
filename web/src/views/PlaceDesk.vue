<script setup lang="ts">
// Choosing a spot on the map, for staff and the platform (the order desk, a
// booking taken by staff, a parcel sent for a member, the address book page,
// the plaza's cities). Customers have their own page, PlacePicker.vue
// (docs/ADDRESS_PICK_DESIGN.md section 13): this one keeps its look, but the
// places around the pin come from the address book first, as there, and the
// pin goes to a place when it is chosen from the list.
//
// The pin stays in the middle of the map; staff either type and pick a
// suggestion, or move the map and pick one of the places around the pin.
// What is kept is the pin's position: the name is only what people read.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { termsAt, type DeliveryTerms } from '../addresses'
import { money, t } from '../i18n'
import { mapsKey, parseLatLng, storeScope, type Place } from '../maps'
import { hintPlace, nearbyAddresses, ownAddresses } from '../addressSuggest'
import { around as aroundList, chooseFirst, NEARBY_FEW } from '../placeList'
import { fmtDist, plane, labelPoint, type LatLng, type View } from '../geo'
import type { Picked } from '../picked'
import type { Zone } from '../types'
import { metres, zoneAt } from '../manualAddress'
import MapCanvas from './MapCanvas.vue'
import './manual/strings'

const props = defineProps<{
  // the store whose delivery is asked about; without one nothing is said about delivery
  slug?: string; currency?: string
  // where to start: a saved pin, else the store, else wherever the map opens
  start?: { lat: number; lng: number } | null; name?: string; shop?: { lat: number; lng: number; name: string; country?: string } | null
  // embedded: shown beside a form, with no header of its own
  embedded?: boolean; pickup?: boolean
  autocomplete?: 'off'
  // keepable: an out-of-range spot may still be chosen (for the address book)
  keepable?: boolean
  // region: also say which country and region the point is in
  region?: boolean
  // The order desk (docs/MANUAL_ADDRESS_DESIGN.md §8): the words staff typed
  // are searched at once; the store's delivery areas are drawn and the one
  // the pin is in named (staff only); side: the map fills the space it is
  // given, the search floats on it; firm: the pin cannot stay on the store.
  query?: string; zones?: Zone[]; side?: boolean; firm?: boolean
}>()
const emit = defineEmits<{ done: [p: Picked, terms: DeliveryTerms | null]; close: []; pickup: [] }>()

const key = ref<string | null>(null)
const map = ref<InstanceType<typeof MapCanvas>>()
const initial = computed<View>(() => ({
  center: props.start ? [props.start.lat, props.start.lng] : props.shop ? [props.shop.lat, props.shop.lng] : [14.5547, 121.0244], zoom: 17 }))

const at = ref<LatLng | null>(null)
const terms = ref<DeliveryTerms | null>(null)
const checking = ref(false), failed = ref(false), note = ref('')
const q = ref(''), typing = ref(false)
const list = ref<Place[]>([]), looking = ref(false)
const chosen = ref<Place | null>(null)
// more: what is listed is ours, and Google has not been asked for these words yet
const more = ref(false)
// A place the customer picked by name: when the map settles on it, it stays chosen.
let kept: Place | null = props.name ? { label: props.name } : null
let settleTimer = 0, typeTimer = 0, seq = 0, listSeq = 0

const esc = (e: KeyboardEvent) => { if (e.key === 'Escape') emit('close') }
onMounted(async () => {
  if (props.side) window.addEventListener('keydown', esc)
  key.value = await mapsKey()
})
onBeforeUnmount(() => { clearTimeout(settleTimer); clearTimeout(typeTimer); window.removeEventListener('keydown', esc) })

// Searches stay in the store's country and look near the store first: nobody
// orders from a store in Manila to an address in New York.
async function mapReady() {
  moved()
  // the words typed in the address box are looked up at once (§8)
  if (props.query?.trim() && !q.value) { q.value = props.query.trim(); startAt = !props.start; onType() }
  if (!props.shop || !map.value) return
  const s = await storeScope(props.shop, p => map.value?.resolve(p) ?? Promise.resolve(null))
  map.value?.scope(s)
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
  // the map was taken to a place chosen from the list: the list stays as it is
  if (following) { following = false; return }
  if (!typing.value) await around(p)
}
let following = false
// startAt: the pin goes to the first of our places found for the typed words (§8), once
let startAt = false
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
// The address book's places around the pin first; Google's only where it
// has too few (docs/ADDRESS_PICK_DESIGN.md 5.2); the pin's own street last.
async function around(p: LatLng) {
  const n = ++listSeq
  looking.value = true
  const [ours, street] = await Promise.all([nearbyAddresses(p), map.value!.street(p).catch(() => null)])
  const google = ours.length < NEARBY_FEW ? await map.value!.places(p).catch(() => [] as Place[]) : []
  if (n !== listSeq) return
  looking.value = false
  const pin: Place = { label: t('pp.pin_only'), detail: street?.line ?? `${p[0].toFixed(5)}, ${p[1].toFixed(5)}`, at: p, distance_m: 0 }
  const head = kept ? { ...kept, at: p } : null
  list.value = [...aroundList(ours, google, head), pin]
  // the nearest named place, not the bare pin (it is last, at 0 m, and
  // would always win; review 5b80f72 F02-7)
  const named = list.value.slice(0, -1)
  chosen.value = chooseFirst(named, head) ?? (head ? named[0] ?? pin : pin)
  kept = null
}

// Typed words are looked up among our own addresses first (the address
// book's public places); Google is asked when none match, or for "more".
function onType() {
  clearTimeout(typeTimer)
  const text = q.value.trim()
  more.value = false
  if (text.length < 2) { typing.value = false; if (at.value) void around(at.value); return }
  typing.value = true
  typeTimer = window.setTimeout(async () => {
    const n = ++listSeq
    looking.value = true
    // typed coordinates are a point, not words to look up
    const ours = parseLatLng(text) ? [] : (await ownAddresses({ q: text, slug: props.slug, near: at.value })).map(hintPlace).filter(p => p.at)
    if (n !== listSeq) return
    if (ours.length) {
      looking.value = false; list.value = ours; chosen.value = null; more.value = true
      if (startAt && ours[0].at) { following = true; map.value?.setView({ center: ours[0].at, zoom: Math.max(17, map.value.view.zoom) }) }
      startAt = false
      return
    }
    startAt = false
    const found = await map.value!.suggest(text).catch(() => [] as Place[])
    if (n !== listSeq) return
    looking.value = false
    list.value = found; chosen.value = null
  }, 300)
}
async function loadMore() {
  const text = q.value.trim(), n = ++listSeq
  more.value = false; looking.value = true
  const found = await map.value!.suggest(text).catch(() => [] as Place[])
  if (n !== listSeq) return
  looking.value = false
  const have = new Set(list.value.map(p => p.id || p.label))
  list.value = [...list.value, ...found.filter(p => !have.has(p.id || p.label))]
}
async function pick(p: Place) {
  if (!typing.value) {
    // the pin goes to the place chosen; the list stays as it is
    chosen.value = p
    const c = map.value?.view.center
    if (p.at && c && (Math.abs(p.at[0] - c[0]) > 1e-7 || Math.abs(p.at[1] - c[1]) > 1e-7)) {
      following = true
      map.value!.setView({ center: p.at, zoom: Math.max(17, map.value!.view.zoom) })
    }
    return
  }
  // a suggestion: go there, then offer what is around it with this one chosen
  const where = p.at ?? await p.locate?.() ?? null
  if (!where) return
  kept = { label: p.label, detail: p.detail, id: p.id }
  typing.value = false; q.value = ''; more.value = false
  list.value = []; chosen.value = null
  const c = map.value!.view.center
  // already there (the map opened on this number's last pin): the map will not move, so list it now
  if (Math.abs(where[0] - c[0]) < 1e-7 && Math.abs(where[1] - c[1]) < 1e-7) { void around(where); return }
  map.value!.setView({ center: where, zoom: Math.max(17, map.value!.view.zoom) })
}
function enter() { if (typing.value && list.value.length) void pick(list.value[0]) }

function locateMe() {
  note.value = ''
  if (!navigator.geolocation) { note.value = t('pp.me_denied'); return }
  navigator.geolocation.getCurrentPosition(
    p => map.value?.setView({ center: [p.coords.latitude, p.coords.longitude], zoom: Math.max(17, map.value.view.zoom) }),
    () => { note.value = t('pp.me_denied') }, { enableHighAccuracy: true, timeout: 10000 })
}

const blocked = computed(() => !!props.slug && !props.keepable && (!terms.value || !terms.value.deliverable))
// Staff only: the area the pin is in, and how far it is from the store.
const zoneHere = computed(() => props.zones && at.value ? zoneAt(props.zones, at.value) : null)
const fromShop = computed(() => props.shop && at.value ? metres([props.shop.lat, props.shop.lng], at.value) : null)
// still on the store: nobody has put the pin where the customer is yet (§8)
const onShop = computed(() => !!props.firm && fromShop.value != null && fromShop.value < 30)
const ready = computed(() => !!at.value && !!chosen.value && !typing.value && !checking.value && !blocked.value && !onShop.value)
// the areas as drawn on the map, with their names where they read best
const rings = computed(() => (props.zones ?? []).filter(z => z.active && z.polygon.length >= 3).map(z => {
  const p = plane(z.polygon[0]), mid = p.from(labelPoint(p.ring(z.polygon)))
  return { z, mid: mid as LatLng }
}))
const resolving = ref(false)
async function done() {
  if (!ready.value || !at.value || !chosen.value || resolving.value) return
  const c = chosen.value, p = at.value
  const pinOnly = c.label === t('pp.pin_only')
  const out: Picked = { lat: p[0], lng: p[1], name: pinOnly ? (c.detail || c.label) : c.label, address: pinOnly ? '' : (c.detail ?? ''),
    place_id: pinOnly ? '' : c.id ?? '' }
  if (props.region) {
    resolving.value = true
    out.region = await (map.value?.resolve(p) ?? Promise.resolve(null)).catch(() => null)
    resolving.value = false
  }
  emit('done', out, terms.value)
}
const state = computed(() => checking.value || !terms.value ? 'checking' : terms.value.deliverable ? 'in' : 'out')
</script>

<template>
  <div class="ppick" :class="{ embedded, side }" data-testid="picker">
    <div v-if="!embedded" class="pp-head"><button v-if="!side" class="pp-back" :aria-label="t('back')" data-testid="pin-back" @click="emit('close')"><span class="rtl-flip">‹</span></button><b>{{ t('pp.title') }}</b>
      <button v-if="side" type="button" class="btn small pp-close" data-testid="pin-close" @click="emit('close')">{{ t('mad.back_items') }}</button></div>
    <MapCanvas v-if="key" ref="map" class="pp-map" :maps-key="key" :initial="initial" data-testid="pin-map" @ready="mapReady">
      <template #default="{ px }">
        <g v-for="r in rings" :key="r.z.id" data-testid="pin-zone">
          <polygon :points="r.z.polygon.map(c => { const p = px(c); return p.x + ',' + p.y }).join(' ')" :fill="r.z.color || '#2a78d6'" fill-opacity="0.06"
            :stroke="r.z.color || '#2a78d6'" stroke-width="1.5" stroke-dasharray="6 4" />
          <text :x="px(r.mid).x" :y="px(r.mid).y" text-anchor="middle" font-size="12" font-weight="700" :fill="r.z.color || '#2a78d6'" stroke="#fff" stroke-width="3" paint-order="stroke">{{ r.z.name }} · {{ money(r.z.fee, currency) }}</text>
        </g>
        <g v-if="shop" :transform="`translate(${px([shop.lat, shop.lng]).x} ${px([shop.lat, shop.lng]).y})`">
          <path d="M0 0C-3 -9 -11 -13 -11 -22A11 11 0 1 1 11 -22C11 -13 3 -9 0 0Z" fill="#d9480f" stroke="#fff" stroke-width="2" />
          <text y="15" text-anchor="middle" font-size="11.5" font-weight="700" fill="#b93a08" stroke="#fff" stroke-width="3" paint-order="stroke">{{ shop.name }}</text>
        </g>
      </template>
      <template #ui>
        <svg class="pinmap-pin" width="34" height="44" viewBox="-17 -40 34 44">
          <ellipse cx="0" cy="1" rx="9" ry="3" fill="#000" opacity="0.25" />
          <path d="M0 0C-4 -12 -15 -17 -15 -26A15 15 0 1 1 15 -26C15 -17 4 -12 0 0Z" :fill="state === 'out' ? '#b42318' : '#1d4ed8'" stroke="#fff" stroke-width="2" /><circle cy="-26" r="5" fill="#fff" />
        </svg>
        <div class="pp-tip" :class="{ warn: onShop }">{{ onShop ? t('mad.move_off') : t('pp.drag') }}</div>
        <button type="button" class="mapc-float pp-me" :title="t('pp.me')" :aria-label="t('pp.me')" @click="locateMe">◎</button>
      </template>
    </MapCanvas>
    <div v-else class="pp-map muted" style="display:grid;place-items:center">{{ t('loading') }}</div>

    <div class="pp-body">
      <form class="pp-search" @submit.prevent="enter">
        <span>🔍</span><input v-model="q" :placeholder="t('pp.search')" data-testid="pin-search" :autocomplete="autocomplete" enterkeyhint="search" @input="onType" />
        <button v-if="q" type="button" class="pp-x" @click="q = ''; onType()">×</button>
      </form>
      <div v-if="note" class="banner warn small">{{ note }}</div>
      <template v-if="slug">
        <div v-if="failed" class="banner bad small">{{ t('pp.failed') }} <button class="btn link" @click="at && check(at)">{{ t('retry') }}</button></div>
        <div v-else-if="!terms" class="pp-terms muted">{{ t('pp.checking') }}</div>
        <div v-else-if="terms.deliverable && zones" class="pp-terms in" :style="{ opacity: checking ? 0.55 : 1 }" data-testid="pin-result" :data-state="state">
          <b data-testid="pin-zone-name">{{ zoneHere?.name ?? t('pp.can') }}</b> · {{ t('vo.delivery_fee') }} {{ money(terms.fee, currency) }}<template v-if="fromShop != null"> · {{ t('mad.from_store', { d: fmtDist(fromShop) }) }}</template>
        </div>
        <div v-else-if="terms.deliverable" class="pp-terms in" :style="{ opacity: checking ? 0.55 : 1 }" data-testid="pin-result" :data-state="state">
          <b>{{ t('pp.can') }}</b>
          <div class="small muted">{{ t('pp.terms', { fee: money(terms.fee, currency), min: money(terms.min_order, currency) }) }}<template v-if="terms.eta_minutes">{{ t('pp.eta', { n: terms.eta_minutes }) }}</template></div>
        </div>
        <div v-else class="pp-terms out" :style="{ opacity: checking ? 0.55 : 1 }" data-testid="pin-result" :data-state="state">
          <b>{{ t('pp.cannot') }}</b><template v-if="zones && fromShop != null"> · {{ t('mad.from_store', { d: fmtDist(fromShop) }) }}</template>
          <div class="small">{{ t(zones ? 'mad.out_fee' : keepable ? 'pp.cannot_keep' : 'pp.cannot_hint') }}</div>
          <button v-if="pickup" type="button" class="btn small" style="margin-top:8px" data-testid="pin-pickup" @click="emit('pickup')">{{ t('pp.to_pickup') }}</button>
        </div>
      </template>
      <div class="pp-listhd">
        <span class="muted">📍 {{ t(typing ? 'pp.results' : 'pp.nearby') }}</span>
        <button type="button" class="btn primary small" :disabled="!ready || resolving" data-testid="pin-confirm" @click="done">{{ t(firm ? 'mad.here' : 'pp.done') }}</button>
      </div>
      <div class="pp-list" data-testid="pin-list">
        <div v-if="looking && !list.length" class="muted pp-empty">{{ t('pp.looking') }}</div>
        <div v-else-if="typing && !list.length" class="muted pp-empty">{{ t('pp.none') }}</div>
        <button v-for="(p, i) in list" :key="i" type="button" class="pp-place" :class="{ on: chosen === p }" data-testid="pin-place" :data-own="p.own ? '1' : undefined" @click="pick(p)">
          <span class="grow">
            <span class="n">{{ p.label }}</span>
            <span class="d" v-if="p.detail || p.distance_m">{{ p.detail }}<template v-if="p.distance_m"><template v-if="p.detail"> · </template>{{ t('pp.metres', { n: p.distance_m }) }}</template></span>
          </span>
          <span v-if="chosen === p" class="tick">✓</span>
        </button>
        <button v-if="typing && more" type="button" class="pp-place pp-more" data-testid="pin-more" @click="loadMore">{{ t('pp.more') }}</button>
        <div v-if="looking && list.length" class="muted pp-empty">{{ t('pp.looking') }}</div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.ppick { display: flex; flex-direction: column; background: #fff; height: 100%; min-height: 0; }
.pp-head { display: flex; align-items: center; padding: 12px 14px; border-bottom: 1px solid var(--line); font-size: 17px; flex: none; }
.pp-head b { flex: 1; text-align: center; margin-inline-end: 34px; }
.pp-back { border: 0; background: none; font-size: 28px; line-height: 1; width: 34px; cursor: pointer; color: var(--ink); }
.pp-map { height: 38vh; min-height: 220px; max-height: 360px; flex: none; position: relative; }
.ppick.embedded .pp-map { height: 300px; }
.pp-tip { position: absolute; left: 50%; top: 12px; transform: translateX(-50%); background: rgba(31, 35, 40, .88); color: #fff; font-size: 12.5px; padding: 5px 12px; border-radius: 16px; white-space: nowrap; pointer-events: none; z-index: 2; }
.pp-tip.warn { background: #b42318; }
.pp-me { inset-inline-end: 12px; bottom: 30px; width: 40px; height: 40px; border-radius: 50%; border: 0; cursor: pointer; font-size: 18px; color: var(--brand); }
.pp-body { flex: 1; min-height: 0; display: flex; flex-direction: column; gap: 8px; padding: 12px 12px 0; }
.pp-search { display: flex; align-items: center; gap: 8px; background: #f1f2f4; border-radius: 22px; height: 44px; padding: 0 14px; flex: none; }
.pp-search:focus-within { background: #fff; outline: 2px solid var(--brand); }
.pp-search input { border: 0; outline: 0 !important; background: none; flex: 1; min-width: 0; padding: 0; font-size: 15px; height: 100%; }
.pp-x { border: 0; background: none; color: #9aa1ab; font-size: 22px; cursor: pointer; }
.pp-terms { border: 1px solid var(--line); border-radius: 10px; padding: 9px 12px; font-size: 14px; flex: none; }
.pp-terms.in { border-color: #2a78d6; background: #f3f8ff; }
.pp-terms.out { border-color: #f3c4bf; background: var(--bad-soft); color: var(--bad); }
.pp-listhd { display: flex; align-items: center; justify-content: space-between; font-size: 14px; flex: none; }
.pp-listhd .btn { min-height: 34px; padding: 0 18px; font-size: 15px; }
.pp-list { flex: 1; min-height: 80px; overflow-y: auto; margin: 0 -12px; }
.pp-empty { padding: 14px 16px; font-size: 14px; }
.pp-place { display: flex; align-items: center; gap: 10px; width: 100%; text-align: start; border: 0; border-top: 1px solid #f0f1f3; background: #fff; padding: 11px 16px; cursor: pointer; font: inherit; color: inherit; }
.pp-place .grow { flex: 1; min-width: 0; display: block; }
.pp-place .n { display: block; font-size: 15.5px; font-weight: 600; }
.pp-place .d { display: block; font-size: 13px; color: #7b828c; }
.pp-place .tick { color: var(--brand); font-size: 18px; font-weight: 700; }
.pp-place.on { background: var(--brand-soft); }
.pp-more { color: var(--brand); font-weight: 600; font-size: 14.5px; }
/* side: the map fills the space, the search and the list float on its left (§8) */
/* the page places it (absolute, over the item list); its parts are placed inside it */
.ppick.side .pp-head { padding-inline-start: 16px; }
.ppick.side .pp-head b { margin-inline-end: 0; text-align: start; }
/* the tip sits over the pin, clear of the floating list */
.ppick.side .pp-tip { left: calc(50% + 22px); top: calc(50% - 52px); transform: none; }
.pp-close { white-space: nowrap; }
.ppick.side .pp-map { position: absolute; inset: 53px 0 0 0; height: auto; max-height: none; }
.ppick.side .pp-body { position: absolute; inset-inline-start: 12px; top: 65px; width: 340px; max-width: calc(100% - 24px); max-height: calc(100% - 90px);
  padding: 10px 10px 0; background: #fff; border-radius: 12px; box-shadow: 0 6px 22px rgba(60, 30, 10, .2); z-index: 3; }
.ppick.side .pp-list { margin: 0 -10px; max-height: 50vh; }
</style>

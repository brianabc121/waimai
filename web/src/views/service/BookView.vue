<script setup lang="ts">
// Booking a service (docs/BOOKING_DESIGN.md §7.1, effect pictures 01, 02):
// the services picked on the store page, with their sizes and add-ons, who
// does them ("不指定" first: the store assigns, at the base price), the day
// and time among the free ones, then what it will cost about, the store's
// notes and its rule for changing. Booking makes the service order at once
// (docs/ORDER_KIND_DESIGN.md §5.6), and the page goes on to it. A store
// that comes to homes (§5.9) asks where: at the store or at one of the
// guest's addresses, inside the area it comes to, with the fee for coming.
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, get, newKey, post } from '../../api'
import { listAddresses, usable, type Address } from '../../addresses'
import { cameAI, cameFrom } from '../../cameFrom'
import { customer, loadCustomer, loginRoute } from '../../customer'
import { locale, mn, money, pick, t } from '../../i18n'
import { storePath } from '../../site'
import { tryToken } from '../../tryMode'
import type { Item, Storefront } from '../../types'
import {
  atZone, canServe, dayLabel, doneAt, hm, lineName, listPrice, optText, presetOptions, serviceMinutes, toggleOption, todayIn,
  type BookedOrder, type BookingEstimate, type ProfileCard, type PublicStaff, type ServiceLineInput, type SlotDay, type StoreBooking, type StoreCards,
} from '../../service'
import MePage from '../me/MePage.vue'
import NotePicker from '../NotePicker.vue'
import AddressSheet from '../AddressSheet.vue'
import { helper } from '../../help/helper'
import { linesText, readLines } from './svcLook'
import './svcStrings'
import './svcStrings2'
import './homeStrings'

const props = defineProps<{ slug: string }>()
const route = useRoute(), router = useRouter()
const store = ref<Storefront | null>(null), book = ref<StoreBooking | null>(null), error = ref('')
const tz = computed(() => book.value?.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone)
const cur = computed(() => store.value?.branch.currency ?? 'PHP')
const m = (v: number) => money(v, cur.value)
const word = computed(() => book.value?.staff_word || t('bk.staff_word'))

interface Line extends ServiceLineInput { key: number }
let seq = 0
const lines = ref<Line[]>([])
// classes are booked by session on the timetable, not here (review 5b80f72 F08-8)
const items = computed(() => new Map((store.value?.categories ?? []).flatMap(c => c.items)
  .filter(i => i.kind === 'service' && i.service?.book_shape !== 'class').map(i => [i.id, i])))
const bookable = computed(() => [...items.value.values()].filter(i => i.service?.online_bookable && !i.sold_out && doneAt(i, where.value)))
const itemOf = (l: Line) => items.value.get(l.item_id) as Item
const guests = computed(() => Math.max(1, ...lines.value.map(l => l.guest)))
const linesOf = (g: number) => lines.value.filter(l => l.guest === g)
// the person the page was opened for ("约 TA"): theirs are theirs, nothing is
// picked for the guest (docs/SERVICE_STORE_STYLE_DESIGN.md FD8)
let wanted = 0
function addLine(id: number, guest = 1, options: number[] | null = null) {
  const it = items.value.get(id)
  if (!it || lines.value.length >= 8) return
  const same = linesOf(guest)[0]
  lines.value.push({ key: ++seq, guest, item_id: id, option_ids: chosenOf(it, options), staff_id: same?.staff_id ?? (wanted && canServe(it, wanted) ? wanted : 0), gender: same?.gender ?? '', room_kind_id: same?.room_kind_id })
}
// the choices made on the store page that the service still has; the ones it starts with where a group lacks one
function chosenOf(it: Item, ids: number[] | null) {
  if (!ids) return presetOptions(it)
  const there = ids.filter(id => it.groups.some(g => g.options.some(o => o.id === id && !o.sold_out)))
  const ok = it.groups.every(g => { const n = g.options.filter(o => there.includes(o.id)).length; return n >= g.min_select && (!g.max_select || n <= g.max_select) })
  return ok ? there : presetOptions(it)
}
function dropLine(l: Line) {
  lines.value = lines.value.filter(x => x !== l)
  // guests stay numbered from 1
  const left = [...new Set(lines.value.map(x => x.guest))].sort((a, b) => a - b)
  for (const x of lines.value) x.guest = left.indexOf(x.guest) + 1
}

helper.tuck = true
onUnmounted(() => { helper.tuck = false })
onMounted(async () => {
  try {
    const [s, b] = await Promise.all([
      get<Storefront>(`/stores/${props.slug}?lang=${locale.value}`),
      get<StoreBooking>(`/stores/${props.slug}/booking`),
    ])
    store.value = s; book.value = b
    wanted = Number(route.query.staff) || 0
    if (!b.staff.some(p => p.id === wanted)) wanted = 0
    for (const l of readLines(String(route.query.s || ''))) addLine(l.item_id, 1, l.option_ids)
    // (same?.staff_id gives the later ones the first's, theirs or not)
    for (const l of lines.value) l.staff_id = wanted && canServe(itemOf(l), wanted) ? wanted : 0
  } catch (e) { error.value = (e as Error).message }
})

// ---- where (§5.9): at the store, or at one of the guest's addresses ----
const canVisit = computed(() => book.value?.settings.visit ?? true)
const canHome = computed(() => !!book.value?.settings.home)
const where = ref<'visit' | 'home'>(route.query.where === 'home' ? 'home' : 'visit')
const atHome = computed(() => where.value === 'home')
watch(book, b => {
  if (!b) return
  if (!b.settings.home) where.value = 'visit'
  else if (!b.settings.visit) where.value = 'home'
})
// the services and people of the other place go
watch(where, w => {
  lines.value = lines.value.filter(l => !items.value.has(l.item_id) || doneAt(itemOf(l), w))
  if (w === 'home') for (const l of lines.value) if (l.staff_id && !(book.value?.staff ?? []).some(p => p.id === l.staff_id && p.home_ok)) l.staff_id = 0
})
const addresses = ref<Address[]>([]), addressId = ref<number | null>(Number(route.query.addr) || null), showSheet = ref(false), loggedIn = ref(false)
const address = computed(() => addresses.value.find(a => a.id === addressId.value) ?? null)
const shopPin = computed(() => { const b = store.value?.branch; return b && b.lat != null && b.lng != null ? { lat: b.lat, lng: b.lng, name: b.name, country: b.country_code } : null })
async function loadAddresses() {
  if (!atHome.value) return
  loggedIn.value = !!(await loadCustomer()) && customer.verified
  if (!loggedIn.value) return
  try {
    addresses.value = (await listAddresses(props.slug)).addresses
    if (!address.value || !usable(address.value)) addressId.value = addresses.value.find(a => usable(a))?.id ?? null
  } catch { addresses.value = [] }
}
watch(atHome, () => void loadAddresses(), { immediate: true })
function chooseAddress(a: Address) { addressId.value = a.id; showSheet.value = false }
function bookChanged(list: Address[]) { addresses.value = list; if (address.value && !usable(address.value)) addressId.value = null }
// back from signing in, the same page
function backHere() {
  const staff = new Set(lines.value.map(l => l.staff_id))
  return router.resolve({ path: route.path, query: { ...route.query, s: linesText(lines.value.map(l => ({ item_id: l.item_id, option_ids: l.option_ids }))),
    staff: staff.size === 1 && lines.value[0]?.staff_id ? String(lines.value[0].staff_id) : undefined, day: day.value, t: time.value,
    where: atHome.value ? 'home' : undefined, addr: atHome.value && addressId.value ? String(addressId.value) : undefined } }).fullPath
}
function loginForAddress() { void router.push(loginRoute(backHere(), props.slug)) }
const placeBody = () => atHome.value ? { where: 'home', address_id: addressId.value ?? undefined } : {}

// ---- who ----
// the people who do every service of a guest, as the store lists them (at a home, those who go to homes)
const peopleFor = (g: number) => (book.value?.staff ?? []).filter(p => (!atHome.value || p.home_ok) &&
  linesOf(g).every(l => (itemOf(l)?.service?.staff_need ?? 1) > 0 && canServe(itemOf(l), p.id)))
const extras = (l: Line) => itemOf(l).groups.flatMap(g => g.options).filter(o => l.option_ids.includes(o.id)).reduce((n, o) => n + o.price_delta, 0)
// what a guest's services list at with this person (the level's price) or anyone (the base price)
const priceWith = (g: number, p: PublicStaff | null) => linesOf(g).reduce((n, l) => n + listPrice(itemOf(l), p?.level_id ?? -1) + extras(l), 0)
const pickedOf = (g: number) => linesOf(g)[0]?.staff_id ?? 0
function setPerson(g: number, id: number) { for (const l of linesOf(g)) l.staff_id = id }
function setGender(g: number, v: '' | 'f' | 'm') { for (const l of linesOf(g)) l.gender = v }
function setRoom(g: number, v: number) { for (const l of linesOf(g)) l.room_kind_id = v || undefined }
const chosenFee = computed(() => book.value?.settings.chosen_fee ?? 0)
// kinds of room a guest's services may take, when the guest may choose
const roomsFor = (g: number) => {
  if (!book.value?.settings.room_pick || atHome.value) return []
  const ids = new Set(linesOf(g).flatMap(l => itemOf(l)?.service?.room_kinds ?? []))
  return book.value.room_kinds.filter(k => ids.has(k.id))
}
const genderOn = computed(() => !!book.value?.settings.gender_pick)
const ready = computed(() => lines.value.length > 0 && lines.value.every(l => items.value.has(l.item_id)))

// ---- what each guest's services are for, when the store keeps cards about pets or cars (§5.8) ----
const cardFor = computed(() => book.value?.card_for ?? '')
const myCards = ref<ProfileCard[]>([])
async function loadCards() {
  if (!cardFor.value || !(await loadCustomer()) || !customer.verified) return
  try { myCards.value = (await get<StoreCards>(`/stores/${props.slug}/my-cards`)).cards.filter(c => c.subject === cardFor.value) } catch { myCards.value = [] }
}
watch(cardFor, () => void loadCards())
const cardOf = (g: number) => linesOf(g)[0]
function setCard(g: number, id: number, name = '') {
  for (const l of linesOf(g)) { l.card_id = id || undefined; l.card_name = id ? undefined : (name.trim() || undefined) }
}
const stars = (p: PublicStaff) => p.stars ? `★ ${p.stars.toFixed(1)}` : ''

// ---- when ----
// day and t come back with the guest from signing in (go)
const slots = ref<SlotDay[]>([]), day = ref(String(route.query.day || '')), time = ref(String(route.query.t || '')), loadingSlots = ref(false)
const shownDays = computed(() => slots.value.filter(d => d.times.length || d.full))
const times = computed(() => slots.value.find(d => d.day === day.value)?.times ?? [])
const body = () => lines.value.map(({ key: _k, ...l }) => l)
let timer = 0
async function loadSlots() {
  if (!ready.value || !book.value) { slots.value = []; return }
  loadingSlots.value = true
  try {
    const days = Math.min(14, (book.value.settings.ahead_days || 30) + 1)
    slots.value = (await post<{ days: SlotDay[] }>(`/stores/${props.slug}/booking/slots`, { from: todayIn(tz.value), days, lines: body(), where: where.value })).days
    if (!slots.value.some(d => d.day === day.value && d.times.length)) day.value = slots.value.find(d => d.times.length)?.day ?? ''
    if (!times.value.includes(time.value)) time.value = ''
    error.value = ''
    // the time chosen still stands for what is now asked for: its price is asked again
    if (time.value && !estimate.value) void price()
  } catch (e) { error.value = (e as Error).message }
  loadingSlots.value = false
}
watch(() => JSON.stringify(body()) + where.value, () => { clearTimeout(timer); timer = window.setTimeout(loadSlots, 250) })
watch(book, () => void loadSlots())

// ---- what it will cost, once a time is chosen ----
const estimate = ref<BookingEstimate | null>(null)
const start = computed(() => day.value && time.value ? atZone(day.value, time.value, tz.value) : '')
// the estimate asked for last: an answer for the time chosen before it is
// dropped, so the card shows the time that will be booked (review 5b80f72
// F08-9: 15:00 then 16:00 tapped could end with 15:00's card over a booking
// for 16:00)
let pricing = 0
async function price() {
  const n = ++pricing
  estimate.value = null
  if (!start.value || !ready.value || (atHome.value && !addressId.value)) return
  try {
    const e = await post<BookingEstimate>(`/stores/${props.slug}/booking/estimate`, { start: start.value, lines: body(), ...placeBody(), try: tryToken(props.slug) || undefined })
    if (n !== pricing) return
    estimate.value = e
    error.value = ''
  } catch (e) { if (n === pricing) error.value = errText(e) }
}
watch([start, addressId, where], () => void price())
function errText(e: unknown) {
  const code = e instanceof ApiError ? e.code : ''
  if (code === 'OUT_OF_ZONE') return t('hv.out_of_area')
  if (code === 'HOME_UNAVAILABLE' || code === 'HOME_UNDER_REVIEW') return t('hv.unavailable')
  if (code === 'VISIT_UNAVAILABLE') return t('hv.home_only')
  if (code === 'NOT_DONE_THERE') return t('hv.not_there')
  if (code === 'STAFF_UNAVAILABLE' && atHome.value) return t('hv.staff_not_home')
  return (e as Error).message
}
watch(() => JSON.stringify(body()), () => { pricing++; estimate.value = null })

// ---- book ----
const note = ref(''), busy = ref(false)
// a parent comes with anyone under 18 (§9 of SERVICE_DESIGN), when the store asks
const minors = ref(false)
const minorsOn = computed(() => !!book.value?.settings.minors_parent)
// an answer that ran out on a card (a vaccine): told, or refused when the store says so
const warnings = computed(() => estimate.value?.warnings ?? [])
const blocked = computed(() => warnings.value.some(w => w.block))
// what the store calls the guest, kept on this device for the next booking
const NAME_KEY = 'book-name'
// the store's notes for the whole booking (整单备注 offered on 预约确认, docs/OPTION_TEMPLATE_DESIGN.md §8)
const orderNotes = computed(() => (store.value?.order_notes ?? []).filter(n => n.modes.includes('booking')))
const noteTags = ref<number[]>([])
const guestName = ref((() => { try { return localStorage.getItem(NAME_KEY) ?? '' } catch { return '' } })())
// one key per try: a booking whose answer was lost and is sent again is the
// same booking; told that it may have gone through, the next try is a new
// one (review 5b80f72 F08-17)
let key = newKey()
const maybeBooked = ref(false)
const notice = computed(() => estimate.value?.notice || book.value?.settings.notice || '')
const changeHours = computed(() => Math.round((estimate.value?.change.minutes ?? book.value?.settings.change_min ?? 120) / 60 * 10) / 10)
async function go() {
  if (!estimate.value || busy.value || !guestName.value.trim() || blocked.value) return
  if (!(await loadCustomer(true)) || !customer.verified) {
    // back from signing in with the same services, person, day and time
    void router.push(loginRoute(backHere(), props.slug)); return
  }
  if (atHome.value && !addressId.value) { error.value = t('hv.pick_address'); return }
  busy.value = true; error.value = ''; maybeBooked.value = false
  try {
    const r = await post<BookedOrder>(`/stores/${props.slug}/service-orders`, {
      start: start.value, lines: body(), ...placeBody(), note: note.value.trim(), minors: minorsOn.value && minors.value, note_tag_ids: noteTags.value, customer_name: guestName.value.trim(), lang: locale.value, expected_total: estimate.value.totals.total,
      try: tryToken(props.slug) || undefined, came_from: cameFrom() || undefined, came_ai: cameAI() || undefined,
    }, { 'Idempotency-Key': key })
    try { localStorage.setItem(NAME_KEY, guestName.value.trim()) } catch { /* private window */ }
    void router.replace(`/o/${r.access_token}`)
  } catch (e) {
    if (e instanceof ApiError && e.code === 'SLOT_TAKEN') { error.value = t('bk.taken'); time.value = ''; void loadSlots() }
    else if (e instanceof ApiError && e.code === 'QUOTE_CHANGED') { error.value = t('bk.c.price_changed'); void price() }
    else if (e instanceof ApiError && e.code === 'TOO_MANY_BOOKINGS') error.value = t('bk.c.too_many')
    else if (e instanceof ApiError && e.code === 'CARD_EXPIRED') error.value = t('bk.pf.expired_block')
    else if (e instanceof ApiError && e.code === 'IDEMPOTENCY_CONFLICT') { maybeBooked.value = true; key = newKey() }
    else error.value = errText(e)
  }
  busy.value = false
}
const lengthOf = (l: Line) => serviceMinutes(itemOf(l), l.option_ids)
const groupsOf = (it: Item) => it.groups.filter(g => g.options.some(o => !o.sold_out))
</script>

<template>
  <MePage :title="t('bk.c.title')" :back="storePath(slug)" open active="home" layout="narrow">
    <div class="bv" data-testid="book-page">
      <div v-if="store" class="shop"><b>{{ mn(store.brand ?? store.branch) }}</b>
        <router-link :to="storePath(slug)" class="small">{{ t('bk.c.back') }} ›</router-link></div>
      <div v-if="error" class="banner bad" data-testid="book-error">{{ error }}</div>
      <div v-if="maybeBooked" class="banner warn" data-testid="book-maybe">{{ t('bk.c.maybe_booked') }}
        <router-link to="/orders">{{ t('bk.c.see_orders') }} ›</router-link></div>

      <!-- where: at the store or at home (§5.9) -->
      <section v-if="canHome" class="card" data-testid="book-where">
        <h3>{{ t('hv.where') }}</h3>
        <div v-if="canVisit" class="row opts">
          <button class="chip big" :class="{ on: !atHome }" data-testid="book-where-visit" @click="where = 'visit'">{{ t('hv.at_store') }}</button>
          <button class="chip big" :class="{ on: atHome }" data-testid="book-where-home" @click="where = 'home'">{{ t('hv.at_home') }}</button>
        </div>
        <template v-if="atHome">
          <button v-if="!loggedIn" class="btn block" data-testid="book-address-login" @click="loginForAddress">{{ t('hv.login_address') }}</button>
          <button v-else-if="address" class="addr" data-testid="book-address" @click="showSheet = true">
            <span class="grow"><b>{{ address.place_name }}</b><small>{{ address.unit }}<template v-if="address.place_address"> · {{ address.place_address }}</template></small>
              <small>{{ address.contact_name }} {{ address.phone }}</small></span><span class="muted small">{{ t('hv.change') }} ›</span></button>
          <button v-else class="btn block" data-testid="book-address-pick" @click="showSheet = true">{{ t('hv.pick_address') }}</button>
          <p class="muted small">{{ t('hv.trip_note', { n: book?.settings.home_trip ?? 30 }) }}</p>
        </template>
      </section>

      <!-- the services, guest by guest -->
      <section class="card">
        <h3>{{ t('bk.c.services') }}</h3>
        <template v-for="g in guests" :key="g">
          <div v-if="guests > 1" class="guest">{{ t('bk.guest_n', { n: g }) }}</div>
          <div v-for="l in linesOf(g)" :key="l.key" class="line" data-testid="book-line">
            <div class="row"><b class="grow">{{ lineName(itemOf(l)) }}</b><span class="muted small">{{ t('bk.minutes', { n: lengthOf(l) }) }}</span>
              <button class="x" :aria-label="t('bk.remove')" @click="dropLine(l)">✕</button></div>
            <div v-for="gr in groupsOf(itemOf(l))" :key="gr.id" class="opts">
              <span class="muted small">{{ gr.name_tr || pick(gr.name, gr.name_en) }}</span>
              <button v-for="o in gr.options.filter(x => !x.sold_out)" :key="o.id" class="chip" :class="{ on: l.option_ids.includes(o.id) }"
                @click="l.option_ids = toggleOption(itemOf(l), l.option_ids, gr.id, o.id)">{{ o.name_tr || pick(o.name, o.name_en) }}<template v-if="o.price_delta"> +{{ m(o.price_delta) }}</template><template v-if="o.extra_min"> · +{{ o.extra_min }}′</template></button>
            </div>
          </div>
          <div v-if="cardFor && linesOf(g).length" class="row opts" data-testid="book-card-for"><span class="muted small">{{ t('bk.pf.for_' + cardFor) }}</span>
            <button v-for="c in myCards" :key="c.id" class="chip" :class="{ on: cardOf(g)?.card_id === c.id }" data-testid="book-card" @click="setCard(g, c.id)">{{ c.name }}<template v-if="c.expired"> ⚠</template></button>
            <input class="cn" :value="cardOf(g)?.card_id ? '' : cardOf(g)?.card_name ?? ''" :placeholder="t('bk.pf.new_' + cardFor)" maxlength="30" data-testid="book-card-name"
              @input="setCard(g, 0, ($event.target as HTMLInputElement).value)" /></div>
        </template>
        <div class="row adds">
          <select class="grow" :value="0" data-testid="book-add" @change="addLine(Number(($event.target as HTMLSelectElement).value), guests); ($event.target as HTMLSelectElement).value = '0'">
            <option :value="0">{{ t('bk.add_service') }}</option>
            <option v-for="it in bookable" :key="it.id" :value="it.id">{{ lineName(it) }} · {{ m(it.price) }}</option></select>
          <button v-if="lines.length && guests < 4" class="btn small" data-testid="book-add-guest" @click="addLine(linesOf(guests)[0]?.item_id ?? bookable[0]?.id, guests + 1)">{{ t('bk.add_guest') }}</button>
        </div>
        <p v-if="!lines.length" class="muted small">{{ t('bk.c.none_picked') }}</p>
      </section>

      <!-- who -->
      <section v-if="lines.length" class="card">
        <h3>{{ t('bk.c.who', { word }) }}</h3>
        <template v-for="g in guests" :key="g">
          <div v-if="guests > 1" class="guest">{{ t('bk.guest_n', { n: g }) }}</div>
          <div class="people">
            <button class="person" :class="{ on: !pickedOf(g) }" data-testid="book-anyone" @click="setPerson(g, 0)">
              <span class="ph">?</span><span class="grow"><b>{{ t('bk.anyone') }}</b><small>{{ t('bk.c.anyone_hint') }}</small></span><span class="pr">{{ m(priceWith(g, null)) }}</span></button>
            <button v-for="p in peopleFor(g)" :key="p.id" class="person" :class="{ on: pickedOf(g) === p.id }" :data-testid="'book-person-' + p.name" @click="setPerson(g, p.id)">
              <img v-if="p.photo" v-small="40" :src="p.photo" alt="" class="ph" /><span v-else class="ph">{{ p.name.slice(0, 1) }}</span>
              <span class="grow"><b>{{ p.name }}<span v-if="p.certified" class="cert">{{ t('bk.lc.certified') }}</span></b><small><template v-if="stars(p)"><span class="stars">{{ stars(p) }}</span> · </template><template v-if="p.level_name">{{ p.level_name }}</template><template v-if="p.tags.length"> · {{ p.tags.join(' / ') }}</template></small></span>
              <span class="pr">{{ m(priceWith(g, p)) }}</span></button>
          </div>
          <div v-if="genderOn && !pickedOf(g)" class="row opts"><span class="muted small">{{ t('bk.c.gender') }}</span>
            <button v-for="x in ['', 'f', 'm'] as const" :key="x" class="chip" :class="{ on: (linesOf(g)[0]?.gender ?? '') === x }" @click="setGender(g, x)">{{ t('bk.gender.' + (x || 'any')) }}</button></div>
          <div v-if="roomsFor(g).length > 1" class="row opts"><span class="muted small">{{ t('bk.c.room') }}</span>
            <button class="chip" :class="{ on: !linesOf(g)[0]?.room_kind_id }" @click="setRoom(g, 0)">{{ t('bk.gender.any') }}</button>
            <button v-for="k in roomsFor(g)" :key="k.id" class="chip" :class="{ on: linesOf(g)[0]?.room_kind_id === k.id }" @click="setRoom(g, k.id)">{{ pick(k.name, k.name_en) }}<template v-if="k.fee"> +{{ m(k.fee) }}</template></button></div>
        </template>
        <p v-if="chosenFee" class="muted small">{{ t('bk.c.chosen_fee', { fee: m(chosenFee) }) }}</p>
      </section>

      <!-- when -->
      <section v-if="lines.length" class="card">
        <h3>{{ t('bk.when') }}</h3>
        <div class="days">
          <button v-for="d in shownDays" :key="d.day" class="day" :class="{ on: day === d.day, off: !d.times.length }" :disabled="!d.times.length" data-testid="book-day" :data-day="d.day" @click="day = d.day">
            {{ dayLabel(d.day) }}<small v-if="!d.times.length">{{ t('bk.c.full') }}</small></button>
        </div>
        <div v-if="loadingSlots && !slots.length" class="muted small">{{ t('loading') }}</div>
        <div v-else-if="!times.length" class="muted small" data-testid="book-no-times">{{ t('bk.c.no_times') }}</div>
        <div v-else class="times">
          <button v-for="x in times" :key="x" class="chip" :class="{ on: time === x }" data-testid="book-time" @click="time = x">{{ x }}</button>
        </div>
      </section>

      <!-- what it comes to -->
      <section v-if="estimate" class="card" data-testid="book-estimate">
        <h3>{{ t('bk.c.confirm') }}</h3>
        <div class="when">{{ dayLabel(day) }} {{ hm(estimate.start, tz) }}–{{ hm(estimate.end, tz) }}</div>
        <div v-if="estimate.home" class="homeat" data-testid="book-home-at"><b>{{ t('hv.at_home') }}</b> {{ estimate.home.line }}<template v-if="estimate.home.unit"> · {{ estimate.home.unit }}</template></div>
        <div v-for="(x, i) in estimate.lines" :key="i" class="eline">
          <span class="grow">{{ lineName(x) }}<small v-if="optText(x)"> · {{ optText(x) }}</small>
            <small v-if="x.kind === 'service'"> · {{ x.staff_name || t('bk.store_pick') }}<template v-if="x.chosen"> ({{ t('bk.chosen') }})</template> · {{ hm(x.starts_at, tz) }}<template v-if="x.room"> · {{ x.room }}</template></small></span>
          <span>{{ m(x.line_total) }}</span></div>
        <div v-if="estimate.home" class="eline" data-testid="book-home-fee"><span class="grow">{{ t('hv.fee') }}</span><span>{{ m(estimate.totals.delivery_fee) }}</span></div>
        <div v-for="d in estimate.dish_discounts" :key="d.promotion_id" class="eline gold"><span class="grow">{{ pick(d.name, d.name_en) }}</span><span>−{{ m(d.amount) }}</span></div>
        <div v-if="estimate.totals.discount" class="eline gold"><span class="grow">{{ estimate.totals.promotion_name ? pick(estimate.totals.promotion_name, estimate.totals.promotion_name_en) : t('bk.c.offer') }}</span><span>−{{ m(estimate.totals.discount) }}</span></div>
        <div class="eline tot"><span class="grow">{{ t('bk.estimate') }}</span><b data-testid="book-total">{{ m(estimate.totals.total) }}</b></div>
        <p class="muted small">{{ t(estimate.home ? 'hv.pay_after' : 'bk.c.pay_there') }}</p>
        <p v-if="estimate.home" class="muted small" data-testid="book-trip">{{ t('hv.trip_note', { n: estimate.trip ?? 30 }) }}</p>
        <p v-if="estimate.status === 'pending'" class="ox-tip small" data-testid="book-pending">{{ t('bk.c.pending') }}</p>
        <label class="field"><span>{{ t('bk.c.name') }}</span><input v-model="guestName" maxlength="80" autocomplete="name" :placeholder="t('bk.c.name_ph')" data-testid="book-name" /></label>
        <label class="field"><span>{{ t('bk.c.note') }}</span><textarea v-model="note" rows="2" maxlength="200" :placeholder="t('bk.c.note_ph')"></textarea></label>
        <NotePicker v-if="orderNotes.length" :groups="orderNotes" :model-value="noteTags" data-testid="book-order-notes" @update:model-value="noteTags = $event" />
        <div v-for="w in warnings" :key="w.code" class="warnb" :class="{ bad: w.block }" data-testid="book-warning">{{ t(w.block ? 'bk.pf.expired_block' : 'bk.pf.expired_tell', { names: (w.names ?? []).join('、') }) }}</div>
        <label v-if="minorsOn" class="chk" data-testid="book-minors"><input v-model="minors" type="checkbox" /> {{ t('bk.c.minors') }}</label>
        <div v-if="notice" class="notice"><b>{{ t('bk.r.notice') }}</b><p>{{ notice }}</p></div>
        <p class="muted small">{{ t('bk.c.change_rule', { h: changeHours }) }}</p>
        <p v-if="!estimate.home" class="muted small">{{ t('bk.c.goods_there') }}</p>
      </section>

      <div class="foot">
        <button class="btn primary block big" :disabled="!estimate || busy || !guestName.trim() || blocked" data-testid="book-confirm" @click="go">
          {{ !time ? t('bk.c.pick_time') : customer.verified ? t('bk.c.book') : t('bk.c.login_book') }}<template v-if="estimate"> · {{ m(estimate.totals.total) }}</template></button>
      </div>
    </div>
    <AddressSheet v-if="showSheet" :slug="slug" :currency="cur" :selected="addressId" :shop="shopPin" :country="store?.branch.country_code"
      :fields="store?.branch.contact_fields" :start-new="!addresses.length" @select="chooseAddress" @changed="bookChanged" @close="showSheet = false" />
  </MePage>
</template>

<style scoped>
.bv { display: grid; gap: 12px; padding-bottom: 90px; }
.shop { display: flex; justify-content: space-between; align-items: center; }
.card { background: var(--paper, #fff); border: 1px solid #efe3d1; border-radius: 14px; padding: 12px 14px; display: grid; gap: 8px; }
.card h3 { margin: 0; font-size: 15px; }
.guest { font-size: 13px; font-weight: 700; color: var(--brand); margin-top: 4px; }
.line { border-bottom: 1px dashed #efe3d1; padding-bottom: 8px; display: grid; gap: 6px; }
.row { display: flex; align-items: center; gap: 8px; }
.grow { flex: 1; min-width: 0; }
.x { border: 0; background: none; color: var(--muted); cursor: pointer; font-size: 14px; }
.opts { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
.chip { border: 1px solid #e3d3bb; background: #fff; border-radius: 999px; padding: 4px 12px; font: inherit; font-size: 13px; cursor: pointer; color: var(--ink); }
.chip.on { border-color: var(--brand); color: var(--brand); background: #fff4f2; font-weight: 600; }
.adds select { min-width: 0; }
.people { display: grid; gap: 6px; }
.person { display: flex; align-items: center; gap: 10px; border: 1px solid #efe3d1; background: #fff; border-radius: 12px; padding: 8px 10px; font: inherit; text-align: start; cursor: pointer; color: var(--ink); }
.person.on { border-color: var(--brand); box-shadow: 0 0 0 1px var(--brand); }
.person .ph { width: 40px; height: 40px; border-radius: 50%; object-fit: cover; background: #f4e7d3; display: grid; place-items: center; font-weight: 700; color: var(--brand); flex: none; }
.person .grow { display: grid; }
.person small { font-size: 12px; color: var(--muted); }
.person .pr { font-weight: 700; color: var(--brand); white-space: nowrap; }
.days { display: flex; gap: 6px; overflow-x: auto; padding-bottom: 2px; }
.day { flex: none; border: 1px solid #e3d3bb; background: #fff; border-radius: 10px; padding: 6px 10px; font: inherit; font-size: 13px; cursor: pointer; display: grid; justify-items: center; color: var(--ink); }
.day.on { border-color: var(--brand); color: #fff; background: var(--brand); }
.day.off { opacity: .45; cursor: default; }
.day small { font-size: 11px; }
.times { display: grid; grid-template-columns: repeat(auto-fill, minmax(70px, 1fr)); gap: 6px; }
.times .chip { border-radius: 8px; text-align: center; }
.when { font-size: 18px; font-weight: 700; }
.eline { display: flex; gap: 8px; font-size: 14px; }
.eline small { color: var(--muted); }
.eline.gold { color: #b8862b; }
.eline.tot { border-top: 1px solid #efe3d1; padding-top: 6px; font-size: 16px; }
.chip.big { padding: 8px 18px; font-size: 14px; flex: 1; }
.addr { display: flex; align-items: center; gap: 8px; border: 1px solid #efe3d1; background: #fbf5ea; border-radius: 12px; padding: 10px 12px; font: inherit; text-align: start; cursor: pointer; color: var(--ink); }
.addr .grow { display: grid; gap: 2px; }
.addr small { font-size: 12px; color: var(--muted); }
.homeat { background: #fbf5ea; border-radius: 10px; padding: 6px 10px; font-size: 13px; }
.cn { width: 140px; padding: 4px 10px; font-size: 13px; border-radius: 999px; }
.cert { margin-inline-start: 6px; font-size: 11px; font-weight: 600; color: #1f7a3f; border: 1px solid #a8d5b5; border-radius: 6px; padding: 0 5px; }
.stars { color: #b8862b; font-weight: 600; }
.warnb { background: #fff4cc; color: #7a5a00; border-radius: 10px; padding: 8px 10px; font-size: 13px; }
.warnb.bad { background: #fde8e6; color: #b42318; }
.chk { display: flex; gap: 8px; align-items: flex-start; font-size: 13px; }
.chk input { width: auto; margin-top: 3px; }
.notice { background: #fbf5ea; border-radius: 10px; padding: 8px 10px; font-size: 13px; }
.notice p { margin: 4px 0 0; white-space: pre-wrap; }
.foot { position: fixed; inset-inline: 0; bottom: 0; padding: 10px 16px calc(10px + env(safe-area-inset-bottom)); background: var(--paper, #fff); border-top: 1px solid var(--line); z-index: 20; }
@media (min-width: 1024px) { .foot { position: sticky; border: 0; background: none; padding: 0; } .bv { padding-bottom: 16px; } }
</style>

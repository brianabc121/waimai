<script setup lang="ts">
// Booking a service (docs/SERVICE_STORE_STYLE_DESIGN.md §4, §5;
// docs/BOOKING_DESIGN.md §7.1): one page from what was picked on the store
// page to the booking: who does it ("不指定" first: the store assigns, at the
// base price), the day and time among the free ones, the guest's name and
// what it will cost about. Once there is a time the steps done fold into a
// line each (FD15); the button always answers, and says what is missing
// (FD14). A computer shows it in two halves: what to fill in on the left,
// what is booked with its price and the button on the right (FD19). Booking
// makes the service order at once (docs/ORDER_KIND_DESIGN.md §5.6), and the
// page goes on to it. A store that comes to homes (docs/SERVICE_DESIGN.md
// §5.9) asks where: at the store or at one of the guest's addresses, inside
// the area it comes to, with the fee for coming.
import { computed, nextTick, onBeforeUnmount, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, get, newKey, post } from '../../api'
import { listAddresses, usable, type Address } from '../../addresses'
import { cameAI, cameFrom } from '../../cameFrom'
import { customer, loadCustomer, loginRoute } from '../../customer'
import { useWide } from '../../grid'
import { locale, mn, money, pick, t } from '../../i18n'
import { storePath } from '../../site'
import { tryToken } from '../../tryMode'
import type { Item, Storefront } from '../../types'
import {
  atZone, canServe, doneAt, hm, lineName, listPrice, optText, presetOptions, serviceMinutes, todayIn,
  type BookedOrder, type EstimateLine, type ProfileCard, type PublicStaff, type ServiceLineInput, type StoreBooking, type StoreCards,
} from '../../service'
import MePage from '../me/MePage.vue'
import NotePicker from '../NotePicker.vue'
import AddressSheet from '../AddressSheet.vue'
import AddSheet from './AddSheet.vue'
import SvcSheet from './SvcSheet.vue'
import WhenPick from './WhenPick.vue'
import WhoStrip from './WhoStrip.vue'
import { helper } from '../../help/helper'
import { bookError, daysAhead, usePrice, useTimes } from './bookForm'
import { cardName, cardsOf, dropPick, eachText, lengthGroup, linesText, pickOf, readEach, readLines, type PickedLine, type SvcCard } from './svcLook'
import { cardsIn, changeRule, dayName, extraOf, isTable, knowOf, lenText, longDay, minsOf, priceText, sumText, timesText, weekday } from './svcWords'

const props = defineProps<{ slug: string }>()
const route = useRoute(), router = useRouter()
const store = ref<Storefront | null>(null), book = ref<StoreBooking | null>(null), error = ref('')
const wide = useWide()
const tz = computed(() => book.value?.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone)
const today = computed(() => todayIn(tz.value))
const cur = computed(() => store.value?.branch.currency ?? 'PHP')
const m = (v: number) => money(v, cur.value)
const word = computed(() => book.value?.staff_word || t('bk.staff_word'))
const shop = computed(() => store.value ? mn(store.value.brand ?? store.value.branch) : '')

interface Line extends ServiceLineInput { key: number }
let seq = 0
const lines = ref<Line[]>([])
// classes are booked by session on the timetable, not here (review 5b80f72 F08-8)
const items = computed(() => new Map((store.value?.categories ?? []).flatMap(c => c.items)
  .filter(i => i.kind === 'service' && i.service?.book_shape !== 'class').map(i => [i.id, i])))
const itemOf = (l: Line) => items.value.get(l.item_id) as Item
const guests = computed(() => Math.max(1, ...lines.value.map(l => l.guest)))
const linesOf = (g: number) => lines.value.filter(l => l.guest === g)
// the people the page was opened for ("约 TA"), one for each guest: theirs are
// theirs, nothing is picked for the guest (docs/SERVICE_STORE_STYLE_DESIGN.md FD8)
const MOST = 8
function addLine(id: number, guest = 1, options: number[] | null = null) {
  const it = items.value.get(id)
  if (!it || lines.value.length >= MOST) return
  const same = linesOf(guest)[0], staff = same ? pickedOf(guest) : 0
  lines.value.push({ key: ++seq, guest, item_id: id, option_ids: chosenOf(it, options), staff_id: staff && serves(it, staff) ? staff : 0,
    gender: same?.gender ?? '', room_kind_id: same?.room_kind_id, card_id: same?.card_id, card_name: same?.card_name })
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
// one more guest, for the same as the last one
function addGuest() {
  const g = guests.value + 1
  for (const l of linesOf(g - 1)) addLine(l.item_id, g, l.option_ids)
  if (at.time) open.value = 'who'
}

helper.tuck = true
onUnmounted(() => { helper.tuck = false })
const at = reactive({ day: String(route.query.day || ''), time: String(route.query.t || '') })
onMounted(async () => {
  try {
    const [s, b] = await Promise.all([
      get<Storefront>(`/stores/${props.slug}?lang=${locale.value}`),
      get<StoreBooking>(`/stores/${props.slug}/booking`),
    ])
    store.value = s; book.value = b
    for (const l of readLines(String(route.query.s || ''))) if (l.guest <= 4) addLine(l.item_id, l.guest, l.option_ids)
    const who = readEach(String(route.query.staff || '')).map(Number), like = readEach(String(route.query.g || '')), room = readEach(String(route.query.room || '')).map(Number)
    for (const l of lines.value) {
      const i = l.guest - 1, id = who[i] || 0
      if (b.staff.some(p => p.id === id) && serves(itemOf(l), id)) l.staff_id = id
      if (b.settings.gender_pick && (like[i] === 'f' || like[i] === 'm')) l.gender = like[i]
      if (roomsFor(l.guest).some(k => k.id === room[i])) l.room_kind_id = room[i]
    }
    restore()
    if (route.query.more) { addGuest(); void router.replace({ query: { ...route.query, more: undefined } }) }
    await nextTick()
    loaded.value = true
  } catch (e) { error.value = (e as Error).message }
})
const loaded = ref(false)
// back at the store the first guest's choices are as they are here
onBeforeUnmount(() => {
  if (!loaded.value || done) return
  Object.assign(pickOf(props.slug), { lines: linesOf(1).map(l => ({ item_id: l.item_id, option_ids: l.option_ids })), staff: pickedOf(1), day: at.day, time: at.time, addr: atHome.value && !canVisit.value ? addressId.value ?? 0 : 0 })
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
}, { flush: 'sync' })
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
// back from signing in, the same page with everything chosen; what was
// written is kept in the tab, not in the address
const DRAFT = 'hm.book.draft'
function toLogin() {
  const each = <T extends string | number | undefined>(f: (g: number) => T) => eachText(Array.from({ length: guests.value }, (_, i) => f(i + 1))) || undefined
  const back = router.resolve({ path: route.path, query: { ...route.query, s: linesText(lines.value),
    staff: each(pickedOf), g: each(g => linesOf(g)[0]?.gender), room: each(g => linesOf(g)[0]?.room_kind_id), day: at.day || undefined, t: at.time || undefined,
    where: atHome.value ? 'home' : undefined, addr: atHome.value && addressId.value ? String(addressId.value) : undefined } }).fullPath
  try { sessionStorage.setItem(DRAFT, JSON.stringify({ slug: props.slug, name: guestName.value, note: note.value, tags: noteTags.value, minors: minors.value, cards: Array.from({ length: guests.value }, (_, i) => linesOf(i + 1)[0]?.card_name ?? '') })) } catch { /* private window */ }
  void router.push(loginRoute(back, props.slug))
}
function restore() {
  try {
    const d = JSON.parse(sessionStorage.getItem(DRAFT) || 'null')
    sessionStorage.removeItem(DRAFT)
    if (d?.slug !== props.slug) return
    guestName.value = String(d.name || guestName.value); note.value = String(d.note || ''); minors.value = !!d.minors
    noteTags.value = Array.isArray(d.tags) ? d.tags.filter((x: unknown) => typeof x === 'number') : []
    if (Array.isArray(d.cards)) d.cards.forEach((n: unknown, i: number) => { if (n) setCard(i + 1, 0, String(n)) })
  } catch { /* nothing kept */ }
}
const placeBody = () => atHome.value ? { where: 'home', address_id: addressId.value ?? undefined } : {}

// ---- the services: each guest's, the cards to add from, one's page ----
const cats = computed(() => cardsIn(store.value?.categories ?? [], atHome.value, true))
const cardOf = (it: Item): SvcCard => cats.value.flatMap(c => c.cards).find(c => c.items.some(i => i.id === it.id)) ?? cardsOf([it], lineName, i => minsOf(i))[0]
const nameOf = (l: Line) => cardName(lineName(itemOf(l)), minsOf(itemOf(l)))
const moreOf = (l: Line) => { const it = itemOf(l), len = lengthGroup(it)?.id; return it.groups.filter(g => g.id !== len).flatMap(g => g.options).filter(o => l.option_ids.includes(o.id)).map(o => lineName(o)).join(' · ') }
const lengthOf = (l: Line) => serviceMinutes(itemOf(l), l.option_ids)
const addFor = ref(0), editing = ref<Line | null>(null)
function setLine(l: Line, to: PickedLine) {
  l.item_id = to.item_id; l.option_ids = to.option_ids
  if (l.staff_id && !serves(itemOf(l), l.staff_id)) l.staff_id = 0
}
function toggle(to: PickedLine) {
  const had = linesOf(addFor.value).filter(l => cardOf(itemOf(l)).items.some(i => i.id === to.item_id))
  if (had.length) had.forEach(dropLine)
  else addLine(to.item_id, addFor.value, to.option_ids)
}
function swap(from: number, to: PickedLine) { const l = linesOf(addFor.value).find(x => x.item_id === from); if (l) setLine(l, to) }

// ---- who ----
const serves = (it: Item, id: number) => (it?.service?.staff_need ?? 1) > 0 && canServe(it, id)
const needsOne = (l: Line) => (itemOf(l)?.service?.staff_need ?? 1) > 0
// the people who do a guest's services, as the store lists them (at a home,
// those who go to homes): first who does all of them, then who does some,
// the store finding someone for the others
const peopleFor = (g: number) => {
  const l = linesOf(g).filter(needsOne), all = (p: PublicStaff) => l.every(x => serves(itemOf(x), p.id))
  const some = (book.value?.staff ?? []).filter(p => (!atHome.value || p.home_ok) && l.some(x => serves(itemOf(x), p.id)))
  return [...some.filter(all), ...some.filter(p => !all(p))]
}
const somebody = computed(() => lines.value.some(needsOne) && peopleAll.value.length > 0)
const peopleAll = computed(() => Array.from({ length: guests.value }, (_, i) => peopleFor(i + 1)).flat())
// what a guest's services list at with this person (the level's price) or anyone (the base price)
const priceWith = (g: number, p: PublicStaff | null) => linesOf(g).reduce((n, l) => n + (p && serves(itemOf(l), p.id) ? listPrice(itemOf(l), p.level_id ?? -1) : itemOf(l).price) + extraOf(itemOf(l), l.option_ids), 0)
const samePrice = (g: number) => peopleFor(g).every(p => priceWith(g, p) === priceWith(g, null))
function pickedOf(g: number) { return linesOf(g).find(l => l.staff_id)?.staff_id ?? 0 }
const personOf = (g: number) => book.value?.staff.find(p => p.id === pickedOf(g)) ?? null
const notBy = (g: number) => { const p = personOf(g); return p ? linesOf(g).find(l => needsOne(l) && !serves(itemOf(l), p.id)) : undefined }
function setPerson(g: number, id: number) {
  for (const l of linesOf(g)) l.staff_id = id && serves(itemOf(l), id) ? id : 0
  asked.value = true
}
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
const petOf = (g: number) => linesOf(g)[0]
function setCard(g: number, id: number, name = '') {
  for (const l of linesOf(g)) { l.card_id = id || undefined; l.card_name = id ? undefined : (name.trim() || undefined) }
}

// ---- when, and what it will cost once a time is chosen ----
// day and t come back with the guest from signing in (go)
const body = () => lines.value.map(({ key: _k, ...l }) => l)
const times = useTimes(() => props.slug, () => loaded.value && ready.value && book.value
  ? { lines: body().map(({ card_id: _c, card_name: _n, ...l }) => l), where: where.value, tz: tz.value, days: daysAhead(book.value.settings.ahead_days) } : null, at)
const { days, people: nexts, loading, gone, first, settled } = times
const start = computed(() => at.day && at.time ? atZone(at.day, at.time, tz.value) : '')
const pricing = usePrice(() => props.slug, () => settled.value && start.value && !(atHome.value && !addressId.value)
  ? { start: start.value, lines: body(), ...placeBody(), try: tryToken(props.slug) || undefined } : null, () => atHome.value)
const estimate = pricing.estimate
watch([times.error, pricing.error], ([a, b]) => { error.value = a || b })

// ---- the steps (FD15): what is done folds into a line, 改 opens it again ----
const asked = ref(!!route.query.staff), open = ref<'' | 'who' | 'when'>('')
const folded = computed(() => !!at.time)
watch(() => at.time, x => { if (!x) open.value = '' })
// someone else picked, and the time is still free with them: done again
let folding = false
function choose(g: number, id: number) {
  const same = pickedOf(g) === id
  setPerson(g, id)
  if (open.value !== 'who' || guests.value > 1) return
  if (same) open.value = ''
  else folding = true
}
watch(settled, ok => { if (!ok || !folding) return; folding = false; if (at.time) open.value = '' })
function pickTime(x: string) {
  const was = folded.value
  at.time = x; open.value = ''
  if (!was) void nextTick(() => window.scrollTo({ top: 0, behavior: 'smooth' }))
}
function pickDay(d: string) { if (d !== at.day) { at.day = d; at.time = '' } }
const showWho = computed(() => lines.value.length > 0 && somebody.value && (!folded.value || open.value === 'who'))
const showWhen = computed(() => lines.value.length > 0 && (!folded.value || open.value === 'when'))
const steps = computed(() => {
  const l = [{ k: 'bk.services', done: lines.value.length > 0 }, ...(somebody.value || !lines.value.length ? [{ k: '', done: folded.value || (asked.value && lines.value.length > 0) }] : []),
    { k: 'bk.when', done: folded.value }, { k: 'bk.p.confirm', done: false }]
  return l.map((s, i) => ({ ...s, now: l.findIndex(x => !x.done) === i }))
})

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
const notePh = computed(() => { const b = store.value?.branch.business_type ?? ''; return b === 'hair' || b === 'nails' ? t('bk.c.note_ph') : b === 'massage' ? t('bk.p.note_ph') : '' })
// one key per try: a booking whose answer was lost and is sent again is the
// same booking; told that it may have gone through, the next try is a new
// one (review 5b80f72 F08-17)
let key = newKey(), done = false
const maybeBooked = ref(false)
const notice = computed(() => estimate.value?.notice || book.value?.settings.notice || '')
const know = computed(() => knowOf(book.value, atHome.value, cur.value))

// what is still missing, the first on the page first; told when the button is pressed (FD14)
type Need = '' | 'items' | 'address' | 'time' | 'name'
const need = computed<Need>(() => atHome.value && !addressId.value && lines.value.length ? 'address' : !lines.value.length ? 'items' : !at.time ? 'time' : !guestName.value.trim() ? 'name' : '')
const needText = computed(() => !need.value ? '' : t('bk.p.need', { what: t({ items: 'bk.p.need_item', address: 'bk.p.need_address', time: 'bk.p.need_time', name: 'bk.c.name' }[need.value]) }))
const nudge = ref<Need>('')
watch(need, x => { if (x !== nudge.value) nudge.value = '' })
const root = ref<HTMLElement | null>(null)
const show = (part: string) => void nextTick(() => {
  const el = root.value?.querySelector<HTMLElement>(`[data-part="${part}"]`)
  el?.scrollIntoView({ block: 'center', behavior: 'smooth' })
  el?.querySelector<HTMLElement>('input')?.focus({ preventScroll: true })
})
watch(error, x => { if (x) show('error') })

const who = (g: number) => personOf(g)?.name ?? t('bk.anyone')
const whoAll = computed(() => { const l = Array.from({ length: guests.value }, (_, i) => who(i + 1)); return (new Set(l).size === 1 ? l.slice(0, 1) : l).join(pick('、', ', ')) })
// (a table is free in itself: its time is the line under it)
const byTime = (x: EstimateLine) => { const it = items.value.get(x.item_id); return !!it && isTable(it) }
const byText = (x: EstimateLine) => [byTime(x) ? '' : (x.staff_name || t('bk.store_pick')) + (x.chosen ? ` (${t('bk.chosen')})` : ''), (estimate.value?.lines.length ?? 0) > 1 ? hm(x.starts_at, tz.value) : '', x.room].filter(Boolean).join(' · ')
const mins = computed(() => Math.max(0, ...Array.from({ length: guests.value }, (_, i) => linesOf(i + 1).reduce((n, l) => n + lengthOf(l), 0))))
const listSum = computed(() => Array.from({ length: guests.value }, (_, i) => priceWith(i + 1, personOf(i + 1))).reduce((a, b) => a + b, 0))
const foot = computed(() => at.time ? [`${weekday(at.day)} ${at.time}`, somebody.value ? whoAll.value : ''].filter(Boolean).join(' · ') : lines.value.length ? `${lenText(mins.value)} · ${sumText(listSum.value, lines.value.map(itemOf), cur.value)}` : t('bk.c.title'))
const payWord = computed(() => t(atHome.value ? 'bk.s.pay_after' : 'bk.c.pay_at_store'))

async function go() {
  if (busy.value || !loaded.value) return
  nudge.value = need.value
  if (need.value) { show(need.value); return }
  busy.value = true; error.value = ''; maybeBooked.value = false
  // pressed before the price came: it is waited for
  if (!estimate.value) { await pricing.wait(); if (!estimate.value) await pricing.price() }
  if (!estimate.value) { error.value ||= pricing.error.value; busy.value = false; return }
  if (blocked.value) { show('warning'); busy.value = false; return }
  if (!(await loadCustomer(true)) || !customer.verified) { busy.value = false; toLogin(); return }
  try {
    const r = await post<BookedOrder>(`/stores/${props.slug}/service-orders`, {
      start: start.value, lines: body(), ...placeBody(), note: note.value.trim(), minors: minorsOn.value && minors.value, note_tag_ids: noteTags.value, customer_name: guestName.value.trim(), lang: locale.value, expected_total: estimate.value.totals.total,
      try: tryToken(props.slug) || undefined, came_from: cameFrom() || undefined, came_ai: cameAI() || undefined,
    }, { 'Idempotency-Key': key })
    try { localStorage.setItem(NAME_KEY, guestName.value.trim()) } catch { /* private window */ }
    done = true; dropPick(props.slug)
    void router.replace(`/o/${r.access_token}`)
  } catch (e) {
    if (e instanceof ApiError && e.code === 'SLOT_TAKEN') { at.time = ''; await times.load(true); error.value = t('bk.taken') }
    else if (e instanceof ApiError && e.code === 'QUOTE_CHANGED') { await pricing.price(); error.value = t('bk.c.price_changed') }
    else if (e instanceof ApiError && e.code === 'TOO_MANY_BOOKINGS') error.value = t('bk.c.too_many')
    else if (e instanceof ApiError && e.code === 'CARD_EXPIRED') error.value = t('bk.pf.expired_block')
    else if (e instanceof ApiError && e.code === 'IDEMPOTENCY_CONFLICT') { maybeBooked.value = true; key = newKey(); show('error') }
    else error.value = bookError(e, atHome.value)
  }
  busy.value = false
}
// (a store that sells services only has none to buy there)
const sellsGoods = computed(() => (store.value?.categories ?? []).some(c => c.items.some(i => i.kind !== 'service')))
const addressOf = computed(() => store.value?.branch.address ?? '')
const logo = computed(() => store.value?.branch.logo_url || '')
</script>

<template>
  <MePage :title="wide || !shop ? t(folded ? 'bk.c.confirm' : 'bk.c.title') : `${t('bk.c.title')} · ${shop}`" :back="storePath(slug)" open active="home" solo :back-text="t('bk.c.back')">
    <div ref="root" class="bv" data-testid="book-page">
      <ol v-if="!wide" class="steps" data-testid="book-steps">
        <li v-for="(s, i) in steps" :key="i" :class="{ done: s.done, now: s.now }" :aria-current="s.now ? 'step' : undefined"><i aria-hidden="true">{{ s.done ? '✓' : i + 1 }}</i><span data-fit>{{ s.k ? t(s.k) : word }}</span></li>
      </ol>
      <div class="main">
        <div data-part="error">
          <div v-if="error" class="banner bad" role="alert" data-testid="book-error">{{ error }}</div>
          <div v-if="maybeBooked" class="banner warn" data-testid="book-maybe">{{ t('bk.c.maybe_booked') }}
            <router-link to="/orders">{{ t('bk.c.see_orders') }} ›</router-link></div>
        </div>

        <!-- where: at the store or at home (§5.9) -->
        <section v-if="canHome" class="card" :class="{ nudge: nudge === 'address' }" data-testid="book-where" data-part="address">
          <h3>{{ t('hv.where') }}</h3>
          <div v-if="canVisit" class="row opts">
            <button class="chip big" :class="{ on: !atHome }" data-testid="book-where-visit" @click="where = 'visit'">{{ t('hv.at_store') }}</button>
            <button class="chip big" :class="{ on: atHome }" data-testid="book-where-home" @click="where = 'home'">{{ t('hv.at_home') }}</button>
          </div>
          <template v-if="atHome">
            <button v-if="!loggedIn" class="btn block" data-testid="book-address-login" @click="toLogin">{{ t('hv.login_address') }}</button>
            <button v-else-if="address" class="addr" data-testid="book-address" @click="showSheet = true">
              <span class="grow"><b>{{ address.place_name }}</b><small>{{ address.unit }}<template v-if="address.place_address"> · {{ address.place_address }}</template></small>
                <small>{{ address.contact_name }} {{ address.phone }}</small></span><span class="ed">{{ t('bk.p.edit') }}</span></button>
            <button v-else class="btn block" data-testid="book-address-pick" @click="showSheet = true">{{ t('hv.pick_address') }}</button>
            <p v-if="nudge === 'address'" class="ask" role="alert">{{ needText }}</p>
            <p class="muted small">{{ t('hv.trip_note', { n: book?.settings.home_trip ?? 30 }) }}</p>
          </template>
        </section>

        <!-- what is booked: the services; who and when once they are done -->
        <section class="card what" :class="{ nudge: nudge === 'items' }" data-part="items">
          <h3 v-if="wide">{{ t('bk.p.what') }}</h3>
          <template v-for="g in guests" :key="g">
            <div v-if="guests > 1" class="guest">{{ t('bk.guest_n', { n: g }) }}</div>
            <div v-for="l in linesOf(g)" :key="l.key" class="done" data-testid="book-line">
              <span v-if="folded" class="k">{{ t('bk.services') }}</span>
              <span class="grow"><b>{{ nameOf(l) }}</b> <span class="muted">{{ lenText(lengthOf(l)) }}<template v-if="moreOf(l)"> · {{ moreOf(l) }}</template><template v-if="!folded"> · {{ priceText(itemOf(l), cur, l.option_ids) }}</template></span></span>
              <button type="button" class="ed" data-testid="book-line-edit" :aria-label="`${t('bk.p.edit')} ${nameOf(l)}`" @click="editing = l">{{ t('bk.p.edit') }}</button></div>
            <div v-if="cardFor && linesOf(g).length" class="row opts" data-testid="book-card-for"><span class="muted small">{{ t('bk.pf.for_' + cardFor) }}</span>
              <button v-for="c in myCards" :key="c.id" class="chip" :class="{ on: petOf(g)?.card_id === c.id }" data-testid="book-card" @click="setCard(g, c.id)">{{ c.name }}<template v-if="c.expired"> ⚠</template></button>
              <input class="cn" :value="petOf(g)?.card_id ? '' : petOf(g)?.card_name ?? ''" :placeholder="t('bk.pf.new_' + cardFor)" maxlength="30" data-testid="book-card-name"
                @change="setCard(g, 0, ($event.target as HTMLInputElement).value)" /></div>
            <button v-if="guests > 1 && lines.length < MOST" type="button" class="adds" data-testid="book-add" @click="addFor = g">{{ t('bk.add_service') }}</button>
          </template>
          <template v-if="folded">
            <div v-if="somebody" class="done" data-testid="book-who-done"><span class="k">{{ word }}</span>
              <span class="grow who1"><template v-if="guests === 1 && personOf(1)"><img v-if="personOf(1)!.photo" v-small="28" :src="personOf(1)!.photo" alt="" /><span v-else class="ph" aria-hidden="true">{{ personOf(1)!.name.slice(0, 1) }}</span></template><b>{{ whoAll }}</b></span>
              <button type="button" class="ed" data-testid="book-who-edit" :aria-expanded="open === 'who'" @click="open = open === 'who' ? '' : 'who'">{{ t(open === 'who' ? 'bk.p.fold' : 'bk.p.edit') }}</button></div>
            <div class="done" data-testid="book-when-done"><span class="k">{{ t('bk.when') }}</span>
              <span class="grow"><b>{{ longDay(at.day) }} {{ estimate ? `${hm(estimate.start, tz)}–${hm(estimate.end, tz)}` : at.time }}</b></span>
              <button type="button" class="ed" data-testid="book-when-edit" :aria-expanded="open === 'when'" @click="open = open === 'when' ? '' : 'when'">{{ t(open === 'when' ? 'bk.p.fold' : 'bk.p.edit') }}</button></div>
          </template>
          <p v-if="loaded && !lines.length" :class="nudge === 'items' ? 'ask' : 'muted small'">{{ t('bk.c.none_picked') }}</p>
          <div v-if="loaded" class="row">
            <button v-if="guests === 1 && lines.length < MOST" type="button" class="adds" data-testid="book-add" @click="addFor = 1">{{ t('bk.add_service') }}</button>
            <button v-if="lines.length && guests < 4 && lines.length < MOST && !lines.every(l => itemOf(l) && isTable(itemOf(l)))" type="button" class="adds" data-testid="book-add-guest" @click="addGuest">{{ t('bk.add_guest') }}</button>
          </div>
        </section>

        <section v-if="showWho" class="card" data-testid="book-who">
          <h3>{{ t('bk.c.who', { word }) }}<small v-if="!chosenFee && guests === 1 && samePrice(1)">{{ t('bk.p.same') }}</small></h3>
          <template v-for="g in guests" :key="g">
            <div v-if="guests > 1" class="guest">{{ t('bk.guest_n', { n: g }) }}</div>
            <WhoStrip :people="peopleFor(g)" :on="pickedOf(g)" :next="id => nexts.get(g + '.' + id)" :today="today" :currency="cur" :price="samePrice(g) ? undefined : p => priceWith(g, p)" @pick="choose(g, $event)" />
            <p v-if="notBy(g)" class="muted small">{{ t('bk.s.not_by', { item: lineName(itemOf(notBy(g)!)), name: who(g) }) }}</p>
            <div v-if="genderOn && !pickedOf(g)" class="row opts"><span class="muted small">{{ t('bk.c.gender') }}</span>
              <button v-for="x in ['', 'f', 'm'] as const" :key="x" class="chip" :class="{ on: (linesOf(g)[0]?.gender ?? '') === x }" @click="setGender(g, x)">{{ t('bk.gender.' + (x || 'any')) }}</button></div>
            <div v-if="roomsFor(g).length > 1" class="row opts"><span class="muted small">{{ t('bk.c.room') }}</span>
              <button class="chip" :class="{ on: !linesOf(g)[0]?.room_kind_id }" @click="setRoom(g, 0)">{{ t('bk.gender.any') }}</button>
              <button v-for="k in roomsFor(g)" :key="k.id" class="chip" :class="{ on: linesOf(g)[0]?.room_kind_id === k.id }" @click="setRoom(g, k.id)">{{ pick(k.name, k.name_en) }}<template v-if="k.fee"> +{{ m(k.fee) }}</template></button></div>
          </template>
          <p v-if="chosenFee" class="muted small">{{ t('bk.c.chosen_fee', { fee: m(chosenFee) }) }}</p>
        </section>

        <section v-if="showWhen" class="card" :class="{ nudge: nudge === 'time' }" data-testid="book-when" data-part="time">
          <h3>{{ t('bk.c.pick_time') }}<small v-if="first">{{ t('bk.p.soonest', { when: `${dayName(first.day, today)} ${first.time}` }) }}</small></h3>
          <p v-if="gone || nudge === 'time'" class="ask" role="alert" data-testid="book-gone">{{ gone ? t('bk.p.gone', { time: gone }) : needText }}</p>
          <WhenPick :days="days" :day="at.day" :time="at.time" :today="today" :loading="loading || !settled" :first="first" @day="pickDay" @time="pickTime" />
        </section>

        <!-- the guest: asked once there is a time -->
        <section v-if="folded" class="card fill" data-testid="book-fill">
          <h3>{{ t('bk.p.fill') }}</h3>
          <label class="field" :class="{ bad: nudge === 'name' }" data-part="name"><span>{{ t('bk.c.name') }}</span><input v-model="guestName" maxlength="80" autocomplete="name" :placeholder="t('bk.c.name_ph')" :aria-invalid="nudge === 'name'" data-testid="book-name" />
            <small v-if="nudge === 'name'" class="ask" role="alert" data-testid="book-name-need">{{ t('bk.p.name_need') }}</small></label>
          <label class="field"><span>{{ t('bk.c.note') }} <i>{{ t('bk.p.optional') }}</i></span><input v-model="note" maxlength="200" :placeholder="notePh" data-testid="book-note" /></label>
          <NotePicker v-if="orderNotes.length" class="all" :groups="orderNotes" :model-value="noteTags" data-testid="book-order-notes" @update:model-value="noteTags = $event" />
          <div v-if="warnings.length" class="all" data-part="warning"><div v-for="w in warnings" :key="w.code" class="warnb" :class="{ bad: w.block }" data-testid="book-warning">{{ t(w.block ? 'bk.pf.expired_block' : 'bk.pf.expired_tell', { names: (w.names ?? []).join('、') }) }}</div></div>
          <label v-if="minorsOn" class="chk all" data-testid="book-minors"><input v-model="minors" type="checkbox" /> {{ t('bk.c.minors') }}</label>
        </section>

        <section v-if="wide && know.length" class="card know"><h3>{{ t(atHome ? 'bk.s.know_home' : 'bk.s.know') }}</h3>
          <dl><template v-for="x in know" :key="x.k"><dt>{{ t(x.k) }}</dt><dd>{{ x.v }}</dd></template></dl></section>
      </div>

      <!-- what it comes to: under the form on a phone, beside it with the button on a computer -->
      <aside v-if="wide || folded" class="card see" data-testid="book-estimate">
        <template v-if="wide">
          <div class="shop"><img v-if="logo" v-small="44" :src="logo" alt="" /><span class="grow"><b>{{ shop }}</b><small v-if="addressOf && !atHome">{{ addressOf }}</small></span></div>
          <div v-if="folded" class="at">{{ longDay(at.day) }}<br />{{ estimate ? `${hm(estimate.start, tz)}–${hm(estimate.end, tz)}` : at.time }}</div>
        </template>
        <h3 v-else>{{ t('bk.estimate') }}</h3>
        <template v-if="estimate">
          <div v-if="estimate.home" class="homeat" data-testid="book-home-at"><b>{{ t('hv.at_home') }}</b> {{ estimate.home.line }}<template v-if="estimate.home.unit"> · {{ estimate.home.unit }}</template></div>
          <div v-for="(x, i) in estimate.lines" :key="i" class="eline">
            <span class="grow">{{ lineName(x) }}{{ timesText(x) }}<small v-if="optText(x)">{{ optText(x) }}</small>
              <small v-if="x.kind === 'service'" class="by">{{ byText(x) }}</small></span>
            <span v-if="x.line_total || !byTime(x)">{{ m(x.line_total) }}</span></div>
          <div v-if="estimate.home" class="eline" data-testid="book-home-fee"><span class="grow">{{ t('hv.fee') }}</span><span>{{ m(estimate.totals.delivery_fee) }}</span></div>
          <div v-for="d in estimate.dish_discounts" :key="d.promotion_id" class="eline gold"><span class="grow">{{ pick(d.name, d.name_en) }}</span><span>−{{ m(d.amount) }}</span></div>
          <div v-if="estimate.totals.discount" class="eline gold"><span class="grow">{{ estimate.totals.promotion_name ? pick(estimate.totals.promotion_name, estimate.totals.promotion_name_en) : t('bk.c.offer') }}</span><span>−{{ m(estimate.totals.discount) }}</span></div>
          <div class="eline tot"><span class="grow">{{ payWord }}</span><b data-testid="book-total">{{ m(estimate.totals.total) }}</b></div>
          <p v-if="estimate.home" class="muted small" data-testid="book-trip">{{ t('hv.trip_note', { n: estimate.trip ?? 30 }) }}</p>
          <p v-if="estimate.status === 'pending'" class="ox-tip small" data-testid="book-pending">{{ t('bk.c.pending') }}</p>
        </template>
        <template v-else>
          <div v-for="l in lines" :key="l.key" class="eline"><span class="grow">{{ nameOf(l) }}<small>{{ lenText(lengthOf(l)) }}</small></span><span>{{ priceText(itemOf(l), cur, l.option_ids) }}</span></div>
          <p v-if="folded && !error && !need" class="muted small">{{ t('loading') }}</p>
        </template>
        <template v-if="wide">
          <p v-if="needText" class="small" :class="nudge ? 'ask' : 'muted'" data-testid="book-need">{{ needText }}</p>
          <button type="button" class="btn primary block big" :aria-busy="busy" :disabled="busy" data-testid="book-confirm" @click="go">{{ t(customer.verified ? 'bk.c.book' : 'bk.c.login_book') }}</button>
          <p class="muted small">{{ t(atHome ? 'hv.pay_after' : 'bk.c.pay_there') }}</p>
        </template>
        <template v-else>
          <p class="muted small">{{ t(atHome ? 'hv.pay_after' : 'bk.c.pay_there') }}<br />{{ changeRule(estimate?.change.minutes ?? book?.settings.change_min ?? 120) }}</p>
          <p v-if="notice" class="notice">{{ notice }}</p>
        </template>
        <p v-if="estimate && !estimate.home && sellsGoods" class="muted small">{{ t('bk.c.goods_there') }}</p>
      </aside>
    </div>

    <div v-if="!wide" class="foot" data-testid="book-foot">
      <span class="grow"><b>{{ foot }}</b>
        <small v-if="needText" :class="{ ask: nudge }" data-testid="book-need">{{ needText }}</small>
        <small v-else-if="estimate">{{ t(atHome ? 'bk.s.est_home' : 'bk.s.est', { amt: m(estimate.totals.total) }) }}</small></span>
      <button type="button" class="btn primary" :aria-busy="busy" :disabled="busy" data-testid="book-confirm" @click="go">{{ t(customer.verified || needText ? 'bk.c.book' : 'bk.c.login_book') }}</button>
    </div>

    <AddSheet v-if="addFor" :cats="cats" :picked="linesOf(addFor)" :currency="cur" :book="book" :word="word" @close="addFor = 0" @toggle="toggle" @swap="swap" />
    <SvcSheet v-if="editing" :card="cardOf(itemOf(editing))" :start="editing" :line="editing" :currency="cur" :book="book" :word="word" can-book plain
      @close="editing = null" @pick="setLine(editing!, $event); editing = null" @drop="dropLine(editing!); editing = null" />
    <AddressSheet v-if="showSheet" :slug="slug" :currency="cur" :selected="addressId" :shop="shopPin" :country="store?.branch.country_code"
      :fields="store?.branch.contact_fields" :start-new="!addresses.length" @select="chooseAddress" @changed="bookChanged" @close="showSheet = false" />
  </MePage>
</template>

<style scoped>
.bv { display: grid; grid-template-columns: minmax(0, 1fr); gap: 10px; padding-bottom: 76px; min-width: 0; }
.main { display: grid; grid-template-columns: minmax(0, 1fr); gap: 10px; min-width: 0; align-content: start; } .main > [data-part="error"]:empty { display: none; }
.card { display: grid; gap: 9px; min-width: 0; }
.card h3 { margin: 0; font-size: 16px; } h3 small { margin-inline-start: 9px; font-size: 12.5px; font-weight: 400; color: var(--muted); }
.card.nudge { box-shadow: 0 0 0 2px var(--red); }
.grow { flex: 1; min-width: 0; } .row { display: flex; align-items: center; gap: 4px 16px; flex-wrap: wrap; } .opts { gap: 6px; }
p { margin: 0; } .ask { color: var(--red); font-size: 13px; font-weight: 600; }
/* the four steps: where the guest has got to, nothing to press */
.steps { display: flex; align-items: center; margin: -12px -12px 2px; padding: 9px 12px; background: var(--paper); border-bottom: 1px solid #efe3d1; list-style: none; font-size: 13px; color: var(--muted); }
.steps li { display: flex; align-items: center; gap: 4px; min-width: 0; } .steps li + li { flex: 1 1 auto; } .steps span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.steps li + li::before { content: ''; flex: 1 0 5px; height: 2px; margin: 0 2px; border-radius: 1px; background: #e3d3bb; }
.steps i { flex: none; width: 19px; height: 19px; border-radius: 50%; border: 1px solid #cdb9a0; display: grid; place-items: center; font-style: normal; font-size: 11px; line-height: 1; }
.steps .done { color: #1f7a3f; } .steps .done i { background: #1f7a3f; border-color: #1f7a3f; color: #fff; } .steps .done::before { background: #1f7a3f !important; }
.steps .now { color: var(--red); font-weight: 700; } .steps .now i { background: var(--red); border-color: var(--red); color: #fff; } .steps .done + .now::before { background: #1f7a3f; }
.guest { font-size: 13px; font-weight: 700; color: var(--brand); margin-top: 2px; }
.done { display: flex; align-items: center; gap: 10px; min-height: 32px; } .steps .done { min-height: 0; }
.what .done + .done { border-top: 1px dashed #e9dac4; padding-top: 9px; }
.done b { font-size: 14.5px; overflow-wrap: anywhere; } .done .muted { font-size: 13px; } .k { flex: none; min-width: 42px; font-size: 13px; color: var(--muted); }
.who1 { display: flex; align-items: center; gap: 8px; } .who1 img, .who1 .ph { width: 28px; height: 28px; border-radius: 50%; object-fit: cover; flex: none; }
.ph { background: #f4e7d3; display: grid; place-items: center; font-weight: 700; font-size: 13px; color: var(--brand); }
.ed, .adds { border: 0; background: none; padding: 4px 0; font: inherit; font-size: 13.5px; font-weight: 600; color: var(--red); cursor: pointer; white-space: nowrap; } .adds { justify-self: start; white-space: normal; text-align: start; }
.chip { border: 1px solid #e3d3bb; background: #fff; border-radius: 999px; padding: 4px 13px; font: inherit; font-size: 13px; cursor: pointer; color: var(--ink); }
.chip.on { border-color: var(--brand); color: var(--brand); background: #fff4f2; font-weight: 600; }
.chip.big { padding: 8px 18px; font-size: 14px; flex: 1; }
.addr { display: flex; align-items: center; gap: 8px; border: 1px solid #efe3d1; background: #fbf5ea; border-radius: 12px; padding: 10px 12px; font: inherit; text-align: start; cursor: pointer; color: var(--ink); }
.addr .grow { display: grid; gap: 2px; } .addr small { font-size: 12px; color: var(--muted); }
.cn { width: 140px; padding: 4px 10px; font-size: 13px; border-radius: 999px; }
.field { display: grid; gap: 5px; margin: 0; } .field i { font-style: normal; font-weight: 400; color: var(--muted); font-size: 12.5px; }
.field.bad input { border-color: var(--red); box-shadow: 0 0 0 3px rgba(178, 34, 34, .13); }
.warnb { background: #fff4cc; color: #7a5a00; border-radius: 10px; padding: 8px 10px; font-size: 13px; } .warnb.bad { background: #fde8e6; color: #b42318; }
.chk { display: flex; gap: 8px; align-items: flex-start; font-size: 13px; } .chk input { width: auto; margin-top: 3px; }
.eline { display: flex; gap: 10px; font-size: 14px; } .eline > :last-child { white-space: nowrap; } .eline small { color: var(--muted); font-size: 12.5px; } .eline small { margin-inline-start: 5px; } .eline .by { display: block; margin: 0; }
.eline.gold { color: #8a5a10; }
.eline.tot { align-items: baseline; border-top: 1px solid #e9dac4; padding-top: 9px; font-weight: 600; } .eline.tot b { font-size: 20px; color: var(--red); }
.homeat { background: #fbf5ea; border-radius: 10px; padding: 6px 10px; font-size: 13px; }
.small { line-height: 1.6; } .notice { background: #fbf5ea; border-radius: 10px; padding: 8px 10px; font-size: 13px; line-height: 1.6; white-space: pre-wrap; overflow-wrap: anywhere; }
.foot { position: fixed; inset-inline: 0; bottom: 0; z-index: 20; display: flex; align-items: center; gap: 12px; padding: 9px 16px calc(9px + env(safe-area-inset-bottom)); background: var(--paper, #fff); border-top: 1px solid #efe3d1; box-shadow: 0 -4px 14px rgba(59, 31, 20, .06); }
.foot .grow { display: grid; } .foot b { font-size: 14.5px; overflow-wrap: anywhere; } .foot small { font-size: 12.5px; color: var(--muted); } .foot small.ask { color: var(--red); }
.foot .btn { padding: 10px 24px; border-radius: 12px; font-size: 15px; font-weight: 700; flex: none; max-width: 55%; }
@media (min-width: 768px) { .steps { margin: 0; border: 1px solid #efe3d1; border-radius: 12px; } .foot { padding-inline: max(20px, calc(50vw - 360px)); } }
@media (min-width: 1024px) {
  .bv { grid-template-columns: minmax(0, 1fr) 340px; gap: 16px 20px; align-items: start; padding-bottom: 24px; }
  .main { gap: 14px; }
  .see { position: sticky; top: 16px; } .see .btn { border-radius: 12px; }
  .shop { display: flex; align-items: center; gap: 10px; border-bottom: 1px solid #e9dac4; padding-bottom: 11px; } .shop img { width: 44px; height: 44px; border-radius: 10px; object-fit: cover; }
  .shop small { display: block; font-size: 12.5px; color: var(--muted); overflow-wrap: anywhere; }
  .at { font-size: 18px; font-weight: 700; line-height: 1.5; }
  .fill { grid-template-columns: repeat(2, minmax(0, 1fr)); align-items: start; } .fill h3, .fill .all { grid-column: 1 / -1; }
  dl { display: grid; grid-template-columns: auto minmax(0, 1fr); gap: 7px 16px; margin: 0; font-size: 13.5px; line-height: 1.6; } dt { color: var(--muted); } dd { margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; }
}
</style>

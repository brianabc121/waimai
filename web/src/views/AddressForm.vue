<script setup lang="ts">
// Adding or changing a delivery address (docs/ADDRESS_PICK_DESIGN.md
// sections 4, 7–9, 12). A new address starts on the map (Q1): the place
// first, then the form: a small map of the place, then the address, unit,
// who and which number (with the people of the customer's own addresses
// offered as they type), the label, "for the rider" folded away, and a box
// that reads a pasted message. On a phone the map opens over the form; on a
// wide screen it fills the right and the form or the place list the left.
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { ApiError } from '../api'
import { CONTACT_FIELDS, deleteAddress, deletePhoto, listAddresses, photoUrl, saveAddress, savePhoto, termsText, titled, type Address, type AddressInput, type DeliveryTerms } from '../addresses'
import { cart } from '../cart'
import { contactsOf, peopleFor, phonesFor, saysTitle, type Person, type Phone } from '../contacts'
import { customer } from '../customer'
import { dialOf, prettyPhone } from '../dial'
import { splitE164 } from '../phone'
import type { PhoneResult } from '../phone'
import { isPhoneCheck, phoneApiText } from '../phoneMsg'
import { extend, t } from '../i18n'
import { mallSpot } from '../mall'
import { mapsKey, metresBetween } from '../maps'
import { changedFields, nothing, noteWith, PASTE_MAX, pointOf, retype, unsure, type PasteForce, type PasteKind, type PasteResult } from '../paste'
import { pasteSaved, readPaste, reportPaste, unicode, type Changed } from '../pasteAsk'
import { hintPlace } from '../addressSuggest'
import type { Place } from '../maps'
import type { AddressHint } from '../types'
import { shrink } from '../photo'
import { far } from '../placeList'
import { northOf, type LatLng } from '../geo'
import PhoneInput from './PhoneInput.vue'
import PlacePicker from './PlacePicker.vue'
import PasteSheet from './PasteSheet.vue'
import type { Picked } from '../picked'

const props = defineProps<{
  address?: Address | null; slug?: string; currency?: string
  shop?: { lat: number; lng: number; name: string; country?: string } | null
  // The store this is opened from: its country (ISO code) sets the telephone
  // code a new number starts with, and fields are the contact names it asks for.
  country?: string; fields?: string[]
  // the customer's saved addresses, when the page has them already: the people and numbers offered come from them
  book?: Address[] | null
}>()
const emit = defineEmits<{ saved: [a: Address]; deleted: [id: number]; close: [] }>()

const a = props.address
// A saved number keeps the country code it was saved with (numbers are kept
// whole, +639171234567). A new address starts on the store's country, with
// the login number when that is a number of this country.
const storeDial = dialOf(props.country)
const login = customer.phone ?? ''
const prefilled = !a && !!login && splitE164(login)?.dial === storeDial
const asked = computed(() => CONTACT_FIELDS.filter(x => props.fields?.includes(x)))
const f = reactive<AddressInput>({
  // a saved number that is not whole stays in the box as it was saved, to be
  // checked when left, rather than an empty box (review 5b80f72 F12-10)
  contact_name: a?.contact_name ?? '', title: a?.title ?? 'mr', phone: a ? (a.phone ?? '') : prefilled ? login : '',
  place_name: a?.place_name ?? '', place_address: a?.place_address ?? '', place_id: a?.place_id ?? '', lat: a?.lat ?? null, lng: a?.lng ?? null,
  unit: a?.unit ?? '', note: a?.note ?? '', wechat: a?.wechat ?? '', telegram: a?.telegram ?? '', line: a?.line ?? '', whatsapp: a?.whatsapp ?? '',
  label: a?.label ?? '', is_default: a?.is_default ?? false,
})
const terms = ref<DeliveryTerms | null>(a?.delivery ?? null)
// What was typed by hand on this device before there were accounts is a start for the first address.
if (!a) {
  f.contact_name = cart.name; f.unit = cart.addressUnit; f.note = cart.addressNote
}
// A new address starts from the spot looked up on the store page, if any,
// else from where the marketplace found the customer.
const start = computed(() => f.lat != null && f.lng != null ? { lat: f.lat, lng: f.lng }
  : !a && cart.lat != null && cart.lng != null ? { lat: cart.lat, lng: cart.lng } : !a ? mallSpot() : null)

// ---- the map ----
// null until it is known whether there is a map to pick on
const hasMap = ref<boolean | null>(null), key = ref('')
// picking: choosing the place (over the form on a phone, in the left column on a wide screen)
const picking = ref(false)
// opened: the map was opened once, and is kept (on a wide screen it always is)
const opened = ref(false)
const wideNow = ref(false)
let wideQuery: MediaQueryList | null = null
const onWide = () => { wideNow.value = !!wideQuery?.matches }
const picker = ref<InstanceType<typeof PlacePicker>>()
onMounted(async () => {
  wideQuery = window.matchMedia('(min-width: 900px)')
  onWide(); wideQuery.addEventListener('change', onWide)
  key.value = (await mapsKey()) ?? ''
  hasMap.value = !!key.value
  if (hasMap.value && !a) pick()
  whereAmI()
  if (!props.book && customer.phone) listAddresses().then(r => { mine.value = r.addresses }).catch(() => { /* nothing to offer */ })
})
onBeforeUnmount(() => { wideQuery?.removeEventListener('change', onWide); clearTimeout(toastTimer) })
function pick() { opened.value = true; picking.value = true }

function picked(p: Picked, d: DeliveryTerms | null) {
  Object.assign(f, { lat: p.lat, lng: p.lng, place_name: p.name, place_address: p.address, place_id: p.place_id ?? '' })
  terms.value = d
  picking.value = false
  miss.place = false
  // the unit typed with the place in the search fills an empty unit box
  if (p.unit && !f.unit.trim()) { f.unit = p.unit.slice(0, 100); got.unit = true; miss.unit = false }
}
// Leaving the map of a new address before any place was chosen leaves the new address.
function unpick() {
  if (!a && !f.place_name) emit('close')
  else picking.value = false
}
// "Search" on the small map: the map, its search open.
async function searchAgain(words = '', note = '') {
  pick()
  await nextTick()
  picker.value?.openSearchWith(words, note)
}

// The small map at the top (a phone): Google's picture of the place where
// there is a real key, else a drawn grid. The pin is drawn over it, its point
// MINI_PIN pixels down; the picture is asked for exactly as big as the part
// of the map left in view (the card covers the rest), centred that much north
// of the place so the place is under the pin and Google's logo stays in view.
const MINI_SEEN = 168, MINI_PIN = 146, MINI_ZOOM = 17
const miniEl = ref<HTMLElement | null>(null)
const miniW = ref(0)
let miniSize: ResizeObserver | null = null
watch(miniEl, el => {
  miniSize?.disconnect()
  if (!el || typeof ResizeObserver === 'undefined') return
  miniSize = new ResizeObserver(([e]) => { miniW.value = Math.min(640, Math.round(e.contentRect.width)) })
  miniSize.observe(el)
})
onBeforeUnmount(() => miniSize?.disconnect())
const miniBroken = ref(false)
const miniSrc = computed(() => {
  if (miniBroken.value || !key.value || key.value === 'stub' || f.lat == null || f.lng == null || miniW.value < 100) return ''
  const lat = northOf(f.lat, MINI_PIN - MINI_SEEN / 2, MINI_ZOOM).toFixed(6)
  return `https://maps.googleapis.com/maps/api/staticmap?center=${lat},${f.lng}&zoom=${MINI_ZOOM}&size=${miniW.value}x${MINI_SEEN}&scale=2&key=${encodeURIComponent(key.value)}`
})
watch(() => [f.lat, f.lng], () => { miniBroken.value = false })

// "0.8 km from you": only where the customer already lets the page know where they are.
const me = ref<LatLng | null>(null)
function whereAmI() {
  navigator.permissions?.query({ name: 'geolocation' as PermissionName }).then(s => {
    if (s.state !== 'granted') return
    navigator.geolocation.getCurrentPosition(p => { me.value = [p.coords.latitude, p.coords.longitude] }, () => { /* not now */ }, { maximumAge: 600000, timeout: 8000 })
  }).catch(() => { /* no permissions API */ })
}
const fromYou = computed(() => {
  if (!me.value || f.lat == null || f.lng == null) return ''
  const d = far(metresBetween(me.value, [f.lat, f.lng]))
  return t('af.from_you', { d: t(d.km ? 'adp.km' : 'adp.m', { n: d.n }) })
})

// ---- the people and numbers offered (section 8): the customer's own addresses only ----
const mine = ref<Address[]>([])
const book = computed(() => props.book ?? mine.value)
const contacts = computed(() => contactsOf(book.value, customer.phone ?? ''))
const focus = ref<'' | 'name' | 'phone'>('')
const active = ref(-1)
const people = computed(() => focus.value === 'name' ? peopleFor(contacts.value.people, f.contact_name) : [])
const numbers = computed(() => focus.value === 'phone' ? phonesFor(contacts.value, f.contact_name, f.title, f.phone) : { mine: [], others: [] })
// every row of the open list, in order, for the arrow keys
const rows = computed<(() => void)[]>(() => focus.value === 'name'
  ? people.value.flatMap(p => p.phones.map(ph => () => fillPerson(p, ph)))
  : [...numbers.value.mine, ...numbers.value.others].map(n => () => fillPhone(n)))
const peopleShown = computed(() => focus.value === 'name' && people.value.length > 0)
const phonesShown = computed(() => focus.value === 'phone' && rows.value.length > 0)
watch(rows, () => { active.value = -1 })
const unitInput = ref<HTMLInputElement>()
// A box with something to offer comes up to the top, so the list under it shows (a phone's keyboard takes the bottom).
function focusOn(k: 'name' | 'phone') {
  focus.value = k
  void nextTick(() => {
    if (!(k === 'name' ? peopleShown.value : phonesShown.value)) return
    rowsEl[k]?.scrollIntoView({ block: 'start', behavior: 'smooth' })
    // the list is what matters now: a note at the bottom would lie over it
    clearTimeout(toastTimer); info.value = ''; error.value = ''
  })
}
function setPhone(phone: string) {
  if (phone) f.phone = phone
  miss.phone = false; got.phone = false
}
function fillPerson(p: Person, phone: string) {
  f.contact_name = p.name
  if (p.title) f.title = p.title
  setPhone(phone)
  focus.value = ''; miss.name = false; got.name = false
  if (!f.unit.trim()) void nextTick(() => unitInput.value?.focus())
  else (document.activeElement as HTMLElement | null)?.blur()
}
function fillPhone(n: Phone) {
  setPhone(n.phone)
  focus.value = ''
  ;(document.activeElement as HTMLElement | null)?.blur()
}
function keys(e: KeyboardEvent) {
  const n = rows.value.length
  if (!n) return
  if (e.key === 'ArrowDown') { active.value = (active.value + 1) % n; e.preventDefault() }
  else if (e.key === 'ArrowUp') { active.value = (active.value - 1 + n) % n; e.preventDefault() }
  else if (e.key === 'Enter' && active.value >= 0) { rows.value[active.value](); e.preventDefault() }
  else if (e.key === 'Escape') { focus.value = ''; e.preventDefault() }
}
const owners = (n: Phone) => n.people.map(p => saysTitle(p.name) ? p.name : titled(p.name, p.title)).join(t('af.c.and'))
const whoNamed = computed(() => { const n = f.contact_name.trim(); return !n ? '' : saysTitle(n) ? n : titled(n, f.title) })
// the index of a row in the open list, for the one the arrow keys are on
const rowOf = (p: Person, phone: string) => people.value.slice(0, people.value.indexOf(p)).reduce((s, x) => s + x.phones.length, 0) + p.phones.indexOf(phone)

// ---- "for the rider": folded away on a new address, open on one that has any of it (Q12) ----
const extraOpen = ref(!!(f.note || a?.photo_at || f.wechat || f.telegram || f.line || f.whatsapp || (a && f.is_default)))

// A photo of the door (optional). It is sent after the address is saved,
// because a new address has no id before that.
const photo = reactive<{ fresh: Blob | null; url: string; removed: boolean }>({ fresh: null, url: a?.photo_at ? photoUrl(a) : '', removed: false })
async function choosePhoto(e: Event) {
  const input = e.target as HTMLInputElement, file = input.files?.[0]
  input.value = ''
  if (!file) return
  try {
    const small = await shrink(file)
    if (photo.fresh) URL.revokeObjectURL(photo.url)
    Object.assign(photo, { fresh: small, url: URL.createObjectURL(small), removed: false })
  } catch { say(t('ad.e.photo_read'), true) } // nothing is saved yet: only the picture failed (F12-13)
}
function removePhoto() {
  if (photo.fresh) URL.revokeObjectURL(photo.url)
  Object.assign(photo, { fresh: null, url: '', removed: true })
}
onBeforeUnmount(() => { if (photo.fresh) URL.revokeObjectURL(photo.url) })

// ---- paste a message (section 9; docs/ADDRESS_PASTE_DESIGN.md section 5) ----
// The server reads it (Q2: no rules of its own here); what it found fills the
// form at once, and the sheet shows the message in colour, the parts to be
// told what they are, and the places it may be.
const pasteOpen = ref(false), pasteText = ref('')
// got: what the last paste filled in, marked "已识别" until changed by hand;
// check: the ones the rules are not sure of ("请核对")
const got = reactive({ place: false, name: false, phone: false, unit: false, note: false })
const check = reactive({ place: false, name: false, phone: false, unit: false, note: false })
// res: the last answer, for the text read (read); kinds: the parts the customer said the kind of
const res = ref<PasteResult | null>(null), read = ref(''), kinds = ref<PasteForce[]>([])
const sheet = ref(false), reading = ref(false), pasteMiss = ref(false)
// the boxes the customer filled in and chose to keep over what was pasted
let keep = new Set<string>()
let readSeq = 0
// the second batch (docs/ADDRESS_PASTE_DESIGN.md sections 8 and 9): the model
// asked when the rules were not sure (looking: waiting for it); what the paste
// filled in, to tell the platform which fields were changed before saving
// (their names only); whether the customer said it was read wrong
const looking = ref(false), reported = ref(false)
let pasted: Record<'place' | 'name' | 'phone' | 'unit' | 'note', string> | null = null
// fromPaste: the place came from the paste (a place offered, its map link)
let fromPaste = false
async function paste() {
  let text = ''
  try { text = await navigator.clipboard.readText() } catch { /* not allowed: the box instead */ }
  if (text.trim()) { pasteText.value = text; void readPasted() } else pasteOpen.value = true
}
// readPasted reads the box anew; again reads the same text with the kinds said.
async function readPasted(again = false) {
  if (reading.value) return
  const text = again ? read.value : await unicode(pasteText.value)
  if (!text.trim()) return
  if (!again) { kinds.value = []; keep = new Set(); reported.value = false; fromPaste = false }
  const n = ++readSeq
  reading.value = true; pasteMiss.value = false; looking.value = false
  try {
    const at = f.lat != null && f.lng != null ? { lat: f.lat, lng: f.lng } : start.value ? { lat: start.value.lat, lng: start.value.lng } : {}
    const ask = { slug: props.slug, country: props.country, kinds: kinds.value, ...at }
    const r = await readPaste(text, again ? { ...ask, parse_id: res.value?.parse_id, said: res.value?.said } : ask)
    if (n !== readSeq) return
    read.value = text; res.value = r
    fillFrom(r, again)
    // the rules are not sure: the model is asked, what it says fills in after
    if (r.more && !again) void askModel(n, text, ask)
  } catch (e) {
    if (n !== readSeq) return
    pasteOpen.value = true; pasteText.value = again ? read.value : pasteText.value
    say(e instanceof ApiError && e.code === 'RATE_LIMITED' ? t('af.p.often') : t('af.p.failed'), true)
  } finally { if (n === readSeq) reading.value = false }
}
async function askModel(n: number, text: string, ask: Parameters<typeof readPaste>[1]) {
  looking.value = true
  try {
    const r = await readPaste(text, { ...ask, parse_id: res.value?.parse_id, model: true })
    if (n !== readSeq || r.model !== 'ok') return
    res.value = r
    fillFrom(r, true, true)
    say(t('af.p.model_done'))
  } catch { /* the rules' reading stands */ } finally { if (n === readSeq) looking.value = false }
}
// fillFrom fills the form in; again: the same paste read again; quiet: what
// the model said, which never replaces what the customer typed since
function fillFrom(r: PasteResult, again: boolean, quiet = false) {
  if (nothing(r)) {
    // nothing found: the text stays in the box, to be changed and read again (section 6)
    pasteOpen.value = true; pasteText.value = read.value; pasteMiss.value = true; sheet.value = false
    return
  }
  const addr = r.fields.address?.v ?? ''
  // no map: the address goes into the address box as it is (P9)
  const found = { place: hasMap.value === false ? addr : '', name: r.fields.name?.v ?? '', phone: r.fields.phone?.v ?? '', unit: r.fields.unit?.v ?? '', note: noteWith(r, t('af.p.alt')) }
  const now = { place: hasMap.value === false ? f.place_name.trim() : '', name: f.contact_name.trim(), phone: f.phone.trim(), unit: f.unit.trim(), note: f.note.trim() }
  const keys = Object.keys(found) as (keyof typeof found)[]
  if (quiet) for (const k of keys) if (!got[k] && now[k] && found[k] !== now[k]) keep.add(k)
  // what the customer filled in is only replaced when they say so, asked once a paste
  if (!again) {
    const clash = keys.filter(k => found[k] && now[k] && now[k] !== found[k] && !got[k])
    if (clash.length && !confirm(t('af.p.replace', { what: clash.map(k => t('af.p.' + k)).join(t('af.c.and')) }))) keep = new Set(clash)
  }
  const doubt = unsure(r)
  if (doubt.has('address')) doubt.add('place')
  const done: string[] = []
  for (const k of keys) {
    if (keep.has(k)) continue
    if (!found[k]) {
      // read again without it: what the paste had put there goes
      if (got[k]) { if (k === 'place') f.place_name = ''; else if (k === 'name') f.contact_name = ''; else if (k === 'phone') f.phone = ''; else if (k === 'unit') f.unit = ''; else f.note = ''; got[k] = false; check[k] = false }
      continue
    }
    if (k === 'place') { f.place_name = found.place.slice(0, 200); f.place_id = ''; miss.place = false }
    else if (k === 'name') { f.contact_name = found.name.slice(0, 80); const ti = r.fields.name?.title; if (ti === 'mr' || ti === 'ms') f.title = ti; miss.name = false }
    else if (k === 'phone') setPhone(found.phone)
    else if (k === 'unit') { f.unit = found.unit.slice(0, 100); miss.unit = false }
    else { f.note = found.note.slice(0, 300); extraOpen.value = true }
    got[k] = true; check[k] = doubt.has(k)
    done.push(t('af.p.' + k))
  }
  // what the paste filled in (the fields kept as the customer had them are not the paste's)
  pasted = { place: '', name: '', phone: '', unit: '', note: '' }
  for (const k of keys) pasted[k] = keep.has(k) ? now[k] : found[k]
  pasteOpen.value = false; pasteText.value = ''
  const told = [r.cut ? t('af.p.cut', { n: PASTE_MAX }) : '', again ? '' : done.length ? t('af.p.done', { what: done.join(t('af.c.and')) }) : t('af.p.no_fields')].filter(Boolean)
  if (told.length) say(told.join(t('af.p.then')))
  // a map link or coordinates: the pin is put there, to be confirmed (5.6)
  const point = pointOf(r)
  if (point && hasMap.value) {
    sheet.value = false; fromPaste = true
    void goTo({ label: r.fields.point?.name || addr || `${point[0].toFixed(5)}, ${point[1].toFixed(5)}`, at: point }, t('af.p.from_link'))
    return
  }
  sheet.value = true
}
// a part said to be another kind: the whole message is read again
function retyped(at: [number, number], k: PasteKind, asIs: boolean) {
  kinds.value = retype(kinds.value, read.value, at, k, asIs)
  void readPasted(true)
}
// the map, the pin on a place (a place of the book, the map link)
async function goTo(p: Place, why = '') {
  pick()
  await nextTick()
  picker.value?.goTo(p, why)
}
function pastePlace(h: AddressHint) {
  sheet.value = false; fromPaste = true
  const p = hintPlace(h)
  if (p.at) void goTo(p, t('af.p.check_pin'))
}
// one of the customer's own addresses: that one is used, no second copy (Q5)
function useSaved(x: Address) {
  sheet.value = false
  if (res.value?.parse_id && pasted) { void pasteSaved(res.value.parse_id, []); pasted = null }
  emit('saved', x)
}
// "识别得不对" (section 9): the text goes to the platform, sealed for 7 days
async function pasteWrong() {
  const id = res.value?.parse_id
  if (!id || reported.value || !confirm(t('af.p.report_q'))) return
  try {
    await reportPaste(id, read.value, kinds.value, res.value?.said)
    reported.value = true
    say(t('af.p.reported'))
  } catch (e) { say(e instanceof ApiError && e.code === 'PASTE_REPORT_LIMIT' ? t('af.p.report_limit') : t('af.p.failed'), true) }
}
// the address saved after a paste: which fields were changed by hand (and
// what was saved, when the customer said it was read wrong)
function tellSaved() {
  const id = res.value?.parse_id
  if (!id || !pasted) return
  const now = { name: f.contact_name.trim(), phone: f.phone.trim(), unit: f.unit.trim(), note: f.note.trim() }
  const changed: Changed = changedFields(pasted, now, ['name', 'phone', 'unit', 'note'])
  // the address: a place the paste offered (or its map link), else the customer looked for another
  const addr = res.value?.fields.address?.v || pointOf(res.value!)
  if (addr && (hasMap.value === false ? changedFields(pasted, { place: f.place_name.trim() }, ['place']).length > 0 : !fromPaste)) changed.push('address')
  void pasteSaved(id, changed, reported.value ? { ...now, place: f.place_name.trim() } : undefined)
  pasted = null
}
function pasteSearch() {
  sheet.value = false
  void searchAgain(res.value?.fields.address?.v ?? '', t('af.p.found'))
}

// ---- saving ----
const error = ref(''), info = ref(''), busy = ref(false)
let toastTimer = 0
function say(text: string, bad = false) {
  clearTimeout(toastTimer)
  if (bad) { error.value = text; info.value = '' } else { info.value = text; error.value = '' }
  toastTimer = window.setTimeout(() => { info.value = ''; error.value = '' }, bad ? 4000 : 3000)
}
// the number box says what is wrong with the number under it (red stops, yellow saves)
const phoneBox = ref<InstanceType<typeof PhoneInput> | null>(null)
const phoneRes = ref<PhoneResult | null>(null)
const phoneOk = computed(() => !!f.phone && !phoneRes.value?.error)
const waBox = ref<InstanceType<typeof PhoneInput>[]>([])
const phoneTyped = { onInput: () => { miss.phone = false; got.phone = false } }
// miss: the fields still wanted, marked once "save" was pressed
const miss = reactive({ place: false, unit: false, name: false, phone: false })
const rowsEl = reactive<Record<'place' | 'unit' | 'name' | 'phone', HTMLElement | null>>({ place: null, unit: null, name: null, phone: null })
const FIELDS = ['place', 'unit', 'name', 'phone'] as const
function wanted(): (typeof FIELDS[number])[] {
  return FIELDS.filter(k => k === 'place' ? !f.place_name.trim() : k === 'unit' ? !f.unit.trim() : k === 'name' ? !f.contact_name.trim() : !phoneOk.value)
}
// "Save" can always be pressed: what is missing is scrolled to and said in red.
async function save() {
  const w = wanted()
  for (const k of FIELDS) miss[k] = w.includes(k)
  if (w.length) {
    const onlyPhone = w.length === 1 && w[0] === 'phone' && f.phone.trim()
    // the page goes to the first field missing; the number box only when it is that one (review 21f1e0c F12-17)
    if (w.includes('phone')) phoneBox.value?.check(w[0] !== 'phone')
    say(onlyPhone ? phoneApiText({ code: 'PHONE_' + (phoneRes.value?.error ?? 'EMPTY'), details: phoneRes.value ?? undefined }, 'contact', props.country)
      : t('af.missing', { n: w.length, what: w.map(k => t('af.l.' + k)).join(t('af.c.and')) }), true)
    rowsEl[w[0]]?.scrollIntoView({ block: 'center', behavior: 'smooth' })
    return
  }
  // a WhatsApp number that cannot be one stops the save too (an empty one is fine)
  if (waBox.value.some(b => !b.check())) return
  if (busy.value) return
  clearTimeout(toastTimer); error.value = ''
  busy.value = true
  try {
    let saved = await saveAddress(a?.id ?? 0, { ...f })
    try {
      if (photo.fresh) saved = { ...saved, ...(await savePhoto(saved.id, photo.fresh)) }
      else if (photo.removed && a?.photo_at) { await deletePhoto(saved.id); saved.photo_at = null }
    } catch { alert(t('ad.e.photo')) }
    tellSaved()
    emit('saved', { ...saved, delivery: f.lat != null ? terms.value : saved.delivery })
  } catch (e) {
    if (e instanceof ApiError && isPhoneCheck(e.code)) {
      // which number: the server says WhatsApp's in its details (internal/app/addresses.go)
      const wa = e.details?.field === 'whatsapp'
      ;(wa ? waBox.value[0] : phoneBox.value)?.showError(e.code, e.details)
      error.value = phoneApiText(e, wa ? 'whatsapp' : 'contact', props.country)
    } else error.value = e instanceof ApiError
      ? e.code === 'ADDRESS_LIMIT' ? t('ad.full', { n: e.details?.limit ?? 20 }) : e.code === 'NETWORK' ? t('offline') : e.message
      : String(e)
  } finally { busy.value = false }
}
async function remove() {
  if (!a || busy.value || !confirm(t('ad.delete_confirm'))) return
  busy.value = true
  try { await deleteAddress(a.id); emit('deleted', a.id) } catch (e) { say((e as Error).message, true) } finally { busy.value = false }
}
const labels = ['home', 'work', 'school', 'parents'] as const
const titles = ['mr', 'ms'] as const

extend({
  'af.l.place': ['地址', 'Address'], 'af.l.unit': ['门牌号', 'Unit'], 'af.l.name': ['联系人', 'Name'], 'af.l.phone': ['手机号', 'Phone'],
  'af.unit_ph': ['楼层、房号，如 12 楼 1203 室', 'Floor and unit, e.g. 12F Unit 1203'],
  'af.unit_remind': ['记得填门牌号，方便骑手准确送达', 'Add your unit so the rider finds your door'],
  'af.e.unit': ['请填写门牌号，骑手要知道送到哪一户', 'Enter the unit: the rider needs to know which door'],
  'af.e.place': ['请在地图上选择收货地址', 'Pick the address on the map'], 'af.e.name': ['请填写收货人姓名', 'Enter who receives the order'],
  'af.name_ph': ['请输入收货人姓名', 'Who receives the order'],
  'af.missing': ['还有 {n} 项没填：{what}', '{n} more to fill in: {what}'],
  'af.from_you': ['距你 {d}', '{d} from you'],
  'af.search': ['搜索', 'Search'],
  'af.extra_sum': ['骑手备注、门口照片、微信号、默认地址', 'Rider note, door photo, other contacts, default'],
  'af.c.title': ['用过的联系人 · 点号码一起填好', 'People you used · tap a number to fill in both'], 'af.c.count': ['{n} 个', '{n}'],
  'af.c.whose': ['{name}的号码', 'Numbers of {name}'], 'af.c.others': ['其他用过的号码', 'Other numbers you used'], 'af.c.used': ['用过的号码', 'Numbers you used'],
  'af.c.login': ['登录手机号', 'Login number'], 'af.c.and': ['、', ', '],
  'af.p.title': ['粘贴文本，自动识别联系人和地址', 'Paste a message: we fill in the name, number and address'],
  'af.p.paste': ['粘贴', 'Paste'], 'af.p.read': ['识别', 'Fill in'], 'af.p.clear': ['清空', 'Clear'],
  'af.p.ph': ['例如：陈志明 0917 555 0123\nAsten Residences Tower 2，12 楼 1203 室', 'e.g. Lisa Wong 0917 555 0123\nAsten Residences Tower 2, Unit 1203'],
  'af.p.place': ['地址', 'address'], 'af.p.name': ['联系人', 'name'], 'af.p.phone': ['手机号', 'number'], 'af.p.unit': ['门牌号', 'unit'], 'af.p.note': ['骑手备注', 'rider note'],
  'af.p.done': ['已识别：{what}', 'Filled in: {what}'],
  'af.p.nothing': ['没认出联系人、手机号和地址。可以改一改再点“识别”，或者直接在上面填', 'No name, number or address found. Change the text and read it again, or fill in the form above.'],
  'af.p.no_fields': ['没认出联系人、手机号和门牌号', 'No name, number or unit found in it'],
  'af.p.failed': ['识别失败，请重试', 'Could not read it. Please try again.'], 'af.p.often': ['识别得太频繁了，请稍等一下再试', 'Too many in a row. Wait a moment and try again.'],
  'af.p.cut': ['只识别了前 {n} 个字', 'Only the first {n} characters were read'], 'af.p.then': ['；', '. '],
  'af.p.model_done': ['AI 帮忙看过了，标黄的请核对', 'AI had a look: check the ones in yellow'],
  'af.p.report_q': ['把这段文字发给平台，帮我们改进识别？文字加密保存 7 天后自动删除。', 'Send this text to us to improve reading? It is kept encrypted and deleted after 7 days.'],
  'af.p.reported': ['已发送，谢谢', 'Sent. Thank you'], 'af.p.report_limit': ['今天发得太多了，明天再试', 'That is enough for today. Try tomorrow'],
  'af.p.alt': ['备用电话', 'Other number:'], 'af.p.reading': ['识别中', 'Reading'], 'af.p.again': ['查看识别结果', 'See what we found'],
  'af.p.from_link': ['图钉放在了你粘贴的地图链接的位置，请看一眼再确认', 'The pin is where the map link you pasted says. Have a look, then confirm.'],
  'af.p.check_pin': ['从粘贴的文字里找到这个地点，请看一眼再确认', 'Found from the pasted message. Have a look, then confirm.'],
  'af.p.replace': ['已经填了{what}，要换成粘贴里的吗？', 'Replace the {what} you filled in with the pasted one?'],
  'af.p.found': ['从粘贴的文字里找到这个地址，请点选一条', 'From the pasted message: pick the right place'],
  'af.got': ['已识别', 'Filled in'], 'af.check': ['请核对', 'Check this'],
})
</script>

<template>
  <div class="aform" :class="{ picking, wide: !!hasMap, sheeted: sheet && !!res }" data-testid="address-form">
    <div class="af-main">
      <div class="af-head">
        <button class="af-back" :aria-label="t('back')" data-testid="address-back" @click="emit('close')">
          <svg viewBox="0 0 24 24" width="24" height="24" aria-hidden="true"><path d="M15 5l-7 7 7 7" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" /></svg>
        </button>
        <b>{{ t(a ? 'ad.edit' : 'ad.new') }}</b>
      </div>
      <div class="af-body">
        <!-- the small map of the place (a phone): a tap goes back to the map, "search" to its search -->
        <div v-if="hasMap && f.lat != null && f.lng != null" ref="miniEl" class="af-mini" data-testid="af-mini" @click="pick">
          <div class="af-mini-grid"></div>
          <img v-if="miniSrc" :src="miniSrc" alt="" @error="miniBroken = true" />
          <div class="af-mini-bubble"><small>{{ t('adp.here') }}</small><b>{{ f.place_name }}</b></div>
          <svg class="af-mini-pin" width="30" height="40" viewBox="-15 -36 30 40" aria-hidden="true">
            <path d="M0 0C-4 -11 -13 -15 -13 -23A13 13 0 1 1 13 -23C13 -15 4 -11 0 0Z" fill="#a02c20" stroke="#fff" stroke-width="2" /><circle cy="-23" r="4.5" fill="#fff" />
          </svg>
          <button type="button" class="af-mini-search" data-testid="af-mini-search" @click.stop="searchAgain()">
            <svg viewBox="0 0 24 24" width="15" height="15" aria-hidden="true"><circle cx="11" cy="11" r="6.5" fill="none" stroke="currentColor" stroke-width="2.2" /><path d="M16 16l4.5 4.5" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" /></svg>{{ t('af.search') }}
          </button>
        </div>

        <div class="af-card">
          <button v-if="hasMap" :ref="el => rowsEl.place = el as HTMLElement" type="button" class="af-row af-place" :class="{ miss: miss.place }" data-testid="af-place" @click="pick">
            <span class="l">{{ t('af.l.place') }}<i class="req">*</i></span>
            <span class="v">
              <template v-if="f.place_name">
                <b>{{ f.place_name }}</b>
                <span class="sub" v-if="fromYou || f.place_address"><template v-if="fromYou">{{ fromYou }}<template v-if="f.place_address"> | </template></template>{{ f.place_address }}</span>
                <!-- only a warning: a spot the store delivers to needs no label (PR #76) -->
                <span v-if="terms && !terms.deliverable" class="tag bad" data-testid="af-terms">{{ termsText(terms, currency) }}</span>
              </template>
              <span v-else class="ph">{{ t('ad.f.place_ph') }}</span>
              <span v-if="miss.place" class="err">{{ t('af.e.place') }}</span>
            </span>
            <svg class="chev" viewBox="0 0 24 24" width="18" height="18" aria-hidden="true"><path d="M9 5l7 7-7 7" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" /></svg>
          </button>
          <label v-else-if="hasMap === false" :ref="el => rowsEl.place = el as HTMLElement" class="af-row" :class="{ miss: miss.place }">
            <span class="l">{{ t('af.l.place') }}<i class="req">*</i></span>
            <span class="v"><span class="line"><input v-model="f.place_name" maxlength="200" autocomplete="street-address" :placeholder="t('ad.f.street_ph')" data-testid="af-street" @input="f.place_id = ''; miss.place = false; got.place = false" />
                <i v-if="got.place" class="got" :class="{ chk: check.place }" data-testid="af-got-place">{{ t(check.place ? 'af.check' : 'af.got') }}</i></span>
              <span v-if="miss.place" class="err">{{ t('af.e.place') }}</span></span>
          </label>
          <label :ref="el => rowsEl.unit = el as HTMLElement" class="af-row" :class="{ miss: miss.unit }">
            <span class="l">{{ t('af.l.unit') }}<i class="req">*</i></span>
            <span class="v">
              <span class="line"><input ref="unitInput" v-model="f.unit" maxlength="100" :placeholder="t('af.unit_ph')" data-testid="af-unit" @input="miss.unit = false; got.unit = false" />
                <i v-if="got.unit" class="got" :class="{ chk: check.unit }" data-testid="af-got-unit">{{ t(check.unit ? 'af.check' : 'af.got') }}</i></span>
              <span v-if="miss.unit" class="err">{{ t('af.e.unit') }}</span>
              <span v-else-if="!f.unit.trim()" class="remind" data-testid="af-unit-remind">{{ t('af.unit_remind') }}</span>
            </span>
          </label>

          <div :ref="el => rowsEl.name = el as HTMLElement" class="af-row af-drops" :class="{ miss: miss.name }">
            <label class="l" for="af-name">{{ t('af.l.name') }}<i class="req">*</i></label>
            <span class="v">
              <span class="who">
                <input id="af-name" v-model="f.contact_name" maxlength="80" :autocomplete="peopleShown ? 'off' : 'name'" :placeholder="t('af.name_ph')" data-testid="af-name"
                  role="combobox" :aria-expanded="peopleShown" aria-controls="af-people"
                  @focus="focusOn('name')" @blur="focus = ''" @keydown="keys" @input="miss.name = false; got.name = false" />
                <i v-if="got.name" class="got" :class="{ chk: check.name }" data-testid="af-got-name">{{ t(check.name ? 'af.check' : 'af.got') }}</i>
                <span class="af-titles">
                  <label v-for="x in titles" :key="x" class="dot" :class="{ on: f.title === x }"><input v-model="f.title" type="radio" name="af-title" :value="x" /><i></i>{{ t('ad.' + x) }}</label>
                </span>
              </span>
              <span v-if="miss.name" class="err">{{ t('af.e.name') }}</span>
            </span>
            <div v-if="peopleShown" id="af-people" class="af-drop" role="listbox" data-testid="af-people">
              <div class="hd"><span>{{ t('af.c.title') }}</span><span>{{ t('af.c.count', { n: people.length }) }}</span></div>
              <div v-for="p in people" :key="p.key" class="grp" data-testid="af-person">
                <div class="pn"><svg viewBox="0 0 24 24" width="15" height="15" aria-hidden="true"><circle cx="12" cy="8" r="3.6" fill="none" stroke="currentColor" stroke-width="1.8" /><path d="M5 20c1-4 4-6 7-6s6 2 7 6" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" /></svg>
                  <b>{{ p.name }}</b><small v-if="p.title && !saysTitle(p.name)">{{ t('ad.' + p.title) }}</small></div>
                <button v-for="ph in p.phones" :key="ph" type="button" class="ph" :class="{ on: active === rowOf(p, ph) }" role="option" data-testid="af-person-phone"
                  @mousedown.prevent @click="fillPerson(p, ph)">
                  <svg viewBox="0 0 24 24" width="14" height="14" aria-hidden="true"><path d="M6 3h3l2 5-2.5 1.5a11 11 0 005 5L15 12l5 2v3a2 2 0 01-2 2A15 15 0 014 5a2 2 0 012-2z" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round" /></svg>
                  <span class="grow">{{ prettyPhone(ph) }}</span><i v-if="ph === customer.phone" class="lg">{{ t('af.c.login') }}</i>
                </button>
              </div>
            </div>
          </div>

          <div :ref="el => rowsEl.phone = el as HTMLElement" class="af-row af-drops" :class="{ miss: miss.phone }">
            <label class="l" for="af-phone">{{ t('af.l.phone') }}<i class="req">*</i></label>
            <span class="v">
              <PhoneInput ref="phoneBox" v-model="f.phone" class="af-phone" required :country="country || 'PH'" :first="country" :label="t('af.l.phone')" :dial-label="t('ad.f.dial')"
                testid="af-phone" dial-testid="af-dial" @result="r => phoneRes = r" @blur="focus = ''"
                :input-attrs="{ id: 'af-phone', role: 'combobox', 'aria-expanded': phonesShown, 'aria-controls': 'af-phones', autocomplete: phonesShown ? 'off' : 'tel-national',
                  onFocus: () => focusOn('phone'), onKeydown: keys, ...phoneTyped }">
                <template #end><i v-if="got.phone" class="got" :class="{ chk: check.phone }" data-testid="af-got-phone">{{ t(check.phone ? 'af.check' : 'af.got') }}</i></template>
              </PhoneInput>
              <span class="hint" v-if="!miss.phone && prefilled && f.phone === login">{{ t('ad.f.phone_hint') }}</span>
            </span>
            <div v-if="phonesShown" id="af-phones" class="af-drop" role="listbox" data-testid="af-phones">
              <template v-for="(part, pi) in [numbers.mine, numbers.others]" :key="pi">
                <template v-if="part.length">
                  <div class="hd"><span>{{ pi === 0 ? t('af.c.whose', { name: whoNamed }) : numbers.mine.length ? t('af.c.others') : t('af.c.used') }}</span></div>
                  <button v-for="(n, i) in part" :key="n.phone" type="button" class="ph" :class="{ on: active === (pi === 0 ? i : numbers.mine.length + i) }" role="option" data-testid="af-phone-row"
                    @mousedown.prevent @click="fillPhone(n)">
                    <svg viewBox="0 0 24 24" width="14" height="14" aria-hidden="true"><path d="M6 3h3l2 5-2.5 1.5a11 11 0 005 5L15 12l5 2v3a2 2 0 01-2 2A15 15 0 014 5a2 2 0 012-2z" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round" /></svg>
                    <span class="grow">{{ prettyPhone(n.phone) }}</span>
                    <span class="own"><span v-if="n.people.length">{{ owners(n) }}</span><i v-if="n.login" class="lg">{{ t('af.c.login') }}</i></span>
                  </button>
                </template>
              </template>
            </div>
          </div>

          <div class="af-row">
            <span class="l">{{ t('ad.f.label') }}</span>
            <div class="v af-chips">
              <button v-for="l in labels" :key="l" type="button" :class="{ on: f.label === l }" :aria-pressed="f.label === l" :data-testid="'af-label-' + l" @click="f.label = f.label === l ? '' : l">{{ t('ad.label_' + l) }}</button>
            </div>
          </div>
        </div>

        <!-- for the rider: folded away (Q12) -->
        <div class="af-card af-extra" :class="{ open: extraOpen }">
          <button type="button" class="af-extra-hd" data-testid="af-extra" :aria-expanded="extraOpen" @click="extraOpen = !extraOpen">
            <b>{{ t('ad.s.extra') }}</b><small>{{ t('ad.s.optional') }}</small>
            <span class="sum">{{ extraOpen ? '' : t('af.extra_sum') }}</span>
            <svg class="fold" viewBox="0 0 24 24" width="18" height="18" aria-hidden="true"><path d="M6 9l6 6 6-6" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" /></svg>
          </button>
          <template v-if="extraOpen">
            <label class="af-row">
              <span class="l">{{ t('ad.f.note') }}</span>
              <span class="v"><span class="line"><input v-model="f.note" maxlength="300" :placeholder="t('ad.f.note_ph')" data-testid="af-note" @input="got.note = false" />
                <i v-if="got.note" class="got" :class="{ chk: check.note }" data-testid="af-got-note">{{ t(check.note ? 'af.check' : 'af.got') }}</i></span></span>
            </label>
            <div class="af-row">
              <span class="l">{{ t('ad.f.photo') }}</span>
              <div class="v af-photo" data-testid="af-photo">
                <img v-if="photo.url" :src="photo.url" alt="" data-testid="af-photo-img" />
                <div class="acts">
                  <label class="shoot">
                    <svg viewBox="0 0 24 24" width="20" height="20" aria-hidden="true"><path d="M4 8h3l1.5-2h7L17 8h3v11H4z" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round" /><circle cx="12" cy="13" r="3.2" fill="none" stroke="currentColor" stroke-width="1.6" /></svg>
                    {{ t(photo.url ? 'ad.f.photo_change' : 'ad.f.photo_add') }}
                    <input type="file" accept="image/*" name="door" hidden @change="choosePhoto" /></label>
                  <button v-if="photo.url" type="button" class="btn small link" data-testid="af-photo-remove" @click="removePhoto">{{ t('ad.f.photo_remove') }}</button>
                </div>
                <div class="hint" v-if="!photo.url">{{ t('ad.f.photo_hint') }}</div>
              </div>
            </div>
            <template v-for="x in asked" :key="x">
              <!-- WhatsApp is a number: the same box as the phone, checked for WhatsApp -->
              <div v-if="x === 'whatsapp'" class="af-row">
                <span class="l">{{ t('ad.f.whatsapp') }}</span>
                <span class="v"><PhoneInput ref="waBox" v-model="f.whatsapp" class="af-phone" use="whatsapp" :country="country || 'PH'" :first="country" :label="t('ad.f.whatsapp')"
                  :dial-label="t('ad.f.dial')" testid="af-whatsapp" /></span>
              </div>
              <label v-else class="af-row">
                <span class="l">{{ t('ad.f.' + x) }}</span>
                <span class="v"><input v-model="f[x]" maxlength="64" autocapitalize="none" autocorrect="off" spellcheck="false"
                  :placeholder="t(x === 'wechat' ? 'ad.f.wechat_ph' : 'ad.f.account_ph')" :data-testid="'af-' + x" /></span>
              </label>
            </template>
            <label class="af-row af-default"><span>{{ t('ad.f.default') }}</span><input v-model="f.is_default" type="checkbox" class="switch" data-testid="af-default" /></label>
          </template>
        </div>

        <!-- paste a message (Q11) -->
        <div class="af-card af-paste" data-testid="af-paste">
          <div class="af-paste-hd">
            <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true"><path d="M9 4h6v3H9zM7 5.5H5.5v15h13v-15H17" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round" /><path d="M8.5 11h7M8.5 14.5h7" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" /></svg>
            <span class="grow">{{ t('af.p.title') }}</span>
            <button v-if="!pasteOpen" type="button" class="af-hollow" :class="{ fill: reading }" :disabled="reading" data-testid="af-paste-btn" @click="paste">
              <i v-if="reading" class="spin"></i>{{ t(reading ? 'af.p.reading' : 'af.p.paste') }}</button>
          </div>
          <template v-if="pasteOpen">
            <textarea v-model="pasteText" rows="3" :placeholder="t('af.p.ph')" data-testid="af-paste-text" @input="pasteMiss = false"></textarea>
            <div v-if="pasteMiss" class="af-paste-miss" role="status" data-testid="af-paste-miss">{{ t('af.p.nothing') }}</div>
            <div class="af-paste-acts">
              <button type="button" class="af-hollow plain" @click="pasteText = ''; pasteMiss = false">{{ t('af.p.clear') }}</button>
              <button type="button" class="af-hollow fill" :disabled="!pasteText.trim() || reading" data-testid="af-paste-go" @click="readPasted()">
                <i v-if="reading" class="spin"></i>{{ t(reading ? 'af.p.reading' : 'af.p.read') }}</button>
            </div>
          </template>
          <button v-else-if="res && !nothing(res)" type="button" class="af-paste-again" data-testid="af-paste-again" @click="sheet = true">{{ t('af.p.again') }} ›</button>
        </div>
        <button v-if="a" type="button" class="btn link danger" :disabled="busy" data-testid="af-delete" @click="remove">{{ t('ad.delete') }}</button>
      </div>
      <div class="af-foot">
        <button type="button" class="af-save" :disabled="busy" data-testid="af-save" @click="save">{{ busy ? t('ad.saving') : t('ad.save') }}</button>
      </div>
      <PasteSheet v-if="sheet && res" :text="read" :result="res" :kinds="kinds" :busy="reading || looking" :looking="looking" :map="!!hasMap" :saved="a ? [] : book"
        :editing="a?.id ?? null" :reported="reported" @kind="retyped" @place="pastePlace" @use="useSaved" @search="pasteSearch" @wrong="pasteWrong" @close="sheet = false" />
    </div>
    <div class="af-map" v-if="hasMap && (opened || wideNow)">
      <PlacePicker ref="picker" :slug="slug" :currency="currency" :start="start" :name="f.place_name" :shop="shop" keepable kind="address" :resting="!picking"
        :heading="t(a ? 'ad.edit' : 'ad.new')" @done="picked" @close="unpick" @wake="pick" />
    </div>
    <div v-if="error" class="af-toast bad" role="alert" data-testid="af-error">{{ error }}</div>
    <div v-else-if="info" class="af-toast" role="status" data-testid="af-info">{{ info }}</div>
  </div>
</template>

<style scoped>
/* warm paper tones around the store's own accent colour */
.aform { --af-bg: #f7f4ef; --af-card: #fffdfa; --af-line: #e8e1d6; --af-ink: #33241a; --af-soft: #8a7b6d;
  --af-tint: color-mix(in srgb, var(--brand) 8%, #f9ecd6);
  display: flex; height: 100%; min-height: 0; position: relative; background: var(--af-bg); color: var(--af-ink); }
.af-main { flex: 1; min-width: 0; display: flex; flex-direction: column; min-height: 0; background: var(--af-bg); position: relative; }
.af-head { display: flex; align-items: center; padding: 14px 12px 12px; margin: 0 4px; border-bottom: 1px solid var(--af-line); flex: none; }
.af-head b { flex: 1; text-align: center; margin-inline-end: 40px; font-size: 19px; letter-spacing: .04em; }
.af-back { border: 0; background: none; width: 40px; height: 36px; display: grid; place-items: center; cursor: pointer; color: var(--af-ink); padding: 0; border-radius: 8px; }
.af-body { flex: 1; overflow-y: auto; padding: 0 12px 16px; display: grid; grid-template-columns: minmax(0, 1fr); gap: 10px; align-content: start; }
.af-card { background: var(--af-card); border: 1px solid var(--af-line); border-radius: 14px; padding: 0 12px; position: relative; }
.af-row { display: flex; align-items: flex-start; padding: 12px 2px; border-top: 1px solid var(--af-line); position: relative; }
.af-card > .af-row:first-child { border-top: 0; }
.af-row .l { width: 76px; flex: none; font-weight: 600; padding: 4px 6px 4px 0; overflow-wrap: anywhere; }
.req { color: var(--bad); font-style: normal; margin-inline-start: 3px; }
.af-row .v { flex: 1; min-width: 0; display: block; }
.af-row input:not([type=radio], [type=checkbox], [type=file]) { border: 0; padding: 4px 0; width: 100%; outline: none !important; background: none; font-size: 16px; border-radius: 0; }
.af-row input::placeholder { color: #a99d91; }
.af-row:focus-within .l { color: var(--brand-dark); }
.hint { display: block; font-size: 12px; color: var(--af-soft); margin-top: 4px; }
.remind { display: block; font-size: 12px; color: #b7791f; margin-top: 3px; }
.err { display: block; font-size: 12.5px; color: var(--bad); margin-top: 4px; }
.af-row.miss { background: color-mix(in srgb, var(--bad) 7%, transparent); margin: 0 -12px; padding-inline: 14px; }
.af-row.miss .l { color: var(--bad); }
.line { display: flex; align-items: center; gap: 6px; }
.got { flex: none; font-style: normal; font-size: 11px; line-height: 18px; padding: 0 6px; border-radius: 5px; background: #e6f2ea; color: #2f7d4f; white-space: nowrap; }

/* the small map (a phone) */
/* 190px tall, the card over its last 22: Google's picture fills the 168 left
   in view at its own size (MINI_SEEN), the pin's point 146px down (MINI_PIN) */
.af-mini { position: relative; height: 190px; margin: 0 -12px; overflow: hidden; cursor: pointer; background: #efe6d8; flex: none; }
.af-mini img { position: absolute; top: 0; left: 50%; transform: translateX(-50%); height: 168px; width: auto; max-width: none; }
.af-mini-grid { position: absolute; inset: 0; }
.af-mini-grid { background-color: #f1ebe1; background-image: linear-gradient(#e2d8c8 1px, transparent 1px), linear-gradient(90deg, #e2d8c8 1px, transparent 1px); background-size: 42px 42px; background-position: center; }
.af-mini-pin { position: absolute; left: 50%; top: 146px; transform: translate(-50%, -36px); }
.af-mini-bubble { position: absolute; left: 50%; top: 146px; transform: translate(-50%, calc(-100% - 46px)); background: #fff; border-radius: 10px; padding: 5px 12px 6px;
  box-shadow: 0 4px 14px rgba(60, 30, 10, .2); display: grid; justify-items: center; max-width: 78%; text-align: center; }
.af-mini-bubble small { font-size: 11px; color: var(--af-soft); }
.af-mini-bubble b { font-size: 13.5px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 100%; }
.af-mini-search { position: absolute; top: 12px; inset-inline-end: 12px; display: flex; align-items: center; gap: 4px; height: 32px; padding: 0 12px; border: 0; border-radius: 16px;
  background: #fff; box-shadow: 0 2px 8px rgba(60, 30, 10, .18); font: inherit; font-size: 14px; font-weight: 600; color: var(--af-ink); cursor: pointer; }
.af-mini + .af-card { margin-top: -22px; }

/* the place picked on the map */
.af-place { width: 100%; border: 0; background: none; text-align: start; cursor: pointer; font: inherit; color: inherit; align-items: flex-start; }
.af-place .v { display: grid; gap: 3px; justify-items: start; }
.af-place .v b { font-size: 16px; overflow-wrap: anywhere; }
.af-place .sub { font-size: 13px; color: var(--af-soft); overflow-wrap: anywhere; }
.af-place .ph { font-size: 15px; color: #a99d91; padding: 4px 0; }
.chev { color: var(--af-soft); flex: none; margin-top: 4px; }

/* name with Mr / Ms */
.who { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 8px; }
.who > input { flex: 1 1 60px; min-width: 60px; }
.af-titles { display: flex; gap: 12px; flex: none; }
.dot { display: flex; align-items: center; gap: 5px; font-size: 15px; cursor: pointer; white-space: nowrap; }
.dot input { position: absolute; opacity: 0; width: 1px; height: 1px; }
.dot i { width: 18px; height: 18px; border-radius: 50%; border: 1.5px solid #b9ad9f; display: grid; place-items: center; flex: none; }
.dot.on i { border-color: var(--brand-dark); }
.dot.on i::after { content: ""; width: 9px; height: 9px; border-radius: 50%; background: var(--brand-dark); }
.dot:has(input:focus-visible) { outline: 2px solid var(--brand); outline-offset: 2px; border-radius: 6px; }

/* telephone: the country code, then the number (the number box without its frame) */
.af-phone { display: block; }
.af-phone :deep(.pi-row) { border: 0; background: none; padding: 0; min-height: 0; gap: 6px; }
.af-phone :deep(.pi-row input) { height: auto; font-size: inherit; }
.af-phone :deep(.dp-btn) { background: none; border-radius: 0; border-inline-end: 1px solid var(--af-line); padding: 4px 12px 4px 0; margin-inline-end: 8px; font-size: 15px; font-weight: 600; }

/* the people and numbers offered under the name and phone boxes */
.af-drops:focus-within { z-index: 5; }
.af-drop { position: absolute; left: -6px; right: -6px; top: calc(100% - 4px); z-index: 6; background: #fff; border-radius: 12px; box-shadow: 0 10px 28px rgba(60, 30, 10, .22);
  max-height: 300px; overflow-y: auto; padding-bottom: 4px; }
.af-drop .hd { display: flex; justify-content: space-between; gap: 8px; padding: 9px 14px 5px; font-size: 12px; color: var(--af-soft); background: #fbf6ee; }
.af-drop .grp + .grp { border-top: 1px solid #f1e8da; }
.af-drop .pn { display: flex; align-items: center; gap: 6px; padding: 9px 14px 3px; color: var(--af-soft); }
.af-drop .pn b { color: var(--af-ink); font-size: 15px; }
.af-drop .pn small { font-size: 12px; }
.af-drop .ph { display: flex; align-items: center; gap: 8px; width: 100%; border: 0; background: none; padding: 9px 14px 9px 34px; font: inherit; font-size: 15px; color: var(--af-ink); cursor: pointer; text-align: start; }
#af-phones .ph { padding-inline-start: 14px; }
.af-drop .ph svg { color: var(--af-soft); flex: none; }
.af-drop .ph:hover, .af-drop .ph.on { background: #fff3e6; }
.af-drop .grow { flex: 1; min-width: 0; }
.af-drop .own { display: grid; justify-items: end; gap: 2px; font-size: 12px; color: var(--af-soft); text-align: end; }
.lg { font-style: normal; font-size: 11px; line-height: 17px; padding: 0 6px; border-radius: 5px; background: #fdf0d2; color: #9a6a12; white-space: nowrap; }

/* photo of the door */
.af-photo img { display: block; width: 120px; height: 90px; object-fit: cover; border-radius: 10px; margin-bottom: 8px; }
.af-photo .acts { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.shoot { display: inline-flex; align-items: center; gap: 8px; padding: 6px 14px; border: 1px solid #cfc4b6; border-radius: 9px; background: #fff; cursor: pointer; font-size: 14px; color: var(--af-ink); }
.shoot svg { color: var(--brand-dark); }

.af-row .af-chips { display: flex; flex-wrap: wrap; gap: 8px; }
.af-chips button { border: 1px solid transparent; border-radius: 9px; padding: 4px 14px; font-size: 14px; background: #f3ebde; cursor: pointer; color: var(--af-ink); }
.af-chips button.on { border-color: var(--brand); background: var(--af-tint); color: var(--brand-dark); font-weight: 600; }
.af-default { align-items: center; justify-content: space-between; font-weight: 600; cursor: pointer; }
.switch { appearance: none; -webkit-appearance: none; width: 46px; height: 26px; border-radius: 13px; background: #d9d2c8; position: relative; cursor: pointer; flex: none; border: 0; padding: 0; }
.switch::after { content: ""; position: absolute; top: 3px; inset-inline-start: 3px; width: 20px; height: 20px; border-radius: 50%; background: #fff; transition: left .15s; box-shadow: 0 1px 2px rgba(0,0,0,.2); }
.switch:checked { background: var(--brand); } .switch:checked::after { inset-inline-start: 23px; }
.btn.danger { color: var(--bad); justify-self: center; }

/* for the rider, folded */
.af-extra-hd { display: flex; align-items: center; gap: 8px; width: 100%; border: 0; background: none; padding: 14px 2px; font: inherit; color: inherit; cursor: pointer; text-align: start; }
.af-extra-hd b { font-size: 15px; flex: none; }
.af-extra-hd small { font-size: 12px; color: var(--af-soft); flex: none; }
.af-extra-hd .sum { flex: 1; min-width: 0; font-size: 12.5px; color: var(--af-soft); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.af-extra-hd .fold { color: var(--af-soft); flex: none; transition: transform .15s; }
.af-extra.open .fold { transform: rotate(180deg); }
.af-extra.open .af-extra-hd { border-bottom: 1px solid var(--af-line); }
.af-extra.open .af-extra-hd + .af-row { border-top: 0; }

/* paste a message */
.af-paste { padding: 12px; display: grid; gap: 10px; }
.af-paste-hd { display: flex; align-items: center; gap: 8px; color: var(--af-soft); font-size: 14px; }
.af-paste-hd svg { flex: none; }
.af-paste-hd .grow { flex: 1; min-width: 0; }
.af-paste textarea { width: 100%; border: 1px solid var(--af-line); border-radius: 10px; padding: 10px 12px; font: inherit; font-size: 16px; background: #fff; resize: vertical; min-height: 84px; }
.af-paste-acts { display: flex; justify-content: flex-end; gap: 8px; }
.af-hollow { flex: none; height: 32px; padding: 0 16px; border-radius: 16px; border: 1px solid var(--brand); color: var(--brand); background: #fff; font: inherit; font-size: 14px; font-weight: 600; cursor: pointer; }
.af-hollow.plain { border-color: #cfc4b6; color: var(--af-ink); font-weight: 400; }
.af-hollow.fill { background: var(--brand); color: #fff; }
.af-hollow:disabled { opacity: .5; cursor: not-allowed; }
.af-hollow.fill:disabled { opacity: .8; }
.af-hollow .spin { display: inline-block; width: 12px; height: 12px; border-radius: 50%; border: 2px solid rgba(255, 255, 255, .45); border-top-color: #fff; margin-inline-end: 6px;
  vertical-align: -1px; animation: af-spin .8s linear infinite; }
@keyframes af-spin { to { transform: rotate(360deg); } }
.af-paste-miss { background: #fff6dc; color: #7a5200; border-radius: 9px; padding: 8px 10px; font-size: 12.5px; line-height: 1.5; }
.af-paste-again { justify-self: start; border: 0; background: none; padding: 0; font: inherit; font-size: 13px; color: var(--brand); cursor: pointer; }
.got.chk { background: #fff1cc; color: #8a5a00; }

.af-foot { flex: none; padding: 12px 12px calc(12px + env(safe-area-inset-bottom)); margin: 0 4px; }
.af-save { width: 100%; min-height: 52px; border: 0; border-radius: 26px; background: var(--brand); color: #fff; font-size: 17px; font-weight: 700; letter-spacing: .12em; cursor: pointer;
  box-shadow: 0 4px 12px color-mix(in srgb, var(--brand) 30%, transparent); }
.af-save:hover:not(:disabled) { background: var(--brand-dark); }
.af-save:disabled { opacity: .55; cursor: not-allowed; }
.af-save:focus-visible, .af-back:focus-visible, .af-place:focus-visible, .af-chips button:focus-visible, .af-extra-hd:focus-visible { outline: 2px solid var(--brand); outline-offset: 2px; }

/* said for a moment over everything, the map too */
.af-toast { position: absolute; left: 50%; bottom: calc(84px + env(safe-area-inset-bottom)); transform: translateX(-50%); z-index: 9; max-width: calc(100% - 32px); width: max-content;
  background: rgba(31, 35, 40, .92); color: #fff; font-size: 14px; padding: 9px 16px; border-radius: 10px; text-align: center; pointer-events: none; }
.af-toast.bad { background: rgba(120, 24, 16, .94); }
/* over the paste's result sheet: at the top, the places stay in sight */
.aform.sheeted .af-toast { bottom: auto; top: 64px; }

/* the map: over the form on a phone; on a wide screen it fills the box, the form over its left column */
.af-map { display: none; position: absolute; inset: 0; z-index: 3; background: #fff; }
.aform.picking .af-map { display: block; }
@media (min-width: 900px) {
  .aform.wide .af-map { display: block; z-index: 1; }
  .aform.wide .af-main { position: absolute; inset-block: 0; inset-inline-start: 0; width: 420px; z-index: 4; border-inline-end: 1px solid var(--af-line); }
  .aform.wide.picking .af-main { display: none; }
  .aform.wide .af-mini { display: none; }
  .aform.wide .af-mini + .af-card { margin-top: 0; }
  .aform.wide .af-body { padding-top: 12px; }
  .af-toast { left: 210px; max-width: 388px; }
  [dir="rtl"] .af-toast { left: auto; right: 210px; transform: translateX(50%); }
}
</style>

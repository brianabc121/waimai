<script setup lang="ts">
// Changing an order's details after it was placed (docs/ORDER_EDIT_DESIGN.md
// §5.2, mockup 01), in a popup in the middle of the screen with the change
// log as its second tab (docs/ORDER_EDIT_POPUP_DESIGN.md §2.2–§2.3): the card
// the store clicked shows its block alone (the place, the person, or the note
// and the time; brian 2026-12-21); opened without a card (dispatch, service
// and parcel orders) every block is there, the first open and the others one
// line each that open too, so several change in one save. Who to reach, the address, the note and the time, and why. What can
// no longer change is grey with the reason; what was changed is yellow with
// what it was. A new address in another delivery area, or any new address
// after the rider set off (at a fee staff type, GZ9), moves the money: the
// server works it out (POST …/details/quote) and the panel shows it under
// "the money moves" (§6, mockup 04); the page never works out money.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ApiError, get, post } from '../api'
import { money, t } from '../i18n'
import { amountMinor } from '../amountText'
import { currentRole, storeCountry } from '../session'
import { stableKey } from '../retry'
import { splitE164 } from '../phone'
import type { PhoneResult } from '../phone'
import { isPhoneCheck } from '../phoneMsg'
import { shopPhone } from '../phoneText'
import { joined } from '../maps'
import { keepsName } from '../place'
import { zoneAt } from '../manualAddress'
import { contactName } from '../addresses'
import { fieldName } from '../orderFields'
import { valueText, whyText } from '../orderEdit'
import type { EditPart } from '../orderEdit'
import type { EditQuote, Order, OrderEdit, Storefront, Zone } from '../types'
import type { Picked } from '../picked'
import AddrText from './AddrText.vue'
import ZoneTag from './ZoneTag.vue'
import PhoneInput from './PhoneInput.vue'
import PlaceDesk from './PlaceDesk.vue'
import MxIcon from './MxIcon.vue'
import OrderChangeLog from './OrderChangeLog.vue'

// focus: the block of the card clicked, shown alone (else all, the first open); tab: "log"
// opens the change log (only: its detail changes); off: why nothing can be
// changed here at all (no order.edit, the order is over), known before
// asking: the edit tab is grey and the log opens; canLog: order.view
const props = withDefaults(defineProps<{ order: Order; focus?: EditPart; tab?: 'edit' | 'log'; only?: boolean; off?: string; canLog?: boolean }>(),
  { focus: undefined, tab: 'edit', only: false, off: '', canLog: true })
const emit = defineEmits<{ close: []; saved: [o: Order] }>()
// the order as last read: the one opened, read again when a save says it changed since
const o = reactive({ ...props.order }) as Order
const editDirections = o.kind === 'parcel' || o.service_type === 'home'

const win = ref<OrderEdit | null>(null)
const error = ref('')
const busy = ref(false)
const tab = ref<'edit' | 'log'>(props.off || !props.tab ? 'log' : props.tab)
if (!props.canLog && tab.value === 'log' && !props.off) tab.value = 'edit'
onMounted(async () => {
  if (props.off) return
  try { win.value = await get<OrderEdit>(`/merchant/orders/${o.id}/details`) } catch (e) { error.value = (e as Error).message }
  opened.value = [solo.value ?? parts.value[0]]
})
const why = (f: string) => win.value?.fields[f] ?? ''
const open = (f: string) => !!win.value && !win.value.why && why(f) === ''

// the numbers are kept whole (+639171234567); a new one without its code is
// of the country of the number it replaces, else of the store's
const phoneNow = computed(() => o.contact_phone || o.customer_phone)
// a number without its code is one of the store's country: the store's page is only read for the map, so without it
// every store's was the Philippines' (review 21f1e0c F14-19)
const homeCountry = computed(() => shop.value?.branch.country_code || storeCountry())
const phoneCountry = computed(() => splitE164(phoneNow.value)?.country || homeCountry.value)
// both boxes sit in a v-for of the panel's parts: Vue keeps their refs as lists. The phone's was read as one box, so a
// number the server refused threw here, the panel stayed busy and nothing closed it (review 21f1e0c F14-1)
const phoneBox = ref<InstanceType<typeof PhoneInput>[]>([]), waBox = ref<InstanceType<typeof PhoneInput>[]>([])
const phoneRes = ref<PhoneResult | null>(null), waRes = ref<PhoneResult | null>(null)
const IM = ['wechat', 'telegram', 'line', 'whatsapp'] as const
type Im = typeof IM[number]
const im = (k: Im) => (o[`contact_${k}`] ?? '') as string

const now = () => ({
  customer_name: o.customer_name, phone: phoneNow.value,
  wechat: im('wechat'), telegram: im('telegram'), line: im('line'), whatsapp: im('whatsapp'),
  address_unit: o.address_unit, address_note: o.address_note, note: o.note, scheduled_for: o.scheduled_for ?? '',
})
const was = reactive(now())
const f = reactive({ ...was, reason: '', reason_note: '' })

// ---- the place ----
interface Place { line: string; lat: number | null; lng: number | null; placeName: string; placeId: string; pin: string; zone: Zone | null; picked: boolean }
const place = ref<Place | null>(null)
const mapZone = computed(() => !!win.value?.map_zone)
const zones = computed<Zone[]>(() => win.value?.zones ?? [])
// a store that picks the area from a list: the one picked for the new address
const zoneId = ref<number | null>(null)
const shop = ref<Storefront | null>(null)
const picking = ref(false)
async function readyMap() {
  const slug = currentRole()?.slug
  if (!shop.value && slug) shop.value = await get<Storefront>(`/stores/${slug}`).catch(() => null)
}
// "change the address": the line can be fixed where it is, or a new spot picked
function move() {
  place.value = { line: o.address_line, lat: o.dest_lat, lng: o.dest_lng, placeName: o.place_name ?? '', placeId: o.place_id ?? '', pin: '', zone: null, picked: false }
  zoneId.value = win.value?.zone_id ?? null
}
function keepPlace() {
  place.value = null
  feeText.value = ''
  feeAsk.value = ''
}
async function pickOnMap() {
  if (!place.value) move()
  await readyMap()
  picking.value = true
}
function picked(p: Picked) {
  picking.value = false
  const line = joined(p.name, p.address)
  place.value = { line, lat: p.lat, lng: p.lng, placeName: p.address && keepsName(line, p.name) ? p.name : '', placeId: p.place_id ?? '',
    pin: p.place_id ? 'google' : 'staff', zone: mapZone.value ? zoneAt(zones.value, [p.lat, p.lng]) : null, picked: true }
  if (p.unit && open('address_unit')) f.address_unit = p.unit
  // a new spot asks again whether a fee is typed
  if (!win.value?.fee_typed) feeAsk.value = ''
}
// ---- a parcel's pickup point (GZ11): another of the store's, no money ----
const hasPoint = computed(() => !!win.value && 'parcel_point' in win.value.fields)
const pointNow = computed(() => o.parcel?.point ?? null)
const pointId = ref<number | null>(pointNow.value?.id ?? null)
const points = computed(() => {
  const list = [...(win.value?.points ?? [])]
  const at = pointNow.value
  if (at && !list.some(p => p.id === at.id)) list.unshift(at)
  return list
})
const pointName = (id: number | null) => points.value.find(p => p.id === id)?.name ?? ''
const placeChanged = computed(() => !!place.value && (place.value.picked || place.value.line.trim() !== o.address_line ||
  (!mapZone.value && zoneId.value !== (win.value?.zone_id ?? null))))

// ---- the money of the new place (§6, GZ1–GZ9) ----
// feeAsk says why staff type the fee: the rider set off (GZ9), or the place
// is outside every area; set by the server's answer, never guessed here
const feeAsk = ref<'' | 'rider' | 'outside'>('')
const feeText = ref('')
const fee = computed(() => amountMinor(feeText.value))
const quote = ref<EditQuote | null>(null)
const quoteError = ref('')
const quoting = ref(false)
let asked = 0
function placeBody(): Record<string, unknown> {
  const p = place.value!
  const body: Record<string, unknown> = { address_line: p.line.trim(), lat: p.lat, lng: p.lng, pin_source: p.pin || undefined,
    place_name: keepsName(p.line, p.placeName) ? p.placeName : '', place_id: keepsName(p.line, p.placeName) ? p.placeId : '' }
  if (!mapZone.value && zoneId.value != null) body.zone_id = zoneId.value
  if (feeAsk.value && fee.value != null) body.delivery_fee = fee.value
  return body
}
async function askQuote() {
  const n = ++asked
  if (!placeChanged.value || !place.value?.line.trim()) { quote.value = null; quoteError.value = ''; return }
  if (feeAsk.value && fee.value == null) { quote.value = null; quoteError.value = ''; return }
  quoting.value = true
  try {
    const q = await post<EditQuote>(`/merchant/orders/${o.id}/details/quote`, { ...placeBody(), reason: 'call' })
    if (n !== asked) return
    quote.value = q; quoteError.value = ''
  } catch (e) {
    if (n !== asked) return
    quote.value = null
    const d = e instanceof ApiError ? (e.details ?? {}) as Record<string, unknown> : {}
    if (e instanceof ApiError && (e.code === 'FEE_REQUIRED' || (e.code === 'OUT_OF_ZONE' && d.fee_typed))) {
      feeAsk.value = e.code === 'FEE_REQUIRED' ? 'rider' : 'outside'
      quoteError.value = ''
    } else quoteError.value = problem(e)
  } finally {
    if (n === asked) quoting.value = false
  }
}
let timer: ReturnType<typeof setTimeout> | undefined
watch(() => [place.value?.line, place.value?.lat, place.value?.lng, place.value?.picked, zoneId.value, feeText.value, feeAsk.value], () => {
  clearTimeout(timer)
  timer = setTimeout(askQuote, 350)
})
// the rider set off: a new address takes a typed fee, said before it is asked
watch(placeChanged, ch => { if (ch && win.value?.fee_typed) feeAsk.value = 'rider' })
const cash = (v: number) => money(v, quote.value?.money?.currency || o.currency)
const moneyMoves = computed(() => {
  const m = quote.value?.money
  return !!m && (m.fee_from !== m.fee_to || m.total_from !== m.total_to)
})
const zoneName = (z: string) => z || t('oe.m.outside')
// the area's colour from the delivery map page (docs/MAP_ZONES_DESIGN.md §11)
const zoneTint = computed(() => zones.value.find(z => z.id === win.value?.zone_id)?.color ?? o.zone_color)

// ---- what changed ----
const changes = computed(() => {
  const out: { field: string; from: string; to: string }[] = []
  const add = (field: string, from: string, to: string) => { if (from.trim() !== to.trim()) out.push({ field, from, to: to.trim() }) }
  add('customer_name', was.customer_name, f.customer_name)
  if (f.phone.trim() !== was.phone.trim()) out.push({ field: 'contact_phone', from: phoneNow.value, to: f.phone.trim() })
  for (const k of IM) add('contact_' + k, was[k], f[k])
  if (placeChanged.value) out.push({ field: 'address_line', from: o.address_line, to: place.value!.line.trim() })
  add('address_unit', was.address_unit, f.address_unit)
  if (editDirections) add('address_note', was.address_note, f.address_note)
  if (hasPoint.value && pointId.value !== (pointNow.value?.id ?? null)) out.push({ field: 'parcel_point', from: pointNow.value?.name ?? '', to: pointName(pointId.value) })
  add('note', was.note, f.note)
  if (f.scheduled_for !== was.scheduled_for) out.push({ field: 'scheduled_for', from: was.scheduled_for, to: f.scheduled_for })
  return out
})
const changed = (field: string) => changes.value.some(c => c.field === field)
const slots = computed(() => {
  const list = [...(win.value?.slots ?? [])]
  if (was.scheduled_for && !list.includes(was.scheduled_for)) list.unshift(was.scheduled_for)
  return list
})

// who hears of it (§5.3)
const rider = computed(() => o.delivery && ['assigned', 'picked_up', 'arrived'].includes(o.delivery.status) ? o.delivery : null)
const told = computed(() => {
  const parts: string[] = []
  if (rider.value) parts.push(rider.value.rider_name ? t('oe.tell.rider', { name: rider.value.rider_name }) : t('oe.tell.rider_any'))
  parts.push(t('oe.tell.customer'))
  if (changed('note')) parts.push(t('oe.tell.kitchen'))
  return parts.join('；')
})

const key = stableKey()
// a new place is saved once the server has worked out what it does
const placeReady = computed(() => !placeChanged.value || (!!quote.value && !quoting.value && !quoteError.value && (!feeAsk.value || fee.value != null)))
const canSave = computed(() => !busy.value && changes.value.length > 0 && !(changed('contact_phone') && phoneRes.value?.error) && !(changed('contact_whatsapp') && waRes.value?.error) && !!f.reason && (f.reason !== 'other' || !!f.reason_note.trim()) && placeReady.value)
async function save() {
  if (!canSave.value) return
  const body: Record<string, unknown> = { expected_version: o.version, reason: f.reason, reason_note: f.reason_note.trim() }
  for (const c of changes.value) {
    if (c.field === 'address_line') {
      Object.assign(body, placeBody())
      // the amount staff saw: another one now is refused (QUOTE_CHANGED)
      if (quote.value?.money) body.expected_total = quote.value.money.total_to
    } else if (c.field === 'parcel_point') body.point_id = pointId.value
    else body[c.field] = c.to
  }
  busy.value = true; error.value = ''
  try {
    const r = await post<Order>(`/merchant/orders/${o.id}/details`, body, { 'Idempotency-Key': key.for(body) })
    key.done()
    emit('saved', r)
  } catch (e) {
    error.value = problem(e)
    if (e instanceof ApiError && e.code === 'VERSION_CONFLICT') await again().catch(x => { error.value = (x as Error).message })
  } finally {
    // whatever came of it, the panel can be closed and saved again
    busy.value = false
  }
}
// The order changed since it was opened here: the rider set off, a colleague
// edited it. It is read again, and what staff typed stays, but for what can
// no longer change. The panel used to say the order was read again while it
// kept the old one: every save after that was refused too, until it was
// closed and all of it typed once more.
async function again() {
  const [order, w] = await Promise.all([get<Order>(`/merchant/orders/${o.id}`), get<OrderEdit>(`/merchant/orders/${o.id}/details`)])
  const before = { ...was }, point = pointNow.value?.id ?? null, moved = placeChanged.value
  const ownArea = zoneId.value !== (win.value?.zone_id ?? null)
  for (const k of Object.keys(o) as (keyof Order)[]) if (!(k in order)) delete o[k]
  Object.assign(o, order)
  win.value = w
  Object.assign(was, now())
  const fieldOf = (k: string) => k === 'phone' || (IM as readonly string[]).includes(k) ? 'contact_' + k : k
  for (const k of Object.keys(before) as (keyof typeof before)[]) {
    if (f[k].trim() === before[k].trim() || !open(fieldOf(k))) f[k] = was[k]
  }
  if (pointId.value === point || !open('parcel_point')) pointId.value = pointNow.value?.id ?? null
  if (!moved || !open('address_line')) keepPlace()
  else {
    // Only the line typed here, or the area picked here, is staff's: the spot
    // and the area are the order's as they are now. With the old ones the
    // next save moved it back from where a colleague had put it, and its fee
    // with it (review bea0966 F14-1).
    if (!place.value!.picked) Object.assign(place.value!, { lat: o.dest_lat, lng: o.dest_lng, placeName: o.place_name ?? '', placeId: o.place_id ?? '' })
    if (!ownArea) zoneId.value = w.zone_id ?? null
    // the money of the new place, worked out for the order as it is now: a
    // fee is typed only while the server takes one (F14-2)
    feeAsk.value = w.fee_typed ? 'rider' : ''
    await askQuote()
  }
}
function problem(e: unknown): string {
  if (!(e instanceof ApiError)) return (e as Error).message
  const d = (e.details ?? {}) as Record<string, string>
  // said beside the number: its block has to be open (review d70f746 F14-6)
  if (isPhoneCheck(e.code)) { if (!isOpen('contact')) toggle('contact'); (d.field === 'contact_whatsapp' ? waBox.value[0] : phoneBox.value[0])?.showError(e.code, e.details); return '' }
  switch (e.code) {
    case 'VERSION_CONFLICT': return t('conflict')
    case 'OUT_OF_ZONE': return t('oe.out_of_zone')
    case 'FEE_REQUIRED': return t('oe.m.fee_required')
    case 'SET_TOTAL': return t('oe.m.set_total')
    case 'COLLECTED': return t('oe.m.collected')
    case 'QUOTE_CHANGED': void askQuote(); return t('oe.m.quote_changed')
    case 'EDIT_CLOSED': return d.field ? `${fieldName(d.field)}: ${whyText(o, d.field, d.why ?? '')}` : whyText(o, '', d.why ?? '')
    default: return e.message
  }
}
const memberNo = o.member_no ? String(o.member_no).padStart(6, '0') : ''
const delivers = o.service_type === 'delivery' || o.service_type === 'home'
// a home visit's place is where the person goes, its fee the fee for coming
const visit = o.kind === 'service'
const nameOf = (f: string) => visit && f === 'address_line' ? t('oe.home.address') : fieldName(f)

// ---- the blocks (docs/ORDER_EDIT_POPUP_DESIGN.md §2.2) ----
// in the order of the cards: the place, the person, the note and the time
const parts = computed<EditPart[]>(() => [...(delivers || hasPoint.value ? ['place' as const] : []), 'contact' as const,
  ...(o.kind !== 'parcel' ? ['order' as const] : [])])
// the card clicked: its block alone, always open (brian 2026-12-21)
const solo = computed<EditPart | null>(() => props.focus && parts.value.includes(props.focus) ? props.focus : null)
const shown = computed<EditPart[]>(() => solo.value ? [solo.value] : parts.value)
const opened = ref<EditPart[]>([])
const isOpen = (p: EditPart) => opened.value.includes(p)
function toggle(p: EditPart) {
  opened.value = isOpen(p) ? opened.value.filter(x => x !== p) : [...opened.value, p]
}
const partFields = (p: EditPart): string[] => {
  switch (p) {
    case 'place': return [
      ...(delivers ? ['address_line', 'address_unit'] : []),
      ...(delivers && editDirections ? ['address_note'] : []),
      ...(hasPoint.value ? ['parcel_point'] : []),
    ]
    case 'contact': return ['customer_name', 'contact_phone', ...IM.filter(k => win.value?.contact_fields.includes(k)).map(k => 'contact_' + k)]
    default: return ['note', ...(o.kind !== 'service' ? ['scheduled_for'] : [])]
  }
}
// a block that cannot change at all says why on its line
const partWhy = (p: EditPart) => {
  const fs = partFields(p)
  return fs.length && fs.every(f => why(f) !== '') ? whyText(o, fs[0], why(fs[0])) : ''
}
const partName = (p: EditPart) => p === 'place' ? (!delivers ? fieldName('parcel_point') : visit ? t('oe.home.address') : t('oe.part.place'))
  : p === 'contact' ? t('oe.part.contact') : t(o.kind === 'service' ? 'oe.part.note' : 'oe.part.order')
const partChanged = (p: EditPart) => partFields(p).some(f => changed(f))
// what a closed block holds now, as edited
const partValue = (p: EditPart) => {
  if (p === 'place') {
    if (!delivers) return pointName(pointId.value)
    return [place.value?.line.trim() || o.address_line, f.address_unit.trim()].filter(Boolean).join(' · ')
  }
  if (p === 'contact') return [f.customer_name.trim(), f.phone.trim() ? shopPhone(f.phone.trim()) : '', memberNo ? t('oe.member', { n: memberNo }) : ''].filter(Boolean).join(' · ')
  return [f.note.trim() || t('oe.no_note'), o.kind !== 'service' ? valueText('scheduled_for', f.scheduled_for, o.timezone) : ''].filter(Boolean).join(' · ')
}
const partIcon = (p: EditPart) => p === 'place' ? 'pin' : p === 'contact' ? 'user' : 'note'
const close = () => { if (!busy.value) emit('close') }
</script>

<template>
  <div class="sheet-mask oe-mask" @click.self="close">
    <div class="sheet oe" role="dialog" aria-modal="true" aria-labelledby="oe-title" data-testid="oe-panel">
      <div class="oe-head">
        <b id="oe-title" class="grow">{{ t('oe.title') }} <span>· {{ o.public_no }}</span></b>
        <button type="button" class="oe-x" :disabled="busy" :aria-label="t('oe.x')" data-testid="oe-close" @click="close">×</button>
      </div>
      <div class="oe-tabs" role="tablist">
        <button type="button" role="tab" :aria-selected="tab === 'edit'" :class="{ on: tab === 'edit', off: !!off }" :disabled="!!off"
          data-testid="oe-tab-edit" @click="tab = 'edit'"><MxIcon v-if="off" name="lock" :size="13" />{{ t('oe.tab.edit') }}<small v-if="off">{{ t('oe.tab.off') }}</small></button>
        <button v-if="canLog" type="button" role="tab" :aria-selected="tab === 'log'" :class="{ on: tab === 'log' }" data-testid="oe-tab-log"
          @click="tab = 'log'">{{ t('oe.log') }}<span v-if="o.changed?.count" class="oe-n">{{ o.changed.count }}</span></button>
      </div>

      <!-- the change log (§2.3) -->
      <div v-if="tab === 'log'" class="sheet-body oe-body">
        <div v-if="off" class="oe-off" data-testid="oe-off"><MxIcon name="lock" :size="14" />{{ whyText(o, '', off) }}</div>
        <OrderChangeLog :order-id="o.id" :version="o.version" :timezone="o.timezone" :currency="o.currency" :only="only" />
      </div>

      <template v-else>
        <div class="sheet-body oe-body">
          <div v-if="win?.why" class="banner warn" data-testid="oe-closed">{{ whyText(o, '', win.why) }}</div>
          <template v-if="win && !win.why">
            <!-- a block for each card: the one clicked is open, the others one line (§2.2) -->
            <section v-for="pt in shown" :key="pt" class="oe-part" :class="{ open: isOpen(pt), chg: partChanged(pt), solo: !!solo }" :data-part="pt" :data-testid="'oe-part-' + pt">
              <!-- from a card: that block alone, its title and nothing to fold (brian 2026-12-21) -->
              <div v-if="solo" class="oe-part-head" :data-testid="'oe-part-' + pt + '-head'">
                <MxIcon :name="partIcon(pt)" :size="15" /><b>{{ partName(pt) }}</b>
                <ZoneTag v-if="pt === 'place' && delivers && win.zone_name" :name="win.zone_name" :color="zoneTint" />
              </div>
              <button v-else type="button" class="oe-part-head" :aria-expanded="isOpen(pt)" :data-testid="'oe-part-' + pt + '-head'" @click="toggle(pt)">
                <MxIcon :name="partIcon(pt)" :size="15" /><b>{{ partName(pt) }}</b>
                <ZoneTag v-if="pt === 'place' && delivers && win.zone_name" :name="win.zone_name" :color="zoneTint" />
                <template v-if="isOpen(pt)"><span class="grow"></span><MxIcon name="up" :size="14" /></template>
                <template v-else>
                  <span class="oe-part-val">{{ partValue(pt) }}</span>
                  <span v-if="partWhy(pt)" class="oe-part-why">{{ partWhy(pt) }}</span>
                  <span v-else class="oe-part-go">{{ t('oe.go') }}</span>
                </template>
              </button>
              <div v-show="isOpen(pt)" class="oe-part-body">
                <!-- who to reach -->
                <template v-if="pt === 'contact'">
                  <label class="field" :class="{ chg: changed('customer_name') }"><span>{{ fieldName('customer_name') }}<i v-if="changed('customer_name')">{{ t('oe.was', { s: valueText('customer_name', was.customer_name) }) }}</i></span>
                    <input v-model="f.customer_name" maxlength="80" :disabled="!open('customer_name')" data-testid="oe-name" />
                    <small v-if="why('customer_name')" class="muted">{{ whyText(o, 'customer_name', why('customer_name')) }}</small></label>
                  <!-- a div, as WhatsApp's: in a label a tap on the field's name opened the list of countries (F14-12) -->
                  <div class="field" :class="{ chg: changed('contact_phone') }"><span>{{ fieldName('contact_phone') }}<i v-if="changed('contact_phone')">{{ t('oe.was', { s: phoneNow }) }}</i></span>
                    <PhoneInput ref="phoneBox" v-model="f.phone" class="oe-phone" required :country="phoneCountry" :first="homeCountry" :label="fieldName('contact_phone')"
                      :disabled="!open('contact_phone')" testid="oe-phone" @result="r => phoneRes = r" />
                    <small v-if="why('contact_phone')" class="muted">{{ whyText(o, 'contact_phone', why('contact_phone')) }}</small></div>
                  <component :is="k === 'whatsapp' ? 'div' : 'label'" v-for="k in IM.filter(k => win!.contact_fields.includes(k))" :key="k" class="field" :class="{ chg: changed('contact_' + k) }">
                    <span>{{ fieldName('contact_' + k) }}<i v-if="changed('contact_' + k)">{{ t('oe.was', { s: valueText('x', was[k]) }) }}</i></span>
                    <PhoneInput v-if="k === 'whatsapp'" ref="waBox" v-model="f.whatsapp" class="oe-phone" use="whatsapp" :country="phoneCountry" :first="homeCountry"
                      :label="fieldName('contact_whatsapp')" :disabled="!open('contact_whatsapp')" testid="oe-whatsapp" @result="r => waRes = r" />
                    <input v-else v-model="f[k]" maxlength="100" :disabled="!open('contact_' + k)" :data-testid="'oe-' + k" /></component>
                  <div class="small muted" data-testid="oe-account">{{ t('oe.account', { s: [o.customer_phone || contactName(o), memberNo ? t('oe.member', { n: memberNo }) : ''].filter(Boolean).join(' · ') }) }}</div>
                </template>
                <!-- where to; a parcel's pickup point -->
                <template v-else-if="pt === 'place'">
                  <template v-if="delivers">
                    <div class="field" :class="{ chg: placeChanged }">
                      <span>{{ nameOf('address_line') }}
                        <i v-if="placeChanged">{{ t('oe.was', { s: o.address_line }) }}</i></span>
                      <div v-if="!place" class="row between wrap" style="gap:8px">
                        <AddrText :o="o" />
                        <button v-if="open('address_line')" type="button" class="btn small" data-testid="oe-move" @click="move">{{ t('oe.move') }}</button>
                      </div>
                      <template v-else>
                        <textarea v-model="place.line" rows="2" maxlength="300" data-testid="oe-line"></textarea>
                        <div class="row wrap" style="gap:8px;margin-top:6px">
                          <button v-if="mapZone || o.dest_lat != null" type="button" class="btn small" data-testid="oe-map" @click="pickOnMap">📍 {{ t('oe.map') }}</button>
                          <select v-if="!mapZone && zones.length" v-model="zoneId" class="oe-zone-pick" data-testid="oe-zone-pick">
                            <option :value="null" disabled>{{ t('oe.m.pick_zone') }}</option>
                            <option v-for="z in zones" :key="z.id" :value="z.id">{{ z.name }} · {{ money(z.fee, o.currency) }}</option>
                          </select>
                          <button type="button" class="btn link small" data-testid="oe-move-undo" @click="keepPlace">{{ t('oe.move_undo') }}</button>
                        </div>
                      </template>
                      <small v-if="why('address_line')" class="muted" data-testid="oe-why-address">{{ whyText(o, 'address_line', why('address_line')) }}</small>
                      <small v-else-if="win.fee_typed" class="muted" data-testid="oe-fee-hint">{{ t('oe.m.rider_hint') }}</small>
                      <small v-else-if="win.zone_name" class="muted">{{ t(visit ? 'oe.m.zone_hint_home' : 'oe.m.zone_hint', { zone: win.zone_name }) }}</small>
                    </div>
                    <!-- the money of the new place (§6, mockup 04) -->
                    <div v-if="placeChanged" class="oe-money" data-testid="oe-money">
                      <label v-if="feeAsk" class="field oe-fee" data-testid="oe-fee">
                        <span>{{ t('oe.m.fee_typed') }}</span>
                        <input v-model="feeText" inputmode="decimal" maxlength="12" :placeholder="t('oe.m.fee_was', { s: money(win.delivery_fee, o.currency) })" data-testid="oe-fee-input" />
                        <small class="muted">{{ feeAsk === 'rider' ? t('oe.m.fee_why_rider') : t('oe.m.fee_why_outside') }}</small>
                      </label>
                      <div v-if="quoteError" class="banner bad small" data-testid="oe-money-error">{{ quoteError }}</div>
                      <div v-else-if="quoting && !quote" class="small muted">…</div>
                      <template v-else-if="quote?.money">
                        <b class="oe-m-head">{{ moneyMoves ? t('oe.m.head') : t('oe.m.same') }}</b>
                        <div v-if="quote.money.zone_from !== quote.money.zone_to" class="oe-m-row" data-testid="oe-m-zone"><span>{{ t('oe.m.zone') }}</span>
                          <span><s class="muted">{{ zoneName(quote.money.zone_from) }}</s> → <b>{{ zoneName(quote.money.zone_to) }}</b></span></div>
                        <template v-if="moneyMoves">
                          <div class="oe-m-row" data-testid="oe-m-fee"><span>{{ t(visit ? 'oe.m.fee_home' : 'oe.m.fee') }}<em v-if="quote.money.fee_typed">{{ t('oe.m.typed') }}</em></span>
                            <span><s class="muted">{{ cash(quote.money.fee_from) }}</s> → <b>{{ cash(quote.money.fee_to) }}</b></span></div>
                          <div v-if="quote.money.fee_off_from || quote.money.fee_off_to" class="oe-m-row" data-testid="oe-m-off"><span>{{ t('oe.m.fee_off') }}</span>
                            <span><s class="muted">−{{ cash(quote.money.fee_off_from) }}</s> → <b>−{{ cash(quote.money.fee_off_to) }}</b></span></div>
                          <div class="oe-m-row big" data-testid="oe-m-total"><span>{{ t('oe.m.total') }}</span>
                            <span><s class="muted">{{ cash(quote.money.total_from) }}</s> → <b>{{ cash(quote.money.total_to) }}</b></span></div>
                          <div v-if="quote.money.collect_from !== quote.money.collect_to" class="oe-m-row" data-testid="oe-m-collect"><span>{{ t(visit ? 'oe.m.collect_home' : 'oe.m.collect') }}</span>
                            <span><s class="muted">{{ cash(quote.money.collect_from) }}</s> → <b>{{ cash(quote.money.collect_to) }}</b></span></div>
                          <div v-if="quote.money.credit_back > 0" class="oe-m-row" data-testid="oe-m-credit"><span>{{ t('oe.m.credit_back') }}</span><b>{{ cash(quote.money.credit_back) }}</b></div>
                          <div v-if="quote.money.overpaid_to > quote.money.overpaid_from" class="oe-m-row warn" data-testid="oe-m-over"><span>{{ t('oe.m.overpaid') }}</span><b>{{ cash(quote.money.overpaid_to - quote.money.overpaid_from) }}</b></div>
                          <div v-if="(quote.money.courier_over_to ?? 0) > (quote.money.courier_over_from ?? 0)" class="oe-m-row warn" data-testid="oe-m-courier-over"><span>{{ t('oe.m.courier_over') }}</span><b>{{ cash((quote.money.courier_over_to ?? 0) - (quote.money.courier_over_from ?? 0)) }}</b></div>
                        </template>
                        <div v-if="quote.money.short > 0" class="small" style="color:var(--warn)" data-testid="oe-m-short">{{ t('oe.m.short', { min: cash(quote.money.min_order), short: cash(quote.money.short) }) }}</div>
                      </template>
                    </div>
                    <label class="field" :class="{ chg: changed('address_unit') }"><span>{{ fieldName('address_unit') }}<i v-if="changed('address_unit')">{{ t('oe.was', { s: valueText('x', was.address_unit) }) }}</i></span>
                      <input v-model="f.address_unit" maxlength="100" :disabled="!open('address_unit')" data-testid="oe-unit" />
                      <small v-if="why('address_unit')" class="muted">{{ whyText(o, 'address_unit', why('address_unit')) }}</small></label>
                    <label v-if="editDirections" class="field" :class="{ chg: changed('address_note') }"><span>{{ fieldName('address_note') }}<i v-if="changed('address_note')">{{ t('oe.was', { s: valueText('x', was.address_note) }) }}</i></span>
                      <input v-model="f.address_note" maxlength="300" :disabled="!open('address_note')" data-testid="oe-way" />
                      <small v-if="why('address_note')" class="muted">{{ whyText(o, 'address_note', why('address_note')) }}</small></label>
                  </template>
                  <template v-if="hasPoint">
                    <label class="field" :class="{ chg: changed('parcel_point') }"><span>{{ fieldName('parcel_point') }}<i v-if="changed('parcel_point')">{{ t('oe.was', { s: valueText('x', pointNow?.name ?? '') }) }}</i></span>
                      <select v-model="pointId" :disabled="!open('parcel_point')" data-testid="oe-point">
                        <option v-for="p in points" :key="p.id" :value="p.id">{{ p.name }}<template v-if="p.address"> · {{ p.address }}</template></option>
                      </select>
                      <small v-if="why('parcel_point')" class="muted" data-testid="oe-why-point">{{ whyText(o, 'parcel_point', why('parcel_point')) }}</small></label>
                  </template>
                </template>
                <!-- the order: a parcel keeps its note and has no time -->
                <template v-else>
                  <label class="field" :class="{ chg: changed('note') }"><span>{{ fieldName('note') }}<i v-if="changed('note')">{{ t('oe.was', { s: valueText('note', was.note) }) }}</i></span>
                    <textarea v-model="f.note" rows="2" maxlength="300" :disabled="!open('note')" data-testid="oe-note"></textarea>
                    <small v-if="why('note')" class="muted">{{ whyText(o, 'note', why('note')) }}</small></label>
                  <label v-if="o.kind !== 'service'" class="field" :class="{ chg: changed('scheduled_for') }"><span>{{ fieldName('scheduled_for') }}<i v-if="changed('scheduled_for')">{{ t('oe.was', { s: valueText('scheduled_for', was.scheduled_for, o.timezone) }) }}</i></span>
                    <select v-model="f.scheduled_for" :disabled="!open('scheduled_for')" data-testid="oe-time">
                      <option value="">{{ t('oe.asap') }}</option>
                      <option v-for="s in slots" :key="s" :value="s">{{ t('oe.at') }} {{ valueText('scheduled_for', s, o.timezone) }}</option>
                    </select>
                    <small v-if="why('scheduled_for')" class="muted">{{ whyText(o, 'scheduled_for', why('scheduled_for')) }}</small></label>
                </template>
              </div>
            </section>

            <!-- why -->
            <section class="oe-why">
              <b>{{ t('oe.sec.why') }}</b>
              <div class="ox-chips" data-testid="oe-reasons">
                <button v-for="r in win.reasons" :key="r" type="button" :class="{ on: f.reason === r }" :data-reason="r" @click="f.reason = r">{{ t('oe.r.' + r) }}</button>
              </div>
              <input v-if="f.reason === 'other'" v-model="f.reason_note" maxlength="200" :placeholder="t('oe.r.note')" data-testid="oe-reason-note" />
            </section>
          </template>
          <div v-else-if="!win && !error" class="muted">…</div>
          <div v-if="error" class="banner bad" data-testid="oe-error">{{ error }}</div>
        </div>
        <div v-if="win && !win.why" class="sheet-foot oe-foot" data-testid="oe-sum">
          <b>{{ !changes.length ? t('oe.sum_none') : moneyMoves ? t('oe.sum_money', { n: changes.length, s: cash(quote!.money!.total_to) }) : t('oe.sum', { n: changes.length }) }}</b>
          <div v-for="c in changes" :key="c.field" class="small">{{ nameOf(c.field) }}: <s class="muted">{{ valueText(c.field, c.from, o.timezone) }}</s> → <b>{{ valueText(c.field, c.to, o.timezone) }}</b></div>
          <div v-if="changes.length" class="small muted">{{ t('oe.tell', { s: told }) }}</div>
          <div v-if="changes.length && !f.reason" class="small" style="color:var(--warn)">{{ t('oe.r.pick') }}</div>
          <div class="oe-btns"><button type="button" class="btn" :disabled="busy" data-testid="oe-cancel" @click="close">{{ t('oe.cancel') }}</button>
          <button class="btn primary grow" :disabled="!canSave" data-testid="oe-save" @click="save">{{ t('save') }}</button></div>
        </div>
      </template>
    </div>
    <div v-if="picking" class="oe-picker">
      <PlaceDesk :slug="currentRole()?.slug" :currency="o.currency" :start="o.dest_lat != null && o.dest_lng != null ? { lat: o.dest_lat, lng: o.dest_lng } : null"
        :query="place?.line ?? ''" :zones="mapZone ? zones : undefined" keepable
        :shop="shop?.branch.lat != null && shop?.branch.lng != null ? { lat: shop.branch.lat, lng: shop.branch.lng, name: shop.branch.name, country: shop.branch.country_code } : null"
        @done="picked" @close="picking = false" />
    </div>
  </div>
</template>

<style scoped>
/* the popup (docs/ORDER_EDIT_POPUP_DESIGN.md §2.2): 600 wide in the middle, over the order's details; the whole screen on a phone */
.oe-mask { z-index: 60; }
.sheet.oe { --oe-accent: #953c27; --oe-line: #ebe2d7; --oe-muted: #7a6c62; max-width: 600px; max-height: calc(100dvh - 48px); overflow: hidden; }
.oe-head { flex: none; display: flex; align-items: center; gap: 10px; padding: 14px 18px 0; }
.oe-head b { font-size: 16.5px; font-weight: 800; }
.oe-head b span { color: var(--oe-muted); font-weight: 650; }
.oe-x { flex: none; width: 32px; height: 32px; border: 1px solid var(--oe-line); border-radius: 8px; background: #fff; font-size: 20px; line-height: 1; color: #2b211c; cursor: pointer; }
.oe-tabs { flex: none; display: flex; gap: 22px; padding: 0 18px; margin-top: 6px; border-bottom: 1px solid var(--oe-line); }
.oe-tabs button { display: inline-flex; align-items: center; gap: 6px; padding: 8px 0 9px; margin-bottom: -1px; border: 0; border-bottom: 2.5px solid transparent;
  background: none; font: inherit; font-size: 14px; font-weight: 700; color: var(--oe-muted); cursor: pointer; }
.oe-tabs button.on { color: var(--oe-accent); border-bottom-color: var(--oe-accent); }
.oe-tabs button.off { color: #b8aca2; cursor: default; }
.oe-tabs small { font-size: 11.5px; font-weight: 600; }
.oe-n { font-size: 11.5px; font-weight: 800; color: #92400e; background: #fff8db; border-radius: 9px; padding: 0 6px; line-height: 18px; }
.oe-body { flex: 1 1 auto; min-height: 0; display: flex; flex-direction: column; gap: 10px; padding: 12px 18px 14px; }
.oe-off { display: flex; align-items: center; gap: 8px; padding: 9px 12px; font-size: 13px; color: #5b4e45; background: #f6f3ef; border: 1px solid #e5ddd3; border-radius: 9px; }
.oe-part { flex: none; border: 1px solid var(--oe-line); border-radius: 11px; background: #fff; }
.oe-part.open { border-color: #e3cfc4; box-shadow: 0 0 0 3px rgba(149, 60, 39, .07); }
.oe-part-head { width: 100%; display: flex; align-items: center; gap: 8px; padding: 10px 12px; border: 0; background: none; font: inherit; font-size: 14px;
  color: inherit; text-align: start; cursor: pointer; border-radius: 11px; }
.oe-part-head > svg { color: #8a7b70; }
.oe-part-head b { font-weight: 800; white-space: nowrap; }
.oe-part.open .oe-part-head { border-bottom: 1px solid #f1ebe3; border-radius: 11px 11px 0 0; }
.oe-part-val { flex: 1; min-width: 0; color: var(--oe-muted); font-size: 12.5px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.oe-part.chg:not(.open) .oe-part-val { color: #92400e; }
.oe-part-go { color: var(--oe-accent); font-weight: 700; font-size: 12.5px; white-space: nowrap; }
.oe-part-why { color: #a89a8e; font-size: 12px; white-space: nowrap; }
.oe-part-body { display: grid; gap: 9px; padding: 10px 12px 12px; }
.oe-part-body .field { margin: 0; }
/* from a card: one block, nothing to fold */
.oe-part.solo.open { border-color: var(--oe-line); box-shadow: none; }
.oe-part.solo .oe-part-head { cursor: default; }
.oe-why { flex: none; display: grid; gap: 7px; }
.oe-why b { font-size: 13.5px; }
.oe-foot { flex: none; display: grid; gap: 4px; padding: 11px 18px 14px; background: #fbf8f4; }
.oe-btns { display: flex; gap: 8px; margin-top: 7px; }
.oe-btns .btn { min-height: 38px; }
.oe-btns .btn.primary { background: var(--oe-accent); border-color: var(--oe-accent); color: #fff8f2; }
.oe-btns .btn.primary:disabled { opacity: .45; }
@media (min-width: 768px) {
  .sheet.oe { width: 600px; }
}
@media (max-width: 575px) {
  .oe-mask { align-items: stretch; padding: 0; }
  .sheet.oe { max-width: none; max-height: none; height: 100%; border-radius: 0; }
  .oe-head { padding-top: calc(10px + env(safe-area-inset-top)); }
  .oe-body { padding: 10px 14px; }
  .oe-tabs { padding: 0 14px; }
  .oe-foot { padding: 10px 14px calc(14px + env(safe-area-inset-bottom)); }
}
.field > span i { font-style: normal; font-size: 12px; color: #92400e; margin-inline-start: 8px; }
.field.chg input, .field.chg textarea, .field.chg select { background: #fff8db; border-color: #e5b93c; }
.field.chg > div:first-of-type { background: #fff8db; }
.field small { display: block; margin-top: 3px; }
.field.chg .oe-phone :deep(.pi-row) { background: #fff8db; border-color: #e5b93c; }
.oe-phone :deep(.pi-row input) { border: 0; background: none; padding: 0; }
.oe-picker { position: fixed; inset: 0; z-index: 70; background: #fff; }
.oe-zone-pick { width: auto; min-width: 160px; }
.oe-money { border: 1px solid #e5b93c; background: #fffbeb; border-radius: 8px; padding: 10px 12px; display: flex; flex-direction: column; gap: 6px; }
.oe-m-head { font-size: 13px; color: #92400e; }
.oe-m-row { display: flex; justify-content: space-between; gap: 12px; font-size: 13px; }
.oe-m-row em { font-style: normal; font-size: 11px; color: #92400e; margin-inline-start: 6px; }
.oe-m-row.big { font-size: 15px; }
.oe-m-row.warn b { color: var(--bad, #b91c1c); }
.oe-fee input { max-width: 160px; }
</style>

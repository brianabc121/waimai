<script setup lang="ts">
// Changing an order's details after it was placed (docs/ORDER_EDIT_DESIGN.md
// §5.2, mockup 01): who to reach, the address, the note and the time, and
// why. What can no longer change is grey with the reason; what was changed is
// yellow with what it was. A new address in another delivery area, or any
// new address after the rider set off (at a fee staff type, GZ9), moves the
// money: the server works it out (POST …/details/quote) and the panel shows
// it under "the money moves" (§6, mockup 04); the page never works out money.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ApiError, get, post } from '../api'
import { money, t } from '../i18n'
import { amountMinor } from '../amountText'
import { currentRole } from '../session'
import { stableKey } from '../retry'
import { splitE164 } from '../phone'
import type { PhoneResult } from '../phone'
import { isPhoneCheck } from '../phoneMsg'
import { joined } from '../maps'
import { keepsName } from '../place'
import { zoneAt } from '../manualAddress'
import { contactName } from '../addresses'
import { fieldName } from '../orderFields'
import { valueText, whyText } from '../orderEdit'
import type { EditQuote, Order, OrderEdit, Storefront, Zone } from '../types'
import type { Picked } from '../picked'
import AddrText from './AddrText.vue'
import ZoneTag from './ZoneTag.vue'
import PhoneInput from './PhoneInput.vue'
import PlaceDesk from './PlaceDesk.vue'

const props = defineProps<{ order: Order }>()
const emit = defineEmits<{ close: []; saved: [o: Order] }>()
const o = props.order

const win = ref<OrderEdit | null>(null)
const error = ref('')
const busy = ref(false)
onMounted(async () => {
  try { win.value = await get<OrderEdit>(`/merchant/orders/${o.id}/details`) } catch (e) { error.value = (e as Error).message }
})
const why = (f: string) => win.value?.fields[f] ?? ''
const open = (f: string) => !!win.value && !win.value.why && why(f) === ''

// the numbers are kept whole (+639171234567); a new one without its code is
// of the country of the number it replaces, else of the store's
const phoneNow = o.contact_phone || o.customer_phone
const phoneCountry = computed(() => splitE164(phoneNow)?.country || shop.value?.branch.country_code || 'PH')
const phoneBox = ref<InstanceType<typeof PhoneInput> | null>(null), waBox = ref<InstanceType<typeof PhoneInput>[]>([])
const phoneRes = ref<PhoneResult | null>(null), waRes = ref<PhoneResult | null>(null)
const IM = ['wechat', 'telegram', 'line', 'whatsapp'] as const
type Im = typeof IM[number]
const im = (k: Im) => (o[`contact_${k}`] ?? '') as string

const was = {
  customer_name: o.customer_name, phone: phoneNow,
  wechat: im('wechat'), telegram: im('telegram'), line: im('line'), whatsapp: im('whatsapp'),
  address_unit: o.address_unit, address_note: o.address_note, note: o.note, scheduled_for: o.scheduled_for ?? '',
}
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
const pointNow = o.parcel?.point ?? null
const pointId = ref<number | null>(pointNow?.id ?? null)
const points = computed(() => {
  const list = [...(win.value?.points ?? [])]
  if (pointNow && !list.some(p => p.id === pointNow.id)) list.unshift(pointNow)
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
  if (f.phone.trim() !== was.phone.trim()) out.push({ field: 'contact_phone', from: phoneNow, to: f.phone.trim() })
  for (const k of IM) add('contact_' + k, was[k], f[k])
  if (placeChanged.value) out.push({ field: 'address_line', from: o.address_line, to: place.value!.line.trim() })
  add('address_unit', was.address_unit, f.address_unit)
  add('address_note', was.address_note, f.address_note)
  if (hasPoint.value && pointId.value !== (pointNow?.id ?? null)) out.push({ field: 'parcel_point', from: pointNow?.name ?? '', to: pointName(pointId.value) })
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
  }
  busy.value = false
}
function problem(e: unknown): string {
  if (!(e instanceof ApiError)) return (e as Error).message
  const d = (e.details ?? {}) as Record<string, string>
  if (isPhoneCheck(e.code)) { (d.field === 'contact_whatsapp' ? waBox.value[0] : phoneBox.value)?.showError(e.code, e.details); return '' }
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
</script>

<template>
  <div class="sheet-mask side" @click.self="!busy && emit('close')">
    <div class="sheet side oe" role="dialog" aria-modal="true" data-testid="oe-panel">
      <div class="sheet-head row">
        <b class="grow">{{ t('oe.title') }} · {{ o.public_no }}</b>
        <button class="btn small" :disabled="busy" data-testid="oe-close" @click="emit('close')">{{ t('oe.cancel') }}</button>
      </div>
      <div class="sheet-body stack">
        <div v-if="win?.why" class="banner warn" data-testid="oe-closed">{{ whyText(o, '', win.why) }}</div>
        <template v-if="win && !win.why">
          <!-- who to reach -->
          <section class="oe-sec">
            <h3>{{ t('oe.sec.contact') }}</h3>
            <label class="field" :class="{ chg: changed('customer_name') }"><span>{{ fieldName('customer_name') }}<i v-if="changed('customer_name')">{{ t('oe.was', { s: valueText('customer_name', was.customer_name) }) }}</i></span>
              <input v-model="f.customer_name" maxlength="80" :disabled="!open('customer_name')" data-testid="oe-name" />
              <small v-if="why('customer_name')" class="muted">{{ whyText(o, 'customer_name', why('customer_name')) }}</small></label>
            <label class="field" :class="{ chg: changed('contact_phone') }"><span>{{ fieldName('contact_phone') }}<i v-if="changed('contact_phone')">{{ t('oe.was', { s: phoneNow }) }}</i></span>
              <PhoneInput ref="phoneBox" v-model="f.phone" class="oe-phone" required :country="phoneCountry" :first="shop?.branch.country_code" :label="fieldName('contact_phone')"
                :disabled="!open('contact_phone')" testid="oe-phone" @result="r => phoneRes = r" />
              <small v-if="why('contact_phone')" class="muted">{{ whyText(o, 'contact_phone', why('contact_phone')) }}</small></label>
            <component :is="k === 'whatsapp' ? 'div' : 'label'" v-for="k in IM.filter(k => win!.contact_fields.includes(k))" :key="k" class="field" :class="{ chg: changed('contact_' + k) }">
              <span>{{ fieldName('contact_' + k) }}<i v-if="changed('contact_' + k)">{{ t('oe.was', { s: valueText('x', was[k]) }) }}</i></span>
              <PhoneInput v-if="k === 'whatsapp'" ref="waBox" v-model="f.whatsapp" class="oe-phone" use="whatsapp" :country="phoneCountry" :first="shop?.branch.country_code"
                :label="fieldName('contact_whatsapp')" :disabled="!open('contact_whatsapp')" testid="oe-whatsapp" @result="r => waRes = r" />
              <input v-else v-model="f[k]" maxlength="100" :disabled="!open('contact_' + k)" :data-testid="'oe-' + k" /></component>
            <div class="small muted" data-testid="oe-account">{{ t('oe.account', { s: [o.customer_phone || contactName(o), memberNo ? t('oe.member', { n: memberNo }) : ''].filter(Boolean).join(' · ') }) }}</div>
          </section>

          <!-- where to -->
          <section v-if="delivers" class="oe-sec">
            <h3>{{ t('oe.sec.place') }}</h3>
            <div class="field" :class="{ chg: placeChanged }">
              <span>{{ nameOf('address_line') }}<template v-if="win.zone_name"> <ZoneTag :name="win.zone_name" :color="zoneTint" /></template>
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
                </template>
                <div v-if="quote.money.short > 0" class="small" style="color:var(--warn)" data-testid="oe-m-short">{{ t('oe.m.short', { min: cash(quote.money.min_order), short: cash(quote.money.short) }) }}</div>
              </template>
            </div>
            <label class="field" :class="{ chg: changed('address_unit') }"><span>{{ fieldName('address_unit') }}<i v-if="changed('address_unit')">{{ t('oe.was', { s: valueText('x', was.address_unit) }) }}</i></span>
              <input v-model="f.address_unit" maxlength="100" :disabled="!open('address_unit')" data-testid="oe-unit" />
              <small v-if="why('address_unit')" class="muted">{{ whyText(o, 'address_unit', why('address_unit')) }}</small></label>
            <label class="field" :class="{ chg: changed('address_note') }"><span>{{ fieldName('address_note') }}<i v-if="changed('address_note')">{{ t('oe.was', { s: valueText('x', was.address_note) }) }}</i></span>
              <input v-model="f.address_note" maxlength="300" :disabled="!open('address_note')" data-testid="oe-way" />
              <small v-if="why('address_note')" class="muted">{{ whyText(o, 'address_note', why('address_note')) }}</small></label>
          </section>

          <!-- a parcel's pickup point -->
          <section v-if="hasPoint" class="oe-sec">
            <h3>{{ fieldName('parcel_point') }}</h3>
            <label class="field" :class="{ chg: changed('parcel_point') }"><span>{{ fieldName('parcel_point') }}<i v-if="changed('parcel_point')">{{ t('oe.was', { s: valueText('x', pointNow?.name ?? '') }) }}</i></span>
              <select v-model="pointId" :disabled="!open('parcel_point')" data-testid="oe-point">
                <option v-for="p in points" :key="p.id" :value="p.id">{{ p.name }}<template v-if="p.address"> · {{ p.address }}</template></option>
              </select>
              <small v-if="why('parcel_point')" class="muted" data-testid="oe-why-point">{{ whyText(o, 'parcel_point', why('parcel_point')) }}</small></label>
          </section>

          <!-- the order: a parcel keeps its note and has no time -->
          <section v-if="o.kind !== 'parcel'" class="oe-sec">
            <h3>{{ t('oe.sec.order') }}</h3>
            <label class="field" :class="{ chg: changed('note') }"><span>{{ fieldName('note') }}<i v-if="changed('note')">{{ t('oe.was', { s: valueText('note', was.note) }) }}</i></span>
              <textarea v-model="f.note" rows="2" maxlength="300" :disabled="!open('note')" data-testid="oe-note"></textarea>
              <small v-if="why('note')" class="muted">{{ whyText(o, 'note', why('note')) }}</small></label>
            <label v-if="o.kind !== 'service'" class="field" :class="{ chg: changed('scheduled_for') }"><span>{{ fieldName('scheduled_for') }}<i v-if="changed('scheduled_for')">{{ t('oe.was', { s: valueText('scheduled_for', was.scheduled_for, o.timezone) }) }}</i></span>
              <select v-model="f.scheduled_for" :disabled="!open('scheduled_for')" data-testid="oe-time">
                <option value="">{{ t('oe.asap') }}</option>
                <option v-for="s in slots" :key="s" :value="s">{{ t('oe.at') }} {{ valueText('scheduled_for', s, o.timezone) }}</option>
              </select>
              <small v-if="why('scheduled_for')" class="muted">{{ whyText(o, 'scheduled_for', why('scheduled_for')) }}</small></label>
          </section>

          <!-- why -->
          <section class="oe-sec">
            <h3>{{ t('oe.sec.why') }}</h3>
            <div class="ox-chips" data-testid="oe-reasons">
              <button v-for="r in win.reasons" :key="r" type="button" :class="{ on: f.reason === r }" :data-reason="r" @click="f.reason = r">{{ t('oe.r.' + r) }}</button>
            </div>
            <input v-if="f.reason === 'other'" v-model="f.reason_note" maxlength="200" :placeholder="t('oe.r.note')" data-testid="oe-reason-note" />
          </section>
        </template>
        <div v-else-if="!win && !error" class="muted">…</div>
        <div v-if="error" class="banner bad" data-testid="oe-error">{{ error }}</div>
      </div>
      <div v-if="win && !win.why" class="sheet-foot stack" data-testid="oe-sum">
        <b>{{ !changes.length ? t('oe.sum_none') : moneyMoves ? t('oe.sum_money', { n: changes.length, s: cash(quote!.money!.total_to) }) : t('oe.sum', { n: changes.length }) }}</b>
        <div v-for="c in changes" :key="c.field" class="small">{{ nameOf(c.field) }}: <s class="muted">{{ valueText(c.field, c.from, o.timezone) }}</s> → <b>{{ valueText(c.field, c.to, o.timezone) }}</b></div>
        <div v-if="changes.length" class="small muted">{{ t('oe.tell', { s: told }) }}</div>
        <div v-if="changes.length && !f.reason" class="small" style="color:var(--warn)">{{ t('oe.r.pick') }}</div>
        <button class="btn primary block" :disabled="!canSave" data-testid="oe-save" @click="save">{{ t('save') }}</button>
      </div>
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
.oe h3 { font-size: 14px; margin: 0 0 8px; }
.oe-sec { border-bottom: 1px solid var(--line); padding-bottom: 10px; }
.oe-sec:last-child { border-bottom: 0; }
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

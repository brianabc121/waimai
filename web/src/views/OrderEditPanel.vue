<script setup lang="ts">
// Changing an order's details after it was placed (docs/ORDER_EDIT_DESIGN.md
// §5.2, mockup 01): who to reach, the address within its delivery area, the
// note and the time, and why. What can no longer change is grey with the
// reason; what was changed is yellow with what it was. The amount never
// moves in this panel (batch 1).
import { computed, onMounted, reactive, ref } from 'vue'
import { ApiError, get, post } from '../api'
import { t } from '../i18n'
import { currentRole, session } from '../session'
import { stableKey } from '../retry'
import { dialOf, e164, splitPhone } from '../dial'
import { joined } from '../maps'
import { keepsName } from '../place'
import { zoneAt } from '../manualAddress'
import { contactName } from '../addresses'
import { fieldName } from '../orderFields'
import { valueText, whyText } from '../orderEdit'
import type { Order, OrderEdit, Storefront, Zone } from '../types'
import type { Picked } from '../picked'
import AddrText from './AddrText.vue'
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

// the phone is typed after the code of the number it replaces
const phoneNow = o.contact_phone || o.customer_phone
const split = splitPhone(phoneNow)
const dial = split?.dial ?? dialOf(undefined)
const IM = ['wechat', 'telegram', 'line', 'whatsapp'] as const
type Im = typeof IM[number]
const im = (k: Im) => (o[`contact_${k}`] ?? '') as string

const was = {
  customer_name: o.customer_name, phone: split ? split.local : phoneNow,
  wechat: im('wechat'), telegram: im('telegram'), line: im('line'), whatsapp: im('whatsapp'),
  address_unit: o.address_unit, address_note: o.address_note, note: o.note, scheduled_for: o.scheduled_for ?? '',
}
const f = reactive({ ...was, reason: '', reason_note: '' })

// ---- the place ----
interface Place { line: string; lat: number | null; lng: number | null; placeName: string; placeId: string; pin: string; zone: Zone | null; picked: boolean }
const place = ref<Place | null>(null)
const mapZone = computed(() => !!win.value?.map_zone)
const zones = ref<Zone[]>([])
const shop = ref<Storefront | null>(null)
const picking = ref(false)
async function readyMap() {
  const slug = currentRole()?.slug
  if (!shop.value && slug) shop.value = await get<Storefront>(`/stores/${slug}`).catch(() => null)
  if (mapZone.value && !zones.value.length) {
    zones.value = await get<{ zones: Zone[] }>(`/merchant/branches/${session.branchId}/desk-zones`).then(r => r.zones).catch(() => [])
  }
}
// "change the address": the line can be fixed where it is, or a new spot picked
function move() {
  place.value = { line: o.address_line, lat: o.dest_lat, lng: o.dest_lng, placeName: o.place_name ?? '', placeId: o.place_id ?? '', pin: '', zone: null, picked: false }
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
}
// a spot in another area changes the delivery fee: not in this batch
const zoneProblem = computed(() => {
  const p = place.value
  if (!p?.picked || !mapZone.value || !zones.value.length) return ''
  if (!p.zone) return t('oe.out_of_zone')
  if (p.zone.name !== win.value?.zone_name) return t('oe.zone_change', { zone: p.zone.name, from: win.value?.zone_name ?? '' })
  return ''
})
const placeChanged = computed(() => !!place.value && (place.value.picked || place.value.line.trim() !== o.address_line))

// ---- what changed ----
const phoneValue = () => {
  const s = f.phone.trim()
  return s.startsWith('+') ? '+' + s.replace(/\D/g, '') : e164(dial, s)
}
const changes = computed(() => {
  const out: { field: string; from: string; to: string }[] = []
  const add = (field: string, from: string, to: string) => { if (from.trim() !== to.trim()) out.push({ field, from, to: to.trim() }) }
  add('customer_name', was.customer_name, f.customer_name)
  if (f.phone.trim() !== was.phone.trim()) out.push({ field: 'contact_phone', from: phoneNow, to: phoneValue() })
  for (const k of IM) add('contact_' + k, was[k], f[k])
  if (placeChanged.value) out.push({ field: 'address_line', from: o.address_line, to: place.value!.line.trim() })
  add('address_unit', was.address_unit, f.address_unit)
  add('address_note', was.address_note, f.address_note)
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
const canSave = computed(() => !busy.value && changes.value.length > 0 && !!f.reason && (f.reason !== 'other' || !!f.reason_note.trim()) && !zoneProblem.value)
async function save() {
  if (!canSave.value) return
  const body: Record<string, unknown> = { expected_version: o.version, reason: f.reason, reason_note: f.reason_note.trim() }
  for (const c of changes.value) {
    if (c.field === 'address_line') {
      const p = place.value!
      Object.assign(body, { address_line: p.line.trim(), lat: p.lat, lng: p.lng, pin_source: p.pin || undefined,
        place_name: keepsName(p.line, p.placeName) ? p.placeName : '', place_id: keepsName(p.line, p.placeName) ? p.placeId : '' })
    } else body[c.field] = c.to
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
  switch (e.code) {
    case 'VERSION_CONFLICT': return t('conflict')
    case 'ZONE_CHANGE': return t('oe.zone_change', { zone: d.zone ?? '', from: d.from ?? '' })
    case 'OUT_OF_ZONE': return t('oe.out_of_zone')
    case 'EDIT_CLOSED': return d.field ? `${fieldName(d.field)}: ${whyText(o, d.field, d.why ?? '')}` : whyText(o, '', d.why ?? '')
    default: return e.message
  }
}
const memberNo = o.member_no ? String(o.member_no).padStart(6, '0') : ''
const delivers = o.service_type === 'delivery' || o.service_type === 'home'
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
              <span class="oe-phone"><b v-if="split">+{{ dial }}</b><input v-model="f.phone" inputmode="tel" maxlength="24" :disabled="!open('contact_phone')" data-testid="oe-phone" /></span>
              <small v-if="why('contact_phone')" class="muted">{{ whyText(o, 'contact_phone', why('contact_phone')) }}</small></label>
            <label v-for="k in IM.filter(k => win!.contact_fields.includes(k))" :key="k" class="field" :class="{ chg: changed('contact_' + k) }">
              <span>{{ fieldName('contact_' + k) }}<i v-if="changed('contact_' + k)">{{ t('oe.was', { s: valueText('x', was[k]) }) }}</i></span>
              <input v-model="f[k]" maxlength="100" :disabled="!open('contact_' + k)" :data-testid="'oe-' + k" /></label>
            <div class="small muted" data-testid="oe-account">{{ t('oe.account', { s: [o.customer_phone || contactName(o), memberNo ? t('oe.member', { n: memberNo }) : ''].filter(Boolean).join(' · ') }) }}</div>
          </section>

          <!-- where to -->
          <section v-if="delivers" class="oe-sec">
            <h3>{{ t('oe.sec.place') }}</h3>
            <div class="field" :class="{ chg: placeChanged }">
              <span>{{ fieldName('address_line') }}<template v-if="win.zone_name"> · {{ win.zone_name }}</template>
                <i v-if="placeChanged">{{ t('oe.was', { s: o.address_line }) }}</i></span>
              <div v-if="!place" class="row between wrap" style="gap:8px">
                <AddrText :o="o" />
                <button v-if="open('address_line')" type="button" class="btn small" data-testid="oe-move" @click="move">{{ t('oe.move') }}</button>
              </div>
              <template v-else>
                <textarea v-model="place.line" rows="2" maxlength="300" data-testid="oe-line"></textarea>
                <div class="row wrap" style="gap:8px;margin-top:6px">
                  <button type="button" class="btn small" data-testid="oe-map" @click="pickOnMap">📍 {{ t('oe.map') }}</button>
                  <button type="button" class="btn link small" data-testid="oe-move-undo" @click="place = null">{{ t('oe.move_undo') }}</button>
                </div>
              </template>
              <small v-if="why('address_line')" class="muted" data-testid="oe-why-address">{{ whyText(o, 'address_line', why('address_line')) }}</small>
              <small v-else-if="mapZone && win.zone_name" class="muted">{{ t('oe.same_zone', { zone: win.zone_name }) }}</small>
              <div v-if="zoneProblem" class="banner warn small" data-testid="oe-zone">{{ zoneProblem }}</div>
            </div>
            <label class="field" :class="{ chg: changed('address_unit') }"><span>{{ fieldName('address_unit') }}<i v-if="changed('address_unit')">{{ t('oe.was', { s: valueText('x', was.address_unit) }) }}</i></span>
              <input v-model="f.address_unit" maxlength="100" :disabled="!open('address_unit')" data-testid="oe-unit" />
              <small v-if="why('address_unit')" class="muted">{{ whyText(o, 'address_unit', why('address_unit')) }}</small></label>
            <label class="field" :class="{ chg: changed('address_note') }"><span>{{ fieldName('address_note') }}<i v-if="changed('address_note')">{{ t('oe.was', { s: valueText('x', was.address_note) }) }}</i></span>
              <input v-model="f.address_note" maxlength="300" :disabled="!open('address_note')" data-testid="oe-way" />
              <small v-if="why('address_note')" class="muted">{{ whyText(o, 'address_note', why('address_note')) }}</small></label>
          </section>

          <!-- the order -->
          <section class="oe-sec">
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
        <b>{{ changes.length ? t('oe.sum', { n: changes.length }) : t('oe.sum_none') }}</b>
        <div v-for="c in changes" :key="c.field" class="small">{{ fieldName(c.field) }}: <s class="muted">{{ valueText(c.field, c.from, o.timezone) }}</s> → <b>{{ valueText(c.field, c.to, o.timezone) }}</b></div>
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
.oe-phone { display: flex; align-items: center; gap: 6px; }
.oe-phone input { flex: 1; }
.oe-picker { position: fixed; inset: 0; z-index: 70; background: #fff; }
</style>

<script setup lang="ts">
// One shipment in the back office (docs/PARCEL_DESIGN.md §5.4–§5.5): who and
// how they get it, the parcels with their shelves (the pick list), packing
// into boxes (weights and sides; the server prices them and quotes), the
// charges, and the buttons of its state: another line, a new quote, the
// transfer to check, taking payment here, a step on the way, a courier for
// the last mile, cancelling; a parcel going back to its seller (§4.9), the
// receiver's ID read apart (§8.4), the claim (§5.7).
import OrderNoLine from '../OrderNoLine.vue'
import { computed, ref, watch } from 'vue'
import { ApiError, get, post, put, upload } from '../../api'
import { money, pick, t, whenText } from '../../i18n'
import { shopPhone } from '../../phoneText'
import { shrink } from '../../photo'
import { can } from '../../session'
import { allowedPay } from '../../payDefault'
import type { Order, PayOptions } from '../../types'
import TotalsTable from '../TotalsTable.vue'
import OrderEditPanel from '../OrderEditPanel.vue'
import { oldAddrText } from '../../orderEdit'
import '../../orders'
import ScaleButton from './ScaleButton.vue'
import { boxLabel, labelSettings, printLabels } from './labels'
import { NODES, extraName, goodsText, kg, levelText, lineName, nodeText, parcelBase, perText, sides, parcelPhoto, trackOf, trackStatusText, type ParcelLevel, type ParcelLine, type ParcelSettings, type ReceiverID } from '../../parcel'

const props = defineProps<{ id: number; lines: ParcelLine[] }>()
const emit = defineEmits<{ changed: [o: Order]; close: [] }>()
const o = ref<Order | null>(null), error = ref(''), busy = ref(false), notice = ref('')
// an answer for a shipment no longer open is dropped (review 5b80f72
// F08-4); the boxes being typed stay unless the shipment or its saved boxes
// changed (F08-18)
let packedFor = ''
async function load() {
  const id = props.id
  try {
    const got = await get<Order>(`${parcelBase()}/shipments/${id}`)
    if (id !== props.id) return
    took(got); error.value = ''
  } catch (e) { if (id === props.id) error.value = (e as Error).message }
}
function took(got: Order) {
  o.value = got
  const k = `${got.id}:${JSON.stringify(got.parcel?.boxes ?? [])}:${got.parcel?.packed_at ?? ''}`
  if (k !== packedFor) { packedFor = k; resetPack() }
}
// what was typed for one shipment is not carried to the next (review 5b80f72 F08-5)
function resetForms() {
  lineTo.value = 0; pay.value = allowedPay(payOpts.value, { type: 'cash', channel_id: 0, note: '' }); step.value = { node: 'note', note: '' }
  courier.value = { no: '', url: '' }; rs.value = { courier: '', tracking: '' }; filing.value = false; fc.value = { kind: '', note: '' }
  rid.value = null; notice.value = ''; error.value = ''; packedFor = ''
}
watch(() => props.id, () => { o.value = null; resetForms(); void load() })
const p = computed(() => o.value?.parcel ?? null)
const m = (v: number) => money(v, o.value?.currency ?? 'PHP')
const fees = computed(() => (o.value?.items ?? []).filter(i => i.line_kind === 'fee' && i.prep_status !== 'cancelled'))
const unpaid = computed(() => !!p.value && p.value.status === 'quoted' && !p.value.committed_at)
// to pay when the boxes come, and paid before a courier takes them: taken
// here on the way or once here (review 5b80f72 B15a-7)
const payLater = computed(() => !!p.value && !!p.value.committed_at && !isReturn.value && o.value?.payment_status !== 'paid'
  && ['ready', 'departed', 'arrived'].includes(p.value.status))
const isReturn = computed(() => p.value?.kind === 'return')
const packable = computed(() => !!p.value && !isReturn.value && (p.value.status === 'requested' || unpaid.value) && o.value?.acceptance_status === 'accepted')
const cancellable = computed(() => !!p.value && ['requested', 'quoted'].includes(p.value.status) && o.value?.payment_status !== 'paid')
const atPoint = computed(() => o.value?.service_type === 'pickup')

// true when it went through: what was typed for it is cleared only then
// (review 5b80f72 F08-23)
async function act(path: string, body: unknown = {}, done = t('jy.o.saved')) {
  if (!o.value) return false
  const id = o.value.id
  busy.value = true; error.value = ''; notice.value = ''
  try {
    const got = await post<Order>(`${parcelBase()}/shipments/${id}/${path}`, body)
    emit('changed', got)
    if (id === props.id) { took(got); notice.value = done }
    return true
  } catch (e) {
    // read again, or the next try goes out with the old version too
    if (e instanceof ApiError && e.code === 'VERSION_CONFLICT') { await load(); if (id === props.id && !error.value) error.value = t('conflict') }
    else if (id === props.id) error.value = (e as Error).message
    return false
  } finally { busy.value = false }
}

// ---- packing: the boxes, and the extras done ----
interface BoxRow { kg: string; l: string; w: string; h: string }
const boxes = ref<BoxRow[]>([]), done = ref<number[]>([])
// 箱唛: every box of the shipment, on the store's paper
async function printBoxes() {
  const ord = o.value, s = p.value
  if (!ord || !s) return
  const paper = await labelSettings()
  await printLabels(s.boxes.map(b => boxLabel(ord, s, b, paper.label_name)), paper.label_size)
}
// a steady weight on the scale fills the box last touched, else the first without a weight
const weighing = ref(0)
function weighed(g: number) {
  const b = boxes.value[weighing.value] && !boxes.value[weighing.value].kg ? boxes.value[weighing.value] : boxes.value.find(x => !x.kg) ?? boxes.value[weighing.value]
  if (b) b.kg = String(g / 1000)
}
function resetPack() {
  const b = p.value?.boxes ?? []
  boxes.value = b.length ? b.map(x => ({ kg: String(x.weight_g / 1000), l: String(x.l), w: String(x.w), h: String(x.h) })) : [{ kg: '', l: '', w: '', h: '' }]
  done.value = (p.value?.extras ?? []).filter(x => x.done || !p.value?.packed_at).map(x => x.id)
}
const boxOK = (b: BoxRow) => Number(b.kg) > 0 && Number(b.l) > 0 && Number(b.w) > 0 && Number(b.h) > 0
const canPack = computed(() => boxes.value.length > 0 && boxes.value.every(boxOK) && !busy.value)
const toggleDone = (id: number) => { const i = done.value.indexOf(id); i < 0 ? done.value.push(id) : done.value.splice(i, 1) }
const pack = () => act('pack', {
  boxes: boxes.value.map(b => ({ weight_g: Math.round(Number(b.kg) * 1000), l: Math.ceil(Number(b.l)), w: Math.ceil(Number(b.w)), h: Math.ceil(Number(b.h)) })),
  done: done.value, expected_version: o.value?.version ?? 0,
})

// ---- another line, a new quote, cancelling ----
const lineTo = ref(0)
const otherLines = computed(() => props.lines.filter(l => l.active && l.id !== p.value?.line_id))
function changeLine() { if (lineTo.value) void act('line', { line_id: lineTo.value }) }
function cancel() {
  const reason = prompt(t('jy.o.cancel_reason'), '')
  if (reason !== null) void act('cancel', { reason })
}

// ---- money: the transfer the customer says they made, or paid here ----
const pay = ref({ type: 'cash', channel_id: 0, note: '' }), payOpts = ref<PayOptions | null>(null)
watch(() => unpaid.value || payLater.value, async on => {
  if (on && !payOpts.value && o.value) payOpts.value = await get<PayOptions>(`/merchant/branches/${o.value.branch_id}/pay-options`).catch(() => null)
  pay.value = allowedPay(payOpts.value, pay.value)
}, { immediate: true })
const takePay = () => act('pay', { type: pay.value.type, channel_id: pay.value.type === 'online' ? pay.value.channel_id : 0, note: pay.value.note.trim(), expected_total: o.value?.totals.total })
const mayPickup = computed(() => can('parcel.pickup', 'pickup_point'))
const mayLines = computed(() => can('parcel.lines'))
// the member's level (JY13): the store's levels read once
const levels = ref<ParcelLevel[]>([])
watch(() => mayLines.value && !!p.value?.member_id, async on => {
  if (on && !levels.value.length) levels.value = (await get<ParcelSettings>(`${parcelBase()}/settings`).catch(() => null))?.levels ?? []
}, { immediate: true })
async function setLevel(level: number) {
  if (!p.value?.member_id) return
  busy.value = true; error.value = ''
  try { await put(`${parcelBase()}/members/${p.value.member_id}/level`, { level }); await load() } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
async function setCod(on: boolean) {
  if (!p.value?.member_id) return
  busy.value = true; error.value = ''
  try { await put(`${parcelBase()}/members/${p.value.member_id}/cod`, { on }); await load() } catch (e) { error.value = (e as Error).message }
  busy.value = false
}

// ---- a step on the way, a courier at the end ----
const step = ref({ node: 'note', note: '' })
const addStep = () => act('step', { node: step.value.node, note: step.value.note.trim() }).then(ok => { if (ok) step.value.note = '' })
const courier = ref({ no: '', url: '' })
const sendCourier = () => act('courier', { no: courier.value.no.trim(), url: courier.value.url.trim() })
const waitingDelivery = computed(() => o.value?.service_type === 'delivery' && ['awaiting_rider', 'awaiting_handoff', 'arrived'].includes(o.value.fulfillment_status ?? '') && p.value?.status === 'arrived')

// ---- a photo of a box ----
const photoBox = ref(0), photoIn = ref<HTMLInputElement>()
function boxPhoto(id: number) { photoBox.value = id; photoIn.value?.click() }
async function sendPhoto(e: Event) {
  const file = (e.target as HTMLInputElement).files?.[0]
  ;(e.target as HTMLInputElement).value = ''
  if (!file || !photoBox.value) return
  busy.value = true; error.value = ''
  try { await upload(`${parcelBase()}/boxes/${photoBox.value}/photos`, await shrink(file)); await load() } catch (err) { error.value = (err as Error).message }
  busy.value = false
}
// ---- sent back to the seller (§4.9) ----
const rs = ref({ courier: '', tracking: '' })
const sendBack = () => act('returned', { courier: rs.value.courier.trim(), tracking: rs.value.tracking.trim() }, t('jy.as.m.mark_returned'))
const mayPack = computed(() => can('parcel.pack', 'warehouse'))

// ---- the receiver's ID, read apart and written down (§8.4) ----
const rid = ref<ReceiverID | null>(null)
async function seeID() {
  if (!o.value) return
  const id = o.value.id
  try {
    const got = await get<ReceiverID>(`${parcelBase()}/shipments/${id}/receiver-id`)
    if (id === props.id) rid.value = got
  } catch (e) { if (id === props.id) error.value = (e as Error).message }
}

// ---- a claim noted for the customer (§5.7) ----
const mayClaims = computed(() => can('parcel.claims'))
const filing = ref(false), fc = ref({ kind: '', note: '' })
const claimKinds = computed(() => ['picked_up', 'delivered'].includes(o.value?.fulfillment_status ?? '') ? ['damaged', 'missing'] : ['lost'])
function startFile() { filing.value = !filing.value; fc.value = { kind: claimKinds.value[0], note: '' } }
async function fileClaim() {
  if (!o.value) return
  busy.value = true; error.value = ''
  try { await post(`${parcelBase()}/shipments/${o.value.id}/claims`, { kind: fc.value.kind, parcel_ids: [], note: fc.value.note.trim(), asked: 0 }); filing.value = false; await load() }
  catch (e) { error.value = (e as Error).message }
  busy.value = false
}

void load()

// changing who gets it, the address or the pickup point (docs/ORDER_EDIT_DESIGN.md §9, GZ11)
const editing = ref(false)
const editable = computed(() => !!p.value && !isReturn.value && !['cancelled', 'returned'].includes(p.value.status) &&
  !['delivered', 'picked_up'].includes(o.value?.fulfillment_status ?? '') && o.value?.acceptance_status === 'accepted' && can('order.edit'))
function edited(got: Order) {
  editing.value = false
  emit('changed', got)
  void load()
}
const how = computed(() => !o.value ? '' : atPoint.value ? (p.value?.point?.name ?? t('jy.how.pickup')) : [o.value.address_line, o.value.address_unit].filter(Boolean).join(' · '))
const tz = computed(() => o.value?.timezone)
</script>

<template>
  <aside class="ox-panel panel" data-testid="parcel-panel">
    <div v-if="error" class="banner bad" data-testid="panel-error">{{ error }}</div>
    <div v-if="!o" class="muted">{{ t('loading') }}</div>
    <template v-else-if="p">
      <div class="row between">
        <h2 class="no">{{ o.public_no }} <span class="ox-pill" :class="p.expired ? 'bad' : p.status === 'cancelled' ? 'bad' : 'info'" data-testid="panel-state">{{ t(p.expired ? 'jy.ss.expired' : p.status === 'returned' ? 'jy.ps.returned' : 'jy.ss.' + p.status) }}</span></h2>
        <span class="row" style="gap:6px">
          <button v-if="editable" class="btn small" data-testid="parcel-edit" @click="editing = true">{{ t('oe.btn') }}</button>
          <button class="btn link" :aria-label="t('close')" @click="emit('close')">×</button></span>
      </div>
      <OrderNoLine :no="o.order_no" />
      <div class="small"><b>{{ p.mark }}</b> {{ o.customer_name }} · {{ shopPhone(o.contact_phone || o.customer_phone) }}</div>
      <template v-if="isReturn">
        <div class="small"><b>{{ t('jy.as.o.title') }}</b> · {{ t('jy.as.m.return_to') }} {{ p.return_to?.name }} · {{ p.return_to?.phone }}</div>
        <div class="small muted" data-testid="panel-return-to">{{ p.return_to?.address }}</div>
        <div v-if="p.return_tracking" class="small">{{ t('jy.as.m.sent', { courier: p.return_courier, tracking: p.return_tracking }) }}</div>
      </template>
      <template v-else>
        <div class="small muted" data-testid="panel-how">{{ t(atPoint ? 'jy.how.pickup' : 'jy.how.delivery') }} · {{ how }}</div>
        <div v-if="o.old_address" class="small" style="color:#92400e" data-testid="panel-old-address">{{ t('od.old_address', { s: oldAddrText(o) }) }}</div>
        <div class="small muted">{{ t('jy.line') }}: {{ lineName(p.line) }}<template v-if="p.batch_no"> · {{ t('jy.o.batch', { no: p.batch_no }) }}</template></div>
      </template>
      <div v-if="p.has_id && can('parcel.batch')" class="small" data-testid="panel-id">
        <template v-if="rid"><b>{{ rid.name }}</b> · <span class="mono">{{ rid.no }}</span></template>
        <template v-else><button class="btn small" :disabled="busy" data-testid="panel-see-id" @click="seeID">{{ t('jy.as.m.id') }}</button> <span class="muted">{{ t('jy.as.m.id_logged') }}</span></template>
      </div>
      <div v-else-if="p.id_deleted" class="small muted">{{ t('jy.as.m.id_deleted') }}</div>
      <div v-if="p.pickup_code" class="small">{{ t('jy.pickup_code') }} <b class="code">{{ p.pickup_code }}</b></div>
      <div v-if="p.last_mile" class="small">{{ t('jy.o.last_mile', { no: p.last_mile }) }}<template v-if="p.track_status && p.track_status !== 'rejected'"> · {{ trackStatusText(p.track_status) }}</template></div>
      <div v-if="p.track_status === 'Delivered' && o.fulfillment_status === 'out_for_delivery'" class="banner ok small" data-testid="panel-track-delivered">{{ t('jy.tr.delivered_hint') }}</div>
      <div v-else-if="p.track_status === 'rejected'" class="small muted">{{ t('jy.tr.rejected') }}</div>
      <ul v-if="p.track_events.length" class="csteps" data-testid="panel-courier-steps">
        <li v-for="(e, i) in p.track_events.slice(0, 6)" :key="i"><span class="muted">{{ whenText(e.at) }}</span> {{ e.text }}<template v-if="e.place"> · {{ e.place }}</template></li>
      </ul>
      <div v-if="p.note" class="small">“{{ p.note }}”</div>
      <div v-if="o.staff_note" class="small muted">{{ o.staff_note }}</div>
      <div v-if="notice" class="banner ok">{{ notice }}</div>

      <!-- the pick list -->
      <h3>{{ t('jy.o.pick') }} · {{ t('jy.parcels_n', { n: p.parcels.length }) }}</h3>
      <table class="data compact">
        <tbody>
          <tr v-for="x in p.parcels" :key="x.id">
            <td><b>{{ x.shelf || '—' }}</b></td>
            <td class="mono">…{{ x.tracking.slice(-6) }}</td>
            <td>{{ kg(x.weight_g) }}<div v-if="x.l" class="muted small">{{ sides(x) }}</div></td>
            <td class="small">{{ x.goods }}<template v-if="x.goods_type"> · {{ goodsText(x.goods_type) }}</template></td>
            <td><a v-for="ph in x.photos" :key="ph.id" :href="parcelPhoto(ph.id, true)" target="_blank" rel="noopener"><img class="thumb" :src="parcelPhoto(ph.id)" alt="" loading="lazy" /></a></td>
          </tr>
        </tbody>
      </table>

      <!-- packing -->
      <section v-if="packable" class="pack" data-testid="pack-form">
        <h3>{{ t('jy.o.pack') }}</h3>
        <ScaleButton @weight="weighed" />
        <div v-for="(b, i) in boxes" :key="i" class="boxrow" data-testid="pack-box" @focusin="weighing = i">
          <span class="bn">{{ t('jy.o.box_n', { n: i + 1 }) }}</span>
          <input v-model="b.kg" type="number" min="0.001" step="0.001" inputmode="decimal" :placeholder="'kg'" :aria-label="t('jy.d.kg')" data-f="kg" />
          <input v-model="b.l" type="number" min="1" max="1000" inputmode="numeric" placeholder="L" aria-label="L" data-f="l" />
          <input v-model="b.w" type="number" min="1" max="1000" inputmode="numeric" placeholder="W" aria-label="W" data-f="w" />
          <input v-model="b.h" type="number" min="1" max="1000" inputmode="numeric" placeholder="H" aria-label="H" data-f="h" />
          <button v-if="boxes.length > 1" class="btn link" :aria-label="t('delete')" @click="boxes.splice(i, 1)">×</button>
        </div>
        <button class="btn small" data-testid="pack-add-box" @click="boxes.push({ kg: '', l: '', w: '', h: '' })">+ {{ t('jy.o.add_box') }}</button>
        <template v-if="p.extras.length">
          <div class="muted small top">{{ t('jy.o.extras_done') }}</div>
          <label v-for="x in p.extras" :key="x.id" class="check"><input type="checkbox" :checked="done.includes(x.id)" @change="toggleDone(x.id)" />
            {{ extraName(x) }} · {{ m(x.price) }} {{ perText(x.per) }}</label>
        </template>
        <button class="btn primary block top" :disabled="!canPack" data-testid="pack-quote" @click="pack">{{ t(p.packed_at ? 'jy.o.requote_pack' : 'jy.o.quote') }}</button>
      </section>

      <!-- the boxes -->
      <template v-if="p.boxes.length">
        <div class="row between"><h3>{{ t('jy.o.boxes') }} · {{ t('jy.boxes_n', { n: p.boxes.length }) }}</h3>
          <button class="btn small" data-testid="panel-print-boxes" @click="printBoxes">{{ t('jy.lb.print_boxes') }}</button></div>
        <table class="data compact">
          <tbody>
            <tr v-for="b in p.boxes" :key="b.id" data-testid="panel-box">
              <td class="mono">{{ b.code }}</td>
              <td>{{ kg(b.weight_g) }} · {{ sides(b) }}<div class="muted small">{{ t('jy.volume_g') }} {{ kg(b.volume_g) }} · {{ t('jy.charge_g') }} {{ kg(b.charge_g) }}<template v-if="b.over"> · <b>{{ t('jy.over') }}</b></template></div></td>
              <td class="small">{{ b.shelf }}<template v-if="b.loaded_at"> ✓</template></td>
              <td class="nowrap"><img v-for="ph in b.photos" :key="ph" class="thumb" :src="parcelPhoto(ph)" alt="" loading="lazy" />
                <button class="btn small" :disabled="busy" @click="boxPhoto(b.id)">{{ t('jy.o.box_photo') }}</button></td>
            </tr>
          </tbody>
        </table>
      </template>
      <input ref="photoIn" type="file" accept="image/*" capture="environment" hidden @change="sendPhoto" />

      <!-- the charges -->
      <template v-if="fees.length">
        <h3>{{ t('jy.o.money') }}</h3>
        <div v-for="it in fees" :key="it.id" class="feel" data-testid="panel-fee"><span>{{ pick(it.name, it.name_en) }}<template v-if="it.qty > 1"> · {{ m(it.unit_price) }} × {{ it.qty }}</template></span><b>{{ m(it.line_total) }}</b></div>
        <TotalsTable :totals="o.totals" :currency="o.currency" :delivery="o.service_type === 'delivery'" :discounts="o.discounts" :credit-paid="o.credit_paid" :sub-label="t('jy.subtotal')" />
        <div v-if="p.quoted_at" class="muted small">{{ t('jy.o.quoted_at', { time: whenText(p.quoted_at, tz), until: p.quote_until ? whenText(p.quote_until, tz) : '' }) }}</div>
        <div class="small">{{ t(o.payment_status) }}<template v-if="p.cod && !p.committed_at"> · {{ t('jy.o.pay_cod') }}</template></div>
      </template>

      <!-- the transfer the customer says they made -->
      <div v-if="p.pay_claim && mayPickup" class="banner warn" data-testid="panel-claim">
        {{ t('jy.o.claim', { amount: m(p.pay_claim.amount), method: p.pay_claim.method, ref: p.pay_claim.ref || '—' }) }}
        <div class="row top-s"><button class="btn small primary" :disabled="busy" data-testid="claim-ok" @click="act('confirm-pay', { ok: true })">{{ t('jy.o.claim_ok') }}</button>
          <button class="btn small" :disabled="busy" @click="act('confirm-pay', { ok: false })">{{ t('jy.o.claim_no') }}</button></div>
      </div>

      <!-- paid here -->
      <section v-if="((unpaid && !p.expired) || payLater) && mayPickup && !p.pay_claim" class="sub" data-testid="panel-pay">
        <h3>{{ t('jy.o.take_pay') }}</h3>
        <div class="row wrap">
          <select v-model="pay.type" data-testid="pay-type" @change="pay = allowedPay(payOpts, pay)">
            <option v-if="payOpts?.cash !== false" value="cash">{{ t('jy.a.cash') }}</option>
            <option v-if="payOpts?.card" value="card">{{ t('jy.a.card') }}</option>
            <option v-if="payOpts?.channels.length" value="online">{{ t('jy.a.online') }}</option>
            <option v-if="!payLater" value="cod">{{ t('jy.o.pay_cod') }}</option>
          </select>
          <select v-if="pay.type === 'online'" v-model.number="pay.channel_id"><option v-for="c in payOpts?.channels ?? []" :key="c.id" :value="c.id">{{ c.name }}</option></select>
          <input v-model="pay.note" maxlength="200" :placeholder="t('jy.o.pay_note')" class="grow" />
          <button class="btn primary" :disabled="busy || (pay.type === 'online' && !pay.channel_id)" data-testid="pay-take" @click="takePay">{{ t('jy.o.take_pay') }} {{ m(o.totals.total - (o.credit_paid ?? 0)) }}</button>
        </div>
      </section>
      <label v-if="mayLines && p.member_id && p.status !== 'cancelled' && !isReturn" class="check top" :title="t('jy.o.member_cod_hint')">
        <input type="checkbox" :checked="p.cod" :disabled="busy" data-testid="member-cod" @change="setCod(($event.target as HTMLInputElement).checked)" />{{ t('jy.o.member_cod') }}</label>
      <label v-if="mayLines && p.member_id && levels.length && !isReturn" class="field lvpick" :title="t('jy.lv.member_hint')"><span>{{ t('jy.lv.member') }}</span>
        <select :value="p.level" :disabled="busy" data-testid="member-level" @change="setLevel(Number(($event.target as HTMLSelectElement).value))">
          <option :value="0">{{ t('jy.lv.none') }}</option>
          <option v-for="l in levels" :key="l.no" :value="l.no">{{ levelText(l) }}</option>
        </select></label>

      <!-- sending it back -->
      <section v-if="isReturn && p.status === 'ready' && mayPack" class="sub" data-testid="panel-return">
        <h3>{{ t('jy.as.m.mark_returned') }}</h3>
        <div class="row wrap"><input v-model="rs.courier" maxlength="40" :placeholder="t('jy.as.m.courier')" data-testid="return-courier" />
          <input v-model="rs.tracking" maxlength="60" :placeholder="t('jy.as.m.tracking')" class="grow" data-testid="return-tracking" />
          <button class="btn small primary" :disabled="busy || !rs.courier.trim() || !rs.tracking.trim()" data-testid="return-sent" @click="sendBack">{{ t('jy.as.m.mark_returned') }}</button></div>
      </section>
      <div v-else-if="isReturn && unpaid" class="small muted">{{ t('jy.as.m.unpaid') }}</div>

      <!-- the claim -->
      <section v-if="p.claim || (p.claim_open && mayClaims)" class="sub" data-testid="panel-claim-sec">
        <h3>{{ t('jy.as.m.claim') }}</h3>
        <div v-if="p.claim" class="small">{{ t('jy.cl.k.' + p.claim.kind) }} · <b>{{ t('jy.cl.s.' + p.claim.status) }}</b>
          · {{ p.claim.status === 'paid' ? m(p.claim.amount) : t('jy.cl.suggested', { amount: m(p.claim.suggested) }) }}
          <router-link v-if="mayClaims" :to="{ path: '/merchant/parcel/claims', query: { c: p.claim.id } }"> ›</router-link></div>
        <button v-if="p.claim_open && mayClaims" class="btn small" :disabled="busy" data-testid="panel-file-claim" @click="startFile">{{ t('jy.cl.m.file') }}</button>
        <div v-if="filing" class="row wrap top-s">
          <select v-model="fc.kind"><option v-for="k in claimKinds" :key="k" :value="k">{{ t('jy.cl.k.' + k) }}</option></select>
          <input v-model="fc.note" maxlength="500" :placeholder="t('jy.cl.note')" class="grow" />
          <button class="btn small primary" :disabled="busy" @click="fileClaim">{{ t('jy.cl.submit') }}</button></div>
      </section>

      <!-- another line, a new quote, cancelling -->
      <div v-if="packable || cancellable" class="row wrap top">
        <template v-if="packable && otherLines.length">
          <select v-model.number="lineTo" data-testid="line-to"><option :value="0">{{ t('jy.o.change_line') }}…</option>
            <option v-for="l in otherLines" :key="l.id" :value="l.id">{{ lineName(l) }}</option></select>
          <button class="btn small" :disabled="!lineTo || busy" data-testid="line-change" @click="changeLine">{{ t('jy.o.change_line') }}</button>
        </template>
        <button v-if="p.expired" class="btn small primary" :disabled="busy" data-testid="requote" @click="act('requote')">{{ t('jy.o.requote') }}</button>
        <span class="grow"></span>
        <button v-if="cancellable" class="btn small danger" :disabled="busy" data-testid="ship-cancel" @click="cancel">{{ t('jy.o.cancel') }}</button>
      </div>

      <!-- on the way -->
      <section v-if="['ready', 'departed'].includes(p.status) && can('parcel.batch')" class="sub">
        <h3>{{ t('jy.o.step') }}</h3>
        <div class="row wrap"><select v-model="step.node"><option v-for="n in NODES" :key="n" :value="n">{{ nodeText(n) }}</option></select>
          <input v-model="step.note" maxlength="200" :placeholder="t('jy.o.step_note')" class="grow" />
          <button class="btn small" :disabled="busy" @click="addStep">{{ t('jy.b.post') }}</button></div>
      </section>
      <section v-if="waitingDelivery && mayPickup" class="sub">
        <p class="muted small">{{ t('jy.o.rider_hint') }}</p>
        <template v-if="!p.last_mile">
          <h3>{{ t('jy.o.courier') }}</h3>
          <div class="row wrap"><input v-model="courier.no" maxlength="60" :placeholder="t('jy.o.courier_no')" />
            <input v-model="courier.url" maxlength="300" :placeholder="t('jy.o.courier_url')" class="grow" />
            <button class="btn small" :disabled="busy || !courier.no.trim()" @click="sendCourier">{{ t('jy.o.courier') }}</button></div>
        </template>
        <button v-else class="btn small primary" :disabled="busy" @click="act('delivered')">{{ t('jy.o.delivered') }}</button>
      </section>

      <h3>{{ t('jy.o.track') }}</h3>
      <ol class="track">
        <li v-for="(e, i) in trackOf(p)" :key="i"><b>{{ nodeText(e.node) }}</b> <span class="muted small">{{ whenText(e.at, tz) }}</span><div v-if="e.note" class="small">{{ e.note }}</div></li>
      </ol>
    </template>
    <OrderEditPanel v-if="editing && o" :key="'oe' + o.id + '.' + o.version" :order="o" :can-log="can('order.view')" @close="editing = false" @saved="edited" />
  </aside>
</template>

<style scoped>
.lvpick { max-width: 320px; margin-top: 8px; }
.csteps { margin: 2px 0 4px; padding-inline-start: 16px; display: grid; gap: 2px; font-size: 12px; }
.panel { display: grid; gap: 6px; align-content: start; }
.no { margin: 0; font-size: 18px; display: flex; gap: 8px; align-items: center; }
h3 { font-size: 15px; margin: 12px 0 4px; }
.code { font-size: 18px; letter-spacing: 2px; }
.compact td { padding: 6px 8px; vertical-align: top; }
.mono { font-family: ui-monospace, Menlo, monospace; }
.thumb { width: 40px; height: 40px; object-fit: cover; border-radius: 6px; border: 1px solid var(--line); margin-inline-end: 4px; }
.pack { border: 1px solid var(--line); border-radius: 10px; padding: 10px 12px; background: #fffaf3; }
.boxrow { display: grid; grid-template-columns: 64px repeat(4, minmax(0, 1fr)) 28px; gap: 6px; align-items: center; margin-bottom: 6px; }
.bn { font-size: 13px; color: var(--muted); }
.top { margin-top: 10px; } .top-s { margin-top: 6px; }
.feel { display: flex; justify-content: space-between; gap: 10px; font-size: 14px; padding: 2px 0; }
.sub { border-top: 1px dashed var(--line); padding-top: 4px; }
.track { margin: 0; padding-inline-start: 18px; display: grid; gap: 4px; }
.nowrap { white-space: nowrap; }
</style>

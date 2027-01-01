<script setup lang="ts">
// Calling an outside courier (docs/COURIER_PICKUP_DESIGN.md §3, docs/DISPATCH_DESIGN.md §23; PRICING_CHECK.md PS13,
// PS5): the staff book it in the courier's app and write down here the platform's name (any: no list, the platforms
// differ by country), who comes for the bag (may be filled in later), the tracking link, the fee and who pays it
// (§14.1). Written down, the order stays at the counter, nothing is paid and the customer is not told; the packer
// hands the bag over when the courier comes (CourierHandSheet). An order still cooking can be booked too (Q2); one
// packed with the courier already at the counter goes at once (Q5: "跑腿已经到了，直接交出"), cash on delivery too:
// it is written down and the hand-over sheet follows (what the courier hands the store at the counter and what the
// store pays it, §14.2), the order paid then (cash). With job, the courier written down is edited (§3.3); paid at the
// counter as it left (fee_cash, PS13), its fee and who pays stay. No ticket's 3 digits are asked
// (docs/HANDOFF_CHECK_DESIGN.md §16).
import { computed, ref, watch } from 'vue'
import { ApiError, api, get, post } from '../api'
import { money, t, toMinor } from '../i18n'
import { shopPhone } from '../phoneText'
import { addrText } from '../place'
import type { CourierFeeBy, CourierJob, Order } from '../types'
import '../dispatch'
import '../change'
import { courierDue, courierError, packed } from '../courierPickup'
import ZoneTag from './ZoneTag.vue'
import CourierHandSheet from './CourierHandSheet.vue'

// names: the platforms this store typed before, the last first
const props = defineProps<{ orders: Order[]; currency: string; names?: string[]; job?: CourierJob | null }>()
const emit = defineEmits<{ close: []; done: [msg: string]; refresh: [] }>()

// a rider of the store has it: take it back first (HAS_RIDER); any other can have a courier, whatever is to collect
// (PS5), a failed delivery back at the store too (its rider is taken off it, docs/DELIVERY_FAIL_DESIGN.md SB2)
const hasRider = (o: Order) => !!o.delivery && o.delivery.status !== 'failed'
const withRider = computed(() => props.job ? [] : props.orders.filter(hasRider))
const ok = computed(() => props.job ? props.orders : props.orders.filter(o => !hasRider(o)))
const order = computed(() => ok.value.length === 1 ? ok.value[0] : null)
// what the courier hands the store as it leaves and collects at the door, in cash as the board shows it (PS1,
// LQ4); 0: paid
const doorDue = courierDue
const paidUp = (o: Order) => o.payment_status === 'paid' || (o.due ?? 0) <= 0
const FEE_BY: CourierFeeBy[] = ['store_cash', 'store_app', 'customer']

const asText = (j?: CourierJob | null) => ({ service: j?.service ?? '', rider: j?.rider ?? '', fee: j?.fee ? (j.fee / 100).toFixed(2) : '',
  fee_by: (j?.fee_by || 'store_cash') as CourierFeeBy, track_url: j?.track_url ?? '' })
// what is written down of the courier, as the boxes were filled from it
let was = asText(props.job)
const service = ref(was.service)
const rider = ref(was.rider)
const fee = ref(was.fee)
const feeBy = ref<CourierFeeBy>(was.fee_by)
const track = ref(was.track_url)
// Another desk writes the courier down again with this sheet open: the boxes not touched here follow, and only what was
// changed here is sent. All five went with every save, the old ones over what had just been typed there (review 1184f67
// F14-4). Paid at the counter meanwhile, the fee and who pays are what was paid (F14-6: they were shut with the old fee
// in them, and every save was refused).
watch(() => props.job, now => {
  if (!now) return
  const w = asText(now), paid = (now.fee_cash ?? 0) > 0
  if (service.value === was.service) service.value = w.service
  if (rider.value === was.rider) rider.value = w.rider
  if (track.value === was.track_url) track.value = w.track_url
  if (paid || fee.value === was.fee) fee.value = w.fee
  if (paid || feeBy.value === was.fee_by) feeBy.value = w.fee_by
  was = w
})
const error = ref('')
const busy = ref(false)
const copied = ref(false)
const name = computed(() => service.value.trim())
const used = computed(() => (props.names ?? []).filter(Boolean))
// left empty: no fee written down (0)
const feeMinor = computed(() => fee.value.trim() === '' ? 0 : toMinor(fee.value))
const feeOk = computed(() => Number.isFinite(feeMinor.value) && feeMinor.value >= 0)
const ready = computed(() => !!order.value && !!name.value)
// paid at the counter as it left: the fee and who pays stay (COURIER_FEE_PAID)
const feePaid = computed(() => props.job?.fee_cash ?? 0)
// written down just now, the courier at the counter: the hand-over sheet, with the order as the server has it now
const handing = ref<{ order: Order; job: CourierJob } | null>(null)
const bookedMsg = ref('')
async function handRefresh() {
  emit('refresh')
  const h = handing.value
  if (!h) return
  try { const o = await get<Order>(`/merchant/orders/${h.order.id}`); if (o.courier) handing.value = { order: o, job: o.courier } } catch { /* the sheet says what it can */ }
}
// the bag can go now: packed (or a failed delivery back at the store)
const canHand = computed(() => !!order.value && packed(order.value))
// the customer pays the courier and the order charges its own delivery fee: they would pay twice (§14.1)
const twice = computed(() => feeBy.value === 'customer' && (order.value?.totals?.delivery_fee ?? 0) > 0 ? order.value!.totals.delivery_fee : 0)

// what the courier's app asks for: where, which door, who and their number, the cash to take at the door, and the
// courier's fee when the customer pays it
const forCourier = (o: Order) => [addrText(o), o.address_unit ? `${t('of.address_unit')} ${o.address_unit}` : '', o.address_note,
  [o.customer_name, o.contact_phone || o.customer_phone].filter(Boolean).join(' '),
  paidUp(o) ? '' : t('dsp.cr.collect', { s: money(doorDue(o), o.currency) }),
  feeBy.value === 'customer' && feeOk.value && feeMinor.value > 0 ? t('dsp.cr.fee_at_door', { s: money(feeMinor.value, o.currency) }) : ''].filter(Boolean).join('\n')
async function copy() {
  if (!order.value) return
  try { await navigator.clipboard.writeText(forCourier(order.value)); copied.value = true } catch { copied.value = false }
}

// while the request is on its way the sheet stays, to say what came of it
// (review 21f1e0c F14-7)
function shut() { if (!busy.value) emit('close') }
// hand: the courier is at the counter, the bag goes now
async function send(hand: boolean) {
  const o = order.value
  if (!o || busy.value) return
  if (!ready.value) { error.value = t('dsp.cr.need'); return }
  if (!feeOk.value) { error.value = t('dsp.cr.bad_fee'); return }
  if (hand && !canHand.value) return
  const url = track.value.trim()
  if (url && !/^https?:\/\//.test(url)) { error.value = t('dsp.cr.bad_url'); return }
  busy.value = true; error.value = ''
  const body = { service: name.value, rider: rider.value.trim(), track_url: url, fee: feeMinor.value, fee_by: feeBy.value }
  try {
    if (props.job) {
      const old = { service: was.service, rider: was.rider, track_url: was.track_url, fee: was.fee ? toMinor(was.fee) : 0, fee_by: was.fee_by }
      const changed = Object.fromEntries(Object.entries(body).filter(([k, v]) => v !== old[k as keyof typeof old]))
      await api('PATCH', `/merchant/orders/${o.id}/courier`, { ...changed, job_id: props.job.id })
      emit('done', t('dsp.cr.edited', { no: o.public_no }))
    } else if (hand) {
      // written down first; the hand-over sheet then says what the courier hands over and what the store pays it
      // (§14.2), and sends the amount it showed (another one now is said, not recorded: LQ3)
      const now = await post<Order>(`/merchant/orders/${o.id}/courier`, body)
      bookedMsg.value = t('dsp.cr.booked', { no: o.public_no, s: name.value })
      if (now.courier) handing.value = { order: now, job: now.courier }
      else emit('done', bookedMsg.value)
    } else {
      await post(`/merchant/orders/${o.id}/courier`, body)
      emit('done', t('dsp.cr.booked', { no: o.public_no, s: name.value }))
    }
  } catch (e) {
    // the board is read again, and the sheet shows the order as it is now (F14-5)
    if (e instanceof ApiError && e.status === 409) emit('refresh')
    error.value = courierError(e, o)
  } finally { busy.value = false }
}
</script>

<template>
  <CourierHandSheet v-if="handing" :key="'ch' + handing.job.id" :order="handing.order" :job="handing.job" fresh
    @close="emit('done', bookedMsg)" @done="m => emit('done', m)" @refresh="handRefresh" />
  <div v-else class="d-mask" @click.self="shut">
    <div class="d-dlg cr" data-testid="dp-courier-sheet">
      <h3>{{ order ? t(job ? 'dsp.cr.edit_title' : 'dsp.cr.title', { no: order.public_no }) : t('dsp.cr.btn') }}</h3>
      <div v-if="error" class="banner bad" data-testid="dp-courier-error">{{ error }}</div>

      <template v-if="order">
        <p v-if="!job" class="cr-hint">{{ t('dsp.cr.hint') }}</p>
        <label><span class="cr-l">{{ t('dsp.cr.service') }}</span>
          <input v-model="service" class="input" maxlength="40" :placeholder="t('dsp.cr.service_ph')" data-testid="dp-courier-name"></label>
        <div v-if="used.length" class="cr-used"><span class="muted">{{ t('dsp.cr.used') }}</span>
          <button v-for="s in used" :key="s" type="button" :class="{ on: name === s }" :data-service="s" @click="service = s">{{ s }}</button></div>
        <label><span class="cr-l">{{ t('dsp.cr.rider') }}</span>
          <input v-model="rider" class="input" maxlength="100" :placeholder="t('dsp.cr.rider_ph')" data-testid="dp-courier-rider"></label>
        <label><span class="cr-l">{{ t('dsp.cr.track') }}</span>
          <input v-model="track" class="input" maxlength="500" placeholder="https://" data-testid="dp-courier-track"></label>
        <label><span class="cr-l">{{ t('dsp.cr.fee') }}</span>
          <input v-model="fee" class="input fee" inputmode="decimal" placeholder="0.00" :disabled="feePaid > 0" data-testid="dp-courier-fee"></label>
        <div class="cr-by" role="radiogroup" :aria-label="t('dsp.cr.fee_by')"><span class="cr-l">{{ t('dsp.cr.fee_by') }}</span>
          <button v-for="b in FEE_BY" :key="b" type="button" role="radio" :aria-checked="feeBy === b" :class="{ on: feeBy === b }" :data-fee-by="b"
            :disabled="feePaid > 0" data-testid="dp-courier-fee-by" @click="feeBy = b">{{ t('dsp.cr.fee_by.' + b) }}</button></div>
        <p v-if="feePaid > 0" class="cr-hint" data-testid="dp-courier-fee-paid">{{ t('dsp.cr.fee_paid', { s: money(feePaid, order.currency) }) }}</p>
        <p v-if="twice" class="d-alert warn" data-testid="dp-courier-twice">{{ t('dsp.cr.fee_twice', { s: money(twice, order.currency) }) }}</p>
        <div class="cr-card">
          <div><ZoneTag v-if="order.zone_name" class="d-zone" :name="order.zone_name" :color="order.zone_color" /> <b>{{ order.address_line }}</b><template v-if="order.address_unit"> · {{ t('of.address_unit') }} {{ order.address_unit }}</template></div>
          <div class="muted small">{{ order.customer_name }} · {{ shopPhone(order.contact_phone || order.customer_phone) }} ·
            <span v-if="paidUp(order)" class="d-paid">{{ t('dsp.paid') }}</span>
            <span v-else class="d-due" data-testid="dp-courier-due">{{ t('dsp.cr.pay_first', { s: money(doorDue(order), order.currency) }) }}</span></div>
          <div v-if="!paidUp(order)" class="cr-pay muted small">{{ t('dsp.cr.pay_hint') }}</div>
          <!-- the customer chose to have the change stored: a courier cannot, and they are told (docs/CHANGE_TO_BALANCE_DESIGN.md §4.8) -->
          <p v-if="!paidUp(order) && order.tender_change && !order.tender_change.done && order.tender_change.store > 0" class="d-alert warn" data-testid="dp-courier-change">
            {{ t('zl.cr.warn', { s: money(order.tender_change.store, order.currency) }) }}</p>
          <button type="button" class="lnk" data-testid="dp-courier-copy" @click="copy">{{ copied ? t('dsp.cr.copied') : t('dsp.cr.copy') }}</button>
        </div>
      </template>
      <p v-else-if="ok.length > 1" class="d-alert warn" data-testid="dp-courier-one">{{ t('dsp.cr.one') }}</p>

      <!-- why the other picked orders cannot go -->
      <p v-if="withRider.length" class="d-alert warn">{{ t('dsp.cr.has_rider', { nos: withRider.map(o => o.public_no).join('、') }) }}</p>

      <div class="row">
        <template v-if="order && job">
          <button type="button" class="btn" :disabled="busy" data-testid="dp-courier-cancel" @click="shut">{{ t('dsp.cancel') }}</button>
          <button type="button" class="btn primary" :disabled="!ready || busy" data-testid="dp-courier-save" @click="send(false)">{{ t('dsp.cr.save') }}</button>
        </template>
        <template v-else-if="order">
          <button type="button" class="btn" :disabled="busy" data-testid="dp-courier-cancel" @click="shut">{{ t('dsp.cancel') }}</button>
          <button type="button" class="btn" :disabled="!ready || busy || !canHand" :title="canHand ? undefined : t('dsp.cr.go_hand_no')"
            data-testid="dp-courier-hand" @click="send(true)">{{ t('dsp.cr.go_hand') }}</button>
          <button type="button" class="btn primary" :disabled="!ready || busy" data-testid="dp-courier-go" @click="send(false)">{{ t('dsp.cr.go') }}</button>
        </template>
        <button v-else type="button" class="btn" data-testid="dp-courier-close" @click="emit('close')">{{ t('dsp.close') }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.d-mask { position: fixed; inset: 0; background: rgba(30, 20, 14, .45); z-index: 50; display: grid; place-items: center; padding: 16px; }
.d-dlg { background: var(--card); border-radius: 14px; padding: 16px; width: min(460px, 100%); display: grid; gap: 10px; max-height: calc(100vh - 32px); overflow: auto; }
.d-dlg h3 { margin: 0; font-size: 17px; }
.cr-hint { margin: -4px 0 0; color: var(--muted); font-size: 12.5px; }
.row { display: flex; gap: 8px; margin-top: 2px; justify-content: flex-end; flex-wrap: wrap; }
.cr-l { display: block; font-size: 12.5px; color: var(--muted); margin-bottom: 3px; }
label .input { width: 100%; box-sizing: border-box; }
label .input.fee { max-width: 160px; }
.cr-used { display: flex; gap: 6px; flex-wrap: wrap; align-items: center; margin-top: -4px; font-size: 12.5px; }
.cr-used button { font: inherit; font-size: 12.5px; padding: 2px 9px; border-radius: 999px; border: 1px solid var(--line); background: var(--card); color: inherit; cursor: pointer; }
.cr-used button.on { border-color: var(--brand); color: var(--brand); font-weight: 700; }
.cr-card { border: 1px solid var(--line); border-radius: 11px; padding: 8px 10px; display: grid; gap: 4px; font-size: 13.5px; }
.d-zone { font-size: 11px; font-weight: 800; padding: 0 5px; }
.d-paid { font-size: 11.5px; font-weight: 700; color: #1d7a46; background: #e3f4ea; border-radius: 9px; padding: 0 7px; white-space: nowrap; }
.cr-pay { margin-top: -2px; }
.cr-by { display: flex; gap: 6px; flex-wrap: wrap; align-items: center; }
.cr-by .cr-l { width: 100%; margin-bottom: 0; }
.cr-by button { font: inherit; font-size: 13px; padding: 4px 10px; border-radius: 8px; border: 1px solid var(--line); background: var(--card); color: inherit; cursor: pointer; }
.cr-by button.on { border-color: #2f6fb0; color: #2f6fb0; background: #eaf2fb; font-weight: 700; }
.cr-by button:disabled { opacity: .55; cursor: not-allowed; }
.d-due { font-size: 11.5px; font-weight: 700; color: #7a5200; background: #fff4d6; border-radius: 9px; padding: 0 7px; white-space: nowrap; }
.lnk { justify-self: start; background: none; border: 0; padding: 0; color: var(--d-blue, #2f5f8a); font: inherit; font-size: 12.5px; cursor: pointer; }
.d-alert.warn { margin: 0; background: #fff4d6; color: #7a5200; border-radius: 8px; padding: 6px 9px; font-size: 12.5px; }
</style>

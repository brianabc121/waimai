<script setup lang="ts">
// Sending an order with an outside courier (docs/DISPATCH_DESIGN.md §20, §23, §26; PRICING_CHECK.md PS5, PS6):
// the staff book it in the courier's app and write down here the platform's name (any: no list, the platforms
// differ by country), who came for the bag and the tracking link; the fee may be left out. Any packed order
// without a rider of the store goes, one at a time, cash on delivery too: the courier hands the store what is to
// collect at the door as it leaves (brian 2026-12-21), the card says how much, and the order is paid (cash). The
// fee is kept for reference and is no part of any total.
import { computed, ref } from 'vue'
import { ApiError, post } from '../api'
import { money, t, toMinor } from '../i18n'
import { shopPhone } from '../phoneText'
import { addrText } from '../place'
import type { Order } from '../types'
import '../dispatch'
import '../change'
import HandoffCheckRow from './HandoffCheckRow.vue'
import ZoneTag from './ZoneTag.vue'
import { checkText, isCheckError } from '../handoffStaff'

// check: the store checks the ticket before a delivery leaves (docs/HANDOFF_CHECK_DESIGN.md §6.1, 图 05): the staff
// types the 3 digits from the bag they hand the courier. names: the platforms this store typed before, the last first.
const props = defineProps<{ orders: Order[]; currency: string; check?: boolean; names?: string[] }>()
const emit = defineEmits<{ close: []; done: [msg: string]; refresh: [] }>()

// a rider of the store has it: take it back first (HAS_RIDER); any other goes, whatever is to collect (PS5), a
// failed delivery back at the store too (its rider is taken off it, docs/DELIVERY_FAIL_DESIGN.md SB2)
const hasRider = (o: Order) => !!o.delivery && o.delivery.status !== 'failed'
const withRider = computed(() => props.orders.filter(hasRider))
const ok = computed(() => props.orders.filter(o => !hasRider(o)))
const order = computed(() => ok.value.length === 1 ? ok.value[0] : null)
// what the courier hands the store as it leaves and collects at the door, in cash as the board shows it (PS1,
// LQ4); 0: paid
const doorDue = (o: Order) => o.payment_status === 'paid' ? 0 : Math.max(0, o.cash_due ?? o.due ?? 0)
const paidUp = (o: Order) => o.payment_status === 'paid' || (o.due ?? 0) <= 0

const service = ref('')
const rider = ref('')
const fee = ref('')
const track = ref('')
const error = ref('')
const busy = ref(false)
const copied = ref(false)
const name = computed(() => service.value.trim())
const used = computed(() => (props.names ?? []).filter(Boolean))
// left empty: no fee written down (0)
const feeMinor = computed(() => fee.value.trim() === '' ? 0 : toMinor(fee.value))
const feeOk = computed(() => Number.isFinite(feeMinor.value) && feeMinor.value >= 0)
const digits = ref('')
const row = ref<InstanceType<typeof HandoffCheckRow> | null>(null)
// the digits are asked of the orders the server checks: a store's goods order. A parcel's has no ticket number, and
// any 3 digits passed for it (review 21f1e0c F14-13)
const needCheck = computed(() => !!props.check && !!order.value && (order.value.kind ?? 'goods') === 'goods')
const ready = computed(() => !!order.value && !!name.value && (!needCheck.value || digits.value.length === 3))

// what the courier's app asks for: where, which door, who and their number, and the cash to take at the door
const forCourier = (o: Order) => [addrText(o), o.address_unit ? `${t('of.address_unit')} ${o.address_unit}` : '', o.address_note,
  [o.customer_name, o.contact_phone || o.customer_phone].filter(Boolean).join(' '),
  paidUp(o) ? '' : t('dsp.cr.collect', { s: money(doorDue(o), o.currency) })].filter(Boolean).join('\n')
async function copy() {
  if (!order.value) return
  try { await navigator.clipboard.writeText(forCourier(order.value)); copied.value = true } catch { copied.value = false }
}

// while the request is on its way the sheet stays, to say what came of it
// (review 21f1e0c F14-7)
function shut() { if (!busy.value) emit('close') }
async function send() {
  const o = order.value
  if (!o || busy.value) return
  if (!ready.value) { error.value = !name.value ? t('dsp.cr.need') : t('hc.required'); return }
  if (!feeOk.value) { error.value = t('dsp.cr.bad_fee'); return }
  const url = track.value.trim()
  if (url && !/^https?:\/\//.test(url)) { error.value = t('dsp.cr.bad_url'); return }
  busy.value = true; error.value = ''
  try {
    // due: what the card showed the courier hands over; another amount now is said, not recorded (LQ3)
    await post(`/merchant/orders/${o.id}/courier`, { service: name.value, rider: rider.value.trim(), track_url: url, fee: feeMinor.value,
      due: doorDue(o), ...(needCheck.value && digits.value ? { check_digits: digits.value } : {}) })
    emit('done', t('dsp.cr.sent', { no: o.public_no, s: name.value }))
  } catch (e) {
    if (e instanceof ApiError && e.code === 'CHECK_WRONG') { row.value?.wrong(checkText(e)); return }
    // the board is read again, and the sheet shows the order as it is now (F14-5)
    if (e instanceof ApiError && e.code === 'AMOUNT_CHANGED') emit('refresh')
    error.value = e instanceof ApiError && e.code === 'AMOUNT_CHANGED' ? t('dsp.bk.changed', { no: o.public_no })
      : isCheckError(e) ? checkText(e) : (e as Error).message
  } finally { busy.value = false }
}
</script>

<template>
  <div class="d-mask" @click.self="shut">
    <div class="d-dlg cr" data-testid="dp-courier-sheet">
      <h3>{{ order ? t('dsp.cr.title', { no: order.public_no }) : t('dsp.cr.btn') }}</h3>
      <div v-if="error" class="banner bad" data-testid="dp-courier-error">{{ error }}</div>

      <template v-if="order">
        <p class="cr-hint">{{ t('dsp.cr.hint') }}</p>
        <label><span class="cr-l">{{ t('dsp.cr.service') }}</span>
          <input v-model="service" class="input" maxlength="40" :placeholder="t('dsp.cr.service_ph')" data-testid="dp-courier-name"></label>
        <div v-if="used.length" class="cr-used"><span class="muted">{{ t('dsp.cr.used') }}</span>
          <button v-for="s in used" :key="s" type="button" :class="{ on: name === s }" :data-service="s" @click="service = s">{{ s }}</button></div>
        <label><span class="cr-l">{{ t('dsp.cr.rider') }}</span>
          <input v-model="rider" class="input" maxlength="100" :placeholder="t('dsp.cr.rider_ph')" data-testid="dp-courier-rider"></label>
        <label><span class="cr-l">{{ t('dsp.cr.track') }}</span>
          <input v-model="track" class="input" maxlength="500" placeholder="https://" data-testid="dp-courier-track"></label>
        <label><span class="cr-l">{{ t('dsp.cr.fee') }}</span>
          <input v-model="fee" class="input fee" inputmode="decimal" placeholder="0.00" data-testid="dp-courier-fee"></label>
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
        <HandoffCheckRow v-if="needCheck" ref="row" :order="{ order_id: order.id, public_no: order.public_no }" :head="t('hc.sh.cr')" :sub="t('hc.sh.cr_sub')"
          @ok="d => digits = d" @reset="digits = ''" />
      </template>
      <p v-else-if="ok.length > 1" class="d-alert warn" data-testid="dp-courier-one">{{ t('dsp.cr.one') }}</p>

      <!-- why the other picked orders cannot go -->
      <p v-if="withRider.length" class="d-alert warn">{{ t('dsp.cr.has_rider', { nos: withRider.map(o => o.public_no).join('、') }) }}</p>

      <div class="row">
        <template v-if="order">
          <button type="button" class="btn" :disabled="busy" data-testid="dp-courier-cancel" @click="shut">{{ t('dsp.cancel') }}</button>
          <button type="button" class="btn primary" :disabled="!ready || busy" data-testid="dp-courier-go" @click="send">{{ t('dsp.cr.go') }}</button>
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
.d-due { font-size: 11.5px; font-weight: 700; color: #7a5200; background: #fff4d6; border-radius: 9px; padding: 0 7px; white-space: nowrap; }
.lnk { justify-self: start; background: none; border: 0; padding: 0; color: var(--d-blue, #2f5f8a); font: inherit; font-size: 12.5px; cursor: pointer; }
.d-alert.warn { margin: 0; background: #fff4d6; color: #7a5200; border-radius: 8px; padding: 6px 9px; font-size: 12.5px; }
</style>

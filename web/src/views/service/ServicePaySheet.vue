<script setup lang="ts">
// Payment of a service order at the desk, like a table's bill: the guest's
// coupons for service orders, the discount at checkout, cash, card or online
// (docs/ORDER_KIND_DESIGN.md §6.4, K3, K7). The server prices every choice.
import { computed, onMounted, ref, watch } from 'vue'
import { ApiError, get, post } from '../../api'
import { money, pick, t, toMinor } from '../../i18n'
import { can } from '../../session'
import { pctText } from '../../checkout'
import type { Adjust, Order, PayChoice, PayOptions, Totals } from '../../types'
import type { ServiceCheckout } from '../../service'
import AdjustSheet from '../checkout/AdjustSheet.vue'
import PayPicker from '../checkout/PayPicker.vue'
import ApproveDialog from '../ApproveDialog.vue'
import '../dine/strings'

const props = defineProps<{ order: Order }>()
const emit = defineEmits<{ close: []; paid: [] }>()
const m = (v: number) => money(v, props.order.currency)
const error = ref(''), busy = ref(false)

const payOpts = ref<PayOptions | null>(null)
const choice = ref<PayChoice>({ type: 'cash', channel_id: 0 })
const coupons = ref<number[]>([])
const adjust = ref<Adjust | null>(null)
const bill = ref<ServiceCheckout | null>(null)
let turn = 0
async function price() {
  const mine = ++turn
  try {
    const b = await post<ServiceCheckout>(`/merchant/service-orders/${props.order.id}/checkout-preview`, { coupon_ids: coupons.value, adjust: adjust.value })
    if (mine === turn) { bill.value = b; error.value = '' }
  } catch (e) { if (mine === turn) error.value = (e as Error).message }
}
onMounted(async () => {
  void price()
  payOpts.value = await get<PayOptions>(`/merchant/branches/${props.order.branch_id}/pay-options`).catch(() => null)
})
watch([coupons, adjust], () => { void price() }, { deep: true })
const tot = computed<Totals>(() => bill.value?.totals ?? props.order.totals)
function toggleCoupon(id: number) { coupons.value = coupons.value.includes(id) ? coupons.value.filter(x => x !== id) : [...coupons.value, id] }

// the discount at checkout: without the permission a manager approves first
const adjOpen = ref(false), approving = ref(false), approval = ref('')
function openAdjust() { if (can('checkout.discount') || approval.value) adjOpen.value = true; else approving.value = true }
function approved(token: string) { approving.value = false; approval.value = token; adjOpen.value = true }
const previewAdj = async (a: Adjust) => (await post<ServiceCheckout>(`/merchant/service-orders/${props.order.id}/checkout-preview`, { coupon_ids: coupons.value, adjust: a })).totals
function setAdjust(a: Adjust | null) { adjOpen.value = false; adjust.value = a }
const adjLabel = computed(() => {
  const a = adjust.value, x = tot.value
  if (!a) return t('ck.adj_none')
  const parts: string[] = []
  if (a.percent_bp) parts.push(`${pctText(a.percent_bp)} −${m(x.staff_discount ?? 0)}`)
  if (a.mode === 'round') parts.push(`${t('ck.round_off')} −${m(x.round_off ?? 0)}`)
  if (a.mode === 'set_total') parts.push(a.amount === 0 ? t('ck.free') : `${t('ck.set_off')} −${m(x.round_off ?? 0)}`)
  return parts.join(' · ') + (a.reason ? ` · ${a.reason}` : '')
})

const due = computed(() => Math.max(0, tot.value.total - (props.order.credit_paid ?? 0)))
const recv = ref('')
const received = computed(() => recv.value ? toMinor(recv.value) : due.value)
const change = computed(() => received.value - due.value)
const ready = computed(() => !!bill.value && !busy.value && change.value >= 0 && (choice.value.type !== 'online' || !!choice.value.channel_id))
async function pay() {
  if (!ready.value) return
  busy.value = true; error.value = ''
  try {
    await post(`/merchant/service-orders/${props.order.id}/pay`, {
      coupon_ids: coupons.value, adjust: adjust.value, expected_total: tot.value.total, expected_manifest_version: props.order.manifest_version,
      amount_received: choice.value.type === 'cash' ? received.value : due.value, pay_type: choice.value.type, pay_channel_id: choice.value.channel_id, note: '',
    }, adjust.value && approval.value ? { 'X-Approval': approval.value } : undefined)
    emit('paid')
  } catch (e) {
    if (e instanceof ApiError && e.code === 'VERSION_CONFLICT') { error.value = t('bk.changed'); void price() }
    else error.value = (e as Error).message
  }
  busy.value = false
}
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <div class="sheet sps" data-testid="svc-pay">
      <div class="sheet-head row between"><h2>{{ t('bk.pay_title', { no: order.public_no }) }}</h2><button class="btn link" @click="emit('close')">✕</button></div>
      <div class="sheet-body sps-body">
      <div v-if="error" class="banner bad">{{ error }}</div>
      <div class="kv"><span>{{ t('bk.subtotal') }}</span><span>{{ m(tot.subtotal) }}</span></div>
      <div v-if="tot.promotion_discount || tot.discount" class="kv promo"><span>{{ t('ok.tab_service') }} · {{ pick(tot.promotion_name, tot.promotion_name_en) }}</span>
        <span>−{{ m(tot.promotion_discount ?? tot.discount) }}</span></div>
      <template v-if="bill?.coupons.length">
        <div class="muted small">{{ t('bk.coupons') }}</div>
        <label v-for="c in bill.coupons" :key="c.id" class="cp" :class="{ off: !c.usable }">
          <input type="checkbox" :checked="coupons.includes(c.id)" :disabled="!c.usable && !coupons.includes(c.id)" data-testid="svc-coupon" @change="toggleCoupon(c.id)" />
          <span class="grow">{{ pick(c.name, c.name_en) }}</span><span>{{ m(c.value) }}</span></label>
      </template>
      <div v-for="c in bill?.applied ?? []" :key="'a' + c.id" class="kv promo"><span>{{ pick(c.name, c.name_en) }}</span><span>−{{ m(c.amount) }}</span></div>
      <button class="kv adj" data-testid="svc-adj" @click="openAdjust"><span>{{ t('ck.adj') }}</span><span>{{ adjLabel }} ›</span></button>
      <div v-if="tot.service_charge" class="kv"><span>{{ t('dd.service') }}</span><span>{{ m(tot.service_charge) }}</span></div>
      <div v-if="tot.tax_amount" class="kv muted"><span>{{ tot.tax_inclusive ? t('dd.tax_incl') : t('dd.tax') }} {{ tot.tax_rate_bp / 100 }}%</span><span>{{ m(tot.tax_amount) }}</span></div>
      <div v-if="order.credit_paid" class="kv promo"><span>{{ t('co.credit_line') }}</span><span>−{{ m(order.credit_paid) }}</span></div>
      <div class="due"><span>{{ t('dd.due') }}</span><b data-testid="svc-due">{{ m(due) }}</b></div>
      <PayPicker v-model="choice" :options="payOpts" />
      <template v-if="choice.type === 'cash'">
        <label class="recv"><span class="muted">{{ t('dd.received') }}</span><input v-model="recv" inputmode="decimal" :placeholder="(due / 100).toFixed(2)" data-testid="svc-received" /></label>
        <div class="kv"><span>{{ t('dd.change') }}</span><b :class="{ bad: change < 0 }">{{ change < 0 ? t('dd.short') : m(change) }}</b></div>
      </template>
      </div>
      <div class="sheet-foot"><button class="btn primary block" :disabled="!ready" data-testid="svc-pay-go" @click="pay">{{ t('bk.pay_go', { amount: m(due) }) }}</button></div>
    </div>
    <AdjustSheet v-if="adjOpen" :currency="order.currency" :initial="adjust" :preview="previewAdj" @close="adjOpen = false" @apply="setAdjust" />
    <ApproveDialog v-if="approving" :branch-id="order.branch_id" perm="checkout.discount" :what="t('ck.adj')" @approved="approved" @close="approving = false" />
  </div>
</template>

<style scoped>
.sps { max-width: 480px; }
.sps-body { display: grid; gap: 8px; }
.kv { display: flex; justify-content: space-between; gap: 10px; border: 0; background: none; font: inherit; padding: 2px 0; text-align: start; }
.kv.promo { color: var(--brand); }
.kv.adj { cursor: pointer; color: inherit; }
.cp { display: flex; gap: 8px; align-items: center; }
.cp.off { opacity: .5; }
.cp .grow { flex: 1; }
.due { display: flex; justify-content: space-between; font-size: 18px; border-top: 1px dashed var(--line, #eadfce); padding-top: 8px; }
.due b { color: var(--brand); }
.recv { display: grid; gap: 4px; }
.bad { color: var(--bad); }
</style>

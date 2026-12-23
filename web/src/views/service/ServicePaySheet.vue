<script setup lang="ts">
// Payment of a service order at the desk, like a table's bill: the guest's
// coupons for service orders, the discount at checkout, the guest's session
// cards a line at a time (BK6), cash, card or online, and tips on top (G8)
// (docs/ORDER_KIND_DESIGN.md §6.4, K3, K7). The server prices every choice.
import { computed, onMounted, ref, watch } from 'vue'
import { ApiError, get, post } from '../../api'
import { money, pick, t, toMinor } from '../../i18n'
import { can } from '../../session'
import { pctText } from '../../checkout'
import type { Adjust, Order, PayChoice, PayOptions, Totals } from '../../types'
import { lineName, serviceLines, type ServiceCheckout } from '../../service'
import { packErr, type PackChoice } from '../../packs'
import { cashOffLine, payCashOff } from '../../cash'
import AdjustSheet from '../checkout/AdjustSheet.vue'
import PayPicker from '../checkout/PayPicker.vue'
import ApproveDialog from '../ApproveDialog.vue'
import '../dine/strings'

const props = defineProps<{ order: Order }>()
const emit = defineEmits<{ close: []; paid: []; stale: [] }>()
const m = (v: number) => money(v, props.order.currency)
const error = ref(''), busy = ref(false)

const payOpts = ref<PayOptions | null>(null)
const choice = ref<PayChoice>({ type: 'cash', channel_id: 0 })
const coupons = ref<number[]>([])
const adjust = ref<Adjust | null>(null)
const bill = ref<ServiceCheckout | null>(null), stale = ref(false)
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
// the order read again (it changed while open): priced on what it is now
watch(() => props.order.manifest_version, () => { void price() })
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

// The guest's cards (BK6): one card pays for one service line; a card with
// uses left may pay for several lines. What it pays leaves the bill as it is.
const packSel = ref<Record<number, number>>({})
const packLines = computed(() => {
  const by = new Map<number, PackChoice[]>()
  for (const c of bill.value?.packs ?? []) by.set(c.line_id, [...(by.get(c.line_id) ?? []), c])
  return serviceLines(props.order).filter(i => by.has(i.id)).map(i => ({ line: i, choices: by.get(i.id)! }))
})
const chosenPacks = computed(() => packLines.value.flatMap(l => {
  const c = l.choices.find(x => x.pack_id === packSel.value[l.line.id]); return c ? [c] : []
}))
const packSum = computed(() => chosenPacks.value.reduce((s, c) => s + c.value, 0))
// a card has as many uses as it has left, over all the lines
const packFull = (c: PackChoice, line: number) => packSel.value[line] !== c.pack_id
  && chosenPacks.value.filter(x => x.pack_id === c.pack_id).length >= c.uses_left
function setPack(line: number, v: string) { const n = Number(v); const x = { ...packSel.value }; if (n) x[line] = n; else delete x[line]; packSel.value = x }

// tips on top of the bill (G8): to the order's people, paid like the bill or another way
const people = computed(() => {
  const m = new Map<number, string>()
  for (const i of serviceLines(props.order)) if (i.svc?.staff_id) m.set(i.svc.staff_id, i.svc.staff_name)
  return [...m].map(([id, name]) => ({ id, name }))
})
const tips = ref<{ staff_id: number; amount: string }[]>([])
const tipSame = ref(true)
const tipChoice = ref<PayChoice>({ type: 'cash', channel_id: 0 })
const tipList = computed(() => tips.value.filter(x => x.staff_id && toMinor(x.amount) > 0).map(x => ({ staff_id: x.staff_id, amount: toMinor(x.amount) })))
const tipSum = computed(() => tipList.value.reduce((s, x) => s + x.amount, 0))
const tipWay = computed<PayChoice>(() => tipSame.value ? choice.value : tipChoice.value)
function addTip() { tips.value = [...tips.value, { staff_id: people.value[0]?.id ?? 0, amount: '' }] }

// the store balance used before pays what the cards leave (never more than the bill)
const fromCredit = computed(() => Math.min(props.order.credit_paid ?? 0, Math.max(0, tot.value.total - packSum.value)))
const due = computed(() => Math.max(0, tot.value.total - fromCredit.value - packSum.value))
// cash tips paid with a cash bill come in the same hand
const cashTips = computed(() => choice.value.type === 'cash' && tipWay.value.type === 'cash' ? tipSum.value : 0)
// in cash the bill is taken to the smallest unit of the country's money
// (docs/CASH_CHANGE_DESIGN.md §5.2, LQ4); the tips are as given
const cashOff = computed(() => choice.value.type === 'cash' ? payCashOff(due.value, payOpts.value) : 0)
const toTake = computed(() => due.value - cashOff.value)
const recv = ref('')
// what was typed as received counts for cash only: paid another way, the
// sum is taken as due (review 5b80f72 F08-12)
const received = computed(() => choice.value.type === 'cash' && recv.value ? toMinor(recv.value) : toTake.value + cashTips.value)
const change = computed(() => received.value - toTake.value - cashTips.value)
const ready = computed(() => !!bill.value && !busy.value && change.value >= 0 && (choice.value.type !== 'online' || !!choice.value.channel_id)
  && (!tipSum.value || tipWay.value.type !== 'online' || !!tipWay.value.channel_id) && tipList.value.length === tips.value.length)
async function pay() {
  if (!ready.value) return
  busy.value = true; error.value = ''; stale.value = false
  try {
    await post(`/merchant/service-orders/${props.order.id}/pay`, {
      coupon_ids: coupons.value, adjust: adjust.value, expected_total: tot.value.total, expected_manifest_version: props.order.manifest_version,
      amount_received: choice.value.type === 'cash' ? received.value : due.value, pay_type: choice.value.type, pay_channel_id: choice.value.channel_id, note: '',
      packs: chosenPacks.value.map(c => ({ pack_id: c.pack_id, line_id: c.line_id })),
      tips: tipList.value, tip_pay_type: tipList.value.length ? tipWay.value.type : '', tip_pay_channel_id: tipList.value.length ? tipWay.value.channel_id : 0,
    }, adjust.value && approval.value ? { 'X-Approval': approval.value } : undefined)
    emit('paid')
  } catch (e) {
    // the order changed under the sheet: it is read again, and the bill with
    // it (review 5b80f72 F08-25). The bill is asked for again here too, not
    // only when the order's version moves: a coupon used up elsewhere or run
    // out answers VERSION_CONFLICT with the order as it was, and the sheet
    // then kept the old bill and failed the same way at every press (review
    // 21f1e0c F08+F09a+F09b-3). The numbers are the server's, as before.
    if (e instanceof ApiError && e.code === 'VERSION_CONFLICT') { stale.value = true; emit('stale'); void price() }
    else error.value = packErr(e)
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
      <div v-if="stale" class="banner warn" data-testid="svc-pay-stale">{{ t('bk.changed') }}</div>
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
      <template v-if="packLines.length">
        <div class="muted small">{{ t('pk.k.title') }}</div>
        <label v-for="l in packLines" :key="l.line.id" class="pk">
          <span class="grow">{{ lineName(l.line) }}</span>
          <select :value="packSel[l.line.id] ?? 0" data-testid="svc-pack" @change="setPack(l.line.id, ($event.target as HTMLSelectElement).value)">
            <option :value="0">—</option>
            <option v-for="c in l.choices" :key="c.pack_id" :value="c.pack_id" :disabled="packFull(c, l.line.id)">
              {{ t('pk.k.use', { name: c.name, value: m(c.value) }) }} · {{ t('pk.k.left', { n: c.uses_left }) }}</option>
          </select>
        </label>
      </template>
      <div v-if="packSum" class="kv promo" data-testid="svc-pack-sum"><span>{{ t('pk.k.line') }}</span><span>−{{ m(packSum) }}</span></div>
      <div v-if="fromCredit" class="kv promo"><span>{{ t('co.credit_line') }}</span><span>−{{ m(fromCredit) }}</span></div>
      <div class="due"><span>{{ t('dd.due') }}</span><b data-testid="svc-due">{{ m(due) }}</b></div>
      <div v-if="cashOff" class="kv cash-off" data-testid="svc-cash-off"><span>{{ cashOffLine(cashOff, order.currency) }}</span><b>{{ m(toTake) }}</b></div>
      <PayPicker v-if="due > 0 || tipSum" v-model="choice" :options="payOpts" />

      <div v-if="people.length" class="tips" data-testid="svc-tips">
        <div class="row between"><span class="muted small">{{ t('tip.title') }}</span>
          <button v-if="tips.length < 5" type="button" class="btn small" data-testid="svc-tip-add" @click="addTip">＋ {{ t('tip.add') }}</button></div>
        <div v-for="(x, i) in tips" :key="i" class="tip-row">
          <select v-model.number="x.staff_id" :aria-label="t('tip.to')" data-testid="svc-tip-to"><option v-for="p in people" :key="p.id" :value="p.id">{{ p.name }}</option></select>
          <input v-model="x.amount" inputmode="decimal" :placeholder="t('tip.amount')" data-testid="svc-tip-amount" />
          <button type="button" class="btn link small" @click="tips = tips.filter((_, j) => j !== i)">{{ t('tip.remove') }}</button>
        </div>
        <template v-if="tipSum">
          <label class="row small"><input v-model="tipSame" type="checkbox" data-testid="svc-tip-same" /> {{ t('tip.way') }}：{{ t('tip.same') }}</label>
          <PayPicker v-if="!tipSame" v-model="tipChoice" :options="payOpts" />
          <div class="small muted">{{ t('tip.hint') }}</div>
        </template>
      </div>

      <template v-if="choice.type === 'cash' && (due > 0 || cashTips)">
        <label class="recv"><span class="muted">{{ t('dd.received') }}</span><input v-model="recv" inputmode="decimal" :placeholder="((toTake + cashTips) / 100).toFixed(2)" data-testid="svc-received" /></label>
        <div class="kv"><span>{{ t('dd.change') }}</span><b :class="{ bad: change < 0 }">{{ change < 0 ? t('dd.short') : m(change) }}</b></div>
      </template>
      </div>
      <div class="sheet-foot">
        <div v-if="tipSum" class="small muted with" data-testid="svc-with-tips">{{ t('tip.with', { due: m(toTake), tips: m(tipSum), all: m(toTake + tipSum) }) }}</div>
        <button class="btn primary block" :disabled="!ready" data-testid="svc-pay-go" @click="pay">{{ t('bk.pay_go', { amount: m(toTake + tipSum) }) }}</button></div>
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
.kv.cash-off { background: #fdf3d6; color: #8a5a12; font-weight: 700; border-radius: 6px; padding: 4px 8px; }
.recv { display: grid; gap: 4px; }
.bad { color: var(--bad); }
.pk { display: flex; gap: 8px; align-items: center; }
.pk .grow { flex: 1; min-width: 0; }
.pk select { max-width: 60%; }
.tips { display: grid; gap: 6px; border-top: 1px dashed var(--line, #eadfce); padding-top: 8px; }
.tip-row { display: grid; grid-template-columns: 1fr 110px auto; gap: 6px; align-items: center; }
.with { text-align: center; margin-bottom: 6px; }
</style>

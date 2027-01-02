<script setup lang="ts">
// A table's bill by round, what can be done to each dish (serve, one more,
// rush, void with a tapped reason), and taking payment with tapped amounts
// (docs/DINE_IN_ORDER_DESIGN.md §8, §9).
import { seqText } from '../../seq'
import { featureOn } from '../../features'
import { useNow } from '../../now'
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ApiError, get, post } from '../../api'
import { refused } from '../../retry'
import { money, pick, t, toMinor } from '../../i18n'
import { can } from '../../session'
import { pctText, payText } from '../../checkout'
import type { Adjust, Bill, DinePresets, Item, Order, OrderItem, PayChoice, PayOptions, Totals } from '../../types'
import CreditSpend from '../CreditSpend.vue'
import TableBalance, { type BalanceAsk } from './TableBalance.vue'
import '../../credit'
import '../../balanceFirst'
import '../../addresses'
import AdjustSheet from '../checkout/AdjustSheet.vue'
import PayPicker from '../checkout/PayPicker.vue'
import ApproveDialog from '../ApproveDialog.vue'
import type { DeskLine } from './DineOrder.vue'
import { presetList, sinceText } from './strings'
import VoidSheet from '../VoidSheet.vue'
import { session } from '../../session'
import { voidNote, voidsOf } from '../../voids'
import ItemRows from '../ItemRows.vue'
import { savedRows } from '../../itemRows'
import { staffWords } from '../../itemWords'
import { cashKeys, cashOffLine, cashRule, payCashOff, type CashRule } from '../../cash'

const props = defineProps<{ bill: Bill; presets: DinePresets | null; currency: string; country: string; phone: boolean; payFirst: boolean; items?: Map<number, Item> }>()
const emit = defineEmits<{ back: []; update: [bill: Bill]; again: [line: DeskLine]; closed: []; add: []; move: []; guests: []; release: [] }>()
// 堂食下单 off (docs/MERCHANT_FEATURES_DESIGN.md §22.2): guests order by the
// table's code; here is no 加单 nor 再来一份, and the table is moved, its
// guests changed or it is let go from the bill itself
const ordering = computed(() => featureOn('dine_orders'))
const m = (v: number) => money(v, props.currency)
const now = useNow(30000)
const error = ref('')

// ---- rounds ----
const rounds = computed(() => {
  const by = new Map<number, OrderItem[]>()
  for (const it of props.bill.order.items) {
    if (!by.has(it.batch_seq)) by.set(it.batch_seq, [])
    by.get(it.batch_seq)!.push(it)
  }
  return [...by.entries()].sort((a, b) => a[0] - b[0]).map(([seq, items]) => ({ seq, items, first: items[0] }))
})
function source(it: OrderItem) {
  if (it.batch_source === 'staff') return it.batch_by ? t('dd.src.staff', { name: it.batch_by }) : t('dd.src.staff0')
  return t(`dd.src.${it.batch_source}`)
}
// by the store's clock, as the rest of the bill (review 5b80f72 F02-37)
const clock = (iso?: string) => iso ? new Date(iso).toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit', timeZone: props.bill.order.timezone || undefined }) : ''
function st(it: OrderItem): [string, string] {
  if (it.prep_status === 'cancelled') return ['void', t('dd.st.void')]
  if (it.served_at) return ['served', t('dd.st.served')]
  if (it.prep_status === 'ready') return ['ready', t('dd.st.ready')]
  const n = it.batch_at ? Math.max(0, Math.floor((now.value - new Date(it.batch_at).getTime()) / 60000)) : 0
  return ['cook', it.batch_at ? t('dd.st.cook_m', { n }) : t('dd.st.cook')]
}
// a line's choices as every page writes them (itemRows.ts)
const billRows = (it: OrderItem) => savedRows(it, staffWords(props.currency))

const sel = ref<number | null>(null)
async function act(it: OrderItem, action: 'serve' | 'rush') {
  error.value = ''
  try { const b = await post<Bill>(`/merchant/bill-items/${it.id}/${action}`, {}); own(b); emit('update', b) } catch (e) { error.value = (e as Error).message }
}
// Lines from before options kept their id are matched by name against the menu.
function again(it: OrderItem) {
  const menu = props.items?.get(it.item_id)
  const ids = it.options.map(o => o.option_id || menu?.groups.flatMap(g => g.options).find(x => x.name === o.name)?.id || 0).filter(Boolean)
  emit('again', { item_id: it.item_id, option_ids: ids, note_tags: (it.note_tags ?? []).map(x => x.id), note: it.note })
}

// ---- void (docs/VOID_ITEM_DESIGN.md §8.2): the shared sheet, with this store's reasons ----
const voiding = ref<OrderItem | null>(null)
const reasons = computed(() => props.presets?.void_reasons?.length ? presetList(props.presets, 'void_reasons') : undefined)
function startVoid(it: OrderItem) { voiding.value = it }
function voided(b: Bill) { voiding.value = null; sel.value = null; own(b); emit('update', b) }

// ---- payment ----
const paying = ref(props.payFirst || !props.phone)
const o = computed(() => props.bill.order)
const live = computed(() => o.value.items.filter(i => i.prep_status !== 'cancelled'))
// 厨房 off: nobody marks the dishes, a dish is served from here and what
// was sent is made by the time the table pays (§22, GJ26)
const kitchen = featureOn('kitchen')
const cooking = computed(() => kitchen ? live.value.filter(i => i.prep_status === 'pending' || i.prep_status === 'preparing').length : 0)
// how the guests pay: cash, card or an online method the store takes (§6.1)
const payOpts = ref<PayOptions | null>(null)
onMounted(async () => {
  try { payOpts.value = await get<PayOptions>(`/merchant/branches/${o.value.branch_id}/pay-options`) } catch (e) { error.value = (e as Error).message }
})
const choice = ref<PayChoice>({ type: 'cash', channel_id: 0 })
const pay = reactive({ digits: '', manifest: 0, busy: false })
const cashLike = computed(() => choice.value.type === 'cash')
watch(() => choice.value.type, ty => { if (ty !== 'cash') pay.digits = '' })

// the discount at checkout (§5): none until someone sets it; without the
// permission a manager approves first
const adjust = ref<Adjust | null>(null)
const adjTotals = ref<Totals | null>(null)
const adjOpen = ref(false)
const approval = ref('')
const approving = ref(false)
const notice = ref('')
function openAdjust() {
  if (can('checkout.discount') || approval.value) adjOpen.value = true
  else approving.value = true
}
function approved(token: string, name: string) {
  approving.value = false; approval.value = token
  notice.value = t('ck.approved', { name }); adjOpen.value = true
}
// repricing: the discount chosen is being asked again for the bill as it is
// now (repreview below); previewNo tells the last asking from one overtaken
const repricing = ref(false)
// asked and not answered: the discount stays chosen and nothing is collected until it is
const unpriced = ref(false)
let previewNo = 0
const previewAdj = (a: Adjust) => post<Totals>(`/merchant/orders/${o.value.id}/adjust-preview`, a)
function setAdjust(a: Adjust | null, tot: Totals | null) {
  adjOpen.value = false
  adjust.value = a; adjTotals.value = a ? tot : null
  // chosen anew: an answer still on its way for the one before is not this one's
  previewNo++; repricing.value = false; unpriced.value = false
}
const tot = computed(() => adjTotals.value ?? o.value.totals)
const adjLabel = computed(() => {
  const a = adjust.value, x = adjTotals.value
  if (!a || !x) return t('ck.adj_none')
  const parts: string[] = []
  // of the bill as it is now, once it is known
  const off = (v = 0) => repricing.value ? '…' : `−${m(v)}`
  if (a.percent_bp) parts.push(`${pctText(a.percent_bp)} ${off(x.staff_discount)}`)
  if (a.mode === 'round') parts.push(`${t('ck.round_off')} ${off(x.round_off)}`)
  if (a.mode === 'set_total') parts.push(a.amount === 0 ? t('ck.free') : `${t('ck.set_off')} ${off(x.round_off)}`)
  return parts.join(' · ') + (a.reason ? ` · ${a.reason}` : '')
})

function resetPay(manifest = o.value.manifest_version) { pay.digits = ''; pay.manifest = manifest; adjust.value = null; adjTotals.value = null; previewNo++; repricing.value = false; unpriced.value = false }
resetPay()
// The bill changed under the cashier (another device): what was typed is
// for the old bill. The cashier's own change (a void, the balance paid) is
// not "changed" news: its version is taken as it comes (review 5b80f72 F02-31).
let ownManifest = 0
// On a slow line the notice of the cashier's own change, and the bill read for
// it, come before the answer: it looked like another device's, and the
// discount chosen was gone. What went is put back once the answer says whose
// change it was.
let gone: { manifest: number; adjust: Adjust | null; totals: Totals | null; digits: string } | null = null
function own(b: Bill | Order) {
  ownManifest = 'order' in b ? b.order.manifest_version : b.manifest_version
  const was = gone
  gone = null
  if (!was || was.manifest !== ownManifest || o.value.manifest_version !== ownManifest || adjust.value || pay.digits) return
  adjust.value = was.adjust; adjTotals.value = was.totals; pay.digits = was.digits
  if (error.value === t('bill_changed')) error.value = ''
  void repreview()
}
watch(() => o.value.manifest_version, v => {
  if (!pay.manifest || v === pay.manifest) return
  if (v === ownManifest) { pay.manifest = v; void repreview(); return }
  gone = { manifest: v, adjust: adjust.value, totals: adjTotals.value, digits: pay.digits }
  resetPay(); error.value = t('bill_changed')
})
// The discount chosen was worked out by the server for the bill as it was:
// after the cashier's own change (a void) it is asked again for the bill as
// it is, and until the answer comes nothing is shown to collect and nothing
// can be closed. The panel went on saying 900.00 of a bill that had become
// 720.00, and the close was refused with all that was typed thrown away
// (review 21f1e0c F02-7). What was typed is kept. Only the server's no takes
// the discount off: an answer that was lost (a weak signal, a deploy) did
// too, and the guests were asked the full price (review d70f746 F02+F03+F04-4).
async function repreview() {
  const a = adjust.value
  if (!a) return
  const n = ++previewNo
  repricing.value = true; unpriced.value = false
  try {
    const x = await previewAdj(a)
    if (n === previewNo && adjust.value === a) adjTotals.value = x
  } catch (e) {
    if (n !== previewNo || adjust.value !== a) return
    if (!refused(e)) { unpriced.value = true; return }
    // the discount does not fit the bill any more: taken off, and said so
    resetPay(); error.value = t('bill_changed')
  }
  if (n === previewNo) repricing.value = false
}
// amounts are typed in major units; the bill is in minor units
// what is still collected: the bill less what the customer's store balance paid (docs/REFUND_BALANCE_DESIGN.md §5)
const total = computed(() => tot.value.total)
const due = computed(() => Math.max(0, tot.value.total - (o.value.credit_paid ?? 0)))
const spending = ref(false)
// The balance paid: the discount chosen stays (it is asked again for the
// bill as it is), only the cash typed is for the amount before. It was all
// thrown away, so a 9 折 chosen before the balance paid was gone with the
// balance having paid the bill before it (review 21f1e0c F02-3).
function spent(order: Order) {
  spending.value = false; spendFor.value = null
  own(order); emit('update', { ...props.bill, order })
  pay.digits = ''; pay.manifest = order.manifest_version
  void repreview()
}
// 顾客余额 (docs/BALANCE_FIRST_DESIGN.md §4.5): a guest or a number looked up pays with a texted code
const balBox = ref<InstanceType<typeof TableBalance> | null>(null)
const spendFor = ref<BalanceAsk | null>(null)
function spendFrom(who: BalanceAsk) { spendFor.value = who; spending.value = true }
// checking out without the balance of a customer who has one: asked once (Q9)
const balAsked = ref(false)
const balAsk = ref<BalanceAsk | null>(null)
function askNo() { balAsked.value = true; balAsk.value = null; void close() }
function askYes() { const k = balAsk.value; balAsked.value = true; balAsk.value = null; if (k) balBox.value?.start(k) }
// in cash, taken to the smallest unit of the country's money (docs/CASH_CHANGE_DESIGN.md §5.2, LQ4)
const cashOff = computed(() => cashLike.value ? payCashOff(due.value, payOpts.value) : 0)
const cashDue = computed(() => due.value - cashOff.value)
const received = computed(() => pay.digits ? toMinor(pay.digits) : cashDue.value)
const change = computed(() => received.value - cashDue.value)
const canClose = computed(() => !cooking.value && !repricing.value && change.value >= 0 && !pay.busy && (choice.value.type !== 'online' || !!choice.value.channel_id))
// the quick amounts: the notes of the store's country just above the bill
// (docs/CASH_CHANGE_DESIGN.md §5.1), in whole units of money
const rule = ref<CashRule | null>(null)
watch(() => o.value.branch_id, async b => { rule.value = await cashRule(b) }, { immediate: true })
const quick = computed(() => cashKeys(cashDue.value, rule.value).map(v => v / 100))
function key(k: string) {
  if (k === '⌫') { pay.digits = pay.digits.slice(0, -1); return }
  if (pay.digits.length >= 9) return
  if ((pay.digits === '' || pay.digits === '0') && (k === '0' || k === '00')) return
  pay.digits += k
}
async function close() {
  if (!canClose.value) return
  const k = balBox.value?.known
  if (!balAsked.value && k && due.value > 0) { balAsk.value = k; return }
  pay.busy = true; error.value = ''
  try {
    const b = await post<Bill>(`/merchant/table-sessions/${props.bill.session_id}/close`,
      { expected_manifest_version: pay.manifest, amount_received: cashLike.value ? received.value : due.value, pay_type: choice.value.type,
        pay_channel_id: choice.value.channel_id, adjust: adjust.value, expected_total: total.value, note: '' },
      adjust.value && approval.value ? { 'X-Approval': approval.value } : undefined)
    emit('update', b)
    done.value = true
    approval.value = ''
  } catch (e) {
    if (e instanceof ApiError && e.code === 'APPROVAL_INVALID') { approval.value = ''; error.value = t('ck.approval_used') }
    else if (e instanceof ApiError && e.code === 'VERSION_CONFLICT' && e.details?.reason !== 'promotion_used_up' && adjust.value) error.value = t('ck.changed')
    else if (e instanceof ApiError && e.code === 'VERSION_CONFLICT') error.value = t('bill_changed')
    else if (e instanceof ApiError && e.code === 'ITEMS_IN_PROGRESS') error.value = t('dd.cooking_block', { n: e.details?.count ?? '' })
    else error.value = (e as Error).message
    // what was typed is kept for another try, unless the bill is not the one
    // it was typed for (review 5b80f72 F02-31)
    if (e instanceof ApiError && (e.code === 'VERSION_CONFLICT' || e.code === 'QUOTE_CHANGED')) resetPay()
  }
  pay.busy = false
}
const done = ref(false)
</script>

<template>
  <div class="dd-billwrap">
    <div class="dd-top">
      <button class="dd-back" data-testid="dd-back" @click="emit('back')"><span class="rtl-flip">‹</span> {{ t('dd.back_tables') }}</button>
      <span class="dd-chip">{{ bill.table_name }}<small>{{ t('dd.guests_n', { n: bill.guests }) }} · {{ sinceText(bill.opened_at, now) }}</small></span>
      <span v-if="bill.order.day_seq" class="dd-pill seq" data-testid="dd-bill-seq">{{ seqText(bill.order) }}</span>
      <span v-if="!phone" class="dd-pill">{{ bill.order.public_no }}</span>
      <span class="sp"></span>
      <button v-if="bill.status === 'open' && ordering" class="dd-topbtn" data-testid="dd-bill-add" @click="emit('add')">{{ t('dd.add') }}</button>
      <template v-else-if="bill.status === 'open'">
        <button class="dd-topbtn" data-testid="dd-bill-move" @click="emit('move')">{{ t('dd.move') }}</button>
        <button class="dd-topbtn" data-testid="dd-bill-guests" @click="emit('guests')">{{ t('dd.guests_btn') }}</button>
        <button v-if="!bill.order.items.length" class="dd-topbtn" data-testid="dd-bill-release" @click="emit('release')">{{ t('dd.release') }}</button>
      </template>
    </div>
    <div v-if="error" class="banner bad dd-banner" @click="error = ''">{{ error }}</div>
    <div class="dd-bbody">
      <section v-if="!phone || !paying" class="dd-bill" data-testid="dd-bill-list">
        <div v-if="bill.tags.length" class="dd-chiprow pad"><span v-for="x in bill.tags" :key="x" class="dd-tag">{{ x }}</span></div>
        <template v-for="r in rounds" :key="r.seq">
          <div class="round"><b>{{ t('dd.round_head', { n: r.seq }) }}</b> {{ clock(r.first.batch_at) }} · {{ source(r.first) }}
            <template v-if="r.first.round_tags?.length"> · {{ r.first.round_tags.join(' · ') }}</template></div>
          <template v-for="it in r.items" :key="it.id">
            <button class="bi" :class="{ on: sel === it.id, void: it.prep_status === 'cancelled' }" :disabled="it.prep_status === 'cancelled' || bill.status !== 'open'"
              data-testid="dd-bill-item" @click="sel = sel === it.id ? null : it.id">
              <span class="nm"><span v-if="it.gift" class="gift-tag" data-testid="gift-tag">{{ t('gf.tag') }}</span>{{ it.name }}<small v-if="it.prep_status === 'cancelled' && voidsOf(bill.order, it).length" data-testid="dd-void-note">{{ voidsOf(bill.order, it).map(v => voidNote(v)).join(' / ') }}</small>
                <small v-else-if="it.prep_status === 'cancelled' && it.void_reason">{{ t('dd.voided', { r: it.void_reason }) }}</small>
                <ItemRows v-else :rows="billRows(it)" /></span>
              <span class="q">×{{ it.qty }}</span>
              <span><span class="dd-st" :class="st(it)[0]">{{ st(it)[1] }}</span><span v-if="it.rush_at && !it.served_at && it.prep_status !== 'cancelled'" class="dd-st rush">{{ t('dd.st.rush') }}</span></span>
              <span class="p">{{ m(it.line_total) }}</span>
            </button>
            <div v-if="sel === it.id" class="acts">
              <button class="dd-ch" :disabled="(kitchen && it.prep_status !== 'ready') || !!it.served_at" data-testid="dd-serve" @click="act(it, 'serve')">{{ t('dd.serve') }}</button>
              <button v-if="ordering" class="dd-ch" data-testid="dd-again" @click="again(it)">{{ t('dd.again') }}</button>
              <button v-if="kitchen" data-help="dd-rush" class="dd-ch" :disabled="!(it.prep_status === 'pending' || it.prep_status === 'preparing')" data-testid="dd-rush" @click="act(it, 'rush')">{{ it.rush_at ? t('dd.rushed') : t('dd.rush') }}</button>
              <button data-help="dd-void" class="dd-ch red" data-testid="dd-void" @click="startVoid(it)">{{ t('dd.void') }}</button>
            </div>
          </template>
        </template>
        <div v-if="!rounds.length" class="dd-empty">{{ t('dd.not_ordered') }}<template v-if="!ordering"><br><small data-testid="dd-scan-hint">{{ t('gj.o.scan') }}</small></template></div>
        <div v-if="phone && bill.status === 'open'" class="dd-pfoot"><span>{{ t('dd.due') }} <b>{{ repricing ? '…' : m(due) }}</b></span>
          <button class="dd-big gold" data-testid="dd-pay" @click="paying = true">{{ t('dd.pay') }}</button></div>
      </section>

      <section v-if="paying && bill.status === 'open'" class="dd-pay" data-testid="dd-pay-panel">
        <div class="ph"><div class="dd-lbl">{{ t('dd.pay_title') }}</div><button v-if="phone" class="lnk" @click="paying = false">✕</button></div>
        <TableBalance v-if="can('order.handle', 'table.use', 'order.manual')" ref="balBox" :order="o" :session-id="bill.session_id" :currency="currency"
          :due="repricing ? 0 : due" @spend="spendFrom" />
        <div class="kv"><span>{{ t('dd.items_n', { n: live.reduce((s, i) => s + i.qty, 0) }) }}</span><span>{{ m(o.totals.subtotal) }}</span></div>
        <div v-if="o.totals.discount" class="kv promo" data-testid="dd-promo"><span>{{ t('ck.tab_dine') }} · {{ pick(o.totals.promotion_name, o.totals.promotion_name_en) }}</span><span>−{{ m(o.totals.discount) }}</span></div>
        <div v-if="o.totals.service_charge" class="kv"><span>{{ t('dd.service') }}</span><span>{{ m(o.totals.service_charge) }}</span></div>
        <div v-if="o.totals.tax_amount" class="kv"><span>{{ o.totals.tax_inclusive ? t('dd.tax_incl') : t('dd.tax') }} {{ o.totals.tax_rate_bp / 100 }}%</span><span>{{ m(o.totals.tax_amount) }}</span></div>
        <button data-help="dd-adj" class="kv adj" :class="{ set: !!adjust }" data-testid="dd-adj" @click="openAdjust">
          <span>{{ t('ck.adj') }}</span><span>{{ adjLabel }} <span class="rtl-flip">›</span></span></button>
        <div v-if="notice" class="muted small" data-testid="dd-approved">{{ notice }}</div>
        <div v-if="o.credit_paid" class="kv promo" data-testid="dd-credit"><span>{{ t('co.credit_line') }}</span><span>−{{ m(o.credit_paid) }}</span></div>
        <!-- the balance again while there is more to pay: one table, rounds after rounds (docs/BALANCE_FIRST_DESIGN.md Q5) -->
        <button v-if="(!o.credit_paid || due > 0) && can('order.handle', 'table.use', 'order.manual')" class="kv adj" :disabled="repricing" data-testid="dd-use-credit" @click="spending = true">
          <span>{{ o.credit_paid ? t('bf.d.more', { s: m(due) }) : t('sc.s.btn') }}</span><span class="rtl-flip">›</span></button>
        <div class="due" :aria-busy="repricing"><span>{{ t('dd.due') }}</span><b v-if="repricing" data-testid="dd-due-wait">…</b>
          <b v-else data-testid="dd-due"><s v-if="adjTotals && adjTotals.total !== o.totals.total" class="was">{{ m(o.totals.total) }}</s>{{ m(due) }}</b></div>
        <div v-if="unpriced" class="banner warn small row between" role="alert" data-testid="dd-unpriced">{{ t('dd.unpriced') }}
          <button type="button" class="btn small" data-testid="dd-reprice" @click="repreview">{{ t('retry') }}</button></div>
        <PayPicker v-model="choice" :options="payOpts" class="methods" />
        <template v-if="cashLike">
          <div v-if="cashOff && !repricing" class="kv cash-off" data-testid="dd-cash-off"><span>{{ cashOffLine(cashOff, currency) }}</span><b data-testid="dd-cash-due">{{ m(cashDue) }}</b></div>
          <div class="recv"><span class="muted">{{ t('dd.received') }}</span><b data-testid="dd-received">{{ repricing && !pay.digits ? '…' : m(received) }}</b></div>
          <div class="quick"><button :class="{ on: !pay.digits }" @click="pay.digits = ''">{{ t('dd.exact') }}</button>
            <button v-for="v in quick" :key="v" :class="{ on: pay.digits === String(v) }" data-testid="dd-quick" @click="pay.digits = String(v)">{{ m(v * 100) }}</button></div>
          <div class="dd-keys"><button v-for="k in ['1','2','3','4','5','6','7','8','9','00','0','⌫']" :key="k" @click="key(k)">{{ k }}</button></div>
          <div class="chg"><span>{{ t('dd.change') }}</span><b v-if="repricing">…</b><b v-else :class="{ bad: change < 0 }" data-testid="dd-change">{{ change < 0 ? t('dd.short') : m(change) }}</b></div>
        </template>
        <div class="pf">
          <div v-if="cooking" class="banner warn small">{{ t('dd.cooking_block', { n: cooking }) }}</div>
          <button data-help="dd-close" class="dd-big" :disabled="!canClose" data-testid="dd-close" @click="close">{{ t('dd.close') }}</button>
        </div>
      </section>
    </div>

    <CreditSpend v-if="spending" :order="o" :guest="spendFor?.guest" :phone="spendFor?.phone" :how="spendFor?.how" :auto-cap="spendFor?.autoCap"
      :expect="spendFor?.expect" :due="due" @done="spent" @close="spending = false; spendFor = null" />
    <!-- checking out without the balance (Q9): asked once, never stopped -->
    <div v-if="balAsk" class="dd-mask" @click.self="balAsk = null">
      <div class="dd-modal" data-testid="dd-balance-ask">
        <div class="mh"><h3>{{ t('bf.d.ask', { phone: balAsk.masked, s: m(balAsk.balance) }) }}</h3></div>
        <div class="mf"><button class="dd-big ghost" data-testid="dd-balance-ask-no" @click="askNo">{{ t('bf.d.ask_no') }}</button>
          <button class="dd-big" style="flex:2" data-testid="dd-balance-ask-yes" @click="askYes">{{ t('bf.d.ask_yes') }}</button></div>
      </div>
    </div>
    <AdjustSheet v-if="adjOpen" :currency="currency" :reasons="payOpts?.reasons" :initial="adjust" :bottom="phone" :preview="previewAdj"
      @close="adjOpen = false" @apply="setAdjust" />
    <ApproveDialog v-if="approving" :branch-id="o.branch_id" perm="checkout.discount" :what="t('ck.approve_what')" @approved="approved" @close="approving = false" />

    <!-- void: how many, why, and what the bill comes to -->
    <VoidSheet v-if="voiding" :item="voiding" :branch-id="session.branchId!" :currency="currency" bill :reasons="reasons" :bottom="phone" @done="voided" @close="voiding = null" />

    <!-- closed -->
    <div v-if="done" class="dd-mask">
      <div class="dd-modal" data-testid="dd-closed">
        <div class="mh"><h3>{{ t('dd.closed_title', { name: bill.table_name }) }}</h3></div>
        <div class="mb">
          <!-- the staff's discount at checkout, percent and round-off or a set total together, as the order page names it (J17) -->
          <div v-if="o.totals.staff_discount || o.totals.round_off" class="kv"><span>{{ t('ck.staff_disc') }}</span><b>−{{ m((o.totals.staff_discount ?? 0) + (o.totals.round_off ?? 0)) }}</b></div>
          <div v-if="o.credit_paid" class="kv"><span>{{ t('co.credit_line') }}</span><b>−{{ m(o.credit_paid) }}</b></div>
          <div v-if="o.totals.cash_round" class="kv" data-testid="dd-closed-cash-round"><span>{{ t('cc.rc') }}</span><b>{{ o.totals.cash_round > 0 ? '−' : '+' }}{{ m(Math.abs(o.totals.cash_round)) }}</b></div>
          <div class="kv"><span>{{ t('dd.due') }}</span><b data-testid="dd-closed-due">{{ m(Math.max(0, o.totals.total - (o.credit_paid ?? 0))) }}</b></div>
          <div class="kv"><span>{{ t('dd.received') }} · {{ payText(o) }}</span><b data-testid="dd-closed-received">{{ m(o.amount_received ?? 0) }}</b></div>
          <div v-if="(o.amount_received ?? 0) > o.totals.total - (o.credit_paid ?? 0)" class="kv"><span>{{ t('dd.change') }}</span><b>{{ m((o.amount_received ?? 0) - o.totals.total + (o.credit_paid ?? 0)) }}</b></div>
        </div>
        <div class="mf"><a class="dd-big ghost" :href="`/ticket/${o.id}`" target="_blank" rel="noopener">{{ t('dd.print') }}</a>
          <button class="dd-big" style="flex:2" data-testid="dd-done" @click="emit('closed')">{{ t('dd.done') }}</button></div>
      </div>
    </div>
  </div>
</template>

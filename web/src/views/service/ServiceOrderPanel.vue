<script setup lang="ts">
// One service order at the desk (docs/ORDER_KIND_DESIGN.md §8.2, effect
// picture 03): who, when, each service line with its person and its own
// start and finish, goods sold there, the amounts, and the buttons of its
// state. The services page, the calendar and the workbench open the same.
import OrderNoLine from '../OrderNoLine.vue'
import ZoneTag from '../ZoneTag.vue'
import { computed, ref, watch } from 'vue'
import { ApiError, get, post } from '../../api'
import { money, pick, t, whenText } from '../../i18n'
import { shopPhone } from '../../phoneText'
import { can } from '../../session'
import type { Order, OrderItem } from '../../types'
import { canServe, chosenText, closedSvc, feeLines, goodsLines, hm, optText, serviceLines, svcStatusText, svcTone } from '../../service'
import type { Desk } from './desk'
import StaffBookSheet from './StaffBookSheet.vue'
import ServicePaySheet from './ServicePaySheet.vue'
import ServiceNotesBox from './ServiceNotesBox.vue'
import RefundSheet from '../RefundSheet.vue'
import OrderEditPanel from '../OrderEditPanel.vue'
import { oldAddrText } from '../../orderEdit'
import '../../orders'
import { packErr, refundTip, type OrderTip } from '../../packs'
import '../../voids'
import './venue'

const props = defineProps<{ id: number; desk: Desk; tz: string }>()
const emit = defineEmits<{ changed: [o: Order]; close: [] }>()
const o = ref<Order | null>(null), error = ref(''), busy = ref(false)
// an answer for an order no longer open is dropped (review 5b80f72 F08-4)
async function load() {
  const id = props.id
  try {
    const got = await get<Order>(`/merchant/orders/${id}`)
    if (id === props.id) { o.value = got; error.value = '' }
  } catch (e) { if (id === props.id) error.value = (e as Error).message }
}
watch(() => props.id, () => { o.value = null; void load() }, { immediate: true })
defineExpose({ load })
const m = (v: number) => money(v, o.value?.currency ?? 'PHP')
const st = computed(() => o.value?.service?.status ?? '')
// changing who to reach, the note and, for a home visit, its address (docs/ORDER_EDIT_DESIGN.md §9, GZ12)
const editing = ref(false)
function edited(got: Order) {
  editing.value = false
  o.value = got
  emit('changed', got)
}
const svc = computed(() => o.value ? serviceLines(o.value) : [])
const fees = computed(() => o.value ? feeLines(o.value) : [])
const goods = computed(() => o.value ? goodsLines(o.value) : [])
const here = computed(() => ['arrived', 'in_service', 'to_pay'].includes(st.value))
const late = computed(() => st.value === 'booked' && !!o.value?.service && Date.now() > new Date(o.value.service.starts_at).getTime() + 15 * 60000)

// true when it went through: a picker is closed only then (review 5b80f72 F08-23)
async function act(path: string, body: unknown = {}) {
  if (!o.value) return false
  const id = o.value.id
  busy.value = true; error.value = ''
  try {
    const got = await post<Order>(`/merchant/service-orders/${id}/${path}`, body)
    if (id === props.id) o.value = got
    emit('changed', got)
    return true
  } catch (e) {
    // read again, or the next try goes out with the old version too
    if (e instanceof ApiError && e.code === 'VERSION_CONFLICT') { await load(); if (id === props.id && !error.value) error.value = t('bk.changed') }
    else if (id === props.id) error.value = e instanceof ApiError && e.code === 'TOO_EARLY' ? t('bk.too_early') : (e as Error).message
    return false
  } finally { busy.value = false }
}
function cancel() {
  const reason = prompt(t('bk.cancel_reason'))
  if (reason === null) return
  void act('cancel', { reason, by_guest: confirm(t('bk.cancel_by_guest')) })
}
function decline() {
  const reason = prompt(t('bk.decline_reason'))
  if (reason !== null) void act('confirm', { ok: false, reason })
}
const lineAct = (it: OrderItem, a: 'start' | 'finish') => act(`lines/${it.id}/${a}`)

// 换人: someone else does a line; reprice when the guest asked for them
const swapping = ref<OrderItem | null>(null), swapTo = ref(0), reprice = ref(false)
const swapStaff = computed(() => {
  const it = swapping.value && props.desk.itemById.value.get(swapping.value.item_id)
  return props.desk.staff.value.filter(s => s.active && (!it || canServe(it, s.id)) && s.id !== swapping.value?.svc?.staff_id)
})
async function swap() {
  if (!swapping.value || !swapTo.value || !o.value) return
  if (!await act('move', { lines: [{ line_id: swapping.value.id, staff_id: swapTo.value, reprice: reprice.value }], expected_version: o.value.version })) return
  swapping.value = null; swapTo.value = 0; reprice.value = false
}
// 加钟: one more stretch right after a line, by the same person
const extending = ref<OrderItem | null>(null)
async function extend(itemId: number) {
  if (!extending.value || !o.value) return
  if (!await act('add', { extend_line: extending.value.id, extend_item: itemId, expected_version: o.value.version })) return
  extending.value = null
}

const sheet = ref<'' | 'move' | 'add'>(''), paying = ref(false)
function sheetDone() { sheet.value = ''; void load().then(() => o.value && emit('changed', o.value)) }
function paid() { paying.value = false; void load().then(() => o.value && emit('changed', o.value)) }
// a table still timed is stopped first (G6): its time is cut into blocks and written, then the bill
async function checkout() {
  const tb = o.value?.service?.table
  if (tb === 'running' || tb === 'paused') {
    if (!confirm(t('vn.stop_ask'))) return
    if (!await act('timed', { action: 'stop', expected_version: o.value?.version })) return
  }
  paying.value = true
}
// money given back once paid (BK7: a line a card paid for gives the use back)
const refunding = ref(false), refundDone = ref('')
function refunded(x: Order, amount: number) {
  refunding.value = false; o.value = x; emit('changed', x)
  refundDone.value = amount ? t('vd.r.done', { s: m(amount) }) : t('pk.r.done_pack')
}
// a tip given back (G8): a step of its own, with why
async function backTip(x: OrderTip) {
  if (!o.value) return
  const note = prompt(t('tip.refund_ask'))
  if (!note?.trim()) return
  busy.value = true; error.value = ''
  try { await refundTip(o.value.branch_id, x.id, note.trim()); await load(); if (o.value) emit('changed', o.value) } catch (e) { error.value = packErr(e) }
  busy.value = false
}
const tipPay = (x: OrderTip) => x.pay_type === 'online' ? x.pay_method : t('ck.pt.' + x.pay_type)
const fromWhere = computed(() => o.value ? t('ok.src.' + (o.value.order_type ?? 'staff')) : '')
</script>

<template>
  <aside class="ox-panel sop" data-testid="svc-panel">
    <div v-if="error" class="banner bad" data-testid="svc-error" @click="error = ''">{{ error }}</div>
    <template v-if="o && o.service">
      <div class="h">
        <b class="ox-code no">{{ o.public_no }}</b>
        <span class="ox-pill" :class="svcTone(st)" data-testid="svc-status" :data-status="st">{{ svcStatusText(st) }}</span>
        <span class="grow"></span>
        <button v-if="['pending', 'booked'].includes(st) && can('order.edit')" class="btn small" data-testid="svc-edit" @click="editing = true">{{ t('oe.btn') }}</button>
        <button v-if="['pending', 'booked'].includes(st)" class="btn small" data-testid="svc-move" @click="sheet = 'move'">{{ t('bk.move') }}</button>
        <button class="btn link" :aria-label="t('bk.close')" @click="emit('close')">✕</button>
      </div>
      <OrderNoLine :no="o.order_no" />
      <div class="who">{{ o.customer_name || t('bk.walkin_guest') }}<span v-if="o.member_no" class="muted"> · {{ t('bk.member_no', { no: o.member_no }) }}</span>
        <span v-if="o.customer_phone" class="muted"> · {{ shopPhone(o.customer_phone) }}</span><span class="muted"> · {{ fromWhere }}</span></div>
      <div class="when">{{ hm(o.service.starts_at, tz) }}–{{ hm(o.service.ends_at, tz) }}
        <span v-if="o.service.checked_in_at" class="muted"> · {{ t('bk.arrived_at', { time: hm(o.service.checked_in_at, tz) }) }}</span>
        <span v-if="o.service.guests > 1" class="muted"> · {{ t('bk.guests_n', { n: o.service.guests }) }}</span></div>
      <div v-if="o.service_type === 'home'" class="small" data-testid="svc-panel-home">🏠 {{ [o.address_line, o.address_unit].filter(Boolean).join(' · ') }}<template v-if="o.zone_name"> <ZoneTag :name="o.zone_name" :color="o.zone_color" /></template>
        <div v-if="o.old_address" style="color:#92400e" data-testid="svc-panel-old-address">{{ t('od.old_address', { s: oldAddrText(o) }) }}</div></div>
      <div v-if="closedSvc(st)" class="ox-tip" data-testid="svc-closed"><b>{{ svcStatusText(st) }}</b>{{ o.service.cancel_reason || '' }} {{ t('bk.closed_no_money') }}</div>

      <div v-for="it in svc" :key="it.id" class="ln" data-testid="svc-line" :data-status="it.svc?.status">
        <div class="lt"><b>{{ pick(it.name, it.name_en) }}</b>
          <span v-if="it.svc?.status === 'in_service'" class="ox-pill brand">{{ t('bk.line.in_service') }}</span>
          <span v-else-if="it.svc?.status === 'done'" class="ox-pill">{{ t('bk.line.done') }}</span>
          <span class="grow"></span><span class="ox-money">{{ m(it.line_total) }}</span></div>
        <div class="muted small">
          <template v-if="o.service.guests > 1">{{ t('bk.guest_n', { n: it.svc?.guest ?? 1 }) }}<template v-if="it.svc?.guest_name"> {{ it.svc.guest_name }}</template> · </template>
          <template v-if="it.svc?.shape !== 'timed'">{{ it.svc?.staff_name || t('bk.nobody') }}<template v-if="it.svc?.staff2_name"> + {{ it.svc.staff2_name }}</template> · {{ chosenText(!!it.svc?.staff_chosen) }} · </template>{{ hm(it.svc?.starts_at, tz) }}–{{ hm(it.svc?.ends_at, tz) }}
          <template v-if="it.svc?.wait_from"> · {{ t('bk.wait', { from: hm(it.svc.wait_from, tz), to: hm(it.svc.wait_to, tz) }) }}</template>
          <template v-if="it.svc?.resource_name"> · {{ it.svc.resource_name }}</template>
          <template v-if="optText(it)"> · {{ optText(it) }}</template>
          <template v-if="it.svc?.extends_id"> · {{ t('bk.extension') }}</template></div>
        <div v-if="it.svc?.pack_name" class="small pk" data-testid="svc-line-pack">{{ t('pk.k.paid_by', { name: it.svc.pack_name, value: m(it.svc.pack_value ?? 0) }) }}</div>
        <!-- a table charged by the time is opened, moved and stopped on the tables page -->
        <div v-if="!closedSvc(st) && st !== 'done' && it.svc?.shape !== 'timed'" class="la">
          <button v-if="it.svc?.status === 'waiting' && ['booked', 'pending', 'arrived', 'in_service'].includes(st)" class="btn small" data-testid="svc-swap" @click="swapping = it; swapTo = 0">{{ t('bk.swap') }}</button>
          <button v-if="here && it.svc?.status !== 'waiting'" class="btn small" data-testid="svc-extend" @click="extending = it">{{ t('bk.extend') }}</button>
          <button v-if="here && it.svc?.status === 'waiting'" class="btn small primary" :disabled="busy" data-testid="svc-start" @click="lineAct(it, 'start')">{{ t('bk.start') }}</button>
          <button v-if="here && it.svc?.status === 'in_service'" class="btn small" :disabled="busy" data-testid="svc-finish" @click="lineAct(it, 'finish')">{{ t('bk.finish') }}</button>
        </div>
        <div v-if="swapping === it" class="pickrow">
          <select v-model.number="swapTo" data-testid="svc-swap-to"><option :value="0">{{ t('bk.swap_to') }}</option>
            <option v-for="s in swapStaff" :key="s.id" :value="s.id">{{ s.name }}{{ s.level_name ? ' · ' + s.level_name : '' }}</option></select>
          <label class="small"><input v-model="reprice" type="checkbox" /> {{ t('bk.reprice') }}</label>
          <button class="btn small primary" :disabled="!swapTo || busy" data-testid="svc-swap-go" @click="swap">{{ t('bk.ok') }}</button>
          <button class="btn small link" @click="swapping = null">{{ t('bk.cancel') }}</button>
        </div>
        <div v-if="extending === it" class="pickrow">
          <button v-for="x in desk.services.value" :key="x.id" class="btn small" data-testid="svc-extend-item" @click="extend(x.id)">{{ pick(x.name, x.name_en) }} {{ m(x.price) }}</button>
          <button class="btn small link" @click="extending = null">{{ t('bk.cancel') }}</button>
        </div>
      </div>
      <div v-for="it in fees" :key="it.id" class="ln fee" data-testid="svc-fee"><div class="lt"><span>{{ pick(it.name, it.name_en) }}</span><span class="grow"></span><span class="ox-money">{{ m(it.line_total) }}</span></div></div>
      <div v-for="it in goods" :key="it.id" class="ln goods" data-testid="svc-goods"><div class="lt"><span>{{ pick(it.name, it.name_en) }} × {{ it.qty }}</span>
        <span class="ox-tag">{{ t('bk.goods_tag') }}</span><span class="grow"></span><span class="ox-money">{{ m(it.line_total) }}</span></div></div>

      <ServiceNotesBox v-if="!closedSvc(st) && svc.some(x => x.svc?.shape !== 'timed')" :key="o.id" :order-id="o.id" :branch-base="desk.base.value" :open="here || st === 'done'" />

      <div class="tot">
        <div class="kv"><span>{{ t('bk.subtotal') }}</span><span>{{ m(o.totals.subtotal) }}</span></div>
        <div v-if="o.totals.discount" class="kv promo"><span>{{ t('ok.tab_service') }} · {{ pick(o.totals.promotion_name, o.totals.promotion_name_en) }}</span><span>−{{ m(o.totals.discount) }}</span></div>
        <div class="kv big"><span>{{ st === 'done' ? t('bk.paid') : t('bk.estimate') }}</span><b data-testid="svc-total">{{ m(o.totals.total) }}</b></div>
        <div v-if="o.totals.tax_amount" class="muted small">{{ t('bk.tax_in', { amount: m(o.totals.tax_amount) }) }}</div>
        <div v-if="o.pack_paid" class="kv promo" data-testid="svc-pack-paid"><span>{{ t('pk.k.line') }}</span><span>{{ m(o.pack_paid) }}</span></div>
        <div v-if="o.credit_paid" class="kv promo"><span>{{ t('co.credit_line') }}</span><span>{{ m(o.credit_paid) }}</span></div>
        <div v-if="st === 'booked' || st === 'pending'" class="ox-tip small">{{ t('bk.k5_hint') }}</div>
      </div>

      <div v-if="o.tips?.length" class="tips" data-testid="svc-tip-list">
        <div class="muted small">{{ t('tip.title') }} · {{ t('tip.hint') }}</div>
        <div v-for="x in o.tips" :key="x.id" class="kv tip" :class="{ off: x.refunded_at }" data-testid="svc-tip">
          <span>{{ t('tip.line', { name: x.staff_name }) }} · {{ tipPay(x) }}<template v-if="x.refunded_at"> · {{ t('tip.refunded') }}（{{ x.refund_note }}）</template></span>
          <span class="row"><span class="ox-money">{{ m(x.amount) }}</span>
            <button v-if="!x.refunded_at && can('order.aftersale')" class="btn small link" :disabled="busy" data-testid="svc-tip-refund" @click="backTip(x)">{{ t('tip.refund') }}</button></span>
        </div>
      </div>

      <div v-if="o.refunds?.length || o.refund_open" class="refunds" data-testid="refunds">
        <div v-for="r in o.refunds" :key="r.id" class="small">{{ t('vd.r.row', { s: m(r.amount), m: r.method, r: r.reason, at: whenText(r.at, tz) }) }}
          <span class="muted"> · {{ r.lines.map(l => `${l.name} ×${l.qty}`).join('、') }}</span>
          <span v-if="r.pack_part" class="ox-tag" data-testid="refund-pack-tag">{{ t('pk.r.back', { s: m(r.pack_part) }) }}</span></div>
        <div v-if="refundDone" class="banner ok small" @click="refundDone = ''">{{ refundDone }}</div>
        <button v-if="o.refund_open" class="btn small" style="justify-self:start" data-testid="refund-btn" @click="refundDone = ''; refunding = true">{{ t('vd.r.btn') }}</button>
      </div>

      <div v-if="!closedSvc(st) && st !== 'done'" class="acts">
        <template v-if="st === 'pending'">
          <button class="btn primary" :disabled="busy" data-testid="svc-confirm" @click="act('confirm', { ok: true })">{{ t('bk.confirm') }}</button>
          <button class="btn danger" :disabled="busy" @click="decline">{{ t('bk.decline') }}</button>
        </template>
        <template v-if="st === 'booked'">
          <button class="btn primary" :disabled="busy" data-testid="svc-arrive" @click="act('arrive')">{{ t('bk.arrive') }}</button>
          <button class="btn" :class="{ danger: late }" :disabled="busy" data-testid="svc-no-show" @click="act('no-show')">{{ t('bk.no_show') }}</button>
          <button class="btn danger" :disabled="busy" data-testid="svc-cancel" @click="cancel">{{ t('bk.cancel_booking') }}</button>
        </template>
        <template v-if="here">
          <button class="btn" data-testid="svc-add" @click="sheet = 'add'">{{ t('bk.add_more') }}</button>
          <button class="btn primary" :disabled="busy" data-testid="svc-pay-open" @click="checkout">{{ t('bk.checkout') }}</button>
        </template>
      </div>
      <div v-if="st === 'no_show'" class="acts"><button class="btn" :disabled="busy" data-testid="svc-undo-no-show" @click="act('undo-no-show')">{{ t('bk.undo_no_show') }}</button></div>
    </template>
    <div v-else-if="!error" class="muted">{{ t('loading') }}</div>
    <StaffBookSheet v-if="sheet && o" :desk="desk" :mode="sheet" :order="o" :tz="tz" :currency="o.currency" @close="sheet = ''" @done="sheetDone" @stale="load()" />
    <ServicePaySheet v-if="paying && o" :order="o" @close="paying = false" @paid="paid" @stale="load()" />
    <RefundSheet v-if="refunding && o" :order="o" :branch-id="o.branch_id" @done="refunded" @close="refunding = false" />
    <OrderEditPanel v-if="editing && o" :key="'oe' + o.id + '.' + o.version" :order="o" :can-log="can('order.view')" @close="editing = false" @saved="edited" />
  </aside>
</template>

<style scoped>
.sop { display: grid; gap: 10px; align-content: start; }
.h { display: flex; align-items: center; gap: 8px; }
.h .no { font-size: 18px; }
.grow { flex: 1; }
.when { font-weight: 700; }
.ln { border: 1px solid var(--line); border-radius: 10px; padding: 10px; background: #fff; display: grid; gap: 4px; }
.ln.goods { background: #f6f9fd; }
.ln.fee { background: #fbf7ef; }
.lt { display: flex; align-items: center; gap: 8px; }
.la { display: flex; gap: 6px; justify-content: flex-end; flex-wrap: wrap; }
.pickrow { display: flex; gap: 6px; flex-wrap: wrap; align-items: center; }
.pickrow select { width: auto; }
.tot { border-top: 1px solid var(--line); padding-top: 8px; display: grid; gap: 4px; }
.kv { display: flex; justify-content: space-between; gap: 8px; }
.kv.promo { color: var(--brand); }
.kv.big { font-size: 17px; } .kv.big b { color: var(--brand); }
.pk { color: var(--brand); }
.tips, .refunds { display: grid; gap: 4px; border-top: 1px solid var(--line); padding-top: 8px; }
.kv.tip.off { opacity: .55; text-decoration: line-through; }
.kv .row { display: inline-flex; gap: 6px; align-items: center; }
.acts { display: flex; gap: 8px; flex-wrap: wrap; justify-content: flex-end; }
</style>

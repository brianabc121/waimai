<script setup lang="ts">
// The platform block of an order taken on a delivery platform
// (docs/ORDER_TYPES_DESIGN.md §7.4, §9): its number on the platform, who
// collects it, what the platform owes the store, the commission and other
// charges, what the platform took back, and the expected payout. Staff with
// "platform orders" may change the commission (with a reason), add or remove
// a charge and record a deduction. The amounts come from the server.
import { ref } from 'vue'
import { del, post, put } from '../api'
import { money, t, toMinor, whenText } from '../i18n'
import { can, session } from '../session'
import type { Order } from '../types'
import { bpToPct, platformName } from '../platforms'
import { stableKey } from '../retry'
import '../platformOrders'
import './openapi/platformStrings'

const props = defineProps<{ order: Order }>()
const emit = defineEmits<{ changed: [] }>()
const m = (v: number) => money(v, props.order.currency)
const form = ref<'' | 'commission' | 'fee' | 'deduct'>('')
const amt = ref(''), reason = ref(''), error = ref(''), busy = ref(false)
const commission = () => props.order.platform?.fees.find(f => f.kind === 'commission') ?? null
const others = () => props.order.platform?.fees.filter(f => f.kind === 'other') ?? []

function open(k: typeof form.value) {
  form.value = form.value === k ? '' : k
  error.value = ''; reason.value = ''
  amt.value = k === 'commission' ? String((commission()?.amount ?? 0) / 100) : ''
}
async function run(fn: () => Promise<unknown>) {
  error.value = ''; busy.value = true
  try { await fn(); form.value = ''; emit('changed') } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
const url = (s: string) => `/merchant/orders/${props.order.id}/${s}`
// A charge or a deduction is recorded once: pressing again, or trying again
// after a lost answer, sends the same Idempotency-Key until it is saved.
const keys = stableKey()
function save() {
  if (amt.value.trim() === '' || !isFinite(Number(amt.value))) { error.value = t('po.o.amount'); return }
  // a charge or a deduction is more than nothing, a commission is not less
  // (the server refuses them too, in English: review 5b80f72 F02-34)
  if (Number(amt.value) < 0 || (form.value !== 'commission' && toMinor(amt.value) <= 0)) { error.value = t('po.o.amount_pos'); return }
  if (!reason.value.trim()) { error.value = t('reason_required'); return }
  const body = { amount: toMinor(amt.value), reason: reason.value.trim() }
  if (form.value === 'commission') return run(() => put(url('platform-commission'), body))
  const path = form.value === 'fee' ? 'platform-fees' : 'platform-deductions'
  const key = keys.for({ order: props.order.id, path, body })
  return run(async () => { await post(url(path), body, { 'Idempotency-Key': key }); keys.done() })
}
// a pushed order's banners (mockup 06): the platform's amount when ours is not
// it, and its lines we did not know; only the owner matches items
const push = () => props.order.platform?.push ?? null
const owner = () => session.user?.roles.some(r => r.branch_id === session.branchId && r.role === 'owner') ?? false
const unmatchedNames = () => [...new Set(push()?.unmatched.map(u => u.name) ?? [])].join('、')
// what the platform paid less and is not recorded as taken back yet: once a
// deduction covers it there is nothing more to fill (review a8647ba G-1)
const diffLeft = () => Math.max(0, (push()?.difference ?? 0) - (props.order.platform?.deducted ?? 0))
// the deduction form, filled with what is left of it
function deductDiff() {
  open('deduct')
  amt.value = String(diffLeft() / 100)
}
const autoCommission = () => run(() => put(url('platform-commission'), { amount: null }))
// a charge is taken off only after being asked: there is no undoing it
function dropFee(f: { id: number; reason: string; amount: number }) {
  if (!confirm(t('po.o.delete_ask', { s: f.reason, amt: m(f.amount) }))) return
  return run(() => del(url(`platform-fees/${f.id}`)))
}
</script>

<template>
  <div v-if="order.platform" class="pblock" :style="{ '--pc': order.platform.color }" data-testid="platform-block">
    <div class="ph"><span class="pname">{{ platformName(order.platform) }}</span>
      <span>{{ t('po.o.no') }} <b data-testid="pb-no">{{ order.platform.order_no }}</b></span>
      <span class="tag">{{ t('po.pk.' + order.platform.pickup) }}</span></div>
    <template v-if="order.platform.push">
      <div class="kv small muted" data-testid="pb-push"><span>{{ t('oa.p.o.source', { partner: order.platform.push.partner_name }) }}</span>
        <span v-if="order.platform.push.commission_given">{{ t('oa.p.o.given') }}</span></div>
      <div v-if="order.platform.push.typed_first" class="banner small" data-testid="pb-typed-first">{{ t('oa.p.o.typed_first') }}</div>
      <!-- an order the store delivers itself: when the platform promised it, an address without a point, who received it hidden after 30 days -->
      <template v-if="order.platform.pickup === 'store'">
        <div v-if="order.platform.push.deliver_by" class="kv small" data-testid="pb-deliver-by"><span>{{ t('oa.p.o.deliver_by', { at: whenText(order.platform.push.deliver_by, order.timezone) }) }}</span></div>
        <div v-if="order.dest_lat == null && !order.platform.push.contact_masked_at" class="banner warn small" data-testid="pb-no-point">{{ t('oa.p.o.no_point') }}</div>
        <div v-if="order.platform.push.contact_masked_at" class="banner small" data-testid="pb-masked">{{ t('oa.p.o.masked') }}</div>
      </template>
      <div class="kv"><span>{{ t('oa.p.o.paid') }}</span><b data-testid="pb-push-paid">{{ m(order.platform.push.platform_paid) }}
        <span v-if="order.platform.push.amount_check === 'mismatch'" class="tag bad">{{ t('oa.p.diff', { d: m(Math.abs(order.platform.push.difference)) }) }}</span>
        <span v-else class="tag ok">{{ t('oa.p.ok') }}</span></b></div>
      <div v-if="order.platform.push.amount_check === 'mismatch'" class="banner bad small" data-testid="pb-mismatch">
        {{ t('oa.p.o.mismatch', { theirs: m(order.platform.push.platform_paid), ours: m(order.platform.push.our_total), d: m(Math.abs(order.platform.push.difference)) }) }}
        <button v-if="can('order.platform') && diffLeft() > 0" class="btn link small" data-testid="pb-deduct-diff" @click="deductDiff">{{ t('po.o.deduct') }}</button></div>
      <div v-if="order.platform.push.unmatched.length" class="banner warn small" data-testid="pb-unmatched">
        {{ t('oa.p.o.unmatched', { n: order.platform.push.unmatched.length, names: unmatchedNames() }) }}
        <router-link v-if="owner()" class="btn link small" :to="{ path: '/merchant/open-api', query: { tab: 'platforms' } }" data-testid="pb-go-match">{{ t('oa.p.o.go_match') }}</router-link></div>
      <div v-if="order.platform.push.rider_status" class="kv small" data-testid="pb-rider"><span>{{ t('oa.p.o.rider') }}</span>
        <span>{{ order.platform.push.rider_name }} · {{ t('oa.p.o.rider_st.' + order.platform.push.rider_status) }}<template v-if="order.platform.push.rider_at"> · {{ whenText(order.platform.push.rider_at) }}</template></span></div>
      <div v-if="order.platform.push.cancel_reason" class="banner small" data-testid="pb-cancel-reason">{{ t('oa.p.o.cancelled', { why: order.platform.push.cancel_reason }) }}</div>
    </template>
    <div class="kv"><span>{{ t('po.receivable') }}</span><b data-testid="pb-receivable">{{ m(order.platform.receivable) }}</b></div>
    <div class="kv"><span>{{ t('po.commission') }}
      <small v-if="commission()" class="muted">{{ commission()!.manual ? t('po.manual') + ' · ' + commission()!.reason : bpToPct(commission()!.rate_bp) + '% × ' + m(commission()!.base) }}</small></span>
      <b data-testid="pb-commission">−{{ m(order.platform.commission) }}</b></div>
    <div v-for="f in others()" :key="f.id" class="kv" data-testid="pb-fee"><span>{{ t('po.o.fees') }} · {{ f.reason }}
      <button v-if="can('order.platform')" class="btn link small" :disabled="busy" data-testid="pb-fee-del" @click="dropFee(f)">{{ t('po.o.delete') }}</button></span>
      <b>−{{ m(f.amount) }}</b></div>
    <div v-if="order.platform.deducted" class="kv"><span>{{ t('po.o.deducted') }}</span><b data-testid="pb-deducted">−{{ m(order.platform.deducted) }}</b></div>
    <div class="kv payout"><span>{{ t('po.payout') }}</span><b data-testid="pb-payout">{{ m(order.platform.payout) }}</b></div>
    <div v-if="can('order.platform')" class="acts">
      <button class="btn small" data-testid="pb-edit-commission" @click="open('commission')">{{ t('po.edit_commission') }}</button>
      <button v-if="commission()?.manual" class="btn small" :disabled="busy" data-testid="pb-auto-commission" @click="autoCommission">{{ t('po.auto_commission') }}</button>
      <button class="btn small" data-testid="pb-add-fee" @click="open('fee')">{{ t('po.o.add_fee') }}</button>
      <button class="btn small" data-testid="pb-deduct" @click="open('deduct')">{{ t('po.o.deduct') }}</button>
    </div>
    <form v-if="form" class="pform" data-testid="pb-form" @submit.prevent="save">
      <div v-if="form === 'deduct'" class="muted small">{{ t('po.o.deduct_hint') }}</div>
      <div class="row">
        <input v-model="amt" class="inp amt" inputmode="decimal" :placeholder="t('po.o.amount')" :aria-label="t('po.o.amount')" data-testid="pb-amount" />
        <input v-model="reason" class="inp grow" maxlength="200" :aria-label="t('po.reason')"
          :placeholder="form === 'fee' ? t('po.o.fee_ph') : form === 'deduct' ? t('po.o.deduct_ph') : t('po.reason_ph')" data-testid="pb-reason" />
        <button class="btn primary small" :disabled="busy" data-testid="pb-save">{{ t('po.o.save') }}</button>
      </div>
    </form>
    <div v-if="error" class="banner bad small">{{ error }}</div>
  </div>
</template>

<style scoped>
.pblock { --pc: #888; border: 1px solid var(--line); border-inline-start: 4px solid var(--pc); border-radius: 10px; padding: 10px 12px; display: grid; gap: 6px; background: #fffdf9; }
.ph { display: flex; flex-wrap: wrap; gap: 6px 12px; align-items: center; }
.pname { background: var(--pc); color: #fff; font-weight: 700; border-radius: 6px; padding: 1px 8px; }
.kv { display: flex; justify-content: space-between; gap: 8px; align-items: baseline; }
.kv b { font-variant-numeric: tabular-nums; }
.kv.payout { border-top: 1px dashed var(--line); padding-top: 6px; color: var(--brand); font-size: 16px; }
.acts { display: flex; flex-wrap: wrap; gap: 6px; }
.pform .row { display: flex; gap: 6px; flex-wrap: wrap; }
.pform .amt { width: 110px; } .pform .grow { flex: 1 1 160px; min-width: 0; }
</style>

<script setup lang="ts">
// Paying an order the staff entered from the customer's store balance
// (docs/REFUND_BALANCE_DESIGN.md §5.3): the customer is texted a code and
// reads it out; only then is their balance used. The balance is shown as
// cash and bonus, and where it is good (docs/BALANCE_FIRST_DESIGN.md §4.8).
// Or the customer shows their balance pay code, or let the store use it
// without a code up to a cap an order (第三批 §4.7, Q7, Q8).
// From a table's checkout panel the amount goes with it: what the panel's
// button said the balance pays (expect: that or nothing), or, where the
// balance is not known yet, no more than the panel shows is to pay (due).
// The panel showed 900.00 with a discount not saved yet and 1,000.00 was
// taken (review 21f1e0c F02-3).
import { computed, reactive, ref } from 'vue'
import { ApiError } from '../api'
import { creditErr, requestCreditCode, spendCredit } from '../credit'
import { money, t } from '../i18n'
import { isPhoneCheck } from '../phoneMsg'
import { stableKey } from '../retry'
import { storeCountry } from '../session'
import '../voids'
import '../balanceFirst'
import { balancePays, creditPending, forgetBalances, type DeskGuest } from '../deskCredit'
import type { Order } from '../types'
import PhoneInput from './PhoneInput.vue'

// guest: a guest at the table who ordered from their phone, texted by who
// they are (the panel knows their number masked only); phone: a number the
// panel looked up (docs/BALANCE_FIRST_DESIGN.md §4.5)
// how: the way to agree to start with; autoCap: the customer's standing OK
// a lookup found (0: none known; the server says when there is none)
// expect: what the panel's button said the balance pays; due: what the
// panel shows is still to pay (neither: the order's page, as much as the
// balance holds of what is to pay)
const props = defineProps<{ order: Order; guest?: DeskGuest | null; phone?: string; how?: 'code' | 'pay' | 'auto'; autoCap?: number; expect?: number; due?: number }>()
const emit = defineEmits<{ (e: 'done', o: Order): void; (e: 'close'): void }>()
// 余额待确认: the code sent before the order was placed is taken as it is (§4.6)
const before = creditPending(props.order) && !!props.order.credit_verify_id
const s = reactive({ phone: props.phone ?? '', needPhone: !props.guest && (!!props.phone || !props.order.customer_phone), id: before ? props.order.credit_verify_id! : 0,
  sentTo: '', balance: props.guest?.balance ?? 0, bonus: props.guest?.bonus ?? 0, chain: props.guest?.chain?.name ?? '', code: '', error: '', busy: false,
  how: before ? 'code' : props.how ?? (props.autoCap ? 'auto' : 'code'), pay: '', expect: props.expect ?? 0 })
// whose balance a pay code or the standing OK is: the guest, the number typed, or the order's customer
const who = () => props.guest ? { guest_id: props.guest.customer_id } : s.phone ? { phone: s.phone } : {}

// the number a code goes to when the order has none that takes a text (PhoneInput)
const phoneBox = ref<InstanceType<typeof PhoneInput> | null>(null)
async function send() {
  s.error = ''
  if (s.needPhone && phoneBox.value && !phoneBox.value.check()) return
  try {
    const r = await requestCreditCode(props.order.id, 'spend', props.guest ? '' : s.phone, props.guest?.customer_id)
    s.id = r.id; s.sentTo = r.phone; s.balance = r.balance; s.bonus = r.bonus ?? 0; s.chain = r.chain?.name ?? ''; s.code = r.dev_code ?? ''
    // the balance is known now: what it pays of what the panel shows
    if (props.due != null) s.expect = balancePays(r.balance, props.due)
  } catch (e) {
    if (e instanceof ApiError && e.code === 'CREDIT_PHONE') s.needPhone = true
    if (e instanceof ApiError && isPhoneCheck(e.code) && phoneBox.value) { phoneBox.value.showError(e.code, e.details); return }
    s.error = creditErr(e)
  }
}
// the same code for the same order is one payment, however often it is sent
const keys = stableKey()
const ready = computed(() => s.how === 'auto' ? true : s.how === 'pay' ? /^\d{6}$/.test(s.pay) : !!s.id && /^\d{6}$/.test(s.code))
async function go() {
  if (s.how !== 'code' && s.needPhone && !props.guest && phoneBox.value && !phoneBox.value.check()) return
  s.busy = true; s.error = ''
  const amount = s.expect > 0 ? { expect: s.expect } : props.due ? { due: props.due } : {}
  const body = { ...(s.how === 'auto' ? { auto: true, ...who() } : s.how === 'pay' ? { pay_code: s.pay, ...who() } : { id: s.id, code: s.code }), ...amount }
  try {
    const o = await spendCredit<Order>(props.order.id, body, keys.for({ order: props.order.id, ...body }))
    keys.done(); forgetBalances(); emit('done', o)
  } catch (e) {
    if (e instanceof ApiError && e.code === 'CREDIT_CHANGED' && s.expect > 0) {
      // nothing was taken: the amount as it is now, confirmed again
      const now = Number(e.details?.credit ?? 0)
      forgetBalances()
      s.expect = now
      s.error = now > 0 ? t('bf.cs.changed', { s: money(now, props.order.currency) }) : t('sc.err.CREDIT_NONE')
    } else {
      // the server wants the customer's number: the box to write it in is
      // shown. With a pay code or the standing OK there was only the red
      // line, and nowhere to write the number (review 21f1e0c F01-6).
      if (e instanceof ApiError && e.code === 'CREDIT_PHONE' && !props.guest) s.needPhone = true
      if (e instanceof ApiError && isPhoneCheck(e.code) && phoneBox.value) phoneBox.value.showError(e.code, e.details)
      else s.error = creditErr(e)
    }
  }
  s.busy = false
}
// Enter in the number's box: a code is texted only where a code is the way
// picked. With a pay code or the standing OK it texted the customer a code
// nobody asked for (F01-5); there it confirms, once there is enough to.
function onEnter() {
  if (s.how === 'code') void send()
  else if (ready.value && !s.busy) void go()
}
</script>

<template>
  <div class="drawer-mask" @click="emit('close')"></div>
  <div class="cs-sheet" data-testid="credit-spend">
    <div class="cs-h"><h3>{{ t('sc.s.title') }}</h3><button class="x" @click="emit('close')">✕</button></div>
    <p class="small muted">{{ t('sc.s.hint') }}</p>
    <div v-if="!before" class="seg" role="tablist">
      <button type="button" :class="{ on: s.how === 'code' }" data-testid="credit-spend-how-code" @click="s.how = 'code'">{{ t('bf.how.code') }}</button>
      <button type="button" :class="{ on: s.how === 'pay' }" data-testid="credit-spend-how-pay" @click="s.how = 'pay'">{{ t('bf.how.pay') }}</button>
      <button type="button" :class="{ on: s.how === 'auto' }" data-testid="credit-spend-how-auto" @click="s.how = 'auto'">{{ autoCap ? t('bf.how.auto', { s: money(autoCap, order.currency) }) : t('bf.how.auto_short') }}</button>
    </div>
    <div v-if="before" class="banner warn small" data-testid="credit-spend-before">{{ t('bf.cs.sent_before') }}</div>
    <div v-if="guest" class="small" data-testid="credit-spend-guest">{{ t('bf.d.guest', { phone: guest.phone }) }}</div>
    <div v-if="s.expect > 0" class="cs-amt" data-testid="credit-spend-amount">{{ t('bf.cs.amount', { s: money(s.expect, order.currency) }) }}</div>
    <div v-if="s.needPhone" class="pfield"><span>{{ t('sc.r.phone') }}</span>
      <PhoneInput ref="phoneBox" v-model="s.phone" use="sms" required :country="storeCountry()" :label="t('sc.r.phone')" testid="credit-spend-phone" @enter="onEnter" /></div>
    <template v-if="s.how === 'pay'">
      <label class="field"><span>{{ t('bf.how.pay_ph') }}</span><input v-model="s.pay" inputmode="numeric" maxlength="6" autocomplete="off" data-testid="credit-spend-paycode" /></label>
      <div class="small muted">{{ t('bf.how.pay_hint') }}</div>
    </template>
    <div v-else-if="s.how === 'auto'" class="small" data-testid="credit-spend-auto">{{ autoCap ? t('bf.how.auto_line', { s: money(autoCap, order.currency) }) : t('bf.how.auto_try') }}</div>
    <div v-if="s.how === 'code'" class="row"><button class="btn" data-testid="credit-spend-send" @click="send">{{ t(s.id ? 'sc.r.resend' : 'sc.r.send') }}</button>
      <span v-if="s.sentTo" class="small muted">{{ t('sc.r.sent', { p: s.sentTo }) }}</span></div>
    <template v-if="s.how === 'code' && s.id">
      <div v-if="s.balance || !before" class="small" data-testid="credit-spend-balance">{{ s.chain ? t('sc.s.balance_chain', { chain: s.chain, s: money(s.balance, order.currency) })
        : t('sc.s.balance', { s: money(s.balance, order.currency) }) }}
        <span class="muted">（{{ t('bf.parts', { cash: money(s.balance - s.bonus, order.currency), bonus: money(s.bonus, order.currency) }) }}）</span></div>
      <label class="field"><span>{{ t('sc.r.code') }}</span><input v-model="s.code" inputmode="numeric" maxlength="6" data-testid="credit-spend-code" /></label>
    </template>
    <div v-if="s.error" class="banner bad small">{{ s.error }}</div>
    <div class="cs-f"><button class="btn" @click="emit('close')">{{ t('vd.cancel') }}</button>
      <button class="btn primary grow" :disabled="s.busy || !ready" data-testid="credit-spend-ok" @click="go">{{ t('sc.s.ok') }}</button></div>
  </div>
</template>

<style scoped>
.drawer-mask { position: fixed; inset: 0; background: rgba(0,0,0,.35); z-index: 55; }
.cs-sheet { position: fixed; z-index: 60; left: 50%; top: 50%; transform: translate(-50%, -50%); width: min(420px, calc(100vw - 32px)); background: #fff; border-radius: 14px; padding: 14px 16px; display: flex; flex-direction: column; gap: 10px; box-shadow: 0 10px 40px rgba(0,0,0,.2); }
.cs-h { display: flex; align-items: center; gap: 8px; } .cs-h h3 { flex: 1; margin: 0; font-size: 17px; }
.x { background: none; border: 0; font-size: 18px; cursor: pointer; color: var(--muted); }
.row { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.cs-f { display: flex; gap: 10px; } .grow { flex: 1; }
.cs-amt { font-weight: 700; font-size: 16px; }
.seg { display: flex; gap: 6px; flex-wrap: wrap; }
.seg button { flex: 1 1 auto; padding: 7px 10px; border: 1px solid var(--line, #ddd); border-radius: 8px; background: #fff; font: inherit; font-size: 13px; cursor: pointer; }
.seg button.on { border-color: var(--brand, #b3261e); color: var(--brand, #b3261e); font-weight: 600; }
</style>

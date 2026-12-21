<script setup lang="ts">
// Paying an order the staff entered from the customer's store balance
// (docs/REFUND_BALANCE_DESIGN.md §5.3): the customer is texted a code and
// reads it out; only then is their balance used. The balance is shown as
// cash and bonus, and where it is good (docs/BALANCE_FIRST_DESIGN.md §4.8).
import { reactive, ref } from 'vue'
import { ApiError } from '../api'
import { creditErr, requestCreditCode, spendCreditByCode } from '../credit'
import { money, t } from '../i18n'
import { isPhoneCheck } from '../phoneMsg'
import { stableKey } from '../retry'
import { storeCountry } from '../session'
import '../voids'
import '../balanceFirst'
import { creditPending, type DeskGuest } from '../deskCredit'
import type { Order } from '../types'
import PhoneInput from './PhoneInput.vue'

// guest: a guest at the table who ordered from their phone, texted by who
// they are (the panel knows their number masked only); phone: a number the
// panel looked up (docs/BALANCE_FIRST_DESIGN.md §4.5)
const props = defineProps<{ order: Order; guest?: DeskGuest | null; phone?: string }>()
const emit = defineEmits<{ (e: 'done', o: Order): void; (e: 'close'): void }>()
// 余额待确认: the code sent before the order was placed is taken as it is (§4.6)
const before = creditPending(props.order) && !!props.order.credit_verify_id
const s = reactive({ phone: props.phone ?? '', needPhone: !props.guest && (!!props.phone || !props.order.customer_phone), id: before ? props.order.credit_verify_id! : 0,
  sentTo: '', balance: props.guest?.balance ?? 0, bonus: props.guest?.bonus ?? 0, chain: props.guest?.chain?.name ?? '', code: '', error: '', busy: false })

// the number a code goes to when the order has none that takes a text (PhoneInput)
const phoneBox = ref<InstanceType<typeof PhoneInput> | null>(null)
async function send() {
  s.error = ''
  if (s.needPhone && phoneBox.value && !phoneBox.value.check()) return
  try {
    const r = await requestCreditCode(props.order.id, 'spend', props.guest ? '' : s.phone, props.guest?.customer_id)
    s.id = r.id; s.sentTo = r.phone; s.balance = r.balance; s.bonus = r.bonus ?? 0; s.chain = r.chain?.name ?? ''; s.code = r.dev_code ?? ''
  } catch (e) {
    if (e instanceof ApiError && e.code === 'CREDIT_PHONE') s.needPhone = true
    if (e instanceof ApiError && isPhoneCheck(e.code) && phoneBox.value) { phoneBox.value.showError(e.code, e.details); return }
    s.error = creditErr(e)
  }
}
// the same code for the same order is one payment, however often it is sent
const keys = stableKey()
async function go() {
  s.busy = true; s.error = ''
  try {
    const o = await spendCreditByCode<Order>(props.order.id, s.id, s.code, keys.for({ order: props.order.id, id: s.id, code: s.code }))
    keys.done(); emit('done', o)
  } catch (e) { s.error = creditErr(e) }
  s.busy = false
}
</script>

<template>
  <div class="drawer-mask" @click="emit('close')"></div>
  <div class="cs-sheet" data-testid="credit-spend">
    <div class="cs-h"><h3>{{ t('sc.s.title') }}</h3><button class="x" @click="emit('close')">✕</button></div>
    <p class="small muted">{{ t('sc.s.hint') }}</p>
    <div v-if="before" class="banner warn small" data-testid="credit-spend-before">{{ t('bf.cs.sent_before') }}</div>
    <div v-if="guest" class="small" data-testid="credit-spend-guest">{{ t('bf.d.guest', { phone: guest.phone }) }}</div>
    <div v-if="s.needPhone" class="pfield"><span>{{ t('sc.r.phone') }}</span>
      <PhoneInput ref="phoneBox" v-model="s.phone" use="sms" required :country="storeCountry()" :label="t('sc.r.phone')" testid="credit-spend-phone" @enter="send" /></div>
    <div class="row"><button class="btn" data-testid="credit-spend-send" @click="send">{{ t(s.id ? 'sc.r.resend' : 'sc.r.send') }}</button>
      <span v-if="s.sentTo" class="small muted">{{ t('sc.r.sent', { p: s.sentTo }) }}</span></div>
    <template v-if="s.id">
      <div v-if="s.balance || !before" class="small" data-testid="credit-spend-balance">{{ s.chain ? t('sc.s.balance_chain', { chain: s.chain, s: money(s.balance, order.currency) })
        : t('sc.s.balance', { s: money(s.balance, order.currency) }) }}
        <span class="muted">（{{ t('bf.parts', { cash: money(s.balance - s.bonus, order.currency), bonus: money(s.bonus, order.currency) }) }}）</span></div>
      <label class="field"><span>{{ t('sc.r.code') }}</span><input v-model="s.code" inputmode="numeric" maxlength="6" data-testid="credit-spend-code" /></label>
    </template>
    <div v-if="s.error" class="banner bad small">{{ s.error }}</div>
    <div class="cs-f"><button class="btn" @click="emit('close')">{{ t('vd.cancel') }}</button>
      <button class="btn primary grow" :disabled="s.busy || !s.id || !/^\d{6}$/.test(s.code)" data-testid="credit-spend-ok" @click="go">{{ t('sc.s.ok') }}</button></div>
  </div>
</template>

<style scoped>
.drawer-mask { position: fixed; inset: 0; background: rgba(0,0,0,.35); z-index: 55; }
.cs-sheet { position: fixed; z-index: 60; left: 50%; top: 50%; transform: translate(-50%, -50%); width: min(420px, calc(100vw - 32px)); background: #fff; border-radius: 14px; padding: 14px 16px; display: flex; flex-direction: column; gap: 10px; box-shadow: 0 10px 40px rgba(0,0,0,.2); }
.cs-h { display: flex; align-items: center; gap: 8px; } .cs-h h3 { flex: 1; margin: 0; font-size: 17px; }
.x { background: none; border: 0; font-size: 18px; cursor: pointer; color: var(--muted); }
.row { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.cs-f { display: flex; gap: 10px; } .grow { flex: 1; }
</style>

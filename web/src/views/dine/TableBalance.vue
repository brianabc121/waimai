<script setup lang="ts">
// 顾客余额 on the table's checkout panel (docs/BALANCE_FIRST_DESIGN.md §4.5,
// Q1, Q2, Q9): the guests who ordered from their phone signed in, with
// their store balance, and a number the cashier looks up (each look is in
// the audit log). With a balance and something to pay, paying from it is
// the first button; the customer agrees on their phone (a guest), with the
// pay code on their phone, their standing OK (a number looked up that has
// one) or a texted code (第三批 §4.7). known is the customer the panel asks about once before
// checking out without the balance (Q9).
import { computed, ref, watch } from 'vue'
import { money, t } from '../../i18n'
import { isPhoneCheck } from '../../phoneMsg'
import { ApiError } from '../../api'
import { storeCountry } from '../../session'
import { balanceLine, deskBalance, tableGuests, type DeskBalance, type DeskGuest } from '../../deskCredit'
import type { Order } from '../../types'
import PhoneInput from '../PhoneInput.vue'

export interface BalanceAsk { guest?: DeskGuest; phone?: string; masked: string; balance: number; autoCap?: number; how?: 'code' | 'pay' | 'auto' }

const props = defineProps<{ order: Order; sessionId: number; currency: string; due: number }>()
const emit = defineEmits<{ spend: [who: BalanceAsk] }>()
const m = (v: number) => money(v, props.currency)

const guests = ref<DeskGuest[]>([])
async function load() {
  try { guests.value = await tableGuests(props.sessionId) } catch { guests.value = [] }
}
// again as the bill changes: a round sent, the balance paid on a phone
watch(() => [props.sessionId, props.order.credit_paid, props.order.manifest_version], load, { immediate: true })

// a number typed at the counter
const typing = ref(false)
const phone = ref('')
const looked = ref<(DeskBalance & { typed: string }) | null>(null)
const lookErr = ref('')
const phoneBox = ref<InstanceType<typeof PhoneInput> | null>(null)
async function look() {
  lookErr.value = ''; looked.value = null
  if (phoneBox.value && !phoneBox.value.check()) return
  try {
    const b = await deskBalance(props.order.branch_id, phone.value)
    looked.value = { ...b, typed: phone.value }
    if (!b.balance) lookErr.value = t('bf.d.none')
  } catch (e) {
    if (e instanceof ApiError && isPhoneCheck(e.code) && phoneBox.value) phoneBox.value.showError(e.code, e.details)
    else lookErr.value = (e as Error).message
  }
}

// whose balance has paid the bill: only theirs pays more (Q5)
const payer = computed(() => guests.value.find(g => g.paid > 0)?.customer_id ?? 0)
const payable = (b: DeskBalance) => props.due > 0 && b.balance > 0
const payText = (b: DeskBalance) => t(props.order.credit_paid ? 'bf.d.more' : 'bf.d.pay', { s: m(Math.min(b.balance, props.due)) })

// the customer asked about before checking out without the balance (Q9)
const known = computed<BalanceAsk | null>(() => {
  if (props.due <= 0) return null
  const g = guests.value.find(x => x.balance > 0 && (!payer.value || payer.value === x.customer_id))
  if (g) return { guest: g, masked: g.phone, balance: g.balance }
  const l = looked.value
  return l && l.balance > 0 ? { phone: l.typed, masked: l.phone, balance: l.balance, autoCap: l.auto_cap } : null
})

// how the customer agrees: on their phone (a guest signed in at the table),
// their pay code, their standing OK, or a texted code
const asking = ref<BalanceAsk | null>(null)
const onPhone = ref(false)
function start(who: BalanceAsk) {
  onPhone.value = false
  asking.value = who
}
function go(how: 'code' | 'pay' | 'auto') {
  const who = asking.value
  asking.value = null
  if (who) emit('spend', { ...who, how })
}
watch(() => props.due, d => { if (d <= 0) asking.value = null })
defineExpose({ known, start })
</script>

<template>
  <section v-if="guests.length || due > 0" class="tb-bal" data-testid="dd-balance">
    <div class="tb-h"><b>{{ t('bf.d.title') }}</b>
      <button v-if="!typing && due > 0" type="button" class="lnk small" data-testid="dd-balance-look" @click="typing = true">{{ t('bf.d.phone') }}</button></div>
    <div v-for="g in guests" :key="g.customer_id" class="tb-row" data-testid="dd-balance-guest">
      <div class="tb-who"><span>{{ t('bf.d.guest', { phone: g.phone }) }}</span>
        <small>{{ balanceLine(g, currency) }}</small>
        <small v-if="g.paid" class="ok">{{ t('bf.d.paid', { s: m(g.paid) }) }}</small></div>
      <button v-if="payable(g) && (!payer || payer === g.customer_id)" type="button" class="tb-go" data-testid="dd-balance-pay"
        @click="start({ guest: g, masked: g.phone, balance: g.balance })">{{ payText(g) }}</button>
    </div>
    <div v-if="typing" class="tb-look">
      <PhoneInput ref="phoneBox" v-model="phone" use="sms" :country="storeCountry()" :label="t('bf.d.phone')" testid="dd-balance-phone"
        :input-attrs="{ autocomplete: 'off' }" @enter="look" />
      <button type="button" class="tb-ghost" data-testid="dd-balance-lookup" @click="look">{{ t('bf.d.look') }}</button>
    </div>
    <div v-if="looked && looked.balance > 0" class="tb-row" data-testid="dd-balance-looked">
      <div class="tb-who"><span>{{ t('bf.d.looked', { phone: looked.phone }) }}</span><small>{{ balanceLine(looked, currency) }}</small></div>
      <button v-if="payable(looked)" type="button" class="tb-go" data-testid="dd-balance-pay-looked"
        @click="start({ phone: looked.typed, masked: looked.phone, balance: looked.balance, autoCap: looked.auto_cap })">{{ payText(looked) }}</button>
    </div>
    <div v-if="lookErr" class="small muted" role="status">{{ lookErr }}</div>
    <div v-if="asking" class="tb-how" data-testid="dd-balance-how">
      <small>{{ t('bf.d.how') }}</small>
      <div class="tb-how-btns">
        <button v-if="asking.guest" type="button" class="tb-ghost" :class="{ on: onPhone }" data-testid="dd-balance-on-phone" @click="onPhone = true">{{ t('bf.d.on_phone') }}</button>
        <button type="button" class="tb-ghost" data-testid="dd-balance-paycode" @click="go('pay')">{{ t('bf.how.pay') }}</button>
        <button v-if="asking.autoCap" type="button" class="tb-ghost" data-testid="dd-balance-auto" @click="go('auto')">{{ t('bf.how.auto', { s: m(asking.autoCap) }) }}</button>
        <button type="button" class="tb-ghost" data-testid="dd-balance-sms" @click="go('code')">{{ t('bf.d.by_sms') }}</button>
      </div>
      <div v-if="onPhone" class="small" data-testid="dd-balance-on-phone-hint">{{ t('bf.d.on_phone_hint') }}</div>
    </div>
  </section>
</template>

<style scoped>
.tb-bal { display: grid; gap: 8px; margin-block-end: 10px; padding: 10px 12px; border: 1px solid #e8c97a; border-radius: 12px; background: #fdf6e3; }
.tb-h { display: flex; align-items: center; justify-content: space-between; gap: 8px; color: #6b4a12; }
.tb-row { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.tb-who { display: grid; gap: 1px; flex: 1 1 180px; min-width: 0; }
.tb-who small { color: var(--muted); }
.tb-who small.ok { color: #166345; font-weight: 600; }
.tb-go { flex: none; min-height: 44px; padding: 8px 14px; border: 0; border-radius: 10px; background: var(--red, #b3262b); color: #fff; font-weight: 700; font-size: 15px; }
.tb-ghost { min-height: 40px; padding: 6px 12px; border: 1px solid #e0c48a; border-radius: 10px; background: #fff; color: var(--ink); font-weight: 600; }
.tb-ghost.on { border-color: var(--red, #b3262b); color: var(--red, #b3262b); }
.tb-look { display: flex; gap: 8px; align-items: flex-start; flex-wrap: wrap; }
.tb-look > :first-child { flex: 1 1 200px; }
.tb-how { display: grid; gap: 6px; padding-block-start: 6px; border-block-start: 1px dashed #e0c48a; }
.tb-how-btns { display: flex; gap: 8px; flex-wrap: wrap; }
.lnk { background: none; border: 0; color: var(--red, #b3262b); text-decoration: underline; cursor: pointer; }
</style>

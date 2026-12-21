<script setup lang="ts">
// 用余额买单 on the table's bill on a phone (docs/BALANCE_FIRST_DESIGN.md
// §4.4, Q4, Q5): the guest signed in sees their store balance and pays what
// the bill still has to pay from it, as often as the bill grows; one guest's
// balance per table. Nothing is taken when a round goes to the kitchen. A
// phone not signed in is asked to; a tablet is the table's, it shows none.
import { computed, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ApiError, newKey } from '../api'
import { money, t } from '../i18n'
import { loginRoute } from '../customer'
import type { ShellTable } from '../themes/sdk/shell'
import '../balanceFirst'

const props = defineProps<{ tb: ShellTable; currency: string }>()
const route = useRoute()
const cr = computed(() => props.tb.credit.value)
// what the bill paid from a balance and still has to pay, from the bill
// itself: a round just sent is on it before the balance is read again
const paid = computed(() => props.tb.bill.value?.order.credit_paid ?? 0)
const due = computed(() => Math.max(0, (props.tb.bill.value?.order.totals.total ?? 0) - paid.value))
// what the balance can pay now
const can = computed(() => cr.value ? Math.min(cr.value.balance, due.value) : 0)
const shown = computed(() => !!cr.value && (!cr.value.signed_in || !!cr.value.other || cr.value.balance > 0 || paid.value > 0))
const m = (v: number) => money(v, props.currency)

// the confirm step: the amount the guest sees and the key it goes with; the
// same key when they tap again after a lost answer
const asking = ref(0)
let key = ''
const busy = ref(false)
const err = ref('')
function ask() { err.value = ''; asking.value = can.value; key = newKey() }
async function pay() {
  if (busy.value || !asking.value) return
  busy.value = true; err.value = ''
  try {
    await props.tb.payCredit(asking.value, key)
    asking.value = 0
  } catch (e) {
    if (e instanceof ApiError && (e.code === 'CREDIT_CHANGED' || e.code === 'CREDIT_NONE')) {
      // read the table again; the new amount to confirm, under a new key
      await props.tb.reload().catch(() => {})
      asking.value = can.value; key = newKey()
      err.value = can.value ? t('bf.t.changed', { s: m(can.value) }) : (e as Error).message
      if (!can.value) asking.value = 0
    } else if (e instanceof ApiError && e.code === 'CREDIT_OTHER_CUSTOMER') {
      await props.tb.reload().catch(() => {})
      asking.value = 0
    } else err.value = (e as Error).message
  } finally { busy.value = false }
}
</script>

<template>
  <div v-if="shown && cr" class="card tc" data-testid="table-credit">
    <template v-if="!cr.signed_in">
      <div class="tc-row"><span class="grow">{{ t('bf.t.login') }}</span>
        <router-link class="btn small" :to="loginRoute(route.fullPath)" data-testid="table-credit-login">{{ t('bf.t.login_go') }}</router-link></div>
    </template>
    <div v-else-if="cr.other" class="muted" data-testid="table-credit-other">{{ t('bf.t.other', { phone: cr.other }) }}</div>
    <template v-else>
      <div class="tc-head"><b>{{ t('bf.t.mine') }} {{ m(cr.balance) }}</b>
        <small class="muted" data-testid="table-credit-parts">{{ t('bf.parts', { cash: m(cr.balance - cr.bonus), bonus: m(cr.bonus) }) }}
          · {{ cr.chain ? t('bf.chain', { chain: cr.chain.name }) : t('bf.here') }}</small></div>
      <div v-if="paid" class="tc-paid" data-testid="table-credit-paid">
        {{ due ? t('bf.t.paid', { paid: m(paid), due: m(due) }) : t('bf.t.paid_all', { paid: m(paid) }) }}</div>
      <template v-if="asking">
        <div class="tc-ask" data-testid="table-credit-ask">{{ t('bf.t.confirm', { s: m(asking) }) }}</div>
        <div class="tc-row">
          <button class="btn grow" :disabled="busy" @click="asking = 0; err = ''">{{ t('cancel') }}</button>
          <button class="btn primary grow" :disabled="busy" data-testid="table-credit-ok" @click="pay">{{ t('bf.t.ok') }}</button>
        </div>
      </template>
      <button v-else-if="can > 0" class="btn primary block" data-testid="table-credit-pay" @click="ask">
        {{ t(paid ? 'bf.t.pay_rest' : 'bf.t.pay', { s: m(can) }) }}</button>
      <small v-if="can > 0 && can < due" class="muted" data-testid="table-credit-short">{{ t('bf.t.short', { s: m(can) }) }}</small>
    </template>
    <div v-if="err" class="banner bad" data-testid="table-credit-error">{{ err }}</div>
  </div>
</template>

<style scoped>
.tc { display: flex; flex-direction: column; gap: 8px; border: 1px solid var(--gold, #d9b26b); background: #fff8ea; }
.tc-head { display: flex; flex-direction: column; gap: 2px; }
.tc-head b { font-size: 15px; }
.tc-head small, .tc small { font-size: 12px; }
.tc-row { display: flex; align-items: center; gap: 10px; }
.tc-paid { color: var(--ok, #1f7a3a); font-weight: 600; }
.tc-ask { font-weight: 600; }
.grow { flex: 1; min-width: 0; }
</style>

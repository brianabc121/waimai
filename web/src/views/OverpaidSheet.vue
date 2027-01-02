<script setup lang="ts">
// The staff say they gave back money paid in advance beyond what the order
// came to (docs/PRICING_CHECK.md P6): the order page and the cash page. With
// to "courier" it is what an outside courier handed over too much, back to
// the courier in cash (PS12).
import { computed, ref } from 'vue'
import { ApiError, post } from '../api'
import { money, t, toMinor } from '../i18n'
import { stableKey } from '../retry'
import { keeper } from '../keep'
import { can } from '../session'
import type { Order } from '../types'
import { methodText, overpaidErr } from '../overpaid'
import ApproveDialog from './ApproveDialog.vue'
import '../voids'
import '../payAsk'

const props = defineProps<{ orderId: number; publicNo: string; owed: number; currency: string; payType: string; method: string; branchId: number
  to?: 'customer' | 'courier'
  // the friend who paid it for the customer: the money is theirs (docs/PAY_FOR_ME_DESIGN.md DF12)
  payer?: string }>()
const emit = defineEmits<{ (e: 'done', o: Order, amount: number): void; (e: 'close'): void }>()
const m = (v: number) => money(v, props.currency)
const how = computed(() => methodText(props.payType, props.method))
const courier = computed(() => props.to === 'courier')

const amountText = ref(''), note = ref(''), busy = ref(false), error = ref(''), approving = ref(false)
const amount = computed(() => amountText.value.trim() ? toMinor(amountText.value) : props.owed)
const ready = computed(() => amount.value > 0 && amount.value <= props.owed && note.value.trim().length <= 200)
// pressing again, or again after a lost answer, records it once: the same
// key for as long as what is sent stays the same, even after a reload
const keys = stableKey(keeper('session'), (props.to === 'courier' ? 'overpaid-key:c:' : 'overpaid-key:') + props.orderId)

async function go(headers?: Record<string, string>) {
  if (!ready.value || busy.value) return
  if (!headers && !can('order.aftersale')) { approving.value = true; return }
  busy.value = true; error.value = ''
  const body = courier.value ? { amount: amount.value, note: note.value.trim(), to: 'courier' } : { amount: amount.value, note: note.value.trim() }
  try {
    const o = await post<Order>(`/merchant/orders/${props.orderId}/overpaid-refunds`, body, { ...headers, 'Idempotency-Key': keys.for(body) })
    keys.done()
    emit('done', o, amount.value)
  } catch (e) {
    // a refused request recorded nothing: a new try may send a new key
    if (e instanceof ApiError && e.status > 0 && e.status < 500) keys.done()
    error.value = overpaidErr(e, courier.value)
  }
  busy.value = false
}
</script>

<template>
  <div class="vmask" @click.self="emit('close')">
    <form class="vsheet" data-testid="overpaid-sheet" @submit.prevent="go()">
      <div class="vh"><h3>{{ t(courier ? 'op.c.title' : 'op.title', { no: publicNo }) }}</h3><button type="button" class="x" @click="emit('close')">✕</button></div>
      <div class="vb">
        <div v-if="payer && !courier" class="banner info small" data-testid="overpaid-friend-sheet">{{ t('df.r.hint', { n: payer }) }}</div>
        <div class="small muted">{{ courier ? t('op.c.hint') : t('op.hint', { m: how }) }}</div>
        <label class="field" style="margin:0"><span>{{ t('op.amount') }} · {{ t('op.max', { s: m(owed) }) }}</span>
          <input v-model="amountText" inputmode="decimal" :placeholder="(owed / 100).toFixed(2)" data-testid="overpaid-amount" /></label>
        <label class="field" style="margin:0"><span>{{ t('op.note') }}</span>
          <input v-model="note" maxlength="200" data-testid="overpaid-note" /></label>
        <div v-if="error" class="banner bad small">{{ error }}</div>
      </div>
      <div class="vf">
        <button type="button" class="btn" @click="emit('close')">{{ t('vd.cancel') }}</button>
        <button class="btn primary grow" :disabled="busy || !ready" data-testid="overpaid-ok">
          {{ !can('order.aftersale') ? '🔒 ' : '' }}{{ t('op.ok', { s: m(amount) }) }}</button>
      </div>
    </form>
    <ApproveDialog v-if="approving" :branch-id="branchId" perm="order.aftersale" :what="payer && !courier ? t('df.r.gave', { n: payer }) : t(courier ? 'op.c.btn' : 'op.btn')"
      @approved="tok => { approving = false; go({ 'X-Approval': tok }) }" @close="approving = false" />
  </div>
</template>

<style scoped>
.vmask { position: fixed; inset: 0; background: rgba(0,0,0,.4); z-index: 30; display: flex; align-items: center; justify-content: center; padding: 16px; }
.vsheet { background: var(--card, #fff); border-radius: 14px; width: min(440px, 100%); max-height: calc(100vh - 32px); display: flex; flex-direction: column; overflow: hidden; }
.vh { display: flex; align-items: center; gap: 8px; padding: 14px 16px 8px; }
.vh h3 { margin: 0; font-size: 17px; flex: 1; min-width: 0; overflow-wrap: anywhere; }
.x { background: none; border: 0; font-size: 18px; cursor: pointer; color: var(--muted); }
.vb { padding: 0 16px 12px; overflow-y: auto; display: flex; flex-direction: column; gap: 10px; }
.grow { flex: 1; min-width: 0; }
.vf { display: flex; gap: 10px; padding: 12px 16px calc(12px + env(safe-area-inset-bottom)); border-top: 1px solid var(--line); }
.vf .btn { min-height: 44px; }
</style>

<script setup lang="ts">
// The payments of the store's merchant to the platform
// (docs/PLATFORM_FEE_DESIGN.md §4.7): what was sent in, and what became of
// each. One the platform has not decided yet can be withdrawn by the owner.
import { onMounted, ref } from 'vue'
import { blob, get, newKey, post } from '../api'
import { type FeePayment, type FeePaymentList, feeError } from '../fees'
import { money, t } from '../i18n'
import { clock, dayOf } from './staff/time'

// base: the store's fees, or the head office's; mayPay: the person may withdraw one (who may pay)
const props = defineProps<{ tz: string; base: string; mayPay: boolean }>()
const emit = defineEmits<{ changed: [] }>()
const base = props.base
const list = ref<FeePayment[]>([]), more = ref(false), busy = ref(false), error = ref('')
const when = (iso: string) => `${dayOf(iso, props.tz)} ${clock(iso, props.tz)}`

async function load() {
  error.value = ''
  try {
    const l = await get<FeePaymentList>(`${base}/payments`)
    list.value = l.payments; more.value = l.more
  } catch (e) { error.value = (e as Error).message }
}
async function loadMore() {
  if (busy.value || !list.value.length) return
  busy.value = true
  try {
    const l = await get<FeePaymentList>(`${base}/payments?before=${list.value[list.value.length - 1].id}`)
    list.value = [...list.value, ...l.payments]; more.value = l.more
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
async function withdraw(p: FeePayment) {
  if (busy.value || !confirm(t('fw.py.withdraw_ask'))) return
  busy.value = true; error.value = ''
  try {
    await post(`${base}/payments/${p.id}/withdraw`, undefined, { 'Idempotency-Key': newKey() })
    await load()
    emit('changed')
  } catch (e) { const said = feeError(e); await load(); error.value = said } finally { busy.value = false }
}
// the screenshot is private: fetched with the session and shown in its own tab
async function photo(p: FeePayment) {
  error.value = ''
  const tab = window.open('', '_blank')
  try {
    const u = await blob(`${base}/payments/${p.id}/proof`)
    if (tab) tab.location.href = u; else window.location.href = u
  } catch (e) { tab?.close(); error.value = (e as Error).message }
}
defineExpose({ load })
onMounted(load)
</script>

<template>
  <div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="ox-scroll">
      <table class="data" data-testid="fee-payments">
        <thead><tr><th>{{ t('fw.py.c.sent') }}</th><th class="r">{{ t('fw.py.c.amount') }}</th><th>{{ t('fw.py.c.way') }}</th><th>{{ t('fw.py.c.status') }}</th><th></th></tr></thead>
        <tbody>
          <tr v-for="p in list" :key="p.id" data-testid="fee-payment" :data-status="p.status">
            <td>{{ when(p.created_at) }}<div v-if="p.by" class="small muted">{{ p.by }}</div></td>
            <td class="r"><b>{{ money(p.amount, p.currency) }}</b></td>
            <td>{{ p.source === 'platform' ? t('fw.py.by_platform') : p.method }}<div v-if="p.source === 'platform'" class="small muted">{{ p.method }}</div>
              <div v-if="p.ref_tail" class="small muted">{{ t('fw.py.ref', { s: p.ref_tail }) }}</div></td>
            <td><span class="tag" :class="{ ok: p.status === 'confirmed', warn: p.status === 'submitted', bad: p.status === 'rejected' || p.status === 'revoked' }">{{ t('fw.py.st.' + p.status) }}</span>
              <div v-if="p.confirmed != null && p.confirmed !== p.amount" class="small">{{ t('fw.py.confirmed_as', { v: money(p.confirmed, p.currency) }) }}</div>
              <div v-if="p.status === 'revoked' && p.revoke_note" class="small muted">{{ t('fw.py.why', { s: p.revoke_note }) }}</div>
              <div v-else-if="p.decide_note && p.source === 'merchant'" class="small muted">{{ t('fw.py.why', { s: p.decide_note }) }}</div></td>
            <td class="r">
              <button v-if="p.proof" class="btn small" data-testid="fee-payment-photo" @click="photo(p)">{{ t('fw.py.photo') }}</button>
              <button v-if="p.status === 'submitted' && p.source === 'merchant' && mayPay" class="btn small" :disabled="busy" data-testid="fee-payment-withdraw" @click="withdraw(p)">{{ t('fw.py.withdraw') }}</button>
            </td>
          </tr>
          <tr v-if="!list.length"><td colspan="5" class="ox-empty">{{ t('fw.py.none') }}</td></tr>
        </tbody>
      </table>
    </div>
    <div v-if="more" class="row" style="justify-content:center;margin-top:10px"><button class="btn" :disabled="busy" @click="loadMore">{{ t('fw.more') }}</button></div>
  </div>
</template>

<style scoped>
.r { text-align: end; white-space: nowrap; font-variant-numeric: tabular-nums; }
td .btn + .btn { margin-inline-start: 6px; }
</style>

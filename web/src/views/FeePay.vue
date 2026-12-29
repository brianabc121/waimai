<script setup lang="ts">
// Paying the platform's fees (docs/PLATFORM_FEE_DESIGN.md §4.7): there is
// no online payment, so the owner transfers the money to one of the
// platform's accounts and says here what was sent, with a screenshot; the
// platform confirms what arrived, and only then it comes off what is owed.
import { onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { exactMinor } from '../amountText'
import { blob, get, post } from '../api'
import { sendFile } from '../directUpload'
import { type FeeBook, type FeePayAccount, type FeePayment, type FeeSummary, feeError } from '../fees'
import { money, t } from '../i18n'
import { shrink, unreadable } from '../photo'
import { refused, stableKey } from '../retry'
import { fromInput, toInput } from './staff/time'

// base: the store's fees, or the head office's (/hq/:mid/fees)
const props = defineProps<{ summary: FeeSummary; book: FeeBook; base: string }>()
const emit = defineEmits<{ close: [unsure: boolean]; sent: [FeePayment] }>()
const base = props.base
const accounts = ref<FeePayAccount[] | null>(null)
const picked = ref(0)
const qr = ref('')
const error = ref(''), busy = ref(false), shooting = ref(false)
const f = reactive({
  // what is owed, as the server says it: more may be sent, the rest is paid ahead
  amount: props.book.due > 0 ? (props.book.due / 100).toFixed(2) : '',
  time: toInput(new Date().toISOString(), props.summary.timezone || 'UTC'), ref: '', note: '', proof: 0, shot: '',
})
const keys = stableKey()
// a try got no answer: it may be among the payments already
const unsure = ref(false)
// not while the request is on its way: closed, nothing says it went in, and
// the same transfer was sent in twice (review d70f746 F18-3)
function shut() { if (!busy.value) emit('close', unsure.value) }
let gone = false

// Not read is not "none set": the window told an owner whose line had
// dropped that the platform has no way to pay (review d70f746 F18-20).
const failed = ref('')
async function readAccounts() {
  failed.value = ''
  try {
    const r = await get<{ accounts: FeePayAccount[] }>(`${base}/pay-accounts?currency=${props.book.currency}`)
    accounts.value = r.accounts
    picked.value = r.accounts[0]?.id ?? 0
  } catch (e) { failed.value = (e as Error).message }
}
onMounted(readAccounts)
watch(picked, async id => {
  if (qr.value) { URL.revokeObjectURL(qr.value); qr.value = '' }
  const a = accounts.value?.find(x => x.id === id)
  if (!a?.qr) return
  try {
    const u = await blob(`${base}/pay-accounts/${id}/qr`)
    if (gone || picked.value !== id) URL.revokeObjectURL(u); else qr.value = u
  } catch { /* the account's number is shown all the same */ }
})
onBeforeUnmount(() => {
  gone = true
  if (qr.value) URL.revokeObjectURL(qr.value)
  if (f.shot) URL.revokeObjectURL(f.shot)
})

async function addShot(ev: Event) {
  const file = (ev.target as HTMLInputElement).files?.[0]
  ;(ev.target as HTMLInputElement).value = ''
  if (!file || shooting.value) return
  shooting.value = true; error.value = ''
  try {
    const small = await shrink(file)
    const r = await sendFile<{ id: number }>(`${base}/proofs`, 'fee_proof', small)
    if (f.shot) URL.revokeObjectURL(f.shot)
    f.proof = r.id; f.shot = URL.createObjectURL(small)
  } catch (e) { error.value = unreadable(e) ? t('fw.p.unread') : (e as Error).message } finally { shooting.value = false }
}

async function submit() {
  if (busy.value) return
  error.value = ''
  const amount = exactMinor(f.amount)
  const at = f.time ? fromInput(f.time, props.summary.timezone || 'UTC') : null
  if (!amount) { error.value = t('fw.p.bad_amount'); return }
  if (!at) { error.value = t('fw.p.bad_time'); return }
  if (!/^[0-9A-Za-z]{4,8}$/.test(f.ref.trim())) { error.value = t('fw.p.bad_ref'); return }
  if (!f.proof) { error.value = t('fw.p.bad_photo'); return }
  const body = { currency: props.book.currency, amount, account_id: picked.value, paid_at: at, ref_tail: f.ref.trim(), proof_id: f.proof, note: f.note.trim() }
  busy.value = true
  try {
    const r = await post<{ payment: FeePayment }>(`${base}/payments`, body, { 'Idempotency-Key': keys.for(body) })
    keys.done()
    emit('sent', r.payment)
  } catch (e) { if (refused(e)) keys.done(); else unsure.value = true; error.value = feeError(e) } finally { busy.value = false }
}
</script>

<template>
  <div class="sheet-mask" data-testid="fee-pay" @click.self="shut">
    <div class="sheet center">
      <div class="sheet-head"><h2>{{ t('fw.p.title') }}</h2></div>
      <div class="sheet-body stack">
        <p class="muted small" style="margin:0" data-testid="fee-pay-owed">{{ t('fw.p.owed', { v: money(Math.max(book.due, 0), book.currency) }) }}</p>
        <div v-if="failed" class="banner bad row" style="gap:10px;align-items:center" data-testid="fee-pay-failed"><span class="grow">{{ failed }}</span>
          <button type="button" class="btn small" data-testid="fee-pay-retry" @click="readAccounts">{{ t('retry') }}</button></div>
        <div v-if="accounts && !accounts.length" class="banner bad" data-testid="fee-pay-none">{{ t('fw.p.no_account') }}</div>
        <template v-if="accounts && accounts.length">
          <h3>{{ t('fw.p.step1') }}</h3>
          <div class="ways" role="radiogroup">
            <label v-for="a in accounts" :key="a.id" class="way" :class="{ on: picked === a.id }" data-testid="fee-pay-way">
              <input v-model="picked" type="radio" :value="a.id" /> {{ a.title }}</label>
          </div>
          <div v-for="a in accounts.filter(x => x.id === picked)" :key="a.id" class="acct" data-testid="fee-pay-account">
            <div class="grow">
              <div v-if="a.holder"><span class="muted small">{{ t('fw.p.holder') }}</span> <b>{{ a.holder }}</b></div>
              <div v-if="a.account_no"><span class="muted small">{{ t('fw.p.account_no') }}</span> <b class="no">{{ a.account_no }}</b></div>
              <div class="memo" data-testid="fee-pay-memo">{{ t('fw.p.memo', { m: 'M-' + summary.merchant_id }) }}</div>
              <div v-if="a.note" class="muted small">{{ a.note }}</div>
            </div>
            <img v-if="qr" :src="qr" alt="" class="qr" data-testid="fee-pay-qr" />
          </div>
          <h3>{{ t('fw.p.step2') }}</h3>
          <div class="form">
            <label>{{ t('fw.p.amount') }} ({{ book.currency }})<input v-model="f.amount" inputmode="decimal" data-testid="fee-pay-amount" /></label>
            <label>{{ t('fw.p.time') }}<input v-model="f.time" type="datetime-local" data-testid="fee-pay-time" /></label>
            <label>{{ t('fw.p.ref') }}<input v-model="f.ref" maxlength="8" autocomplete="off" data-testid="fee-pay-ref" /></label>
            <label>{{ t('fw.p.note') }}<input v-model="f.note" maxlength="200" data-testid="fee-pay-note" /></label>
          </div>
          <div><span class="muted small">{{ t('fw.p.photo') }}</span>
            <div class="row" style="gap:10px;margin-top:4px">
              <img v-if="f.shot" :src="f.shot" alt="" class="shot" data-testid="fee-pay-shot" />
              <label class="btn small" :class="{ busy: shooting }"><input type="file" accept="image/*" hidden data-testid="fee-pay-photo" @change="addShot" />{{ t('fw.p.photo_add') }}</label>
            </div>
          </div>
        </template>
        <div v-if="error" class="banner bad" data-testid="fee-pay-error">{{ error }}</div>
      </div>
      <div class="sheet-foot row" style="gap:8px">
        <button class="btn grow" :disabled="busy" data-testid="fee-pay-close" @click="shut">{{ t('cancel') }}</button>
        <button v-if="accounts && accounts.length" class="btn primary grow" :disabled="busy || shooting" data-testid="fee-pay-submit" @click="submit">{{ t('fw.p.submit') }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
h3 { margin: 4px 0 0; font-size: 15px; color: #2f1810; }
.ways { display: flex; flex-wrap: wrap; gap: 8px; }
.way { border: 1px solid var(--line); border-radius: 999px; padding: 6px 12px; cursor: pointer; display: inline-flex; gap: 6px; align-items: center; }
.way.on { border-color: #8a1f17; background: #fbf1e6; }
.way input { width: auto; }
.acct { display: flex; gap: 12px; align-items: flex-start; border: 1px solid var(--line); border-radius: 12px; padding: 10px 12px; background: #fffaf2; }
.acct .no { font-size: 17px; font-variant-numeric: tabular-nums; user-select: all; }
.acct .memo { margin-top: 4px; color: #8a1f17; font-weight: 600; }
.qr { width: 132px; height: 132px; object-fit: contain; border-radius: 8px; border: 1px solid var(--line); background: #fff; }
.form { display: grid; grid-template-columns: repeat(auto-fit, minmax(200px, 1fr)); gap: 10px 12px; }
.form label { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.shot { width: 64px; height: 64px; object-fit: cover; border-radius: 8px; border: 1px solid var(--line); }
.btn.busy { opacity: .5; pointer-events: none; }
</style>

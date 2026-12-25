<script setup lang="ts">
// The platform's own changes to what a merchant owes
// (docs/PLATFORM_FEE_DESIGN.md §4.12; W65, W67): a receipt for money that
// came in without being sent in here, taking some off, correcting what was
// charged, paying back what was paid ahead. Each needs its reason; the
// server says how far each may go, and the page shows what it answers.
import { computed, reactive, ref } from 'vue'
import { ApiError, post } from '../../api'
import { type FeeBook, type FeeSummary } from '../../fees'
import { has, money, t, toMinor } from '../../i18n'
import { refused, type stableKey } from '../../retry'
import { fromInput } from '../staff/time'
import './feePayStrings'

export type FeeHandKind = 'receipt' | 'waive' | 'adjust' | 'refund'
// keys are the page's: opened again after an answer that was lost, the same
// change goes out with the same key and is not booked twice
const props = defineProps<{ what: FeeHandKind; summary: FeeSummary; book: FeeBook; keys: ReturnType<typeof stableKey> }>()
// unsure: a try got no answer, so what is owed may have moved
const emit = defineEmits<{ close: [unsure: boolean]; done: [] }>()
const TZ = 'Asia/Manila'
const f = reactive({ amount: '', method: '', at: '', less: true, order: '', note: '' })
const error = ref(''), busy = ref(false), unsure = ref(false)
// not while the request is on its way: closed, the sheet cannot say what
// became of it, and the change was made a second time (review d70f746 F18-3)
function shut() { if (!busy.value) emit('close', unsure.value) }
const now = computed(() => props.book.due < 0 ? t('ad.fee.h.prepaid', { v: money(-props.book.due, props.book.currency) })
  : t('ad.fee.h.owes', { v: money(props.book.due, props.book.currency) }))

async function save() {
  if (busy.value) return
  error.value = ''
  const amount = toMinor(f.amount), note = f.note.trim()
  if (!(amount > 0)) { error.value = t('ad.fee.h.bad_amount'); return }
  if (note.length < 2) { error.value = t('ad.fee.p.need_note'); return }
  const body: Record<string, unknown> = { currency: props.book.currency, amount, note }
  if (props.what === 'receipt') {
    if (!f.method.trim()) { error.value = t('ad.fee.h.bad_method'); return }
    body.method = f.method.trim()
    if (f.at) body.paid_at = fromInput(f.at, TZ)
  }
  // a correction says which way: below 0 the merchant owes less. Less is
  // of the order that was charged too much, so that its refund later does
  // not give the same fee back again (FW15); the server asks for the order
  // when there is nothing else to take it off.
  if (props.what === 'adjust') {
    if (f.less) body.amount = -amount
    if (f.order.trim()) body.order_no = f.order.trim()
  }
  busy.value = true
  try {
    await post(`/admin/fees/merchants/${props.summary.merchant_id}/${props.what}`, body,
      { 'Idempotency-Key': props.keys.for({ merchant: props.summary.merchant_id, what: props.what, ...body }) })
    props.keys.done()
    emit('done')
  } catch (e) {
    if (refused(e)) props.keys.done(); else unsure.value = true
    error.value = e instanceof ApiError && has('ad.fee.e.' + e.code) ? t('ad.fee.e.' + e.code, { v: money(Number(e.details?.most ?? 0), props.book.currency) }) : (e as Error).message
  } finally { busy.value = false }
}
</script>

<template>
  <div class="sheet-mask" data-testid="afee-hand" :data-what="what" @click.self="shut">
    <div class="sheet center">
      <div class="sheet-head"><h2>{{ t('ad.fee.h.' + what) }} · {{ summary.merchant_name }} <span class="muted small">#{{ summary.merchant_id }}</span></h2></div>
      <div class="sheet-body stack">
        <p class="muted small" style="margin:0">{{ t(`ad.fee.h.${what}_hint`) }}</p>
        <p style="margin:0" data-testid="afee-hand-now"><b>{{ now }}</b></p>
        <div v-if="what === 'adjust'" class="row" style="gap:14px">
          <label class="chk"><input v-model="f.less" type="radio" :value="true" data-testid="afee-hand-less" /> {{ t('ad.fee.h.less') }}</label>
          <label class="chk"><input v-model="f.less" type="radio" :value="false" data-testid="afee-hand-more" /> {{ t('ad.fee.h.more') }}</label>
        </div>
        <label v-if="what === 'adjust'" class="f">{{ t(f.less ? 'ad.fee.h.order_less' : 'ad.fee.h.order_more') }}<input v-model="f.order" maxlength="40" autocomplete="off" data-testid="afee-hand-order" /></label>
        <label class="f">{{ t('ad.fee.h.amount') }} ({{ book.currency }})<input v-model="f.amount" inputmode="decimal" data-testid="afee-hand-amount" /></label>
        <template v-if="what === 'receipt'">
          <label class="f">{{ t('ad.fee.h.method') }}<input v-model="f.method" maxlength="60" data-testid="afee-hand-method" /></label>
          <label class="f">{{ t('ad.fee.h.paid_at') }}<input v-model="f.at" type="datetime-local" data-testid="afee-hand-at" /></label>
        </template>
        <label class="f">{{ t('ad.fee.h.note') }}<textarea v-model="f.note" rows="2" maxlength="200" data-testid="afee-hand-note"></textarea></label>
        <div v-if="error" class="banner bad" data-testid="afee-hand-error">{{ error }}</div>
      </div>
      <div class="sheet-foot row" style="gap:8px">
        <button class="btn grow" :disabled="busy" data-testid="afee-hand-close" @click="shut">{{ t('cancel') }}</button>
        <button class="btn primary grow" :disabled="busy" data-testid="afee-hand-save" @click="save">{{ t('ad.fee.h.save') }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.f { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.chk { display: inline-flex; align-items: center; gap: 6px; }
.chk input { width: auto; }
</style>

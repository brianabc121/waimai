<script setup lang="ts">
// Closing a failed delivery (docs/DELIVERY_FAIL_DESIGN.md §4.4, mockup 04,
// rules SB3–SB5): why, whose side it was, and on the customer's side what the
// store keeps of what was paid. The same dialog on the dispatch page and the
// order details. What was paid comes from the server (GET …/close-failed);
// the close says what it showed (expect_paid), and when that changed
// meanwhile nothing is done and the dialog shows it again.
import { computed, onMounted, ref } from 'vue'
import { ApiError, get, post } from '../api'
import { has, money, t, toMinor } from '../i18n'
import { methodText } from '../overpaid'
import '../checkout'
import '../deliveryFail'
import type { Order } from '../types'

interface Quote {
  paid: number; prepaid: number; credit: number; pay_type: string; method: string; fee: number
  code: string; fault: '' | 'customer' | 'store'; stock: boolean; waste?: number
}
type Fault = '' | 'customer' | 'store'

const props = defineProps<{ order: Order }>()
const emit = defineEmits<{ close: []; done: [] }>()

// the server's CloseCodes, in the order offered; the first four are the
// customer's side, vehicle and late the store's, other either
const CODES = ['unreachable', 'refused', 'address', 'gone', 'vehicle', 'late', 'other']
const faultOf = (c: string): Fault => ['unreachable', 'refused', 'address', 'gone'].includes(c) ? 'customer'
  : c === 'vehicle' || c === 'late' ? 'store' : ''

const cur = computed(() => props.order.currency)
const m = (v: number) => money(v, cur.value)
const q = ref<Quote | null>(null)
const error = ref('')
const busy = ref(false)
const code = ref('')
const words = ref('')
const fault = ref<Fault>('')
const keptText = ref('0')

const text = (v: number) => (v / 100).toFixed(2)
async function load(first: boolean) {
  try {
    const x = await get<Quote>(`/merchant/orders/${props.order.id}/close-failed`)
    q.value = x
    if (first) {
      // the rider's reason, and whose side it makes it (§4.4: 默认带骑手报的原因)
      code.value = CODES.includes(x.code) ? x.code : ''
      fault.value = x.fault || faultOf(code.value)
    }
    if (kept.value > x.paid) keptText.value = text(x.paid)
  } catch (e) { error.value = (e as Error).message }
}
onMounted(() => void load(true))

function pickCode(c: string) {
  code.value = c
  fault.value = faultOf(c) || (c === 'other' ? '' : fault.value)
}
function pickFault(f: Fault) {
  fault.value = f
  if (f === 'store') keptText.value = '0'
}

const paid = computed(() => q.value?.paid ?? 0)
// on the store's side nothing is kept (SB3)
const kept = computed(() => fault.value === 'customer' ? toMinor(keptText.value.trim() || '0') : 0)
const keptOk = computed(() => /^\d*(\.\d{0,2})?$/.test(keptText.value.trim()) && kept.value >= 0 && kept.value <= paid.value)
// what is kept comes out of what was paid ahead first, then the balance (SB3)
const keptAhead = computed(() => Math.min(kept.value, q.value?.prepaid ?? 0))
const keptCredit = computed(() => kept.value - keptAhead.value)
const giveBack = computed(() => Math.max(0, (q.value?.prepaid ?? 0) - keptAhead.value))
const creditBack = computed(() => Math.max(0, (q.value?.credit ?? 0) - keptCredit.value))
const how = computed(() => q.value ? methodText(q.value.pay_type, q.value.method) : '')
const fee = computed(() => Math.min(q.value?.fee ?? 0, paid.value))
const presets = computed(() => [
  { k: 'all_back', v: 0 },
  ...(fee.value > 0 && fee.value < paid.value ? [{ k: 'keep_fee', v: fee.value }] : []),
  { k: 'keep_all', v: paid.value },
])

const ready = computed(() => !!q.value && !!code.value && (code.value !== 'other' || !!words.value.trim()) && !!fault.value && keptOk.value)

async function go() {
  if (!ready.value || busy.value || !q.value) return
  busy.value = true
  error.value = ''
  try {
    await post(`/merchant/orders/${props.order.id}/close-failed`, {
      expected_version: props.order.version, code: code.value, reason: code.value === 'other' ? words.value.trim() : '',
      fault: fault.value, kept: kept.value, expect_paid: q.value.paid,
    })
    emit('done')
  } catch (e) {
    if (e instanceof ApiError && e.code === 'AMOUNT_CHANGED') {
      error.value = t('sb.cl.changed')
      await load(false)
    } else if (e instanceof ApiError && e.code === 'VERSION_CONFLICT') error.value = t('conflict')
    else if (e instanceof ApiError && has('sb.cl.err.' + e.code)) error.value = t('sb.cl.err.' + e.code)
    else error.value = (e as Error).message
  }
  busy.value = false
}
</script>

<template>
  <Teleport to="body">
  <div class="fc-mask" @click.self="emit('close')" @keydown.esc.stop="emit('close')">
    <form class="fc" role="dialog" aria-modal="true" aria-labelledby="fc-title" data-testid="fail-close" @submit.prevent="go">
      <header class="fc-head">
        <div>
          <h3 id="fc-title">{{ t('sb.cl.title', { no: order.public_no }) }}</h3>
          <p class="fc-sub">{{ t('sb.cl.sub', { total: m(order.totals.total) }) }}</p>
        </div>
        <button type="button" class="fc-x" :aria-label="t('sb.cl.back')" @click="emit('close')">×</button>
      </header>

      <section class="fc-sec">
        <div class="fc-label">{{ t('sb.cl.why') }}</div>
        <div class="fc-chips" role="group" :aria-label="t('sb.cl.why')">
          <button v-for="c in CODES" :key="c" type="button" class="fc-chip" :class="{ on: code === c }" :aria-pressed="code === c"
            data-testid="fc-code" :data-code="c" @click="pickCode(c)">{{ t('sb.cl.code.' + c) }}</button>
        </div>
        <input v-if="code === 'other'" v-model="words" class="fc-words" maxlength="200" :placeholder="t('sb.cl.other_ph')" data-testid="fc-words" />
      </section>

      <section class="fc-sec">
        <div class="fc-label">{{ t('sb.cl.fault') }}</div>
        <div class="fc-row">
          <div class="fc-seg" role="group" :aria-label="t('sb.cl.fault')">
            <button v-for="f in (['customer', 'store'] as const)" :key="f" type="button" :class="{ on: fault === f }" :aria-pressed="fault === f"
              data-testid="fc-fault" :data-fault="f" @click="pickFault(f)">{{ t('sb.cl.f.' + f) }}</button>
          </div>
          <span class="fc-muted">{{ t(code === 'other' && !fault ? 'sb.cl.fault_pick' : 'sb.cl.fault_hint') }}</span>
        </div>
      </section>

      <section class="fc-sec" data-testid="fc-money">
        <div class="fc-label">{{ t('sb.cl.money') }}</div>
        <p v-if="!q && !error" class="fc-muted">{{ t('loading') }}</p>
        <p v-else-if="q && !paid" class="fc-muted" data-testid="fc-unpaid">{{ t('sb.cl.unpaid') }}</p>
        <template v-else-if="q">
          <div class="fc-row fc-paid">
            <span>{{ t('sb.cl.paid', { s: m(paid) }) }}</span>
            <span v-if="q.prepaid" class="fc-tag">{{ t('sb.cl.ahead', { how }) }}<template v-if="q.credit"> {{ m(q.prepaid) }}</template></span>
            <span v-if="q.credit" class="fc-tag">{{ t('ck.pt.credit') }}<template v-if="q.prepaid"> {{ m(q.credit) }}</template></span>
            <span v-if="fault === 'customer'" class="fc-presets">
              <button v-for="p in presets" :key="p.k" type="button" class="fc-preset" :class="{ on: kept === p.v }" :data-preset="p.k"
                @click="keptText = text(p.v)">{{ t('sb.cl.' + p.k, { s: m(p.v) }) }}</button>
            </span>
          </div>
          <template v-if="fault === 'customer'">
            <label class="fc-row fc-kept">
              <span>{{ t('sb.cl.kept') }}</span>
              <input v-model="keptText" inputmode="decimal" class="fc-amount" :class="{ bad: !keptOk }" data-testid="fc-kept" />
              <span class="fc-muted" :class="{ bad: !keptOk }">{{ t(keptOk ? 'sb.cl.kept_hint' : 'sb.cl.kept_bad', { s: m(paid) }) }}</span>
            </label>
            <div class="fc-boxes">
              <div class="fc-box"><span>{{ t('sb.cl.takings') }}</span><b data-testid="fc-takings">{{ m(kept) }}</b></div>
              <div class="fc-box back"><span>{{ t('sb.cl.give_back') }}</span>
                <b data-testid="fc-give-back">{{ m(giveBack + creditBack) }}</b>
                <small v-if="giveBack"><template v-if="creditBack">{{ m(giveBack) }} · </template>{{ t('sb.cl.give_how', { how }) }}</small>
                <small v-if="creditBack" data-testid="fc-credit-back">{{ t('sb.cl.credit_back', { s: m(creditBack) }) }}</small>
                <small v-if="!giveBack && !creditBack">{{ t('sb.cl.nothing_back') }}</small>
              </div>
            </div>
          </template>
          <p v-else-if="fault === 'store'" class="fc-store">{{ t('sb.cl.store_all') }}</p>
        </template>
      </section>

      <section v-if="q?.stock" class="fc-sec" data-testid="fc-stock">
        <div class="fc-label">{{ t('sb.cl.stock') }}</div>
        <p class="fc-line">{{ q.waste ? t('sb.cl.waste', { s: m(q.waste) }) : t('sb.cl.waste_any') }}<template v-if="fault"> · {{ t('sb.cl.f.' + fault) }}</template></p>
      </section>
      <p class="fc-sec fc-muted fc-after">{{ t('sb.cl.after') }}</p>

      <p v-if="error" class="fc-error" role="alert" data-testid="fc-error">{{ error }}</p>
      <footer class="fc-foot">
        <span class="fc-muted">{{ t('sb.cl.final') }}</span>
        <span class="fc-btns">
          <button type="button" class="btn" @click="emit('close')">{{ t('sb.cl.back') }}</button>
          <button type="submit" class="btn fc-go" :disabled="!ready || busy" data-testid="fc-go">{{ t('sb.cl.go') }}</button>
        </span>
      </footer>
    </form>
  </div>
  </Teleport>
</template>

<style scoped>
/* mockup 04: paper, deep red, quiet greys, as the reason dialog (ReasonSheet) */
.fc-mask { position: fixed; inset: 0; z-index: 70; display: grid; place-items: center; padding: 16px; background: rgba(30, 20, 14, .45); }
.fc { width: min(640px, 100%); max-height: calc(100vh - 32px); overflow: auto; box-sizing: border-box; background: #fffdf9;
  border: 1px solid #ebe2d7; border-radius: 16px; box-shadow: 0 24px 60px rgba(40, 20, 10, .28); color: #3a2a20; }
.fc-head { display: flex; justify-content: space-between; align-items: flex-start; gap: 12px; padding: 18px 20px 14px; border-bottom: 1px solid #ebe2d7; }
.fc-head h3 { margin: 0; font-size: 18px; }
.fc-sub { margin: 4px 0 0; color: #7a6c62; font-size: 13px; }
.fc-x { border: 1px solid #ebe2d7; background: #fff; border-radius: 10px; width: 34px; height: 34px; font-size: 18px; cursor: pointer; color: #3a2a20; }
.fc-sec { padding: 12px 20px; border-bottom: 1px solid #f1e9df; margin: 0; }
.fc-label { color: #7a6c62; font-size: 13px; margin-bottom: 8px; }
.fc-chips { display: flex; flex-wrap: wrap; gap: 8px; }
.fc-chip { border: 1px solid #e3d8cc; background: #fff; border-radius: 999px; padding: 6px 14px; font: inherit; font-size: 14px; cursor: pointer; color: inherit; }
.fc-chip.on { border-color: #b42318; background: #fbeae6; color: #8f1c13; font-weight: 600; }
.fc-words { margin-top: 8px; width: 100%; box-sizing: border-box; border: 1px solid #e3d8cc; border-radius: 10px; padding: 8px 10px; font: inherit; }
.fc-row { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; }
.fc-seg { display: inline-flex; border: 1px solid #e3d8cc; border-radius: 10px; overflow: hidden; }
.fc-seg button { border: 0; background: #fff; padding: 7px 16px; font: inherit; font-size: 14px; cursor: pointer; color: inherit; }
.fc-seg button.on { background: #a2291d; color: #fff; font-weight: 600; }
.fc-muted { color: #7a6c62; font-size: 13px; }
.fc-muted.bad, .fc-amount.bad { color: #b42318; border-color: #b42318; }
.fc-paid { font-size: 15px; }
.fc-tag { background: #e6f0fb; color: #2b5c8a; border-radius: 6px; padding: 2px 8px; font-size: 12px; }
.fc-presets { margin-inline-start: auto; display: inline-flex; gap: 6px; flex-wrap: wrap; }
.fc-preset { border: 1px solid #e3d8cc; background: #fff; border-radius: 8px; padding: 4px 10px; font: inherit; font-size: 13px; cursor: pointer; color: inherit; }
.fc-preset.on { border-color: #b42318; color: #8f1c13; }
.fc-kept { margin-top: 10px; }
.fc-amount { width: 120px; border: 1px solid #e3d8cc; border-radius: 10px; padding: 7px 10px; font: inherit; font-size: 15px; }
.fc-boxes { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; margin-top: 12px; }
.fc-box { background: #fbf3ea; border-radius: 10px; padding: 10px 12px; display: grid; gap: 4px; }
.fc-box span { color: #7a6c62; font-size: 13px; }
.fc-box b { font-size: 20px; }
.fc-box.back { background: #fcefee; color: #8f1c13; }
.fc-box.back span { color: #a2291d; }
.fc-box small { font-size: 12px; }
.fc-store, .fc-line { margin: 0; font-size: 14px; }
.fc-after { font-size: 12px; }
.fc-error { margin: 0; padding: 8px 20px; color: #b42318; font-size: 13px; }
.fc-foot { display: flex; justify-content: space-between; align-items: center; gap: 10px; padding: 12px 20px 16px; flex-wrap: wrap; }
.fc-btns { display: inline-flex; gap: 8px; }
.fc-go { background: #a2291d; border-color: #a2291d; color: #fff; font-weight: 600; }
.fc-go:disabled { opacity: .45; }
.fc-box { align-content: start; }
@media (max-width: 560px) { .fc-boxes { grid-template-columns: 1fr; } .fc-presets { margin-inline-start: 0; } }
</style>

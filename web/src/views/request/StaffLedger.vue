<script setup lang="ts">
// The back office's "往来账" (docs/STAFF_REQUEST_DESIGN.md §7.5, effect
// picture 08): each person's account at the store (+ the store owes them,
// − they owe it), what is still to be paid, money paid they have not said
// they got; one person's entries, payments and open requests, with paying,
// taking back and cancelling a payment they did not get.
import { onMounted, ref, watch } from 'vue'
import { get, post } from '../../api'
import { stableKey } from '../../retry'
import { money, t, whenText } from '../../i18n'
import { rqError, rqTitle, type LedgerLine, type LedgerOfPerson, type StaffLedger, type StaffMove, type StaffRequest, type SupplierPay } from '../../requests'
import PaySheet from './PaySheet.vue'
import './moneyStrings'

const props = defineProps<{ base: string; user?: number }>()
const emit = defineEmits<{ open: [id: number]; changed: [] }>()
const book = ref<StaffLedger | null>(null)
const one = ref<LedgerOfPerson | null>(null)
const error = ref(''), notice = ref(''), busy = ref(false)
const m = (v: number) => money(v, book.value?.currency)
const signed = (v: number) => (v > 0 ? '+' : v < 0 ? '−' : '') + m(Math.abs(v))

async function load() {
  try { book.value = await get<StaffLedger>(`${props.base}/staff-ledger`); error.value = '' } catch (e) { error.value = rqError(e) }
}
// the person picked last is the one shown (review 5b80f72 F09b-12)
let pickSeq = 0
async function pick(l: LedgerLine | { user_id: number }) {
  const n = ++pickSeq
  try {
    const x = await get<LedgerOfPerson>(`${props.base}/staff-ledger/${l.user_id}`)
    if (n === pickSeq) { one.value = x; error.value = '' }
  } catch (e) { if (n === pickSeq) error.value = rqError(e) }
}
onMounted(async () => { await load(); if (props.user) await pick({ user_id: props.user }) })
// another person's account asked for while open (a person's file, F09b-4)
watch(() => props.user, u => { if (u) void pick({ user_id: u }) })

// paying an open request, what the store owes, or taking back what they owe
const paying = ref<{ mode: 'pay' | 'receive'; max: number; requestId?: number } | null>(null)
const payOpen = (r: StaffRequest) => { paying.value = { mode: 'pay', max: r.money?.may_pay ?? 0, requestId: r.id } }
async function paid(x: StaffMove | SupplierPay) {
  paying.value = null
  notice.value = t('kind' in x && x.kind === 'receive' ? 'jc.p.done_receive' : 'jc.p.done_pay', { n: m(x.amount) })
  emit('changed')
  await load(); if (one.value) await pick(one.value)
}
// the same press sent again is the same cancelling (review 5b80f72 F09b-18)
const cancelKey = stableKey()
async function cancel(x: StaffMove) {
  if (!one.value || !confirm(t('jc.b.cancel_confirm'))) return
  busy.value = true; error.value = ''
  try {
    await post(`${props.base}/staff-money/${x.id}/cancel`, {}, { 'Idempotency-Key': cancelKey.for({ cancel_move: x.id }) }); cancelKey.done()
    notice.value = t('jc.p.cancelled'); emit('changed')
    await load(); await pick(one.value)
  } catch (e) { error.value = rqError(e) }
  busy.value = false
}
const moveState = (x: StaffMove) => x.cancelled_at ? 'cancelled' : x.kind === 'receive' ? '' : x.received_at ? 'got' : x.disputed_at ? 'disputed' : 'waiting'
</script>

<template>
  <section class="ox-stack" data-testid="rq-ledger">
    <div v-if="error" class="banner bad" data-testid="ledger-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="ledger-notice">{{ notice }}</div>
    <div v-if="book" class="ox-kpis">
      <div class="ox-kpi"><span>{{ t('jc.l.owed') }}</span><b data-testid="ledger-owed">{{ m(book.owed) }}</b></div>
      <div class="ox-kpi"><span>{{ t('jc.l.owing') }}</span><b data-testid="ledger-owing">{{ m(book.owing) }}</b></div>
    </div>
    <div v-if="book" class="ox-split wide">
      <div class="ox-panel flush">
        <div class="ox-scroll">
          <table class="data">
            <thead><tr><th>{{ t('jc.l.person') }}</th><th class="num">{{ t('jc.l.due') }}</th><th class="num">{{ t('jc.l.to_pay') }}</th><th class="num">{{ t('jc.l.unconfirmed') }}</th></tr></thead>
            <tbody>
              <tr v-for="l in book.lines" :key="l.user_id" :class="{ picked: one?.user_id === l.user_id }" :data-person="l.name" @click="pick(l)">
                <td><b>{{ l.name }}</b><div v-if="l.gone && l.due !== 0" class="small bad" data-testid="ledger-gone">{{ t('jc.l.gone_unsettled') }}</div>
                  <div v-else class="small muted">{{ l.gone ? t('jc.l.gone') : t('role.' + l.role) }}</div></td>
                <td class="num" :class="{ bad: l.due < 0, ok: l.due > 0 }" data-testid="ledger-due">{{ signed(l.due) }}</td>
                <td class="num">{{ l.to_pay ? m(l.to_pay) : '—' }}</td>
                <td class="num">{{ l.unconfirmed ? m(l.unconfirmed) : '—' }}<div v-if="l.disputed" class="small bad">{{ t('jc.l.disputed_n', { n: l.disputed }) }}</div></td>
              </tr>
            </tbody>
          </table>
        </div>
        <p v-if="!book.lines.length" class="ox-empty">{{ t('jc.l.none') }}</p>
        <p class="small muted rq-foot">{{ t('jc.l.hint') }}</p>
      </div>
      <div class="ox-panel" data-testid="ledger-person">
        <template v-if="one">
          <div class="ox-panel-h"><h2>{{ one.name }}</h2><span class="grow"></span>
            <b :class="{ bad: one.due < 0, ok: one.due > 0 }" data-testid="ledger-person-due">{{ signed(one.due) }}</b></div>
          <div v-if="book.can_pay" class="row sl-acts">
            <button v-if="one.due < 0" class="btn" data-testid="ledger-receive" @click="paying = { mode: 'receive', max: -one.due }">{{ t('jc.l.receive') }}</button>
            <button v-if="one.due > 0 && !one.open.length" class="btn" data-testid="ledger-pay-owed" @click="paying = { mode: 'pay', max: one.due }">{{ t('jc.l.pay_owed') }}</button>
          </div>
          <template v-if="one.open.length">
            <h3>{{ t('jc.l.open') }}</h3>
            <div v-for="r in one.open" :key="r.id" class="sl-open" :data-no="r.no">
              <button class="btn link grow sl-link" @click="emit('open', r.id)">{{ r.no }} · {{ rqTitle(r) }}</button>
              <span class="small">{{ t('jc.b.to_pay') }} {{ m(r.money?.to_pay ?? 0) }}</span>
              <button v-if="r.can_pay && (r.money?.may_pay ?? 0) > 0" class="btn primary small" data-testid="ledger-pay" @click="payOpen(r)">{{ t('jc.b.pay') }}</button>
            </div>
          </template>
          <h3>{{ t('jc.b.moves') }}</h3>
          <div v-for="x in one.moves" :key="x.id" class="sl-move small" :data-move="x.id" :data-state="moveState(x)">
            <span class="grow"><b :class="{ strike: x.cancelled_at }">{{ t('jc.move.' + x.kind) }} {{ m(x.amount) }}</b> · {{ t('jc.way.' + x.way) }}<template v-if="x.request_no"> · {{ x.request_no }}</template>
              <span class="muted"> · {{ x.by }} {{ whenText(x.at) }}</span></span>
            <span v-if="moveState(x)" class="ox-pill" :class="{ ok: moveState(x) === 'got', bad: moveState(x) === 'disputed', warn: moveState(x) === 'waiting', plain: moveState(x) === 'cancelled' }">{{ t('jc.b.' + moveState(x)) }}</span>
            <span v-if="x.stale && moveState(x) === 'waiting'" class="small bad" data-testid="ledger-stale">{{ t('jc.b.stale') }}</span>
            <button v-if="book.can_pay && x.kind !== 'receive' && !x.received_at && !x.cancelled_at" class="btn link small" :disabled="busy" data-testid="ledger-cancel" @click="cancel(x)">{{ t('jc.b.cancel') }}</button>
          </div>
          <p v-if="!one.moves.length" class="small muted">{{ t('jc.b.no_moves') }}</p>
          <h3>{{ t('jc.l.entries') }}</h3>
          <div v-for="(e, i) in one.entries" :key="i" class="sl-entry small" :data-kind="e.kind">
            <span class="grow">{{ t('jc.l.e.' + e.kind) }}<template v-if="e.request_no"> · {{ e.request_no }}</template><template v-if="e.way"> · {{ t('jc.way.' + e.way) }}</template>
              <span class="muted"> · {{ whenText(e.at) }}</span></span>
            <b :class="e.amount < 0 ? 'bad' : 'ok'">{{ signed(e.amount) }}</b>
            <span class="muted sl-bal">{{ t('jc.l.balance', { n: signed(e.balance) }) }}</span>
          </div>
          <p v-if="!one.entries.length" class="small muted">{{ t('jc.l.none') }}</p>
        </template>
        <p v-else class="small muted">{{ t('jc.l.pick') }}</p>
      </div>
    </div>
    <PaySheet v-if="paying && one && book" :base="base" :mode="paying.mode" :name="one.name" :user-id="one.user_id" :request-id="paying.requestId"
      :max="paying.max" :currency="book.currency" @done="paid" @close="paying = null" />
  </section>
</template>

<style scoped>
.ox-kpis { display: flex; gap: 12px; flex-wrap: wrap; }
.ox-kpi { display: grid; gap: 2px; border: 1px solid var(--line); border-radius: 12px; padding: 10px 14px; background: #fff; min-width: 160px; }
.ox-kpi span { font-size: 12.5px; color: var(--muted); }
.ox-kpi b { font-size: 20px; }
.rq-foot { padding: 10px 14px; margin: 0; }
.bad { color: var(--bad); } .ok { color: var(--ok); }
.sl-acts { gap: 8px; margin-bottom: 8px; }
.sl-open, .sl-move, .sl-entry { display: flex; gap: 8px; align-items: center; padding: 7px 0; border-bottom: 1px solid #f0e6d8; flex-wrap: wrap; }
.sl-link { text-align: start; padding: 0; }
.sl-bal { min-width: 110px; text-align: end; }
.strike { text-decoration: line-through; color: var(--muted); }
h3 { margin: 14px 0 4px; font-size: 14px; }
</style>

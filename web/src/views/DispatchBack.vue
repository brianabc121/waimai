<script setup lang="ts">
// A rider back at the store, done in one sheet (docs/RIDER_FINISH_DESIGN.md §4.3, Q5–Q7; PRICING_CHECK.md PS10,
// PS11): every order they carried with what was taken at the door, the change the store gave for it and what it
// brings back; what they hand in all together, the cash taken before and not handed in included. By default every
// order is delivered and paid in full in cash; 没送到 sends one back to the middle column (its change comes back),
// 改 takes less or paid online at the door. Someone who keeps the cash counts it in: exactly what is due, the
// orders are confirmed and the cash taken in at once; otherwise the orders are confirmed all the same and the
// cash page takes it in order by order. Without the cash permission the orders alone are confirmed (Q7).
// What is due at the door and the change are the board's; the sheet adds up the rows as typed to show the total,
// the server checks what was counted against its own (HAND_IN_DIFF).
import { computed, reactive, ref, watch } from 'vue'
import { ApiError, get, post } from '../api'
import { money, t, toMajor, toMinor } from '../i18n'
import { sameAgain } from '../retry'
import { can } from '../session'
import { channelName } from '../checkout'
import { bagText } from '../runTag'
import type { BoardChange, FinishResult, Order, PayChannel, PayOptions } from '../types'
import '../dispatch'
import '../riderFloat'
import { apiChangeError, doorPlans } from '../change'
import { FAIL_CODES, type FailCode } from '../deliveryFail'

const props = defineProps<{ branchId: number; riderId: number; name: string; orders: Order[]
  changes: Record<string, BoardChange>; before: number; float: number; floatBack: number; currency: string }>()
const emit = defineEmits<{ close: []; changed: []; done: [msg: string] }>()

// why it failed: the rider's five (docs/DELIVERY_FAIL_DESIGN.md §4.1)
const REASONS = FAIL_CODES
type Reason = FailCode
// what the desk shows is due at the door: nothing once paid; in cash taken to the smallest unit of the
// country (docs/CASH_CHANGE_DESIGN.md §5.2, LQ4), paid online at the door as it is
const doorDue = (o: Order, online = false): number => (o.due ?? 0) <= 0 || o.payment_status === 'paid' ? 0
  : online ? o.due ?? 0 : o.cash_due ?? o.due ?? 0
// What the board says of the rider besides the rows. From the send until the
// server answers it is as it was then: once the first try had gone through,
// the same money was in "taken before" and in the rows, and the sheet asked
// for it twice (review bea0966 F14-4).
type Held = Pick<typeof props, 'before' | 'float' | 'floatBack' | 'changes'>
const kept = ref<Held | null>(null)
const now = computed<Held>(() => kept.value ?? props)
const changeOf = (o: Order) => now.value.changes[String(o.id)]?.change ?? 0
// The change the customer chose to have put into their balance (docs/CHANGE_TO_BALANCE_DESIGN.md §4.7, LQ16): worked
// out from what they handed over, as the server does; its cash comes back with the order's. Such an order's row
// starts at the note they said, and what was handed over goes to the server with it.
const stores = (o: Order) => !!o.tender_change && !o.tender_change.done && (o.change_to ?? 'cash') !== 'cash'
const startGot = (o: Order) => stores(o) && !o.tender_change!.why && o.cash_tender && o.cash_tender >= doorDue(o) ? o.cash_tender : doorDue(o)
// why: nothing picked at first, as in the desk's own dialog. "Could not reach the customer" was picked beforehand, and
// a tap on 没送到 alone wrote the failure down as the customer's side (review 21f1e0c F14-11)
interface Row { o: Order; outcome: 'delivered' | 'failed'; pay: 'cash' | 'online'; got: string; channel: number; why: Reason | ''
  note: string; edit: boolean }
const rowOf = (o: Order): Row => ({ o, outcome: 'delivered', pay: 'cash', got: String(toMajor(startGot(o))), channel: 0,
  why: '', note: '', edit: false })
const rows = reactive<Row[]>(props.orders.map(rowOf))
// the board was read again: an order the rider finished on the phone leaves, one whose amount changed is
// collected in full again
watch(() => props.orders, os => { if (!lost.value && !busy.value) follow(os) })
function follow(os: Order[]) {
  for (let i = rows.length - 1; i >= 0; i--) {
    const o = os.find(x => x.id === rows[i].o.id)
    if (!o) { rows.splice(i, 1); continue }
    if (doorDue(o) !== doorDue(rows[i].o)) rows[i].got = String(toMajor(startGot(o)))
    rows[i].o = o
  }
}
// the answer of the last try was lost: it may have gone through, so the sheet
// stays as it was sent, whatever the board says meanwhile, and the button
// sends the same again (review d70f746 F14-1)
const lost = ref(false)
const error = ref('')
const busy = ref(false)

// paid online at the door: the store's methods
const channels = ref<PayChannel[] | null>(null)
async function online(r: Row) {
  r.pay = 'online'
  if (channels.value) { if (channels.value.length === 1) r.channel = channels.value[0].id; return }
  try {
    channels.value = (await get<PayOptions>(`/merchant/branches/${props.branchId}/pay-options`)).channels
    if (channels.value.length === 1) r.channel = channels.value[0].id
  } catch (e) { error.value = (e as Error).message }
}

const reasonOf = (r: Row) => r.why === 'other' ? r.note.trim() : r.why
const gotOf = (r: Row) => toMinor(r.got)
const badGot = (r: Row) => r.got.trim() === '' || !isFinite(Number(r.got)) || Number(r.got) < 0
const rowDue = (r: Row) => doorDue(r.o, r.pay === 'online')
// what the rider took at the door in cash: at most what was due (P13), more was change given back
const takenOf = (r: Row) => r.outcome !== 'delivered' || r.pay !== 'cash' || badGot(r) ? 0 : Math.min(gotOf(r), doorDue(r.o))
const shortOf = (r: Row) => r.outcome === 'delivered' && r.pay === 'cash' && doorDue(r.o) > 0 && !badGot(r) ? Math.max(0, doorDue(r.o) - gotOf(r)) : 0
// what of the customer's change went into their balance: the way they chose, for what they handed over. A way that
// cannot be done now (the store's or the country's switch, over the most of an order or of what the customer may
// hold, the orders before it on this sheet counted) stores nothing: the rider gave it back in cash.
const storing = (r: Row) => r.outcome === 'delivered' && r.pay === 'cash' && stores(r.o) && doorDue(r.o) > 0
const plans = computed(() => {
  // in the order the server takes them
  const rs = rows.filter(storing).sort((a, b) => a.o.id - b.o.id)
  const ps = doorPlans(rs.map(r => ({ who: r.o.customer_phone, given: badGot(r) ? 0 : gotOf(r), due: doorDue(r.o),
    chosen: r.o.change_to, rule: r.o.tender_change?.rule })))
  return new Map(rs.map((r, i) => [r.o.id, ps[i]]))
})
const planOf = (r: Row) => plans.value.get(r.o.id)
const storeOf = (r: Row) => { const p = planOf(r); return !p || p.err ? 0 : p.store }
const anyStore = computed(() => rows.some(r => stores(r.o)))
// what the order brings back: the cash taken, what went into the balance and the change (PS10, LQ16); not
// delivered, the change alone
const backOf = (r: Row) => takenOf(r) + storeOf(r) + changeOf(r.o)
const owed = computed(() => now.value.before + rows.reduce((s, r) => s + backOf(r), 0))
// the change of orders the rider still carries that are not on this sheet (given, not picked up yet)
const still = computed(() => Math.max(0, now.value.float - now.value.floatBack - rows.reduce((s, r) => s + changeOf(r.o), 0)))
const ready = computed(() => rows.every(r => r.outcome === 'failed' ? !!reasonOf(r)
  : doorDue(r.o) === 0 || (r.pay === 'online' ? !!r.channel : !badGot(r))))

function toggleFailed(r: Row) { r.outcome = r.outcome === 'failed' ? 'delivered' : 'failed'; r.edit = false }

// the cash: only who keeps it (the cash page's permission, Q7)
const keeps = computed(() => can('cash'))
const counted = ref(String(toMajor(owed.value)))
// the total follows the rows until the desk types what it counted
const typed = ref(false)
watch(owed, v => { if (!typed.value && !lost.value) counted.value = String(toMajor(v)) })
const badCounted = computed(() => counted.value.trim() === '' || !isFinite(Number(counted.value)) || Number(counted.value) < 0)

// after: the orders confirmed and the cash out by diff (05), or some passed over
const diff = ref<FinishResult['diff']>(null)
const skipped = ref<string[]>([])
const done = ref(false)
// how many the sheet confirmed: the rows leave once the board is read again
const sent = ref(0)

const tries = sameAgain<Record<string, unknown>>()
// While the request is on its way the sheet stays: its answer says which
// orders were skipped and whether the money was taken, and a sheet closed
// would show none of it (review 21f1e0c F14-7). While the answer is lost the
// request to send again is kept here alone: a tap beside the sheet does not
// close it, and its button asks first (review bea0966 F14-3).
function shut() {
  if (busy.value || lost.value && !confirm(t('dsp.fin.lost_shut'))) return
  if (done.value) emit('done', '')
  else emit('close')
}
async function go() {
  if (busy.value || !lost.value && (!ready.value || (keeps.value && badCounted.value))) return
  const body: Record<string, unknown> = {
    orders: rows.map(r => {
      const due = rowDue(r)
      if (r.outcome === 'failed') return { order_id: r.o.id, outcome: 'failed', code: r.why, reason: r.note.trim() }
      if (due > 0 && r.pay === 'online') return { order_id: r.o.id, outcome: 'delivered', due, collected: 0, pay: { type: 'online', channel_id: r.channel } }
      // given: what the customer handed over, by which the change that goes into their balance is worked out; a way
      // that cannot be done now is given back in cash
      if (due > 0 && stores(r.o)) return { order_id: r.o.id, outcome: 'delivered', due, collected: takenOf(r), given: gotOf(r), change_to: planOf(r)?.err ? 'cash' : undefined }
      return { order_id: r.o.id, outcome: 'delivered', due, collected: due > 0 ? takenOf(r) : 0 }
    }),
  }
  if (keeps.value) body.counted = toMinor(counted.value)
  const x = tries.take(body)
  kept.value ??= { before: props.before, float: props.float, floatBack: props.floatBack, changes: props.changes }
  busy.value = true; error.value = ''; sent.value = rows.length
  try {
    const res = await post<FinishResult>(`/merchant/branches/${props.branchId}/riders/${props.riderId}/finish`, x.body,
      { 'Idempotency-Key': x.key })
    tries.done(); lost.value = false
    const n = rows.filter(r => r.outcome === 'delivered').length - (res.skipped ?? []).length
    skipped.value = (res.skipped ?? []).map(x => x.public_no)
    emit('changed')
    if (res.hand_in && !skipped.value.length) {
      emit('done', t('dsp.fin.done', { name: props.name, n, s: money(res.hand_in.returned, props.currency), f: money(res.hand_in.float, props.currency) }))
    } else if (!skipped.value.length && !res.diff) {
      // without the cash permission the cash waits for who keeps it (Q7); with it, there was nothing to hand in
      emit('done', keeps.value ? t('dsp.fin.done_none', { name: props.name, n })
        : t('dsp.fin.done_orders', { name: props.name, n, s: money(res.owed + res.float_back, props.currency) }))
    } else {
      diff.value = res.diff
      done.value = true
    }
  } catch (e) {
    if (tries.failed(e, x)) { lost.value = true; error.value = t('dsp.fin.lost'); return }
    // the server said no: the rows are the board's again
    lost.value = false; kept.value = null; follow(props.orders)
    const d = e instanceof ApiError ? e.details as Record<string, unknown> | undefined : undefined
    if (e instanceof ApiError && e.code === 'AMOUNT_CHANGED') {
      error.value = t('dsp.bk.changed', { no: String(d?.public_no ?? '') })
      emit('changed')
    } else if (e instanceof ApiError && apiChangeError(e.code, d, props.currency)) {
      // the change of one of them cannot go into the balance (any more: the switch, or another desk filled what was
      // left of the customer's most): said in words, and the board read again, so that the sheet works out what
      // comes back anew (review d70f746 F14-2)
      // for the desk, whose sheet has no other way to pick: that one's change is given in cash (review bea0966 F14-9:
      // it read what the checkout tells the customer)
      const why = e.code === 'GIVEN_NEEDED' ? apiChangeError(e.code, d, props.currency) : t('dsp.fin.change_cash')
      error.value = d?.public_no ? t('dsp.err_no', { no: String(d.public_no), s: why }) : why
      emit('changed')
    } else error.value = d?.public_no ? t('dsp.err_no', { no: String(d.public_no), s: (e as Error).message }) : (e as Error).message
  } finally { busy.value = false }
}
</script>

<template>
  <div class="d-mask" @click.self="lost || shut()">
    <div class="d-dlg fin" data-testid="dp-back-sheet">
      <h3>{{ t('dsp.fin.title', { name, n: done ? sent : rows.length }) }}</h3>
      <div v-if="error" class="banner bad" data-testid="dp-back-error">{{ error }}</div>

      <template v-if="!done">
        <div class="fin-owed" data-testid="dp-back-held">
          <span>{{ t('dsp.fin.owed') }}</span><b class="d-money" data-testid="dp-back-owed">{{ money(owed, currency) }}</b>
        </div>
        <p class="muted small">{{ t('dsp.fin.hint') }}</p>
        <p v-if="anyStore" class="muted small" data-testid="dp-back-store-hint">{{ t('zl.d.owed') }}</p>
        <div class="fin-t" :inert="lost">
          <div class="fin-h" :class="{ s5: anyStore }"><span>{{ t('dsp.fin.h_no') }}</span><span>{{ t('dsp.fin.h_door') }}</span><span v-if="anyStore">{{ t('zl.d.h_store') }}</span><span>{{ t('dsp.fin.h_change') }}</span><span>{{ t('dsp.fin.h_back') }}</span></div>
          <div v-for="r in rows" :key="r.o.id" class="fin-r" :class="{ off: r.outcome === 'failed' }" :data-back="r.o.public_no">
            <div class="fin-l" :class="{ s5: anyStore }">
              <span class="fin-no"><b>{{ bagText(r.o) }}</b> {{ r.o.public_no }}</span>
              <span v-if="r.outcome === 'failed'" class="d-chg" data-testid="dp-back-failed">{{ t('dsp.fin.failed') }}</span>
              <span v-else-if="doorDue(r.o) === 0" class="d-paid">{{ t('dsp.paid') }}</span>
              <span v-else-if="r.pay === 'online'" class="d-money">{{ t('dsp.bk.online') }}</span>
              <span v-else class="d-money" data-testid="dp-back-door">{{ money(takenOf(r), r.o.currency) }}</span>
              <span v-if="anyStore" class="d-money" :class="{ keep: storeOf(r) > 0 }" data-testid="dp-back-store">{{ storeOf(r) ? money(storeOf(r), r.o.currency) : '—' }}</span>
              <span class="d-money" data-testid="dp-back-change">{{ changeOf(r.o) ? money(changeOf(r.o), r.o.currency) : '—' }}</span>
              <b class="d-money" data-testid="dp-back-back">{{ money(backOf(r), r.o.currency) }}</b>
            </div>
            <div class="fin-a">
              <span v-if="shortOf(r)" class="d-chg y" data-testid="dp-back-short">{{ t('dsp.bk.short', { s: money(shortOf(r), r.o.currency) }) }}</span>
              <span class="sp"></span>
              <button v-if="r.outcome === 'delivered' && doorDue(r.o) > 0" type="button" class="lnk" data-act="edit" @click="r.edit = !r.edit">{{ t('dsp.fin.edit') }}</button>
              <button type="button" class="lnk" data-act="failed" @click="toggleFailed(r)">{{ r.outcome === 'failed' ? t('dsp.bk.delivered') : t('dsp.fin.failed') }}</button>
            </div>
            <template v-if="r.edit && r.outcome === 'delivered' && doorDue(r.o) > 0">
              <div class="seg">
                <button type="button" :class="{ on: r.pay === 'cash' }" data-act="cash" @click="r.pay = 'cash'">{{ t('dsp.bk.cash') }}</button>
                <button type="button" :class="{ on: r.pay === 'online' }" data-act="online" @click="online(r)">{{ t('dsp.bk.online') }}</button>
              </div>
              <label v-if="r.pay === 'cash'" class="bk-got">{{ stores(r.o) ? t('zl.d.given') : t('dsp.bk.got') }}
                <input v-model="r.got" class="input" inputmode="decimal" :class="{ bad: badGot(r) }" data-testid="dp-back-got"></label>
              <div v-else class="seg wrap">
                <button v-for="c in channels ?? []" :key="c.id" type="button" :class="{ on: r.channel === c.id }" data-act="channel" @click="r.channel = c.id">{{ channelName(c) }}</button>
                <span v-if="channels && !channels.length" class="muted small">{{ t('ck.no_channels') }}</span>
              </div>
            </template>
            <template v-if="r.outcome === 'failed'">
              <div v-if="!r.why" class="muted small" data-testid="dp-back-why">{{ t('sb.r.why') }}</div>
              <div class="seg wrap">
                <button v-for="w in REASONS" :key="w" type="button" :class="{ on: r.why === w }" :data-reason="w" @click="r.why = w">{{ t('sb.code.' + w) }}</button>
              </div>
              <input v-model="r.note" class="input" maxlength="150" :placeholder="t('dsp.fail_note')">
            </template>
          </div>
          <div v-if="now.before > 0" class="fin-r before" data-testid="dp-back-before">
            <div class="fin-l" :class="{ s5: anyStore }"><span class="fin-no">{{ t('dsp.fin.before') }}</span><span></span><span v-if="anyStore"></span><span></span><b class="d-money">{{ money(now.before, currency) }}</b></div>
          </div>
        </div>
        <p v-if="still > 0" class="muted small" data-testid="dp-back-still">{{ t('rf.b.still', { s: money(still, currency) }) }}</p>
        <label v-if="keeps" class="bk-got">{{ t('dsp.bk.returned') }}
          <input v-model="counted" class="input" :disabled="lost" inputmode="decimal" :class="{ bad: badCounted }" data-testid="dp-back-counted"
            @input="typed = true" @keydown.enter="go"></label>
        <p v-else class="muted small" data-testid="dp-back-no-perm">{{ t('dsp.fin.no_perm', { s: money(owed, currency) }) }}</p>
        <div class="row"><span class="sp"></span><button type="button" class="btn" :disabled="busy" data-testid="dp-back-close" @click="shut">{{ t('dsp.cancel') }}</button>
          <button type="button" class="btn primary" :disabled="busy || !lost && (!ready || (keeps && badCounted))" data-testid="dp-back-go" @click="go">
            {{ keeps ? t('dsp.fin.go') : t('dsp.fin.go_orders', { n: rows.length }) }}</button></div>
      </template>

      <template v-else>
        <div v-if="skipped.length" class="d-alert warn" data-testid="dp-back-skipped">{{ t('dsp.bk.skipped', { nos: skipped.join('、'), n: sent - skipped.length }) }}</div>
        <div v-if="diff" class="d-alert warn" data-testid="dp-back-diff">
          {{ t('dsp.fin.diff', { got: money(diff.returned, currency), owed: money(diff.owed, currency), s: money(Math.abs(diff.diff), currency) }) }}
          <router-link to="/merchant/cash">{{ t('dsp.bk.to_cash') }} ›</router-link></div>
        <div class="row"><span class="sp"></span>
          <button type="button" class="btn primary" data-testid="dp-back-close" @click="emit('done', '')">{{ t('dsp.close') }}</button></div>
      </template>
    </div>
  </div>
</template>

<style scoped>
.d-mask { position: fixed; inset: 0; background: rgba(30, 20, 14, .45); z-index: 50; display: grid; place-items: center; padding: 16px; }
.d-dlg { background: var(--card); border-radius: 14px; padding: 16px; width: min(560px, 100%); display: grid; gap: 8px; max-height: calc(100vh - 32px); overflow: auto; }
.d-dlg h3 { margin: 0; font-size: 17px; }
.row { display: flex; gap: 8px; margin-top: 4px; }
.sp { flex: 1; }
.fin-owed { display: flex; align-items: baseline; justify-content: space-between; gap: 8px; background: #f6eedf; border-radius: 10px; padding: 10px 12px; }
.fin-owed b { font-size: 22px; color: var(--brand); }
.fin-t { border: 1px solid var(--line); border-radius: 11px; overflow: hidden; }
.fin-h, .fin-l { display: grid; grid-template-columns: minmax(0, 1.6fr) 1fr 1fr 1fr; gap: 6px; align-items: center; }
.fin-h.s5, .fin-l.s5 { grid-template-columns: minmax(0, 1.5fr) 1fr 1fr 1fr 1fr; }
.d-money.keep { color: #1d7a46; }
.fin-h { font-size: 12px; color: var(--muted); padding: 6px 10px; background: #faf6ef; }
.fin-h span:not(:first-child), .fin-l > :not(:first-child) { text-align: right; }
.fin-r { border-top: 1px solid var(--line); padding: 7px 10px; display: grid; gap: 5px; font-size: 13.5px; }
.fin-r.off .d-money { color: var(--muted); }
.fin-r.before { background: #faf6ef; }
.fin-no { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fin-a { display: flex; align-items: center; gap: 10px; }
.lnk { font: inherit; font-size: 12.5px; color: var(--brand); background: none; border: 0; padding: 0; cursor: pointer; }
.seg { display: flex; gap: 6px; }
.seg.wrap { flex-wrap: wrap; }
.seg button { font: inherit; font-size: 13px; padding: 4px 10px; border-radius: 8px; border: 1px solid var(--line); background: var(--card); color: inherit; cursor: pointer; }
.seg button.on { border-color: var(--brand); background: #fbeae6; color: var(--brand); font-weight: 700; }
.bk-got { display: flex; align-items: center; gap: 8px; font-size: 13.5px; }
.bk-got .input { width: 130px; }
.input.bad { border-color: var(--bad); }
.d-money { font-variant-numeric: tabular-nums; font-weight: 700; white-space: nowrap; }
.d-paid { font-size: 11.5px; font-weight: 700; color: #1d7a46; background: #e3f4ea; border-radius: 9px; padding: 0 7px; white-space: nowrap; justify-self: end; }
.d-chg { font-size: 11.5px; font-weight: 700; color: #b23a2b; background: #fdecea; border-radius: 6px; padding: 1px 6px; justify-self: end; white-space: nowrap; }
.d-chg.y { color: #8a5a00; background: #fff4d6; }
.d-alert.warn { background: #fff4d6; color: #7a5200; border-radius: 8px; padding: 6px 9px; font-size: 12.5px; }
</style>

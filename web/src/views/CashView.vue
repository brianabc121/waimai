<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ApiError, get, post } from '../api'
import { money, t, toMajor, toMinor } from '../i18n'
import { currentRole, session } from '../session'
import type { Cash, ChangeFix, OverpaidOrder, RiderFloat } from '../types'
import { refused, stableKey } from '../retry'
import '../riderFloat'
import { seqText } from '../seq'
import '../officeStrings'
import '../checkout'
import '../dispatch'
import '../change'
import { methodText } from '../overpaid'
import '../payAsk'
import OverpaidSheet from './OverpaidSheet.vue'
import ChangeFixSheet from './ChangeFixSheet.vue'

const bid = session.branchId!
const cur = currentRole()?.currency ?? 'PHP'
const rows = ref<Cash[]>([])
// orders paid in advance that still owe their customer money (docs/PRICING_CHECK.md P6), and those that owe an
// outside courier what it handed over too much (PS12)
const over = ref<OverpaidOrder[]>([])
const courierOver = ref<OverpaidOrder[]>([])
const input = reactive<Record<number, string>>({})
const error = ref('')

// failed: the list could not be read, which is not "nothing to check": said
// so, with a retry (review 5b80f72 F03-13)
const failed = ref(false)
async function load() {
  let r: { collections: Cash[]; overpaid?: OverpaidOrder[]; floats?: RiderFloat[] }
  try { r = await get(`/merchant/branches/${bid}/cash-collections`); failed.value = false } catch { failed.value = true; return }
  rows.value = r.collections
  over.value = (r.overpaid ?? []).filter(x => x.to !== 'courier')
  courierOver.value = (r.overpaid ?? []).filter(x => x.to === 'courier')
  floats.value = r.floats ?? []
  for (const f of openFloats.value) if (firstOut(f) && floatBack[f.rider_id] === undefined)
    floatBack[f.rider_id] = String(toMajor(outOf(f.rider_id).reduce((n, x) => n + x.amount, 0)))
  for (const r of rows.value) if (input[r.id] === undefined) input[r.id] = String(toMajor(owed(r)))
}
// What the rider is to hand in for one order: the cash taken for it and, of the customer's change, what went into
// their balance at the store instead of back to them (docs/CHANGE_TO_BALANCE_DESIGN.md §4.6, LQ16). The server
// compares what came back with this; the page shows and asks by the same amount.
const owed = (r: Cash) => r.amount_collected + (r.change_in ?? 0)

// What the rider wrote down at the door is corrected here while the cash is not counted yet (§4.10, W61): where
// change was given or the customer chose to have it stored, and wherever the customer said "不是我同意的" (§4.9).
// Once counted, the record is closed: the customer is paid back from their balance on the balance page instead.
const changed = (r: Cash) => (r.change_in ?? 0) > 0 || (r.change_cash ?? 0) > 0 || (!!r.change_chosen && r.change_chosen !== 'cash') || (r.change_fixes ?? 0) > 0
const disputed = (r: Cash) => !!r.change_disputed_at && !r.change_dispute_done_at
const canFix = (r: Cash) => r.reconcile_status === 'pending' && r.amount_collected >= r.amount_due && (changed(r) || disputed(r))
const fixing = ref<Cash | null>(null), fixNote = ref('')
async function fixed(f: ChangeFix) {
  const no = fixing.value?.public_no ?? ''
  fixing.value = null
  fixNote.value = no + ' · ' + t('zl.f.done', { g: money(f.given, cur), b: money(f.back, cur), s: money(f.store, cur) }) +
    (f.lost > 0 ? ' · ' + t('zl.f.done_lost', { s: money(f.lost, cur) }) : '')
  // the box follows what is to hand in now
  delete input[f.cash.id]
  await load()
}
// the customer questioned it and the store found it right (or settled it another way): said what was found
async function disputeDone(r: Cash) {
  error.value = ''; fixNote.value = ''
  const note = (prompt(t('zl.f.done_q')) ?? '').trim()
  if (!note) return
  try { await post(`/merchant/cash-collections/${r.id}/change-dispute/done`, { note }) } catch (e) { error.value = (e as Error).message }
  await load()
}
onMounted(load)

// The change the store gives riders, one order at a time (docs/RIDER_FINISH_DESIGN.md §4.5, LQ8, LQ9, PS8): given on
// the dispatch desk with the order, it comes back with the takings; what came back here is written down a rider at
// a time, of the orders they no longer carry; less leaves the gap in the rider's name, settled here later (Q16).
const floats = ref<RiderFloat[]>([])
const openFloats = computed(() => floats.value.filter(f => f.status === 'out' || (f.status === 'short' && !f.settle)))
// what is to come back now: out, of an order the rider no longer carries
const outOf = (rider: number) => floats.value.filter(f => f.status === 'out' && !f.carried && f.rider_id === rider)
// the first of a rider carries the box for all of theirs
const firstOut = (f: RiderFloat) => f.status === 'out' && !f.carried && outOf(f.rider_id)[0]?.id === f.id
const floatBack = reactive<Record<number, string>>({})
const floatNote = ref('')
const backKey = stableKey()
async function returnFloat(f: RiderFloat) {
  error.value = ''; floatNote.value = ''
  const typed = String(floatBack[f.rider_id] ?? '').trim()
  if (typed === '' || !isFinite(Number(typed)) || Number(typed) < 0) { error.value = t('cs.back_need'); return }
  const back = toMinor(typed)
  const all = outOf(f.rider_id).reduce((n, x) => n + x.amount, 0)
  if (back < all && !confirm(t('rf.c.short_ask', { s: money(all - back, cur), name: f.rider_name }))) return
  // expect: the change this page showed was to come back. The server shares what came back over what is to come
  // back at that moment; a delivery finished since this page was read made that more, and the amount typed as shown
  // left the new order's change short in the rider's name without the question above (review 21f1e0c F03-7). Another
  // amount now: nothing is written, the list is read again and the box shows the new amount.
  const body = { rider: f.rider_id, returned: back, expect: all }
  let changed = ''
  try {
    await post(`/merchant/branches/${bid}/riders/${f.rider_id}/float/return`, { returned: back, expect: all }, { 'Idempotency-Key': backKey.for(body) })
    backKey.done()
    delete floatBack[f.rider_id]
    floatNote.value = t('rf.c.back_done', { name: f.rider_name, s: money(back, cur) })
  } catch (e) {
    if (refused(e)) backKey.done()
    if (e instanceof ApiError && e.code === 'FLOAT_CHANGED') { changed = f.rider_name; delete floatBack[f.rider_id] }
    else error.value = e instanceof ApiError && e.code === 'FLOAT_OVER' ? t('rf.c.over') : (e as Error).message
  }
  await load()
  if (changed) error.value = t('rf.c.changed', { name: changed, s: money(outOf(f.rider_id).reduce((n, x) => n + x.amount, 0), cur) })
}
async function settleFloat(f: RiderFloat, action: 'paid' | 'waived') {
  error.value = ''; floatNote.value = ''
  let note = ''
  if (action === 'waived') {
    note = (prompt(t('rf.c.waive_q')) ?? '').trim()
    if (!note) return
  }
  try { await post(`/merchant/rider-floats/${f.id}/settle`, { action, note }) } catch (e) { error.value = (e as Error).message }
  await load()
}

// a status in the rail, and numbers for the tiles (just the rows added up)
const STATES = ['pending', 'reconciled', 'discrepancy'] as const
const st = ref('')
const shown = computed(() => rows.value.filter(r => !st.value || r.reconcile_status === st.value))
const pending = computed(() => rows.value.filter(r => r.reconcile_status === 'pending'))
const sum = (xs: Cash[], f: (r: Cash) => number) => xs.reduce((n, r) => n + f(r), 0)

const giving = ref<OverpaidOrder | null>(null), gaveNote = ref('')
async function gave(_: unknown, amount: number) {
  const courier = giving.value?.to === 'courier'
  const note = t(courier ? 'op.c.done' : 'op.done', { s: money(amount, cur) }) + (giving.value ? ' · ' + giving.value.public_no : '')
  gaveNote.value = courier ? '' : note
  courierNote.value = courier ? note : ''
  giving.value = null
  await load()
}
const courierNote = ref('')

// What came back is typed, and checked once: a record cannot be checked
// again. An empty box is not "nothing came back", and an amount other than
// what the rider collected is asked about first (review 5b80f72 F03-13: the
// box cleared to retype 380 and the button pressed recorded 0 handed in).
async function reconcile(r: Cash) {
  error.value = ''
  const typed = String(input[r.id] ?? '').trim()
  if (typed === '' || !isFinite(Number(typed)) || Number(typed) < 0) { error.value = t('cs.back_need'); return }
  const back = toMinor(typed)
  if (back !== owed(r) && !confirm(t('cs.back_ask', { got: money(owed(r), cur), back: money(back, cur),
    diff: money(Math.abs(owed(r) - back), cur) }))) return
  try { await post(`/merchant/cash-collections/${r.id}/reconcile`, { amount_returned: back }) }
  catch (e) { error.value = (e as Error).message }
  await load()
}

// An order the rider collected too little for stays unpaid until the store
// says what happened to the rest: it came in afterwards, or it is let go.
const settling = ref<{ row: Cash; action: 'collected' | 'waived' } | null>(null), settleNote = ref(''), busy = ref(false)
function ask(r: Cash, action: 'collected' | 'waived') { settling.value = { row: r, action }; settleNote.value = ''; error.value = '' }
async function settle() {
  const s = settling.value
  if (!s || busy.value) return
  if (s.action === 'waived' && !settleNote.value.trim()) { error.value = t('cs.short_why'); return }
  busy.value = true; error.value = ''
  try {
    await post(`/merchant/cash-collections/${s.row.id}/settle-short`, { action: s.action, note: settleNote.value.trim() })
    settling.value = null
  } catch (e) { error.value = (e as Error).message }
  finally { busy.value = false }
  await load()
}
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page">
    <div class="ox-head">
      <div><h1>{{ t('cash') }}</h1><p class="ox-sub">{{ t('ox.cs.sub') }}</p></div>
      <div class="ox-acts"><router-link class="btn" to="/merchant/reconcile">{{ t('rc.nav') }}</router-link></div>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>

    <div class="ox-stats">
      <div class="ox-stat"><span class="l">{{ t('c.pending') }}</span><b class="v" :class="{ red: pending.length > 0 }">{{ pending.length }}</b>
        <span class="s">{{ t('ox.cs.pending_due', { m: money(sum(pending, owed), cur) }) }}</span></div>
      <div class="ox-stat"><span class="l">{{ t('due') }}</span><b class="v">{{ money(sum(rows, r => r.amount_due), cur) }}</b><span class="s">{{ t('ox.cs.listed', { n: rows.length }) }}</span></div>
      <div class="ox-stat"><span class="l">{{ t('collected') }}</span><b class="v">{{ money(sum(rows, r => r.amount_collected), cur) }}</b></div>
      <div class="ox-stat"><span class="l">{{ t('returned') }}</span><b class="v">{{ money(sum(rows, r => r.amount_returned ?? 0), cur) }}</b></div>
    </div>

    <section v-if="over.length || gaveNote" class="ox-panel op-panel" data-testid="overpaid-list">
      <div class="op-h"><b>{{ t('op.cash_title') }}</b><span v-if="over.length" class="tag bad">{{ over.length }}</span>
        <span class="small muted grow">{{ t('op.cash_tip') }}</span></div>
      <div v-if="gaveNote" class="banner ok small">{{ gaveNote }}</div>
      <div v-if="over.length" class="ox-scroll">
        <table class="data">
          <thead><tr><th>{{ t('order_no') }}</th><th>{{ t('op.col.method') }}</th><th class="num">{{ t('op.col.paid') }}</th><th class="num">{{ t('op.col.total') }}</th>
            <th class="num">{{ t('op.col.owed') }}</th><th class="right"></th></tr></thead>
          <tbody>
            <tr v-for="x in over" :key="x.order_id" data-testid="overpaid-cash-row">
              <td><b class="ox-code">{{ x.public_no }}</b>
                <div class="muted small">{{ new Date(x.paid_at).toLocaleString() }}</div>
                <span v-if="x.cancelled" class="tag bad">{{ t('op.tag.cancelled') }}</span></td>
              <td>{{ methodText(x.pay_type, x.method) }}
                <div v-if="x.payer" class="small" data-testid="overpaid-cash-friend">{{ t('df.r.back', { n: x.payer }) }}</div></td>
              <td class="num"><span class="ox-money">{{ money(x.received, cur) }}</span></td>
              <td class="num"><span class="ox-money">{{ money(x.total, cur) }}</span>
                <div v-if="x.back" class="small muted">{{ t('op.rc.out') }} {{ money(x.back, cur) }}</div></td>
              <td class="num"><b class="ox-money" style="color:var(--bad)">{{ money(x.owed, cur) }}</b></td>
              <td class="right">
                <button v-if="x.open" class="btn small primary" data-testid="overpaid-cash-btn" @click="gaveNote = ''; giving = x">{{ x.payer ? t('df.r.gave', { n: x.payer }) : t('op.btn') }}</button>
                <span v-else class="tag">{{ t('op.tag.wait') }}</span></td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <section v-if="courierOver.length || courierNote" class="ox-panel op-panel" data-testid="courier-over-list">
      <div class="op-h"><b>{{ t('op.c.cash_title') }}</b><span v-if="courierOver.length" class="tag bad">{{ courierOver.length }}</span>
        <span class="small muted grow">{{ t('op.c.cash_tip') }}</span></div>
      <div v-if="courierNote" class="banner ok small">{{ courierNote }}</div>
      <div v-if="courierOver.length" class="ox-scroll">
        <table class="data">
          <thead><tr><th>{{ t('order_no') }}</th><th>{{ t('op.c.col.courier') }}</th><th class="num">{{ t('op.c.col.paid') }}</th><th class="num">{{ t('op.c.col.total') }}</th>
            <th class="num">{{ t('op.col.owed') }}</th><th class="right"></th></tr></thead>
          <tbody>
            <tr v-for="x in courierOver" :key="x.order_id" data-testid="courier-over-cash-row">
              <td><b class="ox-code">{{ x.public_no }}</b>
                <div class="muted small">{{ new Date(x.paid_at).toLocaleString() }}</div></td>
              <td>{{ x.courier || t('op.c.courier') }}</td>
              <td class="num"><span class="ox-money">{{ money(x.received, cur) }}</span></td>
              <td class="num"><span class="ox-money">{{ money(x.total, cur) }}</span>
                <div v-if="x.back" class="small muted">{{ t('op.c.rc.out') }} {{ money(x.back, cur) }}</div></td>
              <td class="num"><b class="ox-money" style="color:var(--bad)">{{ money(x.owed, cur) }}</b></td>
              <td class="right">
                <button v-if="x.open" class="btn small primary" data-testid="courier-over-cash-btn" @click="courierNote = ''; giving = x">{{ t('op.c.btn') }}</button>
                <span v-else class="tag">{{ t('op.c.tag.wait') }}</span></td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <section v-if="openFloats.length || floatNote" class="ox-panel op-panel" data-testid="float-list">
      <div class="op-h"><b>{{ t('rf.c.title') }}</b><span class="small muted grow">{{ t('rf.c.tip2') }}</span></div>
      <div v-if="floatNote" class="banner ok small" data-testid="float-note">{{ floatNote }}</div>
      <div v-if="openFloats.length" class="ox-scroll">
        <table class="data">
          <thead><tr><th>{{ t('rider') }}</th><th>{{ t('order_no') }}</th><th class="num">{{ t('rf.b.float') }}</th><th>{{ t('rf.c.back') }}</th><th class="right"></th></tr></thead>
          <tbody>
            <tr v-for="f in openFloats" :key="f.id" :data-float="f.status" :data-order="f.public_no" data-testid="float-row">
              <td><b>{{ f.rider_name }}</b><div class="muted small">{{ t('rf.c.given', { time: new Date(f.given_at).toLocaleString(), by: f.given_by }) }}</div></td>
              <td><b class="ox-code">{{ seqText(f) || f.public_no }}</b><div v-if="seqText(f)" class="muted small">{{ f.public_no }}</div></td>
              <td class="num"><span class="ox-money">{{ money(f.amount, cur) }}</span></td>
              <td v-if="f.status === 'out' && f.carried"><span class="tag" data-testid="float-on-way">{{ t('rf.c.on_way') }}</span></td>
              <td v-else-if="f.status === 'out'" style="width:170px">
                <input v-if="firstOut(f)" v-model="floatBack[f.rider_id]" type="number" min="0" step="0.01" data-testid="float-back" /></td>
              <td v-else><span class="small" style="color:var(--bad)" data-testid="float-gap">{{ t('rf.c.gap', { s: money(f.gap, cur) }) }}</span>
                <div class="muted small">{{ t('rf.c.gap_of', { a: money(f.amount, cur), b: money(f.returned, cur) }) }}</div></td>
              <td class="right">
                <button v-if="firstOut(f)" class="btn small primary" data-testid="float-return" @click="returnFloat(f)">{{ t('rf.c.return') }}</button>
                <template v-else-if="f.status === 'short'">
                  <button class="btn small" data-testid="float-paid" @click="settleFloat(f, 'paid')">{{ t('rf.c.paid') }}</button>
                  <button class="btn small" data-testid="float-waive" @click="settleFloat(f, 'waived')">{{ t('rf.c.waive') }}</button>
                </template>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <div class="ox-body">
      <aside class="ox-rail">
        <div class="ox-rail-h">{{ t('ox.pr.state') }}</div>
        <div class="ox-rail-list">
          <button class="ox-cat" :class="{ on: st === '' }" @click="st = ''"><span class="nm">{{ t('ox.cs.all') }}</span><span class="n">{{ rows.length }}</span></button>
          <button v-for="k in STATES" :key="k" class="ox-cat" :class="{ on: st === k }" @click="st = k"><span class="nm">{{ t('c.' + k) }}</span><span class="n">{{ rows.filter(r => r.reconcile_status === k).length }}</span></button>
        </div>
        <p class="ox-rail-tip">{{ t('ox.cs.tip') }}</p>
      </aside>
      <section class="ox-panel">
        <!-- rows already on the page and the read after a step failed: they are old, said so (review R11 F03-15) -->
        <div v-if="fixNote" class="banner ok small" data-testid="cash-fix-note">{{ fixNote }}</div>
        <div v-if="failed && rows.length > 0" class="banner bad row between" data-testid="cash-stale">{{ t('cs.load_failed') }}
          <button type="button" class="btn small" @click="load">{{ t('retry') }}</button></div>
        <div v-if="failed && rows.length === 0" class="ox-empty" data-testid="cash-failed">{{ t('cs.load_failed') }}
          <button type="button" class="btn small" @click="load">{{ t('retry') }}</button></div>
        <div v-else-if="rows.length === 0" class="ox-empty">{{ t('no_cash') }}</div>
        <div v-else class="ox-scroll">
          <table class="data">
            <thead><tr><th>{{ t('order_no') }}</th><th>{{ t('rider') }}</th><th class="num">{{ t('due') }}</th><th class="num">{{ t('collected') }}</th><th>{{ t('returned') }}</th><th class="right">{{ t('ox.pr.state') }}</th></tr></thead>
            <tbody>
              <tr v-for="r in shown" :key="r.id">
                <td><b class="ox-code">{{ r.public_no }}</b><div class="muted small">{{ new Date(r.created_at).toLocaleString() }}</div></td>
                <td>{{ r.rider_name }}</td>
                <td class="num"><span class="ox-money">{{ money(r.amount_due, cur) }}</span></td>
                <td class="num"><span class="ox-money">{{ money(r.amount_collected, cur) }}</span>
                  <div v-if="r.amount_collected !== r.amount_due" class="small" style="color:var(--bad)">{{ t('diff') }} {{ money(r.amount_collected - r.amount_due, cur) }}</div>
                  <div v-if="r.short" class="cs-short" data-testid="cash-short">
                    <span class="small">{{ t('cs.short', { m: money(r.short, cur) }) }}</span>
                    <button class="btn small" data-testid="cash-short-collected" @click="ask(r, 'collected')">{{ t('cs.short_collected') }}</button>
                    <button class="btn small" data-testid="cash-short-waived" @click="ask(r, 'waived')">{{ t('cs.short_waived') }}</button>
                  </div>
                  <div v-else-if="r.late_cash" class="small muted">{{ t('cs.late_done', { m: money(r.late_cash, cur) }) }}</div>
                  <div v-else-if="r.waived" class="small muted">{{ t('cs.waived_done', { m: money(r.waived, cur) }) }}</div>
                  <div v-if="r.change_in" class="small cs-kept" data-testid="cash-change" :data-owed="owed(r)">
                    {{ t('zl.d.done', { g: money(r.amount_given ?? 0, cur), b: money(r.change_cash ?? 0, cur), s: money(r.change_in, cur) }) }}
                    · {{ t('dsp.fin.owed') }} <b class="ox-money">{{ money(owed(r), cur) }}</b></div>
                  <div v-if="r.change_agreed || r.change_fixes || r.change_lost" class="cs-marks">
                    <span v-if="r.change_agreed" class="tag" data-testid="cash-change-agreed">{{ t('zl.r.agreed') }}</span>
                    <span v-if="r.change_fixes" class="tag" data-testid="cash-change-fixed">{{ t('zl.f.fixed_n', { n: r.change_fixes }) }}</span>
                    <span v-if="r.change_lost" class="tag bad" data-testid="cash-change-lost">{{ t('zl.f.lost_tag', { s: money(r.change_lost, cur) }) }}</span>
                  </div>
                  <div v-if="disputed(r)" class="cs-short" data-testid="cash-dispute">
                    <span class="small">{{ t('zl.f.dispute_open') }}</span>
                    <button class="btn small" data-testid="cash-dispute-done" @click="disputeDone(r)">{{ t('zl.f.done_btn') }}</button>
                  </div>
                  <div v-else-if="r.change_dispute_done_at" class="small muted" data-testid="cash-dispute-closed">{{ t('zl.f.dispute_done') }}
                    <template v-if="r.change_dispute_note && !r.change_dispute_note.startsWith('fix:')"> · {{ r.change_dispute_note }}</template></div>
                  <button v-if="canFix(r)" type="button" class="btn link small" data-testid="cash-fix" @click="fixNote = ''; error = ''; fixing = r">{{ t('zl.f.btn') }}</button></td>
                <td style="width:170px">
                  <input v-if="r.reconcile_status === 'pending'" type="number" min="0" step="0.01" v-model="input[r.id]" data-testid="cash-back" />
                  <span v-else class="ox-money">{{ money(r.amount_returned ?? 0, cur) }}</span>
                </td>
                <td class="right">
                  <button v-if="r.reconcile_status === 'pending'" class="btn small primary" data-testid="cash-reconcile" @click="reconcile(r)">{{ t('reconcile') }}</button>
                  <span v-else class="tag ox-pill" :class="r.reconcile_status === 'reconciled' ? 'ok' : 'bad'">{{ t('c.' + r.reconcile_status) }}</span>
                </td>
              </tr>
              <tr v-if="!shown.length"><td colspan="6" class="ox-empty">{{ t('no_cash') }}</td></tr>
            </tbody>
          </table>
        </div>
      </section>
    </div>
  </div>
  <OverpaidSheet v-if="giving" :payer="giving.payer" :key="giving.order_id + ':' + (giving.to ?? '')" :order-id="giving.order_id" :public-no="giving.public_no" :owed="giving.owed"
    :currency="cur" :pay-type="giving.pay_type" :method="giving.method" :to="giving.to" :branch-id="bid" @done="gave" @close="giving = null" />
  <ChangeFixSheet v-if="fixing" :row="fixing" :currency="cur" @done="fixed" @close="fixing = null" />
  <div v-if="settling" class="sheet-mask" @click.self="settling = null">
    <form class="sheet center" data-testid="cash-short-sheet" @submit.prevent="settle">
      <div class="sheet-head"><h2>{{ t(settling.action === 'collected' ? 'cs.short_collected' : 'cs.short_waived') }}</h2></div>
      <div class="sheet-body stack">
        <p class="small" style="margin:0">{{ t(settling.action === 'collected' ? 'cs.short_collected_tip' : 'cs.short_waived_tip', { no: settling.row.public_no, m: money(settling.row.short ?? 0, cur) }) }}</p>
        <label class="field"><span>{{ t(settling.action === 'waived' ? 'cs.short_why' : 'cs.short_note') }}</span><input v-model="settleNote" maxlength="200" data-testid="cash-short-note" /></label>
        <div v-if="error" class="banner bad">{{ error }}</div>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn" @click="settling = null">{{ t('cancel') }}</button>
        <button class="btn primary" :disabled="busy" data-testid="cash-short-ok">{{ t('cs.ok') }}</button>
      </div>
    </form>
  </div>
  </div>
</template>

<style scoped>
.op-panel { margin-bottom: 14px; padding: 12px 14px; display: flex; flex-direction: column; gap: 8px; }
.op-h { display: flex; flex-wrap: wrap; align-items: baseline; gap: 6px 10px; }
.op-h .grow { flex: 1 1 240px; min-width: 0; }
.cs-kept { margin-top: 4px; color: var(--brand-dark); }
.cs-marks { display: flex; flex-wrap: wrap; gap: 4px; justify-content: flex-end; margin-top: 4px; }
.cs-short { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; justify-content: flex-end; margin-top: 4px; color: var(--bad); }
</style>

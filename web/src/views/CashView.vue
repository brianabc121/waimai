<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ApiError, get, post } from '../api'
import { money, t, toMajor, toMinor } from '../i18n'
import { currentRole, session } from '../session'
import type { Cash, FloatRider, FloatSettings, OverpaidOrder, RiderFloat } from '../types'
import { stableKey } from '../retry'
import '../riderFloat'
import '../officeStrings'
import '../checkout'
import '../dispatch'
import { methodText } from '../overpaid'
import OverpaidSheet from './OverpaidSheet.vue'
import DispatchFloat from './DispatchFloat.vue'

const bid = session.branchId!
const cur = currentRole()?.currency ?? 'PHP'
const rows = ref<Cash[]>([])
// orders paid in advance that still owe their customer money (docs/PRICING_CHECK.md P6)
const over = ref<OverpaidOrder[]>([])
const input = reactive<Record<number, string>>({})
const error = ref('')

// failed: the list could not be read, which is not "nothing to check": said
// so, with a retry (review 5b80f72 F03-13)
const failed = ref(false)
async function load() {
  let r: { collections: Cash[]; overpaid?: OverpaidOrder[]; floats?: RiderFloat[]; riders?: FloatRider[]; float?: FloatSettings }
  try { r = await get(`/merchant/branches/${bid}/cash-collections`); failed.value = false } catch { failed.value = true; return }
  rows.value = r.collections
  over.value = r.overpaid ?? []
  floats.value = r.floats ?? []
  fRiders.value = r.riders ?? []
  fSettings.value = r.float ?? null
  if (!fRiders.value.some(x => x.id === giveTo.value)) giveTo.value = (fRiders.value.find(x => x.no_float) ?? fRiders.value.find(x => x.on_duty))?.id ?? 0
  for (const f of openFloats.value) if (f.status === 'out' && floatBack[f.rider_id] === undefined && outOf(f.rider_id).length === 1)
    floatBack[f.rider_id] = String(toMajor(f.amount))
  for (const r of rows.value) if (input[r.id] === undefined) input[r.id] = String(toMajor(r.amount_collected))
}
onMounted(load)

// The riders' change float (docs/CASH_CHANGE_DESIGN.md §5.4, LQ8, LQ9): the drawer's cash lent for change. What came
// back is written down a rider at a time; less leaves the gap in the rider's name, settled here later (Q16).
const floats = ref<RiderFloat[]>([])
const openFloats = computed(() => floats.value.filter(f => f.status === 'out' || (f.status === 'short' && !f.settle)))
const outOf = (rider: number) => floats.value.filter(f => f.status === 'out' && f.rider_id === rider)
// the first float out of a rider carries the box for all of theirs
const firstOut = (f: RiderFloat) => f.status === 'out' && outOf(f.rider_id)[0]?.id === f.id
const floatBack = reactive<Record<number, string>>({})
const floatNote = ref('')
// giving one: here, beside taking it back (the dispatch desk's queue no longer has it, docs/DISPATCH_DESIGN.md §24);
// shown when the store gives floats or one is out
const fRiders = ref<FloatRider[]>([])
const fSettings = ref<FloatSettings | null>(null)
const giveTo = ref(0)
const floatGiving = ref(false)
const gives = computed(() => !!fSettings.value && fRiders.value.length > 0 && (fSettings.value.default > 0 || openFloats.value.length > 0))
const giveRider = computed(() => floatGiving.value ? fRiders.value.find(x => x.id === giveTo.value) : undefined)
const riderLabel = (x: FloatRider) => [x.display_name, x.float ? `${t('rf.b.float')} ${money(x.float, cur)}` : x.no_float ? t('rf.no_float') : '',
  x.on_duty ? '' : t('dsp.r.off')].filter(Boolean).join(' · ')
function given(msg: string) { floatGiving.value = false; floatNote.value = msg; void load() }
const backKey = stableKey()
async function returnFloat(f: RiderFloat) {
  error.value = ''; floatNote.value = ''
  const typed = String(floatBack[f.rider_id] ?? '').trim()
  if (typed === '' || !isFinite(Number(typed)) || Number(typed) < 0) { error.value = t('cs.back_need'); return }
  const back = toMinor(typed)
  const mine = outOf(f.rider_id)
  if (mine.length === 1 && back < f.amount && !confirm(t('rf.c.short_ask', { s: money(f.amount - back, cur), name: f.rider_name }))) return
  const body = { rider: f.rider_id, returned: back }
  try {
    await post(`/merchant/branches/${bid}/riders/${f.rider_id}/float/return`, { returned: back }, { 'Idempotency-Key': backKey.for(body) })
    backKey.done()
    delete floatBack[f.rider_id]
    floatNote.value = t('rf.c.back_done', { name: f.rider_name, s: money(back, cur) })
  } catch (e) {
    if (e instanceof ApiError) backKey.done()
    error.value = e instanceof ApiError && e.code === 'FLOAT_OVER' ? t('rf.c.over') : (e as Error).message
  }
  await load()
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
  gaveNote.value = t('op.done', { s: money(amount, cur) }) + (giving.value ? ' · ' + giving.value.public_no : '')
  giving.value = null
  await load()
}

// What came back is typed, and checked once: a record cannot be checked
// again. An empty box is not "nothing came back", and an amount other than
// what the rider collected is asked about first (review 5b80f72 F03-13: the
// box cleared to retype 380 and the button pressed recorded 0 handed in).
async function reconcile(r: Cash) {
  error.value = ''
  const typed = String(input[r.id] ?? '').trim()
  if (typed === '' || !isFinite(Number(typed)) || Number(typed) < 0) { error.value = t('cs.back_need'); return }
  const back = toMinor(typed)
  if (back !== r.amount_collected && !confirm(t('cs.back_ask', { got: money(r.amount_collected, cur), back: money(back, cur),
    diff: money(Math.abs(r.amount_collected - back), cur) }))) return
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
        <span class="s">{{ t('ox.cs.pending_due', { m: money(sum(pending, r => r.amount_collected), cur) }) }}</span></div>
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
              <td>{{ methodText(x.pay_type, x.method) }}</td>
              <td class="num"><span class="ox-money">{{ money(x.received, cur) }}</span></td>
              <td class="num"><span class="ox-money">{{ money(x.total, cur) }}</span>
                <div v-if="x.back" class="small muted">{{ t('op.rc.out') }} {{ money(x.back, cur) }}</div></td>
              <td class="num"><b class="ox-money" style="color:var(--bad)">{{ money(x.owed, cur) }}</b></td>
              <td class="right">
                <button v-if="x.open" class="btn small primary" data-testid="overpaid-cash-btn" @click="gaveNote = ''; giving = x">{{ t('op.btn') }}</button>
                <span v-else class="tag">{{ t('op.tag.wait') }}</span></td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <section v-if="openFloats.length || floatNote || gives" class="ox-panel op-panel" data-testid="float-list">
      <div class="op-h"><b>{{ t('rf.c.title') }}</b><span class="small muted grow">{{ t('rf.c.tip') }}</span>
        <span v-if="gives" class="fl-give">
          <select v-model.number="giveTo" class="input" :aria-label="t('rider')" data-testid="float-give-rider">
            <option v-for="x in fRiders" :key="x.id" :value="x.id">{{ riderLabel(x) }}</option>
          </select>
          <button type="button" class="btn small primary" :disabled="!giveTo" data-testid="float-give" @click="floatNote = ''; floatGiving = true">{{ t('rf.give') }}</button>
        </span></div>
      <div v-if="floatNote" class="banner ok small" data-testid="float-note">{{ floatNote }}</div>
      <div v-if="openFloats.length" class="ox-scroll">
        <table class="data">
          <thead><tr><th>{{ t('rider') }}</th><th class="num">{{ t('rf.b.float') }}</th><th>{{ t('rf.c.back') }}</th><th class="right"></th></tr></thead>
          <tbody>
            <tr v-for="f in openFloats" :key="f.id" :data-float="f.status" data-testid="float-row">
              <td><b>{{ f.rider_name }}</b><div class="muted small">{{ t('rf.c.given', { time: new Date(f.given_at).toLocaleString(), by: f.given_by }) }}</div></td>
              <td class="num"><span class="ox-money">{{ money(f.amount, cur) }}</span></td>
              <td v-if="f.status === 'out'" style="width:170px">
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
                  <div v-else-if="r.waived" class="small muted">{{ t('cs.waived_done', { m: money(r.waived, cur) }) }}</div></td>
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
  <DispatchFloat v-if="giveRider && fSettings" :branch-id="bid" :currency="cur" :settings="fSettings" :rider="giveRider"
    @close="floatGiving = false" @done="given" />
  <OverpaidSheet v-if="giving" :order-id="giving.order_id" :public-no="giving.public_no" :owed="giving.owed" :currency="cur" :pay-type="giving.pay_type"
    :method="giving.method" :branch-id="bid" @done="gave" @close="giving = null" />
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
.fl-give { display: inline-flex; gap: 6px; align-items: center; flex-wrap: wrap; }
.fl-give select { width: auto; max-width: 240px; padding-block: 4px; }
.op-panel { margin-bottom: 14px; padding: 12px 14px; display: flex; flex-direction: column; gap: 8px; }
.op-h { display: flex; flex-wrap: wrap; align-items: baseline; gap: 6px 10px; }
.op-h .grow { flex: 1 1 240px; min-width: 0; }
.cs-short { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; justify-content: flex-end; margin-top: 4px; color: var(--bad); }
</style>

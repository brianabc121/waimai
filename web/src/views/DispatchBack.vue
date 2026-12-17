<script setup lang="ts">
// A rider back at the store (docs/DISPATCH_DESIGN.md §8, Q11, §19; PRICING_CHECK.md PS2, PS3): the desk
// confirms for them the orders they carried, delivered with what was taken at the door or brought back, and
// someone who keeps the cash takes in all they hold with one tap, when what was counted is exactly that: the cash
// taken at the door and, at the end of the shift or after every trip as the store says, the change float with it
// (docs/CASH_CHANGE_DESIGN.md §5.4, LQ9). Nothing here works out money: what is due at the door is each order's own
// due, and what the rider holds, with or without the float, comes from the server.
import { computed, reactive, ref, watch } from 'vue'
import { ApiError, get, post } from '../api'
import { money, t, toMajor, toMinor } from '../i18n'
import { stableKey } from '../retry'
import { can } from '../session'
import { channelName } from '../checkout'
import type { HandInResult, Order, PayChannel, PayOptions, RiderBackResult } from '../types'
import '../dispatch'

const props = defineProps<{ branchId: number; riderId: number; name: string; orders: Order[]; held: number; taken: number; float: number
  floatReturn: 'shift' | 'trip'; currency: string }>()
const emit = defineEmits<{ close: []; changed: []; done: [msg: string] }>()

const REASONS = ['unreachable', 'not_found', 'refused', 'other'] as const
type Reason = (typeof REASONS)[number]
// what the desk shows is due at the door: nothing once paid; in cash taken to the smallest unit of the
// country (docs/CASH_CHANGE_DESIGN.md §5.2, LQ4), paid online at the door as it is
const doorDue = (o: Order, online = false): number => (o.due ?? 0) <= 0 || o.payment_status === 'paid' ? 0
  : online ? o.due ?? 0 : o.cash_due ?? o.due ?? 0
const rowDue = (r: Row) => doorDue(r.o, r.pay === 'online')
interface Row { o: Order; outcome: 'delivered' | 'failed'; pay: 'cash' | 'online'; got: string; channel: number; why: Reason; note: string }
const rowOf = (o: Order): Row => ({ o, outcome: 'delivered', pay: 'cash', got: String(toMajor(doorDue(o))), channel: 0, why: 'unreachable', note: '' })
const rows = reactive<Row[]>(props.orders.map(rowOf))
// the board was read again: an order the rider finished on the phone leaves, one whose amount changed is
// collected in full again
watch(() => props.orders, os => {
  for (let i = rows.length - 1; i >= 0; i--) {
    const o = os.find(x => x.id === rows[i].o.id)
    if (!o) { rows.splice(i, 1); continue }
    if (doorDue(o) !== doorDue(rows[i].o)) rows[i].got = String(toMajor(doorDue(o)))
    rows[i].o = o
  }
})
const step = ref<'orders' | 'cash'>(rows.length ? 'orders' : 'cash')
// the rider finished every one on the phone meanwhile: nothing left to confirm, on to the cash (review 4985cb9 F2-3)
watch(() => rows.length, n => { if (!n && step.value === 'orders' && !busy.value) step.value = 'cash' })
// how many the desk confirmed: the rows leave once the board is read again
const confirmed = ref(0)
// passed over: their amounts do not check, no cash taken (MONEY_CHECK, review 4985cb9 B2-1)
const skipped = ref<string[]>([])
// what the rider holds, as the server says: the cash taken at the door, the float, the two together
const cash = reactive({ taken: props.taken, float: props.float, held: props.held })
// the float comes back with it after every trip, or when the desk says the shift is over
const withFloat = ref(props.floatReturn === 'trip')
const owed = computed(() => withFloat.value && cash.float > 0 ? cash.held : cash.taken)
const handedIn = ref(false)
// the board read again (the rider tapped one more on the phone): what they hold now
watch(() => [props.held, props.taken, props.float], () => {
  if (!handedIn.value) Object.assign(cash, { taken: props.taken, float: props.float, held: props.held })
})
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

const reasonOf = (r: Row) => [r.why === 'other' ? '' : t('dsp.fail_r.' + r.why), r.note.trim()].filter(Boolean).join(' · ')
const gotOf = (r: Row) => toMinor(r.got)
const badGot = (r: Row) => r.got.trim() === '' || !isFinite(Number(r.got)) || Number(r.got) < 0
// the rider keeps what they took, at most what was due (P13): more was change given back
const shortOf = (r: Row) => r.outcome === 'delivered' && r.pay === 'cash' && doorDue(r.o) > 0 && !badGot(r) ? Math.max(0, doorDue(r.o) - gotOf(r)) : 0
const ready = computed(() => rows.length > 0 && rows.every(r => r.outcome === 'failed' ? !!reasonOf(r)
  : doorDue(r.o) === 0 || (r.pay === 'online' ? !!r.channel : !badGot(r))))

const backKey = stableKey()
async function confirmOrders() {
  if (!ready.value || busy.value) return
  const body = {
    orders: rows.map(r => {
      const due = rowDue(r)
      if (r.outcome === 'failed') return { order_id: r.o.id, outcome: 'failed', reason: reasonOf(r) }
      if (due > 0 && r.pay === 'online') return { order_id: r.o.id, outcome: 'delivered', due, collected: 0, pay: { type: 'online', channel_id: r.channel } }
      return { order_id: r.o.id, outcome: 'delivered', due, collected: due > 0 ? Math.min(gotOf(r), due) : 0 }
    }),
  }
  busy.value = true; error.value = ''
  try {
    const res = await post<RiderBackResult>(`/merchant/branches/${props.branchId}/riders/${props.riderId}/back`, body,
      { 'Idempotency-Key': backKey.for(body) })
    backKey.done()
    Object.assign(cash, { taken: res.owed, float: res.float, held: res.held })
    skipped.value = (res.skipped ?? []).map(x => x.public_no)
    confirmed.value = body.orders.length - skipped.value.length
    step.value = 'cash'
    emit('changed')
  } catch (e) {
    if (e instanceof ApiError) backKey.done()
    const d = e instanceof ApiError ? e.details as Record<string, unknown> | undefined : undefined
    if (e instanceof ApiError && e.code === 'AMOUNT_CHANGED') {
      error.value = t('dsp.bk.changed', { no: String(d?.public_no ?? '') })
      emit('changed')
    } else error.value = d?.public_no ? t('dsp.err_no', { no: String(d.public_no), s: (e as Error).message }) : (e as Error).message
  } finally { busy.value = false }
}

// the hand-in: only who keeps the cash (the cash page's permission)
const keeps = computed(() => can('cash'))
const counted = ref('')
const diff = ref<number | null>(null)
const handKey = stableKey()
async function handIn() {
  if (busy.value) return
  const s = counted.value.trim()
  if (s === '' || !isFinite(Number(s)) || Number(s) < 0) { error.value = t('dsp.bk.need_amount'); return }
  const body = { returned: toMinor(s), with_float: withFloat.value && cash.float > 0 }
  busy.value = true; error.value = ''; diff.value = null
  try {
    const h = await post<HandInResult>(`/merchant/branches/${props.branchId}/riders/${props.riderId}/hand-in`, body,
      { 'Idempotency-Key': handKey.for(body) })
    handKey.done()
    handedIn.value = true
    emit('done', h.float ? t('rf.b.handed', { name: props.name, s: money(h.returned, props.currency), f: money(h.float, props.currency), n: h.count })
      : t('dsp.bk.handed', { name: props.name, s: money(h.returned, props.currency), n: h.count }))
  } catch (e) {
    if (e instanceof ApiError) handKey.done()
    const d = e instanceof ApiError ? e.details as Record<string, number> | undefined : undefined
    if (e instanceof ApiError && e.code === 'HAND_IN_DIFF' && d) {
      // what the server counted: the takings, and with the float the whole of it
      cash.taken = d.taken
      if (d.float) Object.assign(cash, { float: d.float, held: d.owed })
      diff.value = d.diff
    } else if (e instanceof ApiError && e.code === 'NOTHING_HELD') {
      Object.assign(cash, { taken: 0, held: cash.float })
      error.value = t('dsp.bk.nothing', { name: props.name })
    } else error.value = (e as Error).message
    emit('changed')
  } finally { busy.value = false }
}
function finish() {
  if (step.value === 'cash' && confirmed.value) emit('done', t('dsp.bk.done', { name: props.name, n: confirmed.value }))
  else emit('close')
}
</script>

<template>
  <div class="d-mask" @click.self="finish">
    <div class="d-dlg bk" data-testid="dp-back-sheet">
      <h3>{{ t('dsp.bk.title', { name }) }}</h3>
      <div v-if="error" class="banner bad" data-testid="dp-back-error">{{ error }}</div>

      <template v-if="step === 'orders'">
        <p class="muted small">{{ t('dsp.bk.hint') }}</p>
        <div v-for="r in rows" :key="r.o.id" class="bk-row" :data-back="r.o.public_no">
          <div class="bk-h">
            <b>{{ r.o.public_no }}</b>
            <span class="sp"></span>
            <span v-if="doorDue(r.o) === 0" class="d-paid">{{ t('dsp.paid') }}</span>
            <span v-else class="muted small">{{ t('dsp.h.due') }} <b class="d-money">{{ money(rowDue(r), r.o.currency) }}</b></span>
          </div>
          <div class="seg">
            <button type="button" :class="{ on: r.outcome === 'delivered' }" data-act="delivered" @click="r.outcome = 'delivered'">{{ t('dsp.bk.delivered') }}</button>
            <button type="button" :class="{ on: r.outcome === 'failed' }" data-act="failed" @click="r.outcome = 'failed'">{{ t('dsp.bk.failed') }}</button>
          </div>
          <template v-if="r.outcome === 'delivered' && doorDue(r.o) > 0">
            <div class="seg">
              <button type="button" :class="{ on: r.pay === 'cash' }" data-act="cash" @click="r.pay = 'cash'">{{ t('dsp.bk.cash') }}</button>
              <button type="button" :class="{ on: r.pay === 'online' }" data-act="online" @click="online(r)">{{ t('dsp.bk.online') }}</button>
            </div>
            <label v-if="r.pay === 'cash'" class="bk-got">{{ t('dsp.bk.got') }}
              <input v-model="r.got" class="input" inputmode="decimal" :class="{ bad: badGot(r) }" data-testid="dp-back-got">
              <span v-if="shortOf(r)" class="d-chg y" data-testid="dp-back-short">{{ t('dsp.bk.short', { s: money(shortOf(r), r.o.currency) }) }}</span>
            </label>
            <div v-else class="seg wrap">
              <button v-for="c in channels ?? []" :key="c.id" type="button" :class="{ on: r.channel === c.id }" data-act="channel" @click="r.channel = c.id">{{ channelName(c) }}</button>
              <span v-if="channels && !channels.length" class="muted small">{{ t('ck.no_channels') }}</span>
            </div>
          </template>
          <template v-if="r.outcome === 'failed'">
            <div class="seg wrap">
              <button v-for="w in REASONS" :key="w" type="button" :class="{ on: r.why === w }" :data-reason="w" @click="r.why = w">{{ t('dsp.fail_r.' + w) }}</button>
            </div>
            <input v-model="r.note" class="input" maxlength="150" :placeholder="t('dsp.fail_note')">
          </template>
        </div>
        <div class="row"><span class="sp"></span><button type="button" class="btn" @click="emit('close')">{{ t('dsp.cancel') }}</button>
          <button type="button" class="btn primary" :disabled="!ready || busy" data-testid="dp-back-go" @click="confirmOrders">{{ t('dsp.bk.go', { n: rows.length }) }}</button></div>
      </template>

      <template v-else>
        <div v-if="skipped.length" class="d-alert warn" data-testid="dp-back-skipped">{{ t('dsp.bk.skipped', { nos: skipped.join('、'), n: confirmed }) }}</div>
        <div class="bk-held" data-testid="dp-back-held">
          <span>{{ t('dsp.bk.held', { name }) }}</span><b class="d-money">{{ money(owed, currency) }}</b>
        </div>
        <template v-if="cash.float > 0">
          <div class="bk-line"><span>{{ t('rf.b.taken') }}</span><span class="d-money" data-testid="dp-back-taken">{{ money(cash.taken, currency) }}</span></div>
          <div class="bk-line" :class="{ off: !withFloat }"><span>{{ t('rf.b.float') }}</span><span class="d-money" data-testid="dp-back-float">{{ money(cash.float, currency) }}</span></div>
          <label class="bk-with"><input v-model="withFloat" type="checkbox" data-testid="dp-back-with-float" @change="diff = null">
            {{ floatReturn === 'trip' ? t('rf.b.with') : t('rf.b.with_shift') }}</label>
        </template>
        <template v-if="!handedIn && (owed > 0 || diff !== null)">
          <template v-if="keeps">
            <label class="bk-got">{{ t('dsp.bk.returned') }}
              <input v-model="counted" class="input" inputmode="decimal" data-testid="dp-back-counted" @keydown.enter="handIn"></label>
            <div v-if="diff !== null" class="d-alert warn" data-testid="dp-back-diff">{{ t('dsp.bk.diff', { s: money(Math.abs(diff), currency) }) }}
              <router-link to="/merchant/cash">{{ t('dsp.bk.to_cash') }} ›</router-link></div>
          </template>
          <p v-else class="muted small" data-testid="dp-back-no-perm">{{ t('dsp.bk.no_cash_perm') }}</p>
        </template>
        <div class="row"><span class="sp"></span>
          <button type="button" class="btn" data-testid="dp-back-close" @click="finish">{{ t('dsp.close') }}</button>
          <button v-if="keeps && !handedIn && (owed > 0 || diff !== null)" type="button" class="btn primary" :disabled="busy || !counted.trim()" data-testid="dp-back-hand-in" @click="handIn">{{ t('dsp.bk.hand_in') }}</button></div>
      </template>
    </div>
  </div>
</template>

<style scoped>
.d-mask { position: fixed; inset: 0; background: rgba(30, 20, 14, .45); z-index: 50; display: grid; place-items: center; padding: 16px; }
.d-dlg { background: var(--card); border-radius: 14px; padding: 16px; width: min(460px, 100%); display: grid; gap: 8px; max-height: calc(100vh - 32px); overflow: auto; }
.d-dlg h3 { margin: 0; font-size: 17px; }
.row { display: flex; gap: 8px; margin-top: 4px; }
.sp { flex: 1; }
.bk-row { border: 1px solid var(--line); border-radius: 11px; padding: 8px 10px; display: grid; gap: 6px; }
.bk-h { display: flex; align-items: center; gap: 8px; }
.seg { display: flex; gap: 6px; }
.seg.wrap { flex-wrap: wrap; }
.seg button { font: inherit; font-size: 13px; padding: 4px 10px; border-radius: 8px; border: 1px solid var(--line); background: var(--card); color: inherit; cursor: pointer; }
.seg button.on { border-color: var(--brand); background: #fbeae6; color: var(--brand); font-weight: 700; }
.bk-got { display: flex; align-items: center; gap: 8px; font-size: 13.5px; }
.bk-got .input { width: 130px; }
.bk-got .input.bad { border-color: var(--bad); }
.bk-held { display: flex; align-items: baseline; justify-content: space-between; gap: 8px; background: #f6eedf; border-radius: 10px; padding: 10px 12px; }
.bk-held b { font-size: 20px; }
.bk-line { display: flex; justify-content: space-between; font-size: 13px; padding: 0 12px; }
.bk-line.off { color: var(--muted); text-decoration: line-through; }
.bk-with { display: flex; gap: 6px; align-items: center; font-size: 13.5px; font-weight: 700; }
.d-money { font-variant-numeric: tabular-nums; font-weight: 800; white-space: nowrap; }
.d-paid { font-size: 11.5px; font-weight: 700; color: #1d7a46; background: #e3f4ea; border-radius: 9px; padding: 0 7px; white-space: nowrap; }
.d-chg.y { font-size: 11.5px; font-weight: 700; color: #8a5a00; background: #fff4d6; border-radius: 6px; padding: 1px 6px; }
.d-alert.warn { background: #fff4d6; color: #7a5200; border-radius: 8px; padding: 6px 9px; font-size: 12.5px; }
</style>

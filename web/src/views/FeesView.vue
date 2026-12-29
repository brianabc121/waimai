<script setup lang="ts">
// The store's 平台服务费 page (docs/PLATFORM_FEE_DESIGN.md §4.6): what its
// merchant owes the platform, this month's fees by where the orders were
// placed, the rates that count now, paying it (§4.7), and under three tabs
// the lines of the book, its months, and the payments. Every amount is the
// server's (FW10). The head office's page (hq: its merchant, §13.4) is the
// same book read at /hq/:mid/fees: the lines of every store in reach, with
// the store and a pick of one, and paying is the boss's.
import { computed, onMounted, ref, watch } from 'vue'
import { get } from '../api'
import { latest } from '../retry'
import { type FeeLine, type FeeLineList, type FeeRateNow, type FeeSummary, feeEventText, feeSourceName, ofOrder, rateText, signedMoney } from '../fees'
import { bookShown } from '../feeBar'
import { feeTime } from '../feeLock'
import { locale, money, t } from '../i18n'
import { currentHQ, hqCan, hqOfStore, isOwner, openHQ, session } from '../session'
import '../officeStrings'
import FeePay from './FeePay.vue'
import FeePayments from './FeePayments.vue'
import FeeStatements from './FeeStatements.vue'
import { clock, dayOf } from './staff/time'

const props = defineProps<{ hq?: number }>()
const base = props.hq ? `/hq/${props.hq}/fees` : `/merchant/branches/${session.branchId!}/fees`
// paying: the owner at a store, the boss at the head office (the platform, looking in, never)
const mayPay = computed(() => !session.user?.is_platform_admin && (props.hq ? currentHQ()?.role === 'boss' : isOwner()))
// a store of a chain: the book is the whole merchant's, the head office's page has every store's lines
const office = computed(() => !props.hq && (sum.value?.stores ?? 0) > 1 ? hqOfStore() : null)
// the head office picks one store's fees
const stores = ref<{ id: number; name: string }[]>([])
const store = ref(0)
const sum = ref<FeeSummary | null>(null)
const lines = ref<FeeLine[]>([])
const more = ref(false), busy = ref(false)
const kind = ref<'' | 'fee_charge' | 'fee_return' | 'fee_pay'>('')
const error = ref(''), notice = ref('')
const tab = ref<'lines' | 'statements' | 'payments'>('lines')
const paying = ref(false)
// the payments tab reads its list again after one was sent in while it is open
const payments = ref<InstanceType<typeof FeePayments> | null>(null)
const signed = (v: number, cur: string) => signedMoney(v, cur, money)
const tz = computed(() => sum.value?.timezone || 'UTC')
// one book a currency: the limit, paying and the months are of the one shown
const picked = ref('')
const book = computed(() => sum.value ? bookShown(sum.value.books, sum.value.currency, picked.value) : null)
const until = (iso?: string) => feeTime(iso, tz.value)

// The rates, said the way the store reads them: one line a kind of order,
// only the kinds whose rates are not those of goods orders, and only the
// places an order is charged at all.
interface RateRow { kind: string; rates: FeeRateNow[] }
const rateRows = computed<RateRow[]>(() => {
  const by = new Map<string, FeeRateNow[]>()
  for (const r of sum.value?.rates ?? []) {
    if (!by.has(r.kind)) by.set(r.kind, [])
    if (r.rate_bp > 0 || r.next_bp != null) by.get(r.kind)!.push(r)
  }
  // the cap to come too: the kinds that differ in nothing else were said to
  // be alike (review bea0966 F18+F19-3)
  const sig = (rs: FeeRateNow[]) => rs.map(r => [r.source, r.rate_bp, r.cap, r.next_bp ?? '', r.next_cap ?? '', r.next_from ?? '', r.ends_at ?? ''].join(':')).join('|')
  const goods = by.get('goods') ?? []
  const out: RateRow[] = []
  for (const [k, rs] of by) if (k === 'goods' || sig(rs) !== sig(goods)) out.push({ kind: k, rates: rs })
  return out
})
const sameForAll = computed(() => rateRows.value.length === 1)

// how far along the limit the bar is drawn: a width, never an amount shown
const along = computed(() => book.value?.limit ? Math.max(0, Math.min(100, Math.round(book.value.due / book.value.limit * 100))) : 0)
const showEvents = ref(false)

// which lines: the currency once there are several, the kind and, at the head office, the store
const several = computed(() => (sum.value?.books.length ?? 0) > 1)
const pick = () => (several.value && book.value ? `&currency=${book.value.currency}` : '') + (kind.value ? `&kind=${kind.value}` : '') + (store.value ? `&branch_id=${store.value}` : '')
const lang = () => `format=xlsx&lang=${locale.value}`
const linesFile = computed(() => `/api/v1${base}/lines?${lang()}${pick()}`)
const statementsFile = computed(() => `/api/v1${base}/statements?currency=${book.value?.currency ?? ''}&${lang()}`)
const paymentsFile = computed(() => `/api/v1${base}/payments?${lang()}`)

const reads = latest()
// not while the list is read again: "more" then threw the new list away and
// put its rows under the old one (review d70f746 F18-14)
const loading = ref(false)
// what the lines on the page are of. When the ones of another currency, kind
// or store could not be read, those of the last stayed, and "more" put the
// new ones under them (review bea0966 F18+F19-5).
let linesOf = ''
async function load() {
  const fresh = reads.next()
  error.value = ''; loading.value = true
  try {
    const s = await get<FeeSummary>(base)
    if (!fresh()) return
    // the summary first: it says which book the lines are of
    sum.value = s
    const l = await get<FeeLineList>(`${base}/lines?limit=100${pick()}`)
    if (!fresh()) return
    lines.value = l.lines; more.value = l.more; linesOf = pick()
  } catch (e) {
    if (!fresh()) return
    error.value = (e as Error).message
    if (linesOf !== pick()) { lines.value = []; more.value = false }
  } finally { if (fresh()) loading.value = false }
}
async function loadMore() {
  if (busy.value || loading.value || !lines.value.length) return
  busy.value = true
  const fresh = reads.next()
  try {
    const last = lines.value[lines.value.length - 1].id
    const l = await get<FeeLineList>(`${base}/lines?before=${last}${pick()}`)
    if (!fresh()) return
    lines.value = [...lines.value, ...l.lines]; more.value = l.more
  } catch (e) { if (fresh()) error.value = (e as Error).message } finally { busy.value = false }
}
onMounted(async () => {
  load()
  if (!props.hq) return
  try { stores.value = (await get<{ stores: { id: number; name: string }[] }>(`/hq/${props.hq}/stores`)).stores } catch { /* the lines of every store all the same */ }
})
watch([kind, store, picked], load)

// a payment went in (or one was withdrawn): nothing is booked yet, but the
// card says what waits, and the payments tab lists it
function sent() {
  paying.value = false
  notice.value = t('fw.p.sent')
  tab.value = 'payments'
  payments.value?.load()
  load()
}
// put away after a try whose answer was lost: the payments show whether it went in
function payClosed(unsure: boolean) {
  paying.value = false
  if (!unsure) return
  tab.value = 'payments'
  payments.value?.load()
  load()
}
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page fees" data-testid="fees-page" :data-hq="hq || null">
    <div class="ox-head">
      <div><h1>{{ t('fw.nav') }}</h1><p class="ox-sub">{{ t('fw.hint') }}<template v-if="hq"> {{ t('fw.hq.hint') }}</template></p></div>
      <div class="ox-acts">
        <router-link v-if="!hq" class="btn" to="/merchant/support" data-testid="fees-ask">{{ t('fw.ask') }}</router-link>
        <button v-if="sum && book" class="btn primary" :disabled="!mayPay" :title="mayPay ? '' : t(hq ? 'fw.pay_boss' : 'fw.pay_owner')" data-testid="fees-pay" @click="paying = true; notice = ''">{{ t('fw.pay') }}</button>
      </div>
    </div>
    <div v-if="sum && sum.stores > 1 && !hq" class="banner" data-testid="fees-chain">{{ t('fw.hq.note', { n: sum.stores }) }}
      <a v-if="office && hqCan('hq.finance')" href="#" data-testid="fees-office" @click.prevent="openHQ(office.merchant_id)">{{ t('fw.hq.open') }}</a></div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="fees-notice">{{ notice }}</div>

    <template v-if="sum && book">
      <!-- one book a currency: which of them the page shows and pays -->
      <div v-if="several" class="books" data-testid="fees-books">
        <button v-for="b in sum.books" :key="b.currency" type="button" class="bk" :class="{ on: b.currency === book.currency }" :aria-pressed="b.currency === book.currency"
          data-testid="fees-book" :data-currency="b.currency" :data-locked="b.locked || null" @click="picked = b.currency">
          <b>{{ b.currency }}</b> {{ b.due < 0 ? t('fw.prepaid') : t('fw.due') }} {{ money(Math.abs(b.due), b.currency) }}
          <span v-if="b.locked && sum.locked" class="chip bad">{{ t('fw.lm.locked') }}</span></button>
        <small class="s">{{ t('fw.cur.hint') }}</small>
      </div>
      <div class="ox-stats" data-testid="fees-cards">
        <div class="ox-stat" data-testid="fees-due">
          <span class="l">{{ book.due < 0 ? t('fw.prepaid') : t('fw.due') }}</span>
          <b class="v" :class="{ owe: book.due > 0, ok: book.due < 0 }">{{ money(Math.abs(book.due), book.currency) }}</b>
          <small class="s">{{ sum.stores > 1 ? t('fw.chain', { n: sum.stores }) : t('fw.due_sub') }}</small>
          <small v-if="book.last_paid && book.last_paid_at" class="s" data-testid="fees-last-paid">{{ t('fw.last_paid', { v: money(book.last_paid, book.currency), d: dayOf(book.last_paid_at, tz) }) }}</small>
        </div>
        <div class="ox-stat" data-testid="fees-month">
          <span class="l">{{ t('fw.month') }}</span>
          <b class="v">{{ money(book.month_fee, book.currency) }}</b>
          <small v-for="m in book.month" :key="m.source" class="s" :data-source="m.source">{{ t('fw.month_src', { s: feeSourceName(m.source), n: m.orders, v: money(m.fee, book.currency) }) }}</small>
        </div>
        <div class="ox-stat rates" data-testid="fees-rates">
          <span class="l">{{ t('fw.rates') }}</span>
          <div v-if="!rateRows.some(r => r.rates.length)" class="s">{{ t('fw.rate_none') }}</div>
          <div v-for="row in rateRows" :key="row.kind" class="rate-row" :data-kind="row.kind">
            <span v-if="!sameForAll" class="rk">{{ t('fw.kind.' + row.kind) }}</span>
            <span v-for="r in row.rates" :key="r.source" class="rate" :data-source="r.source">
              <b>{{ t('fw.rate_line', { s: feeSourceName(r.source), r: rateText(r.rate_bp) }) }}</b>
              <small v-if="r.cap" class="s">{{ t('fw.rate_cap', { v: money(r.cap, sum.currency) }) }}</small>
              <small v-if="r.scope === 'merchant'" class="s">{{ t('fw.rate_own') }}<template v-if="r.ends_at"> · {{ t('fw.rate_until', { d: dayOf(r.ends_at, tz) }) }}</template></small>
              <small v-if="r.next_bp != null && r.next_from" class="s next" data-testid="fees-rate-next">{{ t('fw.rate_next', { d: dayOf(r.next_from, tz), s: feeSourceName(r.source), r: rateText(r.next_bp) }) }}<template v-if="r.next_cap"> · {{ t('fw.rate_cap', { v: money(r.next_cap, sum.currency) }) }}</template><template v-else-if="r.cap && r.next_bp"> · {{ t('fw.rate_uncap') }}</template></small>
            </span>
          </div>
        </div>
      </div>

      <!-- the limit: where what is owed stands against it, and what happened for it (§4.8) -->
      <div class="ox-panel limit" data-testid="fees-limit" :data-level="book.level" :data-locked="book.locked || null">
        <div class="ox-panel-h">
          <h2>{{ t('fw.lm.title') }}</h2>
          <span v-if="sum.locked" class="chip bad" data-testid="fees-locked">{{ t('fw.lm.locked') }}</span>
          <span v-else-if="sum.stopped && sum.pass_until" class="chip warn" data-testid="fees-pass">{{ t('fw.lm.pass', { time: until(sum.pass_until) }) }}</span>
          <span v-else-if="book.grace_until" class="chip warn" data-testid="fees-grace">{{ t('fw.lm.grace', { time: until(book.grace_until) }) }}</span>
        </div>
        <template v-if="book.limit != null">
          <div class="lm-line"><b data-testid="fees-limit-of">{{ t('fw.lm.of', { due: money(Math.max(book.due, 0), book.currency), limit: money(book.limit, book.currency) }) }}</b>
            <small v-if="book.own" class="s">{{ t('fw.rate_own') }}<template v-if="book.own_until"> · {{ t('fw.rate_until', { d: dayOf(book.own_until, tz) }) }}</template></small></div>
          <div class="lm-track" role="img" :aria-label="t('fw.lm.of', { due: money(Math.max(book.due, 0), book.currency), limit: money(book.limit, book.currency) })">
            <i :class="{ l1: book.level === 1, l2: book.level === 2, full: book.locked }" :style="{ width: along + '%' }"></i>
            <u v-if="book.warn1" :style="{ insetInlineStart: book.warn1 + '%' }"></u><u v-if="book.warn2" :style="{ insetInlineStart: book.warn2 + '%' }"></u>
          </div>
          <p class="s">{{ t('fw.lm.rule', { a: book.warn1 ?? 0, b: book.warn2 ?? 0 }) }}
            <template v-if="book.overdue_days"> {{ t('fw.lm.days', { n: book.overdue_days, v: money(book.small ?? 0, book.currency) }) }}</template>
            <template v-if="book.due > 0 && book.oldest_at"> {{ t('fw.lm.oldest', { d: dayOf(book.oldest_at, tz) }) }}</template></p>
        </template>
        <p v-else class="s" data-testid="fees-limit-none">{{ t('fw.lm.none') }}</p>
        <template v-if="sum.events.length">
          <button type="button" class="btn link small" data-testid="fees-events-open" @click="showEvents = !showEvents">{{ t('fw.ev.title') }} ({{ sum.events.length }}) {{ showEvents ? '▴' : '▾' }}</button>
          <ul v-if="showEvents" class="events" data-testid="fees-events">
            <li v-for="e in sum.events" :key="e.id" :data-kind="e.kind"><span class="muted">{{ dayOf(e.at, tz) }} {{ clock(e.at, tz) }}</span> {{ feeEventText(e, money, until) }}</li>
          </ul>
        </template>
      </div>

      <div v-if="book.waiting" class="banner warn" data-testid="fees-waiting">{{ t('fw.waiting', { n: book.waiting, v: money(book.waiting_amount, book.currency) }) }}</div>

      <div class="ox-tabs" role="tablist">
        <button role="tab" :class="{ on: tab === 'lines' }" data-testid="fees-tab-lines" @click="tab = 'lines'">{{ t('fw.tab.lines') }}</button>
        <button role="tab" :class="{ on: tab === 'statements' }" data-testid="fees-tab-statements" @click="tab = 'statements'">{{ t('fw.tab.statements') }}</button>
        <button role="tab" :class="{ on: tab === 'payments' }" data-testid="fees-tab-payments" @click="tab = 'payments'">{{ t('fw.tab.payments') }}<span v-if="book.waiting" class="n"> {{ book.waiting }}</span></button>
      </div>
      <div v-if="tab === 'statements'" class="ox-panel">
        <div class="file"><a class="btn small" :href="statementsFile" download data-testid="fees-statements-file">{{ t('fw.export') }}</a></div>
        <FeeStatements :key="book.currency" :currency="book.currency" :path="`${base}/statements`" />
      </div>
      <div v-else-if="tab === 'payments'" class="ox-panel">
        <div class="file"><a class="btn small" :href="paymentsFile" download data-testid="fees-payments-file">{{ t('fw.export') }}</a></div>
        <FeePayments ref="payments" :tz="tz" :base="base" :may-pay="!!mayPay" @changed="load" />
      </div>
      <div v-else class="ox-panel">
        <div class="ox-panel-h">
          <h2>{{ t(hq ? 'fw.tab.lines' : 'fw.lines') }}</h2><span class="grow"></span>
          <select v-if="hq && stores.length > 1" v-model.number="store" data-testid="fees-store" class="filter">
            <option :value="0">{{ t('fw.f.stores') }}</option><option v-for="b in stores" :key="b.id" :value="b.id">{{ b.name }}</option>
          </select>
          <select v-model="kind" data-testid="fees-kind" class="filter">
            <option value="">{{ t('fw.f.all') }}</option><option value="fee_charge">{{ t('fw.f.fee_charge') }}</option><option value="fee_return">{{ t('fw.f.fee_return') }}</option>
            <option value="fee_pay">{{ t('fw.f.fee_pay') }}</option>
          </select>
          <a class="btn small" :href="linesFile" download data-testid="fees-lines-file">{{ t('fw.export') }}</a>
        </div>
        <div class="ox-scroll">
          <table class="data fee-lines" data-testid="fees-lines">
            <thead><tr><th>{{ t('fw.c.time') }}</th><th v-if="hq">{{ t('fw.c.store') }}</th><th>{{ t('fw.c.order') }}</th><th>{{ t('fw.c.source') }}</th><th class="r">{{ t('fw.c.base') }}</th>
              <th class="r">{{ t('fw.c.rate') }}</th><th class="r">{{ t('fw.c.fee') }}</th><th class="r">{{ t('fw.c.after') }}</th></tr></thead>
            <tbody>
              <tr v-for="l in lines" :key="l.id" :data-kind="l.kind" data-testid="fees-line">
                <td>{{ dayOf(l.at, tz) }} <span class="muted">{{ clock(l.at, tz) }}</span></td>
                <td v-if="hq" data-testid="fees-line-store">{{ ofOrder(l) ? l.branch_name : '' }}</td>
                <template v-if="ofOrder(l)">
                  <!-- the head office has no page of one store's orders: the number as it is -->
                  <td><span v-if="hq" class="ox-code">{{ l.public_no || l.order_no }}</span>
                    <router-link v-else class="ox-code" :to="`/merchant/orders?order=${l.order_id}`">{{ l.public_no || l.order_no }}</router-link>
                    <div v-if="l.kind !== 'fee_charge'" class="small muted">{{ t('fw.k.' + l.kind) }}<template v-if="l.note"> · {{ l.note }}</template></div></td>
                  <td>{{ feeSourceName(l.source) }}</td>
                  <td class="r">{{ l.kind === 'fee_return' ? t('fw.base_left', { v: money(l.base, l.currency) }) : money(l.base, l.currency) }}</td>
                  <td class="r">{{ rateText(l.rate_bp) }}</td>
                </template>
                <!-- a payment or one of the platform's own changes: no order, no rate, the reason when one was written -->
                <td v-else colspan="4" class="hand"><b>{{ t('fw.k.' + l.kind) }}</b><span v-if="l.note" class="small muted"> · {{ l.note }}</span></td>
                <td class="r" :class="{ neg: l.amount < 0 }"><b>{{ signed(l.amount, l.currency) }}</b></td>
                <td class="r">{{ signed(l.due_after, l.currency) }}</td>
              </tr>
              <tr v-if="!lines.length"><td :colspan="hq ? 8 : 7" class="ox-empty">{{ t('fw.none') }}</td></tr>
            </tbody>
          </table>
        </div>
        <div v-if="more" class="row" style="justify-content:center;margin-top:10px">
          <button class="btn" :disabled="busy || loading" data-testid="fees-more" @click="loadMore">{{ t('fw.more') }}</button>
        </div>
      </div>
    </template>
    <FeePay v-if="paying && sum && book" :summary="sum" :book="book" :base="base" @close="payClosed" @sent="sent" />
  </div>
  </div>
</template>

<style scoped>
.books { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.books .bk { font: inherit; border: 1px solid var(--line); border-radius: 999px; padding: 7px 14px; background: #fff; cursor: pointer; color: inherit; }
.books .bk.on { border-color: #8a1f17; background: #fbf1e6; }
.books .s { color: var(--muted); font-size: 12.5px; }
.ox-stat .v.owe { color: #b8392a; } .ox-stat .v.ok { color: var(--ok, #2f7a2a); }
.ox-stat .s { color: var(--muted); font-size: 12.5px; }
.rates .rate-row { display: flex; flex-wrap: wrap; gap: 4px 14px; align-items: baseline; }
.rates .rk { color: #6f5a4b; font-size: 13px; }
.rates .rate { display: grid; gap: 1px; }
.rates .rate b { font-size: 16px; color: #2f1810; }
.rates .next { color: #a15c07; }
.filter { width: auto; }
.file { display: flex; justify-content: flex-end; margin-bottom: 8px; }
.banner a { margin-inline-start: 8px; }
.r { text-align: end; white-space: nowrap; font-variant-numeric: tabular-nums; }
.fee-lines td, .fee-lines th { white-space: nowrap; }
.fee-lines td.hand { white-space: normal; }
.ox-tabs { margin-top: 14px; }
.neg { color: #2f7a2a; }
.limit { margin-top: 14px; }
.limit .s { color: var(--muted); font-size: 12.5px; margin: 6px 0 0; }
.limit .ox-panel-h { gap: 10px; }
.chip { font-size: 12.5px; padding: 2px 10px; border-radius: 999px; }
.chip.bad { background: #b3261e; color: #fff; } .chip.warn { background: #fbe3c2; color: #6b3a00; }
.lm-line { display: flex; flex-wrap: wrap; gap: 4px 12px; align-items: baseline; }
.lm-track { position: relative; height: 10px; border-radius: 999px; background: #efe6dc; margin-top: 8px; overflow: hidden; }
.lm-track i { display: block; height: 100%; border-radius: 999px; background: #7a9a5b; }
.lm-track i.l1 { background: #d9a520; } .lm-track i.l2 { background: #d9731c; } .lm-track i.full { background: #b3261e; }
.lm-track u { position: absolute; top: 0; bottom: 0; width: 2px; background: rgba(60, 30, 10, .35); }
.events { margin: 8px 0 0; padding: 0; list-style: none; display: grid; gap: 4px; font-size: 13.5px; }
</style>

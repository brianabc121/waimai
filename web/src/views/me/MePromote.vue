<script setup lang="ts">
// 我的推广, /me/promote (docs/LISTING_ADS_DESIGN.md §9.2, 效果图 04 ③): the
// person's 个人推广金 (what may be spent now, and how much of it is clicks
// of this hour not booked yet), top up and ask for it back; then their
// 推一推, the book, every click with why it was or was not charged and an
// appeal, and the rules. Nothing is worked out here: the server's numbers.
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { intlTag, money, t } from '../../i18n'
import { latest } from '../../retry'
import {
  appealClick, askRefund, boostLine, boostTo, moreTgc, myBill, myBoosts, myClicks, myTgc, stopBoost, tbError, withdrawRefund, withdrawTopup,
  type TgBoost, type TgcBill, type TgcClick, type TgcPage, type TgcWallet,
} from '../../tgBoost'
import MeIntro from './MeIntro.vue'
import MePage from './MePage.vue'
import PromoteTopup from './PromoteTopup.vue'

const TABS = ['boosts', 'lines', 'bill', 'clicks', 'rules'] as const
type Tab = typeof TABS[number]
const route = useRoute(), router = useRouter()
const tab = ref<Tab>(TABS.includes(route.query.tab as Tab) ? route.query.tab as Tab : 'boosts')
const page = ref<TgcPage | null>(null), boosts = ref<TgBoost[] | null>(null), clicks = ref<TgcClick[] | null>(null)
const clicksMore = ref(false), boostsMore = ref(false), turning = ref(false)
const bill = ref<TgcBill | null>(null), month = ref('')
const error = ref(''), note = ref(''), busy = ref(false), paying = ref(false)

const cur = computed(() => page.value?.currency || 'PHP')
const wallet = computed<TgcWallet>(() => page.value?.wallets.find(w => w.currency === cur.value)
  ?? { currency: cur.value, available: 0, balance: 0, pending: 0, paid_in: 0, spent: 0, paid_back: 0 })
const waitingTopups = computed(() => (page.value?.topups.topups ?? []).filter(x => x.status === 'submitted'))
const waitingRefund = computed(() => (page.value?.refunds.refunds ?? []).find(x => x.status === 'asked'))
const doneTopups = computed(() => (page.value?.topups.topups ?? []).filter(x => x.status !== 'submitted'))
const doneRefunds = computed(() => (page.value?.refunds.refunds ?? []).filter(x => x.status !== 'asked'))

// one book a currency: the one asked for (推一推's page says which), else
// the server's choice; the others by the switch
const wanted = ref(/^[A-Z]{3}$/.test(String(route.query.currency ?? '')) ? String(route.query.currency) : '')
const books = computed(() => [...new Set([...(page.value?.wallets ?? []).map(w => w.currency), ...(page.value?.currencies ?? []), ...(page.value ? [page.value.currency] : [])])].sort())
const query = () => ({ ...(tab.value === 'boosts' ? {} : { tab: tab.value }), ...(wanted.value ? { currency: wanted.value } : {}) })
function pickBook(c: string) {
  if (busy.value || c === cur.value) return
  wanted.value = c; bill.value = null; month.value = ''
  void router.replace({ query: query() }); void load()
}
// one reading at a time counts: the tab or the book may have changed while an earlier one was on its way
const reads = latest()
let loads = 0
async function load() {
  const fresh = reads.next()
  loads++
  error.value = ''; turning.value = false
  try {
    const p = await myTgc(wanted.value || (page.value?.currency ?? ''))
    if (!fresh()) return
    page.value = p
    if (tab.value === 'boosts') { const r = await myBoosts(); if (fresh()) { boosts.value = r.boosts; boostsMore.value = r.more } }
    if (tab.value === 'clicks') { const r = await myClicks(); if (fresh()) { clicks.value = r.clicks; clicksMore.value = r.more } }
    if (tab.value === 'bill') await loadBill()
  } catch (e) { if (fresh()) error.value = tbError(e) }
}
// one bill at a time counts: a slow one of the other currency covered the one picked since (review 1184f67 F25a-6)
const bills = latest()
async function loadBill() {
  const mine = bills.next(), c = cur.value
  const b = await myBill(c, month.value)
  if (!mine() || c !== cur.value) return
  bill.value = b
  month.value = b.month
}
// 带来的咨询 3 · 每个咨询花了 ₱6.68; of a job, 投递
function asks(b: TgBoost): string {
  if (!b.asks) return t('tb.asks_none')
  return t(b.target_kind === 'job' ? 'tb.asks_job' : 'tb.asks', { n: b.asks, v: b.per_ask == null ? '—' : money(b.per_ask, b.currency) })
}
onMounted(load)
watch(tab, () => { void router.replace({ query: query() }); void load() })

// the next page of a list, one at a time; the list read again meanwhile starts over
async function turn(f: (fresh: () => boolean) => Promise<void>) {
  if (turning.value) return
  const at = loads, fresh = () => at === loads
  turning.value = true
  try { await f(fresh) } catch (e) { if (fresh()) note.value = tbError(e) } finally { if (fresh()) turning.value = false }
}
const moreClicks = () => turn(async fresh => {
  const r = await myClicks(0, clicks.value?.slice(-1)[0]?.id ?? 0)
  if (fresh()) { clicks.value = [...(clicks.value ?? []), ...r.clicks]; clicksMore.value = r.more }
})
const moreBoosts = () => turn(async fresh => {
  const r = await myBoosts(boosts.value?.slice(-1)[0]?.id ?? 0)
  if (fresh()) { boosts.value = [...(boosts.value ?? []), ...r.boosts]; boostsMore.value = r.more }
})
const moreLines = () => turn(async fresh => {
  const p = page.value!, r = await moreTgc(cur.value, { lines: p.lines.slice(-1)[0]?.id })
  if (fresh()) page.value = { ...p, lines: [...p.lines, ...r.lines], lines_more: r.lines_more }
})
const moreAsked = () => turn(async fresh => {
  const p = page.value!, r = await moreTgc(cur.value, { topups: p.topups.topups.slice(-1)[0]?.id, refunds: p.refunds.refunds.slice(-1)[0]?.id })
  if (!fresh()) return
  page.value = { ...p,
    topups: p.topups.more ? { ...p.topups, topups: [...p.topups.topups, ...r.topups.topups], more: r.topups.more } : p.topups,
    refunds: p.refunds.more ? { ...p.refunds, refunds: [...p.refunds.refunds, ...r.refunds.refunds], more: r.refunds.more } : p.refunds }
})
// stopping from the list: what it is on may be gone, and its own page with it (review bea0966 F25b-7)
function stop(b: TgBoost) { if (confirm(t('tb.b.stop_ask'))) void act(() => stopBoost(b.id), t('tb.b.stopped')) }
async function act(f: () => Promise<unknown>, done = '') {
  if (busy.value) return
  busy.value = true; note.value = ''
  try { await f(); if (done) note.value = done; await load() } catch (e) { note.value = tbError(e) } finally { busy.value = false }
}
function refund() {
  const w = wallet.value
  if (w.available <= 0) { note.value = t('tb.rf.none'); return }
  if (!confirm(t('tb.rf.ask', { v: money(w.available, w.currency), p: page.value?.payer_tail || '····' }))) return
  void act(() => askRefund(w.currency, ''), t('tb.rf.sent'))
}
function appeal(c: TgcClick) {
  const why = prompt(t('tb.ck.appeal_ask'))?.trim()
  if (why) void act(() => appealClick(c.id, why))
}
function sent() { paying.value = false; note.value = t('tb.p.sent'); void load() }
function payClosed(unsure: boolean) { paying.value = false; if (unsure) void load() }

const when = (iso: string) => new Date(iso).toLocaleString(intlTag(), { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' })
// a word joiner keeps the sign on the amount's line
const signed = (v: number, c: string) => (v > 0 ? '+' : v < 0 ? '−' : '') + '⁠' + money(Math.abs(v), c)
const chName = (ch: string) => t('tb.ch.' + ch)
// the lines of the month's book, in the order they add up: before + these = after
const BOOK: { key: Exclude<keyof TgcBill['book'], 'before' | 'after' | 'journals'>; sign: 1 | -1 }[] = [
  { key: 'paid', sign: 1 }, { key: 'pay_revoked', sign: -1 }, { key: 'charged', sign: -1 }, { key: 'back', sign: 1 },
  { key: 'refunded', sign: -1 }, { key: 'refund_revoked', sign: 1 },
]
</script>

<template>
  <MePage :title="t('tb.title')">
    <MeIntro :title="t('tb.title')" :sub="t('tb.intro')" icon="M4 15V9l11-4.5v15L4 15zM15 8.5h2.5a3.5 3.5 0 0 1 0 7H15M7 15.5 8.5 20h3L10 16.5" />
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="note" class="banner" role="status" data-testid="tb-note" @click="note = ''">{{ note }}</div>
    <div v-if="!page && !error" class="muted">{{ t('loading') }}</div>
    <template v-else-if="page">
      <div v-if="books.length > 1" class="tabs" role="tablist" data-testid="tb-books">
        <button v-for="c in books" :key="c" type="button" role="tab" :aria-selected="c === cur" :class="{ on: c === cur }" :data-currency="c" @click="pickBook(c)">{{ c }}</button>
      </div>
      <div class="card wal" data-testid="tb-wallet" :data-currency="cur">
        <small>{{ t('tb.avail') }}</small>
        <b class="big" data-testid="tb-available">{{ money(wallet.available, cur) }}</b>
        <small v-if="wallet.pending" class="muted" data-testid="tb-pending">{{ t('tb.pending', { v: money(wallet.pending, cur) }) }}</small>
        <div class="acts">
          <button type="button" class="btn primary" :disabled="busy || !!waitingRefund" data-testid="tb-topup" @click="paying = true">{{ t('tb.topup') }}</button>
          <button type="button" class="btn" :disabled="busy || !!waitingRefund || wallet.available <= 0" data-testid="tb-refund" @click="refund">{{ t('tb.refund') }}</button>
        </div>
        <div v-for="x in waitingTopups" :key="'t' + x.id" class="wait" data-testid="tb-topup-waiting" :data-id="x.id">
          <span>{{ t('tb.tp.line', { v: money(x.amount, x.currency), w: x.method, p: x.payer_tail }) }} · {{ t('tb.tp.st.submitted') }}</span>
          <button type="button" class="btn small link" :disabled="busy" @click="act(() => withdrawTopup(x.id))">{{ t('tb.withdraw') }}</button>
        </div>
        <div v-if="waitingRefund" class="wait" data-testid="tb-refund-waiting">
          <span>{{ t('tb.rf.line', { v: money(waitingRefund.amount, waitingRefund.currency), p: waitingRefund.payer_tail }) }} · {{ t('tb.rf.st.asked') }}</span>
          <button type="button" class="btn small link" :disabled="busy" @click="act(() => withdrawRefund(waitingRefund!.id))">{{ t('tb.withdraw') }}</button>
        </div>
      </div>

      <div class="tabs" role="tablist" data-testid="tb-tabs">
        <button v-for="k in TABS" :key="k" type="button" role="tab" :aria-selected="tab === k" :class="{ on: tab === k }" :data-tab="k" @click="tab = k">{{ t('tb.t.' + k) }}</button>
      </div>

      <template v-if="tab === 'boosts'">
        <div v-if="!boosts" class="muted">{{ t('loading') }}</div>
        <div v-else-if="!boosts.length" class="card empty" data-testid="tb-boosts-none">{{ t('tb.none') }}
          <span class="go"><router-link to="/me/listings">{{ t('tb.go_listings') }}</router-link> · <router-link to="/me/homes">{{ t('tb.go_homes') }}</router-link> ·
            <router-link to="/me/directory">{{ t('tb.go_yp') }}</router-link> · <router-link to="/me/hiring">{{ t('tb.go_hiring') }}</router-link></span></div>
        <div v-for="b in boosts ?? []" :key="b.id" class="card bcard">
        <router-link :to="boostTo(b.target_kind, b.ref)" class="brow" data-testid="tb-boost" :data-id="b.id" :data-status="b.status">
          <span class="hd"><b>{{ b.title }}</b><i class="st" :class="b.status">{{ chName(b.channel) }} · {{ t('tb.st.' + b.status) }}</i></span>
          <small v-if="b.status === 'on'" class="on">{{ boostLine(b) }}</small>
          <small v-else-if="b.stopped_by === 'platform' && b.stop_note" class="bad">{{ t('tb.stopped_by', { s: b.stop_note }) }}</small>
          <small v-else-if="b.stopped_by === 'gone'" class="muted" data-testid="tb-boost-gone">{{ t('tb.stopped_gone') }}</small>
          <small class="muted" data-testid="tb-boost-stats">{{ t('tb.stats', { s: b.shows, c: b.clicks, v: money(b.spent, b.currency) }) }}</small>
          <small class="muted" data-testid="tb-boost-asks">{{ asks(b) }}</small>
          <small class="muted">{{ t('tb.per', { d: money(b.daily, b.currency), n: b.days, b: money(b.bid, b.currency) }) }}</small>
        </router-link>
        <button v-if="b.status === 'on'" type="button" class="btn small" :disabled="busy" data-testid="tb-boost-stop" @click="stop(b)">{{ t('tb.b.stop') }}</button>
        </div>
        <button v-if="boostsMore" type="button" class="btn block" :disabled="turning" data-testid="tb-boosts-more" @click="moreBoosts">{{ t('tb.more') }}</button>
      </template>

      <template v-else-if="tab === 'lines'">
        <div v-if="!page.lines.length" class="card empty">{{ t('tb.lines_none') }}</div>
        <div v-else class="card lines">
          <div v-for="l in page.lines" :key="l.journal_id" class="ln" data-testid="tb-line" :data-kind="l.kind">
            <span><b>{{ t('tb.l.' + l.kind) }}</b><small>{{ when(l.at) }}<template v-if="l.note"> · {{ l.note }}</template></small></span>
            <span class="amt"><b :class="{ plus: l.amount > 0 }">{{ signed(l.amount, cur) }}</b><small>{{ t('tb.after', { v: money(l.after, cur) }) }}</small></span>
          </div>
        </div>
        <button v-if="page.lines_more" type="button" class="btn block" :disabled="turning" data-testid="tb-lines-more" @click="moreLines">{{ t('tb.more') }}</button>
        <div v-if="doneTopups.length || doneRefunds.length" class="card lines">
          <div v-for="x in doneTopups" :key="'t' + x.id" class="ln" data-testid="tb-topup-row" :data-status="x.status">
            <span><b>{{ t('tb.tp.line', { v: money(x.confirmed ?? x.amount, x.currency), w: x.method, p: x.payer_tail }) }}</b>
              <small>{{ when(x.created_at) }} · {{ t('tb.tp.st.' + x.status) }}<template v-if="x.decide_note"> · {{ x.decide_note }}</template></small></span>
          </div>
          <div v-for="x in doneRefunds" :key="'r' + x.id" class="ln" data-testid="tb-refund-row" :data-status="x.status">
            <span><b>{{ t('tb.rf.line', { v: money(x.paid ?? x.amount, x.currency), p: x.payer_tail }) }}</b>
              <small>{{ when(x.created_at) }} · {{ t('tb.rf.st.' + x.status) }}<template v-if="x.decide_note"> · {{ x.decide_note }}</template></small></span>
          </div>
        </div>
        <button v-if="page.topups.more || page.refunds.more" type="button" class="btn block" :disabled="turning" data-testid="tb-asked-more" @click="moreAsked">{{ t('tb.more') }}</button>
      </template>

      <template v-else-if="tab === 'bill'">
        <label class="month">{{ t('tb.bl.month') }} <input v-model="month" type="month" data-testid="tb-bill-month" @change="act(loadBill)" /></label>
        <div v-if="!bill" class="muted">{{ t('loading') }}</div>
        <template v-else>
          <div v-if="bill.open" class="small muted">{{ t('tb.bl.open') }}</div>
          <div class="card lines" data-testid="tb-bill-book">
            <div class="ln"><span><b>{{ t('tb.bl.before') }}</b></span><span class="amt"><b data-testid="tb-bill-before">{{ money(bill.book.before, bill.currency) }}</b></span></div>
            <div v-for="k in BOOK" v-show="bill.book[k.key]" :key="k.key" class="ln" :data-line="k.key">
              <span><b>{{ t('tb.bl.' + k.key) }}</b></span><span class="amt"><b :class="{ plus: k.sign > 0 }">{{ signed(k.sign * bill.book[k.key], bill.currency) }}</b></span>
            </div>
            <div class="ln"><span><b>{{ bill.open ? t('tb.bl.after_now') : t('tb.bl.after') }}</b><small>{{ t('tb.bl.journals', { n: bill.book.journals }) }}</small></span>
              <span class="amt"><b data-testid="tb-bill-after">{{ money(bill.book.after, bill.currency) }}</b></span></div>
          </div>
          <div class="card lines" data-testid="tb-bill-rows">
            <div v-for="r in bill.rows" :key="r.day + ':' + r.boost_id" class="ln" data-testid="tb-bill-row">
              <span><b>{{ r.title }}</b><small>{{ r.day.slice(5) }} · {{ chName(r.channel) }} · {{ t('tb.bl.row', { c: r.clicks, p: r.paid }) }}</small></span>
              <span class="amt"><b>{{ money(r.spent, bill.currency) }}</b><small>{{ t('tb.bl.taken_back', { a: money(r.taken, bill.currency), b: money(r.back, bill.currency) }) }}</small></span>
            </div>
            <div v-if="!bill.rows.length" class="ln muted">{{ t('tb.bl.none') }}</div>
            <div class="ln total" data-testid="tb-bill-total">
              <span><b>{{ t('tb.bl.total') }}</b><small>{{ t('tb.bl.row', { c: bill.total.clicks, p: bill.total.paid }) }}</small></span>
              <span class="amt"><b data-testid="tb-bill-spent">{{ money(bill.total.spent, bill.currency) }}</b>
                <small>{{ t('tb.bl.taken_back', { a: money(bill.total.taken, bill.currency), b: money(bill.total.back, bill.currency) }) }}</small></span>
            </div>
          </div>
          <p class="small muted fine">{{ t('tb.bl.how', { z: bill.timezone }) }}</p>
        </template>
      </template>

      <template v-else-if="tab === 'clicks'">
        <div v-if="!clicks" class="muted">{{ t('loading') }}</div>
        <div v-else-if="!clicks.length" class="card empty">{{ t('tb.ck.none') }}</div>
        <div v-else class="card lines">
          <div v-for="c in clicks" :key="c.id" class="ln" data-testid="tb-click" :data-id="c.id" :data-charged="c.charged ? '1' : '0'">
            <span><b>{{ c.title }}</b>
              <small>{{ when(c.at) }} · {{ t('tb.ck.line', { s: c.slot, b: money(c.bid, c.currency), q: (c.quality / 100).toFixed(2), f: money(c.floor, c.currency) }) }}</small>
              <small v-if="!c.charged" class="muted">{{ t('tb.ck.free', { s: t('tb.ck.r.' + c.reason) }) }}</small>
              <small v-if="c.backed_at" class="ok">{{ t('tb.ck.back', { s: c.back_note }) }}</small>
              <small v-if="c.appeal" class="muted" data-testid="tb-click-appeal">{{ t('tb.ck.ap.' + c.appeal.status, { s: c.appeal.answer }) }}</small></span>
            <span class="amt"><b>{{ c.charged ? money(c.price, c.currency) : money(0, c.currency) }}</b>
              <button v-if="c.can_appeal" type="button" class="btn small link" :disabled="busy" data-testid="tb-click-appeal-go" @click="appeal(c)">{{ t('tb.ck.appeal') }}</button></span>
          </div>
        </div>
        <button v-if="clicksMore" type="button" class="btn block" :disabled="turning" data-testid="tb-clicks-more" @click="moreClicks">{{ t('tb.more') }}</button>
      </template>

      <ul v-else class="card rules" data-testid="tb-rules">
        <li v-for="n in 5" :key="n">{{ t('tb.rules_' + n) }}</li>
      </ul>
      <p class="small muted fine">ⓘ {{ t('tb.not_shop') }}</p>
    </template>
    <PromoteTopup v-if="paying && page" :page="page" :available="wallet.available" @close="payClosed" @sent="sent" />
  </MePage>
</template>

<style scoped>
.wal { display: grid; gap: 6px; }
.wal .big { font-size: 30px; line-height: 1.2; color: var(--ink); font-variant-numeric: tabular-nums; }
.acts { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; margin-top: 4px; }
.wait { display: flex; align-items: center; gap: 8px; justify-content: space-between; font-size: 13px; color: #9a5b00; background: #fff8e8; border-radius: 8px; padding: 6px 10px; }
.tabs { display: flex; gap: 18px; overflow-x: auto; scrollbar-width: none; font-size: 15px; padding: 2px 2px 0; }
.tabs button { flex: none; border: 0; background: none; padding: 4px 0; color: var(--muted); cursor: pointer; font: inherit; }
.tabs button.on { color: var(--ink); font-weight: 700; box-shadow: inset 0 -3px 0 var(--red, #9b1c1c); }
.empty { text-align: center; color: var(--muted); padding: 24px 12px; display: grid; gap: 8px; }
.empty .go a { color: var(--red); }
.bcard { display: grid; gap: 8px; }
.bcard > .btn { justify-self: start; }
.brow { display: grid; gap: 4px; color: var(--ink); text-decoration: none; }
.hd { display: flex; gap: 8px; align-items: baseline; justify-content: space-between; }
.hd b { font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.st { flex: none; font-style: normal; font-size: 12px; color: var(--muted); }
.st.on { color: #23784b; }
small.on { color: #23784b; }
small.bad { color: #9b1c1c; }
small.ok { color: #23784b; }
.lines { display: grid; gap: 0; padding-top: 4px; padding-bottom: 4px; }
.ln { display: flex; justify-content: space-between; gap: 10px; padding: 10px 0; border-bottom: 1px solid var(--line); }
.ln:last-child { border-bottom: 0; }
.ln > span:first-child { display: grid; gap: 2px; min-width: 0; }
.ln small { font-size: 12px; color: var(--muted); }
.amt { display: grid; justify-items: end; gap: 2px; flex: none; }
.amt b { font-variant-numeric: tabular-nums; }
.amt b.plus { color: #23784b; }
.month { display: flex; gap: 8px; align-items: center; font-size: 13.5px; color: var(--muted); white-space: nowrap; }
.month input { height: 34px; flex: 1; min-width: 0; max-width: 220px; }
.ln.total b { font-weight: 700; }
.rules { margin: 0; padding: 12px 14px 12px 30px; display: grid; gap: 8px; font-size: 13.5px; line-height: 1.6; }
.fine { margin: 4px 2px 0; background: #fff8e8; border-radius: 8px; padding: 8px 10px; color: #8a6116; }
</style>

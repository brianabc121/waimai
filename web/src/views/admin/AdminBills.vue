<script setup lang="ts">
// The platform's bill page (docs/COUPON_DESIGN.md §9): each store's completed
// orders and discounts of a period, and the merchants' balances — what the
// platform owes them for its coupons (docs/PLATFORM_FEE_DESIGN.md §13.6).
// Each month's statement goes into its merchant's balance. Only an
// administrator takes money out of one, here: a transfer to the merchant, or
// a move to the merchant's platform fees, which writes one line in each of
// the two books with its own note. Nothing is ever set against the fees by
// itself.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, get, post } from '../../api'
import { extend, has, money, t, toMajor } from '../../i18n'
import { exactMinor } from '../../amountText'
import { setAdminView } from '../../session'
import type { BillOrder, MerchantBalance, MerchantWithdrawal, Settlement } from '../../types'
import { addDays, addMonths, dayOf, monthEnd, monthStart } from '../staff/time'
import { latest, stableKey } from '../../retry'
import '../../bills'

// The back office is Chinese and English only.
extend({
  'ad.mb.tab': ['商家余额', 'Merchant balances'],
  'ad.mb.hint': ['平台券补贴在订单完成时记进商家余额，是平台欠商户的钱。它和平台服务费是两本独立的账，不会自动抵扣：要么打款给商户，要么在这里手动转去充服务费或推广金（两边各记一笔，各带备注）。订单完成后又退款，平台券不再补的部分跟着退款从余额收回；余额已经打款或转走、不够收回时记成负数，以后进来的补贴先补上，补平之前不能打款或转出。',
    'The platform coupon discounts of an order go into the merchant\'s balance as the order is completed: money the platform owes it. The balance and the platform service fees are two books kept apart, and nothing is set against the fees by itself: transfer the money to the merchant, or move some to its fees or its ads credit here by hand (one line on each side, each with its note). When a completed order is refunded, what the platform\'s coupons no longer pay for comes back out of the balance with the refund; a balance already transferred or moved goes below 0 by it, is filled first by what comes in next, and nothing leaves it until then.'],
  'ad.mb.search': ['搜商户名', 'Merchant name'], 'ad.mb.go': ['搜索', 'Search'], 'ad.mb.saved': ['已记下', 'Recorded'], 'ad.mb.undone': ['已撤销', 'Taken back'],
  'ad.mb.c.merchant': ['商户', 'Merchant'], 'ad.mb.c.balance': ['商家余额', 'Balance'], 'ad.mb.c.in': ['平台券补贴入账', 'Coupon discounts in'], 'ad.mb.c.back': ['退款收回', 'Taken back by refunds'],
  'ad.mb.neg': ['退款收回时余额不够，欠 {v}；以后进来的补贴先补上', 'Refunds took back more than it held: {v} short, filled first by what comes in next'],
  'ad.mb.c.paid': ['已打款', 'Transferred'], 'ad.mb.c.to_fee': ['已转去充服务费', 'Moved to fees'], 'ad.mb.c.fee_due': ['现在欠服务费', 'Fees owed now'],
  'ad.mb.prepaid': ['预存 {v}', '{v} paid ahead'],
  'ad.mb.payout': ['打款', 'Transfer'], 'ad.mb.fee': ['转去充服务费', 'Move to fees'], 'ad.mb.tg': ['转去充推广金', 'Move to ads credit'],
  'ad.mb.c.to_tg': ['已转去充推广金', 'Moved to ads credit'],
  'ad.mb.none_q': ['没有找到名字里有这几个字的商户余额。', 'No merchant with that in its name has a balance.'],
  'ad.mb.none': ['还没有商户有商家余额。', 'No merchant has a balance yet.'],
  'ad.mb.f.payout': ['从 {m} 的商家余额打款', 'Transfer out of the balance of {m}'],
  'ad.mb.f.fee': ['把 {m} 的商家余额转去充平台服务费', 'Move some of the balance of {m} to its platform fees'],
  'ad.mb.f.payout_hint': ['先线下转账，再在这里记下：商家余额减少这么多。', 'Transfer the money first, then record it here: the balance goes down by this much.'],
  'ad.mb.f.tg': ['把 {m} 的商家余额转去充推广金', 'Move some of the balance of {m} to its ads credit'],
  'ad.mb.f.tg_hint': ['不转账，只动账：商家余额减少这么多，推广金那边入账同样多，各记一笔。推广金只能付推广的点击费，不抵服务费；转错了在下面撤销，推广金已经花掉、退掉的撤不回。',
    'No money moves, only the books: the balance goes down by this much and the ads credit gets as much, one line on each side. Ads credit pays only for clicks and never for the fees; one moved by mistake is taken back below, except what the credit already spent or paid back.'],
  'ad.mb.f.tg_note': ['推广金那边的备注', 'Note on the ads credit\'s line'],
  'ad.mb.f.tg_note_default': ['商家余额转入', 'Moved in from the merchant balance'], 'ad.mb.f.note_tg_default': ['用于充值推广金', 'To top up the ads credit'],
  'ad.mb.k.tg': ['提现充推广金', 'Moved to ads credit'], 'ad.mb.n.tg': ['推广金：{v}', 'Ads credit: {v}'],
  'ad.mb.e.TG_REVOKE_SHORT': ['推广金可用的不够撤：最多 {v}（已经花掉、退掉的撤不回）', 'The ads credit does not hold this much: at most {v} (what it spent or paid back cannot come back)'],
  'ad.mb.f.fee_hint': ['不转账，只动账：商家余额减少这么多，服务费那边入账同样多，各记一笔。超过欠费的部分算预存。',
    'No money moves, only the books: the balance goes down by this much and the fees get as much paid in, one line on each side. What is over the fees owed stays there paid ahead.'],
  'ad.mb.f.now': ['商家余额 {b} · 现在欠服务费 {d}', 'Balance {b} · fees owed now {d}'],
  'ad.mb.f.amount': ['金额', 'Amount'], 'ad.mb.f.note': ['商家余额这边的备注', 'Note on the balance\'s line'], 'ad.mb.f.note_opt': ['备注（可不填）', 'Note (optional)'],
  'ad.mb.f.fee_note': ['服务费那边的备注', 'Note on the fee book\'s line'],
  'ad.mb.f.note_default': ['用于充值商家服务费', 'To pay the merchant\'s platform fees'], 'ad.mb.f.fee_note_default': ['商家余额充值', 'Paid in from the merchant\'s balance'],
  'ad.mb.f.save': ['确认', 'Confirm'],
  'ad.mb.e.amount': ['金额要大于 0，最多两位小数，例如 1250.50', 'Enter an amount above 0 with at most two decimals, e.g. 1250.50'], 'ad.mb.e.MB_SHORT': ['不能超过商家余额：最多 {v}', 'No more than the balance holds: at most {v}'],
  'ad.mb.e.notes': ['两边的备注都要写（至少 2 个字）', 'Both notes are needed (2 characters or more)'],
  'ad.mb.e.ref': ['付款日期和转账单号都要填', 'The date paid and the transfer reference are needed'],
  'ad.mb.e.MB_PAID_ON': ['付款日期只能是最近 90 天里的一天，最晚今天', 'The date paid is one of the last 90 days, today at the latest'],
  'ad.mb.e.MB_REF_USED': ['这个转账单号已经记过一笔：{on} 转了 {v}，不用再记。真的是另一笔就核对单号', 'A transfer with this reference is written down already: {v} on {on}. If this is another one, check its reference'],
  'ad.mb.e.why': ['写一下撤销原因（至少 2 个字）', 'Say why it is taken back (2 characters or more)'],
  'ad.mb.log': ['提现记录', 'Taken out of balances'], 'ad.mb.log_none': ['还没有提现记录。', 'Nothing taken out yet.'], 'ad.mb.log_more': ['更早的', 'Earlier ones'],
  'ad.mb.bal_more': ['余额不够收回的排在最前，只列了一部分；搜商户名找其他的。', 'Those below 0 come first, and not all are listed: search a merchant\'s name for the others.'],
  'ad.mb.l.time': ['时间', 'Time'], 'ad.mb.l.kind': ['种类', 'Kind'], 'ad.mb.l.notes': ['备注', 'Notes'], 'ad.mb.l.by': ['操作人', 'By'], 'ad.mb.l.state': ['状态', 'State'],
  'ad.mb.k.payout': ['提现打款', 'Transfer to the merchant'], 'ad.mb.k.fee': ['提现充平台服务费', 'Moved to platform fees'],
  'ad.mb.n.balance': ['商家余额：{v}', 'Balance: {v}'], 'ad.mb.n.fee': ['服务费：{v}', 'Fees: {v}'], 'ad.mb.n.ref': ['{d} 转账 · {ref}', 'Transferred {d} · {ref}'],
  'ad.mb.s.done': ['有效', 'Stands'], 'ad.mb.s.revoked': ['已撤销', 'Taken back'], 'ad.mb.s.why': ['原因：{v}', 'Why: {v}'],
  'ad.mb.revoke': ['撤销', 'Take back'], 'ad.mb.revoke_why': ['撤销原因', 'Why it is taken back'],
  'ad.mb.revoke_hint': ['撤销会记一张反向凭证：钱回到商家余额；转去充服务费、充推广金的，那边同时改回去（推广金已经花掉、退掉的撤不回）。', 'Taking it back writes a reversing entry: the money returns to the balance, and a move to the fees or the ads credit is undone there too (what the ads credit spent or paid back cannot come back).'],
  'ad.mb.carried': ['之前的结算带过来的', 'Carried over from earlier statements'],
  'ad.mb.st_more': ['只列最近 {n} 张；搜商户名或店名看它的全部。', 'The newest {n} only: search a merchant\'s or a store\'s name for all of its own.'],
  'ad.mb.statements': ['平台券结算单', 'Coupon statements'], 'ad.mb.statements_hint': ['每月 1 号把上个月已完成订单的平台券补贴汇总成一张结算单，用来对账；这些钱在订单完成时已经进了商家余额。',
    'On the 1st, last month\'s completed orders are summed up in a statement to check against. Their amounts went into the merchant\'s balance as each order was completed.'],
})

interface StoreBill { branch_id: number; name: string; slug: string; currency: string; orders: number; food: number
  merchant_discount: number; platform_discount: number; paid: number }

const route = useRoute(), router = useRouter()
const tab = computed(() => route.query.tab === 'settlements' ? 'settlements' : 'stores')
const setTab = (k: string) => router.replace({ query: k === 'settlements' ? { tab: k } : {} })
const today = dayOf(Date.now(), 'Asia/Manila')
type Preset = 'today' | 'week' | 'month' | 'last_month' | 'custom'
const preset = ref<Preset>('month')
const from = ref(monthStart(today)), to = ref(today)
function choose(p: Preset) {
  preset.value = p
  if (p === 'today') { from.value = to.value = today }
  else if (p === 'week') { from.value = addDays(today, -6); to.value = today }
  else if (p === 'month') { from.value = monthStart(today); to.value = today }
  else if (p === 'last_month') { from.value = addMonths(today, -1); to.value = monthEnd(addMonths(today, -1)) }
}
const stores = ref<StoreBill[]>([])
const settlements = ref<Settlement[]>([])
const balances = ref<MerchantBalance[]>([])
const withdrawals = ref<MerchantWithdrawal[]>([])
const more = ref(false), moreBalances = ref(false), moreStatements = ref(false)
const q = ref('')
const error = ref(''), note = ref('')
const orders = ref<Record<number, BillOrder[]>>({})

// the days or the tab chosen last win: last month's answer, late, stood
// under "today" (review d70f746 F06…F09b-7)
const reads = latest()
// while the list is read again there is nothing to go on from: "earlier"
// pressed then took the search's turn, its answer was thrown away and older
// rows of the last name came under them (review bea0966 F06…F11a-6)
const reading = ref(false)
async function load() {
  const mine = reads.next()
  error.value = ''; reading.value = true
  try {
    if (tab.value === 'stores') {
      const r = await get<{ stores: StoreBill[] }>(`/admin/bills?from=${from.value}&to=${to.value}`)
      if (mine()) stores.value = r.stores
      return
    }
    const name = encodeURIComponent(q.value.trim())
    adding.value = false
    const [board, list] = await Promise.all([
      get<Board>(`/admin/merchant-balances?q=${name}`),
      get<{ settlements: Settlement[]; more: boolean }>(`/admin/settlements?q=${name}`),
    ])
    if (!mine()) return
    balances.value = board.balances; moreBalances.value = board.balances_more
    withdrawals.value = board.withdrawals; more.value = board.more; found.value = name
    settlements.value = list.settlements; moreStatements.value = list.more
  } catch (e) { if (mine()) error.value = (e as Error).message } finally { if (mine()) reading.value = false }
}
onMounted(load)
watch([from, to, tab], load)
// what was taken out before the ones listed, of the names the list was read
// with (review d70f746 B45-8: only the newest were ever to be seen)
interface Board { balances: MerchantBalance[]; balances_more: boolean; withdrawals: MerchantWithdrawal[]; more: boolean }
const adding = ref(false), found = ref('')
async function earlier() {
  const last = withdrawals.value[withdrawals.value.length - 1]
  if (!last || adding.value || reading.value) return
  const mine = reads.next()
  adding.value = true; error.value = ''
  try {
    const b = await get<Board>(`/admin/merchant-balances?q=${found.value}&before=${last.id}`)
    if (mine()) { withdrawals.value = [...withdrawals.value, ...b.withdrawals]; more.value = b.more }
  } catch (e) { if (mine()) error.value = (e as Error).message } finally { if (mine()) adding.value = false }
}

// sums per currency: amounts of different money do not add up
const totals = computed(() => {
  const m: Record<string, StoreBill> = {}
  for (const s of stores.value) {
    const x = m[s.currency] ??= { branch_id: 0, name: '', slug: '', currency: s.currency, orders: 0, food: 0, merchant_discount: 0, platform_discount: 0, paid: 0 }
    x.orders += s.orders; x.food += s.food; x.merchant_discount += s.merchant_discount; x.platform_discount += s.platform_discount; x.paid += s.paid
  }
  return Object.values(m)
})
function viewStore(s: StoreBill) { setAdminView({ id: s.branch_id, name: s.name, slug: s.slug, currency: s.currency }); location.href = '/merchant/bills' }

// Taking money out of a balance: what is open is one merchant's balance of
// one currency, as a transfer or as a move to its fees.
const taking = ref<{ b: MerchantBalance; kind: 'payout' | 'fee' | 'tg' } | null>(null)
const f = reactive({ amount: '', paid_on: today, transfer_ref: '', note: '', fee_note: '', tg_note: '' })
const feeDue = (b: MerchantBalance) => (b.fee_due ?? 0) < 0 ? t('ad.mb.prepaid', { v: money(-(b.fee_due ?? 0), b.currency) }) : money(b.fee_due ?? 0, b.currency)
function take(b: MerchantBalance, kind: 'payout' | 'fee' | 'tg') {
  error.value = ''; note.value = ''
  // a move to the fees starts at what is owed, a transfer at all there is
  const start = kind === 'fee' && (b.fee_due ?? 0) > 0 ? Math.min(b.balance, b.fee_due ?? 0) : b.balance
  Object.assign(f, { amount: String(toMajor(start)), paid_on: today, transfer_ref: '',
    note: kind === 'fee' ? t('ad.mb.f.note_default') : kind === 'tg' ? t('ad.mb.f.note_tg_default') : '', fee_note: kind === 'fee' ? t('ad.mb.f.fee_note_default') : '',
    tg_note: kind === 'tg' ? t('ad.mb.f.tg_note_default') : '' })
  taking.value = { b, kind }
}
// one save at a time, and the same key while it is the same content: a
// second click or a retry finds the first save (review 58fcf7d J24)
const saving = ref(false)
const takeKeys = stableKey()
async function saveTake() {
  const x = taking.value
  if (!x || saving.value) return
  error.value = ''; note.value = ''
  const amount = exactMinor(f.amount)
  if (!amount) { error.value = t('ad.mb.e.amount'); return }
  const body: Record<string, unknown> = { currency: x.b.currency, kind: x.kind, amount, note: f.note.trim() }
  if (x.kind === 'payout') {
    if (!f.paid_on || !f.transfer_ref.trim()) { error.value = t('ad.mb.e.ref'); return }
    body.paid_on = f.paid_on; body.transfer_ref = f.transfer_ref.trim()
  } else if (x.kind === 'tg') {
    if (f.note.trim().length < 2 || f.tg_note.trim().length < 2) { error.value = t('ad.mb.e.notes'); return }
    body.tg_note = f.tg_note.trim()
  } else {
    if (f.note.trim().length < 2 || f.fee_note.trim().length < 2) { error.value = t('ad.mb.e.notes'); return }
    body.fee_note = f.fee_note.trim()
  }
  saving.value = true
  try {
    await post(`/admin/merchant-balances/${x.b.merchant_id}/withdraw`, body, { 'Idempotency-Key': takeKeys.for({ merchant: x.b.merchant_id, ...body }) })
    takeKeys.done(); taking.value = null; await load(); note.value = t('ad.mb.saved')
  } catch (e) {
    error.value = e instanceof ApiError && has('ad.mb.e.' + e.code) ? t('ad.mb.e.' + e.code, { v: money(Number(e.details?.most ?? e.details?.amount ?? 0), x.b.currency), on: String(e.details?.paid_on ?? '') }) : (e as Error).message
  } finally { saving.value = false }
}

// Taking one back, with its reason: a reversing entry, on both books for a move to the fees.
const revoking = ref<MerchantWithdrawal | null>(null)
const why = ref('')
const revokeKeys = stableKey()
async function saveRevoke() {
  const w = revoking.value
  if (!w || saving.value) return
  error.value = ''; note.value = ''
  const body = { note: why.value.trim() }
  if (body.note.length < 2) { error.value = t('ad.mb.e.why'); return }
  saving.value = true
  try {
    await post(`/admin/merchant-withdrawals/${w.id}/revoke`, body, { 'Idempotency-Key': revokeKeys.for({ id: w.id, ...body }) })
    revokeKeys.done(); revoking.value = null; why.value = ''; await load(); note.value = t('ad.mb.undone')
  } catch (e) {
    error.value = e instanceof ApiError && has('ad.mb.e.' + e.code) ? t('ad.mb.e.' + e.code, { v: money(Number(e.details?.most ?? 0), w.currency), on: '' }) : (e as Error).message
  } finally { saving.value = false }
}
async function showOrders(s: Settlement) {
  if (orders.value[s.id]) { delete orders.value[s.id]; return }
  try { orders.value[s.id] = (await get<{ orders: BillOrder[] }>(`/admin/settlements/${s.id}/orders`)).orders } catch (e) { error.value = (e as Error).message }
}
</script>

<template>
  <div class="adm-page" data-testid="admin-bills">
    <div class="subtabs" role="tablist">
      <button type="button" role="tab" :class="{ on: tab === 'stores' }" data-testid="abl-tab-stores" @click="setTab('stores')">{{ t('abl.stores') }}</button>
      <button type="button" role="tab" :class="{ on: tab === 'settlements' }" data-testid="abl-tab-settle" @click="setTab('settlements')">{{ t('ad.mb.tab') }}</button>
    </div>
    <div v-if="error" class="banner bad" data-testid="abl-error">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="abl-note" @click="note = ''">{{ note }}</div>

    <template v-if="tab === 'stores'">
      <div class="row wrap" style="gap:6px;margin:10px 0">
        <button v-for="p in (['today', 'week', 'month', 'last_month', 'custom'] as Preset[])" :key="p" class="btn small" :class="{ primary: preset === p }"
          @click="p === 'custom' ? preset = 'custom' : choose(p)">{{ t('bl.p.' + p) }}</button>
        <span v-if="preset === 'custom'"><input v-model="from" type="date" :max="to" style="width:auto"> ~ <input v-model="to" type="date" :min="from" style="width:auto"></span>
      </div>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="abl-stores">
          <thead><tr><th>{{ t('abl.store') }}</th><th class="r">{{ t('bl.c.orders') }}</th><th class="r">{{ t('bl.food') }}</th><th class="r">{{ t('abl.mdisc') }}</th>
            <th class="r">{{ t('abl.pdisc') }}</th><th class="r">{{ t('bl.paid') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="s in stores" :key="s.branch_id + s.currency" data-testid="abl-store">
              <td><b>{{ s.name }}</b><div class="small muted">{{ s.slug }} · {{ s.currency }}</div></td>
              <td class="r">{{ s.orders }}</td><td class="r">{{ money(s.food, s.currency) }}</td><td class="r">{{ money(s.merchant_discount, s.currency) }}</td>
              <td class="r plat">{{ money(s.platform_discount, s.currency) }}</td><td class="r">{{ money(s.paid, s.currency) }}</td>
              <td class="r"><button class="btn small" @click="viewStore(s)">{{ t('abl.open_store') }} ↗</button></td>
            </tr>
            <tr v-if="!stores.length"><td colspan="7" class="muted">{{ t('abl.none') }}</td></tr>
          </tbody>
          <tfoot><tr v-for="x in totals" :key="x.currency"><td><b>{{ t('bl.k.total') }} · {{ x.currency }}</b></td><td class="r">{{ x.orders }}</td>
            <td class="r">{{ money(x.food, x.currency) }}</td><td class="r">{{ money(x.merchant_discount, x.currency) }}</td>
            <td class="r plat">{{ money(x.platform_discount, x.currency) }}</td><td class="r">{{ money(x.paid, x.currency) }}</td><td></td></tr></tfoot>
        </table>
      </div>
    </template>

    <template v-else>
      <p class="muted small" style="margin:10px 0">{{ t('ad.mb.hint') }}</p>
      <form class="row" style="gap:6px;margin:10px 0" @submit.prevent="load">
        <input v-model="q" maxlength="60" :placeholder="t('ad.mb.search')" style="width:220px" data-testid="amb-q" />
        <button class="btn small" data-testid="amb-go">{{ t('ad.mb.go') }}</button>
      </form>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="amb-balances">
          <thead><tr><th>{{ t('ad.mb.c.merchant') }}</th><th class="r">{{ t('ad.mb.c.balance') }}</th><th class="r">{{ t('ad.mb.c.in') }}</th><th class="r">{{ t('ad.mb.c.back') }}</th><th class="r">{{ t('ad.mb.c.paid') }}</th>
            <th class="r">{{ t('ad.mb.c.to_fee') }}</th><th class="r">{{ t('ad.mb.c.to_tg') }}</th><th class="r">{{ t('ad.mb.c.fee_due') }}</th><th></th></tr></thead>
          <tbody>
            <template v-for="b in balances" :key="b.merchant_id + b.currency">
              <tr data-testid="amb-balance" :data-merchant="b.merchant_id" :data-currency="b.currency">
                <td><b>{{ b.merchant_name }}</b><div class="small muted">#{{ b.merchant_id }} · {{ b.currency }}</div></td>
                <td class="r"><b :class="{ owed: b.balance < 0 }" data-testid="amb-now">{{ money(b.balance, b.currency) }}</b>
                  <div v-if="b.balance < 0" class="small owed" data-testid="amb-owed">{{ t('ad.mb.neg', { v: money(-b.balance, b.currency) }) }}</div></td>
                <td class="r">{{ money(b.coupon_in, b.currency) }}</td><td class="r" data-testid="amb-back">{{ money(b.taken_back ?? 0, b.currency) }}</td>
                <td class="r">{{ money(b.paid_out, b.currency) }}</td>
                <td class="r">{{ money(b.to_fee, b.currency) }}</td><td class="r" data-testid="amb-to-tg">{{ money(b.to_tg ?? 0, b.currency) }}</td><td class="r" data-testid="amb-fee-due">{{ feeDue(b) }}</td>
                <td class="r nowrap"><button class="btn small primary" :disabled="!(b.balance > 0)" data-testid="amb-payout" @click="take(b, 'payout')">{{ t('ad.mb.payout') }}</button>
                  <button class="btn small" :disabled="!(b.balance > 0)" data-testid="amb-fee" @click="take(b, 'fee')">{{ t('ad.mb.fee') }}</button>
                  <button class="btn small" :disabled="!(b.balance > 0)" data-testid="amb-tg" @click="take(b, 'tg')">{{ t('ad.mb.tg') }}</button></td>
              </tr>
              <tr v-if="taking?.b.merchant_id === b.merchant_id && taking?.b.currency === b.currency"><td colspan="9">
                <form class="stack" style="gap:8px" data-testid="amb-form" :data-kind="taking.kind" @submit.prevent="saveTake">
                  <div><b>{{ t('ad.mb.f.' + taking.kind, { m: b.merchant_name ?? '' }) }}</b>
                    <div class="small muted">{{ t(`ad.mb.f.${taking.kind}_hint`) }}</div>
                    <div class="small" data-testid="amb-form-now">{{ t('ad.mb.f.now', { b: money(b.balance, b.currency), d: feeDue(b) }) }}</div></div>
                  <div class="row wrap pay" style="gap:8px">
                    <label class="field"><span>{{ t('ad.mb.f.amount') }} ({{ b.currency }})</span><input v-model="f.amount" inputmode="decimal" required data-testid="amb-amount" /></label>
                    <template v-if="taking.kind === 'payout'">
                      <label class="field"><span>{{ t('abl.paid_on') }}</span><input v-model="f.paid_on" type="date" required data-testid="amb-paid-on" /></label>
                      <label class="field"><span>{{ t('abl.ref') }}</span><input v-model="f.transfer_ref" maxlength="100" required data-testid="amb-ref" /></label>
                      <label class="field grow"><span>{{ t('ad.mb.f.note_opt') }}</span><input v-model="f.note" maxlength="200" data-testid="amb-note" /></label>
                    </template>
                    <template v-else>
                      <label class="field grow"><span>{{ t('ad.mb.f.note') }}</span><input v-model="f.note" maxlength="200" required data-testid="amb-note" /></label>
                      <label v-if="taking.kind === 'tg'" class="field grow"><span>{{ t('ad.mb.f.tg_note') }}</span><input v-model="f.tg_note" maxlength="200" required data-testid="amb-tg-note" /></label>
                      <label v-else class="field grow"><span>{{ t('ad.mb.f.fee_note') }}</span><input v-model="f.fee_note" maxlength="200" required data-testid="amb-fee-note" /></label>
                    </template>
                    <button class="btn primary" :disabled="saving" data-testid="amb-save">{{ t('ad.mb.f.save') }}</button><button type="button" class="btn" @click="taking = null">{{ t('cancel') }}</button>
                  </div>
                </form></td></tr>
            </template>
            <tr v-if="!balances.length"><td colspan="9" class="muted" data-testid="amb-none">{{ t(found ? 'ad.mb.none_q' : 'ad.mb.none') }}</td></tr>
          </tbody>
        </table>
      </div>

      <p v-if="moreBalances" class="muted small" data-testid="amb-balances-more">{{ t('ad.mb.bal_more') }}</p>

      <h3 style="margin:18px 0 8px">{{ t('ad.mb.log') }}</h3>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="amb-withdrawals">
          <thead><tr><th>{{ t('ad.mb.l.time') }}</th><th>{{ t('ad.mb.c.merchant') }}</th><th>{{ t('ad.mb.l.kind') }}</th><th class="r">{{ t('ad.mb.f.amount') }}</th>
            <th>{{ t('ad.mb.l.notes') }}</th><th>{{ t('ad.mb.l.by') }}</th><th>{{ t('ad.mb.l.state') }}</th><th></th></tr></thead>
          <tbody>
            <template v-for="w in withdrawals" :key="w.id">
              <tr data-testid="amb-withdrawal" :data-id="w.id" :data-kind="w.kind" :data-status="w.status">
                <td class="nowrap">{{ dayOf(w.created_at, 'Asia/Manila') }}</td>
                <td><b>{{ w.merchant_name }}</b><div class="small muted">#{{ w.merchant_id }}</div></td>
                <td>{{ t('ad.mb.k.' + w.kind) }}<div v-if="w.carried" class="small muted">{{ t('ad.mb.carried') }}</div></td>
                <td class="r"><b :class="{ struck: w.status === 'revoked' }">{{ money(w.amount, w.currency) }}</b></td>
                <td class="small">
                  <div v-if="w.kind === 'payout' && w.paid_on">{{ t('ad.mb.n.ref', { d: w.paid_on, ref: w.transfer_ref ?? '' }) }}</div>
                  <div v-if="w.note" data-testid="amb-w-note">{{ t('ad.mb.n.balance', { v: w.note }) }}</div>
                  <div v-if="w.fee_note" data-testid="amb-w-fee-note">{{ t('ad.mb.n.fee', { v: w.fee_note }) }}</div>
                  <div v-if="w.tg_note" data-testid="amb-w-tg-note">{{ t('ad.mb.n.tg', { v: w.tg_note }) }}</div></td>
                <td class="small">{{ w.by }}</td>
                <td><span class="tag" :class="{ ok: w.status === 'done' }">{{ t('ad.mb.s.' + w.status) }}</span>
                  <div v-if="w.status === 'revoked'" class="small muted">{{ t('ad.mb.s.why', { v: w.revoke_note ?? '' }) }}</div></td>
                <td class="r nowrap"><button v-if="w.status === 'done'" class="btn small" data-testid="amb-revoke" @click="revoking = w; why = ''; error = ''">{{ t('ad.mb.revoke') }}</button></td>
              </tr>
              <tr v-if="revoking?.id === w.id"><td colspan="8">
                <form class="row wrap pay" style="gap:8px" data-testid="amb-revoke-form" @submit.prevent="saveRevoke">
                  <label class="field grow"><span>{{ t('ad.mb.revoke_why') }}</span><input v-model="why" maxlength="200" required data-testid="amb-why" /></label>
                  <button class="btn primary" :disabled="saving" data-testid="amb-revoke-save">{{ t('ad.mb.revoke') }}</button><button type="button" class="btn" @click="revoking = null">{{ t('cancel') }}</button>
                </form>
                <div class="small muted" style="margin-top:6px">{{ t('ad.mb.revoke_hint') }}</div></td></tr>
            </template>
            <tr v-if="!withdrawals.length"><td colspan="8" class="muted">{{ t('ad.mb.log_none') }}</td></tr>
          </tbody>
        </table>
      </div>
      <div v-if="more" class="row" style="justify-content:center;margin-top:8px"><button type="button" class="btn small" :disabled="adding || reading" data-testid="amb-earlier" @click="earlier">{{ t('ad.mb.log_more') }}</button></div>

      <h3 style="margin:18px 0 8px">{{ t('ad.mb.statements') }}</h3>
      <p class="muted small">{{ t('ad.mb.statements_hint') }}</p>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="abl-settlements">
          <thead><tr><th>{{ t('bl.month') }}</th><th>{{ t('abl.store') }}</th><th class="r">{{ t('bl.c.orders') }}</th><th class="r">{{ t('bl.amount') }}</th>
            <th></th></tr></thead>
          <tbody>
            <template v-for="s in settlements" :key="s.id">
              <tr data-testid="abl-settlement">
                <td>{{ s.month }}</td><td><b>{{ s.store_name }}</b><div class="small muted">{{ s.store_slug }}</div></td>
                <td class="r">{{ s.orders }}</td><td class="r"><b>{{ money(s.amount, s.currency) }}</b></td>
                <td class="r nowrap"><button class="btn small" @click="showOrders(s)">{{ t('bl.view_orders') }}</button></td>
              </tr>
              <tr v-if="orders[s.id]"><td colspan="5">
                <div v-for="o in orders[s.id]" :key="o.id" class="small row between"><span>{{ o.public_no }} · {{ dayOf(o.created_at, 'Asia/Manila') }}</span>
                  <span>{{ money(o.platform_free, s.currency) }}</span></div></td></tr>
            </template>
            <tr v-if="!settlements.length"><td colspan="5" class="muted">{{ t('bl.settle_none') }}</td></tr>
          </tbody>
        </table>
      </div>
      <p v-if="moreStatements" class="muted small" data-testid="abl-settlements-more">{{ t('ad.mb.st_more', { n: settlements.length }) }}</p>
    </template>
  </div>
</template>

<style scoped>
.r { text-align: end; white-space: nowrap; font-variant-numeric: tabular-nums; }
.plat { color: #6d28d9; }
.nowrap { white-space: nowrap; } .nowrap .btn { margin-inline-start: 6px; }
.pay { align-items: flex-end; } .pay .field { margin: 0; }
.struck { text-decoration: line-through; color: var(--muted); }
.owed { color: var(--bad, #b3261e); }
</style>

<script setup lang="ts">
// The store's bill (docs/COUPON_DESIGN.md §8): every delivery, pickup and
// service order of a period with what each discount took off, and a summary
// with the sums per kind of discount, the platform's coupon statements and
// the merchant's balance they go into (docs/PLATFORM_FEE_DESIGN.md §13.6).
import '../stored'
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { get } from '../api'
import { latest } from '../retry'
import { sourceName } from '../bills'
import '../fees'
import { discountLabel, kindName } from '../coupons'
import { intlTag, locale, money, t } from '../i18n'
import { session } from '../session'
import '../officeStrings'
import type { BillList, BillOrder, BillSummary, MerchantWithdrawal } from '../types'
import { addDays, addMonths, clock, dayOf, monthEnd, monthStart } from './staff/time'
import { brandById, brandsHere, multiBrand, useBrandPick } from '../brands'
import BrandSeg from './brands/BrandSeg.vue'
import BrandTag from './brands/BrandTag.vue'
import OxPager from './OxPager.vue'

const route = useRoute(), router = useRouter()
const bid = session.branchId!
const tz = ref('Asia/Manila')
const today = computed(() => dayOf(Date.now(), tz.value))
type Preset = 'today' | 'yesterday' | 'week' | 'month' | 'last_month' | 'custom'
const preset = ref<Preset>('month')
const from = ref(''), to = ref(''), filter = ref('')
const tab = computed(() => route.query.tab === 'summary' ? 'summary' : 'orders')
const setTab = (k: string) => router.replace({ query: k === 'summary' ? { tab: k } : {} })
const list = ref<BillList | null>(null)
const sum = ref<BillSummary | null>(null)
const error = ref(''), open = ref<number | null>(null)
// 100 orders a page, the newest first; the sums on top are the whole period's
// on every page (docs/MERCHANT_PERF_DESIGN.md SD9)
const page = ref(1), pages = computed(() => list.value ? Math.max(1, Math.ceil(list.value.count / list.value.size)) : 1)
const top = ref<HTMLElement | null>(null)
// A page that could not be read leaves the number with the page on the
// screen, and the next one begins at its first row (review 1184f67 F02-4, F02-5).
let read = 1 // the page on the screen
async function turn(p: number) {
  page.value = p; open.value = null
  await load()
  if (page.value === p && error.value) { page.value = read; return }
  top.value?.scrollIntoView({ block: 'start' })
}
const settleOrders = ref<Record<number, BillOrder[]>>({})
// the merchant's balance with the platform, per currency: nothing in it yet reads as 0 of the store's money
const balanceRows = computed(() => sum.value?.balances?.length ? sum.value.balances
  : [{ merchant_id: 0, currency: sum.value?.currency ?? '', balance: 0, coupon_in: 0, paid_out: 0, to_fee: 0 }])

function choose(p: Preset) {
  const d = today.value
  preset.value = p
  if (p === 'today') { from.value = to.value = d }
  else if (p === 'yesterday') { from.value = to.value = addDays(d, -1) }
  else if (p === 'week') { from.value = addDays(d, -6); to.value = d }
  else if (p === 'month') { from.value = monthStart(d); to.value = d }
  else if (p === 'last_month') { from.value = addMonths(d, -1); to.value = monthEnd(addMonths(d, -1)) }
}
// one brand, or every brand together (docs/MULTI_BRAND_DESIGN.md §12)
const { pick: brandPick } = useBrandPick('bills', brandsHere, true)
const bq = () => brandPick.value ? `&brand=${brandPick.value}` : ''
// only the last read counts: an answer for the period picked before does not
// land under the period picked now (review 58fcf7d M15)
const reads = latest()
async function load() {
  if (!from.value || !to.value || from.value > to.value) return
  const fresh = reads.next()
  error.value = ''
  const q = `from=${from.value}&to=${to.value}` + bq()
  try {
    // the store's days: read again only when they are other days (the
    // summary says its time zone too, review 5b80f72 F03-14)
    const onZone = (zone: string | undefined) => {
      if (!zone || zone === tz.value) return false
      tz.value = zone
      if (preset.value === 'custom') return false
      choose(preset.value)
      return `from=${from.value}&to=${to.value}` + bq() !== q
    }
    if (tab.value === 'orders') {
      const l = await get<BillList>(`/merchant/branches/${bid}/bills?${q}&filter=${filter.value}&page=${page.value}`)
      if (!fresh() || onZone(l.timezone)) return
      list.value = l
      read = page.value
      // the last page went while it was looked at (its orders are of another day now)
      if (page.value > pages.value) { page.value = pages.value; return load() }
    } else {
      const s = await get<BillSummary>(`/merchant/branches/${bid}/bills/summary?${q}`)
      if (!fresh() || onZone(s.timezone)) return
      sum.value = s
    }
  } catch (e) { if (fresh()) error.value = (e as Error).message }
}
choose('month') // before the watch below, which would read it a second time
onMounted(() => { void load() })
watch([from, to, filter, tab, brandPick], () => { page.value = 1; open.value = null; void load() })

const cur = computed(() => list.value?.currency ?? sum.value?.currency ?? session.user?.roles.find(r => r.branch_id === bid)?.currency ?? 'PHP')
const count = (n: number) => n.toLocaleString(intlTag())
const m = (v: number) => v ? money(v, cur.value) : '—'
const off = (v: number) => v ? '−' + money(v, cur.value) : '—'
const exportHref = computed(() => `/api/v1/merchant/branches/${bid}/bills?from=${from.value}&to=${to.value}&filter=${filter.value}${bq()}&format=xlsx&lang=${locale.value}`)
const storeCoupons = (o: BillOrder) => o.store_free + o.store_threshold
// a delivery platform's own discount has a column only when some order of the period has one
const hasDP = computed(() => !!list.value?.sum.delivery_platform || !!list.value?.orders.some(o => o.delivery_platform))
// the platform's fee has a column once an order of the period owes one
// (docs/PLATFORM_FEE_DESIGN.md §4.6); the amounts are the server's (FW10)
const hasFee = computed(() => !!list.value?.sum.platform_fee || !!list.value?.orders.some(o => o.platform_fee))
const cols = computed(() => 11 + (hasDP.value ? 1 : 0) + (hasFee.value ? 1 : 0))
const totalOff = computed(() => sum.value ? sum.value.kinds.reduce((s, k) => s + k.amount, 0) : 0)
const rate = computed(() => sum.value?.repurchase.issued ? Math.round(sum.value.repurchase.used * 100 / sum.value.repurchase.issued) : 0)
const FILTERS = ['', 'coupon', 'none', 'promotion', 'dish_promotion', 'store_free', 'store_threshold', 'store_delivery', 'platform_free']
const filterName = (f: string) => f === '' ? t('bl.f.all') : f === 'coupon' || f === 'none' ? t('bl.f.' + f) : kindName(f as 'promotion')
// what was taken out of the balance before the ones listed
const adding = ref(false)
async function earlier() {
  const s = sum.value, last = s?.withdrawals?.[s.withdrawals.length - 1]
  if (!s || !last || adding.value) return
  adding.value = true; error.value = ''
  try {
    const r = await get<{ withdrawals: MerchantWithdrawal[]; more: boolean }>(`/merchant/branches/${bid}/bills/withdrawals?before=${last.id}`)
    s.withdrawals = [...(s.withdrawals ?? []), ...r.withdrawals]; s.withdrawals_more = r.more
  } catch (e) { error.value = (e as Error).message } finally { adding.value = false }
}
async function showSettlement(id: number) {
  if (settleOrders.value[id]) { delete settleOrders.value[id]; return }
  try { settleOrders.value[id] = (await get<{ orders: BillOrder[] }>(`/merchant/branches/${bid}/settlements/${id}/orders?${bq().slice(1)}`)).orders }
  catch (e) { error.value = (e as Error).message }
}
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page bills">
    <div class="ox-head">
      <div><h1>{{ t('bl.nav') }}</h1><p class="ox-sub">{{ t('ox.bl.sub') }}</p></div>
      <div class="ox-acts"><a data-help="bill-export" v-if="tab === 'orders'" class="btn" data-testid="bill-export" :href="exportHref" download>{{ t('bl.export') }}</a></div>
    </div>
    <div class="ox-tabs" role="tablist">
      <button type="button" role="tab" :class="{ on: tab === 'orders' }" data-testid="bill-tab-orders" @click="setTab('orders')">{{ t('bl.tab_orders') }}</button>
      <button type="button" role="tab" :class="{ on: tab === 'summary' }" data-testid="bill-tab-summary" @click="setTab('summary')">{{ t('bl.tab_sum') }}</button>
    </div>
    <div class="ox-tools ox-chips periods" style="margin:0">
      <button v-for="p in (['today', 'yesterday', 'week', 'month', 'last_month', 'custom'] as Preset[])" :key="p" :class="{ on: preset === p }"
        :data-preset="p" @click="p === 'custom' ? preset = 'custom' : choose(p)">{{ t('bl.p.' + p) }}</button>
      <span v-if="preset === 'custom'" class="custom"><input v-model="from" type="date" :max="to"> ~ <input v-model="to" type="date" :min="from" :max="today"></span>
      <select v-if="tab === 'orders'" v-model="filter" data-testid="bill-filter" class="filter">
        <option v-for="f in FILTERS" :key="f" :value="f">{{ filterName(f) }}</option></select>
    </div>
    <div v-if="multiBrand()" class="ox-tools" style="margin:0"><BrandSeg v-model="brandPick" :brands="brandsHere()" all data-testid="bill-brand" /></div>
    <div v-if="error" class="banner bad">{{ error }}</div>

    <template v-if="tab === 'orders' && list">
      <div ref="top" class="ox-panel">
      <p class="muted small" style="margin:0 0 10px">{{ t('bl.hint') }}</p>
      <div class="ox-scroll">
        <table class="data bill" data-testid="bill-table">
          <thead><tr><th>{{ t('bl.no') }}</th><th>{{ t('bl.type') }}</th><th class="r">{{ t('bl.food') }}</th><th class="r">{{ t('bl.fee') }}</th>
            <th class="r">{{ t('bl.promo') }}</th><th class="r">{{ t('bl.store_coupon') }}</th><th class="r">{{ t('bl.fee_coupon') }}</th>
            <th class="r">{{ t('bl.platform') }}</th><th v-if="hasDP" class="r" data-testid="bill-dp-col">{{ t('bl.dp') }}</th><th class="r">{{ t('bl.paid') }}</th><th class="r">{{ t('bl.takings') }}</th><th v-if="hasFee" class="r" data-testid="bill-fee-col">{{ t('fw.bl.col') }}</th><th>{{ t('bl.state') }}</th></tr></thead>
          <tbody>
            <tr v-if="list.count" class="sum" data-testid="bill-sum">
              <td colspan="2"><b>{{ t('bl.sum', { n: count(list.done) }) }}</b></td>
              <td class="r">{{ m(list.sum.food) }}</td><td class="r">{{ m(list.sum.delivery_fee) }}</td>
              <td class="r neg">{{ off(list.sum.promotion + (list.sum.dish_promotion ?? 0)) }}</td><td class="r neg">{{ off(storeCoupons(list.sum)) }}</td><td class="r neg">{{ off(list.sum.store_delivery) }}</td>
              <td class="r plat">{{ list.sum.platform_free ? '+' + money(list.sum.platform_free, cur) : '—' }}</td>
              <td v-if="hasDP" class="r plat">{{ list.sum.delivery_platform ? '+' + money(list.sum.delivery_platform, cur) : '—' }}</td>
              <td class="r">{{ money(list.sum.paid, cur) }}</td><td class="r"><b>{{ money(list.sum.takings, cur) }}</b></td>
              <td v-if="hasFee" class="r" data-testid="bill-fee-sum">{{ money(list.sum.platform_fee ?? 0, cur) }}</td><td></td>
            </tr>
            <template v-for="o in list.orders" :key="o.id">
              <tr :class="{ off: o.state !== 'completed', has: o.discounts.length, opened: open === o.id }" data-testid="bill-row" :data-order="o.id"
                @click="o.discounts.length && (open = open === o.id ? null : o.id)">
                <td><BrandTag v-if="!brandPick" :name="brandById(o.brand_id)?.name" :color="brandById(o.brand_id)?.color" /> <b class="ox-code">{{ o.public_no }}</b><div class="small muted">{{ dayOf(o.at ?? o.created_at, tz).slice(5) }} {{ clock(o.at ?? o.created_at, tz) }}</div></td>
                <td>{{ t('bl.' + o.service_type) }}</td>
                <td class="r">{{ m(o.food) }}</td><td class="r">{{ m(o.delivery_fee) }}</td>
                <td class="r neg">{{ off(o.promotion + (o.dish_promotion ?? 0)) }}</td><td class="r neg">{{ off(storeCoupons(o)) }}</td><td class="r neg">{{ off(o.store_delivery) }}</td>
                <td class="r plat">{{ o.platform_free ? '+' + money(o.platform_free, cur) : '—' }}</td>
                <td v-if="hasDP" class="r plat">{{ o.delivery_platform ? '+' + money(o.delivery_platform, cur) : '—' }}</td>
                <td class="r">{{ o.state === 'completed' ? money(o.paid, cur) : money(0, cur) }}</td>
                <td class="r"><b>{{ o.state === 'completed' ? money(o.takings, cur) : money(0, cur) }}</b></td>
                <td v-if="hasFee" class="r" data-testid="bill-fee">{{ o.platform_fee ? money(o.platform_fee, cur) : '—' }}</td>
                <td><span class="tag ox-pill" :class="{ ok: o.state === 'completed' }">{{ t('bl.st.' + o.state) }}</span>
                  <span v-if="o.discounts.length" class="chev">{{ open === o.id ? '▾' : '▸' }}</span></td>
              </tr>
              <tr v-if="open === o.id" class="detail" data-testid="bill-detail"><td :colspan="cols">
                <div v-for="(d, i) in o.discounts" :key="i" class="dline">
                  <span class="badge" :class="d.kind">{{ kindName(d.kind) }}</span>
                  <span>{{ discountLabel(d) }}</span>
                  <span v-if="d.coupon_id" class="muted small">{{ t('bl.coupon_no', { id: d.coupon_id }) }}</span>
                  <span v-if="d.source" class="muted small">{{ sourceName(d.source) }}</span>
                  <span class="muted small">{{ t('bl.who.' + d.funded_by) }}</span>
                  <b class="amt">−{{ money(d.amount, cur) }}</b>
                </div>
              </td></tr>
            </template>
            <tr v-if="!list.orders.length"><td :colspan="cols" class="ox-empty">{{ t('bl.none') }}</td></tr>
          </tbody>
        </table>
      </div>
      <div v-if="list.count" class="billfoot">
        <span class="small muted" data-testid="bill-range">{{ t('bl.range', { a: count((list.page - 1) * list.size + 1), b: count((list.page - 1) * list.size + list.shown), n: count(list.count) }) }}</span>
        <OxPager :page="page" :pages="pages" testid="bill-pager" @go="turn" />
      </div>
      </div>
    </template>

    <template v-if="tab === 'summary' && sum">
      <div class="ox-stats" data-testid="bill-cards">
        <div class="ox-stat"><span class="l">{{ t('bl.c.orders') }}</span><b class="v">{{ sum.orders }}</b><small v-if="sum.cancelled" class="s">{{ t('bl.c.cancelled', { n: sum.cancelled }) }}</small>
          <small v-if="(sum.by_kind?.length ?? 0) > 1" class="s" data-testid="bill-by-kind">{{ sum.by_kind!.map(k => t('bl.ok.' + k.kind, { n: k.orders, v: money(k.paid, cur) })).join(' · ') }}</small></div>
        <div class="ox-stat"><span class="l">{{ t('bl.c.food') }}</span><b class="v">{{ money(sum.food, cur) }}</b></div>
        <div class="ox-stat"><span class="l">{{ t('bl.c.discount') }}</span><b class="v">{{ money(sum.merchant_discount + sum.platform_discount + (sum.delivery_platform ?? 0), cur) }}</b>
          <small class="s">{{ t('bl.c.discount_sub', { m: money(sum.merchant_discount, cur), p: money(sum.platform_discount, cur) }) }}</small></div>
        <div class="ox-stat"><span class="l">{{ t('bl.c.paid') }}</span><b class="v">{{ money(sum.paid, cur) }}</b></div>
        <div class="ox-stat"><span class="l">{{ t('bl.c.due') }}</span><b class="v plat">{{ money(sum.platform_discount, cur) }}</b></div>
        <div v-if="sum.delivery_platform" class="ox-stat" data-testid="bl-dp"><span class="l">{{ t('bl.dp') }}</span><b class="v">{{ money(sum.delivery_platform, cur) }}</b></div>
        <div class="ox-stat"><span class="l">{{ t('bl.c.takings') }}</span><b class="v ok">{{ money(sum.takings, cur) }}</b></div>
        <div v-if="sum.refunded" class="ox-stat" data-testid="bl-refunded"><span class="l">{{ t('bl.c.refunded') }}</span><b class="v neg">-{{ money(sum.refunded, cur) }}</b>
          <small class="s">{{ t('bl.c.refunded_sub') }}</small>
          <small v-if="sum.refunded_to_credit" class="s">{{ t('rc.c.to_credit', { v: money(sum.refunded_to_credit, cur) }) }}</small></div>
        <div v-if="sum.paid_by_credit" class="ox-stat" data-testid="bl-paid-credit"><span class="l">{{ t('bl.c.paid_credit') }}</span><b class="v">{{ money(sum.paid_by_credit, cur) }}</b>
          <small class="s">{{ t('bl.c.paid_credit_sub') }}</small>
          <small v-if="sum.stored_principal || sum.stored_bonus" class="s" data-testid="bl-stored">{{ t('sv.bl.stored') }}: {{ t('sv.bl.stored_s', { p: money(sum.stored_principal ?? 0, cur), b: money(sum.stored_bonus ?? 0, cur) }) }}</small></div>
        <div v-if="sum.stored_topups || sum.stored_given" class="ox-stat" data-testid="bl-stored-topups"><span class="l">{{ t('sv.bl.stored') }}</span><b class="v">{{ money(sum.stored_topups ?? 0, cur) }}</b>
          <small class="s">{{ t('sv.bl.topups', { p: money(sum.stored_topups ?? 0, cur), b: money(sum.stored_given ?? 0, cur) }) }}</small></div>
      </div>
      <div class="cols">
        <div class="ox-panel stack">
          <h2>{{ t('bl.kinds') }}</h2>
          <table class="data" data-testid="bill-kinds">
            <thead><tr><th>{{ t('bl.k.kind') }}</th><th>{{ t('bl.k.who') }}</th><th class="r">{{ t('bl.k.orders') }}</th><th class="r">{{ t('bl.k.amount') }}</th><th class="r">{{ t('bl.k.avg') }}</th></tr></thead>
            <tbody><tr v-for="k in sum.kinds" :key="k.kind" :data-kind="k.kind">
              <td><span class="badge" :class="k.kind">{{ kindName(k.kind) }}</span></td><td>{{ t('bl.who.' + k.funded_by) }}</td>
              <td class="r">{{ k.orders }}</td><td class="r">{{ m(k.amount) }}</td><td class="r">{{ k.orders ? money(Math.round(k.amount / k.orders), cur) : '—' }}</td>
            </tr></tbody>
            <tfoot><tr><td colspan="3"><b>{{ t('bl.k.total') }}</b></td><td class="r"><b>{{ money(totalOff, cur) }}</b></td><td></td></tr></tfoot>
          </table>
          <h2>{{ t('bl.rep') }}</h2>
          <p class="small" style="margin:0">{{ t('bl.rep_line', { issued: sum.repurchase.issued, used: sum.repurchase.used, rate, sales: money(sum.repurchase.sales, cur) }) }}</p>
        </div>
        <div class="ox-panel stack">
          <!-- what the platform owes the merchant for its coupons: its own book, never set against the platform fees by itself -->
          <template v-if="sum.balances">
            <h2>{{ t('mbal.title') }}</h2>
            <p class="muted small" style="margin:0">{{ t('mbal.hint') }}</p>
            <div v-for="b in balanceRows" :key="b.currency" class="settle" data-testid="bill-balance" :data-currency="b.currency">
              <div class="row between wrap" style="gap:6px"><span>{{ t('mbal.balance') }}</span><b class="mb-now" :class="{ owed: b.balance < 0 }" data-testid="bill-balance-now">{{ money(b.balance, b.currency) }}</b></div>
              <div class="small muted" data-testid="bill-balance-sums">{{ t('mbal.sums', { c: money(b.coupon_in, b.currency), p: money(b.paid_out, b.currency), f: money(b.to_fee, b.currency) }) }}</div>
              <div v-if="b.to_tg" class="small muted" data-testid="bill-balance-tg">{{ t('mbal.to_tg', { v: money(b.to_tg, b.currency) }) }}</div>
              <div v-if="b.taken_back" class="small muted" data-testid="bill-balance-back">{{ t('mbal.back', { b: money(b.taken_back, b.currency) }) }}</div>
              <div v-if="b.balance < 0" class="small owed" data-testid="bill-balance-owed">{{ t('mbal.neg', { v: money(-b.balance, b.currency) }) }}</div>
            </div>
            <div v-for="w in sum.withdrawals ?? []" :key="w.id" class="settle" data-testid="bill-withdrawal" :data-kind="w.kind" :data-status="w.status">
              <div class="row between wrap" style="gap:6px">
                <div>{{ dayOf(w.created_at, tz) }} · {{ t('mbal.k.' + w.kind) }} · <b :class="{ struck: w.status === 'revoked' }">{{ money(w.amount, w.currency) }}</b></div>
                <span v-if="w.status === 'revoked'" class="tag ox-pill">{{ t('mbal.revoked') }}</span>
                <span v-else-if="w.carried" class="tag ox-pill">{{ t('mbal.carried') }}</span>
              </div>
              <div v-if="w.kind === 'payout' && w.paid_on" class="small muted">{{ t('mbal.ref', { d: w.paid_on, ref: w.transfer_ref ?? '' }) }}</div>
              <div v-if="w.note" class="small muted">{{ t('mbal.note', { v: w.note }) }}</div>
              <div v-if="w.status === 'revoked' && w.revoke_note" class="small muted">{{ t('mbal.revoked_why', { v: w.revoke_note }) }}</div>
            </div>
            <div v-if="sum.withdrawals_more" class="row" style="justify-content:center"><button type="button" class="btn small" :disabled="adding" data-testid="bill-withdrawals-more" @click="earlier">{{ t('fw.more') }}</button></div>
          </template>
          <h2 :style="sum.balances ? 'margin-top:10px' : ''">{{ t('bl.settle') }}</h2>
          <p class="muted small" style="margin:0">{{ t('bl.settle_hint') }}</p>
          <div v-if="!sum.settlements.length" class="muted small">{{ t('bl.settle_none') }}</div>
          <div v-for="s in sum.settlements" :key="s.id" class="settle" data-testid="bill-settlement">
            <div><b>{{ s.month }}</b> · {{ s.orders }} · <b>{{ money(s.amount, s.currency) }}</b></div>
            <div v-if="s.part" class="small muted" data-testid="bill-settlement-part">{{ t('bl.settle_part') }}</div>
            <div class="row" style="gap:6px">
              <button class="btn small" @click="showSettlement(s.id)">{{ t('bl.view_orders') }}</button>
              <router-link class="btn small" to="/merchant/support">{{ t('bl.ask') }}</router-link>
            </div>
            <table v-if="settleOrders[s.id]" class="data small">
              <tbody><tr v-for="o in settleOrders[s.id]" :key="o.id"><td>{{ o.public_no }}</td><td>{{ dayOf(o.at ?? o.created_at, tz) }}</td>
                <td class="r">{{ money(o.platform_free, s.currency) }}</td></tr></tbody></table>
          </div>
        </div>
      </div>
      <div v-if="sum.days.length > 1" class="ox-panel ox-scroll">
        <table class="data">
          <thead><tr><th>{{ t('bl.day') }}</th><th class="r">{{ t('bl.c.orders') }}</th><th class="r">{{ t('bl.food') }}</th><th class="r">{{ t('bl.c.discount') }}</th>
            <th class="r">{{ t('bl.paid') }}</th><th class="r">{{ t('bl.takings') }}</th></tr></thead>
          <tbody><tr v-for="d in sum.days" :key="d.day"><td>{{ d.day }}</td><td class="r">{{ d.orders }}</td><td class="r">{{ money(d.food, cur) }}</td>
            <td class="r">{{ m(d.discount) }}</td><td class="r">{{ money(d.paid, cur) }}</td><td class="r">{{ money(d.takings, cur) }}</td></tr></tbody>
        </table>
      </div>
    </template>
  </div>
  </div>
</template>

<style scoped>
.bills .cols h2 { font-size: 17px; color: #2f1810; }
.ox-stat .v.ok { color: var(--ok, #2f7a2a); } .ox-stat .v.plat { color: #6d28d9; } .ox-stat .v.neg { color: #b8392a; }
.periods select { margin-inline-start: auto; }
.custom input { width: auto; }
.filter { width: auto; margin-inline-start: auto; }
.r { text-align: end; white-space: nowrap; font-variant-numeric: tabular-nums; }
.bill td, .bill th { white-space: nowrap; }
.bill tr.has { cursor: pointer; } .bill tr.off td { color: var(--muted); } .bill tr.opened td { background: #fff8f1; }
/* the sums of the whole period, on top of every page */
.bill tr.sum td { font-weight: 700; background: #fdf3e3; }
@media (max-width: 767px) { .bill tr.sum { background: #fdf3e3; border-radius: 10px; margin-bottom: 6px; } .bill tr.sum td { background: none; } }
.billfoot { display: flex; gap: 10px; align-items: center; justify-content: space-between; flex-wrap: wrap; margin-top: 12px; }
.neg { color: #b8392a; } .plat { color: #6d28d9; }
.mb-now { font-size: 18px; font-variant-numeric: tabular-nums; }
.owed { color: var(--bad, #b3261e); }
.struck { text-decoration: line-through; color: var(--muted); }
.chev { margin-inline-start: 6px; color: var(--muted); }
.detail td { background: #fffaf2; padding: 6px 12px 10px; }
.dline { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; padding: 3px 0; }
.dline .amt { margin-inline-start: auto; color: #b8392a; }
.badge { display: inline-block; font-size: 12px; border-radius: 5px; padding: 1px 7px; background: #fde7d8; color: #9a3412; white-space: nowrap; }
.badge.store_delivery { background: #fdf0d5; color: #92400e; } .badge.platform_free { background: #ede9fe; color: #5b21b6; }
.badge.promotion, .badge.dish_promotion { background: #e8eef7; color: #334e7a; }
.cards { display: grid; grid-template-columns: repeat(auto-fit, minmax(170px, 1fr)); gap: 10px; }
.cards .card { display: flex; flex-direction: column; gap: 2px; padding: 12px 14px; }
.cards span { font-size: 12.5px; color: var(--muted); } .cards b { font-size: 21px; font-variant-numeric: tabular-nums; } .cards small { font-size: 12px; color: var(--muted); }
.cards b.ok { color: var(--ok, #18794e); }
.cols { display: grid; gap: 14px; } @media (min-width: 900px) { .cols { grid-template-columns: minmax(0, 3fr) minmax(0, 2fr); align-items: start; } }
.cols h2 { margin: 0; }
.settle { border-top: 1px solid var(--line); padding-top: 8px; display: grid; gap: 6px; }
</style>

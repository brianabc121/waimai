<script setup lang="ts">
// The platform's 平台服务费 page (docs/PLATFORM_FEE_DESIGN.md §4.4, §4.12):
// what every merchant owes, the payments merchants sent in and the
// accounts they pay into, the rates, and every line of the fee books, with
// the platform's own changes to a merchant's (a receipt, taking off,
// correcting, paying back), the limits on what may be owed, and who is
// stopped or let through (§4.4, §4.8–§4.11). Every amount is the server's
// (FW10).
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, get, getKept, post } from '../../api'
import { amountMinor } from '../../amountText'
import { extend, locale, money, t } from '../../i18n'
import { latest, stableKey } from '../../retry'
import { FEE_LINE_KINDS, type FeeBook, type FeeLine, type FeeLineList, type FeeSummary, feeSourceName, ofOrder, rateText } from '../../fees'
import FeeStatements from '../FeeStatements.vue'
import KeptAt from '../KeptAt.vue'
import { clock, dayOf, fromInput } from '../staff/time'
import AdminFeeAccounts from './AdminFeeAccounts.vue'
import AdminFeeHand, { type FeeHandKind } from './AdminFeeHand.vue'
import AdminFeeLimits from './AdminFeeLimits.vue'
import AdminFeeLock from './AdminFeeLock.vue'
import { feeTime } from '../../feeLock'
import './feeLockStrings'
import AdminFeePayments from './AdminFeePayments.vue'
import AdminFeeSources from './AdminFeeSources.vue'
import './feePayStrings'
import { monitor } from './monitor'

extend({
  'ad.fee.hint': ['商城单和店铺链接单完成后按费率记平台服务费，商家先欠着，线下转账后在系统里提交、平台确认到账。欠到上限的商户只能查看，付清才恢复。这一页看每个商户欠多少、谁停用了，确认付款，设收款账户、费率和欠费上限，临时放行，查每一笔。',
    'Completed mall and store-link orders owe the platform a fee at the rate set here; the merchant owes it until it transfers the money and the platform confirms it arrived. A merchant that owes its limit can only look until it pays off. This page shows what each merchant owes and who is stopped, the payments to confirm, the accounts to pay into, the rates and the limits, letting a merchant through, and every line.'],
  'ad.fee.t.merchants': ['商户欠费', 'Merchants'], 'ad.fee.t.rates': ['费率和上限', 'Rates and limits'], 'ad.fee.t.lines': ['流水', 'Lines'],
  'ad.fee.t.sources': ['来源占比', 'Order sources'], 'ad.fee.export': ['导出 Excel', 'Export Excel'],
  'ad.fee.sum.month': ['本月平台服务费', 'Fees this month'], 'ad.fee.sum.owed': ['欠费合计', 'Owed in all'], 'ad.fee.sum.prepaid': ['预存合计', 'Paid ahead in all'],
  'ad.fee.sum.merchants': ['{n} 个商户', '{n} merchants'],
  'ad.fee.search': ['按商户名找', 'Find a merchant by name'], 'ad.fee.go': ['查找', 'Find'],
  'ad.fee.c.merchant': ['商户', 'Merchant'], 'ad.fee.c.stores': ['{n} 家门店', '{n} stores'], 'ad.fee.c.mall': ['本月商城单', 'Mall orders this month'],
  'ad.fee.c.web': ['本月店铺链接单', 'Store-link orders this month'], 'ad.fee.c.month': ['本月平台服务费', 'Fees this month'], 'ad.fee.c.due': ['现在欠', 'Owes now'],
  'ad.fee.c.n': ['{n} 笔 {v}', '{n}, {v}'], 'ad.fee.prepaid': ['预存 {v}', 'Paid ahead {v}'], 'ad.fee.own': ['单独费率', 'Own rate'], 'ad.fee.deleted': ['已删除', 'Deleted'],
  'ad.fee.other': ['其他来源 {v}', 'Other sources {v}'],
  'ad.fee.book': ['看账', 'Lines'], 'ad.fee.none': ['还没有商户有平台服务费', 'No merchant owes a platform fee yet'],
  'ad.fee.r.hint': ['找费率的顺序：商户单独设的 → 国家的 → 平台默认；同一层里算最后生效、还没到期的那条。商户的限时费率到期后，回到它自己之前的长期费率，没有才用国家或平台的。只对保存以后新下的单生效；涨价最早 {n} 天后生效，降价可以马上生效。费率只能加新的，不能改旧的。',
    'The rate for an order: the merchant\'s own, else its country\'s, else the platform\'s; of several, the one that began last and has not run out. When a merchant\'s rate runs out, its own lasting rate from before counts again; without one, its country\'s or the platform\'s. A rate counts for orders placed after it begins; a higher one begins {n} days from now at the earliest, a lower one may begin at once. Rates are only added, never rewritten.'],
  'ad.fee.r.now': ['现在的和即将生效的', 'Now and to come'], 'ad.fee.r.past': ['以前的（最近 100 条）', 'Past (latest 100)'],
  'ad.fee.r.scope': ['范围', 'For'], 'ad.fee.r.default': ['平台默认', 'Platform'], 'ad.fee.r.country': ['国家 {c}', 'Country {c}'], 'ad.fee.r.merchant': ['商户 {m}', 'Merchant {m}'],
  'ad.fee.r.kind': ['订单种类', 'Orders'], 'ad.fee.r.source': ['来源', 'Placed'], 'ad.fee.r.rate': ['费率', 'Rate'], 'ad.fee.r.cap': ['每单封顶', 'Cap an order'],
  'ad.fee.r.from': ['生效', 'From'], 'ad.fee.r.until': ['到期', 'Until'], 'ad.fee.r.note': ['备注', 'Note'], 'ad.fee.r.by': ['谁设的', 'By'], 'ad.fee.r.state': ['状态', 'State'],
  'ad.fee.r.back': ['回到上一层', 'Back to the wider rate'],
  'ad.fee.st.now': ['生效中', 'Counts now'], 'ad.fee.st.wait': ['限时的到期后再生效', 'Again once the timed one ends'], 'ad.fee.st.next': ['还没开始', 'To come'], 'ad.fee.st.over': ['已结束', 'Over'], 'ad.fee.st.off': ['已取消', 'Called off'],
  'ad.fee.r.cancel': ['取消', 'Call off'], 'ad.fee.r.cancel_ask': ['取消这条还没开始的费率？', 'Call off this rate before it begins?'],
  'ad.fee.r.add': ['设一个费率', 'Set a rate'],
  'ad.fee.f.scope': ['给谁', 'For'], 'ad.fee.f.country': ['国家代码（两位字母，如 PH）', 'Country code (two letters, like PH)'], 'ad.fee.f.merchant': ['商户编号', 'Merchant ID'],
  'ad.fee.f.kinds': ['订单种类', 'Kinds of order'], 'ad.fee.f.source': ['下单来源', 'Where placed'],
  'ad.fee.f.rate': ['费率 %（0 = 不收）', 'Rate % (0: none)'], 'ad.fee.f.back': ['不设费率：从生效时间起回到上一层的费率', 'No rate: the wider rate counts again from then on'],
  'ad.fee.f.cap': ['每单封顶（不填 = 不封顶）', 'Cap an order (empty: none)'], 'ad.fee.f.cap_cur': ['封顶的货币', 'Cap currency'],
  'ad.fee.f.from': ['生效时间（不填 = 马上；按马尼拉时间）', 'Begins (empty: now; Manila time)'], 'ad.fee.f.until': ['到期时间（只有商户单独的费率能设）', 'Runs out (a merchant\'s own rate only)'],
  'ad.fee.f.until_hint': ['到期后回到商户自己之前的长期费率；它没有单独的长期费率，就用国家或平台的。保存后会写明是多少。',
    'After that the merchant\'s own lasting rate from before counts again; without one, its country\'s or the platform\'s. Once saved, the page says which.'],
  'ad.fee.r.after': ['之后 {rate}（{whose}）', 'then {rate} ({whose})'],
  'ad.fee.r.after_merchant': ['商户自己的', 'its own'], 'ad.fee.r.after_country': ['国家的', 'its country\'s'], 'ad.fee.r.after_default': ['平台默认', 'the platform\'s'], 'ad.fee.r.after_none': ['没设费率，不收', 'none set: not charged'],
  'ad.fee.f.saved_after': ['已保存。{until} 到期，{after}', 'Saved. It runs out {until}, {after}'],
  'ad.fee.f.note': ['备注', 'Note'], 'ad.fee.f.save': ['保存', 'Save'], 'ad.fee.f.saved': ['已保存', 'Saved'],
  'ad.fee.f.bad_rate': ['费率填 0 到 100 之间的数', 'The rate is a number between 0 and 100'],
  'ad.fee.f.bad_cap': ['每单封顶只写数字，要大于 0，不带逗号和货币符号；不封顶就留空', 'The cap is digits only and above 0, with no comma or currency sign; leave it empty for none'],
  'ad.fee.l.kind': ['种类', 'Kind'], 'ad.fee.l.all': ['全部', 'All'], 'ad.fee.l.charge': ['记服务费', 'Charged'], 'ad.fee.l.return': ['退款退回', 'Given back'],
  'ad.fee.l.merchant': ['商户编号（不填 = 全部）', 'Merchant ID (empty: all)'], 'ad.fee.l.from': ['从', 'From'], 'ad.fee.l.to': ['到', 'To'],
  'ad.fee.l.day_hint': ['按日期筛要先填商户编号（按它的账本时区）；只填一边也可以', 'Days need a merchant ID (by its book\'s time zone); one of the two is enough'],
  'ad.fee.l.time': ['时间', 'Time'], 'ad.fee.l.store': ['门店', 'Store'], 'ad.fee.l.order': ['订单', 'Order'], 'ad.fee.l.base': ['计费金额', 'Charged on'],
  'ad.fee.l.amount': ['金额', 'Amount'], 'ad.fee.l.after': ['记完后欠', 'Owed after'], 'ad.fee.l.none': ['没有流水', 'No lines'], 'ad.fee.l.nobody': ['没有编号是 {n} 的商户', 'No merchant has the ID {n}'], 'ad.fee.l.more': ['加载更多', 'Load more'],
})

interface AdminFeeRow {
  merchant_id: number; merchant_name: string; deleted: boolean; stores: number; country: string; currency: string; due: number; month_fee: number
  mall_orders: number; mall_fee: number; web_orders: number; web_fee: number; other_fee: number; own_rate: boolean
  // the limit (none: no limit set), whether it is the merchant's own, the reminder reached, stopped, let through
  limit?: number; own_limit?: boolean; level: number; locked: boolean; pass_until?: string; oldest_at?: string
}
interface AdminFeeTotal { currency: string; merchants: number; month_fee: number; owed: number; prepaid: number }
interface FeeRate {
  id: number; scope: 'default' | 'country' | 'merchant'; country?: string; merchant_id?: number; merchant_name?: string; kind: string; source: string
  rate_bp: number | null; cap: number; cap_currency?: string; starts_at: string; ends_at?: string; note: string; by: string; created_at: string
  state: 'now' | 'wait' | 'next' | 'over' | 'off'
  // what counts once a rate with an end runs out, and whose it is
  after_bp?: number; after_scope?: '' | 'merchant' | 'country' | 'default'
}

const route = useRoute(), router = useRouter()
const TABS = ['merchants', 'payments', 'accounts', 'rates', 'lines', 'sources'] as const
type Tab = typeof TABS[number]
const tab = computed<Tab>(() => TABS.find(k => k === route.query.tab) ?? 'merchants')
const setTab = (k: Tab, more: Record<string, string> = {}) => router.replace({ query: k === 'merchants' ? {} : { tab: k, ...more } })
const error = ref(''), notice = ref('')
// the platform's own clock for days and for "begins": Manila, where it works
const TZ = 'Asia/Manila'
const when = (iso: string) => `${dayOf(iso, TZ)} ${clock(iso, TZ)}`
const signed = (v: number, cur: string) => (v < 0 ? '−' : '') + money(Math.abs(v), cur)

// ---- merchants ----
const rows = ref<AdminFeeRow[]>([]), totals = ref<AdminFeeTotal[]>([])
// of all merchants, whatever was searched for: how many are stopped, how many others reached a reminder
const stopped = ref(0), near = ref(0)
// q: what is typed; found: what the list was read with, and the file is of
const q = ref(''), found = ref('')
const merchantReads = latest()
const merchantsAt = ref(''), busy = ref(false)
type MerchantsRead = { rows: AdminFeeRow[]; totals: AdminFeeTotal[]; stopped: number; near: number }
async function loadMerchants(fresh: boolean) {
  const mine = merchantReads.next(), name = q.value.trim()
  const { data: r, at } = await getKept<MerchantsRead>('/admin/fees/merchants' + (name ? `?q=${encodeURIComponent(name)}` : ''), fresh)
    .catch(e => { if (mine()) throw e; return { data: null, at: '' } }) // one searched for before, not read: the page is of the next (review bea0966 F18+F19-8)
  if (!mine() || !r) return
  merchantsAt.value = at; rows.value = r.rows; totals.value = r.totals; stopped.value = r.stopped; near.value = r.near; found.value = name
}
// the lists as files: what the page lists now, as it is filtered (§13.4)
const xlsx = () => `format=xlsx&lang=${locale.value}`
const merchantsFile = computed(() => `/api/v1/admin/fees/merchants?${xlsx()}` + (found.value ? `&q=${encodeURIComponent(found.value)}` : ''))
const book = ref<FeeSummary | null>(null)
function openLines(r: AdminFeeRow) { setTab('lines', { merchant: String(r.merchant_id), currency: r.currency }) }
// the platform's own change to the merchant whose book is open, and its months
const hand = ref<{ what: FeeHandKind; book: FeeBook } | null>(null)
const handKeys = stableKey()
const months = ref('')
const lineKind = (k: string) => t('ad.fee.l.' + (k === 'fee_charge' ? 'charge' : k === 'fee_return' ? 'return' : k))
async function handDone() {
  hand.value = null; notice.value = t('ad.fee.h.done')
  try { await loadLines() } catch (e) { error.value = (e as Error).message }
}
// put away after a try whose answer was lost: what is owed is read again, so
// that the person sees whether it was booked
async function handClosed(unsure: boolean) {
  hand.value = null
  if (unsure) try { await loadLines() } catch (e) { error.value = (e as Error).message }
}

// ---- rates ----
const rates = ref<FeeRate[]>([]), past = ref<FeeRate[]>([]), raiseDays = ref(7)
async function loadRates() {
  const r = await get<{ rates: FeeRate[]; past: FeeRate[]; raise_days: number }>('/admin/fees/rates')
  rates.value = r.rates; past.value = r.past; raiseDays.value = r.raise_days
}
// what counts once a rate with an end runs out (decision of 2026-12-25: the
// merchant's own lasting rate, not the platform's)
const afterText = (r: FeeRate) => !r.ends_at ? '' : t('ad.fee.r.after', { rate: rateText(r.after_bp ?? 0), whose: t('ad.fee.r.after_' + (r.after_scope || 'none')) })
const scopeName = (r: FeeRate) => r.scope === 'default' ? t('ad.fee.r.default') : r.scope === 'country' ? t('ad.fee.r.country', { c: r.country ?? '' })
  : t('ad.fee.r.merchant', { m: `${r.merchant_name} #${r.merchant_id}` })
const SOURCES = ['mall', 'web', 'dine_in', 'staff', 'walk_in', 'platform'], KINDS = ['goods', 'service', 'parcel']
const f = reactive({ scope: 'default' as FeeRate['scope'], country: '', merchant: '', kinds: [...KINDS], source: 'mall', rate: '', back: false,
  cap: '', capCur: '', from: '', until: '', note: '' })
// "no rate: back to the wider one" is not there for the platform's own rate:
// left ticked, it held the rate's box shut with nothing to say why (review
// d70f746 F18-21)
watch(() => f.scope, s => { if (s === 'default') f.back = false })
const saving = ref(false)
const keys = stableKey()
async function saveRate() {
  if (saving.value) return
  error.value = ''; notice.value = ''
  const pct = Number(f.rate)
  if (!f.back && (f.rate.trim() === '' || !isFinite(pct) || pct < 0 || pct > 100)) { error.value = t('ad.fee.f.bad_rate'); return }
  const body: Record<string, unknown> = { scope: f.scope, kinds: f.kinds, source: f.source, note: f.note.trim(),
    rate_bp: f.back ? null : Math.round(pct * 100) }
  if (f.scope === 'country') body.country = f.country.trim().toUpperCase()
  if (f.scope === 'merchant') body.merchant_id = Number(f.merchant) || 0
  if (!f.back && f.cap.trim() !== '') {
    // only an empty box is no cap (review d70f746 F18-2)
    const cap = amountMinor(f.cap)
    if (!cap) { error.value = t('ad.fee.f.bad_cap'); return }
    body.cap = cap; body.cap_currency = f.capCur.trim().toUpperCase()
  }
  if (f.from) body.starts_at = fromInput(f.from, TZ)
  if (f.until && f.scope === 'merchant' && !f.back) body.ends_at = fromInput(f.until, TZ)
  saving.value = true
  try {
    const out = await post<{ rates: FeeRate[] }>('/admin/fees/rates', body, { 'Idempotency-Key': keys.for(body) })
    keys.done(); f.rate = ''; f.cap = ''; f.from = ''; f.until = ''; f.note = ''; f.back = false
    notice.value = savedText(out.rates)
    await loadRates()
  } catch (e) { error.value = (e as Error).message } finally { saving.value = false }
}
// one with an end says what follows it: the kinds of order may differ, each its own line
function savedText(saved: FeeRate[]) {
  const said = saved.filter(r => r.ends_at).map(r => t('ad.fee.f.saved_after', { until: when(r.ends_at!), after: afterText(r) }))
  return [...new Set(said)].join('\n') || t('ad.fee.f.saved')
}
async function cancelRate(r: FeeRate) {
  if (!confirm(t('ad.fee.r.cancel_ask'))) return
  error.value = ''
  try { await post(`/admin/fees/rates/${r.id}/cancel`); await loadRates() } catch (e) { error.value = (e as Error).message }
}

// ---- lines ----
const lines = ref<FeeLine[]>([]), more = ref(false)
// lf: the form; asked: what the lists on the page were read with. The two
// differ while something is typed and not looked for yet.
const lf = reactive({ merchant: '', currency: '', kind: '', from: '', to: '' })
const asked = reactive({ ...lf })
const lineQuery = (before = 0) => {
  const p = new URLSearchParams()
  if (Number(asked.merchant) > 0) p.set('merchant_id', String(Number(asked.merchant)))
  if (asked.currency) p.set('currency', asked.currency)
  if (asked.kind) p.set('kind', asked.kind)
  // one of the days alone counts too: from it on, or up to it
  if (Number(asked.merchant) > 0) { if (asked.from) p.set('from', asked.from); if (asked.to) p.set('to', asked.to) }
  if (before) p.set('before', String(before))
  const s = p.toString()
  return '/admin/fees/lines' + (s ? '?' + s : '')
}
const linesFile = computed(() => { const u = lineQuery(); return `/api/v1${u}${u.includes('?') ? '&' : '?'}${xlsx()}` })
const reads = latest()
// one page at a time: pressed twice, the same page went in twice (review
// d70f746 F18-15); while the list itself is read again it waits for that
const adding = ref(false), reading = ref(false)
// how often the lists were read: the months under the book are read again with them
const read = ref(0)
// what the lines shown were asked by: when others could not be read, "more"
// put them under these (review bea0966 F18+F19-5)
let linesOf = ''
// of every merchant the currencies are the platform's: read here too, when
// the page was opened on this tab (review bea0966 F18+F19-7)
async function readCurrencies() {
  const r = await getKept<MerchantsRead>('/admin/fees/merchants').catch(() => null)
  if (r && !totals.value.length) totals.value = r.data.totals
}
// The lines and the book are of one merchant and arrive together. The book
// of the one looked at before goes first: it stayed when the new number was
// nobody's, with its buttons still working (review d70f746 F18-4).
async function loadLines() {
  const mine = reads.next(), m = Number(asked.merchant) > 0 ? Number(asked.merchant) : 0
  if (book.value && book.value.merchant_id !== m) { book.value = null; lines.value = []; more.value = false; months.value = '' }
  reading.value = true
  if (!m && !totals.value.length) void readCurrencies()
  const by = lineQuery()
  let l: FeeLineList, b: FeeSummary | null
  try {
    [l, b] = await Promise.all([get<FeeLineList>(by), m ? get<FeeSummary>(`/admin/fees/merchants/${m}`) : null])
  } catch (e) {
    if (!mine()) return
    reading.value = false
    if (linesOf !== by) { lines.value = []; more.value = false }
    throw e
  }
  if (!mine()) return
  linesOf = by
  reading.value = false
  lines.value = l.lines; more.value = l.more; book.value = b; read.value++
  // the months open were of a currency this merchant has no book in: they read
  // "no statements yet" (review d70f746 F18-29)
  if (!b?.books.some(x => x.currency === months.value)) months.value = ''
}
async function moreLines() {
  if (!lines.value.length || adding.value || reading.value) return
  error.value = ''; adding.value = true
  const mine = reads.next()
  try {
    const l = await get<FeeLineList>(lineQuery(lines.value[lines.value.length - 1].id))
    if (!mine()) return
    lines.value = [...lines.value, ...l.lines]; more.value = l.more
  } catch (e) { if (mine()) error.value = (e as Error).message } finally { adding.value = false }
}
// the currencies to pick one of: the merchant's own, all the platform has
// seen, and always the one picked. It came with "看账" and could be neither
// seen nor taken off (review d70f746 F18-11).
const currencies = computed(() => [...new Set([...(book.value?.books ?? totals.value).map(x => x.currency), ...(lf.currency ? [lf.currency] : [])])].sort())
// what the address asks for ("看账", a reload, back): true when it is not what is shown
function fromAddress(): boolean {
  const { merchant, currency } = route.query
  const m = typeof merchant === 'string' ? merchant : asked.merchant, c = typeof currency === 'string' ? currency : asked.currency
  if (m === asked.merchant && c === asked.currency) return false
  lf.merchant = asked.merchant = m; lf.currency = asked.currency = c
  return true
}
// 查找: by what is typed, never by the address, which is written to match
// (it won over the number just typed: review d70f746 F18-1). Another
// merchant's lines are of every currency again.
function find() {
  const m = Number(lf.merchant) > 0 ? String(Number(lf.merchant)) : ''
  if (m !== asked.merchant && lf.currency === asked.currency) lf.currency = ''
  Object.assign(asked, lf, { merchant: m })
  void setTab('lines', { ...(m ? { merchant: m } : {}), ...(asked.currency ? { currency: asked.currency } : {}) })
  void load()
}

const loads = latest()
async function load(fresh = false) {
  const mine = loads.next()
  error.value = ''; busy.value = true
  try {
    if (tab.value === 'merchants') await loadMerchants(fresh)
    else if (tab.value === 'rates') await loadRates()
    else if (tab.value === 'lines') await loadLines()
  } catch (e) {
    if (!mine()) return
    error.value = tab.value === 'lines' && e instanceof ApiError && e.status === 404 ? t('ad.fee.l.nobody', { n: asked.merchant }) : (e as Error).message
  }
  if (mine()) busy.value = false
}
onMounted(() => { fromAddress(); void load() })
watch([tab, () => route.query.merchant, () => route.query.currency], ([k], [was]) => {
  const other = k === 'lines' && fromAddress()
  if (k !== was || other) void load()
})
</script>

<template>
  <div class="adm-page" data-testid="admin-fees">
    <p class="muted small" style="margin:0">{{ t('ad.fee.hint') }}</p>
    <div class="subtabs" role="tablist">
      <button v-for="k in TABS" :key="k" type="button" role="tab" :class="{ on: tab === k }" :data-testid="'afee-tab-' + k"
        @click="setTab(k)">{{ t('ad.fee.t.' + k) }}<span v-if="k === 'payments' && monitor.feePayWaiting" class="badge" data-testid="afee-waiting">{{ monitor.feePayWaiting }}</span></button>
    </div>
    <div v-if="error" class="banner bad" data-testid="afee-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" style="white-space:pre-line" data-testid="afee-notice" @click="notice = ''">{{ notice }}</div>

    <template v-if="tab === 'merchants'">
      <div class="sums" data-testid="afee-totals">
        <div v-for="x in totals" :key="x.currency" class="card sum" :data-currency="x.currency">
          <div class="small muted">{{ x.currency }} · {{ t('ad.fee.sum.merchants', { n: x.merchants }) }}</div>
          <div class="row wrap" style="gap:18px">
            <div><div class="small muted">{{ t('ad.fee.sum.month') }}</div><b>{{ money(x.month_fee, x.currency) }}</b></div>
            <div><div class="small muted">{{ t('ad.fee.sum.owed') }}</div><b class="owe">{{ money(x.owed, x.currency) }}</b></div>
            <div v-if="x.prepaid"><div class="small muted">{{ t('ad.fee.sum.prepaid') }}</div><b>{{ money(x.prepaid, x.currency) }}</b></div>
          </div>
        </div>
      </div>
      <form class="row wrap" style="gap:6px;align-items:center" @submit.prevent="load()">
        <input v-model="q" :placeholder="t('ad.fee.search')" style="max-width:260px" data-testid="afee-q" />
        <button class="btn small">{{ t('ad.fee.go') }}</button>
        <span v-if="stopped" class="tag bad" data-testid="afee-stopped">{{ t('ad.fee.k.stopped', { n: stopped }) }}</span>
        <span v-if="near" class="tag warn" data-testid="afee-near">{{ t('ad.fee.k.near', { n: near }) }}</span>
        <span class="grow"></span>
        <KeptAt :at="merchantsAt" :busy="busy" @refresh="load(true)" />
        <a class="btn small" :href="merchantsFile" download data-testid="afee-merchants-file">{{ t('ad.fee.export') }}</a>
      </form>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="afee-merchants">
          <thead><tr><th>{{ t('ad.fee.c.merchant') }}</th><th class="r">{{ t('ad.fee.c.mall') }}</th><th class="r">{{ t('ad.fee.c.web') }}</th>
            <th class="r">{{ t('ad.fee.c.month') }}</th><th class="r">{{ t('ad.fee.c.due') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="r in rows" :key="r.merchant_id + r.currency" data-testid="afee-merchant" :data-merchant="r.merchant_id" :data-locked="r.locked || null">
              <td><b>{{ r.merchant_name }}</b> <span class="muted small">#{{ r.merchant_id }}</span>
                <!-- let through first: the book that stopped it says "stopped" all the while (review d70f746 F18-10) -->
                <span v-if="r.pass_until" class="tag warn" data-testid="afee-row-pass">{{ t('ad.fee.k.tag.pass', { time: feeTime(r.pass_until, TZ) }) }}</span>
                <span v-else-if="r.locked" class="tag bad" data-testid="afee-row-locked">{{ t('ad.fee.k.tag.locked') }}</span>
                <span v-else-if="r.level" class="tag warn" data-testid="afee-row-near">{{ t('ad.fee.k.tag.l' + r.level) }}</span>
                <span v-if="r.own_rate" class="tag" data-testid="afee-own">{{ t('ad.fee.own') }}</span><span v-if="r.deleted" class="tag">{{ t('ad.fee.deleted') }}</span>
                <div class="small muted">{{ r.country }} · {{ r.currency }} · {{ t('ad.fee.c.stores', { n: r.stores }) }}</div></td>
              <td class="r">{{ t('ad.fee.c.n', { n: r.mall_orders, v: money(r.mall_fee, r.currency) }) }}</td>
              <td class="r">{{ t('ad.fee.c.n', { n: r.web_orders, v: money(r.web_fee, r.currency) }) }}</td>
              <td class="r">{{ money(r.month_fee, r.currency) }}<div v-if="r.other_fee" class="small muted">{{ t('ad.fee.other', { v: signed(r.other_fee, r.currency) }) }}</div></td>
              <td class="r" data-testid="afee-due"><b v-if="r.due >= 0" :class="{ owe: r.due > 0 }">{{ money(r.due, r.currency) }}</b>
                <span v-else>{{ t('ad.fee.prepaid', { v: money(-r.due, r.currency) }) }}</span>
                <div class="small muted" data-testid="afee-row-limit">{{ r.limit != null ? t('ad.fee.k.limit_of', { v: money(r.limit, r.currency) }) : t('ad.fee.k.no_limit') }}<template v-if="r.own_limit"> · {{ t('ad.fee.k.tag.own') }}</template></div></td>
              <td class="r"><button class="btn small" data-testid="afee-open" @click="openLines(r)">{{ t('ad.fee.book') }}</button></td>
            </tr>
            <tr v-if="!rows.length"><td colspan="6" class="muted" style="text-align:center;padding:24px">{{ t('ad.fee.none') }}</td></tr>
          </tbody>
        </table>
      </div>
    </template>

    <AdminFeePayments v-if="tab === 'payments'" />
    <AdminFeeAccounts v-if="tab === 'accounts'" />
    <AdminFeeSources v-if="tab === 'sources'" />

    <template v-if="tab === 'rates'">
      <AdminFeeLimits />
      <p class="muted small" style="margin:0">{{ t('ad.fee.r.hint', { n: raiseDays }) }}</p>
      <div class="card stack">
        <h2>{{ t('ad.fee.r.add') }}</h2>
        <div class="grid">
          <label>{{ t('ad.fee.f.scope') }}
            <select v-model="f.scope" data-testid="afee-f-scope"><option value="default">{{ t('ad.fee.r.default') }}</option>
              <option value="country">{{ t('ad.fee.r.country', { c: '' }) }}</option><option value="merchant">{{ t('ad.fee.r.merchant', { m: '' }) }}</option></select></label>
          <label v-if="f.scope === 'country'">{{ t('ad.fee.f.country') }}<input v-model="f.country" maxlength="2" data-testid="afee-f-country" /></label>
          <label v-if="f.scope === 'merchant'">{{ t('ad.fee.f.merchant') }}<input v-model="f.merchant" inputmode="numeric" data-testid="afee-f-merchant" /></label>
          <label>{{ t('ad.fee.f.source') }}
            <select v-model="f.source" data-testid="afee-f-source"><option v-for="s in SOURCES" :key="s" :value="s">{{ feeSourceName(s) }}</option></select></label>
          <div><div class="lbl">{{ t('ad.fee.f.kinds') }}</div>
            <label v-for="k in KINDS" :key="k" class="chk"><input v-model="f.kinds" type="checkbox" :value="k" :data-testid="'afee-f-kind-' + k" /> {{ t('fw.kind.' + k) }}</label></div>
          <label>{{ t('ad.fee.f.rate') }}<input v-model="f.rate" inputmode="decimal" :disabled="f.back" data-testid="afee-f-rate" /></label>
          <label v-if="f.scope !== 'default'" class="chk wide"><input v-model="f.back" type="checkbox" data-testid="afee-f-back" /> {{ t('ad.fee.f.back') }}</label>
          <label>{{ t('ad.fee.f.cap') }}<input v-model="f.cap" inputmode="decimal" :disabled="f.back" data-testid="afee-f-cap" /></label>
          <label v-if="f.cap.trim() !== ''">{{ t('ad.fee.f.cap_cur') }}<input v-model="f.capCur" maxlength="3" placeholder="PHP" data-testid="afee-f-capcur" /></label>
          <label>{{ t('ad.fee.f.from') }}<input v-model="f.from" type="datetime-local" data-testid="afee-f-from" /></label>
          <label v-if="f.scope === 'merchant' && !f.back">{{ t('ad.fee.f.until') }}<input v-model="f.until" type="datetime-local" data-testid="afee-f-until" /><span class="small" data-testid="afee-f-until-hint">{{ t('ad.fee.f.until_hint') }}</span></label>
          <label class="wide">{{ t('ad.fee.f.note') }}<input v-model="f.note" maxlength="200" data-testid="afee-f-note" /></label>
        </div>
        <div><button class="btn primary" :disabled="saving || !f.kinds.length" data-testid="afee-f-save" @click="saveRate">{{ t('ad.fee.f.save') }}</button></div>
      </div>
      <div v-for="(list, i) in [rates, past]" :key="i" class="card" style="padding:0;overflow:auto">
        <h2 style="padding:12px 14px 0">{{ i === 0 ? t('ad.fee.r.now') : t('ad.fee.r.past') }}</h2>
        <table class="data" :data-testid="i === 0 ? 'afee-rates' : 'afee-rates-past'">
          <thead><tr><th>{{ t('ad.fee.r.scope') }}</th><th>{{ t('ad.fee.r.source') }}</th><th>{{ t('ad.fee.r.kind') }}</th><th class="r">{{ t('ad.fee.r.rate') }}</th>
            <th class="r">{{ t('ad.fee.r.cap') }}</th><th>{{ t('ad.fee.r.from') }}</th><th>{{ t('ad.fee.r.until') }}</th><th>{{ t('ad.fee.r.note') }}</th>
            <th>{{ t('ad.fee.r.by') }}</th><th>{{ t('ad.fee.r.state') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="r in list" :key="r.id" data-testid="afee-rate" :data-state="r.state" :data-scope="r.scope">
              <td>{{ scopeName(r) }}</td><td>{{ feeSourceName(r.source) }}</td><td>{{ t('fw.kind.' + r.kind) }}</td>
              <td class="r"><b>{{ r.rate_bp == null ? t('ad.fee.r.back') : rateText(r.rate_bp) }}</b></td>
              <td class="r">{{ r.cap ? money(r.cap, r.cap_currency) : '—' }}</td>
              <td>{{ when(r.starts_at) }}</td><td>{{ r.ends_at ? when(r.ends_at) : '—' }}<div v-if="r.ends_at && r.state !== 'over' && r.state !== 'off'" class="small muted" data-testid="afee-rate-after">{{ afterText(r) }}</div></td><td>{{ r.note }}</td><td>{{ r.by }}</td>
              <td><span class="tag" :class="{ ok: r.state === 'now', warn: r.state === 'next' }">{{ t('ad.fee.st.' + r.state) }}</span></td>
              <td class="r"><button v-if="r.state === 'next'" class="btn small" data-testid="afee-rate-cancel" @click="cancelRate(r)">{{ t('ad.fee.r.cancel') }}</button></td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>

    <template v-if="tab === 'lines'">
      <form class="row wrap" style="gap:8px;align-items:flex-end" @submit.prevent="find">
        <label>{{ t('ad.fee.l.merchant') }}<input v-model="lf.merchant" inputmode="numeric" style="width:150px" data-testid="afee-l-merchant" /></label>
        <label>{{ t('ad.fee.l.kind') }}
          <select v-model="lf.kind" data-testid="afee-l-kind"><option value="">{{ t('ad.fee.l.all') }}</option>
            <option v-for="k in FEE_LINE_KINDS" :key="k" :value="k">{{ lineKind(k) }}</option></select></label>
        <label>{{ t('ad.fee.k.c.currency') }}
          <select v-model="lf.currency" data-testid="afee-l-currency"><option value="">{{ t('ad.fee.l.all') }}</option>
            <option v-for="c in currencies" :key="c" :value="c">{{ c }}</option></select></label>
        <label :title="t('ad.fee.l.day_hint')">{{ t('ad.fee.l.from') }}<input v-model="lf.from" type="date" data-testid="afee-l-from" :disabled="!(Number(lf.merchant) > 0)" /></label>
        <label :title="t('ad.fee.l.day_hint')">{{ t('ad.fee.l.to') }}<input v-model="lf.to" type="date" data-testid="afee-l-to" :disabled="!(Number(lf.merchant) > 0)" /></label>
        <button class="btn small primary" data-testid="afee-l-go">{{ t('ad.fee.go') }}</button>
        <a class="btn small" :href="linesFile" download data-testid="afee-lines-file">{{ t('ad.fee.export') }}</a>
      </form>
      <div v-if="book" class="card" data-testid="afee-book">
        <b>{{ book.merchant_name }}</b> <span class="muted small">#{{ book.merchant_id }} · {{ t('ad.fee.c.stores', { n: book.stores }) }} · {{ book.timezone }}</span>
        <div v-for="b in book.books" :key="b.currency" class="row wrap" style="gap:18px;margin-top:6px" :data-currency="b.currency">
          <span>{{ t('ad.fee.c.due') }} <b :class="{ owe: b.due > 0 }">{{ signed(b.due, b.currency) }}</b></span>
          <span>{{ t('ad.fee.c.month') }} <b>{{ money(b.month_fee, b.currency) }}</b></span>
          <span v-for="m in b.month" :key="m.source" class="muted small">{{ feeSourceName(m.source) }} {{ t('ad.fee.c.n', { n: m.orders, v: money(m.fee, b.currency) }) }}</span>
          <span v-if="b.waiting" class="tag warn" data-testid="afee-book-waiting">{{ t('ad.fee.p.st.submitted') }} {{ b.waiting }} · {{ money(b.waiting_amount, b.currency) }}</span>
          <span class="grow"></span>
          <span class="hands">
            <button v-for="w in (['receipt', 'waive', 'adjust', 'refund'] as FeeHandKind[])" :key="w" type="button" class="btn small" :data-testid="'afee-hand-' + w"
              @click="hand = { what: w, book: b }; notice = ''">{{ t('ad.fee.h.' + w) }}</button>
            <button type="button" class="btn small" :class="{ primary: months === b.currency }" data-testid="afee-months" @click="months = months === b.currency ? '' : b.currency">{{ t('ad.fee.h.statements') }}</button>
          </span>
        </div>
        <FeeStatements v-if="months" :key="months + ':' + book.merchant_id + ':' + read" :currency="months" :path="`/admin/fees/merchants/${book.merchant_id}/statements`" style="margin-top:10px" />
        <AdminFeeLock :summary="book" @changed="book = $event; notice = t('ad.fee.k.done')" />
      </div>
      <AdminFeeHand v-if="hand && book" :what="hand.what" :summary="book" :book="hand.book" :keys="handKeys" @close="handClosed" @done="handDone" />
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="afee-lines">
          <thead><tr><th>{{ t('ad.fee.l.time') }}</th><th>{{ t('ad.fee.c.merchant') }}</th><th>{{ t('ad.fee.l.store') }}</th><th>{{ t('ad.fee.l.order') }}</th>
            <th>{{ t('ad.fee.l.kind') }}</th><th>{{ t('ad.fee.r.source') }}</th><th class="r">{{ t('ad.fee.l.base') }}</th><th class="r">{{ t('ad.fee.r.rate') }}</th>
            <th class="r">{{ t('ad.fee.l.amount') }}</th><th class="r">{{ t('ad.fee.l.after') }}</th></tr></thead>
          <tbody>
            <tr v-for="l in lines" :key="l.id" data-testid="afee-line" :data-kind="l.kind">
              <td>{{ when(l.at) }}</td><td>{{ l.merchant_name }} <span class="muted small">#{{ l.merchant_id }}</span></td><td>{{ l.branch_name }}</td>
              <td><template v-if="ofOrder(l)">{{ l.public_no }}<div class="small muted">{{ l.order_no }}</div></template></td>
              <td>{{ lineKind(l.kind) }}<div v-if="l.note" class="small muted">{{ l.note }}</div></td>
              <template v-if="ofOrder(l)"><td>{{ feeSourceName(l.source) }}</td>
                <td class="r">{{ money(l.base, l.currency) }}</td><td class="r">{{ rateText(l.rate_bp) }}</td></template>
              <td v-else colspan="3"></td>
              <td class="r"><b>{{ signed(l.amount, l.currency) }}</b></td><td class="r">{{ signed(l.due_after, l.currency) }}</td>
            </tr>
            <tr v-if="!lines.length"><td colspan="10" class="muted" style="text-align:center;padding:24px">{{ t('ad.fee.l.none') }}</td></tr>
          </tbody>
        </table>
      </div>
      <div v-if="more" class="row" style="justify-content:center"><button class="btn" :disabled="adding || reading" data-testid="afee-l-more" @click="moreLines">{{ t('ad.fee.l.more') }}</button></div>
    </template>
  </div>
</template>

<style scoped>
.r { text-align: end; white-space: nowrap; font-variant-numeric: tabular-nums; }
.owe { color: var(--bad); }
.tag.bad { background: #b3261e; color: #fff; }
.hands .btn { margin-inline-start: 6px; }
.subtabs .badge { margin-inline-start: 6px; }
.sums { display: grid; grid-template-columns: repeat(auto-fit, minmax(260px, 1fr)); gap: 10px; }
.sum b { font-size: 19px; font-variant-numeric: tabular-nums; }
.grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: 10px 14px; align-items: end; }
.grid label, form label { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.grid .wide { grid-column: 1 / -1; }
.grid .chk, .chk { display: inline-flex; align-items: center; gap: 6px; margin-inline-end: 12px; color: inherit; font-size: 14px; }
.chk input { width: auto; }
.lbl { font-size: 13px; color: var(--muted); margin-bottom: 4px; }
h2 { margin: 0; font-size: 17px; }
</style>

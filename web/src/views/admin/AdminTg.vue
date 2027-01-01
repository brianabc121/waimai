<script setup lang="ts">
// The platform's page of the merchants' 推广金 (docs/MALL_ADS_DESIGN.md
// §9, §12, mockup 07; the first batch): every merchant's 推广金 and its
// record, writing money the platform got itself; the transfers merchants
// sent in, to confirm what arrived (only then it is booked, W76), send back
// with why, or take back a confirmation made by mistake; and the requests
// to be paid back, written once the money was sent. What was spent or sent
// back cannot be taken back (TG_REVOKE_SHORT). Moving money in out of a
// merchant balance is on the bills page, beside the balance. Every amount
// is the server's.
import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, blob, get, post } from '../../api'
import { exactMinor } from '../../amountText'
import { extend, has, money, t } from '../../i18n'
import { numberIn, pager } from '../../pager'
import { latest, openTurns, stableKey } from '../../retry'
import { type TgBoard, type TgLine, type TgRefund, type TgRefundList, type TgTopup, type TgTopupList, type TgWallet, tgSigned } from '../../tg'
import { clock, dayOf, fromInput } from '../staff/time'
import type { MerchantDetail } from './types'
import { loadTgWaiting, monitor } from './monitor'

// The back office is Chinese and English only.
extend({
  'ad.tg.hint': ['商户在商城竞价推广花的钱，单独一本账：先充后用、永远不欠；和商家余额、平台服务费互不自动抵，推广金也不能转去充服务费。充进来两条路：商户转账、这里确认到账才记；或者在“账单 → 商家余额”手动转去充推广金。',
    'What merchants spend on sponsored listings in the mall, kept in a book of its own: paid first, never owed, never set against the merchant balance or the platform fees, and never moved to the fees. It comes in two ways: a merchant\'s transfer, booked once it is confirmed here; or a move from the merchant balance by hand, on Bills → Merchant balances.'],
  'ad.tg.t.wallets': ['推广金', 'Ads credit'], 'ad.tg.t.topups': ['确认充值', 'Top-ups'], 'ad.tg.t.refunds': ['退回', 'Paybacks'],
  'ad.tg.search': ['搜商户名', 'Merchant name'], 'ad.tg.go': ['搜索', 'Search'], 'ad.tg.merchant_id': ['商户号', 'Merchant no.'],
  'ad.tg.c.merchant': ['商户', 'Merchant'], 'ad.tg.c.available': ['可用', 'Available'], 'ad.tg.c.paid_in': ['转账充进来', 'Paid in'],
  'ad.tg.c.from_mb': ['商家余额转来', 'From merchant balance'], 'ad.tg.c.spent': ['点击费', 'Clicks'], 'ad.tg.c.paid_back': ['退回', 'Paid back'],
  'ad.tg.none': ['还没有商户有推广金。', 'No merchant has ads credit yet.'],
  'ad.tg.lines': ['记录', 'Record'], 'ad.tg.receipt': ['记一笔收款', 'Write a receipt'],
  'ad.tg.l.time': ['时间', 'Time'], 'ad.tg.l.what': ['什么', 'What'], 'ad.tg.l.amount': ['金额', 'Amount'], 'ad.tg.l.after': ['账上', 'Balance'], 'ad.tg.l.by': ['操作人', 'By'],
  'ad.tg.l.none': ['还没有记录。', 'Nothing yet.'],
  'ad.tg.k.tg_pay': ['充值到账', 'Top-up'], 'ad.tg.k.tg_pay_revoke': ['撤销充值', 'Top-up taken back'], 'ad.tg.k.tg_from_mb': ['商家余额转入', 'From merchant balance'],
  'ad.tg.k.tg_from_mb_revoke': ['撤销商家余额转入', 'Move from balance taken back'], 'ad.tg.k.tg_refund': ['退回给商户', 'Paid back'], 'ad.tg.k.tg_refund_revoke': ['撤销退回', 'Payback taken back'],
  'ad.tg.k.tg_charge': ['点击费', 'Click fees'], 'ad.tg.k.tg_click_back': ['无效点击退回', 'Click given back'],
  'ad.tg.new': ['还没有推广金的商户：', 'A merchant with no credit yet:'], 'ad.tg.new_cur': ['币种', 'Currency'],
  'ad.tg.e.new': ['填商户号（数字）和三个字母的币种，像 PHP', 'Enter the merchant’s number and the currency’s three letters, like PHP'],
  'ad.tg.r.title': ['给 {m} 记一笔推广金收款', 'Write ads credit {m} paid the platform'],
  'ad.tg.r.hint': ['商户没在系统里提交、平台自己收到的（业务员收的现金、账户里找到的转账）。记了马上进推广金，记错了在“确认充值”里撤销。',
    'Money the platform got without the merchant sending it in here (cash to a salesperson, a transfer found in the account). It is in the credit at once; one written by mistake is taken back under Top-ups.'],
  'ad.tg.r.method': ['怎么付的', 'How it was paid'], 'ad.tg.r.paid_at': ['什么时候收的（马尼拉时间，可不填）', 'When it was received (Manila time, optional)'], 'ad.tg.r.note': ['原因 / 备注', 'Why / note'],
  'ad.tg.r.method_default': ['现金', 'Cash'],
  'ad.tg.status': ['状态', 'State'], 'ad.tg.all': ['全部', 'All'],
  'ad.tg.p.st.submitted': ['待确认', 'Waiting'], 'ad.tg.p.st.confirmed': ['已到账', 'Confirmed'], 'ad.tg.p.st.rejected': ['已退回', 'Sent back'],
  'ad.tg.p.st.withdrawn': ['商户撤回', 'Withdrawn'], 'ad.tg.p.st.revoked': ['已撤销', 'Taken back'],
  'ad.tg.p.c.sent': ['提交', 'Sent in'], 'ad.tg.p.c.amount': ['金额', 'Amount'], 'ad.tg.p.c.how': ['怎么付的', 'How'],
  'ad.tg.p.by_platform': ['平台记的', 'Written by the platform'], 'ad.tg.p.paid_at': ['转账 {d}', 'Sent {d}'], 'ad.tg.p.ref': ['流水号后几位 {s}', 'Reference ends {s}'],
  'ad.tg.p.arrived': ['到账 {v}', '{v} arrived'], 'ad.tg.p.by': ['{who} · {d}', '{who} · {d}'],
  'ad.tg.p.photo': ['截图', 'Screenshot'], 'ad.tg.p.confirm': ['确认到账', 'Confirm'], 'ad.tg.p.reject': ['退回', 'Send back'], 'ad.tg.p.revoke': ['撤销', 'Take back'],
  'ad.tg.p.none': ['没有这样的充值。', 'No such top-up.'],
  'ad.tg.p.confirm_h': ['确认 {m} 的推广金充值', 'Confirm the top-up of {m}'], 'ad.tg.p.reject_h': ['退回 {m} 的推广金充值', 'Send back the top-up of {m}'],
  'ad.tg.p.revoke_h': ['撤销 {m} 的推广金充值', 'Take back the top-up of {m}'],
  'ad.tg.p.said': ['商户说转了 {v}', 'The merchant says it sent {v}'], 'ad.tg.p.amount': ['实际到账', 'What arrived'],
  'ad.tg.p.note_diff': ['备注（到账金额和商户说的不一样时必填）', 'Note (needed when what arrived is not what the merchant said)'],
  'ad.tg.p.note': ['原因（必填，商户看得到）', 'Why (needed; the merchant sees it)'],
  'ad.tg.p.back': ['将从推广金减掉 {v}', '{v} goes out of the credit'], 'ad.tg.f.back': ['将加回推广金 {v}', '{v} goes back into the credit'],
  'ad.tg.p.revoke_warn': ['撤销会记一张反向凭证，推广金减掉这么多；已经花掉、退掉的撤不回，可用的不够就不能撤。',
    'Taking it back writes a reversing entry and the credit goes down by this much; what was spent or paid back cannot come back, so it is refused when the credit does not hold it.'],
  'ad.tg.f.st.asked': ['待转账', 'Waiting'], 'ad.tg.f.st.paid': ['已转回', 'Sent'], 'ad.tg.f.st.rejected': ['没同意', 'Declined'],
  'ad.tg.f.st.withdrawn': ['商户撤回', 'Withdrawn'], 'ad.tg.f.st.revoked': ['已撤销', 'Taken back'],
  'ad.tg.f.c.asked': ['申请', 'Asked'], 'ad.tg.f.c.to': ['转到', 'Send to'], 'ad.tg.f.none': ['没有这样的申请。', 'No such request.'],
  'ad.tg.f.paid': ['转回 {v}', '{v} sent'], 'ad.tg.f.sent': ['{d} 转账 · {ref}', 'Sent {d} · {ref}'],
  'ad.tg.f.pay': ['记已转回', 'Record it sent'], 'ad.tg.f.reject': ['不同意', 'Decline'], 'ad.tg.f.revoke': ['撤销', 'Take back'],
  'ad.tg.f.pay_h': ['记下已经转回给 {m}', 'Record what was sent back to {m}'], 'ad.tg.f.reject_h': ['不同意 {m} 的退回申请', 'Decline the request of {m}'],
  'ad.tg.f.revoke_h': ['撤销给 {m} 的退回', 'Take back the payback to {m}'],
  'ad.tg.f.asked_for': ['申请退回 {v}，转到：{to}', 'Asked for {v}, to: {to}'],
  'ad.tg.f.pay_hint': ['先线下转账，再在这里记下：推广金减少这么多。可以比申请的少，不能多。', 'Send the money first, then record it here: the credit goes down by this much. It may be less than asked, never more.'],
  'ad.tg.f.amount': ['转了多少', 'Amount sent'], 'ad.tg.f.paid_on': ['付款日期', 'Date sent'], 'ad.tg.f.ref': ['转账单号', 'Transfer reference'],
  'ad.tg.f.note_opt': ['备注（转的比申请的少时必填，商户看得到）', 'Note (needed when less than asked was sent; the merchant sees it)'],
  'ad.tg.f.e_less': ['转的比申请的少，写一下原因（至少 2 个字）', 'Less than was asked: say why (2 characters or more)'],
  'ad.tg.f.revoke_warn': ['转账被银行退回之类，钱没出去：撤销以后钱回到推广金。', 'For a transfer that bounced and never left: the money goes back into the credit.'],
  'ad.tg.e.id': ['商户号是数字，像 12 或者 #12', 'A merchant’s number is digits, like 12 or #12'],
  'ad.tg.e.MB_PAID_ON': ['付款日期要在最近 90 天里，最晚今天', 'The date sent is one of the last 90 days, today at the latest'],
  'ad.tg.done': ['已记下', 'Recorded'], 'ad.tg.more': ['加载更多', 'More'],
  'ad.tg.e.amount': ['金额要大于 0，最多两位小数', 'Enter an amount above 0 with at most two decimals'],
  'ad.tg.e.note': ['写一下原因（至少 2 个字）', 'Say why (2 characters or more)'],
  'ad.tg.e.method': ['写一下怎么付的', 'Say how it was paid'], 'ad.tg.e.ref': ['付款日期和转账单号都要填', 'The date sent and the transfer reference are needed'],
  'ad.tg.e.TG_REVOKE_SHORT': ['推广金可用的不够撤：最多 {v}（花掉、退掉的撤不回）', 'The credit does not hold this much: at most {v} (what was spent or paid back cannot come back)'],
  'ad.tg.e.TG_SHORT': ['不能超过推广金可用的：最多 {v}', 'No more than the credit holds: at most {v}'],
  'ad.tg.e.TG_REFUND_OVER': ['不能比申请的多：最多 {v}', 'No more than was asked: at most {v}'],
  'ad.tg.e.TG_TOPUP_DECIDED': ['这笔充值已经处理过了，列表已刷新', 'This top-up was dealt with already: the list is fresh now'],
  'ad.tg.e.TG_REFUND_DECIDED': ['这笔申请已经处理过了，列表已刷新', 'This request was dealt with already: the list is fresh now'],
})

const TZ = 'Asia/Manila'
const when = (iso: string) => `${dayOf(iso, TZ)} ${clock(iso, TZ)}`
// as it is now: the page may have been open since yesterday
const today = () => dayOf(new Date().toISOString(), TZ)
const route = useRoute(), router = useRouter()
type Tab = 'wallets' | 'topups' | 'refunds'
const TABS: Tab[] = ['wallets', 'topups', 'refunds']
const tab = computed<Tab>(() => TABS.includes(route.query.tab as Tab) ? route.query.tab as Tab : 'wallets')
const setTab = (k: Tab) => router.replace({ query: k === 'wallets' ? {} : { tab: k } })
const error = ref(''), notice = ref(''), busy = ref(false)
// a refusal that carries a number says it in the page's language
function said(e: unknown, cur: string): string {
  if (e instanceof ApiError && has('ad.tg.e.' + e.code)) return t('ad.tg.e.' + e.code, { v: money(Number(e.details?.most ?? 0), cur) })
  return (e as Error).message
}

// ---- the merchants' 推广金 ----
const q = ref('')
const board = ref<TgBoard | null>(null)
const open = ref<{ w: TgWallet; lines: TgLine[]; more: boolean } | null>(null)
const boards = latest(), opens = openTurns()
async function loadWallets() {
  const fresh = boards.next()
  error.value = ''
  try {
    const b = await get<TgBoard>(`/admin/tg/wallets?q=${encodeURIComponent(q.value.trim())}`)
    if (!fresh()) return
    board.value = b
    if (open.value) await showLines(open.value.w, true)
  } catch (e) { if (fresh()) error.value = (e as Error).message }
}
async function showLines(w: TgWallet, again = false) {
  if (!again && open.value?.w.merchant_id === w.merchant_id && open.value.w.currency === w.currency) { opens.close(); open.value = null; return }
  const fresh = again ? opens.refresh() : opens.open()
  if (!again) error.value = ''
  try {
    const b = await get<TgBoard>(`/admin/tg/wallets?merchant_id=${w.merchant_id}&currency=${w.currency}`)
    if (fresh()) open.value = { w: b.wallets.find(x => x.currency === w.currency) ?? w, lines: b.lines ?? [], more: !!b.lines_more }
  } catch (e) { if (fresh()) error.value = (e as Error).message }
}
// the book goes on: a line an hour of clicks fills a page in eight days
const lining = ref(false)
async function moreLines() {
  const o = open.value, last = o?.lines.slice(-1)[0]
  if (!o || !last || lining.value) return
  lining.value = true; error.value = ''
  try {
    const b = await get<TgBoard>(`/admin/tg/wallets?merchant_id=${o.w.merchant_id}&currency=${o.w.currency}&before=${last.id}`)
    if (open.value === o) open.value = { ...o, lines: [...o.lines, ...(b.lines ?? [])], more: !!b.lines_more }
  } catch (e) { error.value = (e as Error).message } finally { lining.value = false }
}
// the platform writes what it got itself
const rc = reactive({ w: null as TgWallet | null, amount: '', method: '', paid_at: '', note: '', error: '' })
const rcKeys = stableKey()
const rcForm = ref<HTMLElement | null>(null)
function openReceipt(w: TgWallet) {
  Object.assign(rc, { w, amount: '', method: t('ad.tg.r.method_default'), paid_at: '', note: '', error: '' })
  void nextTick(() => rcForm.value?.scrollIntoView({ block: 'nearest' }))
}
// a merchant with no 推广金 yet is in no row of the list: by its number, and
// its name is read first to be seen on the form (review bea0966 F25a-4)
const nw = reactive({ merchant: '', currency: 'PHP' })
async function newReceipt() {
  const id = numberIn(nw.merchant), currency = nw.currency.trim().toUpperCase()
  if (busy.value) return
  error.value = ''
  if (!id || !/^[A-Z]{3}$/.test(currency)) { error.value = t('ad.tg.e.new'); return }
  busy.value = true
  try {
    const { merchant: m } = await get<MerchantDetail>(`/admin/merchants/${id}`)
    openReceipt({ merchant_id: m.id, merchant_name: m.name, currency, available: 0, paid_in: 0, from_balance: 0, spent: 0, paid_back: 0 } as TgWallet)
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
async function saveReceipt() {
  const w = rc.w
  if (!w || busy.value) return
  rc.error = ''
  const amount = exactMinor(rc.amount)
  if (!amount) { rc.error = t('ad.tg.e.amount'); return }
  if (!rc.method.trim()) { rc.error = t('ad.tg.e.method'); return }
  if (rc.note.trim().length < 2) { rc.error = t('ad.tg.e.note'); return }
  const body: Record<string, unknown> = { currency: w.currency, amount, method: rc.method.trim(), note: rc.note.trim() }
  // the page's times are Manila's, wherever the computer is (review bea0966 F25a-2)
  if (rc.paid_at) body.paid_at = fromInput(rc.paid_at, TZ)
  busy.value = true
  try {
    await post(`/admin/tg/merchants/${w.merchant_id}/receipt`, body, { 'Idempotency-Key': rcKeys.for({ m: w.merchant_id, ...body }) })
    rcKeys.done(); rc.w = null; notice.value = t('ad.tg.done'); await loadWallets()
  } catch (e) { rc.error = said(e, w.currency) } finally { busy.value = false }
}

// ---- the top-ups ----
const TOPUP_STATES = ['submitted', 'confirmed', 'rejected', 'withdrawn', 'revoked'] as const
const pStatus = ref<string>('submitted'), pMerchant = ref('')
const listQuery = (path: string, q: { status: string; merchant: number }, before = 0) => {
  const p = new URLSearchParams()
  if (q.status) p.set('status', q.status)
  if (q.merchant) p.set('merchant_id', String(q.merchant))
  if (before) p.set('before', String(before))
  const s = p.toString()
  return path + (s ? '?' + s : '')
}
// what the filters ask for; a number that is none is said, not read as "everybody's" (review bea0966 F25a-28)
function filters(status: string, merchant: string): { status: string; merchant: number } | null {
  const id = numberIn(merchant)
  if (id === null) error.value = t('ad.tg.e.id')
  return id === null ? null : { status, merchant: id }
}
const failed = (e: unknown) => { error.value = (e as Error).message }
const { list: topups, busy: topupsBusy, load: readTopups } = pager<{ status: string; merchant: number }, TgTopupList>({
  ask: () => filters(pStatus.value, pMerchant.value), read: (q, before) => get(listQuery('/admin/tg/topups', q, before)),
  last: l => l.topups.slice(-1)[0]?.id, join: (a, b) => ({ ...b, topups: [...a.topups, ...b.topups] }), failed })
async function loadTopups(more = false) {
  error.value = ''
  if (await readTopups(more)) loadTgWaiting().catch(() => {})
}
async function photo(p: TgTopup) {
  error.value = ''
  const w = window.open('', '_blank')
  try {
    const u = await blob(`/admin/tg/topups/${p.id}/proof`)
    if (w) w.location.href = u; else window.location.href = u
  } catch (e) { w?.close(); error.value = (e as Error).message }
}
type PAct = 'confirm' | 'reject' | 'revoke'
const pa = reactive({ open: false, what: 'confirm' as PAct, p: null as TgTopup | null, amount: '', note: '', error: '' })
const paKeys = stableKey()
function openP(what: PAct, p: TgTopup) { Object.assign(pa, { open: true, what, p, amount: String((p.confirmed ?? p.amount) / 100), note: '', error: '' }) }
async function decideP() {
  const p = pa.p
  if (!p || busy.value) return
  pa.error = ''
  const note = pa.note.trim()
  let body: Record<string, unknown> = { note }
  if (pa.what === 'confirm') {
    const amount = exactMinor(pa.amount)
    if (!amount) { pa.error = t('ad.tg.e.amount'); return }
    if (amount !== p.amount && note.length < 2) { pa.error = t('ad.tg.e.note'); return }
    body = { amount, note }
  } else if (note.length < 2) { pa.error = t('ad.tg.e.note'); return }
  busy.value = true
  try {
    // reject takes no key: deciding it twice is refused (TG_TOPUP_DECIDED)
    await post(`/admin/tg/topups/${p.id}/${pa.what}`, body, pa.what === 'reject' ? undefined : { 'Idempotency-Key': paKeys.for({ id: p.id, what: pa.what, ...body }) })
    paKeys.done(); pa.open = false; notice.value = t('ad.tg.done'); await loadTopups()
  } catch (e) {
    pa.error = said(e, p.currency)
    if (e instanceof ApiError && e.code === 'TG_TOPUP_DECIDED') void loadTopups()
  } finally { busy.value = false }
}

// ---- the requests to be paid back ----
const REFUND_STATES = ['asked', 'paid', 'rejected', 'withdrawn', 'revoked'] as const
const fStatus = ref<string>('asked'), fMerchant = ref('')
const { list: refunds, busy: refundsBusy, load: readRefunds } = pager<{ status: string; merchant: number }, TgRefundList>({
  ask: () => filters(fStatus.value, fMerchant.value), read: (q, before) => get(listQuery('/admin/tg/refunds', q, before)),
  last: l => l.refunds.slice(-1)[0]?.id, join: (a, b) => ({ ...b, refunds: [...a.refunds, ...b.refunds] }), failed })
async function loadRefunds(more = false) {
  error.value = ''
  if (await readRefunds(more)) loadTgWaiting().catch(() => {})
}
type FAct = 'pay' | 'reject' | 'revoke'
const fa = reactive({ open: false, what: 'pay' as FAct, r: null as TgRefund | null, amount: '', paid_on: today(), ref: '', note: '', error: '' })
// a sheet's message is about what was written: it goes once that changes
watch(() => [rc.amount, rc.method, rc.note], () => { rc.error = '' })
watch(() => [pa.amount, pa.note], () => { pa.error = '' })
watch(() => [fa.amount, fa.paid_on, fa.ref, fa.note], () => { fa.error = '' })
const faKeys = stableKey()
function openF(what: FAct, r: TgRefund) { Object.assign(fa, { open: true, what, r, amount: String(r.amount / 100), paid_on: today(), ref: '', note: '', error: '' }) }
async function decideF() {
  const r = fa.r
  if (!r || busy.value) return
  fa.error = ''
  const note = fa.note.trim()
  let body: Record<string, unknown> = { note }
  if (fa.what === 'pay') {
    const amount = exactMinor(fa.amount)
    if (!amount) { fa.error = t('ad.tg.e.amount'); return }
    if (!fa.paid_on || !fa.ref.trim()) { fa.error = t('ad.tg.e.ref'); return }
    if (amount < r.amount && note.length < 2) { fa.error = t('ad.tg.f.e_less'); return }
    body = { amount, paid_on: fa.paid_on, transfer_ref: fa.ref.trim(), note }
  } else if (note.length < 2) { fa.error = t('ad.tg.e.note'); return }
  busy.value = true
  try {
    await post(`/admin/tg/refunds/${r.id}/${fa.what}`, body, fa.what === 'reject' ? undefined : { 'Idempotency-Key': faKeys.for({ id: r.id, what: fa.what, ...body }) })
    faKeys.done(); fa.open = false; notice.value = t('ad.tg.done'); await loadRefunds()
  } catch (e) {
    fa.error = said(e, r.currency)
    if (e instanceof ApiError && e.code === 'TG_REFUND_DECIDED') void loadRefunds()
  } finally { busy.value = false }
}

function load() {
  notice.value = ''; error.value = ''
  if (tab.value === 'wallets') return loadWallets()
  if (tab.value === 'topups') return loadTopups()
  return loadRefunds()
}
onMounted(load)
watch(tab, load)
watch(pStatus, () => loadTopups())
watch(fStatus, () => loadRefunds())
const signed = (v: number, cur: string) => tgSigned(v, cur, money)
const tagOf = (s: string) => ({ ok: s === 'confirmed' || s === 'paid', warn: s === 'submitted' || s === 'asked', bad: s === 'rejected' || s === 'revoked' })
</script>

<template>
  <div class="adm-page stack" data-testid="admin-tg">
    <p class="muted small" style="margin:0">{{ t('ad.tg.hint') }}</p>
    <div class="subtabs" role="tablist">
      <button v-for="k in TABS" :key="k" type="button" role="tab" :class="{ on: tab === k }" :data-testid="'atg-tab-' + k" @click="setTab(k)">{{ t('ad.tg.t.' + k) }}
        <span v-if="k === 'topups' && monitor.tgTopups" class="badge" data-testid="atg-topups-waiting">{{ monitor.tgTopups }}</span>
        <span v-if="k === 'refunds' && monitor.tgRefunds" class="badge" data-testid="atg-refunds-waiting">{{ monitor.tgRefunds }}</span></button>
    </div>
    <div v-if="error" class="banner bad" data-testid="atg-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="atg-notice" @click="notice = ''">{{ notice }}</div>

    <template v-if="tab === 'wallets'">
      <form class="row" style="gap:6px" @submit.prevent="loadWallets">
        <input v-model="q" maxlength="60" :placeholder="t('ad.tg.search')" style="width:220px" data-testid="atg-q" />
        <button class="btn small" data-testid="atg-go">{{ t('ad.tg.go') }}</button>
      </form>
      <form class="row wrap" style="gap:6px;align-items:center" data-testid="atg-new" @submit.prevent="newReceipt">
        <span class="small muted">{{ t('ad.tg.new') }}</span>
        <input v-model="nw.merchant" inputmode="numeric" :placeholder="t('ad.tg.merchant_id')" style="width:110px" data-testid="atg-new-merchant" />
        <input v-model="nw.currency" maxlength="3" :placeholder="t('ad.tg.new_cur')" style="width:80px;text-transform:uppercase" data-testid="atg-new-currency" />
        <button class="btn small" :disabled="busy" data-testid="atg-new-go">{{ t('ad.tg.receipt') }}</button>
      </form>
      <form v-if="rc.w" ref="rcForm" class="card stack" style="gap:8px" data-testid="atg-receipt" @submit.prevent="saveReceipt">
        <div><b>{{ t('ad.tg.r.title', { m: `${rc.w.merchant_name ?? ''} #${rc.w.merchant_id}` }) }}</b><div class="small muted">{{ t('ad.tg.r.hint') }}</div></div>
        <div class="row wrap pay" style="gap:8px">
          <label class="field"><span>{{ t('ad.tg.l.amount') }} ({{ rc.w.currency }})</span><input v-model="rc.amount" inputmode="decimal" data-testid="atg-r-amount" /></label>
          <label class="field"><span>{{ t('ad.tg.r.method') }}</span><input v-model="rc.method" maxlength="60" data-testid="atg-r-method" /></label>
          <label class="field"><span>{{ t('ad.tg.r.paid_at') }}</span><input v-model="rc.paid_at" type="datetime-local" data-testid="atg-r-paid-at" /></label>
          <label class="field grow"><span>{{ t('ad.tg.r.note') }}</span><input v-model="rc.note" maxlength="200" data-testid="atg-r-note" /></label>
          <button class="btn primary" :disabled="busy" data-testid="atg-r-save">{{ t('ad.tg.receipt') }}</button><button type="button" class="btn" @click="rc.w = null">{{ t('cancel') }}</button>
        </div>
        <div v-if="rc.error" class="banner bad" data-testid="atg-r-error">{{ rc.error }}</div>
      </form>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atg-wallets">
          <thead><tr><th>{{ t('ad.tg.c.merchant') }}</th><th class="r">{{ t('ad.tg.c.available') }}</th><th class="r">{{ t('ad.tg.c.paid_in') }}</th><th class="r">{{ t('ad.tg.c.from_mb') }}</th>
            <th class="r">{{ t('ad.tg.c.spent') }}</th><th class="r">{{ t('ad.tg.c.paid_back') }}</th><th></th></tr></thead>
          <tbody>
            <template v-for="w in board?.wallets ?? []" :key="w.merchant_id + w.currency">
              <tr data-testid="atg-wallet" :data-merchant="w.merchant_id" :data-currency="w.currency">
                <td><b>{{ w.merchant_name }}</b><div class="small muted">#{{ w.merchant_id }} · {{ w.currency }}</div></td>
                <td class="r"><b data-testid="atg-available">{{ money(w.available, w.currency) }}</b></td>
                <td class="r">{{ money(w.paid_in, w.currency) }}</td><td class="r">{{ money(w.from_balance, w.currency) }}</td>
                <td class="r">{{ money(w.spent, w.currency) }}</td><td class="r">{{ money(w.paid_back, w.currency) }}</td>
                <td class="r nowrap"><button class="btn small" data-testid="atg-lines-open" @click="showLines(w)">{{ t('ad.tg.lines') }}</button>
                  <button class="btn small" data-testid="atg-receipt-open" @click="openReceipt(w)">{{ t('ad.tg.receipt') }}</button></td>
              </tr>
              <tr v-if="open && open.w.merchant_id === w.merchant_id && open.w.currency === w.currency"><td colspan="7">
                <table class="data inner" data-testid="atg-lines">
                  <thead><tr><th>{{ t('ad.tg.l.time') }}</th><th>{{ t('ad.tg.l.what') }}</th><th class="r">{{ t('ad.tg.l.amount') }}</th><th class="r">{{ t('ad.tg.l.after') }}</th><th>{{ t('ad.tg.l.by') }}</th></tr></thead>
                  <tbody>
                    <tr v-for="l in open.lines" :key="l.journal_id" data-testid="atg-line" :data-kind="l.kind">
                      <td class="nowrap">{{ when(l.at) }}</td><td><b>{{ t('ad.tg.k.' + l.kind) }}</b><span v-if="l.note" class="small muted"> · {{ l.note }}</span></td>
                      <td class="r">{{ signed(l.amount, w.currency) }}</td><td class="r">{{ money(l.after, w.currency) }}</td><td class="small">{{ l.by }}</td>
                    </tr>
                    <tr v-if="!open.lines.length"><td colspan="5" class="muted">{{ t('ad.tg.l.none') }}</td></tr>
                  </tbody>
                </table>
                <button v-if="open.more" class="btn small" :disabled="lining" data-testid="atg-lines-more" @click="moreLines">{{ t('ad.tg.more') }}</button></td></tr>
            </template>
            <tr v-if="board && !board.wallets.length"><td colspan="7" class="muted">{{ t('ad.tg.none') }}</td></tr>
          </tbody>
        </table>
      </div>
    </template>

    <template v-else-if="tab === 'topups'">
      <form class="row wrap" style="gap:8px;align-items:flex-end" @submit.prevent="loadTopups()">
        <label class="field">{{ t('ad.tg.status') }}
          <select v-model="pStatus" data-testid="atg-p-status"><option value="">{{ t('ad.tg.all') }}</option>
            <option v-for="s in TOPUP_STATES" :key="s" :value="s">{{ t('ad.tg.p.st.' + s) }}</option></select></label>
        <label class="field">{{ t('ad.tg.merchant_id') }}<input v-model="pMerchant" inputmode="numeric" style="width:150px" data-testid="atg-p-merchant" /></label>
        <button class="btn small primary">{{ t('ad.tg.go') }}</button>
      </form>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atg-topups">
          <thead><tr><th>{{ t('ad.tg.p.c.sent') }}</th><th>{{ t('ad.tg.c.merchant') }}</th><th class="r">{{ t('ad.tg.p.c.amount') }}</th><th>{{ t('ad.tg.p.c.how') }}</th>
            <th>{{ t('ad.tg.status') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="p in topups?.topups ?? []" :key="p.id" data-testid="atg-topup" :data-status="p.status" :data-merchant="p.merchant_id">
              <td class="nowrap">{{ when(p.created_at) }}<div class="small muted">{{ p.by }}</div></td>
              <td><b>{{ p.merchant_name }}</b> <span class="muted small">#{{ p.merchant_id }}</span><div class="small muted">{{ p.branch_name }}</div></td>
              <td class="r"><b>{{ money(p.amount, p.currency) }}</b></td>
              <td>{{ p.source === 'platform' ? t('ad.tg.p.by_platform') + ' · ' : '' }}{{ p.method }}
                <div v-if="p.paid_at" class="small muted">{{ t('ad.tg.p.paid_at', { d: when(p.paid_at) }) }}</div>
                <div v-if="p.ref_tail" class="small muted">{{ t('ad.tg.p.ref', { s: p.ref_tail }) }}</div>
                <div v-if="p.note" class="small">{{ p.note }}</div></td>
              <td><span class="tag" :class="tagOf(p.status)">{{ t('ad.tg.p.st.' + p.status) }}</span>
                <div v-if="p.confirmed != null && p.confirmed !== p.amount" class="small" data-testid="atg-p-arrived">{{ t('ad.tg.p.arrived', { v: money(p.confirmed, p.currency) }) }}</div>
                <div v-if="p.decided_at" class="small muted">{{ t('ad.tg.p.by', { who: p.decided_by ?? '', d: when(p.decided_at) }) }}</div>
                <div v-if="p.decide_note" class="small muted">{{ p.decide_note }}</div>
                <div v-if="p.revoke_note" class="small muted">{{ p.revoke_note }}</div></td>
              <td class="r acts">
                <button v-if="p.proof" class="btn small" data-testid="atg-p-photo" @click="photo(p)">{{ t('ad.tg.p.photo') }}</button>
                <template v-if="p.status === 'submitted'">
                  <button class="btn small primary" data-testid="atg-p-confirm" @click="openP('confirm', p)">{{ t('ad.tg.p.confirm') }}</button>
                  <button class="btn small" data-testid="atg-p-reject" @click="openP('reject', p)">{{ t('ad.tg.p.reject') }}</button>
                </template>
                <button v-if="p.status === 'confirmed'" class="btn small" data-testid="atg-p-revoke" @click="openP('revoke', p)">{{ t('ad.tg.p.revoke') }}</button>
              </td>
            </tr>
            <tr v-if="topups && !topups.topups.length"><td colspan="6" class="muted" style="text-align:center;padding:24px">{{ t('ad.tg.p.none') }}</td></tr>
          </tbody>
        </table>
      </div>
      <div v-if="topups?.more" class="row" style="justify-content:center"><button class="btn" :disabled="topupsBusy" data-testid="atg-p-more" @click="loadTopups(true)">{{ t('ad.tg.more') }}</button></div>
    </template>

    <template v-else>
      <form class="row wrap" style="gap:8px;align-items:flex-end" @submit.prevent="loadRefunds()">
        <label class="field">{{ t('ad.tg.status') }}
          <select v-model="fStatus" data-testid="atg-f-status"><option value="">{{ t('ad.tg.all') }}</option>
            <option v-for="s in REFUND_STATES" :key="s" :value="s">{{ t('ad.tg.f.st.' + s) }}</option></select></label>
        <label class="field">{{ t('ad.tg.merchant_id') }}<input v-model="fMerchant" inputmode="numeric" style="width:150px" data-testid="atg-f-merchant" /></label>
        <button class="btn small primary">{{ t('ad.tg.go') }}</button>
      </form>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atg-refunds">
          <thead><tr><th>{{ t('ad.tg.f.c.asked') }}</th><th>{{ t('ad.tg.c.merchant') }}</th><th class="r">{{ t('ad.tg.p.c.amount') }}</th><th>{{ t('ad.tg.f.c.to') }}</th>
            <th>{{ t('ad.tg.status') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="r in refunds?.refunds ?? []" :key="r.id" data-testid="atg-refund" :data-status="r.status" :data-merchant="r.merchant_id">
              <td class="nowrap">{{ when(r.created_at) }}<div class="small muted">{{ r.by }}</div></td>
              <td><b>{{ r.merchant_name }}</b> <span class="muted small">#{{ r.merchant_id }}</span></td>
              <td class="r"><b>{{ money(r.amount, r.currency) }}</b></td>
              <td class="small">{{ r.send_to }}<div v-if="r.note" class="muted">{{ r.note }}</div></td>
              <td><span class="tag" :class="tagOf(r.status)">{{ t('ad.tg.f.st.' + r.status) }}</span>
                <div v-if="r.paid != null" class="small">{{ t('ad.tg.f.paid', { v: money(r.paid, r.currency) }) }}</div>
                <div v-if="r.paid_on" class="small muted">{{ t('ad.tg.f.sent', { d: r.paid_on, ref: r.transfer_ref }) }}</div>
                <div v-if="r.decided_at" class="small muted">{{ t('ad.tg.p.by', { who: r.decided_by ?? '', d: when(r.decided_at) }) }}</div>
                <div v-if="r.decide_note" class="small muted">{{ r.decide_note }}</div>
                <div v-if="r.revoke_note" class="small muted">{{ r.revoke_note }}</div></td>
              <td class="r acts">
                <template v-if="r.status === 'asked'">
                  <button class="btn small primary" data-testid="atg-f-pay" @click="openF('pay', r)">{{ t('ad.tg.f.pay') }}</button>
                  <button class="btn small" data-testid="atg-f-reject" @click="openF('reject', r)">{{ t('ad.tg.f.reject') }}</button>
                </template>
                <button v-if="r.status === 'paid'" class="btn small" data-testid="atg-f-revoke" @click="openF('revoke', r)">{{ t('ad.tg.f.revoke') }}</button>
              </td>
            </tr>
            <tr v-if="refunds && !refunds.refunds.length"><td colspan="6" class="muted" style="text-align:center;padding:24px">{{ t('ad.tg.f.none') }}</td></tr>
          </tbody>
        </table>
      </div>
      <div v-if="refunds?.more" class="row" style="justify-content:center"><button class="btn" :disabled="refundsBusy" data-testid="atg-f-more" @click="loadRefunds(true)">{{ t('ad.tg.more') }}</button></div>
    </template>

    <div v-if="pa.open && pa.p" class="sheet-mask" data-testid="atg-p-sheet" @click.self="busy || (pa.open = false)">
      <div class="sheet center">
        <div class="sheet-head"><h2>{{ t(`ad.tg.p.${pa.what}_h`, { m: pa.p.merchant_name }) }}</h2></div>
        <div class="sheet-body stack">
          <p v-if="pa.what === 'revoke'" style="margin:0" data-testid="atg-p-back"><b>{{ t('ad.tg.p.back', { v: money(pa.p.confirmed ?? pa.p.amount, pa.p.currency) }) }}</b></p>
          <p style="margin:0">{{ t('ad.tg.p.said', { v: money(pa.p.amount, pa.p.currency) }) }}
            <span v-if="pa.p.ref_tail" class="muted small"> · {{ t('ad.tg.p.ref', { s: pa.p.ref_tail }) }}</span></p>
          <p v-if="pa.what === 'revoke'" class="banner warn" style="margin:0">{{ t('ad.tg.p.revoke_warn') }}</p>
          <label v-if="pa.what === 'confirm'" class="f">{{ t('ad.tg.p.amount') }} ({{ pa.p.currency }})<input v-model="pa.amount" inputmode="decimal" data-testid="atg-p-amount" /></label>
          <label class="f">{{ pa.what === 'confirm' ? t('ad.tg.p.note_diff') : t('ad.tg.p.note') }}<textarea v-model="pa.note" rows="2" maxlength="200" data-testid="atg-p-note"></textarea></label>
          <div v-if="pa.error" class="banner bad" data-testid="atg-p-error">{{ pa.error }}</div>
        </div>
        <div class="sheet-foot row" style="gap:8px">
          <button class="btn grow" :disabled="busy" @click="pa.open = false">{{ t('cancel') }}</button>
          <button class="btn primary grow" :disabled="busy" data-testid="atg-p-do" @click="decideP">{{ t('ad.tg.p.' + pa.what) }}</button>
        </div>
      </div>
    </div>

    <div v-if="fa.open && fa.r" class="sheet-mask" data-testid="atg-f-sheet" @click.self="busy || (fa.open = false)">
      <div class="sheet center">
        <div class="sheet-head"><h2>{{ t(`ad.tg.f.${fa.what}_h`, { m: fa.r.merchant_name }) }}</h2></div>
        <div class="sheet-body stack">
          <p v-if="fa.what === 'revoke'" style="margin:0" data-testid="atg-f-back"><b>{{ t('ad.tg.f.back', { v: money(fa.r.paid ?? fa.r.amount, fa.r.currency) }) }}</b></p>
          <p style="margin:0">{{ t('ad.tg.f.asked_for', { v: money(fa.r.amount, fa.r.currency), to: fa.r.send_to }) }}</p>
          <p v-if="fa.what === 'pay'" class="muted small" style="margin:0">{{ t('ad.tg.f.pay_hint') }}</p>
          <p v-if="fa.what === 'revoke'" class="banner warn" style="margin:0">{{ t('ad.tg.f.revoke_warn') }}</p>
          <template v-if="fa.what === 'pay'">
            <label class="f">{{ t('ad.tg.f.amount') }} ({{ fa.r.currency }})<input v-model="fa.amount" inputmode="decimal" data-testid="atg-f-amount" /></label>
            <label class="f">{{ t('ad.tg.f.paid_on') }}<input v-model="fa.paid_on" type="date" data-testid="atg-f-paid-on" /></label>
            <label class="f">{{ t('ad.tg.f.ref') }}<input v-model="fa.ref" maxlength="100" data-testid="atg-f-ref" /></label>
          </template>
          <label class="f">{{ fa.what === 'pay' ? t('ad.tg.f.note_opt') : t('ad.tg.p.note') }}<textarea v-model="fa.note" rows="2" maxlength="200" data-testid="atg-f-note"></textarea></label>
          <div v-if="fa.error" class="banner bad" data-testid="atg-f-error">{{ fa.error }}</div>
        </div>
        <div class="sheet-foot row" style="gap:8px">
          <button class="btn grow" :disabled="busy" @click="fa.open = false">{{ t('cancel') }}</button>
          <button class="btn primary grow" :disabled="busy" data-testid="atg-f-do" @click="decideF">{{ t('ad.tg.f.' + fa.what) }}</button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.r { text-align: end; white-space: nowrap; font-variant-numeric: tabular-nums; }
.nowrap { white-space: nowrap; } .nowrap .btn { margin-inline-start: 6px; }
.pay { align-items: flex-end; } .pay .field { margin: 0; }
.field { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.f { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
td { vertical-align: top; }
.acts .btn { margin-inline-start: 6px; margin-bottom: 4px; }
.inner { background: #fcfaf7; }
.subtabs .badge { margin-inline-start: 4px; }
</style>

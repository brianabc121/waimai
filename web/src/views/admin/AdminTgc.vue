<script setup lang="ts">
// The platform's page of the people's 个人推广金 and 推一推
// (docs/LISTING_ADS_DESIGN.md TG94–TG99, §20.6, mockup 08): everyone's
// 个人推广金 and its record; the transfers people sent in, to confirm what
// arrived (only then it is booked, W83), send back with why, or take back
// a confirmation made by mistake; the requests to be paid back, written
// once the money went to the account it came from (TG95: the whole account
// is opened here, and each look is in the platform's log); the limits by
// currency. The 推一推 themselves, the clicks, the appeals and the bars
// are AdminTgcBoosts.vue. The platform never starts, changes or tops up a
// person's 推一推 (TG98). Every amount is the server's.
import { computed, defineAsyncComponent, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, blob, get, post, put } from '../../api'
import { exactMinor } from '../../amountText'
import { extend, has, money, t } from '../../i18n'
import { numberIn, pager } from '../../pager'
import { latest, openTurns, stableKey } from '../../retry'
import { tgSigned } from '../../tg'
import type { TgcBill } from '../../tgBoost'
import { type TgcBoard, type TgcLimits, type TgcLineRow, type TgcRefundPage, type TgcRefundRow, type TgcTopupPage, type TgcTopupRow, type TgcWalletRow, tgcQuery } from '../../tgcAdmin'
import { clock, dayOf } from '../staff/time'
import { loadTgWaiting, monitor } from './monitor'

const AdminTgcBoosts = defineAsyncComponent(() => import('./AdminTgcBoosts.vue'))

// The back office is Chinese and English only.
extend({
  'ad.tgc.hint': ['个人用来“推一推”自己发的房屋、二手、黄页的钱，单独一本账：先充后用、永远不欠；只能转账充值、这里确认到账才记，只退回原来付款的那个账户；平台不送钱、不替人开推一推。和店铺余额、储值、商家推广金都不通。',
    'What people pay to promote (推一推) their own homes, second-hand and directory posts, kept in a book of its own: paid first, never owed; it comes in only by a transfer, booked once confirmed here, and goes back only to the account it came from. The platform never gives credit or starts a 推一推 for anyone. It is not the store balance, stored value or a merchant’s ads credit.'],
  'ad.tgc.t.wallets': ['个人推广金', 'Credit'], 'ad.tgc.t.topups': ['确认充值', 'Top-ups'], 'ad.tgc.t.refunds': ['退回', 'Paybacks'],
  'ad.tgc.t.boosts': ['推一推', 'Promotions'], 'ad.tgc.t.clicks': ['点击', 'Clicks'], 'ad.tgc.t.appeals': ['申诉', 'Appeals'],
  'ad.tgc.t.blocks': ['禁投', 'Barred'], 'ad.tgc.t.limits': ['限额', 'Limits'],
  'ad.tgc.search': ['搜昵称或手机号', 'Nickname or phone'], 'ad.tgc.go': ['搜索', 'Search'], 'ad.tgc.customer_id': ['顾客号', 'Customer no.'],
  'ad.tgc.c.who': ['顾客', 'Customer'], 'ad.tgc.c.available': ['可用', 'Available'], 'ad.tgc.c.pending': ['没记账的点击', 'Clicks not booked'],
  'ad.tgc.c.paid_in': ['充进来', 'Paid in'], 'ad.tgc.c.spent': ['点击费', 'Clicks'], 'ad.tgc.c.paid_back': ['退回', 'Paid back'],
  'ad.tgc.none': ['还没有人有个人推广金。', 'Nobody has credit yet.'],
  'ad.tgc.lines': ['记录', 'Record'],
  'ad.tgc.l.time': ['时间', 'Time'], 'ad.tgc.l.what': ['什么', 'What'], 'ad.tgc.l.amount': ['金额', 'Amount'], 'ad.tgc.l.after': ['账上', 'Balance'], 'ad.tgc.l.by': ['操作人', 'By'],
  'ad.tgc.l.none': ['还没有记录。', 'Nothing yet.'],
  'ad.tgc.k.tgc_pay': ['充值到账', 'Top-up'], 'ad.tgc.k.tgc_pay_revoke': ['撤销充值', 'Top-up taken back'], 'ad.tgc.k.tgc_refund': ['退回给本人', 'Paid back'],
  'ad.tgc.k.tgc_refund_revoke': ['撤销退回', 'Payback taken back'], 'ad.tgc.k.tgc_charge': ['点击费', 'Click fees'], 'ad.tgc.k.tgc_click_back': ['点击退回', 'Click given back'],
  'ad.tgc.status': ['状态', 'State'], 'ad.tgc.all': ['全部', 'All'],
  'ad.tgc.p.st.submitted': ['待确认', 'Waiting'], 'ad.tgc.p.st.confirmed': ['已到账', 'Confirmed'], 'ad.tgc.p.st.rejected': ['已退回', 'Sent back'],
  'ad.tgc.p.st.withdrawn': ['本人撤回', 'Withdrawn'], 'ad.tgc.p.st.revoked': ['已撤销', 'Taken back'],
  'ad.tgc.p.c.sent': ['提交', 'Sent in'], 'ad.tgc.p.c.amount': ['金额', 'Amount'], 'ad.tgc.p.c.how': ['转到哪 · 从哪转', 'To · from'],
  'ad.tgc.p.from': ['从 •••• {p} 转', 'From •••• {p}'], 'ad.tgc.p.paid_at': ['转账 {d}', 'Sent {d}'], 'ad.tgc.p.ref': ['单号后几位 {s}', 'Reference ends {s}'],
  'ad.tgc.p.arrived': ['到账 {v}', '{v} arrived'], 'ad.tgc.p.by': ['{who} · {d}', '{who} · {d}'],
  'ad.tgc.p.photo': ['截图', 'Screenshot'], 'ad.tgc.p.payer': ['看付款账户', 'Show the account'], 'ad.tgc.p.payer_is': ['付款账户：{s}', 'Paid from: {s}'],
  'ad.tgc.p.confirm': ['确认到账', 'Confirm'], 'ad.tgc.p.reject': ['退回', 'Send back'], 'ad.tgc.p.revoke': ['撤销', 'Take back'],
  'ad.tgc.p.none': ['没有这样的充值。', 'No such top-up.'],
  'ad.tgc.p.confirm_h': ['确认 {m} 的充值', 'Confirm the top-up of {m}'], 'ad.tgc.p.reject_h': ['退回 {m} 的充值', 'Send back the top-up of {m}'],
  'ad.tgc.p.revoke_h': ['撤销 {m} 的充值', 'Take back the top-up of {m}'],
  'ad.tgc.p.said': ['本人说转了 {v}', 'They say they sent {v}'], 'ad.tgc.p.amount': ['实际到账', 'What arrived'],
  'ad.tgc.p.more': ['再核对一次：要记 {a}，本人说的是 {s}，记完可用的会到 {z}（一次最多 {m}，最多存 {c}）。没错就再点一次。',
    'Check once more: {a} to book, they said {s}, and the credit would be {z} (at most {m} a top-up, {c} held). Press again if it is right.'],
  'ad.tgc.p.sure': ['没错，记这么多', 'It is right, book it'],
  'ad.tgc.p.note_diff': ['备注（到账金额和本人说的不一样时必填）', 'Note (needed when what arrived is not what they said)'],
  'ad.tgc.p.note': ['原因（必填，本人看得到）', 'Why (needed; they see it)'],
  'ad.tgc.p.back': ['将从个人推广金减掉 {v}', '{v} goes out of the credit'], 'ad.tgc.f.back': ['将加回个人推广金 {v}', '{v} goes back into the credit'],
  'ad.tgc.p.revoke_warn': ['撤销会记一张反向凭证，个人推广金减掉这么多；已经花掉、退掉的撤不回，可用的不够就不能撤。',
    'Taking it back writes a reversing entry and the credit goes down by this much; what was spent or paid back cannot come back, so it is refused when the credit does not hold it.'],
  'ad.tgc.f.st.asked': ['待转账', 'Waiting'], 'ad.tgc.f.st.paid': ['已转回', 'Sent'], 'ad.tgc.f.st.rejected': ['没同意', 'Declined'],
  'ad.tgc.f.st.withdrawn': ['本人撤回', 'Withdrawn'], 'ad.tgc.f.st.revoked': ['已撤销', 'Taken back'],
  'ad.tgc.f.c.asked': ['申请', 'Asked'], 'ad.tgc.f.c.to': ['转回到', 'Send to'], 'ad.tgc.f.none': ['没有这样的申请。', 'No such request.'],
  'ad.tgc.f.to': ['原付款账户 •••• {p}（第 {n} 笔充值）', 'The account it came from, •••• {p} (top-up {n})'],
  'ad.tgc.f.paid': ['转回 {v}', '{v} sent'], 'ad.tgc.f.sent': ['{d} 转账 · {ref}', 'Sent {d} · {ref}'],
  'ad.tgc.f.pay': ['记已转回', 'Record it sent'], 'ad.tgc.f.reject': ['不同意', 'Decline'], 'ad.tgc.f.revoke': ['撤销', 'Take back'],
  'ad.tgc.f.pay_h': ['记下已经转回给 {m}', 'Record what was sent back to {m}'], 'ad.tgc.f.reject_h': ['不同意 {m} 的退回申请', 'Decline the request of {m}'],
  'ad.tgc.f.revoke_h': ['撤销给 {m} 的退回', 'Take back the payback to {m}'],
  'ad.tgc.f.asked_for': ['申请退回 {v}', 'Asked for {v}'],
  'ad.tgc.f.pay_hint': ['只转到原来付款的那个账户，先线下转账，再在这里记下：个人推广金减少这么多。可以比申请的少，不能多。',
    'Send it only to the account the money came from, then record it here: the credit goes down by this much. It may be less than asked, never more.'],
  'ad.tgc.f.amount': ['转了多少', 'Amount sent'], 'ad.tgc.f.paid_on': ['付款日期', 'Date sent'], 'ad.tgc.f.ref': ['转账单号', 'Transfer reference'],
  'ad.tgc.f.note_opt': ['备注（转的比申请的少时必填，本人看得到）', 'Note (needed when less than asked was sent; they see it)'],
  'ad.tgc.f.e_less': ['转的比申请的少，写一下原因（至少 2 个字）', 'Less than was asked: say why (2 characters or more)'],
  'ad.tgc.f.revoke_warn': ['转账被退回之类，钱没出去：撤销以后钱回到个人推广金。', 'For a transfer that bounced and never left: the money goes back into the credit.'],
  'ad.tgc.lm.hint': ['每种币种一行：一次最少、最多充多少，账上最多存多少（连等着确认的一起算），推一推每天最少花多少。没有这一行的币种不能充。',
    'A row a currency: the least and the most one top-up may be, the most the credit may hold (with the top-ups waiting), and the least a 推一推 spends a day. A currency with no row cannot be topped up.'],
  'ad.tgc.lm.c.cur': ['币种', 'Currency'], 'ad.tgc.lm.c.min': ['一次最少', 'Least a top-up'], 'ad.tgc.lm.c.max': ['一次最多', 'Most a top-up'],
  'ad.tgc.lm.c.cap': ['最多存', 'Most held'], 'ad.tgc.lm.c.daily': ['推一推每天最少', 'Least a day'],
  'ad.tgc.lm.add': ['加一种币种', 'Add a currency'], 'ad.tgc.lm.pick': ['选币种', 'Pick a currency'],
  'ad.tgc.lm.all': ['有收款账户、门店或者底价的币种都有这一行了。', 'Every currency with a receiving account, a store or a floor has its row.'], 'ad.tgc.lm.save': ['保存', 'Save'],
  'ad.tgc.lm.e': ['要：一次最少 > 0、一次最多 ≥ 一次最少、最多存 ≥ 一次最多、每天最少 > 0 且不超过最多存', 'Needed: least > 0, most ≥ least, held ≥ most, a day > 0 and no more than held'],
  'ad.tgc.bill': ['月账单', 'Monthly bill'], 'ad.tgc.b.month': ['月份', 'Month'],
  'ad.tgc.b.book': ['月初 {a} · 充值 +{p} · 撤销充值 −{r} · 点击费 −{c} · 退回点击 +{b} · 退回给他 −{f} · 退回没成功 +{x} · {now} {z}（{n} 笔）',
    'Start {a} · top-ups +{p} · revoked −{r} · click fees −{c} · clicks back +{b} · paid back −{f} · bounced +{x} · {now} {z} ({n} records)'],
  'ad.tgc.b.end': ['月末', 'end'], 'ad.tgc.b.now': ['现在', 'now'],
  'ad.tgc.b.c.day': ['日期', 'Day'], 'ad.tgc.b.c.what': ['推一推', 'Promotion'], 'ad.tgc.b.c.shows': ['曝光', 'Views'], 'ad.tgc.b.c.clicks': ['点击 / 收费', 'Clicks / charged'],
  'ad.tgc.b.c.taken': ['收的', 'Taken'], 'ad.tgc.b.c.back': ['退回', 'Back'], 'ad.tgc.b.c.spent': ['实际花的', 'Spent'],
  'ad.tgc.b.total': ['合计', 'Total'], 'ad.tgc.b.none': ['这个月没有点击', 'No clicks this month'],
  'ad.tgc.b.how': ['账按记账时间分月；点击按推一推所在地（{z}）的日子，最后一小时的点击在下个月整点记账。', 'The book is by when a line was booked; the clicks by the day where the 推一推 is ({z}); the last hour’s clicks are booked on the hour, in the next month.'],
  'ad.tgc.done': ['已记下', 'Recorded'], 'ad.tgc.more': ['加载更多', 'More'],
  'ad.tgc.e.amount': ['金额要大于 0，最多两位小数', 'Enter an amount above 0 with at most two decimals'],
  'ad.tgc.e.note': ['写一下原因（至少 2 个字）', 'Say why (2 characters or more)'],
  'ad.tgc.e.id': ['顾客号是数字，像 12 或者 #12', 'A customer’s number is digits, like 12 or #12'],
  'ad.tgc.e.MB_PAID_ON': ['付款日期要在最近 90 天里，最晚今天', 'The date sent is one of the last 90 days, today at the latest'],
  'ad.tgc.e.TGC_CURRENCY': ['没有这种币种：先有这种币种的收款账户、门店或者底价', 'No such currency here: a receiving account, a store or a floor in it comes first'],
  'ad.tgc.p.payer_no': ['付款账户没读出来：{s}', 'The account could not be read: {s}'], 'ad.tgc.p.payer_again': ['再读一次', 'Read it again'],
  'ad.tgc.e.ref': ['付款日期和转账单号都要填', 'The date sent and the transfer reference are needed'],
  'ad.tgc.e.TG_REVOKE_SHORT': ['个人推广金可用的不够撤：最多 {v}（花掉、退掉的撤不回）', 'The credit does not hold this much: at most {v} (what was spent or paid back cannot come back)'],
  'ad.tgc.e.TG_SHORT': ['不能超过可用的：最多 {v}', 'No more than the credit holds: at most {v}'],
  'ad.tgc.e.TG_REFUND_OVER': ['不能比申请的多：最多 {v}', 'No more than was asked: at most {v}'],
  'ad.tgc.e.TG_TOPUP_DECIDED': ['这笔充值已经处理过了，列表已刷新', 'This top-up was dealt with already: the list is fresh now'],
  'ad.tgc.e.TG_REFUND_DECIDED': ['这笔申请已经处理过了，列表已刷新', 'This request was dealt with already: the list is fresh now'],
  'ad.tgc.e.TGC_PAYER_GONE': ['要转回去的那笔充值已经撤销了：选“不同意”，请本人重新申请', 'The top-up this was to go back to was taken back: decline it, and they ask again'],
  'ad.tgc.e.TGC_CLOSED': ['这个人的账号已经注销，剩下的钱只能转回给本人，不能不同意', 'The account is closed: what is left goes back to them, this cannot be declined'],
  'ad.tgc.e.TGC_NO_PAYER': ['这个人没有一笔确认着的充值，没有账户可以转回去', 'No top-up of theirs stands: there is no account to send this back to'],
})

const TZ = 'Asia/Manila'
const when = (iso: string) => `${dayOf(iso, TZ)} ${clock(iso, TZ)}`
// as it is now: the page may have been open since yesterday
const today = () => dayOf(new Date().toISOString(), TZ)
const route = useRoute(), router = useRouter()
const TABS = ['wallets', 'topups', 'refunds', 'boosts', 'clicks', 'appeals', 'blocks', 'limits'] as const
type Tab = typeof TABS[number]
const tab = computed<Tab>(() => TABS.includes(route.query.tab as Tab) ? route.query.tab as Tab : 'wallets')
const setTab = (k: Tab) => router.replace({ query: k === 'wallets' ? {} : { tab: k } })
const boostPart = computed(() => (['boosts', 'clicks', 'appeals', 'blocks'] as const).find(k => k === tab.value))
const error = ref(''), notice = ref(''), busy = ref(false)
function said(e: unknown, cur: string): string {
  if (e instanceof ApiError && has('ad.tgc.e.' + e.code)) return t('ad.tgc.e.' + e.code, { v: money(Number(e.details?.most ?? 0), cur) })
  return (e as Error).message
}
const failed = (e: unknown) => { error.value = (e as Error).message }
const who = (x: { name?: string; customer_id: number }) => x.name || `#${x.customer_id}`

// ---- everyone's credit ----
const q = ref('')
const board = ref<TgcBoard | null>(null)
const open = ref<{ w: TgcWalletRow; lines: TgcLineRow[]; more: boolean } | null>(null)
const boards = latest(), opens = openTurns()
async function loadWallets() {
  const fresh = boards.next()
  error.value = ''
  try {
    const b = await get<TgcBoard>(tgcQuery('/admin/tgc/wallets', { q: q.value.trim() }))
    if (!fresh()) return
    board.value = b
    if (open.value) await showLines(open.value.w, true)
    // the open bill too: a top-up confirmed on the other tab is in it
    if (billOf.value) await showBill(billOf.value.w, billOf.value.month, true)
  } catch (e) { if (fresh()) failed(e) }
}
// a person's month: the book and the clicks, the same the person sees (MePromote)
const billTurn = latest()
const billOf = ref<{ w: TgcWalletRow; month: string; bill: TgcBill | null } | null>(null)
async function showBill(w: TgcWalletRow, month = '', again = false) {
  if (!month && !again && billOf.value?.w.customer_id === w.customer_id && billOf.value.w.currency === w.currency) { billOf.value = null; return }
  // nothing under a month but its own numbers: empty until they are here,
  // and the answer of a month left since is dropped (review bea0966 F25a-13)
  const mine = billTurn.next()
  billOf.value = { w, month, bill: null }
  try {
    const b = await get<TgcBill>(tgcQuery('/admin/tgc/bill', { customer_id: w.customer_id, currency: w.currency, month }))
    if (mine() && billOf.value) billOf.value = { w, month: b.month, bill: b }
  } catch (e) { if (mine()) error.value = (e as Error).message }
}
async function showLines(w: TgcWalletRow, again = false) {
  if (!again && open.value?.w.customer_id === w.customer_id && open.value.w.currency === w.currency) { opens.close(); open.value = null; return }
  const fresh = again ? opens.refresh() : opens.open()
  if (!again) error.value = ''
  try {
    const b = await get<TgcBoard>(tgcQuery('/admin/tgc/wallets', { customer_id: w.customer_id, currency: w.currency }))
    if (fresh()) open.value = { w: b.wallets.find(x => x.currency === w.currency) ?? w, lines: b.lines ?? [], more: !!b.lines_more }
  } catch (e) { if (fresh()) failed(e) }
}
// the book goes on past its first page
const lining = ref(false)
async function moreLines() {
  const o = open.value, last = o?.lines.slice(-1)[0]
  if (!o || !last || lining.value) return
  lining.value = true; error.value = ''
  try {
    const b = await get<TgcBoard>(tgcQuery('/admin/tgc/wallets', { customer_id: o.w.customer_id, currency: o.w.currency, before: last.id }))
    if (open.value === o) open.value = { ...o, lines: [...o.lines, ...(b.lines ?? [])], more: !!b.lines_more }
  } catch (e) { failed(e) } finally { lining.value = false }
}

// ---- the top-ups ----
const TOPUP_STATES = ['submitted', 'confirmed', 'rejected', 'withdrawn', 'revoked'] as const
const pStatus = ref<string>('submitted'), pWho = ref('')
const payers = reactive<Record<number, string>>({})
// what the filters ask for; a number that is none is said, not read as "everybody's" (review bea0966 F25a-28)
interface Asked { status: string; customer_id: number }
function filters(status: string, whose: string): Asked | null {
  const id = numberIn(whose)
  if (id === null) error.value = t('ad.tgc.e.id')
  return id === null ? null : { status, customer_id: id }
}
const { list: topups, busy: topupsBusy, load: readTopups } = pager<Asked, TgcTopupPage>({
  ask: () => filters(pStatus.value, pWho.value), read: (q, before) => get(tgcQuery('/admin/tgc/topups', { ...q, before })),
  last: l => l.topups.slice(-1)[0]?.id, join: (a, b) => ({ ...b, topups: [...a.topups, ...b.topups] }), failed })
async function loadTopups(more = false) {
  error.value = ''
  if (await readTopups(more)) loadTgWaiting().catch(() => {})
}
async function photo(p: TgcTopupRow) {
  error.value = ''
  const w = window.open('', '_blank')
  try {
    const u = await blob(`/admin/tgc/topups/${p.id}/proof`)
    if (w) w.location.href = u; else window.location.href = u
  } catch (e) { w?.close(); error.value = (e as Error).message }
}
// the whole account a top-up came from: each look is in the platform's log
async function payer(topupID: number, tell = failed) {
  if (payers[topupID]) return
  try { payers[topupID] = (await get<{ payer: string }>(`/admin/tgc/topups/${topupID}/payer`)).payer } catch (e) { tell(e) }
}
// in the sheet: said there, with the button to read it again (review bea0966 F25a-29)
function payerFor(r: TgcRefundRow) {
  fa.payer_no = ''
  void payer(r.topup_id, e => { if (fa.r === r) fa.payer_no = (e as Error).message })
}
type PAct = 'confirm' | 'reject' | 'revoke'
const pa = reactive({ open: false, what: 'confirm' as PAct, p: null as TgcTopupRow | null, amount: '', note: '', error: '', sure: false })
const paKeys = stableKey()
function openP(what: PAct, p: TgcTopupRow) { Object.assign(pa, { open: true, what, p, amount: String((p.confirmed ?? p.amount) / 100), note: '', error: '', sure: false }) }
async function decideP() {
  const p = pa.p
  if (!p || busy.value) return
  pa.error = ''
  const note = pa.note.trim()
  let body: Record<string, unknown> = { note }
  if (pa.what === 'confirm') {
    const amount = exactMinor(pa.amount)
    if (!amount) { pa.error = t('ad.tgc.e.amount'); return }
    if (amount !== p.amount && note.length < 2) { pa.error = t('ad.tgc.e.note'); return }
    body = pa.sure ? { amount, note, sure: true } : { amount, note }
  } else if (note.length < 2) { pa.error = t('ad.tgc.e.note'); return }
  busy.value = true
  try {
    // reject takes no key: deciding it twice is refused (TG_TOPUP_DECIDED)
    await post(`/admin/tgc/topups/${p.id}/${pa.what}`, body, pa.what === 'reject' ? undefined : { 'Idempotency-Key': paKeys.for({ id: p.id, what: pa.what, ...body }) })
    paKeys.done(); pa.open = false; notice.value = t('ad.tgc.done'); await loadTopups()
  } catch (e) {
    // likely a digit too many: read once more, and the button says so
    if (e instanceof ApiError && e.code === 'TGC_CONFIRM_MORE') {
      const d = (e.details ?? {}) as { said: number; amount: number; after: number; max?: number; cap?: number }
      const v = (n?: number) => n == null ? '—' : money(n, p.currency)
      pa.error = t('ad.tgc.p.more', { a: v(d.amount), s: v(d.said), z: v(d.after), m: v(d.max), c: v(d.cap) }); pa.sure = true
      return
    }
    pa.error = said(e, p.currency)
    if (e instanceof ApiError && e.code === 'TG_TOPUP_DECIDED') void loadTopups()
  } finally { busy.value = false }
}

// ---- the requests to be paid back ----
const REFUND_STATES = ['asked', 'paid', 'rejected', 'withdrawn', 'revoked'] as const
const fStatus = ref<string>('asked'), fWho = ref('')
const { list: refunds, busy: refundsBusy, load: readRefunds } = pager<Asked, TgcRefundPage>({
  ask: () => filters(fStatus.value, fWho.value), read: (q, before) => get(tgcQuery('/admin/tgc/refunds', { ...q, before })),
  last: l => l.refunds.slice(-1)[0]?.id, join: (a, b) => ({ ...b, refunds: [...a.refunds, ...b.refunds] }), failed })
async function loadRefunds(more = false) {
  error.value = ''
  if (await readRefunds(more)) loadTgWaiting().catch(() => {})
}
type FAct = 'pay' | 'reject' | 'revoke'
const fa = reactive({ open: false, what: 'pay' as FAct, r: null as TgcRefundRow | null, amount: '', paid_on: today(), ref: '', note: '', error: '', payer_no: '' })
watch(() => [pa.amount, pa.note], () => { pa.error = '' })
watch(() => pa.amount, () => { pa.sure = false }) // another amount is looked at anew
watch(() => [fa.amount, fa.paid_on, fa.ref, fa.note], () => { fa.error = '' })
const faKeys = stableKey()
function openF(what: FAct, r: TgcRefundRow) {
  Object.assign(fa, { open: true, what, r, amount: String(r.amount / 100), paid_on: today(), ref: '', note: '', error: '', payer_no: '' })
  if (what === 'pay' && r.topup_id) payerFor(r)
}
async function decideF() {
  const r = fa.r
  if (!r || busy.value) return
  fa.error = ''
  const note = fa.note.trim()
  let body: Record<string, unknown> = { note }
  if (fa.what === 'pay') {
    const amount = exactMinor(fa.amount)
    if (!amount) { fa.error = t('ad.tgc.e.amount'); return }
    if (!fa.paid_on || !fa.ref.trim()) { fa.error = t('ad.tgc.e.ref'); return }
    if (amount < r.amount && note.length < 2) { fa.error = t('ad.tgc.f.e_less'); return }
    body = { amount, paid_on: fa.paid_on, transfer_ref: fa.ref.trim(), note }
  } else if (note.length < 2) { fa.error = t('ad.tgc.e.note'); return }
  busy.value = true
  try {
    await post(`/admin/tgc/refunds/${r.id}/${fa.what}`, body, fa.what === 'reject' ? undefined : { 'Idempotency-Key': faKeys.for({ id: r.id, what: fa.what, ...body }) })
    faKeys.done(); fa.open = false; notice.value = t('ad.tgc.done'); await loadRefunds()
  } catch (e) {
    fa.error = said(e, r.currency)
    if (e instanceof ApiError && e.code === 'TG_REFUND_DECIDED') void loadRefunds()
  } finally { busy.value = false }
}

// ---- the limits ----
const limits = ref<TgcLimits[]>([])
const lim = reactive<Record<string, { min: string; max: string; cap: string; daily: string }>>({})
const newCur = ref('')
// the currencies the platform has to do with, those with a row yet left out
const currencies = ref<string[]>([])
const canAdd = computed(() => currencies.value.filter(c => !limits.value.some(l => l.currency === c)))
async function loadLimits() {
  error.value = ''
  try {
    const b = await get<TgcBoard>('/admin/tgc/wallets')
    currencies.value = b.currencies ?? []
    setLimits(b.limits)
  } catch (e) { failed(e) }
}
const written = (l: TgcLimits) => l.topup_min ? { min: String(l.topup_min / 100), max: String(l.topup_max / 100), cap: String(l.cap / 100), daily: String(l.min_daily / 100) } : { min: '', max: '', cap: '', daily: '' }
// saved: the row saved goes by the answer; what the others were changed to, and
// a row added and not saved yet, stay (review bea0966 F25a-12)
function setLimits(ls: TgcLimits[], saved = '') {
  const was = saved ? limits.value.filter(l => l.currency !== saved) : []
  const open = new Set(was.filter(l => lim[l.currency] && JSON.stringify(lim[l.currency]) !== JSON.stringify(written(l))).map(l => l.currency))
  const added = was.filter(l => !l.topup_min && !ls.some(x => x.currency === l.currency))
  for (const l of ls) if (!open.has(l.currency)) lim[l.currency] = written(l)
  limits.value = [...ls, ...added]
}
function addCur() {
  const c = newCur.value
  if (!canAdd.value.includes(c)) return
  const l: TgcLimits = { currency: c, topup_min: 0, topup_max: 0, cap: 0, min_daily: 0 }
  lim[c] = written(l)
  limits.value = [...limits.value, l]
  newCur.value = ''
}
async function saveLimit(cur: string) {
  if (busy.value) return
  const x = lim[cur]
  const n = (v: string) => exactMinor(v) ?? 0
  const body = { currency: cur, topup_min: n(x.min), topup_max: n(x.max), cap: n(x.cap), min_daily: n(x.daily) }
  if (!body.topup_min || body.topup_max < body.topup_min || body.cap < body.topup_max || !body.min_daily || body.min_daily > body.cap) { error.value = t('ad.tgc.lm.e'); return }
  busy.value = true; error.value = ''
  try { setLimits((await put<{ limits: TgcLimits[] }>('/admin/tgc/limits', body)).limits, cur); notice.value = t('ad.tgc.done') } catch (e) { error.value = said(e, cur) } finally { busy.value = false }
}

function load() {
  notice.value = ''; error.value = ''
  if (tab.value === 'wallets') return loadWallets()
  if (tab.value === 'topups') return loadTopups()
  if (tab.value === 'refunds') return loadRefunds()
  if (tab.value === 'limits') return loadLimits()
}
onMounted(load)
watch(tab, load)
watch(pStatus, () => loadTopups())
watch(fStatus, () => loadRefunds())
const signed = (v: number, cur: string) => tgSigned(v, cur, money)
const tagOf = (s: string) => ({ ok: s === 'confirmed' || s === 'paid', warn: s === 'submitted' || s === 'asked', bad: s === 'rejected' || s === 'revoked' })
</script>

<template>
  <div class="adm-page stack" data-testid="admin-tgc">
    <p class="muted small" style="margin:0">{{ t('ad.tgc.hint') }}</p>
    <div class="subtabs" role="tablist">
      <button v-for="k in TABS" :key="k" type="button" role="tab" :class="{ on: tab === k }" :data-testid="'atgc-tab-' + k" @click="setTab(k)">{{ t('ad.tgc.t.' + k) }}
        <span v-if="k === 'topups' && monitor.tgcTopups" class="badge" data-testid="atgc-topups-waiting">{{ monitor.tgcTopups }}</span>
        <span v-if="k === 'refunds' && monitor.tgcRefunds" class="badge" data-testid="atgc-refunds-waiting">{{ monitor.tgcRefunds }}</span></button>
    </div>
    <div v-if="error" class="banner bad" data-testid="atgc-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="atgc-notice" @click="notice = ''">{{ notice }}</div>

    <template v-if="tab === 'wallets'">
      <form class="row" style="gap:6px" @submit.prevent="loadWallets">
        <input v-model="q" maxlength="60" :placeholder="t('ad.tgc.search')" style="width:220px" data-testid="atgc-q" />
        <button class="btn small" data-testid="atgc-go">{{ t('ad.tgc.go') }}</button>
      </form>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atgc-wallets">
          <thead><tr><th>{{ t('ad.tgc.c.who') }}</th><th class="r">{{ t('ad.tgc.c.available') }}</th><th class="r">{{ t('ad.tgc.c.pending') }}</th><th class="r">{{ t('ad.tgc.c.paid_in') }}</th>
            <th class="r">{{ t('ad.tgc.c.spent') }}</th><th class="r">{{ t('ad.tgc.c.paid_back') }}</th><th></th></tr></thead>
          <tbody>
            <template v-for="w in board?.wallets ?? []" :key="w.customer_id + w.currency">
              <tr data-testid="atgc-wallet" :data-customer="w.customer_id" :data-currency="w.currency">
                <td><b>{{ who(w) }}</b><div class="small muted">#{{ w.customer_id }}<template v-if="w.phone"> · {{ w.phone }}</template> · {{ w.currency }}</div></td>
                <td class="r"><b data-testid="atgc-available">{{ money(w.available, w.currency) }}</b></td>
                <td class="r">{{ money(w.pending, w.currency) }}</td><td class="r">{{ money(w.paid_in, w.currency) }}</td>
                <td class="r">{{ money(w.spent, w.currency) }}</td><td class="r">{{ money(w.paid_back, w.currency) }}</td>
                <td class="r nowrap"><button class="btn small" data-testid="atgc-lines-open" @click="showLines(w)">{{ t('ad.tgc.lines') }}</button>
                  <button class="btn small" data-testid="atgc-bill-open" @click="showBill(w)">{{ t('ad.tgc.bill') }}</button></td>
              </tr>
              <tr v-if="open && open.w.customer_id === w.customer_id && open.w.currency === w.currency"><td colspan="7">
                <table class="data inner" data-testid="atgc-lines">
                  <thead><tr><th>{{ t('ad.tgc.l.time') }}</th><th>{{ t('ad.tgc.l.what') }}</th><th class="r">{{ t('ad.tgc.l.amount') }}</th><th class="r">{{ t('ad.tgc.l.after') }}</th><th>{{ t('ad.tgc.l.by') }}</th></tr></thead>
                  <tbody>
                    <tr v-for="l in open.lines" :key="l.journal_id" data-testid="atgc-line" :data-kind="l.kind">
                      <td class="nowrap">{{ when(l.at) }}</td><td><b>{{ t('ad.tgc.k.' + l.kind) }}</b><span v-if="l.note" class="small muted"> · {{ l.note }}</span></td>
                      <td class="r">{{ signed(l.amount, w.currency) }}</td><td class="r">{{ money(l.after, w.currency) }}</td><td class="small">{{ l.by }}</td>
                    </tr>
                    <tr v-if="!open.lines.length"><td colspan="5" class="muted">{{ t('ad.tgc.l.none') }}</td></tr>
                  </tbody>
                </table>
                <button v-if="open.more" class="btn small" :disabled="lining" data-testid="atgc-lines-more" @click="moreLines">{{ t('ad.tgc.more') }}</button></td></tr>
              <tr v-if="billOf && billOf.w.customer_id === w.customer_id && billOf.w.currency === w.currency"><td colspan="7" data-testid="atgc-bill">
                <label class="field" style="display:inline-grid">{{ t('ad.tgc.b.month') }}
                  <input :value="billOf.month" type="month" data-testid="atgc-bill-month" @change="showBill(w, ($event.target as HTMLInputElement).value)" /></label>
                <template v-if="billOf.bill">
                  <p class="small" style="margin:8px 0" data-testid="atgc-bill-book">{{ t('ad.tgc.b.book', {
                    a: money(billOf.bill.book.before, w.currency), p: money(billOf.bill.book.paid, w.currency), r: money(billOf.bill.book.pay_revoked, w.currency),
                    c: money(billOf.bill.book.charged, w.currency), b: money(billOf.bill.book.back, w.currency), f: money(billOf.bill.book.refunded, w.currency),
                    x: money(billOf.bill.book.refund_revoked, w.currency), now: t(billOf.bill.open ? 'ad.tgc.b.now' : 'ad.tgc.b.end'),
                    z: money(billOf.bill.book.after, w.currency), n: billOf.bill.book.journals }) }}</p>
                  <table class="data inner">
                    <thead><tr><th>{{ t('ad.tgc.b.c.day') }}</th><th>{{ t('ad.tgc.b.c.what') }}</th><th class="r">{{ t('ad.tgc.b.c.shows') }}</th><th class="r">{{ t('ad.tgc.b.c.clicks') }}</th>
                      <th class="r">{{ t('ad.tgc.b.c.taken') }}</th><th class="r">{{ t('ad.tgc.b.c.back') }}</th><th class="r">{{ t('ad.tgc.b.c.spent') }}</th></tr></thead>
                    <tbody>
                      <tr v-for="r in billOf.bill.rows" :key="r.day + ':' + r.boost_id" data-testid="atgc-bill-row">
                        <td class="nowrap">{{ r.day }}</td><td>#{{ r.boost_id }} {{ r.title }}</td><td class="r">{{ r.shows }}</td><td class="r">{{ r.clicks }} / {{ r.paid }}</td>
                        <td class="r">{{ money(r.taken, w.currency) }}</td><td class="r">{{ money(r.back, w.currency) }}</td><td class="r">{{ money(r.spent, w.currency) }}</td>
                      </tr>
                      <tr v-if="!billOf.bill.rows.length"><td colspan="7" class="muted">{{ t('ad.tgc.b.none') }}</td></tr>
                      <tr><td colspan="2"><b>{{ t('ad.tgc.b.total') }}</b></td><td class="r">{{ billOf.bill.total.shows }}</td><td class="r">{{ billOf.bill.total.clicks }} / {{ billOf.bill.total.paid }}</td>
                        <td class="r">{{ money(billOf.bill.total.taken, w.currency) }}</td><td class="r">{{ money(billOf.bill.total.back, w.currency) }}</td>
                        <td class="r"><b data-testid="atgc-bill-spent">{{ money(billOf.bill.total.spent, w.currency) }}</b></td></tr>
                    </tbody>
                  </table>
                  <p class="small muted" style="margin:6px 0 0">{{ t('ad.tgc.b.how', { z: billOf.bill.timezone }) }}</p>
                </template>
              </td></tr>
            </template>
            <tr v-if="board && !board.wallets.length"><td colspan="7" class="muted">{{ t('ad.tgc.none') }}</td></tr>
          </tbody>
        </table>
      </div>
    </template>

    <template v-else-if="tab === 'topups'">
      <form class="row wrap" style="gap:8px;align-items:flex-end" @submit.prevent="loadTopups()">
        <label class="field">{{ t('ad.tgc.status') }}
          <select v-model="pStatus" data-testid="atgc-p-status"><option value="">{{ t('ad.tgc.all') }}</option>
            <option v-for="s in TOPUP_STATES" :key="s" :value="s">{{ t('ad.tgc.p.st.' + s) }}</option></select></label>
        <label class="field">{{ t('ad.tgc.customer_id') }}<input v-model="pWho" inputmode="numeric" style="width:150px" data-testid="atgc-p-who" /></label>
        <button class="btn small primary">{{ t('ad.tgc.go') }}</button>
      </form>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atgc-topups">
          <thead><tr><th>{{ t('ad.tgc.p.c.sent') }}</th><th>{{ t('ad.tgc.c.who') }}</th><th class="r">{{ t('ad.tgc.p.c.amount') }}</th><th>{{ t('ad.tgc.p.c.how') }}</th>
            <th>{{ t('ad.tgc.status') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="p in topups?.topups ?? []" :key="p.id" data-testid="atgc-topup" :data-id="p.id" :data-status="p.status" :data-customer="p.customer_id">
              <td class="nowrap">{{ when(p.created_at) }}</td>
              <td><b>{{ who(p) }}</b> <span class="muted small">#{{ p.customer_id }}</span><div v-if="p.phone" class="small muted">{{ p.phone }}</div></td>
              <td class="r"><b>{{ money(p.amount, p.currency) }}</b></td>
              <td>{{ p.method }} · {{ t('ad.tgc.p.from', { p: p.payer_tail }) }}
                <div class="small muted">{{ t('ad.tgc.p.paid_at', { d: when(p.paid_at) }) }} · {{ t('ad.tgc.p.ref', { s: p.ref_tail }) }}</div>
                <div v-if="payers[p.id]" class="small" data-testid="atgc-p-payer-is">{{ t('ad.tgc.p.payer_is', { s: payers[p.id] }) }}</div>
                <div v-if="p.note" class="small">{{ p.note }}</div></td>
              <td><span class="tag" :class="tagOf(p.status)">{{ t('ad.tgc.p.st.' + p.status) }}</span>
                <div v-if="p.confirmed != null && p.confirmed !== p.amount" class="small" data-testid="atgc-p-arrived">{{ t('ad.tgc.p.arrived', { v: money(p.confirmed, p.currency) }) }}</div>
                <div v-if="p.decided_at" class="small muted">{{ t('ad.tgc.p.by', { who: p.decided_by ?? '', d: when(p.decided_at) }) }}</div>
                <div v-if="p.decide_note" class="small muted">{{ p.decide_note }}</div>
                <div v-if="p.revoke_note" class="small muted">{{ p.revoke_note }}</div></td>
              <td class="r acts">
                <button class="btn small" data-testid="atgc-p-photo" @click="photo(p)">{{ t('ad.tgc.p.photo') }}</button>
                <button v-if="!payers[p.id]" class="btn small" data-testid="atgc-p-payer" @click="payer(p.id)">{{ t('ad.tgc.p.payer') }}</button>
                <template v-if="p.status === 'submitted'">
                  <button class="btn small primary" data-testid="atgc-p-confirm" @click="openP('confirm', p)">{{ t('ad.tgc.p.confirm') }}</button>
                  <button class="btn small" data-testid="atgc-p-reject" @click="openP('reject', p)">{{ t('ad.tgc.p.reject') }}</button>
                </template>
                <button v-if="p.status === 'confirmed'" class="btn small" data-testid="atgc-p-revoke" @click="openP('revoke', p)">{{ t('ad.tgc.p.revoke') }}</button>
              </td>
            </tr>
            <tr v-if="topups && !topups.topups.length"><td colspan="6" class="muted" style="text-align:center;padding:24px">{{ t('ad.tgc.p.none') }}</td></tr>
          </tbody>
        </table>
      </div>
      <div v-if="topups?.more" class="row" style="justify-content:center"><button class="btn" :disabled="topupsBusy" data-testid="atgc-p-more" @click="loadTopups(true)">{{ t('ad.tgc.more') }}</button></div>
    </template>

    <template v-else-if="tab === 'refunds'">
      <form class="row wrap" style="gap:8px;align-items:flex-end" @submit.prevent="loadRefunds()">
        <label class="field">{{ t('ad.tgc.status') }}
          <select v-model="fStatus" data-testid="atgc-f-status"><option value="">{{ t('ad.tgc.all') }}</option>
            <option v-for="s in REFUND_STATES" :key="s" :value="s">{{ t('ad.tgc.f.st.' + s) }}</option></select></label>
        <label class="field">{{ t('ad.tgc.customer_id') }}<input v-model="fWho" inputmode="numeric" style="width:150px" data-testid="atgc-f-who" /></label>
        <button class="btn small primary">{{ t('ad.tgc.go') }}</button>
      </form>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atgc-refunds">
          <thead><tr><th>{{ t('ad.tgc.f.c.asked') }}</th><th>{{ t('ad.tgc.c.who') }}</th><th class="r">{{ t('ad.tgc.p.c.amount') }}</th><th>{{ t('ad.tgc.f.c.to') }}</th>
            <th>{{ t('ad.tgc.status') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="r in refunds?.refunds ?? []" :key="r.id" data-testid="atgc-refund" :data-id="r.id" :data-status="r.status" :data-customer="r.customer_id">
              <td class="nowrap">{{ when(r.created_at) }}</td>
              <td><b>{{ who(r) }}</b> <span class="muted small">#{{ r.customer_id }}</span><div v-if="r.phone" class="small muted">{{ r.phone }}</div></td>
              <td class="r"><b>{{ money(r.amount, r.currency) }}</b></td>
              <td class="small">{{ t('ad.tgc.f.to', { p: r.payer_tail, n: r.topup_id }) }}
                <div v-if="payers[r.topup_id]" data-testid="atgc-f-payer-is">{{ t('ad.tgc.p.payer_is', { s: payers[r.topup_id] }) }}</div>
                <div v-if="r.note" class="muted">{{ r.note }}</div></td>
              <td><span class="tag" :class="tagOf(r.status)">{{ t('ad.tgc.f.st.' + r.status) }}</span>
                <div v-if="r.paid != null" class="small">{{ t('ad.tgc.f.paid', { v: money(r.paid, r.currency) }) }}</div>
                <div v-if="r.paid_on" class="small muted">{{ t('ad.tgc.f.sent', { d: r.paid_on, ref: r.transfer_ref }) }}</div>
                <div v-if="r.decided_at" class="small muted">{{ t('ad.tgc.p.by', { who: r.decided_by ?? '', d: when(r.decided_at) }) }}</div>
                <div v-if="r.decide_note" class="small muted">{{ r.decide_note }}</div>
                <div v-if="r.revoke_note" class="small muted">{{ r.revoke_note }}</div></td>
              <td class="r acts">
                <template v-if="r.status === 'asked'">
                  <button class="btn small primary" data-testid="atgc-f-pay" @click="openF('pay', r)">{{ t('ad.tgc.f.pay') }}</button>
                  <button class="btn small" data-testid="atgc-f-reject" @click="openF('reject', r)">{{ t('ad.tgc.f.reject') }}</button>
                </template>
                <button v-if="r.status === 'paid'" class="btn small" data-testid="atgc-f-revoke" @click="openF('revoke', r)">{{ t('ad.tgc.f.revoke') }}</button>
              </td>
            </tr>
            <tr v-if="refunds && !refunds.refunds.length"><td colspan="6" class="muted" style="text-align:center;padding:24px">{{ t('ad.tgc.f.none') }}</td></tr>
          </tbody>
        </table>
      </div>
      <div v-if="refunds?.more" class="row" style="justify-content:center"><button class="btn" :disabled="refundsBusy" data-testid="atgc-f-more" @click="loadRefunds(true)">{{ t('ad.tgc.more') }}</button></div>
    </template>

    <template v-else-if="tab === 'limits'">
      <p class="small muted" style="margin:0">{{ t('ad.tgc.lm.hint') }}</p>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atgc-limits">
          <thead><tr><th>{{ t('ad.tgc.lm.c.cur') }}</th><th>{{ t('ad.tgc.lm.c.min') }}</th><th>{{ t('ad.tgc.lm.c.max') }}</th><th>{{ t('ad.tgc.lm.c.cap') }}</th><th>{{ t('ad.tgc.lm.c.daily') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="l in limits" :key="l.currency" data-testid="atgc-limit" :data-currency="l.currency">
              <td><b>{{ l.currency }}</b></td>
              <td><input v-model="lim[l.currency].min" inputmode="decimal" class="num" data-testid="atgc-lm-min" /></td>
              <td><input v-model="lim[l.currency].max" inputmode="decimal" class="num" data-testid="atgc-lm-max" /></td>
              <td><input v-model="lim[l.currency].cap" inputmode="decimal" class="num" data-testid="atgc-lm-cap" /></td>
              <td><input v-model="lim[l.currency].daily" inputmode="decimal" class="num" data-testid="atgc-lm-daily" /></td>
              <td><button class="btn small primary" :disabled="busy" data-testid="atgc-lm-save" @click="saveLimit(l.currency)">{{ t('ad.tgc.lm.save') }}</button></td>
            </tr>
          </tbody>
        </table>
      </div>
      <form v-if="canAdd.length" class="row" style="gap:6px" @submit.prevent="addCur">
        <select v-model="newCur" data-testid="atgc-lm-new"><option value="">{{ t('ad.tgc.lm.pick') }}</option><option v-for="c in canAdd" :key="c" :value="c">{{ c }}</option></select>
        <button class="btn small" :disabled="!newCur" data-testid="atgc-lm-add">{{ t('ad.tgc.lm.add') }}</button>
      </form>
      <p v-else class="small muted" style="margin:0">{{ t('ad.tgc.lm.all') }}</p>
    </template>

    <AdminTgcBoosts v-else-if="boostPart" :part="boostPart" />

    <div v-if="pa.open && pa.p" class="sheet-mask" data-testid="atgc-p-sheet" @click.self="busy || (pa.open = false)">
      <div class="sheet center">
        <div class="sheet-head"><h2>{{ t(`ad.tgc.p.${pa.what}_h`, { m: who(pa.p) }) }}</h2></div>
        <div class="sheet-body stack">
          <p v-if="pa.what === 'revoke'" style="margin:0" data-testid="atgc-p-back"><b>{{ t('ad.tgc.p.back', { v: money(pa.p.confirmed ?? pa.p.amount, pa.p.currency) }) }}</b></p>
          <p style="margin:0">{{ t('ad.tgc.p.said', { v: money(pa.p.amount, pa.p.currency) }) }}
            <span class="muted small"> · {{ t('ad.tgc.p.from', { p: pa.p.payer_tail }) }} · {{ t('ad.tgc.p.ref', { s: pa.p.ref_tail }) }}</span></p>
          <p v-if="pa.what === 'revoke'" class="banner warn" style="margin:0">{{ t('ad.tgc.p.revoke_warn') }}</p>
          <label v-if="pa.what === 'confirm'" class="f">{{ t('ad.tgc.p.amount') }} ({{ pa.p.currency }})<input v-model="pa.amount" inputmode="decimal" data-testid="atgc-p-amount" /></label>
          <label class="f">{{ pa.what === 'confirm' ? t('ad.tgc.p.note_diff') : t('ad.tgc.p.note') }}<textarea v-model="pa.note" rows="2" maxlength="200" data-testid="atgc-p-note"></textarea></label>
          <div v-if="pa.error" class="banner bad" data-testid="atgc-p-error">{{ pa.error }}</div>
        </div>
        <div class="sheet-foot row" style="gap:8px">
          <button class="btn grow" :disabled="busy" @click="pa.open = false">{{ t('cancel') }}</button>
          <button class="btn primary grow" :disabled="busy" data-testid="atgc-p-do" @click="decideP">{{ t(pa.sure ? 'ad.tgc.p.sure' : 'ad.tgc.p.' + pa.what) }}</button>
        </div>
      </div>
    </div>

    <div v-if="fa.open && fa.r" class="sheet-mask" data-testid="atgc-f-sheet" @click.self="busy || (fa.open = false)">
      <div class="sheet center">
        <div class="sheet-head"><h2>{{ t(`ad.tgc.f.${fa.what}_h`, { m: who(fa.r) }) }}</h2></div>
        <div class="sheet-body stack">
          <p v-if="fa.what === 'revoke'" style="margin:0" data-testid="atgc-f-back"><b>{{ t('ad.tgc.f.back', { v: money(fa.r.paid ?? fa.r.amount, fa.r.currency) }) }}</b></p>
          <p style="margin:0">{{ t('ad.tgc.f.asked_for', { v: money(fa.r.amount, fa.r.currency) }) }} · {{ t('ad.tgc.f.to', { p: fa.r.payer_tail, n: fa.r.topup_id }) }}</p>
          <p v-if="fa.what === 'pay' && payers[fa.r.topup_id]" style="margin:0" data-testid="atgc-f-sheet-payer"><b>{{ t('ad.tgc.p.payer_is', { s: payers[fa.r.topup_id] }) }}</b></p>
          <p v-else-if="fa.what === 'pay' && fa.payer_no" class="bad" style="margin:0" data-testid="atgc-f-payer-no">{{ t('ad.tgc.p.payer_no', { s: fa.payer_no }) }}
            <button type="button" class="btn small" data-testid="atgc-f-payer-again" @click="payerFor(fa.r)">{{ t('ad.tgc.p.payer_again') }}</button></p>
          <p v-if="fa.what === 'pay'" class="muted small" style="margin:0">{{ t('ad.tgc.f.pay_hint') }}</p>
          <p v-if="fa.what === 'revoke'" class="banner warn" style="margin:0">{{ t('ad.tgc.f.revoke_warn') }}</p>
          <template v-if="fa.what === 'pay'">
            <label class="f">{{ t('ad.tgc.f.amount') }} ({{ fa.r.currency }})<input v-model="fa.amount" inputmode="decimal" data-testid="atgc-f-amount" /></label>
            <label class="f">{{ t('ad.tgc.f.paid_on') }}<input v-model="fa.paid_on" type="date" data-testid="atgc-f-paid-on" /></label>
            <label class="f">{{ t('ad.tgc.f.ref') }}<input v-model="fa.ref" maxlength="100" data-testid="atgc-f-ref" /></label>
          </template>
          <label class="f">{{ fa.what === 'pay' ? t('ad.tgc.f.note_opt') : t('ad.tgc.p.note') }}<textarea v-model="fa.note" rows="2" maxlength="200" data-testid="atgc-f-note"></textarea></label>
          <div v-if="fa.error" class="banner bad" data-testid="atgc-f-error">{{ fa.error }}</div>
        </div>
        <div class="sheet-foot row" style="gap:8px">
          <button class="btn grow" :disabled="busy" @click="fa.open = false">{{ t('cancel') }}</button>
          <button class="btn primary grow" :disabled="busy" data-testid="atgc-f-do" @click="decideF">{{ t('ad.tgc.f.' + fa.what) }}</button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.r { text-align: end; white-space: nowrap; font-variant-numeric: tabular-nums; }
.nowrap { white-space: nowrap; } .nowrap .btn { margin-inline-start: 6px; }
.field { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.f { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
td { vertical-align: top; }
.acts .btn { margin-inline-start: 6px; margin-bottom: 4px; }
.inner { background: #fcfaf7; }
.subtabs .badge { margin-inline-start: 4px; }
.num { width: 110px; text-align: end; }
</style>

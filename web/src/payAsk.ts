// 让 TA 帮忙付款 as the store sees it (docs/PAY_FOR_ME_DESIGN.md §7): who pays a
// customer's order for them, how far it is, and the friend's transfer to look at.
import { ApiError, post } from './api'
import { channelName } from './checkout'
import { extend, has, t } from './i18n'
import type { Order, PayChannel } from './types'
import type { PayClaim } from './groupRuns'

// DeskPayAsk: pay_asks_store.go
export interface DeskPayAsk {
  status: 'waiting' | 'asking' | 'paying' | 'checking' | 'paid'; timing: 'first' | 'later'
  payer?: string; payer_phone?: string; amount: number; how?: 'credit' | 'transfer'
  expires_at?: string; hold_until?: string; paid_at?: string; claim?: PayClaim; closed?: boolean
}

extend({
  'df.tab': ['等人付款', 'Waiting for a friend'],
  'df.tag_who': ['代付 · {n}', 'Paid by {n}'],
  'df.tag_check': ['代付 · 等核对', 'Friend paid · to check'],
  'df.tag_wait': ['等人付款', 'Waiting for a friend'],
  'df.not_yet': ['还不用做', 'Nothing to do yet'],
  'df.left': ['还剩 {n} 分钟', '{n} min left'],
  'df.l.asking': ['在找人代付', 'Asking a friend to pay'],
  'df.l.paying': ['{n} 正在付', '{n} is paying now'],
  'df.l.checking': ['{n} 转账 {m}', '{n} sent it by {m}'],
  'df.l.credit': ['余额已付 {t}', 'Paid from a balance {t}'],
  'df.l.transfer': ['{m} 已收款', 'Received by {m}'],
  // the order's page
  'df.p.waiting': ['这张单在等朋友帮忙付款，还不用做：付好（或交了转账截图）才会响铃、进待接单，到 {t} 没人付就自己取消。', 'This order waits for a friend to pay it. Nothing to do yet: once they pay, or send a transfer, it rings and can be accepted. Unpaid by {t} it is cancelled by itself.'],
  'df.p.paying': ['{n} 正在帮顾客付这张单，{t} 前留给 TA 付。', '{n} is paying this order for the customer and has until {t}.'],
  'df.p.asking': ['顾客在找朋友帮忙付。没人付就照旧货到付款，不影响做单。', 'The customer is asking a friend to pay. If nobody does, it is paid on delivery as usual; carry on with the order.'],
  'df.p.paid_credit': ['{n} 用店铺余额帮顾客付的：退款、多收的钱只退给 {n}，这张单也不能再加商品。', 'Paid by {n} for the customer, from their store balance: refunds and money back go to {n} only, and nothing more can be added to this order.'],
  'df.p.paid_transfer': ['{n} 转账（{m}）帮顾客付的：退款、多收的钱只退给 {n}，这张单也不能再加商品。', 'Paid by {n} for the customer, by transfer ({m}): refunds and money back go to {n} only, and nothing more can be added to this order.'],
  'df.c.title': ['核对朋友的转账', "Check the friend's transfer"],
  'df.c.look': ['看截图', 'Look at it'],
  'df.c.who': ['谁付的', 'Who paid'],
  'df.c.for': ['{a} 帮 {b} 付', '{a}, for {b}'],
  'df.c.amount': ['要收', 'To receive'],
  'df.c.to': ['转到', 'Sent to'],
  'df.c.ref': ['交易号', 'Reference'],
  'df.c.at': ['几点交的', 'Sent at'],
  'df.c.warn': ['先在自己的 {m} 里看到这笔 {s} 真的到账，再点已收款。截图能做假。', 'First see these {s} in your own {m}, then say it came. A screenshot can be made up.'],
  'df.c.warn_closed': ['这张单已经取消了：钱到了就点已收到，{s} 全部退给 {n}；没到就点没收到。', 'This order was cancelled. If the money came, say so and give all {s} back to {n}; if not, say it did not come.'],
  'df.c.ok': ['已收款', 'Received'],
  'df.c.ok_accept': ['已收款，接单', 'Received, accept the order'],
  'df.c.ok_closed': ['已收到，要退给 TA', 'Received, to give back'],
  'df.c.no': ['没收到', 'Not received'],
  'df.c.no_h': ['点“没收到”：{n} 可以重新传一次，顾客也可以换人付或自己付。', '“Not received” lets {n} send it again; the customer can also ask somebody else or pay it themselves.'],
  'df.c.no_ask': ['确定没收到这笔 {s}？{n} 会看到“店铺没收到”。', 'Sure these {s} did not come? {n} will be told that the store did not receive it.'],
  'df.c.loading': ['正在读截图…', 'Loading the screenshot…'],
  'df.c.no_pic': ['截图打不开，点这里再试', 'The screenshot did not load: try again'],
  'df.c.big': ['点开看大图', 'Open it larger'],
  'df.c.no_perm': ['要有“处理订单”的权限才能核对', 'Checking it needs the right to handle orders'],
  'df.c.done': ['已收款，这张单是 {n} 付的', 'Received: {n} paid this order'],
  'df.c.refused': ['已告诉 {n} 没收到', '{n} was told it did not come'],
  // giving money back (RefundSheet, OverpaidSheet, 核款)
  'df.r.hint': ['这张单的钱是 {n} 付的，只能退给 {n}，不退给下单的顾客。', '{n} paid this order: money goes back to {n} only, not to the customer who ordered.'],
  'df.r.to_money': ['转回给 {n}', 'Money back to {n}'],
  'df.r.to_credit': ['退进 {n} 的店铺余额', "Into {n}'s store balance"],
  'df.r.back': ['退给 {n}', 'To {n}'],
  'df.r.gave': ['已退给 {n}', 'Given back to {n}'],
  'df.ticket': ['已付（代付）', 'Paid (by a friend)'],
  // why the store's word on it was refused; what else is refused because of it: api.ts
  'df.e.PAY_CHANGED': ['这张单的应付变多了，这笔转账不够。先点“没收到”，让 TA 按新的金额重新转', 'The order comes to more than this transfer now. Say it did not come and ask for the new amount'],
  'df.e.RUN_PAY_OTHER': ['TA 又重新传了一张截图，请看新的那张', 'They sent another screenshot meanwhile: look at the new one'],
  'df.e.INVALID_STATE': ['已经有人处理过这笔转账了', 'Somebody has answered this transfer already'],
  // 收款码 and 进阶功能
})

// waiting: an order nobody here does anything with yet (DF3)
export const awaitingFriend = (o: Pick<Order, 'awaiting_payer'>) => !!o.awaiting_payer
// toCheck: a friend's transfer waits for the store's word
export const toCheck = (o: Pick<Order, 'pay_ask'>) => o.pay_ask?.status === 'checking'
export const payerOf = (o: Pick<Order, 'pay_ask'>) => o.pay_ask?.status === 'paid' ? o.pay_ask.payer ?? '' : ''
const method = (c?: PayClaim) => c?.method ?? ''
export const payClock = (iso: string | undefined, tz?: string) =>
  iso ? new Date(iso).toLocaleTimeString('en-GB', { timeZone: tz || undefined, hour: '2-digit', minute: '2-digit' }) : ''

// askTag and askLine are the payment column's: whose the money is, and where it is.
export function askTag(p: DeskPayAsk): string {
  if (p.status === 'waiting' || p.status === 'paying' && p.timing === 'first') return t('df.tag_wait')
  if (p.status === 'checking') return t('df.tag_check')
  return p.status === 'paid' ? t('df.tag_who', { n: p.payer ?? '' }) : ''
}
export function askLine(p: DeskPayAsk, now: number, tz?: string): string {
  const left = () => p.expires_at ? t('df.left', { n: Math.max(0, Math.ceil((new Date(p.expires_at).getTime() - now) / 60000)) }) : ''
  switch (p.status) {
    case 'waiting': return left()
    case 'asking': return t('df.l.asking')
    case 'paying': return t('df.l.paying', { n: p.payer ?? '' })
    case 'checking': return t('df.l.checking', { n: p.payer ?? '', m: method(p.claim) })
    default: return p.how === 'credit' ? t('df.l.credit', { t: payClock(p.paid_at, tz) }) : t('df.l.transfer', { m: method(p.claim) })
  }
}
// askSays is the order's page's line of it, but while there is a transfer to look at (PayAskDesk.vue)
export function askSays(p: DeskPayAsk, tz?: string): string {
  switch (p.status) {
    case 'waiting': return t('df.p.waiting', { t: payClock(p.expires_at, tz) })
    case 'paying': return t('df.p.paying', { n: p.payer ?? '', t: payClock(p.hold_until, tz) })
    case 'asking': return t('df.p.asking')
    case 'paid': return t(p.how === 'credit' ? 'df.p.paid_credit' : 'df.p.paid_transfer', { n: p.payer ?? '', m: method(p.claim) })
    default: return ''
  }
}

export const decidePayAsk = (orderId: number, claim: number, ok: boolean) => post<Order>(`/merchant/orders/${orderId}/pay-ask`, { ok, claim })

export function payAskErr(e: unknown): string {
  if (e instanceof ApiError && has('df.e.' + e.code)) return t('df.e.' + e.code)
  return (e as Error)?.message ?? String(e)
}
export const claimWay = (c: PayClaim, ways: PayChannel[] | undefined) => {
  const w = ways?.find(x => x.id === c.channel_id)
  return w ? channelName(w, c.method) : c.method
}

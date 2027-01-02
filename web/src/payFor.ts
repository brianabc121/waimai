// 让 TA 帮忙付款 as customers see it (docs/PAY_FOR_ME_DESIGN.md §4–§6): the one
// who asks (the checkout, the order's page, who to send it to), the card in the
// chats, and the friend's page /pay/<code>. Every amount is the server's; the
// pages add and take away nothing. Texts are [zh, en]; the other languages are
// in locales/. The prefix is dfc. (the store's is df., payAsk.ts).
import { ApiError, get, newKey, post, upload } from './api'
import { extend, has, mn, money, t } from './i18n'
import type { PostFace } from './posts'
import type { RunPayWay } from './runs'
import type { PayClaim } from './groupRuns'
import type { GroupFace } from './groups'
import type { Order } from './types'

// PayAsk: pay_asks.go
export interface PayAsk {
  code: string; timing: 'first' | 'later'; status: 'open' | 'paying' | 'checking' | 'paid' | 'expired' | 'ended'
  end_reason?: 'self' | 'withdrawn' | 'closed' | 'handed'; note: string; amount: number; currency: string
  expires_at?: string; hold_until?: string; mine?: boolean; paid_how?: 'credit' | 'transfer'; paid_at?: string
}
export interface PayAskGood { name: string; name_en?: string; pic?: string; qty: number; amount: number }
// PayAskCard: pay_asks_chat.go; role: whose the request is to who reads it ('' not signed in)
export interface PayAskCard extends PayAsk {
  asker: PostFace; store: string; logo?: string; goods: PayAskGood[]; pieces: number; payer?: PostFace; role: 'asker' | 'friend' | ''; declined?: boolean
}
// PayAskPage: pay_asks_page.go
export interface PayAskPage extends PayAskCard {
  lines: { key: 'packaging' | 'delivery' | 'service' | 'tax' | 'off'; amount: number }[]
  signed_in: boolean; balance?: { have: number; left: number; enough: boolean; frozen?: boolean }
  ways: RunPayWay[]; claim?: PayClaim; late?: number
  progress?: PayProgress; pickup?: boolean; back?: number; owed?: number; thanks?: string; chat?: number
  order?: string // to who asked alone: their order's page
}
export type PayProgress = 'shop' | 'making' | 'ready' | 'way' | 'done' | 'closed'
export interface FriendPaySend { friend?: PostFace; chat?: number; group?: { name: string; avatar?: string }; group_id?: number; at: string; seen?: boolean; seen_at?: string; declined?: boolean }
// FriendPay: what an order's own page says of it
export interface FriendPay { can: boolean; need?: number; ask?: PayAsk; payer?: PostFace; sends: FriendPaySend[]; thanks?: string }
export interface PayAskFriend extends PostFace { mutual: boolean; last_at?: string }
export interface PayAskPeople { friends: PayAskFriend[]; groups: (GroupFace & { last_at?: string })[] }
export interface PayAskable {
  token: string; public_no: string; store: string; logo?: string; goods: { name: string; name_en?: string; qty: number; image_url?: string }[]; pieces: number
  amount: number; currency: string; created_at: string; asked?: boolean; expires_at?: string
}
export interface PaidFor extends PayAskCard { progress: PayProgress; pickup?: boolean; back?: number; owed?: number }

export const PAY_NOTE_MAX = 50
const O = (token: string) => `/customer/orders/${token}/pay-ask`
export const askPay = (token: string, note = '') => post<Order>(O(token), { note })
// to: a friend by their handle, or a group customers made
export const sendPayAsk = (token: string, to: { handle?: string; group?: number }, note: string) =>
  post<{ thread?: number; group?: number }>(`${O(token)}/send`, { ...to, note })
export const newPayLink = (token: string) => post<{ code: string }>(`${O(token)}/link`, {})
export const endPayAsk = (token: string, how: 'self' | 'withdrawn') => post<Order>(`${O(token)}/end`, { how })
export const thankPayer = (token: string, words: string) => post<Order>(`${O(token)}/thank`, { words })
export const payAskPeople = () => get<PayAskPeople>('/customer/pay-ask/people')
export const payAskables = async () => (await get<{ orders: PayAskable[] }>('/customer/pay-ask/orders')).orders
export const paidFor = (before = 0) => get<{ orders: PaidFor[]; next: number }>('/customer/paid-for' + (before ? `?before=${before}` : ''))

const P = (code: string) => `/pay/${encodeURIComponent(code)}`
export const payPage = (code: string) => get<PayAskPage>(P(code))
export const takePay = (code: string) => post<PayAskPage>(`${P(code)}/take`, {})
export const leavePay = (code: string) => post<PayAskPage>(`${P(code)}/leave`, {})
export const declinePay = (code: string) => post<PayAskPage>(`${P(code)}/no`, {})
export const payByBalance = (code: string, amount: number, key = newKey()) => post<PayAskPage>(`${P(code)}/balance`, { amount }, { 'Idempotency-Key': key })
export const sendPayProof = (code: string, jpeg: Blob) => upload<{ id: number }>(`${P(code)}/proofs`, jpeg)
export const claimPay = (code: string, x: { channel_id: number; proof_id: number; ref: string; amount: number }) => post<PayAskPage>(`${P(code)}/claim`, x)
export const reportPay = (code: string, reason: string, note: string) => post(`${P(code)}/report`, { reason, note })
export const payCodePic = (code: string, w: RunPayWay) => `/api/v1${P(code)}/codes/${w.channel_id}?v=${w.pic ?? 0}`
// a person's report has the reasons of a post's (moderation.go)
export const PAY_REPORT_REASONS = ['scam', 'harass', 'fake', 'spam', 'other'] as const

export const payPath = (code: string) => `/pay/${code}`
export const payLink = (code: string) => location.origin + payPath(code)
// where an order one paid is, in a word
export const progressText = (at: PayProgress, pickup?: boolean) => t('dfc.d.' + (at === 'done' && pickup ? 'done_pickup' : at))
export const live = (p: Pick<PayAsk, 'status'>) => p.status === 'open' || p.status === 'paying' || p.status === 'checking'
// left: the time to iso as m:ss, '' once it is past; now is the server's clock
export function left(iso: string | undefined, now: number): string {
  if (!iso) return ''
  const s = Math.floor((new Date(iso).getTime() - now) / 1000)
  return s <= 0 ? '' : `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`
}
// "卤肉饭、牛肉面等 3 件"
export function goodsLine(goods: { name: string; name_en?: string }[], pieces: number): string {
  const names = [...new Set(goods.map(g => mn(g)))].slice(0, 2).join(t('dfc.comma'))
  return t(goods.length > 2 || pieces > goods.length ? 'dfc.goods_more' : 'dfc.goods', { names, n: pieces })
}

// whyOver says why a request can no longer be paid, to who reads it
export function whyOver(p: PayAsk & { role?: string; asker?: PostFace }): string {
  const name = p.asker?.name ?? ''
  if (p.status === 'expired') return t('dfc.over.expired')
  return t(p.end_reason === 'self' ? 'dfc.over.self' : p.end_reason === 'handed' ? 'dfc.over.handed' : p.end_reason === 'closed' ? 'dfc.over.closed' : 'dfc.over.withdrawn', { n: name })
}

// what the server refuses, in words
export function payForError(e: unknown, currency?: string): string {
  if (!(e instanceof ApiError)) return (e as Error)?.message ?? String(e)
  const d = (e.details ?? {}) as Record<string, any>
  if (e.code === 'PAY_ASK_LIMIT') return t('dfc.e.limit_' + (has('dfc.e.limit_' + d.why) ? d.why : 'day'), { n: d.max ?? 0 })
  if (e.code === 'PAY_CHANGED') return typeof d.due === 'number' ? t('dfc.e.PAY_CHANGED', { s: money(d.due, currency) }) : t('dfc.e.PAY_CHANGED_0')
  if (e.code === 'PAY_ASK_BUSY') return t(d.checking ? 'dfc.e.checking' : 'dfc.e.PAY_ASK_BUSY')
  if (has('dfc.e.' + e.code)) return t('dfc.e.' + e.code)
  return e.message
}

extend({
  'dfc.title': ['让 TA 帮忙付款', 'Ask a friend to pay'],
  'dfc.new': ['新', 'New'],
  'dfc.comma': ['、', ', '],
  'dfc.goods': ['{names}，共 {n} 件', '{names}, {n} items'],
  'dfc.goods_more': ['{names}等 {n} 件', '{names} and more, {n} items'],
  // the checkout
  'dfc.co.sub': ['发给朋友，TA 付了店铺才开始做', 'Sent to a friend: the store starts once they pay'],
  'dfc.co.no_time': ['离打烊或约好的时间太近，来不及等朋友付', 'Too close to closing or to the time you chose to wait for a friend'],
  'dfc.co.sees': ['TA 看得到', 'They see'],
  'dfc.co.sees_h': ['你的昵称和头像、店名、商品、金额', 'Your name and picture, the store, the items, the amount'],
  'dfc.co.hidden': ['TA 看不到', 'They do not see'],
  'dfc.co.hidden_h': ['你的地址、电话、备注、骑手在哪', 'Your address, your number, your notes, where the rider is'],
  'dfc.co.until': ['{time} 前没人付，订单自动取消，不用给钱', 'Unpaid by {time}, the order is cancelled by itself and costs nothing'],
  'dfc.co.credit': ['朋友付整单，这次不扣你的余额', 'A friend pays all of it: your balance is not used this time'],
  'dfc.co.go': ['提交，选谁来付', 'Order, then choose who pays'],
  // who to send it to
  'dfc.to.title': ['请谁帮忙付 {s}？', 'Who could pay {s}?'],
  'dfc.to.search': ['搜昵称或群名', 'Search a name or a group'],
  'dfc.to.friends': ['最近聊过的朋友', 'Friends'],
  'dfc.to.groups': ['我的群（群里谁先付都行）', 'My groups (whoever pays first)'],
  'dfc.to.mutual': ['互相关注', 'You follow each other'],
  'dfc.to.talked': ['聊过', 'You have talked'],
  'dfc.to.group_n': ['自建群 · {n} 人', 'Group · {n} people'],
  'dfc.to.sent': ['已经发过', 'Sent already'],
  'dfc.to.none': ['还没有能直接发的朋友：互相关注的人、私聊里回过你消息的人、你在的群才会出现在这里。可以把链接发到别的地方。', 'Nobody to send it to here yet: people you follow who follow you back, people who answered you in private, and your groups show up here. You can send the link elsewhere.'],
  'dfc.to.not_found': ['没有找到', 'Nobody found'],
  'dfc.to.note_ph': ['写一句话（选填）', 'Add a few words (optional)'],
  'dfc.to.send': ['发给{n}', 'Send to {n}'],
  'dfc.to.pick': ['选一个人或一个群', 'Choose a person or a group'],
  'dfc.to.else': ['或者发到别的地方', 'Or send it elsewhere'],
  'dfc.to.done': ['已经发给{n}', 'Sent to {n}'],
  'dfc.to.see_chat': ['去聊天里看', 'Open the chat'],
  // the link
  'dfc.ln.title': ['发到别的地方', 'Send it elsewhere'],
  'dfc.ln.wechat': ['微信', 'WeChat'],
  'dfc.ln.share': ['分享', 'Share'],
  'dfc.ln.copy': ['复制链接', 'Copy link'],
  'dfc.ln.copied': ['已复制，去粘贴给朋友', 'Copied: paste it to your friend'],
  'dfc.ln.qr': ['二维码', 'QR code'],
  'dfc.ln.scan': ['让朋友扫一扫，帮你付 {s}', 'Your friend scans this to pay {s} for you'],
  'dfc.ln.words': ['我在{store}点了单，能帮我付 {s} 吗？', 'I ordered from {store}. Could you pay {s} for me?'],
  'dfc.ln.safe': ['谁拿到链接都能帮你付，看得到你的昵称、店名、商品和金额。发错了就换一个链接。', 'Anyone with the link can pay for you, and sees your name, the store, the items and the amount. Sent it to the wrong place? Change the link.'],
  'dfc.ln.reset': ['换一个链接', 'Change the link'],
  'dfc.ln.reset_ask': ['换了以后，旧链接和旧二维码马上打不开。聊天里发过的卡片不受影响。', 'The old link and QR code stop working at once. Cards sent in chats go on.'],
  'dfc.ln.reset_done': ['已经换好，旧链接作废了', 'Changed: the old link no longer works'],
  // the one who asked, waiting
  'dfc.w.head': ['等朋友付 {s}', 'Waiting for a friend to pay {s}'],
  'dfc.w.head_who': ['等{n}付 {s}', 'Waiting for {n} to pay {s}'],
  'dfc.w.first': ['朋友付好，店铺才开始做。', 'The store starts once a friend has paid.'],
  'dfc.w.until': ['{time} 前没人付，订单自动取消，不用给钱。', 'Unpaid by {time}, the order is cancelled by itself and costs nothing.'],
  'dfc.w.paying': ['{n} 正在付', '{n} is paying now'],
  'dfc.w.paying_h': ['给 TA 留了 {left}，这时候先不能取消、换链接或改成自己付，免得 TA 转了钱单却没了。', 'Held for them for {left}. Until then it cannot be cancelled, changed or paid by yourself, so that they do not pay for nothing.'],
  'dfc.w.checking': ['{n} 转账了，店铺在核对', '{n} sent a transfer: the store is checking it'],
  'dfc.w.checking_h': ['店铺看到钱到账就开始做。', 'The store starts as soon as it sees the money.'],
  'dfc.w.not_sent': ['还没发给谁', 'Not sent to anybody yet'],
  'dfc.w.not_sent_h': ['选一个朋友，或者把链接发出去', 'Choose a friend, or send the link'],
  'dfc.w.sent_to': ['已经发给{n}', 'Sent to {n}'],
  'dfc.w.opened': ['{n}打开看过', '{n} opened it'],
  'dfc.w.seen': ['看过了', 'Seen'],
  'dfc.w.seen_ago': ['{n} 分钟前看过', 'Seen {n} min ago'],
  'dfc.w.seen_now': ['刚刚看过', 'Seen just now'],
  'dfc.w.unseen': ['还没看', 'Not seen yet'],
  'dfc.w.declined': ['这次不方便', 'Cannot this time'],
  'dfc.w.step_pay': ['等朋友付款', 'A friend pays'],
  'dfc.w.step_shop': ['店铺接单、开始做', 'The store accepts and starts'],
  'dfc.w.step_way': ['送到你手上', 'Delivered to you'],
  'dfc.w.step_pickup': ['到店取走', 'You pick it up'],
  'dfc.w.more': ['再发给别人', 'Send it to somebody else'],
  'dfc.w.more_h': ['谁先付算谁，只收一次钱', 'Whoever pays first: it is paid only once'],
  'dfc.w.send': ['选谁来付', 'Choose who pays'],
  'dfc.w.self': ['不等了，我自己付', "I'll pay it myself"],
  'dfc.w.self_cod': ['改成货到付款，店铺马上开始', 'Cash on delivery: the store gets it at once'],
  'dfc.w.self_pickup': ['改成到店付，店铺马上开始', 'Pay at the store: it gets the order at once'],
  'dfc.w.self_ask': ['不等朋友了，改成自己付？发出去的申请会作废，店铺马上收到这张单。', 'Stop waiting and pay it yourself? The requests you sent end, and the store gets the order at once.'],
  'dfc.w.cancel': ['取消订单', 'Cancel the order'],
  'dfc.w.cancel_h': ['券和活动名额退回给你', 'Your coupons and offers come back to you'],
  'dfc.w.declined_by': ['{n} 这次不方便', '{n} cannot this time'],
  'dfc.w.declined_by_h': ['换个人，或者自己付', 'Ask somebody else, or pay it yourself'],
  // the order's page, of an order the store has
  'dfc.o.ask_h': ['还没付的 {s}，可以发给朋友帮你付。店铺照常做，没人付就照旧自己付。', 'A friend can pay the {s} that is left. The store carries on as usual; if nobody pays, you do.'],
  'dfc.o.go': ['找人付', 'Ask'],
  'dfc.o.asking': ['在找朋友付 {s}', 'Asking a friend to pay {s}'],
  'dfc.o.asking_h': ['店铺照常做单。没人付就照旧自己付。', 'The store carries on as usual. If nobody pays, you do.'],
  'dfc.o.stop': ['不找了', 'Stop asking'],
  'dfc.o.stop_ask': ['撤掉这个申请？发出去的卡片和链接会作废，单照做，照旧自己付。', 'Take the request back? Cards and links you sent end; the order goes on and you pay it as usual.'],
  'dfc.o.paid': ['{n} 帮你付了 {s}', '{n} paid {s} for you'],
  'dfc.o.paid_h': ['要是退款，退给 {n}，不退给你。这张单不能再加商品，要加请另外下一单。', 'If anything is refunded it goes to {n}, not to you. Nothing more can be added to this order: place another one.'],
  'dfc.o.thank': ['谢谢 TA', 'Say thank you'],
  'dfc.o.thank_q1': ['谢谢{n}！', 'Thank you, {n}!'],
  'dfc.o.thank_q2': ['太救急了，下次我请', 'You saved me. Next one is on me'],
  'dfc.o.thank_q3': ['请你喝奶茶 🧋', 'Milk tea is on me 🧋'],
  'dfc.o.thank_ph': ['自己写一句', 'Write your own'],
  'dfc.o.thanked': ['你说：{s}', 'You said: {s}'],
  'dfc.o.send': ['发送', 'Send'],
  'dfc.o.expired': ['等朋友付款超时，订单取消了，没有收钱', 'Nobody paid in time: the order was cancelled and nothing was charged'],
  // the card in a chat
  'dfc.c.ask': ['请你帮忙付款', 'Could you pay this?'],
  'dfc.c.mine': ['请 TA 帮忙付款', 'You asked for a payment'],
  'dfc.c.left': ['还剩 {t}', '{t} left'],
  'dfc.c.to_pay': ['要付', 'To pay'],
  'dfc.c.was': ['付了', 'Paid'],
  'dfc.c.no': ['这次不了', 'Not this time'],
  'dfc.c.pay': ['帮 TA 付', 'Pay it'],
  'dfc.c.said_no': ['你说了这次不了，想付还能付', 'You said not this time. You still can'],
  'dfc.c.track': ['看进度、换人付', 'Progress, or ask others'],
  'dfc.c.safe': ['先确认是你认识的人。钱付给店铺，不是付给对方', 'Make sure you know them. The money goes to the store, not to them'],
  'dfc.c.paying': ['{n} 正在付', '{n} is paying'],
  'dfc.c.paying_me': ['你正在付', 'You are paying'],
  'dfc.c.paying_h': ['{n} 正在付，先等等，免得两个人都付了。', '{n} is paying: wait a little, so that it is not paid twice.'],
  'dfc.c.go_on': ['接着付', 'Go on paying'],
  'dfc.c.checking': ['店铺在核对', 'The store is checking'],
  'dfc.c.checking_h': ['{n} 转账了，店铺看到钱到账就算付好。', '{n} sent a transfer: it is paid once the store sees the money.'],
  'dfc.c.checking_me': ['你的转账截图交给店铺了，等店铺核对。', 'The store has your screenshot and is checking it.'],
  'dfc.c.paid': ['{n} 已付', '{n} paid'],
  'dfc.c.paid_me': ['你已付', 'You paid'],
  'dfc.c.paid_h': ['{n} 付好了，别人不用再付。', '{n} paid it: nobody else needs to.'],
  'dfc.c.see': ['看看', 'Open'],
  'dfc.c.over': ['不用付了', 'Nothing to pay'],
  'dfc.c.expired': ['过期了', 'Too late'],
  'dfc.c.gone': ['这张付款申请看不到了', 'This request can no longer be seen'],
  'dfc.sys': ['{a} 帮{b}付了 {s}', '{a} paid {s} for {b}'],
  // why it is over
  'dfc.over.expired': ['没人在时间内付，订单取消了，没有收钱。', 'Nobody paid in time: the order was cancelled and nothing was charged.'],
  'dfc.over.self': ['{n} 改成自己付了。', '{n} pays it themselves now.'],
  'dfc.over.withdrawn': ['{n} 撤掉了这个申请。', '{n} took the request back.'],
  'dfc.over.closed': ['订单取消了。', 'The order was cancelled.'],
  'dfc.over.handed': ['单已经送出或取走，不用付了。', 'The order has left the store: nothing to pay here.'],
  // the friend's page
  'dfc.p.title': ['帮 TA 付款', 'Pay for a friend'],
  'dfc.p.asks': ['{n}请你帮忙付款', '{n} asks you to pay'],
  'dfc.p.to': ['付给{store}', 'To {store}'],
  'dfc.p.l.packaging': ['包装费', 'Packaging'],
  'dfc.p.l.delivery': ['配送费', 'Delivery fee'],
  'dfc.p.l.service': ['服务费', 'Service charge'],
  'dfc.p.l.tax': ['税', 'Tax'],
  'dfc.p.l.off': ['优惠', 'Discounts'],
  'dfc.p.how': ['怎么付', 'How to pay'],
  'dfc.p.balance': ['用我在这家店的余额', 'My balance at this store'],
  'dfc.p.balance_ok': ['有 {have}，付完剩 {left}，立刻到账', 'You have {have}; {left} stays after. Paid at once'],
  'dfc.p.balance_short': ['有 {have}，不够付整单', 'You have {have}: not enough for all of it'],
  'dfc.p.balance_frozen': ['余额被店铺冻结了，用不了', 'The store froze your balance: it cannot be used'],
  'dfc.p.transfer': ['扫店铺收款码转账', "Transfer to the store's code"],
  'dfc.p.transfer_h': ['{ways} · 付完传截图，店铺核对', '{ways} · send the screenshot, the store checks it'],
  'dfc.p.no_way': ['这家店现在没有收款码，余额也不够，付不了。告诉 {n} 换个办法。', 'The store has no payment code now and your balance is not enough. Tell {n} to find another way.'],
  'dfc.p.warn': ['先确认是你认识的人。钱付给店铺；以后退款也只退给你，不会退给{n}。', 'Make sure you know them. The money goes to the store, and any refund comes back to you, never to {n}.'],
  'dfc.p.pay_balance': ['用余额付 {s}', 'Pay {s} from my balance'],
  'dfc.p.sure': ['用你在{store}的余额付 {s}？付完剩 {left}。', 'Pay {s} from your balance at {store}? {left} stays after.'],
  'dfc.p.go_transfer': ['去转账 {s}', 'Transfer {s}'],
  'dfc.p.sign_in': ['登录后帮 TA 付', 'Sign in to pay'],
  'dfc.p.sign_in_h': ['登录是为了知道钱是谁付的：要是退款，退回给你。', 'Signing in tells the store who paid: if there is a refund, it comes back to you.'],
  'dfc.p.stranger': ['不认识对方？', 'You do not know them?'],
  'dfc.p.report': ['举报', 'Report'],
  'dfc.p.report_h': ['举报以后平台会来看。没付款就不会有任何损失。', 'The platform will look at it. You lose nothing unless you pay.'],
  'dfc.p.reported': ['收到举报，谢谢', 'Thank you, we will look at it'],
  'dfc.p.said_no': ['已经告诉{n}这次不方便。想付还能付。', '{n} knows that you cannot this time. You still can.'],
  'dfc.p.taken': ['{n} 正在付这张单', '{n} is paying this order'],
  'dfc.p.taken_h': ['先等等，免得两个人都付了。没付成的话，这里会重新开放。', 'Wait a little, so that it is not paid twice. If it comes to nothing, it opens again here.'],
  'dfc.p.somebody': ['别人', 'Somebody'],
  'dfc.p.paid_other': ['{n} 已经付好了', '{n} has paid it'],
  'dfc.p.paid_other_h': ['不用你付了，谢谢你来看。', 'Nothing for you to pay. Thank you for looking.'],
  'dfc.p.over': ['这张单不用付了', 'Nothing to pay any more'],
  'dfc.p.home': ['回首页', 'Home'],
  'dfc.p.gone': ['找不到这个付款申请：链接不对，或者对方换过链接了', 'No such request: the link is wrong, or it was changed'],
  // the transfer
  'dfc.t.title': ['扫码转账', 'Transfer'],
  'dfc.t.held': ['已经替你留着，{t} 内付完，别人不会重复付', 'Held for you: finish within {t} and nobody else pays it too'],
  'dfc.t.send': ['请转', 'Transfer'],
  'dfc.t.holder': ['收款人 {s}', 'To {s}'],
  'dfc.t.save': ['存二维码到相册', 'Save the QR code'],
  'dfc.t.copy': ['复制金额', 'Copy the amount'],
  'dfc.t.copy_acct': ['复制账号', 'Copy the account'],
  'dfc.t.copied': ['已复制', 'Copied'],
  'dfc.t.proof': ['付款截图', 'Screenshot'],
  'dfc.t.must': ['必须传', 'Required'],
  'dfc.t.pick': ['选截图', 'Choose it'],
  'dfc.t.repick': ['换一张', 'Change it'],
  'dfc.t.private': ['只有店铺看得到，90 天后删除', 'Only the store sees it. Deleted after 90 days'],
  'dfc.t.ref': ['交易号（选填）', 'Reference number (optional)'],
  'dfc.t.done': ['付好了，交给店铺', 'I paid: send it'],
  'dfc.t.note': ['店铺核对到账后才算付好', 'It counts as paid once the store sees the money'],
  'dfc.t.leave': ['先不付了', 'Not now'],
  'dfc.t.big': ['截图太大了，换一张小一点的', 'This picture is too large: choose a smaller one'],
  'dfc.t.unread': ['这张图打不开，换一张', 'This picture cannot be read: choose another'],
  'dfc.t.late': ['已经转了？把截图交给店铺', 'Transferred already? Send the screenshot'],
  'dfc.t.late_h': ['你点过“帮 TA 付”，应付 {s}。要是真的转了，把截图交给店铺：店铺核对后全部退给你。没转就不用管。', 'You had begun to pay {s}. If you did transfer it, send the screenshot: the store checks it and gives all of it back to you. If not, there is nothing to do.'],
  'dfc.t.late_again': ['你点过“帮 TA 付”，应付 {s}。要是真的转了，把截图交给店铺，核对后这张单就算你付的。没转就不用管。', 'You had begun to pay {s}. If you did transfer it, send the screenshot: once checked, the order is paid by you. If not, there is nothing to do.'],
  'dfc.t.checking': ['截图交给店铺了', 'The store has your screenshot'],
  'dfc.t.checking_h': ['店铺看到 {s} 到账就算付好，会通知你。', 'It is paid once the store sees the {s}. We will tell you.'],
  'dfc.t.checking_back': ['这张单已经结束了。店铺看到 {s} 到账后会全部退给你，会通知你。', 'The order is over. Once the store sees the {s} it gives all of it back to you, and we will tell you.'],
  'dfc.t.refused': ['店铺说没收到你的转账。看看是不是转错了，或者截图不清楚，可以重新交一次。', 'The store says your transfer did not come. Check where it went or send a clearer screenshot.'],
  // paid
  'dfc.d.head': ['付好了，{n}会收到通知', 'Paid. {n} has been told'],
  'dfc.d.line_credit': ['付给{store} · 用店铺余额 · {time}', 'To {store} · from your balance · {time}'],
  'dfc.d.line_transfer': ['付给{store} · 转账 · {time}', 'To {store} · by transfer · {time}'],
  'dfc.d.order': ['这张单', 'The order'],
  'dfc.d.rough': ['只显示大概进度', 'Roughly where it is'],
  'dfc.d.you': ['你付好了', 'You paid'],
  'dfc.d.shop': ['等店铺接单', 'Waiting for the store'],
  'dfc.d.making': ['店铺在做', 'The store is on it'],
  'dfc.d.ready': ['做好了，等取', 'Ready to be picked up'],
  'dfc.d.way': ['在路上', 'On its way'],
  'dfc.d.done': ['送到了', 'Delivered'],
  'dfc.d.done_pickup': ['取走了', 'Picked up'],
  'dfc.d.closed': ['订单取消了', 'The order was cancelled'],
  'dfc.d.refund': ['要是退款', 'If refunded'],
  'dfc.d.refund_credit': ['退到你的店铺余额，我们会通知你', 'It goes to your balance at the store, and we tell you'],
  'dfc.d.refund_transfer': ['店铺转回给你，或者退进你的店铺余额，我们会通知你', 'The store sends it back to you, or puts it in your balance, and we tell you'],
  'dfc.d.where': ['在哪再看', 'See it again'],
  'dfc.d.where_h': ['我的订单 › 帮 TA 付的', 'My orders › Paid for friends'],
  'dfc.d.back': ['已经退给你 {s}', '{s} came back to you'],
  'dfc.d.owed': ['店铺要退给你 {s}，店员会处理', 'The store has {s} to give back to you'],
  'dfc.d.chat': ['回到和{n}的聊天', 'Back to the chat with {n}'],
  // the list of what one paid
  'dfc.l.empty': ['还没有帮别人付过单', 'You have not paid for anybody yet'],
  'dfc.l.for': ['帮{n}付', 'For {n}'],
  'dfc.l.back': ['退回 {s}', '{s} back'],
  'dfc.l.owed': ['待退 {s}', '{s} to come back'],
  // from the chats' tools (im/payTool.ts)
  'dfc.s.title': ['让 TA 帮忙付哪一单？', 'Which order?'],
  'dfc.s.none': ['现在没有能找人付的单。没付的外卖和自取单，在出门或取走之前才能找人付。', 'No order a friend could pay now: only delivery and pickup orders not paid yet, until they leave the store.'],
  'dfc.s.sent': ['发出去了', 'Sent'],
  // refusals
  'dfc.e.PAY_ASK_OFF': ['这家店现在不支持朋友代付', 'This store does not take payments by a friend now'],
  'dfc.e.PAY_ASK_NOT': ['这张单不能找人付了：已经付过，或者已经送出、取走', 'This order cannot be paid by a friend any more: it is paid, or has left the store'],
  'dfc.e.PAY_ASK_NO_TIME': ['离打烊或约好的时间太近，来不及等朋友付。选别的付款方式吧', 'Too close to closing or to the time you chose to wait for a friend. Choose another way to pay'],
  'dfc.e.PAY_ASK_OWN': ['自己的申请要朋友来付', 'A friend pays your own request'],
  'dfc.e.PAY_ASK_OVER': ['这张单不用付了', 'Nothing to pay any more'],
  'dfc.e.PAY_TAKEN': ['别人正在付，先等等', 'Somebody else is paying it: wait a little'],
  'dfc.e.PAY_ASK_BUSY': ['朋友正在付这张单，等几分钟再试', 'A friend is paying this order right now: try again in a few minutes'],
  'dfc.e.checking': ['朋友已经转账，店铺在核对，先等等', 'A friend sent a transfer and the store is checking it: wait a little'],
  'dfc.e.PAY_ASK_NOT_YOURS': ['留给你的时间到了，重新点一次“去转账”', 'The time held for you is over: press “Transfer” again'],
  'dfc.e.PAY_ASK_STRANGER': ['只能发给互相关注的人，或者私聊里回过你消息的人。别人可以发链接', 'Only people you follow who follow you back, or who answered you in private. Send others the link'],
  'dfc.e.PAY_CHANGED': ['金额变了，现在是 {s}，看清楚再付', 'The amount changed to {s}: look again before you pay'],
  'dfc.e.PAY_CHANGED_0': ['金额变了，看清楚再付', 'The amount changed: look again before you pay'],
  'dfc.e.CREDIT_SHORT': ['余额不够付整单', 'Your balance is not enough for all of it'],
  'dfc.e.CREDIT_FROZEN': ['余额被店铺冻结了，用不了', 'The store froze your balance: it cannot be used'],
  'dfc.e.RUN_PAY_WAITING': ['截图已经交了，等店铺核对', 'The store has your screenshot and is checking it'],
  'dfc.e.NOT_YOURS': ['这不是你的订单', 'This is not your order'],
  'dfc.e.NOT_FOUND': ['找不到了，可能对方换过链接', 'Not found: the link may have been changed'],
  'dfc.e.STORE_CLOSED': ['店铺已经打烊，不能改成自己付了。可以继续等朋友付，或者取消', 'The store is closed: it cannot be paid by yourself now. Keep waiting, or cancel'],
  'dfc.e.WORDS_BLOCKED': ['这句话里有不能发的内容，改一下', 'These words cannot be sent: change them'],
  'dfc.e.FILE_TOO_LARGE': ['截图太大了，换一张小一点的', 'This picture is too large: choose a smaller one'],
  'dfc.e.limit_open': ['同时最多 {n} 张单在等朋友付，先等前面的付好或者取消', 'At most {n} orders can wait for a friend at a time: let one be paid or cancel it'],
  'dfc.e.limit_day': ['今天找人付的次数用完了（一天最多 {n} 次），换别的付款方式吧', 'You have asked {n} times today, the most for a day. Choose another way to pay'],
  'dfc.e.limit_expired': ['今天连着 {n} 张单都没等到朋友付，明天再用这个功能吧', 'Nobody paid the last {n} orders in time. You can use this again tomorrow'],
  'dfc.e.limit_one': ['这张单已经找过几次人了，不能再找了', 'You have asked for this order several times already'],
})

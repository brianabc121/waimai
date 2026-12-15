// Session cards (次卡, also class packs), tips and the commission report of
// service stores (docs/BOOKING_DESIGN.md §11–§12, docs/SERVICE_DESIGN.md
// §5.12): what the pages read and send, and their texts ([zh, en]).
import { ApiError, get, post, put } from './api'
import { extend, has, money, t } from './i18n'
import { storedErr } from './stored'
import type { CreditCodeSent } from './credit'
export type { OrderTip } from './types'

export interface PackPlan {
  id: number; name: string; name_en: string; item_ids: number[]; item_names: string[]; uses: number; price: number; unit_value: number
  valid_days: number | null; status: 'on' | 'off'; sort: number; sold: number; principal: number
}
export interface PackUse {
  id: number; order_id: number; public_no: string; line_id: number; service: string; staff: string
  value: number; principal: number; discount: number; at: string; returned_at: string | null
}
export interface CustomerPack {
  id: number; branch_id: number; store_name: string; slug: string; customer_id: number; phone: string; currency: string
  name: string; name_en: string; item_ids: number[]; item_names: string[]; uses: number; uses_left: number; price: number; unit_value: number
  principal_left: number; status: 'pending' | 'active' | 'used_up' | 'refunded' | 'cancelled'; expires_at: string | null; expired: boolean
  pay_type: string; pay_method: string; sold_by: string; paid_at: string | null
  refund_reason: '' | 'customer' | 'store' | 'cooling'; refund_paid: number; refund_kept: number; refunded_at: string | null
  created_at: string; use_log: PackUse[]
}
export interface PackChoice { pack_id: number; line_id: number; name: string; uses_left: number; value: number; principal: number; discount: number }
export interface PackRefundQuote { reason: string; principal: number; used: number; paid: number; kept: number; cooling: boolean; currency: string }
export interface PackStarted { pack: CustomerPack; verify: CreditCodeSent }

export interface CommissionRule { category_id: number; name: string; chosen_bp: number; any_bp: number; set: boolean }
export interface CommissionSettings { rules: CommissionRule[]; goods_bp: number; sales_bp: number; extend_any: boolean }
export interface CommissionLine {
  kind: 'service' | 'goods' | 'pack' | 'stored' | 'refund' | 'pack_back' | 'stored_back'; order_id: number; public_no: string; at: string
  name: string; category: string; chosen: boolean; extend: boolean; order_total: number
  net: number; tax: number; round_share: number; base: number; rate_bp: number; amount: number
}
export interface CommissionRow {
  staff_id: number; user_id: number; name: string; level: string; guests: number; services: number; chosen: number
  service: number; goods: number; sales: number; back: number; tips: number; commission: number; lines: CommissionLine[]
}
export interface CommissionReport {
  from: string; to: string; currency: string; timezone: string; rows: CommissionRow[]; total: CommissionRow; settings: CommissionSettings
}
export interface MyCommission { branch_id: number; branch_name: string; report: CommissionReport }

const B = (bid: number) => `/merchant/branches/${bid}`
export interface PacksInfo { enabled: boolean; cooling_days: number; cap: number; currency: string; timezone: string; principal: number }
export const packPlans = (bid: number) => get<{ items: PackPlan[]; info: PacksInfo }>(`${B(bid)}/pack-plans`)
export const savePackPlan = (bid: number, id: number, body: unknown) =>
  (id ? put<{ id: number }>(`${B(bid)}/pack-plans/${id}`, body) : post<{ id: number }>(`${B(bid)}/pack-plans`, body))
// a customer's cards: the number goes in the body, out of the address (review R37)
export const branchPacks = (bid: number, phone = '') =>
  (phone ? post<{ items: CustomerPack[] }>(`${B(bid)}/pack-lookup`, { phone }) : get<{ items: CustomerPack[] }>(`${B(bid)}/packs`)).then(r => r.items)
export const startPackSale = (bid: number, body: { phone: string; plan_id: number }) => post<PackStarted>(`${B(bid)}/packs`, body)
export const confirmPackSale = (bid: number, id: number, body: { pay_type: string; pay_channel_id: number; verify: { id: number; code: string } },
  headers?: Record<string, string>) => post<CustomerPack>(`${B(bid)}/packs/${id}/confirm`, body, headers)
export const cancelPackSale = (bid: number, id: number) => post(`${B(bid)}/packs/${id}/cancel`)
export const packRefundQuote = (bid: number, id: number, reason: string) =>
  get<PackRefundQuote>(`${B(bid)}/packs/${id}/refund?reason=${encodeURIComponent(reason)}`) // F01-13
export const refundPack = (bid: number, id: number, body: { reason: string; pay_type: string; method: string; note: string; expect?: number },
  headers?: Record<string, string>) => post<PackRefundQuote>(`${B(bid)}/packs/${id}/refund`, body, headers)
export const myPacks = (bid: number) => get<{ items: CustomerPack[] }>(`/customer/store-credits/${bid}/packs`).then(r => r.items)
export const refundTip = (bid: number, tip: number, note: string) => post(`${B(bid)}/tips/${tip}/refund`, { note })
export const commissionSettings = (bid: number) => get<CommissionSettings>(`${B(bid)}/commission/settings`)
export const saveCommissionSettings = (bid: number, body: CommissionSettings) => put(`${B(bid)}/commission/settings`, body)
export const commissionReport = (bid: number, from: string, to: string) =>
  get<CommissionReport>(`${B(bid)}/commission?from=${from}&to=${to}`)
export const commissionFile = (bid: number, from: string, to: string, lang: string) =>
  `/api/v1${B(bid)}/commission?from=${from}&to=${to}&format=xlsx&lang=${lang}`
export const myCommission = (from = '', to = '') =>
  get<{ stores: MyCommission[] }>(`/work/commission${from ? `?from=${from}&to=${to}` : ''}`).then(r => r.stores)

export function packErr(e: unknown): string {
  if (e instanceof ApiError) {
    const vars = { cap: typeof e.details?.cap === 'number' ? money(e.details.cap, e.details.currency) : '' }
    if (has(`pk.err.${e.code}`)) return t(`pk.err.${e.code}`, vars)
  }
  return storedErr(e)
}

// "3 / 10 次" and the like
export const usesText = (p: { uses_left: number; uses: number }) => t('pk.uses_left', { n: p.uses_left, all: p.uses })
export const pct = (bp: number) => `${bp % 100 ? (bp / 100).toFixed(2).replace(/0$/, '') : bp / 100}%`

extend({
  // the store: 市场营销 → 次卡
  'pk.title': ['次卡 / 课包', 'Session cards'],
  'pk.sub': ['一次买、多次用：“剪发 10 次 ₱2,500”“瑜伽 20 节”。按储值的一种记账，结账时当付款方式用，订单金额不变', 'Bought once, used many times: "10 haircuts ₱2,500", "20 yoga classes". Kept like stored value and used as a way to pay at checkout; the order amount does not change'],
  'pk.off': ['平台还没在这个国家开放次卡。', 'Session cards are not open in this country yet.'],
  'pk.plans': ['在卖的卡', 'Cards on sale'], 'pk.new': ['新建次卡', 'New card'], 'pk.edit': ['修改', 'Edit'],
  'pk.none': ['还没有次卡。建一张，顾客到店就能买。', 'No cards yet. Set one up and guests can buy it at the store.'],
  'pk.f.name': ['卡名', 'Name'], 'pk.f.name_ph': ['例如：剪发 10 次', 'e.g. 10 haircuts'],
  'pk.f.items': ['能抵哪些服务', 'Services it pays for'], 'pk.f.items_hint': ['选几个就是几个里任选一个，每次抵一个', 'Pick several and any one of them is paid, one per use'],
  'pk.f.uses': ['次数', 'Uses'], 'pk.f.price': ['售价', 'Price'],
  'pk.f.unit': ['卡上写的单次原价', 'Value of one use shown on the card'], 'pk.f.unit_hint': ['默认取第一个服务的价钱，只用来显示能省多少', "The first service's price by default; only to show what the guest saves"],
  'pk.f.valid': ['有效期（天）', 'Valid for (days)'], 'pk.f.valid_hint': ['空着就是不过期', 'Leave empty for no expiry'],
  'pk.f.on': ['在卖', 'On sale'], 'pk.f.save': ['保存', 'Save'], 'pk.f.cancel': ['取消', 'Cancel'],
  'pk.saved': ['已保存', 'Saved'],
  'pk.st.on': ['在卖', 'On sale'], 'pk.st.off': ['停卖', 'Not on sale'],
  'pk.price_uses': ['{n} 次', '{n} uses'], 'pk.per_use': ['每次 {amt}', '{amt} a use'], 'pk.save_pct': ['比单次买省 {pct}', '{pct} less than one at a time'],
  'pk.never': ['不过期', 'No expiry'], 'pk.days': ['{n} 天内有效', 'Valid {n} days'],
  'pk.sold': ['卖出 {n} 张，顾客手里还有 {amt}', '{n} sold, guests hold {amt}'],
  'pk.owed': ['顾客手里的次卡本金', 'What guests hold on cards'],
  'pk.cards': ['卖出的卡', 'Cards sold'], 'pk.search': ['按手机号找', 'Find by phone'], 'pk.find': ['查找', 'Find'],
  'pk.c.time': ['买卡时间', 'Bought'], 'pk.c.customer': ['顾客', 'Guest'], 'pk.c.card': ['卡', 'Card'], 'pk.c.left': ['剩余', 'Left'],
  'pk.c.principal': ['剩余本金', 'Principal left'], 'pk.c.status': ['状态', 'Status'], 'pk.c.by': ['经手', 'Sold by'],
  'pk.cs.pending': ['等确认收款', 'Waiting for payment'], 'pk.cs.active': ['可用', 'In use'], 'pk.cs.used_up': ['已用完', 'Used up'],
  'pk.cs.refunded': ['已退卡', 'Given back'], 'pk.cs.cancelled': ['已取消', 'Cancelled'], 'pk.cs.expired': ['已过期', 'Expired'],
  'pk.uses_left': ['剩 {n} / {all} 次', '{n} of {all} left'],
  'pk.expires': ['{day} 到期', 'Expires {day}'],
  'pk.log': ['使用记录', 'Uses'], 'pk.log_none': ['还没用过', 'Not used yet'],
  'pk.log_line': ['{service} · 抵 {value}（本金 {p} + 次卡优惠 {d}）', '{service} · paid {value} (principal {p} + card discount {d})'],
  'pk.log_back': ['已退回', 'Given back'],

  // the counter: 点单 → 会员充值 → 买次卡
  'pk.d.tab_topup': ['充值', 'Top up'], 'pk.d.tab_pack': ['买次卡', 'Sell a card'],
  'pk.d.hint': ['输入顾客手机号、选卡，顾客收到验证码念给你；收到钱再确认，卡才开出来', "Enter the guest's phone and pick a card; they read you the texted code. Confirm once the money is here and the card is theirs"],
  'pk.d.pick': ['选卡', 'Pick a card'], 'pk.d.none': ['店里还没有在卖的次卡', 'The store sells no cards yet'],
  'pk.d.sell': ['卖 {name}，收 {amt}', 'Sell {name} for {amt}'], 'pk.d.ok': ['已收到 {amt}，开卡', 'Received {amt}: open the card'],
  'pk.d.done': ['已给 {p} 开卡：{name}', 'Card {name} opened for {p}'], 'pk.d.approve': ['开这张大额次卡', 'Open this large card'],

  // giving a card back
  'pk.r.btn': ['退卡', 'Give back'], 'pk.r.title': ['退卡：{name}', 'Give back {name}'],
  'pk.r.reason': ['原因', 'Reason'], 'pk.r.customer': ['顾客原因', "The guest's reason"], 'pk.r.store': ['门店原因（关门、换老板）', "The store's reason (closing, new owner)"],
  'pk.r.cooling': ['冷静期内全退', 'Full refund in the cooling-off days'],
  'pk.r.rule_customer': ['退 售价 − 已用各次的抵扣金额（不少于 0），已享的次卡优惠扣回', 'Pays the price less what each use paid (never below 0); the card discount used is kept back'],
  'pk.r.rule_store': ['剩余本金全退', 'Pays back all the principal left'],
  'pk.r.quote': ['剩余本金 {p}，已用抵扣 {u}：退 {paid}，扣回 {kept}', 'Principal left {p}, uses paid {u}: pay back {paid}, keep {kept}'],
  'pk.r.way': ['怎么退给顾客', 'Paid back by'], 'pk.r.note': ['说明', 'Note'], 'pk.r.note_ph': ['例如：搬家了', 'e.g. moving away'],
  'pk.r.ok': ['退 {amt}', 'Pay back {amt}'], 'pk.r.done': ['已退卡，退了 {amt}', 'Card given back: {amt} paid'],
  'pk.r.ask': ['退卡以后这张卡不能再用，确定吗？', 'The card cannot be used after this. Go ahead?'],
  'pk.r.back': ['次卡抵的 {s} 退回次卡（按次数退回）', 'The {s} a card paid goes back to the card as uses'],
  'pk.r.ok_pack': ['退回次卡', 'Give the use back'], 'pk.r.done_pack': ['已按次数退回次卡', 'The use went back to the card'],
  'pk.pt.cash': ['现金', 'Cash'], 'pk.pt.transfer': ['转账', 'Transfer'], 'pk.pt.online': ['电子钱包', 'E-wallet'], 'pk.pt.other': ['其他', 'Other'],

  // checkout
  'pk.k.title': ['用次卡', 'Use a card'],
  'pk.k.use': ['{name} 抵 {value}', '{name} pays {value}'],
  'pk.k.left': ['剩 {n} 次', '{n} left'],
  'pk.k.line': ['次卡抵扣', 'Paid by cards'],
  'pk.k.paid_by': ['次卡「{name}」抵 {value}', 'Card "{name}" paid {value}'],
  'tip.title': ['小费', 'Tips'], 'tip.add': ['加小费', 'Add a tip'], 'tip.to': ['给谁', 'To'], 'tip.amount': ['金额', 'Amount'],
  'tip.hint': ['小费不进订单金额、不计税、不算提成，店里自己转给服务人员', 'A tip is not part of the bill: no tax, no commission; the store passes it on'],
  'tip.way': ['小费怎么付', 'Tip paid by'], 'tip.same': ['和账单一样', 'Like the bill'],
  'tip.line': ['小费 · {name}', 'Tip · {name}'], 'tip.with': ['应付 {due} + 小费 {tips} = {all}', 'Bill {due} + tips {tips} = {all}'],
  'tip.refund': ['退回小费', 'Give back'], 'tip.refund_ask': ['为什么退回这笔小费？', 'Why is this tip given back?'],
  'tip.refunded': ['已退回', 'Given back'], 'tip.remove': ['去掉', 'Remove'],

  // 财务 → 业绩提成
  'pc.title': ['业绩提成', 'Commission'],
  'pc.sub': ['只出报表，不发钱、不进余额；按实收（扣掉活动、券、打折、抹零和改实收的分摊），不含税', 'A report only: nothing is paid or put in a balance. On what each line really brought in (after promotions, coupons, discounts, round-offs), less tax'],
  'pc.rules': ['提成规则', 'Rates'], 'pc.export': ['导出 Excel', 'Export Excel'],
  'pc.c.person': ['服务人员', 'Person'], 'pc.c.guests': ['服务人次', 'Guests'], 'pc.c.chosen': ['指定率', 'Asked for'],
  'pc.c.service': ['服务实收', 'Services'], 'pc.c.goods': ['卖商品实收', 'Goods sold'], 'pc.c.sales': ['卖次卡 / 储值', 'Cards and stored value'],
  'pc.c.back': ['退款扣回', 'Taken back'], 'pc.c.tips': ['小费（不算提成）', 'Tips (no commission)'], 'pc.c.total': ['提成合计', 'Commission'],
  'pc.total': ['合计', 'Total'], 'pc.none': ['这段时间没有业绩。', 'Nothing in this period.'],
  'pc.k.service': ['服务', 'Service'], 'pc.k.goods': ['商品', 'Goods'], 'pc.k.pack': ['卖次卡', 'Card sold'], 'pc.k.stored': ['卖储值', 'Stored value sold'],
  'pc.k.refund': ['退款扣回', 'Refund'], 'pc.k.pack_back': ['退卡扣回', 'Card given back'], 'pc.k.stored_back': ['撤销充值扣回', 'Top-up undone'],
  'pc.how': ['净额 {net} − 税 {tax} − 抹零/改实收分摊 {round} = 基数 {base}', 'Net {net} − tax {tax} − round-off share {round} = base {base}'],
  'pc.rate': ['× {pct} = {amt}', '× {pct} = {amt}'],
  'pc.chosen': ['指定（点钟）', 'Asked for'], 'pc.any': ['不指定（轮钟）', 'Anyone'], 'pc.extend': ['加钟', 'More time'],
  'pc.r.hint': ['按服务分类设两个比例；不设的分类不算提成。店主才能改', 'Two rates per service category; a category without rates earns nothing. Only the owner can change them'],
  'pc.r.cat': ['分类', 'Category'], 'pc.r.set': ['算提成', 'Earns'],
  'pc.r.goods': ['卖商品', 'Goods sold'], 'pc.r.sales': ['卖次卡、储值（按收到的钱）', 'Cards and stored value sold (on the money taken)'],
  'pc.r.extend_any': ['加钟按不指定算', 'More time counts as anyone'], 'pc.r.save': ['保存规则', 'Save rates'], 'pc.r.saved': ['规则已保存', 'Rates saved'],
  'pc.r.owner': ['只有店主能改提成规则', 'Only the owner changes the rates'],
  'pc.r.no_cats': ['还没有服务分类。先在商品管理里给服务建分类。', 'No service categories yet. Make some in Products first.'],

  // the workbench: 我的业绩
  'pc.my': ['我的业绩', 'My performance'], 'pc.my_sub': ['只看自己的；预计提成随每单结账更新，店里自己发', "Yours only; the commission grows with every bill paid, and the store pays it"],
  'pc.my_month': ['本月', 'This month'], 'pc.my_none': ['你还不是服务人员，店里在“排班”里加了你才有业绩。', 'You are not one of the service people yet: the store adds you under Schedule.'],
  'pc.my_tips': ['小费 {amt}', 'Tips {amt}'],

  // 财务 → 对账
  'ck.pt.pack': ['次卡', 'Session cards'],
  'pk.rc.sold': ['卖出 {n} 张', '{n} sold'],
  'pk.rc.used': ['{n} 单用卡抵 {v}（本金 {p}，次卡优惠 {d}）', '{n} orders paid {v} by card (principal {p}, card discount {d})'],
  'pk.rc.back': ['退卡 {n} 张，退出 {v}，扣回 {k}', '{n} given back, {v} paid back, {k} kept'],
  'pk.rc.returned': ['退款退回次卡 {v}', '{v} went back to cards by refunds'],
  'pk.rc.hint': ['卖卡收的钱进卡里（门店欠顾客的），用卡那天才算营业额', 'Money for cards is held for the guests; it counts as takings on the day a card pays'],
  'pk.rc.tips': ['代收小费 · {n} 笔', 'Tips held · {n}'],
  'pk.rc.tips_hint': ['小费不是营业额，店里自己转给服务人员', 'Tips are not takings; the store passes them on'],
  'pk.wr.sold': ['卖次卡（不算收款）', 'Session cards sold (not takings)'], 'pk.wr.tips': ['代收小费（不算收款）', 'Tips held for staff (not takings)'],
  'pk.rc.cash': ['次卡收的现金', 'Cash for cards'], 'pk.rc.cash_tips': ['代收小费（现金）', 'Cash tips held'],

  // the customer: 我的 → 店铺余额 → 次卡
  'pk.me.tab': ['次卡', 'Cards'], 'pk.me.none': ['你在这家店还没有次卡。', 'You have no cards at this store.'],
  'pk.me.paid': ['买卡 {amt}', 'Bought for {amt}'],

  // the platform: per country
  'pk.a.on': ['开放次卡', 'Session cards on'], 'pk.a.cooling': ['冷静期（天，0 = 不设）', 'Cooling-off days (0 = none)'],
  'pk.a.cap_hint': ['上限按储值和次卡合起来算', 'The cap holds stored value and cards together'],

  // booking settings: 该来了
  'bk.cb.title': ['“该来了”提醒', '"Time for your next visit"'],
  'bk.cb.weeks': ['距上次几周提醒一次（0 = 不提醒）', 'Remind after how many weeks (0 = never)'],
  'bk.cb.hint': ['顾客上次来过以后这么久没再约，发一条站内消息请他再约；每次到店最多一条，退订了的不发', 'A guest who has not booked again that long after a visit gets one message to book again; one per visit, never to those who said no more offers'],

  // errors
  'pk.err.PACKS_OFF': ['平台还没在这个国家开放次卡', 'Session cards are not open in this country'],
  'pk.err.PACK_PLAN_GONE': ['这张卡已经停卖了', 'This card is no longer on sale'],
  'pk.err.PACK_NOT_PENDING': ['这张卡已经开了、取消了或者过时了，请重新开始', 'This card was opened, cancelled or timed out: start again'],
  'pk.err.PACK_LINE': ['一张卡每次只抵一个服务', 'A card pays for one service at a time'],
  'pk.err.PACK_NOT_YOURS': ['这张卡不是这位顾客在本店的', "That card is not this guest's at this store"],
  'pk.err.PACK_USED_UP': ['这张卡已经用完了', 'The card has no uses left'],
  'pk.err.PACK_EXPIRED': ['这张卡已经过期了', 'The card has expired'],
  'pk.err.PACK_ITEM': ['这张卡不能抵这个服务', 'The card does not pay for this service'],
  'pk.err.PACK_PRICE_LOW': ['这个服务现在比一次卡钱还便宜，请直接收钱', 'This service now costs less than one use of the card: take payment instead'],
  'pk.err.PACK_OVER_TOTAL': ['次卡抵的比应付还多', 'The cards would pay more than the bill'],
  'pk.err.PACK_REFUNDED': ['付这一项的次卡已经退了，不能再按次退回', 'The card that paid for this was given back already'],
  'pk.err.PACK_NOT_ACTIVE': ['这张卡不能退', 'This card cannot be given back'],
  'pk.err.PACK_NOT_COOLING': ['已经过了冷静期，或者卡用过了', 'The cooling-off days are over or the card was used'],
  'pk.err.PACK_EMPTY': ['这张卡已经没有可退的了', 'Nothing is left on this card to give back'],
  'pk.err.PACK_QUOTE_CHANGED': ['应退金额变了，请看清新的金额再确认', 'The amount to pay back changed: check the new amount, then confirm'],
  'pk.err.TIP_TOO_LARGE': ['小费比账单多太多了，请检查金额', 'The tips are much more than the bill: check the amount'],
})

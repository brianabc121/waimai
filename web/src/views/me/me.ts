// The customer's own pages ("me"): what they ask the server and the words they use.
import { reactive } from 'vue'
import { ApiError, del, get, post, put } from '../../api'
import { cached, keep } from '../../im/local'
import { keepSet } from '../../keep'
import { sendFile } from '../../directUpload'
import { customer, loadCustomer } from '../../customer'
import { currencySymbol, extend, has, intlTag, money, pick, t } from '../../i18n'
import { couponTitle } from '../../coupons'
import { clockOf, dayOf } from '../../meetupWhen'
import { offerParts as offerSplit } from '../../offerText'
import { HOME_DIAL, splitPhone } from '../../dial'
import '../../deliveryFail'
import { fieldNames } from '../../orderFields'
import type { Promotion } from '../../types'
import '../../riderSwap'
import type { ChainRef } from '../../mallBrand'

export interface Wallet { currency: string; balance: number; bonus: number }
export interface Profile {
  id: number; member_no: string; phone: string; nickname: string; avatar_at: string | null
  wallets: Wallet[]; unread: number; favorites: number; chat_unread: number
  // they posted a job: "我的招聘", with a dot for applications not seen (docs/OPEN_HIRING_DESIGN.md §9)
  hiring?: boolean; hiring_new?: number
  // they joined a parcel forwarder (我的集运)
  parcels?: boolean
  // the red number on "messages": every conversation and the notices (docs/IM_UX_DESIGN.md §5.4)
  inbox_unread: number
  // their level where levels are shown to customers (0 where not), its colour, their growth, and a
  // level they went up to and were not yet cheered for (docs/USER_LEVEL_DESIGN.md §9.1)
  lv?: number; lv_color?: string; growth?: number; lv_cheer?: number
}
export interface StoreRef { slug: string; name: string; name_en: string; logo_url: string }
export interface MyStore extends StoreRef { phone: string; address: string; currency: string; favorite: boolean; last_order_at: string | null
  chain?: ChainRef }
export interface StoreOffers { store: StoreRef; currency: string; promotions: Promotion[] }
export interface MyReview {
  id: number; rating: number; taste: number; packaging: number; delivery: number | null; comment: string
  // a shipment's review: how fast and how it was served (packing is packaging)
  speed?: number | null; service?: number | null
  // token is the order's link: it opens the order, and deletes the review (docs/STORE_REVIEW_DESIGN.md §4.4)
  created_at: string; display_name: string; items: { name: string; name_en: string }[]; store: StoreRef; token: string
}
export interface Message { id: number; kind: 'order' | 'service' | 'wallet' | 'community'; title: string; title_en: string; body: string; body_en: string; link: string; created_at: string; read: boolean
  key?: string; args?: Record<string, string> }

// messageText is a message in the reader's language of the moment: messages
// are kept as a text key and its values (docs/I18N_DESIGN.md §10). Older
// messages, and parts without a text of their own, show the stored Chinese
// or English.
// The texts themselves (./messageStrings, about 15 KB as sent) come with
// inbox.ts, where notices are listed and read, and not with this file, which
// the mall's home and every store's page download (e2e/pageweight.json).
export function messageText(m: Message): { title: string; body: string } {
  const plain = { title: pick(m.title, m.title_en), body: pick(m.body, m.body_en) }
  if (!m.key || !has('msg.' + m.key)) return plain
  const a: Record<string, string> = { ...(m.args ?? {}) }
  if (a.value && a.currency) {
    a.amount = money(Number(a.value), a.currency)
    if (a.kind) a.coupon = couponTitle({ kind: a.kind, value: Number(a.value), threshold: Number(a.threshold ?? 0) }, a.currency)
  }
  // (a note kept from before has the month and the day alone: as it is)
  if (a.day && /^\d{4}-\d\d-\d\d$/.test(a.day)) a.day = new Date(a.day + 'T12:00:00').toLocaleDateString(intlTag(), { month: 'short', day: 'numeric' })
  if (a.until) a.until = new Date(a.until).toLocaleString(intlTag(), { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' })
  if (a.store_en !== undefined) a.store = pick(a.store, a.store_en)
  // which of an order's details the store changed, named in the reader's language (docs/ORDER_EDIT_DESIGN.md §5.3)
  if (m.key === 'order.details_changed' || m.key === 'order.change_accepted') {
    a.fields = fieldNames(a.fields ?? '')
    // a new address moved the delivery fee (GZ6): the amounts come written out
    if (a.fee_from && !a._body) a._body = `msg.${m.key}.body_fee`
  }
  // why the store said no to the customer's own change, or why it lapsed (§7)
  if (m.key === 'order.change_rejected' || m.key === 'order.change_expired') a.why = a.reason === 'other' ? a.note ?? '' : a.reason ? t('msg.cr.' + a.reason) : ''
  // where a new customer's coupon works: an area, some of its stores, all but a few
  if (m.key === 'welcome_gift' && a.where) a._body = `msg.welcome_gift.body_${a.stores === 'only' || a.stores === 'except' ? a.stores : 'area'}`
  // why a delivery failed (docs/DELIVERY_FAIL_DESIGN.md §4.2)
  if (m.key === 'order.delivery_failed') a.why = t('sb.c.code.' + (a.code || 'other'))
  // why the rider was changed on the way (docs/RIDER_SWAP_DESIGN.md §4.6)
  if (m.key.startsWith('order.rider_swap')) a.why = t('jj.c.kind.' + (a.trouble || 'other'))
  // a meetup's time on its place's clock, in the reader's language (docs/MEETUP_DESIGN.md HZ5)
  if (m.key.startsWith('meetup.') && a.at) {
    a.when = `${dayOf(a.at, a.tz ?? '', intlTag())} ${clockOf(a.at, a.tz ?? '', intlTag())}`
    if (m.key === 'meetup.removed' && a.rule) a._body = 'msg.meetup.removed.rule'
  }
  const bodyKey = a._body ?? 'msg.' + m.key + '.body'
  return { title: t('msg.' + m.key, a), body: has(bodyKey) ? t(bodyKey, a) : plain.body }
}
export interface Feedback { id: number; kind: string; content: string; contact: string; reply: string; replied_at: string | null; created_at: string }
// Where a store that applies is: picked on the map, with the country and region read off it.
export interface ApplicationPlace {
  country_code: string; country: string; province: string; district: string; postal_code: string
  place_name: string; place_address: string; unit: string; lat: number | null; lng: number | null
}
export interface Application extends ApplicationPlace {
  id: number; store_name: string; contact_name: string; phone: string; city: string; cuisine: string; note: string
  status: 'pending' | 'approved' | 'rejected' | 'self_signup'; reply: string; decided_at: string | null; created_at: string
}
// A balance a store refunded into, spent only at that store (docs/REFUND_BALANCE_DESIGN.md).
export interface StoreCredit { account_id: number; branch_id: number; store_name: string; slug: string; currency: string; balance: number; frozen: boolean; closed: boolean
  credit?: number; principal?: number; bonus?: number
  // what the customer's session cards at the store hold (docs/BOOKING_DESIGN.md §11), apart from the balance
  packs?: number
  // the balance is a chain's shared wallet, good at all its stores (docs/CHAIN_DESIGN.md §9.2)
  chain?: { merchant_id: number; name: string; stores: number } }
export interface CreditEntry { id: number; at: string; kind: 'refund' | 'spend' | 'return' | 'revoke'; amount: number; balance: number; order_id: number; public_no: string; brand_name: string; refund_id: number }
export interface WalletEntry { id: number; account: string; currency: string; amount: number; note: string; created_at: string }
export type PlatformInfo = Record<'name' | 'about' | 'about_en' | 'support_phone' | 'support_email' | 'support_hours' | 'support_chat', string>

// The profile is shared by the pages so that the header and the red dot stay in step.
export const me = reactive<{ profile: Profile | null }>({ profile: null })

// Pages that open together (a page and the bar above it) share one request.
let loading: Promise<Profile | null> | null = null
export function loadProfile(): Promise<Profile | null> {
  loading ??= fetchProfile().finally(() => { loading = null })
  return loading
}
async function fetchProfile(): Promise<Profile | null> {
  if (!(await loadCustomer())) { me.profile = null; return null }
  try {
    const p = await get<Profile>('/customer/me')
    me.profile = p
    void keep('me', p) // the plain answer: a reactive copy cannot be stored
  } catch (e) {
    // without signal: the profile kept on this device, so the kept chats open (docs/IM_UX_DESIGN.md §8)
    if (e instanceof ApiError && e.status === 0) { me.profile ??= await cached<Profile>('me'); return me.profile }
    await loadCustomer(true); if (!customer.verified) me.profile = null
  }
  return me.profile
}
export const saveNickname = async (nickname: string) => { me.profile = await put<Profile>('/customer/me', { nickname }) }
export const saveAvatar = async (photo: Blob) => { me.profile = await sendFile<Profile>('/customer/avatar', 'avatar', new File([photo], 'me.jpg', { type: 'image/jpeg' })) }
export const removeAvatar = async () => { me.profile = await del<Profile>('/customer/avatar') }
export const avatarUrl = (p: Profile) => p.avatar_at ? `/api/v1/customer/avatar?v=${encodeURIComponent(p.avatar_at)}` : ''

export const myStores = (favorites = false) => get<{ stores: MyStore[] }>('/customer/stores' + (favorites ? '?favorites=1' : '')).then(r => r.stores)
export const setFavorite = (slug: string, on: boolean) => on ? put(`/customer/favorites/${slug}`, {}) : del(`/customer/favorites/${slug}`)
export const myOffers = (slug = '') => get<{ offers: StoreOffers[] }>('/customer/offers' + (slug ? `?store=${encodeURIComponent(slug)}` : '')).then(r => r.offers)
export const myReviews = () => get<{ reviews: MyReview[] }>('/customer/reviews').then(r => r.reviews)
export const myMessages = (offset = 0) => get<{ messages: Message[]; more: boolean }>(`/customer/messages?offset=${offset}`)
export const readMessages = (id = 0) => post('/customer/messages/read', { id })
export const myFeedback = () => get<{ feedback: Feedback[] }>('/customer/feedback').then(r => r.feedback)
export const sendFeedback = (f: { kind: string; content: string; contact: string }) => post<Feedback>('/customer/feedback', f)
// "Poblacion, Makati, Metro Manila, Philippines"
export const placeLine = (p: Partial<ApplicationPlace> & { city?: string }) =>
  [p.district, p.city, p.province, p.country].filter((x, i, all) => x && all.indexOf(x) === i).join(', ')
export const myApplications = () => get<{ applications: Application[] }>('/customer/applications').then(r => r.applications)
export const walletEntries = (account: string) => get<{ entries: WalletEntry[] }>(`/customer/wallet/${account}`).then(r => r.entries)
export const myStoreCredits = () => get<{ items: StoreCredit[] }>('/customer/store-credits').then(r => r.items)
export const myStoreCreditEntries = (branchID: number) => get<{ items: CreditEntry[] }>(`/customer/store-credits/${branchID}`).then(r => r.items)
export const platformInfo = () => get<PlatformInfo>('/platform/info')

// ---- "home" is the marketplace; the last store is still remembered ----
// The last store the customer looked at on this device.
export interface HomeStore { slug: string; name: string; currency: string; country?: string }
export function homeStore(): HomeStore | null {
  try { const h = JSON.parse(localStorage.getItem('home_store') || 'null'); return h && typeof h.slug === 'string' ? h : null } catch { return null }
}
// kept when the browser lets it; a store page loads either way (review 5b80f72 F01-6)
export function rememberStore(h: HomeStore) { keepSet('home_store', JSON.stringify(h)) }
export const homePath = () => '/'

// +639175550123 -> 0917 *** 0123, +8613800138000 -> +86 138 *** 8000: what
// stands in for a name nobody has set.
export function maskedPhone(p: string): string {
  const sp = splitPhone(p)
  if (!sp || sp.local.length < 7) return p
  return sp.dial === HOME_DIAL ? `0${sp.local.slice(0, 3)} *** ${sp.local.slice(-4)}` : `+${sp.dial} ${sp.local.slice(0, 3)} *** ${sp.local.slice(-4)}`
}
export const displayName = (p: Profile) => p.nickname || maskedPhone(p.phone)

export function dateTime(iso: string): string {
  return new Date(iso).toLocaleString(intlTag(), { year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false })
}
// 9300 -> "93", 9350 -> "93.50": the bare number under which the currency is named.
export function plain(minor: number): string {
  const v = minor / 100
  return (Number.isInteger(v) ? String(v) : v.toFixed(2)).replace(/\B(?=(\d{3})+(?!\d))/g, ',')
}
export function describe(e: unknown): string {
  const x = e as { code?: string; message?: string; details?: { next?: string } }
  if (x.code === 'NETWORK') return t('offline')
  // a name is changed once in 7 days in the community (docs/FEED_PLAZA_DESIGN.md §9.3)
  if (x.code === 'NAME_TOO_SOON') return t('me.e_name_soon', { day: x.details?.next ? new Date(x.details.next).toLocaleDateString(intlTag()) : '' })
  return x.message ?? String(e)
}

extend({
  'cn.brand': ['外卖商城', 'Food Market'], 'cn.orders': ['我的订单', 'My orders'], 'cn.center': ['个人中心', 'My account'],
  'cn.g_wallet': ['资产和优惠', 'Money and offers'], 'cn.g_daily': ['常用服务', 'Everyday'], 'cn.g_more': ['更多服务', 'More'],
  'cn.recent': ['最近订单', 'Recent orders'], 'cn.all_orders': ['全部订单', 'All orders'], 'cn.no_orders': ['还没有订单，去商城逛逛吧', 'No orders yet. Have a look around.'],
  'me.home': ['首页', 'Home'], 'me.orders': ['订单', 'Orders'], 'me.me': ['我的', 'Me'], 'me.plaza': ['广场', 'Plaza'],
  'me.login': ['登录 / 注册', 'Log in or sign up'], 'me.login_hint': ['登录后查看订单、关注和消息', 'Log in to see your orders, follows and messages'],
  'me.member_no': ['会员号：{no}', 'Member no. {no}'], 'me.settings': ['设置', 'Settings'], 'me.share': ['分享', 'Share'],
  'me.link_copied': ['链接已复制', 'Link copied'],
  'me.balance': ['余额', 'Balance'], 'me.coupons': ['优惠券', 'Offers'], 'me.bonus': ['奖励金', 'Rewards'],
  'me.offer_strip': ['{n} 个优惠', '{n} offers'], 'me.offer_strip_hint': ['下单自动使用，不用领取', 'Applied by themselves at checkout'],
  'me.my_offers': ['我的优惠券 / 红包', 'My offers'], 'me.more': ['更多', 'More'],
  'me.no_offers': ['暂无可用优惠，去店铺看看吧', 'No offers right now. Have a look at a store.'],
  'me.favorites': ['我的关注', 'Following'], 'me.support': ['我的客服', 'Support'], 'me.rates': ['汇率', 'Rates'], 'me.reviews': ['我的评价', 'My reviews'],
  'me.messages': ['我的消息', 'Messages'], 'me.apply': ['免费开店', 'Open your store'], 'me.addresses': ['收货地址', 'Addresses'],
  'me.level': ['我的等级', 'My level'], // the menu's own word: not with the notices' texts, which come with inbox.ts
  'me.store_credit': ['店铺余额', 'Store balances'], 'me.about': ['关于我们', 'About us'], 'me.feedback': ['意见反馈', 'Feedback'], 'me.saves': ['收藏的动态', 'Saved posts'], 'me.community': ['社区记录', 'Community record'], 'me.privacy': ['隐私设置', 'Privacy'],
  'me.e_name_soon': ['昵称 7 天只能改一次，{day} 以后再改', 'The name can be changed once in 7 days: after {day}'], 'me.help': ['账号疑问', 'Account help'],
  'me.common': ['常用服务', 'Everyday'], 'me.more_services': ['更多服务', 'More'],
  'me.need_login': ['请先登录', 'Please log in first'],
  // profile and settings
  'mp.title': ['个人资料和设置', 'Profile and settings'], 'mp.avatar': ['头像', 'Picture'], 'mp.change': ['更换', 'Change'], 'mp.remove': ['移除', 'Remove'],
  'mp.nickname': ['昵称', 'Nickname'], 'mp.nickname_ph': ['最多 20 个字', 'Up to 20 characters'], 'mp.save': ['保存', 'Save'], 'mp.saved': ['已保存', 'Saved'],
  'mp.phone': ['手机号', 'Mobile number'], 'mp.phone_hint': ['手机号就是你的账号，暂不支持更换', 'Your number is your account and cannot be changed yet'],
  'mp.member': ['会员号', 'Member number'], 'mp.language': ['语言', 'Language'], 'mp.terms': ['用户服务协议', 'Terms of Service'], 'mp.privacy': ['隐私政策', 'Privacy Policy'],
  'mp.logout': ['退出登录', 'Log out'], 'mp.logout_confirm': ['确定退出登录？', 'Log out?'], 'mp.photo_failed': ['图片处理失败，请换一张', 'That picture could not be used. Try another.'],
  // wallet
  'mw.balance': ['我的余额', 'My balance'], 'mw.bonus': ['我的奖励金', 'My rewards'], 'mw.records': ['变动记录', 'History'], 'mw.none': ['还没有记录', 'Nothing yet'],
  'mw.balance_note': ['余额目前只由平台记入（例如退款、补偿）。在线充值和用余额付款还没有开通，要等接入线上支付之后。',
    'For now only the platform adds to your balance (refunds, compensation). Topping up and paying from the balance come with online payment, which is not available yet.'],
  'mw.bonus_note': ['奖励金由平台在活动中发放，目前只做记录，还不能在下单时抵扣。',
    'Rewards are given by the platform during campaigns. For now they are only recorded and cannot be spent on an order yet.'],
  // store balances
  'sc.title': ['店铺余额', 'Store balances'], 'sc.none': ['还没有店铺余额', 'No store balances yet'],
  'sc.note': ['店铺余额是商家把退款存给你的钱，只能在那家店下单时使用，不能提现，也不能转给别人。下单结算时可以勾选“用店铺余额”。',
    'A store balance is a refund the store kept for you. It can only be spent on orders at that store, and cannot be cashed out or passed on. Tick "Use store balance" at checkout.'],
  'sc.frozen': ['已冻结', 'Frozen'], 'sc.closed': ['店铺已停业', 'Store closed'], 'sc.use': ['去下单', 'Order'],
  'sc.k_refund': ['退款存入', 'Refund in'], 'sc.k_spend': ['下单使用', 'Spent'], 'sc.k_return': ['订单退回', 'Returned'], 'sc.k_revoke': ['改为现金退款', 'Paid in cash instead'],
  'sc.k_claim_credit': ['集运理赔', 'Parcel claim'], 'sc.k_claim_revoke': ['理赔改付现金', 'Claim paid in cash instead'],
  'sc.after': ['余额 {amt}', 'Balance {amt}'], 'sc.order': ['订单 {no}', 'Order {no}'],
  // store balances, two kinds (brian 2026-11-27)
  'sb.cash': ['现金余额', 'Cash balance'], 'sb.bonus': ['充值赠送金', 'Top-up bonus'], 'sb.total': ['本店余额合计', 'Total at this store'],
  'sb.all': ['全部', 'All'], 'sb.detail': ['查看明细', 'Details'], 'sb.how': ['余额说明', 'How it works'],
  'sb.split': ['现金 {c} · 赠送金 {b}', 'Cash {c} · bonus {b}'],
  'sb.cash_tip': ['你充值的本金，加上店铺退款存进来的钱。', 'What you topped up, plus refunds the store paid in.'],
  'sb.bonus_tip': ['充值时店铺送你的钱，下单时和现金余额一起按比例使用。', 'What the store gave you with a top-up; spent together with your cash balance, in proportion.'],
  'sb.r1': ['只能在本店使用，不能转给别人。', 'Only for this store, and cannot be passed on.'],
  'sb.r2': ['下单时先用退款存入的钱，再按比例用充值本金和赠送金。', 'An order uses refunds paid in first, then your top-up and bonus in proportion.'],
  'sb.r3': ['退款、退货时，按这笔消费用掉的比例原路退回现金余额和赠送金。', 'Refunds and removed items go back to the cash balance and the bonus in the shares the order used.'],
  'sb.r4': ['要退充值请联系门店：可退剩余充值本金，顾客原因会扣回已用的赠送金；赠送金和退款存入的钱不能提现。',
    'To get a top-up back, ask the store: what is left of the top-up is paid back, less any bonus used if it is your choice. The bonus and refunds paid in cannot be cashed out.'],
  // offers
  'mo.title': ['我的优惠', 'My offers'], 'mo.hint': ['下面是你常去的店铺正在进行的优惠。满足条件时下单会自动使用最划算的一个，不用领取。',
    'These are the offers running at your stores. The best one that applies is used by itself at checkout.'],
  'mo.auto': ['结算时自动帮你选最省的券', 'Checkout picks the coupons that save most'], 'mo.no_claim': ['每种券可以各用一张，一起叠加', 'One of each kind can be used together'],
  'mo.tab_open': ['可用 ({n})', 'Usable ({n})'], 'mo.tab_used': ['已使用', 'Used'], 'mo.tab_expired': ['已过期', 'Expired'],
  'mo.store_offers': ['店铺活动（下单自动生效，无需领取）', 'Store promotions (apply by themselves, nothing to claim)'],
  'mo.no_coupons': ['还没有优惠券。在店里完成第一单，有的店会送你一张。', 'No coupons yet. Some stores give you one after your first order.'],
  'mo.none_used': ['还没有用过优惠券', 'No coupons used yet'], 'mo.none_expired': ['没有过期的优惠券', 'No expired coupons'],
  'mo.used_on': ['{d} 已使用', 'Used {d}'], 'mo.look': ['去看看', 'Look'],
  'mo.valid': ['有效期：{d}', 'Valid: {d}'], 'mo.no_end': ['未设截止日期', 'no end date'], 'mo.over': ['满 {amt} 可用', 'Over {amt}'], 'mo.any': ['无门槛', 'No minimum'],
  'mo.use': ['去使用', 'Order'], 'mo.until': ['{d} 前有效', 'Until {d}'], 'mo.daily': ['每天 {a}–{b}', 'Daily {a}–{b}'],
  'mo.delivery_only': ['仅外卖', 'Delivery only'], 'mo.pickup_only': ['仅自取', 'Pickup only'],
  // the stores one follows ("收藏" until docs/FOLLOW_DESIGN.md GS3, GS37)
  'mi.fav': ['常去的店，一键直达', 'Your stores, one tap away'], 'mi.fav_sub': ['在店铺页点星星就能关注，店铺的新动态会出现在广场的“关注”里', 'Tap the star on a store page to follow it: its new posts show under “Following” in the plaza'],
  'mi.reviews': ['你给订单的评价', 'What you said about your orders'], 'mi.reviews_sub': ['一单只能评一次，提交后不能修改；删除后不能恢复，也不能再评', 'One review per order, not changed once sent; a deleted one cannot be brought back or written again'],
  'mi.msg': ['店铺聊天和订单通知', 'Chats with stores, and notices'], 'mi.msg_sub': ['有新消息会在“我的”里提醒你', 'New ones are flagged on the "Me" page'],
  'mi.addr': ['下单时选一个地址就能送到', 'Choose one when you order'], 'mi.addr_sub': ['最多保存 {n} 个地址', 'Up to {n} addresses'],
  'mi.about_sub': ['餐饮外卖点餐平台', 'A food ordering platform'],
  'mi.feedback': ['有问题或建议，告诉我们', 'Tell us what went wrong, or an idea'], 'mi.feedback_sub': ['回复会出现在“我的消息”里', 'The reply arrives in your messages'],
  'mi.help': ['常见的账号问题', 'Common account questions'], 'mi.help_sub': ['点问题看答案，没找到可以留言', 'Tap a question; leave a note if it is not here'],
  'mi.apply': ['在平台开店接单', 'Sell on the platform'], 'mi.apply_sub': ['注册完马上能用，不用等审核', 'Use it as soon as you sign up, no review'],
  'mi.support': ['遇到问题找客服', 'Who can help'], 'mi.support_sub': ['订单问题直接联系门店更快', 'For an order, the store is quickest'],
  'mi.credit': ['每家店的余额分开存', 'Each store keeps its own balance'], 'mi.credit_sub': ['只能在那家店用，点一家店看明细', 'Spend it at that store; tap one for its history'],
  'mi.listings': ['你发布的闲置', 'What you put up for sale'], 'mi.listings_sub': ['点 ＋ 发布新的，卖出后记得标“已卖出”', 'Tap ＋ to add one; mark it sold once it goes'],
  'mi.community': ['平台对你发言的处理', 'What the platform did about your posts'], 'mi.community_sub': ['觉得处理错了，可以在期限内申诉一次', 'If it was wrong, you can appeal once in time'],
  'mi.privacy': ['你的主页给谁看', 'Who sees your page'], 'mi.privacy_sub': ['也能关掉搜索引擎收录，改了马上生效', 'You can keep search engines out too; changes apply at once'],
  'mf.title': ['我的关注', 'Following'], 'mf.none': ['还没有关注的店铺。在店铺页点右上角的星星就能关注。', 'You follow no stores yet. Tap the star at the top of a store page to follow it.'],
  'mf.visited': ['点过餐的店', 'Stores you ordered from'], 'mf.unfav': ['取消关注', 'Unfollow'], 'mf.fav': ['关注', 'Follow'], 'mf.faved': ['已关注', 'Following'],
  'mf.fav_on': ['已关注，新动态会出现在广场的“关注”里', 'Following: new posts show under “Following” in the plaza'], 'mf.fav_off': ['已取消关注', 'Unfollowed'],
  'mf.no_store': ['还没有去过的店铺。扫店铺二维码或打开店铺链接就可以开始点餐。', 'No stores yet. Scan a store\'s code or open its link to start ordering.'],
  // support
  'ms.title': ['我的客服', 'Support'], 'ms.platform': ['平台客服', 'Platform support'], 'ms.hours': ['服务时间', 'Hours'], 'ms.call': ['拨打', 'Call'],
  'ms.email': ['邮箱', 'Email'], 'ms.chat': ['在线联系', 'Chat'], 'ms.open': ['打开', 'Open'],
  'ms.stores': ['订单问题联系门店', 'About an order: call the store'], 'ms.stores_hint': ['餐品、配送、退款都由门店处理', 'Food, delivery and refunds are handled by the store'],
  'ms.to_feedback': ['给平台留言', 'Leave the platform a note'],
  // reviews
  'mr.title': ['我的评价', 'My reviews'], 'mr.none': ['还没有评价。订单完成后 30 天内可以在订单页评价。', 'No reviews yet. You can review an order within 30 days of its completion.'],
  'mr.gone_note': ['删除的评价不再显示；那一单的订单详情里写着“评价已删除”', 'A deleted review is no longer shown; its order says “Review deleted”'],
  'mr.order': ['查看订单', 'See the order'],
  // messages
  'mm.title': ['我的消息', 'Messages'], 'mm.none': ['还没有消息', 'No messages yet'], 'mm.read_all': ['全部已读', 'Mark all read'],
  'mm.kind_order': ['订单', 'Order'], 'mm.kind_service': ['客服', 'Support'], 'mm.kind_wallet': ['钱包', 'Wallet'], 'mm.kind_community': ['社区', 'Community'], 'mm.load_more': ['加载更多', 'Load more'],
  // opening a store: the sign-up (views/signup), and the applications sent before it
  'ma.title': ['免费开店', 'Open your store'],
  'ma.s_pending': ['审核中', 'In review'], 'ma.s_approved': ['已通过', 'Approved'], 'ma.s_rejected': ['未通过', 'Not approved'],
  'ma.reply': ['平台回复', 'Reply'],
  // about
  'mb.title': ['关于我们', 'About us'], 'mb.default': ['这是一个餐饮外卖点餐平台：顾客在门店页面点餐，门店自己接单、备餐和配送。',
    'A food ordering platform: customers order from a store\'s page, and the store accepts, prepares and delivers.'],
  // feedback
  'mk.title': ['意见反馈', 'Feedback'], 'mk.kind': ['反馈类型', 'About'], 'mk.suggestion': ['功能建议', 'Suggestion'], 'mk.problem': ['使用问题', 'A problem'],
  'mk.complaint': ['投诉', 'Complaint'], 'mk.account': ['账号问题', 'My account'], 'mk.other': ['其他', 'Other'],
  'mk.content': ['反馈内容', 'Your note'], 'mk.content_ph': ['请描述你遇到的问题或建议（最多 1000 字）', 'Describe the problem or idea (up to 1000 characters)'],
  'mk.contact': ['联系方式（选填）', 'Contact (optional)'], 'mk.contact_ph': ['微信、邮箱等，方便我们回复', 'WeChat, email… so we can reach you'],
  'mk.submit': ['提交', 'Send'], 'mk.sent': ['已提交，谢谢。回复会出现在“我的消息”里。', 'Sent, thank you. A reply will show up in your messages.'],
  'mk.mine': ['我的反馈', 'My feedback'], 'mk.waiting': ['等待回复', 'Waiting for a reply'], 'mk.replied': ['平台回复', 'Reply'],
  'mk.e.content': ['请填写反馈内容', 'Write your note first'],
  // account help
  'mh.title': ['账号疑问', 'Account help'], 'mh.still': ['没有找到答案？', 'Still stuck?'], 'mh.ask': ['给平台留言', 'Leave us a note'],
  'mh.q1': ['收不到验证码怎么办？', 'I do not get the code'], 'mh.a1': ['先确认手机号填写正确、信号正常，等 60 秒后重新获取。同一号码每天获取次数有上限，用完要等第二天。还是收不到请联系门店或给平台留言。',
    'Check the number and your signal, then ask again after 60 seconds. There is a daily limit per number. If it still does not arrive, contact the store or leave us a note.'],
  'mh.q2': ['可以更换手机号吗？', 'Can I change my number?'], 'mh.a2': ['目前手机号就是账号，不能直接更换。用新手机号登录会得到一个新账号，原账号的订单、地址和余额不会自动转过去。需要转移请给平台留言。',
    'Your number is your account and cannot be changed directly. Logging in with a new number makes a new account; orders, addresses and balance do not move by themselves. Leave us a note if you need them moved.'],
  'mh.q3': ['没有密码，账号安全吗？', 'There is no password. Is that safe?'], 'mh.a3': ['登录只靠发到你手机的验证码，验证码 5 分钟内有效。不要把验证码告诉别人。在别人的设备上用完请到“设置”里退出登录。',
    'You log in only with a code texted to your phone, valid for 5 minutes. Never share it. On someone else\'s device, log out under Settings when you are done.'],
  'mh.q4': ['登录状态能保持多久？', 'How long do I stay logged in?'], 'mh.a4': ['在同一台设备上保持 30 天，期间下单会自动续期。', '30 days on the same device, extended whenever you order.'],
  'mh.q5': ['怎么注销账号、删除我的资料？', 'How do I delete my account?'], 'mh.a5': ['在“意见反馈”里选择“账号问题”并说明要注销，平台核实后处理。已完成的订单记录门店需要依法保留。',
    'Under Feedback choose "My account" and say you want it deleted; the platform handles it after checking. Stores must keep the records of finished orders as the law requires.'],
  'mh.q6': ['余额和奖励金怎么用？', 'How do I use my balance and rewards?'], 'mh.a6': ['目前只做记录：余额由平台记入（例如退款），奖励金由活动发放，都还不能在下单时使用。接入线上支付后开通。',
    'For now they are only recorded: the platform adds to the balance (refunds, for example) and rewards come from campaigns. Neither can be spent on an order until online payment is available.'],
})

// An offer in two parts: what it gives ("减 ₱20") and when it applies ("满 ₱200 可用"),
// in the store's currency (the words are offerText's).
export const offerParts = (p: Promotion, currency: string) => offerSplit(p, currency, t)

// bare drops spaces and the currency's symbol, so that "满200减20" and
// "满₱200减₱20" read as the same offer.
export const bare = (s: string, currency: string) => s.split(currencySymbol(currency)).join('').replace(/[\s$¥₱]/g, '')

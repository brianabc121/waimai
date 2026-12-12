// The head office's promotions (docs/CHAIN_DESIGN.md §10.1, mockup 11):
// texts ([zh, en]; the other languages are in locales/) and what the page
// reads. The head office writes a promotion once; each store it is for gets
// a copy, chosen from with the store's own (one on the whole order, LS2).
// "Who pays" only splits the reports (LS4).
import { extend } from './i18n'
import type { Promotion } from './types'

extend({
  'ls.nav.promos_h': ['市场营销', 'Marketing'],
  'ls.nav.promos': ['活动', 'Promotions'],
  'ls.perm.hq.promos': ['活动、优惠券和储值方案', 'Promotions, coupons and top-up offers'],
  'ls.hp.title': ['活动', 'Promotions'],
  'ls.hp.sub': ['总部活动 {n} 个 · 门店自己的活动 {m} 个', '{n} head office promotions · {m} of the stores\' own'],
  'ls.hp.hq': ['总部活动', 'Head office promotions'],
  'ls.hp.hq_hint': ['和门店自己的活动一起挑，一单只用一个整单活动', 'Chosen with the stores\' own; one on the whole order'],
  'ls.hp.new': ['新建总部活动', 'New promotion'],
  'ls.hp.c.promo': ['活动', 'Promotion'],
  'ls.hp.c.stores': ['适用门店', 'Stores'],
  'ls.hp.c.brands': ['品牌', 'Brands'],
  'ls.hp.c.funder': ['谁出钱', 'Who pays'],
  'ls.hp.c.when': ['时间', 'When'],
  'ls.hp.c.used': ['已用', 'Used'],
  'ls.hp.c.status': ['状态', 'Status'],
  'ls.hp.c.store': ['门店', 'Store'],
  'ls.hp.f.hq': ['总部出', 'HQ pays'],
  'ls.hp.f.store': ['门店出', 'Store pays'],
  'ls.hp.stores_all': ['全部门店（{n} 家）', 'All stores ({n})'],
  'ls.hp.stores_n': ['{names}（{n} 家）', '{names} ({n})'],
  'ls.hp.main_brand': ['各店主品牌', 'Each store\'s main brand'],
  'ls.hp.local': ['门店能不能自己做', 'What the stores may do'],
  'ls.hp.local_promos': ['门店可以自己做活动', 'Stores may run their own promotions'],
  'ls.hp.local_hint': ['关掉以后门店只用总部的活动，门店正在进行的活动会暂停；限购不受影响', 'Off: the stores use only the head office\'s, and their running promotions are paused; purchase limits stay'],
  'ls.hp.local_off_ok': ['已关掉，暂停了门店的 {n} 个活动', 'Turned off; {n} of the stores\' promotions paused'],
  'ls.hp.local_on_ok': ['已打开，门店可以自己做活动了（暂停的要门店自己继续）', 'Turned on; the stores resume their paused ones themselves'],
  'ls.hp.funder_note': ['“谁出钱”只影响报表：门店营业额算不算这部分优惠。订单上照旧都是“店铺出资”（同一个老板）。', '“Who pays” is only for the reports: whether a store\'s takings carry the discount. On the order it is the store\'s discount all the same (one owner).'],
  'ls.hp.own': ['门店自己的活动', 'The stores\' own promotions'],
  'ls.hp.own_hint': ['只读 · 门店后台“优惠”页也能看到总部活动（标“总部”）', 'Read only · the stores see the head office\'s on their promotions page, marked “HQ”'],
  'ls.hp.own_none': ['门店没有自己的活动', 'The stores have none of their own'],
  'ls.hp.none': ['还没有总部活动', 'No head office promotions yet'],
  'ls.hp.copies': ['{n} 家店在用', 'At {n} stores'],
  'ls.hp.copies_none': ['还没有门店用上', 'At no store yet'],
  'ls.hp.copies_hint': ['发布后到适用的门店；没有这个品牌分店、没下发这件商品或币种不同的店不会有', 'Published, it reaches its stores; not those without the brand\'s outlet, without the good or in another currency'],
  'ls.hp.f_scope': ['用在', 'For'],
  'ls.hp.f_stores': ['适用门店', 'Stores'],
  'ls.hp.f_all': ['全部门店', 'All stores'],
  'ls.hp.f_groups': ['门店组', 'Groups'],
  'ls.hp.f_some': ['门店', 'Stores'],
  'ls.hp.f_brands': ['品牌', 'Brands'],
  'ls.hp.f_brands_hint': ['选总部品牌时，只在有这个品牌分店的门店用', 'A head office brand: only at the stores with an outlet of it'],
  'ls.hp.f_funder': ['谁出钱', 'Who pays'],
  'ls.hp.f_currency': ['币种', 'Currency'],
  'ls.hp.f_cur_hint': ['只到这个币种的门店', 'Only to the stores of this currency'],
  'ls.hp.f_goods': ['总部商品', 'Head office goods'],
  'ls.hp.f_goods_hint': ['到各店用门店自己那件（总部下发过的）', 'At each store, the store\'s copy of it (once handed down)'],
  'ls.hp.f_quota_hint': ['名额和每人限用都是全部门店一起算', 'The quota and the limit per customer count at every store together'],
  'ls.hp.item_kinds': ['商品营销', 'Item deals'],
  // the store's promotions page
  'ls.hp.store_tag': ['总部', 'HQ'],
  'ls.hp.store_hq': ['总部活动只能在总部改', 'Head office promotions are changed at the head office'],
  'ls.hp.store_local_off': ['总部设了门店只用总部的活动：门店不能自己新建或开始活动（限购照常）', 'The head office runs the promotions: the store cannot add or start its own (purchase limits stay)'],
  'ls.e.HQ_PROMO': ['这是总部的活动，只能在总部改', 'This is the head office\'s promotion: change it at the head office'],
  'ls.e.HQ_PROMO_LOCAL_OFF': ['总部设了门店只用总部的活动，门店不能自己做活动', 'The head office runs the promotions of its stores'],
  // reports (LS4)
  'ls.fn.col.disc_hq': ['优惠 · 总部出', 'Discounts · HQ'],
  'ls.fn.col.disc_store': ['优惠 · 门店出', 'Discounts · stores'],
  'ls.fn.disc_note': ['优惠 · 总部出 + 门店出 = 订单上的“店铺出资”优惠（规则 LS4）', 'Discounts · HQ + stores = the store\'s discounts on the orders (rule LS4)'],
  'ls.rc.hq_part': ['其中总部出 {m}', 'of which the head office pays {m}'],
})

export interface HQPromoCopy { branch_id: number; name: string; status: string; used: number }
export interface HQPromotion extends Omit<Promotion, 'brand_ids' | 'name_tr'> {
  currency: string
  stores: { all: boolean; groups: number[]; stores: number[] }
  main_brand: boolean; chain_brand_ids: number[]
  hq_funded: boolean
  updated_at: string
  copies: HQPromoCopy[]
}
export interface HQStorePromo extends Promotion { branch_id: number }
export interface HQPromoGood { id: number; code: string; name: string; price: number; category: string; choose: boolean }
export interface HQPromos {
  promotions: HQPromotion[]
  local_promos: boolean
  own: HQStorePromo[]
  stores: { id: number; name: string; currency: string; groups: number[] }[]
  groups: { id: number; name: string }[]
  brands: { id: number; name: string; color: string }[]
  goods: HQPromoGood[]
  currency: string
}

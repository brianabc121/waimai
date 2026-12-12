// The head office's coupons (连锁券, docs/CHAIN_DESIGN.md §10.2, §24.16):
// texts ([zh, en]; the other languages are in locales/) and what the page
// reads. The head office makes coupons to claim for some stores and brands;
// a customer claims one on any of their pages and uses it at any of them.
// "Who pays" only splits the reports (LS4).
import { extend } from './i18n'
import type { CouponBatch } from './types'

extend({
  'ls.nav.coupons': ['优惠券', 'Coupons'],
  'ls.hc.title': ['优惠券', 'Coupons'],
  'ls.hc.sub': ['总部发的券在适用的门店都能领、都能用；门店自己发的券只在本店用', 'Head office coupons are claimed and used at every store they are for; a store\'s own only there'],
  'ls.hc.list': ['总部发的券', 'Head office coupons'],
  'ls.hc.list_hint': ['顾客在适用门店的店铺页领取，下单时自动用', 'Customers claim them on the pages of their stores; they apply by themselves at checkout'],
  'ls.hc.new': ['新建连锁券', 'New coupon'],
  'ls.hc.none': ['还没有总部发的券', 'No head office coupons yet'],
  'ls.hc.c.coupon': ['券', 'Coupon'],
  'ls.hc.c.days': ['有效期', 'Valid'],
  'ls.hc.c.claimed': ['已领', 'Claimed'],
  'ls.hc.c.used': ['已用', 'Used'],
  'ls.hc.by_store': ['{name}：领 {claimed} · 用 {used}', '{name}: {claimed} claimed · {used} used'],
  'ls.hc.spent': ['已抵 {m}', '{m} off'],
  'ls.hc.f_kind': ['券的种类', 'Kind'],
  'ls.hc.f_quota': ['总共发多少张', 'How many in all'],
  'ls.hc.f_per': ['每人最多领', 'Per customer'],
  'ls.hc.f_quota_hint': ['总张数和每人张数都是全部门店一起算；顾客在哪家店领都一样', 'The number in all and per customer count at every store together, wherever claimed'],
  'ls.hc.f_stores_hint': ['顾客领券那一刻的适用门店跟着券走：以后组里加了店，之前领的券在新店不能用', 'A coupon keeps the stores it was for when claimed: a store added to the group later does not take the coupons claimed before'],
  'ls.hc.f_funder_hint': ['改“谁出钱”只影响以后领的券', 'Changing who pays applies to coupons claimed from now'],
  'ls.hc.end_confirm': ['结束后顾客不能再领，已领的券到期前仍可用。确定结束？', 'Customers can no longer claim it; coupons already claimed stay usable. End it?'],
  // the store's coupon page
  'ls.hc.store_title': ['总部发的券', 'Head office coupons'],
  'ls.hc.store_hint': ['只读 · 在适用的门店都能领、都能用，只能在总部改', 'Read only · claimed and used at every store they are for; changed at the head office'],
  'ls.hc.here': ['本店领 {claimed} · 本店用 {used} · 抵 {spent}', '{claimed} claimed here · {used} used here · {spent} off'],
  'ls.e.HQ_COUPON': ['这是总部发的券，只能在总部改', 'This is the head office\'s coupon: change it at the head office'],
})

export interface HQCouponStore { branch_id: number; name: string; claimed: number; used: number; spent: number }
export interface HQCoupon extends CouponBatch {
  stores: { all: boolean; groups: number[]; stores: number[] }
  by_store: HQCouponStore[]
}
export interface HQCoupons {
  coupons: HQCoupon[]
  stores: { id: number; name: string; currency: string; groups: number[] }[]
  groups: { id: number; name: string }[]
  brands: { id: number; name: string; color: string }[]
  currency: string
}
// a head office coupon as a store sees it, with how it went there
export interface HQStoreCoupon extends CouponBatch { here: HQCouponStore }

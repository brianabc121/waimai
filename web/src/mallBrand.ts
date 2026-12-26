// A head office brand for the customer (docs/CHAIN_DESIGN.md §8.3, §24.13,
// 效果图 09): its page at /mall/b/<slug> lists its outlets, nearest first and
// the ones that deliver ahead, and picks one; the mall shows one card a
// brand; an outlet's page can switch to another outlet, the cart going along
// and priced there. Texts ([zh, en]; the other languages are in locales/),
// types and calls.
import { extend } from './i18n'
import { get, post } from './api'
import { locale } from './i18n'
import type { MallStore } from './mall'

extend({
  'ls.bp.outlets': ['{n} 家分店', '{n} outlets'],
  'ls.bp.reviews': ['{n} 条评价（各分店合计）', '{n} reviews (all outlets)'],
  'ls.bp.pick_title': ['选分店', 'Choose an outlet'],
  'ls.bp.to': ['送到 {place}', 'To {place}'],
  'ls.bp.no_spot': ['还没选送到哪：先在商城首页选位置，就能按远近排、算配送费', 'No address yet: choose where on the mall’s home page to sort by distance and see the fees'],
  'ls.bp.picked': ['帮你选的', 'Picked for you'],
  'ls.bp.go': ['进 {name} 点单', 'Order at {name}'],
  'ls.bp.go_eta': ['{name} · 约 {n} 分钟送到', '{name} · about {n} min'],
  'ls.bp.far': ['还有 {n} 家分店离你太远，没列出来', '{n} more outlets are too far to list'],
  'ls.bp.auto': ['默认选“最近、能送到、营业中”的那家', 'The nearest open outlet that delivers to you is picked'],
  'ls.bp.none': ['附近没有这个品牌的分店', 'No outlet of this brand near you'],
  'ls.bp.too_far_pickup': ['送不到这里 · 可以自取', 'Does not deliver here · pickup'],
  'ls.bp.too_far': ['送不到这里', 'Does not deliver here'],
  'ls.bp.missing': ['没有这个品牌', 'No such brand'],
  'ls.bp.more': ['还有 {n} 家分店', '{n} more outlets'],
  'ls.os.switch': ['换分店', 'Switch outlet'],
  'ls.os.title': ['换到哪家分店', 'Switch to which outlet'],
  'ls.os.now': ['（现在）', '(now)'],
  'ls.os.recount': ['购物车按{name}重新算', 'The cart at {name}'],
  'ls.os.same': ['价格不变', 'Same price'],
  'ls.os.gone_item': ['{name}没有，会从购物车拿掉', 'Not at {name}: taken out of the cart'],
  'ls.os.gone_option': ['{name}没有这个选项，会从购物车拿掉', '{name} does not offer this choice: taken out of the cart'],
  'ls.os.goods': ['商品', 'Goods'],
  'ls.os.later': ['配送费和优惠到结算页再算', 'Delivery and offers are worked out at checkout'],
  'ls.os.go': ['换到{name}', 'Switch to {name}'],
  'ls.os.empty': ['购物车是空的，直接换过去', 'The cart is empty: just switch'],
  'ls.os.none': ['附近没有别的分店', 'No other outlet near you'],
  'ls.fv.on': ['已关注{brand}，所有分店都算', 'Following {brand}: every outlet'],
  'ls.fv.off': ['已取消关注{brand}（所有分店）', 'Unfollowed {brand} (every outlet)'],
  'ls.fv.outlets': ['{n} 家分店', '{n} outlets'],
})

export interface ChainRef { id: number; slug: string; name: string; name_en: string; outlets?: number; more: number; store?: string }
export interface BrandOutlet extends MallStore { store?: string; name_tr?: string }
export interface MallBrandPage {
  id: number; slug: string; name: string; name_en: string; code: string; color: string; logo_url: string; cover_url: string; intro: string
  rating: number | null; rating_default?: boolean; reviews: number; outlets: BrandOutlet[]; pick: string; far: number
}
export interface CarriedLine { item_id: number; option_ids: number[]; note_tags: number[]; missing?: 'item' | 'option' }

export function mallBrand(slug: string, spot: { lat: number; lng: number } | null): Promise<MallBrandPage> {
  const p = new URLSearchParams({ lang: locale.value })
  if (spot) { p.set('lat', String(spot.lat)); p.set('lng', String(spot.lng)) }
  return get<MallBrandPage>(`/mall/b/${encodeURIComponent(slug)}?${p}`)
}

export const carryCart = (slug: string, from: string, to: string, lines: { item_id: number; option_ids: number[]; note_tags?: number[] }[]) =>
  post<{ lines: CarriedLine[] }>(`/mall/b/${encodeURIComponent(slug)}/carry`, {
    from, to, lines: lines.map(l => ({ item_id: l.item_id, option_ids: l.option_ids, note_tags: l.note_tags ?? [] })) })

export const brandPath = (slug: string) => `/mall/b/${slug}`

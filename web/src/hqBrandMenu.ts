// The head office's brand catalogs (docs/CHAIN_DESIGN.md §8.2, §24.12, rule
// LS13): the head office picks its goods for a brand, names them, gives them
// pictures and brand prices, and hands the catalog down to the brand's
// outlets, where it is locked. A brand price goes through each store's price
// plan (its percentage and rounding); none = each store's own price. Texts
// ([zh, en]; the other languages are in locales/) and what the pages read.
import { extend } from './i18n'

extend({
  'ls.bm.link': ['品牌商品目录', 'Brand catalog'],
  'ls.bm.title': ['{name} · 品牌商品目录', '{name} · brand catalog'],
  'ls.bm.sub': ['从总部商品库里挑这个品牌卖的商品，改名、换图、定品牌价，下发到 {n} 家分店；只用于外卖和自取，堂食仍用门店商品目录', 'Pick the head office goods this brand sells, with its names, pictures and brand prices, and hand them down to its {n} outlets; delivery and pickup only, dine-in uses the store catalog'],
  'ls.bm.own': ['总部统一定这个品牌的商品目录', 'The head office sets this brand’s catalog'],
  'ls.bm.own_hint': ['下发以后，分店的外卖和自取只卖下面勾选的商品，分店改不了；规格、加料、口味、库存跟着门店里的总部商品走', 'Once handed down, the outlets sell only the goods ticked below for delivery and pickup, and cannot change them; options, toppings, notes and stock follow the store’s head office goods'],
  'ls.bm.off_hint': ['现在每家分店自己定：卖门店全部商品，或者在门店的“品牌商品目录”里自己挑', 'Each outlet sets its own now: the store’s whole catalog, or its own picks in the store’s brand catalog'],
  'ls.bm.local': ['分店可以把门店自己的商品加进来（排在总部的后面）', 'Outlets may add the store’s own goods (after the head office’s)'],
  'ls.bm.from': ['从一家分店现在的目录带过来', 'Start from an outlet’s catalog'],
  'ls.bm.from_go': ['带过来', 'Bring in'],
  'ls.bm.from_done': ['已带过来 {n} 件总部商品；门店自己的商品 {skipped} 件不能放进总部的目录。改好后点保存', 'Brought in {n} head office goods; the store’s own {skipped} cannot go in the head office’s catalog. Change it and save'],
  'ls.bm.good': ['总部商品', 'Head office good'],
  'ls.bm.hq_price': ['总部价 {p}', 'Head office {p}'],
  'ls.bm.no_plan': ['不参加价格方案', 'No price plan'],
  'ls.bm.not_out': ['没下发过', 'Never handed down'],
  'ls.bm.price_ph': ['各店价', 'Each store’s'],
  'ls.bm.hint': ['品牌价留空 = 各分店卖门店价（门店改过的价也算）。写了品牌价，有价格方案的店按方案的百分比加减再取整（机场店 +15%、取整到 ₱5：₱350 → ₱405），方案里给这件商品写死的价只管门店价；门店不能改品牌价。下发只影响以后的单', 'A blank brand price = each outlet sells at the store’s price (its own price included). A brand price goes through a store’s price plan, by its percentage and rounding (airport +15%, up to ₱5: ₱350 → ₱405); a price the plan writes for the good is the store’s price only; stores cannot change brand prices. Handing down changes later orders only'],
  'ls.bm.unpublished': ['改了还没下发：分店还是上次下发的样子', 'Changed, not handed down: the outlets have what was handed down last'],
  'ls.bm.published': ['分店已经是这个目录 · 上次下发 {at}', 'The outlets have this catalog · handed down {at}'],
  'ls.bm.never': ['还没下发过', 'Never handed down'],
  'ls.bm.publish': ['下发到分店…', 'Hand down to outlets…'],
  'ls.bm.saved': ['已保存，还没下发', 'Saved, not handed down yet'],
  'ls.bm.pv.title': ['下发品牌商品目录', 'Hand down the brand catalog'],
  'ls.bm.pv.sub': ['每家分店会变成什么样，价格是分店卖的价', 'What each outlet will have, at the prices it sells at'],
  'ls.bm.pv.add': ['加上', 'Add'],
  'ls.bm.pv.update': ['改', 'Change'],
  'ls.bm.pv.remove': ['拿掉', 'Take off'],
  'ls.bm.pv.same': ['没有变化', 'No change'],
  'ls.bm.pv.missing': ['这家店没有：{names}（不在适用门店、币种不同或还没下发到这家店）', 'Not at this store: {names} (out of scope, another currency, or not handed down here yet)'],
  'ls.bm.pv.off': ['总部不再定目录：这家分店以后卖门店的商品', 'The head office stops setting the catalog: this outlet sells the store’s goods'],
  'ls.bm.pv.menu': ['分类、顺序或设置改了', 'Categories, order or settings changed'],
  'ls.bm.pv.go': ['下发', 'Hand down'],
  'ls.bm.pv.done': ['已下发到 {n} 家分店', 'Handed down to {n} outlets'],
  'ls.bm.pv.items': ['{n} 件', '{n} goods'],
  'ls.bm.pv.none': ['还没有分店', 'No outlets yet'],
  'ls.bm.card_hq': ['商品目录总部定', 'Catalog set by the head office'],
  'ls.bm.card_store': ['商品目录各分店自己定', 'Each outlet sets its catalog'],
  'ls.bm.st.hq': ['这个品牌的商品目录由总部定（上次下发 {at}）：总部的商品、分类、名称、图片和价格分店改不了，售罄在门店商品目录里点', 'The head office sets this brand’s catalog (handed down {at}): its goods, categories, names, pictures and prices are locked here; sold out is set in the store catalog'],
  'ls.bm.st.local': ['可以把本店自己的商品加进来，排在总部的后面', 'You may add the store’s own goods, after the head office’s'],
  'ls.bm.st.local_off': ['总部规定分店只卖总部的目录', 'The head office lets outlets sell only its catalog'],
  'ls.bm.price_over': ['“{name}”是总部的商品，品牌价要在 {low} – {high} 之间（总部允许门店改的范围），或者留空按门店价卖', '“{name}” is a head office good: its brand price must be {low} – {high} (what the head office lets the store charge), or left empty to sell at the store’s price'],
  'ls.bm.price_locked': ['“{name}”的价格总部定了门店不能改，品牌价留空按门店价卖', 'The head office fixes the price of “{name}”: leave its brand price empty to sell at the store’s price'],
  'ls.e.HQ_BRAND_MENU': ['这个品牌的商品目录由总部定：总部的商品只有总部能放进来', 'The head office sets this brand’s catalog: only it puts its goods in'],
  'ls.e.BRAND_MENU_EMPTY': ['至少挑一件商品', 'Pick at least one good'],
  'ls.e.ITEM_UNKNOWN': ['有商品已经不在商品库里了，刷新再试', 'A good is no longer in the goods list: reload and try again'],
})

export interface HQBrandItem {
  hq_item_id: number; category_id: number | null; name: string; name_en: string; image_url: string; price: number | null; published: boolean
}
export interface HQBrandCategory { id: number; name: string; name_en: string; sort: number }
export interface HQBrandGood {
  id: number; code: string; name: string; name_en: string; category: string; image_url: string; price: number; no_plan: boolean; published: boolean
}
export interface HQBrandOutlet { brand_id: number; branch_id: number; store_name: string; name: string; is_main: boolean; delivery: boolean; status: string }
export interface HQBrandMenu {
  chain_brand_id: number; brand: string; own_menu: boolean; outlet_local: boolean; categories: HQBrandCategory[]; items: HQBrandItem[]
  changed_at: string | null; published_at: string | null; unpublished: boolean; currency: string; goods: HQBrandGood[]; outlets: HQBrandOutlet[]
}
export interface HQBrandMenuDraft { categories: HQBrandCategory[]; items: HQBrandItem[]; skipped: number }
export interface BrandMenuChange { item: string; action: 'add' | 'remove' | 'update'; from?: number; to?: number; from_name?: string }
export interface BrandMenuOutletPlan {
  brand_id: number; branch_id: number; name: string; store: string; off: boolean; changes: BrandMenuChange[]; missing: string[]; items: number
}
export interface BrandMenuPlan { outlets: BrandMenuOutletPlan[]; changes: number; menu: boolean }

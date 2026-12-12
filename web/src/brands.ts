// One store, several brands (docs/MULTI_BRAND_DESIGN.md): the brands the
// signed-in person works on in the current store, the one picked on a page,
// and the texts. A store that never added a brand has only its main brand,
// and pages show no brand picker or tags then.
import { computed, ref, watch } from 'vue'
import { extend } from './i18n'
import { currentRole } from './session'
import type { BrandRef } from './types'

extend({
  'br.nav': ['品牌', 'Brands'],
  'br.title': ['品牌', 'Brands'],
  'br.sub': ['一个门店 = 一个厨房；下面挂一个堂食品牌和多个外卖品牌', 'One store is one kitchen, with one dine-in brand and several delivery brands'],
  'br.store_note': ['厨房、员工、桌台、骑手、钱箱、配送范围由各品牌共用', 'The kitchen, staff, tables, riders, cash drawer and delivery area are shared by the brands'],
  'br.add': ['新建外卖品牌', 'New delivery brand'],
  'br.edit': ['编辑品牌', 'Edit brand'],
  'br.main': ['主品牌', 'Main brand'],
  'br.hq_tag': ['总部品牌的分店', 'Head office brand outlet'],
  'br.hq_note': ['这是总部品牌的分店：名字、代码、颜色、经营方式和图片由总部在“品牌”页定；这里能改营业时间、暂停和是否在商城显示', 'An outlet of the head office\'s brand: its name, code, colour, how it sells and pictures are set on the head office\'s Brands page; here you set its hours, pause and whether it shows in the mall'],
  'br.code': ['品牌代码', 'Brand code'],
  'br.code_hint': ['2–8 位字母或数字，全平台唯一；代客单号以它开头', '2–8 letters or digits, unique on the platform; staff order numbers start with it'],
  'br.preview': ['代客单号预览：{no}，同日第二单 {no2}', 'Staff order numbers: {no}, the second that day {no2}'],
  'br.name': ['品牌名', 'Brand name'],
  'br.color': ['标签颜色', 'Tag colour'],
  'br.color_hint': ['后台订单、后厨、地图上用这个颜色', 'Used on orders, the kitchen screen and maps'],
  'br.kind': ['类型', 'Takes'],
  'br.dine': ['堂食', 'Dine-in'],
  'br.delivery': ['外卖 / 自取', 'Delivery / pickup'],
  'br.dine_taken': ['本店已有堂食品牌', 'The store already has a dine-in brand'],
  'br.hours': ['营业时间', 'Hours'],
  'br.hours_store': ['跟门店', 'Same as the store'],
  'br.hours_own': ['单独设', 'Own hours'],
  'br.mall': ['在河马商城显示为一家独立的店', 'Show it in the mall as a shop of its own'],
  'br.paused': ['暂停接单', 'Paused'],
  'br.open': ['营业中', 'Open'],
  'br.disabled': ['已停用', 'Switched off'],
  'br.disable': ['停用品牌', 'Switch off'],
  'br.enable': ['重新启用', 'Switch on'],
  'br.disable_ask': ['停用后顾客看不到这个品牌、不能下单；订单、会员、账单都保留。确定停用？', 'Customers will no longer see or order from this brand; its orders, members and bills are kept. Switch it off?'],
  'br.today': ['今日 {n} 单 · {s}', 'Today {n} orders · {s}'],
  'br.site': ['专属网址', 'Own page'],
  'br.rules': ['一个门店最多 1 个堂食品牌；外卖品牌最多 {n} 个。品牌代码全平台唯一，改代码只影响以后的单。有订单的品牌只能停用不能删，主品牌不能停用。', 'A store has at most one dine-in brand and {n} delivery brands. Brand codes are unique on the platform and a new code only applies to new orders. Brands are switched off, not deleted; the main brand stays on.'],
  'br.save': ['保存品牌', 'Save brand'],
  'br.pick': ['品牌', 'Brand'],
  'br.all': ['全部品牌（合并）', 'All brands (together)'],
  'br.staff': ['可管品牌', 'Brands'],
  'br.staff_all': ['全部品牌', 'All brands'],
  'br.staff_hint': ['限定后：下单、会员、券、活动、账单只出现这些品牌；后厨和骑手不受限。', 'Limited: ordering, members, coupons, promotions and bills show only these brands; the kitchen and riders are not limited.'],
  'br.members_note': ['会员按品牌独立：同一个电话在不同品牌是两个会员。', 'Members are kept per brand: one phone number is a separate member in each brand.'],
  'br.err.code_taken': ['这个品牌代码已被使用', 'This brand code is taken'],
  'br.err.code_invalid': ['品牌代码是 2–8 位字母或数字', 'A brand code is 2 to 8 letters or digits'],
  'br.err.dine_taken': ['本店已有堂食品牌', 'The store already has a dine-in brand'],
  'br.err.limit': ['外卖品牌已到上限（{n} 个）', 'The store has the most delivery brands it may have ({n})'],
  'br.err.main': ['主品牌不能停用', 'The main brand cannot be switched off'],
  'br.promo_brands': ['适用品牌', 'Brands'],
  'br.look': ['顾客看到的样子', 'What customers see'],
  'br.look_hint': ['品牌在商城和专属页面是一家独立的店；不传就用门店的标志和封面。', 'In the mall and on its own page the brand is a shop of its own; without pictures it uses the store\'s.'],
  'br.logo': ['品牌标志', 'Brand logo'],
  'br.cover': ['品牌封面', 'Brand cover'],
  'br.intro': ['一句话简介（商城卡片上显示）', 'One-line introduction (on the mall card)'],
  'br.cash_store': ['钱箱是整个门店共用的，现金清点和骑手交回只在“全部品牌”里看。', 'The cash drawer is the whole store\'s: counting cash and riders\' hand-ins are under "All brands".'],
  'br.by_brand': ['营业额按品牌', 'Takings by brand'],
  'br.by_brand_hint': ['各品牌相加 = 合计', 'The brands add up to the total'],
  'sp.about_brand': ['这次问的是哪个品牌', 'Which brand this is about'],
  'sp.whole_store': ['整个门店', 'The whole store'],
  'as.about_brand': ['商家问的是这个品牌', 'The store is asking about this brand'],
  'as.brands': ['品牌', 'Brands'],
  'ch.from_brand': ['顾客从这个品牌发来', 'Customer wrote to this brand'],
  'br.map_color': ['地址点按品牌上色（热力图按总单量）', 'Colour dots by brand (the heat is every brand)'],
  'br.platform_owe': ['平台应收', 'Platforms owe'],
  'br.pf_hint': ['每个品牌在外卖平台上是一家单独的店：平台店铺号、佣金、加价各填各的。手填的平台商品价只用于主品牌，其他品牌按品牌价加价。', 'Each brand is a shop of its own on the platforms, with its own shop ID, commission and markup. Platform prices typed by hand are the main brand\'s; other brands mark up their own prices.'],
  'bm.link': ['品牌商品目录', 'Brand catalog'],
  'bm.title': ['{name} · 品牌商品目录', '{name} · brand catalog'],
  'bm.sub': ['从门店商品里挑这个品牌卖的商品，可以改名、换图、单独定价；规格、加料、口味、出品档口和沽清跟门店商品走。只用于外卖和自取，堂食仍用门店商品目录。', 'Pick which of the store\'s items this brand sells, with its own names, pictures and prices. Options, toppings, notes, stations and sold-out stay with the store\'s item. Delivery and pickup only; dine-in uses the store catalog.'],
  'bm.own': ['使用品牌自己的商品目录', 'Use a catalog of its own'],
  'bm.own_hint': ['顾客在这个品牌下单只看到下面勾选的商品，按品牌的分类、名称和价格。', 'Customers ordering from this brand see only the items ticked below, under the brand\'s categories, names and prices.'],
  'bm.store_hint': ['现在这个品牌卖门店全部商品，名称和价格和门店一样。', 'This brand sells all of the store\'s items as they are.'],
  'bm.copy': ['从其他品牌复制', 'Copy from another brand'],
  'bm.copy_go': ['复制过来', 'Copy'],
  'bm.copied': ['已复制，改好后点保存', 'Copied. Change it and save.'],
  'bm.cats': ['品牌分类', 'Brand categories'],
  'bm.add_cat': ['新增分类', 'Add category'],
  'bm.cat_name': ['分类名', 'Category name'],
  'bm.no_cats': ['还没有分类，商品都放在“其他”', 'No categories yet; items go under "More"'],
  'bm.search': ['搜索编号或商品名', 'Search code or name'],
  'bm.pick_all': ['全选', 'Tick all'],
  'bm.pick_none': ['全不选', 'Untick all'],
  'bm.picked': ['已选 {n} 件', '{n} picked'],
  'bm.dish': ['门店商品', 'Store item'],
  'bm.brand_name': ['品牌商品名（留空同门店）', 'Brand name (blank = same)'],
  'bm.price': ['品牌价', 'Brand price'],
  'bm.cat': ['分类', 'Category'],
  'bm.on_sale': ['上架', 'On sale'],
  'bm.cat_more': ['其他', 'More'],
  'bm.pic': ['品牌图片', 'Brand picture'],
  'bm.pic_own': ['已换图', 'Own picture'],
  'bm.pic_hint': ['留空用门店商品的图片', 'Leave empty to use the store item\'s picture'],
  'bm.pic_store': ['用门店图片', 'Use the store picture'],
  'bm.done': ['好的', 'Done'],
  'bm.hint': ['价格留空就是门店价。改品牌价只影响以后的单；后厨屏在括号里显示门店商品名。', 'A blank price means the store price. A new price only applies to new orders; the kitchen screen shows the store item name in brackets.'],
  'br.promo_hint': ['只在勾选的品牌下单时生效，不跨品牌', 'Only orders at the ticked brands get it'],
})

// brandsHere are the brands the person works on in the current store, main first.
export const brandsHere = (): BrandRef[] => currentRole()?.brands ?? []
// multiBrand: the store has more than one brand, so pages show brand pickers and tags.
export const multiBrand = () => brandsHere().length > 1
export const deliveryBrands = () => brandsHere().filter(b => b.active && b.delivery)
export const brandById = (id: number | null | undefined) => brandsHere().find(b => b.id === id) ?? null

// useBrandPick is the brand a page works on, remembered per page on this
// device; 0 is "every brand together" where allowAll is set.
export function useBrandPick(key: string, list: () => BrandRef[] = brandsHere, allowAll = false) {
  const saved = Number(localStorage.getItem('brand-' + key) || 0)
  const pick = ref<number>(0)
  const fix = () => {
    const ids = list().map(b => b.id)
    if (allowAll && pick.value === 0) return
    if (!ids.includes(pick.value)) pick.value = ids.includes(saved) ? saved : allowAll ? 0 : ids[0] ?? 0
  }
  pick.value = saved
  fix()
  watch(() => list().map(b => b.id).join(','), fix)
  watch(pick, v => { try { localStorage.setItem('brand-' + key, String(v)) } catch { /* private window */ } })
  const brand = computed(() => list().find(b => b.id === pick.value) ?? null)
  return { pick, brand }
}

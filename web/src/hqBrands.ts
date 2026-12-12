// The head office's brands, outlets and members (docs/CHAIN_DESIGN.md §8.1,
// §9.1, mockup 08): texts ([zh, en]; the other languages are in locales/)
// and what the pages read. A brand is the head office's; a store that opens
// it has an outlet of it — its own page, hours and pause — and the brand's
// members are one list with one run of numbers at every outlet (rule LS5).
import { extend } from './i18n'

extend({
  'ls.nav.brands_h': ['品牌和会员', 'Brands and members'],
  'ls.nav.brands': ['品牌', 'Brands'],
  'ls.nav.members': ['会员', 'Members'],
  'ls.bd.sub': ['品牌属于总部；每家店“开通”一个品牌，就是在那家店开一个分店', 'Brands are the head office\'s; a store that opens one has an outlet of it'],
  'ls.bd.new': ['新建品牌', 'New brand'],
  'ls.bd.edit': ['编辑品牌', 'Edit brand'],
  'ls.bd.hq': ['属于总部', 'Head office'],
  'ls.bd.empty': ['还没有总部品牌。可以把某家店现有的品牌升上来（它的会员跟着来），或者新建一个', 'No head office brand yet. Bring up one of a store\'s brands (its members come with it), or make a new one'],
  'ls.bd.members_n': ['会员 {n} 位', '{n} members'],
  'ls.bd.page': ['品牌页 /{slug}', 'Brand page /{slug}'],
  'ls.bd.outlets': ['分店 {n} 家', '{n} outlets'],
  'ls.bd.outlets_hint': ['开通一个品牌 = 在这家店开一个分店', 'Opening a brand = an outlet in that store'],
  'ls.bd.open_more': ['开通到别的店', 'Open at another store'],
  'ls.bd.c.outlet': ['分店 · 店铺号网址', 'Outlet · page'],
  'ls.bd.c.hours': ['营业时间', 'Hours'],
  'ls.bd.c.platforms': ['外卖平台店', 'Platform shops'],
  'ls.bd.c.state': ['状态', 'State'],
  'ls.bd.hours_store': ['跟门店 {h}', 'The store\'s {h}'],
  'ls.bd.hours_own': ['{h} 本店改过', '{h} its own'],
  'ls.bd.st.open': ['营业中', 'Open'],
  'ls.bd.st.paused': ['暂停', 'Paused'],
  'ls.bd.st.off': ['停用', 'Off'],
  'ls.bd.st.preparing': ['筹备中', 'Preparing'],
  'ls.bd.main_tag': ['门店本身', 'The store itself'],
  'ls.bd.members_row': ['会员', 'Members'],
  'ls.bd.members_one': ['一个品牌一个会员号（{n} 家分店通用）', 'One member number for the brand ({n} outlets)'],
  'ls.bd.what': ['品牌和分店各管什么', 'What the brand and the outlets each set'],
  'ls.bd.what_brand': ['品牌（总部管）', 'Brand (head office)'],
  'ls.bd.what_brand_1': ['名字、品牌代码（代客单号 {code}000112）、颜色、简介', 'Name, code (staff order numbers {code}000112), colour, introduction'],
  'ls.bd.what_brand_2': ['会员和会员号：在哪家分店登记都是同一个号', 'Members and their numbers: the same number at every outlet'],
  'ls.bd.what_brand_3': ['品牌商品目录（总部可以统一定、下发到各分店）；品牌页、商城里的那张卡（下一步）', 'The brand catalog (the head office may set it for every outlet); the brand page and mall card (next step)'],
  'ls.bd.what_outlet': ['分店（每家店）', 'Outlet (each store)'],
  'ls.bd.what_outlet_1': ['店铺号网址、桌上的二维码、专属页面', 'Its page, the QR codes on its tables, its own pages'],
  'ls.bd.what_outlet_2': ['营业时间（默认跟门店）、暂停营业', 'Hours (the store\'s unless set), pause'],
  'ls.bd.what_outlet_3': ['外卖平台店、评价、客户消息；配送范围、厨房、钱箱跟着门店走', 'Platform shops, reviews, customer messages; delivery areas, kitchen and cash stay the store\'s'],
  'ls.bd.f.from': ['从哪来', 'From'],
  'ls.bd.f.from_new': ['新建一个品牌', 'A new brand'],
  'ls.bd.f.from_store': ['把 {store} 的“{brand}”升上来', 'Bring up {store}\'s “{brand}”'],
  'ls.bd.f.from_hint': ['升上来的品牌就是第一家分店，它的 {n} 位会员成了品牌的会员，号不变', 'The brand brought up is the first outlet; its {n} members become the brand\'s, numbers unchanged'],
  'ls.bd.f.name': ['品牌名', 'Brand name'],
  'ls.bd.f.name_en': ['英文名（可不填）', 'English name (optional)'],
  'ls.bd.f.code': ['品牌代码', 'Brand code'],
  'ls.bd.f.code_hint': ['2–8 个字母或数字，代客单号用；所有分店一个代码：{no}，同一天第二单 {no2}', '2–8 letters or digits for staff order numbers; one code for every outlet: {no}, the second that day {no2}'],
  'ls.bd.f.color': ['颜色', 'Colour'],
  'ls.bd.f.intro': ['简介', 'Introduction'],
  'ls.bd.f.sync': ['代码、颜色、简介改了，所有分店一起改', 'Code, colour and introduction change at every outlet'],
  'ls.bd.o.title': ['开通品牌', 'Open the brand'],
  'ls.bd.o.edit': ['分店', 'Outlet'],
  'ls.bd.o.brand': ['品牌', 'Brand'],
  'ls.bd.o.store': ['开在哪家店', 'At which store'],
  'ls.bd.o.how': ['怎么开', 'How'],
  'ls.bd.o.how_main': ['这家店本身就是这个品牌', 'The store itself is this brand'],
  'ls.bd.o.how_main_hint': ['门店现在的样子（{name}）改成这个品牌的分店：网址、二维码、外卖平台店照旧', 'The store as it is ({name}) becomes the outlet: its page, QR codes and platform shops stay'],
  'ls.bd.o.how_new': ['在这家店另开一个分店', 'One more outlet in the store'],
  'ls.bd.o.how_new_hint': ['像一店多品牌：同一个厨房，多一个店铺页', 'Like a store with several brands: one kitchen, one more shop page'],
  'ls.bd.o.how_taken': ['这家店本身已经是“{name}”的分店', 'The store itself is already an outlet of “{name}”'],
  'ls.bd.o.name': ['分店名', 'Outlet name'],
  'ls.bd.o.url': ['店铺号网址', 'Page'],
  'ls.bd.o.url_new': ['开通后自动给：/{slug}', 'Given when opened: /{slug}'],
  'ls.bd.o.hours': ['营业时间', 'Hours'],
  'ls.bd.o.hours_store': ['跟门店 {h}', 'The store\'s {h}'],
  'ls.bd.o.hours_own': ['自己设', 'Its own'],
  'ls.bd.o.modes': ['经营方式', 'Sells'],
  'ls.bd.o.dine': ['堂食', 'Dine-in'],
  'ls.bd.o.delivery': ['外卖和自取', 'Delivery and pickup'],
  'ls.bd.o.paused': ['暂停营业', 'Paused'],
  'ls.bd.o.off': ['停用这个分店', 'Switch the outlet off'],
  'ls.bd.o.off_hint': ['门店本身不能停用，只能暂停', 'The store itself cannot be switched off, only paused'],
  'ls.bd.o.members_first': ['这是品牌的第一家分店：会员从这里开始编号', 'The brand\'s first outlet: members are numbered from here'],
  'ls.bd.o.members_join': ['会员号跟品牌走：在这里下单的会员和其他分店是同一个号', 'Member numbers are the brand\'s: one number at every outlet'],
  'ls.bd.o.members_merge': ['这家店现有 {n} 位会员会并进{brand}：{merge} 位和品牌会员手机号相同，合成一个（订单、地址都跟过去）；其余 {renumber} 位从 {next} 号起接着编号，旧号留着认得出旧单', 'The store\'s {n} members join {brand}: {merge} share a phone number with a brand member and become that member (orders and addresses with them); the other {renumber} are numbered on from {next}, their old numbers kept for old orders'],
  'ls.bd.o.members_none': ['这家店现在没有会员', 'The store has no members yet'],
  'ls.bd.o.platforms': ['外卖平台店开通以后在门店“平台”里设；配送范围、厨房、钱箱用这家店的', 'Platform shops are set in the store\'s Platforms; delivery areas, kitchen and cash are the store\'s'],
  'ls.bd.o.open': ['开通', 'Open'],
  'ls.bd.o.no_store': ['每家店都开通了，或者没有可以开的店', 'Every store has it, or no store can take it'],
  'ls.bd.o.parcel': ['集运店', 'parcel store'],
  'ls.mb.sub': ['一个品牌一个会员号：在哪家分店登记的、在哪家下单，都是同一个会员', 'One number for a brand\'s member, whichever outlet they joined or order at'],
  'ls.mb.all': ['全部品牌', 'Every brand'],
  'ls.mb.usual_any': ['常去：全部门店', 'Usually at: every store'],
  'ls.mb.last_any': ['最近下单：全部门店', 'Last order at: every store'],
  'ls.mb.usual': ['常去 {s}', 'Usually at {s}'],
  'ls.mb.last': ['最近在 {s}', 'Last at {s}'],
  'ls.mb.search': ['会员号、手机号、名字', 'Number, phone or name'],
  'ls.mb.c.no': ['会员号', 'Number'],
  'ls.mb.c.name': ['名字', 'Name'],
  'ls.mb.c.phone': ['手机号', 'Phone'],
  'ls.mb.c.joined': ['登记门店', 'Joined at'],
  'ls.mb.c.orders': ['订单', 'Orders'],
  'ls.mb.c.usual': ['常去哪家店', 'Usually at'],
  'ls.mb.c.last': ['最近在哪家店下单', 'Last order at'],
  'ls.mb.empty': ['没有会员', 'No members'],
  'ls.mb.total': ['共 {n} 位', '{n} in all'],
  'ls.mb.temp': ['临时号', 'Temporary'],
  'ls.mb.no_brand': ['还没有总部品牌：先在“品牌”页建一个，会员就按品牌算', 'No head office brand yet: make one on the Brands page and members go by brand'],
  'ls.e.BRAND_CODE_TAKEN': ['这个代码别的店或品牌用了，换一个', 'Another store or brand uses this code'],
  'ls.e.BRAND_CODE_INVALID': ['代码是 2–8 个字母或数字', 'A code is 2 to 8 letters or digits'],
  'ls.e.CHAIN_BRAND_PARCEL': ['集运店按唛头认会员，不能开总部品牌', 'A parcel store knows members by their marks: it cannot take a head office brand'],
  'ls.e.OUTLET_TAKEN': ['这家店已经开通了这个品牌', 'The store already has this brand'],
  'ls.e.MAIN_IS_OUTLET': ['这家店本身已经是别的品牌的分店，换“另开一个分店”', 'The store itself is already another brand\'s outlet: open one more instead'],
  'ls.e.CHAIN_OUTLET': ['这个品牌已经是总部的', 'This brand is already the head office\'s'],
  'ls.e.DINE_BRAND_TAKEN': ['这家店已经有堂食的品牌，一家店只能一个品牌做堂食', 'The store already has a dine-in brand; one per store'],
  'ls.e.BRAND_LIMIT': ['这家店的外卖品牌已经到上限', 'The store has as many delivery brands as it may'],
  'ls.e.MAIN_BRAND': ['门店本身不能停用', 'The store itself cannot be switched off'],
  'ls.e.BRAND_CLOSED': ['这个品牌停用了', 'This brand is switched off'],
})

export interface ChainOutlet {
  brand_id: number; branch_id: number; store_name: string; name: string; name_en: string; slug: string; store_no: number
  is_main: boolean; dine_in: boolean; delivery: boolean; open_time: string; close_time: string; store_open: string; store_close: string
  paused: boolean; status: 'active' | 'disabled'; store_status: string; platforms: string[]; in_reach: boolean
}
export interface ChainBrand {
  id: number; name: string; name_en: string; code: string; slug: string; color: string; logo_url: string; cover_url: string; intro: string
  status: string; member_brand_id: number | null; members: number; outlets: ChainOutlet[]
  menu_hq: boolean; menu_published_at: string | null
}
export interface HQStoreBrand {
  id: number; name: string; name_en: string; code: string; color: string; is_main: boolean; dine_in: boolean; delivery: boolean
  status: string; chain_brand_id: number | null; members: number
}
export interface HQBrandStore { id: number; name: string; slug: string; open_time: string; close_time: string; parcel: boolean; brands: HQStoreBrand[]; brand_limit: number }
export interface HQBrandsView { brands: ChainBrand[]; stores: HQBrandStore[] }
export interface OutletPreview { members: number; merge: number; renumber: number; first: boolean; next_no: number }
export interface HQMember {
  id: number; chain_brand_id: number; code: string; no: number; name: string; phone: string; status: string; joined_at: string
  joined_store: string; orders: number; last_at: string | null; last_store: string; usual_store: string; usual_id: number; last_id: number
}

export const BRAND_COLORS = ['#a02c20', '#e07a10', '#2463a6', '#2f7d4f', '#7c3aed', '#be185d', '#0f766e', '#57534e']
export const memberNo = (code: string, no: number) => code + String(no).padStart(6, '0')

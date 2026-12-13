// Texts of the platform's stock pages (docs/INVENTORY_DESIGN.md §19, §9.3,
// the fifth batch), [zh, en]: the platform back office speaks Chinese and
// English only. The starter sets, the switch of reading delivery notes,
// and a merchant's stock on its detail page.
import { extend } from '../../i18n'

export interface StarterCat { key: string; zh: string; en: string }
export interface StarterPack { zh: string; en: string; factor: number }
export interface StarterPart { key: string; qty: number }
export interface StarterItem {
  key: string; class: string; zh: string; en: string; cat: string; unit: string
  packs: StarterPack[]; batch?: number; parts?: StarterPart[]; stop?: boolean
}
export interface StarterReason { zh: string; en: string; photo: boolean; wasted: boolean }
export interface StarterSet {
  id: number; name: string; types: string[]; cats: StarterCat[]; items: StarterItem[]; reasons: StarterReason[]
  sort: number; used: number; updated_at: string
}
export interface StockPlatform { invoice_on: boolean; note_day: number; line: boolean }
export interface StockTemplatesPage { sets: StarterSet[]; types: string[]; platform: StockPlatform }

extend({
  'ad.kc.nav': ['库存起步模板', 'Stock starter sets'],
  'ad.kc.hint': ['商家第一次打开库存时，按店铺类型自动建好的分类、库存品（带包装单位，半成品带一锅用料）和报损原因。中文和英文都要写，菜单是中文的店用中文，其他用英文。商家拿到以后就是自己的，改这里不影响已经建好的。这里看不到任何商家的进价和成本。', 'What a merchant gets the first time a store turns stock on, by its kind of store: categories, stock items (with their packing units, and what one batch of a prepared item takes) and waste reasons. Write both Chinese and English: a store with a Chinese menu gets Chinese, the others English. What a merchant got is its own: changing a set here changes nobody’s stock items. No merchant’s prices or costs are shown here.'],
  'ad.kc.new': ['新模板', 'New set'],
  'ad.kc.none': ['还没有模板，没有模板的店铺类型只建“耗材”和“商品”两个分类', 'No sets yet: a kind of store in no set gets the categories 耗材 and 商品'],
  'ad.kc.counts': ['{c} 个分类 · {i} 种库存品 · {r} 个报损原因', '{c} categories · {i} stock items · {r} waste reasons'],
  'ad.kc.used': ['{n} 个商家用过', 'Used by {n} merchants'],
  'ad.kc.updated': ['{at} 改', 'Changed {at}'],
  'ad.kc.no_types': ['没有店铺类型用这个模板', 'No kind of store gets this set'],
  'ad.kc.left': ['这些店铺类型没有模板：{list}', 'Kinds of store with no set: {list}'],
  'ad.kc.edit': ['编辑', 'Edit'],
  'ad.kc.delete': ['删除', 'Delete'],
  'ad.kc.delete_q': ['删除模板“{name}”？已经用过的商家不受影响。', 'Delete the set "{name}"? Merchants who got it keep what they got.'],
  'ad.kc.saved': ['已保存“{name}”', 'Saved "{name}"'],
  'ad.kc.deleted': ['已删除', 'Deleted'],
  'ad.kc.back': ['← 返回模板列表', '← Back to the sets'],
  'ad.kc.save': ['保存模板', 'Save the set'],
  'ad.kc.name': ['模板名称', 'Name'],
  'ad.kc.sort': ['排序', 'Order'],
  'ad.kc.types': ['用于店铺类型', 'For kinds of store'],
  'ad.kc.taken': ['已在“{name}”', 'In "{name}"'],
  'ad.kc.cats': ['分类', 'Categories'],
  'ad.kc.items': ['库存品', 'Stock items'],
  'ad.kc.reasons': ['报损原因（系统自带的原因每个商家都有，这里只加这类店铺特有的）', 'Waste reasons (every merchant has the built-in ones: add only this kind of store’s own)'],
  'ad.kc.key': ['代码', 'Key'],
  'ad.kc.key_hint': ['小写字母、数字、下划线，模板内不能重复', 'a-z, 0-9 and _, once in the set'],
  'ad.kc.zh': ['中文', 'Chinese'],
  'ad.kc.en': ['英文', 'English'],
  'ad.kc.class': ['类别', 'Class'],
  'ad.kc.cat': ['分类', 'Category'],
  'ad.kc.unit': ['基本单位', 'Base unit'],
  'ad.kc.packs': ['包装单位（第一个是默认进货单位）', 'Packing units (the first is the one bought by)'],
  'ad.kc.pack_is': ['= {unit}', '= {unit}'],
  'ad.kc.batch': ['一锅出', 'One batch makes'],
  'ad.kc.parts': ['一锅用料', 'One batch takes'],
  'ad.kc.stop': ['卖完就停', 'Stop selling at none'],
  'ad.kc.photo': ['要拍照', 'Photo needed'],
  'ad.kc.wasted': ['算浪费', 'Counts as waste'],
  'ad.kc.add_cat': ['＋ 分类', '＋ Category'],
  'ad.kc.add_item': ['＋ 库存品', '＋ Stock item'],
  'ad.kc.add_pack': ['＋ 包装', '＋ Pack'],
  'ad.kc.add_part': ['＋ 用料', '＋ Part'],
  'ad.kc.add_reason': ['＋ 原因', '＋ Reason'],
  'ad.kc.remove': ['删掉', 'Remove'],
  'ad.kc.no_cat': ['不分类', 'None'],
  'ad.kc.pick': ['选择', 'Choose'],
  'ad.kc.t.': ['没说类型', 'Kind not given'],
  'ad.kc.t.quick': ['快餐小吃', 'Fast food'], 'ad.kc.t.full': ['正餐', 'Restaurant'], 'ad.kc.t.tea': ['奶茶咖啡', 'Tea & coffee'],
  'ad.kc.t.bakery': ['烘焙甜品', 'Bakery'], 'ad.kc.t.mart': ['超市便利', 'Grocery'], 'ad.kc.t.other': ['其他', 'Other'],
  'ad.kc.t.hair': ['美发', 'Hair salon'], 'ad.kc.t.nails': ['美甲美睫', 'Nails & lashes'], 'ad.kc.t.skin': ['美容护肤', 'Beauty & skin care'],
  'ad.kc.t.massage': ['按摩足疗', 'Massage'], 'ad.kc.t.pet': ['宠物美容', 'Pet grooming'], 'ad.kc.t.photo': ['摄影写真', 'Photo studio'],
  'ad.kc.t.car': ['洗车汽车美容', 'Car wash'], 'ad.kc.t.venue': ['计时场地', 'Timed places'], 'ad.kc.t.fitness': ['健身瑜伽舞蹈', 'Gym, yoga & dance'],
  'ad.kc.t.tutor': ['补习培训', 'Tutoring'], 'ad.kc.t.service': ['其他服务', 'Other services'], 'ad.kc.t.parcel': ['快递集运', 'Parcel agent'],
  'ad.kc.e.STARTER_TYPE_TAKEN': ['有店铺类型已经在别的模板里了，一个类型只能用一个模板', 'A kind of store is in another set already: a kind has one set at most'],
  'ad.kc.e.STOCK_SEMI_LOOP': ['半成品的用料绕回了它自己', 'A prepared item is made, through others, of itself'],
  // reading delivery notes (§9.3)
  'ad.kc.iv.title': ['供应商票据识别', 'Reading supplier notes'],
  'ad.kc.iv.hint': ['店员收货时在手机上拍供应商的送货单、发票（一张最多 3 页），用图片识别模型（和价目表图片导入同一个）读出供应商、单号、每一行和底下的运费、优惠、税，填进收货单，店员看过“要看”的行再入库。默认开；每次识别都记在 Token 用量页。', 'At a receipt, people photograph the supplier’s delivery note or invoice on a phone (up to 3 pages); the picture model (the one price lists are read with) reads the supplier, number, lines and the delivery, discount and tax below them into the receipt, and people look at what is marked before the goods are taken in. On by default; every reading is on the Token usage page.'],
  'ad.kc.iv.on': ['让门店拍票据自动填收货单', 'Let stores have supplier notes read'],
  'ad.kc.iv.day': ['每家门店 24 小时最多识别', 'Each store may have read, in 24 hours, up to'],
  'ad.kc.iv.day_unit': ['张', 'notes'],
  'ad.kc.iv.noline': ['还没有配置图片识别模型（MENU_VISION_MODEL），打开了商家也用不了', 'No picture model is set up (MENU_VISION_MODEL): stores cannot use it even when on'],
  'ad.kc.iv.save': ['保存', 'Save'],
  'ad.kc.iv.saved': ['已保存', 'Saved'],
  'ad.kc.iv.usage': ['看识别用量 →', 'See the readings →'],
  // a merchant's stores (the merchant's detail page)
  'ad.kc.col': ['库存', 'Stock'],
  'ad.kc.on': ['已开', 'On'],
  'ad.kc.items_n': ['{n} 种库存品', '{n} stock items'],
})

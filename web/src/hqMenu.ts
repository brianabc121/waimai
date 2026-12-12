// A store's side of the head office's goods (docs/CHAIN_DESIGN.md §7.3, §7.8,
// mockup 07): the texts of the store's goods page and of the head office's
// errors ([zh, en]; the other languages are in locales/), and what a store's
// good keeps of the head office's.
import { ApiError } from './api'
import { extend, has, money, t, whenText } from './i18n'

extend({
  'ls.mi.banner': ['本店商品目录由总部管理：总部商品 {n} 件、本地商品 {m} 件。', 'HQ runs this store’s goods: {n} from HQ, {m} of the store’s own.'],
  'ls.mi.last': ['上次下发 {at}', 'Last handed down {at}'],
  'ls.mi.up': ['{at} 起：{name} {what}', 'From {at}: {name} {what}'],
  'ls.mi.up.add': ['新加 {p}', 'new at {p}'],
  'ls.mi.up.off': ['下架', 'off sale'],
  'ls.mi.up.other': ['有改动', 'changes'],
  'ls.e.NOT_SCHEDULED': ['这次下发已经不是等着的了（下发了或取消了）', 'That hand-down is not waiting any more'],
  'ls.e.NOT_DONE': ['只能退回已经下发了的', 'Only a hand-down that happened can be gone back on'],
  'ls.mi.local_off': ['总部只让卖总部的商品，本店不能加本地商品。', 'HQ lets the store sell only its goods: no goods of the store’s own.'],
  'ls.mi.src': ['来源', 'From'],
  'ls.mi.src_all': ['来源：全部', 'From: all'],
  'ls.mi.hq': ['总部', 'HQ'],
  'ls.mi.local': ['本地', 'Own'],
  'ls.mi.lock': ['名称、图片、选项由总部改', 'Name, picture and options change at HQ'],
  'ls.mi.own_price': ['本店价', 'Store price'],
  'ls.mi.plan': ['方案价 {p}', 'Plan price {p}'],
  'ls.mi.rule.locked': ['不能改', 'fixed'],
  'ls.mi.rule.range': ['±{n}%', '±{n}%'],
  'ls.mi.rule.free': ['随便改', 'any price'],
  'ls.mi.must': ['必卖', 'Must sell'],
  'ls.mi.must_hint': ['总部定了每家店都卖，不能下架；售罄还能点', 'HQ has every store sell it: it stays on sale, sold out still works'],
  'ls.mi.price_btn': ['改价', 'Price'],
  'ls.mi.lp.title': ['改本店价', 'Store price'],
  'ls.mi.lp.from': ['来自总部', 'From HQ'],
  'ls.mi.lp.plan': ['方案价（总部下发的）', 'Plan price (from HQ)'],
  'ls.mi.lp.range': ['允许范围（±{n}%）', 'Allowed (±{n}%)'],
  'ls.mi.lp.free': ['总部让本店随便改', 'HQ lets the store set any price'],
  'ls.mi.lp.price': ['本店卖价', 'The store sells it for'],
  'ls.mi.lp.over': ['超出允许范围（{low} – {high}）', 'Outside what is allowed ({low} – {high})'],
  'ls.mi.lp.note': ['总部以后改价不会覆盖本店价，下发时总部会看到“门店改过”。', 'HQ’s later prices leave the store’s own price, and HQ sees “changed by the store” when it hands goods down.'],
  'ls.mi.lp.opts': ['选项本店价', 'The store’s prices of choices'],
  'ls.mi.lp.opts_hint': ['空着 = 总部价；能改的范围和商品一样', 'Empty: the head office’s price; the same range as the good'],
  'ls.mi.lp.opt_hq': ['总部 {p}', 'HQ {p}'],
  'ls.mi.lp.opt_over': ['{name} 要在 {low} – {high} 之间', '{name} must be between {low} and {high}'],
  'ls.mi.lp.reset': ['恢复方案价', 'Back to the plan price'],
  // the head office's errors, at the head office and at the stores
  'ls.e.HQ_ITEM': ['这件商品来自总部，门店只能改价、上下架和售罄', 'This good comes from HQ: the store changes only its price, on sale and sold out'],
  'ls.e.HQ_STOCK': ['这件商品的用料由总部定：门店只能填有几份；总部配方在本店扣库存时，不能自己限量', 'HQ sets what this good takes from stock: the store only says how many it has, and cannot limit it while HQ’s recipe is taken here'],
  // the 用料 of a head office good at a store (§7.7)
  'ls.us.count': ['总部定了按件卖。本店只填现在有几份、每天补到几份；没填之前显示售罄。', 'HQ sells it by the piece: the store fills in how many it has and the daily refill; until then it shows sold out.'],
  'ls.us.none': ['总部定了不扣库存。本店要限量，可以选“本店限量”设仅剩几份。', 'HQ takes nothing from stock for it. The store may still sell only so many: pick “Store limit”.'],
  'ls.us.recipe': ['总部定了按配方扣库存，配方本店不能改。', 'HQ takes it by its recipe; the store cannot change the recipe.'],
  'ls.us.recipe_on': ['本店开了库存，卖一份就按这个配方扣。', 'This store manages stock: each sale takes this.'],
  'ls.us.recipe_off': ['本店没开库存，配方先不扣；要限量可以选“本店限量”，打开库存后自动改回总部配方。', 'This store does not manage stock, so the recipe is not taken yet; it may sell only so many (“Store limit”) until it does.'],
  'ls.us.own': ['本店限量', 'Store limit'],
  'ls.us.hq_recipe': ['总部配方', 'HQ recipe'],
  'ls.e.HQ_TEMPLATE': ['这个模板来自总部，只有总部能改，也不能套在本店自己的商品上', 'This template comes from the head office: only it changes it, and the store’s own goods cannot use it'],
  'ls.e.HQ_LOCAL_OFF': ['总部只让卖总部的商品，门店不能加本地商品', 'HQ lets the stores sell only its goods'],
  'ls.e.HQ_MUST_SELL': ['总部定了每家店都卖这件商品，不能下架', 'HQ has every store sell this good: it stays on sale'],
  'ls.e.HQ_PRICE_LOCKED': ['总部定了这件商品的价格门店不能改', 'HQ fixes this good’s price'],
  'ls.e.HQ_PRICE_RANGE': ['超出总部允许的范围', 'Outside what HQ allows'],
  'ls.e.NOTHING_TO_PUBLISH': ['门店已经是最新的，没有要下发的', 'The stores have every change already'],
  'ls.e.PLAN_TAKEN': ['这个门店组已经有价格方案了', 'That group has a price plan already'],
  'ls.e.CODE_TAKEN': ['这个编号已经有商品用了', 'Another good has that code'],
  'ls.e.NOT_EMPTY': ['分类里还有商品，先把商品移走', 'The category still has goods: move them first'],
  'ie.hq_item': ['这件商品来自总部，只能在总部改', 'This good comes from HQ: change it there'],
  'ie.hq_local_off': ['总部只让卖总部的商品，不能新建', 'HQ lets the store sell only its goods: nothing new'],
  // the head office's goods by Excel (§7.1)
  'ie.code_invalid': ['编号最多 12 个字，不能有空格', 'A code is at most 12 characters, no spaces'],
  'ie.scope_unknown': ['没有这个门店组或门店：{n}', 'No store group or store named {n}'],
  'ie.price_rule_invalid': ['门店改价填“不能改”“±10%”或“随便改”', 'Store price: “fixed”, “±10%” or “any”'],
  'ie.code_conflict': ['编号是另一件商品的，和商品名对不上', 'The code is another good’s than the name’s'],
  'ls.xi.btn': ['Excel', 'Excel'],
  'ls.xi.title': ['总部商品 Excel', 'HQ goods by Excel'],
  'ls.xi.hint': ['下载模板，或导出现有的总部商品改好后上传。系统先给出预览，确认后才写进总部商品库；门店要等你点“下发”才会变。门店导出的商品表也能直接导进来。',
    'Download the template, or export the HQ goods and edit them, then upload. You see a preview first; nothing changes until you confirm, and the stores only when you hand down. A store’s own export can be imported here as it is.'],
  'ls.xi.export_hint': ['导出现有的总部商品，带每家店现在卖的价（“各店价格”只看，导入时不读）', 'Export the HQ goods with each store’s price now (shown only, not read back)'],
  'ls.xi.scope': ['适用门店 · 门店改价', 'Stores · store price'],
  'ls.xi.all': ['全部门店', 'Every store'],
  'ls.xi.keep': ['不变', 'Unchanged'],
  'ls.xi.must': ['必卖', 'Must sell'],
  'ls.xi.no_plan': ['不参加价格方案', 'Not in price plans'],
  'ls.xi.done': ['新建 {c} 件、改了 {u} 件总部商品。门店要等你点“下发”才会变。', '{c} new and {u} changed HQ goods. The stores change when you hand them down.'],
})

// what a store's good keeps of the head office's (app.ItemHQ)
export interface ItemHQ {
  item_id: number; plan_price: number; local_price: number | null; price_rule: 'locked' | 'range' | 'free'; range_bp: number; must_sell: boolean
  low: number; high: number
  // the choices of the head office's priced templates on it (§7.6, LS9)
  options?: ItemHQOption[]
}
export interface ItemHQOption { template_item_id: number; template: string; name: string; hq_price: number; local_price: number | null; low: number; high: number }
// the line on top of a store's goods page (app.StoreHQMenu)
export interface StoreHQMenu { items: number; local: number; local_items: boolean; published_at: string | null; upcoming: HQUpcoming[] }
// a change a scheduled hand-down makes at the store (§7.8)
export interface HQUpcoming { publish_id: number; run_at: string; item_id: number; name: string; action: string; from: number | null; to: number }

// "12-15 00:00 起：小炒黄牛肉 ₱380 → ₱400"
export function upcomingText(u: HQUpcoming, cur: string): string {
  const what = u.action === 'off' ? t('ls.mi.up.off') : u.action === 'add' ? t('ls.mi.up.add', { p: money(u.to, cur) })
    : u.from != null && u.from !== u.to ? `${money(u.from, cur)} → ${money(u.to, cur)}` : t('ls.mi.up.other')
  return t('ls.mi.up', { at: whenText(u.run_at), name: u.name, what })
}

// "±10%" / "不能改" / "随便改"
export function ruleText(rule: string, rangeBP: number): string {
  return rule === 'range' ? t('ls.mi.rule.range', { n: rangeBP / 100 }) : t('ls.mi.rule.' + rule)
}

// the head office's error, said for people; HQ_PRICE_RANGE with its range
export function hqErr(e: unknown, cur = 'PHP'): string {
  if (e instanceof ApiError) {
    if (e.code === 'HQ_PRICE_RANGE' && e.details?.low != null)
      return t('ls.mi.lp.over', { low: money(Number(e.details.low), cur), high: money(Number(e.details.high), cur) })
    const k = 'ls.e.' + e.code
    if (has(k)) return t(k)
  }
  return (e as Error).message
}

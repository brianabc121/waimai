// 下架用到它们的商品 (docs/INVENTORY_DESIGN.md 27.21): tick stock items on
// the overview, see every good that takes any of them, untick the ones to
// keep and take the rest off sale before a count.
import { extend } from './i18n'

extend({
  'kc.n.offsale': ['下架用到的商品', 'Take items off sale'],
  'kc.gx.sub': ['盘点前先把用到这些库存品的商品下架，盘点时就不会有人下单扣库存。', 'Take the items using these stock items off sale before a count, so no order takes stock while you count.'],
  'kc.gx.pick_n': ['已选 {n} 样库存品', '{n} stock items picked'],
  'kc.gx.pick_all': ['勾选列表里的全部库存品', 'Tick every stock item listed'],
  'kc.gx.go': ['下架用到它们的商品…', 'Take items using them off sale…'],
  'kc.gx.max': ['一次最多选 {n} 样库存品', 'Pick at most {n} stock items at a time'],
  'kc.gx.for': ['用到 {names} 的商品', 'Items using {names}'],
  'kc.gx.col_good': ['商品', 'Item'],
  'kc.gx.col_cat': ['分类', 'Category'],
  'kc.gx.col_uses': ['用到哪样', 'Uses'],
  'kc.gx.col_now': ['现在', 'Now'],
  'kc.gx.how.count': ['按件扣 {name}', 'Sold by the piece out of {name}'],
  'kc.gx.how.recipe': ['配方里有 {name}', '{name} in its recipe'],
  'kc.gx.how.semi': ['配方里的 {via} 用 {name} 做', '{via} in its recipe is made with {name}'],
  'kc.gx.how.choice': ['选了“{via}”才扣 {name}', 'Takes {name} only with “{via}”'],
  'kc.gx.now.on': ['在售', 'On sale'],
  'kc.gx.now.sold': ['在售 · 售罄', 'On sale · sold out'],
  'kc.gx.now.off': ['已下架', 'Off sale'],
  'kc.gx.now.hq_off': ['总部已在本店下架', 'Taken off sale here by head office'],
  'kc.gx.must': ['总部要求各店必卖，不能下架', 'Head office has every store sell it, so it cannot be taken off sale'],
  'kc.gx.choice_h': ['只有顾客选了某个选项才用到', 'Used only when a customer picks a choice'],
  'kc.gx.choice_hint': ['不选那个选项就用不到，所以默认不勾。只想停掉那个选项，可以到“商品 → 选项模板”把它设为售罄，商品照常卖。', 'They use it only with that choice, so they are not ticked. To stop only the choice, set it sold out under Items → Option templates and keep the item on sale.'],
  'kc.gx.none': ['没有商品用到这些库存品（按件扣、配方里有、加料用到都算）。', 'No item uses these stock items (sold by the piece, in a recipe or through a choice).'],
  'kc.gx.ticked': ['已勾 {n} 件', '{n} ticked'],
  'kc.gx.all': ['全选', 'Tick all'],
  'kc.gx.clear': ['全不选', 'Untick all'],
  'kc.gx.confirm': ['确认下架 {n} 件', 'Take {n} off sale'],
  'kc.gx.back': ['返回库存总览', 'Back to the overview'],
  'kc.gx.after': ['盘点完要卖了，到“商品 → 上下架记录”勾选它们，一次上架回来。', 'When the count is done, tick them in Items → On/off sale log and put them back on sale at once.'],
  'kc.gx.log': ['去上下架记录', 'Open the on/off sale log'],
  'kc.gx.no_perm': ['你没有编辑商品的权限，只能看，不能下架。', 'You can look, but taking items off sale needs the permission to edit items.'],
})

// GET stock/goods-using: the stock items picked and the goods taking any
// of them as sold now (how: count by the piece, recipe, semi through Via a
// 现做现扣 semi-finished item, choice only when Via is picked)
export interface GoodUse { stock_item_id: number; how: 'count' | 'recipe' | 'semi' | 'choice'; via?: string }
export interface GoodUsing {
  id: number; name: string; code: string; category: string
  published: boolean; sold_out: boolean; must_sell: boolean; hq_off: boolean; choice_only: boolean
  uses: GoodUse[]
}
export interface GoodsUsing { items: { id: number; name: string; unit: string; class: string }[]; goods: GoodUsing[] }

// the most stock items one look may name (the server's goodsOffMax)
export const GOODS_OFF_MAX = 200

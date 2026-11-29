// Buy an item, get another free (商品营销 · 买赠). The gift is a line of its
// own on the order at a price of 0; every page marks it with one tag.
// Texts are [zh, en]; the other languages are in locales/*.json.
import { extend, mn, t } from './i18n'
import { giftText } from './offerText.ts'
import type { Item, ItemGift } from './types'

extend({
  'kind.dish_gift': ['买赠（买商品送商品）', 'Buy one, get another free'],
  'gf.tag': ['赠送', 'Free gift'],
  'gf.with': ['买就送 {name} ×{n}', 'Comes with free {name} ×{n}'],
  'gf.rule': ['每买 1 件送 {name} ×{n}', 'Each one bought comes with {name} ×{n}'],
  'gf.item': ['赠送的商品', 'Item given free'],
  'gf.choose': ['请选择赠品', 'Choose the gift'],
  'gf.per': ['每买 1 件送（件）', 'Free pieces per one bought'],
  'gf.buy': ['买这些商品时赠送', 'Given when these are bought'],
  'gf.hint': ['顾客每买 1 件勾选的商品，就自动送上面的赠品，买几件送几件。赠品不收钱，也不计入满减门槛；赠品卖完或下架时照常下单，只是不送。退掉买的商品时，赠品跟着退。赠品不能是必须选规格的商品。',
    'Each one bought of the ticked items comes with the gift above, as many as are bought. The gift is free and does not count toward a minimum spend; when it is sold out the order goes on without it. Taking the bought item off the order takes its gift off too. The gift cannot be an item with a required choice.'],
  'gf.has_options': ['赠品不能是必须选规格的商品，请换一个', 'The gift cannot be an item with a required choice; pick another'],
  'gf.no_refund': ['赠品没有收钱，不用退款', 'A gift was free; there is nothing to refund'],
})

// giftsOf is what buying it comes with right now, as "买就送 白米饭 ×1";
// gifts that are not on the menu (sold out, hidden) are left out, as the
// order would leave them out.
export function giftsOf(gifts: ItemGift[] | undefined, items: Map<number, Item>, itemId: number, ok: (it: Item) => boolean = () => true) {
  return (gifts ?? []).filter(g => g.item_id === itemId).flatMap(g => {
    const it = items.get(g.gift_item_id)
    return it && ok(it) ? [{ item: it, qty: g.qty, text: giftText(mn(it), g.qty, t) }] : []
  })
}

// A pre-order relay joined from a customer group (docs/CUSTOMER_GROUP_DESIGN.md
// §10.5): the goods go into the store's cart, and the checkout keeps the
// relay's time and service. The order is the customer's own scheduled order;
// the relay only says no (full, over, not its time), never changes the money.
import { replaceCart } from './cart'
import { extend } from './i18n'

export interface RelayGo { id: number; title: string; service: 'delivery' | 'pickup'; serve_at: string }

const key = (slug: string) => 'relay:' + slug

// startRelay fills the store's cart with the chosen goods and keeps the relay for the checkout
export function startRelay(slug: string, r: RelayGo, goods: { item_id: number; qty: number }[]) {
  replaceCart(slug, r.service, goods.filter(g => g.qty > 0).map(g => ({ item_id: g.item_id, qty: g.qty, option_ids: [], note: '', basket: 1, note_tags: [] })))
  try { sessionStorage.setItem(key(slug), JSON.stringify(r)) } catch { /* private window: the checkout opens without it */ }
}

// relayOf is the relay the checkout joins: only the one its link names
export function relayOf(slug: string, id: number): RelayGo | null {
  if (!id) return null
  try {
    const r = JSON.parse(sessionStorage.getItem(key(slug)) ?? 'null') as RelayGo | null
    return r && r.id === id ? r : null
  } catch { return null }
}

export function endRelay(slug: string) {
  try { sessionStorage.removeItem(key(slug)) } catch { /* nothing kept */ }
}

extend({
  'co.relay': ['接龙：{title}', 'Relay: {title}'],
  'co.relay_delivery': ['{t} 送达 · 时间和配送方式按接龙', 'Delivered {t} · the relay sets the time and the service'],
  'co.relay_pickup': ['{t} 取餐 · 时间和取餐方式按接龙', 'Pick up {t} · the relay sets the time and the service'],
  'co.relay_leave': ['不接龙，按平时下单', 'Order as usual instead'],
  'co.e.RELAY_FULL': ['接龙只剩 {n} 份了，少买一些吧', 'Only {n} left in the relay. Take fewer'],
  'co.e.RELAY_FULL_0': ['接龙已接满', 'The relay is full'],
  'co.e.RELAY_ENDED': ['接龙已截止', 'The relay has closed'],
  'co.e.RELAY_CHANGED': ['接龙的时间或配送方式变了，回群里再接一次', 'The relay changed. Join it again from the group'],
  'co.e.RELAY_EMPTY': ['购物篮里没有接龙的商品', 'Nothing in the basket is from the relay'],
  'co.e.RELAY_NOT_FOUND': ['找不到这个接龙', 'This relay cannot be found'],
  'co.e.GROUP_PERK_MEMBERS': ['在群里才能接龙', 'Only members of the group can join'],
})

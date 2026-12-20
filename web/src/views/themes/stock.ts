// What the owner may pick for a block (items, category and media settings,
// docs/STORE_THEME_API.md §6.2): the categories and goods the channel's page
// shows and the store's promotional pictures, read from the page's own data
// (GET /stores/{slug}), as the template will find them there.
import { mn } from '../../i18n'
import type { Channel, Storefront } from '../../types'

export interface StockGoods { id: number; code: string; name: string; image: string }
export interface Stock {
  categories: { id: number; name: string; items: StockGoods[] }[]
  media: { id: number; kind: string; url: string; poster: string; title: string }[]
}

// idsOf reads an items setting: the goods' numbers, in the owner's order
export const idsOf = (v: unknown): number[] => Array.isArray(v) ? v.map(Number).filter(n => Number.isInteger(n) && n > 0) : []

// stockOf is what the page of a channel sells (goods bought there, not services)
export function stockOf(sf: Storefront, channel: Channel): Stock {
  const here = (i: Storefront['categories'][number]['items'][number]) =>
    i.kind !== 'service' && (channel === 'delivery' ? i.delivery_available || i.pickup_available : !!i.dine_in_available)
  return {
    categories: sf.categories.map(c => ({ id: c.id, name: mn(c), items: c.items.filter(here).map(i => ({ id: i.id, code: i.code ?? '', name: mn(i), image: i.image_url })) }))
      .filter(c => c.items.length),
    media: (sf.media ?? []).map(m => ({ id: m.id, kind: m.kind, url: m.url, poster: m.poster_url, title: m.title_tr || m.title })),
  }
}

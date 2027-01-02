// The shapes the store page's templates get from the SDK (@hm/theme,
// docs/STORE_THEME_API.md §5). They are the contract between the platform
// and a template: within SDK 1.x fields are only added, never removed or
// changed in meaning (R10). Amounts are integers in the store's smallest unit
// (₱12.50 = 1250); texts are already in the customer's language.

export type Channel = 'delivery' | 'qr' | 'ipad'
export type Service = 'delivery' | 'pickup' | 'dine_in'

export interface StoreInfo {
  slug: string
  // the store's name (the page's one h1), or its brand's
  name: string
  logo: string
  cover: string
  notice: string
  intro: string
  address: string
  phone: string
  currency: string
  timezone: string
  // lookOnly (SDK 1.6): the store takes no orders online; the goods are to
  // look at, <HmAdd> and the cart bar show nothing, <HmStatusBar> says so
  lookOnly: boolean
  // open: takes orders now or for later (openNow tells them apart); preparing:
  // getting ready to open; paused: not taking orders for now
  status: 'open' | 'closed' | 'paused' | 'preparing'
  openNow: boolean
  // 'HH:MM' in the store's time zone; the same two for open all day; a close
  // before the open is the next day's
  hours: { open: string; close: string }
  services: { delivery: boolean; pickup: boolean; dineIn: boolean }
  // orders for a later time
  canSchedule: boolean
  // the store's minimum for delivery (an area may ask for more: the cart says)
  minOrder: number
  // the store's score under the platform's rules (a store without enough
  // recent reviews, a new one too, has the platform's default, 5.0 unless
  // changed) and how many reviews it has in all, maybe 0; null: no score
  rating: { average: number; count: number } | null
  // orders sold
  sales: number
  // quick, full, tea, bakery, mart, hair… (the platform's business types)
  businessType: string
  // what the page sells: goods in the cart, services to book (<HmBooking>),
  // parcels forwarded (the classic template only); servicesFirst: a store of
  // both opens on its services
  sells: { goods: boolean; services: boolean; parcels: boolean; parcelsOnly: boolean; servicesFirst: boolean }
  brand: { name: string; code: string; color: string } | null
  // an outlet of a chain with other outlets to switch to (pickOutlet())
  chain: { name: string; outlet: string; outlets: number } | null
  // delivery areas and their fees
  zones: { name: string; fee: number }[]
  // the store meets buyers of second-hand goods at its door
  meetSpot: boolean
  // opened with the owner's link to try ordering while getting ready
  tryMode: boolean
}

export interface ThemeItem {
  id: number
  // the store's own code (B1), maybe ""
  code: string
  name: string
  description: string
  details: string
  image: string
  photos: string[]
  // the item's own price, before any choice is added: a choice that costs
  // more adds to it in the options sheet and the cart (hasOptions says there
  // are some), so write "from" beside it when you show it (review 21f1e0c
  // F15-23: this said "the lowest price when there are choices", which a
  // group every choice of which costs more is not)
  price: number
  soldOut: boolean
  // can be ordered now with the cart's service (not sold out, sold that way)
  available: boolean
  // the store's "only n left" hint
  left: number | null
  // "+" opens the platform's choices sheet
  hasOptions: boolean
  // how many were sold
  sold: number
  kind: 'goods' | 'service'
}

export interface ThemeCategory { id: number; name: string; required: boolean; items: ThemeItem[] }

// a dish promotion on an item; price: what one costs with it, when it is a plain price
export interface ItemDeal { label: string; kind: 'percent' | 'second'; price: number | null }

// an offer of the store: on the whole order (amount_off, percent_off,
// free_delivery) or on items (onItems: dish_percent, dish_second…); label is
// its rule in words; liveNow false: not running at this hour; hours: every
// day's hours, as words ("" for all day); daily (SDK 1.1): the same hours as
// 'HH:MM' in the store's time zone, a to before the from being the next
// day's, null for all day; endsAt: ISO
export interface Deal { id: number; name: string; label: string; kind: string; onItems: boolean
  threshold: number; liveNow: boolean; hours: string; daily: { from: string; to: string } | null; endsAt: string | null }

export interface Media { id: number; kind: 'image' | 'gif' | 'video'; url: string; poster: string; title: string }

export interface ChannelInfo {
  channel: Channel
  service: Service
  // the store's own website (no marketplace around it)
  ownSite: boolean
  inMall: boolean
}

// a table (the qr and ipad channels): sent is how many items have gone to the
// kitchen this sitting; view is the goods or what was ordered; online is
// false while the page has lost touch with the store
export interface TableInfo { name: string; guests: number; sent: number; view: 'menu' | 'bill'; online: boolean }

// how the page was opened: ?tab=feed, ?side=svc|goods
export interface Entry { tab: '' | 'feed'; side: '' | 'svc' | 'goods' }

// a block of the page as the owner set it up (theme.json sections): id tells
// two of one kind apart ("hello", "hello-2"); settings are the owner's for it
// (each the template declared, the owner's words in the customer's language)
export interface PageSection { id: string; type: string; settings: Record<string, unknown> }

export interface StoreFacts { glance: string; facts: { label: string; text: string }[] }

// an error a template may show: text is in the customer's language
export class ThemeError extends Error {
  constructor(public code: string, public text: string) { super(text) }
}

// what a template's colour scheme sets (theme.json presets, §6.3)
export interface Tokens {
  bg?: string; surface?: string; ink?: string; muted?: string; line?: string
  brand?: string; on_brand?: string; accent?: string
  radius?: number; font?: string; density?: 'compact' | 'normal' | 'airy'
}

// What a card message carries (docs/CARD_MESSAGE_DESIGN.md §13.1): kinds
// and numbers only. Kept apart from the API so that it can be tested alone.
// pcoupon: a platform coupon the platform's support put into the customer's account
// loc: a customer's location sent to a store (docs/CARD_MESSAGE_DESIGN.md §9.1)
// group: an invitation to one of the store's customer groups (docs/CUSTOMER_GROUP_DESIGN.md §7.1)
// listing, job: a second-hand listing and a store's job (docs/SECONDHAND_JOBS_DESIGN.md §13)
// news: a news of 河马新闻 (docs/NEWS_DESIGN.md §5.5)
// svc: a booking card, a service with its next free times (docs/BOOKING_DESIGN.md §13)
// meetup: a meetup, n the code of its link (docs/MEETUP_DESIGN.md HZ33)
// house: a home to rent or sell, n the code of its page (docs/HOMES_DESIGN.md FY18)
// yp: an entry of the directory (docs/YELLOW_PAGES_DESIGN.md HY16)
// helper: a question of the helper taken to the platform's support (docs/HELPER_DESIGN.md ZS31)
// fx: a pair of the rates page on a post of the platform's accounts, its
// two currencies in n ("CNY-PHP"), never a price (docs/OPS_API_DESIGN.md YY35)
// payask: a request to pay an order in a group customers made; sent by its
// order's page alone, so it is no card one can pick, copy or pass on, and not
// one of cardKinds (docs/PAY_FOR_ME_DESIGN.md DF2)
export type CardKind = 'item' | 'promo' | 'coupon' | 'tier' | 'store' | 'order' | 'mycoupon' | 'pcoupon' | 'loc' | 'group' | 'listing' | 'job' | 'news' | 'svc' | 'meetup' | 'yp' | 'helper' | 'house' | 'fx' | 'payask'
export const cardKinds: CardKind[] = ['item', 'promo', 'coupon', 'tier', 'store', 'order', 'mycoupon', 'pcoupon', 'loc', 'group', 'listing', 'job', 'news', 'svc', 'meetup', 'yp', 'helper', 'house', 'fx']
// One card of a message. b is the brand a product or a store is shown as
// (0: the store's main one), or for a booking card the person (0: anyone);
// p, kept by the server, the price it was sent with; d the day a booking
// card's free times start from, with a time or not (the assistant's free times).
// An order card goes by its order number n, never by our running number: its
// id is 0 (docs/ORDER_NO_DESIGN.md §5.2). A meetup's card keeps the code of
// its link in n: a meetup for those with its link shows to whoever has it.
export interface CardRef { k: CardKind; id: number; n?: string; b?: number; p?: number; d?: string }
export const CARD_MAX = 6

export const cardKey = (r: { k: string; id: number; n?: string; b?: number; d?: string }) =>
  r.k === 'order' ? `order:${r.n ?? ''}` : `${r.k}:${r.id}:${r.b || 0}${r.d ? ':' + r.d : ''}`
// an order number: 20 digits (orderNo.ts checks the digits themselves)
const isOrderNo = (s: unknown): s is string => typeof s === 'string' && /^[0-9]{20}$/.test(s)
// a meetup's code: 8 letters and digits (internal/app meetupCodeOK)
const isMeetupCode = (s: unknown): s is string => typeof s === 'string' && /^[A-Z0-9]{8}$/.test(s)
const isDay = (s: unknown): s is string => typeof s === 'string' && /^\d{4}-\d{2}-\d{2}( \d{2}:\d{2})?$/.test(s)

// readRefs keeps what has the shape of a card: known kinds, numbers, six at
// most, each once. A price that came with it is dropped: only the server's counts.
export function readRefs(raw: unknown, max = CARD_MAX): CardRef[] {
  if (!Array.isArray(raw)) return []
  const out: CardRef[] = []
  for (const c of raw) {
    if (!c || !cardKinds.includes(c.k)) continue
    if (c.k === 'order') {
      if (!isOrderNo(c.n)) continue
      const r: CardRef = { k: 'order', id: 0, n: c.n }
      if (!out.some(x => cardKey(x) === cardKey(r))) out.push(r)
      continue
    }
    if (!(Number(c.id) > 0) || !Number.isSafeInteger(Number(c.id))) continue
    const r: CardRef = { k: c.k, id: Number(c.id) }
    if ((c.k === 'item' || c.k === 'store' || c.k === 'svc') && Number(c.b) > 0) r.b = Number(c.b)
    if (c.k === 'svc' && isDay(c.d)) r.d = c.d
    if ((c.k === 'meetup' || c.k === 'house') && isMeetupCode(c.n)) r.n = c.n
    if (!out.some(x => cardKey(x) === cardKey(r))) out.push(r)
  }
  return out.slice(0, max)
}

// clipLinkFor is the link "copy card" writes beside its line of text
// (§6.6.2), on the address the customer is at: the store's page (store),
// its offers page (offers). An order goes as its number, never as the
// order page's own address, which works like a password (H04).
export function clipLinkFor(origin: string, card: CardRef, at: { store: string; offers: string }): string {
  switch (card.k) {
    case 'item': return `${origin}${at.store}?item=${card.id}`
    case 'coupon': return `${origin}${at.offers}?coupon=${card.id}`
    case 'mycoupon': return `${origin}/me/coupons?c=${card.id}`
    case 'order': return `${origin}/orders?no=${card.n ?? ''}`
    case 'listing': return `${origin}/market/${card.id}`
    case 'job': return `${origin}/jobs/${card.id}`
    case 'news': return `${origin}/news/${card.id}`
    case 'meetup': return card.n ? `${origin}/events/${card.n}` : `${origin}/events`
    case 'yp': return `${origin}/directory`
    case 'house': return card.n ? `${origin}/homes/${card.n}` : `${origin}/homes`
    case 'fx': return `${origin}/rates`
    case 'svc': return `${origin}${at.store}?book=${card.id}${card.b ? '&staff=' + card.b : ''}`
    default: return `${origin}${at.store}`
  }
}

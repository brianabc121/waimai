// The step-by-step tips of the opening guide (docs/MERCHANT_SIGNUP_DESIGN.md
// §7.6). A page that the guide sends the owner to (?guide=<step>) lights up
// a few places on it, one after another, each with a line saying what to do
// there. The places and their lines are the steps of how-tos in the helper's
// catalog (internal/help/catalog/merchant.json, docs/HELPER_DESIGN.md §11):
// one list of where things are, for the guide and the helper's 带我去. The
// places are marked in the pages with data-help="..."; a place that is not on
// the screen (folded away on a phone) is passed over.

export interface TipSet {
  // page: what "seen" is remembered under, once per account
  page: string
  // scroll: the section of the page to bring up first
  scroll?: string
  // entry: the how-to whose steps these are; from..to-1: only those steps
  // (the others are how the owner got here, or on the next set)
  entry: string
  from?: number
  to?: number
  // say: a place's line in the guide where it says more than the how-to
  // ("…and this step is ticked")
  say?: Record<string, string>
}

// For each step, the sets of tips: the first comes up on arriving, the
// others once one of their places shows up (a form or an order opened from
// the page).
export const TIPS: Record<string, TipSet[]> = {
  profile: [{ page: 'settings', scroll: 'set-store', entry: 'm.h.store_basics', say: { 'set-save': 'gt.set.save' } }],
  payments: [{ page: 'pay', scroll: 'set-pay', entry: 'm.h.pay_methods', say: { 'pay-save': 'gt.pay.save' } }],
  place: [{ page: 'map', entry: 'm.h.zone_draw' }, { page: 'map-zone', entry: 'm.h.zone_fee', from: 1 }],
  // a store that delivers nothing (services, parcels, dine-in only) has only its pin to check
  pin: [{ page: 'map-pin', entry: 'm.h.store_pin' }],
  // the two ways to import, then adding by hand (a category first: without
  // one "new item" is greyed out); in the form, the fields in their order and
  // the on-sale switch on the form's second tab
  goods: [{ page: 'import', entry: 'm.h.goods_first' }, { page: 'item-form', entry: 'm.h.item_add', from: 1 }],
  tables: [{ page: 'tables', entry: 'm.h.table_add' }],
  images: [{ page: 'pictures', scroll: 'set-pictures', entry: 'm.h.pictures' }],
  try: [{ page: 'orders', entry: 'm.h.try_order', to: 1 }, { page: 'order-open', entry: 'm.h.try_order', from: 1 }],
}

// anchorsOf finds the marked places that are on the screen. A place may have
// more than one name: data-help="item-pub item-tab-sales".
export function anchorsOf(name: string): HTMLElement[] {
  return [...document.querySelectorAll<HTMLElement>(`[data-help~="${name}"]`)]
    .filter(e => e.offsetParent !== null || getComputedStyle(e).position === 'fixed')
}

// boxOf is the rectangle around them all.
export function boxOf(els: HTMLElement[]) {
  const rs = els.map(e => e.getBoundingClientRect()).filter(r => r.width || r.height)
  if (!rs.length) return null
  const left = Math.min(...rs.map(r => r.left)), top = Math.min(...rs.map(r => r.top))
  const right = Math.max(...rs.map(r => r.right)), bottom = Math.max(...rs.map(r => r.bottom))
  return { left, top, width: right - left, height: bottom - top }
}

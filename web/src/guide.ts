// The step-by-step tips of the opening guide (docs/MERCHANT_SIGNUP_DESIGN.md
// §7.6). A page that the guide sends the owner to (?guide=<step>) highlights
// a few places on it, one after another, each with a line saying what to do
// there. The places are marked in the pages with data-guide="..."; a place
// that is not on the screen (folded away on a phone) is passed over. Pages
// only carry the marks: the tips themselves are all here.

export interface Tip { anchor: string; text: string }
export interface TipSet {
  // page: what "seen" is remembered under, once per account
  page: string
  // scroll: the section of the page to bring up first
  scroll?: string
  tips: Tip[]
}

const tip = (anchor: string, text: string): Tip => ({ anchor, text })

// For each step, the sets of tips: the first comes up on arriving, the
// others once one of their places shows up (a form or an order opened from
// the page).
export const TIPS: Record<string, TipSet[]> = {
  profile: [{ page: 'settings', scroll: 'set-store', tips: [
    tip('set-phone', 'gt.set.phone'), tip('set-hours', 'gt.set.hours'), tip('set-modes', 'gt.set.modes'), tip('set-save', 'gt.set.save')] }],
  payments: [{ page: 'pay', scroll: 'set-pay', tips: [
    tip('pay-basic', 'gt.pay.basic'), tip('pay-online', 'gt.pay.online'), tip('pay-save', 'gt.pay.save')] }],
  place: [
    { page: 'map', tips: [tip('map-loc', 'gt.map.loc'), tip('map-draw', 'gt.map.draw'), tip('map-circle', 'gt.map.circle')] },
    { page: 'map-zone', tips: [tip('map-fee', 'gt.map.fee'), tip('map-save', 'gt.map.save')] }],
  // a store that delivers nothing (services, parcels, dine-in only) has only its pin to check
  pin: [{ page: 'map-pin', tips: [tip('map-loc', 'gt.map.loc')] }],
  // the tips follow the page: the two ways to import, then adding by hand (a
  // category first: without one "new item" is greyed out); in the form, the
  // fields in their order and the on-sale switch on the form's second tab
  goods: [
    { page: 'import', tips: [tip('imp-photo', 'gt.imp.photo'), tip('imp-excel', 'gt.imp.excel'), tip('cat-new', 'gt.imp.cat'), tip('item-new', 'gt.imp.new')] },
    { page: 'item-form', tips: [tip('item-name', 'gt.item.name'), tip('item-cat', 'gt.item.cat'), tip('item-price', 'gt.item.price'),
      tip('item-image', 'gt.item.image'), tip('item-pub', 'gt.item.pub')] }],
  tables: [{ page: 'tables', tips: [tip('tbl-new', 'gt.tbl.new')] }],
  images: [{ page: 'pictures', scroll: 'set-pictures', tips: [tip('pic-logo', 'gt.tpl.logo'), tip('pic-cover', 'gt.tpl.cover'), tip('pic-save', 'gt.pic.save')] }],
  try: [
    { page: 'orders', tips: [tip('ord-card', 'gt.ord.card')] },
    { page: 'order-open', tips: [tip('ord-accept', 'gt.ord.accept'), tip('ord-cancel', 'gt.ord.cancel')] }],
}

// anchorsOf finds the marked places that are on the screen.
export function anchorsOf(name: string): HTMLElement[] {
  return [...document.querySelectorAll<HTMLElement>(`[data-guide="${name}"]`)]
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

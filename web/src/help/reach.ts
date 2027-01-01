// Which pages of the back office a person has (docs/HELPER_DESIGN.md §9,
// 18.1): the side menu (views/StaffLayout.vue) shows a page by these rules,
// and the helper answers by the same ones, so that what it says one can
// open is what the menu shows. The head office's menu (views/hq/HqLayout.vue)
// goes by hqCan and is here too.
import { can, currentHQ, currentRole, hqCan, isOwner, sellsGoods, sellsHome, sellsParcel, sellsServices, session } from '../session'
import type { BranchRole } from '../types'
import { customer } from '../customer'
import { pagePerms } from '../perms'
import { featureShown, pageFeature, pagesNone, pagesOff } from '../features'

const under = (list: string[], path: string) => list.some(x => path === x || path.startsWith(x + '/'))

// A business that only hires (docs/OPEN_HIRING_DESIGN.md §4.3) has a slim
// back office: its guide, hiring, staff, messages, its profile and settings,
// and promoting its jobs (竞价推广, docs/LISTING_ADS_DESIGN.md §20.8).
export const hireOnly = () => !!currentRole()?.hire_only
const HIRE_ONLY_PAGES = ['/merchant/start', '/merchant/hiring', '/merchant/staff', '/merchant/messages', '/merchant/support',
  '/merchant/media', '/merchant/settings', '/merchant/delivery-map', '/merchant/membership', '/merchant/tg']
export const hireOnlyPage = (path: string) => under(HIRE_ONLY_PAGES, path)
// A real estate agent (docs/HOMES_DESIGN.md FY55) has one too: its guide,
// 房源, staff, messages, its profile and settings, and promoting its homes
// (竞价推广, docs/LISTING_ADS_DESIGN.md §9.3).
export const homesOnly = () => !!currentRole()?.homes_only
const HOMES_ONLY_PAGES = ['/merchant/start', '/merchant/homes', '/merchant/hiring', '/merchant/staff', '/merchant/messages', '/merchant/support',
  '/merchant/media', '/merchant/settings', '/merchant/delivery-map', '/merchant/membership', '/merchant/tg']
export const homesOnlyPage = (path: string) => under(HOMES_ONLY_PAGES, path)
// The pages of goods orders (docs/ORDER_KIND_DESIGN.md §8.1): ordering, the
// goods orders, the kitchen, tables, delivery. A store that only sells
// services has none of them; stored value is sold at the desk either way.
const GOODS_PAGES = ['/merchant/order/dine', '/merchant/order/delivery', '/merchant/order/platform', '/merchant/orders', '/merchant/progress',
  '/merchant/voids', '/merchant/tables', '/kitchen', '/merchant/dispatch', '/merchant/riders', '/merchant/delivery-map', '/merchant/rider-chats', '/merchant/addresses', '/merchant/bills']
// and the pages of service orders (§8.2), for a store that sells services
const SERVICE_PAGES = ['/merchant/service-orders', '/merchant/service-desk', '/merchant/venues', '/merchant/booking', '/merchant/schedule', '/merchant/packs', '/merchant/commission',
  '/merchant/home-visits', '/merchant/classes']
// a store that comes to homes (§5.9 of SERVICE_DESIGN) draws where it goes on the delivery map, and its
// customers talk to the person on the way as they would to a rider
const HOME_PAGES = ['/merchant/delivery-map', '/merchant/rider-chats', '/merchant/home-visits']
// a store that sends parcels (docs/PARCEL_DESIGN.md §5.8) has the parcel pages; one
// that brings boxes to the door keeps its riders and delivery map, and one that
// only sends parcels has no goods' pages (the goods, the queue)
const PARCEL_DELIVERY = ['/merchant/dispatch', '/merchant/riders', '/merchant/delivery-map', '/merchant/rider-chats']
export const parcelOnly = () => sellsParcel() && !sellsGoods() && !sellsServices()

// kindShown: the store's kind of business has the page (whoever looks).
export function kindShown(path: string): boolean {
  if (hireOnly() && !hireOnlyPage(path)) return false
  if (homesOnly() && !homesOnlyPage(path)) return false
  if (path.startsWith('/merchant/parcel/') && !sellsParcel()) return false
  if (parcelOnly() && under(['/merchant/menu', '/merchant/queue', '/merchant/item-promos'], path)) return false
  if (!sellsGoods() && under(GOODS_PAGES, path) && !(sellsHome() && under(HOME_PAGES, path)) && !(sellsParcel() && PARCEL_DELIVERY.includes(path))) return false
  if (path.startsWith('/merchant/home-visits') && !sellsHome()) return false
  if (!sellsServices() && under(SERVICE_PAGES, path)) return false
  return true
}

// permShown: the person's role may open the page (docs/STAFF_ACCESS_DESIGN.md §6.4).
export function permShown(path: string): boolean {
  const p = pagePerms(path)
  return !p || can(...p)
}

// storeShows is the side menu's rule for a page: and the page's 进阶功能,
// if it is one, is open (docs/MERCHANT_FEATURES_DESIGN.md GJ5)
export const storeShows = (path: string) => kindShown(path) && featureShown(path) && permShown(path)

// what a menu item needs besides the page's rule (views/StaffLayout.vue):
// the store has that (KIND), or the person's role may do that (PERM)
const KIND: Record<string, () => boolean> = {
  '/merchant/order/platform': () => !!currentRole()?.platforms,
  '/merchant/venues': () => !!currentRole()?.tables,
  '/merchant/classes': () => !!currentRole()?.classes,
}
const PERM: Record<string, string[]> = {
  '/merchant/stock/buy': ['inventory.purchase', 'inventory.return_confirm'],
  '/merchant/stock/templates': ['inventory.manage'],
  '/merchant/stock/report': ['inventory.manage'],
}

// the head office's pages and what they need (views/hq/HqLayout.vue)
const HQ: [string, string][] = [
  ['/hq/items', 'hq.items'], ['/hq/plans', 'hq.items'], ['/hq/templates', 'hq.items'], ['/hq/publishes', 'hq.items'],
  ['/hq/brands', 'hq.brands'], ['/hq/members', 'hq.brands'],
  ['/hq/promos', 'hq.promos'], ['/hq/coupons', 'hq.promos'], ['/hq/stored', 'hq.promos'],
  ['/hq/people', 'hq.staff'], ['/hq/perms', 'hq.perms'],
  ['/hq/sales', 'hq.finance'], ['/hq/interstore', 'hq.finance'], ['/hq/finance', 'hq.finance'], ['/hq/fees', 'hq.finance'], ['/hq/tg', 'hq.finance'],
  ['/hq/settings', 'hq.settings'], ['/hq/wallet', 'hq.wallet'],
]
export const hqNeeds = (path: string) => HQ.find(([p]) => path === p || path.startsWith(p + '/'))?.[1] ?? ''

// Why an entry is not open to the person (ZS19), '' when it is: perm (their
// role may not), kind (the store does not do that), login (sign in first),
// off (a 进阶功能 not turned on, named in feature: GJ13).
export type Why = '' | 'perm' | 'kind' | 'login' | 'off'
export interface Reach { why: Why; perms: string[]; feature?: string }

export interface Reachable {
  page?: string
  route?: string
  // the advanced feature it belongs to (internal/help/help.go Entry.Feature)
  feature?: string
  who?: { perm?: string[]; owner?: boolean; login?: boolean }
  for?: { kinds?: string[] }
}

// what a store is, for an entry's "for" (internal/help/help.go storeKinds)
// ("goods" and "services" as sellsGoods and sellsServices of session.ts say)
const IS: Record<string, (r: BranchRole | null) => boolean> = {
  goods: r => r?.goods ?? true, services: r => r?.services ?? r?.goods === undefined, parcel: r => !!r?.parcel, home: r => !!r?.home,
  classes: r => !!r?.classes, tables: r => !!r?.tables,
  hire: r => !!r?.hire_only, nohire: r => !r?.hire_only,
}
const isKind = (kinds: string[], r: BranchRole | null) => kinds.some(k => IS[k]?.(r))
// chainKind: at the head office, one of the chain's stores is of these kinds;
// someone who has none of the stores (its finance) is told all
// (review bea0966 F31-17)
function chainKind(kinds: string[]): boolean {
  const mid = currentHQ()?.merchant_id
  const stores = (session.user?.roles ?? []).filter(r => r.merchant_id === mid)
  return !stores.length || stores.some(r => isKind(kinds, r))
}

// The platform's back office (views/admin/AdminLayout.vue): a platform admin
// has every page; a news editor signs in there too and has the news only,
// without its editors (docs/NEWS_DESIGN.md §6.10).
export function adminShows(path: string): boolean {
  if (session.user?.is_platform_admin) return true
  return !!session.user?.news_editor && (path === '/admin/news' || path.startsWith('/admin/news/')) && path !== '/admin/news/editors'
}

export function reach(side: string, e: Reachable): Reach {
  const path = e.page || e.route || ''
  const extra = e.who?.perm ?? []
  if (side === 'customer') return e.who?.login && !customer.verified ? { why: 'login', perms: [] } : { why: '', perms: [] }
  if (side === 'admin') return path && !adminShows(path) ? { why: 'perm', perms: ['platform'] } : { why: '', perms: [] }
  const kinds = e.for?.kinds ?? []
  if (side === 'hq') {
    if (kinds.length && !chainKind(kinds)) return { why: 'kind', perms: [] }
    const need = hqNeeds(path)
    return need && !hqCan(need) ? { why: 'perm', perms: [need] } : { why: '', perms: [] }
  }
  if (side !== 'merchant') return { why: '', perms: [] }
  if (path.startsWith('/merchant') || path === '/kitchen') {
    if (!kindShown(path) || KIND[path] && !KIND[path]()) return { why: 'kind', perms: [] }
    const f = e.feature || pageFeature(path)
    if (f && pagesNone(f)) return { why: 'kind', perms: [] }
    if (f && pagesOff(f, path)) return { why: 'off', perms: [], feature: pagesOff(f, path) }
    if (!permShown(path)) return { why: 'perm', perms: pagePerms(path) ?? [] }
    const more = PERM[path]
    if (more && !can(...more)) return { why: 'perm', perms: more }
  }
  if (kinds.length && !isKind(kinds, currentRole())) return { why: 'kind', perms: [] }
  if (e.who?.owner && !isOwner()) return { why: 'perm', perms: ['owner'] }
  if (extra.length && !can(...extra)) return { why: 'perm', perms: extra }
  return { why: '', perms: [] }
}

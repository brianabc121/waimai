// The store's 进阶功能 (docs/MERCHANT_FEATURES_DESIGN.md): which are open,
// which page belongs to which, and the "新" on the pages of one just turned
// on. The server says which are off (BranchRole.features, internal/app/
// features.go); everything that hides with a feature asks here (GJ5, GJ15).
import { ref } from 'vue'
import { currentRole, session } from './session'
import type { FeatureTip } from './types'

// the features a store switches, in the order of the page (§4)
export const FEATURE_GROUPS = ['main', 'order', 'delivery', 'staff', 'members', 'plaza', 'store'] as const

// featureOff: the store has the feature and it is off
export const featureOff = (key: string) => !!currentRole()?.features?.off.includes(key)
// featureNone: this kind of store has no such feature (GJ2)
export const featureNone = (key: string) => !!currentRole()?.features?.none?.includes(key)
// featureOn: what belongs to the feature shows; a store without 进阶功能
// (one that only hires or lists homes) and the platform looking at a store
// have everything as it was
export const featureOn = (key: string) => !featureOff(key) && !featureNone(key)
// featureKept: a feature of money that is off, whose pages stay while money
// is still there, to look at and pay back (GJ7: 店铺余额, 次卡, 推广金)
export const featureKept = (key: string) => !!currentRole()?.features?.kept?.includes(key)
// the pages that only sell (会员充值): what is kept is looked at and paid
// back elsewhere, not there
const SELLS = ['/merchant/order/topup']
const sells = (path?: string) => !!path && SELLS.some(p => path === p || path.startsWith(p + '/'))
// a page two features share says both, 'stored|packs': it shows while either
// is on or kept
const anyShown = (k: string, path?: string) => k.split('|').some(x => featureOn(x) || (!sells(path) && featureKept(x)))
// pagesNone: this kind of store has none of the page's features
export const pagesNone = (k: string) => k.split('|').every(featureNone)
// pagesOff: the feature to turn on for a page of features all off (none
// on, none kept), '' when it shows
export const pagesOff = (k: string, path?: string) => anyShown(k, path) ? '' : k.split('|').find(featureOff) ?? ''

// the pages of the features (§4; the part of a page that belongs to one asks
// featureOn itself); 会员充值 sells 充值送 and 次卡, 店铺余额 keeps the
// balances of 充值送 and of refunds and change
const PAGES: [string, string][] = [
  // the tables and their desk stay while anyone orders at them: staff (堂食下单)
  // or the guests (扫码下单); the menu lists the desk with 堂食下单 only (§22.2)
  ['/merchant/order/dine', 'dine_orders|scan_orders'], ['/merchant/tables', 'dine_orders|scan_orders'],
  ['/merchant/order/delivery', 'delivery_orders'], ['/merchant/order/platform', 'platform'], ['/merchant/queue', 'queue'], ['/kitchen', 'kitchen'], ['/merchant/progress', 'kitchen_plus'],
  ['/merchant/voids', 'voids_log'], ['/merchant/stats', 'stats'],
  ['/merchant/dispatch', 'dispatch'], ['/merchant/rider-chats', 'rider_chat'], ['/merchant/addresses', 'delivery_stats'],
  ['/merchant/riders', 'riders'],
  ['/merchant/training', 'training'], ['/merchant/checklists', 'checklists'], ['/merchant/rota', 'rota'],
  ['/merchant/hiring', 'hiring'], ['/merchant/requests', 'requests'], ['/merchant/shifts', 'work_shifts'], ['/merchant/commission', 'commission'],
  ['/merchant/staff/attendance', 'attendance'], ['/merchant/staff/kitchen', 'attendance'],
  ['/merchant/staff/riders', 'attendance'], ['/merchant/staff/roles', 'roles'], ['/merchant/staff', 'staff'],
  ['/merchant/stock', 'stock'],
  ['/merchant/members', 'members'], ['/merchant/promos', 'promos'], ['/merchant/item-promos', 'item_promos'],
  ['/merchant/marketing', 'stored'], ['/merchant/order/topup', 'stored|packs'], ['/merchant/packs', 'packs'],
  ['/merchant/credit', 'stored|store_credit'], ['/merchant/tg', 'tg'],
  ['/merchant/card-sends', 'card_sends'], ['/merchant/groups', 'groups'], ['/merchant/group-runs', 'group_runs'],
  ['/merchant/posts', 'posts'], ['/merchant/meetups', 'meetups'], ['/merchant/yp', 'yp'], ['/merchant/homes', 'homes'],
  ['/merchant/media', 'decor'], ['/merchant/templates', 'decor'], ['/merchant/brands', 'brands'],
  ['/merchant/assistant', 'assistant'], ['/merchant/open-api', 'open_api'],
]
export function pageFeature(path: string): string {
  return PAGES.find(([p]) => path === p || path.startsWith(p + '/'))?.[1] ?? ''
}
// featureShown: the page's feature, if it has one, is open
export function featureShown(path: string): boolean {
  const k = pageFeature(path)
  return !k || anyShown(k, path)
}

// where a feature's switch is: the page, at that line
export const featureLink = (key: string) => ({ path: '/merchant/features', query: { f: key } })

// 系统建议 (§8.1, GJ9): today's one for the owner, told once on its page
// besides 进阶功能 (图 05). The sign-in says it, or that none is worked out
// today (tip_due: the back office asks, StaffLayout)
const TIP_PAGES: Record<string, string> = { orders: '/merchant/orders', menu: '/merchant/menu', staff: '/merchant/staff' }
export function featureTipHere(path: string): FeatureTip | null {
  const tip = currentRole()?.features?.tip
  return tip && TIP_PAGES[tip.page] === path && featureOff(tip.feature) ? tip : null
}
// told, looked at or said no to: not on its page again
export function dropFeatureTip() {
  const f = currentRole()?.features
  if (f) f.tip = null
}

// "新" on the menu for 7 days after a feature is turned on, or till its page
// is opened once (§6): the server says which were turned on lately, this
// browser keeps which it has seen
const SEEN = 'feat-seen'
function seen(): Record<string, number> {
  try { return JSON.parse(localStorage.getItem(SEEN) || '{}') as Record<string, number> } catch { return {} }
}
const seenKey = (key: string) => `${session.branchId ?? 0}:${key}`
// the menu reads this again when a page is seen
const seenTick = ref(0)
export function featureFresh(path: string): boolean {
  void seenTick.value
  const fresh = currentRole()?.features?.fresh ?? []
  return pageFeature(path).split('|').some(k => !!k && fresh.includes(k) && !seen()[seenKey(k)])
}
export function featureSeen(path: string) {
  const fresh = currentRole()?.features?.fresh ?? []
  const ks = pageFeature(path).split('|').filter(k => k && fresh.includes(k))
  const all = seen()
  if (!ks.some(k => !all[seenKey(k)])) return
  // forget what was seen more than a week ago: it is not fresh any more
  const week = Date.now() - 8 * 86400_000
  for (const [x, at] of Object.entries(all)) if (at < week) delete all[x]
  for (const k of ks) all[seenKey(k)] = Date.now()
  try { localStorage.setItem(SEEN, JSON.stringify(all)) } catch { /* private mode: it shows again */ }
  seenTick.value++
}
// the feature turned on here again later is fresh again
export function featureUnseen(key: string) {
  const all = seen()
  if (!all[seenKey(key)]) return
  delete all[seenKey(key)]
  try { localStorage.setItem(SEEN, JSON.stringify(all)) } catch { /* nothing kept */ }
  seenTick.value++
}

// the permissions that belong to a feature: the role permissions page lists
// only those of the features on, the rest keep their ticks (GJ11)
const PERMS: [string, string][] = [
  ['order.progress', 'kitchen_plus'], ['order.platform', 'platform'], ['queue.', 'queue'], ['chat.assistant', 'assistant'],
  ['card.send', 'card_sends'], ['group.manage', 'groups|group_runs'], ['chat.rider_view', 'rider_chat'], ['store.design', 'decor'],
  ['post.write', 'posts'], ['house.write', 'homes'], ['staff.attendance', 'attendance'], ['staff.reports', 'attendance'],
  ['hire.manage', 'hiring'], ['training.', 'training'], ['checklist.', 'checklists'], ['rota.', 'rota'], ['inventory.', 'stock'],
  ['brand.manage', 'brands'], ['promo', 'promos|item_promos'], ['request.', 'requests'], ['staff.money', 'requests'],
  ['discipline.manage', 'requests'], ['cash.count', 'work_shifts'],
]
// a permission two features share (粉丝群 and 拼单 are group.manage's) is
// listed while either is on
export function permFeatureOn(code: string): boolean {
  const k = PERMS.find(([p]) => p.endsWith('.') ? code.startsWith(p) : code === p)?.[1]
  return !k || k.split('|').some(featureOn)
}

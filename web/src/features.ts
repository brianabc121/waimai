// The store's 进阶功能 (docs/MERCHANT_FEATURES_DESIGN.md): which are open,
// which page belongs to which, and the "新" on the pages of one just turned
// on. The server says which are off (BranchRole.features, internal/app/
// features.go); everything that hides with a feature asks here (GJ5, GJ15).
import { ref } from 'vue'
import { currentRole, session } from './session'

// the features a store switches, in the order of the page (§4)
export const FEATURE_GROUPS = ['order', 'delivery', 'staff', 'stock', 'members', 'plaza', 'store'] as const

// featureOff: the store has the feature and it is off
export const featureOff = (key: string) => !!currentRole()?.features?.off.includes(key)
// featureNone: this kind of store has no such feature (GJ2)
export const featureNone = (key: string) => !!currentRole()?.features?.none?.includes(key)
// featureOn: what belongs to the feature shows; a store without 进阶功能
// (one that only hires or lists homes) and the platform looking at a store
// have everything as it was
export const featureOn = (key: string) => !featureOff(key) && !featureNone(key)

// the pages of the features (§4; the part of a page that belongs to one asks
// featureOn itself)
const PAGES: [string, string][] = [
  ['/merchant/order/platform', 'platform'], ['/merchant/queue', 'queue'], ['/merchant/progress', 'kitchen_plus'],
  ['/merchant/voids', 'voids_log'], ['/merchant/stats', 'stats'],
  ['/merchant/dispatch', 'dispatch'], ['/merchant/rider-chats', 'rider_chat'], ['/merchant/addresses', 'delivery_stats'],
  ['/merchant/riders', 'riders'],
  ['/merchant/training', 'training'], ['/merchant/checklists', 'checklists'], ['/merchant/rota', 'rota'],
  ['/merchant/hiring', 'hiring'], ['/merchant/staff/attendance', 'attendance'], ['/merchant/staff/kitchen', 'attendance'],
  ['/merchant/staff/riders', 'attendance'], ['/merchant/staff/roles', 'roles'],
  ['/merchant/stock', 'stock'],
  ['/merchant/members', 'members'], ['/merchant/promos', 'promos'], ['/merchant/item-promos', 'item_promos'],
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
  return !k || featureOn(k)
}

// where a feature's switch is: the page, at that line
export const featureLink = (key: string) => ({ path: '/merchant/features', query: { f: key } })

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
  const k = pageFeature(path)
  return !!k && !!currentRole()?.features?.fresh?.includes(k) && !seen()[seenKey(k)]
}
export function featureSeen(path: string) {
  const k = pageFeature(path)
  if (!k || !currentRole()?.features?.fresh?.includes(k)) return
  const all = seen()
  if (all[seenKey(k)]) return
  // forget what was seen more than a week ago: it is not fresh any more
  const week = Date.now() - 8 * 86400_000
  for (const [x, at] of Object.entries(all)) if (at < week) delete all[x]
  all[seenKey(k)] = Date.now()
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
  ['brand.manage', 'brands'], ['promo', 'promos|item_promos'],
]
// a permission two features share (粉丝群 and 拼单 are group.manage's) is
// listed while either is on
export function permFeatureOn(code: string): boolean {
  const k = PERMS.find(([p]) => p.endsWith('.') ? code.startsWith(p) : code === p)?.[1]
  return !k || k.split('|').some(featureOn)
}

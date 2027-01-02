import { reactive } from 'vue'
import { ApiError, apiScope, get, post } from './api'
import type { BranchRole, Entry, HQRole, User } from './types'
import { signOut } from './retry'
import { t } from './i18n'
import { signedOut } from './signedOut'
import { lazy } from './lazy'
import { photoKeysToDrop, photoTasks } from './views/work/photoKeys'
import { opsKey } from './views/work/opqueue'

// A platform administrator can open one store's back office read-only. The
// store is remembered here and shown to the staff screens as if it were a role.
const VIEW_KEY = 'admin_view'

export function adminView(): BranchRole | null {
  try { return JSON.parse(localStorage.getItem(VIEW_KEY) || 'null') } catch { return null }
}

// features: the store's 进阶功能, so that its menu is its owner's (docs/MERCHANT_FEATURES_DESIGN.md §11)
export function setAdminView(b: { id: number; name: string; slug: string; currency: string; country_code?: string; features?: BranchRole['features'] } | null) {
  if (!b) { localStorage.removeItem(VIEW_KEY); return }
  const role: BranchRole = { branch_id: b.id, branch_name: b.name, slug: b.slug, currency: b.currency, country: b.country_code?.toUpperCase() || undefined, role: 'owner', posts: [],
    features: b.features }
  localStorage.setItem(VIEW_KEY, JSON.stringify(role))
  localStorage.setItem('branch_id', String(b.id))
  session.loaded = false
}

// The platform's read-only look at a merchant's head office (docs/CHAIN_DESIGN.md
// §15): its pages as the boss sees them, nothing to change (no permission
// ticked; the server refuses changes anyway) and no store to go into.
export function setAdminHQView(m: { id: number; name: string; stores: number; branches: number[] }) {
  const hq: HQRole = { merchant_id: m.id, merchant_name: m.name, role: 'boss', perms: [], group_ids: [], branches: m.branches, stores: m.stores, groups: [] }
  localStorage.setItem(VIEW_KEY, JSON.stringify({ hq }))
  localStorage.setItem(HQ_KEY, String(m.id))
  session.loaded = false
}
export const adminHQView = (): HQRole | null => (adminView() as { hq?: HQRole } | null)?.hq ?? null

function applyAdminView() {
  const v = session.user?.entry === 'admin' ? adminView() : null
  const hq = adminHQView()
  if (v && hq && session.user) { session.user.roles = []; session.user.hq = [hq]; return }
  if (v && session.user) { session.user.roles = [v]; session.branchId = v.branch_id }
}

export const session = reactive<{ user: User | null; loaded: boolean; branchId: number | null }>({
  user: null, loaded: false, branchId: Number(localStorage.getItem('branch_id')) || null,
})

const USER_KEY = 'session_user'
// Only staff are remembered for opening without signal: a platform
// administrator on a shared device is never brought back from storage, so
// the store's pages cannot open as them offline (review 58fcf7d L7).
function remember() {
  if (session.user && session.user.entry !== 'admin') localStorage.setItem(USER_KEY, JSON.stringify(session.user))
  else localStorage.removeItem(USER_KEY)
}
function remembered(): User | null {
  try {
    const u = JSON.parse(localStorage.getItem(USER_KEY) || 'null') as User | null
    return u && u.entry !== 'admin' ? u : null
  } catch { return null }
}

export async function loadSession(): Promise<User | null> {
  if (!session.loaded) {
    try { session.user = await get<User>('/auth/me'); remember() } catch (e) {
      // Without signal the workbench still opens as the person who last used
      // this phone; the server checks who they are on every request anyway.
      session.user = e instanceof ApiError && e.code === 'NETWORK' ? remembered() : null
      if (!session.user) localStorage.removeItem(USER_KEY)
    }
    session.loaded = true
    applyAdminView()
    pickBranch()
  }
  return session.user
}

// The stores where this person has a back-office role.
export const officeRoles = (u: User | null = session.user) => (u?.roles ?? []).filter(r => r.role !== 'staff')

// The head offices of chains the person works at (docs/CHAIN_DESIGN.md §5):
// a merchant with two or more stores. The one opened last is remembered.
export const HQ_KEY = 'hq_id'
export const hqRoles = (u: User | null = session.user): HQRole[] => u?.hq ?? []
export function currentHQ(): HQRole | null {
  const all = hqRoles()
  const id = Number(localStorage.getItem(HQ_KEY)) || 0
  return all.find(h => h.merchant_id === id) ?? all[0] ?? null
}
export const hqCan = (perm: string) => !!currentHQ()?.perms.includes(perm)
// the head office of the store the person is in, for "返回总部" (§5.2)
export function hqOfStore(): HQRole | null {
  const mid = currentRole()?.merchant_id
  return mid ? hqRoles().find(h => h.merchant_id === mid) ?? null : null
}
// Opening the head office, or one of its stores from there: a full load, so
// every page starts on it (as choosing a store does).
export function openHQ(mid: number, path = '/hq') {
  localStorage.setItem(HQ_KEY, String(mid))
  localStorage.setItem('pick_last', 'hq:' + mid)
  location.href = path
}
export function enterStore(r: BranchRole, path?: string) {
  setBranch(r.branch_id)
  localStorage.setItem('pick_last', 'store:' + r.branch_id)
  location.href = path ?? landing(r)
}

// In the back office the current store is one where the person has a role there.
function pickBranch() {
  const all = session.user?.roles ?? []
  const roles = session.user?.entry === 'office' && officeRoles().length ? officeRoles() : all
  if (!roles.some(r => r.branch_id === session.branchId)) session.branchId = roles[0]?.branch_id ?? null
}

// Which sign-in a page is under: the platform's pages and its read-only view
// of a store use the platform's own (docs/STAFF_ACCESS_DESIGN.md §5.5).
export function scopeFor(path: string): 'admin' | 'staff' {
  if (path === '/admin' || path.startsWith('/admin/')) return 'admin'
  if (path.startsWith('/login')) return 'staff'
  return adminView() ? 'admin' : 'staff'
}
export function useScope(scope: 'admin' | 'staff') {
  if (apiScope.admin === (scope === 'admin')) return
  apiScope.admin = scope === 'admin'
  session.user = null
  session.loaded = false
}

export function setBranch(id: number) {
  session.branchId = id
  localStorage.setItem('branch_id', String(id))
}

export function currentRole() {
  return session.user?.roles.find(r => r.branch_id === session.branchId) ?? null
}

// can tells whether the signed-in person may do something in the current
// store (docs/STAFF_ACCESS_DESIGN.md §6). The platform's read-only view of a
// store sees every page; the server still refuses its changes.
export function can(...perms: string[]): boolean {
  const r = currentRole()
  if (!r) return false
  if (session.user?.is_platform_admin && adminView()) return true
  if (r.role === 'owner') return true
  // "kitchen" is anyone at a station or the packing counter; "warehouse" and
  // "pickup_point" whoever holds that post (docs/PARCEL_DESIGN.md §5.9)
  return perms.some(p => p === 'kitchen' ? r.posts.some(x => x.kind === 'station' || x.kind === 'packing')
    : p === 'warehouse' || p === 'pickup_point' ? r.posts.some(x => x.kind === p) : (r.perms ?? []).includes(p))
}
export const isOwner = () => currentRole()?.role === 'owner' || (!!session.user?.is_platform_admin && !!adminView())

// What the store sells (docs/ORDER_KIND_DESIGN.md §8.1): goods, services or
// both; the back office shows the pages of what it sells. The platform's view
// of a store, which does not know, shows both.
// the country of the store being worked on, for the numbers its staff type (docs/PHONE_CHECK_DESIGN.md §8);
// at the head office, of one of the person's stores
export const storeCountry = () => currentRole()?.country || session.user?.roles?.find(r => r.country)?.country || 'PH'
export const sellsGoods = () => currentRole()?.goods ?? true
export const sellsServices = () => { const r = currentRole(); return r?.services ?? r?.goods === undefined }
// the store comes to homes (§5.9 of SERVICE_DESIGN)
export const sellsHome = () => !!currentRole()?.home
// the store sends parcels (docs/PARCEL_DESIGN.md §5.8)
export const sellsParcel = () => !!currentRole()?.parcel

// The tab last used on the sign-in page of this device.
export const ENTRY_KEY = 'login_entry'

// A sign-in that asks for the second step (docs/SECURITY_DESIGN.md SEC-6):
// "code" from the authenticator app, or "setup" to turn two steps on first.
export interface SignInStep {
  step: 'code' | 'setup'
  ticket: string
  setup?: { secret: string; uri: string }
  dev_code?: string
}

// login signs in to the store's back office or the staff workbench. Someone
// without a back-office role who asks for the back office gets the workbench.
// An account with two steps answers the step to take instead.
export async function login(username: string, password: string, entry: 'office' | 'work' = 'office'): Promise<SignInStep | null> {
  localStorage.removeItem(VIEW_KEY)
  useScope('staff')
  const r = await post<User | SignInStep>('/auth/login', { username, password, entry })
  localStorage.setItem(ENTRY_KEY, entry)
  if ('step' in r) return r
  signedIn(r)
  return null
}

function signedIn(u: User) {
  session.user = u
  remember()
  session.loaded = true
  pickBranch()
}

// loginCode takes the second step; after a setup the backup codes come back
// to be shown once.
export async function loginCode(ticket: string, code: string): Promise<string[] | null> {
  const r = await post<User | { user: User; backup_codes: string[] }>('/auth/login/code', { ticket, code })
  if ('backup_codes' in r && 'user' in r) { signedIn(r.user); return r.backup_codes }
  signedIn(r as User)
  return null
}

// After opening a store (docs/MERCHANT_SIGNUP_DESIGN.md §5.5) its new owner
// is signed in to the back office of that store.
export async function signedUp(branchId: number) {
  localStorage.removeItem(VIEW_KEY)
  useScope('staff')
  session.user = await get<User>('/auth/me')
  localStorage.setItem(ENTRY_KEY, 'office')
  remember()
  session.loaded = true
  setBranch(branchId)
}

// The platform's own sign-in: always a second step.
export async function adminLogin(username: string, password: string): Promise<SignInStep | null> {
  localStorage.removeItem(VIEW_KEY)
  useScope('admin')
  const r = await post<User | SignInStep>('/admin/auth/login', { username, password })
  if ('step' in r) return r
  signedIn(r)
  return null
}

// switchEntry moves between the back office (asks for the password again
// when coming from the workbench) and the workbench.
export async function switchEntry(entry: 'office' | 'work', password = '') {
  session.user = await post<User>('/auth/entry', { entry, password })
  remember()
  pickBranch()
}

// logout answers whether the person is signed out. When the request was
// lost or the server failed, the session still works: nothing is forgotten
// here, the person is told, and can try again (CODE_REVIEW_FIX_PLAN M15).
let leaving: Promise<boolean> | null = null
export function logout(): Promise<boolean> {
  leaving ??= leave().finally(() => { leaving = null })
  return leaving
}
async function leave(): Promise<boolean> {
  // steps and door photos this rider's phone kept for when there is signal
  // (work/leave.ts): signing out needs the server too, so they are sent
  // first, as the rider still signed in; photos that are left are deleted
  // below, once the rider said so
  const uid = session.user?.id ?? 0
  let photos = 0, steps = false
  try {
    if (!apiScope.admin && uid > 0) { photos = photoTasks(Object.keys(localStorage), uid).length; steps = !!localStorage.getItem(opsKey(uid)) }
  } catch { /* private mode */ }
  let work: typeof import('./views/work/leave') | null = null
  if (photos || steps) {
    work = await lazy.leave().catch(() => null) ?? null
    // the page part did not load: no signal, or a newer version is out and
    // its file is gone (stale.ts). Photos of theirs would be deleted without
    // a word, so they stay signed in and try again (review bea0966
    // F02+F03+F04-1); steps stay on the phone under their name either way.
    if (!work && photos) { window.alert(t('logout_failed')); return false }
    if (work && !(await work.beforeSignOut(uid))) return false
  }
  if (!(await signOut(() => post(apiScope.admin ? '/admin/auth/logout' : '/auth/logout')))) {
    window.alert(t('logout_failed'))
    return false
  }
  // the steps still being sent stop here, from whichever page they signed
  // out: they went on in the next person's name (review bea0966 F02+F03+F04-11)
  work?.dropQueue()
  localStorage.removeItem(VIEW_KEY)
  localStorage.removeItem(USER_KEY)
  // the workbench's lists of tasks and points name customers, its kept
  // photos show their doors: gone on every sign-out, not only the
  // workbench's own (review 5b80f72 F03-35, review 21f1e0c F03-3)
  try {
    const keys = Object.keys(localStorage)
    for (const k of keys) if (/^work-(points|tasks)|^post-draft:/.test(k)) localStorage.removeItem(k)
    for (const k of photoKeysToDrop(keys, uid)) localStorage.removeItem(k)
  } catch { /* private mode */ }
  session.user = null
  signedOut('staff')
  return true
}

// Where a sign-in lands: the workbench, the one store's back office, or the
// page that asks which store and role when there are several.
export function homeFor(u: User): string {
  const entry: Entry = u.entry ?? (u.is_platform_admin ? 'admin' : 'office')
  if (entry === 'admin') return '/admin'
  const hq = hqRoles(u).length
  if (entry === 'work' || !officeRoles(u).length && !hq) return '/work'
  if (!officeRoles(u).length && hq === 1) return '/hq'
  return officeRoles(u).length + hq > 1 ? '/login/pick' : landing(officeRoles(u)[0])
}

// landing is the first page of a store's back office: the opening guide for
// the owner of a store still getting ready (docs/MERCHANT_SIGNUP_DESIGN.md §7.1).
export const landing = (r?: BranchRole) => r?.preparing && r.role === 'owner' ? '/merchant/start' : '/merchant/orders'

// The identities a person can work under in the current branch, from their posts:
// "store" for a station or the packing counter, "rider" for deliveries.
export type Identity = 'store' | 'rider'
export function identities(): Identity[] {
  const posts = currentRole()?.posts ?? []
  const out: Identity[] = []
  // the kitchen and the packing counter are 厨房's (docs/MERCHANT_FEATURES_DESIGN.md §22)
  if (!currentRole()?.features?.off.includes('kitchen') && posts.some(p => p.kind === 'station' || p.kind === 'packing')) out.push('store')
  // the store's own riders are 配送's (§22.3)
  if (!currentRole()?.features?.off.includes('own_riders') && posts.some(p => p.kind === 'rider')) out.push('rider')
  return out
}

// Re-read the signed-in user, e.g. after a manager changed their posts.
export async function reloadUser() {
  if (session.user?.is_platform_admin) return
  try { session.user = await get<User>('/auth/me'); pickBranch(); remember() } catch { /* keep what we have */ }
}

// The opening guide (docs/MERCHANT_SIGNUP_DESIGN.md §7): the owner's
// checklist before opening a new store. The server works out which steps are
// done from the store's own data; this keeps what it last said, for the
// guide page, the side menu and the order desk's card.
import { reactive } from 'vue'
import { get, post } from './api'
import type { StorePrep } from './prep'

export interface GuideStep {
  key: string; done: boolean; skipped: boolean; required: boolean; confirm: boolean
  count?: number; need?: number; waiting?: boolean
}
export interface Onboarding {
  steps: GuideStep[]; more: GuideStep[]; done: number; total: number; next: string; missing: string[]
  preparing: boolean; opened_at: string | null; pinned: boolean; listed: boolean; dismissed: boolean
  // the hiring guide of a merchant who only hires (docs/OPEN_HIRING_DESIGN.md §4.3)
  hire_only?: boolean
  modes: { delivery: boolean; pickup: boolean; dine_in: boolean; visit?: boolean; goods?: boolean; parcel?: boolean }
  prep: StorePrep; seen: string[]
}

export const guide = reactive<{ branch: number; info: Onboarding | null }>({ branch: 0, info: null })

export async function loadGuide(branch: number): Promise<Onboarding | null> {
  const info = await get<Onboarding>(`/merchant/branches/${branch}/onboarding`).catch(() => null)
  guide.branch = branch; guide.info = info
  return info
}

async function change(branch: number, what: string, body: unknown) {
  guide.info = await post<Onboarding>(`/merchant/branches/${branch}/onboarding/${what}`, body)
  guide.branch = branch
}
export const ackStep = (branch: number, step: string) => change(branch, 'ack', { step })
export const skipStep = (branch: number, step: string, skip: boolean) => change(branch, 'skip', { step, skip })
export const dismissGuide = (branch: number, dismiss: boolean) => change(branch, 'dismiss', { dismiss })

// Where each step is done: the page, with ?guide= so that the page shows its
// step-by-step tips (web/src/guide.ts).
const PLACES: Record<string, { path: string; query?: Record<string, string> }> = {
  profile: { path: '/merchant/settings' },
  place: { path: '/merchant/delivery-map' },
  goods: { path: '/merchant/menu', query: { tab: 'import' } },
  tables: { path: '/merchant/tables' },
  images: { path: '/merchant/templates' },
  payments: { path: '/merchant/settings' },
  try: { path: '/merchant/orders' },
  staff: { path: '/merchant/staff' },
  rider: { path: '/merchant/staff' },
  app: { path: '/merchant/staff' },
  platforms: { path: '/merchant/settings' },
  promo: { path: '/merchant/promos' },
  post: { path: '/merchant/posts' },
  group: { path: '/merchant/groups' },
  translate: { path: '/merchant/settings' },
  kitchen: { path: '/merchant/settings' },
  job: { path: '/merchant/hiring' },
  // the opening and closing checklists, from a template (docs/CHECKLIST_DESIGN.md §5.5)
  checklist: { path: '/merchant/checklists', query: { tab: 'templates' } },
  // a store that sells services (docs/BOOKING_DESIGN.md §4.1)
  rooms: { path: '/merchant/schedule', query: { tab: 'rooms' } },
  services: { path: '/merchant/menu', query: { kind: 'service' } },
  people: { path: '/merchant/schedule', query: { tab: 'people' } },
  rules: { path: '/merchant/schedule', query: { tab: 'rules' } },
  // a parcel forwarder (docs/PARCEL_DESIGN.md §5.1)
  warehouse: { path: '/merchant/parcel/setup', query: { tab: 'places' } },
  lines: { path: '/merchant/parcel/setup', query: { tab: 'lines' } },
  handover: { path: '/merchant/parcel/setup', query: { tab: 'places' } },
  check: { path: '/merchant/parcel/setup', query: { tab: 'check' } },
}
// steps whose page has tips of its own
const TIPPED = ['profile', 'place', 'goods', 'tables', 'images', 'payments', 'try']

export function stepLink(key: string, again = false, hireOnly = false, services = false, parcels = false) {
  // a store that only sells services tries a booking: it shows on the service orders
  if (services && key === 'try') return { path: '/merchant/service-orders', query: {} }
  // a parcel forwarder tries asking to pack: it shows on the shipments
  if (parcels && key === 'try') return { path: '/merchant/parcel/orders', query: {} }
  const p = PLACES[key]
  if (!p) return null
  const query: Record<string, string> = { ...p.query }
  // a merchant who only hires has no delivery area: the map's tips are about one
  if (hireOnly && key === 'place') return { path: p.path, query }
  if (TIPPED.includes(key)) { query.guide = key; if (again) query.again = '1' }
  else if (p.path === '/merchant/settings') query.at = { platforms: 'set-platforms', translate: 'set-texts', kitchen: 'set-stations' }[key] ?? ''
  return { path: p.path, query }
}
export const hasTips = (key: string, hireOnly = false, services = false, parcels = false) => TIPPED.includes(key) && !(hireOnly && key === 'place') && !((services || parcels) && key === 'try')

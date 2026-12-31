// The opening guide (docs/MERCHANT_SIGNUP_DESIGN.md §7): the owner's
// checklist before opening a new store. The server works out which steps are
// done from the store's own data; this keeps what it last said, for the
// guide page, the side menu and the order desk's card.
import { reactive } from 'vue'
import { once, post } from './api'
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
  // a real estate agent's: the numbers, the first home (docs/HOMES_DESIGN.md FY55)
  homes_only?: boolean
  modes: { delivery: boolean; pickup: boolean; dine_in: boolean; visit?: boolean; goods?: boolean; parcel?: boolean }
  prep: StorePrep; seen: string[]
}

export const guide = reactive<{ branch: number; info: Onboarding | null }>({ branch: 0, info: null })

export async function loadGuide(branch: number): Promise<Onboarding | null> {
  const info = await once<Onboarding>(`/merchant/branches/${branch}/onboarding`).catch(() => null)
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
// A step done in one part of the settings page leads to that part (hash: the
// page scrolls to it once it is drawn).
const PLACES: Record<string, { path: string; query?: Record<string, string>; hash?: string }> = {
  profile: { path: '/merchant/settings' },
  place: { path: '/merchant/delivery-map' },
  goods: { path: '/merchant/menu', query: { tab: 'import' } },
  tables: { path: '/merchant/tables' },
  images: { path: '/merchant/settings' },
  payments: { path: '/merchant/settings' },
  try: { path: '/merchant/orders' },
  // the look of the store's page (docs/STORE_THEME_DESIGN.md)
  theme: { path: '/merchant/templates' },
  staff: { path: '/merchant/staff' },
  rider: { path: '/merchant/staff' },
  app: { path: '/merchant/staff' },
  platforms: { path: '/merchant/settings', hash: '#set-platforms' },
  promo: { path: '/merchant/promos' },
  post: { path: '/merchant/posts' },
  group: { path: '/merchant/groups' },
  translate: { path: '/merchant/settings', hash: '#set-texts' },
  kitchen: { path: '/merchant/settings', hash: '#set-stations' },
  job: { path: '/merchant/hiring' },
  // a real estate agent (docs/HOMES_DESIGN.md FY55): the numbers beside the list, the first home
  house_no: { path: '/merchant/homes', query: { lic: '1' } },
  house: { path: '/merchant/homes/new' },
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

// StepKind is what the store is, as far as the links go: a merchant who only
// hires (or only lists homes: homesOnly, with hireOnly), a store that only
// sells services or only forwards parcels, and
// pinOnly: on the map there is only the pin to place (a store that delivers
// nothing, or a phone, where the map draws no areas).
export interface StepKind { hireOnly?: boolean; homesOnly?: boolean; services?: boolean; parcels?: boolean; pinOnly?: boolean }

export function stepLink(key: string, again = false, kind: StepKind = {}) {
  // a store that only sells services tries a booking: it shows on the service orders
  if (kind.services && key === 'try') return { path: '/merchant/service-orders', query: {} }
  // a parcel forwarder tries asking to pack: it shows on the shipments
  if (kind.parcels && key === 'try') return { path: '/merchant/parcel/orders', query: {} }
  const p = PLACES[key]
  if (!p) return null
  const query: Record<string, string> = { ...p.query }
  // a merchant who only hires has no delivery area: the map's tips are about one
  if (kind.hireOnly && key === 'place') return { path: p.path, query }
  if (TIPPED.includes(key)) {
    // pinOnly: the pin's tip, not how to draw an area
    query.guide = key === 'place' && kind.pinOnly ? 'pin' : key
    if (again) query.again = '1'
  }
  return p.hash ? { path: p.path, query, hash: p.hash } : { path: p.path, query }
}
export const hasTips = (key: string, kind: StepKind = {}) => TIPPED.includes(key) && !(kind.hireOnly && key === 'place') && !((kind.services || kind.parcels) && key === 'try')

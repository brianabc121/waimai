// What the platform's shell (views/StoreShell.vue) gives the SDK. Templates
// never see this: they use the composables and components of index.ts, which
// read it. Everything that takes money, needs a login or knows who the
// customer is stays here (docs/STORE_THEME_DESIGN.md §4.2).
import { inject, shallowRef, type ComputedRef, type InjectionKey, type Ref } from 'vue'
import type { Sums } from '../../cartSums'
import type { cart as cartState } from '../../cart'
import type { ParcelStoreInfo } from '../../parcel'
import type { StoredOffers } from '../../stored'
import type { Category, Item, Order, Promotion, Storefront } from '../../types'
import type { Channel, Entry, StoreFacts } from './types'

export interface ShellUi {
  // the cart sheet, the offers sheet, the outlets, the address book, the account menu
  cart: boolean; deals: boolean; outlets: boolean; addresses: boolean; account: boolean
  report: boolean
  // a short message at the foot of the screen
  toast: string
  // the item page and the choices sheet
  dish: Item | null; choose: Item | null
}

export interface ShellParcel {
  // a store that only forwards parcels (its page is the parcels'), one that forwards them too
  only: boolean; on: boolean
  info: ParcelStoreInfo | null; failed: boolean
  warehouses: string[]
  kpis: { v: string; k: string }[]
  // its people are resting: joining and forecasting go on
  restOff: boolean
}

export interface ShellApi {
  slug: string
  channel: Channel
  store: Ref<Storefront>
  // adding to an order (?append=): its link and the order
  append: { tok: string; order: Ref<Order | null> }
  cart: typeof cartState
  items: ComputedRef<Map<number, Item>>
  currency: ComputedRef<string>
  orderable: (it: Item) => boolean
  qtyOf: (id: number) => number
  add: (id: number) => void
  dec: (id: number) => void
  show: (id: number) => void
  // the promotions for the cart's service, and those running now
  promos: ComputedRef<Promotion[]>
  livePromos: ComputedRef<Promotion[]>
  sums: ComputedRef<Sums>
  minimum: ComputedRef<number>
  hasUnavailable: ComputedRef<boolean>
  // required categories with nothing in the cart yet
  missing: ComputedRef<Category[]>
  blocked: ComputedRef<boolean>
  canOrder: ComputedRef<boolean>
  soon: ComputedRef<boolean>
  ahead: ComputedRef<boolean>
  ui: ShellUi
  checkout: () => void
  toRequired: () => void
  // the template shows a category the shell asks for (a required one)
  onCategory: (fn: (id: number) => void) => void
  favorite: Ref<boolean>
  toggleFavorite: () => void
  share: () => void
  account: () => void
  logout: () => void
  report: () => void
  parcel: ShellParcel
  stored: Ref<StoredOffers | null>
  feedUnseen: Ref<boolean>
  facts: Ref<StoreFacts | null>
  loadFacts: () => void
  entry: Entry
  // the template on screen (classic after a fall back) and its own words (strings.json)
  theme: Ref<string>
  strings: ComputedRef<ThemeStrings>
}

// key -> language -> text
export type ThemeStrings = Record<string, Record<string, string>>

export const SHELL: InjectionKey<ShellApi> = Symbol('hm-shell')

// the shell of the page now on screen, for the tools a template calls while
// drawing (money, t), where there is no setup to inject in
export const active = shallowRef<ShellApi | null>(null)

export function useShell(): ShellApi {
  const s = inject(SHELL, null) ?? active.value
  if (!s) throw new Error('@hm/theme: used outside the store page')
  return s
}

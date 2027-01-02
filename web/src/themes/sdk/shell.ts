// What the platform's shells (views/StoreShell.vue, views/TableShell.vue) give
// the SDK. Templates never see this: they use the composables and components
// of index.ts, which read it. Everything that takes money, needs a login or
// knows who the customer is stays here (docs/STORE_THEME_DESIGN.md §4.2).
import { inject, shallowRef, type ComputedRef, type InjectionKey, type Ref } from 'vue'
import type { Sums } from '../../cartSums'
import type { CartLine, cart as cartState } from '../../cart'
import type { ParcelStoreInfo } from '../../parcel'
import type { BookingSoon, StoreBooking } from '../../service'
import type { BookPick } from '../../views/service/svcLook'
import type { StoredOffers } from '../../stored'
import type { Bill, Category, Item, NoteGroup, Order, Promotion, Storefront, TableCredit } from '../../types'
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

// A store that takes bookings (docs/SERVICE_STORE_STYLE_DESIGN.md): its people
// and rules, the first free times, and what the customer has picked, which
// <HmBooking>, <HmBookingSoon> and <HmBookingBar> share
export interface ShellBooking {
  on: boolean
  info: StoreBooking | null; failed: boolean
  soon: BookingSoon | null
  pick: BookPick
  // it takes bookings now (not getting ready to open, not paused)
  can: boolean
  // to the booking page with what was picked; more: one more guest joins
  go: (more?: boolean) => void
}

// A table's page (the qr and ipad channels, views/TableShell.vue): the round
// being put together goes to the kitchen, the bill is the sitting's.
export interface ShellTable {
  ipad: boolean
  name: string
  bill: Ref<Bill | null>
  // what the table has had sent (not cancelled), and which of the two views is on
  sent: ComputedRef<number>
  view: Ref<'menu' | 'bill'>
  online: Ref<boolean>
  busy: Ref<boolean>
  // the last send's error and the "sent" note
  error: Ref<string>
  notice: Ref<string>
  // this round: its lines, its notes for the whole round, and what can be done with them
  lines: CartLine[]
  orderNotes: ComputedRef<NoteGroup[]>
  tagIds: ComputedRef<number[]>
  setTags: (ids: number[]) => void
  // an item with its choices from the choices sheet
  addChosen: (it: Item, optionIds: number[], qty: number, note: string, tags: number[]) => void
  changeQty: (i: number, d: number) => void
  clear: () => void
  // an item offered at the table (undefined when it is no longer)
  item: (id: number) => Item | undefined
  // a line whose item or option is gone, or sold out
  bad: (l: CartLine) => boolean
  unit: (l: CartLine) => number | null
  send: () => void
  // the store balance of the guest signed in on the phone, and paying the
  // bill from it (docs/BALANCE_FIRST_DESIGN.md §4.4; null on a tablet);
  // reading the table again
  credit: Ref<TableCredit | null>
  payCredit: (expected: number, key: string) => Promise<void>
  reload: () => Promise<void>
}

// A store's 拼单 on its page, as the shell words it (the words come with the
// run, so a template has nothing of it to fetch or work out)
export interface ShellRun {
  // ordering in one (?run=<code>); '' not
  code: string
  // the bar on top while ordering in one: where, when, the deadline and the
  // way back to its page (null until it is read)
  banner: Ref<{ text: string; back: string; to: string } | null>
  // the runs the page shows when ordering in none (SJ17): their lines and links
  strips: Ref<{ text: string; to: string }[]>
  // what the cart bar says with nothing in it ("每人配送费 ₱10 · 起送 ₱0";
  // that the run could not be read, while it is asked for again), and what
  // its button says once the run was read and takes no more orders (''
  // while it does, and until it is read)
  hint: Ref<string>
  closed: Ref<string>
}

export interface ShellApi {
  slug: string
  channel: Channel
  store: Ref<Storefront>
  // adding to an order (?append=): its link and the order
  append: { tok: string; order: Ref<Order | null> }
  // adding to a group order of a group customers made (?gorder=, docs/USER_GROUP_DESIGN.md §11.2):
  // its number (0: not adding to one), the group's name, whether it still
  // takes goods, whether the customer has goods in it already, and whether
  // it has been read (until then nothing is known of it)
  gorder: { id: number; group: Ref<string>; open: Ref<boolean>; mine: Ref<boolean>; read: Ref<boolean> }
  // a store's 拼单 (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ17, SJ18): ordering
  // in one (?run=<code>; '' not), the run as read (null until it is), and
  // the runs the store's page shows; absent on a table's page
  run?: ShellRun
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
  // the store takes no orders online at all (客户端下单 off); never at a table
  lookOnly: ComputedRef<boolean>
  soon: ComputedRef<boolean>
  ahead: ComputedRef<boolean>
  ui: ShellUi
  checkout: () => void
  toRequired: () => void
  // the template shows a category the shell asks for (a required one)
  onCategory: (fn: (id: number) => void) => void
  // the customer follows the store ("收藏" before docs/FOLLOW_DESIGN.md GS3;
  // the names stay), and how many do
  favorite: Ref<boolean>
  followers: Ref<number>
  toggleFavorite: () => void
  share: () => void
  account: () => void
  logout: () => void
  report: () => void
  parcel: ShellParcel
  // absent on a table's page
  booking?: ShellBooking
  stored: Ref<StoredOffers | null>
  feedUnseen: Ref<boolean>
  facts: Ref<StoreFacts | null>
  loadFacts: () => void
  entry: Entry
  // a table's page; undefined on delivery
  table?: ShellTable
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

// how much of the page's top the platform's own bar takes, in pixels (0
// without one): <HmPage> measures it (--hm-top), useTopBar() gives it out
export const topBar = shallowRef(0)

export function useShell(): ShellApi {
  const s = inject(SHELL, null) ?? active.value
  if (!s) throw new Error('@hm/theme: used outside the store page')
  return s
}

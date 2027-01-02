// @hm/theme: the store page's template SDK, v1 (docs/STORE_THEME_API.md).
// A template imports this and the files of its own folder, nothing else
// (MB2). The data are the store's as the customer sees it; money, choices,
// checkout, logging in and everything about the customer stay with the
// platform, which a template only opens (§4.3).
import { agoParts } from './ago'
import { computed, onScopeDispose, reactive, ref, type ComputedRef } from 'vue'
import { customer } from '../../customer'
import { hasChoices } from '../../notes'
import { dishPromoOf, isDishPromo } from '../../dishPromo'
import { giftsOf } from '../../gifts'
import { has, locale, menuOriginal, mn, mt, pick, promoLabel, setLocale, sn, t as platformT } from '../../i18n'
import type { Locale } from '../../i18n'
import { money as fmtMoney } from '../../moneyFmt'
import { dishTag, limitTexts, promoHours } from '../../offerText'
import { mallSpot } from '../../mall'
import { mapLink } from '../../service'
import { ownSite } from '../../site'
import type { Item, Promotion, Storefront } from '../../types'
import { metres } from '../../views/service/svcLook'
import '../../views/service/lookStrings'
import { bestTier, idList, sectionsOf, withWords } from './blocks'
import { active, topBar, useShell, type ShellApi } from './shell'
import { sightMargin } from './sight'
import { notTaking } from './taking'
import './strings'
import { ThemeError, type ChannelInfo, type Deal, type Entry, type ItemDeal, type Media, type PageSection, type StoreFacts, type StoreInfo, type TableInfo, type ThemeCategory, type ThemeItem, type Tokens } from './types'

export * from './types'
export const SDK_VERSION = '1.10.0'

// ---- reading the store ----

// the business types whose stores open on their services (docs/ORDER_KIND_DESIGN.md §7.1)
const SERVICE_TYPES = ['hair', 'nails', 'skin', 'massage', 'pet', 'photo', 'car', 'venue', 'domestic', 'repair', 'fitness', 'tutor', 'service']

export function storeInfo(sh: ShellApi): StoreInfo {
  const s = sh.store.value, b = s.branch
  const modes = b.service_modes ?? []
  const services = modes.includes('visit') || modes.includes('home')
  const parcels = modes.includes('parcel')
  const goods = !modes.length || modes.some(x => x === 'delivery' || x === 'pickup' || x === 'dine_in')
  const c = s.chain
  return {
    slug: sh.slug, name: sn(b), logo: s.logo ?? '', cover: s.cover ?? '',
    notice: b.notice_tr || b.notice, intro: b.intro_tr || b.intro, address: b.address, phone: b.phone,
    currency: b.currency, timezone: b.timezone,
    status: sh.canOrder.value ? 'open' : sh.soon.value ? 'preparing' : b.paused ? 'paused' : sh.lookOnly.value && b.open_now ? 'open' : 'closed',
    lookOnly: sh.lookOnly.value,
    openNow: b.open_now,
    hours: { open: b.open_time, close: b.close_time },
    services: { delivery: b.delivery_enabled, pickup: b.pickup_enabled, dineIn: modes.includes('dine_in') },
    canSchedule: s.slots.length > 0,
    minOrder: b.min_order_amount,
    // the score under the platform's rules, a new store's default too (docs/RATING_DESIGN.md)
    rating: s.rating.average ? { average: s.rating.average, count: s.rating.count } : null,
    sales: s.sales,
    businessType: b.business_type ?? '',
    sells: { goods, services, parcels, parcelsOnly: parcels && !goods && !services, servicesFirst: SERVICE_TYPES.includes(b.business_type ?? '') },
    brand: s.brand && !s.brand.is_main ? { name: s.brand.name, code: s.brand.code, color: s.brand.color } : null,
    chain: !ownSite() && c && (c.outlets ?? 0) > 1 ? { name: pick(c.name, c.name_en), outlet: c.store ?? '', outlets: c.outlets ?? 0 } : null,
    zones: s.zones.map(z => ({ name: pick(z.name, z.name_en), fee: z.fee })),
    meetSpot: !!b.meet_spot,
    tryMode: !!s.try_mode,
  }
}

export function themeItem(sh: ShellApi, it: Item): ThemeItem {
  return {
    id: it.id, code: it.code ?? '', name: mn(it),
    description: mt(it.description, it.description_tr), details: mt(it.details, it.details_tr),
    image: it.image_url, photos: it.photos ?? [], price: it.price,
    soldOut: it.sold_out, available: sh.orderable(it), left: it.left ?? null,
    hasOptions: hasChoices(it), sold: it.sold ?? 0, kind: it.kind ?? 'goods',
  }
}

// the goods sold online: an item offered only at the table is not here, nor a service (<HmBooking> lists those)
function onlineCategories(s: Storefront) {
  return s.categories.map(c => ({ ...c, items: c.items.filter(i => i.kind !== 'service' && (i.delivery_available || i.pickup_available)) }))
}

// useStore is the store (必用); a ref: store.name in a template, store.value.name in a script.
export function useStore(): ComputedRef<StoreInfo> {
  const sh = useShell()
  return computed(() => storeInfo(sh))
}

// the goods offered at the table (the qr and ipad channels)
function tableCategories(s: Storefront) {
  return s.categories.map(c => ({ ...c, items: c.items.filter(i => i.dine_in_available !== false) }))
}

// useCatalog is the goods by category (必用): those of the page's channel; search(q) finds them by name in any of the store's languages.
export function useCatalog() {
  const sh = useShell()
  // a category with nothing for this page's channel is not on it (a tab
  // and a heading with no goods under them; review 21f1e0c F15-4)
  const raw = computed(() => (sh.table ? tableCategories(sh.store.value) : onlineCategories(sh.store.value)).filter(c => c.items.length))
  const categories = computed<ThemeCategory[]>(() => raw.value.map(c => ({ id: c.id, name: mn(c), required: !!c.required, items: c.items.map(i => themeItem(sh, i)) })))
  function search(q: string): ThemeCategory[] {
    const s = q.trim().toLowerCase()
    if (!s) return categories.value
    return raw.value.map(c => ({ id: c.id, name: mn(c), required: !!c.required,
      items: c.items.filter(i => (i.name + ' ' + i.name_en + ' ' + (i.name_tr ?? '')).toLowerCase().includes(s)).map(i => themeItem(sh, i)) })).filter(c => c.items.length)
  }
  // the goods on this page, by id
  const here = computed(() => new Map(categories.value.flatMap(c => c.items).map(i => [i.id, i])))
  // byId is one of them (null for one not on this page: a service, a good of
  // another channel; at a table those came back as to be bought, with a "+"
  // that did nothing; review 21f1e0c F15-26)
  const byId = (id: number): ThemeItem | null => here.value.get(id) ?? null
  // pick is the goods an items setting holds, in its order: those on this page
  const pick = (ids: unknown): ThemeItem[] => idList(ids).map(id => here.value.get(id)).filter((i): i is ThemeItem => !!i)
  // category is the one a category setting names (0 or one gone: null)
  const category = (id: unknown): ThemeCategory | null => categories.value.find(c => c.id === Number(id)) ?? null
  return reactive({ categories, search, byId, pick, category })
}

// useChannel is where the page is shown (必用).
export function useChannel(): ComputedRef<ChannelInfo> {
  const sh = useShell()
  return computed(() => ({ channel: sh.channel, service: sh.channel === 'delivery' ? sh.cart.service : 'dine_in', ownSite: ownSite(), inMall: !ownSite() }))
}

// useTable is the table a guest orders at (必用 on the qr and ipad channels):
// its name, how many sit at it, how many items it has had sent, which view is
// on (the goods or what was ordered, <HmBill>) and whether the page is still
// in touch with the store; null on delivery.
export function useTable(): ComputedRef<TableInfo | null> {
  const sh = useShell()
  return computed(() => {
    const tb = sh.table
    if (!tb) return null
    return { name: tb.name, guests: tb.bill.value?.guests ?? 0, sent: tb.sent.value, view: tb.view.value, online: tb.online.value }
  })
}

// useEntry is how the page was opened (a link to its posts, to its services).
export const useEntry = (): Entry => useShell().entry

// useSettings is the owner's settings of the template's page (words in the
// customer's language); useTokens its colour scheme.
export function useSettings(): ComputedRef<Record<string, unknown>> {
  const sh = useShell()
  return computed(() => withWords(sh.store.value.theme?.settings, sh.store.value.theme?.texts_tr, '', menuOriginal.value))
}

// useSections is the owner's blocks of the page (theme.json sections) that
// are on, in the owner's order, each with its settings; <HmSections> draws them.
export function useSections(): ComputedRef<PageSection[]> {
  const sh = useShell()
  return computed(() => sectionsOf(sh.store.value.theme, menuOriginal.value))
}
export function useTokens(): ComputedRef<Tokens> {
  const sh = useShell()
  return computed(() => (sh.store.value.theme?.tokens ?? {}) as Tokens)
}

function dealOf(p: Promotion, cur: string): ItemDeal {
  return { label: dishTag(p, cur, platformT), kind: p.kind === 'dish_second' ? 'second' : 'percent', price: null }
}

// a promotion's hours each day, when it is not all day
function dailyOf(p: Promotion): Deal['daily'] {
  const from = (p.daily_start ?? '').slice(0, 5), to = (p.daily_end ?? '').slice(0, 5)
  return from && to && from !== to ? { from, to } : null
}

// useDeals is the store's offers (推荐): all of them for the cart's service
// (the store card's chips), those on the whole order, and an item's.
export function useDeals() {
  const sh = useShell()
  const all = computed<Deal[]>(() => sh.promos.value.map(p => ({
    id: p.id, name: mn(p), label: promoLabel(p, sh.currency.value), kind: p.kind, onItems: isDishPromo(p),
    threshold: p.threshold, liveNow: p.live_now !== false, hours: promoHours(p, platformT), daily: dailyOf(p), endsAt: p.ends_at })))
  const orderDeals = computed(() => all.value.filter(d => d.kind === 'amount_off' || d.kind === 'percent_off' || d.kind === 'free_delivery'))
  const itemDeal = (id: number) => { const p = dishPromoOf(sh.livePromos.value, id); return p ? dealOf(p, sh.currency.value) : null }
  const ok = (it: Item) => sh.orderable(it)
  // at a table, what an item comes with there
  const gift = (id: number) => giftsOf(sh.table ? sh.store.value.dine_item_gifts : sh.store.value.item_gifts, sh.items.value, id, ok).map(g => g.text)
  // at a table the limits are the table's too: the ones of delivery and pickup say nothing of what a bill may
  // hold (review 21f1e0c F15-3: the card said "2 an order" and the round of 3 was refused by a limit never shown)
  const limit = (id: number) => limitTexts(((sh.table ? sh.store.value.dine_item_limits : sh.store.value.item_limits) ?? []).find(x => x.item_id === id), platformT)
  // every tag of an item: its dish promotion, what comes with it, its limits
  const tags = (id: number) => [itemDeal(id)?.label ?? '', ...gift(id), ...limit(id)].filter(Boolean)
  return reactive({ all, orderDeals, itemDeal, gift, limit, tags })
}

// useMedia is the store's promotional pictures and videos (推荐), as <HmMedia> plays them.
export function useMedia(): ComputedRef<Media[]> {
  const sh = useShell()
  return computed(() => (sh.store.value.media ?? []).map(m => ({ id: m.id, kind: m.kind, url: m.url, poster: m.poster_url, title: m.title_tr || m.title })))
}

// useCustomer is the customer (推荐): logged in or not, whether they follow the store
// (favorite: what "收藏" is called since docs/FOLLOW_DESIGN.md GS3) and how many do (followers).
// Nothing more: their phone, addresses, orders and balances stay with the platform (R9).
export function useCustomer() {
  const sh = useShell()
  return reactive({
    loggedIn: computed(() => customer.verified),
    // the account menu (<HmAccountMenu>) is open
    menuOpen: computed(() => sh.ui.account),
    favorite: computed(() => sh.favorite.value),
    followers: computed(() => sh.followers.value),
    toggleFavorite: () => sh.toggleFavorite(),
  })
}

// useFeed is the store's posts (推荐): how many, the latest, and whether there is one this customer has not seen.
export function useFeed() {
  const sh = useShell()
  return reactive({
    count: computed(() => sh.store.value.feed?.count ?? 0),
    latest: computed(() => sh.store.value.feed?.latest ?? null),
    unseen: computed(() => sh.feedUnseen.value),
  })
}

// useStoredOffer is the store's top-up offer (可选): what paying in gives, never the customer's balance.
export function useStoredOffer() {
  const sh = useShell()
  const campaign = computed(() => sh.stored.value?.campaign ?? null)
  // the tier that gives the most money for what is paid, null when none gives any
  const best = computed(() => bestTier(campaign.value?.tiers))
  return reactive({
    on: computed(() => !!campaign.value),
    name: computed(() => campaign.value ? campaign.value.name_tr || campaign.value.name : ''),
    best: computed(() => best.value ? { pay: best.value.pay, bonus: best.value.bonus } : null),
  })
}

// useFacts is what the page says about the store first, the words search
// engines and AI read (可选); read it with load() when it is to be shown.
export function useFacts() {
  const sh = useShell()
  return reactive({ facts: computed<StoreFacts | null>(() => sh.facts.value), load: () => sh.loadFacts() })
}

// useParcel is a parcel forwarder's page (可选; the classic template only: forwarders keep it, docs/STORE_THEME_DESIGN.md Q9).
export function useParcel() {
  const sh = useShell()
  return sh.parcel
}

// useBooking is what the page says of a store that takes bookings (服务店推荐,
// SDK 1.7): what <HmBooking> lists and books is the platform's.
export function useBooking() {
  const sh = useShell(), b = sh.booking
  const info = computed(() => b?.info ?? null)
  const br = computed(() => sh.store.value.branch)
  const atStore = computed(() => info.value?.settings.visit ?? (br.value.service_modes ?? []).includes('visit'))
  return reactive({
    on: computed(() => !!b?.on),
    // how many services are booked by the time (not the seats of classes): with none <HmBookingBar> has nothing to show
    services: computed(() => sh.store.value.categories.flatMap(c => c.items)
      .filter(i => i.kind === 'service' && i.service?.online_bookable && !i.sold_out && i.service.book_shape !== 'class').length),
    // what the store calls its people: 技师, 发型师, 教练
    word: computed(() => info.value?.staff_word || platformT('bk.staff_word')),
    // what its services' tab is called: 项目, 课表 for one with classes, 场地 for one that charges by the time (SDK 1.9)
    tab: computed(() => {
      const l = sh.store.value.categories.flatMap(c => c.items).filter(i => i.kind === 'service'), any = (k: string) => l.some(i => i.service?.book_shape === k)
      return platformT(any('class') ? 'bk.s.tab_classes' : any('timed') && !l.some(i => i.service?.book_shape !== 'timed' && i.service?.online_bookable) ? 'bk.s.tab_tables' : 'bk.s.tab')
    }),
    // it has tables, rooms or courts charged by the time used (SDK 1.9)
    timed: computed(() => !!info.value?.venues.length),
    // its trade: 按摩足疗; '' for one that says nothing
    trade: computed(() => { const k = br.value.business_type ?? ''; return k && k !== 'service' && k !== 'other' && has('su.t.' + k) ? platformT('su.t.' + k) : '' }),
    // the platform checked its licence; guests may ask for a man or a woman
    licensed: computed(() => !!info.value?.licensed.length),
    genderPick: computed(() => !!info.value?.settings.gender_pick),
    // what asking for someone adds, as money; '' for nothing (SDK 1.9)
    chosenFee: computed(() => { const f = info.value?.settings.chosen_fee; return f && info.value!.staff.length ? fmtMoney(f, sh.currency.value) : '' }),
    atStore, atHome: computed(() => info.value?.settings.home ?? (br.value.service_modes ?? []).includes('home')),
    // for one that only comes to homes: where it goes ("服务 Makati 一带"), and the fee for coming ("上门费 ₱100 起"; '' not known) (SDK 1.9)
    area: computed(() => !atStore.value && br.value.city ? platformT('bk.h.area', { city: br.value.city }) : ''),
    homeFee: computed(() => {
      const f = info.value?.settings.home_fee
      if (atStore.value || !f || !info.value!.settings.home) return ''
      return !f[1] ? platformT('bk.h.no_fee') : platformT(f[0] === f[1] ? 'bk.h.fee' : 'bk.h.fee_from', { amt: fmtMoney(f[0], sh.currency.value) })
    }),
    // its offers on bookings, in short: 满 ₱500 减 ₱50
    deals: computed(() => (info.value?.promotions ?? []).map(p => promoLabel(p, sh.currency.value))),
    // how far it is from the place the customer chose in the marketplace ("1.2 公里"; '' not known), and the way there
    distance: computed(() => {
      const at = mallSpot(), x = br.value
      if (!atStore.value || !at || x.lat == null || x.lng == null) return ''
      const m = metres(at, { lat: x.lat, lng: x.lng })
      return m > 100_000 ? '' : m < 1000 ? platformT('bk.s.m', { n: Math.max(50, Math.round(m / 50) * 50) }) : platformT('bk.s.km', { n: m < 10_000 ? (m / 1000).toFixed(1) : Math.round(m / 1000) })
    }),
    directions: computed(() => atStore.value ? mapLink(br.value.lat, br.value.lng, br.value.address) : ''),
  })
}

// ---- the cart (必用) ----

// useCart is the cart as the platform works it out (the same code as the
// checkout's quote): show its numbers, never work out your own (R3, MB4).
export function useCart() {
  const sh = useShell()
  const s = sh.sums
  const next = computed(() => s.value.next ? { label: promoLabel(s.value.next, sh.currency.value), gap: s.value.next.threshold - s.value.goods } : null)
  const blockReason = computed(() => {
    // adding to a group order: only whether it still takes goods counts, and
    // nothing chosen takes the customer's own out again
    if (sh.gorder.id) {
      if (!sh.gorder.open.value) return platformT(sh.gorder.read.value ? 'ug.go.banner_closed' : 'loading')
      if (sh.hasUnavailable.value) return platformT('sf.has_unavailable')
      return s.value.count || sh.gorder.mine.value ? '' : platformT('cart_empty')
    }
    if (sh.table) return !s.value.count ? platformT('cart_empty') : sh.hasUnavailable.value ? platformT('sf.has_unavailable') : ''
    if (!sh.canOrder.value) return notTaking(sh)
    if (!s.value.count) return platformT('cart_empty')
    if (sh.hasUnavailable.value) return platformT('sf.has_unavailable')
    if (sh.minimum.value > s.value.subtotal) return platformT('below_min', { amt: fmtMoney(sh.minimum.value - s.value.subtotal, sh.currency.value) })
    if (sh.missing.value.length) return `${platformT('sf.required_pick')} · ${mn(sh.missing.value[0])}`
    return ''
  })
  return reactive({
    count: computed(() => s.value.count),
    total: computed(() => s.value.now),
    original: computed(() => s.value.subtotal),
    saved: computed(() => s.value.off),
    nextDeal: next,
    belowMin: computed(() => Math.max(0, sh.minimum.value - s.value.subtotal)),
    // (a round with nothing in it cannot be sent either: at a table blocked
    // does not look at the count; review 21f1e0c F15-12)
    // adding to a group order with nothing chosen takes the customer's own
    // out of it: that can be sent (blocked says so; review d70f746 F15+F16-12)
    canCheckout: computed(() => !sh.blocked.value && !sh.missing.value.length && (s.value.count > 0 || !!sh.gorder.id)),
    blockReason,
    // the cart sheet (at a table: this round, to be sent to the kitchen) is open
    open: computed(() => sh.ui.cart),
    qtyOf: (id: number) => sh.qtyOf(id),
    // add one: an item with choices opens the platform's choices sheet; one that cannot be ordered does nothing
    add: (id: number) => sh.add(id),
    dec: (id: number) => sh.dec(id),
    show: () => { if (s.value.count) sh.ui.cart = true },
    // to the checkout; at a table, this round to look over and send to the kitchen
    checkout: () => sh.checkout(),
  })
}

// ---- the page ----

// useTopBar is how much of the page's top the platform's own bar takes, in
// pixels (可选, SDK 1.3): --hm-top as a number, for what is worked out in code
// (which category is in sight). It is 0 until the bar is drawn, and changes.
export function useTopBar(): ComputedRef<number> { return computed(() => topBar.value) }

// useSight is the rootMargin of an IntersectionObserver that tells which
// category is in sight (可选, SDK 1.5): `top` pixels of the template's own
// under the platform's bar, down to where the last `share` percent of the
// window begins, and never too thin to have anything in it (a phone held
// sideways). It changes with the bar and the window; make the observer anew.
export function useSight(top: number, share: number): ComputedRef<string> {
  const height = ref(window.innerHeight)
  const sized = () => { height.value = window.innerHeight }
  window.addEventListener('resize', sized)
  onScopeDispose(() => window.removeEventListener('resize', sized))
  return computed(() => sightMargin(top + topBar.value, share, height.value))
}

// ---- what the platform does; a template only opens it ----

export function openItem(id: number) { useShellNow().show(id) }
export function login() { useShellNow().account() }
export function report() { useShellNow().report() }
export function share() { useShellNow().share() }
export function pickOutlet() { useShellNow().ui.outlets = true }
export function showDeals() { useShellNow().ui.deals = true }
export function setLang(l: Locale) { setLocale(l) }
// at a table: the goods, or what the table has ordered (<HmBill>)
export function setTableView(view: 'menu' | 'bill') { const tb = useShellNow().table; if (tb) tb.view.value = view }
// the template shows a category when the platform asks (the cart's "pick a required one")
export function onShowCategory(fn: (id: number) => void) { useShell().onCategory(fn) }

function useShellNow(): ShellApi {
  const s = active.value
  if (!s) throw new ThemeError('NO_STORE', '')
  return s
}

// ---- tools ----

// money shows an amount in the store's currency.
export function money(v: number): string {
  return fmtMoney(v, active.value?.currency.value ?? 'PHP')
}

// text picks a raw object's text in the customer's language: o.name_tr, else
// o.name or o.name_en as the language reads.
export function text(o: Record<string, unknown>, field: string): string {
  const s = (k: string) => typeof o[k] === 'string' ? o[k] as string : ''
  if (field === 'name') return mn({ name: s('name'), name_en: s('name_en'), name_tr: s('name_tr') })
  if (menuOriginal.value) return s(field)
  return s(field + '_tr') || pick(s(field), s(field + '_en'))
}

// when shows a time in the store's time zone: time 14:30, day 12月20日, ago 3 天前.
export function when(iso: string, style: 'time' | 'day' | 'ago' = 'time'): string {
  const d = new Date(iso)
  if (isNaN(+d)) return ''
  const tz = active.value?.store.value.branch.timezone
  if (style === 'ago') {
    const [v, u] = agoParts((d.getTime() - Date.now()) / 1000)
    return new Intl.RelativeTimeFormat(locale.value, { numeric: 'auto' }).format(v, u)
  }
  return new Intl.DateTimeFormat(locale.value, style === 'day' ? { month: 'short', day: 'numeric', timeZone: tz } : { hour: '2-digit', minute: '2-digit', hour12: false, timeZone: tz }).format(d)
}

// t is the template's own words (strings.json), else the platform's.
export function t(key: string, vars: Record<string, string | number> = {}): string {
  const own = active.value?.strings.value[key]
  if (own) {
    const s = own[locale.value] || own.en || own.zh || key
    return s.replace(/\{(\w+)\}/g, (m, k) => (k in vars ? String(vars[k]) : m))
  }
  return platformT(key, vars)
}

// remember keeps a little on this device for the template at this store (up
// to 2 KB a key). Each store has its own: kept by the template alone, what
// one store's customer picked filled another store's shelf, and ids of one
// store were read at another (review 21f1e0c F15-9).
export function remember(key: string, value?: string): string {
  const k = `hm-theme:${active.value?.theme.value ?? ''}:${active.value?.slug ?? ''}:${key}`
  try {
    if (value === undefined) return localStorage.getItem(k) ?? ''
    if (value.length > 2048) throw new ThemeError('TOO_BIG', '')
    localStorage.setItem(k, value)
  } catch (e) { if (e instanceof ThemeError) throw e }
  return value ?? ''
}

export { oftenBump, oftenOrder, oftenRead, oftenText } from './often'

// ---- the platform's components ----
export { default as HmPage } from './components/HmPage.vue'
export { default as HmStatusBar } from './components/HmStatusBar.vue'
export { default as HmCartBar } from './components/HmCartBar.vue'
export { default as HmLangButton } from './components/HmLangButton.vue'
export { default as HmMoney } from './components/HmMoney.vue'
export { default as HmImg } from './components/HmImg.vue'
export { default as HmAdd } from './components/HmAdd.vue'
export { default as HmDealTag } from './components/HmDealTag.vue'
export { default as HmReportLink } from './components/HmReportLink.vue'
export { default as HmSkipLink } from './components/HmSkipLink.vue'
export { default as HmLink } from './components/HmLink.vue'
export { default as HmAccountMenu } from './components/HmAccountMenu.vue'
export { default as HmSections } from './components/HmSections.vue'
// ready-made blocks: a template may use them or draw its own from the data above
export { default as HmMedia } from './components/HmMedia.vue'
export { default as HmCoupons } from './components/HmCoupons.vue'
export { default as HmGroupEntry } from './components/HmGroupEntry.vue'
export { default as HmReviews } from './components/HmReviews.vue'
export { default as HmFeed } from './components/HmFeed.vue'
export { default as HmJobs } from './components/HmJobs.vue'
export { default as HmBooking } from './components/HmBooking.vue'
export { default as HmBookingBar } from './components/HmBookingBar.vue'
export { default as HmBookingSoon } from './components/HmBookingSoon.vue'
export { default as HmPhotos } from './components/HmPhotos.vue'
export { default as HmParcelHome } from './components/HmParcelHome.vue'
export { default as HmBill } from './components/HmBill.vue'

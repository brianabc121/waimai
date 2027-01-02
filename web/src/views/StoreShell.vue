<script setup lang="ts">
// The store page's shell (docs/STORE_THEME_DESIGN.md §4): it reads the store,
// keeps the cart and works out what the cart bar shows, takes the customer
// to log in and to checkout, and draws the page with the store's template
// through the SDK (themes/sdk). The template decides only how the page looks.
// A template that does not come within 3 seconds, or breaks while drawing,
// gives way to the classic one, with the same data and the same cart (§9).
import { bookPath, ownSite, checkoutPath, storePath } from '../site'
import { canonical, pageTitle } from '../seo'
import { computed, defineAsyncComponent, onMounted, onUnmounted, provide, reactive, ref, shallowRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, get, post } from '../api'
import { latest, refused } from '../retry'
import { serverNow } from '../serverClock'
import { addLine, lineKey, linePrice, pruneNoteTags, useCart } from '../cart'
import { cartSums } from '../cartSums'
import { hasChoices } from '../notes'
import { locale, menuOriginal, money, pick, t, sn } from '../i18n'
import { mallSpot } from '../mall'
import { customer, customerLogout, loadCustomer, loginRoute } from '../customer'
import { termsAt, type DeliveryTerms } from '../addresses'
import type { Item, Order, Storefront, StoreTheme } from '../types'
import '../addon'
import '../groupOrderStrings'
import '../mallBrand'
import './service/svcStrings'
import { feedIsNew } from '../posts'
import { storeStored, type StoredOffers } from '../stored'
import './storeStrings'
import './signup/signupStrings'
import { withTry } from '../tryMode'
import { loadProfile, rememberStore } from './me/me'
import { followStore, openedByLink, shareLink, storeFollow } from '../followStore'
import '../orders'
import '../media'
import { shareUrl } from '../share'
import './parcel/parcelBrief'
import type { ParcelStoreInfo } from '../parcel'
import type { BookingSoon, StoreBooking } from '../service'
import { pickOf, pickQuery } from './service/svcLook'
import { helper } from '../help/helper'
import { topLine } from './parcel/parcelPick'
import { SHELL, active, type ShellApi, type ShellBooking, type ShellParcel, type ShellRun, type ShellUi } from '../themes/sdk/shell'
import type { RunPublic, RunStrip } from '../runs'
import type { StoreFacts } from '../themes/sdk/types'
import { HmPage } from '../themes/sdk'
import { CLASSIC } from '../themes/registry'
import { pickTheme } from '../themes/pick'
import { endTheme, openTheme, themeAdded, themeCheckout, themeDrawn } from '../themes/stats'
import './themes/previewStrings'
import { editorBridge } from './themes/bridge'

const HireOnlyStore = defineAsyncComponent(() => import('./jobs/HireOnlyStore.vue'))
const HomesOnlyStore = defineAsyncComponent(() => import('./homes/HomesOnlyStore.vue'))

const props = defineProps<{ slug: string }>()
const router = useRouter()
const route = useRoute()
// ?append=<order link> adds dishes to that order (docs/ADD_ON_ORDER_DESIGN.md §8):
// a cart of its own, the order's service, no minimum and no required dishes.
const appendTok = typeof route.query.append === 'string' ? String(route.query.append) : ''
// ?item=<id> opens that product, once: a card the message assistant sent
let openItem = Number(route.query.item) || 0
// ?preview=<token>: the owner's link to look at a look before it is
// published (docs/STORE_THEME_DESIGN.md §7.2); nothing can be ordered there
const previewTok = typeof route.query.preview === 'string' ? route.query.preview : ''
// ?gorder=<id> adds goods to that group order of a group customers made
// (docs/USER_GROUP_DESIGN.md §11.2): a cart of its own that starts as what
// the customer has in it, its service, no minimum and no required goods
// (those are the whole order's, when its starter orders).
const gorderId = Number(route.query.gorder) || 0
// ?run=<code> orders in a store's 拼单 (docs/MERCHANT_GROUP_ORDER_DESIGN.md
// SJ18): a cart of its own, its way of serving, its goods only when it
// sells some, its fee each and its minimum instead of the area's, and its
// time whether the store is open now or not.
const runCode = !appendTok && !gorderId && typeof route.query.run === 'string' ? route.query.run.trim().toLowerCase().slice(0, 16) : ''
const cartKey = appendTok ? `${props.slug}#add:${appendTok.slice(0, 10)}` : gorderId ? `${props.slug}#go:${gorderId}`
  : runCode ? `${props.slug}#run:${runCode}` : props.slug
const cart = useCart(cartKey)
// the cart is one for the whole app: an answer that comes when the customer
// is on another page, or at another store, writes nothing into it (review
// d70f746 F17-3: another store's cart was filled with the group order's goods)
let left = false
onUnmounted(() => { left = true })
const here = () => !left && cart.slug === cartKey
// what they had in it is in the cart: until then nothing is added, which
// it would replace
const gorderRead = ref(!gorderId)
const gorder = { id: gorderId, group: ref(''), open: ref(false), mine: ref(false), read: gorderRead }
// the rest of group orders (and of groups) is fetched only here
const gorders = () => import('../groupOrders')
let gorderLost = false
async function readGOrder() {
  let m: typeof import('../groupOrders') | null = null
  try {
    // the part of the app it needs may not come either: asked for again just
    // the same (review bea0966 F15+F16-3)
    m = await gorders()
    const v = await m.groupOrder(gorderId)
    if (!here()) return
    gorderLost = false
    // in no group (or one the reader is not of): the one who started it (docs/MERCHANT_GROUP_ORDER_DESIGN.md FX5)
    gorder.group.value = v.group_name || v.starter_name
    // (a group order of another store takes nothing from this one)
    gorder.open.value = v.state === 'open' && !!v.can_add && v.slug === props.slug
    gorder.mine.value = v.my_items.length > 0
    cart.service = v.service_type; cart.basket = 1
    cart.lines = v.my_items.map(i => {
      const ids = [...(i.option_ids ?? [])].sort((a, b) => a - b), note = (i.note ?? '').trim(), tags = [...(i.note_tag_ids ?? [])]
      return { key: lineKey(1, i.item_id, ids, note, tags), item_id: i.item_id, qty: i.qty, option_ids: ids, note, basket: 1, note_tags: tags }
    })
    gorderRead.value = true
  } catch (e) {
    if (!here()) return
    // signed out: the order may take goods all the same, and is theirs to read
    // once they are in again; they come back here (review 1184f67 F01-1)
    if (e instanceof ApiError && e.code === 'PHONE_NOT_VERIFIED') { void router.replace(loginRoute(route.fullPath, props.slug)); return }
    // too many at once is no answer either
    const busy = e instanceof ApiError && e.status === 429, lost = busy || !refused(e)
    // a lost answer is said once, not at every try; why the server turned it
    // down is said also after one (review 1184f67 F01-2)
    if (!lost || !gorderLost) toast(m ? m.gorderError(e) : t('load_failed'))
    gorderLost = lost
    // only the answer was lost: asked again. One the server will not show
    // (not theirs, gone) is read as far as it will be: it takes nothing, and
    // the page says so rather than "loading" for good (review bea0966 F15+F16-1)
    if (lost) window.setTimeout(() => { if (here()) void readGOrder() }, busy ? 15000 : 5000)
    else gorderRead.value = true
  }
}
if (gorderId) void readGOrder()
// the run, its words (runs.ts) fetched with it; the clock of its deadline
const runs = () => import('../runs')
const runView = ref<RunPublic | null>(null)
const runStrips = ref<RunStrip[]>([])
const runNow = ref(serverNow())
// the answer was lost (asked for again), and there is no such run here
const runLost = ref(false)
const runNone = ref(false)
let runTick = 0
if (runCode) {
  runTick = window.setInterval(() => { runNow.value = serverNow() }, 30000)
  void readRun()
}
// The run as it is now. While the answer is lost it is asked for again and
// the page says it is still loading: "closed" is said only of a run that was
// read and takes no more orders, or that is not this store's or not there at
// all (review d70f746 F15+F16-10).
async function readRun() {
  let m: typeof import('../runs') | null = null
  try {
    m = await runs()
    // the words of the page's bar come with it: the first try for them may
    // have been lost (review bea0966 F15+F16-2)
    runMod.value = m
    const v = await m.runByCode(runCode)
    if (!here()) return
    runLost.value = false
    // a run of another store sells nothing here
    if (v.slug !== props.slug) { runNone.value = true; return }
    runNow.value = serverNow()
    runView.value = v
    cart.service = v.mode === 'pickup' ? 'pickup' : 'delivery'
    onlyRun()
  } catch (e) {
    if (!here()) return
    if (refused(e)) runNone.value = true
    else window.setTimeout(() => { if (here()) void readRun() }, 5000)
    // said once, not at every try
    if (!runLost.value) toast(m ? m.runError(e) : t('load_failed'))
    runLost.value = !refused(e)
  }
}
onUnmounted(() => window.clearInterval(runTick))
const runTakes = computed(() => !!runView.value && runView.value.status === 'open' && Date.parse(runView.value.closes_at) > runNow.value)
// a run that sells only some goods: only those are on the page
function onlyRun() {
  const v = runView.value, s = store.value
  if (!v || !s || !v.items.length) return
  const sells = new Set(v.items.map(i => i.item_id))
  s.categories = s.categories.map(c => ({ ...c, items: c.items.filter(i => sells.has(i.id)) })).filter(c => c.items.length)
}
// the runs the page shows (SJ17), when ordering in none: read with the page,
// their words fetched only when there are some
async function loadStrips() {
  if (runCode || gorderId || appendTok || previewTok) return
  const list = (await get<{ runs: RunStrip[] }>(`/stores/${props.slug}/runs`).catch(() => null))?.runs ?? []
  if (list.length) await runs()
  runStrips.value = list
}
const runShell: ShellRun = {
  code: runCode,
  banner: computed(() => {
    const v = runView.value
    if (!v) return null
    // runs.ts is loaded: runView came through it
    const m = runMod.value
    if (!m) return null
    const tz = v.timezone
    return { to: `/go/${v.code}`, back: t('rn.banner_back'),
      text: runTakes.value ? t('rn.banner', { title: m.runTitle(v, tz), closes: whenTime(v.closes_at, tz), left: m.runLeft(v.closes_at, runNow.value) }) : t('rn.banner_closed') }
  }),
  strips: computed(() => {
    const m = runMod.value
    if (!m) return []
    const tz = store.value?.branch.timezone
    return runStrips.value.map(r => ({ to: `/go/${r.code}`, text: t('rn.strip', { title: m.runTitle(r, tz), closes: whenTime(r.closes_at, tz) }) }))
  }),
  hint: computed(() => {
    const v = runView.value
    if (!v || !runMod.value) return runLost.value ? t('load_failed') : ''
    const min = money(v.mode === 'own' ? minimum.value : v.min_order, v.currency)
    return v.mode === 'drop' ? t('rn.bar_fee', { fee: money(v.fee, v.currency), min }) : t('rn.bar_min', { min })
  }),
  closed: computed(() => runMod.value && (runNone.value || runView.value && !runTakes.value) ? t('rn.closed_short') : ''),
}
// the module, once loaded (its words are in then)
const runMod = shallowRef<typeof import('../runs') | null>(null)
if (runCode) void runs().then(m => { runMod.value = m }, () => { /* asked for again by readRun */ })
watch(runStrips, l => { if (l.length && !runMod.value) void runs().then(m => { runMod.value = m }) })
// the time of day on the store's clock ("11:00")
function whenTime(iso: string, tz?: string) {
  try { return new Intl.DateTimeFormat(locale.value, { hour: '2-digit', minute: '2-digit', hour12: false, timeZone: tz }).format(new Date(iso)) } catch { return iso.slice(11, 16) }
}

const appendOrder = ref<Order | null>(null)
if (appendTok) void get<Order>(`/customer/orders/${appendTok}`).then(o => {
  appendOrder.value = o
  if (o.service_type === 'delivery' || o.service_type === 'pickup') cart.service = o.service_type
}).catch(() => null)

const store = ref<Storefront | null>(null)
const error = ref('')
const ui = reactive<ShellUi>({ cart: false, deals: false, outlets: false, addresses: false, account: false, report: false, toast: '', dish: null, choose: null })

// A store that sells services, or forwards parcels (docs/ORDER_KIND_DESIGN.md §7.1, docs/PARCEL_DESIGN.md §4.2)
const modes = computed(() => store.value?.branch.service_modes ?? [])
const svcOn = computed(() => modes.value.includes('visit') || modes.value.includes('home'))
const parcelOn = computed(() => modes.value.includes('parcel'))
const goodsOn = computed(() => !modes.value.length || modes.value.some(x => x === 'delivery' || x === 'pickup' || x === 'dine_in'))
// one that only forwards parcels has no goods to list and no cart: its page leads to the parcels
const parcelOnly = computed(() => parcelOn.value && !goodsOn.value && !svcOn.value)
// its page (docs/PARCEL_DESIGN.md §23): the header shows what it is and three
// numbers, read with the page's lines; the parcel words come with them
const pinfo = ref<ParcelStoreInfo | null>(null), pfail = ref(false)
watch(parcelOnly, async on => {
  if (!on || pinfo.value) return
  try {
    const [, info] = await Promise.all([import('../parcel'), get<ParcelStoreInfo>(withTry(props.slug, `/stores/${props.slug}/parcel`))])
    pinfo.value = info
  } catch { pfail.value = true }
})
// the line with real times that shipped the most speaks for the store
const kpis = computed(() => {
  const p = pinfo.value, out: { v: string; k: string }[] = []
  if (!p) return out
  if (p.shipped_90) out.push({ v: String(p.shipped_90), k: t('jy.h.k_shipped') })
  const top = topLine(p.lines)
  if (top) {
    const line = pick(top.name, top.name_en || top.name)
    out.push({ v: `${top.stats!.on_time ?? 0}%`, k: t('jy.h.k_ontime', { line }) })
    out.push({ v: t('jy.days_n', { n: Math.round(top.stats!.median! * 10) / 10 }), k: t('jy.h.k_median', { line }) })
  }
  return out
})
const parcel = reactive({
  only: parcelOnly, on: parcelOn, info: pinfo, failed: pfail, kpis,
  warehouses: computed(() => [...new Set((pinfo.value?.lines ?? []).map(l => l.warehouse_name).filter(Boolean))]),
  // a forwarder resting or closed: only its people do not answer; joining and
  // forecasting parcels go on (the parcel pages do not look at the hours)
  restOff: computed(() => parcelOnly.value && !soon.value && (!!store.value?.branch.paused || !store.value?.branch.open_now)),
}) as unknown as ShellParcel

// A store that takes bookings: its people and rules are read with the page,
// the first free times after them (a hint: without them the page only says
// less, docs/SERVICE_STORE_STYLE_DESIGN.md §7).
const binfo = ref<StoreBooking | null>(null), bfail = ref(false), bsoon = ref<BookingSoon | null>(null)
watch(svcOn, async on => {
  if (!on || binfo.value) return
  void get<BookingSoon>(`/stores/${props.slug}/booking/soon`).catch(() => null).then(r => { bsoon.value = r ?? { item_id: 0, days: [], staff: [] } })
  try { binfo.value = await get<StoreBooking>(`/stores/${props.slug}/booking`) } catch { bfail.value = true }
})
watch(svcOn, v => { helper.tuck = v }, { immediate: true })
onUnmounted(() => { helper.tuck = false })
const booking = reactive({
  on: svcOn, info: binfo, failed: bfail, soon: bsoon, pick: pickOf(props.slug),
  can: computed(() => !soon.value && !store.value?.branch.paused),
  go: (more = false) => { void router.push({ path: bookPath(props.slug), query: pickQuery(booking.pick, more) }) },
}) as unknown as ShellBooking

// the brand's posts: a dot on the tab for one this customer has not seen
const feedUnseen = ref(false)
// what the page says about the store first, the same words search engines
// and AI read (docs/GEO_DESIGN.md §6.2, §6.3): read when the template asks
const facts = ref<StoreFacts | null>(null)
// factsLang: the language they are in, or are being read in. A read that
// failed is forgotten, so the next ask reads again (it was never read again
// in that language), and an answer in a language the page has left is not
// shown (review 21f1e0c F01-10).
let factsLang = '', factsWanted = false
async function loadFacts() {
  factsWanted = true
  const lang = locale.value
  if (factsLang === lang) return
  factsLang = lang
  const r = await get<{ lang: string; glance: string; facts: { label?: string; text: string }[] }>(`/stores/${props.slug}/facts?lang=${lang}`).catch(() => null)
  if (factsLang !== lang) return
  facts.value = r ? { glance: r.glance, facts: r.facts.map(x => ({ label: x.label ?? '', text: x.text })) } : null
  if (!r) factsLang = ''
}
watch(locale, () => { if (factsWanted) void loadFacts() })

onUnmounted(() => document.querySelector('link[rel=canonical]')?.remove())

// the store's top-up offer, for the bar that leads to its offers page
const stored = ref<StoredOffers | null>(null)

// loads: the store is read again when the language changes, and only the
// last read is taken. The answer of an earlier one, come late, left the
// goods in a language the page had already left (review 21f1e0c F01-11).
const loads = latest()
async function load() {
  error.value = ''
  const mine = loads.next()
  try {
    const s = await get<Storefront>(withTry(props.slug, `/stores/${props.slug}?lang=${locale.value}`) + (previewTok ? `&preview=${encodeURIComponent(previewTok)}` : ''))
    if (!mine()) return
    // the template editor beside this page keeps the look it is changing
    if (s.preview === 'on' && liveLook) s.theme = liveLook
    store.value = s
    onlyRun()
    void loadStrips()
    if (s.preview === 'on') tellEditor()
    feedUnseen.value = feedIsNew(props.slug, s.feed?.latest)
    if (openItem) {
      const it = items.value.get(openItem)
      if (it) ui.dish = it
      openItem = 0
    }
    void storeStored(props.slug).then(r => { stored.value = r }).catch(() => null)
    pruneNoteTags(items.value)
    pageTitle(sn(s.branch))
    // the address search engines should know the store by: its own domain,
    // its own page, or here (docs/SEO_DESIGN.md §5.2)
    if (s.canonical) canonical(s.canonical)
    // "Home" in the bottom navigation comes back to the store last looked at.
    rememberStore({ slug: props.slug, name: sn(s.branch), currency: s.branch.currency, country: s.branch.country_code })
    openedByLink(props.slug) // kept for the visit: signing in comes back by the plain address
    void storeFollow(props.slug).then(f => { favorite.value = !!f.followed; followers.value = f.followers; fansKnown.value = true }).catch(() => null)
    void loadProfile()
    // Fall back to a service the store actually offers (a run's is the run's).
    if (runView.value) cart.service = runView.value.mode === 'pickup' ? 'pickup' : 'delivery'
    else if (cart.service === 'delivery' && !s.branch.delivery_enabled) cart.service = 'pickup'
    if (cart.service === 'pickup' && !s.branch.pickup_enabled) cart.service = 'delivery'
    if (cart.zoneId && !s.zones.some(z => z.id === cart.zoneId)) cart.zoneId = null
    if (s.branch.zone_mode === 'map') await relocate()
    void scanStart()
  } catch (e) {
    if (mine()) error.value = e instanceof ApiError && e.status === 404 ? t('not_found') : t('offline')
  }
}
onMounted(load)

// The template editor (views/themes/ThemeEditor.vue) shows this page in a
// frame and sends each change of look as it is made, so the owner sees it at
// once; only a page of the same site that framed it, and only in a preview.
let liveLook: StoreTheme | null = null
function tellEditor() { if (window.parent !== window) window.parent.postMessage({ type: 'hm:ready' }, location.origin) }
function onLook(e: MessageEvent) {
  const d = e.data as { type?: string; theme?: StoreTheme } | null
  if (e.origin !== location.origin || e.source !== window.parent || window.parent === window || d?.type !== 'hm:look' || !d.theme) return
  liveLook = d.theme
  if (store.value?.preview === 'on') store.value = { ...store.value, theme: d.theme }
}
if (previewTok) {
  window.addEventListener('message', onLook)
  // blocks shown and picked in the editor's frame
  const unbridge = editorBridge()
  onUnmounted(() => { window.removeEventListener('message', onLook); unbridge() })
}
// the goods come in the customer's language: read them again when that changes
watch(locale, () => { menuOriginal.value = false; void load() })
onMounted(() => { void loadCustomer() })

// In map mode the delivery terms (the minimum order) follow the spot the
// customer is at: the pin saved in the cart, else where the marketplace placed
// them. Areas may have been redrawn since the last visit, so the server is
// asked again. The address itself is chosen at checkout.
const mapMode = computed(() => store.value?.branch.zone_mode === 'map')
// What the store says about delivering there. Which of its areas that is stays with the store.
const terms = ref<DeliveryTerms | null>(null)
async function relocate() {
  cart.zoneId = null
  const pinned = cart.lat != null && cart.lng != null
  const at = pinned ? { lat: cart.lat!, lng: cart.lng! } : mallSpot()
  if (!at) { terms.value = null; return }
  const r = await termsAt(props.slug, at.lat, at.lng).catch(() => null)
  if (!r) return
  terms.value = r.deliverable ? r : null
  if (!r.deliverable && pinned) cart.lat = cart.lng = null
}
async function checkout() {
  if (store.value?.preview) { toast(t('tm.pv.no_order')); return }
  themeCheckout()
  if (appendTok) { router.push(`/o/${appendTok}/append`); return }
  if (gorderId) { await putGOrder(); return }
  // one with an order of the run already adds to it there (SJ20)
  if (runView.value?.my_token) { router.push(`/o/${runView.value.my_token}`); return }
  const to = checkoutPath(props.slug) + (runCode ? `?run=${runCode}` : '')
  // Ordering needs an account; the cart is kept while the customer logs in.
  if (!(await loadCustomer())) router.push(loginRoute(to, props.slug))
  else router.push(to)
}

// What the customer chose goes into the group order (nothing chosen takes
// theirs out), and they go back to its page.
let putting = false
async function putGOrder() {
  if (putting) return
  putting = true
  let m: typeof import('../groupOrders') | null = null
  try {
    m = await gorders()
    await m.setMyGroupLines(gorderId, cart.lines.map(l => ({ item_id: l.item_id, qty: l.qty, option_ids: l.option_ids, note: l.note, note_tag_ids: l.note_tags ?? [] })))
    if (!here()) return
    cart.lines = []
    router.push(`/group-orders/${gorderId}`)
  } catch (e) { toast(m ? m.gorderError(e, cur.value) : t('load_failed')) } finally { putting = false }
}

// The account button: log in, or see who is logged in and log out.
async function account() {
  if (await loadCustomer()) ui.account = !ui.account
  // back to the group order or the run they were adding to
  else router.push(loginRoute(gorderId || runCode ? route.fullPath : storePath(props.slug), props.slug))
}
async function logout() {
  if (!(await customerLogout())) return
  ui.account = false
  // the minimum order and delivery fee were those of the address of who left (review 1184f67 F01-8)
  if (mapMode.value) { terms.value = null; await relocate() }
}
// Following the store (what "收藏" was, docs/FOLLOW_DESIGN.md GS3, GS50) needs
// an account; how many follow it, anyone sees.
// fansKnown: that number was read; until then the poster leaves it out
// rather than say 0 (review bea0966 F17+F01-13)
const favorite = ref(false), followers = ref(0), fansKnown = ref(false)
function toast(text: string, ms = 2000) {
  ui.toast = text
  setTimeout(() => { if (ui.toast === text) ui.toast = '' }, ms)
}
// the strip of coupons followed the store for its gift (关注礼, GS77), or this
// button did: each tells the other, so the button and the gift's ticket agree
const FOLLOWED = 'hm:followed'
function onFollowed(e: Event) {
  const d = (e as CustomEvent<{ slug: string; by: string; followed: boolean; followers: number }>).detail
  if (d?.slug === props.slug && d.by !== 'shell') { favorite.value = d.followed; followers.value = d.followers; fansKnown.value = true }
}
window.addEventListener(FOLLOWED, onFollowed)
onUnmounted(() => window.removeEventListener(FOLLOWED, onFollowed))
async function toggleFavorite() {
  if (!(await loadCustomer())) { router.push(loginRoute(storePath(props.slug), props.slug)); return }
  try {
    const st = await followStore(props.slug, !favorite.value, openedByLink(props.slug) ? 'link' : 'store')
    favorite.value = st.followed; followers.value = st.followers; fansKnown.value = true
    window.dispatchEvent(new CustomEvent(FOLLOWED, { detail: { slug: props.slug, by: 'shell', followed: st.followed, followers: st.followers } }))
    // an outlet keeps its head office brand, every outlet of it (§8.3)
    const brand = store.value?.chain ? pick(store.value.chain.name, store.value.chain.name_en) : ''
    // the store's coupon for this follow is said first: it is what is new
    // (the part that names it may not come: the follow is made, and the coupon theirs, all the same)
    const gift = st.gift
    if (gift) toast(await import('../coupons').then(m => t('cb.fg.toast', { c: m.couponTitle(gift, gift.currency) }), () => t('cb.fg.got')), 4000)
    else toast(brand ? t(favorite.value ? 'ls.fv.on' : 'ls.fv.off', { brand }) : t(favorite.value ? 'mf.fav_on' : 'mf.fav_off'))
  } catch (e) {
    // why not, in words: with the rest of following, fetched when it is wanted
    toast((await import('../follows')).followError(e))
  }
}
// 分享: the store's poster with its followers and its page's QR, to save or
// send, the link beside it (docs/FOLLOW_DESIGN.md GS88). The sheet and what
// draws the poster come when it is opened.
const ProfileShare = defineAsyncComponent(() => import('./plaza/ProfileShare.vue'))
const sharing = ref(false)
const shareCard = computed(() => store.value ? {
  name: sn(store.value.branch), pic: store.value.logo || undefined, store: true, fans: fansKnown.value ? followers.value : undefined,
  // on its own page the store shares that page, never the mall
  // The page's own address without its query: ?append= carries the link to
  // an order, which must never leave with a shared store (docs/CODE_REVIEW_FIX_PLAN.md H04).
  link: shareLink(ownSite() ? location.origin + '/' : shareUrl(location.origin, location.pathname)),
} : null)
function share() { sharing.value = true }

const cur = computed(() => store.value?.branch.currency ?? 'PHP')
const items = computed(() => new Map((store.value?.categories ?? []).flatMap(c => c.items).map(i => [i.id, i])))
// A closed store can still take orders for later when it offers time slots.
// A store getting ready takes orders only through its owner's link to try (docs/MERCHANT_SIGNUP_DESIGN.md §6.1).
const soon = computed(() => !!store.value?.branch.preparing && !store.value.try_mode)
// a merchant who only hires sells nothing: its page is its card and jobs
const hireOnly = computed(() => !!store.value?.branch.service_modes?.includes('hire'))
// so does a real estate agent: its card and homes (docs/HOMES_DESIGN.md FY55)
const homesOnly = computed(() => !!store.value?.branch.service_modes?.includes('homes'))
// 客户端下单 off: the page is to look at; customers order with the store's staff (docs/MERCHANT_FEATURES_DESIGN.md §22.4)
const lookOnly = computed(() => !!store.value?.branch.online_off)
const canOrder = computed(() => !!store.value && !soon.value && !lookOnly.value && !store.value.branch.paused &&
  (runCode ? runTakes.value : !!appendTok || !!gorderId || store.value.branch.open_now || store.value.slots.length > 0))
const ahead = computed(() => canOrder.value && !runCode && !store.value!.branch.open_now)

// 拼单 on the store's page (docs/MERCHANT_GROUP_ORDER_DESIGN.md FX1): the
// shell's own button over whatever template, while the store takes goods
// now; it starts a group order in no group and opens its invitation
const GroupOrderForm = defineAsyncComponent(() => import('./groups/GroupOrderForm.vue'))
const goStart = reactive({ open: false, busy: false, error: '', mine: [] as import('../groupOrders').GOrderOpen[] })
const canGroup = computed(() => {
  const s = store.value
  return !!s && !gorderId && !appendTok && !runCode && !s.preview && !s.try_mode && !hireOnly.value && !homesOnly.value && !parcelOnly.value && goodsOn.value && !!s.brand?.id &&
    !soon.value && !lookOnly.value && !s.branch.paused && s.branch.open_now && (s.branch.delivery_enabled || s.branch.pickup_enabled)
})
const goFixed = computed(() => store.value?.brand ? { id: store.value.brand.id, name: pick(store.value.branch.name, store.value.branch.name_en),
  pic: store.value.logo || undefined, delivery: store.value.branch.delivery_enabled, pickup: store.value.branch.pickup_enabled } : null)
async function openGroupStart() {
  // from the store's 拼单码, it opens again once signed in
  const back = codeFrom ? `${storePath(props.slug)}?start=${codeFrom}` : storePath(props.slug)
  if (!(await loadCustomer())) { router.push(loginRoute(back, props.slug)); return }
  goStart.error = ''; goStart.mine = []; goStart.open = true
}
// ?start=<code>: the store's 拼单码 scanned (docs/MERCHANT_GROUP_ORDER_DESIGN.md
// SJ31): counted once a visit, and 发起拼单 opens when it is this brand's
// code as it is now; an old code leaves the page as it is, with a word
const startCode = !appendTok && !gorderId && !runCode && typeof route.query.start === 'string'
  ? route.query.start.trim().toLowerCase().slice(0, 16) : ''
let codeFrom = '', codeDone = false, codeTries = 0
async function scanStart() {
  const s = store.value
  if (!startCode || codeDone || !s?.brand?.id || s.preview) return
  codeDone = true
  const seen = `run-code:${startCode}`
  let again = false
  try { again = !!sessionStorage.getItem(seen) } catch { /* no storage */ }
  let brand = 0
  try {
    brand = (await post<{ brand_id: number }>(`/run-codes/${encodeURIComponent(startCode)}/scan`, { again })).brand_id
    try { sessionStorage.setItem(seen, '1') } catch { /* no storage */ }
  } catch (e) {
    // the server says so, or it was not heard: a store with a good code was
    // told its code is old (review d70f746 F17-12)
    if (refused(e)) toast(t('ug.go.code_old'))
    else {
      codeDone = false
      toast(t('offline'))
      if (++codeTries < 3) window.setTimeout(() => { if (here()) void scanStart() }, 5000)
    }
    return
  }
  if (brand !== s.brand.id) return
  if (!canGroup.value) { toast(t('ug.go.code_closed')); return }
  codeFrom = startCode
  await openGroupStart()
}
async function startGroup(p: import('../groupOrders').GOrderIn) {
  if (goStart.busy) return
  goStart.busy = true; goStart.error = ''; goStart.mine = []
  const m = await gorders()
  try {
    const v = await m.startGroupOrder(codeFrom ? { ...p, code: codeFrom } : p)
    goStart.open = false
    void router.push({ path: `/group-orders/${v.id}/invite`, query: { new: '1' } })
  } catch (e) { goStart.error = m.gorderError(e, cur.value); goStart.mine = m.gorderOpenOf(e) } finally { goStart.busy = false }
}

function orderable(it: Item) {
  if (!gorderRead.value) return false
  if (it.sold_out || !(cart.service === 'delivery' ? it.delivery_available : it.pickup_available)) return false
  // a run that sells only some, some of them only so many (SJ7)
  const v = runView.value
  if (!v || !v.items.length) return true
  const ri = v.items.find(i => i.item_id === it.id)
  return !!ri && (ri.cap == null || ri.cap > ri.taken)
}

const zone = computed(() => store.value?.zones.find(z => z.id === cart.zoneId) ?? null)
// Promotions for the chosen service; only those running right now count on the cart bar.
const promos = computed(() => (store.value?.promotions ?? []).filter(p => cart.service === 'delivery' ? p.applies_delivery : p.applies_pickup && p.kind !== 'free_delivery'))
const livePromos = computed(() => promos.value.filter(p => p.live_now !== false))
// The delivery fee is known only once there is an address, so free delivery
// is weighed with the fee of where the customer is.
const deliveryFee = computed(() => cart.service !== 'delivery' ? 0 : runView.value?.mode === 'drop' ? runView.value.fee
  : (mapMode.value ? terms.value?.fee : zone.value?.fee) ?? 0)
const sums = computed(() => cartSums({ lines: cart.lines.map(l => ({ item_id: l.item_id, unit: linePrice(l, items.value), qty: l.qty })),
  promos: livePromos.value, deliveryFee: deliveryFee.value, append: !!appendTok || !!gorderId }))
// a run to one place or at the store has its own minimum (SJ35)
const minimum = computed(() => runView.value && runView.value.mode !== 'own' ? runView.value.min_order
  : cart.service === 'delivery' && store.value && !appendTok && !gorderId
    ? Math.max(store.value.branch.min_order_amount, (mapMode.value ? terms.value?.min_order : zone.value?.min_order) ?? 0) : 0)
const hasUnavailable = computed(() => cart.lines.some(l => {
  const it = items.value.get(l.item_id)
  return !it || !orderable(it) || linePrice(l, items.value) === null
}))
// categories the order must contain something from
const onlineCats = computed(() => (store.value?.categories ?? []).map(c => ({ ...c, items: c.items.filter(i => i.kind !== 'service' && (i.delivery_available || i.pickup_available)) })))
const missing = computed(() => onlineCats.value.filter(c => !appendTok && !gorderId && c.required && c.items.some(orderable)
  && !cart.lines.some(l => items.value.get(l.item_id)?.category_id === c.id)))
const blocked = computed(() => gorderId ? !gorder.open.value || hasUnavailable.value || (sums.value.count === 0 && !gorder.mine.value)
  : !canOrder.value || hasUnavailable.value || minimum.value > sums.value.subtotal || sums.value.count === 0)

// ---- adding and taking away ----
function add(id: number) {
  const it = items.value.get(id)
  if (!it || !orderable(it)) return
  if (lookOnly.value) { toast(t('sf.look_only_hint')); return }
  if (!hasChoices(it)) { addLine(it, [], 1, ''); return }
  ui.choose = it
}
// The − on an item takes one from the basket that is being filled.
function dec(id: number) {
  const l = cart.lines.find(x => x.item_id === id && x.basket === cart.basket)
  if (!l) return
  if (--l.qty <= 0) cart.lines.splice(cart.lines.indexOf(l), 1)
}
const qtyOf = (id: number) => cart.lines.filter(l => l.item_id === id && l.basket === cart.basket).reduce((n, l) => n + l.qty, 0)
function show(id: number) {
  const it = items.value.get(id)
  if (it) ui.dish = it
}
let showCategory: ((id: number) => void) | null = null
function toRequired() {
  ui.cart = false
  const c = missing.value[0]
  if (!c) return
  if (showCategory) showCategory(c.id)
  else document.querySelector(`[data-hm="cat-items"][data-id="${c.id}"]`)?.scrollIntoView({ behavior: 'smooth', block: 'start' })
}

// ---- the template ----
const theme = pickTheme(computed(() => store.value?.theme?.key || CLASSIC.key))
// each showing of the page counts for its template's version (stats.ts, §9);
// an owner's preview does not
watch(() => store.value && !store.value.preview ? `${store.value.theme?.key || CLASSIC.key} ${store.value.theme?.version ?? ''}` : '', k => {
  if (!k) return
  const [key, version] = k.split(' ')
  openTheme(key, version)
}, { immediate: true })
watch(() => sums.value.count, (n, was) => { if (n > was) themeAdded() })
onUnmounted(endTheme)

const api: ShellApi = {
  slug: props.slug, channel: 'delivery', store: store as ShellApi['store'],
  append: { tok: appendTok, order: appendOrder },
  gorder,
  run: runShell,
  cart, items, currency: cur, orderable, qtyOf, add, dec, show,
  promos, livePromos, sums, minimum, hasUnavailable, missing, blocked, canOrder, soon, lookOnly, ahead,
  ui, checkout, toRequired, onCategory: fn => { showCategory = fn },
  favorite, followers, toggleFavorite, share, account, logout: () => { void logout() }, report: () => { ui.report = true },
  parcel, booking, stored, feedUnseen, facts, loadFacts: () => { void loadFacts() },
  entry: { tab: route.query.tab === 'feed' ? 'feed' : '', side: route.query.side === 'goods' ? 'goods' : route.query.side === 'svc' || route.query.tab === 'classes' ? 'svc' : '' },
  theme: computed(() => theme.value?.key ?? CLASSIC.key),
  strings: computed(() => theme.value?.strings ?? {}),
}
provide(SHELL, api)
active.value = api
onUnmounted(() => { if (active.value === api) active.value = null })
</script>

<template>
  <div v-if="error || !store || !theme" class="phone wide shop shell warm">
    <div v-if="error" class="section stack">
      <div class="banner bad">{{ error }}</div>
      <button class="btn" @click="load">{{ t('retry') }}</button>
    </div>
    <div v-else class="section muted">{{ t('loading') }}</div>
  </div>
  <!-- a merchant who only hires: its card and jobs, no goods (docs/OPEN_HIRING_DESIGN.md §4.3) -->
  <HmPage v-else-if="hireOnly" class="phone wide shop shell">
    <HireOnlyStore :store="store" :slug="slug" @report="ui.report = true" />
  </HmPage>
  <HmPage v-else-if="homesOnly" class="phone wide shop shell">
    <HomesOnlyStore :store="store" @report="ui.report = true" />
  </HmPage>
  <component :is="theme.home" v-else :key="theme.key" @vue:mounted="themeDrawn" />
  <div v-if="store?.preview" class="pv-badge" :class="store.preview" role="status" data-test="preview-badge">{{ t(store.preview === 'on' ? 'tm.pv.on' : 'tm.pv.expired') }}</div>
  <button v-if="canGroup && theme && !ui.cart && !ui.dish && !goStart.open" type="button" class="go-pill" data-testid="go-start" @click="openGroupStart">🛒 {{ t('ug.go.start_here') }}</button>
  <GroupOrderForm v-if="goStart.open" class="go-sheet" :fixed="goFixed" :busy="goStart.busy" :error="goStart.error" :mine="goStart.mine" @send="startGroup" @close="goStart.open = false" />
  <ProfileShare v-if="sharing && shareCard" :card="shareCard" :file="`${slug}.png`" @close="sharing = false" />
</template>

<style scoped>
/* the page while it loads, and a merchant who only hires (its card and jobs);
   .shell, not .shop, so that these rules stay off a template's own page */
.shell { --star: #f5a623; --menu-top: 50px; background: var(--bg); --menu-bg: var(--paper); --rail-bg: #f3e6d2; --price: var(--red); --soft-red: #f9e4dc;
  display: flex; flex-direction: column; min-height: 100vh; min-height: 100dvh; }
/* a preview of a look not yet published: the owner's, never a guest's */
.pv-badge { position: fixed; bottom: calc(132px + env(safe-area-inset-bottom)); left: 50%; transform: translateX(-50%); z-index: 200; padding: 4px 12px; border-radius: 999px;
  background: rgba(31, 35, 40, .88); color: #fff; font-size: 12px; line-height: 18px; pointer-events: none; max-width: calc(100% - 24px); text-align: center; }
.pv-badge.expired { background: #8a5a00; }
/* 拼单: the shell's, over the template and its cart bar (30), under every sheet (60) and the opened cart (70) */
.go-pill { position: fixed; right: 12px; bottom: calc(24px + env(safe-area-inset-bottom)); z-index: 40; display: inline-flex; align-items: center; gap: 4px;
  padding: 8px 14px; border-radius: 999px; border: 1px solid #a02c20; background: #fff; color: #a02c20; font: 600 14px/18px inherit; cursor: pointer;
  box-shadow: 0 4px 14px rgba(59, 29, 20, .18); max-width: calc(100% - 24px); }
.go-sheet { z-index: 160; }
@media (max-width: 767.98px) {
  .go-pill { bottom: calc(var(--tabbar-h, 56px) + 84px + env(safe-area-inset-bottom)); }
}
@media (max-width: 767.98px) {
  .shell { --tabs: calc(var(--tabbar-h) + env(safe-area-inset-bottom)); padding-bottom: 0; --menu-pad: calc(96px + var(--tabs)); }
}
</style>

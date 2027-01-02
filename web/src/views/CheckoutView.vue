<script setup lang="ts">
import './signup/signupStrings'
import { tryToken } from '../tryMode'
import { storePath, checkoutPath, offersPath } from '../site'
import { storeStored, type StoredOffers } from '../stored'
import ItemRows from './ItemRows.vue'
import { savedRows, type ItemRow } from '../itemRows'
import { cartRows, customerWords } from '../itemWords'
import NotePicker from './NotePicker.vue'
import BalanceRow from './BalanceRow.vue'
import NoteMemoryChips from './NoteMemoryChips.vue'
import { customerMemory, customerMemoryStale, loadCustomerMemory } from '../customerMemory'
import { memShown } from '../noteMemory'
import { computed, defineAsyncComponent, onMounted, ref, shallowRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { listAddresses, sorted, usable, whoLine, type Address } from '../addresses'
import { api, ApiError, get, post } from '../api'
import { latest, refused, stableKey } from '../retry'
import { amountMinor } from '../amountText'
import { keepDrop, keeper, keepGet, keepSet } from '../keep'
import { clearLines, linePrice, quoteItems, useCart } from '../cart'
import { customer, loadCustomer, loginRoute, prettyPhone } from '../customer'
import { locale, money, pick, t, whenText, mn, sn } from '../i18n'
import { mallAddressId } from '../mall'
import { cameAI, cameFrom } from '../cameFrom'
import type { Item, Quote, Storefront } from '../types'
import { discountLabel, kindBadge } from '../coupons'
import './storeStrings'
import '../hqWallet'
import { cashKeys, cashRule, type CashRule } from '../cash'
import { apiChangeError, changeChoices, doorDue, planError, wayText, type ChangeTo } from '../change'
import '../groupOrderStrings'
import type { RunPublic } from '../runs'

const AddressSheet = defineAsyncComponent(() => import('./AddressSheet.vue'))
const CustomerMemoryManage = defineAsyncComponent(() => import('./CustomerMemoryManage.vue'))
const CouponSheet = defineAsyncComponent(() => import('./CouponSheet.vue'))
// Only where a friend may pay (docs/PAY_FOR_ME_DESIGN.md §4.1).
const CheckoutFriend = defineAsyncComponent(() => import('./payfor/CheckoutFriend.vue'))

const props = defineProps<{ slug: string }>()
const router = useRouter(), route = useRoute()
// ?gorder=<id>: the starter of a group order of a group customers made orders
// it (docs/USER_GROUP_DESIGN.md §11.2 step 4). Its lines are everyone's, read
// by the server from the group order; its service is the one it was started
// with; the page says what each person would owe. The customer's own cart
// at the store is left as it is.
const gorderId = Number(route.query.gorder) || 0
const gorderPath = `/group-orders/${gorderId}`
// ?run=<code>: an order in a store's 拼单 (docs/MERCHANT_GROUP_ORDER_DESIGN.md
// SJ18, SJ19). Its way, time, and for a drop its place and fee are the run's:
// the server puts them in the quote. A drop asks the name and how to find
// the customer there instead of an address.
const runCode = !gorderId && typeof route.query.run === 'string' ? route.query.run.trim().toLowerCase().slice(0, 16) : ''
const runPath = `/go/${runCode}`
const mode = gorderId ? '#go:' + gorderId : runCode ? '#run:' + runCode : ''
const cart = useCart(props.slug + mode)
const gorder = ref<{ group_name: string; people: number; treat: boolean } | null>(null)
// false: it is not this customer's to order now, and the page goes back to it
async function loadGOrder(): Promise<boolean> {
  if (!gorderId) return true
  const m = await import('../groupOrders')
  try {
    const v = await m.groupOrder(gorderId)
    // only its starter orders it, at its store, and only once it stopped taking goods
    if (!v.starter || v.state !== 'closed' || v.slug !== props.slug) { void router.replace(gorderPath); return false }
    gorder.value = { group_name: v.group_name, people: v.people, treat: !!v.treat }
    cart.service = v.service_type
    if (v.address_id && cart.addressId == null) cart.addressId = v.address_id
    return true
  } catch { void router.replace(gorderPath); return false }
}
const run = ref<RunPublic | null>(null)
const runMod = shallowRef<typeof import('../runs') | null>(null)
const runDrop = computed(() => run.value?.mode === 'drop')
const payFirst = computed(() => run.value?.pay === 'first')
// how to find the customer at the run's place (公司、楼层、工位), at most 50
const find = ref('')
// false: the run is not one to order in now, and the page goes where it should
async function loadRun(): Promise<boolean> {
  if (!runCode) return true
  const m = runMod.value ?? (runMod.value = await import('../runs'))
  try {
    const v = await m.runByCode(runCode)
    if (v.slug !== props.slug) { void router.replace(runPath); return false }
    // one order each: theirs takes more as 加单 (SJ20)
    if (v.my_token) { void router.replace(`/o/${v.my_token}`); return false }
    if (!m.runOpen(v)) { void router.replace(runPath); return false }
    const again = !!run.value
    run.value = v
    cart.service = v.mode === 'pickup' ? 'pickup' : 'delivery'
    // read again while ordering, and it goes to each one's address now: theirs
    // were not read for the way it had, and the page said they had none
    // (review bea0966 F17+F01-4)
    if (again && toAddress.value && !addresses.value.length) await loadAddresses()
    return true
  } catch (e) {
    // read before, and only this answer was lost: it goes on with what it has
    if (run.value && !refused(e)) return true
    void router.replace(runPath); return false
  }
}

const quote = ref<Quote | null>(null)
const error = ref('')
const notice = ref('')
const busy = ref(false)

// Scheduling: '' means as soon as possible. When the store is closed right
// now, a time must be chosen.
const store = ref<Storefront | null>(null)
const scheduled = ref('')
const tz = computed(() => store.value?.branch.timezone)
const slots = computed(() => store.value?.slots ?? [])
const mapMode = computed(() => store.value?.branch.zone_mode === 'map')
// a run has its time: open then or not now, the store takes its orders (SJ4)
const mustSchedule = computed(() => !!store.value && !store.value.branch.open_now && !runCode)
async function loadStore() {
  store.value = await get<Storefront>(`/stores/${props.slug}?lang=${locale.value}`).catch(() => null)
  if (runCode) { scheduled.value = ''; if (run.value) cart.service = run.value.mode === 'pickup' ? 'pickup' : 'delivery'; return }
  if (scheduled.value && !slots.value.includes(scheduled.value)) scheduled.value = ''
  // Fall back to a service the store actually offers.
  const b = store.value?.branch
  if (b && cart.service === 'delivery' && !b.delivery_enabled) cart.service = 'pickup'
  if (b && cart.service === 'pickup' && !b.pickup_enabled) cart.service = 'delivery'
}
// Delivery or pickup is chosen here, on top of the page, when the store offers both.
const bothServices = computed(() => !!store.value && store.value.branch.delivery_enabled && store.value.branch.pickup_enabled)
async function setService(s: 'delivery' | 'pickup') {
  if (cart.service === s || busy.value) return
  cart.service = s; notice.value = ''
  if (s === 'delivery') await loadAddresses()
  await requote()
}

// A delivery goes to one of the customer's saved addresses. The one used last
// time on this device stays chosen; otherwise the default, or the first this
// store delivers to.
const delivery = computed(() => cart.service === 'delivery')
// a delivery to one of the customer's addresses: not one to a run's place
const toAddress = computed(() => delivery.value && !runDrop.value)
const addresses = ref<Address[]>([])
const address = computed(() => addresses.value.find(a => a.id === cart.addressId && usable(a)) ?? null)
const showSheet = ref(false), startNew = ref(false)
const shopPin = computed(() => { const b = store.value?.branch; return b && b.lat != null && b.lng != null ? { lat: b.lat, lng: b.lng, name: sn(b), country: b.country_code } : null })
function use(a: Address | null) {
  cart.addressId = a?.id ?? null
  // The store page shows the same spot.
  if (a && a.lat != null && a.lng != null) Object.assign(cart, { lat: a.lat, lng: a.lng, placeLabel: a.place_name })
}
async function loadAddresses() {
  if (!toAddress.value) return
  const r = await listAddresses(mapMode.value ? props.slug : undefined).catch(() => null)
  if (!r) return
  addresses.value = sorted(r.addresses)
  // The address chosen in the marketplace comes first, when this store delivers to it.
  if (!address.value) use(addresses.value.find(a => a.id === mallAddressId() && usable(a)) ?? addresses.value.find(usable) ?? null)
  // Nothing saved yet: the first thing to do is to add an address. Where the
  // customer may also pick up, the page is shown first, so that they can say so.
  if (!addresses.value.length && !bothServices.value) { startNew.value = true; showSheet.value = true }
}
// With nothing saved there is no list to show: go straight to the form.
function openSheet() { startNew.value = !addresses.value.length; showSheet.value = true }
function chosen(a: Address) { use(a); showSheet.value = false; void requote() }
function bookChanged(list: Address[]) {
  addresses.value = list
  // the chosen address was deleted, or moved to where the store does not deliver: fall back to another
  if (cart.addressId != null && !address.value) { use(list.find(usable) ?? null); void requote() }
}

// The idempotency key belongs to what is being ordered (the basket and the
// choices on this page), not to one price quote: asking the price again
// after a lost answer, or reloading the page, keeps the key, so the server
// finds the first try instead of making a second order.
const keys = stableKey(keeper('session'), 'order-key:' + props.slug + mode)
const orderPrint = () => ({ service: cart.service, zone: cart.zoneId, address: toAddress.value ? cart.addressId : null, items: gorderId ? [] : quoteItems(), gorder: gorderId,
  when: scheduled.value || null, coupons: couponIds.value, name: toAddress.value ? '' : cart.name, note: cart.note, tags: orderTagIds.value, credit: useCredit.value,
  run: run.value?.id ?? 0, find: runDrop.value ? find.value.trim() : '', friend: friend.value })
// An order request that was never answered may have gone through. Its key
// is kept until that is known.
const pendingName = 'order-pending:' + props.slug + mode
function placed(token: string) {
  clearLines()
  customerMemoryStale()
  keys.done()
  // the order is placed: storage that is off must not stop the page going to it (F01-6)
  keepDrop(pendingName, 'session')
  // a friend pays it: whom to ask is the next thing there
  router.replace(`/o/${token}` + (friend.value ? '?ask=1' : ''))
}
// Before the customer orders anything else: did the unanswered request make
// an order? True when it did (the page goes to that order).
async function confirmPending(sending = ''): Promise<boolean> {
  const key = keepGet(pendingName, 'session')
  // the same request again finds its own order
  if (!key || key === sending) return false
  try {
    const r = await api<{ access_token: string }>('GET', `/stores/${props.slug}/orders/placed`, undefined, { 'Idempotency-Key': key })
    placed(r.access_token)
    return true
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) return false
    throw e
  }
}

function describe(e: unknown): string {
  if (!(e instanceof ApiError)) return String(e)
  // a run's own: closed, full, what it sells, its minimum (runs.ts)
  if (runMod.value && (e.code.startsWith('RUN_') || e.code === 'BELOW_MINIMUM' && run.value && run.value.mode !== 'own')) {
    if (e.code === 'BELOW_MINIMUM') short.value = (e.details?.minimum ?? 0) - (e.details?.subtotal ?? 0)
    return runMod.value.runError(e, cur.value)
  }
  switch (e.code) {
    case 'NETWORK': return t('offline')
    case 'ITEM_UNAVAILABLE': return t('unavailable')
    case 'OUT_OF_ZONE': return mapMode.value ? t('ad.cannot') : t('choose_zone')
    case 'ADDRESS_NOT_FOUND': return t('co.address_gone')
    case 'STORE_CLOSED': return t('closed')
    case 'ONLINE_OFF': return t('sf.look_only_hint')
    case 'STORE_OPENING_SOON': return t('sf.soon_hint')
    case 'SCHEDULE_INVALID': return t('schedule_invalid')
    case 'RELAY_FULL': return e.details?.left ? t('co.e.RELAY_FULL', { n: e.details.left }) : t('co.e.RELAY_FULL_0')
    case 'RELAY_ENDED': case 'RELAY_CHANGED': case 'RELAY_EMPTY': case 'RELAY_NOT_FOUND': case 'GROUP_PERK_MEMBERS': return t('co.e.' + e.code)
    case 'GORDER_TAKING': case 'GORDER_OVER': case 'GORDER_STARTER': case 'GORDER_CLOSED': return t('ug.go.e.' + e.code)
    case 'REQUIRED_MISSING': return t('required_missing_named', { names: ((e.details?.categories ?? []) as { name: string; name_en: string }[]).map(c => mn(c)).join('、') })
    case 'BELOW_MINIMUM': short.value = (e.details?.minimum ?? 0) - (e.details?.subtotal ?? 0); return t('below_min', { amt: money((e.details?.minimum ?? 0) - (e.details?.subtotal ?? 0), quote.value?.currency) })
    // a friend paying it: too many asked today, no time left for one (payFor.ts)
    default: return payMod.value ? payMod.value.payForError(e, cur.value) : e.message
  }
}

// How much is missing to the store's minimum for this address.
const short = ref(0)

// Coupons: the server picks the best ones until the customer chooses.
const couponIds = ref<number[] | null>(null)
const showCoupons = ref(false)
const coupons = computed(() => quote.value?.coupons ?? [])
const choices = computed(() => quote.value?.coupon_choices ?? [])
const couponOff = computed(() => coupons.value.reduce((s, c) => s + c.amount, 0))
function couponsChosen(ids: number[]) { couponIds.value = ids; showCoupons.value = false; void requote() }
// Only the answer to the last question counts, and while it is on its way
// the price on the page is not one to order with.
const turn = latest()
const quoting = ref(false)
async function requote() {
  error.value = ''; short.value = 0
  const mine = turn.next()
  quoting.value = false
  if (!gorderId && cart.lines.length === 0) { router.replace(storePath(props.slug)); return }
  // Without an address there is nothing to price a delivery for yet.
  if (toAddress.value && !address.value) { quote.value = null; return }
  if (mustSchedule.value && !scheduled.value) { quote.value = null; error.value = slots.value.length ? t('pick_time') : t('closed'); return }
  quoting.value = true
  try {
    // an order whose answer was lost is found before anything is priced again
    if (await confirmPending()) return
    const q = await post<Quote>(`/stores/${props.slug}/quotes`, {
      service_type: cart.service,
      zone_id: toAddress.value ? cart.zoneId : null,
      // Stores that locate customers on a map decide the area from the address's pin.
      address_id: toAddress.value ? cart.addressId : null,
      items: gorderId ? [] : quoteItems(),
      // a group order: its lines are read from it
      group_cart: gorderId || undefined,
      scheduled_for: scheduled.value || null,
      // a store's 拼单: the server puts in its way, time, place and fee
      group_run: run.value?.id || undefined,
      // null lets the server choose the coupons that save most
      coupon_ids: couponIds.value,
      // the order keeps the dishes' names in this language
      lang: locale.value,
      // the owner trying an order while the store gets ready (docs/MERCHANT_SIGNUP_DESIGN.md §7.5)
      try: tryToken(props.slug) || undefined,
    })
    if (!mine()) return
    quote.value = q
  } catch (e) {
    if (!mine()) return
    quote.value = null
    error.value = describe(e)
    // The offered times move on; fetch fresh ones when the chosen one is gone.
    if (e instanceof ApiError && (e.code === 'SCHEDULE_INVALID' || e.code === 'STORE_CLOSED')) await loadStore()
    if (e instanceof ApiError && e.code === 'ADDRESS_NOT_FOUND') { use(null); await loadAddresses() }
    // the run closed, or this customer ordered in it meanwhile: its page says so
    if (e instanceof ApiError && (e.code === 'RUN_CLOSED' || e.code === 'RUN_ORDERED' || e.code === 'RUN_NOT_FOUND')) await loadRun()
  } finally { if (mine()) quoting.value = false }
}

// Ordering needs an account: without one, log in first and come back here.
const toLogin = () => router.replace(loginRoute(checkoutPath(props.slug) + (gorderId ? `?gorder=${gorderId}` : runCode ? `?run=${runCode}` : ''), props.slug))
onMounted(async () => {
  if (!(await loadCustomer(true))) { toLogin(); return }
  await loadStore()
  if (!(await loadGOrder())) return
  if (!(await loadRun())) return
  await loadAddresses()
  await requote()
  loaded.value = true
})
const loaded = ref(false)

// ---- what is shown ----
const cur = computed(() => quote.value?.currency ?? store.value?.branch.currency)
// the store's notes for the whole order offered for this way of ordering
// (整单备注); picks no longer offered drop out
const orderNotes = computed(() => (store.value?.order_notes ?? []).filter(n => n.modes.includes(cart.service)))
// 我常写的 (docs/NOTE_MEMORY_DESIGN.md §6.3): the order notes the customer
// wrote before, none of the store's tags offered here
const memOpen = ref(false)
const orderMine = computed(() => memShown(customerMemory.value, 'order', { skip: orderNotes.value.flatMap(n => n.tags.flatMap(x => [x.name, x.name_en, mn(x)])) }))
watch(() => customer.verified, v => { if (v) void loadCustomerMemory() }, { immediate: true })
const orderTagIds = computed(() => {
  const live = new Set(orderNotes.value.flatMap(n => n.tags.map(x => x.id)))
  return cart.noteTags.filter(id => live.has(id))
})
const items = computed(() => new Map((store.value?.categories ?? []).flatMap(c => c.items).map((i): [number, Item] => [i.id, i])))
interface Shown { item_id: number; name: string; rows: ItemRow[]; qty: number; total: number | null; basket: number; gift?: boolean
  // in a group order: who added it
  by?: string }
// a group order: what each of its people would owe the one ordering, as the server worked it out
const split = computed(() => gorderId ? quote.value?.group ?? null : null)
// The dishes as priced by the server; before there is a price (no address
// yet), as the menu has them. Their choices as every page writes them (itemRows.ts).
const lines = computed<Shown[]>(() => {
  if (quote.value) return quote.value.lines.map(l => ({ item_id: l.item_id, name: mn(l), rows: savedRows(l, customerWords(cur.value ?? undefined)),
    qty: l.qty, total: l.line_total, basket: l.basket || 1, gift: l.gift, by: l.who ? split.value?.people[l.who - 1]?.name : undefined }))
  const sent = quoteItems()
  return cart.lines.map((l, i) => {
    const it = items.value.get(l.item_id), unit = linePrice(l, items.value)
    return { item_id: l.item_id, name: it ? mn(it) : '', rows: cartRows(it, l.option_ids, l.note_tags, l.note, cur.value ?? undefined),
      qty: l.qty, total: unit == null ? null : unit * l.qty, basket: sent[i].basket }
  }).filter(l => l.name)
})
const baskets = computed(() => {
  const by = new Map<number, Shown[]>()
  for (const l of lines.value) by.set(l.basket, [...(by.get(l.basket) ?? []), l])
  return [...by.entries()].sort((a, b) => a[0] - b[0]).map(([n, ls]) => ({ n, lines: ls, subtotal: ls.reduce((s, l) => s + (l.total ?? 0), 0) }))
})
const subtotal = computed(() => quote.value?.totals.subtotal ?? lines.value.reduce((s, l) => s + (l.total ?? 0), 0))
const image = (id: number) => items.value.get(id)?.image_url ?? ''
// About how long a delivery to the chosen address takes, when the store has said.
const eta = computed(() => !toAddress.value || !address.value ? null
  : mapMode.value ? address.value.delivery?.eta_minutes ?? null : store.value?.zones.find(z => z.id === cart.zoneId)?.eta_minutes ?? null)
const showSlots = ref(false)
function now() { if (mustSchedule.value || runCode) return; scheduled.value = ''; void requote() }
function later(s: string) { scheduled.value = s; showSlots.value = false; void requote() }
// The button answers even when the order cannot go yet: it leads to what is missing.
function press() {
  if (toAddress.value && !address.value) { openSheet(); return }
  if (mustSchedule.value && !scheduled.value && slots.value.length) { showSlots.value = true; return }
  void submit()
}
const buttonText = computed(() => busy.value ? t('placing') : friend.value && !short.value ? t('dfc.co.go') : short.value > 0 ? t('co.short', { amt: money(short.value, cur.value) }) : t('place_order'))

// What the bottom bar says: how many dishes, and the offer the order earns.
const count = computed(() => lines.value.reduce((n, l) => n + l.qty, 0))
const promoName = computed(() => quote.value?.totals.promotion_discount ? pick(quote.value.totals.promotion_name, quote.value.totals.promotion_name_en) : '')

// The store balance (docs/REFUND_BALANCE_DESIGN.md §5.2): used unless the
// customer says no; what the page showed is sent, so a balance that changed
// meanwhile is shown again before anything is spent.
// a top-up offer, when what the customer holds does not cover the order
// (docs/STORED_VALUE_DESIGN.md §5, Q11)
const stored = ref<StoredOffers | null>(null)
void storeStored(props.slug).then(r => { stored.value = r }).catch(() => null)
const upsell = computed(() => {
  if (!quote.value || (quote.value.store_credit ?? 0) >= quote.value.totals.total) return null
  const tiers = (stored.value?.campaign?.tiers ?? []).filter(x => !x.closed && x.pay + x.bonus + (quote.value?.store_credit ?? 0) >= (quote.value?.totals.total ?? 0))
  return tiers.sort((a, b) => a.pay - b.pay)[0] ?? null
})
const useCredit = ref(true)
// a friend pays all of it, before the store has it: none of it comes from the
// customer's balance and no change is talked of (docs/PAY_FOR_ME_DESIGN.md §4.1)
const askFriend = ref(false)
const payMod = shallowRef<typeof import('../payFor') | null>(null)
const friend = computed(() => askFriend.value && !!quote.value?.friend_pay?.until)
async function pickFriend() { payMod.value ??= await import('../payFor'); askFriend.value = true }
const credit = computed(() => useCredit.value && !friend.value ? quote.value?.credit ?? 0 : 0)
const due = computed(() => quote.value ? quote.value.totals.total - credit.value : subtotal.value)

// what the customer will pay the rider with (docs/CASH_CHANGE_DESIGN.md §5.3, Q12): only
// their word, never in the amount; the round notes of the store's country, not asked
const cashTable = ref<CashRule | null>(null)
watch(() => store.value?.branch.id, async b => { if (b) cashTable.value = await cashRule(b) }, { immediate: true })
const tender = ref<number | null>(null)
const tenderOther = ref(false)
const tenderText = ref('')
const tenderKeys = computed(() => cashKeys(due.value, cashTable.value))
const tenderAsked = computed(() => delivery.value && !payFirst.value && !friend.value && due.value > 0)
const tenderValue = computed(() => !tenderAsked.value ? null : tenderOther.value ? amountMinor(tenderText.value) : tender.value)
// something is written there and it is no amount ("1,000"): it became NaN and
// went out as nothing, with how they want the change (review d70f746 F17+F01-4)
const tenderBad = computed(() => tenderAsked.value && tenderOther.value && tenderText.value.trim() !== '' && tenderValue.value === null)
const tenderShort = computed(() => tenderValue.value != null && tenderValue.value < due.value)
// a note picked before the amount grew no longer covers it: not said any more
watch(due, d => { if (tender.value != null && tender.value < d) tender.value = null })
function pickTender(v: number) { tenderOther.value = false; tender.value = tender.value === v ? null : v }

// the change of that note may go into their balance at the store instead of coming back in cash: all of it, or the
// notes back and the rest stored (docs/CHANGE_TO_BALANCE_DESIGN.md §4.3, LQ14). Offered only where the quote says
// it may; back in cash unless they choose, starting from how they had it the last time (Q2).
const changeRule = computed(() => delivery.value && !payFirst.value && !friend.value ? quote.value?.change ?? null : null)
const change = computed(() => tenderValue.value == null || !changeRule.value ? 0 : Math.max(0, tenderValue.value - doorDue(due.value, changeRule.value)))
const changeWays = computed(() => changeChoices(change.value, changeRule.value))
const changePick = ref<ChangeTo | null>(null)
const changeWay = computed(() => {
  const ok = (to: string | null | undefined) => changeWays.value.find(c => c.to === to && !c.err)
  return ok(changePick.value) ?? ok(changePick.value ? null : changeRule.value?.last) ?? changeWays.value[0] ?? null
})
// said once, the first time they have change stored
const changeFirst = computed(() => !!changeWay.value?.store && (changeRule.value?.last ?? 'cash') === 'cash')

const ready = computed(() => !!quote.value && !quoting.value && customer.verified && (toAddress.value ? !!address.value : cart.name.trim() !== ''))

async function submit() {
  if (!quote.value || busy.value || quoting.value) return
  if (tenderBad.value) { error.value = t('cc.unread'); return }
  if (tenderShort.value) { error.value = t('cc.short', { s: money(due.value, cur.value) }); return }
  busy.value = true
  error.value = ''; notice.value = ''
  const idemKey = keys.for(orderPrint())
  try {
    if (await confirmPending(idemKey)) return
    const r = await post(`/stores/${props.slug}/orders`, {
      // a delivery takes the name and the address from the saved address
      quote_id: quote.value.id, customer_name: toAddress.value ? '' : cart.name, note: cart.note, note_tag_ids: orderTagIds.value,
      // to a run's place: how to find them there (SJ19)
      address_note: runDrop.value ? find.value.trim() : undefined,
      use_credit: credit.value > 0, credit_expected: credit.value > 0 ? credit.value : undefined,
      cash_tender: tenderValue.value ?? undefined, change_to: changeWay.value?.to,
      pay_ask: friend.value ? { note: '' } : undefined,
      came_from: cameFrom() || undefined, came_ai: cameAI() || undefined,
    }, { 'Idempotency-Key': idemKey })
    placed(r.access_token)
  } catch (e) {
    if (e instanceof ApiError && (e.code === 'QUOTE_CHANGED' || e.code === 'QUOTE_EXPIRED' || e.code === 'QUOTE_USED' || e.code === 'CREDIT_CHANGED')) {
      // Show the new amount first; the customer confirms again. Of a run, the
      // run too: its place, time or way changed while they were ordering
      if (runCode && !(await loadRun())) return
      await requote()
      notice.value = t(e.code === 'CREDIT_CHANGED' ? 'co.credit_changed' : 'amount_changed')
    } else if (e instanceof ApiError && apiChangeError(e.code, e.details, cur.value)) {
      // the rule changed since the quote (the store's switch, what they hold): back in cash, and the new rule read
      const why = apiChangeError(e.code, e.details, cur.value)
      changePick.value = 'cash'
      await requote()
      error.value = why
    } else if (e instanceof ApiError && e.code === 'TENDER_SHORT') {
      tender.value = null
      error.value = t('cc.err.TENDER_SHORT', { s: money((e.details as { due?: number } | undefined)?.due ?? due.value, cur.value) })
    } else if (e instanceof ApiError && e.code.startsWith('PAY_ASK_')) {
      // no friend may be asked any more: the ways to pay are read again
      const why = describe(e)
      await requote()
      error.value = why
    } else if (e instanceof ApiError && (e.code === 'RUN_CLOSED' || e.code === 'RUN_ORDERED')) {
      error.value = describe(e)
      await loadRun()
    } else if (e instanceof ApiError && e.code === 'PHONE_NOT_VERIFIED') {
      customer.verified = false
      toLogin()
    } else {
      // No answer, or the server failed half way: the order may exist. The
      // key is kept, so pressing again (also after a reload) finds it.
      if (e instanceof ApiError && (e.code === 'NETWORK' || e.status >= 500)) {
        keepSet(pendingName, idemKey, 'session')
        error.value = t('submit_failed')
      } else error.value = describe(e)
    }
  } finally { busy.value = false }
}
</script>

<template>
  <div class="phone wide co warm" :data-ready="loaded || undefined">
    <header class="co-top">
      <router-link :to="gorderId ? gorderPath : runCode ? `${storePath(slug)}?run=${runCode}` : storePath(slug)" :aria-label="t(gorderId ? 'ug.go.back_to' : 'back_to_menu')" class="co-back">
        <svg class="rtl-flip" viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg></router-link>
      <h1>{{ t('co.title') }}</h1><span></span>
    </header>
    <div class="section two-cols co-body">
      <div class="stack co-main">
      <div v-if="bothServices && !gorderId && !runCode" class="co-seg" role="tablist" data-testid="service-toggle">
        <button type="button" role="tab" :aria-selected="delivery" :class="{ on: delivery }" data-testid="service-delivery" @click="setService('delivery')">{{ t('co.svc_delivery') }}</button>
        <button data-help="co-pickup" type="button" role="tab" :aria-selected="!delivery" :class="{ on: !delivery }" data-testid="service-pickup" @click="setService('pickup')">{{ t('co.svc_pickup') }}</button>
      </div>
      <div v-if="error" class="banner bad co-msg">{{ error }} <button class="btn link" @click="requote">{{ t('retry') }}</button></div>
      <div v-if="notice" class="banner warn co-msg">{{ notice }}</div>

      <!-- where to, and when -->
      <div class="card co-card co-where">
        <div class="co-label">{{ t(delivery ? 'co.deliver_to' : 'co.pickup_at') }}</div>
        <!-- a run's place: where everyone's goes, and who this one is there -->
        <div v-if="runDrop && run" class="co-pick" data-testid="checkout-run-place">
          <div class="co-addr static">
            <svg class="pin" viewBox="0 0 24 24" width="22" height="22" fill="currentColor"><path d="M12 2a7 7 0 0 0-7 7c0 5 7 13 7 13s7-8 7-13a7 7 0 0 0-7-7zm0 9.5A2.5 2.5 0 1 1 12 6.5a2.5 2.5 0 0 1 0 5z" /></svg>
            <span class="grow"><b>{{ run.place_name }}</b><span class="sub" v-if="run.place_line && run.place_line !== run.place_name">{{ run.place_line }}</span></span>
          </div>
          <label class="field" style="margin:10px 0 0"><span>{{ t('rn.co.name') }}</span><input v-model="cart.name" maxlength="80" autocomplete="name" data-testid="co-run-name" /></label>
          <label class="field" style="margin:10px 0 0"><span>{{ t('rn.co.find') }}</span><input v-model="find" maxlength="50" :placeholder="t('rn.co.find_ph')" data-testid="co-run-find" /></label>
        </div>
        <button v-else-if="delivery" type="button" class="co-addr" data-testid="checkout-address" :data-empty="!addresses.length || undefined" @click="openSheet">
          <svg class="pin" viewBox="0 0 24 24" width="22" height="22" fill="currentColor"><path d="M12 2a7 7 0 0 0-7 7c0 5 7 13 7 13s7-8 7-13a7 7 0 0 0-7-7zm0 9.5A2.5 2.5 0 1 1 12 6.5a2.5 2.5 0 0 1 0 5z" /></svg>
          <span class="grow" v-if="address">
            <b><span v-if="address.label" class="tag brand">{{ t('ad.label_' + address.label) }}</span>{{ address.place_name }}</b>
            <span class="sub">{{ address.unit }}<template v-if="address.place_address"> · {{ address.place_address }}</template></span>
            <span class="sub">{{ whoLine(address) }}</span>
          </span>
          <span class="grow ph" v-else>{{ t(addresses.length ? 'ad.choose' : 'co.add_address') }}</span>
          <span class="chev"><svg class="rtl-flip" viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m9 5 7 7-7 7" /></svg></span>
        </button>
        <!-- a store whose customers pick their area by name -->
        <label v-if="toAddress && store && !mapMode && store.zones.length" class="field" style="margin:12px 0 0">
          <span>{{ t('deliver_to') }}</span>
          <select v-model="cart.zoneId" data-testid="checkout-zone" @change="requote">
            <option :value="null">{{ t('choose_zone') }}</option>
            <option v-for="z in store.zones" :key="z.id" :value="z.id">{{ pick(z.name, z.name_en) }} · {{ t('delivery_fee') }} {{ money(z.fee, cur) }}</option>
          </select>
        </label>
        <div v-if="!delivery" class="co-pick" data-testid="checkout-pickup">
          <div class="co-addr static">
            <svg class="pin" viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M4 10v10h16V10M3 4h18l-1 6H4z" /><path d="M10 20v-5h4v5" /></svg>
            <span class="grow"><b>{{ store ? sn(store.branch) : '' }}</b><span class="sub" v-if="store?.branch.address">{{ store.branch.address }}</span></span>
          </div>
          <label class="field" style="margin:10px 0 0"><span>{{ t('co.pickup_name') }}</span><input v-model="cart.name" maxlength="80" autocomplete="name" /></label>
        </div>
        <!-- the run's time, which nobody here changes -->
        <div v-if="run" class="co-run" data-testid="checkout-run">
          <b>{{ t('rn.co.head', { title: runMod?.runTitle(run, tz) ?? '' }) }}</b>
          <small>{{ t('rn.closes', { time: whenText(run.closes_at, tz) }) }} · {{ t('rn.co.locked') }}</small>
          <router-link :to="runPath" class="btn link small" data-testid="checkout-run-page">{{ t('rn.co.back') }}</router-link>
        </div>
        <div v-else class="co-whens">
          <button type="button" class="co-when" :class="{ on: !scheduled && !mustSchedule, off: mustSchedule }" :disabled="mustSchedule" data-testid="when-now" @click="now">
            <svg v-if="delivery" class="ic" viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><circle cx="6" cy="17" r="2.5" /><circle cx="18" cy="17" r="2.5" /><path d="M8.5 17h7M15 6h2l3 8.5M6 14.5V10h6l2 4.5M9 6h3v4" /></svg>
            <svg v-else class="ic" viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M5 8h14l-1.2 11.2a1 1 0 0 1-1 .8H7.2a1 1 0 0 1-1-.8z" /><path d="M9 8V6a3 3 0 0 1 6 0v2" /></svg>
            <span class="txt"><b>{{ t(delivery ? 'co.now_delivery' : 'co.now_pickup') }}</b>
              <small v-if="mustSchedule">{{ t('co.closed_now') }}</small>
              <small v-else-if="toAddress && !address">{{ t('co.need_address') }}</small>
              <small v-else-if="eta" data-testid="eta">{{ t('co.eta', { n: eta }) }}</small></span>
            <svg v-if="!scheduled && !mustSchedule" class="ok" viewBox="0 0 24 24" width="22" height="22"><circle cx="12" cy="12" r="11" fill="currentColor" /><path d="m7 12.5 3.2 3L17 9" fill="none" stroke="#fff" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" /></svg>
          </button>
          <button data-help="co-later" v-if="slots.length" type="button" class="co-when" :class="{ on: !!scheduled }" data-testid="when-later" @click="showSlots = true">
            <svg class="ic" viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><rect x="3.5" y="5" width="17" height="15" rx="2" /><path d="M3.5 10h17M8 3v4M16 3v4M8 14h.01M12 14h.01M16 14h.01" /></svg>
            <span class="txt"><b>{{ t(delivery ? 'co.later_delivery' : 'co.later_pickup') }}</b>
              <small>{{ scheduled ? whenText(scheduled, tz) : t('co.pick_time') }}</small></span>
            <svg v-if="scheduled" class="ok" viewBox="0 0 24 24" width="22" height="22"><circle cx="12" cy="12" r="11" fill="currentColor" /><path d="m7 12.5 3.2 3L17 9" fill="none" stroke="#fff" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" /></svg>
          </button>
        </div>
      </div>

      <div class="card co-card co-note">
        <label class="field" style="margin:0"><span>{{ t('order_note') }}</span><input data-help="co-note" v-model="cart.note" maxlength="300" :placeholder="t('co.note_ph')" data-testid="co-note-in" /></label>
        <NotePicker v-if="orderNotes.length" class="co-ntags" :groups="orderNotes" :model-value="orderTagIds" data-testid="co-order-notes"
          @update:model-value="cart.noteTags = $event" />
        <NoteMemoryChips v-if="customer.verified" v-model="cart.note" class="co-mem" pill manage :label="t('nm.c.mine')" :mine="orderMine" :max="300"
          @manage="memOpen = true" />
      </div>

      <div class="card co-card co-pay">
        <h2>{{ t('pay_method') }}</h2>
        <!-- the store balance first, then what is left in cash (docs/BALANCE_FIRST_DESIGN.md §4.2) -->
        <BalanceRow v-if="quote?.store_credit && !friend" v-model="useCredit" class="co-credit" :balance="quote.store_credit" :bonus="quote.store_credit_bonus ?? 0"
          :chain="quote.credit_chain" :off="quote.credit ?? 0" :currency="cur ?? 'PHP'" />
        <router-link v-if="upsell && !friend" class="co-upsell" :to="offersPath(slug)" data-testid="co-upsell">
          <span class="grow">{{ t('sv.co.upsell', { pay: money(upsell.pay, cur), bonus: money(upsell.bonus, cur) }) }}</span><b>{{ t('sv.c.go') }} ›</b></router-link>
        <!-- paid first (SJ44, SJ45): by transfer on the order's page, unless the balance covers it -->
        <div v-if="payFirst" class="co-paywith" data-testid="co-paywith" data-pay="first">
          <svg class="ic" viewBox="0 0 32 24" width="36" height="27" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="9" y="2" width="14" height="20" rx="2.5" /><path d="M13 6h6M14 18h4" /><path d="m4 12 3-3v2h4v2H7v2z" /></svg>
          <span class="grow"><b>{{ t('rn.co.pay_transfer') }}</b>
            <small>{{ quote && !quoting && credit && due <= 0 ? t('bf.paid_all_pickup') : t('rn.co.pay_transfer_h') }}</small></span>
          <b v-if="quote && !quoting && credit" class="co-rest" data-testid="co-rest">{{ money(Math.max(0, due), cur) }}</b>
          <svg class="ok" viewBox="0 0 24 24" width="22" height="22"><circle cx="12" cy="12" r="11" fill="currentColor" /><path d="m7 12.5 3.2 3L17 9" fill="none" stroke="#fff" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" /></svg>
        </div>
        <p v-if="payFirst" class="co-runpay" data-testid="co-run-pay">{{ t('rn.co.pay_first') }}</p>
        <div v-else class="co-paywith" :class="{ other: friend }" data-testid="co-paywith" @click="askFriend = false">
          <svg class="ic" viewBox="0 0 32 24" width="36" height="27" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"><rect x="2" y="4" width="28" height="16" rx="2" /><circle cx="16" cy="12" r="3.5" /><path d="M6 8v8M26 8v8" /></svg>
          <span class="grow"><b>{{ t(delivery ? 'co.cod' : 'pay_at_pickup') }}</b>
            <small>{{ quote && !quoting && credit && due <= 0 ? t(delivery ? 'bf.paid_all_cod' : 'bf.paid_all_pickup') : t('co.pay_cash') }}</small></span>
          <b v-if="quote && !quoting && credit" class="co-rest" data-testid="co-rest">{{ money(Math.max(0, due), cur) }}</b>
          <button v-if="friend" type="button" role="radio" aria-checked="false" class="co-radio" :aria-label="t(delivery ? 'co.cod' : 'pay_at_pickup')" data-testid="co-self" @click.stop="askFriend = false"></button>
          <svg v-else class="ok" viewBox="0 0 24 24" width="22" height="22"><circle cx="12" cy="12" r="11" fill="currentColor" /><path d="m7 12.5 3.2 3L17 9" fill="none" stroke="#fff" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" /></svg>
        </div>
        <div v-if="tenderAsked && quote && !quoting" class="co-tender" data-testid="co-tender">
          <div><b>{{ t('cc.tender') }}</b> <small>{{ t('cc.tender_hint') }}</small></div>
          <div class="co-tchips">
            <button type="button" :class="{ on: !tenderOther && tender === due }" data-testid="co-tender-exact" @click="pickTender(due)">{{ t('cc.exact', { s: money(due, cur) }) }}</button>
            <button v-for="v in tenderKeys" :key="v" type="button" :class="{ on: !tenderOther && tender === v }" data-testid="co-tender-key" @click="pickTender(v)">{{ money(v, cur) }}</button>
            <button type="button" :class="{ on: tenderOther }" data-testid="co-tender-other" @click="tenderOther = !tenderOther; tender = null">{{ t('cc.other') }}</button>
          </div>
          <input v-if="tenderOther" v-model="tenderText" class="co-tin" inputmode="decimal" :placeholder="t('cc.other_ph', { s: money(due, cur) })" data-testid="co-tender-input" />
          <small v-if="tenderBad" class="co-tshort" data-testid="co-tender-bad">{{ t('cc.unread') }}</small>
          <small v-if="tenderShort" class="co-tshort" data-testid="co-tender-short">{{ t('cc.short', { s: money(due, cur) }) }}</small>
        </div>
        <div v-if="delivery && quote && !quoting && changeWays.length && changeWay" class="co-change" data-testid="co-change" :data-change="change">
          <b>{{ t('zl.ask', { s: money(change, cur) }) }}</b>
          <label v-for="c in changeWays" :key="c.to" class="co-cway" :class="{ on: changeWay.to === c.to, off: !!c.err }" :data-testid="'co-change-' + c.to">
            <input type="radio" name="change_to" :value="c.to" :checked="changeWay.to === c.to" :disabled="!!c.err" @change="changePick = c.to" />
            <span><b>{{ wayText(c.to, change, changeRule, cur) }}</b><small v-if="c.err" data-testid="co-change-why">{{ planError(c, cur) }}</small>
              <small v-else-if="c.to === 'credit'">{{ t('zl.credit_sub') }}</small></span>
          </label>
          <small>{{ quote.credit_chain ? t('zl.hint_chain', { chain: quote.credit_chain.name, n: quote.credit_chain.stores }) : t('zl.hint', { store: store ? sn(store.branch) : '' }) }}
            <template v-if="changeFirst">{{ t('zl.first') }}</template></small>
          <small v-if="changeWay.store" class="co-csum" data-testid="co-change-sum">{{ t('zl.sum', { g: money(tenderValue ?? 0, cur), s: money(changeWay.store, cur) }) }}</small>
        </div>
        <CheckoutFriend v-if="quote?.friend_pay && !payFirst" :offer="quote.friend_pay" :on="friend" :tz="tz" :credit="!!quote.store_credit" @pick="pickFriend" />
        <div class="co-row co-acct" v-if="customer.verified" data-testid="account-phone"><span>{{ t('co.account') }}</span><span>{{ prettyPhone(customer.phone) }}</span></div>
      </div>
      </div>

      <aside class="stack side co-side">
      <!-- the order -->
      <div class="card co-card co-order" v-if="store">
        <div class="co-shop">
          <span class="logo"><img v-small="44" v-if="store.logo" :src="store.logo" alt="" />
            <svg v-else viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M3 11h18a9 9 0 0 1-18 0zM8 7c0-1 1-1.5 1-2.5M12 7c0-1 1-1.5 1-2.5M16 7c0-1 1-1.5 1-2.5" /></svg></span>
          <b class="clamp1">{{ sn(store.branch) }}</b><span class="co-tag">{{ t(delivery ? 'co.by_store' : 'pickup') }}</span></div>
        <div v-for="b in baskets" :key="b.n" class="co-basket">
          <div v-if="baskets.length > 1" class="co-bhead">🧺 {{ t('co.basket', { n: b.n }) }}</div>
          <div v-for="(l, i) in b.lines" :key="i" class="co-line">
            <img v-small="60" v-if="image(l.item_id)" :src="image(l.item_id)" alt="" class="co-thumb" loading="lazy" />
            <span v-else class="co-thumb none">{{ l.name.slice(0, 1) }}</span>
            <div class="grow">
              <div class="co-nrow"><span class="n clamp2"><span v-if="l.gift" class="gift-tag" data-testid="gift-tag">{{ t('gf.tag') }}</span>{{ l.name }}</span><b class="price" v-if="l.total != null">{{ money(l.total, cur) }}</b></div>
              <ItemRows :rows="l.rows" tid="co" />
              <div class="qty">×{{ l.qty }}<span v-if="l.by" class="co-by" data-testid="co-line-by">{{ l.by }}</span></div>
            </div>
          </div>
          <div v-if="baskets.length > 1" class="co-row"><span>{{ t('co.basket_subtotal') }}</span><b>{{ money(b.subtotal, cur) }}</b></div>
        </div>
        <div class="co-fees totals">
          <div class="co-row"><span>{{ t('subtotal') }}</span><span>{{ money(subtotal, cur) }}</span></div>
          <div class="co-row" v-if="quote?.totals.packaging_fee"><span>{{ t('packaging_fee') }}</span><span>{{ money(quote.totals.packaging_fee, cur) }}</span></div>
          <div class="co-row" v-if="delivery"><span>{{ t('delivery_fee') }}</span>
            <span v-if="quote" data-testid="delivery-fee">{{ money(quote.totals.delivery_fee, cur) }}</span><span v-else class="muted">{{ t('co.fee_later') }}</span></div>
          <template v-if="quote">
            <div class="co-row" v-if="quote.totals.service_charge"><span>{{ t('service_charge') }}</span><span>{{ money(quote.totals.service_charge, cur) }}</span></div>
            <div class="co-row" v-if="quote.totals.tax_amount && !quote.totals.tax_inclusive"><span>{{ t('tax') }} {{ quote.totals.tax_rate_bp / 100 }}%</span><span>{{ money(quote.totals.tax_amount, cur) }}</span></div>
            <div v-for="d in quote.dish_discounts ?? []" :key="'d' + d.promotion_id" class="co-row disc hl" data-testid="dish-line">
              <span>{{ pick(d.name, d.name_en) || t('cp.kind.dish_promotion') }}</span><span>−{{ money(d.amount, cur) }}</span></div>
            <div class="co-row disc hl" v-if="quote.totals.promotion_discount" data-testid="promo-line"><span>{{ promoName || t('discount') }}</span><span>−{{ money(quote.totals.promotion_discount, cur) }}</span></div>
            <button data-help="co-coupons" v-if="choices.length" type="button" class="co-coupons" data-testid="coupon-row" @click="showCoupons = true">
              <span>{{ t('cp.coupons') }} <small>{{ coupons.length ? t('cp.picked', { n: coupons.length }) : choices.some(c => c.usable) ? t('cp.none_picked') : t('cp.none_usable', { n: choices.length }) }}</small></span>
              <span><b v-if="couponOff">{{ t('cp.saves', { amt: money(couponOff, cur) }) }}</b> <span class="rtl-flip">›</span></span>
            </button>
            <div v-for="c in coupons" :key="c.id" class="co-row disc hl" :class="{ plat: c.funded_by === 'platform' }" data-testid="coupon-line">
              <span><i class="ic" :class="c.kind">{{ kindBadge(c.kind) }}</i>{{ discountLabel({ ...c, coupon_id: c.id }) }}</span><span>−{{ money(c.amount, cur) }}</span></div>
            <div class="co-row" v-if="quote.totals.discount && (coupons.length || quote.dish_discounts?.length || !quote.totals.promotion_discount)"><span>{{ t('cp.total_off') }}</span><span class="off">−{{ money(quote.totals.discount, cur) }}</span></div>
            <div class="co-row sum"><b>{{ t('total') }}</b><b class="due">{{ money(quote.totals.total, cur) }}</b></div>
            <template v-if="credit">
              <div class="co-row disc hl" data-testid="credit-line"><span>{{ t('co.credit_line') }}</span><span>−{{ money(credit, cur) }}</span></div>
              <div class="co-row sum"><b>{{ t(payFirst ? 'rn.co.due' : delivery ? 'co.due_cod' : 'co.due_pickup') }}</b><b class="due" data-testid="checkout-due">{{ money(due, cur) }}</b></div>
            </template>
            <div class="small muted" v-if="quote.totals.platform_subsidy">{{ t('cp.platform_note') }}</div>
            <div class="co-row small muted" v-if="quote.totals.tax_amount && quote.totals.tax_inclusive"><span>{{ t('tax_included') }} {{ quote.totals.tax_rate_bp / 100 }}%</span><span>{{ money(quote.totals.tax_amount, cur) }}</span></div>
          </template>
        </div>
      </div>

      <!-- a group order: what each person would owe the one ordering -->
      <div v-if="gorderId && gorder" class="card co-card co-split" data-testid="co-split">
        <div class="co-label" data-testid="co-split-from">{{ gorder.group_name ? t('ug.go.co_from', { group: gorder.group_name, n: split?.people.length ?? gorder.people })
          : t('ug.go.co_alone', { n: split?.people.length ?? gorder.people }) }}</div>
        <!-- a treat (docs/MERCHANT_GROUP_ORDER_DESIGN.md FX10, HD8): what each one's part comes to, which nobody owes -->
        <template v-if="gorder.treat">
          <h2>{{ t('ug.go.co_treat') }}</h2>
          <template v-if="split && !quoting">
            <div v-for="(p, i) in split.people" :key="i" class="co-row co-who" data-testid="co-split-row">
              <span><b>{{ p.starter ? t('ug.go.co_you') : p.name }}</b></span>
              <b class="price" data-testid="co-split-spent">{{ t('ug.go.spent', { amt: money(p.spent ?? 0, cur) }) }}</b>
            </div>
          </template>
          <p class="sub">{{ t('ug.go.co_treat_hint') }}</p>
        </template>
        <template v-else>
          <h2>{{ t('ug.go.co_title') }}</h2>
          <template v-if="split && !quoting">
            <div v-for="(p, i) in split.people" :key="i" class="co-row co-who" data-testid="co-split-row">
              <span><b>{{ p.starter ? t('ug.go.co_you') : p.name }}</b><small>{{ t('ug.go.split', { goods: money(p.goods, cur), share: money(p.share, cur) }) }}</small></span>
              <b class="price" data-testid="co-split-due">{{ money(p.due, cur) }}</b>
            </div>
            <p class="sub">{{ t('ug.go.split_hint') }}</p>
          </template>
          <p class="sub">{{ t('ug.go.co_hint') }}</p>
        </template>
      </div>

      <!-- the bar: the basket, what is due and saved, and the button -->
      <div class="bottombar inline co-barwrap"><div>
        <div class="co-bar">
          <span class="bag" aria-hidden="true">
            <svg viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M3.5 9.5h17l-1.7 9.3a1.6 1.6 0 0 1-1.6 1.3H6.8a1.6 1.6 0 0 1-1.6-1.3z" /><path d="m8.5 9.5 3-5.5M15.5 9.5l-3-5.5M9.5 13.5v3M14.5 13.5v3" /></svg>
            <span v-if="count" class="n">{{ count }}</span>
          </span>
          <div class="amt" data-testid="checkout-total">
            <div class="line1"><b>{{ money(due, cur) }}</b>
              <span v-if="quote?.totals.discount" class="got">{{ t('co.saved', { amt: money(quote.totals.discount, cur) }) }}</span></div>
            <div class="hint" v-if="promoName">{{ t('sf.got_promo', { name: promoName }) }}</div>
            <div class="hint" v-else-if="!quote && toAddress">{{ t('co.no_fee_yet') }}</div>
          </div>
          <button class="btn primary go" :class="{ off: !ready }" :disabled="busy || (!ready && !(toAddress && !address) && !(mustSchedule && !scheduled && slots.length > 0))" data-testid="place-order" @click="press">{{ buttonText }}</button>
        </div>
      </div></div>
      </aside>
    </div>

    <AddressSheet v-if="showSheet" :slug="mapMode ? slug : undefined" :currency="store?.branch.currency" :selected="cart.addressId" :shop="shopPin" :country="store?.branch.country_code" :fields="store?.branch.contact_fields" :start-new="startNew"
      @select="chosen" @changed="bookChanged" @close="showSheet = false" />
    <CouponSheet v-if="showCoupons && quote" :choices="choices" :currency="cur ?? 'PHP'" @done="couponsChosen" @close="showCoupons = false" />
    <CustomerMemoryManage v-if="memOpen" :fields="['order', 'item']" @close="memOpen = false" />
    <div v-if="showSlots" class="sheet-mask" data-testid="slot-sheet" @click.self="showSlots = false">
      <div class="sheet">
        <div class="sheet-head row between"><b>{{ t(delivery ? 'co.later_delivery' : 'co.later_pickup') }}</b><button class="btn link" @click="showSlots = false">{{ t('close') }}</button></div>
        <div class="sheet-body co-slots">
          <button v-for="s in slots" :key="s" type="button" :class="{ on: scheduled === s }" data-testid="slot" @click="later(s)">{{ whenText(s, tz) }}</button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
/* The customer's warm look: a red bar with the 七宝纹 pattern, cream cards and gold highlights.
   Type: body 14, secondary 12, card titles 15, the bar 17, amounts 17–22. */
.co { --soft-red: #f9e4dc; font-size: 14px; }
.co-top { position: sticky; top: 0; z-index: 25; display: grid; grid-template-columns: 48px 1fr 48px; align-items: center; height: 52px; background: var(--red-bg); color: #fff; }
.co-top h1 { margin: 0; text-align: center; font-size: 17px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.co-back { height: 52px; display: grid; place-items: center; color: #fff; }
.co-body { padding: 10px 12px; }
.co-card { border: 0; border-radius: 12px; padding: 12px 14px; background: var(--paper); box-shadow: 0 3px 12px rgba(90, 40, 15, .08); }
.co-card h2 { margin: 0 0 8px; font-size: 15px; font-weight: 600; }
.co .sub { color: var(--muted); font-size: 12px; line-height: 1.45; }
.co .clamp1 { min-width: 0; }

/* phone: one column in the order of the picture — service, where, the order, note, payment */
@media (max-width: 899px) {
  .co-body { display: flex; flex-direction: column; gap: 10px; }
  .co-main, .co-side { display: contents; }
  .co-body .co-main > *, .co-body .co-side > * { margin-top: 0; }
  .co-seg { order: 1; } .co-msg { order: 2; } .co-where { order: 3; } .co-order { order: 4; } .co-split { order: 4; } .co-note { order: 5; } .co-pay { order: 6; }
  .co { padding-bottom: calc(96px + env(safe-area-inset-bottom)); }
}

.co-seg { display: flex; background: var(--paper); border: 1px solid var(--line); border-radius: 12px; padding: 3px; gap: 3px; }
.co-seg button { flex: 1; min-width: 0; border: 0; background: none; border-radius: 9px; padding: 9px 8px; font: inherit; font-size: 15px; font-weight: 600; color: var(--ink); cursor: pointer; }
.co-seg button.on { background: var(--red); color: #fff; }

.co-label { color: var(--muted); font-size: 12px; margin-bottom: 6px; }
.co-addr { display: flex; align-items: center; gap: 10px; width: 100%; text-align: start; border: 0; background: none; padding: 0 0 12px; cursor: pointer; font: inherit; color: inherit; }
.co-addr.static { cursor: default; padding: 0; }
.co-addr .pin { flex: none; color: var(--red); align-self: flex-start; margin-top: 1px; }
.co-addr .grow { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 2px; }
.co-addr b { font-size: 16px; font-weight: 600; } .co-addr .tag { margin-inline-end: 6px; font-weight: 400; vertical-align: 2px; }
.co-addr .ph { color: var(--red); font-weight: 600; font-size: 16px; padding: 2px 0; }
.co-addr .chev { color: #a9998a; flex: none; display: grid; }
.co-pick { padding-bottom: 12px; }
.co-whens { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; padding-top: 12px; border-top: 1px solid var(--line); }
.co-whens > :only-child { grid-column: 1 / -1; }
.co-when { display: flex; align-items: center; gap: 6px; min-width: 0; min-height: 44px; padding: 5px 9px; border: 1px solid var(--line); border-radius: 10px; background: #fff; font: inherit; color: inherit; cursor: pointer; text-align: start; }
.co-when .ic { flex: none; width: 19px; height: 19px; color: var(--red); }
.co-when .txt { flex: 1; min-width: 0; display: flex; flex-direction: column; }
.co-when b { font-size: 13px; font-weight: 600; line-height: 1.3; }
.co-when small { color: var(--muted); font-size: 11px; line-height: 1.3; }
.co-when .ok { flex: none; width: 17px; height: 17px; color: var(--red); }
.co-when.on { border: 1.5px solid var(--red); background: var(--gold-soft); }
.co-when.on small { color: var(--red); }
.co-when.off { background: #f3eee7; color: #a9998a; cursor: default; } .co-when.off .ic { color: #b5a998; }

.co-shop { display: flex; align-items: center; gap: 10px; padding-bottom: 10px; }
.co-shop .logo { flex: none; width: 36px; height: 36px; border-radius: 50%; overflow: hidden; background: var(--red); color: #fff; display: grid; place-items: center; }
.co-shop .logo img { width: 100%; height: 100%; object-fit: cover; }
.co-shop b { flex: 1; font-size: 16px; font-weight: 600; }
.co-tag { flex: none; border: 1px solid #cdb48a; color: #7a5a2a; background: #fbf3e3; border-radius: 6px; font-size: 11px; padding: 1px 7px; white-space: nowrap; }
.co-basket { padding: 2px 0; }
/* several baskets: a line between one and the next */
.co-basket + .co-basket { margin-top: 8px; padding-top: 10px; border-top: 1px solid var(--line); }
.co-bhead { color: var(--muted); font-size: 12px; margin: 6px 0; }
.co-line { display: flex; gap: 12px; align-items: flex-start; margin-bottom: 10px; }
.co-line .grow { flex: 1; min-width: 0; } .co-line .n { font-size: 15px; font-weight: 600; }
.co-nrow { display: flex; justify-content: space-between; align-items: flex-start; gap: 8px; }
.co-line .qty { color: var(--muted); font-size: 13px; margin-top: 3px; }
.co-by { margin-inline-start: 8px; padding: 1px 7px; border-radius: 9px; background: var(--gold-soft); color: var(--ink); font-size: 12px; }
.co-split h2 { margin-bottom: 4px; }
.co-who { align-items: center; } .co-who > span { display: grid; min-width: 0; } .co-who small { color: var(--muted); font-size: 12px; }
.co-split p.sub { margin: 8px 0 0; }
.co-line .price { flex: none; min-width: 56px; text-align: end; font-size: 15px; font-weight: 700; font-variant-numeric: tabular-nums; }
.co-thumb { width: 64px; height: 56px; border-radius: 8px; object-fit: cover; flex: none; }
.co-thumb.none { display: grid; place-items: center; background: var(--gold-soft); color: var(--red); font-size: 20px; font-weight: 600; }
.co-row { display: flex; justify-content: space-between; align-items: center; gap: 10px; padding: 4px 0; }
.co-row > span:last-child, .co-row > b:last-child { flex: none; font-variant-numeric: tabular-nums; }
.co-fees { padding: 8px 0 0; border-top: 1px solid var(--line); }
.co-fees .hl { background: var(--gold-soft); color: var(--red); border-radius: 6px; padding: 4px 8px; margin: 2px -4px; }
.co-fees .ic { display: inline-grid; place-items: center; min-width: 20px; padding: 0 4px; height: 18px; white-space: nowrap; border-radius: 4px; background: var(--red); color: #fff; font-size: 11px; font-style: normal; margin-inline-end: 6px; }
.co-fees .ic.store_delivery { background: #b8792a; } .co-fees .ic.platform_free { background: #6d28d9; }
.co-fees .disc.plat span:last-child { color: #6d28d9; }
.co-fees .off { color: var(--red); }
.co-coupons { display: flex; justify-content: space-between; align-items: center; gap: 8px; width: 100%; margin: 4px 0; padding: 8px 12px; border: 1px solid var(--red); background: #fff; border-radius: 10px; font: inherit; color: inherit; cursor: pointer; text-align: start; }
.co-coupons small { color: var(--muted); margin-inline-start: 4px; } .co-coupons b { color: var(--red); }
.co-fees .sum { border-top: 1px solid var(--line); margin-top: 6px; padding-top: 10px; }
.co-fees .sum b:first-child { font-size: 15px; font-weight: 600; }
.co-fees .sum .due { color: var(--red); font-size: 22px; font-weight: 700; }

.co-note .field > span { font-size: 15px; font-weight: 600; color: var(--ink); }
.co-note input { background: #fff; }
.co-ntags { margin-top: 10px; }
.co-mem { margin-top: 10px; }
.co-paywith { display: flex; align-items: center; gap: 12px; }
.co-upsell { display: flex; align-items: center; gap: 10px; margin-top: 10px; padding: 9px 12px; border-radius: 10px; background: #fff1d6; border: 1px dashed #e3b766;
  color: #7a3e00; font-size: 13px; text-decoration: none; }
.co-upsell b { color: var(--red); white-space: nowrap; }
.co-tender { margin-top: 12px; display: flex; flex-direction: column; gap: 8px; }
.co-tender small { color: var(--muted); }
.co-tchips { display: flex; flex-wrap: wrap; gap: 8px; }
.co-tchips button { padding: 6px 12px; border: 1px solid var(--red); border-radius: 999px; background: #fff; color: var(--red); font-size: 13px; cursor: pointer; }
.co-tchips button.on { background: var(--red); color: #fff; }
.co-tin { padding: 8px 10px; border: 1px solid #e3d6c6; border-radius: 10px; font-size: 14px; }
.co-tender .co-tshort { color: var(--red); }
.co-change { margin-top: 12px; display: flex; flex-direction: column; gap: 6px; }
.co-change small { color: var(--muted); }
.co-cway { display: flex; align-items: flex-start; gap: 8px; padding: 9px 11px; border: 1px solid #e3d6c6; border-radius: 10px; background: #fff; cursor: pointer; font-size: 14px; }
.co-cway.on { border-color: var(--red); background: #fdf3ee; }
.co-cway.off { opacity: .6; cursor: default; }
.co-cway input { margin-top: 3px; accent-color: var(--red); }
.co-cway span { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
.co-cway b { font-weight: 600; }
.co-change .co-csum { color: var(--red); font-weight: 600; }
.co-credit { margin: 4px 0 10px; }
.co-paywith .co-rest { color: var(--ink, #222); white-space: nowrap; }
.co-paywith .ic { flex: none; color: var(--red); }
.co-paywith .grow { flex: 1; min-width: 0; display: flex; flex-direction: column; }
.co-paywith b { font-size: 15px; font-weight: 600; } .co-paywith small { color: var(--muted); font-size: 12px; }
.co-paywith .ok { flex: none; color: var(--red); }
.co-paywith.other { cursor: pointer; }
.co-radio { flex: none; width: 20px; height: 20px; border: 1.5px solid #cdbda8; border-radius: 50%; background: #fff; margin: 1px; padding: 0; cursor: pointer; }
.co-acct { margin-top: 8px; padding-top: 8px; border-top: 1px solid var(--line); color: var(--muted); font-size: 12px; }

/* the bar: a white card like the menu's cart bar */
.co .co-barwrap > div { background: none; border-top: 0; padding: 0 12px calc(10px + env(safe-area-inset-bottom)); }
.co-bar { display: flex; align-items: center; gap: 12px; min-height: 64px; padding: 8px; background: #fff; border-radius: 14px; box-shadow: 0 4px 18px rgba(59, 31, 20, .16); }
.bag { position: relative; flex: none; width: 48px; height: 48px; border-radius: 12px; background: var(--gold-soft); color: var(--red); display: grid; place-items: center; }
.bag .n { position: absolute; top: -7px; inset-inline-end: -9px; min-width: 22px; height: 20px; padding: 0 6px; border-radius: 999px; background: var(--red); color: #fff; font-size: 12px; font-weight: 700; line-height: 20px; text-align: center; border: 2px solid #fff; box-sizing: content-box; }
.co-bar .amt { flex: 1; min-width: 0; }
.co-bar .line1 { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; min-width: 0; }
.co-bar .line1 b { font-size: 20px; font-weight: 700; line-height: 1.2; font-variant-numeric: tabular-nums; }
.co-bar .got { font-size: 11px; line-height: 18px; padding: 0 6px; border-radius: 4px; background: var(--gold-soft); color: var(--red); font-weight: 600; white-space: nowrap; }
.co-bar .hint { color: var(--muted); font-size: 12px; line-height: 1.4; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; margin-top: 1px; }
.co-bar .go { flex: none; min-height: 46px; min-width: 96px; max-width: 45%; padding: 6px 16px; border-radius: 10px; font-size: 16px; font-weight: 700; background: var(--red); border-color: var(--red); color: #fff; }
.co-bar .go.off { background: #d9cfc3; border-color: #d9cfc3; color: #fff; opacity: 1; }

.co-slots { display: grid; gap: 8px; }
.co-run { margin-top: 12px; display: grid; gap: 2px; justify-items: start; border: 1.5px solid var(--red); background: var(--gold-soft); border-radius: 12px; padding: 10px 12px; }
.co-run b { color: var(--red); }
.co-run small { color: var(--muted); }
.co-runpay { margin: 10px 0 0; padding: 9px 12px; border-radius: 10px; background: var(--gold-soft); color: #6b4a00; font-size: 13px; line-height: 1.5; }
.co-slots button { padding: 12px 14px; border: 1px solid var(--line); border-radius: 10px; background: #fff; font: inherit; text-align: start; cursor: pointer; }
.co-slots button.on { border: 1.5px solid var(--red); background: var(--gold-soft); color: var(--red); font-weight: 600; }

/* iPad and computer: the page between gutters; from 900 the order and the bar sit on the right */
@media (min-width: 768px) {
  .co.phone.wide > .co-body { padding: 16px var(--gut) 24px; }
  .co-top { height: 56px; }
  .co .bottombar.co-barwrap { background: none; border-top: 0; }
  .co .co-barwrap > div { max-width: 760px; }
}
@media (min-width: 900px) {
  .co-side { top: 72px; }
  .co-body .co-main > * + *, .co-body .co-side > * + * { margin-top: 10px; }
  .co .co-barwrap > div { padding: 0; }
  .co-bar { box-shadow: 0 3px 12px rgba(90, 40, 15, .1); }
}
@media (min-width: 1600px) { .co .co-body { grid-template-columns: minmax(0, 1fr) 460px; gap: 24px; } }
/* the way back stands over the page's edge, not the window's (docs/PAGE_WIDTH.md); 18: the arrow's place in its button */
@media (min-width: 1280px) { .co-top { padding-inline: calc(var(--gut) - 18px); } }
</style>

<script setup lang="ts">
// A table's page (docs/STORE_THEME_DESIGN.md §6.4): a phone that scanned the
// table code (/t/:code) or a tablet paired with the table (/ipad); both add
// to the same bill. The shell keeps the sitting (pairing, the table not open
// yet or closed, the live updates), the round being put together and its
// sending to the kitchen, and the bill; the store's template for the qr or
// ipad channel draws the goods through the SDK, with the classic one to fall
// back on (§9), as on the store page (StoreShell.vue). /t/preview/:slug is
// the owner's preview of a look (?preview=, docs/STORE_THEME_DESIGN.md §7.2):
// a made-up table that sends nothing to the kitchen.
import './signup/signupStrings'
import './themes/previewStrings'
import LangButton from './LangButton.vue'
import { computed, onUnmounted, provide, reactive, ref, watch, type Ref } from 'vue'
import { useRoute } from 'vue-router'
import { ApiError, get, newKey, post } from '../api'
import { locale, sn, t } from '../i18n'
import '../checkout'
import { useLive } from '../live'
import { cart as deliveryCart, linePrice, type CartLine } from '../cart'
import { cartSums } from '../cartSums'
import { keepGet, keepSet } from '../keep'
import { hasChoices } from '../notes'
import type { BatchLine, Bill, Item, Order, Storefront, StoreTheme, TableAccess, TableCredit } from '../types'
import { loadCustomer } from '../customer'
import { customerMemoryStale } from '../customerMemory'
import { themeVars } from '../theme'
import { SHELL, active, type ShellApi, type ShellParcel, type ShellTable, type ShellUi } from '../themes/sdk/shell'
import { CLASSIC } from '../themes/registry'
import { pickTheme } from '../themes/pick'
import { endTheme, openTheme, themeAdded, themeCheckout, themeDrawn } from '../themes/stats'
import { editorBridge } from './themes/bridge'

const props = defineProps<{ code?: string; previewSlug?: string; previewChannel?: 'qr' | 'ipad' }>()
const previewing = !!props.previewSlug
const route = useRoute()
const previewTok = previewing && typeof route.query.preview === 'string' ? route.query.preview : ''
const ipad = previewing ? props.previewChannel === 'ipad' : !props.code
// the table's QR menu and the tablet each have their own look (docs/STORE_THEME_DESIGN.md Q6)
const channel = ipad ? 'ipad' : 'qr'
const via = ipad ? '?via=device' : ''
// a phone signed in gets the notes it wrote before (常用备注, Q5); a tablet is nobody's
if (!ipad && !previewing) void loadCustomer()

type Phase = 'loading' | 'ready' | 'idle' | 'not_open' | 'closed' | 'bad_code' | 'pair' | 'offline' | 'soon' | 'scan_off'
const phase = ref<Phase>('loading')
const access = ref<TableAccess | null>(null)
const bill = ref<Bill | null>(null)
// the store balance of the guest signed in on this phone (null on a tablet,
// docs/BALANCE_FIRST_DESIGN.md §4.4)
const credit = ref<TableCredit | null>(null)
const store = ref<Storefront | null>(null)
const view = ref<'menu' | 'bill'>('menu')
const busy = ref(false)
const error = ref('')
const notice = ref('')
let storeAt = 0
// the menu comes in the guest's language: read it again when that changes
watch(locale, () => { storeAt = 0 })
let entered = false // a phone exchanges its table code once per sitting

function setPhase(e: unknown) {
  const code = e instanceof ApiError ? e.code : ''
  if (code === 'TABLE_NOT_OPEN') phase.value = 'not_open'
  else if (code === 'TABLE_SESSION_CLOSED') { phase.value = entered || bill.value ? 'closed' : 'not_open'; bill.value = null }
  else if (code === 'DEVICE_NOT_PAIRED') phase.value = 'pair'
  else if (code === 'NOT_FOUND') phase.value = 'bad_code'
  else if (code === 'SCAN_OFF') phase.value = 'scan_off' // 扫码下单 off (docs/MERCHANT_FEATURES_DESIGN.md §22.2): the staff take the order
  else if (code === 'STORE_OPENING_SOON') phase.value = 'soon' // docs/MERCHANT_SIGNUP_DESIGN.md §6.1
  else if (phase.value === 'loading') phase.value = 'offline'
}

const storeUrl = (slug: string) => `/stores/${slug}?service=dine_in&channel=${channel}&lang=${locale.value}` +
  (previewTok ? `&preview=${encodeURIComponent(previewTok)}` : '')

// the owner's preview: the store with the look being made, at a table of two
// with nothing sent yet; read once, the editor sends its changes (onLook)
async function preview() {
  if (!store.value) {
    const s = await get<Storefront>(storeUrl(props.previewSlug!))
    if (s.preview === 'on' && liveLook) s.theme = liveLook
    store.value = s
    if (s.preview === 'on' && window.parent !== window) window.parent.postMessage({ type: 'hm:ready' }, location.origin)
  }
  access.value = { slug: props.previewSlug!, store_name: sn(store.value.branch), table_name: t('tm.pv.table'), mode: channel }
  bill.value ??= { session_id: 0, table_id: 0, table_name: t('tm.pv.table'), status: 'open', guests: 2, opened_at: new Date().toISOString(), closed_at: null,
    order: { items: [], currency: store.value.branch.currency } as unknown as Order, tags: [], moved_from: '', area: '', seats: 4 }
  phase.value = 'ready'
}
let liveLook: StoreTheme | null = null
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

async function refresh() {
  if (previewing) { try { await preview() } catch (e) { setPhase(e); throw e } return }
  try {
    if (!ipad && !entered) {
      if (phase.value === 'closed') return // the next sitting needs a deliberate re-entry
      await post('/table-sessions/exchange', { code: props.code })
      entered = true
    }
    const r = await get<{ access: TableAccess; bill: Bill | null; credit?: TableCredit | null }>('/table-sessions/current' + via)
    access.value = r.access
    credit.value = r.credit ?? null
    if (r.bill?.session_id !== bill.value?.session_id) { view.value = 'menu'; notice.value = ''; error.value = '' } // a new sitting
    if (!bill.value || !r.bill || r.bill.session_id !== bill.value.session_id || r.bill.order.version >= bill.value.order.version) bill.value = r.bill
    document.title = `${r.access.store_name} · ${r.access.table_name}`
    // Re-read the menu now and then: sold-out marks and the published template can change mid-meal.
    if (!store.value || phase.value !== 'ready' || Date.now() - storeAt > (ipad ? 20000 : 60000)) {
      store.value = await get<Storefront>(storeUrl(r.access.slug)); storeAt = Date.now()
    }
    phase.value = r.bill ? 'ready' : 'idle'
    if (!live.online.value) live.reconnect() // the stream was refused before this device had access
  } catch (e) {
    if (e instanceof ApiError && e.code === 'TABLE_SESSION_CLOSED' && !ipad && entered) {
      entered = false // the cookie belongs to a finished sitting
      phase.value = 'closed'; bill.value = null
      return
    }
    setPhase(e)
    throw e
  }
}
const live = useLive(() => previewing ? null : '/table-sessions/current/events' + via, refresh)
const { online, refreshNow } = live

function reenter() { phase.value = 'loading'; void refreshNow() }

const pairCode = ref('')
async function pair() {
  error.value = ''
  try {
    await post('/table-devices/pair', { code: pairCode.value.trim().toUpperCase() })
    pairCode.value = ''; phase.value = 'loading'
    await refreshNow()
  } catch (e) {
    error.value = e instanceof ApiError && e.code === 'PAIR_CODE_INVALID' ? t('bad_pair_code') : (e as Error).message
  }
}

// ---- the round (moved unchanged from the old DineMenu.vue) ----

// The items offered at the table; the rest of the menu stays for what comes
// with an item for free (买赠).
const allItems = computed(() => new Map((store.value?.categories ?? []).flatMap(c => c.items).map((i): [number, Item] => [i.id, i])))
const dineItems = computed(() => new Map([...allItems.value].filter(([, i]) => i.dine_in_available !== false)))

// The round and its idempotency key survive a reload, so a batch whose answer
// was lost can be sent again under the same key. Any edit makes a new key.
interface Saved { lines: CartLine[]; key: string; tags: number[] }
const storageKey = computed(() => bill.value ? `table-cart:${ipad ? 'ipad' : props.code}:${bill.value.session_id}` : '')
function restore(k: string): Saved {
  try {
    const v = k ? JSON.parse(keepGet(k, 'session') || 'null') : null
    if (v && Array.isArray(v.lines) && typeof v.key === 'string') return { ...v, tags: Array.isArray(v.tags) ? v.tags : [] }
  } catch { /* ignore */ }
  return { lines: [], key: newKey(), tags: [] }
}
const round = reactive<Saved>({ lines: [], key: newKey(), tags: [] })
// a sitting's round comes back as it was, key and all
let restored = ''
watch(storageKey, k => {
  const v = restore(k)
  restored = JSON.stringify([v.lines, v.tags])
  Object.assign(round, v)
}, { immediate: true })
watch(() => [round.lines, round.tags], v => {
  if (restored && JSON.stringify(v) === restored) return
  restored = ''
  round.key = newKey()
}, { deep: true })
// storage turned off or full: the round is not kept, the page goes on (review 5b80f72 F02-26)
watch(round, s => { if (storageKey.value) keepSet(storageKey.value, JSON.stringify(s), 'session') }, { deep: true })

const orderNotes = computed(() => (store.value?.order_notes ?? []).filter(n => n.modes.includes('dine_in')))
// picks of notes for the whole round still offered
const tagIds = computed(() => {
  const live = new Set(orderNotes.value.flatMap(n => n.tags.map(x => x.id)))
  return round.tags.filter(id => live.has(id))
})
const unit = (l: CartLine) => linePrice(l, dineItems.value)
const bad = (l: CartLine) => { const it = dineItems.value.get(l.item_id); return !it || it.sold_out || unit(l) === null }
const hasBad = computed(() => round.lines.some(bad))
// what the round comes to at the menu's prices (src/cartSums.ts with no offers:
// the table's offers are worked out on the bill)
const sums = computed(() => cartSums({ lines: round.lines.map(l => ({ item_id: l.item_id, unit: unit(l), qty: l.qty })), promos: [], deliveryFee: 0, append: false }))

function addLine(it: Item, optionIds: number[], qty: number, note: string, tags: number[] = []) {
  const ids = [...optionIds].sort((a, b) => a - b)
  const key = `${it.id}:${ids.join(',')}:${[...tags].sort((a, b) => a - b).join(',')}:${note.trim()}`
  const ex = round.lines.find(l => l.key === key)
  if (ex) ex.qty = Math.min(99, ex.qty + qty)
  else round.lines.push({ key, item_id: it.id, qty, option_ids: ids, note: note.trim(), basket: 1, note_tags: [...tags] })
}
function changeQty(i: number, d: number) {
  const l = round.lines[i]
  if (!l) return
  l.qty = Math.min(99, l.qty + d)
  if (l.qty <= 0) round.lines.splice(i, 1)
  if (round.lines.length === 0) ui.cart = false
}
function clear() { round.lines = []; round.tags = []; ui.cart = false }

function send() {
  if (previewing) { notice.value = t('tm.pv.no_order'); return }
  if (busy.value || hasBad.value || sums.value.count === 0) return
  themeCheckout()
  void submit(round.lines.map(l => ({ item_id: l.item_id, qty: l.qty, option_ids: l.option_ids, note: l.note, note_tag_ids: l.note_tags ?? [] })), sums.value.now, round.key,
    tagIds.value)
}

async function submit(lines: BatchLine[], expectedTotal: number, key: string, noteTagIds: number[] = []) {
  busy.value = true; error.value = ''; notice.value = ''
  try {
    bill.value = await post<Bill>('/table-sessions/current/batches' + via, { items: lines, expected_total: expectedTotal, lang: locale.value, note_tag_ids: noteTagIds },
      { 'Idempotency-Key': key })
    clear()
    customerMemoryStale()
    notice.value = t('sent_ok'); view.value = 'bill'
  } catch (e) {
    // the menu read again may fail too (the wifi): the button comes back
    // whatever happens (review 5b80f72 F02-20)
    const reread = async () => { if (access.value) store.value = await get<Storefront>(storeUrl(access.value.slug)).catch(() => store.value) }
    try {
      if (e instanceof ApiError && e.code === 'QUOTE_CHANGED') { error.value = t('amount_changed'); await reread() }
      else if (e instanceof ApiError && e.code === 'TABLE_SESSION_CLOSED') { await refreshNow() }
      else if (e instanceof ApiError && e.status === 0) error.value = t('submit_failed')
      else { error.value = (e as Error).message; await reread() }
    } catch { /* what is on screen stays */ }
  } finally { busy.value = false }
}

// The guest pays what the bill still has to pay from their store balance
// (Q4, Q5): the amount they saw goes with it, CREDIT_CHANGED when it is no
// longer what the balance pays. The bill and the balance come back.
async function payCredit(expected: number, key: string) {
  const r = await post<{ bill: Bill; credit: TableCredit }>('/table-sessions/current/credit', { expected }, { 'Idempotency-Key': key })
  bill.value = r.bill; credit.value = r.credit
}

// ---- what the template is given (themes/sdk/shell.ts) ----

const ui = reactive<ShellUi>({ cart: false, deals: false, outlets: false, addresses: false, account: false, report: false, toast: '', dish: null, choose: null })
const qtyOf = (id: number) => round.lines.filter(l => l.item_id === id).reduce((n, l) => n + l.qty, 0)
function add(id: number) {
  const it = dineItems.value.get(id)
  if (!it || it.sold_out) return
  if (!hasChoices(it)) { addLine(it, [], 1, ''); return }
  ui.choose = it
}
const no = computed(() => false)
const table: ShellTable = {
  ipad, get name() { return access.value?.table_name ?? '' },
  bill, view, online, busy, error, notice, credit, payCredit, reload: refreshNow,
  sent: computed(() => bill.value?.order.items.filter(i => i.prep_status !== 'cancelled').reduce((n, i) => n + i.qty, 0) ?? 0),
  get lines() { return round.lines },
  orderNotes, tagIds, setTags: ids => { round.tags = ids },
  addChosen: addLine, changeQty, clear, item: id => dineItems.value.get(id), bad, unit, send,
}
const parcel = reactive({ only: false, on: false, info: null, failed: false, warehouses: [], kpis: [], restOff: false }) as ShellParcel
const theme = pickTheme(computed(() => store.value?.theme?.key || CLASSIC.key))
// each showing of the page counts for its template's version (stats.ts, §9);
// an owner's preview does not
watch(() => store.value && !store.value.preview && !previewing ? `${store.value.theme?.key || CLASSIC.key} ${store.value.theme?.version ?? ''}` : '', k => {
  if (!k) return
  const [key, version] = k.split(' ')
  openTheme(key, version)
}, { immediate: true })
watch(() => sums.value.count, (n, was) => { if (n > was) themeAdded() })
onUnmounted(endTheme)
const api: ShellApi = {
  get slug() { return access.value?.slug ?? '' },
  channel, store: store as Ref<Storefront>,
  append: { tok: '', order: ref(null) },
  gorder: { id: 0, group: ref(''), open: ref(false), mine: ref(false), read: ref(true) },
  cart: deliveryCart, items: allItems, currency: computed(() => store.value?.branch.currency ?? 'PHP'),
  orderable: it => !it.sold_out, qtyOf, add,
  // the round's lines are not one per item: "−" takes from the first of them
  dec: id => changeQty(round.lines.findIndex(l => l.item_id === id), -1),
  // the item page, for a good offered at the table (a template's cards and
  // names were to be tapped and nothing came of it: review 21f1e0c F15-16)
  show: id => { const it = dineItems.value.get(id); if (it) ui.dish = it },
  promos: computed(() => store.value?.dine_promotions ?? []), livePromos: computed(() => store.value?.dine_promotions ?? []),
  sums, minimum: computed(() => 0), hasUnavailable: hasBad, missing: computed(() => []),
  blocked: computed(() => busy.value || hasBad.value), canOrder: computed(() => true), soon: no, lookOnly: no, ahead: no,
  ui, checkout: () => { if (sums.value.count) ui.cart = true }, toRequired: () => {}, onCategory: () => {},
  favorite: ref(false), followers: ref(0), toggleFavorite: () => {}, share: () => {}, account: () => {}, logout: () => {}, report: () => {},
  parcel, stored: ref(null), feedUnseen: ref(false), facts: ref(null), loadFacts: () => {},
  entry: { tab: '', side: '' },
  table,
  theme: computed(() => theme.value?.key ?? CLASSIC.key),
  strings: computed(() => theme.value?.strings ?? {}),
}
provide(SHELL, api)
active.value = api
</script>

<template>
  <component :is="theme.home" v-if="phase === 'ready' && store && bill && theme" :key="theme.key" @vue:mounted="themeDrawn" />
  <!-- the sitting before there is a bill to order on: the shell's own page -->
  <div v-else :class="ipad ? 'tablet' : 'phone wide'" :style="{ paddingBottom: 0, ...themeVars(store?.theme) }" data-test="table-own-page">
    <div class="topbar">
      <div class="row between">
        <h1 class="row" style="gap:8px"><img v-small="60" v-if="store?.logo" :src="store.logo" alt="" class="logo" />{{ access?.store_name ?? t('dine_in') }}<span v-if="access"> · {{ t('table') }} {{ access.table_name }}</span></h1>
        <LangButton class="lang" />
      </div>
    </div>

    <div v-if="phase === 'loading' || phase === 'ready'" class="section muted">{{ t('loading') }}</div>
    <div v-else-if="phase === 'offline'" class="section stack"><div class="banner bad">{{ t('offline') }}</div><button class="btn" @click="reenter">{{ t('retry') }}</button></div>
    <div v-else-if="phase === 'bad_code'" class="section"><div class="banner bad">{{ t('bad_table_code') }}</div></div>
    <div v-else-if="phase === 'soon'" class="section"><div class="banner warn" data-testid="table-soon">{{ t('tb.soon') }}</div></div>
    <div v-else-if="phase === 'scan_off'" class="section stack">
      <div class="banner warn" data-testid="table-scan-off">{{ t('tb.scan_off') }}</div><button class="btn" @click="reenter">{{ t('retry') }}</button>
    </div>
    <div v-else-if="phase === 'not_open'" class="section stack">
      <div class="banner warn" data-test="not-open">{{ t('table_not_open') }}</div><button class="btn" @click="reenter">{{ t('retry') }}</button>
    </div>
    <div v-else-if="phase === 'closed'" class="section stack">
      <div class="banner ok" data-test="closed">{{ t('table_closed') }}</div><button class="btn" @click="reenter">{{ t('rescan') }}</button>
    </div>
    <div v-else-if="phase === 'pair'" class="section">
      <form class="card stack" style="max-width:420px;margin:40px auto" @submit.prevent="pair">
        <h2>{{ t('pair_tablet') }}</h2>
        <label class="field"><span>{{ t('enter_pair_code') }}</span>
          <input v-model="pairCode" name="pair-code" maxlength="12" autocomplete="off" style="font-size:22px;letter-spacing:4px;text-transform:uppercase" /></label>
        <div v-if="error" class="banner bad">{{ error }}</div>
        <button class="btn primary" :disabled="pairCode.trim().length < 4">{{ t('pair') }}</button>
      </form>
    </div>
    <div v-else-if="phase === 'idle'" class="section"><div class="card welcome" data-test="idle">{{ t('waiting_open') }}</div></div>
  </div>
  <!-- after the pair above, as in StoreShell: between them it took the v-else for itself, and the shell's own page
       was drawn together with the template (review R11 F02-1) -->
  <div v-if="store?.preview" class="pv-badge" :class="store.preview" role="status" data-test="preview-badge">{{ t(store.preview === 'on' ? 'tm.pv.on' : 'tm.pv.expired') }}</div>
</template>

<style scoped>
.tablet { min-height: 100vh; background: var(--bg); }
/* a preview of a look not yet published (as on the store page) */
.pv-badge { position: fixed; bottom: calc(132px + env(safe-area-inset-bottom)); left: 50%; transform: translateX(-50%); z-index: 200; padding: 4px 12px; border-radius: 999px;
  background: rgba(31, 35, 40, .88); color: #fff; font-size: 12px; line-height: 18px; pointer-events: none; max-width: calc(100% - 24px); text-align: center; }
.pv-badge.expired { background: #8a5a00; }
.welcome { max-width: 520px; margin: 60px auto; text-align: center; font-size: 20px; padding: 40px 24px; }
</style>

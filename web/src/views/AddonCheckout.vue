<script setup lang="ts">
// The customer confirms the dishes they add to an order (docs/ADD_ON_ORDER_DESIGN.md §8.2):
// no address, time or payment to choose, all of it stays as on the order. The
// page shows the order before and after, and what the add-on costs more.
import { seqText } from '../seq'
import { addrText } from '../place'
import { storePath } from '../site'
import '../checkout'
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ApiError, get, post } from '../api'
import { stableKey } from '../retry'
import { keeper } from '../keep'
import { clearLines, moveCart, quoteItems, useCart } from '../cart'
import { money, mn, pick, t } from '../i18n'
import ItemRows from './ItemRows.vue'
import BalanceRow from './BalanceRow.vue'
import { savedRows } from '../itemRows'
import { customerWords } from '../itemWords'
import { addonErr } from '../addon'
import type { AddonQuote, Order } from '../types'
import './storeStrings'

const props = defineProps<{ token: string }>()
const router = useRouter()
const order = ref<Order | null>(null)
const quote = ref<AddonQuote | null>(null)
const error = ref('')
const busy = ref(false)
const closed = ref(false)
const slug = computed(() => order.value?.store?.slug ?? '')
// the store balance pays what the add-on puts on the order first
// (docs/BALANCE_FIRST_DESIGN.md §4.3, Q6); the customer can leave it out
const useCredit = ref(true)
const credit = computed(() => useCredit.value ? quote.value?.credit ?? 0 : 0)
let cart: ReturnType<typeof useCart> | null = null

async function requote() {
  if (!cart || !cart.lines.length) { quote.value = null; return }
  error.value = ''
  try { quote.value = await post<AddonQuote>(`/customer/orders/${props.token}/append/quote`, { items: quoteItems() }) }
  catch (e) {
    quote.value = null; error.value = addonErr(e)
    closed.value = e instanceof ApiError && e.code === 'ADDON_CLOSED'
  }
}
onMounted(async () => {
  try { order.value = await get<Order>(`/customer/orders/${props.token}`) } catch (e) { error.value = (e as Error).message; return }
  cart = useCart(`${slug.value}#add:${props.token.slice(0, 10)}`)
  await requote()
})

const count = computed(() => quote.value?.lines.reduce((n, l) => n + l.qty, 0) ?? 0)
const origCount = computed(() => order.value?.items.filter(i => i.prep_status !== 'cancelled').reduce((n, i) => n + i.qty, 0) ?? 0)
const delivery = computed(() => order.value?.service_type === 'delivery')
// a customer's add-on on an accepted order waits for the store
const waits = computed(() => order.value?.acceptance_status === 'accepted')
const confirmMins = computed(() => order.value?.addon?.confirm_minutes ?? 5)

// The same dishes sent again (the answer was lost) are added once, also
// after the page is opened again (CODEX_REVIEW_979ad91 H5), in another tab
// or after the tab was closed (codex review 08d6ec0 M24): the key is kept
// with the order's cart in localStorage (named like the cart, by the start
// of the order's link) until the add-on goes through, and it goes with the
// dishes only, as the total to expect is worked out again then. The store
// already has them when it says the key was used for another request (that
// total).
const sendKeys = stableKey(keeper(), 'addon-key:' + props.token.slice(0, 10))
function sent() {
  sendKeys.done()
  if (cart) clearLines()
  router.replace(`/o/${props.token}`)
}
async function send() {
  if (!quote.value || busy.value) return
  busy.value = true; error.value = ''
  try {
    const items = quoteItems()
    const body = { items, expected_total: quote.value.after.total, use_credit: credit.value > 0,
      credit_expected: credit.value > 0 ? credit.value : undefined }
    await post<Order>(`/customer/orders/${props.token}/append`, body, { 'Idempotency-Key': sendKeys.for({ items }) })
    sent()
  } catch (e) {
    if (e instanceof ApiError && e.code === 'IDEMPOTENCY_CONFLICT') { sent(); return }
    closed.value = e instanceof ApiError && e.code === 'ADDON_CLOSED'
    // the new total first, then why it changed: requote() clears the
    // message as it starts (review 5b80f72 F01-5)
    if (e instanceof ApiError && (e.code === 'QUOTE_CHANGED' || e.code === 'CREDIT_CHANGED')) await requote()
    if (!error.value) error.value = addonErr(e)
  } finally { busy.value = false }
}
// The rider took the order meanwhile: the same dishes go into a new order instead.
function newOrder() {
  if (!cart || !slug.value) return
  sendKeys.done()
  moveCart(slug.value)
  cart = null
  router.replace(storePath(slug.value))
}
</script>

<template>
  <!-- A phone: one column, the button fixed at the bottom. From 900 wide: the
       order on the left, the amounts and the button on the right, kept in
       view (docs/ADD_ON_ORDER_DESIGN.md §8.2). -->
  <div class="phone wide ac warm" data-testid="addon-checkout">
    <header class="ac-top">
      <button class="ac-back" :aria-label="t('back')" @click="router.back()">
        <svg class="rtl-flip" viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg></button>
      <h1>{{ t('ao.c.title') }}</h1><span></span>
    </header>
    <div class="ac-body">
      <div class="stack ac-main">
        <div v-if="error" class="banner bad" data-testid="addon-error">{{ error }}
          <button v-if="closed && cart?.lines.length" class="btn small" style="margin-inline-start:8px" @click="newOrder">{{ t('ao.c.new_order') }}</button></div>
        <template v-if="order">
          <div class="card ac-card">
            <div class="ac-where">{{ delivery ? t('ao.c.to', { s: addrText(order) }) : t('ao.c.pickup', { s: seqText(order) || order.public_no }) }}</div>
            <div class="muted small">{{ order.public_no }} · {{ t(order.payment_method) }}</div>
          </div>
          <div class="card ac-card" data-testid="addon-lines">
            <div class="ac-row muted"><span>{{ t('ao.c.orig', { n: origCount }) }}</span><span>{{ money(order.totals.subtotal, order.currency) }}</span></div>
            <div class="ac-sep"></div>
            <div class="ac-row"><b>{{ t('ao.c.this', { n: count }) }}</b><b>{{ quote ? money(quote.subtotal, quote.currency) : '—' }}</b></div>
            <div v-for="(l, i) in quote?.lines ?? []" :key="i" class="ac-line" data-testid="addon-line">
              <div class="grow"><span v-if="l.gift" class="gift-tag" data-testid="gift-tag">{{ t('gf.tag') }}</span>{{ mn(l) }}<ItemRows :rows="savedRows(l, customerWords(order.currency))" tid="ac" /></div>
              <span class="q">×{{ l.qty }}</span><span class="r">{{ money(l.line_total, order.currency) }}</span>
            </div>
            <div v-if="!quote && !error" class="muted">{{ t('ao.c.empty') }}</div>
            <router-link v-if="slug" class="btn small ac-more" :to="{ path: storePath(slug), query: { append: token } }">{{ t('ao.c.more') }}</router-link>
          </div>
        </template>
      </div>
      <aside class="stack ac-side">
        <div v-if="order && quote" class="card ac-card" data-testid="addon-sums">
          <div class="ac-row"><span>{{ t('subtotal') }}</span><span>{{ money(quote.after.subtotal, quote.currency) }}</span></div>
          <div v-if="quote.after.packaging_fee" class="ac-row"><span>{{ t('packaging_fee') }}</span><span>{{ money(quote.after.packaging_fee, quote.currency) }}</span></div>
          <div v-if="delivery" class="ac-row"><span>{{ t('delivery_fee') }}</span><span>{{ money(quote.after.delivery_fee, quote.currency) }} · {{ t('ao.c.fee_paid') }}</span></div>
          <div v-if="quote.after.discount" class="ac-row" :class="{ gold: quote.promo_up }" data-testid="addon-discount">
            <span>{{ quote.after.promotion_name ? pick(quote.after.promotion_name, quote.after.promotion_name_en) : t('discount') }}<template v-if="quote.promo_up"> ↑</template></span>
            <span>−{{ money(quote.after.discount, quote.currency) }}</span></div>
          <div class="ac-sep"></div>
          <div class="ac-row ac-total"><span>{{ t('ao.c.total_now') }}</span><span><s class="muted">{{ money(quote.before.total, quote.currency) }}</s> <b>{{ money(quote.after.total, quote.currency) }}</b></span></div>
          <BalanceRow v-if="quote.store_credit" v-model="useCredit" class="ac-credit" :balance="quote.store_credit" :bonus="quote.store_credit_bonus ?? 0"
            :chain="quote.credit_chain" :off="quote.credit ?? 0" :currency="quote.currency" />
          <div v-if="credit" class="ac-row" data-testid="addon-rest"><span>{{ t('bf.ao.rest') }}</span><b>{{ money(Math.max(0, quote.extra - credit), quote.currency) }}</b></div>
          <p class="muted small">{{ t('ao.c.no_coupon') }}</p>
          <p class="muted small">{{ waits ? t('ao.c.wait_note', { n: confirmMins }) : t('ao.c.wait_note0') }}</p>
        </div>
        <div class="ac-bar">
          <button class="btn primary block big" data-testid="addon-send" :disabled="!quote || busy" @click="send">
            {{ t('ao.c.confirm', { s: quote ? money(quote.extra, quote.currency) : '—' }) }}</button>
        </div>
      </aside>
    </div>
  </div>
</template>

<style scoped>
.ac { min-height: 100vh; background: var(--bg); padding-bottom: 96px; }
.ac-top { display: grid; grid-template-columns: 40px 1fr 40px; align-items: center; padding: 10px 12px; background: var(--red-bg, #8f251b); color: #fff; }
.ac-top h1 { margin: 0; font-size: 17px; text-align: center; }
.ac-back { background: none; border: 0; color: inherit; cursor: pointer; }
.ac-body { padding: 12px; max-width: 640px; margin: 0 auto; }
.ac-side { margin-top: 12px; }
.ac-card { display: flex; flex-direction: column; gap: 6px; }
.ac-where { font-weight: 700; }
.ac-row { display: flex; justify-content: space-between; gap: 10px; font-size: 14px; }
.ac-row.gold { color: #9a6b00; font-weight: 700; background: #fff4d6; margin: 0 -8px; padding: 2px 8px; border-radius: 6px; }
.ac-line { display: flex; gap: 10px; font-size: 13.5px; } .ac-line .r { min-width: 70px; text-align: end; }
.ac-line .item-rows { margin-block-start: 2px; }
.ac-sep { border-top: 1px dashed var(--line); margin: 4px 0; }
.ac-more { align-self: flex-start; }
.ac-credit { margin: 6px 0 2px; }
.ac-bar { position: fixed; inset-inline: 0; bottom: 0; padding: 10px 12px calc(10px + env(safe-area-inset-bottom)); background: #fff; box-shadow: 0 -2px 10px rgba(0,0,0,.08); }
/* the button is as wide as the cards above it: the phone column is 520 wide
   (640 on an iPad held upright), less the page's 12 on each side */
.ac-bar .btn { max-width: 496px; margin: 0 auto; display: block; }
.grow { flex: 1; min-width: 0; }
@media (min-width: 768px) and (max-width: 899px) {
  .ac-bar .btn { max-width: 616px; }
}

/* a computer: the order on the left; the amounts and the button on the
   right, kept in view; the red bar stays on top as on the checkout page */
@media (min-width: 900px) {
  .ac { padding-bottom: 32px; }
  .ac-top { position: sticky; top: 0; z-index: 25; height: 56px; padding: 0 12px; grid-template-columns: 48px 1fr 48px; }
  .ac-back { height: 56px; display: grid; place-items: center; }
  /* as wide as the checkout page, which it comes from (docs/PAGE_WIDTH.md) */
  .ac-body { max-width: none; }
  .ac.phone.wide > .ac-body { padding: 20px var(--gut) 24px;
    display: grid; grid-template-columns: minmax(0, 1fr) minmax(340px, 400px); gap: 20px; align-items: start; }
  .ac-side { position: sticky; top: 76px; margin-top: 0; }
  .ac-card { gap: 8px; padding: 16px 18px; }
  .ac-where { font-size: 16px; line-height: 1.5; }
  .ac-row { font-size: 15px; }
  .ac-line { font-size: 14.5px; padding: 2px 0; }
  .ac-line .q { min-width: 40px; text-align: end; color: var(--muted); }
  .ac-line .r { min-width: 90px; }
  .ac-total { align-items: baseline; }
  .ac-total b { font-size: 20px; color: var(--red); }
  .ac-more { margin-top: 4px; }
  .ac-bar { position: static; padding: 0; background: none; box-shadow: none; }
  .ac-bar .btn { max-width: none; }
}
/* the way back stands over the page's edge, not the window's; 18: the arrow's place in its button */
@media (min-width: 1280px) { .ac-top { padding: 0 calc(var(--gut) - 18px); } }
@media (min-width: 1600px) { .ac.phone.wide > .ac-body { grid-template-columns: minmax(0, 1fr) 460px; gap: 24px; } }
</style>

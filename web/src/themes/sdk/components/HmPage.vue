<script setup lang="ts">
// The root of a template's page (必用): the template's own layout goes in its
// slot; the platform's layers come with it: the bar of an order being added
// to, the item page, the choices sheet, the cart sheet, the offers, the
// outlets, the address book, the report form, the toast and the customer's
// tabs on a phone. Keeping them inside the page keeps them in its colours.
// At a table (the qr and ipad channels) the cart sheet is the round to be
// sent to the kitchen, and there are no customer's tabs.
import { computed, defineAsyncComponent, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { addLine } from '../../../cart'
import { customer } from '../../../customer'
import { isDishPromo } from '../../../dishPromo'
import { money, mn, pick, promoLabel, sn, t } from '../../../i18n'
import { hasChoices } from '../../../notes'
import { promoHours } from '../../../offerText'
import { post } from '../../../api'
import { ownSite } from '../../../site'
import ChoiceSheet from '../../../views/ChoiceSheet.vue'
import CartPanel from '../../../views/CartPanel.vue'
import DishDetail from '../../../views/DishDetail.vue'
import CustomerTabs from '../../../views/me/CustomerTabs.vue'
import { brandVars } from '../../../theme'
import { useShell } from '../shell'
import HmPlatformParts from '../guard'
import HmTableRound from './HmTableRound.vue'

const AddressSheet = defineAsyncComponent(() => import('../../../views/AddressSheet.vue'))
const OutletSwitch = defineAsyncComponent(() => import('../../../views/OutletSwitch.vue'))

// look: "warm" is the marketplace's deep red and cream (the classic store
// page); "brand" paints the platform's sheets and buttons in the colour
// scheme's main colour (a table's page, a template of its own colours)
const props = withDefaults(defineProps<{ look?: 'warm' | 'brand' }>(), { look: 'warm' })
const sh = useShell()
const router = useRouter()
// a table's page (the qr and ipad channels)
const tb = sh.table
const ui = sh.ui
const store = computed(() => sh.store.value)
const cur = computed(() => sh.currency.value)
const slug = sh.slug
const appendTok = sh.append.tok
const appendOrder = sh.append.order
const gorder = sh.gorder
// a store's 拼单 (SDK 1.2.4): the bar while ordering in one, the runs the page shows otherwise
const run = sh.run
const count = computed(() => sh.sums.value.count)
const mapMode = computed(() => store.value.branch.zone_mode === 'map')
const shopPin = computed(() => { const b = store.value.branch; return b.lat != null && b.lng != null ? { lat: b.lat, lng: b.lng, name: sn(b), country: b.country_code } : null })
const chain = computed(() => !ownSite() && store.value.chain && (store.value.chain.outlets ?? 0) > 1 ? store.value.chain : null)
// the colour scheme as variables a template paints with (docs/STORE_THEME_API.md §6.3):
// a font group becomes the fonts the device has for it (no font is
// downloaded), a density a number to multiply spaces by
// (system is the platform's own, which has Burmese and Khmer)
const BASE = '-apple-system, BlinkMacSystemFont, "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Segoe UI", Roboto, "Noto Sans Myanmar", "Noto Sans Khmer", sans-serif'
const FONTS: Record<string, string> = {
  system: BASE,
  rounded: 'ui-rounded, "SF Pro Rounded", "Hiragino Maru Gothic ProN", "Arial Rounded MT Bold", ' + BASE,
  serif: 'ui-serif, "Songti SC", "Noto Serif SC", "Noto Serif", Georgia, "Noto Sans Myanmar", "Noto Sans Khmer", serif',
  condensed: '"Roboto Condensed", "Arial Narrow", ' + BASE,
}
const DENSITY: Record<string, string> = { compact: '0.85', normal: '1', airy: '1.2' }
const vars = computed(() => {
  const out: Record<string, string> = {}
  for (const [k, v] of Object.entries(store.value.theme?.tokens ?? {})) {
    if (k === 'font') out['--hm-font'] = FONTS[String(v)] ?? FONTS.system
    else if (k === 'density') out['--hm-density'] = DENSITY[String(v)] ?? '1'
    else if (typeof v === 'string' && /^[#\w\s(),.%-]+$/.test(v)) out['--hm-' + k.replace(/_/g, '-')] = v
    else if (typeof v === 'number') out['--hm-' + k] = k === 'radius' ? `${v}px` : String(v)
  }
  out['--hm-top'] = `${barTall.value}px`
  return props.look === 'brand' ? { ...out, ...brandVars(store.value.theme?.tokens?.brand) } : out
})

// --hm-top is how much of the page's top the platform's own bar takes (the
// bar of an order being added to, which stays in view; 0px without it): a
// template's own sticky bars stand under it with top: var(--hm-top, 0px).
// Both stood at 0 and covered each other (review 21f1e0c F15-17).
const bar = ref<HTMLElement | null>(null)
const barTall = ref(0)
let barSeen: ResizeObserver | null = null
watch(bar, el => {
  barSeen?.disconnect(); barSeen = null
  if (!el) { barTall.value = 0; return }
  barTall.value = Math.round(el.getBoundingClientRect().height)
  if (typeof ResizeObserver !== 'undefined') {
    barSeen = new ResizeObserver(() => { barTall.value = Math.round(el.getBoundingClientRect().height) })
    barSeen.observe(el)
  }
}, { flush: 'post' })
onBeforeUnmount(() => barSeen?.disconnect())

function exitAppend() { router.replace(`/o/${appendTok}`) }
function exitGOrder() { router.replace(`/group-orders/${gorder.id}`) }
function exitRun(to: string) { router.push(to) }

// Choosing options goes on in the options sheet, over the dish page's place.
function addFromDish() {
  const it = ui.dish!
  if (hasChoices(it)) ui.dish = null
  sh.add(it.id)
}
function addFromSheet(ids: number[], qty: number, note: string, tags: number[]) {
  if (tb) tb.addChosen(ui.choose!, ids, qty, note, tags)
  else addLine(ui.choose!, ids, qty, note, tags)
  ui.choose = null
}
// a phone signed in at a table, or a customer signed in: the choices sheet offers what they wrote before (常用备注)
const memory = computed(() => tb ? !tb.ipad && customer.verified : customer.verified)

// ---- report the store ----
const reasons = ['food_safety', 'wrong_info', 'bad_service', 'fraud', 'other']
const report = reactive({ reason: '', detail: '', contact: '', busy: false, error: '', done: false })
watch(() => ui.report, on => { if (on) Object.assign(report, { reason: '', detail: '', contact: '', busy: false, error: '', done: false }) })
async function sendReport() {
  report.busy = true; report.error = ''
  try {
    await post(`/stores/${slug}/reports`, { reason: report.reason, detail: report.detail, contact: report.contact })
    report.done = true
  } catch (e) { report.error = (e as Error).message }
  report.busy = false
}
</script>

<template>
  <div class="hm-page" :class="{ warm: look === 'warm', 'hm-brand': look === 'brand', tabbed: !tb }" :style="vars">
    <div v-if="appendTok" ref="bar" class="addbanner" data-testid="addon-banner">
      <span class="grow">{{ t(appendOrder?.service_type === 'pickup' ? 'ao.c.banner_p' : 'ao.c.banner', { no: appendOrder?.public_no ?? '' }) }}</span>
      <button class="btn small" data-testid="addon-exit" @click="exitAppend">{{ t('ao.c.exit') }}</button>
    </div>
    <!-- adding to a group order of a group customers made: the same bar, the way back to it -->
    <div v-else-if="gorder.id" ref="bar" class="addbanner" data-testid="gorder-banner">
      <span class="grow">{{ gorder.open.value ? t('ug.go.banner', { group: gorder.group.value }) : t('ug.go.banner_closed') }}</span>
      <button class="btn small" data-testid="gorder-exit" @click="exitGOrder">{{ t('ug.go.exit') }}</button>
    </div>
    <!-- ordering in a store's 拼单: where, when, the deadline, and the way back to its page -->
    <div v-else-if="run?.code && run.banner.value" ref="bar" class="addbanner" data-testid="run-banner">
      <span class="grow">{{ run.banner.value.text }}</span>
      <button class="btn small" data-testid="run-exit" @click="exitRun(run.banner.value.to)">{{ run.banner.value.back }}</button>
    </div>
    <!-- the store's 拼单 still taking orders: a line each at the top of the page, not kept in view -->
    <nav v-else-if="run?.strips.value.length" class="runstrips" data-testid="run-strips">
      <router-link v-for="x in run.strips.value" :key="x.to" :to="x.to" class="runstrip" data-testid="run-strip">
        <span class="grow">{{ x.text }}</span><span aria-hidden="true">›</span></router-link>
    </nav>
    <slot />

    <!-- the platform's own layers: what breaks in them is not the template's fault -->
    <HmPlatformParts>
    <AddressSheet v-if="ui.addresses" manage :slug="mapMode ? slug : undefined" :currency="cur" :shop="shopPin" :country="store.branch.country_code" :fields="store.branch.contact_fields" @close="ui.addresses = false" />

    <!-- the dish page -->
    <DishDetail v-if="ui.dish" :item="ui.dish" :currency="cur" :can-order="sh.orderable(ui.dish)" :qty="sh.qtyOf(ui.dish.id)"
      :slug="appendTok || tb ? undefined : slug" :brand="store.brand && !store.brand.is_main ? store.brand.id : undefined" :store="sn(store.branch)"
      :chat="!appendTok && !tb ? `/chat/${store.branch.slug}` : ''"
      @add="addFromDish" @dec="sh.dec(ui.dish!.id)" @close="ui.dish = null" />

    <!-- item options (C04/C05) -->
    <ChoiceSheet v-if="ui.choose" :item="ui.choose" :currency="cur" :memory="memory" @add="addFromSheet" @close="ui.choose = null" />

    <!-- at a table: the round, looked over before it goes to the kitchen -->
    <HmTableRound v-if="tb && ui.cart" />
    <!-- cart (C06): rises above the cart bar, which stays in reach -->
    <div class="sheet-mask cartmask" v-else-if="ui.cart" @click.self="ui.cart = false">
      <div class="sheet cartsheet" data-testid="cart-sheet">
        <div class="carthead">
          <div class="grow">
            <h2>{{ t('cart') }}<span class="cnt">{{ count }}</span></h2>
            <p v-if="store.branch.baskets_enabled">{{ t('sf.basket_tip') }}</p>
          </div>
          <button class="x" :aria-label="t('close')" data-testid="close-cart" @click="ui.cart = false">
            <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M6 6l12 12M18 6 6 18" /></svg></button>
        </div>
        <CartPanel :store="store" :items="sh.items.value" :currency="cur" :orderable="sh.orderable" :memory="customer.verified" @empty="ui.cart = false" />
      </div>
    </div>

    <OutletSwitch v-if="ui.outlets && chain" :chain="chain" :slug="slug" :items="sh.items.value" :currency="cur" @close="ui.outlets = false" />
    <!-- every offer -->
    <div class="sheet-mask" v-if="ui.deals" @click.self="ui.deals = false">
      <div class="sheet promosheet" data-testid="promo-sheet">
        <div class="carthead">
          <div class="grow">
            <h2>{{ t('sf.promos') }}<span class="cnt">{{ sh.promos.value.length }}</span></h2>
            <p>{{ t('sf.promo_tip') }}</p>
          </div>
          <button class="x" :aria-label="t('close')" @click="ui.deals = false">
            <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M6 6l12 12M18 6 6 18" /></svg></button>
        </div>
        <!-- every offer as a ticket: what it gives on the left, its rule on the right -->
        <div class="tickets">
          <div v-for="p in sh.promos.value" :key="p.id" class="ticket" :class="{ idle: p.live_now === false }" :data-promo="p.id">
            <div class="stub" :class="p.kind">
              <svg v-if="p.kind === 'free_delivery'" viewBox="0 0 24 24" width="26" height="26" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M2.5 6.5h11v9h-11zM13.5 9.5h4l3 3v3h-7" /><circle cx="6.5" cy="17.5" r="1.8" /><circle cx="17" cy="17.5" r="1.8" /></svg>
              <b v-else-if="isDishPromo(p)">{{ promoLabel({ ...p, threshold: 0 }, cur) }}</b>
              <b v-else>{{ p.kind === 'amount_off' ? money(p.value, cur) : t('pr.percent_off', { pct: p.value / 100, zhe: (100 - p.value / 100) / 10 }) }}</b>
              <small>{{ p.threshold > 0 ? t('sf.promo_over', { th: money(p.threshold, cur) }) : t('sf.promo_any') }}</small>
            </div>
            <div class="rule">
              <div class="nm">{{ mn(p) }}</div>
              <div class="lbl">{{ promoLabel(p, cur) }}</div>
              <div class="when" v-if="promoHours(p, t)">{{ promoHours(p, t) }}</div>
              <div class="when idle" v-if="p.live_now === false">{{ t('sf.promo_paused') }}</div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- report the store -->
    <div class="sheet-mask" v-if="ui.report" @click.self="ui.report = false">
      <form class="sheet" data-testid="report-sheet" @submit.prevent="sendReport">
        <div class="sheet-head"><h2>{{ t('sf.report') }}</h2></div>
        <div class="sheet-body stack" v-if="report.done"><div class="banner ok">{{ t('sf.report_done') }}</div></div>
        <div class="sheet-body stack" v-else>
          <div v-if="report.error" class="banner bad">{{ report.error }}</div>
          <div><div class="muted small" style="margin-bottom:4px">{{ t('sf.report_reason') }}</div>
            <label v-for="r in reasons" :key="r" class="opt"><input type="radio" name="reason" :value="r" v-model="report.reason" /><span class="grow">{{ t('rr.' + r) }}</span></label></div>
          <label class="field"><span>{{ t('sf.report_detail') }}</span><textarea v-model="report.detail" rows="3" maxlength="500"></textarea></label>
          <label class="field"><span>{{ t('sf.report_contact') }}</span><input v-model="report.contact" maxlength="80" /></label>
        </div>
        <div class="sheet-foot row">
          <button type="button" class="btn grow" @click="ui.report = false">{{ report.done ? t('close') : t('cancel') }}</button>
          <button v-if="!report.done" class="btn primary grow" :disabled="report.busy || !report.reason || (report.reason === 'other' && !report.detail.trim())">{{ t('sf.report_send') }}</button>
        </div>
      </form>
    </div>

    <div v-if="ownSite() && !tb" class="powered" data-testid="powered">{{ t('site.powered') }}</div>
    <div v-if="ui.toast" class="toast">{{ ui.toast }}</div>
    <CustomerTabs v-if="!tb" active="home" class="shoptabbar" />
    </HmPlatformParts>
  </div>
</template>

<style scoped>
.runstrips { display: grid; grid-template-columns: minmax(0, 1fr); }
.runstrip { display: flex; align-items: center; gap: 8px; padding: 9px 14px; background: linear-gradient(90deg, #f6e2a8, #e9c46a); color: #5a1010;
  font-weight: 700; font-size: 14px; text-decoration: none; border-bottom: 1px solid rgba(90, 16, 16, .12); }
.runstrip .grow { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.addbanner { position: sticky; top: 0; z-index: 20; display: flex; align-items: center; gap: 10px; padding: 10px 14px;
  background: linear-gradient(90deg, #f6e2a8, #e9c46a); color: #5a1010; font-weight: 700; font-size: 14px; }

/* the cart sheet: a header, the baskets, the dishes and the fees; the cart bar sits in its foot */
.cartmask { padding-bottom: 0; }
.cartsheet { max-height: min(80vh, 700px); overflow: hidden; padding-bottom: calc(74px + env(safe-area-inset-bottom)); background: #fff; }
.carthead { display: flex; align-items: flex-start; gap: 12px; padding: 16px 16px 12px; border-bottom: 1px solid #f1ebe2; }
.carthead h2 { font-size: 18px; display: flex; align-items: center; gap: 8px; }
.carthead .cnt { font-size: 12px; font-weight: 500; color: var(--muted); background: #f3eee7; border-radius: 6px; padding: 0 7px; line-height: 20px; }
.carthead p { margin: 4px 0 0; font-size: 12px; color: var(--muted); }
.carthead .x { flex: none; width: 36px; height: 36px; border: 0; border-radius: 50%; background: #f3eee7; color: var(--muted); display: grid; place-items: center; cursor: pointer; padding: 0; }

/* A template of its own colours (look="brand"): the platform's parts (the
   cart bar, the cart beside the goods, the offers) take the colour scheme's
   main colour where the marketplace's look has its red, gold and paper.
   They were left with no colour at all there: a white checkout button on a
   white bar, no count on the basket, sheets with no background (review
   21f1e0c F15-1). --on-red is what is written on the main colour. */
.hm-brand { --red: var(--brand); --red-deep: var(--brand-dark); --red-light: var(--brand); --soft-red: var(--brand-soft);
  --gold: var(--brand-soft); --gold-soft: var(--brand-soft); --paper: var(--hm-surface, #fff); --red-bg: var(--brand);
  --on-red: var(--hm-on-brand, #fff); }

/* the offers: tickets with a red stub */
.promosheet { background: var(--paper); max-height: min(80vh, 640px); overflow: hidden; }
.promosheet .carthead { background: var(--red-bg); color: var(--on-red, #fff); border-bottom: 0; border-radius: inherit; border-end-start-radius: 0; border-end-end-radius: 0; }
.promosheet .carthead h2 { color: var(--on-red, #fff); }
.promosheet .carthead .cnt { color: var(--on-red, #fff); background: rgba(255, 255, 255, .2); }
.promosheet .carthead p { color: rgba(255, 255, 255, .85); }
.promosheet .carthead .x { background: rgba(255, 255, 255, .18); color: #fff; }
.tickets { overflow-y: auto; padding: 14px 16px calc(18px + env(safe-area-inset-bottom)); display: grid; gap: 10px; }
.ticket { position: relative; display: flex; min-height: 84px; background: #fff; border-radius: 12px; box-shadow: 0 1px 6px rgba(59, 31, 20, .08); overflow: hidden; }
.stub { flex: none; width: 104px; display: grid; place-content: center; justify-items: center; gap: 2px; padding: 8px 6px; text-align: center; color: var(--on-red, #fff); background: linear-gradient(150deg, var(--red-light, #b8382a), var(--red)); position: relative; }
.stub.free_delivery { color: #fff; background: linear-gradient(150deg, #d9a43c, #c08a22); }
/* the punched edge between the stub and the rule */
.stub::after { content: ''; position: absolute; top: 6px; bottom: 6px; inset-inline-end: -4px; width: 8px; background: radial-gradient(circle at 4px 5px, #fff 3px, transparent 3.5px) 0 0 / 8px 10px repeat-y; }
.stub b { font-size: 22px; line-height: 1.1; font-weight: 700; font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
.stub small { font-size: 11px; opacity: .92; line-height: 1.3; }
.rule { flex: 1; min-width: 0; padding: 12px 14px; padding-inline-start: 18px; display: flex; flex-direction: column; justify-content: center; gap: 3px; }
.rule .nm { font-size: 15px; font-weight: 600; color: var(--ink); overflow-wrap: anywhere; }
.rule .lbl { align-self: flex-start; font-size: 12px; line-height: 20px; padding: 0 7px; border-radius: 5px; background: #fbe3dc; color: var(--red); }
.rule .when { font-size: 12px; color: var(--muted); }
.rule .when.idle { color: var(--warn); }
.ticket.idle .stub { filter: grayscale(.6); opacity: .8; }
@media (min-width: 768px) { .promosheet { max-width: 480px; } }

.powered { text-align: center; color: var(--muted); font-size: 12px; padding: 14px 0 calc(var(--tabbar-h, 56px) + 24px); }
@media (min-width: 768px) { .powered { padding-bottom: 96px; } }
.toast { position: fixed; left: 50%; bottom: 96px; transform: translateX(-50%); background: rgba(0,0,0,.8); color: #fff; padding: 8px 16px; border-radius: 999px; font-size: 14px; z-index: 90; }

/* on a phone the customer's navigation lies under the cart bar, and the
   sheets and the toast stand above both. --tabs is its height in every
   look (0 at a table, which has none): set on the marketplace's look only,
   a template of its own colours lost its toast off the screen and had its
   foot under the cart bar (review 21f1e0c F15-2) */
.hm-page { --tabs: 0px; }
.shoptabbar { display: none; }
@media (max-width: 767.98px) {
  .hm-page.tabbed { --tabs: calc(var(--tabbar-h) + env(safe-area-inset-bottom)); }
  .shoptabbar { display: block; }
  .cartmask { padding-bottom: var(--tabs); }
  .toast { bottom: calc(96px + var(--tabs)); }
}
@media (min-width: 768px) {
  .cartmask { padding: 0; align-items: flex-end; }
  .cartsheet { border-radius: 16px 16px 0 0; }
}
</style>

<script setup lang="ts">
// The platform's own layers over a template's page: the item page, the
// choices sheet, the cart sheet, the outlets, the address book, the offers,
// the report form, the toast and the customer's tabs on a phone. <HmPage>
// draws this inside the guard (guard.ts): a component of its own, so that
// what breaks while drawing it is caught there. Written straight into the
// guard's slot it was the guard's own drawing, which it does not hear of,
// and a broken offer sent the store back to the classic template and was
// counted against the one on screen (review d70f746 F15+F16-1).
import { computed, defineAsyncComponent } from 'vue'
import { addLine } from '../../../cart'
import { customer } from '../../../customer'
import { sn, t } from '../../../i18n'
import { hasChoices } from '../../../notes'
import { ownSite } from '../../../site'
import ChoiceSheet from '../../../views/ChoiceSheet.vue'
import CartPanel from '../../../views/CartPanel.vue'
import DishDetail from '../../../views/DishDetail.vue'
import CustomerTabs from '../../../views/me/CustomerTabs.vue'
import { useShell } from '../shell'
import HmDealsSheet from './HmDealsSheet.vue'
import HmReportSheet from './HmReportSheet.vue'
import HmTableRound from './HmTableRound.vue'

const AddressSheet = defineAsyncComponent(() => import('../../../views/AddressSheet.vue'))
const OutletSwitch = defineAsyncComponent(() => import('../../../views/OutletSwitch.vue'))

const sh = useShell()
// a table's page (the qr and ipad channels)
const tb = sh.table
const ui = sh.ui
const store = computed(() => sh.store.value)
const cur = computed(() => sh.currency.value)
const slug = sh.slug
const appendTok = sh.append.tok
const count = computed(() => sh.sums.value.count)
const mapMode = computed(() => store.value.branch.zone_mode === 'map')
const shopPin = computed(() => { const b = store.value.branch; return b.lat != null && b.lng != null ? { lat: b.lat, lng: b.lng, name: sn(b), country: b.country_code } : null })
const chain = computed(() => !ownSite() && store.value.chain && (store.value.chain.outlets ?? 0) > 1 ? store.value.chain : null)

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
</script>

<template>
  <AddressSheet v-if="ui.addresses" manage :slug="mapMode ? slug : undefined" :currency="cur" :shop="shopPin" :country="store.branch.country_code" :fields="store.branch.contact_fields" @close="ui.addresses = false" />

  <!-- the dish page -->
  <DishDetail v-if="ui.dish" :item="ui.dish" :currency="cur" :can-order="sh.orderable(ui.dish)" :look="sh.lookOnly.value" :qty="sh.qtyOf(ui.dish.id)"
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
  <HmDealsSheet v-if="ui.deals" />
  <HmReportSheet v-if="ui.report" />

  <div v-if="ownSite() && !tb" class="powered" data-testid="powered">{{ t('site.powered') }}</div>
  <div v-if="ui.toast" class="toast">{{ ui.toast }}</div>
  <CustomerTabs v-if="!tb" active="home" class="shoptabbar" />
</template>

<style scoped>
/* the cart sheet: a header, the baskets, the dishes and the fees; the cart bar sits in its foot */
.cartmask { padding-bottom: 0; }
.cartsheet { max-height: min(80vh, 700px); overflow: hidden; padding-bottom: calc(74px + env(safe-area-inset-bottom)); background: #fff; }
.carthead { display: flex; align-items: flex-start; gap: 12px; padding: 16px 16px 12px; border-bottom: 1px solid #f1ebe2; }
.carthead h2 { font-size: 18px; display: flex; align-items: center; gap: 8px; }
.carthead .cnt { font-size: 12px; font-weight: 500; color: var(--muted); background: #f3eee7; border-radius: 6px; padding: 0 7px; line-height: 20px; }
.carthead p { margin: 4px 0 0; font-size: 12px; color: var(--muted); }
.carthead .x { flex: none; width: 36px; height: 36px; border: 0; border-radius: 50%; background: #f3eee7; color: var(--muted); display: grid; place-items: center; cursor: pointer; padding: 0; }

.powered { text-align: center; color: var(--muted); font-size: 12px; padding: 14px 0 calc(var(--tabbar-h, 56px) + 24px); }
@media (min-width: 768px) { .powered { padding-bottom: 96px; } }
.toast { position: fixed; left: 50%; bottom: 96px; transform: translateX(-50%); background: rgba(0,0,0,.8); color: #fff; padding: 8px 16px; border-radius: 999px; font-size: 14px; z-index: 90; }

/* on a phone the sheets and the toast stand above the customer's navigation
   and the cart bar (--tabs, HmPage.vue) */
.shoptabbar { display: none; }
@media (max-width: 767.98px) {
  .shoptabbar { display: block; }
  .cartmask { padding-bottom: var(--tabs); }
  .toast { bottom: calc(96px + var(--tabs)); }
}
@media (min-width: 768px) {
  .cartmask { padding: 0; align-items: flex-end; }
  .cartsheet { border-radius: 16px 16px 0 0; }
}
</style>

<script setup lang="ts">
// The cart bar (必用): what the cart costs now, what it would have cost, the
// offer it earns and the next one, and the way to checkout. place="bottom" is
// the bar along the foot of the screen; "side" the cart beside the goods on a
// tablet or a computer, with the cart's lines in it. The numbers are the
// platform's (src/cartSums.ts): a template places the bar, never works them out.
// At a table (the qr and ipad channels) the bar sends the round to the kitchen;
// "side" there (SDK 1.1) is the round itself beside the goods, always open.
import { computed } from 'vue'
import { customer } from '../../../customer'
import { mn, money, promoLabel, t } from '../../../i18n'
import CartPanel from '../../../views/CartPanel.vue'
import HmTableRound from './HmTableRound.vue'
import { useShell } from '../shell'
import { notTaking } from '../taking'

withDefaults(defineProps<{ place?: 'bottom' | 'side' }>(), { place: 'bottom' })
const sh = useShell()
const ui = sh.ui
const store = computed(() => sh.store.value)
const cur = computed(() => sh.currency.value)
const s = computed(() => sh.sums.value)
const deal = computed(() => ({ promo: s.value.promo, off: s.value.off, now: s.value.now }))
const count = computed(() => s.value.count)
const subtotal = computed(() => s.value.subtotal)
const goods = computed(() => s.value.goods)
const nextPromo = computed(() => s.value.next)
const minimum = computed(() => sh.minimum.value)
const missing = computed(() => sh.missing.value)
const appendTok = sh.append.tok
// adding to a group order: the button puts the goods into it (with nothing
// chosen it takes the customer's own out again)
const goLabel = computed(() => sh.gorder.id ? t(count.value || !sh.gorder.mine.value ? 'ug.go.bar' : 'ug.go.bar_none') : appendTok ? t('ao.c.go') : t('checkout'))
// ordering in a store's 拼单 (SDK 1.2.4): the bar says its fee and minimum, and that it closed
const run = sh.run
// (adding to a group order it is the group order that takes goods or not,
// also while the store does not: the button says what it does; review
// d70f746 F15+F16-11)
const notNow = computed(() => sh.gorder.id ? '' : notTaking(sh))
</script>

<template>
  <!-- at a table: this round, and the way to send it to the kitchen (looked over first) -->
  <template v-if="sh.table">
    <!-- beside the goods (SDK 1.1): the round always open, sent from here -->
    <div v-if="place === 'side'" class="hm-cart hm-round-at" data-hm="cart"><HmTableRound inline /></div>
    <div v-else-if="count > 0" class="hm-cart dbar" data-hm="cart">
      <button class="btn" @click="ui.cart = true">{{ t('cart') }} · {{ count }}</button>
      <span class="price bold grow right">{{ money(deal.now, cur) }}</span>
      <button class="btn primary" @click="ui.cart = true">{{ t('send_to_kitchen') }}</button>
    </div>
  </template>

  <!-- the store takes no orders online (客户端下单 off): no cart; beside the goods, how to order -->
  <div v-else-if="sh.lookOnly.value && place === 'side'" class="card hm-side" data-hm="cart" data-testid="side-look-only">
    <h2>{{ t('sf.look_only') }}</h2>
    <div class="look">
      <p class="small muted">{{ t('sf.look_only_hint') }}</p>
      <a v-if="store.branch.phone" class="btn block" :href="`tel:${store.branch.phone}`">☎ <bdi>{{ store.branch.phone }}</bdi></a>
    </div>
  </div>
  <!-- (along the foot there is nothing then) -->
  <template v-else-if="sh.lookOnly.value" />

  <!-- the cart beside the menu on a computer -->
  <div v-else-if="place === 'side'" class="card hm-side" data-hm="cart">
    <h2>{{ t('cart') }}<span v-if="count" class="cnt" data-testid="side-count">{{ count }}</span></h2>
    <CartPanel :store="store" :items="sh.items.value" :currency="cur" :orderable="sh.orderable" :memory="customer.verified" />
    <div class="foot">
      <div v-if="count" class="sumline">
        <b class="now">{{ money(deal.now, cur) }}</b>
        <s v-if="deal.off" class="was">{{ money(subtotal, cur) }}</s>
      </div>
      <div v-if="count && (deal.promo || deal.off)" class="got" data-testid="side-deal"><template v-if="deal.promo">{{ t('sf.got_promo', { name: promoLabel(deal.promo, cur) }) }}</template><template v-if="deal.off"><template v-if="deal.promo"> · </template>{{ t('sf.saved', { amt: money(deal.off, cur) }) }}</template></div>
      <div v-if="count && minimum > subtotal" class="small muted">{{ t('below_min', { amt: money(minimum - subtotal, cur) }) }}</div>
      <div v-else-if="nextPromo" class="small" style="color:var(--brand-dark)">{{ t('more_for_promo', { amt: money(nextPromo.threshold - goods, cur), name: promoLabel(nextPromo, cur) }) }}</div>
      <button v-if="count && missing.length" class="btn block big must" data-testid="required-missing" @click="sh.toRequired()">{{ t('sf.required_pick') }} · {{ mn(missing[0]) }}</button>
      <button v-else class="btn primary block big" data-testid="go-checkout" :disabled="sh.blocked.value" @click="sh.checkout()">{{ goLabel }}<template v-if="count"> · {{ money(deal.now, cur) }}</template></button>
    </div>
  </div>

  <!-- the bar: the basket, the sums, the checkout button -->
  <div v-else class="hm-cart bottombar cartbar" :class="{ over: ui.cart }" data-hm="cart">
    <div>
      <button class="bag" :class="{ empty: !count }" :aria-label="t('cart')" data-testid="open-cart" @click="ui.cart = !ui.cart && count > 0">
        <svg viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M3.5 9.5h17l-1.7 9.3a1.6 1.6 0 0 1-1.6 1.3H6.8a1.6 1.6 0 0 1-1.6-1.3z" /><path d="m8.5 9.5 3-5.5M15.5 9.5l-3-5.5M9.5 13.5v3M14.5 13.5v3" /></svg>
        <span v-if="count" class="n" data-testid="cart-count">{{ count }}</span>
      </button>
      <div class="sums" @click="ui.cart = !ui.cart && count > 0">
        <div class="line1">
          <b class="amt" data-testid="cart-total">{{ money(deal.now, cur) }}</b>
          <s v-if="deal.off" class="was" data-testid="cart-was">{{ money(subtotal, cur) }}</s>
          <span v-if="deal.promo || deal.off" class="got" data-testid="cart-deal">{{ deal.off || !deal.promo ? t('sf.saved', { amt: money(deal.off, cur) }) : promoLabel(deal.promo, cur) }}</span>
        </div>
        <div class="hint">
          <template v-if="!count">{{ run?.hint.value || t('cart_empty') }}</template>
          <span v-else-if="sh.hasUnavailable.value" class="bad">{{ t('sf.has_unavailable') }}</span>
          <template v-else-if="minimum > subtotal">{{ t('below_min', { amt: money(minimum - subtotal, cur) }) }}</template>
          <template v-else-if="nextPromo">{{ t('more_for_promo', { amt: money(nextPromo.threshold - goods, cur), name: promoLabel(nextPromo, cur) }) }}</template>
          <template v-else-if="deal.promo">{{ t('sf.got_promo', { name: promoLabel(deal.promo, cur) }) }}</template>
        </div>
      </div>
      <button v-if="count && missing.length" class="go must" data-testid="required-missing" @click="sh.toRequired()">{{ t('sf.required_pick') }}</button>
      <button v-else class="btn primary go" :disabled="sh.blocked.value" data-testid="go-checkout-bar" @click="sh.checkout()">{{ notNow || goLabel }}</button>
    </div>
  </div>
</template>

<style scoped>
/* at a table: a white bar along the foot */
.dbar { position: sticky; bottom: 0; display: flex; align-items: center; gap: 10px; padding: 12px 14px calc(12px + env(safe-area-inset-bottom));
  background: #fff; border-top: 1px solid var(--line); z-index: 20; }

/* the cart bar: a white card with the basket, the sums and the checkout button */
.hm-cart.bottombar.cartbar { background: none; border: 0; pointer-events: none; z-index: 30; }
.hm-cart.bottombar.cartbar.over { z-index: 70; }
.hm-cart.bottombar.cartbar > div { pointer-events: auto; display: flex; align-items: center; gap: 12px; max-width: 560px; height: 64px; margin: 0 auto calc(10px + env(safe-area-inset-bottom)); padding: 0 8px;
  width: calc(100% - 24px); background: #fff; color: var(--ink); border: 0; border-radius: 14px; box-shadow: 0 4px 18px rgba(59, 31, 20, .16); }
.hm-cart.bottombar.cartbar.over > div { box-shadow: none; }
/* on a phone it stands on the customer's tabs */
@media (max-width: 767.98px) { .hm-cart.bottombar.cartbar { bottom: var(--tabbar-h); } }
.bag { position: relative; flex: none; width: 48px; height: 48px; border: 0; border-radius: 12px; background: var(--soft-red); color: var(--red); display: grid; place-items: center; cursor: pointer; padding: 0; }
.bag.empty { background: #f1ece4; color: #b5a998; }
.bag .n { position: absolute; top: -7px; inset-inline-end: -9px; min-width: 22px; height: 20px; padding: 0 6px; border-radius: 999px; background: var(--red); color: var(--on-red, #fff); font-size: 12px; font-weight: 700; line-height: 20px; border: 2px solid #fff; box-sizing: content-box; }
.sums { flex: 1; min-width: 0; cursor: pointer; }
.line1 { display: flex; align-items: baseline; gap: 6px; min-width: 0; white-space: nowrap; }
.amt { font-size: 20px; font-weight: 700; line-height: 1.2; font-variant-numeric: tabular-nums; }
.was { color: #a9998a; font-size: 12px; font-variant-numeric: tabular-nums; }
.line1 .got { min-width: 0; overflow: hidden; text-overflow: ellipsis; align-self: center; font-size: 11px; line-height: 16px; padding: 0 5px; border-radius: 4px; background: var(--soft-red); color: var(--red); font-weight: 600; }
.hint { color: var(--muted); font-size: 12px; line-height: 1.4; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; margin-top: 1px; }
.hint .bad { color: var(--bad); }
.go { flex: none; height: 46px; min-width: 88px; padding: 0 16px; border: 0; border-radius: 10px; font-size: 16px; font-weight: 700; cursor: pointer; }
.btn.go { background: var(--red); border-color: var(--red); color: var(--on-red, #fff); }
.btn.go:disabled { background: #d9cfc3; border-color: #d9cfc3; color: #fff; opacity: 1; }
.go.must { background: var(--gold); color: var(--red-deep); }

/* the cart beside the goods */
.hm-side { display: flex; flex-direction: column; padding: 0; max-height: calc(100vh - 24px - var(--hm-top, 0px)); overflow: hidden; background: var(--side, var(--paper)); color: var(--ink); border: 1px solid #efe3d1; border-radius: 14px; box-shadow: 0 2px 12px rgba(59, 31, 20, .05); }
.hm-side h2 { padding: 14px 16px 0; font-size: 17px; display: flex; align-items: center; justify-content: space-between; }
.hm-side h2 .cnt { font-size: 12px; font-weight: 600; color: #8a5a12; background: var(--gold-soft); border-radius: 6px; padding: 0 8px; line-height: 20px; }
.hm-side .foot { display: grid; gap: 8px; padding: 14px 16px 16px; border-top: 1px solid #efe3d1; }
.hm-side .look { display: grid; gap: 12px; padding: 6px 16px 16px; }
.hm-side .look p { margin: 0; }
.hm-side .sumline { display: flex; align-items: baseline; gap: 8px; }
.hm-side .now { font-size: 24px; font-variant-numeric: tabular-nums; }
.hm-side .was { font-size: 13px; }
.hm-side .got { font-size: 12px; color: var(--red); background: var(--soft-red, #fbe3dc); border-radius: 8px; padding: 7px 10px; }
.hm-side .btn.primary { background: var(--red); border-color: var(--red); color: var(--on-red, #fff); border-radius: 10px; min-height: 46px; }
.hm-side .btn.primary:disabled { background: #d9cfc3; border-color: #d9cfc3; color: #fff; opacity: 1; }
.hm-side .must { background: var(--gold); border-color: var(--gold); color: var(--red-deep); }
</style>

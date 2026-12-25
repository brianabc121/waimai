<script setup lang="ts">
// Every offer of the store as a ticket: what it gives on the left, its rule
// on the right. A component of its own (HmPlatformLayers.vue): an offer that
// cannot be drawn takes this sheet away, not the cart and the item page too.
import { computed } from 'vue'
import { isDishPromo } from '../../../dishPromo'
import { money, mn, promoLabel, t } from '../../../i18n'
import { promoHours } from '../../../offerText'
import { useShell } from '../shell'

const sh = useShell()
const ui = sh.ui
const cur = computed(() => sh.currency.value)
</script>

<template>
<div class="sheet-mask" @click.self="ui.deals = false">
  <div class="sheet promosheet" data-testid="promo-sheet">
    <div class="carthead">
      <div class="grow">
        <h2>{{ t('sf.promos') }}<span class="cnt">{{ sh.promos.value.length }}</span></h2>
        <p>{{ t('sf.promo_tip') }}</p>
      </div>
      <button class="x" :aria-label="t('close')" @click="ui.deals = false">
        <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M6 6l12 12M18 6 6 18" /></svg></button>
    </div>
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
</template>

<style scoped>
.carthead { display: flex; align-items: flex-start; gap: 12px; padding: 16px 16px 12px; border-bottom: 1px solid #f1ebe2; }
.carthead h2 { font-size: 18px; display: flex; align-items: center; gap: 8px; }
.carthead .cnt { font-size: 12px; font-weight: 500; color: var(--muted); background: #f3eee7; border-radius: 6px; padding: 0 7px; line-height: 20px; }
.carthead p { margin: 4px 0 0; font-size: 12px; color: var(--muted); }
.carthead .x { flex: none; width: 36px; height: 36px; border: 0; border-radius: 50%; background: #f3eee7; color: var(--muted); display: grid; place-items: center; cursor: pointer; padding: 0; }

/* the offers: tickets with a red stub */
.promosheet { background: var(--paper); max-height: min(80vh, 640px); overflow: hidden; }
.promosheet .carthead { background: var(--red-bg); color: var(--on-red, #fff); border-bottom: 0; border-radius: inherit; border-end-start-radius: 0; border-end-end-radius: 0; }
.promosheet .carthead h2 { color: var(--on-red, #fff); }
.promosheet .carthead .cnt { color: var(--on-red, #fff); background: rgba(255, 255, 255, .2); }
.promosheet .carthead p { color: var(--on-red, #fff); opacity: .85; }
.promosheet .carthead .x { background: rgba(255, 255, 255, .18); color: var(--on-red, #fff); }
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
.rule .lbl { align-self: flex-start; font-size: 12px; line-height: 20px; padding: 0 7px; border-radius: 5px; background: var(--soft-red, #fbe3dc); color: var(--red); }
.rule .when { font-size: 12px; color: var(--muted); }
.rule .when.idle { color: var(--warn); }
.ticket.idle .stub { filter: grayscale(.6); opacity: .8; }
@media (min-width: 768px) { .promosheet { max-width: 480px; } }
</style>

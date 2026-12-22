<script setup lang="ts">
// Tonight's offer (block "tonight"): the store's offer on the whole order
// that runs at night (one with hours each day first), its rule big, how
// long it still runs (or when it starts) counted down by the second, and
// how much more takes the cart to the next offer. The owner may write the
// sticker. Tapping it opens every offer.
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { money, showDeals, t, useCart, useDeals, useStore, type PageSection } from '@hm/theme'
import { clock, running, storeSeconds, within } from '../clock'

const props = defineProps<{ section: PageSection }>()
const deals = useDeals()
const cart = useCart()
const store = useStore()
const deal = computed(() => {
  const all = deals.orderDeals
  return all.find(d => d.daily && d.liveNow) ?? all.find(d => d.daily) ?? all.find(d => d.liveNow) ?? null
})
const sticker = computed(() => String(props.section.settings.sticker || '') || t('night.sticker'))
const now = ref(storeSeconds(store.value.timezone))
let tick = 0
onMounted(() => { tick = window.setInterval(() => { now.value = storeSeconds(store.value.timezone) }, 1000) })
onBeforeUnmount(() => window.clearInterval(tick))
const when = computed(() => {
  const x = deal.value, d = x?.daily
  if (!x || !d) return ''
  // counted down only while it really runs, and no longer than to its end
  const left = running(d, now.value, x.liveNow, x.endsAt ? (Date.parse(x.endsAt) - Date.now()) / 1000 : null)
  if (left !== null) return t('night.left', { time: clock(left) })
  return within(d, now.value).inside ? '' : t('night.starts', { time: d.from })
})
</script>

<template>
  <section v-if="deal" class="nt-tonight">
    <button type="button" class="nt-tn" @click="showDeals()">
      <span class="nt-kicker">{{ t('night.tonight') }}<template v-if="deal.daily"> · {{ deal.daily.from }}–{{ deal.daily.to }}</template></span>
      <strong class="nt-rule">{{ deal.label }}</strong>
      <span class="nt-when">
        <b v-if="when" class="nt-clock">{{ when }}</b>
        <span v-if="cart.nextDeal">{{ t('night.gap', { amt: money(cart.nextDeal.gap), label: cart.nextDeal.label }) }}</span>
        <span v-else-if="deals.all.length > 1">{{ t('sf.promos_n', { n: deals.all.length }) }}</span>
      </span>
      <span class="nt-sticker" aria-hidden="true">{{ sticker }}</span>
    </button>
  </section>
</template>

<style scoped>
.nt-tonight { padding: 12px 16px 4px; }
.nt-tn { position: relative; display: flex; flex-direction: column; gap: 6px; width: 100%; padding: 16px 18px; overflow: hidden; border: 1.5px solid var(--hm-brand); border-radius: calc(var(--hm-radius) + 4px); text-align: start; cursor: pointer; font: inherit;
  color: var(--hm-ink); background: radial-gradient(120% 140% at 100% 0%, color-mix(in srgb, var(--hm-brand) 26%, transparent), transparent 60%), var(--hm-surface);
  box-shadow: 0 0 18px color-mix(in srgb, var(--hm-brand) 35%, transparent), inset 0 0 22px color-mix(in srgb, var(--hm-brand) 12%, transparent); }
.nt-kicker { color: var(--hm-accent); font-size: 13px; font-weight: 700; letter-spacing: .12em; text-transform: uppercase; padding-inline-end: 96px; }
.nt-rule { font-size: 28px; line-height: 1.2; font-weight: 800; overflow-wrap: anywhere; }
.nt-when { display: flex; flex-wrap: wrap; align-items: baseline; gap: 4px 10px; color: var(--hm-muted); font-size: 14px; }
.nt-clock { color: var(--hm-accent); font-size: 18px; font-variant-numeric: tabular-nums; }
.nt-sticker { position: absolute; top: 12px; inset-inline-end: -26px; transform: rotate(14deg); padding: 3px 34px; background: var(--hm-brand); color: var(--hm-on-brand); font-size: 13px; font-weight: 800; box-shadow: 0 0 14px var(--hm-brand); }
[dir="rtl"] .nt-sticker { transform: rotate(-14deg); }
@media (prefers-reduced-motion: no-preference) {
  .nt-tn::after { content: ''; position: absolute; inset: 0; border-radius: inherit; pointer-events: none; box-shadow: inset 0 0 26px color-mix(in srgb, var(--hm-brand) 30%, transparent); opacity: 0; animation: nt-glow 3.2s ease-in-out infinite; }
  @keyframes nt-glow { 50% { opacity: 1; } }
}
</style>

<script setup lang="ts">
// The quick template's store page (the delivery channel): a plain head
// with the name, the language and one line of how the store stands (open
// until when, the minimum, the first offer), then the list, and the cart:
// along the foot on a phone, beside the list on a computer.
import { computed } from 'vue'
import {
  money, pickOutlet, showDeals, t, useChannel, useDeals, useStore,
  HmCartBar, HmLangButton, HmLink, HmPage, HmReportLink, HmSkipLink, HmStatusBar,
} from '@hm/theme'
import List from './List.vue'

const store = useStore()
const channel = useChannel()
const deals = useDeals()
const open = computed(() => store.value.status === 'open' && store.value.openNow)
const allDay = computed(() => store.value.hours.open === store.value.hours.close)
const firstDeal = computed(() => deals.orderDeals.find(d => d.liveNow) ?? null)
</script>

<template>
  <HmPage look="brand" class="qk">
    <HmSkipLink to="qk-goods" />
    <div class="qk-wrap">
      <div class="qk-main">
        <header class="qk-head">
          <div class="qk-line">
            <HmLink v-if="channel.inMall" to="mall" class="qk-back" :aria-label="t('ml.back_mall')">
              <svg viewBox="0 0 24 24" width="20" height="20" aria-hidden="true"><path d="M15 5l-7 7 7 7" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" /></svg>
            </HmLink>
            <h1>{{ store.name }}</h1>
            <HmLangButton class="qk-lang" />
          </div>
          <p class="qk-state">
            <span v-if="open" class="qk-open"><i aria-hidden="true"></i>{{ t('open') }}</span>
            <span v-if="open">{{ allDay ? t('quick.all_day') : t('quick.until', { time: store.hours.close }) }}</span>
            <span v-if="store.minOrder">{{ t('quick.min', { amt: money(store.minOrder) }) }}</span>
            <button v-if="firstDeal" type="button" class="qk-deal" @click="showDeals()">{{ firstDeal.label }}<template v-if="deals.all.length > 1"> · {{ t('sf.promos_n', { n: deals.all.length }) }}</template></button>
          </p>
          <button v-if="store.chain" type="button" class="qk-outlet" @click="pickOutlet()">{{ store.chain.outlet }} · {{ t('ls.os.switch') }}</button>
        </header>
        <HmStatusBar />
        <List />
        <footer class="qk-foot"><HmReportLink /></footer>
      </div>
      <aside class="qk-side"><HmCartBar place="side" /></aside>
    </div>
    <div class="qk-bar"><HmCartBar place="bottom" /></div>
  </HmPage>
</template>

<style scoped>
.qk { min-height: 100vh; background: var(--hm-bg); color: var(--hm-ink); font-family: var(--hm-font); padding-bottom: calc(96px + var(--tabs, 0px)); }
.qk-wrap { max-width: calc(var(--hm-page-w) + 48px); margin: 0 auto; }
.qk-main { min-width: 0; }
.qk-head { padding: 16px 16px 12px; }
.qk-line { display: flex; align-items: center; gap: 10px; }
.qk-back { flex: none; display: grid; place-items: center; width: 40px; height: 40px; margin-inline-start: -8px; border-radius: 999px; color: var(--hm-ink); }
.qk-line h1 { flex: 1; min-width: 0; margin: 0; font-size: 22px; line-height: 1.3; overflow-wrap: anywhere; }
.qk-lang { flex: none; min-height: 36px; padding: 0 12px; border: 1px solid var(--hm-line); border-radius: 999px; background: var(--hm-surface); color: var(--hm-ink); font: inherit; font-size: 14px; cursor: pointer; }
.qk-state { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 10px; margin: 6px 0 0; font-size: 14px; color: var(--hm-muted); }
.qk-open { display: inline-flex; align-items: center; gap: 6px; color: var(--hm-ink); font-weight: 600; }
.qk-open i { width: 8px; height: 8px; border-radius: 999px; background: var(--hm-brand); }
.qk-deal { min-height: 32px; padding: 0 10px; border: 1px solid var(--hm-line); border-radius: 999px; background: var(--hm-surface); color: var(--hm-accent); font: inherit; font-size: 13px; font-weight: 600; cursor: pointer; }
.qk-outlet { margin-top: 8px; min-height: 34px; padding: 0 12px; border: 1px solid var(--hm-line); border-radius: 999px; background: var(--hm-surface); color: var(--hm-ink); font: inherit; font-size: 13px; cursor: pointer; }
.qk-foot { text-align: center; padding: 24px 16px 8px; color: var(--hm-muted); }
.qk-foot :deep(button) { background: none; border: 0; color: inherit; text-decoration: underline; cursor: pointer; font: inherit; min-height: 32px; }
.qk-side { display: none; }
@media (min-width: 1100px) {
  .qk { padding-bottom: 24px; }
  .qk-wrap { display: grid; grid-template-columns: minmax(0, 1fr) 360px; gap: 24px; padding: 0 24px; }
  .qk-side { display: block; position: sticky; top: calc(12px + var(--hm-top, 0px)); align-self: start; margin-top: 16px; }
  .qk-bar { display: none; }
}
@media (min-width: 1600px) { .qk-wrap { grid-template-columns: minmax(0, 1fr) 400px; } }
</style>

<script setup lang="ts">
// The quick template's table page (the qr channel): the store and the table
// along the top with the language and the two views, then the list or what
// the table has ordered, and the bar that sends the round to the kitchen.
import { setTableView, t, useDeals, useStore, useTable, HmBill, HmCartBar, HmLangButton, HmPage, HmStatusBar } from '@hm/theme'
import List from './List.vue'

const store = useStore()
const table = useTable()
const deals = useDeals()
</script>

<template>
  <HmPage look="brand" class="qk qk-table">
    <header class="qk-top">
      <div class="qk-line">
        <h1>{{ store.name }}<span class="qk-at"> · {{ t('table') }} {{ table!.name }}</span></h1>
        <HmLangButton class="qk-lang" />
      </div>
      <div class="qk-views" role="tablist">
        <button type="button" role="tab" :aria-selected="table!.view === 'menu'" :class="{ on: table!.view === 'menu' }" @click="setTableView('menu')">{{ t('menu') }}</button>
        <button type="button" role="tab" :aria-selected="table!.view === 'bill'" :class="{ on: table!.view === 'bill' }" data-test="tab-bill" @click="setTableView('bill')">{{ t('ordered') }} · {{ table!.sent }}</button>
      </div>
    </header>
    <HmStatusBar part="state" />
    <div v-show="table!.view === 'menu'" class="qk-menu">
      <HmStatusBar part="note" />
      <p v-if="deals.all.length" class="qk-offers" data-test="dine-promos"><b>{{ t('ck.dine_offers') }}</b> · {{ deals.all.map(d => d.label).join(' · ') }}</p>
      <List />
      <HmCartBar />
    </div>
    <HmBill v-show="table!.view === 'bill'" />
  </HmPage>
</template>

<style scoped>
.qk { min-height: 100vh; background: var(--hm-bg); color: var(--hm-ink); font-family: var(--hm-font); }
.qk-top { padding: 12px 16px 10px; background: var(--hm-surface); border-bottom: 1px solid var(--hm-line); }
.qk-line { display: flex; align-items: center; gap: 10px; }
.qk-line h1 { flex: 1; min-width: 0; margin: 0; font-size: 18px; line-height: 1.3; overflow-wrap: anywhere; }
.qk-at { color: var(--hm-muted); font-weight: 500; }
.qk-lang { flex: none; min-height: 36px; padding: 0 12px; border: 1px solid var(--hm-line); border-radius: 999px; background: var(--hm-surface); color: var(--hm-ink); font: inherit; font-size: 14px; cursor: pointer; }
.qk-views { display: flex; gap: 8px; margin-top: 10px; }
.qk-views button { flex: 1; min-height: 40px; border-radius: var(--hm-radius); border: 1px solid var(--hm-line); background: var(--hm-bg); color: var(--hm-ink); font: inherit; font-weight: 600; cursor: pointer; }
.qk-views button.on { background: var(--hm-brand); border-color: var(--hm-brand); color: var(--hm-on-brand); }
.qk-menu { padding-top: 12px; }
.qk-offers { margin: 0 16px 12px; padding: 8px 12px; border-radius: var(--hm-radius); background: var(--hm-surface); color: var(--hm-accent); font-size: 13px; overflow-wrap: anywhere; }
.qk-menu :deep(.qk-tabs) { top: 0; }
</style>

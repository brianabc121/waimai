<script setup lang="ts">
// The gallery template's table page (the qr channel): the store and the
// table along the top with the language and the two views, then the goods
// in big pictures or what the table has ordered, and the bar that sends the
// round to the kitchen.
import { onMounted } from 'vue'
import { setTableView, t, useDeals, useStore, useTable, HmBill, HmCartBar, HmImg, HmLangButton, HmPage, HmStatusBar } from '@hm/theme'
import Shelf from './Shelf.vue'
import { shelf } from './state'

const store = useStore()
const table = useTable()
const deals = useDeals()
onMounted(() => { shelf.q = ''; shelf.searching = false })
</script>

<template>
  <HmPage look="brand" class="gl gl-table">
    <header class="gl-top">
      <div class="gl-line">
        <HmImg v-if="store.logo" class="gl-logo" :src="store.logo" alt="" ratio="1" eager />
        <h1>{{ store.name }}<span class="gl-at"> · {{ t('table') }} {{ table!.name }}</span></h1>
        <HmLangButton />
      </div>
      <div class="gl-views" role="tablist">
        <button type="button" role="tab" :aria-selected="table!.view === 'menu'" :class="{ on: table!.view === 'menu' }" @click="setTableView('menu')">{{ t('menu') }}</button>
        <button type="button" role="tab" :aria-selected="table!.view === 'bill'" :class="{ on: table!.view === 'bill' }" data-test="tab-bill" @click="setTableView('bill')">{{ t('ordered') }} · {{ table!.sent }}</button>
      </div>
    </header>
    <HmStatusBar part="state" />
    <div v-show="table!.view === 'menu'">
      <HmStatusBar part="note" />
      <p v-if="deals.all.length" class="gl-offers" data-test="dine-promos"><b>{{ t('ck.dine_offers') }}</b> · {{ deals.all.map(d => d.label).join(' · ') }}</p>
      <Shelf />
      <HmCartBar />
    </div>
    <HmBill v-show="table!.view === 'bill'" />
  </HmPage>
</template>

<style scoped>
.gl { min-height: 100vh; background: var(--hm-bg); color: var(--hm-ink); font-family: var(--hm-font); }
.gl-top { background: var(--hm-surface); border-bottom: 1px solid var(--hm-line); padding: 12px max(16px, calc((100% - var(--hm-page-w)) / 2)) 10px; }
.gl-line { display: flex; align-items: center; gap: 10px; }
.gl-logo { flex: none; width: 40px; height: 40px; border-radius: 999px; }
.gl-line h1 { flex: 1; min-width: 0; font-size: 18px; line-height: 1.3; margin: 0; overflow-wrap: anywhere; }
.gl-at { color: var(--hm-muted); font-weight: 500; }
.gl-views { display: flex; gap: 8px; margin-top: 10px; }
.gl-views button { flex: 1; min-height: 40px; border-radius: 999px; border: 1px solid var(--hm-line); background: var(--hm-bg); color: var(--hm-ink); font: inherit; font-weight: 600; cursor: pointer; }
.gl-views button.on { background: var(--hm-brand); border-color: var(--hm-brand); color: var(--hm-on-brand); }
.gl-offers { max-width: var(--hm-page-w); margin: 10px auto 0; padding: 8px 14px; border-radius: var(--hm-radius); background: var(--hm-surface); color: var(--hm-accent); font-size: 13px; overflow-wrap: anywhere; margin-inline: max(16px, calc((100% - var(--hm-page-w)) / 2)); }
</style>

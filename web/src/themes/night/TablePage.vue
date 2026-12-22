<script setup lang="ts">
// The night template's table page (the qr channel): the store and the table
// along the top with the language and the two views, tonight's offer (when
// the owner keeps it), then every good or what the table has ordered, and
// the bar that sends the round to the kitchen.
import { computed } from 'vue'
import { setTableView, t, useDeals, useSections, useStore, useTable, HmBill, HmCartBar, HmLangButton, HmPage, HmStatusBar } from '@hm/theme'
import Menu from './Menu.vue'
import Tonight from './sections/Tonight.vue'
import { tonightDeal } from './clock'

const store = useStore()
const table = useTable()
const deals = useDeals()
const sections = useSections()
const tonight = computed(() => sections.value.find(s => s.type === 'tonight') ?? null)
// the block shows an offer on the whole order only: with none of those (an
// offer on one good, say) the table's offers are listed in a line instead of
// nothing at all (review 21f1e0c F15-20)
const tonightShows = computed(() => !!tonight.value && !!tonightDeal(deals.orderDeals))
</script>

<template>
  <HmPage class="nt nt-table">
    <header class="nt-top">
      <div class="nt-line">
        <h1>{{ store.name }}<span class="nt-at"> · {{ t('table') }} {{ table!.name }}</span></h1>
        <HmLangButton class="nt-lang" />
      </div>
      <div class="nt-views" role="tablist">
        <button type="button" role="tab" :aria-selected="table!.view === 'menu'" :class="{ on: table!.view === 'menu' }" @click="setTableView('menu')">{{ t('menu') }}</button>
        <button type="button" role="tab" :aria-selected="table!.view === 'bill'" :class="{ on: table!.view === 'bill' }" data-test="tab-bill" @click="setTableView('bill')">{{ t('ordered') }} · {{ table!.sent }}</button>
      </div>
    </header>
    <HmStatusBar part="state" />
    <div v-show="table!.view === 'menu'">
      <div class="nt-ink">
        <HmStatusBar part="note" />
        <Tonight v-if="tonight && tonightShows" :section="tonight" />
        <p v-else-if="deals.all.length" class="nt-offers" data-test="dine-promos"><b>{{ t('ck.dine_offers') }}</b> · {{ deals.all.map(d => d.label).join(' · ') }}</p>
        <Menu />
      </div>
      <HmCartBar />
    </div>
    <div v-show="table!.view === 'bill'" class="nt-paper"><HmBill /></div>
  </HmPage>
</template>

<style scoped>
/* light words on the template's own parts only (the platform's sheets keep theirs) */
.nt { min-height: 100vh; background: var(--hm-bg); font-family: var(--hm-font); }
.nt-top, .nt-ink { color: var(--hm-ink); color-scheme: dark; }
.nt-top { padding: 12px 16px 10px; border-bottom: 1px solid var(--hm-line); }
.nt-line { display: flex; align-items: center; gap: 10px; }
.nt-line h1 { flex: 1; min-width: 0; margin: 0; font-size: 18px; line-height: 1.3; overflow-wrap: anywhere; }
.nt-at { color: var(--hm-muted); font-weight: 500; }
.nt-lang { flex: none; min-height: 36px; padding: 0 12px; border: 1px solid var(--hm-line); border-radius: 999px; background: var(--hm-surface); color: var(--hm-ink); font: inherit; font-size: 14px; cursor: pointer; }
.nt-views { display: flex; gap: 8px; margin-top: 10px; }
.nt-views button { flex: 1; min-height: 40px; border-radius: var(--hm-radius); border: 1px solid var(--hm-line); background: var(--hm-surface); color: var(--hm-ink); font: inherit; font-weight: 600; cursor: pointer; }
.nt-views button.on { background: var(--hm-brand); border-color: var(--hm-brand); color: var(--hm-on-brand); }
.nt-offers { margin: 12px 16px 0; padding: 8px 12px; border-radius: var(--hm-radius); background: var(--hm-surface); color: var(--hm-accent); font-size: 13px; overflow-wrap: anywhere; }
.nt-paper { margin: 12px; border-radius: var(--hm-radius); background: #fbf8f4; color: #2a211c; overflow: hidden; }
</style>

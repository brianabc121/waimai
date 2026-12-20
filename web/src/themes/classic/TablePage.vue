<script setup lang="ts">
// The classic template's table page (the qr and ipad channels): the store and
// the table along the top with the language and the two views, the goods (the
// cover, the offers at the table and the owner's layout) or what the table
// has ordered, and the bar that sends the round to the kitchen. The colours
// are the colour scheme's main colour.
import { computed } from 'vue'
import {
  setTableView, t, useCart, useCatalog, useChannel, useDeals, useSettings, useStore, useTable,
  HmBill, HmCartBar, HmLangButton, HmPage, HmStatusBar, type ThemeItem,
} from '@hm/theme'
import MenuList from './sections/MenuList.vue'

const store = useStore()
const table = useTable()
const channel = useChannel()
const catalog = useCatalog()
const deals = useDeals()
const cart = useCart()
const settings = useSettings()
const ipad = computed(() => channel.value.channel === 'ipad')
// the owner's layout of the goods; a tablet's default is the grid
const layout = computed(() => {
  const v = settings.value.layout
  return v === 'list' || v === 'featured' || v === 'grid' ? v : ipad.value ? 'grid' : 'list'
})
// what an item comes with for free at the table (买赠)
const dealOf = (it: ThemeItem) => deals.gift(it.id).join(' · ')
</script>

<template>
  <HmPage look="brand" :class="ipad ? 'tablet' : 'phone wide'" style="padding-bottom:0">
    <div class="topbar">
      <div class="row between">
        <h1 class="row" style="gap:8px"><img v-if="store.logo" :src="store.logo" alt="" class="logo" />{{ store.name }}<span> · {{ t('table') }} {{ table!.name }}</span></h1>
        <HmLangButton class="lang" />
      </div>
      <div class="seg" style="margin-top:10px">
        <button :class="{ on: table!.view === 'menu' }" @click="setTableView('menu')">{{ t('menu') }}</button>
        <button :class="{ on: table!.view === 'bill' }" data-test="tab-bill" @click="setTableView('bill')">{{ t('ordered') }} · {{ table!.sent }}</button>
      </div>
    </div>

    <HmStatusBar part="state" />
    <div v-show="table!.view === 'menu'">
      <img v-if="store.cover" :src="store.cover" alt="" class="cover" />
      <HmStatusBar part="note" />
      <div class="section" v-if="deals.all.length" style="padding-bottom:0" data-test="dine-promos">
        <div class="banner warn"><b>{{ t('ck.dine_offers') }}</b> · {{ deals.all.map(d => d.label).join(' · ') }}</div></div>
      <div>
        <MenuList :categories="catalog.categories" :layout="layout" :qty-of="cart.qtyOf" :deal-of="dealOf"
          @add="it => cart.add(it.id)" @dec="it => cart.dec(it.id)" />
        <HmCartBar />
      </div>
    </div>
    <HmBill v-show="table!.view === 'bill'" />
  </HmPage>
</template>

<style scoped>
.tablet { min-height: 100vh; background: var(--bg); }
</style>

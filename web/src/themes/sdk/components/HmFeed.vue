<script setup lang="ts">
// The brand's posts (a ready-made block): an item in a post opens its page,
// an offer the store's offers.
import { defineAsyncComponent } from 'vue'
import { useShell } from '../shell'

const StoreFeed = defineAsyncComponent(() => import('../../../views/feed/StoreFeed.vue'))
const sh = useShell()
</script>

<template>
  <StoreFeed :slug="sh.slug" :latest="sh.store.value.feed?.latest" @item="sh.show($event)" @promos="sh.ui.deals = true" />
</template>

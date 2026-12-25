<script setup lang="ts">
// The site's root: the mall, or on a store's own page the store itself
// (docs/ORDER_TYPES_DESIGN.md §5.2).
import { defineAsyncComponent } from 'vue'
import { useRoute } from 'vue-router'
import { ownSite, ownSlug } from '../site'
import { storeKey } from '../storeKey'

const StoreShell = defineAsyncComponent(() => import('./StoreShell.vue'))
const MallHome = defineAsyncComponent(() => import('./mall/MallHome.vue'))

const route = useRoute()
</script>

<template>
  <StoreShell v-if="ownSite()" :key="storeKey('/', route.query)" :slug="ownSlug()" />
  <MallHome v-else />
</template>

<script setup lang="ts">
// The site's root: the mall, or on a store's own page the store itself
// (docs/ORDER_TYPES_DESIGN.md §5.2).
import { defineAsyncComponent } from 'vue'
import { ownSite, ownSlug } from '../site'

const StoreShell = defineAsyncComponent(() => import('./StoreShell.vue'))
const MallHome = defineAsyncComponent(() => import('./mall/MallHome.vue'))
</script>

<template>
  <StoreShell v-if="ownSite()" :slug="ownSlug()" />
  <MallHome v-else />
</template>

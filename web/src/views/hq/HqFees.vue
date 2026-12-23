<script setup lang="ts">
// The head office's 平台服务费 page (docs/PLATFORM_FEE_DESIGN.md §4.6,
// §13.4): the merchant's one fee book, with the lines of every store.
import { computed } from 'vue'
import { currentHQ } from '../../session'
import FeesView from '../FeesView.vue'

const hq = computed(() => currentHQ()!)
</script>

<template>
  <FeesView :key="hq.merchant_id" :hq="hq.merchant_id" />
</template>

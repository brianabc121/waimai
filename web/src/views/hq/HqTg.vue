<script setup lang="ts">
// The head office's 竞价推广 page (docs/MALL_ADS_DESIGN.md §18.7): the
// campaigns of the head office brands, their clicks, numbers and bills, on
// the merchant's one 推广金 book. The store's page, at the head office.
import { computed } from 'vue'
import { currentHQ } from '../../session'
import TgView from '../TgView.vue'

const hq = computed(() => currentHQ()!)
</script>

<template>
  <TgView :key="hq.merchant_id" :hq="hq.merchant_id" />
</template>

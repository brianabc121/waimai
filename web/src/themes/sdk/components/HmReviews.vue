<script setup lang="ts">
// The store's reviews with their summary, a page at a time (a ready-made block).
import { computed } from 'vue'
import StoreReviews from '../../../views/StoreReviews.vue'
import { useShell } from '../shell'

const sh = useShell()
const b = computed(() => sh.store.value.branch)
</script>

<template>
  <StoreReviews :slug="sh.slug" :summary="sh.store.value.rating" :timezone="b.timezone" :delivery="b.delivery_enabled" />
</template>

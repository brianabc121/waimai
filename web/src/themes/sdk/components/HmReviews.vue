<script setup lang="ts">
// The store's reviews: the score with its parts, the filters and a card a
// review, a page at a time (a ready-made block). Its colours are the
// template's own (--hm-*); a customer who is logged in deletes their own
// review here, and the store's score everywhere on the page follows
// (docs/STORE_REVIEW_DESIGN.md §4.3).
import { computed } from 'vue'
import StoreReviews from '../../../views/StoreReviews.vue'
import type { ReviewSummary } from '../../../types'
import { useShell } from '../shell'

const sh = useShell()
const b = computed(() => sh.store.value.branch)
const rescore = (s: ReviewSummary) => { sh.store.value = { ...sh.store.value, rating: s } }
</script>

<template>
  <StoreReviews :slug="sh.slug" :summary="sh.store.value.rating" :timezone="b.timezone" :delivery="b.delivery_enabled" @summary="rescore" />
</template>

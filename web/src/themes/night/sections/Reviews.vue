<script setup lang="ts">
// What customers said (block "reviews"): the platform's reviews, which take
// the colour scheme's colours.
import { t, HmReviews, type PageSection } from '@hm/theme'

defineProps<{ section: PageSection }>()
</script>

<template>
  <section class="nt-reviews">
    <h2>{{ t('sf.tab_reviews') }}</h2>
    <HmReviews />
  </section>
</template>

<style scoped>
.nt-reviews { padding: 20px 16px 0; }
.nt-reviews h2 { margin: 0 0 10px; font-size: 17px; }
</style>

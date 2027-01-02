<script setup lang="ts">
// What customers said (block "reviews").
import { t, HmReviews, type PageSection } from '@hm/theme'

defineProps<{ section: PageSection }>()
</script>

<template>
  <section class="gl-reviews">
    <h2>{{ t('sf.tab_reviews') }}</h2>
    <HmReviews />
  </section>
</template>

<style scoped>
.gl-reviews { max-width: calc(var(--hm-page-w) + 32px); margin: 24px auto 0; padding: 0 16px; }
.gl-reviews h2 { font-size: 18px; margin: 0 0 10px; }
</style>

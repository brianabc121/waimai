<script setup lang="ts">
// What customers said (block "reviews").
import { t, HmReviews, type PageSection } from '@hm/theme'

defineProps<{ section: PageSection }>()
</script>

<template>
  <section id="sy-reviews" class="sy-reviews">
    <h2>{{ t('sf.tab_reviews') }}</h2>
    <HmReviews />
  </section>
</template>

<style scoped>
.sy-reviews { max-width: calc(var(--hm-page-w) + 40px); margin: 0 auto; padding: calc(36px * var(--hm-density, 1)) 20px 0; scroll-margin-top: calc(64px + var(--hm-top, 0px)); }
.sy-reviews h2 { margin: 0 0 14px; font-size: clamp(24px, 5.5vw, 32px); font-weight: 600; }
</style>

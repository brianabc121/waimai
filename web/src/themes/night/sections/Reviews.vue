<script setup lang="ts">
// What customers said (block "reviews"), on a light card: the platform's
// reviews are drawn for a light page.
import { t, HmReviews, type PageSection } from '@hm/theme'

defineProps<{ section: PageSection }>()
</script>

<template>
  <section class="nt-reviews">
    <h2>{{ t('sf.tab_reviews') }}</h2>
    <div class="nt-paper"><HmReviews /></div>
  </section>
</template>

<style scoped>
.nt-reviews { padding: 20px 16px 0; }
.nt-reviews h2 { margin: 0 0 10px; font-size: 17px; }
.nt-paper { padding: 4px 12px; border-radius: var(--hm-radius); background: #fbf8f4; color: #2a211c; }
</style>

<script setup lang="ts">
// The store's promotional pictures and videos, one after another (block "media").
import { useMedia, HmMedia, type PageSection } from '@hm/theme'

defineProps<{ section: PageSection }>()
const media = useMedia()
</script>

<template>
  <section v-if="media.length" class="gl-media"><HmMedia /></section>
</template>

<style scoped>
.gl-media { max-width: calc(var(--hm-page-w) + 32px); margin: 16px auto 0; padding: 0 16px; }
.gl-media :deep(img), .gl-media :deep(video) { border-radius: var(--hm-radius); }
</style>

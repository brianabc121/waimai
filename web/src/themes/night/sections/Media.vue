<script setup lang="ts">
// The store's promotional pictures and videos, one after another (block "media").
import { useMedia, HmMedia, type PageSection } from '@hm/theme'

defineProps<{ section: PageSection }>()
const media = useMedia()
</script>

<template>
  <section v-if="media.length" class="nt-media"><HmMedia /></section>
</template>

<style scoped>
.nt-media { padding: 12px 16px 0; }
.nt-media :deep(img), .nt-media :deep(video) { border-radius: var(--hm-radius); }
</style>

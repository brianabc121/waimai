<script setup lang="ts">
// The store's promotional pictures and videos, played one after another, in
// the 16:9 frame every store page uses (a ready-made block; useMedia() has
// the same for a template that draws its own).
import { computed } from 'vue'
import MediaCarousel from '../../../views/MediaCarousel.vue'
import { useShell } from '../shell'

const sh = useShell()
const media = computed(() => sh.store.value.media ?? [])
</script>

<template>
  <MediaCarousel v-if="media.length" :media="media" />
</template>

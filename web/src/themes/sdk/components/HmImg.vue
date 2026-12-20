<script setup lang="ts">
// A picture (必用): one the platform gave, loaded when it comes near the
// screen, a quiet block when it is missing or broken. ratio is width / height
// ("16/9", "1"); alt says what it shows ("" for one that only decorates).
import { ref, watch } from 'vue'

const props = defineProps<{ src: string; alt: string; ratio?: string; eager?: boolean }>()
const broken = ref(false)
watch(() => props.src, () => { broken.value = false })
</script>

<template>
  <img v-if="src && !broken" class="hm-img" :src="src" :alt="alt" :loading="eager ? 'eager' : 'lazy'" decoding="async"
    :style="ratio ? { aspectRatio: ratio, objectFit: 'cover' } : undefined" @error="broken = true" />
  <span v-else class="hm-img hm-img-none" role="img" :aria-label="alt || undefined" :style="ratio ? { aspectRatio: ratio } : undefined"></span>
</template>

<style scoped>
.hm-img-none { display: block; background: var(--hm-line, #eee4da); }
</style>

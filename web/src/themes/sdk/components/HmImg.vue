<script setup lang="ts">
// A picture (必用): one the platform gave, loaded when it comes near the
// screen, a quiet block when it is missing or broken. ratio is width / height
// ("16/9", "1"); alt says what it shows ("" for one that only decorates).
// It looks how wide it is shown once it is on the page, and the browser then
// takes the lighter copy of the picture when that is sharp enough (an eager
// one is asked for at once, as it is).
import { onMounted, ref, watch } from 'vue'
import { vSmall } from '../../../pics'

const props = defineProps<{ src: string; alt: string; ratio?: string; eager?: boolean }>()
const broken = ref(false)
const img = ref<HTMLImageElement | null>(null)
const width = ref<number>()
const ready = ref(!!props.eager)
function look() {
  if (!props.eager && !width.value) width.value = img.value?.clientWidth || undefined
  ready.value = true
}
onMounted(look)
watch(() => props.src, () => { broken.value = false })
watch(() => props.src, look, { flush: 'post' })
</script>

<template>
  <img v-if="src && !broken" ref="img" v-small="width" class="hm-img" :src="ready ? src : undefined" :alt="alt" :loading="eager ? 'eager' : 'lazy'"
    decoding="async" :style="ratio ? { aspectRatio: ratio, objectFit: 'cover' } : undefined" @error="broken = true" />
  <span v-else class="hm-img hm-img-none" role="img" :aria-label="alt || undefined" :style="ratio ? { aspectRatio: ratio } : undefined"></span>
</template>

<style scoped>
.hm-img-none { display: block; background: var(--hm-line, #eee4da); }
</style>

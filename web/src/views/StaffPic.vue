<script setup lang="ts">
// A photo staff took, in a list: its small copy, brought down when it is
// scrolled near (docs/MERCHANT_PERF_DESIGN.md SD17). zoom: pressed, the photo
// itself over the page. full: the photo itself here.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { staffPhoto, zoomPhoto } from '../staffPhoto'

const props = defineProps<{ path: string; full?: boolean; zoom?: boolean }>()
const src = computed(() => staffPhoto(props.path, props.full))
// One that did not come (no signal, the server busy) is asked for again
// twice, and when the signal is back; meanwhile its box is empty.
const bad = ref(false)
let tries = 0, timer: ReturnType<typeof setTimeout> | undefined
const again = () => { clearTimeout(timer); bad.value = false }
function failed() {
  bad.value = true
  if (tries < 2) timer = setTimeout(again, [3000, 15000][tries++])
}
watch(src, () => { tries = 0; again() })
onMounted(() => addEventListener('online', again))
onBeforeUnmount(() => { clearTimeout(timer); removeEventListener('online', again) })
</script>

<template>
  <img :src="bad ? undefined : src" :loading="full ? 'eager' : 'lazy'" decoding="async" alt="" :style="zoom ? { cursor: 'zoom-in' } : undefined"
    @error="failed" @click="zoom && zoomPhoto(path)" />
</template>

<script setup lang="ts">
// The store's real page in a frame at a phone's, a tablet's or a computer's
// size, scaled to fit (docs/STORE_THEME_DESIGN.md §7.2, §7.3). It opens a
// preview link and is sent the look to show by postMessage ({type: 'hm:look'},
// StoreShell / TableShell take it), each time it changes and once the page
// says it is ready; so it changes as the owner changes things, without
// waiting for a save.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { t } from '../../i18n'
import type { StoreTheme, ThemePreview } from '../../types'
import { previewPath, SIZES, type Device } from './frame'

const props = defineProps<{ preview: ThemePreview | null; theme: StoreTheme | null; device: Device }>()
const frame = ref<HTMLIFrameElement | null>(null)
const box = ref<HTMLElement | null>(null)
const width = ref(800)
const src = computed(() => props.preview ? previewPath(props.preview) : '')
const size = computed(() => SIZES[props.device])
const scale = computed(() => Math.min(1, (width.value - 24) / size.value[0]))

function send() {
  const w = frame.value?.contentWindow
  if (!w || !props.theme) return
  w.postMessage({ type: 'hm:look', theme: JSON.parse(JSON.stringify(props.theme)) }, location.origin)
}
watch(() => props.theme, send, { deep: true })
function onMessage(e: MessageEvent) {
  if (e.origin === location.origin && e.source === frame.value?.contentWindow && (e.data as { type?: string } | null)?.type === 'hm:ready') send()
}
let ro: ResizeObserver | null = null
onMounted(() => {
  window.addEventListener('message', onMessage)
  ro = new ResizeObserver(() => { width.value = box.value?.clientWidth ?? 800 })
  if (box.value) ro.observe(box.value)
})
onBeforeUnmount(() => { window.removeEventListener('message', onMessage); ro?.disconnect() })
</script>

<template>
  <div ref="box" class="tf">
    <div class="frame-box" :class="`on-${device}`" :style="{ width: size[0] * scale + 'px', height: size[1] * scale + 'px' }">
      <iframe v-if="src" ref="frame" :src="src" :title="t('preview')" data-test="frame"
        :style="{ width: size[0] + 'px', height: size[1] + 'px', transform: `scale(${scale})` }"></iframe>
    </div>
  </div>
</template>

<style scoped>
.tf { min-width: 0; }
.frame-box { position: relative; overflow: hidden; margin: 0 auto; border-radius: 18px; border: 6px solid #1f2328; background: #fff; box-sizing: content-box; }
.frame-box.on-desktop { border-radius: 8px; }
.frame-box iframe { border: 0; transform-origin: 0 0; position: absolute; inset: 0 auto auto 0; background: #fff; }
</style>

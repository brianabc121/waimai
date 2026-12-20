<script setup lang="ts">
// The store's real page in a frame at a phone's, a tablet's or a computer's
// size, scaled to fit (docs/STORE_THEME_DESIGN.md §7.2, §7.3). It opens a
// preview link and is sent the look to show by postMessage ({type: 'hm:look'},
// StoreShell / TableShell take it), each time it changes and once the page
// says it is ready; so it changes as the owner changes things, without
// waiting for a save. With blocks: the one the owner is setting up is shown
// in it (focus, {type: 'hm:focus'}), and a click on one in it says which
// (emits section; views/themes/bridge.ts is the page's side).
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { t } from '../../i18n'
import type { StoreTheme, ThemePreview } from '../../types'
import { previewPath, SIZES, type Device } from './frame'

const props = defineProps<{ preview: ThemePreview | null; theme: StoreTheme | null; device: Device
  // the block to show, with its name to write on it
  focus?: { id: string; label: string } | null }>()
const emit = defineEmits<{ section: [id: string] }>()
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
  sendFocus()
}
function sendFocus() {
  const w = frame.value?.contentWindow
  if (w && props.focus !== undefined) w.postMessage({ type: 'hm:focus', id: props.focus?.id ?? '', label: props.focus?.label ?? '' }, location.origin)
}
watch(() => props.theme, send, { deep: true })
watch(() => props.focus, sendFocus, { deep: true })
function onMessage(e: MessageEvent) {
  if (e.origin !== location.origin || e.source !== frame.value?.contentWindow) return
  const d = e.data as { type?: string; id?: string } | null
  if (d?.type === 'hm:ready') send()
  if (d?.type === 'hm:section' && d.id) emit('section', d.id)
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

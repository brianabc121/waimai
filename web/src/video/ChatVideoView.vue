<script setup lang="ts">
// A chat's video full screen (docs/CHAT_VIDEO_DESIGN.md §7, 效果图 04): the
// post's player (dragged, faster, on from where one stopped, the keys on a
// computer), and "save" to keep it on the phone. A big one on mobile data
// asks first, once a day if one says so.
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { t } from '../i18n'
import { bytesText } from './plan'
import { onCellular } from './sender'
import VideoPlayer from './VideoPlayer.vue'
import './chatStrings'

const props = defineProps<{ src: string; poster?: string; sec?: number; size?: number; w?: number; h?: number }>()
const emit = defineEmits<{ close: []; gone: [] }>()
const m = computed(() => ({ t: 'video' as const, url: props.src, poster: props.poster, secs: props.sec, size: props.size, w: props.w, h: props.h }))

// on mobile data, more than 50 MB: asked first (an iPhone does not say, and is not asked)
const ASK_KEY = 'cv-cell-ok'
const today = () => new Date().toDateString()
const told = () => { try { return localStorage.getItem(ASK_KEY) === today() } catch { return false } }
const asking = ref(onCellular() && (props.size ?? 0) > 50e6 && !told())
const quiet = ref(false)
function yes() {
  if (quiet.value) try { localStorage.setItem(ASK_KEY, today()) } catch { /* only today */ }
  asking.value = false
}

// saved: downloaded; an iPhone shares it, so that it goes to the photos
const saving = ref(false)
const apple = typeof navigator !== 'undefined' && /iPhone|iPad|iPod/.test(navigator.userAgent)
async function save() {
  const url = props.src + '?save=1'
  if (apple && (props.size ?? 0) <= 100e6 && navigator.canShare?.({ files: [new File([], 'v.mp4', { type: 'video/mp4' })] })) {
    saving.value = true
    try {
      const b = await (await fetch(url, { credentials: 'same-origin' })).blob()
      await navigator.share({ files: [new File([b], 'video.mp4', { type: 'video/mp4' })] })
      return
    } catch { /* not shared: downloaded instead */ } finally { saving.value = false }
  }
  const a = document.createElement('a')
  a.href = url; a.download = ''; a.rel = 'noopener'
  document.body.appendChild(a); a.click(); a.remove()
}

const box = ref<HTMLElement | null>(null)
function keys(e: KeyboardEvent) { if (e.key === 'Escape') { e.preventDefault(); emit('close') } }
onMounted(() => { box.value?.focus(); document.documentElement.style.overflow = 'hidden' })
onBeforeUnmount(() => { document.documentElement.style.overflow = '' })
</script>

<template>
  <Teleport to="body">
    <div ref="box" class="cvv" role="dialog" aria-modal="true" :aria-label="t('ch.kind_video')" tabindex="-1" data-testid="cv-view" @keydown="keys" @click.self="emit('close')">
      <header>
        <button type="button" class="x" :aria-label="t('cv.close')" data-testid="cv-view-close" @click="emit('close')">✕</button>
        <span class="grow"></span>
        <button type="button" class="save" :disabled="saving" data-testid="cv-save" @click="save">{{ t('cv.save') }}</button>
      </header>
      <div v-if="asking" class="ask" data-testid="cv-cell-ask">
        <p>{{ t('cv.cell_ask', { size: bytesText(size ?? 0) }) }}</p>
        <label><input v-model="quiet" type="checkbox" /> {{ t('cv.cell_today') }}</label>
        <div><button type="button" class="btn" @click="emit('close')">{{ t('cv.close') }}</button><button type="button" class="btn primary" data-testid="cv-cell-play" @click="yes">{{ t('vdo.y.play') }}</button></div>
      </div>
      <div v-else class="play"><VideoPlayer :m="m" autoplay hold /></div>
    </div>
  </Teleport>
</template>

<style scoped>
.cvv { position: fixed; inset: 0; z-index: 80; background: #000; display: grid; grid-template-rows: auto 1fr; outline: 0; }
header { display: flex; align-items: center; gap: 10px; padding: calc(8px + env(safe-area-inset-top)) 10px 8px; color: #fff; }
.grow { flex: 1; }
.x, .save { border: 0; background: none; color: #fff; font: inherit; cursor: pointer; min-height: 40px; }
.x { width: 40px; font-size: 18px; }
.save { border: 1px solid rgba(255, 255, 255, .55); border-radius: 999px; padding: 0 16px; min-height: 34px; }
.save:disabled { opacity: .5; }
.play { min-height: 0; }
.ask { align-self: center; justify-self: center; width: min(340px, 88vw); background: #fff; color: #2f1810; border-radius: 14px; padding: 18px; display: grid; gap: 12px; }
.ask p { margin: 0; line-height: 1.55; }
.ask label { font-size: 14px; color: #6f5a4b; display: flex; gap: 6px; align-items: center; }
.ask div { display: flex; justify-content: flex-end; gap: 8px; }
</style>

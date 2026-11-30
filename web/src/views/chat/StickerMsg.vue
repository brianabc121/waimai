<script setup lang="ts">
// A sticker or a GIF in a conversation (docs/STICKER_DESIGN.md §6.7): no
// bubble, its own size; a GIF plays once it is on screen, five seconds at
// most, then rests on its still frame; it does not play by itself with
// "reduce motion" or data saving. One taken away for good says so; one that
// does not load says what it meant.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { t } from '../../i18n'
import { stickerOf, stickerLine, wantStickers, type StickerSide, type StickerView } from '../../stickers'

const props = defineProps<{ id: number; side: StickerSide; mine?: boolean; small?: boolean }>()
const emit = defineEmits<{ open: [v: StickerView]; failed: [] }>()
const v = computed(() => stickerOf(props.side, props.id))
watch(() => props.id, id => wantStickers(props.side, [id]), { immediate: true })

const calm = (() => {
  try { return matchMedia('(prefers-reduced-motion: reduce)').matches || !!(navigator as any).connection?.saveData } catch { return false }
})()
const el = ref<HTMLElement | null>(null)
const playing = ref(false), broken = ref(false), useGif = ref(false)
let stopAt = 0, io: IntersectionObserver | null = null, played = false
function play() {
  if (v.value?.kind !== 'gif' || broken.value) return
  playing.value = true
  clearTimeout(stopAt)
  stopAt = window.setTimeout(() => { playing.value = false }, 5000)
}
function stop() { playing.value = false; clearTimeout(stopAt) }
onMounted(() => {
  if (!('IntersectionObserver' in window) || !el.value) return
  io = new IntersectionObserver(es => {
    for (const e of es) {
      if (!e.isIntersecting) stop()
      else if (!calm && !played) { played = true; play() }
    }
  }, { threshold: 0.5 })
  io.observe(el.value)
})
onBeforeUnmount(() => { io?.disconnect(); clearTimeout(stopAt) })

const src = computed(() => {
  const s = v.value
  if (!s || s.gone) return ''
  if (s.kind === 'static') return s.url || s.panel || ''
  if (useGif.value && s.gif) return s.gif
  return playing.value ? s.url || '' : s.still || s.panel || s.url || ''
})
// a GIF this browser cannot play goes to the old kind once; then the words
function onError() {
  const s = v.value
  if (s?.kind === 'gif' && s.gif && !useGif.value) { useGif.value = true; return }
  broken.value = true
  emit('failed')
}
// the sizes of §6.7 by the longer side, from the stylesheet
const ratio = computed(() => {
  const s = v.value
  if (!s || s.kind === 'static' || !s.w || !s.h) return { '--rw': 1, '--rh': 1 }
  const m = Math.max(s.w, s.h)
  return { '--rw': s.w / m, '--rh': s.h / m }
})
</script>

<template>
  <div ref="el" class="stm" :class="{ me: mine, small, gif: v?.kind === 'gif' }" data-testid="chat-sticker" :data-sticker="id" :data-kind="v?.kind" :data-playing="playing || null">
    <span v-if="!v" class="stm-wait" :style="ratio"></span>
    <span v-else-if="v.gone" class="stm-gone" data-testid="chat-sticker-gone">{{ t('stk.gone') }}</span>
    <span v-else-if="broken || !src" class="stm-gone" data-testid="chat-sticker-text">{{ stickerLine(v.kind === 'gif' ? 'sticker:gif' : 'sticker:static', v.meaning || v.name) }}</span>
    <button v-else type="button" class="stm-img" :style="ratio" :aria-label="v.meaning || v.name" @click="emit('open', v)">
      <img :src="src" :alt="v.meaning || v.name" draggable="false" loading="lazy" @error="onError" />
      <i v-if="v.kind === 'gif' && !playing" class="stm-play" role="button" :aria-label="t('stk.play')" data-testid="chat-sticker-play" @click.stop="play">▶</i>
    </button>
  </div>
</template>

<style>
.stm { --side: 118px; display: flex; }
.stm.gif { --side: 180px; }
@media (min-width: 768px) { .stm { --side: 104px; } .stm.gif { --side: 160px; } }
.stm.small { --side: 80px; } .stm.small.gif { --side: 120px; }
.stm-img { position: relative; border: 0; padding: 0; background: none; cursor: pointer; width: calc(var(--side) * var(--rw)); height: calc(var(--side) * var(--rh)); display: block; }
.stm-img img { width: 100%; height: 100%; object-fit: contain; display: block; user-select: none; -webkit-user-drag: none; -webkit-touch-callout: none; }
.stm.gif .stm-img img { border-radius: 10px; object-fit: cover; }
.stm-wait { display: block; width: calc(var(--side) * var(--rw)); height: calc(var(--side) * var(--rh)); border-radius: 10px; background: rgba(0, 0, 0, .04); }
.stm-play { position: absolute; inset-inline-end: 6px; bottom: 6px; width: 26px; height: 26px; border-radius: 50%; background: rgba(0, 0, 0, .45); color: #fff; font-style: normal; font-size: 11px; display: grid; place-items: center; cursor: pointer; }
.stm-gone { background: #fff; border-radius: 14px; padding: 8px 12px; font-size: 14px; color: var(--muted, #8a8f98); }
</style>

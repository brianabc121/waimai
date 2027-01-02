<script setup lang="ts">
// A store's pictures and videos, large (docs/SERVICE_STORE_STYLE_DESIGN.md
// FD1, FD16): opened from its strip, its mosaic or 店内环境.
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { holdPage } from '../../holdPage'
import { t } from '../../i18n'
import { cropStyle } from '../../media'
import type { PromoMedia } from '../../types'
import './lookStrings'

const props = defineProps<{ media: PromoMedia[]; start: number }>()
const emit = defineEmits<{ close: [] }>()
const i = ref(Math.min(props.start, props.media.length - 1)), track = ref<HTMLElement | null>(null)
function go(n: number, smooth = true) {
  const el = track.value
  if (el && n >= 0 && n < props.media.length) el.scrollTo({ left: n * el.clientWidth, behavior: smooth ? 'smooth' : 'auto' })
}
const onScroll = () => { const el = track.value!; i.value = Math.round(el.scrollLeft / el.clientWidth) }
function key(e: KeyboardEvent) {
  if (e.key === 'Escape') emit('close')
  else if (e.key === 'ArrowLeft') go(i.value - 1)
  else if (e.key === 'ArrowRight') go(i.value + 1)
}
let letGo: (() => void) | null = null
const box = ref<HTMLElement | null>(null)
onMounted(() => { letGo = holdPage(); addEventListener('keydown', key); go(i.value, false); box.value?.focus({ preventScroll: true }) })
onBeforeUnmount(() => { letGo?.(); removeEventListener('keydown', key) })
</script>

<template>
  <div ref="box" class="pb" role="dialog" aria-modal="true" :aria-label="t('bk.s.place')" tabindex="-1" data-testid="photo-box" @click.self="emit('close')">
    <div ref="track" class="track" @scroll.passive="onScroll" @click.self="emit('close')">
      <div v-for="(m, n) in media" :key="m.id" class="one" @click.self="emit('close')"><div class="fr">
        <video v-if="m.kind === 'video'" :src="Math.abs(n - i) < 2 ? m.url + (m.trim_start ? '#t=' + m.trim_start : '') : undefined" :poster="m.poster_url || undefined" :style="cropStyle(m.crop)" controls playsinline preload="none"></video>
        <img v-else :src="Math.abs(n - i) < 2 ? m.url : undefined" :alt="m.title_tr || m.title" :class="{ whole: !m.id }" :style="m.id ? cropStyle(m.crop) : undefined" draggable="false" /></div></div>
    </div>
    <span class="n">{{ i + 1 }} / {{ media.length }}</span>
    <button type="button" class="x" :aria-label="t('close')" data-testid="photo-close" @click="emit('close')">✕</button>
    <template v-if="media.length > 1">
      <button v-if="i > 0" type="button" class="a prev" :aria-label="t('pm.prev')" @click="go(i - 1)">‹</button>
      <button v-if="i < media.length - 1" type="button" class="a next" :aria-label="t('pm.next')" @click="go(i + 1)">›</button>
    </template>
  </div>
</template>

<style scoped>
.pb { position: fixed; inset: 0; z-index: 95; background: rgba(20, 14, 11, .94); color: #fff; outline: none; }
/* left to right in Arabic too: scrollLeft counts from the left */
.track { direction: ltr; height: 100%; display: flex; overflow-x: auto; scroll-snap-type: x mandatory; scrollbar-width: none; }
.track::-webkit-scrollbar { display: none; }
.one { flex: 0 0 100%; display: grid; place-items: center; scroll-snap-align: start; scroll-snap-stop: always; }
.fr { position: relative; width: min(100vw, 1200px, 150vh); aspect-ratio: 16 / 9; overflow: hidden; background: #1c1c1c; }
.fr img, .fr video { position: absolute; max-width: none; object-fit: fill; display: block; }
.fr .whole { inset: 0; width: 100%; height: 100%; object-fit: contain; }
.n { position: absolute; bottom: calc(18px + env(safe-area-inset-bottom)); inset-inline: 0; text-align: center; font-size: 14px; pointer-events: none; }
.pb button { position: absolute; border: 0; border-radius: 50%; background: rgba(255, 255, 255, .18); color: #fff; cursor: pointer; font: inherit; }
.x { top: calc(14px + env(safe-area-inset-top)); inset-inline-end: 14px; width: 38px; height: 38px; }
.a { top: 50%; width: 44px; height: 44px; margin-top: -22px; font-size: 26px !important; line-height: 1; padding: 0 0 4px; } .prev { left: 14px; } .next { right: 14px; }
@media (max-width: 767.98px) { .a { display: none; } }
</style>

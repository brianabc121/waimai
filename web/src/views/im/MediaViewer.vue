<script setup lang="ts">
// Pictures full screen (docs/IM_UX_DESIGN.md §6.10, mockup 04): black, every
// picture of the conversation one swipe apart, two fingers or a double tap
// to zoom, pull down to close; save, share, and back to where it is in the chat.
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { t } from '../../i18n'
import { hm, dayLabel } from '../../im/msgs'

export interface ViewPic { key: string; src: string; at?: number | string; who?: string }
const props = defineProps<{ pics: ViewPic[]; start: number; title?: string }>()
const emit = defineEmits<{ close: []; locate: [key: string] }>()

const i = ref(Math.min(Math.max(props.start, 0), Math.max(props.pics.length - 1, 0)))
const cur = computed(() => props.pics[i.value])
const z = reactive({ s: 1, x: 0, y: 0 }) // zoom and pan of the picture
const drag = reactive({ dx: 0, dy: 0, on: false })
watch(i, () => { Object.assign(z, { s: 1, x: 0, y: 0 }) })

function go(d: number) { const n = i.value + d; if (n >= 0 && n < props.pics.length) i.value = n }

// ---- touch and mouse: swipe, pull down, pinch, pan ----
const pts = new Map<number, { x: number; y: number }>()
let start = { x: 0, y: 0 }, pinch0 = 0, scale0 = 1, pan0 = { x: 0, y: 0 }, lastTap = 0
function down(e: PointerEvent) {
  (e.currentTarget as HTMLElement).setPointerCapture?.(e.pointerId)
  pts.set(e.pointerId, { x: e.clientX, y: e.clientY })
  if (pts.size === 1) { start = { x: e.clientX, y: e.clientY }; pan0 = { x: z.x, y: z.y }; drag.on = true }
  if (pts.size === 2) { const [a, b] = [...pts.values()]; pinch0 = Math.hypot(a.x - b.x, a.y - b.y); scale0 = z.s }
}
function move(e: PointerEvent) {
  if (!pts.has(e.pointerId)) return
  pts.set(e.pointerId, { x: e.clientX, y: e.clientY })
  if (pts.size === 2 && pinch0) {
    const [a, b] = [...pts.values()]
    z.s = Math.min(4, Math.max(1, scale0 * Math.hypot(a.x - b.x, a.y - b.y) / pinch0))
    return
  }
  const dx = e.clientX - start.x, dy = e.clientY - start.y
  if (z.s > 1) { z.x = pan0.x + dx; z.y = pan0.y + dy; return }
  drag.dx = dx; drag.dy = Math.abs(dy) > Math.abs(dx) ? dy : 0
}
function up(e: PointerEvent) {
  pts.delete(e.pointerId)
  if (pts.size) return
  pinch0 = 0
  const { dx, dy } = drag
  drag.on = false; drag.dx = 0; drag.dy = 0
  if (z.s > 1) { if (z.s < 1.05) Object.assign(z, { s: 1, x: 0, y: 0 }); return }
  if (dy > 110) { emit('close'); return }
  if (dx < -60) go(1)
  else if (dx > 60) go(-1)
  else if (Math.abs(dx) < 8 && Math.abs(dy) < 8) {
    // a double tap zooms in and back
    if (Date.now() - lastTap < 300) { z.s = z.s > 1 ? 1 : 2.2; z.x = 0; z.y = 0; lastTap = 0 } else lastTap = Date.now()
  }
}
function wheel(e: WheelEvent) {
  if (!e.ctrlKey && Math.abs(e.deltaY) < 40) return
  e.preventDefault()
  z.s = Math.min(4, Math.max(1, z.s * (e.deltaY < 0 ? 1.15 : 0.87)))
  if (z.s === 1) { z.x = 0; z.y = 0 }
}
const style = computed(() => ({
  transform: z.s > 1 ? `translate(${z.x}px, ${z.y}px) scale(${z.s})` : `translate(${drag.dx}px, ${drag.dy}px)`,
  transition: drag.on || pts.size ? 'none' : 'transform .18s ease',
}))
const fade = computed(() => drag.dy > 0 ? Math.max(0.35, 1 - drag.dy / 400) : 1)

function key(e: KeyboardEvent) {
  if (e.key === 'Escape') { e.preventDefault(); emit('close') } // taken: not also the messages window's (imPop.ts)
  else if (e.key === 'ArrowRight') go(document.dir === 'rtl' ? -1 : 1)
  else if (e.key === 'ArrowLeft') go(document.dir === 'rtl' ? 1 : -1)
}
onMounted(() => { document.addEventListener('keydown', key); document.body.style.overflow = 'hidden' })
onBeforeUnmount(() => { document.removeEventListener('keydown', key); document.body.style.overflow = '' })

// ---- save and share ----
const note = ref('')
async function blob(): Promise<File | null> {
  try {
    const r = await fetch(cur.value.src, { credentials: 'include' })
    const b = await r.blob()
    return new File([b], 'photo.' + (b.type.split('/')[1] || 'jpg').replace('jpeg', 'jpg'), { type: b.type || 'image/jpeg' })
  } catch { return null }
}
async function save() {
  const f = await blob()
  if (!f) { window.open(cur.value.src, '_blank', 'noopener'); return }
  const u = URL.createObjectURL(f), a = document.createElement('a')
  a.href = u; a.download = f.name; document.body.appendChild(a); a.click(); a.remove()
  window.setTimeout(() => URL.revokeObjectURL(u), 4000)
}
const canShare = typeof navigator !== 'undefined' && typeof navigator.share === 'function'
async function share() {
  const f = await blob()
  try {
    if (f && navigator.canShare?.({ files: [f] })) await navigator.share({ files: [f] })
    else await navigator.share({ url: new URL(cur.value.src, location.href).href })
  } catch { /* cancelled */ }
}
const when = computed(() => cur.value?.at ? `${dayLabel(cur.value.at)} ${hm(cur.value.at)}` : '')
</script>

<template>
  <Teleport to="body">
    <div class="ix-viewer" :style="{ background: `rgba(0,0,0,${fade})` }" role="dialog" aria-modal="true" :aria-label="t('ch.kind_image')" data-testid="media-viewer" :data-index="i">
      <header class="ixv-top">
        <button type="button" class="ixv-ic" :aria-label="t('close')" data-testid="viewer-close" @click="emit('close')">
          <svg class="rtl-flip" viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg></button>
        <div class="ixv-ttl"><b>{{ title ? title + ' · ' : '' }}{{ i + 1 }} / {{ pics.length }}</b><small v-if="when || cur?.who">{{ [cur?.who, when].filter(Boolean).join(' · ') }}</small></div>
        <span class="ixv-ic"></span>
      </header>
      <div class="ixv-stage" @pointerdown="down" @pointermove="move" @pointerup="up" @pointercancel="up" @wheel="wheel">
        <button v-if="i > 0" type="button" class="ixv-nav prev" :aria-label="t('ix.prev')" data-testid="viewer-prev" @pointerdown.stop @click="go(-1)">‹</button>
        <img v-if="cur" :key="cur.key" :src="cur.src" :alt="t('ch.kind_image')" :style="style" draggable="false" data-testid="viewer-img" />
        <button v-if="i < pics.length - 1" type="button" class="ixv-nav next" :aria-label="t('ix.next')" data-testid="viewer-next" @pointerdown.stop @click="go(1)">›</button>
      </div>
      <div v-if="pics.length > 1" class="ixv-thumbs">
        <button v-for="(p, n) in pics" :key="p.key" type="button" :class="{ on: n === i }" :aria-label="`${n + 1}`" @click="i = n"><img v-small="56" :src="p.src" alt="" loading="lazy" /></button>
      </div>
      <nav class="ixv-acts">
        <button type="button" data-testid="viewer-save" @click="save">
          <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 4v11m-4.5-4.5L12 15l4.5-4.5M5 19.5h14" /></svg>{{ t('ix.save') }}</button>
        <button v-if="canShare" type="button" data-testid="viewer-share" @click="share">
          <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 15V4m-4 4 4-4 4 4M6 11v8.5h12V11" /></svg>{{ t('ix.share') }}</button>
        <button type="button" data-testid="viewer-locate" @click="emit('locate', cur.key)">
          <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><circle cx="12" cy="12" r="3" /><path d="M12 3v4M12 17v4M3 12h4M17 12h4" /></svg>{{ t('ix.locate') }}</button>
      </nav>
      <div v-if="note" class="ixv-note">{{ note }}</div>
    </div>
  </Teleport>
</template>

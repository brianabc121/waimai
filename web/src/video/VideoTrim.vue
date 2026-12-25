<script setup lang="ts">
// Choosing a part of a video (docs/PLAZA_VIDEO_DESIGN.md §6.1, 效果图 02): the
// two ends are dragged, or the middle to move it all; with the keys a second
// at a time (ten with Shift), and by the buttons under it. Never longer than
// most seconds.
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { t } from '../i18n'
import { bytesOf, bytesText, clock, makeOf, outSize, type Cut } from './plan'
import { plaza } from './send'
import type { Sender } from './sender'

// s: the video's sender, a chat's (chatSend.ts); the post's when none
const props = defineProps<{ most: number; s?: Sender }>()
const { fileUrl, frameAt, job, strip } = props.s ?? plaza
const emit = defineEmits<{ use: [c: Cut]; close: [] }>()
const long = job.info?.secs ?? 0
const MIN = Math.min(1, long)
const c = reactive<Cut>({ start: job.cut.start, end: Math.min(job.cut.end, job.cut.start + props.most) })
const secs = computed(() => c.end - c.start)
const make = computed(() => job.info && job.room ? makeOf(job.info, job.room) : null)

const thumbs = ref<string[]>([])
const src = ref(''), noPlay = ref(false), still = ref('')
const video = ref<HTMLVideoElement | null>(null), track = ref<HTMLElement | null>(null)
const box = ref<HTMLElement | null>(null)
onMounted(async () => {
  src.value = fileUrl()
  box.value?.focus()
  thumbs.value = await strip(10)
})
onBeforeUnmount(() => {
  URL.revokeObjectURL(src.value); if (still.value) URL.revokeObjectURL(still.value)
  thumbs.value.forEach(u => URL.revokeObjectURL(u))
  clearTimeout(timer)
})

// the picture follows the end that is moved
let timer = 0
function show(at: number) {
  if (!noPlay.value && video.value) { video.value.pause(); video.value.currentTime = at; return }
  clearTimeout(timer)
  timer = window.setTimeout(async () => {
    const b = await frameAt(at, 360)
    if (!b) return
    if (still.value) URL.revokeObjectURL(still.value)
    still.value = URL.createObjectURL(b)
  }, 150)
}
const cannot = () => { noPlay.value = true; show(c.start) }
const playing = ref(false)
function play() {
  const v = video.value
  if (!v) return
  if (!v.paused) { v.pause(); return }
  if (v.currentTime < c.start || v.currentTime >= c.end - 0.2) v.currentTime = c.start
  void v.play().catch(() => {})
}
const ticked = () => { if (video.value && !video.value.paused && video.value.currentTime >= c.end) video.value.pause() }

const clamp = (v: number, a: number, b: number) => Math.max(a, Math.min(b, v))
// an end that reaches the most pulls the other one along
function moveStart(v: number) { c.start = clamp(v, 0, long - MIN); c.end = clamp(c.end, c.start + MIN, Math.min(long, c.start + props.most)) }
function moveEnd(v: number) { c.end = clamp(v, MIN, long); c.start = clamp(c.start, Math.max(0, c.end - props.most), c.end - MIN) }
function moveAll(v: number) { const n = secs.value; c.start = clamp(v, 0, long - n); c.end = c.start + n }

let drag: { what: 'start' | 'end' | 'all'; x: number; from: number } | null = null
function down(e: PointerEvent, what: 'start' | 'end' | 'all') {
  drag = { what, x: e.clientX, from: what === 'end' ? c.end : c.start };
  (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
}
function moved(e: PointerEvent) {
  if (!drag || !track.value) return
  const r = track.value.getBoundingClientRect(), rtl = getComputedStyle(track.value).direction === 'rtl' ? -1 : 1
  const to = drag.from + (e.clientX - drag.x) * rtl / r.width * long
  if (drag.what === 'start') { moveStart(to); show(c.start) } else if (drag.what === 'end') { moveEnd(to); show(Math.max(0, c.end - 0.1)) } else { moveAll(to); show(c.start) }
}
const up = () => { drag = null }
function step(what: 'start' | 'end', by: number) {
  if (what === 'start') { moveStart(c.start + by); show(c.start) } else { moveEnd(c.end + by); show(Math.max(0, c.end - 0.1)) }
}
function keys(e: KeyboardEvent, what: 'start' | 'end') {
  const by = ({ ArrowLeft: -1, ArrowDown: -1, ArrowRight: 1, ArrowUp: 1 } as Record<string, number>)[e.key]
  if (!by) return
  e.preventDefault(); e.stopPropagation()
  step(what, by * (e.shiftKey ? 10 : 1))
}
const pc = (v: number) => (long ? v * 100 / long : 0) + '%'
const marks = computed(() => [0, 0.25, 0.5, 0.75, 1].map(k => clock(long * k)))
const out = computed(() => outSize(job.info?.w ?? 0, job.info?.h ?? 0, job.room?.side ?? 720))
</script>

<template>
  <Teleport to="body">
    <div class="vt-mask warm" @click.self="emit('close')">
      <div ref="box" class="vt" role="dialog" aria-modal="true" :aria-label="t('vdo.c.title')" tabindex="-1" data-testid="video-trim" @keydown.esc.prevent="emit('close')">
        <header><button type="button" data-testid="trim-cancel" @click="emit('close')">{{ t('vdo.c.cancel') }}</button><b>{{ t('vdo.c.title') }}</b>
          <button type="button" class="go" data-testid="trim-use" @click="emit('use', { start: Math.round(c.start * 100) / 100, end: Math.round(c.end * 100) / 100 })">{{ t('vdo.c.next') }}</button></header>
        <div class="pic">
          <video v-if="src && !noPlay" ref="video" :src="src" playsinline preload="auto" @error="cannot" @play="playing = true" @pause="playing = false" @timeupdate="ticked"></video>
          <img v-else-if="still" :src="still" alt="" />
          <button v-if="!noPlay && !playing" type="button" class="pl" :aria-label="t('vdo.c.play')" @click="play">▶</button>
          <button v-else-if="!noPlay" type="button" class="over" :aria-label="t('vdo.y.pause')" @click="play"></button>
        </div>
        <div class="say"><span>{{ t('vdo.c.picked') }}</span><strong data-testid="trim-secs">{{ clock(secs) }}</strong><span>{{ t('vdo.c.range', { a: clock(c.start), b: clock(c.end) }) }}</span></div>
        <div ref="track" class="track" @pointermove="moved" @pointerup="up" @pointercancel="up">
          <div class="strip"><img v-for="(u, i) in thumbs" :key="i" :src="u" alt="" draggable="false" /></div>
          <div class="dim" :style="{ insetInlineStart: 0, width: pc(c.start) }"></div>
          <div class="dim" :style="{ insetInlineStart: pc(c.end), insetInlineEnd: 0 }"></div>
          <div class="sel" :style="{ insetInlineStart: pc(c.start), width: pc(secs) }" data-testid="trim-all" @pointerdown.prevent="down($event, 'all')"></div>
          <button type="button" class="h" role="slider" :style="{ insetInlineStart: pc(c.start) }" :aria-label="t('vdo.c.from')" :aria-valuenow="Math.round(c.start)" :aria-valuetext="clock(c.start)" aria-valuemin="0" :aria-valuemax="Math.round(long)"
            data-testid="trim-start" @pointerdown="down($event, 'start')" @keydown="keys($event, 'start')"></button>
          <button type="button" class="h" role="slider" :style="{ insetInlineStart: pc(c.end) }" :aria-label="t('vdo.c.to')" :aria-valuenow="Math.round(c.end)" :aria-valuetext="clock(c.end)" aria-valuemin="0" :aria-valuemax="Math.round(long)"
            data-testid="trim-end" @pointerdown="down($event, 'end')" @keydown="keys($event, 'end')"></button>
        </div>
        <div class="marks"><span v-for="(m, i) in marks" :key="i">{{ m }}</span></div>
        <div class="fine">
          <span v-for="k in (['start', 'end'] as const)" :key="k">{{ t(k === 'start' ? 'vdo.c.from' : 'vdo.c.to') }}
            <button type="button" :aria-label="t(k === 'start' ? 'vdo.c.from' : 'vdo.c.to') + ' −1'" @click="step(k, -1)">−</button><b>{{ clock(k === 'start' ? c.start : c.end) }}</b>
            <button type="button" :aria-label="t(k === 'start' ? 'vdo.c.from' : 'vdo.c.to') + ' +1'" @click="step(k, 1)">＋</button></span>
        </div>
        <p class="hint">{{ t('vdo.c.hint') }}</p>
        <dl v-if="job.info">
          <div><dt>{{ t('vdo.c.file') }}</dt><dd>{{ t('vdo.c.file_v', { w: job.info.w, h: job.info.h, fps: Math.round(job.info.fps) || '?', size: bytesText(job.size) }) }}</dd></div>
          <div v-if="make"><dt>{{ t('vdo.c.out') }}</dt><dd data-testid="trim-out">{{ t('vdo.c.out_v', { side: Math.min(out.w, out.h), fps: Math.round(make.fps), size: bytesText(bytesOf(make, secs)) }) }}</dd></div>
        </dl>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.vt-mask { position: fixed; inset: 0; z-index: 90; background: rgba(20, 12, 8, .72); display: grid; place-items: center; }
.vt { width: min(100vw, 560px); max-height: 100dvh; overflow-y: auto; background: #17110e; color: #f6ece0; border-radius: 16px; padding-bottom: calc(16px + env(safe-area-inset-bottom)); outline: 0; }
header { display: grid; grid-template-columns: 1fr auto 1fr; align-items: center; gap: 8px; padding: 12px 14px; }
header button { justify-self: start; border: 0; background: none; color: #d9c8b6; font: inherit; cursor: pointer; padding: 6px 4px; }
header .go { justify-self: end; background: var(--brand, #a32a1f); color: #fff; border-radius: 999px; padding: 8px 16px; font-weight: 700; }
.pic { position: relative; background: #000; aspect-ratio: 16 / 9; display: grid; place-items: center; }
.pic video, .pic img { width: 100%; height: 100%; object-fit: contain; min-height: 0; position: absolute; inset: 0; }
.pl { position: relative; width: 54px; height: 54px; border-radius: 50%; border: 0; background: rgba(0, 0, 0, .55); color: #fff; font-size: 18px; cursor: pointer; }
.over { position: absolute; inset: 0; border: 0; background: none; cursor: pointer; }
.say { display: flex; justify-content: space-between; align-items: baseline; padding: 14px 18px 8px; color: #cbb9a7; font-variant-numeric: tabular-nums; }
.say strong { font-size: 24px; color: #fff; }
.track { position: relative; height: 56px; margin: 0 22px; border-radius: 8px; background: #3b2a20; touch-action: none; user-select: none; }
.strip { position: absolute; inset: 0; display: flex; border-radius: 8px; overflow: hidden; }
.strip img { flex: 1; min-width: 0; height: 100%; object-fit: cover; }
.dim { position: absolute; top: 0; bottom: 0; background: rgba(15, 10, 7, .72); }
.sel { position: absolute; top: 0; bottom: 0; border-block: 3px solid #f5cd6a; cursor: grab; box-sizing: border-box; }
.h { position: absolute; top: 0; bottom: 0; width: 28px; margin-inline-start: -14px; border: 0; background: none; padding: 0; cursor: ew-resize; touch-action: none; }
.h::after { content: ''; position: absolute; top: 0; bottom: 0; left: 8px; right: 8px; border-radius: 5px; background: #f5cd6a; }
.h:focus-visible { outline: 2px solid #fff; outline-offset: 2px; border-radius: 6px; }
.marks { display: flex; justify-content: space-between; margin: 6px 22px 0; font-size: 12px; color: #a8978a; font-variant-numeric: tabular-nums; }
.fine { display: flex; flex-wrap: wrap; gap: 8px 20px; justify-content: center; padding: 12px 16px 0; font-size: 14px; color: #cbb9a7; }
.fine span { display: inline-flex; align-items: center; gap: 8px; }
.fine button { width: 34px; height: 34px; border-radius: 50%; border: 1px solid #5b473a; background: #241b16; color: #fff; font-size: 16px; cursor: pointer; }
.fine b { min-width: 46px; text-align: center; color: #fff; font-variant-numeric: tabular-nums; }
.hint { margin: 12px 18px; padding: 10px 12px; border-radius: 10px; background: #3a2a14; color: #f3cf86; font-size: 14px; }
dl { margin: 0 18px; padding: 4px 14px; border-radius: 10px; background: #241b18; }
dl div { display: flex; justify-content: space-between; gap: 12px; padding: 8px 0; flex-wrap: wrap; } dt { color: #cbb9a7; } dd { margin: 0; font-weight: 600; }
@media (max-width: 600px) { .vt { height: 100dvh; border-radius: 0; } }
</style>

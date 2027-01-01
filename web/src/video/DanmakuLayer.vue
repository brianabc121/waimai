<script setup lang="ts">
// The comments flying over a video, in the top fifth of its picture
// (docs/VIDEO_DANMAKU_DESIGN.md §5). Each is one element moved by the
// browser's own animation; four times a second those about to come in are
// put there and those gone taken away. A press goes through to the video.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { flightOf, picture, plan, SHARE, FLIGHT, type Flying, type Plan, type Talk } from './danmaku'
import { flew } from './talk'

// now: the second the video is at; moving: it plays and does not wait
const props = defineProps<{ video: HTMLVideoElement; now: () => number; list: Talk[]; secs: number; rate: number; moving: boolean; w?: number; h?: number }>()
const layer = ref<HTMLElement | null>(null)
const box = ref({ left: 0, top: 0, w: 0, h: 0 })
let p: Plan = { rows: 1, font: 14, line: 20, v: 1, list: [] }
const font = ref(14), line = ref(20), pad = ref(0)
const style = computed(() => ({ left: box.value.left + 'px', top: box.value.top + 'px', width: box.value.w + 'px', height: box.value.h * SHARE + 'px', fontSize: font.value + 'px', lineHeight: line.value + 'px' }))

const pen = document.createElement('canvas').getContext('2d')
let family = ''
function measure(s: string, size: number, mine: boolean): number {
  if (!pen) return s.length * size
  pen.font = `500 ${size}px ${family}`
  return Math.ceil(pen.measureText(s).width) + (mine ? 18 : 0)
}

// what is on it now
const there = new Map<number, { el: HTMLElement; go: Animation; c: Flying; late: number }>()
function drop(id: number) { const x = there.get(id); if (x) { x.go.cancel(); x.el.remove(); there.delete(id) } }
function clear() { for (const id of [...there.keys()]) drop(id); passed.clear() }
// a comment come in lays the rows anew: one that would have been on its way
// already does not turn up in the middle of the picture
const passed = new Set<number>()
// one's own just sent: it goes from when it is here, which is after the post
// was read again (review 1184f67 F20…-2)
const came = new Map<number, number>()
function over(id: number) { if (came.delete(id)) flew(id) }

const rtl = () => document.dir === 'rtl'
const AHEAD = 0.6 // seconds before one comes in that it is put there
function put(c: Flying, t: number) {
  if (!layer.value) return
  const el = document.createElement('span'), w = box.value.w
  el.textContent = c.s
  if (c.mine) el.className = 'mine'
  el.style.top = pad.value + c.row * p.line + 'px'
  el.dataset.id = String(c.id); el.dataset.at = String(c.start); el.dataset.row = String(c.row)
  layer.value.append(el)
  // on a page written from the right they go the other way
  const [from, to] = rtl() ? [-c.w, w] : [w, -c.w]
  const late = Math.max(0, (c.start - t) * 1000 / props.rate)
  const go = el.animate([{ transform: `translateX(${from}px)` }, { transform: `translateX(${to}px)` }],
    { duration: (w + c.w) / (w / FLIGHT) * 1000, delay: late, fill: 'both' })
  go.currentTime = Math.max(0, (t - c.start) * 1000 / props.rate)
  if (!props.moving) go.pause()
  there.set(c.id, { el, go, c, late })
}
function draw() {
  const t = props.now(), w = box.value.w
  if (!layer.value || !w) return
  for (const [id, x] of there) {
    if (t >= x.c.start + flightOf(p, w, x.c)) { drop(id); passed.add(id); over(id); continue }
    if (t < x.c.start - AHEAD * props.rate * 2) { drop(id); continue }
    // the video went on without it, or it without the video
    const at = x.late + (t - x.c.start) * 1000 / props.rate
    if (Math.abs(Number(x.go.currentTime ?? 0) - at) > 200) x.go.currentTime = Math.max(0, at)
  }
  for (const c of p.list) {
    if (c.start > t + AHEAD * props.rate) break
    if (!there.has(c.id) && !passed.has(c.id) && t < c.start + flightOf(p, w, c)) put(c, t)
  }
}

// lay: the rows anew. "came": only the comments changed, what is flying stays
// where it is, and goes when its comment did. "size": the picture is another
// size; what is flying comes back at its second. In both, those gone stay
// gone and those without a time go on from here. "new": from the start of it,
// as where the video was dragged to.
function lay(how: 'new' | 'came' | 'size' = 'new') {
  const { w, h } = box.value
  if (!w || !(props.secs > 0)) return
  const keep = how === 'came', on = how !== 'new'
  const ids = new Set(props.list.map(c => c.id)), t = props.now()
  const gone = new Set(on ? [...passed, ...p.list.filter(c => c.start < t - 0.5 && !there.has(c.id)).map(c => c.id)] : [])
  const list = props.list.map(c => {
    if (c.just && !came.has(c.id)) came.set(c.id, Math.max(c.at ?? 0, t + 0.1))
    if (c.just) return { ...c, at: came.get(c.id) }
    return how === 'size' && c.at === undefined && there.has(c.id) ? { ...c, at: there.get(c.id)!.c.start } : c
  })
  const flying = keep ? [...there.values()].map(x => x.c).filter(c => ids.has(c.id)) : []
  if (keep) { for (const id of [...there.keys()]) if (!ids.has(id)) drop(id) } else clear()
  p = plan(list, { w, h, secs: props.secs, measure, rate: props.rate, keep: flying, ...(on ? { from: t, gone } : {}) })
  font.value = p.font; line.value = p.line
  pad.value = Math.max(0, (h * SHARE - p.rows * p.line) / 2)
  for (const id of gone) if (ids.has(id)) passed.add(id)
  if (keep) for (const c of p.list) if (!there.has(c.id) && c.start < t - 0.5) passed.add(c.id)
  draw()
}
// pace: played faster or slower, each goes on from where it is on the picture
// and as fast as before over it, and those gone stay gone (review 1184f67
// F20…-9): only its seconds of the video are others.
function pace(rate: number, was: number) {
  const t = props.now()
  for (const x of there.values()) {
    x.c = { ...x.c, start: t - (t - x.c.start) * rate / was }
    x.el.dataset.at = String(x.c.start)
  }
  lay('came')
}
function fit() {
  const v = props.video
  const b = picture(v.clientWidth, v.clientHeight, v.videoWidth || props.w || 0, v.videoHeight || props.h || 0)
  if (Math.abs(b.w - box.value.w) < 1 && Math.abs(b.h - box.value.h) < 1 && Math.abs(b.top - box.value.top) < 1 && Math.abs(b.left - box.value.left) < 1) return
  box.value = b
  lay(p.list.length ? 'size' : 'new')
}

let timer = 0
function run() {
  clearInterval(timer)
  for (const x of there.values()) { if (props.moving) x.go.play(); else x.go.pause() }
  draw()
  if (props.moving) timer = window.setInterval(draw, 250)
}
// dragged elsewhere: all of them from the start of it, as they stood before
// any came in; one's own that was on its way is at its second from now on
const sought = () => { for (const id of [...there.keys()]) over(id); lay() }
watch(() => props.moving, run)
watch(() => props.list.map(c => `${c.id} ${c.just ? 'now' : c.at ?? ''} ${c.text}`).join('\n'), () => lay('came'))
watch(() => props.rate, pace)
watch(() => props.secs, () => lay())
let sized: ResizeObserver | null = null
onMounted(() => {
  family = getComputedStyle(layer.value!).fontFamily
  sized = new ResizeObserver(fit)
  sized.observe(props.video)
  props.video.addEventListener('resize', fit)
  props.video.addEventListener('seeking', sought)
  props.video.addEventListener('seeked', sought)
  fit(); run()
})
onBeforeUnmount(() => {
  clearInterval(timer); sized?.disconnect(); clear()
  props.video.removeEventListener('resize', fit)
  props.video.removeEventListener('seeking', sought)
  props.video.removeEventListener('seeked', sought)
})
</script>

<template>
  <!-- read out, they would talk over the video: they are all among the comments -->
  <div ref="layer" class="dk" :style="style" aria-hidden="true" data-testid="player-talk"></div>
</template>

<style scoped>
.dk { position: absolute; overflow: hidden; pointer-events: none; color: #fff; font-weight: 500; user-select: none; -webkit-user-select: none; }
.dk :deep(span) { position: absolute; left: 0; white-space: pre; unicode-bidi: plaintext; will-change: transform; text-shadow: 0 0 2px rgba(0, 0, 0, .95), 0 0 2px rgba(0, 0, 0, .95), 0 1px 3px rgba(0, 0, 0, .8); }
.dk :deep(.mine) { padding: 0 9px; border-radius: 999px; background: rgba(15, 8, 5, .28); box-shadow: inset 0 0 0 1.5px #f5cd6a; }
</style>

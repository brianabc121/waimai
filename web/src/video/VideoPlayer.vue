<script setup lang="ts">
// A video of a post, played (docs/PLAZA_VIDEO_DESIGN.md §9, 效果图 04): the
// time dragged with what is loaded shown, faster and slower, full screen, and
// a long one goes on where one stopped. Space and the arrows work on a
// computer. An old iPhone goes full screen with its own player.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { t } from '../i18n'
import { clock } from './plan'
import './strings'

const props = defineProps<{ src: string; poster?: string; secs?: number; autoplay?: boolean }>()
const v = ref<HTMLVideoElement | null>(null), box = ref<HTMLElement | null>(null)
const at = ref(0), long = ref(props.secs ?? 0), loaded = ref(0), playing = ref(false), waiting = ref(false), muted = ref(false), bad = ref(false)
const SPEEDS = [1, 1.25, 1.5, 2]
const speed = ref(1), menu = ref(false), bar = ref(true), from = ref(0), full = ref(false), touched = ref(false)

// ---- where one stopped: kept on this device, for the last forty videos ----
const KEY = 'video-at', LONG = 60
type At = [string, number, number][]
const read = (): At => { try { return JSON.parse(localStorage.getItem(KEY) ?? '[]') } catch { return [] } }
function keep(done = false) {
  if (long.value < LONG) return
  const rest = read().filter(x => x[0] !== props.src)
  if (!done && at.value > 10 && at.value < long.value - 10) rest.unshift([props.src, Math.floor(at.value), Date.now()])
  try { localStorage.setItem(KEY, JSON.stringify(rest.slice(0, 40))) } catch { /* no room, or not allowed */ }
}
let kept = 0
function began() {
  if (!v.value) return
  if (Number.isFinite(v.value.duration)) long.value = v.value.duration
  v.value.playbackRate = speed.value
  const was = read().find(x => x[0] === props.src)?.[1] ?? 0
  if (!at.value && was > 10 && was < long.value - 10) { v.value.currentTime = at.value = was; from.value = was; setTimeout(() => { from.value = 0 }, 6000) }
}
function tick() {
  if (!v.value || seeking) return
  at.value = v.value.currentTime
  if (Math.abs(at.value - kept) > 5) { kept = at.value; keep() }
}
function buffered() {
  const b = v.value?.buffered
  if (!b || !v.value) return
  for (let i = 0; i < b.length; i++) if (b.start(i) <= v.value.currentTime + 0.5 && b.end(i) >= v.value.currentTime) loaded.value = b.end(i)
}
function ended() { keep(true); bar.value = true }

function toggle() {
  if (!v.value) return
  touched.value = true
  if (v.value.paused) void v.value.play().catch(() => {}); else v.value.pause()
}
function to(secs: number) { if (v.value) { v.value.currentTime = at.value = Math.max(0, Math.min(long.value - 0.1, secs)); show() } }
let seeking = false
function drag(e: Event) { seeking = true; at.value = Number((e.target as HTMLInputElement).value) }
function dragged() { seeking = false; to(at.value) }
function pickSpeed(s: number) { speed.value = s; menu.value = false; if (v.value) v.value.playbackRate = s }
function again() { bad.value = false; const p = at.value; v.value?.load(); if (p) setTimeout(() => to(p), 300) }

// the bar goes away while it plays, and comes back with a touch
let hide = 0
function show() {
  bar.value = true
  clearTimeout(hide)
  hide = window.setTimeout(() => { if (playing.value && !menu.value && !seeking) bar.value = false }, 3000)
}
watch(playing, show)
function tapped() { if (matchMedia('(hover: none)').matches && playing.value && !bar.value) { show(); return } toggle(); show() }

function fullscreen() {
  const el = box.value as (HTMLElement & { webkitRequestFullscreen?: () => void }) | null, one = v.value as (HTMLVideoElement & { webkitEnterFullscreen?: () => void }) | null
  if (document.fullscreenElement) void document.exitFullscreen()
  else if (el?.requestFullscreen) void el.requestFullscreen().catch(() => {})
  else if (el?.webkitRequestFullscreen) el.webkitRequestFullscreen()
  else one?.webkitEnterFullscreen?.()
}
const onFull = () => { full.value = document.fullscreenElement === box.value }
function keys(e: KeyboardEvent) {
  if (e.ctrlKey || e.metaKey || e.altKey) return
  if (e.key === ' ' || e.key === 'k') { if (e.target instanceof HTMLButtonElement && e.key === ' ') return; toggle() }
  else if (e.key === 'ArrowLeft') to(at.value - 10)
  else if (e.key === 'ArrowRight') to(at.value + 10)
  else if (e.key === 'f') fullscreen()
  else return
  e.preventDefault(); e.stopPropagation()
}
onMounted(() => { document.addEventListener('fullscreenchange', onFull) })
onBeforeUnmount(() => { clearTimeout(hide); keep(); document.removeEventListener('fullscreenchange', onFull) })
const pc = (x: number) => (long.value ? Math.min(100, x * 100 / long.value) : 0) + '%'
const line = computed(() => ({ '--at': pc(at.value), '--got': pc(Math.max(loaded.value, at.value)) }))
</script>

<template>
  <div ref="box" class="vy" :class="{ quiet: playing && !bar, full }" tabindex="0" data-testid="video-player" @keydown="keys" @pointermove="show">
    <video ref="v" :src="src" :poster="poster" playsinline preload="metadata" :autoplay="autoplay" :muted="muted" data-testid="player-video"
      @loadedmetadata="began" @timeupdate="tick" @progress="buffered" @play="playing = true" @pause="playing = false; keep()" @ended="ended"
      @waiting="waiting = true" @playing="waiting = false; bad = false" @canplay="waiting = false" @error="bad = true" @click="tapped"></video>
    <div v-if="bad" class="bad" role="alert"><span>{{ t('vdo.y.bad') }}</span><button type="button" @click="again">{{ t('vdo.y.again') }}</button></div>
    <button v-else-if="!playing && !touched && !autoplay" type="button" class="big" :aria-label="t('vdo.y.play')" data-testid="player-big" @click="toggle">▶</button>
    <span v-else-if="waiting" class="spin" aria-hidden="true"></span>
    <div v-if="from" class="from" data-testid="player-from"><span>{{ t('vdo.y.from', { at: clock(from) }) }}</span><button type="button" @click="to(0); from = 0">{{ t('vdo.y.start') }}</button></div>
    <div class="bar" @click.stop>
      <input class="seek" type="range" min="0" :max="Math.max(0.1, long)" step="0.1" :value="at" :style="line" :aria-label="t('vdo.y.seek')" :aria-valuetext="clock(at)" data-testid="player-seek" @input="drag" @change="dragged" />
      <div class="row">
        <button type="button" :aria-label="t(playing ? 'vdo.y.pause' : 'vdo.y.play')" data-testid="player-play" @click="toggle">
          <svg viewBox="0 0 24 24" width="22" height="22" fill="currentColor"><path v-if="playing" d="M7 5h4v14H7zM13 5h4v14h-4z" /><path v-else d="M8 5v14l11-7z" /></svg></button>
        <button type="button" :aria-label="t(muted ? 'vdo.y.sound' : 'vdo.y.mute')" @click="muted = !muted">
          <svg viewBox="0 0 24 24" width="21" height="21" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M4 9.5v5h3.5L12 18.5v-13L7.5 9.5z" fill="currentColor" /><path v-if="muted" d="M16 9.5l5 5m0-5l-5 5" /><path v-else d="M15.5 9a4 4 0 0 1 0 6M18 6.5a7.5 7.5 0 0 1 0 11" /></svg></button>
        <span class="time" data-testid="player-time">{{ clock(at) }} / {{ clock(long) }}</span>
        <span class="sp">
          <button type="button" class="tag" :aria-label="t('vdo.y.speed')" :aria-expanded="menu" data-testid="player-speed" @click="menu = !menu">{{ speed }}×</button>
          <span v-if="menu" class="menu"><button v-for="s in SPEEDS" :key="s" type="button" :class="{ on: s === speed }" :data-speed="s" @click="pickSpeed(s)">{{ s }}×</button></span>
        </span>
        <button type="button" :aria-label="t('vdo.y.full')" data-testid="player-full" @click="fullscreen">
          <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path v-if="full" d="M9 4v5H4M15 4v5h5M9 20v-5H4M15 20v-5h5" /><path v-else d="M4 9V4h5M20 9V4h-5M4 15v5h5M20 15v5h-5" /></svg></button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.vy { position: relative; width: 100%; height: 100%; background: #000; overflow: hidden; outline: 0; display: grid; }
.vy:focus-visible { box-shadow: inset 0 0 0 2px #f5cd6a; }
video { width: 100%; height: 100%; object-fit: contain; display: block; min-height: 0; }
.big { position: absolute; top: 50%; left: 50%; transform: translate(-50%, -50%); width: 66px; height: 66px; border: 0; border-radius: 50%; background: rgba(0, 0, 0, .55); color: #fff; font-size: 24px; padding-inline-start: 6px; cursor: pointer; }
.spin { position: absolute; top: 50%; left: 50%; width: 40px; height: 40px; margin: -20px; border-radius: 50%; border: 3px solid rgba(255, 255, 255, .3); border-top-color: #fff; animation: vy-spin 1s linear infinite; pointer-events: none; }
@keyframes vy-spin { to { transform: rotate(360deg); } }
.bad { position: absolute; inset: 0; display: grid; place-content: center; justify-items: center; gap: 10px; background: rgba(0, 0, 0, .75); color: #fff; padding: 20px; text-align: center; }
.bad button, .from button { border: 1px solid rgba(255, 255, 255, .6); background: none; color: #fff; border-radius: 999px; padding: 5px 14px; font: inherit; font-size: 13px; cursor: pointer; }
.from { position: absolute; top: 12px; inset-inline-start: 12px; max-width: calc(100% - 80px); display: flex; flex-wrap: wrap; gap: 6px 10px; align-items: center; background: rgba(0, 0, 0, .68); color: #fff; border-radius: 14px; padding: 6px 12px; font-size: 13px; }
.from button { padding: 1px 10px; }
.bar { position: absolute; inset-inline: 0; bottom: 0; padding: 22px 12px calc(8px + env(safe-area-inset-bottom)); background: linear-gradient(transparent, rgba(0, 0, 0, .72)); color: #fff; transition: opacity .25s; }
.quiet .bar:not(:focus-within) { opacity: 0; pointer-events: none; } .quiet { cursor: none; }
.seek { -webkit-appearance: none; appearance: none; width: 100%; height: 22px; margin: 0; padding: 0; border: 0; border-radius: 0; background: none; cursor: pointer; display: block; }
.seek::-webkit-slider-runnable-track { height: 4px; border-radius: 4px; background: linear-gradient(to right, #f5cd6a var(--at), rgba(255, 255, 255, .55) var(--at), rgba(255, 255, 255, .55) var(--got), rgba(255, 255, 255, .25) var(--got)); }
.seek::-moz-range-track { height: 4px; border-radius: 4px; background: linear-gradient(to right, #f5cd6a var(--at), rgba(255, 255, 255, .55) var(--at), rgba(255, 255, 255, .55) var(--got), rgba(255, 255, 255, .25) var(--got)); }
.seek::-webkit-slider-thumb { -webkit-appearance: none; width: 14px; height: 14px; margin-top: -5px; border-radius: 50%; background: #fff; border: 0; }
.seek::-moz-range-thumb { width: 14px; height: 14px; border-radius: 50%; background: #fff; border: 0; }
.row { display: flex; align-items: center; gap: 6px; }
.row button { border: 0; background: none; color: #fff; cursor: pointer; min-width: 36px; height: 36px; display: inline-grid; place-items: center; padding: 0; font: inherit; }
.time { flex: 1; font-size: 13px; font-variant-numeric: tabular-nums; white-space: nowrap; direction: ltr; }
.sp { position: relative; }
.row .tag { border: 1px solid rgba(255, 255, 255, .7); border-radius: 6px; height: 26px; min-width: 42px; font-size: 13px; }
.menu { position: absolute; bottom: 36px; inset-inline-end: 0; background: rgba(20, 14, 11, .94); border-radius: 10px; padding: 4px; display: grid; }
.menu button { padding: 0 16px; border-radius: 7px; } .menu button.on { background: rgba(245, 205, 106, .18); color: #f5cd6a; }
</style>

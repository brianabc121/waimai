<script setup lang="ts">
// A video of a post, played (docs/PLAZA_VIDEO_DESIGN.md §9, 效果图 04): the
// time dragged with what is loaded shown, faster and slower, full screen, and
// a long one goes on where one stopped. One with a copy at 480p is watched
// from that on a slow network, or when the reader says so. Space and the
// arrows work on a computer. On an iPhone, whose browser gives no page the whole
// screen, the player fills it itself, so that its bar and what flies over it
// are there too; an old one goes full screen with its own player.
// talk: the post's comments fly over the top fifth of the picture (弹幕,
// docs/VIDEO_DANMAKU_DESIGN.md), and the bar has a button for that. say: a
// comment written in the bar in full screen on a computer (DK19); it answers
// a word to show, or null when the page has something to ask first.
import { computed, defineAsyncComponent, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { holdPage } from '../holdPage'
import { locale, t } from '../i18n'
import type { PostMedia } from '../posts'
import { bytesText, clock } from './plan'
import type { Talk } from './danmaku'
import { autoStart, carried, pickQuality, quality, stalled, type Quality } from './quality'
import { plays, setTalk, talkOn } from './talk'
import { rises, STALLS } from './watch'
import './strings'

// seek: play from here, a time pressed in a comment; its n changes with every
// press. hold: the keys are its own from the start (a window on a computer)
const props = defineProps<{ m: PostMedia; autoplay?: boolean; seek?: { at: number; n: number } | null; hold?: boolean; talk?: Talk[] | null; say?: (text: string, at?: number) => Promise<string | null> }>()
// failed: it cannot be played (the page asks whether it is there still)
// half: played past its middle, once (认真看 of a post's video, docs/PLAZA_RECO_DESIGN.md §4)
const emit = defineEmits<{ failed: []; half: [] }>()
let halfSaid = false
const v = ref<HTMLVideoElement | null>(null), box = ref<HTMLElement | null>(null)
const at = ref(0), long = ref(props.m.secs ?? 0), loaded = ref(0), playing = ref(false), waiting = ref(false), muted = ref(false), bad = ref(false)
const SPEEDS = [1, 1.25, 1.5, 2]
const speed = ref(1), menu = ref<'' | 'speed' | 'quality'>(''), bar = ref(true), from = ref(0), full = ref(false)
// touched: played once; blocked: the browser wants a press before it plays
const touched = ref(false), blocked = ref(false)

// ---- the two files ----
const start = autoStart(props.m.size ?? 0, props.m.secs ?? 0)
const low = ref(start !== 'full'), noSmall = ref(false), lowered = ref(false)
const small = computed(() => !!props.m.small && !noSmall.value && (quality.value === 'small' || (quality.value === 'auto' && low.value)))
const src = computed(() => props.m.url + (small.value ? '/small' : ''))
const side = Math.min(props.m.w || 720, props.m.h || 720)
const fullName = `${side}p`, smallName = '480p'
const QUALITIES = computed(() => [
  ['auto', t('vdo.q.auto'), t('vdo.q.now', { p: small.value ? smallName : fullName })],
  ['full', t('vdo.q.full', { p: fullName }), t('vdo.q.about', { size: bytesText(props.m.size ?? 0) })],
  ['small', t('vdo.q.small', { p: smallName }), t('vdo.q.about', { size: bytesText(props.m.small ?? 0) })],
] as [Quality, string, string][])
function pick(q: Quality) { menu.value = ''; noSmall.value = false; pickQuality(q) }
// changed over, it goes on from the same second
let back: { at: number; play: boolean } | null = null
watch(src, () => {
  back = { at: at.value, play: back?.play ?? playing.value }
  waiting.value = back.play; loaded.value = 0; calm()
}, { flush: 'pre' })

// ---- the network too slow for it: two stops while it plays ----
let stops = 0, soughtAt = 0, brief = 0, lasting = 0
function calm() { clearTimeout(brief); clearTimeout(lasting) }
function stop() {
  stops++
  if (stops >= STALLS) trying = false
  if (stops < STALLS || quality.value !== 'auto' || small.value || !props.m.small || noSmall.value) return
  stalled(); low.value = lowered.value = true
  setTimeout(() => { lowered.value = false }, 6000)
}
// ---- begun small, for the browser does not say how fast the network is:
// played well for a while, it goes on with the full one ----
let trying = start === 'try', smooth = 0, tickAt = 0
function better() {
  const by = at.value - tickAt
  tickAt = at.value
  if (!trying || !small.value || quality.value !== 'auto') return
  if (by > 0 && by < 2 * speed.value) smooth += by
  if (!rises(smooth, loaded.value - at.value, long.value - at.value)) return
  trying = low.value = false
  carried()
}
function waits() {
  waiting.value = true
  smooth = 0
  // the first picture and a place dragged to take their time
  const early = !at.value || v.value?.seeking || Date.now() - soughtAt < 3000
  calm()
  brief = window.setTimeout(stop, early ? 5000 : 400)
  lasting = window.setTimeout(stop, 8000)
}
function goes() { waiting.value = false; bad.value = false; calm() }

// ---- where one stopped: kept on this device, for the last forty videos ----
const KEY = 'video-at', LONG = 60
type At = [string, number, number][]
const read = (): At => { try { return JSON.parse(localStorage.getItem(KEY) ?? '[]') } catch { return [] } }
function keep(done = false) {
  if (long.value < LONG) return
  const rest = read().filter(x => x[0] !== props.m.url)
  if (!done && at.value > 10 && at.value < long.value - 10) rest.unshift([props.m.url, Math.floor(at.value), Date.now()])
  try { localStorage.setItem(KEY, JSON.stringify(rest.slice(0, 40))) } catch { /* no room, or not allowed */ }
}
let kept = 0
function began() {
  if (!v.value) return
  if (Number.isFinite(v.value.duration)) long.value = v.value.duration
  v.value.playbackRate = speed.value
  if (back) {
    // a time pressed while the file was changed over goes before where it was
    // (review bea0966 F20…F13-15)
    const b = back, to = asked
    back = null; asked = null
    v.value.currentTime = at.value = to ?? b.at
    if (b.play || to !== null) play()
    return
  }
  const was = read().find(x => x[0] === props.m.url)?.[1] ?? 0
  if (asked !== null) { v.value.currentTime = at.value = asked; asked = null; play() }
  else if (!at.value && was > 10 && was < long.value - 10) { v.value.currentTime = at.value = was; from.value = was; setTimeout(() => { from.value = 0 }, 6000) }
  if (props.autoplay && !touched.value) play()
}
function tick() {
  if (!v.value || seeking || back) return
  at.value = v.value.currentTime
  if (Math.abs(at.value - kept) > 5) { kept = at.value; keep() }
  better()
  watched()
}
// half of it played, wherever: dragged to 8:00 of ten minutes, or gone on
// with from 70%, one second counted as watched (review bea0966 F20…F13-10).
// Kept in parts of a second, or of a twentieth of a short one.
const parts = new Set<number>()
let playedAt = -1
function watched() {
  const now = v.value!.currentTime, was = playedAt
  playedAt = now
  if (halfSaid || !(long.value > 0) || was < 0 || now <= was || now - was > 3 * Math.max(1, speed.value)) return
  const one = Math.min(1, long.value / 20)
  for (let k = Math.floor(was / one); k * one < now; k++) parts.add(k)
  if (parts.size * one >= long.value / 2) { halfSaid = true; emit('half') }
}
function buffered() {
  const b = v.value?.buffered
  if (!b || !v.value) return
  for (let i = 0; i < b.length; i++) if (b.start(i) <= v.value.currentTime + 0.5 && b.end(i) >= v.value.currentTime) loaded.value = b.end(i)
}
function ended() { keep(true); bar.value = true }

function play() {
  touched.value = true; blocked.value = false
  void v.value?.play().catch(e => { if (e instanceof DOMException && e.name === 'NotAllowedError') blocked.value = true })
}
function toggle() {
  if (!v.value) return
  if (v.value.paused) play(); else v.value.pause()
}
// the button in the middle goes away with the press: the keys stay the player's
function begin() { toggle(); box.value?.focus({ preventScroll: true }) }
function to(secs: number) { if (v.value) { soughtAt = Date.now(); playedAt = -1; v.value.currentTime = at.value = Math.max(0, Math.min(long.value - 0.1, secs)); show() } }
let seeking = false
function drag(e: Event) { seeking = true; at.value = Number((e.target as HTMLInputElement).value) }
function dragged() { seeking = false; to(at.value) }
// pressed before the file is known: from there once it is, 0:00 too (review
// d70f746 F22-26)
let asked: number | null = null
watch(() => props.seek?.n, () => {
  const s = props.seek
  if (!s || !v.value) return
  from.value = 0
  if (v.value.readyState < 1) { asked = s.at; play(); return }
  to(s.at); play()
})
function pickSpeed(s: number) { speed.value = s; menu.value = ''; if (v.value) v.value.playbackRate = s }
function again() { bad.value = false; back = { at: at.value, play: true }; v.value?.load() }
// the copy cannot be read: the video itself
function failed() { if (small.value) noSmall.value = true; else { bad.value = true; emit('failed') } }

// ---- the comments over it: loaded once it plays and there are some ----
const Danmaku = defineAsyncComponent(() => import('./DanmakuLayer.vue'))
const flying = computed(() => talkOn.value && touched.value && !!props.talk?.length)
// changed over to the other file, it is still at the second it was at
const now = () => back ? at.value : v.value?.currentTime ?? 0
// where they are called so, the button says it in a word; elsewhere a picture
const WORDS: Record<string, string> = { zh: '弹', 'zh-Hant': '彈', ja: '弾' }
const word = computed(() => WORDS[locale.value] ?? '')
// the second a comment is written at (DK16): once it was played, and before its end
const written = () => v.value?.ended || at.value > long.value - 1 ? null : now()
let gone: (() => void) | null = null
watch(() => touched.value && !!props.talk, on => { gone?.(); gone = on ? plays(props.m.url, written) : null }, { immediate: true })

// written over it in full screen on a computer: from the second of the first
// letter, which an input method has in the box before it is in words
const words = ref(''), saying = ref(false), busy = ref(false), told = ref('')
const mouse = matchMedia('(min-width: 900px) and (hover: hover)').matches
const writes = computed(() => !!props.talk && !!props.say && full.value && mouse)
let first: number | undefined
function typed(e: Event) {
  if (!(e.target as HTMLInputElement).value) { first = undefined; return }
  const s = written()
  if (first === undefined && s !== null) first = Math.floor(s)
}
async function sendWords() {
  const text = words.value.trim()
  if (!props.say || !text || busy.value) return
  // out of the box at once: what is typed while it goes is the next one
  const second = first
  words.value = ''; first = undefined; busy.value = true
  const r = await props.say(text, second)
  busy.value = false
  if (r === null) { if (full.value) fullscreen(); return }
  if (!words.value && !composing.value) box.value?.focus({ preventScroll: true })
  told.value = r
  if (r) setTimeout(() => { told.value = '' }, 4000)
}
const composing = ref(false) // an input method has begun a word that words does not have yet
// Enter that only picks a word in an input method does not send
function enterWords(e: KeyboardEvent) { if (e.isComposing || e.keyCode === 229) return; e.preventDefault(); void sendWords() }

// the bar goes away while it plays, and comes back with a touch
let hide = 0
function show() {
  bar.value = true
  clearTimeout(hide)
  hide = window.setTimeout(() => { if (playing.value && !menu.value && !seeking && !saying.value) bar.value = false }, 3000)
}
watch(playing, show)
function tapped() { if (matchMedia('(hover: none)').matches && playing.value && !bar.value) { show(); return } toggle(); show() }

// no whole screen for a page (an iPhone): the player over everything on it, in
// the browser's top layer, where nothing it is in can cut or cover it. It is
// not moved in the page, so the video goes on.
type Box = HTMLElement & { webkitRequestFullscreen?: () => void; showPopover?: () => void; hidePopover?: () => void }
const filled = ref(false)
let letGo: (() => void) | null = null
function fill(on: boolean) {
  const el = box.value as Box | null
  if (on === filled.value) return
  if (on) {
    if (!el?.showPopover) { (v.value as (HTMLVideoElement & { webkitEnterFullscreen?: () => void }) | null)?.webkitEnterFullscreen?.(); return }
    el.setAttribute('popover', 'manual'); el.showPopover()
    letGo = holdPage()
  } else {
    if (el?.isConnected) el.hidePopover?.()
    el?.removeAttribute('popover')
    letGo?.(); letGo = null
  }
  filled.value = full.value = on
}
function fullscreen() {
  const el = box.value as Box | null
  if (filled.value) fill(false)
  else if (document.fullscreenElement) void document.exitFullscreen()
  else if (el?.requestFullscreen) void el.requestFullscreen().catch(() => fill(true))
  else if (el?.webkitRequestFullscreen) el.webkitRequestFullscreen()
  else fill(true)
}
const onFull = () => { full.value = document.fullscreenElement === box.value }
function keys(e: KeyboardEvent) {
  if (e.ctrlKey || e.metaKey || e.altKey) return
  if (e.key === ' ' || e.key === 'k') { if (e.target instanceof HTMLButtonElement && e.key === ' ') return; toggle() }
  else if (e.key === 'ArrowLeft') to(at.value - 10)
  else if (e.key === 'ArrowRight') to(at.value + 10)
  else if (e.key === 'f') fullscreen()
  else if (props.talk && (e.key === 'd' || e.key === 'D')) setTalk(!talkOn.value)
  else if (e.key === 'Escape' && filled.value) fill(false)
  else return
  e.preventDefault(); e.stopPropagation()
}
onMounted(() => {
  document.addEventListener('fullscreenchange', onFull)
  if (props.hold) box.value?.focus({ preventScroll: true })
})
onBeforeUnmount(() => { clearTimeout(hide); gone?.(); fill(false); calm(); keep(); document.removeEventListener('fullscreenchange', onFull) })
const pc = (x: number) => (long.value ? Math.min(100, x * 100 / long.value) : 0) + '%'
const line = computed(() => ({ '--at': pc(at.value), '--got': pc(Math.max(loaded.value, at.value)) }))
</script>

<template>
  <div ref="box" class="vy" :class="{ quiet: playing && !bar, full, filled }" tabindex="0" data-testid="video-player" @keydown="keys" @pointermove="show">
    <video ref="v" :src="src" :poster="m.poster" playsinline preload="metadata" :muted="muted" data-testid="player-video"
      @loadedmetadata="began" @timeupdate="tick" @progress="buffered" @play="playing = true" @pause="playing = false; calm(); keep()" @ended="ended"
      @waiting="waits" @playing="goes" @canplay="waiting = false" @error="failed" @click="tapped"></video>
    <Danmaku v-if="flying && v" :video="v" :now="now" :list="talk!" :secs="long" :rate="speed" :moving="playing && !waiting" :w="m.w" :h="m.h" />
    <div v-if="bad" class="bad" role="alert"><span>{{ t('vdo.y.bad') }}</span><button type="button" @click="again">{{ t('vdo.y.again') }}</button></div>
    <button v-else-if="!playing && (blocked || (!touched && !autoplay))" type="button" class="big" :aria-label="t('vdo.y.play')" data-testid="player-big" @click="begin">▶</button>
    <span v-else-if="waiting" class="spin" aria-hidden="true"></span>
    <div v-if="from" class="from" data-testid="player-from"><span>{{ t('vdo.y.from', { at: clock(from) }) }}</span><button type="button" @click="to(0); from = 0">{{ t('vdo.y.start') }}</button></div>
    <div v-else-if="told" class="from" role="status" data-testid="player-told">{{ told }}</div>
    <div v-else-if="lowered" class="from" role="status" data-testid="player-lowered">{{ t('vdo.q.down', { p: smallName }) }}</div>
    <div class="bar" @click.stop>
      <input class="seek" type="range" min="0" :max="Math.max(0.1, long)" step="0.1" :value="at" :style="line" :aria-label="t('vdo.y.seek')" :aria-valuetext="clock(at)" data-testid="player-seek" @input="drag" @change="dragged" />
      <div class="row" :class="{ writes }">
        <button type="button" :aria-label="t(playing ? 'vdo.y.pause' : 'vdo.y.play')" data-testid="player-play" @click="toggle">
          <svg viewBox="0 0 24 24" width="22" height="22" fill="currentColor"><path v-if="playing" d="M7 5h4v14H7zM13 5h4v14h-4z" /><path v-else d="M8 5v14l11-7z" /></svg></button>
        <button type="button" :aria-label="t(muted ? 'vdo.y.sound' : 'vdo.y.mute')" @click="muted = !muted">
          <svg viewBox="0 0 24 24" width="21" height="21" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M4 9.5v5h3.5L12 18.5v-13L7.5 9.5z" fill="currentColor" /><path v-if="muted" d="M16 9.5l5 5m0-5l-5 5" /><path v-else d="M15.5 9a4 4 0 0 1 0 6M18 6.5a7.5 7.5 0 0 1 0 11" /></svg></button>
        <span class="time" data-testid="player-time">{{ clock(at) }} / {{ clock(long) }}</span>
        <form v-if="writes" class="say" @submit.prevent="sendWords">
          <input v-model="words" maxlength="300" :placeholder="t('vdo.d.say')" :aria-label="t('vdo.d.say')" enterkeyhint="send" data-testid="player-say" @input="typed" @compositionstart="composing = true" @compositionend="composing = false" @focus="saying = true; show()" @blur="saying = false; show()" @keydown.stop @keydown.enter.exact="enterWords" />
          <button class="go" :disabled="busy || !words.trim()" data-testid="player-say-send">{{ t('fd.send') }}</button>
        </form>
        <button v-if="talk" type="button" class="dan" :class="{ on: talkOn }" :aria-label="t('vdo.d')" :title="t('vdo.d')" :aria-pressed="talkOn" data-testid="player-talk-on" @click="setTalk(!talkOn)"><i>
          <template v-if="word">{{ word }}</template>
          <svg v-else viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M4 6h9M17 6h3M4 11h4M12 11h8M4 16h11" /></svg></i></button>
        <span class="sp">
          <button type="button" class="tag" :aria-label="t('vdo.y.speed')" :aria-expanded="menu === 'speed'" data-testid="player-speed" @click="menu = menu === 'speed' ? '' : 'speed'">{{ speed }}×</button>
          <span v-if="menu === 'speed'" class="menu"><button v-for="s in SPEEDS" :key="s" type="button" :class="{ on: s === speed }" :data-speed="s" @click="pickSpeed(s)">{{ s }}×</button></span>
        </span>
        <span v-if="m.small" class="sp">
          <button type="button" class="tag" :aria-label="t('vdo.q')" :aria-expanded="menu === 'quality'" data-testid="player-quality" :data-now="small ? 'small' : 'full'" @click="menu = menu === 'quality' ? '' : 'quality'">{{ quality === 'auto' ? t('vdo.q.auto') : small ? smallName : fullName }}</button>
          <span v-if="menu === 'quality'" class="menu q"><button v-for="[q, name, note] in QUALITIES" :key="q" type="button" :class="{ on: q === quality }" :data-quality="q" @click="pick(q)"><b>{{ name }}</b><small>{{ note }}</small></button></span>
        </span>
        <button type="button" :aria-label="t('vdo.y.full')" data-testid="player-full" @click="fullscreen">
          <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path v-if="full" d="M9 4v5H4M15 4v5h5M9 20v-5H4M15 20v-5h5" /><path v-else d="M4 9V4h5M20 9V4h-5M4 15v5h5M20 15v5h-5" /></svg></button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.vy { position: relative; width: 100%; height: 100%; background: #000; overflow: hidden; outline: 0; display: grid; isolation: isolate; }
.vy:focus-visible:not(.full) { box-shadow: inset 0 0 0 2px #f5cd6a; }
video { width: 100%; height: 100%; object-fit: contain; display: block; min-height: 0; }
/* over the bar, which reaches the middle of a wide video on a small phone */
.big { z-index: 1; position: absolute; top: 50%; left: 50%; transform: translate(-50%, -50%); width: 66px; height: 66px; border: 0; border-radius: 50%; background: rgba(0, 0, 0, .55); color: #fff; font-size: 24px; padding-inline-start: 6px; cursor: pointer; }
.spin { position: absolute; top: 50%; left: 50%; width: 40px; height: 40px; margin: -20px; border-radius: 50%; border: 3px solid rgba(255, 255, 255, .3); border-top-color: #fff; animation: vy-spin 1s linear infinite; pointer-events: none; }
@keyframes vy-spin { to { transform: rotate(360deg); } }
.bad { position: absolute; inset: 0; display: grid; place-content: center; justify-items: center; gap: 10px; background: rgba(0, 0, 0, .75); color: #fff; padding: 20px; text-align: center; }
.bad button, .from button { border: 1px solid rgba(255, 255, 255, .6); background: none; color: #fff; border-radius: 999px; padding: 5px 14px; font: inherit; font-size: 13px; cursor: pointer; }
/* over the bar, out of the way of the comments at the top (DK15) */
.from { position: absolute; bottom: calc(90px + env(safe-area-inset-bottom)); inset-inline-start: 12px; max-width: calc(100% - 24px); box-sizing: border-box; display: flex; flex-wrap: wrap; gap: 6px 10px; align-items: center; background: rgba(0, 0, 0, .68); color: #fff; border-radius: 14px; padding: 6px 12px; font-size: 13px; }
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
/* its own whole screen, where the browser gives a page none */
.vy.filled { position: fixed; inset: 0; width: 100%; height: 100%; max-width: none; max-height: none; margin: 0; padding: 0; border: 0; touch-action: none; }
.filled .bar { padding-inline: max(12px, env(safe-area-inset-left)) max(12px, env(safe-area-inset-right)); }
.writes .time { flex: none; margin-inline-end: 14px; }
.say { flex: 0 1 460px; margin-inline-end: auto; display: flex; align-items: center; gap: 4px; height: 34px; box-sizing: border-box; padding: 3px 3px 3px 14px; border: 1px solid rgba(255, 255, 255, .35); border-radius: 999px; background: rgba(0, 0, 0, .35); }
.say input { flex: 1; min-width: 0; border: 0; background: none; color: #fff; font: inherit; font-size: 14px; outline: 0; padding: 0; height: auto; }
.say input::placeholder { color: rgba(255, 255, 255, .6); } .say:focus-within { border-color: #f5cd6a; }
.row .say .go { height: 26px; padding: 0 14px; border-radius: 999px; background: #f5cd6a; color: #3b1f14; font-size: 13px; } .row .say .go:disabled { opacity: .45; }
.dan i { font-style: normal; font-size: 14px; font-weight: 700; line-height: 1; width: 26px; height: 26px; box-sizing: border-box; display: grid; place-items: center; border: 1.5px solid #fff; border-radius: 6px; position: relative; opacity: .8; }
.dan.on i { background: #f5cd6a; border-color: #f5cd6a; color: #3b1f14; opacity: 1; }
.dan:not(.on) i::after { content: ""; position: absolute; left: -4px; right: -4px; top: 50%; height: 2px; margin-top: -1px; background: #fff; transform: rotate(-45deg); }
.sp { position: relative; }
.row .tag { border: 1px solid rgba(255, 255, 255, .7); border-radius: 6px; height: 26px; min-width: 42px; font-size: 13px; }
.menu { position: absolute; bottom: 36px; inset-inline-end: 0; background: rgba(20, 14, 11, .94); border-radius: 10px; padding: 4px; display: grid; }
.menu.q { width: max-content; }
.menu.q button { display: flex; justify-content: space-between; align-items: baseline; gap: 22px; padding: 9px 14px; height: auto; text-align: start; font-size: 14px; }
.menu.q b { font-weight: 500; } .menu.q small { color: rgba(255, 255, 255, .62); font-size: 12px; }
.row .tag { padding: 0 7px; }
/* a narrow phone: six buttons and the time in one row */
@media (max-width: 420px) { .row { gap: 2px; } .row button { min-width: 33px; } .row .tag { min-width: 36px; padding: 0 5px; } }
.menu button { padding: 0 16px; border-radius: 7px; } .menu button.on { background: rgba(245, 205, 106, .18); color: #f5cd6a; }
</style>

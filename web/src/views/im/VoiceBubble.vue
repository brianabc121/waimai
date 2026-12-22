<script setup lang="ts">
// A voice message (docs/IM_UX_DESIGN.md §6.11, mockup 05): play and pause,
// a waveform that fills as it plays and can be tapped or dragged to any
// point, 1× / 1.5× / 2×, and a red dot until the reader first plays one of
// the other side's. One plays at a time on the page; when one of theirs ends,
// the next of theirs not played yet goes on by itself.
//
// Where the server keeps whether it was played (heard given: a store's chat,
// support, a rider's; docs/READ_RECEIPT_DESIGN.md §8) that is what counts,
// on every device: the first play of theirs says so (heard), and one's own
// has a grey dot until the other side played it.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { extend, t } from '../../i18n'

const props = defineProps<{ src: string; sec: number; mine: boolean; heard?: boolean }>()
const emit = defineEmits<{ gone: []; heard: [] }>()

extend({
  'ix.v_play': ['播放语音', 'Play voice message'], 'ix.v_pause': ['暂停', 'Pause'],
  'ix.v_speed': ['播放速度', 'Playback speed'], 'ix.v_new': ['没听过', 'Not played yet'],
  'ix.v_unheard': ['对方还没听', 'Not played by them yet'],
})

// ---- what this device remembers: the speed, and which were played ----
const PLAYED = 'ix-voice-played'
function readList(): string[] { try { return JSON.parse(localStorage.getItem(PLAYED) || '[]') } catch { return [] } }
function markPlayed(src: string) {
  try { localStorage.setItem(PLAYED, JSON.stringify([src, ...readList().filter(x => x !== src)].slice(0, 300))) } catch { /* only a mark */ }
}

const root = ref<HTMLElement | null>(null)
const playing = ref(false), at = ref(0)
const played = ref(props.mine || props.heard === true || (props.heard === undefined && readList().includes(props.src)))
// played on another device (or by a colleague): the red dot goes here too
watch(() => props.heard, h => { if (h) played.value = true })
const total = computed(() => Math.max(1, props.sec))
let audio: HTMLAudioElement | null = null

// one at a time on the page
const self = { stop: () => audio?.pause() }

// bars from the address: the same message has the same shape everywhere
const bars = computed(() => {
  let h = 0
  for (const c of props.src) h = (h * 31 + c.charCodeAt(0)) >>> 0
  const n = Math.min(32, 14 + Math.round(total.value / 2))
  return Array.from({ length: n }, () => { h = (h * 1103515245 + 12345) >>> 0; return 25 + (h % 75) })
})
const done = computed(() => Math.min(1, at.value / total.value))

function ensure(): HTMLAudioElement {
  if (audio) return audio
  const a = new Audio()
  a.preload = 'none'
  a.src = props.src
  a.ontimeupdate = () => { at.value = a.currentTime }
  a.onplay = () => { playing.value = true }
  a.onpause = () => { playing.value = false }
  a.onended = () => { playing.value = false; at.value = 0; if (!props.mine) next() }
  a.onerror = () => { playing.value = false; emit('gone') }
  audio = a
  return a
}
function play() {
  const a = ensure()
  if (window.__ixVoice && window.__ixVoice !== self) window.__ixVoice.stop()
  window.__ixVoice = self
  a.playbackRate = speed.value
  // "heard" is said once it plays: a recording that cannot be had any more
  // (the bubble turns to 已失效) was reported as heard all the same, and its
  // sender read "听过" of a message nobody heard (review 21f1e0c F10a-17)
  void a.play().then(() => {
    if (!played.value) { played.value = true; markPlayed(props.src) }
    if (!props.mine && props.heard === false) emit('heard')
  }, () => { playing.value = false })
}
function toggle() { if (playing.value) audio?.pause(); else play() }
function faster() {
  speed.value = speeds[(speeds.indexOf(speed.value) + 1) % speeds.length]
  if (audio) audio.playbackRate = speed.value
  try { localStorage.setItem(SPEED, String(speed.value)) } catch { /* only a preference */ }
}
// another one's speed changed: this one plays at it too
watch(speed, v => { if (audio) audio.playbackRate = v })
// tap or drag on the waveform: to that point
function seek(e: PointerEvent) {
  const box = (e.currentTarget as HTMLElement).getBoundingClientRect()
  let f = (e.clientX - box.left) / box.width
  if (getComputedStyle(e.currentTarget as HTMLElement).direction === 'rtl') f = 1 - f
  const a = ensure()
  const to = Math.max(0, Math.min(1, f)) * (Number.isFinite(a.duration) && a.duration > 0 ? a.duration : total.value)
  at.value = to
  try { a.currentTime = to } catch { /* not loaded yet: it starts there once it is */ }
  if (!playing.value) play()
}
let dragging = false
function down(e: PointerEvent) { dragging = true; (e.currentTarget as HTMLElement).setPointerCapture?.(e.pointerId); seek(e) }
function move(e: PointerEvent) { if (dragging) seek(e) }
function up() { dragging = false }
function key(e: KeyboardEvent) {
  const a = ensure()
  if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') {
    e.preventDefault()
    a.currentTime = Math.max(0, Math.min(total.value, a.currentTime + (e.key === 'ArrowRight' ? 3 : -3)))
  }
}

// the next of theirs not played yet, further down the same conversation
function next() {
  const list = root.value?.closest('[data-voices]')
  if (!list || !root.value) return
  const all = [...list.querySelectorAll<HTMLElement>('[data-voice][data-unplayed]')]
  const after = all.find(el => root.value!.compareDocumentPosition(el) & Node.DOCUMENT_POSITION_FOLLOWING)
  after?.dispatchEvent(new CustomEvent('voice-play'))
}
onMounted(() => root.value?.addEventListener('voice-play', play))
onBeforeUnmount(() => {
  root.value?.removeEventListener('voice-play', play)
  if (window.__ixVoice === self) window.__ixVoice = undefined
  audio?.pause(); audio = null
})
const clock = (s: number) => `${Math.floor(s / 60)}:${String(Math.floor(s % 60)).padStart(2, '0')}`
</script>

<script lang="ts">
import { ref as shared } from 'vue'
declare global { interface Window { __ixVoice?: { stop: () => void } } }
// the speed is one for every voice message on the device
const SPEED = 'ix-voice-speed', speeds = [1, 1.5, 2]
function readSpeed(): number { try { const n = Number(localStorage.getItem(SPEED)); return speeds.includes(n) ? n : 1 } catch { return 1 } }
const speed = shared(readSpeed())
</script>

<template>
  <span ref="root" class="ixv" :class="{ me: mine, on: playing }" :style="{ width: Math.min(150 + total * 3, 280) + 'px' }" data-voice data-testid="voice" :data-unplayed="played ? null : ''" :data-heard="heard === undefined ? null : String(heard)" :data-playing="playing || null">
    <button type="button" class="ixv-play" :aria-label="t(playing ? 'ix.v_pause' : 'ix.v_play')" data-testid="voice-play" @click.stop="toggle">
      <svg viewBox="0 0 24 24" width="18" height="18" fill="currentColor" aria-hidden="true"><path v-if="playing" d="M7 5h4v14H7zM13 5h4v14h-4z" /><path v-else d="M8 5v14l11-7z" /></svg>
    </button>
    <span class="ixv-mid">
      <span class="ixv-wave" role="slider" tabindex="0" :aria-label="t('ix.v_play')" aria-valuemin="0" :aria-valuemax="total" :aria-valuenow="Math.round(at)"
        data-testid="voice-wave" @pointerdown.stop="down" @pointermove="move" @pointerup="up" @pointercancel="up" @keydown="key" @click.stop>
        <i v-for="(h, n) in bars" :key="n" :class="{ lit: (n + .5) / bars.length <= done }" :style="{ height: h + '%' }"></i>
      </span>
      <span class="ixv-meta"><span data-testid="voice-time">{{ playing || at ? clock(at) : clock(total) }}</span>
        <i v-if="!played" class="ixv-dot" :title="t('ix.v_new')" data-testid="voice-new"></i>
        <i v-else-if="mine && heard === false" class="ixv-dot grey" :title="t('ix.v_unheard')" data-testid="voice-unheard"></i></span>
    </span>
    <button type="button" class="ixv-speed" :aria-label="t('ix.v_speed')" :title="t('ix.v_speed')" data-testid="voice-speed" @click.stop="faster">{{ speed }}×</button>
  </span>
</template>

<style scoped>
/* longer ones a little wider, as far as the bubble goes */
.ixv { display: flex; align-items: center; gap: 8px; min-width: 0; max-width: 100%; padding: 2px 0; }
.ixv-play { flex: none; width: 34px; height: 34px; border-radius: 50%; border: 0; display: grid; place-items: center; cursor: pointer;
  background: var(--red, #a02c20); color: #fff; }
.ixv.me .ixv-play { background: #fff; color: var(--red, #a02c20); }
.ixv-mid { flex: 1; min-width: 0; display: grid; gap: 2px; }
.ixv-wave { display: flex; align-items: center; gap: 2px; height: 26px; overflow: hidden; cursor: pointer; touch-action: none; outline-offset: 2px; }
.ixv-wave i { flex: 1; min-width: 2px; max-width: 4px; border-radius: 2px; background: color-mix(in srgb, currentColor 30%, transparent); }
.ixv-wave i.lit { background: var(--red, #a02c20); }
.ixv.me .ixv-wave i.lit { background: currentColor; }
.ixv-meta { display: flex; align-items: center; gap: 6px; font-size: 11px; opacity: .75; font-variant-numeric: tabular-nums; }
.ixv-dot { width: 7px; height: 7px; border-radius: 50%; background: #d92d20; }
.ixv-dot.grey { background: currentColor; opacity: .55; }
.ixv-speed { flex: none; min-width: 34px; height: 22px; padding: 0 6px; border-radius: 11px; border: 1px solid color-mix(in srgb, currentColor 35%, transparent);
  background: none; color: inherit; font: inherit; font-size: 11px; font-weight: 700; cursor: pointer; }
.ixv.on .ixv-play svg { animation: ixv-pulse 1s infinite; }
@keyframes ixv-pulse { 50% { opacity: .55; } }
</style>

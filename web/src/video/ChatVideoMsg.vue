<script setup lang="ts">
// A video in a chat (docs/CHAT_VIDEO_DESIGN.md §7, 效果图 04): its still, ▶
// and how long (bottom left: the time of the message is over the bottom
// right); how large, when it is a big one. A press plays it full
// screen, where it can be dragged, played faster and kept on the phone.
// blur: sent by someone the reader never wrote to (§11, 效果图 06): covered,
// the first press shows it (remembered on this device), the next plays it.
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { t } from '../i18n'
import { bytesText, clock } from './plan'
import ChatVideoView from './ChatVideoView.vue'
import './chatStrings'

const props = defineProps<{ src: string; poster?: string; sec?: number; size?: number; w?: number; h?: number; heard?: boolean; testid?: string; blur?: boolean }>()
const emit = defineEmits<{ play: []; gone: [] }>()
const open = ref(false)
// its still did not come: the net, or its file is there no more. Only the
// second makes it a video that ran out (review d70f746 F22-24)
const noStill = ref(false)
// asked for again when it is there after all, twice at most, and when it is
// another one (review bea0966 F20…F13-9: one lost second, and it was a dark
// square until the chat was opened again)
let again = 0, soon = 0
watch(() => props.poster, () => { clearTimeout(soon); again = 0; noStill.value = false })
onBeforeUnmount(() => clearTimeout(soon))
async function still() {
  noStill.value = true
  const of = props.poster
  const res = await fetch(props.poster!, { credentials: 'same-origin' }).catch(() => null)
  void res?.body?.cancel().catch(() => {})
  if (of !== props.poster) return
  if (res?.status === 404 || res?.status === 410) emit('gone')
  else if (again < 2) soon = window.setTimeout(() => { noStill.value = false }, res?.ok ? 1000 * ++again : 5000 * ++again)
}
const shown = ref(wasShown(props.src))
const covered = computed(() => !!props.blur && !shown.value)
// a short one says no size
const big = computed(() => (props.size ?? 0) >= 10e6)
const ratio = computed(() => props.w && props.h ? `${props.w} / ${props.h}` : '16 / 9')
function play() {
  if (covered.value) { shown.value = true; keepShown(props.src); return }
  open.value = true; emit('play')
}
</script>

<script lang="ts">
// the covered videos shown on this device, the latest 200
const SHOWN = 'cv_shown'
function shownList(): string[] {
  try { const v = JSON.parse(localStorage.getItem(SHOWN) ?? '[]'); return Array.isArray(v) ? v : [] } catch { return [] }
}
function wasShown(src: string) { return shownList().includes(src) }
function keepShown(src: string) {
  try { localStorage.setItem(SHOWN, JSON.stringify([...shownList().filter(s => s !== src), src].slice(-200))) } catch { /* private mode */ }
}
</script>

<template>
  <button type="button" class="cvm" :class="{ blur: covered }" :style="{ aspectRatio: ratio }" :aria-label="covered ? t('cv.b.show') : t('vdo.y.play')"
    :data-testid="testid || 'chat-video'" :data-heard="heard ? '' : null" :data-size="size || null" :data-blur="covered ? '' : null" @click.stop="play">
    <img v-if="poster && !noStill" :src="poster" alt="" loading="lazy" @error="still" />
    <span v-if="covered" class="mask" data-testid="chat-video-blur"><b>{{ t('cv.b.title', { len: clock(sec ?? 0) }) }}</b>{{ t('cv.b.why') }}<i>{{ t('cv.b.show') }}</i></span>
    <template v-else>
      <i class="pl" aria-hidden="true">▶</i>
      <b class="len">{{ clock(sec ?? 0) }}</b>
    </template>
  </button>
  <small v-if="big" class="cvm-size" data-testid="chat-video-size">{{ t('vdo.q.about', { size: bytesText(size ?? 0) }) }}</small>
  <ChatVideoView v-if="open" :src="src" :poster="poster" :sec="sec" :size="size" :w="w" :h="h" @close="open = false" @gone="open = false; emit('gone')" />
</template>

<style scoped>
.cvm { position: relative; display: block; width: min(220px, 60vw); max-height: 320px; border: 0; padding: 0; border-radius: 10px; overflow: hidden; background: #2a1d16; cursor: pointer; }
.cvm img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; }
.pl { position: absolute; top: 50%; left: 50%; transform: translate(-50%, -50%); width: 46px; height: 46px; border-radius: 50%; background: rgba(0, 0, 0, .5); color: #fff; font-style: normal; font-size: 18px; display: grid; place-items: center; padding-inline-start: 4px; }
.len { position: absolute; inset-inline-start: 6px; bottom: 6px; color: #fff; font-size: 12px; background: rgba(0, 0, 0, .6); border-radius: 4px; padding: 0 5px; font-variant-numeric: tabular-nums; }
.cvm-size { display: block; font-size: 12px; color: #6f5a4b; padding: 3px 4px 0; }
.cvm.blur { min-height: 150px; }
.cvm.blur img { filter: blur(22px) saturate(.7); transform: scale(1.15); }
.mask { position: absolute; inset: 0; display: grid; align-content: center; justify-items: center; gap: 6px; padding: 12px; background: rgba(40, 28, 20, .35);
  color: #fff; font-size: 12px; line-height: 1.4; text-align: center; }
.mask b { font-size: 14px; font-weight: 600; }
.mask i { font-style: normal; margin-top: 4px; padding: 3px 14px; border: 1px solid rgba(255, 255, 255, .75); border-radius: 999px; font-size: 13px; }
</style>

<script setup lang="ts">
// A video in a chat (docs/CHAT_VIDEO_DESIGN.md §7, 效果图 04): its still, ▶
// and how long (bottom left: the time of the message is over the bottom
// right); how large, when it is a big one. A press plays it full
// screen, where it can be dragged, played faster and kept on the phone.
import { computed, ref } from 'vue'
import { t } from '../i18n'
import { bytesText, clock } from './plan'
import ChatVideoView from './ChatVideoView.vue'
import './chatStrings'

const props = defineProps<{ src: string; poster?: string; sec?: number; size?: number; w?: number; h?: number; heard?: boolean; testid?: string }>()
const emit = defineEmits<{ play: []; gone: [] }>()
const open = ref(false)
// a short one says no size
const big = computed(() => (props.size ?? 0) >= 10e6)
const ratio = computed(() => props.w && props.h ? `${props.w} / ${props.h}` : '16 / 9')
function play() { open.value = true; emit('play') }
</script>

<template>
  <button type="button" class="cvm" :style="{ aspectRatio: ratio }" :aria-label="t('vdo.y.play')" :data-testid="testid || 'chat-video'" :data-heard="heard ? '' : null"
    :data-size="size || null" @click.stop="play">
    <img v-if="poster" :src="poster" alt="" loading="lazy" @error="emit('gone')" />
    <i class="pl" aria-hidden="true">▶</i>
    <b class="len">{{ clock(sec ?? 0) }}</b>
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
</style>

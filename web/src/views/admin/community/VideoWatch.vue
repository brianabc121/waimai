<script setup lang="ts">
// The player beside the decision on a post's long video (docs/
// PLAZA_VIDEO_DESIGN.md §10.3): it starts where a frame was pressed, and
// plays up to four times as fast.
import { ref, watch } from 'vue'
import { t } from '../../../i18n'
import { bytesText, clock } from '../../../video/plan'
import type { ModVideo } from './community'

// seek: play from here; its n changes with every press
const props = defineProps<{ video: ModVideo; seek: { at: number; n: number } }>()
const emit = defineEmits<{ now: [at: number] }>()
const el = ref<HTMLVideoElement | null>(null)
const speed = ref(2), bad = ref(false)
watch(() => props.seek.n, async () => {
  const v = el.value
  if (!v) return
  v.currentTime = props.seek.at
  v.playbackRate = speed.value
  emit('now', props.seek.at)
  try { await v.play() } catch { /* the browser wants a press on the player itself */ }
})
watch(() => props.video.id, () => { bad.value = false })
function fast(x: number) { speed.value = x; if (el.value) el.value.playbackRate = x }
const ready = () => { if (el.value) el.value.playbackRate = speed.value }
</script>

<template>
  <div class="vw" data-testid="cyq-watch">
    <video v-if="video.url && !bad" ref="el" :key="video.id" :src="video.url" :poster="video.poster" controls playsinline preload="metadata" data-testid="cyq-player"
      @loadedmetadata="ready" @timeupdate="emit('now', ($event.target as HTMLVideoElement).currentTime)" @error="bad = true"></video>
    <p v-else class="muted small">{{ t(video.url ? 'cy.vw.bad' : 'cy.vw.' + (video.state === 'failed' ? 'failed' : 'wait')) }}</p>
    <div class="row">
      <span class="muted small">{{ clock(video.secs) }} · {{ video.w }}×{{ video.h }} · {{ bytesText(video.size) }}</span>
      <span class="sp"><button v-for="x in [1, 2, 4]" :key="x" type="button" :class="{ on: speed === x }" :data-speed="x" @click="fast(x)">{{ x }}×</button></span>
    </div>
  </div>
</template>

<style scoped>
.vw { display: grid; gap: 6px; }
video { width: 100%; max-height: 46vh; background: #000; border-radius: 8px; display: block; }
.row { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center; gap: 8px; }
.sp { display: inline-flex; gap: 4px; }
.sp button { border: 1px solid var(--line); background: #fff; color: var(--ink); border-radius: 6px; padding: 3px 9px; cursor: pointer; font: inherit; font-size: 13px; }
.sp button.on { background: var(--brand); border-color: var(--brand); color: #fff; }
p { margin: 0; }
</style>

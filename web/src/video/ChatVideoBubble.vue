<script setup lang="ts">
// One's own video on its way into the chat (docs/CHAT_VIDEO_DESIGN.md §6.3–
// §6.5, 效果图 02, 03): its frame and length, how far it is, and pause or
// give it up. One left half sent asks for its file again; one that did not
// go says why until it is put away. Once in the chat it is a message.
import { computed, ref } from 'vue'
import { intlTag, t } from '../i18n'
import { clock, secsOf } from './plan'
import { toGo } from './sender'
import { ahead, drop, type Item } from './chatSend'
import { chatVideoError } from './chatStrings'
import { timeText } from './strings'

const props = defineProps<{ it: Item }>()
const job = props.it.job, s = props.it.s

const all = computed(() => secsOf(job.cut) || 1)
const pct = computed(() => job.step === 'sent' ? 100 : Math.min(99, Math.floor(job.sent * 100 / all.value)))
const line = computed(() => {
  switch (job.step) {
    case 'look': return t('cv.s.look')
    case 'try': return t('cv.s.try')
    case 'wait': return t('cv.s.wait', { n: Math.max(1, ahead(props.it)) })
    case 'cut': return t('vdo.s.cut')
    case 'ask': return t('vdo.s.ask')
    case 'busy': return t('cv.busy')
    case 'left': return t('cv.s.left', { a: clock(job.sent), b: clock(all.value) })
    case 'sent': return t('cv.s.sent')
    case 'failed': return t('cv.s.failed')
    case 'run':
      if (job.paused) return t('cv.s.paused', { p: pct.value })
      if (job.off) return t('cv.s.off')
      if (job.hold) return t('vdo.s.hold')
      return t(job.route === 'local' ? 'cv.s.run' : 'cv.s.raw', { p: pct.value })
  }
  return ''
})
const more = computed(() => {
  if (job.step === 'failed') return chatVideoError(job.error, job.way?.chat?.why ? { why: job.way.chat.why } : job.details)
  if (job.step === 'run' && !job.paused && !job.off && !job.hold) return toGo(job) < 30 ? t('vdo.togo1') : t('vdo.togo', { time: timeText(toGo(job)) })
  if (job.step === 'left' && job.at) return t('cv.kept', { at: new Date(new Date(job.at).getTime() + 86400000).toLocaleString(intlTag(), { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' }) })
  return ''
})
// the ring round the frame: what is sent
const R = 19, ring = 2 * Math.PI * R
const dash = computed(() => `${ring * pct.value / 100} ${ring}`)

const no = ref('')
async function stop() {
  no.value = ''
  if (job.step !== 'failed' && !confirm(t('cv.stop_ask'))) return
  const why = await drop(props.it)
  if (why) no.value = chatVideoError(why)
}
const input = ref<HTMLInputElement | null>(null)
function picked(e: Event) {
  const el = e.target as HTMLInputElement, f = el.files?.[0]
  el.value = ''
  const w = job.room?.mine?.find(x => x.id === job.id)
  if (f && w) void s.again(f, w.source.print)
}
</script>

<template>
  <div class="cvb" :data-step="job.step" :data-id="job.id || null" data-testid="cv-bubble">
    <div class="th" :style="{ aspectRatio: job.info && job.info.w && job.info.h ? `${job.info.w} / ${job.info.h}` : '16 / 9' }">
      <img v-if="job.cover" :src="job.cover.url" alt="" />
      <svg v-if="['run', 'wait', 'try', 'look', 'sent'].includes(job.step)" class="ring" viewBox="0 0 44 44" aria-hidden="true">
        <circle cx="22" cy="22" :r="R" fill="rgba(0,0,0,.45)" stroke="rgba(255,255,255,.3)" stroke-width="3" />
        <circle cx="22" cy="22" :r="R" fill="none" stroke="#fff" stroke-width="3" stroke-linecap="round" :stroke-dasharray="dash" transform="rotate(-90 22 22)" />
      </svg>
      <b class="len">{{ clock(all) }}</b>
    </div>
    <div class="tx">
      <span class="l" data-testid="cv-line">{{ line }}</span>
      <small v-if="more" :class="{ bad: job.step === 'failed' }" data-testid="cv-more">{{ more }}</small>
      <small v-if="no" class="bad" role="alert" data-testid="cv-no">{{ no }}</small>
      <small v-if="job.wrong" class="bad" data-testid="cv-wrong">{{ t('vdo.wrong', { name: job.name }) }}</small>
    </div>
    <div class="acts">
      <template v-if="job.step === 'run'">
        <button v-if="!job.paused && !job.hold" type="button" data-testid="cv-pause" @click="s.pause(true)">{{ t('vdo.b.pause') }}</button>
        <button v-else type="button" data-testid="cv-go" @click="s.pause(false); s.holdForWifi(false)">{{ t('vdo.b.go') }}</button>
      </template>
      <template v-if="job.step === 'left'">
        <button type="button" class="main" data-testid="cv-again" @click="input?.click()">{{ t('vdo.left_go') }}</button>
        <input ref="input" type="file" accept="video/*,.mov,.mkv,.m4v" hidden data-testid="cv-again-input" @change="picked" />
      </template>
      <button v-if="job.step === 'ask'" type="button" class="main" data-testid="cv-raw" @click="s.sendRaw()">{{ t('cv.raw_go') }}</button>
      <button v-if="job.step === 'busy'" type="button" class="main" data-testid="cv-takeover" @click="s.takeOver()">{{ t('vdo.busy_go') }}</button>
      <button v-if="job.step !== 'sent'" type="button" data-testid="cv-stop" @click="stop">{{ job.step === 'failed' ? t('cv.put_away') : t('cv.stop') }}</button>
    </div>
  </div>
</template>

<style scoped>
.cvb { display: grid; gap: 7px; width: min(250px, 66vw); background: #fff; border: 1px solid #ecc98f; border-radius: 14px; padding: 6px 6px 8px; color: #2f1810; }
.th { position: relative; width: 100%; max-height: 300px; border-radius: 10px; overflow: hidden; background: #3b2a20; display: grid; place-items: center; }
.th img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; }
.ring { position: relative; width: 48px; height: 48px; }
.len { position: absolute; inset-inline-end: 6px; bottom: 6px; color: #fff; font-size: 12px; background: rgba(0, 0, 0, .6); border-radius: 4px; padding: 0 5px; font-variant-numeric: tabular-nums; }
.tx { display: grid; gap: 2px; padding: 0 4px; min-width: 0; }
.l { font-size: 13.5px; font-variant-numeric: tabular-nums; }
.tx small { color: #6f5a4b; font-size: 12px; overflow-wrap: anywhere; }
.tx .bad { color: var(--bad, #b3261e); }
.acts { display: flex; flex-wrap: wrap; gap: 6px; padding: 0 4px; }
.acts button { border: 1px solid #d8b27a; background: #fff; color: #8a2a1c; border-radius: 999px; padding: 3px 12px; font: inherit; font-size: 12.5px; cursor: pointer; min-height: 28px; }
.acts .main { background: #a02c20; border-color: #a02c20; color: #fff; }
</style>

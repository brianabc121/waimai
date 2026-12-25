<script setup lang="ts">
// A video looked at before it goes into a chat (docs/CHAT_VIDEO_DESIGN.md
// §6.2, 效果图 02): it plays; both ends may be trimmed; how large it is now
// and when it goes out. It is read, tried and sent already while it is
// looked at, so that "send" often finds it there; "cancel" gives it up.
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { t } from '../i18n'
import { bytesText, clock, secsOf } from './plan'
import { askedSecs, onCellular, toGo, toSend } from './sender'
import { ahead, drop, send, type Item } from './chatSend'
import { chatVideoError } from './chatStrings'
import { timeText } from './strings'
import VideoTrim from './VideoTrim.vue'

const props = defineProps<{ it: Item }>()
const emit = defineEmits<{ close: []; sent: [] }>()
const job = props.it.job, s = props.it.s

const src = ref('')
const box = ref<HTMLElement | null>(null)
onMounted(() => { src.value = s.fileUrl(); box.value?.focus() })
onBeforeUnmount(() => { if (src.value) URL.revokeObjectURL(src.value) })

const most = computed(() => job.room ? Math.min(job.room.max_secs, job.room.left_secs) : 0)
const secs = computed(() => secsOf(job.cut))
// a part chosen: how long it is
const cut = computed(() => ['run', 'wait', 'try'].includes(job.step) && !!job.info && Math.abs(secs.value - job.info.secs) > 0.5)
const side = computed(() => job.info && job.info.w && job.info.h ? Math.min(job.info.w, job.info.h) + 'p' : '')
const info = computed(() => job.info ? t('cv.info', { p: side.value || '—', secs: clock(job.info.secs), size: bytesText(job.size) }) : '')
const out = computed(() => job.route === 'local' && job.make ? t('cv.out', { size: bytesText(toSend(job)), time: timeText(toGo(job)) }) : '')
const pct = computed(() => Math.floor(job.sent * 100 / (secs.value || 1)))
const before = computed(() => ahead(props.it))
const cell = computed(() => onCellular() && toSend(job) > 30e6)
const canTrim = computed(() => !!job.info?.can && (job.info?.secs ?? 0) > 2 && ['cut', 'try', 'wait', 'run', 'ask'].includes(job.step))
const canSend = computed(() => !['', 'look', 'cut', 'busy', 'failed'].includes(job.step))
const trim = ref(false)
function useCut(c: { start: number; end: number }) { trim.value = false; void s.cutTo(c) }

function go() {
  if (!canSend.value) return
  send(props.it)
  emit('sent')
  emit('close')
}
async function cancel() {
  emit('close')
  await drop(props.it)
}
function keys(e: KeyboardEvent) { if (e.key === 'Escape' && !trim.value) { e.preventDefault(); void cancel() } }
</script>

<template>
  <Teleport to="body">
    <div ref="box" class="cvp" role="dialog" aria-modal="true" :aria-label="t('cv.title')" tabindex="-1" :data-step="job.step" :data-route="job.route" data-testid="cv-pick" @keydown="keys">
      <header>
        <button type="button" class="x" :aria-label="t('cv.cancel')" data-testid="cv-cancel" @click="cancel">✕</button>
        <b>{{ t('cv.title') }}</b>
        <button v-if="canTrim" type="button" class="trim" data-testid="cv-trim" @click="trim = true">{{ t('cv.trim') }}</button>
      </header>
      <div class="pic"><video v-if="src" :src="src" controls playsinline preload="metadata" data-testid="cv-preview"></video></div>
      <div class="about">
        <p class="info" data-testid="cv-info">{{ info || t('cv.s.look') }}<template v-if="cut"> · {{ t('cv.cut_to', { secs: clock(secs) }) }}</template></p>
        <p v-if="out && job.step !== 'ask'" class="out" data-testid="cv-out">{{ out }}</p>
        <p v-if="job.room?.plain" class="note">{{ t('cv.plain') }}</p>
        <p v-if="job.step === 'cut'" class="note" data-testid="cv-must-cut">{{ t('cv.must_cut', { all: clock(job.info?.secs ?? 0), most: timeText(most) }) }}</p>
        <p v-else-if="job.step === 'ask'" class="note" data-testid="cv-ask">{{ t('vdo.ask', { size: bytesText(job.size), time: timeText(askedSecs(job)) }) }}</p>
        <p v-else-if="job.step === 'busy'" class="note" data-testid="cv-busy">{{ t('cv.busy') }}
          <button type="button" class="btn small" data-testid="cv-takeover" @click="s.takeOver()">{{ t('vdo.busy_go') }}</button></p>
        <p v-else-if="job.step === 'failed'" class="note bad" data-testid="cv-error">{{ chatVideoError(job.error, job.details) }}</p>
        <p v-if="cell && job.step !== 'failed'" class="note cell" data-testid="cv-cell">{{ t('cv.cell') }}
          <button v-if="!job.hold" type="button" class="btn small" data-testid="cv-wifi" @click="s.holdForWifi(true)">{{ t('vdo.cell_wait') }}</button>
          <button v-else type="button" class="btn small" @click="s.holdForWifi(false)">{{ t('vdo.cell_go') }}</button></p>
        <p v-if="before && job.step !== 'failed'" class="note" data-testid="cv-ahead">{{ t('cv.ahead', { n: before }) }}</p>
        <div v-if="job.step === 'run'" class="bar" role="progressbar" :aria-valuenow="pct" aria-valuemin="0" aria-valuemax="100"><i :style="{ width: Math.min(100, job.made * 100 / (secs || 1)) + '%' }" class="made"></i><i :style="{ width: pct + '%' }" class="sent"></i></div>
      </div>
      <footer>
        <button type="button" class="btn" @click="cancel">{{ t('cv.cancel') }}</button>
        <button type="button" class="btn primary" :disabled="!canSend" data-testid="cv-send" @click="go">{{ job.step === 'ask' ? t('vdo.ask_go', { size: bytesText(job.size) }) : t('cv.send') }}</button>
      </footer>
      <VideoTrim v-if="trim" :s="s" :most="most" @use="useCut" @close="trim = false" />
    </div>
  </Teleport>
</template>

<style scoped>
.cvp { position: fixed; inset: 0; z-index: 70; background: #120c09; color: #fff; display: grid; grid-template-rows: auto 1fr auto auto; outline: 0; }
header { display: flex; align-items: center; gap: 10px; padding: calc(10px + env(safe-area-inset-top)) 12px 10px; }
header b { flex: 1; font-size: 16px; }
.x, .trim { border: 0; background: none; color: #fff; font: inherit; cursor: pointer; min-height: 40px; }
.x { width: 40px; font-size: 18px; }
.trim { border: 1px solid rgba(255, 255, 255, .55); border-radius: 999px; padding: 0 14px; min-height: 32px; font-size: 14px; }
.pic { min-height: 0; display: grid; place-items: center; background: #000; }
.pic video { width: 100%; height: 100%; max-height: 62vh; object-fit: contain; display: block; }
.about { padding: 12px 16px 4px; display: grid; gap: 7px; }
.about p { margin: 0; font-size: 14px; line-height: 1.5; color: rgba(255, 255, 255, .86); }
.about .out { color: #f5cd6a; }
.note { font-size: 13px !important; background: rgba(255, 255, 255, .08); border-radius: 8px; padding: 7px 10px; display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.note.bad { color: #ffb4a6 !important; }
.note .btn { color: #2f1810; }
.bar { position: relative; height: 5px; border-radius: 5px; background: rgba(255, 255, 255, .18); overflow: hidden; }
.bar i { position: absolute; inset-inline-start: 0; top: 0; bottom: 0; border-radius: 5px; transition: width .4s; }
.bar .made { background: rgba(245, 205, 106, .55); } .bar .sent { background: #5bbf7f; }
footer { display: flex; justify-content: flex-end; gap: 10px; padding: 10px 16px calc(12px + env(safe-area-inset-bottom)); }
footer .btn { min-width: 96px; }
footer .btn:not(.primary) { background: transparent; color: #fff; border: 1px solid rgba(255, 255, 255, .55); }
@media (min-width: 768px) {
  .cvp { inset: 5vh auto auto 50%; transform: translateX(-50%); width: min(560px, 92vw); max-height: 90vh; border-radius: 16px; overflow: hidden; box-shadow: 0 20px 60px rgba(0, 0, 0, .45); }
}
</style>

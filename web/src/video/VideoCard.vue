<script setup lang="ts">
// The video being posted, in its card (docs/PLAZA_VIDEO_DESIGN.md 效果图 03,
// 05): what is going on with it, how far it is and how long it takes still,
// and what can be done: pause, choose a part, change the cover, remove it.
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { intlTag, t } from '../i18n'
import { bytesText, clock, secsOf } from './plan'
import { again, askedSecs, clear, coverAgain, cutTo, drop, holdForWifi, job, onCellular, outOf, pause, PERSON, sendRaw, takeOver, toGo, toSend } from './send'
import { shownCards } from './shown'
import { timeText, videoError } from './strings'
import VideoCover from './VideoCover.vue'
import VideoTrim from './VideoTrim.vue'

// testUrl: where one tries how fast this phone is
defineProps<{ testUrl?: string }>()
const emit = defineEmits<{ another: []; dropped: [] }>()
onMounted(() => { shownCards.value++ })
onBeforeUnmount(() => { shownCards.value-- })

const secs = computed(() => job.plain?.secs ?? secsOf(job.cut))
const title = computed(() => {
  if (job.step === 'run') {
    if (job.paused) return t('vdo.s.paused')
    if (job.off) return t('vdo.s.off')
    if (job.hold) return t('vdo.s.hold')
    return t(job.route === 'local' ? 'vdo.s.run' : 'vdo.s.raw')
  }
  if (job.step === 'sent' && (job.way?.state === 'rendering' || job.way?.state === 'checking')) return t('vdo.s.' + job.way.state)
  return t('vdo.s.' + (job.step || 'look'))
})
const out = computed(() => toSend(job))
const what = computed(() => job.route === 'local' && job.make && !job.plain ? t('vdo.what', { name: job.name, size: bytesText(job.size), out: bytesText(out.value) })
  : t('vdo.what_raw', { name: job.name, size: bytesText(job.size) }))
const all = computed(() => secsOf(job.cut) || 1)
const pct = (v: number) => Math.min(100, v * 100 / all.value) + '%'
const sentText = computed(() => t('vdo.sent', { a: bytesText(out.value * job.sent / all.value), b: bytesText(out.value) }))
const goText = computed(() => job.step === 'run' && !job.paused && !job.off && !job.hold && job.sent < all.value ? toGo(job) < 30 ? t('vdo.togo1') : t('vdo.togo', { time: timeText(toGo(job)) }) : '')
const cell = computed(() => job.step === 'run' && !job.hold && onCellular() && out.value > 30e6 && !told.value)
const told = ref(false)
const most = computed(() => job.room ? job.room.on ? Math.min(job.room.max_secs, job.room.left_secs) : job.room.plain_secs : 0)
const cutWhy = computed(() => t(job.room?.on && job.room.left_secs < job.room.max_secs ? 'vdo.cut_day' : 'vdo.cut_why', { all: clock(job.info?.secs ?? 0), most: timeText(most.value) }))
const keptTill = computed(() => job.at ? new Date(new Date(job.at).getTime() + 86400000).toLocaleString(intlTag(), { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' }) : '')
const busyPct = computed(() => job.details?.open?.source?.name ?? '')

const trim = ref(false), cover = ref(false)
const canCut = computed(() => !!job.info?.can && !!job.info.secs && ['run', 'ask', 'sent', 'ready'].includes(job.step) && !job.plain && (job.info?.secs ?? 0) > 2 && !job.used)
function useCut(c: { start: number; end: number }) {
  trim.value = false
  if (job.id && !confirm(t('vdo.cut_ask'))) return
  void cutTo(c)
}
async function remove() {
  if (job.id && !confirm(t('vdo.drop_ask'))) return
  await drop()
  emit('dropped')
}
const never = () => { clear(); emit('dropped') }
const input = ref<HTMLInputElement | null>(null)
function picked(e: Event) {
  const el = e.target as HTMLInputElement, f = el.files?.[0]
  el.value = ''
  if (f) void again(f, print.value)
}
const print = computed(() => job.room?.open?.source.print ?? '')
const person = computed(() => job.base === PERSON)
// a customer's first ones, and long ones, wait for the platform: said before
// they are posted rather than after
const look = computed(() => {
  const r = job.room
  if (!person.value || !r || job.used || !['run', 'sent', 'ready'].includes(job.step) || job.way?.held) return ''
  if (r.unseen) return t('vdo.unseen')
  if (r.first) return t('vdo.first', { n: r.first })
  return r.held_secs && secs.value > r.held_secs ? t('vdo.long', { n: Math.round(r.held_secs / 60) }) : ''
})
const askCut = computed(() => job.step === 'cut')
</script>

<template>
  <div v-if="job.step" class="vc" :data-step="job.step" :data-route="job.route" data-testid="video-card">
    <div class="top">
      <button type="button" class="th" :disabled="!job.info || job.step === 'left'" :aria-label="t('vdo.b.cover')" data-testid="video-thumb" @click="cover = true">
        <img v-if="job.cover" :src="job.cover.url" alt="" /><i v-else>▶</i>
        <b v-if="secs">{{ clock(secs) }}</b>
      </button>
      <div class="tx">
        <strong data-testid="video-title">{{ title }}</strong>
        <small v-if="job.step === 'failed'" class="bad" data-testid="video-error">{{ videoError(job.error, job.details) }}</small>
        <small v-else-if="job.step === 'cut'">{{ cutWhy }}</small>
        <small v-else-if="job.step === 'ask'">{{ t('vdo.ask', { size: bytesText(job.size), time: timeText(askedSecs(job)) }) }}</small>
        <small v-else-if="job.step === 'busy'">{{ t('vdo.busy', { name: busyPct }) }}</small>
        <small v-else-if="job.step === 'left'">{{ t('vdo.left', { a: clock(job.sent), b: clock(all - job.sent), at: keptTill }) }}</small>
        <small v-else-if="job.step === 'ready' && job.way?.held">{{ t('vdo.held') }}</small>
        <small v-else class="what">{{ what }}</small>
        <small v-if="job.step === 'sent' && (job.way?.ahead ?? 0) > 0">{{ t('vdo.ahead', { n: job.way?.ahead ?? 0 }) }}</small>
      </div>
    </div>
    <template v-if="['run', 'left', 'sent'].includes(job.step)">
      <div class="bar" role="progressbar" :aria-valuenow="Math.round(job.sent * 100 / all)" aria-valuemin="0" aria-valuemax="100" data-testid="video-bar">
        <i class="made" :style="{ width: pct(job.made) }"></i><i class="sent" :style="{ width: pct(job.step === 'sent' ? all : job.sent) }"></i></div>
      <div v-if="job.step === 'run'" class="nums"><span data-testid="video-sent">{{ sentText }}</span><span>{{ goText }}</span></div>
    </template>
    <p v-if="job.step === 'run' && job.off" class="tip">{{ t('vdo.off_note') }}</p>
    <div v-if="cell" class="tip cell" data-testid="video-cell"><span>{{ t('vdo.cell', { size: bytesText(out) }) }}</span>
      <button type="button" class="btn small" @click="holdForWifi(true)">{{ t('vdo.cell_wait') }}</button><button type="button" class="btn small" @click="told = true">{{ t('vdo.cell_go') }}</button></div>
    <p v-if="job.cover?.mine && job.cover.saving" class="tip" role="status" data-testid="video-cover-saving">{{ t('vdo.k.saving') }}</p>
    <div v-else-if="job.cover?.mine && job.cover.bad" class="tip bad cell" role="alert" data-testid="video-cover-bad"><span>{{ t('vdo.k.bad') }}</span>
      <button type="button" class="btn small" data-testid="video-cover-again" @click="coverAgain()">{{ t('vdo.y.again') }}</button></div>
    <p v-if="job.wrong" class="tip bad" data-testid="video-wrong">{{ t('vdo.wrong', { name: job.name }) }}</p>
    <div class="acts">
      <button v-if="job.step === 'cut'" type="button" class="btn primary small" data-testid="video-cut" @click="trim = true">{{ t('vdo.b.cut') }}</button>
      <button v-if="job.step === 'ask'" type="button" class="btn primary small" data-testid="video-raw" @click="sendRaw()">{{ t('vdo.ask_go', { size: bytesText(job.size) }) }}</button>
      <template v-if="job.step === 'busy'">
        <button type="button" class="btn primary small" data-testid="video-replace" @click="takeOver()">{{ t('vdo.busy_go') }}</button>
        <button type="button" class="btn small" data-testid="video-never" @click="never">{{ t('vdo.never') }}</button>
      </template>
      <template v-if="job.step === 'left'">
        <button type="button" class="btn primary small" data-testid="video-again" @click="input?.click()">{{ t('vdo.left_go') }}</button>
        <input ref="input" type="file" accept="video/*,.mov,.mkv,.m4v" hidden data-testid="video-again-input" @change="picked" />
      </template>
      <template v-if="job.step === 'run' && job.id">
        <button v-if="!job.paused && !job.hold" type="button" class="btn small" data-testid="video-pause" @click="pause(true)">{{ t('vdo.b.pause') }}</button>
        <button v-else type="button" class="btn small" data-testid="video-go" @click="pause(false); holdForWifi(false)">{{ t('vdo.b.go') }}</button>
      </template>
      <button v-if="canCut" type="button" class="btn small" data-testid="video-recut" @click="trim = true">{{ t('vdo.b.cut') }}</button>
      <button v-if="job.info && ['run', 'sent', 'ready'].includes(job.step) && !job.used" type="button" class="btn small" data-testid="video-cover" @click="cover = true">{{ t('vdo.b.cover') }}</button>
      <button v-if="job.step === 'failed'" type="button" class="btn primary small" data-testid="video-another" @click="emit('another')">{{ t('vdo.b.again') }}</button>
      <button v-if="job.step !== 'busy'" type="button" class="btn small" data-testid="video-drop" @click="remove">{{ job.step === 'left' ? t('vdo.left_drop') : t('vdo.b.drop') }}</button>
    </div>
    <p v-if="job.step === 'left'" class="tip">{{ t('vdo.left_why') }}</p>
    <p v-else-if="job.step === 'run' && !job.off && !job.plain" class="tip">{{ job.used ? '' : t('vdo.first_post') + ' ' }}{{ t(person ? 'vdo.go_on_me' : 'vdo.go_on') }}</p>
    <p v-else-if="job.step === 'sent' && job.used" class="tip">{{ t('vdo.may_close') }}</p>
    <p v-if="look" class="tip" data-testid="video-look">{{ look }}</p>
    <router-link v-if="testUrl && (job.step === 'ask' || job.step === 'failed')" class="test" :to="testUrl">{{ t('vdo.b.test') }} ›</router-link>
    <VideoTrim v-if="trim || (askCut && trim)" :most="most" @use="useCut" @close="trim = false" />
    <VideoCover v-if="cover" @close="cover = false" />
  </div>
</template>

<style scoped>
.vc { display: grid; gap: 10px; border: 1px solid #ecc98f; background: #fff; border-radius: 12px; padding: 12px; min-width: 0; }
.top { display: flex; gap: 12px; align-items: center; min-width: 0; }
.th { position: relative; flex: none; width: 112px; height: 70px; border: 0; padding: 0; border-radius: 8px; overflow: hidden; background: #3b2a20; color: #fff; cursor: pointer; display: grid; place-items: center; }
.th:disabled { cursor: default; }
.th img { width: 100%; height: 100%; object-fit: cover; }
.th i { font-style: normal; opacity: .8; }
.th b { position: absolute; inset-inline-end: 5px; bottom: 5px; font-size: 12px; background: rgba(0, 0, 0, .65); border-radius: 4px; padding: 0 5px; }
.tx { display: grid; gap: 3px; min-width: 0; }
.tx strong { color: #2f1810; font-size: 15px; }
.tx small { color: #6f5a4b; overflow-wrap: anywhere; }
.tx .bad, .tip.bad { color: var(--bad); }
.bar { position: relative; height: 9px; border-radius: 9px; background: #efe3d1; overflow: hidden; }
.bar i { position: absolute; inset-inline-start: 0; top: 0; bottom: 0; border-radius: 9px; transition: width .4s; }
.bar .made { background: #f0c25e; } .bar .sent { background: #2f7d4f; }
.nums { display: flex; justify-content: space-between; gap: 8px; flex-wrap: wrap; font-size: 13px; color: #6f5a4b; font-variant-numeric: tabular-nums; }
.acts { display: flex; flex-wrap: wrap; gap: 8px; }
.tip { margin: 0; font-size: 13px; color: #7a5b1d; background: #fff7dd; border: 1px solid #f1d58a; border-radius: 8px; padding: 7px 10px; line-height: 1.55; }
.tip.bad { background: #fff4f2; border-color: #f3c6bd; }
.cell { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.test { font-size: 13px; color: var(--brand); }
</style>

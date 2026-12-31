<script setup lang="ts">
// 当天签到, the host's side (docs/MEETUP_DESIGN.md HZ34, 效果图 06 ③): the
// host's code, which changes every minute so a photo of it is no use; those
// going scan it with their phone's camera and tap "我到了". The host may also
// take one's own four digits, scanned or typed, or tick them on the list.
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { intlTag, t } from '../../i18n'
import { checkInPass, checkinCode, meetupDecide, type MeetupCheckinCode, type MeetupPage, type MeetupPerson } from '../../meetups'
import { meetupError } from '../../meetupError'
import { clockOf } from '../../meetupWhen'
import { avatarOf } from '../../posts'
import { meetupQR } from './meetupPoster'

// bid: a store's meetup, from its back office (§9)
const props = defineProps<{ m: MeetupPage; people: MeetupPerson[]; bid?: number }>()
const emit = defineEmits<{ close: []; changed: [] }>()
const code = ref<MeetupCheckinCode | null>(null), qr = ref(''), left = ref(0), error = ref(''), note = ref(''), pass = ref(''), busy = ref(false)
const going = computed(() => props.people.filter(p => p.status === 'going'))
const here = computed(() => going.value.filter(p => p.arrived_at).length)
let tick = 0, reading = false, closed = false

// one read at a time, and after one that failed ten seconds before the next:
// the page asked every second for as long as it was down (review d70f746 F20-7)
async function fetchCode(again = false) {
  if (reading) return
  reading = true
  try {
    const c = await checkinCode(props.m.id, props.bid)
    code.value = c; left.value = Math.max(1, c.left)
    qr.value = await meetupQR(location.origin + c.path)
    error.value = ''
    if (again) emit('changed')
  } catch (e) { error.value = meetupError(e); left.value = 10 }
  reading = false
}
onMounted(() => {
  void fetchCode()
  tick = window.setInterval(() => {
    left.value--
    if (left.value <= 0) void fetchCode(true)
  }, 1000)
})
onBeforeUnmount(() => { closed = true; window.clearInterval(tick); stopScan() })

function say(s: string) { note.value = s; window.setTimeout(() => { if (note.value === s) note.value = '' }, 2600) }
async function take(p = pass.value) {
  const v = p.replace(/\D/g, '')
  if (v.length !== 4 || busy.value) return
  busy.value = true
  try { const who = await checkInPass(props.m.id, v, props.bid); pass.value = ''; say(t('hz.ci.passed', { name: who.name })); emit('changed') } catch (e) { say(meetupError(e)) }
  busy.value = false
}
async function mark(p: MeetupPerson, what: 'arrived' | 'clear') {
  if (busy.value) return
  busy.value = true
  try { await meetupDecide(props.m.id, p.handle ?? '', what, props.bid); emit('changed') } catch (e) { say(meetupError(e)) }
  busy.value = false
}
const how = (p: MeetupPerson) => p.arrived_at ? t('hz.ci.how.' + (p.arrived_how || 'list'), { time: clockOf(p.arrived_at, props.m.tz, intlTag()) }) : t('hz.ci.not_yet')
const initial = (p: MeetupPerson) => [...p.name][0] ?? ''

// scanning one's own code, where the browser reads QR codes
const canScan = typeof window !== 'undefined' && 'BarcodeDetector' in window
const scanning = ref(false), video = ref<HTMLVideoElement | null>(null)
let stream: MediaStream | null = null, looking = false, starting = false
type Detector = { detect(v: HTMLVideoElement): Promise<{ rawValue: string }[]> }
// two taps while the phone asks for the camera opened it twice, and the first
// stayed on (review d70f746 F20-26); closed meanwhile, it goes off again
async function startScan() {
  if (starting || scanning.value) return
  starting = true
  try {
    const D = (window as unknown as { BarcodeDetector: new (o: object) => Detector }).BarcodeDetector
    const det = new D({ formats: ['qr_code'] })
    stream = await navigator.mediaDevices.getUserMedia({ video: { facingMode: 'environment' } })
    starting = false
    if (closed) return stopScan()
    scanning.value = true
    await nextTick()
    if (!video.value) return stopScan()
    video.value.srcObject = stream
    await video.value.play()
    looking = true
    while (looking && video.value) {
      const found = await det.detect(video.value).catch(() => [])
      const v = found[0]?.rawValue.replace(/\D/g, '') ?? ''
      if (v.length === 4) { stopScan(); await take(v); return }
      await new Promise(r => setTimeout(r, 300))
    }
  } catch { starting = false; say(t('hz.ci.no_camera')); stopScan() }
}
function stopScan() {
  looking = false; scanning.value = false
  for (const tr of stream?.getTracks() ?? []) tr.stop()
  stream = null
}
</script>

<template>
  <div class="sheet-mask ci" @click.self="emit('close')">
    <div class="sheet" data-testid="meetup-checkin">
      <div class="sheet-head"><b>{{ t('hz.ci.title', { n: here, all: going.length }) }}</b>
        <button type="button" class="x" :aria-label="t('hz.m.done')" @click="emit('close')">×</button></div>
      <div class="sheet-body grid">
        <div v-if="error" class="banner bad small">{{ error }}</div>
        <section class="code">
          <b>{{ t('hz.ci.code') }}</b>
          <img v-if="qr && !error" :src="qr" alt="" data-testid="meetup-checkin-qr" :data-path="code?.path" />
          <small v-if="!error" class="left">⏱ {{ t('hz.ci.left', { s: Math.max(0, left) }) }}</small>
          <small class="muted">{{ t('hz.ci.code_note') }}</small>
        </section>
        <form class="take" @submit.prevent="take()">
          <input v-model="pass" inputmode="numeric" maxlength="4" :placeholder="t('hz.ci.pass_ph')" data-testid="meetup-pass-input" />
          <button class="btn primary small" :disabled="busy || pass.replace(/\D/g, '').length !== 4" data-testid="meetup-pass-go">{{ t('hz.ci.take') }}</button>
          <button v-if="canScan" type="button" class="btn small" @click="scanning ? stopScan() : startScan()">{{ t('hz.ci.scan') }}</button>
        </form>
        <video v-if="scanning" ref="video" class="cam" playsinline muted />
        <h4>{{ t('hz.ci.list') }} <small>{{ t('hz.ci.counts', { n: here, m: going.length - here }) }}</small></h4>
        <div v-for="p in going" :key="p.handle" class="row" :data-handle="p.handle" :data-here="p.arrived_at ? 1 : 0">
          <span class="av" :style="p.color && !avatarOf(p) ? { background: p.color } : {}"><img v-if="avatarOf(p)" :src="avatarOf(p)" alt="" /><template v-else>{{ initial(p) }}</template></span>
          <span class="bd"><b>{{ p.name }}<template v-if="p.plus"> {{ t('hz.plus_n', { n: p.plus }) }}</template></b><small>{{ how(p) }}</small></span>
          <button v-if="p.arrived_at" type="button" class="btn tiny" :disabled="busy" @click="mark(p, 'clear')">{{ t('hz.ci.undo') }}</button>
          <button v-else type="button" class="btn tiny primary" :disabled="busy" data-testid="meetup-mark-here" @click="mark(p, 'arrived')">{{ t('hz.ci.mark') }}</button>
        </div>
        <p v-if="note" class="toast" data-testid="meetup-ci-note">{{ note }}</p>
      </div>
    </div>
  </div>
</template>

<style scoped>
.ci { z-index: 85; }
.sheet-head { display: flex; align-items: center; justify-content: space-between; }
.x { border: 0; background: none; font-size: 24px; cursor: pointer; color: var(--muted); }
.grid { display: grid; gap: 10px; }
.code { display: grid; justify-items: center; gap: 6px; text-align: center; background: #fff; border-radius: 14px; padding: 12px; }
.code img { width: min(260px, 70vw); aspect-ratio: 1; }
.left { color: #a8772f; font-weight: 600; }
.take { display: flex; gap: 8px; }
.take input { flex: 1; min-width: 0; font: inherit; font-size: 18px; letter-spacing: 4px; border: 1px solid var(--line); border-radius: 10px; padding: 6px 10px; }
.take input::placeholder { letter-spacing: normal; font-size: 14px; }
.cam { width: 100%; border-radius: 12px; background: #000; }
h4 { margin: 4px 0 0; font-size: 14px; }
h4 small { color: var(--muted); font-weight: 400; }
.row { display: flex; gap: 10px; align-items: center; }
.av { flex: none; width: 34px; height: 34px; border-radius: 50%; background: #c8b39a; color: #fff; display: grid; place-items: center; overflow: hidden; }
.av img { width: 100%; height: 100%; object-fit: cover; }
.bd { flex: 1; display: grid; min-width: 0; }
.bd small { color: var(--muted); font-size: 12px; }
.row[data-here="1"] .bd small { color: #23784b; }
.tiny { padding: 3px 12px; font-size: 13px; min-height: 0; }
.toast { position: fixed; left: 50%; bottom: 100px; transform: translateX(-50%); background: rgba(40, 28, 20, .88); color: #fff; padding: 8px 14px; border-radius: 10px; font-size: 14px; z-index: 95; }
</style>

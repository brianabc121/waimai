<script setup lang="ts">
// Reading a training manual (docs/TRAINING_DESIGN.md §8.2): one step a
// screen on a phone, the steps on the left and the step large on a computer.
// The workbench's "学习", the back office's "我的学习" and the editor's
// preview all show it. Reading is noted as it goes (which steps, how long,
// which parts of a video), and "我学会了" asks the server, which checks every
// step was seen and 90% of each video watched.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { get, post } from '../../api'
import { intlTag, locale, t } from '../../i18n'
import { session } from '../../session'
import './reader.css'
import { clock, errText, fileUrl, trainingBase, trText, watermarkBg, type TProgress, type TRead, type TStep } from '../../training'
import StepTable from './StepTable.vue'
import StepPair from './StepPair.vue'
import QuizRun from './QuizRun.vue'
import './itemStrings'
import './dueStrings'
import './checkStrings'
import { dropKept, gone, keepRead, keptRead, offline, queueOp, sendOps } from './offline'

const props = defineProps<{ id: number; mode: 'work' | 'office' | 'preview'; backTo: string; version?: number }>()
const router = useRouter()
const route = useRoute()
const bid = session.branchId
// ?step=<id>: opened from a checklist item's "怎么做" (docs/CHECKLIST_DESIGN.md §5.4) at that step
let askedStep = Number(route.query.step) || 0

const r = ref<TRead | null>(null)
const error = ref(''), notice = ref(''), busy = ref(false)
const idx = ref(0)
const original = ref(false)
const listOpen = ref(false)
const preview = computed(() => props.mode === 'preview' || !!r.value?.preview)
// opened without signal: the copy kept on the phone (§8.5)
const kept = ref(false)

async function load() {
  error.value = ''
  // a reload of the same manual (a change of language) stays on the step the
  // person is on (review 5b80f72 F09a-13)
  const wasOn = r.value?.id === props.id ? r.value.steps[idx.value]?.id : undefined
  try {
    const lang = encodeURIComponent(locale.value)
    r.value = props.mode === 'preview'
      ? await get<TRead>(`${trainingBase(bid!)}/manuals/${props.id}/preview?lang=${lang}${props.version ? '&version=' + props.version : ''}`)
      : await get<TRead>(`/work/training/${props.id}?lang=${lang}`)
    kept.value = false
    if (props.mode === 'work') void keepRead(r.value)
  } catch (e) {
    const k = props.mode === 'work' && offline(e) ? keptRead(props.id) : null
    if (!k) {
      if (gone(e)) void dropKept()
      error.value = errText(e)
      return
    }
    r.value = k; kept.value = true
  }
  shown = ++sent // a note sent before this read is older than it
  const p = r.value.progress
  const asked = askedStep ? r.value.steps.findIndex(s => s.id === askedStep) : -1
  askedStep = 0 // only when it opens: a change of language stays where the person is
  // after an important update: the first step to read again (§6.8)
  const first = p?.again?.length ? r.value.steps.findIndex(s => p.again!.includes(s.id)) : -1
  const stay = wasOn ? r.value.steps.findIndex(s => s.id === wasOn) : -1
  const at = asked >= 0 ? asked : stay >= 0 ? stay : wasOn ? Math.min(idx.value, r.value.steps.length - 1)
    : first >= 0 ? first : p && !p.done && p.at_step ? r.value.steps.findIndex(s => s.id === p.at_step) : -1
  idx.value = Math.max(0, at)
  quizOn.value = false
  enter()
}
onMounted(() => { void sendOps(); void load() })
watch(locale, () => { if (r.value) void load() })

const step = computed<TStep | null>(() => r.value?.steps[idx.value] ?? null)
const total = computed(() => r.value?.steps.length ?? 0)
const last = computed(() => idx.value === total.value - 1)
const hasTr = computed(() => !!r.value && Object.keys(r.value.tr ?? {}).length > 0)
const tx = (key: string, orig?: string) => r.value ? trText(r.value, key, orig, original.value) : orig ?? ''
const title = computed(() => tx('title', r.value?.title))
const seen = computed(() => new Set(r.value?.progress?.seen ?? []))
// a small change keeps it learned; an important update asks for the steps changed again (§6.8)
const learned = computed(() => !!r.value?.progress?.done)
const again = computed(() => new Set(r.value?.progress?.again ?? []))
// the quiz is taken after the last step, unless passed (§6.6, §8.3)
const quizOn = ref(false)
const quizLeft = computed(() => !!r.value?.quiz?.questions.length && !r.value.progress?.quiz_ok && !learned.value)
// a trainer checks the person after (§6.7): waiting, checked, or "还不会" with why
const waiting = computed(() => !!r.value?.signoff && learned.value && !r.value.progress?.signoff)
const checked = computed(() => learned.value && r.value?.progress?.signoff === 'ok')
const notYet = computed(() => !learned.value && r.value?.progress?.signoff === 'not_yet')
const file = (id?: number) => (id && r.value?.files[id]) || null

// ---- what was read: a note when a step is left, and each part of a video watched
let enteredAt = Date.now()
// each note is numbered: an answer older than the one shown is left, so a
// late one cannot take back a step seen or "我学会了" (review 5b80f72 F09a-10)
let sent = 0, shown = 0
function showProgress(p: TProgress) {
  if (!r.value) return
  shown = ++sent
  r.value.progress = p
}
function note(stepId: number, seconds: number, video?: { file: number; from: number; to: number }): Promise<void> {
  if (preview.value || !r.value) return Promise.resolve()
  const body = { step: stepId, seconds: Math.min(600, Math.round(seconds)), video: video ?? null }
  const n = ++sent
  return post<TProgress>(`/work/training/${props.id}/progress`, body)
    .then(p => { if (r.value && n > shown) { shown = n; r.value.progress = p } })
    .catch(e => {
      // without signal it waits on the phone; the step counts as seen here
      if (!offline(e) || props.mode !== 'work' || !r.value) return
      queueOp({ id: props.id, path: 'progress', body, at: new Date().toISOString() })
      const p = r.value.progress ?? { version: r.value.version, seen: [], at_step: null, watched: null, started_at: new Date().toISOString(), done_at: null, done: false }
      if (!p.seen?.includes(stepId)) p.seen = [...(p.seen ?? []), stepId]
      p.at_step = stepId
      r.value.progress = { ...p }
    })
}
function enter() { enteredAt = Date.now(); stopTimer(); ended.value = false; full.value = false; if (step.value && !seen.value.has(step.value.id)) note(step.value.id, 0) }
function leave(): Promise<void> {
  flushVideo()
  return step.value ? note(step.value.id, (Date.now() - enteredAt) / 1000) : Promise.resolve()
}
function go(i: number) {
  if (!r.value || i < 0 || i >= total.value || i === idx.value) return
  leave(); idx.value = i; listOpen.value = false; enter()
  window.scrollTo({ top: 0 })
}
const onHide = () => { if (document.visibilityState === 'hidden') { leave(); enteredAt = Date.now() } }
onMounted(() => document.addEventListener('visibilitychange', onHide))
onBeforeUnmount(() => { document.removeEventListener('visibilitychange', onHide); leave(); stopTimer() })

// a video's watched parts: from where it started playing to where it stopped
const video = ref<HTMLVideoElement | null>(null)
let segFrom = -1
function onPlay() { if (video.value) segFrom = video.value.currentTime }
function flushVideo() {
  const v = video.value, m = step.value?.media
  if (!v || segFrom < 0 || !m || m.kind !== 'video' || !step.value) { segFrom = -1; return }
  const to = v.currentTime
  if (to - segFrom >= 0.5) note(step.value.id, 0, { file: m.file, from: segFrom, to })
  segFrom = -1
}
function onPause() { flushVideo() }
function onSeeking() { flushVideo() }
function onSeeked() { if (video.value && !video.value.paused) segFrom = video.value.currentTime }

// A step that shows a part of a long video (§5.3) plays that part over and
// over, unless "看完整视频" is on.
const full = ref(false)
const clip = computed(() => {
  const m = step.value?.media
  if (!m || m.kind !== 'video' || (!m.from && !m.to)) return null
  const secs = file(m.file)?.seconds ?? 0
  return { from: (m.from ?? 0) / 1000, to: m.to ? m.to / 1000 : secs }
})
function onMeta() { if (video.value && clip.value && !full.value) video.value.currentTime = clip.value.from }
function onTime() {
  const v = video.value, c = clip.value
  if (!v || !c || full.value || !c.to) return
  if (v.currentTime >= c.to - 0.05 || v.currentTime < c.from - 0.5) v.currentTime = c.from
}
watch(full, on => { if (!on) onMeta() })
const watchedPct = computed(() => {
  const m = step.value?.media, f = file(m?.file)
  if (!m || m.kind !== 'video' || !f?.seconds) return null
  const lo = clip.value?.from ?? 0, hi = clip.value?.to || f.seconds
  const parts = [...(r.value?.progress?.watched?.[String(m.file)] ?? [])].sort((a, b) => a[0] - b[0])
  let sum = 0, end = lo
  for (const [a, b] of parts) { const from = Math.max(a, end), to = Math.min(b, hi); if (to > from) { sum += to - from; end = to } }
  return hi > lo ? Math.min(100, Math.round(sum / (hi - lo) * 100)) : null
})
const tt = (k: string, orig: string) => step.value ? tx(step.value.id + '.' + k, orig) : orig

// ---- the timer of a step
const left = ref<number | null>(null), ended = ref(false)
let tick: ReturnType<typeof setInterval> | null = null
function startTimer() {
  if (!step.value?.timer) return
  stopTimer(); left.value = step.value.timer; ended.value = false
  tick = setInterval(() => {
    if (left.value === null) return
    left.value--
    if (left.value <= 0) { stopTimer(); ended.value = true; try { navigator.vibrate?.([300, 120, 300]) } catch { /* no vibration */ } }
  }, 1000)
}
function stopTimer() { if (tick) clearInterval(tick); tick = null; left.value = null }

// ---- swiping between steps on a phone
let touchX = 0, touchY = 0
function touchStart(e: TouchEvent) { touchX = e.touches[0].clientX; touchY = e.touches[0].clientY }
function touchEnd(e: TouchEvent) {
  const dx = e.changedTouches[0].clientX - touchX, dy = e.changedTouches[0].clientY - touchY
  if (Math.abs(dx) < 60 || Math.abs(dy) > Math.abs(dx)) return
  const rtl = document.documentElement.dir === 'rtl'
  go(idx.value + ((dx < 0) !== rtl ? 1 : -1))
}

// ---- "我学会了"
async function done() {
  if (!r.value || preview.value) return
  error.value = ''; busy.value = true
  // the last step's note first, then "done" (F09a-10)
  const left = leave(); enteredAt = Date.now()
  try {
    await left
    showProgress(await post<TProgress>(`/work/training/${props.id}/done`))
    notice.value = t('trn.r.done_ok')
    void whoChecks()
  } catch (e) {
    if (offline(e) && props.mode === 'work' && r.value?.progress) {
      queueOp({ id: props.id, path: 'done', at: new Date().toISOString() })
      showProgress({ ...r.value.progress, done: true, done_at: new Date().toISOString(), version: r.value.version })
      notice.value = t('trn.my.queued')
    } else error.value = errText(e)
  } finally { busy.value = false }
}
// who to look for, now that it waits for the check
async function whoChecks() {
  if (!r.value?.signoff || preview.value) return
  try { const x = await get<TRead>(`/work/training/${props.id}?lang=${encodeURIComponent(locale.value)}`); if (r.value) r.value.trainers = x.trainers } catch { /* the names come next time */ }
}
function quizDone(p: TProgress) {
  if (!r.value) return
  showProgress(p)
  if (p.done) void whoChecks()
}
function toStep(n: number) { quizOn.value = false; go(n - 1) }
const doneAt = computed(() => r.value?.progress?.done_at ? new Date(r.value.progress.done_at).toLocaleDateString(intlTag()) : '')

// The watermark: the reader's name and phone, and the day, faint across the page (§13).
const wm = computed(() => watermarkBg(r.value?.watermark ?? ''))
const back = () => (window.history.length > 1 ? router.back() : router.push(props.backTo))
</script>

<template>
  <div class="trd" :class="mode" data-testid="manual-reader" :data-id="id" @contextmenu.prevent>
    <header class="trd-top">
      <button class="trd-back" data-act="back" :aria-label="t('trn.r.back')" @click="back"><span class="rtl-flip">‹</span></button>
      <b class="grow trd-title">{{ title }}</b>
      <button v-if="hasTr" class="trd-orig" :class="{ on: original }" data-act="original" @click="original = !original">{{ t('trn.r.original') }}</button>
      <button v-if="total > 1" class="trd-count" data-act="steps" :title="t('trn.r.all_steps')" @click="listOpen = !listOpen">{{ idx + 1 }} / {{ total }}</button>
    </header>
    <div class="trd-bar"><i :style="{ width: total ? ((idx + 1) / total * 100) + '%' : '0' }"></i></div>
    <div v-if="preview" class="trd-note">{{ t('trn.r.preview_bar') }}</div>

    <div v-if="error && !r" class="trd-pad"><div class="banner bad">{{ error }}</div></div>
    <div v-if="kept" class="trd-pad"><div class="banner info small" data-testid="reader-kept">{{ t('trn.my.offline') }}</div></div>
    <div v-if="r && !preview && (again.size || notYet)" class="trd-pad">
      <div v-if="again.size" class="banner warn small" data-testid="reader-again">
        <b>{{ t('trn.up.banner') }}</b><template v-if="r.progress?.again_note">：{{ r.progress.again_note }}</template>
        <br />{{ t('trn.up.banner_s', { n: again.size }) }}</div>
      <div v-else class="banner bad small" data-testid="reader-not-yet">
        <b>{{ t('trn.so.not_yet_banner') }}</b><template v-if="r.progress?.signoff_note">：{{ r.progress.signoff_note }}</template>
        <br />{{ t('trn.so.not_yet_s') }}</div>
    </div>
    <QuizRun v-if="r && quizOn" :id="id" :read="r" :original="original" @done="quizDone" @step="toStep" @back="quizOn = false" />
    <div v-else-if="r" class="trd-body">
      <aside class="trd-list" :class="{ open: listOpen }">
        <b class="trd-list-h">{{ t('trn.r.all_steps') }}</b>
        <button v-for="(s, i) in r.steps" :key="s.id" :class="{ on: i === idx, seen: seen.has(s.id) }" :data-step="i + 1" @click="go(i)">
          <span class="n">{{ i + 1 }}</span><span class="grow">{{ tx(s.id + '.title', s.title) || t('trn.ed.step_n', { n: i + 1 }) }}</span>
          <i v-if="again.has(s.id)" class="trd-new">{{ t('trn.up.new') }}</i>
          <i v-else-if="seen.has(s.id)" class="ok">✓</i></button>
      </aside>

      <article v-if="step" class="trd-step" :data-step="idx + 1" @touchstart.passive="touchStart" @touchend="touchEnd">
        <div v-if="step.media" class="trd-media" :class="step.media.kind">
          <template v-if="step.media.kind === 'pdf' || file(step.media.file)?.state !== 'ready'">
            <div class="trd-wait">{{ t('trn.r.processing') }}</div></template>
          <video v-else-if="step.media.kind === 'video'" :key="step.id + ':' + step.media.file" ref="video" :src="fileUrl(step.media.file)"
            :poster="file(step.media.file)?.poster && !clip ? fileUrl(step.media.file, true) : undefined" controls playsinline preload="metadata"
            controlslist="nodownload noplaybackrate" disablepictureinpicture data-testid="reader-video" :data-from="clip?.from" :data-to="clip?.to"
            @loadedmetadata="onMeta" @timeupdate="onTime"
            @play="onPlay" @pause="onPause" @ended="onPause" @seeking="onSeeking" @seeked="onSeeked"></video>
          <StepPair v-else-if="step.media.kind === 'pair' && step.media.wrong" :right="step.media.file" :wrong="step.media.wrong" />
          <img v-else :src="fileUrl(step.media.file)" alt="" draggable="false" data-testid="reader-img" />
        </div>
        <div v-if="step.media?.kind === 'video' && kept" class="trd-pad small muted" data-testid="video-offline">{{ t('trn.r.video_offline') }}</div>
        <div v-if="clip" class="trd-clip">
          <span class="small muted">{{ t('trn.clip.part', { a: clock(clip.from), b: clock(clip.to) }) }}</span>
          <button class="btn small" data-act="full" @click="full = !full">{{ full ? t('trn.clip.part_only') : t('trn.clip.full') }}</button>
        </div>
        <div class="trd-text">
          <h2><i v-if="again.has(step.id)" class="trd-new" data-testid="step-new">{{ t('trn.up.new') }}</i>{{ tx(step.id + '.title', step.title) }}</h2>
          <p v-if="step.body" class="trd-p">{{ tx(step.id + '.body', step.body) }}</p>
          <StepTable v-if="step.table" :table="step.table" :tx="tt" />
          <ul v-if="step.points?.length" class="trd-points">
            <li v-for="(p, i) in step.points" :key="i">{{ tx(step.id + '.p' + i, p) }}</li></ul>
          <div v-if="step.timer" class="trd-timer" :class="{ run: left !== null, end: ended }">
            <button v-if="left === null" class="btn" data-act="timer" @click="startTimer">⏱ {{ t('trn.r.timer', { time: clock(step.timer) }) }}</button>
            <template v-else><b class="big">{{ clock(left) }}</b><button class="btn small" @click="stopTimer">{{ t('trn.r.timer_stop') }}</button></template>
            <b v-if="ended && left === null" class="end-t">{{ t('trn.r.timer_end') }}</b>
          </div>
          <p v-if="watchedPct !== null && !preview" class="small muted" data-testid="watched">{{ t('trn.r.watched', { p: watchedPct }) }}</p>
        </div>
      </article>

      <footer class="trd-foot">
        <button class="btn" :disabled="idx === 0" data-act="prev" @click="go(idx - 1)">{{ t('trn.r.prev') }}</button>
        <button v-if="!last" class="btn primary grow" data-act="next" @click="go(idx + 1)">{{ t('trn.r.next') }}</button>
        <span v-else-if="learned" class="grow trd-learned" data-testid="learned" :data-check="checked ? 'ok' : waiting ? 'wait' : ''">
          ✓ {{ t('trn.r.done_at', { at: doneAt }) }}<template v-if="checked"> · {{ t('trn.so.checked') }}</template></span>
        <button v-else-if="quizLeft" class="btn primary grow" :disabled="busy || preview" data-act="quiz" @click="leave(); enteredAt = Date.now(); quizOn = true">
          {{ t('trn.q.start', { n: r.quiz!.questions.length }) }}</button>
        <button v-else class="btn primary grow" :disabled="busy || preview" data-act="done" @click="done">{{ t('trn.r.done') }}</button>
      </footer>
      <div v-if="waiting" class="trd-pad"><div class="banner info small" data-testid="reader-wait">
        <b>{{ t('trn.so.wait') }}</b><br />{{ r.trainers?.length ? t('trn.so.find', { names: r.trainers.join(t('trn.ver.sep')) }) : t('trn.so.find_any') }}</div></div>
      <div v-if="preview && r.quiz?.questions.length && last" class="trd-pad small muted">{{ t('trn.q.preview_n', { n: r.quiz.questions.length, pass: r.quiz.pass }) }}</div>
      <div v-if="error" class="trd-pad"><div class="banner bad" data-testid="reader-error">{{ error }}</div></div>
      <div v-if="notice" class="trd-pad"><div class="banner ok" data-testid="reader-notice">{{ notice }}</div></div>
    </div>
    <div v-if="wm" class="trd-wm" :style="{ backgroundImage: wm }" data-testid="watermark"></div>
  </div>
</template>

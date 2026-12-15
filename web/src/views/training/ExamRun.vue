<script setup lang="ts">
// Taking an exam (docs/TRAINING_EXAM_DESIGN.md §7.2, 效果图 07, 08). First
// the notice: the numbers, the rules, the tries left; starting asks once
// (it uses a try). Then one question a screen, the time counted down from
// the server's deadline (red in the last five minutes); a pick is kept at
// once and may be changed, right or wrong is not shown; a question can be
// marked to look at again; the answer card jumps to any. Handing in says
// how many are not answered; the time running out hands in. Too many wrong
// to pass: told once, and the answers given stay. Then the score: the wrong
// ones with the right answer, why and the step to read (as the exam says),
// the tries left; a pass is a certificate.
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { get, post, put } from '../../api'
import { intlTag, locale, t } from '../../i18n'
import { errText, fileUrl, watermarkBg } from '../../training'
import { examErr, examTitle, loadMyExams, md, mins, myExams, phoneId, type ExamSaved, type ExamTry, type ExamTryQ, type MyExam } from './exams'
import { drawMock, gradeMock, type Mock } from './mock'
import { loadPractice } from './practice'
import './checkStrings'
import './examStrings'
import './examStrings2'
import './examStrings3'
import './questionRun.css'
import './reader.css'

// mock: a mock exam of that exam of theirs, 0 the whole bank (§6.5)
const props = defineProps<{ exam?: number; tryId?: number; mock?: number; place: 'work' | 'office'; backTo: string }>()
const router = useRouter()
const error = ref(''), busy = ref(false)
const info = ref<MyExam | null>(null)
const v = ref<ExamTry | null>(null)
const asking = ref(false) // "开始考试？"
const original = ref(false)

const tryPath = (id: number) => props.place === 'work' ? `/work/exam-try/${id}` : `/merchant/training/exam-try/${id}`
const examPath = (id: number) => props.place === 'work' ? `/work/exam/${id}` : `/merchant/training/exam/${id}`
async function loadInfo(id: number) {
  const list = await loadMyExams(locale.value)
  info.value = [...list.pending, ...list.done].find(x => x.id === id) ?? null
  if (!info.value) error.value = t('trn.r.not_found')
}
async function loadTry(id: number) {
  const x = await get<ExamTry>(`/work/exam-tries/${id}?lang=${encodeURIComponent(locale.value)}&device=${phoneId()}`)
  take(x)
}
// ---- a mock exam: drawn and judged on the phone
const mock = ref<Mock | null>(null)
async function buildMock() {
  const p = await loadPractice(locale.value)
  let exam: MyExam | null = null
  if (props.mock) {
    const list = await loadMyExams(locale.value)
    exam = [...list.pending, ...list.done].find(x => x.id === props.mock) ?? null
    if (!exam) { error.value = t('trn.r.not_found'); return }
  }
  if (!p.questions.length) { error.value = t('exm.empty.all'); return }
  mock.value = drawMock(p, exam, exam ? exam.title : t('exm.m.all'))
  idx.value = 0; card.value = false; confirmIn.value = false
  take(mock.value.v)
}
onMounted(async () => {
  try {
    if (props.mock !== undefined) await buildMock()
    else if (props.tryId) await loadTry(props.tryId)
    else if (props.exam) {
      await loadInfo(props.exam)
      // a try begun is gone on with
      if (info.value?.open) await router.replace(tryPath(info.value.open))
    }
  } catch (e) { error.value = examErr(e) ?? errText(e) }
})
watch(() => props.tryId, id => { if (id) void loadTry(id).catch(e => { error.value = examErr(e) ?? errText(e) }) })

// ---- the notice
const left = computed(() => info.value?.left ?? 0)
async function start() {
  if (!info.value) return
  busy.value = true; error.value = ''
  try {
    const x = await post<ExamTry>(`/work/exams/${info.value.id}/start?lang=${encodeURIComponent(locale.value)}&device=${phoneId()}`)
    await router.replace(tryPath(x.id))
  } catch (e) { error.value = examErr(e) ?? errText(e); asking.value = false } finally { busy.value = false }
}

// ---- answering
const idx = ref(0)
const picked = reactive<Record<string, number[]>>({})
const marked = ref<string[]>([])
let skew = 0 // the server's clock less the phone's
function take(x: ExamTry) {
  // another try: its own count of leaving the page, none of the last one's
  // notes (review 5b80f72 F09a-6)
  if (v.value?.id !== x.id) { leaves.value = x.leaves ?? 0; leftNote.value = false; hopeTold.value = false }
  v.value = x
  skew = Date.parse(x.now) - Date.now()
  for (const k of Object.keys(picked)) delete picked[k]
  Object.assign(picked, x.picked ?? {})
  marked.value = [...(x.marked ?? [])]
  hopeless.value = x.hopeless
  leaves.value = Math.max(leaves.value, x.leaves ?? 0)
  if (!x.done) idx.value = Math.max(0, Math.min(idx.value, x.questions.length - 1))
}
const q = computed<ExamTryQ | null>(() => v.value?.questions[idx.value] ?? null)
const tx = (key: string, orig?: string) => (!original.value && v.value?.tr?.[key]) || orig || ''
const hasTr = computed(() => Object.keys(v.value?.tr ?? {}).length > 0)
const opts = (x: ExamTryQ) => x.kind === 'yesno' ? [t('trn.q.yes'), t('trn.q.no')] : x.options.map((o, i) => tx(`${x.key}.o${i}`, o))
const letter = (i: number) => String.fromCharCode(65 + i)
const pic = (x: ExamTryQ) => !!x.picture && v.value?.files[x.picture]?.state === 'ready'
const answered = (x: ExamTryQ) => (picked[x.key]?.length ?? 0) > 0
const hopeless = ref(false)
// once it cannot pass, the answers given stay (the server keeps them so)
const frozen = (x: ExamTryQ) => hopeless.value && !!v.value?.picked?.[x.key]?.length
function choose(x: ExamTryQ, i: number) {
  if (v.value?.done || frozen(x)) return
  const a = picked[x.key] ?? []
  picked[x.key] = x.kind === 'many' ? (a.includes(i) ? a.filter(k => k !== i) : [...a, i].sort()) : [i]
  if (!picked[x.key].length) delete picked[x.key]
  queueSave()
}
function mark() {
  if (!q.value) return
  const k = q.value.key
  marked.value = marked.value.includes(k) ? marked.value.filter(x => x !== k) : [...marked.value, k]
  queueSave()
}
// kept as the person goes; without signal, tried again. dirty: a change not
// yet on the server; unsaved: a save failed (the note shows)
const unsaved = ref(false)
let dirty = 0, saveTimer = 0, saving: Promise<void> | null = null
function queueSave() { dirty++; window.clearTimeout(saveTimer); saveTimer = window.setTimeout(() => void saveNow(), 400) }
async function saveNow(): Promise<void> {
  if (mock.value) { dirty = 0; return } // a mock exam stays on the phone
  if (!v.value || v.value.done) return
  while (saving) await saving
  if (!dirty) return
  const at = dirty
  const sent: Record<string, number[]> = JSON.parse(JSON.stringify(picked))
  saving = (async () => {
    try {
      const r = await put<ExamSaved>(`/work/exam-tries/${v.value!.id}/answers`, { picked: sent, marked: marked.value, device: phoneId(), leaves: leaves.value })
      if (dirty === at) dirty = 0
      unsaved.value = false
      if (r.hopeless && !hopeless.value) hopeTold.value = true
      hopeless.value = r.hopeless
      v.value!.picked = r.picked
      // the answers the server kept as they were (it cannot pass any more):
      // put back; a change made while saving stays for the next save
      for (const k of Object.keys(r.picked)) if (JSON.stringify(r.picked[k]) !== JSON.stringify(sent[k])) picked[k] = r.picked[k]
    } catch (e) {
      const m = examErr(e)
      if (m) {
        // handed in, or the time ran out: read again; refused too (opened on
        // another phone), said here, not lost (review 5b80f72 F09a-8)
        dirty = 0
        try { await loadTry(v.value!.id) } catch (e2) { error.value = examErr(e2) ?? m; unsaved.value = true }
        return
      }
      unsaved.value = true
      window.clearTimeout(saveTimer); saveTimer = window.setTimeout(() => void saveNow(), 4000)
    }
  })()
  try { await saving } finally { saving = null }
}
const hopeTold = ref(false)

// the time, the server's
const now = ref(Date.now())
const tick = window.setInterval(() => { now.value = Date.now() }, 500)
// leaving the page is counted (§10): told on coming back, never failed for it
const leaves = ref(0), leftNote = ref(false)
function onVisible() {
  if (mock.value || !v.value || v.value.done) return
  if (document.hidden) { leaves.value++; return }
  leftNote.value = true
  queueSave()
}
document.addEventListener('visibilitychange', onVisible)
onBeforeUnmount(() => {
  document.removeEventListener('visibilitychange', onVisible)
  window.clearInterval(tick); window.clearTimeout(saveTimer)
  if (dirty) void saveNow() // leaving: the last answers still go
})
const remain = computed(() => !v.value?.deadline ? null : Math.max(0, Math.floor((Date.parse(v.value.deadline) - (now.value + skew)) / 1000)))
const clock = (s: number) => `${String(Math.floor(s / 60)).padStart(2, '0')}:${String(s % 60).padStart(2, '0')}`
watch(remain, s => { if (s === 0 && v.value && !v.value.done && !busy.value) void submit() })

const card = ref(false), confirmIn = ref(false)
const notAnswered = computed(() => (v.value?.questions ?? []).map((x, i) => answered(x) ? 0 : i + 1).filter(Boolean))
function next() { if (v.value && idx.value < v.value.questions.length - 1) { idx.value++; window.scrollTo({ top: 0 }) } else confirmIn.value = true }
function prev() { if (idx.value > 0) idx.value-- }
async function submit() {
  if (!v.value) return
  busy.value = true; confirmIn.value = false; card.value = false
  if (mock.value) { // judged on the phone
    v.value = gradeMock(mock.value, picked); busy.value = false; window.scrollTo({ top: 0 }); return
  }
  try {
    window.clearTimeout(saveTimer)
    await saveNow()
    if (dirty) { error.value = t('exm.w.unsaved'); return } // not graded without the last answers
    const x = await post<ExamTry>(`/work/exam-tries/${v.value.id}/submit?lang=${encodeURIComponent(locale.value)}&device=${phoneId()}`)
    take(x)
    window.scrollTo({ top: 0 })
    void loadMyExams(locale.value).catch(() => undefined)
  } catch (e) { error.value = examErr(e) ?? errText(e) } finally { busy.value = false }
}
const cellClass = (x: ExamTryQ, i: number) => ({ cur: i === idx.value, done: answered(x), flag: marked.value.includes(x.key) })

// ---- the score
const wrong = computed(() => (v.value?.questions ?? []).filter(x => x.right === false))
const pickedText = (x: ExamTryQ, ns: number[]) => ns.length ? ns.map(i => x.kind === 'yesno' ? opts(x)[i] : `${letter(i)} ${opts(x)[i] ?? ''}`).join('、') : t('exm.r.none')
function goStep(x: ExamTryQ) {
  if (!x.manual || !x.step) return
  router.push(props.place === 'work' ? `/work/training/${x.manual}?step=${x.step}` : `/merchant/training/read/${x.manual}?step=${x.step}`)
}
const practiseWrong = () => router.push(props.place === 'work' ? '/work/practice?mode=wrong' : '/merchant/training/practice?mode=wrong')
const day = (iso: string) => new Date(iso).toLocaleDateString(intlTag(), { year: 'numeric', month: '2-digit', day: '2-digit' })
const back = () => router.push(props.backTo)
const wm = computed(() => watermarkBg(v.value?.watermark ?? ''))
const ring = computed(() => {
  const s = v.value?.score ?? 0
  const c = 2 * Math.PI * 52
  return { dash: `${c * s / 100} ${c}` }
})
</script>

<template>
  <div class="trd exr exq" :class="place === 'work' ? 'work' : 'office'" data-testid="exam-run" @contextmenu.prevent @copy.prevent>
    <!-- the notice -->
    <template v-if="!tryId && $props.mock === undefined">
      <header class="trd-top">
        <button class="trd-back" data-act="back" :aria-label="t('trn.r.back')" @click="back"><span class="rtl-flip">‹</span></button>
        <b class="grow trd-title">{{ info ? examTitle(info) : '' }}</b>
      </header>
      <div v-if="error" class="trd-pad"><div class="banner bad" data-testid="exam-run-error">{{ error }}</div></div>
      <div v-if="info" class="trq-body exq-notice" data-testid="exam-notice">
        <div class="exn-ico">📝</div>
        <h2 class="center">{{ examTitle(info) }}</h2>
        <p class="small muted center">{{ info.store }}<template v-if="info.due_on"> · {{ t('exm.w.by', { day: md(info.due_on) }) }}</template></p>
        <template v-if="info.passed_at">
          <div class="exq-cert" data-testid="exam-cert">
            <div class="row"><span class="exq-medal">🏅</span><span class="grow"><span class="small">{{ t('exm.c.of', { store: info.store }) }}</span><br /><b>{{ examTitle(info) }}</b></span></div>
            <div class="exq-cert-grid">
              <span><small>{{ t('exm.c.score') }}</small><b>{{ info.best }}</b></span>
              <span><small>{{ t('exm.c.day') }}</small><b>{{ day(info.passed_at) }}</b></span>
              <span><small>{{ t('exm.c.valid') }}</small><b>{{ info.valid_to ?? t('exm.c.forever') }}</b></span>
            </div>
            <span v-if="info.expired" class="ox-tag brand">{{ t('exm.c.expired') }}</span>
          </div>
        </template>
        <template v-else>
          <div class="exn-nums">
            <span><b>{{ info.questions }}</b>{{ t('exm.n.q') }}</span><span><b>{{ info.minutes || '∞' }}</b>{{ t('exm.n.min') }}</span>
            <span><b>{{ info.pass }}</b>{{ t('exm.n.pass') }}</span><span><b>{{ info.left }}</b>{{ t('exm.n.tries_left') }}</span></div>
          <div class="exn-rules"><b>{{ t('exm.n.title') }}</b>
            <span>· {{ info.minutes ? t('exm.n.r_time') : t('exm.n.r_no_time') }}</span>
            <span>· {{ t('exm.n.r_hidden') }}</span>
            <span>· {{ info.review === 'all' ? t('exm.n.r_review') : t('exm.n.r_score') }}</span></div>
          <div v-if="info.learn.length" class="banner warn small" data-testid="exam-learn-first">
            {{ t('exm.w.learn_first') }}
            <button v-for="m in info.learn" :key="m.id" class="btn small link" @click="router.push(place === 'work' ? `/work/training/${m.id}` : `/merchant/training/read/${m.id}`)">《{{ m.title }}》</button></div>
          <div v-if="info.waiting" class="banner info small" data-testid="exam-waiting">{{ t('exm.w.waiting') }}</div>
          <div v-else-if="info.status !== 'live' || !info.active" class="banner info small">{{ t('exm.e.not_live') }}</div>
          <div v-if="asking" class="exq-ask" data-testid="exam-ask">
            <b>{{ t('exm.w.ask') }}</b>
            <span>{{ t('exm.w.ask_sub', { n: left - 1 }) }}</span>
            <div class="row" style="gap: 10px"><button class="btn grow" @click="asking = false">{{ t('exm.w.wait') }}</button>
              <button class="btn primary grow" data-act="start-yes" :disabled="busy" @click="start">{{ t('exm.w.go') }}</button></div>
          </div>
        </template>
        <div v-if="info.history.length" class="exq-hist">
          <h3 class="trl-h">{{ t('exm.w.history') }}</h3>
          <button v-for="h in info.history" :key="h.id" class="trl-item" @click="router.push(tryPath(h.id))">
            <span class="trl-main"><b>{{ t('exm.w.h_row', { s: h.score ?? 0 }) }} · {{ h.passed ? t('exm.r.passed') : t('exm.r.failed') }}</b>
              <span class="small muted">{{ day(h.started_at) }} · {{ t('exm.s.took', { m: mins(h.seconds) }) }}</span></span>
            <span class="rtl-flip muted">›</span></button>
        </div>
      </div>
      <footer v-if="info && !info.passed_at && !asking && info.status === 'live' && info.active && !info.waiting" class="trd-foot">
        <button class="btn primary grow" data-act="start" :disabled="left < 1" @click="asking = true">{{ t('exm.w.start') }}</button>
      </footer>
    </template>

    <!-- answering -->
    <template v-else-if="v && !v.done">
      <header class="trd-top exq-top">
        <span class="exq-clock" :class="{ late: remain !== null && remain < 300 }" data-testid="exam-clock">⏱ {{ remain === null ? t('exm.w.no_limit') : clock(remain) }}</span>
        <b class="grow trd-title center">{{ tx('title', v.title) }}</b>
        <button v-if="hasTr" class="trd-orig" :class="{ on: original }" @click="original = !original">{{ t('trn.r.original') }}</button>
        <span class="trd-count" data-testid="run-count">{{ idx + 1 }}/{{ v.questions.length }}</span>
      </header>
      <div class="trd-bar"><i :style="{ width: ((idx + 1) / v.questions.length * 100) + '%' }"></i></div>
      <div v-if="error" class="trd-pad"><div class="banner bad">{{ error }}</div></div>
      <div v-if="hopeless" class="trd-note exq-hope" data-testid="exam-hopeless">{{ t('exm.w.hopeless') }}</div>
      <div v-if="unsaved" class="trd-note" data-testid="exam-unsaved">{{ t('exm.w.unsaved') }}</div>
      <div v-if="leftNote" class="trd-note exq-left-note" data-testid="exam-left-page" @click="leftNote = false">{{ t('exm.w.left_page', { n: leaves }) }}</div>
      <div v-if="mock" class="trd-note exq-mock" data-testid="mock-note">{{ t('exm.m.note') }}</div>
      <div v-if="q" class="trq-body" :data-key="q.key">
        <div class="row exr-head">
          <span class="exr-kind" :class="q.kind">{{ t('trn.q.k.' + q.kind) }}</span><span class="grow"></span>
          <button class="exq-flag" :class="{ on: marked.includes(q.key) }" data-act="mark" @click="mark">⚑ {{ t('exm.w.mark') }}</button>
        </div>
        <h2>{{ tx(q.key, q.text) }}</h2>
        <img v-if="pic(q)" class="trq-pic" :src="fileUrl(q.picture!)" alt="" draggable="false" />
        <div class="trq-opts">
          <button v-for="(o, i) in opts(q)" :key="i" type="button" class="trq-opt exr-opt" :class="[q.kind, { on: (picked[q.key] ?? []).includes(i) }]" :data-opt="i"
            :disabled="frozen(q)" @click="choose(q, i)">
            <span class="box">{{ (picked[q.key] ?? []).includes(i) && q.kind === 'many' ? '✓' : letter(i) }}</span><span>{{ o }}</span></button>
        </div>
        <p class="small muted">{{ q.kind === 'many' ? t('exm.w.many_hint') : t('exm.w.hint') }}</p>
      </div>
      <footer class="trd-foot">
        <button class="btn" :disabled="idx === 0" data-act="prev" @click="prev">{{ t('exm.prev') }}</button>
        <button class="btn exr-cardbtn" data-act="card" @click="card = true">☰ {{ t('exm.card') }} {{ v.questions.filter(answered).length }}/{{ v.questions.length }}</button>
        <button class="btn primary grow" data-act="next" @click="next">{{ idx < v.questions.length - 1 ? t('exm.next') : t('exm.w.hand_in') }}</button>
      </footer>
      <div v-if="card" class="sheet-mask" @click.self="card = false">
        <div class="sheet exr-card" data-testid="answer-card">
          <div class="row between"><b>{{ t('exm.card') }}</b>
            <span class="small muted">{{ t('exm.w.card_sum', { a: v.questions.length - notAnswered.length, b: notAnswered.length, c: marked.length }) }}</span></div>
          <div class="exr-cells exq-cells">
            <button v-for="(x, i) in v.questions" :key="x.key" :class="cellClass(x, i)" :data-n="i + 1" @click="idx = i; card = false">{{ i + 1 }}</button>
          </div>
          <div class="row" style="gap: 10px"><button class="btn grow" @click="card = false">{{ t('exm.w.go_on') }}</button>
            <button class="btn primary grow" data-act="card-hand-in" @click="card = false; confirmIn = true">{{ t('exm.w.hand_in') }}</button></div>
        </div>
      </div>
      <div v-if="confirmIn || hopeTold" class="sheet-mask" @click.self="confirmIn = false; hopeTold = false">
        <div class="sheet exq-confirm" :data-testid="hopeTold && !confirmIn ? 'exam-hope-sheet' : 'exam-confirm'">
          <template v-if="hopeTold && !confirmIn">
            <b>{{ t('exm.w.hope_title') }}</b><span>{{ t('exm.w.hope_sub') }}</span>
            <div class="row" style="gap: 10px"><button class="btn grow" data-act="go-on" @click="hopeTold = false">{{ t('exm.w.go_on') }}</button>
              <button class="btn primary grow" data-act="hope-hand-in" @click="hopeTold = false; submit()">{{ t('exm.w.hand_in') }}</button></div>
          </template>
          <template v-else>
            <b>{{ t('exm.w.confirm') }}</b>
            <span v-if="notAnswered.length">{{ t('exm.w.left_q', { n: notAnswered.length, list: notAnswered.slice(0, 8).join('、') }) }}</span>
            <span v-if="remain !== null" class="small muted">{{ t('exm.w.auto') }}</span>
            <div class="row" style="gap: 10px"><button class="btn grow" @click="confirmIn = false">{{ t('exm.w.back_to') }}</button>
              <button class="btn primary grow" data-act="hand-in" :disabled="busy" @click="submit">{{ t('exm.w.hand_in') }}</button></div>
          </template>
        </div>
      </div>
    </template>

    <!-- the score -->
    <template v-else-if="v">
      <header class="trd-top">
        <button class="trd-back" data-act="back" :aria-label="t('trn.r.back')" @click="back"><span class="rtl-flip">‹</span></button>
        <b class="grow trd-title">{{ t('exm.r.title') }}</b>
      </header>
      <div class="trq-body exq-result" data-testid="exam-result" :data-score="v.score" :data-passed="v.passed ? '1' : '0'">
        <svg class="exq-ring" :class="v.passed ? 'ok' : 'bad'" viewBox="0 0 120 120"><circle cx="60" cy="60" r="52" class="bg" />
          <circle cx="60" cy="60" r="52" class="fg" :stroke-dasharray="ring.dash" transform="rotate(-90 60 60)" />
          <text x="60" y="64" text-anchor="middle" class="n">{{ v.score }}</text><text x="60" y="84" text-anchor="middle" class="u">{{ t('exm.r.pts') }}</text></svg>
        <b class="exq-verdict" :class="v.passed ? 'ok' : 'bad'">{{ v.passed ? t('exm.r.passed') : t('exm.r.failed') }}</b>
        <p class="small muted center">{{ t('exm.r.sum', { p: v.pass, a: v.rights ?? 0, b: v.total, m: mins(v.seconds) }) }}</p>
        <div v-if="mock" class="banner info small" data-testid="mock-result">{{ t('exm.m.kept') }}</div>
        <div v-else-if="v.passed" class="exq-cert" data-testid="exam-cert">
          <div class="row"><span class="exq-medal">🏅</span><span class="grow"><span class="small">{{ t('exm.c.of', { store: v.store }) }}</span><br /><b>{{ tx('title', v.title) }}</b></span></div>
          <div class="exq-cert-grid">
            <span><small>{{ t('exm.c.name') }}</small><b>{{ v.name }}</b></span>
            <span><small>{{ t('exm.c.score') }}</small><b>{{ v.score }}</b></span>
            <span><small>{{ t('exm.c.day') }}</small><b>{{ v.passed_at ? day(v.passed_at) : '' }}</b></span>
            <span><small>{{ t('exm.c.valid') }}</small><b>{{ v.valid_to ?? t('exm.c.forever') }}</b></span>
          </div>
          <span class="small muted">{{ t('exm.c.where') }}</span>
        </div>
        <div v-else-if="!v.passed" class="banner warn small exq-left" data-testid="exam-left">
          <b v-if="v.left > 0 || v.waiting">{{ v.left > 0 ? t('exm.r.left', { n: v.left }) : t('exm.w.waiting') }}</b>
          <span v-if="wrong.length">{{ t('exm.r.to_book', { n: wrong.length }) }}</span></div>
        <template v-if="v.review === 'all' && wrong.length">
          <h3 class="trl-h">{{ t('exm.r.wrong', { n: wrong.length }) }}</h3>
          <div v-for="x in wrong" :key="x.key" class="trq-review wrong" data-testid="exam-wrong">
            <b>{{ tx(x.key, x.text) }}</b>
            <img v-if="pic(x)" class="trq-pic" :src="fileUrl(x.picture!)" alt="" draggable="false" />
            <span class="small exq-you">{{ t('exm.r.you', { a: pickedText(x, v.picked[x.key] ?? []) }) }}</span>
            <span class="ans">{{ t('exm.r.right', { a: pickedText(x, x.answer ?? []) }) }}</span>
            <p v-if="x.explain" class="exr-explain"><b>{{ t('exm.explain') }}</b> {{ tx(x.key + '.x', x.explain) }}</p>
            <button v-if="x.step" class="exr-step" @click="goStep(x)">📖 {{ t('exm.go_step', { n: x.step_n ?? 0, title: tx('s' + x.step, x.step_title) }) }} <span class="rtl-flip">›</span></button>
          </div>
        </template>
        <p v-else-if="v.review === 'score' && !v.passed" class="small muted center">{{ t('exm.r.score_only') }}</p>
      </div>
      <footer class="trd-foot">
        <template v-if="mock">
          <button v-if="wrong.length" class="btn grow" data-act="practise" @click="practiseWrong">{{ t('exm.r.practise') }}</button>
          <button class="btn grow" data-act="mock-again" @click="buildMock">{{ t('exm.m.again') }}</button>
          <button class="btn primary grow" data-act="done" @click="back">{{ t('exm.r.done') }}</button></template>
        <template v-else-if="v.passed"><button class="btn primary grow" data-act="done" @click="back">{{ t('exm.r.done') }}</button></template>
        <template v-else>
          <button class="btn grow" data-act="practise" @click="practiseWrong">{{ t('exm.r.practise') }}</button>
          <button v-if="v.left > 0" class="btn primary grow" data-act="again" @click="router.push(examPath(v.exam))">{{ t('exm.r.again') }}</button>
          <button v-else class="btn primary grow" @click="back">{{ t('exm.r.done') }}</button></template>
      </footer>
    </template>
    <div v-else-if="error" class="trd-pad"><div class="banner bad" data-testid="exam-run-error">{{ error }}</div></div>
    <div v-if="wm && v" class="trd-wm" :style="{ backgroundImage: wm }" data-testid="watermark"></div>
  </div>
</template>

<style>
.exq-notice { justify-items: stretch; }
.exq-notice h2 { margin: 0; }
.exn-ico { width: 64px; height: 64px; border-radius: 16px; background: #fdeee6; display: grid; place-items: center; font-size: 30px; justify-self: center; }
.exn-nums { display: grid; grid-template-columns: repeat(4, 1fr); gap: 6px; width: 100%; }
.exn-nums span { display: grid; justify-items: center; background: #fdf3ee; border-radius: 10px; padding: 8px 2px; font-size: 12px; color: var(--muted); }
.exn-nums b { font-size: 22px; color: #c2410c; }
.exn-rules { display: grid; gap: 5px; width: 100%; background: #f6f3ef; border-radius: 10px; padding: 10px 12px; font-size: 13.5px; line-height: 1.5; }
.exq-ask { display: grid; gap: 8px; border: 1px solid var(--line); border-radius: 12px; padding: 14px; box-shadow: 0 6px 18px rgba(60, 30, 10, .08); }
.exq-top { gap: 8px; }
.exq-clock { font-weight: 800; font-variant-numeric: tabular-nums; background: #e8f0fb; color: #2c5b9a; border-radius: 999px; padding: 4px 10px; white-space: nowrap; }
.exq-clock.late { background: #fdeeec; color: #b42318; }
.exq-flag { border: 1px solid var(--line); background: #fff; border-radius: 999px; padding: 3px 10px; font: inherit; font-size: 13px; color: var(--muted); cursor: pointer; }
.exq-flag.on { border-color: #e6a23c; color: #a15c07; background: #fff6e6; }
.exq-hope { background: #fdeeec; color: #b42318; }
.exq-left-note { background: #fff6e6; color: #8a5a00; cursor: pointer; }
.exq-mock { background: #eef2fb; color: #2c5b9a; }
.exq-cells .done { background: #e8f0fb; border-color: #9cb8e0; color: #2c5b9a; }
.exq-cells .flag { background: #fff6e6; border-color: #e6a23c; color: #a15c07; }
.exq-confirm { display: grid; gap: 10px; padding: 18px 16px calc(16px + env(safe-area-inset-bottom)); }
.exq-result { justify-items: center; }
.exq-left { display: grid; gap: 4px; }
.exq-result > * { width: 100%; }
.exq-ring { width: 150px !important; height: 150px; }
.exq-ring .bg { fill: none; stroke: #f1ebe3; stroke-width: 9; }
.exq-ring .fg { fill: none; stroke-width: 9; stroke-linecap: round; }
.exq-ring.ok .fg { stroke: #2f7a2a; } .exq-ring.bad .fg { stroke: #c0392b; }
.exq-ring .n { font-size: 34px; font-weight: 800; fill: #2b2420; } .exq-ring .u { font-size: 12px; fill: #8a7a6a; }
.exq-verdict { text-align: center; font-size: 22px; } .exq-verdict.ok { color: #2f7a2a; } .exq-verdict.bad { color: #b42318; }
.exq-you { color: var(--bad); }
.exq-cert { display: grid; gap: 10px; border: 2px dashed #e0b860; outline: 3px solid #f6e3b4; border-radius: 14px; padding: 14px; background: #fffaf0; }
.exq-cert .row { gap: 10px; align-items: center; }
.exq-medal { font-size: 34px; }
.exq-cert-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
.exq-cert-grid span { display: grid; } .exq-cert-grid small { color: var(--muted); }
.exq-hist { display: grid; gap: 8px; }
</style>

<script setup lang="ts">
// Answering questions in practice (docs/TRAINING_EXAM_DESIGN.md §6.2): one
// question a screen; picked, it is judged at once (the right answer green,
// the wrong pick red), with the explanation and "去看手册这一步"; a wrong
// answer goes in the wrong book. Reciting shows the answers straight away,
// swiped through. The answer card jumps to any question. Practice works
// without signal; the answers are sent when it is back (practice.ts).
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { locale, t } from '../../i18n'
import { errText, fileUrl, watermarkBg } from '../../training'
import { answer, loadPractice, mark, practice, practiceKept, ptx, saveAt, savedAt, type PMode, type PQuestion } from './practice'
import './checkStrings'
import './examStrings'
import './reader.css'

const props = defineProps<{ mode: PMode; chapter?: string; place: 'work' | 'office'; backTo: string }>()
const router = useRouter()
const error = ref('')
const original = ref(false)
const list = ref<PQuestion[]>([])
const idx = ref(0)
// this round: what was picked, and whether it was right
const picked = reactive<Record<string, number[]>>({})
const judged = reactive<Record<string, boolean>>({})
const cardOpen = ref(false), finished = ref(false)
const recite = computed(() => props.mode === 'recite')
// where the order (a chapter's, reciting's) goes on from next time
const where = computed(() => props.mode === 'order' ? 'order' : props.mode === 'chapter' ? 'c:' + props.chapter
  : props.mode === 'recite' ? 'r:' + (props.chapter || '') : '')

function shuffle<T>(xs: T[]): T[] {
  const a = xs.slice()
  for (let i = a.length - 1; i > 0; i--) { const j = Math.floor(Math.random() * (i + 1)); [a[i], a[j]] = [a[j], a[i]] }
  return a
}
// the questions of the round, taken when it starts: one answered right in
// the wrong book stays in this round
function build() {
  const p = practice.value!
  const inChapter = (q: PQuestion) => !props.chapter || q.chapter === props.chapter
  const qs = p.questions.filter(inChapter)
  list.value = props.mode === 'random' ? shuffle(qs)
    : props.mode === 'wrong' ? qs.filter(q => p.mine[q.key]?.book)
    : props.mode === 'star' ? qs.filter(q => p.mine[q.key]?.star) : qs
  idx.value = where.value ? Math.min(savedAt(where.value), Math.max(0, list.value.length - 1)) : 0
}
onMounted(async () => {
  try {
    if (!practice.value) await loadPractice(locale.value)
    build()
  } catch (e) { error.value = errText(e) }
})
watch(locale, () => { void loadPractice(locale.value).catch(() => undefined) })
watch(idx, i => { if (where.value) saveAt(where.value, i) })

const q = computed<PQuestion | null>(() => list.value[idx.value] ?? null)
const tx = (key: string, orig?: string) => practice.value ? ptx(practice.value, key, orig, original.value) : orig ?? ''
const hasTr = computed(() => !!practice.value && Object.keys(practice.value.tr ?? {}).length > 0)
const chapterOf = (x: PQuestion) => practice.value?.chapters.find(c => c.key === x.chapter)
const chapterName = (x: PQuestion) => { const c = chapterOf(x); return !c ? '' : c.manual ? tx(c.key, c.title) : t('exm.others') }
const opts = (x: PQuestion) => x.kind === 'yesno' ? [t('trn.q.yes'), t('trn.q.no')] : x.options.map((o, i) => tx(`${x.key}.o${i}`, o))
const letter = (i: number) => String.fromCharCode(65 + i)
const title = computed(() => props.mode === 'chapter' && q.value ? chapterName(q.value) : t('exm.mode.' + props.mode))
const pic = (x: PQuestion) => !!x.picture && practice.value?.files[x.picture]?.state === 'ready'
const mine = computed(() => q.value ? practice.value?.mine[q.value.key] : undefined)

const shown = (x: PQuestion) => recite.value || x.key in judged
function choose(x: PQuestion, i: number) {
  if (shown(x)) return
  const a = picked[x.key] ?? []
  picked[x.key] = x.kind === 'many' ? (a.includes(i) ? a.filter(k => k !== i) : [...a, i]) : [i]
  if (x.kind !== 'many') judge(x)
}
// what the answer did to the wrong book (§6.3)
const bookNote = reactive<Record<string, string>>({})
function judge(x: PQuestion) {
  if (!(picked[x.key]?.length)) return
  const was = !!practice.value?.mine[x.key]?.book
  judged[x.key] = answer(x, picked[x.key])
  const m = practice.value?.mine[x.key]
  if (!judged[x.key]) bookNote[x.key] = t('exm.to_book')
  else if (was && !m?.book) bookNote[x.key] = t('exm.out_book')
  else if (was && m) bookNote[x.key] = t('exm.more_right', { n: Math.max(1, (chapterOf(x)?.clear ?? 2) - m.streak) })
}
// how an option shows once judged: the right ones green, a wrong pick red
function optClass(x: PQuestion, i: number) {
  const on = (picked[x.key] ?? []).includes(i)
  if (!shown(x)) return { on }
  return { right: x.answer.includes(i), wrong: on && !x.answer.includes(i), on: false }
}
const answerText = (x: PQuestion, ns: number[]) => ns.map(letter).join(t('trn.ver.sep'))
function goStep(x: PQuestion) {
  const c = chapterOf(x)
  if (!c?.manual || !x.step) return
  router.push(props.place === 'work' ? `/work/training/${c.manual}?step=${x.step}` : `/merchant/training/read/${c.manual}?step=${x.step}`)
}
function star() {
  if (!q.value) return
  mark(q.value.key, { star: !mine.value?.star })
}
function next() {
  if (idx.value < list.value.length - 1) idx.value++
  else finished.value = true
  window.scrollTo({ top: 0 })
}
function prev() { if (idx.value > 0) idx.value-- }
const rightN = computed(() => Object.values(judged).filter(Boolean).length)
function again() {
  for (const k of Object.keys(picked)) delete picked[k]
  for (const k of Object.keys(judged)) delete judged[k]
  for (const k of Object.keys(bookNote)) delete bookNote[k]
  finished.value = false
  build()
  idx.value = 0
}
const back = () => (window.history.length > 1 ? router.back() : router.push(props.backTo))

// reciting: swiped left and right
let x0 = 0, y0 = 0
const touchStart = (e: TouchEvent) => { x0 = e.touches[0].clientX; y0 = e.touches[0].clientY }
function touchEnd(e: TouchEvent) {
  if (!recite.value) return
  const dx = e.changedTouches[0].clientX - x0, dy = e.changedTouches[0].clientY - y0
  if (Math.abs(dx) < 60 || Math.abs(dy) > Math.abs(dx)) return
  const rtl = document.documentElement.dir === 'rtl'
  if ((dx < 0) !== rtl) next(); else prev()
}
function keys(e: KeyboardEvent) {
  if ((e.target as HTMLElement)?.closest?.('input, textarea')) return
  if (e.key === 'ArrowRight' && (recite.value || (q.value && shown(q.value)))) next()
  if (e.key === 'ArrowLeft') prev()
}
onMounted(() => window.addEventListener('keydown', keys))
onBeforeUnmount(() => window.removeEventListener('keydown', keys))

const wm = computed(() => watermarkBg(practice.value?.watermark ?? ''))
const cellClass = (x: PQuestion, i: number) => ({ cur: i === idx.value, right: judged[x.key] === true, wrong: judged[x.key] === false })
const emptyText = computed(() => props.mode === 'wrong' ? t('exm.empty.wrong') : props.mode === 'star' ? t('exm.empty.star') : t('exm.empty.all'))
</script>

<template>
  <div class="trd exr" :class="place === 'work' ? 'work' : 'office'" data-testid="question-run" :data-mode="mode" @contextmenu.prevent
    @touchstart.passive="touchStart" @touchend.passive="touchEnd">
    <header class="trd-top">
      <button class="trd-back" data-act="back" :aria-label="t('trn.r.back')" @click="back"><span class="rtl-flip">‹</span></button>
      <b class="grow trd-title">{{ title }}</b>
      <button v-if="hasTr" class="trd-orig" :class="{ on: original }" data-act="original" @click="original = !original">{{ t('trn.r.original') }}</button>
      <span v-if="list.length && !finished" class="trd-count" data-testid="run-count">{{ idx + 1 }}/{{ list.length }}</span>
    </header>
    <div v-if="practiceKept" class="trd-note" data-testid="practice-kept">{{ t('exm.kept') }}</div>
    <div v-if="error" class="trd-pad"><div class="banner bad">{{ error }}</div></div>
    <div v-else-if="practice && !list.length" class="exr-empty muted" data-testid="run-empty">{{ emptyText }}</div>

    <template v-else-if="finished">
      <div class="trq-body exr-done" data-testid="run-done">
        <div class="trq-score ok"><b>{{ rightN }}/{{ Object.keys(judged).length }}</b><span>{{ t('exm.done_title') }}</span></div>
        <p class="muted center">{{ t('exm.done_sum', { n: Object.keys(judged).length, m: rightN }) }}</p>
      </div>
      <footer class="trd-foot">
        <button class="btn" data-act="run-back" @click="back">{{ t('trn.r.back') }}</button>
        <button class="btn primary grow" data-act="run-again" @click="again">{{ t('exm.again') }}</button>
      </footer>
    </template>

    <template v-else-if="q">
      <div class="trd-bar"><i :style="{ width: ((idx + 1) / list.length * 100) + '%' }"></i></div>
      <div class="trq-body" :data-key="q.key">
        <div class="row exr-head">
          <span class="exr-kind" :class="q.kind">{{ t('trn.q.k.' + q.kind) }}</span>
          <span class="grow small muted exr-ch">{{ chapterName(q) }}</span>
          <button class="exr-star" :class="{ on: mine?.star }" data-act="star" :aria-label="t('exm.mode.star')" @click="star">{{ mine?.star ? '★' : '☆' }}</button>
        </div>
        <h2>{{ tx(q.key, q.text) }}</h2>
        <img v-if="pic(q)" class="trq-pic" :src="fileUrl(q.picture!)" alt="" draggable="false" />
        <div class="trq-opts">
          <button v-for="(o, i) in opts(q)" :key="i" type="button" class="trq-opt exr-opt" :class="[q.kind, optClass(q, i)]" :data-opt="i" @click="choose(q, i)">
            <span class="box">{{ shown(q) ? (q.answer.includes(i) ? '✓' : (picked[q.key] ?? []).includes(i) ? '✗' : letter(i)) : (picked[q.key] ?? []).includes(i) ? '✓' : letter(i) }}</span>
            <span>{{ o }}</span></button>
        </div>
        <p v-if="q.kind === 'many' && !shown(q)" class="small muted">{{ t('exm.many_hint') }}</p>
        <div v-if="shown(q)" class="exr-res" :class="recite ? 'recite' : judged[q.key] ? 'ok' : 'bad'" data-testid="run-result" :data-right="judged[q.key] ? '1' : '0'">
          <div v-if="!recite" class="exr-verdict">
            <b>{{ judged[q.key] ? t('exm.right') : t('exm.wrong') }}</b>
            <span v-if="!judged[q.key]" class="small">{{ t('exm.answer_is', { a: answerText(q, q.answer) }) }} · {{ t('exm.you_picked', { a: answerText(q, picked[q.key] ?? []) }) }}</span>
            <span v-if="bookNote[q.key]" class="small" data-testid="book-note">{{ bookNote[q.key] }}</span>
          </div>
          <p v-if="q.explain" class="exr-explain"><b>{{ t('exm.explain') }}</b> {{ tx(q.key + '.x', q.explain) }}</p>
          <button v-if="q.step && chapterOf(q)?.manual" class="exr-step" data-act="go-step" @click="goStep(q)">
            📖 {{ q.step_n ? t('exm.go_step', { n: q.step_n, title: tx('s' + q.step, q.step_title) }) : t('exm.go_step_plain') }} <span class="rtl-flip">›</span></button>
        </div>
        <p v-if="recite" class="small muted center exr-swipe">{{ t('exm.swipe') }}</p>
      </div>
      <footer class="trd-foot">
        <button class="btn" :disabled="idx === 0" data-act="prev" @click="prev">{{ t('exm.prev') }}</button>
        <button class="btn exr-cardbtn" data-act="card" @click="cardOpen = true">☰ {{ t('exm.card') }}</button>
        <button v-if="q.kind === 'many' && !shown(q)" class="btn primary grow" :disabled="!(picked[q.key]?.length)" data-act="confirm" @click="judge(q)">{{ t('exm.confirm') }}</button>
        <button v-else class="btn primary grow" :disabled="!shown(q)" data-act="next" @click="next">{{ idx < list.length - 1 ? t('exm.next') : t('exm.finish') }}</button>
      </footer>
    </template>

    <div v-if="cardOpen" class="sheet-mask" @click.self="cardOpen = false">
      <div class="sheet exr-card" data-testid="answer-card">
        <div class="row between"><b>{{ t('exm.card') }}</b>
          <span class="small muted">{{ t('exm.card_sum', { a: rightN, b: Object.keys(judged).length - rightN, c: list.length - Object.keys(judged).length }) }}</span></div>
        <div class="exr-cells">
          <button v-for="(x, i) in list" :key="x.key" :class="cellClass(x, i)" :data-n="i + 1" @click="idx = i; cardOpen = false">{{ i + 1 }}</button>
        </div>
      </div>
    </div>
    <div v-if="wm" class="trd-wm" :style="{ backgroundImage: wm }" data-testid="watermark"></div>
  </div>
</template>

<style>
.exr-empty { padding: 48px 20px; text-align: center; }
.exr-head { gap: 8px; align-items: center; }
.exr-kind { font-size: 12px; font-weight: 700; border-radius: 6px; padding: 2px 8px; background: #e8f0fb; color: #2c5b9a; }
.exr-kind.yesno { background: #e6f2e2; color: #2f7a2a; } .exr-kind.many { background: #efe8fb; color: #5b3a9a; }
.exr-ch { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.exr-star { border: 0; background: none; font-size: 22px; line-height: 1; color: #b9ab9b; cursor: pointer; padding: 0 4px; }
.exr-star.on { color: #d9822b; }
.exr-opt .box { font-weight: 700; color: var(--muted); }
.exr-opt.on .box, .exr-opt.right .box, .exr-opt.wrong .box { color: #fff; }
.exr-opt.right .box { background: #2f7a2a; border-color: #2f7a2a; } .exr-opt.wrong .box { background: #c0392b; border-color: #c0392b; }
.exr-res { display: grid; gap: 8px; border-radius: 12px; padding: 12px 14px; border: 1px solid; }
.exr-res.ok { background: #eef8ec; border-color: #bfe0b9; } .exr-res.bad { background: #fff6ea; border-color: #f2cf9e; }
.exr-res.recite { background: #eef8ec; border-color: #bfe0b9; }
.exr-verdict { display: flex; flex-wrap: wrap; gap: 4px 10px; align-items: baseline; }
.exr-res.ok .exr-verdict b { color: #2f7a2a; } .exr-res.bad .exr-verdict b { color: #b42318; }
.exr-verdict .small { color: #6b5a48; }
.exr-explain { margin: 0; line-height: 1.6; color: #3a2f28; }
.exr-explain b { color: #a15c07; margin-inline-end: 6px; }
.exr-step { border: 0; background: none; padding: 0; text-align: start; font: inherit; font-size: 14px; color: var(--brand-dark, #a3301d); font-weight: 600; cursor: pointer; }
.exr-cardbtn { white-space: nowrap; }
.exr-card { display: grid; gap: 12px; max-height: 70vh; overflow: auto; }
.exr-cells { display: grid; grid-template-columns: repeat(auto-fill, minmax(42px, 1fr)); gap: 8px; }
.exr-cells button { height: 42px; border-radius: 50%; border: 1.5px solid var(--line); background: #fff; font: inherit; font-weight: 700; cursor: pointer; }
.exr-cells .right { background: #e6f2e2; border-color: #6dbb67; color: #2f7a2a; }
.exr-cells .wrong { background: #fdeeec; border-color: #e48a80; color: #b42318; }
.exr-cells .cur { outline: 2px solid var(--brand); outline-offset: 1px; }
.exr-done { text-align: center; }
.center { text-align: center; }
.trd.exr.office { max-width: 760px; margin: 0 auto; }
</style>

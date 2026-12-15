<script setup lang="ts">
// 培训手册 → 考试 → 成绩 (docs/TRAINING_EXAM_DESIGN.md §8.2, 效果图 04): the
// store's people by its exams. A cell: ✓ the best score (passed), ✗ the
// best (its tries all used, or "还 N 次"), not yet, overdue (red), a pass
// running out (gold) or run out (grey). The last column is practice over 30
// days (the sum only, §12). A cell opens the person's tries on the right:
// "再给一次", and a try question by question. The third batch: asked again
// before a pass runs out (gold "复考"), a try that left the page more than
// three times (⚑, §10), the mock exams in the practice column; an exam's
// analysis (its header's "分析"), the scores as an Excel sheet.
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { get, post } from '../../api'
import { intlTag, locale, t } from '../../i18n'
import { errText, fileUrl, trainingBase } from '../../training'
import { examErr, md, mins, type ExamAnalysis, type ExamCell, type ExamPerson, type ExamScoreRow, type ExamTry, type TExamScores } from './exams'
import './examStrings'
import './examStrings2'
import './examStrings3'
import './examStrings4'

const props = defineProps<{ bid: number; viewing: boolean }>()
const emit = defineEmits<{ stuck: [n: number] }>()
const router = useRouter()
const base = trainingBase(props.bid)
const data = ref<TExamScores | null>(null)
const error = ref(''), note = ref(''), busy = ref(false)
async function load() {
  if (props.viewing) return
  try { data.value = await get<TExamScores>(`${base}/exam-scores`); error.value = ''; emit('stuck', data.value.stuck) } catch (e) { error.value = examErr(e) ?? errText(e) }
}
onMounted(load)

const post_ = ref('')
const people = computed(() => (data.value?.people ?? []).filter(p => !post_.value || p.posts.includes(post_.value)))
const postName = (ref_: string) => data.value?.posts.find(x => x.ref === ref_)?.name || t('trn.post.' + ref_)
const cellOf = (p: ExamScoreRow, exam: number) => p.cells[String(exam)] as ExamCell | undefined
function cellClass(c: ExamCell | undefined) {
  if (!c || !c.active && c.best === null) return 'off'
  if (c.state === 'passed') return c.expired ? 'expired' : c.soon ? 'soon' : 'passed'
  if (c.renew && !c.overdue) return c.expired ? 'expired' : 'soon'
  if (c.overdue) return 'overdue'
  return c.state
}
function cellText(c: ExamCell | undefined) {
  if (!c || !c.active && c.best === null) return t('exm.s.off')
  if (c.state === 'passed') return c.expired ? t('exm.s.expired') : c.soon && c.valid_to ? t('exm.s.soon', { day: md(c.valid_to) }) : '✓ ' + c.best
  if (c.state === 'open') return t('exm.s.open')
  if (c.renew && !c.overdue && c.valid_to) return c.expired ? t('exm.s.expired') : t('exm.s.renew', { day: md(c.valid_to) })
  if (c.state === 'new') return c.overdue ? t('exm.s.overdue') : t('exm.s.new')
  return '✗ ' + (c.best ?? 0)
}
const sub = (c: ExamCell | undefined) => c && (c.state === 'tried' || c.state === 'failed') && c.left > 0 ? t('exm.s.left', { n: c.left }) : ''
const passedOf = (exam: number) => people.value.filter(p => cellOf(p, exam)?.state === 'passed' && cellOf(p, exam)?.active).length
const askedOf = (exam: number) => people.value.filter(p => cellOf(p, exam)?.active).length
const pct = (r: number | null) => r === null ? '—' : r + '%'
const practiceText = (x: ExamScoreRow['practice']) => [
  x.days ? t('exm.s.practice_cell', { d: x.days, r: pct(x.rate) }) : '',
  x.mocks ? t('exm.s.mocks', { n: x.mocks, s: x.mock_best ?? 0 }) : '',
].filter(Boolean)

// a person's tries at an exam
const sel = ref<{ user: number; exam: number } | null>(null)
let openSeq = 0
const person = ref<ExamPerson | null>(null)
const tryView = ref<ExamTry | null>(null)
async function open(p: ExamScoreRow, exam: number) {
  const c = cellOf(p, exam)
  if (!c) return
  anal.value = null
  sel.value = { user: p.user_id, exam }; person.value = null; tryView.value = null; note.value = ''
  // another cell clicked while this one loads: this answer is left (review
  // 5b80f72 F09a-9, "再给一次" goes by sel). A number, since sel.value is a
  // proxy and never the object put in
  const n = ++openSeq
  const still = () => n === openSeq
  try {
    const got = await get<ExamPerson>(`${base}/exams/${exam}/people/${p.user_id}`)
    if (!still()) return
    person.value = got
    const last = got.tries.find(x => x.submitted_at)
    if (last) await openTry(last.id, still)
  } catch (e) { if (still()) error.value = examErr(e) ?? errText(e) }
}
async function openTry(id: number, still: () => boolean = () => true) {
  try {
    const got = await get<ExamTry>(`${base}/exam-tries/${id}?lang=${encodeURIComponent(locale.value)}`)
    if (still()) tryView.value = got
  } catch (e) { if (still()) error.value = examErr(e) ?? errText(e) }
}
async function again() {
  if (!sel.value) return
  busy.value = true; error.value = ''
  try {
    await post(`${base}/exams/${sel.value.exam}/again`, { user_id: sel.value.user })
    note.value = t('exm.s.given')
    await load()
    const p = data.value?.people.find(x => x.user_id === sel.value!.user)
    if (p) await open(p, sel.value.exam)
    note.value = t('exm.s.given')
  } catch (e) { error.value = examErr(e) ?? errText(e) } finally { busy.value = false }
}
// an exam's analysis
const anal = ref<ExamAnalysis | null>(null)
async function analyse(exam: number) {
  sel.value = null; error.value = ''
  try { anal.value = await get<ExamAnalysis>(`${base}/exams/${exam}/analysis`) } catch (e) { error.value = examErr(e) ?? errText(e) }
}
const BANDS = ['exm.an.band0', '60–69', '70–79', '80–89', '90–100']
const bandMax = computed(() => Math.max(1, ...(anal.value?.bands ?? [])))
const seeStep = (manual?: number, step?: number) => manual && router.push({ path: `/merchant/training/preview/${manual}`, query: step ? { step: String(step) } : {} })
const day = (iso: string) => new Date(iso).toLocaleDateString(intlTag(), { month: 'short', day: 'numeric' })
const letter = (i: number) => String.fromCharCode(65 + i)
const optText = (v: ExamTry, key: string, opts: string[], kind: string, ns: number[]) =>
  ns.map(i => kind === 'yesno' ? t(i === 0 ? 'trn.q.yes' : 'trn.q.no') : `${letter(i)} ${opts[i] ?? ''}`).join('、') || t('exm.r.none')
const wrongs = computed(() => (tryView.value?.questions ?? []).filter(q => q.right === false))
const goStep = (manual?: number, step?: number) => manual && router.push({ path: `/merchant/training/preview/${manual}`, query: step ? { step: String(step) } : {} })
</script>

<template>
  <div class="exs" data-testid="exam-scores">
    <div v-if="viewing" class="banner info">{{ t('trn.platform_note') }}</div>
    <div v-if="note" class="banner ok" data-testid="scores-note">{{ note }}</div>
    <div v-if="error" class="banner bad" data-testid="scores-error">{{ error }}</div>
    <template v-if="data">
      <div class="row exs-tools">
        <div v-if="data.posts.length" class="ox-chips">
          <button :class="{ on: !post_ }" @click="post_ = ''">{{ t('exm.s.all_posts') }}</button>
          <button v-for="x in data.posts" :key="x.ref" :class="{ on: post_ === x.ref }" @click="post_ = x.ref">{{ postName(x.ref) }}</button>
        </div>
        <span class="grow"></span>
        <a v-if="data.exams.length && !viewing" class="btn small" :href="`/api/v1${base}/exam-scores/export?lang=${locale}`" download data-testid="scores-export">⤓ {{ t('exm.s.export') }}</a>
      </div>
      <div class="exs-body" :class="{ open: !!sel || !!anal }">
        <section class="ox-panel flush">
          <div class="ox-scroll">
            <table class="data exs-table">
              <thead><tr><th>{{ t('exm.s.person') }}</th>
                <th v-for="e in data.exams" :key="e.id" class="center"><b>{{ e.title }}</b><br /><span class="small muted">{{ t('exm.s.head', { p: e.pass }) }}</span>
                  <br /><button class="btn small link exs-an" :class="{ on: anal?.exam === e.id }" data-act="analysis" :data-exam="e.id" @click="analyse(e.id)">📊 {{ t('exm.an.open') }}</button></th>
                <th class="center">{{ t('exm.s.practice') }}<br /><span class="small muted">{{ t('exm.s.practice_sub3') }}</span></th></tr></thead>
              <tbody>
                <tr v-if="!data.exams.length"><td :colspan="2" class="ox-empty" data-testid="scores-empty">{{ t('exm.s.empty') }}</td></tr>
                <tr v-for="p in people" :key="p.user_id" :data-user="p.user_id" data-testid="score-row">
                  <td><b>{{ p.name }}</b><br /><span v-for="x in p.posts" :key="x" class="ox-tag">{{ postName(x) }}</span></td>
                  <td v-for="e in data.exams" :key="e.id" class="center">
                    <button class="exs-cell" :class="[cellClass(cellOf(p, e.id)), { sel: sel?.user === p.user_id && sel?.exam === e.id }]" :disabled="!cellOf(p, e.id)"
                      data-testid="score-cell" :data-exam="e.id" :data-state="cellOf(p, e.id)?.state ?? 'off'" @click="open(p, e.id)">
                      {{ cellText(cellOf(p, e.id)) }}<small v-if="sub(cellOf(p, e.id))">{{ sub(cellOf(p, e.id)) }}</small>
                      <i v-if="cellOf(p, e.id)?.flag" class="exs-flag" data-testid="score-flag" :title="t('exm.s.flag')">⚑</i></button></td>
                  <td class="center small muted" data-testid="score-practice"><template v-if="practiceText(p.practice).length">
                    <span v-for="(x, i) in practiceText(p.practice)" :key="i">{{ x }}<br v-if="i < practiceText(p.practice).length - 1" /></span></template>
                    <template v-else>—</template></td>
                </tr>
                <tr v-if="data.exams.length" class="exs-sum"><td class="muted">{{ t('exm.s.passed') }}</td>
                  <td v-for="e in data.exams" :key="e.id" class="center"><b>{{ passedOf(e.id) }}/{{ askedOf(e.id) }}</b></td><td></td></tr>
              </tbody>
            </table>
          </div>
          <div class="exs-legend small">
            <span class="exs-cell passed">✓ 90</span>{{ t('exm.s.l.passed') }}
            <span class="exs-cell failed">✗ 72</span>{{ t('exm.s.l.failed') }}
            <span class="exs-cell new">{{ t('exm.s.new') }}</span>
            <span class="exs-cell soon">{{ t('exm.s.l.soon') }}</span>{{ t('exm.s.l.soon_t') }}
            <span class="exs-cell off">{{ t('exm.s.off') }}</span>
            <span class="exs-flag">⚑</span>{{ t('exm.s.flag') }}
          </div>
        </section>

        <aside v-if="anal" class="ox-panel exs-side" data-testid="exam-analysis">
          <div class="ox-panel-h"><h2>📊 {{ anal.title }}</h2><span class="grow"></span>
            <button class="btn small link" :aria-label="t('trn.cancel')" @click="anal = null">×</button></div>
          <p v-if="!anal.tries" class="muted" data-testid="analysis-empty">{{ t('exm.an.empty') }}</p>
          <template v-else>
            <p class="small">{{ t('exm.an.sum', { p: anal.people, n: anal.tries, a: anal.passed, s: anal.average ?? 0 }) }}</p>
            <h3 class="exs-h">{{ t('exm.an.bands') }}</h3>
            <div class="exs-bands" data-testid="analysis-bands">
              <div v-for="(n, i) in anal.bands" :key="i" class="exs-band" :class="{ low: i < 4 && (i + 5) * 10 + 9 < anal.pass }">
                <span class="small">{{ i === 0 ? t(BANDS[0]) : BANDS[i] }}</span>
                <span class="exs-bar"><i :style="{ width: (n / bandMax * 100) + '%' }"></i></span><b>{{ n }}</b></div>
            </div>
            <h3 class="exs-h">{{ t('exm.an.worst') }}</h3>
            <p v-if="!anal.worst.length" class="small muted">{{ t('exm.an.none') }}</p>
            <div v-for="(w, i) in anal.worst" :key="w.key" class="exs-worst" data-testid="analysis-worst">
              <b>{{ i + 1 }}. {{ w.text }}</b>
              <span class="small bad">{{ t('exm.an.worst_line', { a: w.asked, b: w.wrong }) }}</span>
              <span v-if="w.manual" class="small exs-hint">⚠ {{ w.step_n ? t('exm.an.hint_step', { title: w.manual_title ?? '', n: w.step_n, step: w.step_title ?? '' })
                : t('exm.an.hint', { title: w.manual_title ?? '' }) }}
                <button class="btn small link" data-act="see-step" @click="seeStep(w.manual, w.step)">{{ t('exm.an.go') }} <span class="rtl-flip">›</span></button></span>
            </div>
          </template>
        </aside>
        <aside v-if="sel" class="ox-panel exs-side" data-testid="score-person">
          <template v-if="person">
            <div class="ox-panel-h"><h2>{{ person.name }} · {{ person.title }}</h2><span class="grow"></span>
              <button class="btn small link" :aria-label="t('trn.cancel')" @click="sel = null">×</button></div>
            <ol class="exs-line">
              <li v-for="x in person.tries" :key="x.id" :class="x.passed ? 'ok' : x.submitted_at ? 'bad' : 'open'" :data-try="x.id">
                <button class="exs-try" :class="{ on: tryView?.id === x.id }" :disabled="!x.submitted_at" @click="openTry(x.id)">
                  <b>{{ x.submitted_at ? t('exm.s.try', { n: person.tries.length - person.tries.indexOf(x), s: x.score ?? 0 }) : t('exm.s.open') }}</b>
                  · {{ x.passed ? t('exm.r.passed') : x.submitted_at ? t('exm.r.failed') : '' }}<br />
                  <span class="small muted">{{ day(x.started_at) }}<template v-if="x.submitted_at"> · {{ t('exm.s.took', { m: mins(x.seconds) }) }}</template>
                    · {{ t('exm.s.round', { n: x.round }) }}<template v-if="x.leaves"> · <em class="exs-leaves" :class="{ many: x.leaves > 3 }"
                      data-testid="try-leaves">{{ t('exm.s.leaves', { n: x.leaves }) }}</em></template></span></button></li>
              <li v-if="!person.tries.length" class="open"><span class="muted">{{ t('exm.s.no_tries') }}</span></li>
            </ol>
            <p v-if="person.cell.state === 'failed' && person.cell.active" class="small exs-failed">{{ t('exm.s.failed_note') }}</p>
            <div v-if="person.cell.state !== 'passed' && person.cell.active && !viewing" class="row" style="gap: 8px">
              <button class="btn primary" data-act="again" :disabled="busy" @click="again">{{ t('exm.s.again') }}</button>
              <span class="small muted">{{ t('exm.s.left_now', { n: person.cell.left }) }}</span></div>
            <template v-if="tryView">
              <h3 class="exs-h">{{ t('exm.s.answers', { s: tryView.score ?? 0, n: wrongs.length }) }}</h3>
              <div v-for="q in wrongs" :key="q.key" class="exs-q" data-testid="score-wrong">
                <b>{{ q.text }}</b>
                <img v-if="q.picture && tryView.files[q.picture]?.state === 'ready'" :src="fileUrl(q.picture)" alt="" class="exs-pic" />
                <span class="small"><span class="bad">{{ t('exm.s.picked', { a: optText(tryView, q.key, q.options, q.kind, tryView.picked[q.key] ?? []) }) }}</span>
                  · <span class="ok">{{ t('exm.s.right', { a: optText(tryView, q.key, q.options, q.kind, q.answer ?? []) }) }}</span></span>
                <button v-if="q.manual && q.step" class="exr-step small" @click="goStep(q.manual, q.step)">📖 {{ t('exm.go_step', { n: q.step_n ?? 0, title: q.step_title ?? '' }) }} <span class="rtl-flip">›</span></button>
              </div>
              <p v-if="!wrongs.length" class="small muted">{{ t('exm.s.all_right') }}</p>
            </template>
            <p class="small muted">{{ t('exm.s.private') }}</p>
          </template>
        </aside>
      </div>
    </template>
  </div>
</template>

<style>
.exs { display: grid; gap: 12px; }
.exs-body { display: grid; grid-template-columns: minmax(0, 1fr); gap: 14px; align-items: start; }
.exs-body.open { grid-template-columns: minmax(0, 1fr) minmax(300px, 380px); }
.exs-table td, .exs-table th { vertical-align: middle; }
.exs-cell { display: inline-grid; justify-items: center; min-width: 78px; padding: 5px 8px; border-radius: 8px; border: 1.5px solid transparent; font: inherit; font-weight: 700;
  font-size: 13.5px; background: none; cursor: pointer; line-height: 1.2; }
.exs-cell small { font-size: 11px; font-weight: 600; }
.exs-cell.passed { background: #e6f2e2; color: #2f7a2a; }
.exs-cell.failed, .exs-cell.tried { background: #fdeeec; color: #b42318; }
.exs-cell.overdue { background: #b42318; color: #fff; }
.exs-cell.new { border-color: var(--line); color: var(--muted); background: #fff; font-weight: 500; }
.exs-cell.open { border-color: #9cb8e0; color: #2556a8; background: #eef3fb; }
.exs-cell.soon { background: #fbecc8; color: #8a5a00; border-color: #e6c27a; }
.exs-cell.expired { background: #eee; color: #888; }
.exs-cell.off { color: #b9ab9b; font-weight: 400; cursor: default;
  background: repeating-linear-gradient(135deg, #f6f1ea, #f6f1ea 4px, #fff 4px, #fff 8px); }
.exs-cell { position: relative; }
.exs-tools { gap: 8px; align-items: center; flex-wrap: wrap; }
.exs-an { font-size: 12px; padding: 2px 6px; } .exs-an.on { background: #fdf1ec; }
.exs-bands { display: grid; gap: 6px; }
.exs-band { display: grid; grid-template-columns: 64px minmax(0, 1fr) 28px; gap: 8px; align-items: center; }
.exs-band .exs-bar { height: 12px; border-radius: 6px; background: #f1ebe3; overflow: hidden; }
.exs-band .exs-bar i { display: block; height: 100%; background: #2f7a2a; border-radius: 6px; }
.exs-band.low .exs-bar i { background: #c0392b; }
.exs-band b { text-align: end; font-variant-numeric: tabular-nums; }
.exs-worst { display: grid; gap: 3px; border-inline-start: 3px solid #f1b8b0; padding: 4px 10px; }
.exs-worst .bad { color: var(--bad); }
.exs-hint { color: #8a5a00; }
.exs-flag { font-style: normal; color: #c77700; font-size: 12px; }
.exs-cell .exs-flag { position: absolute; top: -6px; inset-inline-end: -6px; background: #fff7e0; border: 1px solid #e6c27a; border-radius: 50%; width: 18px; height: 18px; display: grid; place-items: center; }
.exs-leaves { font-style: normal; } .exs-leaves.many { background: #fbecc8; color: #8a5a00; border-radius: 4px; padding: 0 4px; font-weight: 600; }
.exs-cell.sel { outline: 2px solid var(--brand); outline-offset: 1px; }
.exs-sum td { background: #fbf8f4; }
.exs-legend { display: flex; flex-wrap: wrap; gap: 6px 8px; align-items: center; padding: 10px 14px; border-top: 1px solid var(--line); }
.exs-legend .exs-cell { min-width: 0; cursor: default; }
.exs-side { position: sticky; top: 12px; display: grid; gap: 10px; }
.exs-line { list-style: none; margin: 0; padding: 0 0 0 14px; border-inline-start: 2px solid var(--line); display: grid; gap: 8px; }
.exs-line li { position: relative; }
.exs-line li::before { content: ''; position: absolute; inset-inline-start: -21px; top: 6px; width: 12px; height: 12px; border-radius: 50%; background: #ccc; }
.exs-line li.ok::before { background: #2f7a2a; } .exs-line li.bad::before { background: #c0392b; } .exs-line li.open::before { background: #9cb8e0; }
.exs-try { border: 0; background: none; padding: 2px 4px; text-align: start; font: inherit; cursor: pointer; border-radius: 6px; }
.exs-try.on { background: #fdf1ec; }
.exs-failed { color: #a15c07; margin: 0; }
.exs-h { font-size: 15px; margin: 6px 0 0; }
.exs-q { display: grid; gap: 4px; border-inline-start: 3px solid #f1b8b0; padding: 4px 10px; }
.exs-q .bad { color: var(--bad); } .exs-q .ok { color: #2f7a2a; font-weight: 600; }
.exs-pic { max-height: 90px; max-width: 160px; object-fit: contain; border-radius: 6px; }
@media (max-width: 1100px) { .exs-body.open { grid-template-columns: minmax(0, 1fr); } .exs-side { position: static; } }
</style>

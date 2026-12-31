<script setup lang="ts">
// 新建考试 / 编辑考试 (docs/TRAINING_EXAM_DESIGN.md §7.1, 效果图 02): the
// manuals the questions are drawn from and how many of each (the bank's
// count beside each), or the whole bank at random; the time, the pass mark,
// the tries a round, what is shown after handing in; who takes it (as a
// must manual's rules) and by when; how long a pass holds; learn the manuals
// first. On the right, the notice staff read before they start.
import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { get, post, put } from '../../api'
import { t } from '../../i18n'
import { session } from '../../session'
import { errText, trainingBase, type TLibrary, type TRule, type TTarget } from '../../training'
import { examErr, type ExamInput, type ExamManual, type TExam, type TExams } from './exams'
import './examStrings'
import './examStrings2'
import './dueStrings' // the words of who and until when (trn.must.*)

const props = defineProps<{ id: number }>() // 0: a new one
const router = useRouter()
const savedId = ref(props.id)
const bid = session.branchId!
const base = trainingBase(bid)
const lib = ref<TLibrary | null>(null)
const manuals = ref<ExamManual[]>([])
const exam = ref<TExam | null>(null)
const error = ref(''), note = ref(''), busy = ref(false)

const d = reactive<ExamInput>({ title: '', scope: [], all_bank: false, questions: 30, minutes: 20, pass: 90, tries: 2, review: 'all', all_branches: true,
  branches: [], rules: [], due_days: 7, due_date: null, valid_months: null, learn_first: false })

onMounted(async () => {
  try {
    lib.value = await get<TLibrary>(base)
    if (props.id) {
      const r = await get<{ exam: TExam; manuals: ExamManual[] }>(`${base}/exams/${props.id}`)
      exam.value = r.exam; manuals.value = r.manuals
      const e = r.exam
      Object.assign(d, { title: e.title, scope: e.scope.map(s => ({ manual: s.manual, n: s.n })), all_bank: e.all_bank, questions: e.questions,
        minutes: e.minutes, pass: e.pass, tries: e.tries, review: e.review, all_branches: e.all_branches, branches: [...e.branches],
        rules: e.rules.map(x => ({ target: x.target, ref: x.ref })), due_days: e.due_days, due_date: e.due_date, valid_months: e.valid_months,
        learn_first: e.learn_first })
      dueKind.value = e.due_date ? 'date' : e.due_days ? 'days' : 'none'
    } else {
      manuals.value = (await get<TExams>(`${base}/exams`)).manuals
      d.branches = [bid]
      d.rules = [{ target: 'all' }]
    }
  } catch (e) { error.value = examErr(e) ?? errText(e) }
})
const readonly = computed(() => !!exam.value && (!exam.value.editable || exam.value.status === 'ended'))
const live = computed(() => exam.value?.status === 'live')

// ---- the questions (§7.1 "从哪些手册出题")
const nOf = (m: ExamManual) => d.scope.find(s => s.manual === m.id)?.n ?? 0
function toggle(m: ExamManual) {
  const i = d.scope.findIndex(s => s.manual === m.id)
  if (i >= 0) d.scope.splice(i, 1)
  else d.scope.push({ manual: m.id, n: Math.max(1, Math.min(m.questions, 5)) })
}
function step(m: ExamManual, by: number) {
  const s = d.scope.find(x => x.manual === m.id)
  if (s) s.n = Math.max(1, Math.min(100, s.n + by))
}
const total = computed(() => d.all_bank ? d.questions : d.scope.reduce((a, s) => a + s.n, 0))
const bankAll = computed(() => manuals.value.reduce((a, m) => a + m.questions, 0))
// the manuals short of the questions asked of them
const short = computed(() => manuals.value.filter(m => nOf(m) > m.questions))
const mName = (m: ExamManual) => m.id ? m.title : t('exm.others')

// ---- who takes it: as a must manual's rules (§7.1 "发给谁")
const kinds = ['post', 'role', 'user', 'all', 'new_hire'] as const
const refsOf = (kind: string) => (lib.value?.targets ?? []).filter(x => x.target === kind)
const needsRef = (kind: string) => kind === 'post' || kind === 'role' || kind === 'user'
const targetName = (x: TTarget) => x.target === 'role' ? t('role.' + x.ref) : x.name || t('trn.post.' + x.ref)
function addRule() {
  const kind = refsOf('post').length ? 'post' : 'all'
  d.rules.push({ target: kind, ref: needsRef(kind) ? refsOf(kind)[0].ref : undefined })
}
function setKind(r: TRule, kind: string) { r.target = kind; r.ref = needsRef(kind) ? refsOf(kind)[0]?.ref ?? '' : undefined }
const dropRule = (r: TRule) => { const i = d.rules.indexOf(r); if (i >= 0) d.rules.splice(i, 1) }
// the kind of due is its own: emptying "几天内" to type another number keeps
// the box (review 5b80f72 F09a-12)
const dueKind = ref<'days' | 'date' | 'none'>('days')
function setDue(k: string) {
  dueKind.value = k === 'days' || k === 'date' ? k : 'none'
  const day = new Date(Date.now() + 7 * 864e5)
  d.due_days = k === 'days' ? 7 : null
  d.due_date = k === 'date' ? `${day.getFullYear()}-${String(day.getMonth() + 1).padStart(2, '0')}-${String(day.getDate()).padStart(2, '0')}` : null
}
const stores = computed(() => lib.value?.stores ?? [])
function toggleStore(id: number) { const i = d.branches.indexOf(id); if (i >= 0) d.branches.splice(i, 1); else d.branches.push(id) }

// ---- saving
const body = () => ({ ...d, questions: total.value, scope: d.all_bank ? [] : d.scope,
  due_days: dueKind.value === 'days' ? d.due_days : null, due_date: dueKind.value === 'date' ? d.due_date || null : null })
async function save(then?: 'publish') {
  error.value = ''; note.value = ''
  if (dueKind.value === 'days' && !(Number.isInteger(d.due_days) && d.due_days! >= 1 && d.due_days! <= 365)) { error.value = t('trn.must.days_bad'); return }
  busy.value = true
  try {
    let e = savedId.value ? await put<TExam>(`${base}/exams/${savedId.value}`, body()) : await post<TExam>(`${base}/exams`, body())
    // a new one is a draft from here on: if publishing is refused, the next try saves this draft again, not a second one
    savedId.value = e.id
    if (then === 'publish') e = await post<TExam>(`${base}/exams/${e.id}/publish`)
    if (!props.id || then) { await router.push('/merchant/training?tab=exam'); return }
    exam.value = e
    note.value = t('exm.ed.saved')
  } catch (e) { error.value = examErr(e) ?? errText(e) } finally { busy.value = false }
}
const back = () => router.push('/merchant/training?tab=exam')
const mFrom = computed(() => d.all_bank ? t('exm.ed.n_all') : t('exm.ed.n_from', { n: d.scope.length }))
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page exe" data-testid="exam-editor">
    <div class="ox-head">
      <div><h1>{{ id ? t('exm.ed.edit') : t('exm.x.new') }}</h1><p class="ox-sub">{{ live ? t('exm.ed.live_note') : t('exm.ed.sub') }}</p></div>
      <div class="ox-acts"><button class="btn" @click="back">{{ t('trn.r.back') }}</button></div>
    </div>
    <div v-if="note" class="banner ok" data-testid="exam-ed-note">{{ note }}</div>
    <div v-if="error" class="banner bad" data-testid="exam-ed-error">{{ error }}</div>
    <div v-if="lib" class="exe-body">
      <section class="ox-panel">
        <fieldset :disabled="readonly || busy" class="exe-form">
          <label class="exe-f"><span>{{ t('exm.ed.name') }}</span>
            <input v-model="d.title" maxlength="60" :placeholder="t('exm.ed.name_ph')" data-testid="exam-title" /></label>
          <div class="exe-f"><span>{{ t('exm.ed.from') }}</span>
            <div class="stack">
              <label class="row exe-all"><input v-model="d.all_bank" type="checkbox" data-testid="exam-all-bank" />{{ t('exm.ed.all_bank', { n: bankAll }) }}</label>
              <template v-if="!d.all_bank">
                <span class="small muted">{{ t('exm.ed.from_hint') }}</span>
                <div v-for="m in manuals" :key="m.id" class="exe-m" :class="{ on: nOf(m) > 0, none: !m.questions }" data-testid="exam-manual" :data-id="m.id">
                  <label class="row grow"><input type="checkbox" :checked="nOf(m) > 0" :disabled="!m.questions && !nOf(m)" @change="toggle(m)" />
                    <b class="grow">{{ mName(m) }}</b></label>
                  <span class="small muted">{{ t('exm.ed.has', { n: m.questions }) }}<template v-if="m.exam_only"> · {{ t('exm.ed.has_only', { n: m.exam_only }) }}</template></span>
                  <span v-if="nOf(m)" class="exe-step"><button type="button" data-act="minus" @click="step(m, -1)">−</button><b data-testid="exam-n">{{ nOf(m) }}</b>
                    <button type="button" data-act="plus" @click="step(m, 1)">＋</button></span>
                  <span v-else class="exe-step off">{{ t('exm.ed.not_asked') }}</span>
                </div>
              </template>
              <label v-else class="row">{{ t('exm.ed.questions') }} <input v-model.number="d.questions" type="number" min="1" max="100" class="exe-num" data-testid="exam-questions" /></label>
              <div class="row exe-total"><span>{{ t('exm.ed.total') }} <b data-testid="exam-total">{{ total }}</b></span>
                <span v-if="short.length" class="small" style="color: var(--warn)">{{ t('exm.ed.short', { list: short.map(mName).join('、') }) }}</span></div>
            </div></div>
          <div class="exe-row">
            <label class="stack"><span>{{ t('exm.ed.minutes') }}</span>
              <select v-model.number="d.minutes" data-testid="exam-minutes">
                <option v-for="x in [5, 10, 15, 20, 25, 30, 45, 60, 90, 120]" :key="x" :value="x">{{ t('exm.ed.min_n', { n: x }) }}</option>
                <option :value="0">{{ t('exm.ed.no_limit') }}</option></select></label>
            <label class="stack"><span>{{ t('exm.ed.pass') }}</span>
              <input v-model.number="d.pass" type="number" min="60" max="100" data-testid="exam-pass" /><span class="small muted">{{ t('exm.ed.pass_hint') }}</span></label>
            <label class="stack"><span>{{ t('exm.ed.tries') }}</span>
              <select v-model.number="d.tries" data-testid="exam-tries"><option v-for="x in [1, 2, 3, 4, 5]" :key="x" :value="x">{{ t('exm.ed.tries_n', { n: x }) }}</option></select>
              <span class="small muted">{{ t('exm.ed.tries_hint') }}</span></label>
            <label class="stack"><span>{{ t('exm.ed.review') }}</span>
              <select v-model="d.review" data-testid="exam-review"><option value="all">{{ t('exm.ed.review_all') }}</option><option value="score">{{ t('exm.ed.review_score') }}</option></select></label>
          </div>
          <div class="exe-f"><span>{{ t('exm.ed.who') }}</span>
            <div class="stack">
              <div v-for="(r, i) in d.rules" :key="i" class="row exe-rule" :data-rule="r.target + ':' + (r.ref ?? '')">
                <select :value="r.target" data-f="kind" @change="setKind(r, ($event.target as HTMLSelectElement).value)">
                  <option v-for="k in kinds" :key="k" :value="k" :disabled="needsRef(k) && !refsOf(k).length">{{ t('trn.must.t.' + k) }}</option></select>
                <select v-if="needsRef(r.target)" v-model="r.ref" data-f="ref">
                  <option v-for="x in refsOf(r.target)" :key="x.ref" :value="x.ref">{{ targetName(x) }}</option></select>
                <span class="grow"></span>
                <button type="button" class="btn small link" data-act="remove-rule" @click="dropRule(r)">×</button>
              </div>
              <button type="button" class="btn small exe-add" data-act="add-rule" :disabled="d.rules.length >= 50" @click="addRule">＋ {{ t('exm.ed.add_rule') }}</button>
              <span class="small muted">{{ t('exm.ed.who_hint') }}</span>
            </div></div>
          <div class="exe-row">
            <label class="stack"><span>{{ t('exm.ed.due') }}</span>
              <span class="row"><select :value="dueKind" data-testid="exam-due" @change="setDue(($event.target as HTMLSelectElement).value)">
                <option value="days">{{ t('trn.must.due_days') }}</option><option value="date">{{ t('trn.must.due_date') }}</option>
                <option value="none">{{ t('trn.must.due_none') }}</option></select>
                <template v-if="dueKind === 'days'"><input v-model.number="d.due_days" type="number" min="1" max="365" class="exe-num" />{{ t('trn.must.days_unit') }}</template>
                <input v-else-if="dueKind === 'date'" v-model="d.due_date" type="date" /></span>
              <span v-if="d.rules.some(r => r.target === 'new_hire') && dueKind === 'days'" class="small muted">{{ t('exm.ed.due_new') }}</span></label>
            <label class="stack"><span>{{ t('exm.ed.valid') }}</span>
              <select v-model="d.valid_months" data-testid="exam-valid"><option :value="null">{{ t('exm.x.no_valid') }}</option>
                <option v-for="x in [3, 6, 12, 24]" :key="x" :value="x">{{ t('exm.x.months', { n: x }) }}</option></select>
              <span class="small muted">{{ t('exm.ed.valid_hint') }}</span></label>
            <label class="stack"><span>{{ t('exm.ed.learn_first') }}</span>
              <span class="row"><input v-model="d.learn_first" type="checkbox" data-testid="exam-learn-first" />{{ t('exm.ed.learn_first_hint') }}</span></label>
          </div>
          <div v-if="stores.length > 1" class="exe-f"><span>{{ t('trn.ed.stores') }}</span>
            <div class="stack">
              <label class="row"><input v-model="d.all_branches" type="checkbox" />{{ t('trn.ed.all_stores') }}</label>
              <div v-if="!d.all_branches" class="ox-chips">
                <button v-for="s in stores" :key="s.id" type="button" :class="{ on: d.branches.includes(s.id) }" @click="toggleStore(s.id)">{{ s.name }}</button></div>
            </div></div>
        </fieldset>
        <div v-if="!readonly" class="row exe-foot">
          <span class="grow small muted">{{ live ? t('exm.ed.live_save') : t('exm.ed.publish_hint') }}</span>
          <template v-if="!live">
            <button class="btn" data-act="save" :disabled="busy" @click="save()">{{ t('exm.ed.draft') }}</button>
            <button class="btn primary" data-act="publish" :disabled="busy" @click="save('publish')">{{ t('exm.ed.publish') }}</button></template>
          <button v-else class="btn primary" data-act="save" :disabled="busy" @click="save()">{{ t('trn.save') }}</button>
        </div>
      </section>

      <aside class="exe-phone" data-testid="exam-preview">
        <div class="exe-screen">
          <div class="exn-ico">📝</div>
          <b class="exn-title">{{ d.title || t('exm.ed.name_ph') }}</b>
          <div class="exn-nums">
            <span><b>{{ total }}</b>{{ t('exm.n.q') }}</span><span><b>{{ d.minutes || '∞' }}</b>{{ t('exm.n.min') }}</span>
            <span><b>{{ d.pass }}</b>{{ t('exm.n.pass') }}</span><span><b>{{ d.tries }}</b>{{ t('exm.n.tries') }}</span></div>
          <div class="exn-rules"><b>{{ t('exm.n.title') }}</b>
            <span>· {{ t('exm.n.r_from', { from: mFrom }) }}</span>
            <span>· {{ d.minutes ? t('exm.n.r_time') : t('exm.n.r_no_time') }}</span>
            <span>· {{ t('exm.n.r_hidden') }}</span>
            <span>· {{ d.review === 'all' ? t('exm.n.r_review') : t('exm.n.r_score') }}</span></div>
        </div>
        <p class="small muted center">{{ t('exm.ed.preview') }}</p>
      </aside>
    </div>
  </div>
  </div>
</template>

<style>
.exe-body { display: grid; grid-template-columns: minmax(0, 1fr) 320px; gap: 18px; align-items: start; }
.exe-form { border: 0; margin: 0; padding: 0; display: grid; gap: 16px; }
.exe-f { display: grid; grid-template-columns: 90px minmax(0, 1fr); gap: 10px; align-items: start; }
.exe-f > span:first-child { color: var(--muted); font-size: 14px; padding-top: 8px; }
.exe-row { display: grid; grid-template-columns: repeat(auto-fit, minmax(170px, 1fr)); gap: 14px; }
.exe-row .stack > span:first-child { color: var(--muted); font-size: 14px; }
.exe-m { display: flex; align-items: center; gap: 10px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 12px; background: #fff; }
.exe-m.on { border-color: #e3b9a8; background: #fffaf7; } .exe-m.none { opacity: .6; }
.exe-m .row { gap: 8px; align-items: center; }
.exe-step { display: inline-flex; align-items: center; gap: 4px; border: 1px solid var(--line); border-radius: 8px; padding: 2px; min-width: 92px; justify-content: space-between; }
.exe-step button { border: 0; background: none; font: inherit; font-size: 16px; width: 26px; cursor: pointer; }
.exe-step b { min-width: 24px; text-align: center; font-variant-numeric: tabular-nums; }
.exe-step.off { color: var(--muted); font-size: 13px; padding: 5px 10px; background: #f6f1ea; }
.exe-total { gap: 12px; align-items: baseline; } .exe-total b { font-size: 22px; }
.exe-num { width: 80px; }
.exe-rule { gap: 8px; border: 1px solid var(--line); border-radius: 10px; padding: 6px 10px; background: #fff; }
.exe-add { justify-self: start; }
.exe-all { gap: 8px; }
.exe-foot { gap: 10px; align-items: center; margin-top: 16px; padding-top: 12px; border-top: 1px solid var(--line); }
.exe-phone { position: sticky; top: 12px; display: grid; gap: 8px; }
.exe-screen { border: 10px solid #222; border-radius: 28px; background: #fff; padding: 22px 16px; display: grid; gap: 14px; justify-items: center; min-height: 460px; align-content: start; }
.exn-ico { width: 64px; height: 64px; border-radius: 16px; background: #fdeee6; display: grid; place-items: center; font-size: 30px; }
.exn-title { font-size: 19px; text-align: center; }
.exn-nums { display: grid; grid-template-columns: repeat(4, 1fr); gap: 6px; width: 100%; }
.exn-nums span { display: grid; justify-items: center; background: #fdf3ee; border-radius: 10px; padding: 8px 2px; font-size: 12px; color: var(--muted); }
.exn-nums b { font-size: 22px; color: #c2410c; }
.exn-rules { display: grid; gap: 5px; width: 100%; background: #f6f3ef; border-radius: 10px; padding: 10px 12px; font-size: 13.5px; line-height: 1.5; }
@media (max-width: 1000px) { .exe-body { grid-template-columns: minmax(0, 1fr); } .exe-phone { position: static; } .exe-f { grid-template-columns: minmax(0, 1fr); } }
</style>

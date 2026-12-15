<script setup lang="ts">
// 培训手册 → 题库 (docs/TRAINING_EXAM_DESIGN.md §5, 效果图 03): the questions
// staff practise (and, from the second batch, are examined on). A chapter a
// manual: its quiz (read-only here, changed in the manual) and the questions
// written here; "其他" the questions of no manual. Each shows how often it
// was answered and the share right over 90 days (from 5 answers); a low one
// says the manual may not tell it well. A question is written on the right:
// its answer, a picture, the explanation told after it is answered, the step
// of the manual that tells it, and whether it is asked in exams only. The
// third batch: questions from Excel, and AI drafts waiting in "AI 草稿" until
// kept (§5.1).
import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { del, get, post, put } from '../../api'
import { sendFile } from '../../directUpload'
import { t } from '../../i18n'
import { errText, fileName, fileUrl, kindOf, refuse, trainingBase, type QKind, type TFile } from '../../training'
import BankImport from './BankImport.vue'
import BankAI from './BankAI.vue'
import './checkStrings'
import './examStrings'
import './examStrings4'

const props = defineProps<{ bid: number; viewing: boolean }>()
const router = useRouter()
const base = trainingBase(props.bid)

interface BStep { id: number; title: string }
interface BChapter { id: number; title: string; status: string; editable: boolean; quiz: number; bank: number; tries: number; rate: number | null; steps: BStep[] }
type Source = 'quiz' | 'hand' | 'excel' | 'ai'
interface BQuestion {
  key: string; id: number; chapter: number; source: Source; kind: QKind; text: string; picture?: number; options: string[]; answer: number[]
  explain: string; step?: number; exam_only: boolean; tries: number; rate: number | null; editable: boolean; draft: boolean
}
interface TBank {
  chapters: BChapter[]; questions: BQuestion[]; files: Record<number, TFile>; wrong_clear: number; others: boolean
  drafts: number; ai: boolean; ai_left: number
}

const bank = ref<TBank | null>(null)
const error = ref(''), note = ref(''), busy = ref(false)
async function load() {
  try { bank.value = await get<TBank>(`${base}/bank`); error.value = '' } catch (e) { error.value = errText(e) }
}
onMounted(load)

// ---- the list
const DRAFTS = -1 // the AI drafts, in a chapter of their own
const chapter = ref<number | null>(null) // null: all
const q = ref(''), kind = ref<'' | QKind>(''), source = ref<'' | Source>(''), low = ref(false)
const LOW = 60
const isLow = (x: BQuestion) => x.rate !== null && x.rate < LOW
const list = computed(() => {
  const s = q.value.trim().toLowerCase()
  return (bank.value?.questions ?? []).filter(x => (chapter.value === DRAFTS ? x.draft : !x.draft && (chapter.value === null || x.chapter === chapter.value))
    && (!kind.value || x.kind === kind.value)
    && (!source.value || x.source === source.value) && (!low.value || isLow(x)) && (!s || x.text.toLowerCase().includes(s)))
})
const chName = (c: BChapter) => c.id ? c.title : t('exm.others')
const chOf = (id: number) => bank.value?.chapters.find(c => c.id === id)
const total = computed(() => bank.value?.questions.filter(x => !x.draft).length ?? 0)
const cur = computed(() => chapter.value === null || chapter.value === DRAFTS ? null : chOf(chapter.value) ?? null)
// the lowest of the chapter's questions answered often enough (效果图 03)
const worst = computed(() => {
  const qs = list.value.filter(isLow).sort((a, b) => (a.rate ?? 0) - (b.rate ?? 0))
  return qs[0] ?? null
})
const stepNo = (x: { chapter: number; step?: number }) => {
  const i = chOf(x.chapter)?.steps.findIndex(s => s.id === x.step) ?? -1
  return i >= 0 ? i + 1 : 0
}
function seeStep(x: BQuestion) {
  router.push({ path: `/merchant/training/preview/${x.chapter}`, query: x.step ? { step: String(x.step) } : {} })
}

// ---- writing a question
interface Form { open: boolean; id: number; chapter: number; kind: QKind; text: string; options: string[]; answer: number[]; picture: number
  explain: string; step: number; exam_only: boolean; from: BQuestion | null }
const blank = (): Form => ({ open: false, id: 0, chapter: 0, kind: 'one', text: '', options: ['', ''], answer: [], picture: 0, explain: '', step: 0,
  exam_only: false, from: null })
const f = reactive<Form>(blank())
const writable = computed(() => (bank.value?.chapters ?? []).filter(c => c.id ? c.editable : bank.value!.others))
function add() {
  const c = cur.value && (cur.value.id ? cur.value.editable : bank.value?.others) ? cur.value.id : writable.value[0]?.id ?? 0
  Object.assign(f, blank(), { open: true, chapter: c })
  note.value = ''
}
function open(x: BQuestion) {
  Object.assign(f, { open: true, id: x.source === 'quiz' ? 0 : x.id, chapter: x.chapter, kind: x.kind, text: x.text,
    options: x.kind === 'yesno' ? ['', ''] : [...x.options], answer: [...x.answer], picture: x.picture ?? 0, explain: x.explain, step: x.step ?? 0,
    exam_only: x.exam_only, from: x })
  note.value = ''
}
const readOnly = computed(() => !!f.from && (f.from.source === 'quiz' || !f.from.editable) || props.viewing)
function setKind(k: QKind) {
  f.kind = k
  if (k === 'yesno') f.answer = f.answer.filter(a => a < 2).slice(0, 1)
  else if (k === 'one') f.answer = f.answer.slice(0, 1)
}
function markRight(i: number) {
  if (readOnly.value) return
  f.answer = f.kind === 'many' ? (f.answer.includes(i) ? f.answer.filter(a => a !== i) : [...f.answer, i].sort((a, b) => a - b)) : [i]
}
function dropOption(i: number) {
  f.options.splice(i, 1)
  f.answer = f.answer.filter(a => a !== i).map(a => a > i ? a - 1 : a)
}
const steps = computed(() => chOf(f.chapter)?.steps ?? [])
const sendingPic = ref(false)
async function pickPic(e: Event) {
  const el = e.target as HTMLInputElement, file = el.files?.[0]
  el.value = ''
  if (!file) return
  if (kindOf(file) !== 'image') { error.value = t('trn.e.type'); return }
  const why = refuse(file)
  if (why) { error.value = why; return }
  sendingPic.value = true; error.value = ''
  try {
    const up = await sendFile<TFile>(`${base}/bank/files?name=${encodeURIComponent(fileName(file.name))}`, 'training_image', file)
    if (bank.value) bank.value.files = { ...bank.value.files, [up.id]: up }
    f.picture = up.id
  } catch (er) { error.value = errText(er) } finally { sendingPic.value = false }
}
async function save() {
  busy.value = true; error.value = ''; note.value = ''
  try {
    const body = { chapter: f.chapter, kind: f.kind, text: f.text.trim(), options: f.kind === 'yesno' ? [] : f.options.map(o => o.trim()),
      answer: f.answer, picture: f.picture, explain: f.explain.trim(), step: f.step, exam_only: f.exam_only }
    const x = await (f.id ? put<BQuestion>(`${base}/bank/${f.id}`, body) : post<BQuestion>(`${base}/bank`, body))
    await load()
    open(bank.value?.questions.find(y => y.key === x.key) ?? x)
    note.value = t('exm.ed.saved')
  } catch (e) { error.value = bankErr(e) } finally { busy.value = false }
}
// AI drafts: kept one by one (after a look), or all at once
async function keep(ids: number[]) {
  busy.value = true; error.value = ''; note.value = ''
  try {
    const r = await post<{ kept: number }>(`${base}/bank/keep`, { ids })
    await load()
    if (f.from && ids.includes(f.from.id)) Object.assign(f, blank())
    note.value = t('exm.bank.kept', { n: r.kept })
  } catch (e) { error.value = errText(e) } finally { busy.value = false }
}
async function saveKeep() {
  const id = f.id
  await save()
  if (!error.value && id) await keep([id])
}
const draftIds = computed(() => (bank.value?.questions ?? []).filter(x => x.draft && x.editable).map(x => x.id))
const importing = ref(false), drafting = ref(false)
async function imported(n: number) { if (n) await load() }
async function drafted(n: number) { if (n) { await load(); chapter.value = DRAFTS } }

async function remove() {
  if (!f.id || !confirm(t('exm.ed.delete_ask'))) return
  busy.value = true; error.value = ''
  try { await del(`${base}/bank/${f.id}`); Object.assign(f, blank()); await load() } catch (e) { error.value = errText(e) } finally { busy.value = false }
}
function bankErr(e: unknown) {
  const code = (e as { code?: string })?.code
  return code === 'TRAINING_QUESTION_INCOMPLETE' ? t('exm.e.incomplete') : errText(e)
}
const srcText = (s: Source) => t('exm.src.' + s)
const pct = (r: number | null) => r === null ? '–' : r + '%'
</script>

<template>
  <div class="exb" data-testid="bank">
    <div v-if="note" class="banner ok" data-testid="bank-note">{{ note }}</div>
    <div v-if="error" class="banner bad" data-testid="bank-error">{{ error }}</div>
    <template v-if="bank">
      <div class="ox-tools exb-tools">
        <label class="ox-search"><input v-model="q" type="search" :placeholder="t('exm.bank.search')" data-testid="bank-search" /></label>
        <select v-model="kind" data-testid="bank-kind">
          <option value="">{{ t('exm.bank.all_kinds') }}</option>
          <option v-for="k in (['yesno', 'one', 'many'] as const)" :key="k" :value="k">{{ t('trn.q.k.' + k) }}</option></select>
        <select v-model="source">
          <option value="">{{ t('exm.bank.all_sources') }}</option>
          <option v-for="s in (['quiz', 'hand', 'excel', 'ai'] as const)" :key="s" :value="s">{{ srcText(s) }}</option></select>
        <div class="ox-chips"><button :class="{ on: low }" data-testid="bank-low" @click="low = !low">{{ t('exm.bank.low', { n: LOW }) }}</button></div>
        <span class="grow"></span>
        <button v-if="!viewing && writable.length" class="btn" data-testid="bank-import-open" @click="importing = true">{{ t('exm.bank.import') }}</button>
        <button v-if="!viewing && bank.ai && writable.length" class="btn" data-testid="bank-ai-open" @click="drafting = true">✨ {{ t('exm.bank.ai') }}</button>
        <button v-if="!viewing && writable.length" class="btn primary" data-testid="bank-add" @click="add">＋ {{ t('exm.bank.add') }}</button>
      </div>
      <div class="exb-body" :class="{ editing: f.open }">
        <nav class="ox-rail">
          <div class="ox-rail-h">{{ t('exm.bank.chapters') }}</div>
          <div class="ox-rail-list">
            <button class="ox-cat" :class="{ on: chapter === null }" data-ch="all" @click="chapter = null"><span class="nm">{{ t('trn.all') }}</span><span class="n">{{ total }}</span></button>
            <button v-for="c in bank.chapters" :key="c.id" class="ox-cat" :class="{ on: chapter === c.id }" :data-ch="c.id" @click="chapter = c.id">
              <span class="nm">{{ chName(c) }}<span v-if="c.status === 'draft'" class="ox-tag">{{ t('trn.st.draft') }}</span></span>
              <span class="n" :class="{ bad: c.rate !== null && c.rate < 70 }">{{ c.quiz + c.bank }}<template v-if="c.rate !== null"> · {{ c.rate }}%</template></span></button>
            <button v-if="bank.drafts || bank.ai" class="ox-cat exb-drafts" :class="{ on: chapter === DRAFTS }" data-ch="drafts" @click="chapter = DRAFTS">
              <span class="nm">✨ {{ t('exm.bank.drafts') }}</span><span class="n" :class="{ bad: bank.drafts > 0 }">{{ bank.drafts }}</span></button>
          </div>
          <p class="ox-rail-tip">{{ t('exm.bank.rail_note') }}</p>
        </nav>
        <section class="ox-panel">
          <template v-if="chapter === DRAFTS">
            <div class="ox-panel-h"><h2>✨ {{ t('exm.bank.drafts') }}</h2><span class="grow"></span>
              <button v-if="draftIds.length && !viewing" class="btn small primary" :disabled="busy" data-act="keep-all" @click="keep(draftIds)">
                {{ t('exm.bank.keep_all', { n: draftIds.length }) }}</button></div>
            <p class="small muted exb-drafts-note">{{ t('exm.bank.drafts_note') }}</p>
          </template>
          <div v-if="cur" class="ox-panel-h"><h2>{{ chName(cur) }}</h2>
            <span class="small muted">{{ t('exm.bank.chapter_sum', { n: cur.quiz + cur.bank, a: cur.quiz, b: cur.bank }) }}<template v-if="cur.rate !== null"> · {{ t('exm.bank.rate', { r: cur.rate }) }}</template></span>
            <span class="grow"></span>
            <button v-if="cur.id && cur.editable && !viewing" class="btn small" @click="router.push(`/merchant/training/edit/${cur.id}`)">{{ t('exm.bank.open_manual') }}</button></div>
          <div class="ox-scroll">
            <table class="data exb-table">
              <thead><tr><th>{{ t('exm.col.kind') }}</th><th>{{ t('exm.col.text') }}</th><th>{{ t('exm.col.source') }}</th>
                <th class="right">{{ t('exm.col.tries') }}</th><th class="right">{{ t('exm.col.rate') }}</th></tr></thead>
              <tbody>
                <tr v-if="!list.length"><td colspan="5" class="ox-empty" data-testid="bank-empty">{{ total ? t('exm.bank.none_found') : t('exm.bank.empty') }}</td></tr>
                <tr v-for="x in list" :key="x.key" class="exb-row" :class="{ on: f.open && f.from?.key === x.key }" data-testid="bank-row" :data-key="x.key" :data-source="x.source" @click="open(x)">
                  <td><span class="exr-kind" :class="x.kind">{{ t('trn.q.k.' + x.kind) }}</span></td>
                  <td><span v-if="x.picture">🖼️ </span>{{ x.text }}
                    <span v-if="x.exam_only" class="ox-tag">{{ t('exm.ed.exam_only') }}</span>
                    <span v-if="x.draft" class="ox-tag gold">{{ t('exm.bank.draft') }}</span>
                    <span v-if="chapter === null || chapter === DRAFTS" class="small muted exb-ch">{{ chName(chOf(x.chapter)!) }}</span></td>
                  <td><span class="ox-tag" :class="x.source === 'quiz' ? 'gold' : ''">{{ srcText(x.source) }}</span></td>
                  <td class="right">{{ x.tries }}</td>
                  <td class="right nowrap"><b :class="{ bad: isLow(x) }">{{ pct(x.rate) }}</b>
                    <span v-if="isLow(x)" class="ox-tag brand">{{ t('exm.bank.hard') }}</span></td>
                </tr>
              </tbody>
            </table>
          </div>
          <div v-if="worst" class="banner warn small exb-worst" data-testid="bank-worst">
            <span class="grow">⚠ {{ t('exm.bank.worst', { q: worst.text, n: worst.tries, r: worst.rate ?? 0 }) }}</span>
            <button v-if="worst.chapter" class="btn small link" @click="seeStep(worst)">{{ stepNo(worst) ? t('exm.bank.see_step', { n: stepNo(worst) }) : t('exm.bank.see_manual') }} <span class="rtl-flip">›</span></button></div>
          <p class="small muted">{{ t('exm.bank.rate_note') }}</p>
        </section>

        <section v-if="f.open" class="ox-panel exb-ed" data-testid="bank-editor">
          <div class="ox-panel-h"><h2>{{ f.from ? t('exm.ed.title') : t('exm.ed.new') }}</h2>
            <span v-if="f.from" class="ox-tag">{{ srcText(f.from.source) }}</span>
            <span v-if="f.from?.draft" class="ox-tag gold">{{ t('exm.bank.draft') }}</span><span class="grow"></span>
            <button class="btn small link" :aria-label="t('trn.cancel')" @click="f.open = false">×</button></div>
          <div v-if="f.from?.source === 'quiz'" class="banner info small" data-testid="bank-from-quiz">
            {{ t('exm.ed.from_quiz', { title: chOf(f.chapter)?.title ?? '' }) }}
            <button v-if="chOf(f.chapter)?.editable && !viewing" class="btn small" @click="router.push(`/merchant/training/edit/${f.chapter}`)">{{ t('exm.ed.open_manual') }}</button></div>
          <fieldset :disabled="readOnly || busy" class="exb-form">
            <label class="exb-f"><span>{{ t('exm.bank.chapters') }}</span>
              <select v-model.number="f.chapter" data-f="chapter" @change="f.step = 0">
                <option v-for="c in (readOnly ? bank.chapters : writable)" :key="c.id" :value="c.id">{{ chName(c) }}</option></select></label>
            <div class="exb-f"><span>{{ t('exm.col.kind') }}</span>
              <div class="exb-seg">
                <button v-for="k in (['yesno', 'one', 'many'] as const)" :key="k" type="button" :class="{ on: f.kind === k }" :data-kind="k" @click="setKind(k)">{{ t('trn.q.k.' + k) }}</button></div></div>
            <label class="exb-f"><span>{{ t('exm.col.text') }}</span>
              <textarea v-model="f.text" rows="2" maxlength="200" :placeholder="t('trn.q.ed.text_ph')" data-f="text"></textarea></label>
            <div class="exb-f"><span>{{ t('exm.ed.options') }}</span>
              <div class="exb-opts">
                <template v-if="f.kind === 'yesno'">
                  <label v-for="(yn, i) in ['yes', 'no']" :key="yn" class="exb-opt" :class="{ right: f.answer.includes(i) }">
                    <input type="radio" name="exb-yn" :checked="f.answer.includes(i)" :data-f="yn" @change="markRight(i)" />{{ t('trn.q.' + yn) }}</label>
                </template>
                <template v-else>
                  <div v-for="(o, i) in f.options" :key="i" class="exb-opt" :class="{ right: f.answer.includes(i) }">
                    <input :type="f.kind === 'many' ? 'checkbox' : 'radio'" name="exb-opt" :checked="f.answer.includes(i)" data-f="right" @change="markRight(i)" />
                    <b>{{ String.fromCharCode(65 + i) }}</b>
                    <input v-model="f.options[i]" class="grow" maxlength="80" :placeholder="t('trn.q.ed.opt_ph', { n: i + 1 })" data-f="opt" />
                    <button v-if="f.options.length > 2" type="button" class="btn small link" @click="dropOption(i)">×</button></div>
                  <span class="small muted">{{ t('exm.ed.opt_hint') }}
                    <button v-if="f.options.length < 6" type="button" class="btn small link" data-act="add-opt" @click="f.options.push('')">＋ {{ t('trn.q.ed.add_opt') }}</button></span>
                </template>
              </div></div>
            <div class="exb-f"><span>{{ t('exm.ed.pic') }}</span>
              <div class="row exb-pic">
                <img v-if="f.picture" :src="fileUrl(f.picture)" alt="" />
                <label v-if="!readOnly" class="btn small">{{ sendingPic ? t('trn.ai.working') : f.picture ? t('trn.ed.replace') : t('exm.ed.pic_add') }}
                  <input type="file" hidden accept="image/jpeg,image/png,image/webp,image/gif" data-f="pic" @change="pickPic" /></label>
                <button v-if="f.picture && !readOnly" type="button" class="btn small link" @click="f.picture = 0">{{ t('trn.ed.remove_media') }}</button></div></div>
            <label class="exb-f"><span>{{ t('exm.explain') }}</span>
              <textarea v-model="f.explain" rows="3" maxlength="300" :placeholder="t('exm.ed.explain_ph')" data-f="explain"></textarea></label>
            <label v-if="f.chapter" class="exb-f"><span>{{ t('exm.ed.step') }}</span>
              <select v-model.number="f.step" data-f="step">
                <option :value="0">{{ t('exm.ed.no_step') }}</option>
                <option v-for="(s, i) in steps" :key="s.id" :value="s.id">{{ t('exm.step_n', { n: i + 1 }) }} {{ s.title }}</option></select></label>
            <label class="row exb-only"><input v-model="f.exam_only" type="checkbox" data-f="exam_only" />
              <span>{{ t('exm.ed.exam_only') }} <span class="small muted">{{ t('exm.ed.exam_only_hint') }}</span></span></label>
          </fieldset>
          <div v-if="!readOnly" class="row exb-acts">
            <button v-if="f.id" class="btn" :disabled="busy" data-act="delete" @click="remove">{{ t('trn.op.delete') }}</button>
            <span class="grow"></span>
            <button class="btn" :class="{ primary: !f.from?.draft }" :disabled="busy || !f.text.trim()" data-act="save" @click="save">{{ t('trn.save') }}</button>
            <button v-if="f.from?.draft" class="btn primary" :disabled="busy || !f.text.trim()" data-act="keep" @click="saveKeep">{{ t('exm.bank.keep') }}</button></div>
        </section>
      </div>
      <BankImport v-if="importing" :bid="bid" @close="importing = false" @done="imported" />
      <BankAI v-if="drafting" :bid="bid" :chapters="bank.chapters" :left="bank.ai_left" @close="drafting = false" @done="drafted" />
    </template>
  </div>
</template>

<style>
.exb { display: grid; gap: 12px; }
.exb-tools { flex-wrap: wrap; gap: 8px; }
.exb-tools select { width: auto; }
.exb-body { display: grid; grid-template-columns: 230px minmax(0, 1fr); gap: 14px; align-items: start; }
.exb-body > * { min-width: 0; }
.exb-body.editing { grid-template-columns: 220px minmax(0, 1fr) minmax(320px, 400px); }
.exb-row { cursor: pointer; } .exb-row.on td { background: #fdf1ec; }
.exb-table b.bad, .ox-cat .n.bad { color: var(--bad); }
.exb-ch { display: block; }
.exb-drafts { border-top: 1px dashed var(--line); margin-top: 4px; }
.exb-drafts-note { margin: 0 14px 8px; }
.exb-worst { display: flex; align-items: center; gap: 10px; margin-top: 10px; }
.exb-ed { position: sticky; top: 12px; }
.exb-form { border: 0; padding: 0; margin: 0; display: grid; gap: 12px; }
.exb-f { display: grid; grid-template-columns: 64px minmax(0, 1fr); gap: 8px; align-items: start; }
.exb-f > span:first-child { font-size: 13px; color: var(--muted); padding-top: 8px; }
.exb-f textarea, .exb-f select { width: 100%; }
.exb-opts { display: grid; gap: 6px; }
.exb-opt { display: flex; align-items: center; gap: 8px; border: 1px solid var(--line); border-radius: 10px; padding: 6px 10px; background: #fff; }
.exb-opt.right { border-color: #9fd09c; background: #f3faf1; }
.exb-opt input.grow { border: 0; padding: 4px 0; background: transparent; min-width: 0; }
.exb-pic { gap: 8px; align-items: center; } .exb-pic img { height: 64px; max-width: 140px; object-fit: contain; border-radius: 6px; background: #f4f1ec; }
.exb-only { gap: 8px; align-items: center; }
.exb-seg { display: inline-flex; border: 1px solid var(--line); border-radius: 10px; overflow: hidden; }
.exb-seg button { border: 0; background: #fff; padding: 7px 14px; font: inherit; font-size: 14px; cursor: pointer; color: var(--ink); }
.exb-seg button + button { border-inline-start: 1px solid var(--line); }
.exb-seg button.on { background: #2b2420; color: #fff; font-weight: 700; }
.exb-acts { gap: 8px; margin-top: 12px; }
.exr-kind { font-size: 12px; font-weight: 700; border-radius: 6px; padding: 2px 8px; background: #e8f0fb; color: #2c5b9a; white-space: nowrap; }
.exr-kind.yesno { background: #e6f2e2; color: #2f7a2a; } .exr-kind.many { background: #efe8fb; color: #5b3a9a; }
@media (max-width: 1100px) {
  .exb-body, .exb-body.editing { grid-template-columns: minmax(0, 1fr); }
  .exb-body .ox-rail { position: static; }
  .exb-ed { position: static; }
}
</style>

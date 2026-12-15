<script setup lang="ts">
// Writing a training manual (docs/TRAINING_DESIGN.md §5.2, 效果图 03): the
// steps on the left, the step being written in the middle, what staff will
// see on the right, the manual's settings under it. Every change is saved by
// itself; "发布" makes the draft what staff read. A PDF becomes one step a
// page on the server, which changes the draft there: a save from before that
// is refused (TRAINING_CHANGED), and what was written here is put on top of
// the server's copy and saved again.
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ApiError, del, get, post, put } from '../../api'
import { intlTag, t } from '../../i18n'
import { session } from '../../session'
import {
  clock, errText, fileUrl, kindOf, LIMITS, refuse, sizeText, trainingBase, uploadFile,
  type QKind, type TLibrary, type TManual, type TQuestion, type TQuiz, type TRule, type TStep, type TTable, type TTarget, type TVersion,
} from '../../training'
import LangsButton from '../LangsButton.vue'
import '../../office.css'
import './reader.css'
import StepTable from './StepTable.vue'
import StepPair from './StepPair.vue'
import './itemStrings'
import './dueStrings'
import './checkStrings'
import './aiStrings'
import './examStrings'
import '../work/strings'
import '../../parcel'
import { unitLabel } from '../../stock'

const props = defineProps<{ id: number }>()
const router = useRouter()
const bid = session.branchId!
const base = trainingBase(bid)
const url = `${base}/manuals/${props.id}`

const m = ref<TManual | null>(null)
const lib = ref<TLibrary | null>(null)
interface Draft {
  title: string; category_id: number | null; steps: TStep[]; all_branches: boolean; branches: number[]; see_all: boolean; rules: TRule[]; owner_id: number | null
  quiz: TQuiz | null; signoff: boolean; review_months: number | null
}
const d = reactive<Draft>({ title: '', category_id: null, steps: [], all_branches: true, branches: [], see_all: true, rules: [], owner_id: null,
  quiz: null, signoff: false, review_months: null })
const cur = ref(0)
const error = ref(''), note = ref(''), sending = ref('')
const state = ref<'saved' | 'dirty' | 'saving'>('saved')
const step = computed<TStep | null>(() => d.steps[cur.value] ?? null)
const readonly = computed(() => !!m.value && (!m.value.editable || !!m.value.deleted_at))

// ---- loading and saving
const payload = () => ({ title: d.title, category_id: d.category_id, steps: d.steps, all_branches: d.all_branches, branches: d.branches,
  see_all: d.see_all, rules: d.rules.map(r => ({ target: r.target, ref: r.ref, must: r.must,
    due_days: r.must && dueOf(r) === 'days' ? (Number.isInteger(r.due_days) ? r.due_days : 0) : undefined, due_date: r.must && r.due_date ? r.due_date : undefined })), owner_id: d.owner_id,
  quiz: d.quiz ? { pass: d.quiz.pass, questions: d.quiz.questions.map(x => ({ id: x.id, kind: x.kind, text: x.text, picture: x.picture || undefined,
    options: x.kind === 'yesno' ? undefined : x.options, answer: x.answer, explain: x.explain || undefined, step: x.step || undefined })) } : null,
  signoff: d.signoff, review_months: d.review_months })
let synced = ''
const deleted = new Set<number>()
// a step of the editor's own: its key points, table and picture copied
const ownQuiz = (q: TQuiz | null): TQuiz | null => q ? { pass: q.pass, questions: q.questions.map(x => ({ ...x, options: [...(x.options ?? [])], answer: [...x.answer] })) } : null
const own = (s: TStep): TStep => ({ ...s, points: [...(s.points ?? [])], media: s.media ? { ...s.media } : s.media,
  table: s.table ? { cols: [...s.table.cols], rows: s.table.rows.map(r => ({ name: r.name, qty: [...r.qty] })),
    ...(s.table.recipe ? { recipe: { ...s.table.recipe } } : {}) } : s.table })
function take(x: TManual) {
  m.value = x
  pairing.value = null
  Object.assign(d, { title: x.title, category_id: x.category_id, steps: x.steps.map(own),
    all_branches: x.all_branches, branches: [...x.branches], see_all: x.see_all, rules: x.rules.map(r => ({ ...r })), owner_id: x.owner_id,
    quiz: ownQuiz(x.quiz), signoff: x.signoff, review_months: x.review_months })
  synced = JSON.stringify(payload())
  deleted.clear()
  state.value = 'saved'
  if (cur.value >= d.steps.length) cur.value = Math.max(0, d.steps.length - 1)
}
onMounted(async () => {
  try {
    const [x, l] = await Promise.all([get<TManual>(url), get<TLibrary>(base)])
    lib.value = l; take(x)
  } catch (e) { error.value = errText(e) }
})

let timer: ReturnType<typeof setTimeout> | null = null
let saving: Promise<void> | null = null
watch(d, () => {
  if (!m.value || readonly.value) return
  if (JSON.stringify(payload()) === synced) { if (state.value === 'dirty') state.value = 'saved'; return }
  state.value = 'dirty'
  if (timer) clearTimeout(timer)
  timer = setTimeout(() => { void save() }, 900)
}, { deep: true })

// save answers whether what is written here is on the server: a step that
// takes the server's copy next (a PDF, a version brought back) waits for it,
// or the draft would be written over (codex review 08d6ec0 M17).
async function save(): Promise<boolean> {
  if (timer) { clearTimeout(timer); timer = null }
  if (saving) { await saving; if (state.value !== 'dirty') return !error.value }
  if (!m.value || JSON.stringify(payload()) === synced) { state.value = 'saved'; return true }
  // "几天内" emptied to type another number: not saved as "no due" (review
  // 5b80f72 F09a-12); it saves once a number is there
  if (d.rules.some(r => r.must && dueOf(r) === 'days' && !goodDays(r.due_days))) {
    state.value = 'dirty'; error.value = t('trn.must.days_bad'); return false
  }
  saving = (async () => {
    state.value = 'saving'
    const sent = d.steps.slice(), asked = d.quiz?.questions.slice() ?? [], body = payload(), json = JSON.stringify(body)
    try {
      const x = await put<TManual>(url, { ...body, rev: m.value!.rev })
      // new steps get their ids; what was typed meanwhile stays
      sent.forEach((s, i) => { if (!s.id && x.steps[i]) s.id = x.steps[i].id })
      asked.forEach((q, i) => { if (!q.id && x.quiz?.questions[i]) q.id = x.quiz.questions[i].id })
      m.value = x
      const was = JSON.parse(json)
      synced = JSON.stringify({ ...was, steps: (was.steps as TStep[]).map((s, i) => ({ ...s, id: s.id || x.steps[i]?.id })),
        quiz: was.quiz ? { ...was.quiz, questions: (was.quiz.questions as TQuestion[]).map((q, i) => ({ ...q, id: q.id || x.quiz?.questions[i]?.id })) } : null })
      deleted.clear()
      state.value = JSON.stringify(payload()) === synced ? 'saved' : 'dirty'
      error.value = ''
    } catch (e) {
      if (e instanceof ApiError && e.code === 'TRAINING_CHANGED') await rebase()
      else { state.value = 'dirty'; error.value = errText(e) }
    }
  })()
  try { await saving } finally { saving = null }
  if (state.value === 'dirty' && !error.value) timer = setTimeout(() => { void save() }, 900)
  return !error.value
}

// What was written here goes on top of the server's copy: the steps it has
// keep the words written here; a PDF step that became pages takes the pages.
async function rebase() {
  const x = await get<TManual>(url)
  const mine = new Map(d.steps.filter(s => s.id).map(s => [s.id, s]))
  const expected = d.steps.some(s => s.media?.kind === 'pdf')
  const steps = x.steps.filter(s => !deleted.has(s.id)).map(s => {
    const l = mine.get(s.id)
    if (!l) return own(s)
    return { ...own(l), id: s.id, media: l.media?.kind === 'pdf' ? s.media : l.media }
  })
  const fresh = d.steps.filter(s => !s.id)
  const keep = { title: d.title, category_id: d.category_id, all_branches: d.all_branches, branches: d.branches, see_all: d.see_all, rules: d.rules,
    quiz: d.quiz, signoff: d.signoff, review_months: d.review_months, owner_id: d.owner_id }
  take(x)
  Object.assign(d, keep, { steps: [...steps, ...fresh] })
  if (!expected) note.value = t('trn.ed.merged')
  state.value = 'dirty'
}

// While a video or a PDF is being turned, the server is asked again now and then.
const processing = computed(() => !!m.value && d.steps.some(s => s.media && (s.media.kind === 'pdf' || m.value!.files[s.media.file]?.state === 'processing')))
let poll: ReturnType<typeof setInterval> | null = null
watch(processing, on => {
  if (poll) { clearInterval(poll); poll = null }
  if (on) poll = setInterval(refresh, 4000)
}, { immediate: true })
async function refresh() {
  try {
    const x = await get<TManual>(url)
    if (!m.value) return
    m.value.files = { ...m.value.files, ...x.files }
    const pages = d.steps.some(s => s.media?.kind === 'pdf') && !x.steps.some(s => s.media?.kind === 'pdf')
    if (pages && state.value === 'saved' && !saving) take(x)
  } catch { /* asked again next time */ }
}
const leave = (e: BeforeUnloadEvent) => { if (state.value !== 'saved') e.preventDefault() }
onMounted(() => window.addEventListener('beforeunload', leave))
onBeforeUnmount(() => { window.removeEventListener('beforeunload', leave); if (poll) clearInterval(poll); if (state.value === 'dirty') void save() })

// ---- the steps
const blank = (): TStep => ({ id: 0, title: '', body: '', points: [], timer: 0, media: null })
function addPoint() { if (step.value) (step.value.points ??= []).push('') }
function addStep() { d.steps.splice(cur.value + 1, 0, blank()); cur.value = Math.min(cur.value + 1, d.steps.length - 1) }
function move(i: number, to: number) {
  if (to < 0 || to >= d.steps.length) return
  const [s] = d.steps.splice(i, 1); d.steps.splice(to, 0, s); cur.value = to
}
function dup(i: number) { d.steps.splice(i + 1, 0, { ...own(d.steps[i]), id: 0 }); cur.value = i + 1 }
function drop(i: number) {
  const s = d.steps[i]
  if (s.id) deleted.add(s.id)
  d.steps.splice(i, 1)
  if (!d.steps.length) d.steps.push(blank())
  cur.value = Math.min(cur.value, d.steps.length - 1)
}
let dragFrom = -1
const onDrop = (i: number) => { if (dragFrom >= 0 && dragFrom !== i) move(dragFrom, i); dragFrom = -1 }
const thumb = (s: TStep) => s.media && s.media.kind !== 'pdf' && m.value?.files[s.media.file]?.state === 'ready' ? fileUrl(s.media.file, s.media.kind === 'video') : ''
const fileOf = (s: TStep | null) => (s?.media && m.value?.files[s.media.file]) || null
// the step being shown as the editor has it now: the same object, or the one
// with its id after the draft was read again (a step deleted: none). An
// upload goes to the step it was chosen on, wherever the editor is when it
// ends (review 5b80f72 F09a-2)
const stepNow = (s: TStep) => d.steps.includes(s) ? s : (s.id ? d.steps.find(x => x.id === s.id) : undefined)
// a pair half chosen stays with its step while another step is shown
const halfPairs = new WeakMap<TStep, { right: number; wrong: number }>()
watch(cur, () => { pairing.value = (step.value && halfPairs.get(step.value)) || null })

// ---- the right and wrong pictures (§5.2): both are chosen before the step shows them
const pairing = ref<{ right: number; wrong: number } | null>(null)
async function sendPair(e: Event, side: 'right' | 'wrong') {
  const el = e.target as HTMLInputElement, f = el.files?.[0]
  el.value = ''
  if (!f || !step.value || readonly.value) return
  if (kindOf(f) !== 'image') { error.value = t('trn.e.type'); return }
  const why = refuse(f)
  if (why) { error.value = why; return }
  error.value = ''; sending.value = f.name
  const chosen = step.value, before = pairing.value ? { ...pairing.value } : null
  try {
    const up = await uploadFile(bid, props.id, f)
    m.value!.files = { ...m.value!.files, [up.file.id]: up.file }
    const target = stepNow(chosen)
    if (!target) return // the step was deleted meanwhile
    const shown = step.value === target
    const md = target.media
    const p = (shown ? pairing.value : halfPairs.get(target) ?? before) ?? (md?.kind === 'pair' ? { right: md.file, wrong: md.wrong ?? 0 } : { right: 0, wrong: 0 })
    p[side] = up.file.id
    if (p.right && p.wrong) {
      target.media = { file: p.right, kind: 'pair', wrong: p.wrong }
      halfPairs.delete(target)
      if (shown) pairing.value = null
    } else {
      halfPairs.set(target, p)
      if (shown) pairing.value = p
    }
  } catch (er) { error.value = errText(er) } finally { sending.value = '' }
}
function startPair() {
  const md = step.value?.media
  pairing.value = { right: md && (md.kind === 'image' || md.kind === 'gif') ? md.file : 0, wrong: 0 }
  if (step.value) halfPairs.set(step.value, pairing.value)
}
function cancelPair() { if (step.value) halfPairs.delete(step.value); pairing.value = null }

// ---- a long video cut into steps (§5.3): a step plays a part of it
const edVideo = ref<HTMLVideoElement | null>(null)
const partOf = (s: TStep | null) => {
  const md = s?.media, f = fileOf(s)
  if (!md || md.kind !== 'video' || (!md.from && !md.to)) return null
  return { from: (md.from ?? 0) / 1000, to: md.to ? md.to / 1000 : (f?.seconds ?? 0) }
}
function seekPart() { const p = partOf(step.value); if (edVideo.value && p) edVideo.value.currentTime = p.from }
function split() {
  const s = step.value, v = edVideo.value, f = fileOf(s)
  if (!s?.media || s.media.kind !== 'video' || !v || !f?.seconds || readonly.value) return
  const at = Math.round(v.currentTime * 10) * 100
  const from = s.media.from ?? 0, to = s.media.to || f.seconds * 1000
  if (at - from < 1000 || to - at < 1000) { error.value = t('trn.clip.too_near'); return }
  error.value = ''
  const next: TStep = { ...blank(), media: { file: s.media.file, kind: 'video', from: at, to: s.media.to ?? 0 } }
  s.media = { ...s.media, to: at }
  d.steps.splice(cur.value + 1, 0, next)
  cur.value++
}

// ---- the ingredient table (§5.2)
function addTable() { if (step.value) step.value.table = { cols: [t('trn.tbl.qty_ph')], rows: [0, 1, 2].map(() => ({ name: '', qty: [''] })) } }
function addCol(tb: TTable) { if (tb.cols.length < 6) { tb.cols.push(''); tb.rows.forEach(r => r.qty.push('')) } }
function dropCol(tb: TTable, i: number) { if (tb.cols.length > 1) { tb.cols.splice(i, 1); tb.rows.forEach(r => r.qty.splice(i, 1)) } }
async function fromSizes(tb: TTable) {
  const g = m.value?.goods[0]
  if (!g) return
  try {
    const it = await get<{ sizes: string[] }>(`${trainingBase(g.branch_id)}/items/${g.item_id}`)
    if (!it.sizes.length) return
    const old = tb.cols
    tb.rows.forEach(r => { r.qty = it.sizes.map(c => r.qty[old.indexOf(c)] ?? '') })
    tb.cols = [...it.sizes]
  } catch (e) { error.value = errText(e) }
}

// 从配方带出 (库存 Q20): the good's recipe as the table, a column a size; the
// recipe's signature kept, so a later change of the recipe is told
interface RecipeTable {
  item_id: number; cols: string[]; sig: string
  rows: { name: string; unit: string; only?: string; choice?: string; pct?: number; qty: (number | null)[] }[]
}
const recipeOf = (bid: number, item: number) => get<RecipeTable>(`${trainingBase(bid)}/items/${item}/recipe`)
const amount = (q: number, unit: string) => `${Number((q / 1000).toFixed(3))} ${unitLabel(unit)}`
async function fromRecipe(tb: TTable) {
  const ref = tb.recipe ? m.value?.goods.find(g => g.item_id === tb.recipe!.item_id) : null
  const g = ref ?? m.value?.goods[0]
  if (!g) return
  try {
    const r = await recipeOf(g.branch_id, g.item_id)
    tb.cols = r.cols.length ? [...r.cols] : [t('trn.tbl.qty_ph')]
    tb.rows = r.rows.map(x => {
      const name = (x.choice ? `${x.choice}：` : '') + x.name + (x.only ? `（${t('trn.tbl.only.' + x.only)}）` : '')
      const qty = tb.cols.map((_, j) => x.pct != null ? `${x.pct > 0 ? '+' : ''}${x.pct}%`
        : x.qty[j] == null ? '' : (x.choice ? '+' : '') + amount(x.qty[j]!, x.unit))
      return { name: name.slice(0, 30), qty }
    })
    tb.recipe = { item_id: r.item_id, sig: r.sig }
    recipeChanged.value = false
  } catch (e) { error.value = e instanceof ApiError && e.code === 'RECIPE_NONE' ? t('trn.tbl.recipe_none') : errText(e) }
}
// the step's table taken from a recipe that changed since
const recipeChanged = ref(false)
watch(() => step.value?.table?.recipe, async rf => {
  recipeChanged.value = false
  const g = rf ? m.value?.goods.find(x => x.item_id === rf.item_id) : null
  if (!rf || !g) return
  try { recipeChanged.value = (await recipeOf(g.branch_id, g.item_id)).sig !== rf.sig } catch { /* no recipe now: nothing to say */ }
}, { immediate: true })

// the step's timer as minutes and seconds
const mins = computed({ get: () => Math.floor((step.value?.timer ?? 0) / 60), set: v => { if (step.value) step.value.timer = Math.min(14400, Math.max(0, Math.floor(+v || 0)) * 60 + secs.value) } })
const secs = computed({ get: () => (step.value?.timer ?? 0) % 60, set: v => { if (step.value) step.value.timer = Math.min(14400, mins.value * 60 + Math.min(59, Math.max(0, Math.floor(+v || 0)))) } })

// ---- files: a picture or a video for the step; a PDF is a step of its own
async function send(files: FileList | File[] | null, want: 'media' | 'pdf') {
  const f = files?.[0]
  if (!f || !m.value || readonly.value) return
  const why = refuse(f)
  if (why) { error.value = why; return }
  const k = kindOf(f)
  if (want === 'media' && k === 'pdf') return send([f], 'pdf')
  error.value = ''; sending.value = f.name
  const chosen = step.value
  try {
    if (!await save()) return // not saved: the draft and the error stay
    if (k === 'pdf') {
      const after = d.steps[cur.value]?.id ?? 0
      const up = await uploadFile(bid, props.id, f, after)
      if (up.manual) { take(up.manual); cur.value = Math.max(0, up.manual.steps.findIndex(s => s.media?.file === up.file.id)) }
    } else {
      const up = await uploadFile(bid, props.id, f)
      m.value!.files = { ...m.value!.files, [up.file.id]: up.file }
      const target = chosen && stepNow(chosen)
      if (target) target.media = { file: up.file.id, kind: up.file.kind as 'image' }
    }
  } catch (e) { error.value = errText(e) } finally { sending.value = '' }
}
const pickFile = (e: Event, want: 'media' | 'pdf') => { const el = e.target as HTMLInputElement; void send(el.files ? [...el.files] : null, want); el.value = '' }
const dropFile = (e: DragEvent) => { void send(e.dataTransfer?.files ? [...e.dataTransfer.files] : null, 'media') }

// ---- who may read it, where it applies (§6.3, §10)
const ruleKey = (r: { target: string; ref?: string }) => `${r.target}:${r.ref ?? ''}`
const picked = computed(() => new Set(d.rules.filter(r => !r.must).map(ruleKey)))
function toggleRule(x: TTarget) {
  const k = ruleKey(x)
  const i = d.rules.findIndex(r => !r.must && ruleKey(r) === k)
  if (i >= 0) d.rules.splice(i, 1)
  else d.rules.push({ target: x.target, ref: x.ref })
}
const targetName = (x: TTarget) => x.target === 'role' ? t('role.' + x.ref) : x.name || t('trn.post.' + x.ref)
const groups = computed(() => (['post', 'role', 'user'] as const).map(g => ({ g, list: (lib.value?.targets ?? []).filter(x => x.target === g) })).filter(x => x.list.length))
const stores = computed(() => lib.value?.stores ?? [])
function toggleStore(id: number) {
  const i = d.branches.indexOf(id)
  if (i >= 0) d.branches.splice(i, 1); else d.branches.push(id)
}

// ---- who must learn it, by when (§6.3): a post, a back-office role, a
// person, everyone, or the staff who join from now on
const mustKinds = ['post', 'role', 'user', 'all', 'new_hire'] as const
const musts = computed(() => d.rules.filter(r => r.must))
const refsOf = (kind: string) => (lib.value?.targets ?? []).filter(x => x.target === kind)
const needsRef = (kind: string) => kind === 'post' || kind === 'role' || kind === 'user'
const goodDays = (n: unknown) => Number.isInteger(n) && (n as number) >= 1 && (n as number) <= 365
function dueOf(r: TRule): 'days' | 'date' | 'none' { return r.due_date ? 'date' : r.due_days !== undefined && r.due_days !== null ? 'days' : 'none' }
function addMust() {
  const kind = refsOf('post').length ? 'post' : 'all'
  d.rules.push({ target: kind, ref: needsRef(kind) ? refsOf(kind)[0].ref : undefined, must: true, due_days: 7 })
}
function setKind(r: TRule, kind: string) {
  r.target = kind
  r.ref = needsRef(kind) ? refsOf(kind)[0]?.ref ?? '' : undefined
  if (kind === 'new_hire' && dueOf(r) !== 'days') setDue(r, 'days')
}
function setDue(r: TRule, k: string) {
  const day = new Date(Date.now() + 7 * 864e5)
  r.due_days = k === 'days' ? 7 : undefined
  r.due_date = k === 'date' ? `${day.getFullYear()}-${String(day.getMonth() + 1).padStart(2, '0')}-${String(day.getDate()).padStart(2, '0')}` : undefined
}
function dropMust(r: TRule) { const i = d.rules.indexOf(r); if (i >= 0) d.rules.splice(i, 1) }
const today = computed(() => { const x = new Date(); return `${x.getFullYear()}-${String(x.getMonth() + 1).padStart(2, '0')}-${String(x.getDate()).padStart(2, '0')}` })

// ---- the quiz (§6.6): one answer, several, or yes or no; a picture may go with a question
const onQuiz = ref(false)
watch(cur, () => { onQuiz.value = false })
const QMAX = 20, OMAX = 6
const blankQ = (): TQuestion => ({ id: 0, kind: 'one', text: '', options: ['', ''], answer: [] })
function addQuiz() { d.quiz = { pass: 80, questions: [blankQ()] }; onQuiz.value = true }
function dropQuiz() { if (confirm(t('trn.q.ed.drop_ask'))) { d.quiz = null; onQuiz.value = false } }
function addQ() { if (d.quiz && d.quiz.questions.length < QMAX) d.quiz.questions.push(blankQ()) }
function moveQ(i: number, to: number) {
  const qs = d.quiz?.questions
  if (!qs || to < 0 || to >= qs.length) return
  const [x] = qs.splice(i, 1); qs.splice(to, 0, x)
}
function setQKind(q: TQuestion, k: QKind) {
  q.kind = k
  if (k === 'yesno') q.answer = q.answer.filter(a => a < 2).slice(0, 1)
  else { if ((q.options?.length ?? 0) < 2) q.options = [...(q.options ?? []), '', ''].slice(0, Math.max(2, q.options?.length ?? 0)); if (k === 'one') q.answer = q.answer.slice(0, 1) }
}
function markRight(q: TQuestion, i: number) {
  if (q.kind === 'many') q.answer = q.answer.includes(i) ? q.answer.filter(a => a !== i) : [...q.answer, i].sort((a, b) => a - b)
  else q.answer = [i]
}
function dropOption(q: TQuestion, i: number) {
  q.options!.splice(i, 1)
  q.answer = q.answer.filter(a => a !== i).map(a => a > i ? a - 1 : a)
}
async function sendQPic(e: Event, q: TQuestion) {
  const el = e.target as HTMLInputElement, f = el.files?.[0]
  el.value = ''
  if (!f || readonly.value) return
  if (kindOf(f) !== 'image') { error.value = t('trn.e.type'); return }
  const why = refuse(f)
  if (why) { error.value = why; return }
  error.value = ''; sending.value = f.name
  try {
    const up = await uploadFile(bid, props.id, f)
    m.value!.files = { ...m.value!.files, [up.file.id]: up.file }
    q.picture = up.file.id
  } catch (er) { error.value = errText(er) } finally { sending.value = '' }
}

// ---- the writing help (§14): steps from words pasted or a PDF of the
// manual, five questions from its steps. What comes back is a draft: it goes
// into the editor like steps written by hand, to be checked before publishing.
const ai = reactive({ open: false, from: 'text' as 'text' | 'pdf', text: '', pdf: 0, busy: false, error: '', got: null as TStep[] | null })
function openAI() { Object.assign(ai, { open: true, from: 'text', text: '', pdf: 0, busy: false, error: '', got: null }) }
// the asks left today, as the server counts them (a failed one counts too)
async function aiRefresh() { try { const x = await get<TManual>(url); if (m.value) m.value.ai = x.ai } catch { /* asked again next time */ } }
const aiReady = computed(() => ai.from === 'text' ? [...ai.text.trim()].length >= 20 : !!ai.pdf)
async function draftSteps() {
  ai.busy = true; ai.error = ''; ai.got = null
  try { ai.got = (await post<{ steps: TStep[] }>(`${url}/ai/steps`, ai.from === 'pdf' ? { pdf: ai.pdf } : { text: ai.text })).steps }
  catch (e) { ai.error = errText(e) } finally { ai.busy = false; void aiRefresh() }
}
const emptyStep = (s: TStep) => !s.title.trim() && !s.body?.trim() && !s.points?.some(p => p.trim()) && !s.media && !s.table
function addDrafted() {
  const got = (ai.got ?? []).map(s => own({ ...blank(), ...s, id: 0 }))
  // a manual with only its first empty step takes the drafts in its place
  if (d.steps.length === 1 && emptyStep(d.steps[0])) { if (d.steps[0].id) deleted.add(d.steps[0].id); d.steps.splice(0, 1) }
  const add = got.slice(0, LIMITS.steps - d.steps.length), at = d.steps.length
  d.steps.push(...add)
  cur.value = Math.min(at, d.steps.length - 1); onQuiz.value = false
  ai.open = false
  note.value = t('trn.ai.added', { n: add.length })
}
const aiQuizBusy = ref(false)
async function draftQuiz() {
  aiQuizBusy.value = true; error.value = ''
  try {
    // the questions are written from the steps as saved
    await save()
    if (state.value !== 'saved') return
    const qs = (await post<{ questions: TQuestion[] }>(`${url}/ai/quiz`)).questions
      .map(q => ({ ...q, id: 0, options: q.kind === 'yesno' ? [] : [...(q.options ?? [])], answer: [...q.answer] }))
    if (!d.quiz) d.quiz = { pass: 80, questions: [] }
    // a quiz just begun has one empty question: the drafts take its place
    const first = d.quiz.questions[0]
    if (d.quiz.questions.length === 1 && !first.text.trim() && !(first.options ?? []).some(o => o.trim())) d.quiz.questions.splice(0, 1)
    const room = QMAX - d.quiz.questions.length
    d.quiz.questions.push(...qs.slice(0, room))
    onQuiz.value = true
    note.value = qs.length > room ? t('trn.ai.quiz_full') : t('trn.ai.quiz_got', { n: qs.length })
  } catch (e) { error.value = errText(e) } finally { aiQuizBusy.value = false; void aiRefresh() }
}

// ---- asking the person in charge now and then whether it is still right (§5.5)
const reviewChoices = [null, 3, 6, 12] as const
const reviewHidden = ref(false)
async function stillRight() {
  // what was written and not saved yet is saved first: the answer is the
  // server's copy (review 5b80f72 F09a-3)
  if (!await save()) return
  busy.value = true; error.value = ''
  try { take(await post<TManual>(`${url}/reviewed`)); note.value = t('trn.rv.ok') } catch (e) { error.value = errText(e) } finally { busy.value = false }
}

// ---- the versions (§6.8): each publish, small or important; one put back in the draft
const versions = reactive<{ open: boolean; list: TVersion[] | null }>({ open: false, list: null })
async function openVersions() {
  Object.assign(versions, { open: true, list: null })
  try { versions.list = (await get<{ versions: TVersion[] }>(`${url}/versions`)).versions } catch (e) { versions.open = false; error.value = errText(e) }
}
async function putBack(v: TVersion) {
  if (!confirm(t('trn.ver.ask', { v: v.version }))) return
  busy.value = true; error.value = ''
  try {
    if (!await save()) return
    take(await post<TManual>(`${url}/versions/${v.version}/restore`))
    versions.open = false; cur.value = 0
    note.value = t('trn.ver.back', { v: v.version })
  } catch (e) { error.value = errText(e) } finally { busy.value = false }
}
const vday = (iso: string) => new Date(iso).toLocaleDateString(intlTag(), { year: 'numeric', month: 'short', day: 'numeric' })

// ---- publishing and the rest
const busy = ref(false)
// a manual on goods published for the first time is a must for those who
// make them, within a week, unless the owner says no here (Q7)
const asking = ref(false), autoMust = ref(true)
const offerAuto = computed(() => !!m.value && m.value.version === 0 && m.value.goods.length > 0 && !d.rules.some(r => r.must))
// changing a published manual: a small change, or an important update that
// those who learned it read again (§6.8, Q13)
const offerMajor = computed(() => !!m.value && m.value.version > 0 && m.value.status !== 'off' && (m.value.draft_changed || state.value !== 'saved'))
const pub = reactive({ major: false, note: '', resign: false })
async function publish(answered = false) {
  if (!d.title.trim()) { error.value = t('trn.e.title'); return }
  if (!d.steps.length) { error.value = t('trn.e.no_steps'); return }
  if ((offerAuto.value || offerMajor.value) && !answered) {
    autoMust.value = true; Object.assign(pub, { major: false, note: '', resign: false }); asking.value = true; return
  }
  if (offerMajor.value && pub.major && !pub.note.trim()) { error.value = ''; pubError.value = t('trn.up.need_note'); return }
  asking.value = false; pubError.value = ''
  const body = { ...(offerAuto.value ? { auto_must: autoMust.value } : {}),
    ...(offerMajor.value && pub.major ? { major: true, note: pub.note.trim(), resign: d.signoff && pub.resign } : {}) }
  busy.value = true; error.value = ''; note.value = ''
  try {
    await save()
    if (state.value !== 'saved') return
    take(await post<TManual>(`${url}/publish`, body))
    note.value = 'major' in body ? t('trn.up.sent') : t('trn.ed.published_ok')
  } catch (e) { error.value = errText(e) } finally { busy.value = false }
}
async function act(path: string, ask?: string) {
  if (ask && !confirm(ask)) return
  busy.value = true; error.value = ''
  try {
    if (!await save() && path !== 'delete') return
    if (path === 'delete') { await del(url); router.push('/merchant/training'); return }
    const x = await post<TManual>(`${url}/${path}`)
    if (path === 'copy') { router.push(`/merchant/training/edit/${x.id}`); return }
    take(x)
  } catch (e) { error.value = errText(e) } finally { busy.value = false }
}
const pubError = ref('')
const longBody = computed(() => (step.value?.body?.length ?? 0) > LIMITS.longBody)
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page tre" data-testid="manual-editor" :data-id="id">
    <div class="ox-head">
      <div class="tre-head">
        <router-link to="/merchant/training" class="small">‹ {{ t('trn.tab.lib') }}</router-link>
        <input v-model="d.title" class="tre-title" maxlength="60" :placeholder="t('trn.f.title_ph')" :disabled="readonly" data-testid="ed-title" />
        <div class="small muted row" style="gap: 8px">
          <span v-if="m" class="ox-pill" :class="m.status === 'published' ? 'ok' : m.status === 'off' ? '' : 'warn'" data-testid="ed-status">{{ t('trn.st.' + m.status) }}</span>
          <span v-if="m?.draft_changed && m.status !== 'draft'" class="ox-tag gold">{{ t('trn.changed') }}</span>
          <span data-testid="ed-saved" :data-state="state">{{ state === 'saving' ? t('trn.ed.saving') : state === 'saved' ? t('trn.ed.saved') : '' }}</span>
        </div>
      </div>
      <div v-if="m" class="ox-acts">
        <LangsButton v-if="m.version > 0" :base="`/merchant/branches/${m.branch_id}`" :scope="`training/${m.id}`" :name="m.title" />
        <router-link class="btn" :to="`/merchant/training/preview/${id}`" data-act="preview">{{ t('trn.op.preview') }}</router-link>
        <button v-if="m.version > 0" class="btn" data-act="versions" @click="openVersions">{{ t('trn.ver.title') }}</button>
        <template v-if="!readonly">
          <button v-if="m.status === 'published'" class="btn" :disabled="busy" data-act="off" @click="act('off', t('trn.confirm_off'))">{{ t('trn.op.off') }}</button>
          <button v-else class="btn danger" :disabled="busy" data-act="delete" @click="act('delete', t('trn.confirm_delete'))">{{ t('trn.op.delete') }}</button>
          <button class="btn" :disabled="busy" data-act="copy" @click="act('copy')">{{ t('trn.op.copy') }}</button>
          <button class="btn primary" :disabled="busy || processing || (m.status === 'published' && !m.draft_changed && state === 'saved')" data-testid="ed-publish" @click="publish()">
            {{ m.version > 0 && m.status !== 'off' ? t('trn.ed.publish_again') : t('trn.ed.publish') }}</button>
        </template>
      </div>
    </div>
    <div v-if="note" class="banner ok" data-testid="ed-note">{{ note }}</div>
    <div v-if="error" class="banner bad" data-testid="ed-error">{{ error }}</div>
    <div v-if="readonly && m?.editable === false" class="banner info">{{ t('trn.ed.readonly') }}</div>
    <div v-if="m?.review_late && !reviewHidden && !readonly" class="banner warn row tre-review" data-testid="ed-review-late">
      <span class="grow">{{ t('trn.rv.late', { day: m.review_due ?? '' }) }}</span>
      <button class="btn small" :disabled="busy" data-act="still-right" @click="stillRight">{{ t('trn.rv.still') }}</button>
      <button class="btn small link" data-act="will-change" @click="reviewHidden = true">{{ t('trn.rv.change') }}</button>
    </div>
    <div v-if="sending" class="banner info" data-testid="ed-sending">{{ t('trn.uploading', { name: sending }) }}</div>

    <div v-if="m" class="tre-body">
      <nav class="ox-panel tre-steps" data-testid="ed-steps">
        <div class="ox-panel-h"><h2>{{ t('trn.ed.steps') }} <span class="n">{{ d.steps.length }}</span></h2></div>
        <ol class="tre-list">
          <li v-for="(s, i) in d.steps" :key="s.id || 'n' + i" :class="{ on: i === cur && !onQuiz }" :draggable="!readonly" :data-step="i + 1"
            @click="cur = i; onQuiz = false" @dragstart="dragFrom = i" @dragover.prevent @drop.prevent="onDrop(i)">
            <span class="n">{{ i + 1 }}</span>
            <span class="tre-thumb"><img v-if="thumb(s)" :src="thumb(s)" alt="" loading="lazy" /><i v-else-if="s.media" class="busy"></i></span>
            <span class="grow nm">{{ s.title || (s.media?.kind === 'pdf' ? t('trn.ed.processing_pdf') : t('trn.ed.untitled')) }}</span>
          </li>
        </ol>
        <button v-if="d.quiz" type="button" class="tre-quiz-entry" :class="{ on: onQuiz }" data-testid="ed-quiz-entry" @click="onQuiz = true">
          <span class="n">✎</span><span class="grow nm">{{ t('trn.q.title') }}</span><span class="small muted">{{ t('trn.q.n', { n: d.quiz.questions.length }) }}</span></button>
        <div v-if="!readonly" class="tre-add">
          <button class="btn small" :disabled="d.steps.length >= LIMITS.steps" data-act="add-step" @click="addStep">＋ {{ t('trn.ed.add_step') }}</button>
          <label class="btn small" data-act="add-doc">＋ {{ t('trn.ed.add_doc') }}<input type="file" hidden accept="application/pdf" @change="pickFile($event, 'pdf')" /></label>
          <button v-if="!d.quiz" class="btn small" data-act="add-quiz" @click="addQuiz">＋ {{ t('trn.q.add') }}</button>
          <template v-if="m.ai?.on">
            <button class="btn small tre-ai" data-act="ai-steps" @click="openAI">✨ {{ t('trn.ai.steps') }}</button>
            <button v-if="!d.quiz" class="btn small tre-ai" :disabled="aiQuizBusy" data-act="ai-quiz" @click="draftQuiz">✨ {{ aiQuizBusy ? t('trn.ai.working') : t('trn.ai.quiz_add') }}</button>
          </template>
        </div>
      </nav>

      <section v-if="onQuiz && d.quiz" class="ox-panel tre-step tre-quiz" data-testid="ed-quiz">
        <fieldset :disabled="readonly" class="stack">
          <div class="row between">
            <b>{{ t('trn.q.title') }}</b>
            <button v-if="!readonly" class="btn small link" style="color: var(--bad)" data-act="drop-quiz" @click="dropQuiz">{{ t('trn.q.ed.drop') }}</button>
          </div>
          <p class="small muted" style="margin: 0">{{ t('trn.q.ed.hint', { pass: d.quiz.pass }) }}</p>
          <label class="row tre-pass">{{ t('trn.q.ed.pass') }}
            <input v-model.number="d.quiz.pass" type="number" min="50" max="100" step="5" data-testid="ed-quiz-pass" />%</label>
          <div v-for="(q, qi) in d.quiz.questions" :key="q.id || 'n' + qi" class="tre-q" data-testid="ed-question" :data-q="qi + 1">
            <div class="row between">
              <b>{{ t('trn.q.n_th', { n: qi + 1 }) }}</b>
              <span class="row" style="gap: 6px">
                <select :value="q.kind" data-f="kind" @change="setQKind(q, ($event.target as HTMLSelectElement).value as QKind)">
                  <option v-for="k in (['one', 'many', 'yesno'] as const)" :key="k" :value="k">{{ t('trn.q.k.' + k) }}</option></select>
                <span v-if="!readonly" class="ox-ops">
                  <button class="op" :disabled="qi === 0" :title="t('trn.ed.up')" @click="moveQ(qi, qi - 1)">↑</button>
                  <button class="op" :disabled="qi === d.quiz.questions.length - 1" :title="t('trn.ed.down')" @click="moveQ(qi, qi + 1)">↓</button>
                  <button class="op bad" data-act="drop-q" @click="d.quiz.questions.splice(qi, 1)">{{ t('trn.ed.remove_media') }}</button></span>
              </span>
            </div>
            <textarea v-model="q.text" rows="2" maxlength="200" :placeholder="t('trn.q.ed.text_ph')" data-f="text"></textarea>
            <div class="row tre-qpic">
              <img v-if="q.picture" :src="fileUrl(q.picture)" alt="" />
              <label v-if="!readonly" class="btn small">{{ q.picture ? t('trn.ed.replace') : t('trn.q.ed.pic') }}<input type="file" hidden accept="image/jpeg,image/png,image/webp,image/gif" data-f="pic" @change="sendQPic($event, q)" /></label>
              <button v-if="q.picture && !readonly" class="btn small link" @click="q.picture = 0">{{ t('trn.ed.remove_media') }}</button>
            </div>
            <template v-if="q.kind === 'yesno'">
              <div class="row tre-yn">
                <label v-for="(yn, i) in ['yes', 'no']" :key="yn" class="row" :class="{ right: q.answer.includes(i) }">
                  <input type="radio" :name="'yn' + qi" :checked="q.answer.includes(i)" :data-f="yn" @change="markRight(q, i)" />{{ t('trn.q.' + yn) }}</label>
              </div>
              <p class="small muted" style="margin: 0">{{ t('trn.q.ed.pick_yn') }}</p>
            </template>
            <template v-else>
              <div v-for="(o, oi) in q.options" :key="oi" class="row tre-opt" :class="{ right: q.answer.includes(oi) }">
                <input :type="q.kind === 'many' ? 'checkbox' : 'radio'" :name="'q' + qi" :checked="q.answer.includes(oi)" :title="t('trn.q.ed.right')" data-f="right" @change="markRight(q, oi)" />
                <input v-model="q.options![oi]" class="grow" maxlength="80" :placeholder="t('trn.q.ed.opt_ph', { n: oi + 1 })" data-f="opt" />
                <button v-if="q.options!.length > 2" class="btn small link" :aria-label="t('trn.ed.remove_media')" @click="dropOption(q, oi)">×</button>
              </div>
              <div class="row" style="gap: 8px">
                <button v-if="(q.options?.length ?? 0) < OMAX" class="btn small tre-addpt" data-act="add-opt" @click="q.options!.push('')">＋ {{ t('trn.q.ed.add_opt') }}</button>
                <span class="small muted">{{ q.kind === 'many' ? t('trn.q.ed.pick_many') : t('trn.q.ed.pick_one') }}</span>
              </div>
            </template>
            <!-- told after it is answered in practice, and the step that tells it (docs/TRAINING_EXAM_DESIGN.md §5.2) -->
            <textarea v-model="q.explain" rows="2" maxlength="300" :placeholder="t('exm.ed.explain_ph')" :disabled="readonly" data-f="explain"></textarea>
            <label class="row small tre-qstep">{{ t('exm.ed.step') }}
              <select :value="q.step || 0" :disabled="readonly" data-f="step" @change="q.step = Number(($event.target as HTMLSelectElement).value) || undefined">
                <option :value="0">{{ t('exm.ed.no_step') }}</option>
                <template v-for="(s, si) in d.steps" :key="s.id || 'n' + si">
                  <option v-if="s.id" :value="s.id">{{ t('exm.step_n', { n: si + 1 }) }} {{ s.title }}</option></template>
              </select></label>
          </div>
          <div v-if="!readonly" class="row" style="gap: 8px">
            <button v-if="d.quiz.questions.length < QMAX" class="btn small tre-addpt" data-act="add-q" @click="addQ">＋ {{ t('trn.q.ed.add_q') }}</button>
            <button v-if="m.ai?.on && d.quiz.questions.length < QMAX" class="btn small tre-ai" :disabled="aiQuizBusy" data-act="ai-quiz" @click="draftQuiz">
              ✨ {{ aiQuizBusy ? t('trn.ai.working') : t('trn.ai.quiz') }}</button>
          </div>
        </fieldset>
      </section>

      <section v-else-if="step" class="ox-panel tre-step" data-testid="ed-step" :data-step="cur + 1">
        <fieldset :disabled="readonly" class="stack">
          <div class="row between">
            <b>{{ t('trn.ed.step_n', { n: cur + 1 }) }}</b>
            <span v-if="!readonly" class="ox-ops">
              <button class="op" :disabled="cur === 0" :title="t('trn.ed.up')" @click="move(cur, cur - 1)">↑</button>
              <button class="op" :disabled="cur === d.steps.length - 1" :title="t('trn.ed.down')" @click="move(cur, cur + 1)">↓</button>
              <button class="op" :disabled="d.steps.length >= LIMITS.steps" @click="dup(cur)">{{ t('trn.ed.dup') }}</button>
              <button class="op bad" data-act="drop-step" @click="drop(cur)">{{ t('trn.ed.remove') }}</button></span>
          </div>
          <div class="tre-media" :class="step.media?.kind" @dragover.prevent @drop.prevent="dropFile">
            <template v-if="step.media">
              <div v-if="step.media.kind === 'pdf' || fileOf(step)?.state === 'processing'" class="tre-wait" data-testid="ed-processing">
                <i class="busy"></i>{{ step.media.kind === 'video' ? t('trn.ed.processing_video') : t('trn.ed.processing_pdf') }}</div>
              <div v-else-if="fileOf(step)?.state === 'failed'" class="banner bad">{{ t('trn.ed.failed') }}</div>
              <template v-else-if="pairing"></template>
              <video v-else-if="step.media.kind === 'video'" :key="step.id + ':' + step.media.file" ref="edVideo" :src="fileUrl(step.media.file)" controls preload="metadata"
                :poster="fileOf(step)?.poster && !partOf(step) ? fileUrl(step.media.file, true) : undefined" @loadedmetadata="seekPart"></video>
              <StepPair v-else-if="step.media.kind === 'pair' && step.media.wrong" :right="step.media.file" :wrong="step.media.wrong" />
              <img v-else :src="fileUrl(step.media.file)" alt="" data-testid="ed-img" />
              <template v-if="step.media.kind === 'video' && fileOf(step)?.state === 'ready'">
                <div class="row tre-media-ops" data-testid="ed-clip">
                  <span class="small muted">{{ partOf(step) ? t('trn.clip.part', { a: clock(partOf(step)!.from), b: clock(partOf(step)!.to) }) : clock(fileOf(step)!.seconds ?? 0) }}</span>
                  <span class="grow"></span>
                  <button v-if="!readonly" class="btn small" data-act="split" @click="split">✂ {{ t('trn.clip.split') }}</button></div>
                <p class="small muted" style="margin: 0">{{ t('trn.clip.hint') }}</p>
              </template>
              <div v-if="step.media.kind !== 'pdf' && !pairing" class="row tre-media-ops">
                <span class="grow"></span>
                <button v-if="step.media.kind === 'image' || step.media.kind === 'gif'" class="btn small" data-act="make-pair" @click="startPair">{{ t('trn.pair.make') }}</button>
                <template v-if="step.media.kind === 'pair'">
                  <label class="btn small">{{ t('trn.pair.pick_right') }}<input type="file" hidden accept="image/jpeg,image/png,image/webp,image/gif" @change="sendPair($event, 'right')" /></label>
                  <label class="btn small">{{ t('trn.pair.pick_wrong') }}<input type="file" hidden accept="image/jpeg,image/png,image/webp,image/gif" @change="sendPair($event, 'wrong')" /></label>
                </template>
                <label v-else class="btn small">{{ t('trn.ed.replace') }}<input type="file" hidden accept="image/jpeg,image/png,image/webp,image/gif,video/mp4,video/quicktime,video/webm" @change="pickFile($event, 'media')" /></label>
                <button class="btn small" data-act="remove-media" @click="step.media = null">{{ t('trn.ed.remove_media') }}</button></div>
            </template>
            <div v-if="pairing" class="tre-pair" data-testid="ed-pairing">
              <span class="small muted">{{ t('trn.pair.hint') }}</span>
              <div class="tre-pair-slots">
                <label v-for="side in (['right', 'wrong'] as const)" :key="side" class="tre-slot" :class="side">
                  <img v-if="pairing[side]" :src="fileUrl(pairing[side])" alt="" />
                  <span v-else>＋ {{ t(side === 'right' ? 'trn.pair.pick_right' : 'trn.pair.pick_wrong') }}</span>
                  <b>{{ side === 'right' ? '✓ ' + t('trn.pair.right') : '✗ ' + t('trn.pair.wrong') }}</b>
                  <input type="file" hidden accept="image/jpeg,image/png,image/webp,image/gif" :data-testid="'ed-pair-' + side" @change="sendPair($event, side)" /></label>
              </div>
              <button class="btn small link" @click="cancelPair">{{ t('cancel') }}</button>
            </div>
            <div v-else-if="!step.media" class="tre-drop">
              <span class="muted small">{{ t('trn.ed.drop') }}</span>
              <div class="row">
                <label class="btn small" data-act="add-pic">{{ t('trn.ed.add_pic') }}<input type="file" hidden accept="image/jpeg,image/png,image/webp,image/gif" data-testid="ed-pic" @change="pickFile($event, 'media')" /></label>
                <label class="btn small" data-act="add-video">{{ t('trn.ed.add_video') }}<input type="file" hidden accept="video/mp4,video/quicktime,video/webm" data-testid="ed-video" @change="pickFile($event, 'media')" /></label>
                <button class="btn small" data-act="add-pair" @click="startPair">{{ t('trn.pair.add') }}</button>
              </div>
            </div>
          </div>
          <label class="stack"><span>{{ t('trn.ed.f_title') }}</span>
            <input v-model="step.title" :maxlength="LIMITS.stepTitle" :placeholder="t('trn.ed.f_title_ph')" data-testid="ed-step-title" /></label>
          <label class="stack"><span>{{ t('trn.ed.f_body') }}</span>
            <textarea v-model="step.body" rows="3" :maxlength="LIMITS.body" data-testid="ed-step-body"></textarea>
            <span v-if="longBody" class="small" style="color: var(--warn)">{{ t('trn.ed.long') }}</span></label>
          <div class="stack">
            <span>{{ t('trn.ed.f_points') }}</span>
            <div v-for="(p, i) in step.points" :key="i" class="row tre-point">
              <input v-model="step.points![i]" class="grow" :maxlength="LIMITS.point" :placeholder="t('trn.ed.point_ph')" data-testid="ed-point" />
              <button class="btn small link" :aria-label="t('trn.ed.remove_media')" @click="step.points!.splice(i, 1)">×</button></div>
            <button v-if="(step.points?.length ?? 0) < LIMITS.points" class="btn small tre-addpt" data-act="add-point" @click="addPoint">＋ {{ t('trn.ed.add_point') }}</button>
          </div>
          <div class="stack" data-testid="ed-table">
            <span>{{ t('trn.tbl.title') }}</span>
            <template v-if="step.table">
              <div v-if="recipeChanged" class="banner info row between" data-testid="ed-recipe-changed">
                <span>{{ t('trn.tbl.recipe_changed') }}</span>
                <button class="btn small" data-act="recipe-update" @click="fromRecipe(step.table)">{{ t('trn.tbl.recipe_update') }}</button></div>
              <div class="tre-tbl">
                <table>
                  <thead><tr><th>{{ t('trn.tbl.name') }}</th>
                    <th v-for="(c, ci) in step.table.cols" :key="ci"><span class="row">
                      <input v-model="step.table.cols[ci]" maxlength="20" :placeholder="t('trn.tbl.col_ph')" data-testid="ed-col" />
                      <button v-if="step.table.cols.length > 1" class="btn small link" :aria-label="t('trn.ed.remove_media')" @click="dropCol(step.table, ci)">×</button></span></th>
                    <th></th></tr></thead>
                  <tbody><tr v-for="(r, ri) in step.table.rows" :key="ri">
                    <td><input v-model="r.name" maxlength="30" :placeholder="t('trn.tbl.name_ph')" data-testid="ed-row-name" /></td>
                    <td v-for="(c, ci) in step.table.cols" :key="ci"><input v-model="r.qty[ci]" maxlength="20" :placeholder="t('trn.tbl.qty_ph')" data-testid="ed-row-qty" /></td>
                    <td><button class="btn small link" :aria-label="t('trn.ed.remove_media')" @click="step.table.rows.splice(ri, 1)">×</button></td></tr></tbody>
                </table>
              </div>
              <div class="row" style="gap: 6px; flex-wrap: wrap">
                <button class="btn small" :disabled="step.table.rows.length >= 30" data-act="add-row" @click="step.table.rows.push({ name: '', qty: step.table.cols.map(() => '') })">＋ {{ t('trn.tbl.add_row') }}</button>
                <button class="btn small" :disabled="step.table.cols.length >= 6" data-act="add-col" @click="addCol(step.table)">＋ {{ t('trn.tbl.add_col') }}</button>
                <button v-if="m?.goods.length" class="btn small" data-act="from-sizes" @click="fromSizes(step.table)">{{ t('trn.tbl.from_sizes') }}</button>
                <button v-if="m?.goods.length" class="btn small" data-act="from-recipe" @click="fromRecipe(step.table)">{{ t('trn.tbl.from_recipe') }}</button>
                <span class="grow"></span>
                <button class="btn small link" data-act="drop-table" @click="step.table = null">{{ t('trn.tbl.remove') }}</button>
              </div>
              <p class="small muted" style="margin: 0">{{ t('trn.tbl.hint') }}</p>
            </template>
            <button v-else class="btn small tre-addpt" data-act="add-table" @click="addTable">＋ {{ t('trn.tbl.add') }}</button>
          </div>
          <div class="stack">
            <span>{{ t('trn.ed.f_timer') }} <span class="small muted">{{ t('trn.ed.timer_hint') }}</span></span>
            <div class="row tre-timer">
              <input v-model.number="mins" type="number" min="0" max="240" data-testid="ed-timer-min" /><span>{{ t('trn.ed.min') }}</span>
              <input v-model.number="secs" type="number" min="0" max="59" data-testid="ed-timer-sec" /><span>{{ t('trn.ed.sec') }}</span></div>
          </div>
        </fieldset>
      </section>

      <aside class="tre-side">
        <div class="tre-phone" data-testid="ed-preview">
          <span class="small muted">{{ t('trn.ed.preview') }}</span>
          <div class="tre-screen">
            <div class="trd-bar"><i :style="{ width: d.steps.length ? ((cur + 1) / d.steps.length * 100) + '%' : '0' }"></i></div>
            <div v-if="step?.media?.kind === 'pair' && step.media.wrong" class="trd-media pair"><StepPair :right="step.media.file" :wrong="step.media.wrong" /></div>
            <div v-else-if="step?.media && thumb(step)" class="trd-media" :class="step.media.kind"><img :src="step.media.kind === 'video' ? thumb(step) : fileUrl(step.media.file)" alt="" /></div>
            <div v-if="step" class="trd-text">
              <h2>{{ step.title || t('trn.ed.untitled') }}</h2>
              <p v-if="step.body" class="trd-p">{{ step.body }}</p>
              <StepTable v-if="step.table" :table="step.table" />
              <ul v-if="step.points?.some(p => p.trim())" class="trd-points"><li v-for="(p, i) in step.points!.filter(p => p.trim())" :key="i">{{ p }}</li></ul>
              <span v-if="step.timer" class="btn small">⏱ {{ t('trn.r.timer', { time: clock(step.timer) }) }}</span>
            </div>
          </div>
        </div>

        <section class="ox-panel" data-testid="ed-settings">
          <div class="ox-panel-h"><h2>{{ t('trn.ed.settings') }}</h2></div>
          <fieldset :disabled="readonly" class="stack">
            <label class="stack"><span>{{ t('trn.f.category') }}</span>
              <select v-model="d.category_id" data-testid="ed-cat"><option :value="null">{{ t('trn.f.no_category') }}</option>
                <option v-for="c in lib?.categories ?? []" :key="c.id" :value="c.id">{{ c.name }}</option></select></label>
            <div class="stack" data-testid="ed-who">
              <span>{{ t('trn.col.who') }}</span>
              <label class="row"><input v-model="d.see_all" type="radio" :value="true" data-who="all" />{{ t('trn.ed.who_all') }}</label>
              <label class="row"><input v-model="d.see_all" type="radio" :value="false" data-who="some" />{{ t('trn.ed.who_some') }}</label>
              <template v-if="!d.see_all">
                <div v-for="g in groups" :key="g.g" class="tre-who">
                  <span class="small muted">{{ t('trn.ed.t.' + g.g) }}</span>
                  <div class="ox-chips">
                    <button v-for="x in g.list" :key="x.ref" type="button" :class="{ on: picked.has(x.target + ':' + x.ref) }" :data-rule="x.target + ':' + x.ref" @click="toggleRule(x)">{{ targetName(x) }}</button></div>
                </div>
                <p v-if="!picked.size" class="small" style="color: var(--warn)">{{ t('trn.ed.who_none') }}</p>
              </template>
              <p class="small muted">{{ t('trn.ed.who_hint') }}</p>
            </div>
            <div class="stack" data-testid="ed-must">
              <span>{{ t('trn.must.title') }}</span>
              <div v-for="(r, i) in musts" :key="i" class="tre-must" :data-must="r.target + ':' + (r.ref ?? '')">
                <div class="row">
                  <select :value="r.target" data-f="kind" @change="setKind(r, ($event.target as HTMLSelectElement).value)">
                    <option v-for="k in mustKinds" :key="k" :value="k" :disabled="needsRef(k) && !refsOf(k).length">{{ t('trn.must.t.' + k) }}</option></select>
                  <select v-if="needsRef(r.target)" v-model="r.ref" data-f="ref">
                    <option v-for="x in refsOf(r.target)" :key="x.ref" :value="x.ref">{{ targetName(x) }}</option></select>
                </div>
                <div class="row">
                  <select :value="dueOf(r)" data-f="due" @change="setDue(r, ($event.target as HTMLSelectElement).value)">
                    <option value="days">{{ t('trn.must.due_days') }}</option>
                    <template v-if="r.target !== 'new_hire'"><option value="date">{{ t('trn.must.due_date') }}</option>
                      <option value="none">{{ t('trn.must.due_none') }}</option></template></select>
                  <template v-if="dueOf(r) === 'days'"><input v-model.number="r.due_days" class="tre-days" type="number" min="1" max="365" data-f="days" />{{ t('trn.must.days_unit') }}</template>
                  <input v-else-if="dueOf(r) === 'date'" v-model="r.due_date" type="date" :min="today" data-f="date" />
                  <button type="button" class="btn small" data-act="remove-must" @click="dropMust(r)">{{ t('trn.must.remove') }}</button>
                </div>
              </div>
              <button type="button" class="btn small tre-addpt" data-act="add-must" :disabled="d.rules.length >= 50" @click="addMust">+ {{ t('trn.must.add') }}</button>
              <p class="small muted" style="margin: 0">{{ t('trn.must.hint') }}<template v-if="musts.some(r => r.target === 'new_hire')"> {{ t('trn.must.new_hint') }}</template></p>
            </div>
            <div class="stack" data-testid="ed-check">
              <span>{{ t('trn.so.title') }}</span>
              <label class="row" style="align-items: flex-start; gap: 8px"><input v-model="d.signoff" type="checkbox" data-testid="ed-signoff" />
                <span>{{ t('trn.so.ask') }}<br /><span class="small muted">{{ t('trn.so.ask_hint') }}</span></span></label>
            </div>
            <label class="stack"><span>{{ t('trn.rv.title') }}</span>
              <select v-model="d.review_months" data-testid="ed-review">
                <option v-for="x in reviewChoices" :key="x ?? 0" :value="x">{{ x ? t('trn.rv.every', { n: x }) : t('trn.rv.never') }}</option></select>
              <span v-if="m.review_due" class="small muted">{{ t('trn.rv.next', { day: m.review_due }) }}</span></label>
            <div v-if="stores.length > 1" class="stack" data-testid="ed-stores">
              <span>{{ t('trn.ed.stores') }}</span>
              <label class="row"><input v-model="d.all_branches" type="checkbox" />{{ t('trn.ed.all_stores') }}</label>
              <template v-if="!d.all_branches">
                <label v-for="s in stores" :key="s.id" class="row"><input type="checkbox" :checked="d.branches.includes(s.id)" @change="toggleStore(s.id)" />{{ s.name }}</label></template>
            </div>
            <div class="stack" data-testid="ed-goods">
              <span>{{ t('trn.ed.goods') }}</span>
              <div v-if="m.goods.length" class="ox-chips"><span v-for="g in m.goods" :key="g.item_id" class="ox-tag">{{ g.name }}</span></div>
              <p v-else class="small muted" style="margin: 0">{{ t('trn.ed.goods_none') }}</p>
            </div>
            <p class="small muted">{{ t('trn.ed.owner') }}：{{ m.owner_name }}</p>
          </fieldset>
        </section>
      </aside>
    </div>
  </div>
  <div v-if="asking" class="sheet-mask" @click.self="asking = false">
    <form class="sheet center" data-testid="publish-sheet" @submit.prevent="publish(true)">
      <div class="sheet-head"><h2>{{ t('trn.pub.title') }}</h2></div>
      <div class="sheet-body stack">
        <template v-if="offerAuto">
          <div class="ox-chips"><span v-for="g in m?.goods ?? []" :key="g.item_id" class="ox-tag">{{ g.name }}</span></div>
          <label class="row" style="align-items: flex-start; gap: 8px"><input v-model="autoMust" type="checkbox" data-testid="publish-auto" /><span>{{ t('trn.pub.auto') }}</span></label>
          <p class="small muted" style="margin: 0">{{ t('trn.pub.auto_hint') }}</p>
        </template>
        <template v-if="offerMajor">
          <label v-for="k in (['minor', 'major'] as const)" :key="k" class="tre-kind" :class="{ on: pub.major === (k === 'major') }" :data-kind="k">
            <input type="radio" name="pubkind" :checked="pub.major === (k === 'major')" @change="pub.major = k === 'major'" />
            <span><b>{{ t('trn.up.' + k) }}</b><br /><span class="small muted">{{ t('trn.up.' + k + '_hint') }}</span></span></label>
          <template v-if="pub.major">
            <label class="stack"><span>{{ t('trn.up.note') }}</span>
              <input v-model="pub.note" maxlength="100" :placeholder="t('trn.up.note_ph')" data-testid="publish-note" @input="pubError = ''" /></label>
            <label v-if="d.signoff" class="row" style="align-items: flex-start; gap: 8px"><input v-model="pub.resign" type="checkbox" data-testid="publish-resign" />
              <span>{{ t('trn.up.resign') }}</span></label>
          </template>
          <div v-if="pubError" class="banner bad small" data-testid="publish-error">{{ pubError }}</div>
        </template>
      </div>
      <div class="sheet-foot row" style="justify-content: flex-end; gap: 8px">
        <button type="button" class="btn" @click="asking = false">{{ t('cancel') }}</button>
        <button class="btn primary" data-testid="publish-go">{{ t('trn.ed.publish') }}</button>
      </div>
    </form>
  </div>
  <div v-if="ai.open && m?.ai" class="sheet-mask" @click.self="!ai.busy && (ai.open = false)">
    <div class="sheet center tre-aisheet" data-testid="ai-sheet">
      <div class="sheet-head"><h2>✨ {{ t('trn.ai.steps') }}</h2></div>
      <div class="sheet-body stack">
        <p class="small muted" style="margin: 0">{{ t('trn.ai.steps_sub') }}</p>
        <template v-if="!ai.got">
          <div class="ox-chips">
            <button type="button" :class="{ on: ai.from === 'text' }" data-from="text" @click="ai.from = 'text'">{{ t('trn.ai.from_text') }}</button>
            <button type="button" :class="{ on: ai.from === 'pdf' }" data-from="pdf" @click="ai.from = 'pdf'">{{ t('trn.ai.from_pdf') }}</button>
          </div>
          <template v-if="ai.from === 'text'">
            <textarea v-model="ai.text" rows="8" maxlength="8000" :placeholder="t('trn.ai.text_ph')" :disabled="ai.busy" data-testid="ai-text"></textarea>
            <span class="small muted">{{ t('trn.ai.count', { n: [...ai.text].length }) }}</span>
          </template>
          <template v-else>
            <div v-if="!m.ai.pdf" class="banner info small">{{ t('trn.ai.no_pdf_model') }}</div>
            <div v-else-if="!m.ai.pdfs.length" class="muted small">{{ t('trn.ai.no_pdfs') }}</div>
            <label v-for="f in m.ai.pdfs" :key="f.id" class="row tre-aipdf" :data-pdf="f.id">
              <input v-model="ai.pdf" type="radio" name="aipdf" :value="f.id" :disabled="f.big || !m.ai.pdf || ai.busy" />
              <span class="grow">📄 {{ f.name || 'PDF' }} <span class="small muted">{{ t('trn.ai.pdf_pages', { n: f.pages }) }} · {{ sizeText(f.size) }}</span>
                <span v-if="f.big" class="small tre-aibig">{{ t('trn.ai.pdf_big') }}</span></span>
            </label>
          </template>
          <div v-if="ai.busy" class="banner info small"><i class="busy"></i> {{ t('trn.ai.working') }}</div>
        </template>
        <template v-else>
          <b>{{ t('trn.ai.got', { n: ai.got.length }) }}</b>
          <ol class="tre-aigot" data-testid="ai-got">
            <li v-for="(s, i) in ai.got" :key="i"><b>{{ s.title }}</b><div v-if="s.body" class="small">{{ s.body }}</div>
              <div v-if="s.points?.length || s.timer || s.table" class="small muted">
                <span v-if="s.points?.length">{{ t('trn.ai.points', { n: s.points.length }) }} </span>
                <span v-if="s.timer">⏱ {{ t('trn.ai.timer', { time: clock(s.timer) }) }} </span>
                <span v-if="s.table">{{ t('trn.ai.table', { n: s.table.rows.length }) }}</span></div></li>
          </ol>
          <div class="banner warn small">{{ t('trn.ai.check') }}</div>
        </template>
        <div v-if="ai.error" class="banner bad small" data-testid="ai-error">{{ ai.error }}</div>
        <span class="small muted" data-testid="ai-left">{{ t('trn.ai.left', { n: m.ai.left }) }}</span>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn grow" :disabled="ai.busy" @click="ai.open = false">{{ t('trn.cancel') }}</button>
        <button v-if="!ai.got" class="btn primary grow" :disabled="ai.busy || !m.ai.left || !aiReady" data-testid="ai-go" @click="draftSteps">{{ t('trn.ai.go') }}</button>
        <button v-else class="btn primary grow" data-testid="ai-add" @click="addDrafted">{{ t('trn.ai.add') }}</button>
      </div>
    </div>
  </div>

  <div v-if="versions.open" class="sheet-mask" @click.self="versions.open = false">
    <div class="sheet center" data-testid="versions-sheet">
      <div class="sheet-head"><h2>{{ t('trn.ver.title') }}</h2></div>
      <div class="sheet-body stack">
        <p class="small muted" style="margin: 0">{{ t('trn.ver.sub') }}</p>
        <span v-if="!versions.list" class="muted">…</span>
        <div v-for="v in versions.list ?? []" :key="v.version" class="tre-ver" data-testid="version-row" :data-v="v.version">
          <div class="row" style="gap: 8px">
            <b>v{{ v.version }}</b>
            <span class="ox-tag" :class="v.major ? 'gold' : ''">{{ v.version === 1 ? t('trn.ver.first') : v.major ? t('trn.up.major') : t('trn.up.minor') }}</span>
            <span v-if="v.current" class="ox-pill ok">{{ t('trn.ver.current') }}</span>
            <span class="grow"></span>
            <span class="small muted">{{ vday(v.published_at) }} · {{ v.by }}</span>
          </div>
          <p v-if="v.note" class="tre-ver-note">“{{ v.note }}”</p>
          <p class="small muted" style="margin: 0">{{ t('trn.n_steps', { n: v.steps }) }}<template v-if="v.quiz"> · {{ t('trn.q.title') }}</template>
            <template v-if="v.version > 1 && v.changed.length"> · {{ t('trn.ver.changed', { list: v.changed.join(t('trn.ver.sep')) }) }}</template></p>
          <div class="row" style="gap: 6px; justify-content: flex-end">
            <router-link class="btn small" :to="`/merchant/training/preview/${id}?version=${v.version}`" data-act="see">{{ t('trn.op.preview') }}</router-link>
            <button v-if="!v.current && !readonly" class="btn small" :disabled="busy" data-act="put-back" @click="putBack(v)">{{ t('trn.ver.put_back') }}</button>
          </div>
        </div>
      </div>
      <div class="sheet-foot"><button class="btn block" @click="versions.open = false">{{ t('trn.r.back') }}</button></div>
    </div>
  </div>
  </div>
</template>

<style>
.tre .ox-head { align-items: flex-end; }
.tre-head { display: grid; gap: 4px; min-width: min(420px, 100%); flex: 1; }
.tre-title { font-size: 22px; font-weight: 700; border: 1px solid transparent; background: transparent; padding: 4px 6px; margin-inline-start: -6px; }
.tre-title:hover:not(:disabled), .tre-title:focus { border-color: var(--line); background: #fff; }
.tre-body { display: grid; grid-template-columns: 240px minmax(0, 1fr) 320px; gap: 14px; align-items: start; }
.tre-body > * { min-width: 0; }
.tre-steps { position: sticky; top: 12px; max-height: calc(100vh - 40px); overflow: auto; }
.tre-list { list-style: none; margin: 0 0 10px; padding: 0; display: grid; gap: 4px; }
.tre-list li { display: flex; align-items: center; gap: 8px; padding: 6px; border-radius: 8px; cursor: pointer; border: 1px solid transparent; }
.tre-list li:hover { background: #fbf4ea; } .tre-list li.on { background: var(--pink); border-color: var(--pink-line); }
.tre-list .n { width: 22px; text-align: center; color: var(--muted); font-variant-numeric: tabular-nums; flex: none; }
.tre-list .nm { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 13.5px; }
.tre-thumb { width: 44px; height: 33px; border-radius: 5px; background: #f1ebe3; overflow: hidden; flex: none; display: grid; place-items: center; }
.tre-thumb img { width: 100%; height: 100%; object-fit: cover; }
.tre .busy { width: 14px; height: 14px; border-radius: 50%; border: 2px solid #d9c9b4; border-top-color: var(--brand); animation: tre-spin 1s linear infinite; display: inline-block; }
@keyframes tre-spin { to { transform: rotate(360deg); } }
.tre-add { display: flex; flex-wrap: wrap; gap: 6px; }
.tre-step fieldset, .tre-side fieldset { border: 0; padding: 0; margin: 0; min-width: 0; }
.tre-media { border: 1.5px dashed var(--line); border-radius: 12px; padding: 10px; display: grid; gap: 8px; background: #fffaf3; }
.tre-media img, .tre-media video { width: 100%; max-height: 360px; object-fit: contain; border-radius: 8px; background: #111; }
.tre-media.page img { background: #f4f1ec; }
.tre-drop { display: grid; gap: 8px; place-items: center; padding: 18px 8px; }
.tre-wait { display: flex; gap: 10px; align-items: center; padding: 18px 8px; color: #6b5a4e; }
.tre-media-ops { gap: 8px; align-items: center; }
.tre-point { gap: 6px; } .tre-addpt { justify-self: start; }
.tre-pair { display: grid; gap: 8px; }
.tre-pair-slots { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.tre-slot { display: grid; place-items: center; gap: 6px; border: 2px dashed var(--line); border-radius: 10px; padding: 8px; min-height: 140px; cursor: pointer; background: #fff; text-align: center; }
.tre-slot.right { border-color: #9fd09c; } .tre-slot.wrong { border-color: #ec9d96; }
.tre-slot img { width: 100%; max-height: 180px; object-fit: contain; background: #fff; }
.tre-slot.right b { color: #2f7a2a; } .tre-slot.wrong b { color: #b3342a; }
.tre-tbl { overflow-x: auto; }
.tre-tbl table { border-collapse: collapse; width: 100%; }
.tre-tbl th, .tre-tbl td { padding: 3px; text-align: start; font-weight: 500; font-size: 13px; }
.tre-tbl input { width: 100%; min-width: 72px; }
.tre-timer { gap: 6px; align-items: center; } .tre-timer input { width: 80px; }
.tre-side { display: grid; gap: 14px; }
.tre-phone { display: grid; gap: 6px; }
.tre-screen { border: 8px solid #2f2622; border-radius: 26px; background: #fff; overflow: hidden; min-height: 360px; max-height: 560px; overflow-y: auto; display: grid; align-content: start; gap: 10px; padding-bottom: 14px; }
.tre-screen .trd-text h2 { font-size: 17px; }
.tre-who { display: grid; gap: 4px; }
.tre-quiz-entry { display: flex; align-items: center; gap: 8px; width: 100%; padding: 8px 6px; margin: 0 0 10px; border-radius: 8px; border: 1px dashed var(--line);
  background: #fffaf3; font: inherit; text-align: start; cursor: pointer; }
.tre-quiz-entry.on { background: var(--pink); border: 1px solid var(--pink-line); }
.tre-quiz-entry .n { width: 22px; text-align: center; color: var(--muted); }
.tre-pass { gap: 6px; align-items: center; } .tre-pass input { width: 72px; }
.tre-q { display: grid; gap: 8px; padding: 10px; border: 1px solid var(--line); border-radius: 10px; background: #fffaf3; }
.tre-q textarea { width: 100%; }
.tre-qpic { gap: 8px; align-items: center; } .tre-qpic img { height: 64px; max-width: 120px; object-fit: contain; border-radius: 6px; background: #fff; }
.tre-qstep { gap: 8px; align-items: center; } .tre-qstep select { flex: 1; min-width: 0; }
.tre-opt { gap: 6px; align-items: center; } .tre-opt.right input[type=text], .tre-opt.right input:not([type]) { border-color: #9fd09c; background: #f3faf1; }
.tre-yn { gap: 16px; } .tre-yn label { gap: 6px; align-items: center; } .tre-yn label.right { color: #2f7a2a; font-weight: 700; }
.tre-review { gap: 8px; align-items: center; }
.tre-kind { display: flex; gap: 10px; align-items: flex-start; padding: 10px; border: 1.5px solid var(--line); border-radius: 10px; cursor: pointer; }
.tre-kind.on { border-color: var(--brand); background: var(--pink, #fbeae3); } .tre-kind input { margin-top: 3px; }
.tre-ver { display: grid; gap: 4px; padding: 10px 0; border-bottom: 1px solid #f0e6d8; }
.tre-ver-note { margin: 0; font-weight: 600; }
.tre-must { display: grid; gap: 6px; padding: 8px; border: 1px solid var(--line); border-radius: 10px; background: #fffaf3; }
.tre-must .row { gap: 6px; align-items: center; flex-wrap: nowrap; }
.tre-must select { flex: 1 1 0; width: auto; min-width: 0; } .tre-must .tre-days { width: 64px; flex: none; } .tre-must .btn { flex: none; }
.tre-ai { border-color: #d8b25a; background: #fff8e6; }
.tre-aisheet { width: min(620px, 96vw); }
.tre-aisheet textarea { min-height: 160px; }
.tre-aipdf { gap: 8px; align-items: flex-start; padding: 8px 10px; border: 1px solid var(--line); border-radius: 10px; }
.tre-aipdf input { margin-top: 3px; } .tre-aibig { display: block; color: var(--bad); }
.tre-aigot { margin: 0; padding-inline-start: 22px; display: grid; gap: 8px; max-height: 340px; overflow: auto; }
@media (max-width: 1180px) { .tre-body { grid-template-columns: 220px minmax(0, 1fr); } .tre-side { grid-column: 1 / -1; grid-template-columns: minmax(0, 320px) minmax(0, 1fr); } }
@media (max-width: 760px) { .tre-body, .tre-side { grid-template-columns: minmax(0, 1fr); } .tre-steps { position: static; max-height: none; } }
</style>

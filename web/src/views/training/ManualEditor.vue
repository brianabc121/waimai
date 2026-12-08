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
import { t } from '../../i18n'
import { session } from '../../session'
import {
  clock, errText, fileUrl, kindOf, LIMITS, refuse, trainingBase, uploadFile,
  type TLibrary, type TManual, type TRule, type TStep, type TTarget,
} from '../../training'
import LangsButton from '../LangsButton.vue'
import '../../office.css'
import './reader.css'
import '../work/strings'
import '../../parcel'

const props = defineProps<{ id: number }>()
const router = useRouter()
const bid = session.branchId!
const base = trainingBase(bid)
const url = `${base}/manuals/${props.id}`

const m = ref<TManual | null>(null)
const lib = ref<TLibrary | null>(null)
interface Draft { title: string; category_id: number | null; steps: TStep[]; all_branches: boolean; branches: number[]; see_all: boolean; rules: TRule[]; owner_id: number | null }
const d = reactive<Draft>({ title: '', category_id: null, steps: [], all_branches: true, branches: [], see_all: true, rules: [], owner_id: null })
const cur = ref(0)
const error = ref(''), note = ref(''), sending = ref('')
const state = ref<'saved' | 'dirty' | 'saving'>('saved')
const step = computed<TStep | null>(() => d.steps[cur.value] ?? null)
const readonly = computed(() => !!m.value && (!m.value.editable || !!m.value.deleted_at))

// ---- loading and saving
const payload = () => ({ title: d.title, category_id: d.category_id, steps: d.steps, all_branches: d.all_branches, branches: d.branches,
  see_all: d.see_all, rules: d.rules.map(r => ({ target: r.target, ref: r.ref, must: r.must, due_days: r.due_days })), owner_id: d.owner_id })
let synced = ''
const deleted = new Set<number>()
function take(x: TManual) {
  m.value = x
  Object.assign(d, { title: x.title, category_id: x.category_id, steps: x.steps.map(s => ({ ...s, points: [...(s.points ?? [])] })),
    all_branches: x.all_branches, branches: [...x.branches], see_all: x.see_all, rules: [...x.rules], owner_id: x.owner_id })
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

async function save(): Promise<void> {
  if (timer) { clearTimeout(timer); timer = null }
  if (saving) { await saving; if (state.value !== 'dirty') return }
  if (!m.value || JSON.stringify(payload()) === synced) { state.value = 'saved'; return }
  saving = (async () => {
    state.value = 'saving'
    const sent = d.steps.slice(), body = payload(), json = JSON.stringify(body)
    try {
      const x = await put<TManual>(url, { ...body, rev: m.value!.rev })
      // new steps get their ids; what was typed meanwhile stays
      sent.forEach((s, i) => { if (!s.id && x.steps[i]) s.id = x.steps[i].id })
      m.value = x
      synced = JSON.stringify({ ...JSON.parse(json), steps: (JSON.parse(json).steps as TStep[]).map((s, i) => ({ ...s, id: s.id || x.steps[i]?.id })) })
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
}

// What was written here goes on top of the server's copy: the steps it has
// keep the words written here; a PDF step that became pages takes the pages.
async function rebase() {
  const x = await get<TManual>(url)
  const mine = new Map(d.steps.filter(s => s.id).map(s => [s.id, s]))
  const expected = d.steps.some(s => s.media?.kind === 'pdf')
  const steps = x.steps.filter(s => !deleted.has(s.id)).map(s => {
    const l = mine.get(s.id)
    if (!l) return { ...s, points: [...(s.points ?? [])] }
    return { ...s, title: l.title, body: l.body, points: [...(l.points ?? [])], timer: l.timer, media: l.media?.kind === 'pdf' ? s.media : l.media }
  })
  const fresh = d.steps.filter(s => !s.id)
  const keep = { title: d.title, category_id: d.category_id, all_branches: d.all_branches, branches: d.branches, see_all: d.see_all, rules: d.rules }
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
function dup(i: number) { const s = d.steps[i]; d.steps.splice(i + 1, 0, { ...s, id: 0, points: [...(s.points ?? [])] }); cur.value = i + 1 }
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
  try {
    await save()
    if (k === 'pdf') {
      const after = d.steps[cur.value]?.id ?? 0
      const up = await uploadFile(bid, props.id, f, after)
      if (up.manual) { take(up.manual); cur.value = Math.max(0, up.manual.steps.findIndex(s => s.media?.file === up.file.id)) }
    } else {
      const up = await uploadFile(bid, props.id, f)
      m.value.files = { ...m.value.files, [up.file.id]: up.file }
      if (step.value) step.value.media = { file: up.file.id, kind: up.file.kind as 'image' }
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

// ---- publishing and the rest
const busy = ref(false)
async function publish() {
  if (!d.title.trim()) { error.value = t('trn.e.title'); return }
  if (!d.steps.length) { error.value = t('trn.e.no_steps'); return }
  busy.value = true; error.value = ''; note.value = ''
  try {
    await save()
    if (state.value !== 'saved') return
    take(await post<TManual>(`${url}/publish`))
    note.value = t('trn.ed.published_ok')
  } catch (e) { error.value = errText(e) } finally { busy.value = false }
}
async function act(path: string, ask?: string) {
  if (ask && !confirm(ask)) return
  busy.value = true; error.value = ''
  try {
    await save()
    if (path === 'delete') { await del(url); router.push('/merchant/training'); return }
    const x = await post<TManual>(`${url}/${path}`)
    if (path === 'copy') { router.push(`/merchant/training/edit/${x.id}`); return }
    take(x)
  } catch (e) { error.value = errText(e) } finally { busy.value = false }
}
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
        <template v-if="!readonly">
          <button v-if="m.status === 'published'" class="btn" :disabled="busy" data-act="off" @click="act('off', t('trn.confirm_off'))">{{ t('trn.op.off') }}</button>
          <button v-else class="btn danger" :disabled="busy" data-act="delete" @click="act('delete', t('trn.confirm_delete'))">{{ t('trn.op.delete') }}</button>
          <button class="btn" :disabled="busy" data-act="copy" @click="act('copy')">{{ t('trn.op.copy') }}</button>
          <button class="btn primary" :disabled="busy || processing || (m.status === 'published' && !m.draft_changed && state === 'saved')" data-testid="ed-publish" @click="publish">
            {{ m.version > 0 && m.status !== 'off' ? t('trn.ed.publish_again') : t('trn.ed.publish') }}</button>
        </template>
      </div>
    </div>
    <div v-if="note" class="banner ok" data-testid="ed-note">{{ note }}</div>
    <div v-if="error" class="banner bad" data-testid="ed-error">{{ error }}</div>
    <div v-if="readonly && m?.editable === false" class="banner info">{{ t('trn.ed.readonly') }}</div>
    <div v-if="sending" class="banner info" data-testid="ed-sending">{{ t('trn.uploading', { name: sending }) }}</div>

    <div v-if="m" class="tre-body">
      <nav class="ox-panel tre-steps" data-testid="ed-steps">
        <div class="ox-panel-h"><h2>{{ t('trn.ed.steps') }} <span class="n">{{ d.steps.length }}</span></h2></div>
        <ol class="tre-list">
          <li v-for="(s, i) in d.steps" :key="s.id || 'n' + i" :class="{ on: i === cur }" :draggable="!readonly" :data-step="i + 1"
            @click="cur = i" @dragstart="dragFrom = i" @dragover.prevent @drop.prevent="onDrop(i)">
            <span class="n">{{ i + 1 }}</span>
            <span class="tre-thumb"><img v-if="thumb(s)" :src="thumb(s)" alt="" loading="lazy" /><i v-else-if="s.media" class="busy"></i></span>
            <span class="grow nm">{{ s.title || (s.media?.kind === 'pdf' ? t('trn.ed.processing_pdf') : t('trn.ed.untitled')) }}</span>
          </li>
        </ol>
        <div v-if="!readonly" class="tre-add">
          <button class="btn small" :disabled="d.steps.length >= LIMITS.steps" data-act="add-step" @click="addStep">＋ {{ t('trn.ed.add_step') }}</button>
          <label class="btn small" data-act="add-doc">＋ {{ t('trn.ed.add_doc') }}<input type="file" hidden accept="application/pdf" @change="pickFile($event, 'pdf')" /></label>
        </div>
      </nav>

      <section v-if="step" class="ox-panel tre-step" data-testid="ed-step" :data-step="cur + 1">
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
              <video v-else-if="step.media.kind === 'video'" :key="step.media.file" :src="fileUrl(step.media.file)" controls preload="metadata"
                :poster="fileOf(step)?.poster ? fileUrl(step.media.file, true) : undefined"></video>
              <img v-else :src="fileUrl(step.media.file)" alt="" data-testid="ed-img" />
              <div v-if="step.media.kind !== 'pdf'" class="row tre-media-ops">
                <span v-if="fileOf(step)?.seconds" class="small muted">{{ clock(fileOf(step)!.seconds!) }}</span>
                <span class="grow"></span>
                <label class="btn small">{{ t('trn.ed.replace') }}<input type="file" hidden accept="image/jpeg,image/png,image/webp,image/gif,video/mp4,video/quicktime,video/webm" @change="pickFile($event, 'media')" /></label>
                <button class="btn small" @click="step.media = null">{{ t('trn.ed.remove_media') }}</button></div>
            </template>
            <div v-else class="tre-drop">
              <span class="muted small">{{ t('trn.ed.drop') }}</span>
              <div class="row">
                <label class="btn small" data-act="add-pic">{{ t('trn.ed.add_pic') }}<input type="file" hidden accept="image/jpeg,image/png,image/webp,image/gif" data-testid="ed-pic" @change="pickFile($event, 'media')" /></label>
                <label class="btn small" data-act="add-video">{{ t('trn.ed.add_video') }}<input type="file" hidden accept="video/mp4,video/quicktime,video/webm" data-testid="ed-video" @change="pickFile($event, 'media')" /></label>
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
            <div v-if="step?.media && thumb(step)" class="trd-media" :class="step.media.kind"><img :src="step.media.kind === 'video' ? thumb(step) : fileUrl(step.media.file)" alt="" /></div>
            <div v-if="step" class="trd-text">
              <h2>{{ step.title || t('trn.ed.untitled') }}</h2>
              <p v-if="step.body" class="trd-p">{{ step.body }}</p>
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
            <div v-if="stores.length > 1" class="stack" data-testid="ed-stores">
              <span>{{ t('trn.ed.stores') }}</span>
              <label class="row"><input v-model="d.all_branches" type="checkbox" />{{ t('trn.ed.all_stores') }}</label>
              <template v-if="!d.all_branches">
                <label v-for="s in stores" :key="s.id" class="row"><input type="checkbox" :checked="d.branches.includes(s.id)" @change="toggleStore(s.id)" />{{ s.name }}</label></template>
            </div>
            <p class="small muted">{{ t('trn.ed.owner') }}：{{ m.owner_name }}</p>
          </fieldset>
        </section>
      </aside>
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
.tre-timer { gap: 6px; align-items: center; } .tre-timer input { width: 80px; }
.tre-side { display: grid; gap: 14px; }
.tre-phone { display: grid; gap: 6px; }
.tre-screen { border: 8px solid #2f2622; border-radius: 26px; background: #fff; overflow: hidden; min-height: 360px; max-height: 560px; overflow-y: auto; display: grid; align-content: start; gap: 10px; padding-bottom: 14px; }
.tre-screen .trd-text h2 { font-size: 17px; }
.tre-who { display: grid; gap: 4px; }
@media (max-width: 1180px) { .tre-body { grid-template-columns: 220px minmax(0, 1fr); } .tre-side { grid-column: 1 / -1; grid-template-columns: minmax(0, 320px) minmax(0, 1fr); } }
@media (max-width: 760px) { .tre-body, .tre-side { grid-template-columns: minmax(0, 1fr); } .tre-steps { position: static; max-height: none; } }
</style>

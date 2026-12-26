<script setup lang="ts">
// 员工 → 培训手册 (docs/TRAINING_DESIGN.md §6): the library of manuals, who
// learned them, the trainer's checks, the settings, and the person's own
// learning. Who may not manage manuals (an order taker by default) sees only
// "我的学习" (§6.1), with the checks waiting for them when they are a trainer.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { del, get, post, put } from '../../api'
import { intlTag, t } from '../../i18n'
import { adminView, can, isOwner, session } from '../../session'
import { errText, fileUrl, kindOf, refuse, sizeText, trainingBase, uploadFile, type TLibrary, type TListItem, type TManual, type TPlatformTemplate, type TStep, type TTemplate, type TTrainer, type TView } from '../../training'
import MyLearning from './MyLearning.vue'
import ProgressBoard from './ProgressBoard.vue'
import SignoffList from './SignoffList.vue'
import ExamsTab from './ExamsTab.vue'
import './examStrings'
import './examStrings3'
import './itemStrings'
import './checkStrings'
import './aiStrings'
import '../../office.css'

const route = useRoute(), router = useRouter()
const bid = session.branchId!
const base = trainingBase(bid)
const manage = computed(() => can('training.manage'))
// the platform's read-only look at a store sees the list, never the content (§9)
const viewing = computed(() => !!session.user?.is_platform_admin && !!adminView())
type Tab = 'lib' | 'progress' | 'check' | 'exam' | 'settings' | 'mine'
// "考试" holds the exams, the question bank and the scores
// (docs/TRAINING_EXAM_DESIGN.md §8); "bank" is its part of the first batch
const tab = computed<Tab>(() => !manage.value ? 'mine' : route.query.tab === 'bank' ? 'exam'
  : (['lib', 'progress', 'check', 'exam', 'settings', 'mine'].includes(String(route.query.tab)) ? route.query.tab as Tab : 'lib'))
const pickTab = (x: Tab) => router.replace({ query: { tab: x } })

const lib = ref<TLibrary | null>(null)
const error = ref(''), note = ref(''), busy = ref(false)
const trash = computed(() => route.query.trash === '1')
async function load() {
  if (!manage.value) return
  try { lib.value = await get<TLibrary>(`${base}${trash.value ? '?trash=1' : ''}`); error.value = '' } catch (e) { error.value = errText(e) }
}
onMounted(load)
watch(trash, load)
// the people whose round was all failed: the number on "考试"
const stuck = ref(0)
onMounted(async () => {
  if (manage.value && !viewing.value) stuck.value = (await get<{ stuck: number }>(`${base}/exams`).catch(() => null))?.stuck ?? 0
})
async function act(f: () => Promise<unknown>, done?: string) {
  error.value = ''; note.value = ''; busy.value = true
  try { await f(); if (done) note.value = done; await load() } catch (e) { error.value = errText(e) } finally { busy.value = false }
}

// ---- the list
const cat = ref<number | 0 | null>(null) // null: all, 0: no category
const q = ref(''), status = ref<'' | TListItem['status'] | 'review'>('')
const list = computed(() => {
  const s = q.value.trim().toLowerCase()
  return (lib.value?.manuals ?? []).filter(m => (cat.value === null || (cat.value === 0 ? m.category_id === null : m.category_id === cat.value))
    && (!status.value || (status.value === 'review' ? m.review_late : m.status === status.value)) && (!s || m.title.toLowerCase().includes(s) || (m.goods ?? []).some(g => g.toLowerCase().includes(s))))
})
const counts = computed(() => {
  const ms = lib.value?.manuals ?? []
  return { all: ms.length, none: ms.filter(m => m.category_id === null).length, published: ms.filter(m => m.status === 'published').length,
    draft: ms.filter(m => m.status === 'draft').length, off: ms.filter(m => m.status === 'off').length, review: ms.filter(m => m.review_late).length }
})
const day = (iso: string) => new Date(iso).toLocaleDateString(intlTag(), { month: 'short', day: 'numeric' })
const pill = (m: TListItem) => m.status === 'published' ? 'ok' : m.status === 'off' ? '' : 'warn'
const usagePct = computed(() => lib.value ? Math.min(100, Math.round(lib.value.usage.used / Math.max(1, lib.value.usage.quota) * 100)) : 0)

const edit = (m: { id: number }) => router.push(`/merchant/training/edit/${m.id}`)
const preview = (m: { id: number }) => router.push(`/merchant/training/preview/${m.id}`)
const copy = (m: TListItem) => act(async () => { const c = await post<TManual>(`${base}/manuals/${m.id}/copy`); edit(c) }, t('trn.copied'))
const switchOff = (m: TListItem) => confirm(t('trn.confirm_off')) && act(() => post(`${base}/manuals/${m.id}/off`))
const switchOn = (m: TListItem) => act(() => post(`${base}/manuals/${m.id}/publish`))
const remove = (m: TListItem) => confirm(t('trn.confirm_delete')) && act(() => del(`${base}/manuals/${m.id}`))
const restore = (m: TListItem) => act(() => post(`${base}/manuals/${m.id}/restore`))

// ---- who read a manual, day by day (§6.5)
const views = reactive<{ open: boolean; title: string; rows: TView[] | null }>({ open: false, title: '', rows: null })
async function openViews(m: TListItem) {
  Object.assign(views, { open: true, title: m.title, rows: null })
  try { views.rows = (await get<{ views: TView[] }>(`${base}/manuals/${m.id}/views`)).views } catch (e) { views.open = false; error.value = errText(e) }
}

// ---- a new manual: a title, a shelf, where it starts (§5.1). A document or
// a video is chosen here and sent before the editor opens.
// "用平台模板" copies one of the platform's templates instead (§15).
type Start = TManual['start'] | 'platform'
const make = reactive({ open: false, title: '', cat: null as number | null, start: 'steps' as Start, template: 'none' as TTemplate, files: [] as File[], error: '', busy: false, sending: '', tpl: 0 })
// what a "开始做" that failed half way made: the manual and the files sent,
// so that trying again goes on with them instead of a second draft (review
// 5b80f72 F09a-14)
// made: the draft a 开始做 that failed half-way left, and what it was made
// of (the title as typed, how it starts, its template and category). The
// next press goes on with it only when all of that is the same: told by the
// title alone, a manual started again another way opened the first draft,
// without its template; and a title the server tidied never matched, so a
// second draft was made each time (review 21f1e0c F08+F09a+F09b-10).
let made: { id: number; key: string; sent: Map<File, TStep | null> } | null = null
const makeKey = () => JSON.stringify([make.title.trim(), make.start, make.cat, make.start === 'steps' ? make.template : 'none'])
function startNew() { made = null; Object.assign(make, { open: true, title: '', cat: cat.value || null, start: 'steps', template: 'none', files: [], error: '', busy: false, sending: '', tpl: 0 }) }
const starts: Start[] = ['doc', 'video', 'steps', 'platform']
const startIcon: Record<Start, string> = { doc: '📄', video: '🎬', steps: '📝', platform: '📚' }
const platformTpls = ref<TPlatformTemplate[] | null>(null)
async function pickStart(x: Start) {
  make.start = x; make.files = []; make.error = ''
  if (x !== 'platform' || platformTpls.value) return
  try { platformTpls.value = (await get<{ templates: TPlatformTemplate[] }>(`${base}/templates`)).templates } catch (e) { make.error = errText(e) }
}
const canCreate = computed(() => make.start === 'platform' ? !!make.tpl : !!make.title.trim() && (make.start === 'steps' || !!make.files.length))
const templates: TTemplate[] = ['none', 'recipe', 'goods', 'service']
function pick(e: Event) {
  const fs = [...((e.target as HTMLInputElement).files ?? [])]
  ;(e.target as HTMLInputElement).value = ''
  make.error = fs.map(refuse).find(Boolean) ?? ''
  const want = make.start === 'video' ? ['video'] : ['pdf', 'image']
  const ok = fs.filter(f => !refuse(f) && want.includes(kindOf(f) as string))
  if (!make.error && ok.length < fs.length) make.error = t('trn.e.type')
  // one video, one PDF, or pictures
  make.files = make.start === 'video' ? ok.slice(0, 1) : ok.some(f => kindOf(f) === 'pdf') ? ok.filter(f => kindOf(f) === 'pdf').slice(0, 1) : ok.slice(0, 50)
}
async function create() {
  if (make.start === 'platform') {
    if (!make.tpl) return
    make.error = ''; make.busy = true
    try {
      const m = await post<TManual>(`${base}/templates/${make.tpl}/use`, { category_id: make.cat })
      make.open = false
      edit(m)
    } catch (e) { make.error = errText(e) } finally { make.busy = false }
    return
  }
  if (!make.title.trim()) { make.error = t('trn.e.title'); return }
  make.error = ''; make.busy = true
  try {
    let m: TManual
    const key = makeKey()
    if (made && made.key === key) {
      m = await get<TManual>(`${base}/manuals/${made.id}`)
    } else {
      m = await post<TManual>(`${base}/manuals`, { title: make.title.trim(), start: make.start, category_id: make.cat,
        template: make.start === 'steps' ? make.template : 'none' })
      made = { id: m.id, key, sent: new Map() }
    }
    if (make.files.length) {
      const steps: TStep[] = []
      for (const f of make.files) {
        // sent before the failure: its step (a picture) or already in the manual (a PDF, a video)
        if (made.sent.has(f)) { const st = made.sent.get(f); if (st) steps.push(st); continue }
        make.sending = f.name
        const up = await uploadFile(bid, m.id, f)
        if (up.manual) m = up.manual
        const st: TStep | null = up.manual ? null : { id: 0, title: '', media: { file: up.file.id, kind: up.file.kind as 'image' } }
        made.sent.set(f, st)
        if (st) steps.push(st)
      }
      if (steps.length) {
        m = await put<TManual>(`${base}/manuals/${m.id}`, { title: m.title, category_id: m.category_id, steps: [...m.steps, ...steps],
          all_branches: m.all_branches, branches: m.branches, see_all: m.see_all, rules: m.rules, owner_id: m.owner_id, rev: m.rev })
      }
    }
    made = null
    make.open = false
    edit(m)
  } catch (e) { make.error = errText(e); void load() } finally { make.busy = false; make.sending = '' }
}

// ---- settings: shelves, the watermark, the space (§6.9)
const catEdit = reactive({ id: 0, name: '' })
const newCat = ref('')
const saveCat = (id: number, name: string) => act(async () => {
  await (id ? put(`${base}/categories/${id}`, { name }) : post(`${base}/categories`, { name }))
  catEdit.id = 0; newCat.value = ''
})
const dropCat = (c: { id: number; name: string }) => confirm(t('trn.set.cat_del', { name: c.name })) && act(() => del(`${base}/categories/${c.id}`))
const setWatermark = (on: boolean) => act(() => put(`${base}/settings`, { watermark: on }))
// right answers in a row that take a question out of the wrong book (docs/TRAINING_EXAM_DESIGN.md §8.3)
const setWrongClear = (n: number) => act(() => put(`${base}/practice-settings`, { wrong_clear: n }))
const setDaily = (on: boolean) => act(() => put(`${base}/practice-settings`, { daily: on }))

// the store's trainers and the posts whose manuals each checks (§6.7, Q11)
const trainers = ref<TTrainer[] | null>(null)
const addTrainer = ref('')
async function loadTrainers() {
  try { trainers.value = (await get<{ trainers: TTrainer[] }>(`${base}/trainers`)).trainers } catch (e) { error.value = errText(e) }
}
watch(tab, x => { if (x === 'settings' && !trainers.value) void loadTrainers() }, { immediate: true })
const people = computed(() => (lib.value?.targets ?? []).filter(x => x.target === 'user'))
const posts = computed(() => (lib.value?.targets ?? []).filter(x => x.target === 'post'))
const postName = (ref: string) => posts.value.find(x => x.ref === ref)?.name || t('trn.post.' + ref)
const saveTrainers = (list: TTrainer[]) => act(async () => {
  trainers.value = (await put<{ trainers: TTrainer[] }>(`${base}/trainers`, { trainers: list.map(x => ({ user_id: x.user_id, posts: x.posts })) })).trainers
})
function trainerPost(tr: TTrainer, ref: string | null) {
  const list = (trainers.value ?? []).map(x => x.user_id !== tr.user_id ? x : { ...x, posts: ref === null ? [] : x.posts.includes(ref) ? x.posts.filter(p => p !== ref) : [...x.posts, ref] })
  void saveTrainers(list)
}
function newTrainer() {
  const id = Number(addTrainer.value)
  // the whole list is sent: not before it is read, or the others were dropped
  if (!id || !trainers.value || trainers.value.some(x => x.user_id === id)) return
  addTrainer.value = ''
  void saveTrainers([...trainers.value, { user_id: id, posts: [] }])
}
const dropTrainer = (tr: TTrainer) => saveTrainers((trainers.value ?? []).filter(x => x.user_id !== tr.user_id))
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="training-page">
    <div class="ox-head">
      <div><h1>{{ t('trn.title') }}</h1><p class="ox-sub">{{ t('trn.sub') }}</p></div>
      <div class="ox-acts">
        <button data-help="trn-new" v-if="manage && !viewing && tab === 'lib' && !trash" class="btn primary" data-testid="training-new" @click="startNew">＋ {{ t('trn.new') }}</button>
      </div>
    </div>
    <div v-if="note" class="banner ok" data-testid="training-note">{{ note }}</div>
    <div v-if="error" class="banner bad" data-testid="training-error">{{ error }}</div>
    <div v-if="viewing" class="banner info">{{ t('trn.platform_note') }}</div>

    <div v-if="manage" class="ox-tabs" role="tablist">
      <button type="button" :class="{ on: tab === 'lib' }" data-testid="training-tab-lib" @click="pickTab('lib')">{{ t('trn.tab.lib') }}</button>
      <button type="button" :class="{ on: tab === 'progress' }" data-testid="training-tab-progress" @click="pickTab('progress')">{{ t('trn.tab.progress') }}</button>
      <button v-if="lib && lib.signoffs >= 0" type="button" :class="{ on: tab === 'check' }" data-testid="training-tab-check" @click="pickTab('check')">
        {{ t('trn.tab.check') }}<span v-if="lib.signoffs" class="n" style="margin-inline-start: 4px">{{ lib.signoffs }}</span></button>
      <button type="button" :class="{ on: tab === 'exam' }" data-testid="training-tab-exam" @click="pickTab('exam')">
        {{ t('exm.tab.exam') }}<span v-if="stuck" class="n" style="margin-inline-start: 4px">{{ stuck }}</span></button>
      <button type="button" :class="{ on: tab === 'settings' }" data-testid="training-tab-settings" @click="pickTab('settings')">{{ t('trn.tab.settings') }}</button>
      <button type="button" :class="{ on: tab === 'mine' }" data-testid="training-tab-mine" @click="pickTab('mine')">{{ t('trn.tab.mine') }}</button>
    </div>

    <template v-if="tab === 'lib' && lib">
      <div v-if="counts.review && !trash && status !== 'review'" class="banner warn row between" data-testid="review-banner">
        <span>{{ t('trn.rv.banner', { n: counts.review }) }}</span>
        <button class="btn small" @click="status = 'review'">{{ t('trn.rv.see') }}</button></div>
      <div class="ox-stats">
        <div class="ox-stat"><span class="l">{{ t('trn.stat.manuals') }}</span><span class="v">{{ counts.all }}</span>
          <span class="s">{{ t('trn.stat.manuals_s', { a: counts.published, b: counts.draft }) }}</span></div>
        <div class="ox-stat" data-testid="training-space"><span class="l">{{ t('trn.stat.space') }}</span>
          <span class="v">{{ sizeText(lib.usage.used) }} <small class="muted">/ {{ sizeText(lib.usage.quota) }}</small></span>
          <span class="trn-meter"><i :style="{ width: usagePct + '%' }" :class="{ full: usagePct >= 90 }"></i></span>
          <span class="s">{{ lib.usage.db ? t('trn.db_note') : t('trn.stat.space_s', { left: sizeText(Math.max(0, lib.usage.quota - lib.usage.used)) }) }}</span></div>
      </div>
      <div class="ox-body">
        <nav class="ox-rail">
          <div class="ox-rail-h">{{ t('trn.f.category') }}</div>
          <div class="ox-rail-list">
            <button class="ox-cat" :class="{ on: !trash && cat === null }" data-cat="all" @click="cat = null; router.replace({ query: {} })"><span class="nm">{{ t('trn.all') }}</span><span class="n">{{ trash ? '' : counts.all }}</span></button>
            <button v-for="c in lib.categories" :key="c.id" class="ox-cat" :class="{ on: !trash && cat === c.id }" :data-cat="c.id" @click="cat = c.id; trash && router.replace({ query: {} })">
              <span class="nm">{{ c.name }}</span><span class="n">{{ c.count }}</span></button>
            <button v-if="counts.none && !trash" class="ox-cat" :class="{ on: cat === 0 }" @click="cat = 0"><span class="nm">{{ t('trn.f.no_category') }}</span><span class="n">{{ counts.none }}</span></button>
            <button class="ox-cat" :class="{ on: trash }" data-cat="trash" @click="cat = null; router.replace({ query: { trash: '1' } })"><span class="nm">{{ t('trn.trash') }}</span><span class="n">{{ lib.trash }}</span></button>
          </div>
          <p v-if="trash" class="ox-rail-tip">{{ t('trn.trash_hint') }}</p>
        </nav>
        <section class="ox-panel">
          <div class="ox-tools">
            <label class="ox-search"><input v-model="q" type="search" :placeholder="t('trn.search')" data-testid="training-search" /></label>
            <div v-if="!trash" class="ox-chips">
              <button :class="{ on: status === '' }" @click="status = ''">{{ t('trn.all') }}</button>
              <button :class="{ on: status === 'published' }" @click="status = 'published'">{{ t('trn.st.published') }}<span class="n">{{ counts.published }}</span></button>
              <button :class="{ on: status === 'draft' }" @click="status = 'draft'">{{ t('trn.st.draft') }}<span class="n">{{ counts.draft }}</span></button>
              <button v-if="counts.off" :class="{ on: status === 'off' }" @click="status = 'off'">{{ t('trn.st.off') }}<span class="n">{{ counts.off }}</span></button>
              <button v-if="counts.review" :class="{ on: status === 'review' }" data-testid="filter-review" @click="status = 'review'">{{ t('trn.rv.due') }}<span class="n">{{ counts.review }}</span></button>
            </div>
          </div>
          <div class="ox-scroll">
            <table class="data trn-table">
              <thead><tr><th>{{ t('trn.col.manual') }}</th><th>{{ t('trn.col.who') }}</th><th>{{ t('trn.col.learn') }}</th>
                <th>{{ t('trn.col.updated') }}</th><th>{{ t('trn.col.status') }}</th><th></th></tr></thead>
              <tbody>
                <tr v-if="!list.length"><td colspan="6" class="ox-empty" data-testid="training-empty">{{ lib.manuals.length ? t('trn.none_found') : t('trn.empty') }}</td></tr>
                <tr v-for="m in list" :key="m.id" data-testid="training-row" :data-id="m.id" :data-status="m.status">
                  <td><div class="trn-name">
                    <span class="trn-cover"><img v-if="m.cover && !viewing" :src="fileUrl(m.cover, m.video)" alt="" loading="lazy" /></span>
                    <span><b class="ox-strong">{{ m.title }}</b><br />
                      <span class="small muted">{{ t('trn.n_steps', { n: m.steps }) }}</span>
                      <span v-for="k in m.kinds" :key="k" class="ox-tag">{{ t('trn.kind.' + k) }}</span>
                      <span v-if="m.goods?.length" class="trn-goods small muted" data-testid="row-goods">📖 {{ m.goods.slice(0, 3).join('、') }}{{ m.goods.length > 3 ? ' …' : '' }}</span></span></div></td>
                  <td class="nowrap">{{ m.see_all ? t('trn.who.all') : t('trn.who.some') }}</td>
                  <td class="nowrap">{{ t('trn.learn_n', { a: m.readers, b: m.done }) }}</td>
                  <td class="nowrap">{{ day(m.updated_at) }}<br /><span class="small muted">{{ m.owner_name }}</span></td>
                  <td><span class="ox-pill" :class="pill(m)">{{ t('trn.st.' + m.status) }}</span>
                    <span v-if="m.draft_changed && m.status !== 'draft'" class="ox-tag gold">{{ t('trn.changed') }}</span>
                    <span v-if="m.review_late" class="ox-tag brand" data-testid="row-review">{{ t('trn.rv.due') }}</span></td>
                  <td class="right"><div v-if="!viewing" class="ox-ops">
                    <template v-if="trash"><button v-if="m.editable" class="op red" data-act="restore" :disabled="busy" @click="restore(m)">{{ t('trn.op.restore') }}</button></template>
                    <template v-else>
                      <button v-if="m.editable" class="op red" data-act="edit" @click="edit(m)">{{ t('trn.op.edit') }}</button>
                      <button class="op" data-act="preview" @click="preview(m)">{{ t('trn.op.preview') }}</button>
                      <button v-if="m.status !== 'draft'" class="op" data-act="views" @click="openViews(m)">{{ t('trn.op.views') }}</button>
                      <button class="op" data-act="copy" :disabled="busy" @click="copy(m)">{{ t('trn.op.copy') }}</button>
                      <button v-if="m.editable && m.status === 'published'" class="op" data-act="off" :disabled="busy" @click="switchOff(m)">{{ t('trn.op.off') }}</button>
                      <button v-if="m.editable && m.status === 'off'" class="op" data-act="on" :disabled="busy" @click="switchOn(m)">{{ t('trn.op.on') }}</button>
                      <button v-if="m.editable && m.status !== 'published'" class="op bad" data-act="delete" :disabled="busy" @click="remove(m)">{{ t('trn.op.delete') }}</button>
                    </template></div></td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>
      </div>
    </template>

    <template v-else-if="tab === 'settings' && lib">
      <div class="ox-split">
        <section class="ox-panel" data-testid="training-cats">
          <div class="ox-panel-h"><h2>{{ t('trn.set.cats') }}</h2></div>
          <div class="stack">
            <div v-for="c in lib.categories" :key="c.id" class="row between trn-cat" :data-cat="c.id">
              <template v-if="catEdit.id === c.id">
                <input v-model="catEdit.name" class="grow" maxlength="20" @keydown.enter.prevent="saveCat(c.id, catEdit.name.trim())" />
                <button class="btn small primary" :disabled="busy || !catEdit.name.trim()" @click="saveCat(c.id, catEdit.name.trim())">{{ t('trn.save') }}</button>
                <button class="btn small" @click="catEdit.id = 0">{{ t('trn.cancel') }}</button></template>
              <template v-else>
                <span class="grow">{{ c.name }} <span class="muted small">{{ c.count }}</span></span>
                <button v-if="!viewing" class="btn small link" @click="catEdit.id = c.id; catEdit.name = c.name">{{ t('trn.rename') }}</button>
                <button v-if="!viewing" class="btn small link" style="color: var(--bad)" :disabled="busy" @click="dropCat(c)">{{ t('trn.op.delete') }}</button></template>
            </div>
            <form v-if="!viewing" class="row" @submit.prevent="newCat.trim() && saveCat(0, newCat.trim())">
              <input v-model="newCat" class="grow" maxlength="20" :placeholder="t('trn.set.cat_ph')" data-testid="cat-new" />
              <button class="btn small" :disabled="busy || !newCat.trim()">＋ {{ t('trn.set.cat_add') }}</button></form>
          </div>
        </section>
        <div class="ox-stack">
          <section class="ox-panel" data-testid="training-trainers">
            <div class="ox-panel-h"><h2>{{ t('trn.tr.title') }}</h2></div>
            <p class="small muted" style="margin-top: 0">{{ t('trn.tr.hint') }}</p>
            <div v-for="tr in trainers ?? []" :key="tr.user_id" class="trn-trainer" data-testid="trainer-row" :data-user="tr.user_id">
              <div class="row between"><b>{{ tr.name }}</b>
                <button v-if="!viewing" class="btn small link" style="color: var(--bad)" :disabled="busy" @click="dropTrainer(tr)">{{ t('trn.op.delete') }}</button></div>
              <div class="ox-chips">
                <button type="button" :class="{ on: !tr.posts.length }" :disabled="busy || viewing" data-post="" @click="trainerPost(tr, null)">{{ t('trn.tr.all') }}</button>
                <button v-for="x in posts" :key="x.ref" type="button" :class="{ on: tr.posts.includes(x.ref) }" :disabled="busy || viewing" :data-post="x.ref"
                  @click="trainerPost(tr, x.ref)">{{ postName(x.ref) }}</button></div>
            </div>
            <p v-if="trainers && !trainers.length" class="small muted">{{ t('trn.tr.none') }}</p>
            <form v-if="!viewing && trainers" class="row" @submit.prevent="newTrainer">
              <select v-model="addTrainer" class="grow" data-testid="trainer-add">
                <option value="">{{ t('trn.tr.pick') }}</option>
                <option v-for="x in people.filter(p => !trainers!.some(tr => String(tr.user_id) === p.ref))" :key="x.ref" :value="x.ref">{{ x.name }}</option></select>
              <button class="btn small" :disabled="busy || !addTrainer" data-act="add-trainer">＋ {{ t('trn.tr.add') }}</button></form>
          </section>
          <section class="ox-panel">
            <div class="ox-panel-h"><h2>{{ t('trn.set.wm') }}</h2></div>
            <label class="row trn-switch"><input type="checkbox" :checked="lib.watermark" :disabled="!isOwner() || busy || viewing" data-testid="watermark-on"
              @change="setWatermark(($event.target as HTMLInputElement).checked)" /><span>{{ t('trn.set.wm_on') }}</span></label>
            <p v-if="!isOwner()" class="small muted">{{ t('trn.set.wm_owner') }}</p>
          </section>
          <section class="ox-panel" data-testid="practice-settings">
            <div class="ox-panel-h"><h2>{{ t('exm.set.title') }}</h2></div>
            <label class="row trn-switch">{{ t('exm.set.clear') }}
              <select :value="lib.wrong_clear" :disabled="busy || viewing" data-testid="wrong-clear" @change="setWrongClear(Number(($event.target as HTMLSelectElement).value))">
                <option v-for="n in [1, 2, 3]" :key="n" :value="n">{{ t('exm.set.clear_n', { n }) }}</option></select></label>
            <p class="small muted">{{ t('exm.set.clear_hint') }}</p>
            <label class="row trn-switch"><input type="checkbox" :checked="lib.daily" :disabled="busy || viewing" data-testid="daily-on"
              @change="setDaily(($event.target as HTMLInputElement).checked)" /><span>{{ t('exm.set.daily') }}</span></label>
            <p class="small muted">{{ t('exm.set.daily_hint') }}</p>
          </section>
          <section class="ox-panel">
            <div class="ox-panel-h"><h2>{{ t('trn.set.space') }}</h2></div>
            <span class="trn-meter big"><i :style="{ width: usagePct + '%' }" :class="{ full: usagePct >= 90 }"></i></span>
            <p class="small">{{ t('trn.set.space_s', { used: sizeText(lib.usage.used), quota: sizeText(lib.usage.quota) }) }}</p>
            <p v-if="lib.usage.db" class="small muted">{{ t('trn.db_note') }}</p>
          </section>
        </div>
      </div>
    </template>

    <ProgressBoard v-else-if="tab === 'progress'" :bid="bid" :viewing="viewing" />
    <ExamsTab v-else-if="tab === 'exam'" :bid="bid" :viewing="viewing" @stuck="stuck = $event" />
    <SignoffList v-else-if="tab === 'check'" mode="office" :bid="bid" @count="n => lib && (lib.signoffs = n)" />
    <template v-else-if="tab === 'mine'">
      <SignoffList v-if="!manage" mode="work" :bid="bid" />
      <MyLearning mode="office" />
    </template>
  </div>

  <div v-if="make.open" class="sheet-mask" @click.self="!make.busy && (make.open = false)">
    <form class="sheet center trn-new" data-testid="training-new-sheet" @submit.prevent="create">
      <div class="sheet-head"><h2>{{ t('trn.new') }}</h2></div>
      <div class="sheet-body stack">
        <label v-if="make.start !== 'platform'" class="stack"><span>{{ t('trn.f.title') }}</span>
          <input v-model="make.title" maxlength="60" :placeholder="t('trn.f.title_ph')" data-testid="new-title" /></label>
        <label class="stack"><span>{{ t('trn.f.category') }}</span>
          <select v-model="make.cat" data-testid="new-cat"><option :value="null">{{ t('trn.f.no_category') }}</option>
            <option v-for="c in lib?.categories ?? []" :key="c.id" :value="c.id">{{ c.name }}</option></select></label>
        <span>{{ t('trn.start') }}</span>
        <div class="trn-starts">
          <button v-for="s in starts" :key="s" type="button" class="trn-start" :class="{ on: make.start === s }" :data-start="s" @click="pickStart(s)">
            <span class="ic">{{ startIcon[s] }}</span><b>{{ t('trn.start.' + s) }}</b>
            <span class="small muted">{{ t('trn.start.' + s + '_s') }}</span></button>
        </div>
        <label v-if="make.start === 'steps'" class="stack"><span>{{ t('trn.tpl.pick') }}</span>
          <select v-model="make.template" data-testid="new-template">
            <option v-for="x in templates" :key="x" :value="x">{{ t('trn.tpl.' + x) }}</option></select>
          <span v-if="make.template !== 'none'" class="small muted">{{ t('trn.tpl.hint') }}</span></label>
        <template v-if="make.start === 'platform'">
          <div v-if="platformTpls && !platformTpls.length" class="muted small">{{ t('trn.ptpl.none') }}</div>
          <div v-else class="trn-ptpls" data-testid="new-platform">
            <label v-for="x in platformTpls ?? []" :key="x.id" class="trn-ptpl" :class="{ on: make.tpl === x.id }" :data-tpl="x.id">
              <input v-model="make.tpl" type="radio" name="ptpl" :value="x.id" />
              <span class="ic">{{ x.icon || '📘' }}</span>
              <span class="grow stack"><b>{{ x.title }}</b><span class="small muted">{{ x.summary }}</span>
                <span class="small muted">{{ t('trn.n_steps', { n: x.steps.length }) }} · {{ x.steps.join(' · ') }}</span></span>
            </label>
          </div>
          <span class="small muted">{{ t('trn.ptpl.hint') }}</span>
        </template>
        <div v-else-if="make.start !== 'steps'" class="row">
          <label class="btn" data-testid="new-file">{{ t('trn.pick_file') }}
            <input type="file" hidden :multiple="make.start === 'doc'" :accept="make.start === 'video' ? 'video/mp4,video/quicktime,video/webm,.mov,.mp4' : 'application/pdf,image/jpeg,image/png,image/webp,image/gif'" @change="pick" /></label>
          <span class="small muted grow">{{ make.files.length === 1 ? make.files[0].name : make.files.length ? t('trn.picked', { n: make.files.length }) : (make.start === 'doc' ? t('trn.no_office') : '') }}</span>
        </div>
        <div v-if="make.sending" class="banner info small">{{ t('trn.uploading', { name: make.sending }) }}</div>
        <div v-if="make.error" class="banner bad small" data-testid="new-error">{{ make.error }}</div>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn grow" :disabled="make.busy" @click="make.open = false">{{ t('trn.cancel') }}</button>
        <button class="btn primary grow" :disabled="make.busy || !canCreate" data-testid="new-go">{{ t('trn.create') }}</button>
      </div>
    </form>
  </div>

  <div v-if="views.open" class="sheet-mask" @click.self="views.open = false">
    <div class="sheet center" data-testid="views-sheet">
      <div class="sheet-head"><h2>{{ t('trn.op.views') }} · {{ views.title }}</h2></div>
      <div class="sheet-body stack">
        <p class="small muted">{{ t('trn.views.sub') }}</p>
        <div v-if="views.rows && !views.rows.length" class="ox-empty">{{ t('trn.views.none') }}</div>
        <table v-else-if="views.rows" class="data">
          <thead><tr><th>{{ t('trn.views.who') }}</th><th>{{ t('trn.views.day') }}</th><th class="right">{{ t('trn.views.steps') }}</th><th class="right">{{ t('trn.views.time') }}</th></tr></thead>
          <tbody><tr v-for="v in views.rows" :key="v.user_id + v.day" data-testid="view-row">
            <td>{{ v.name }}</td><td>{{ v.day }}</td><td class="right">{{ v.steps }}</td><td class="right">{{ Math.max(1, Math.round(v.seconds / 60)) }}′</td></tr></tbody>
        </table>
      </div>
      <div class="sheet-foot"><button class="btn block" @click="views.open = false">{{ t('trn.r.back') }}</button></div>
    </div>
  </div>
  </div>
</template>

<style>
.trn-meter { display: block; height: 6px; border-radius: 999px; background: #efe6d8; overflow: hidden; margin: 4px 0; }
.trn-meter.big { height: 10px; }
.trn-meter i { display: block; height: 100%; background: #2f7a2a; } .trn-meter i.full { background: var(--bad); }
.trn-name { display: flex; align-items: center; gap: 10px; min-width: 220px; }
.trn-cover { width: 56px; height: 42px; border-radius: 6px; background: #f1ebe3; overflow: hidden; flex: none; }
.trn-cover img { width: 100%; height: 100%; object-fit: cover; }
.trn-goods { display: block; margin-top: 2px; max-width: 320px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.trn-trainer { display: grid; gap: 6px; padding: 8px 0; border-bottom: 1px solid #f0e6d8; }
.trn-cat { gap: 8px; padding: 4px 0; border-bottom: 1px solid #f0e6d8; }
.trn-switch { align-items: flex-start; gap: 10px; } .trn-switch input { margin-top: 3px; }
.trn-starts { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; }
.trn-ptpls { display: grid; gap: 6px; max-height: 300px; overflow: auto; }
.trn-ptpl { display: flex; gap: 10px; align-items: flex-start; border: 1.5px solid var(--line); border-radius: 12px; padding: 10px 12px; cursor: pointer; background: #fff; }
.trn-ptpl.on { border-color: var(--brand); background: var(--pink, #fbeae3); }
.trn-ptpl input { margin-top: 4px; } .trn-ptpl .ic { font-size: 22px; line-height: 1.2; } .trn-ptpl .stack { display: grid; gap: 2px; min-width: 0; }
.trn-start { display: grid; gap: 4px; text-align: start; align-content: start; border: 1.5px solid var(--line); border-radius: 12px; background: #fff; padding: 12px; cursor: pointer; font: inherit; }
.trn-start.on { border-color: var(--brand); background: var(--pink, #fbeae3); }
.trn-start .ic { font-size: 22px; }
.trn-new .sheet-foot { gap: 10px; }
@media (max-width: 640px) { .trn-starts { grid-template-columns: minmax(0, 1fr); } }
@media (max-width: 900px) { .ox-body:has(.trn-table) { grid-template-columns: minmax(0, 1fr); } .ox-body:has(.trn-table) .ox-rail { position: static; } }
</style>

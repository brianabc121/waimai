<script setup lang="ts">
// 写稿页 (docs/NEWS_DESIGN.md §6.3, 效果图 08 右): on the left what the
// story is (kind, section, where, weight), the title, the lead, the text in
// blocks, "对你有什么影响", the sources, the reference text, the cover with
// where it is from, the comments; on the right where it stands, what it
// lacks, the checklist and the likeness check, and the steps it may take.
// Tabs show it as readers and search engines will, its comments (answered
// as 河马新闻) and its versions. A licensed copy names its licence; a link
// is a title, a sentence and the original's address. "AI 初稿" drafts from
// the reference text and lists the facts the editor ticks off.
import { computed, nextTick, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { t } from '../../../i18n'
import { countryName } from '../../../coupons'
import { fmtDateTime } from '../util'
import type { NewsBlock, NewsSource } from '../../../news'
import {
  approveComment, BODY_RUNES, bodyPicture, checksOf, copyArticle, coverFrom, CREDIT_KINDS, deleteDraft, DEK_MAX, deskArticle, deskComments, deskError, deskInfo,
  draftNews, hideComment, IMPACT_MAX, KINDS, missingWord, MODES, newsLicenses, newsSources, pickComment, replyComment, saveArticle, SCOPES, SENSITIVE,
  setCommentMode, similarSentences, SOURCE_USES, stepArticle, TITLE_MAX, titleCover, WEIGHTS, type NewsDeskArticle, type NewsDeskComment, type NewsDeskInfo,
  type NewsDraft, type NewsIn, type NewsLicense, type NewsSourceRow, type NewsStep,
} from './newsAdmin'

const props = defineProps<{ id?: string }>()
const router = useRouter()
const info = ref<NewsDeskInfo | null>(null)
const a = ref<NewsDeskArticle | null>(null)
const library = ref<NewsSourceRow[]>([])
const tab = ref<'write' | 'preview' | 'comments' | 'versions'>('write')
const state = reactive({ busy: false, error: '', saved: false, dirty: false, uploading: '' })

const blank = (): NewsIn => ({
  kind: 'report', lang: 'zh', title: '', dek: '', body: [{ t: 'p', x: '' }], impact: ['', ''], cover: null, section_id: 0, scope: 'country', country: '',
  plaza_id: 0, weight: 'normal', pinned_until: null, sensitive: [], comment_mode: '', comment_days: 7, push: false, used_ai: false,
  sources: [{ name: '', url: '', title: '', use: 'ref' }], checks: {}, refs: '', publish_at: null, correction: '', note: '',
  topic_id: 0, license_id: 0, link_url: '', facts: [],
})
const f = reactive<NewsIn>(blank())
const isNew = computed(() => !props.id)
const out = computed(() => a.value?.status === 'published' || a.value?.status === 'scheduled')
const editable = computed(() => !a.value || (a.value.may_edit && a.value.status !== 'removed'))

function fill(x: NewsDeskArticle) {
  Object.assign(f, {
    kind: x.kind, lang: x.lang, title: x.title, dek: x.dek, body: x.body.length ? x.body.map(b => ({ ...b, items: b.items ? [...b.items] : undefined })) : [{ t: 'p', x: '' }],
    impact: [...x.impact], cover: x.cover ? { ...x.cover } : null, section_id: x.section_id, scope: x.scope, country: x.country, plaza_id: x.plaza_id,
    weight: x.weight, pinned_until: x.pinned_until, sensitive: [...(x.sensitive ?? [])], comment_mode: x.comment_mode, comment_days: x.comment_days,
    push: x.push, used_ai: x.used_ai, sources: x.sources.length ? x.sources.map(s => ({ ...s })) : [{ name: '', url: '', title: '', use: 'ref' }],
    checks: { ...x.checks }, refs: x.refs, publish_at: x.publish_at, correction: '', note: '',
    topic_id: x.topic_id ?? 0, license_id: x.license_id ?? 0, link_url: x.link_url ?? '', facts: (x.facts ?? []).map(k => ({ ...k })),
  })
  a.value = x
  similar.value = x.similar ?? []
  mode.mode = x.comment_mode; mode.until = local(x.comments_until ?? null)
  setTimeout(() => { state.dirty = false })
}

onMounted(async () => {
  try {
    const [i, lib, lics] = await Promise.all([deskInfo(), newsSources().catch(() => []), newsLicenses().catch(() => [])])
    info.value = i; library.value = lib.filter(s => s.status !== 'off'); licenses.value = lics
    if (props.id) fill(await deskArticle(Number(props.id)))
    else startNew()
  } catch (e) { state.error = deskError(e) }
  setTimeout(() => { state.dirty = false })
})
watch(f, () => { state.dirty = true; state.saved = false }, { deep: true })
// leaving with changes not saved asks first. A guard on the router, not on
// the route: news/new and news/:id share this page, and a new story saved
// moves from one to the other without asking (review 5b80f72 F07b-1)
let moving = false
const offLeave = router.beforeEach((to, from) => moving || to.path === from.path || !state.dirty || !editable.value || confirm(t('ad.nw.leave_ask')))
onUnmounted(offLeave)

// ---- what the story is ----
const section = computed(() => info.value?.sections.find(s => s.id === f.section_id))
const isLink = computed(() => f.kind === 'link'), isRepost = computed(() => f.kind === 'repost')
// a licensed copy's licence: one of the whole text, in force (§4.2)
const licenses = ref<NewsLicense[]>([])
const fullLicenses = computed(() => licenses.value.filter(l => l.scope === 'full' && (l.usable || l.id === f.license_id)))
const topics = computed(() => (info.value?.topics ?? []).filter(x => x.active || x.id === f.topic_id))
watch(() => f.section_id, (_, was) => {
  // a new section brings its comments and its place (§6.6)
  if (!was) return
  const s = section.value
  if (!s) return
  if (!out.value) f.comment_mode = s.comment_mode
  if (s.scope === 'global') f.scope = 'global'
})
const places = computed(() => (info.value?.places ?? []).filter(p => !f.country || p.country === f.country))
// another country: a city of the one before is not kept (review 5b80f72 F07b-8)
watch(() => f.country, () => { if (info.value && f.plaza_id && !places.value.some(p => p.id === f.plaza_id)) f.plaza_id = 0 })
function local(iso: string | null): string {
  if (!iso) return ''
  const d = new Date(iso), p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`
}
const iso = (v: string) => v ? new Date(v).toISOString() : null
const publishAt = computed({ get: () => local(f.publish_at), set: v => { f.publish_at = iso(v) } })
const pinnedUntil = computed({ get: () => local(f.pinned_until), set: v => { f.pinned_until = iso(v) } })
const toggle = (list: string[], v: string) => { const i = list.indexOf(v); if (i >= 0) list.splice(i, 1); else list.push(v) }
const len = (s: string) => [...s].length

// ---- the text ----
// counted as the server counts (newsTextRunes): a table's cells too
const cells = (l?: string[]) => (l ?? []).reduce((m, it) => m + len(it), 0)
const bodyRunes = computed(() => f.body.reduce((n, b) => n + len(b.x ?? '') + cells(b.items) + cells(b.head) + (b.rows ?? []).reduce((m, r) => m + cells(r), 0), 0))
const lim = computed(() => BODY_RUNES[f.kind] ?? [0, 0])
function addBlock(t: NewsBlock['t']) {
  f.body.push(t === 'ul' ? { t, items: [] } : t === 'quote' ? { t, x: '', by: '' } : t === 'img' ? { t, url: '', x: '', credit: '' } : t === 'store' ? { t, id: 0 }
    : t === 'table' ? { t, x: '', head: [], rows: [] } : t === 'bars' ? { t, x: '', rows: [] } : { t, x: '' })
}
function move(i: number, by: number) {
  const j = i + by
  if (j < 0 || j >= f.body.length) return
  const [b] = f.body.splice(i, 1)
  f.body.splice(j, 0, b)
}
const itemsText = (b: NewsBlock) => (b.items ?? []).join('\n')
const setItems = (b: NewsBlock, v: string) => { b.items = v.split('\n').map(s => s.trim()).filter(Boolean) }
// a table or bars as lines of cells split by | (the monthly data's drafts have them, docs/GEO_DESIGN.md §7)
const tableText = (b: NewsBlock) => (b.t === 'table' ? [b.head ?? [], ...(b.rows ?? [])] : b.rows ?? []).map(r => r.join(' | ')).join('\n')
function setTable(b: NewsBlock, v: string) {
  const lines = v.split('\n').map(s => s.trim()).filter(Boolean).map(s => s.split('|').map(c => c.trim()))
  if (b.t === 'table') { b.head = lines[0] ?? []; b.rows = lines.slice(1) } else b.rows = lines.map(r => [r[0] ?? '', r[1] ?? '0'])
}
async function pickBodyPicture(b: NewsBlock, e: Event) {
  const file = (e.target as HTMLInputElement).files?.[0]
  ;(e.target as HTMLInputElement).value = ''
  if (!file) return
  state.uploading = 'body'
  try { const p = await bodyPicture(file); b.url = p.url; b.w = p.w; b.h = p.h } catch (err) { state.error = deskError(err) }
  state.uploading = ''
}

// ---- sources ----
function fromLibrary(s: NewsSource, id: number) {
  const x = library.value.find(l => l.id === id)
  // the library's address replaces the one the library gave before (an
  // address written by hand, a story's own, stays); none picked takes off
  // what the library gave (review 5b80f72 F07b-2)
  const was = library.value.find(l => l.id === s.source_id)
  if (!x) {
    if (was) { if (s.name === was.name) s.name = ''; if (s.url === was.url) s.url = '' }
    s.source_id = undefined; return
  }
  s.source_id = x.id; s.name = x.name; s.url = !s.url || (was && s.url === was.url) ? x.url : s.url; s.lang = x.lang || undefined
}

// ---- the cover ----
const cover = reactive({ kind: 'own', credit: '' })
async function pickCover(e: Event) {
  const file = (e.target as HTMLInputElement).files?.[0]
  ;(e.target as HTMLInputElement).value = ''
  if (!file) return
  state.uploading = 'cover'; state.error = ''
  try { f.cover = await coverFrom(file, cover.kind, cover.credit.trim()) } catch (err) { state.error = deskError(err) }
  state.uploading = ''
}
async function makeTitleCover() {
  if (!f.title.trim()) { state.error = t('ad.nw.title_first'); return }
  state.uploading = 'cover'; state.error = ''
  try { f.cover = await titleCover(f.title.trim(), section.value?.name ?? '') } catch (err) { state.error = deskError(err) }
  state.uploading = ''
}

// ---- the likeness check (§4.5), as the editor writes ----
const similar = ref<string[]>([])
let timer = 0
watch(() => [f.refs, JSON.stringify(f.body)], () => {
  clearTimeout(timer)
  timer = window.setTimeout(async () => {
    if (!f.refs.trim()) { similar.value = []; return }
    try { similar.value = await similarSentences(f.refs, clean().body) } catch { /* shown when saved */ }
  }, 900)
})

// ---- what it lacks, as far as this page can tell; the server says the rest ----
const needsReview = computed(() => !!section.value && (section.value.review || section.value.alert) || f.sensitive.length > 0 || f.push)
const missing = computed(() => {
  const m: string[] = []
  if (!f.title.trim() || len(f.title) > TITLE_MAX) m.push('title')
  if (len(f.dek) > DEK_MAX || isLink.value && !f.dek.trim()) m.push('dek')
  if (isLink.value) { if (!f.link_url.trim()) m.push('link') } else if (bodyRunes.value < lim.value[0] || bodyRunes.value > lim.value[1]) m.push('body')
  const imp = f.impact.filter(x => x.trim()).length
  if (f.kind === 'report' && (imp < 2 || imp > IMPACT_MAX)) m.push('impact')
  if (!f.sources.some(s => s.name.trim())) m.push('sources')
  if (isRepost.value && !fullLicenses.value.some(l => l.id === f.license_id && l.usable)) m.push('license')
  if (!f.cover && f.kind === 'report') m.push('cover')
  if (f.cover && !['own', 'title'].includes(f.cover.credit_kind) && !f.cover.credit) m.push('cover_credit')
  if (!isLink.value && f.body.some(b => b.t === 'img' && !b.credit?.trim())) m.push('img_credit')
  if (checksOf(f.kind).some(k => !f.checks[k]) || f.used_ai && !f.checks.ai) m.push('checks')
  if (f.facts.some(x => !x.ok)) m.push('facts')
  if ((f.kind === 'report' || f.kind === 'brief') && similar.value.length) m.push('similar')
  if (f.scope === 'country' && !f.country || f.scope === 'city' && !f.plaza_id) m.push('where')
  if (!section.value) m.push('section')
  return m
})

// what goes to the server: empty rows left out
function clean(): NewsIn {
  const link = f.kind === 'link'
  return {
    ...f,
    title: f.title.trim(), dek: f.dek.trim(),
    body: link ? [] : f.body.filter(b => b.t === 'img' ? !!b.url : b.t === 'store' ? !!b.id : b.t === 'ul' ? !!b.items?.length
      : b.t === 'table' || b.t === 'bars' ? !!b.rows?.length : !!b.x?.trim())
      .map(b => b.t === 'store' ? { t: 'store', id: Number(b.id) } : b),
    impact: link ? [] : f.impact.map(x => x.trim()).filter(Boolean),
    cover: link ? null : f.cover,
    link_url: link ? f.link_url.trim() : '',
    license_id: f.kind === 'repost' ? f.license_id : 0,
    sources: f.sources.filter(s => s.name.trim() || s.url.trim()).map(s => ({ ...s, name: s.name.trim(), url: s.url.trim(), title: s.title?.trim() })),
    comment_mode: f.comment_mode || section.value?.comment_mode || 'open',
    comment_days: f.comment_days ?? 7,
    plaza_id: f.scope === 'city' ? f.plaza_id : 0,
    country: f.scope === 'global' ? '' : f.country,
  }
}

async function run(step: () => Promise<NewsDeskArticle | void>) {
  state.busy = true; state.error = ''; state.saved = false
  try {
    const x = await step()
    if (x) {
      const wasNew = isNew.value
      fill(x)
      state.saved = true
      if (wasNew) {
        state.dirty = false
        moving = true
        try { await router.replace(`/admin/news/${x.id}`) } finally { moving = false }
      }
    }
  } catch (e) { state.error = deskError(e) }
  state.busy = false
}
const save = () => run(() => saveArticle(a.value?.id ?? 0, clean()))
// a step goes after what is on the page is saved
const step = (s: NewsStep, body: { note?: string; reason?: string } = {}) => run(async () => {
  let x = a.value
  if (editable.value && (state.dirty || !x)) x = await saveArticle(x?.id ?? 0, clean())
  if (!x) return
  if (state.dirty) fill(x)
  return stepArticle(x.id, s, body)
})
function publish() {
  if (!f.publish_at && !confirm(t('ad.nw.publish_ask'))) return
  void step(needsReview.value ? 'submit' : 'publish')
}
function sendBack() {
  const note = prompt(t('ad.nw.return_ask'))
  if (note !== null) void step('return', { note })
}
function takeDown() {
  const reason = prompt(t('ad.nw.remove_ask'))
  if (reason) void step('remove', { reason })
}
async function drop() {
  if (!a.value || !confirm(t('ad.nw.delete_ask'))) return
  try { await deleteDraft(a.value.id); state.dirty = false; await router.replace('/admin/news') } catch (e) { state.error = deskError(e) }
}
async function copy() {
  if (!a.value) return
  try { const { id } = await copyArticle(a.value.id); state.dirty = false; await router.push(`/admin/news/${id}`) } catch (e) { state.error = deskError(e) }
}
// a new story: the first open section and its place
function startNew() {
  Object.assign(f, blank())
  const sec = info.value?.sections.find(s => s.active)
  f.section_id = sec?.id ?? 0
  f.country = info.value?.countries[0] ?? ''
  if (sec?.scope === 'global') f.scope = 'global'
}
// another story on this same page (写新稿, a copy): nothing of the one before
// stays, its comments, the AI draft, the tab (review 5b80f72 F07b-10)
function forget() {
  a.value = null
  similar.value = []; comments.value = null; Object.assign(answer, { to: 0, body: '' }); draft.value = null
  tab.value = 'write'; cfilter.value = ''; Object.assign(mode, { mode: 'open', until: '' })
  state.saved = false; state.error = ''
}
watch(() => props.id, async v => {
  if (v && a.value?.id === Number(v)) return
  forget()
  if (!v) { startNew(); setTimeout(() => { state.dirty = false }); return }
  try { fill(await deskArticle(Number(v))) } catch (e) { state.error = deskError(e) }
})

// ---- comments ----
const mode = reactive({ mode: 'open', until: '' })
const comments = ref<NewsDeskComment[] | null>(null)
const cfilter = ref(''), answer = reactive({ to: 0, body: '' })
async function loadComments() {
  if (!a.value) return
  try { comments.value = await deskComments(a.value.id, cfilter.value) } catch (e) { state.error = deskError(e) }
}
watch([tab, cfilter], () => { if (tab.value === 'comments') void loadComments() })
async function cAct(f: () => Promise<unknown>) {
  state.error = ''
  try { await f(); await loadComments() } catch (e) { state.error = deskError(e) }
}
// the form says so too, or the next save of the story sets it back (review
// 5b80f72 F07b-9); a story with nothing else changed stays "saved"
const saveMode = () => cAct(async () => {
  await setCommentMode(a.value!.id, mode.mode, iso(mode.until))
  a.value!.comment_mode = mode.mode as NewsIn['comment_mode']
  const was = state.dirty
  f.comment_mode = mode.mode as NewsIn['comment_mode']
  await nextTick()
  state.dirty = was
})
const sendAnswer = () => cAct(async () => { await replyComment(a.value!.id, answer.body.trim(), answer.to); answer.body = ''; answer.to = 0 })
const whoIs = (c: NewsDeskComment) => c.author.kind === 'editor' ? (c.editor ? t('ad.nw.c.by_editor', { name: c.editor }) : t('ad.nw.brand')) : c.author.name

// ---- "AI 初稿" (§6.3): from the reference text; every line is the editor's to check ----
const draft = ref<NewsDraft | null>(null), drafting = ref(false), pickTitle = ref(0)
async function askDraft() {
  if (!f.refs.trim()) { state.error = t('ad.nw.ai.need_refs'); return }
  drafting.value = true; state.error = ''
  try { draft.value = await draftNews({ kind: f.kind === 'brief' ? 'brief' : 'report', refs: f.refs, sources: clean().sources }); pickTitle.value = 0 }
  catch (e) { state.error = deskError(e) }
  drafting.value = false
}
function useDraft() {
  const d = draft.value
  if (!d) return
  const has = f.title.trim() || f.dek.trim() || bodyRunes.value > 0
  if (has && !confirm(t('ad.nw.ai.replace_ask'))) return
  f.title = d.titles[pickTitle.value] ?? d.titles[0] ?? f.title
  f.dek = d.dek
  f.body = d.body.length ? d.body.map(b => ({ ...b })) : [{ t: 'p', x: '' }]
  if (f.kind === 'report') f.impact = d.impact.length ? [...d.impact] : ['', '']
  f.facts = d.facts.map(x => ({ x: x.x, ok: false }))
  f.used_ai = true
  draft.value = null
}

// ---- the preview ----
const searchTitle = computed(() => f.title + ' - ' + t('ad.nw.brand'))
</script>

<template>
  <div class="page nwe" data-testid="news-edit">
    <div class="row between head">
      <span class="row"><router-link to="/admin/news" class="btn link">{{ t('ad.nw.back') }}</router-link>
        <b>{{ isNew ? t('ad.nw.new') : t('ad.nw.edit') }}</b>
        <span v-if="a" class="st" :data-st="a.status" data-testid="news-edit-status">{{ t('ad.nw.st.' + a.status) }}</span>
        <small v-if="a" class="muted">{{ a.author.name }}<template v-if="a.reviewer"> · {{ t('ad.nw.reviewer', { name: a.reviewer }) }}</template></small></span>
      <span class="row">
        <a v-if="a?.link" :href="a.link" target="_blank" rel="noopener" class="btn sm">{{ t('ad.nw.open_page') }} ↗</a>
        <button v-if="a" type="button" class="btn sm" @click="copy">{{ t('ad.nw.copy') }}</button>
      </span>
    </div>
    <div class="seg light tabs">
      <button v-for="x in (['write', 'preview', 'comments', 'versions'] as const)" :key="x" type="button" :class="{ on: tab === x }" :disabled="x !== 'write' && x !== 'preview' && !a"
        :data-tab="x" @click="tab = x">{{ t('ad.nw.t.' + x) }}<template v-if="x === 'comments' && a?.comments"> {{ a.comments }}</template></button>
    </div>
    <div v-if="state.error" class="banner bad" data-testid="news-edit-error">{{ state.error }}</div>
    <div v-if="a?.review_note && a.status === 'draft'" class="banner warn">{{ t('ad.nw.returned', { note: a.review_note }) }}</div>
    <div v-if="a?.status === 'removed'" class="banner bad">{{ t('ad.nw.removed_why', { why: a.removed_reason }) }}</div>

    <div v-show="tab === 'write'" class="cols">
      <fieldset class="left" :disabled="!editable">
        <section class="card grid2">
          <label>{{ t('ad.nw.f.kind') }}<select v-model="f.kind" :disabled="out" data-testid="nf-kind"><option v-for="k in KINDS" :key="k" :value="k">{{ t('ad.nw.k.' + k) }}</option></select></label>
          <label>{{ t('ad.nw.f.section') }}<select v-model.number="f.section_id" data-testid="nf-section">
            <option v-for="s in info?.sections.filter(s => s.active || s.id === f.section_id) ?? []" :key="s.id" :value="s.id">{{ s.name }}</option></select></label>
          <label>{{ t('ad.nw.f.scope') }}<select v-model="f.scope" data-testid="nf-scope"><option v-for="s in SCOPES" :key="s" :value="s">{{ t('ad.nw.sc.' + s) }}</option></select></label>
          <label v-if="f.scope !== 'global'">{{ t('ad.nw.f.country') }}<select v-model="f.country" data-testid="nf-country">
            <option value="">—</option><option v-for="c in info?.countries ?? []" :key="c" :value="c">{{ countryName(c) }} {{ c }}</option></select></label>
          <label v-if="f.scope === 'city'">{{ t('ad.nw.f.city') }}<select v-model.number="f.plaza_id" data-testid="nf-city">
            <option :value="0">—</option><option v-for="p in places" :key="p.id" :value="p.id">{{ p.name }}</option></select></label>
          <label>{{ t('ad.nw.f.weight') }}<select v-model="f.weight"><option v-for="w in WEIGHTS" :key="w" :value="w">{{ t('ad.nw.w.' + w) }}</option></select></label>
          <label>{{ t('ad.nw.f.pin') }}<input v-model="pinnedUntil" type="datetime-local" /></label>
          <label>{{ t('ad.nw.f.lang') }}<select v-model="f.lang" :disabled="out"><option value="zh">中文</option><option value="en">English</option></select></label>
          <label>{{ t('ad.nw.f.topic') }}<select v-model.number="f.topic_id" data-testid="nf-topic"><option :value="0">—</option>
            <option v-for="x in topics" :key="x.id" :value="x.id">{{ x.name }}</option></select></label>
          <template v-if="isRepost">
            <label class="full">{{ t('ad.nw.f.license') }}<select v-model.number="f.license_id" data-testid="nf-license"><option :value="0">—</option>
              <option v-for="l in fullLicenses" :key="l.id" :value="l.id">{{ l.source }} · {{ l.starts_on }} – {{ l.ends_on || t('ad.nw.s.no_end') }}</option></select></label>
            <p v-if="!fullLicenses.length" class="full small warnc">{{ t('ad.nw.f.license_none') }}</p>
            <p class="full small muted">{{ t('ad.nw.f.repost_hint') }}</p>
          </template>
          <template v-if="isLink">
            <label class="full">{{ t('ad.nw.f.link') }}<input v-model="f.link_url" type="url" placeholder="https://" data-testid="nf-link" /></label>
            <p class="full small muted">{{ t('ad.nw.f.link_hint') }}</p>
          </template>
        </section>

        <section class="card">
          <label class="full">{{ t('ad.nw.f.title') }} <small class="cnt" :class="{ over: len(f.title) > TITLE_MAX }">{{ t('ad.nw.count', { n: len(f.title), max: TITLE_MAX }) }}</small>
            <input v-model="f.title" class="big" :maxlength="TITLE_MAX + 10" data-testid="nf-title" /></label>
          <label class="full">{{ t('ad.nw.f.dek') }} <small class="cnt" :class="{ over: len(f.dek) > DEK_MAX }">{{ t('ad.nw.count', { n: len(f.dek), max: DEK_MAX }) }}</small>
            <textarea v-model="f.dek" rows="2" data-testid="nf-dek"></textarea></label>
        </section>

        <section v-if="!isLink" class="card blocks">
          <div class="row between"><b>{{ t('ad.nw.f.body') }}</b>
            <small class="cnt" :class="{ over: bodyRunes < lim[0] || bodyRunes > lim[1] }" data-testid="nf-body-count">{{ t('ad.nw.body_count', { n: bodyRunes, min: lim[0], max: lim[1] }) }}</small></div>
          <div v-for="(b, i) in f.body" :key="i" class="blk" :data-t="b.t">
            <span class="bt">{{ t('ad.nw.b.' + b.t) }}</span>
            <textarea v-if="b.t === 'p'" v-model="b.x" rows="4" data-testid="nf-p"></textarea>
            <input v-else-if="b.t === 'h'" v-model="b.x" class="h" />
            <textarea v-else-if="b.t === 'ul'" :value="itemsText(b)" rows="4" :placeholder="t('ad.nw.b.ul_ph')" @change="setItems(b, ($event.target as HTMLTextAreaElement).value)"></textarea>
            <template v-else-if="b.t === 'quote'"><textarea v-model="b.x" rows="3"></textarea><input v-model="b.by" :placeholder="t('ad.nw.b.by')" /></template>
            <template v-else-if="b.t === 'img'">
              <img v-if="b.url" :src="b.url" alt="" class="pv" />
              <input type="file" accept="image/*" @change="pickBodyPicture(b, $event)" />
              <input v-model="b.x" :placeholder="t('ad.nw.b.caption')" /><input v-model="b.credit" :placeholder="t('ad.nw.f.credit')" />
            </template>
            <input v-else-if="b.t === 'store'" v-model.number="b.id" type="number" min="1" :placeholder="t('ad.nw.b.store_id')" />
            <template v-else-if="b.t === 'table' || b.t === 'bars'">
              <input v-model="b.x" :placeholder="t('ad.nw.b.table_cap')" />
              <textarea :value="tableText(b)" rows="6" :placeholder="t(b.t === 'table' ? 'ad.nw.b.table_ph' : 'ad.nw.b.bars_ph')" data-testid="nf-table"
                @change="setTable(b, ($event.target as HTMLTextAreaElement).value)"></textarea>
            </template>
            <span class="bops"><button type="button" class="btn link sm" :title="t('ad.nw.b.up')" @click="move(i, -1)">↑</button>
              <button type="button" class="btn link sm" :title="t('ad.nw.b.down')" @click="move(i, 1)">↓</button>
              <button type="button" class="btn link sm" :title="t('ad.nw.b.del')" @click="f.body.splice(i, 1)">✕</button></span>
          </div>
          <div class="row adds"><span class="muted small">{{ t('ad.nw.add') }}</span>
            <button v-for="k in (['p', 'h', 'ul', 'quote', 'img', 'store', 'table', 'bars'] as const)" :key="k" type="button" class="btn sm" :data-add="k" @click="addBlock(k)">{{ t('ad.nw.b.' + k) }}</button></div>
        </section>

        <section v-if="!isLink" class="card">
          <b>{{ t('ad.nw.f.impact') }}</b><small class="muted">{{ t('ad.nw.f.impact_hint') }}</small>
          <div v-for="(_, i) in f.impact" :key="i" class="row line"><input v-model="f.impact[i]" class="grow" data-testid="nf-impact" />
            <button type="button" class="btn link sm" @click="f.impact.splice(i, 1)">✕</button></div>
          <button v-if="f.impact.length < IMPACT_MAX" type="button" class="btn sm add1" @click="f.impact.push('')">{{ t('ad.nw.add') }}</button>
        </section>

        <section class="card">
          <b>{{ t('ad.nw.f.sources') }}</b>
          <div v-for="(s, i) in f.sources" :key="i" class="src">
            <select :value="s.source_id ?? 0" @change="fromLibrary(s, Number(($event.target as HTMLSelectElement).value))">
              <option :value="0">{{ t('ad.nw.src.pick') }}</option><option v-for="l in library" :key="l.id" :value="l.id">{{ l.name }}</option></select>
            <input v-model="s.name" :placeholder="t('ad.nw.src.name')" data-testid="nf-src-name" />
            <input v-model="s.url" :placeholder="t('ad.nw.src.url')" data-testid="nf-src-url" />
            <input v-model="s.title" :placeholder="t('ad.nw.src.title')" />
            <select v-model="s.use"><option v-for="u in SOURCE_USES" :key="u" :value="u">{{ t('ad.nw.use.' + u) }}</option></select>
            <button type="button" class="btn link sm" @click="f.sources.splice(i, 1)">✕</button>
          </div>
          <button type="button" class="btn sm add1" @click="f.sources.push({ name: '', url: '', title: '', use: 'ref' })">{{ t('ad.nw.add') }}</button>
          <label v-if="!isLink" class="full">{{ t('ad.nw.f.refs') }}<textarea v-model="f.refs" rows="4" :placeholder="t('ad.nw.f.refs_ph')" data-testid="nf-refs"></textarea></label>
          <div v-if="info?.ai_draft && (f.kind === 'report' || f.kind === 'brief') && editable" class="ai" data-testid="nf-ai">
            <div class="row"><button type="button" class="btn sm" :disabled="drafting" data-testid="nf-ai-draft" @click="askDraft">✦ {{ drafting ? t('ad.nw.ai.busy') : t('ad.nw.ai.draft') }}</button>
              <small class="muted">{{ t('ad.nw.ai.hint') }}</small></div>
            <div v-if="draft" class="draft" data-testid="nf-ai-result">
              <b>{{ t('ad.nw.ai.titles') }}</b>
              <label v-for="(x, i) in draft.titles" :key="i" class="chk"><input v-model="pickTitle" type="radio" :value="i" /> {{ x }}</label>
              <p class="dek">{{ draft.dek }}</p>
              <p v-for="(b, i) in draft.body" :key="i" class="small">{{ b.x ?? (b.items ?? []).join(' / ') }}</p>
              <ul v-if="draft.impact.length" class="small"><li v-for="(x, i) in draft.impact" :key="i">{{ x }}</li></ul>
              <b>{{ t('ad.nw.facts') }}</b>
              <ul class="small"><li v-for="(x, i) in draft.facts" :key="i">{{ x.x }}</li></ul>
              <div class="row"><button type="button" class="btn primary sm" data-testid="nf-ai-use" @click="useDraft">{{ t('ad.nw.ai.use') }}</button>
                <button type="button" class="btn sm" @click="draft = null">{{ t('cancel') }}</button></div>
            </div>
          </div>
        </section>

        <section v-if="!isLink" class="card">
          <b>{{ t('ad.nw.f.cover') }}</b><small class="muted">{{ t('ad.nw.cover.hint') }}</small>
          <div class="cvr">
            <div v-if="f.cover" class="cv"><img :src="f.cover.url" alt="" data-testid="nf-cover" /></div>
            <div class="grid2">
              <label>{{ t('ad.nw.f.credit') }}<select v-if="f.cover" v-model="f.cover.credit_kind"><option v-for="k in CREDIT_KINDS" :key="k" :value="k">{{ t('ad.nw.cr.' + k) }}</option></select>
                <select v-else v-model="cover.kind"><option v-for="k in CREDIT_KINDS.filter(k => k !== 'title')" :key="k" :value="k">{{ t('ad.nw.cr.' + k) }}</option></select></label>
              <label>{{ t('ad.nw.f.credit_name') }}<input v-if="f.cover" v-model="f.cover.credit" /><input v-else v-model="cover.credit" /></label>
            </div>
            <div class="row">
              <label class="btn sm">{{ t('ad.nw.cover.upload') }}<input type="file" accept="image/*" hidden data-testid="nf-cover-file" @change="pickCover" /></label>
              <button type="button" class="btn sm" data-testid="nf-title-cover" @click="makeTitleCover">{{ t('ad.nw.cover.title') }}</button>
              <button v-if="f.cover" type="button" class="btn link sm" @click="f.cover = null">{{ t('ad.nw.cover.drop') }}</button>
              <small v-if="state.uploading" class="muted">{{ t('ad.nw.uploading') }}</small>
            </div>
          </div>
        </section>

        <section class="card grid2">
          <div class="full"><b>{{ t('ad.nw.f.sensitive') }}</b>
            <label v-for="s in SENSITIVE" :key="s" class="chk"><input type="checkbox" :checked="f.sensitive.includes(s)" :data-sens="s" @change="toggle(f.sensitive, s)" /> {{ t('ad.nw.sens.' + s) }}</label></div>
          <label>{{ t('ad.nw.f.comments') }}<select v-model="f.comment_mode"><option value="">{{ section ? t('ad.nw.mode.' + section.comment_mode) + ' · ' + t('ad.nw.by_section') : '—' }}</option>
            <option v-for="m in MODES" :key="m" :value="m">{{ t('ad.nw.mode.' + m) }}</option></select></label>
          <label>{{ t('ad.nw.f.comment_days') }}<input v-model.number="f.comment_days" type="number" min="0" max="365" /></label>
          <label v-if="!out || a?.status === 'scheduled'">{{ t('ad.nw.f.publish_at') }}<input v-model="publishAt" type="datetime-local" data-testid="nf-publish-at" /></label>
          <label class="chk"><input v-model="f.used_ai" type="checkbox" /> {{ t('ad.nw.f.used_ai') }}</label>
          <!-- 推送 (§5.7): a safety alert, ticked by one who may review; another reviews it before it goes -->
          <label v-if="f.push || section?.alert && (info?.admin || info?.can_review)" class="chk full"><input v-model="f.push" type="checkbox" data-testid="nf-push"
            :disabled="!info?.admin && !info?.can_review" /> {{ t('ad.nw.f.push') }}</label>
        </section>

        <section v-if="a?.status === 'published'" class="card">
          <label class="full">{{ t('ad.nw.f.correction') }}<textarea v-model="f.correction" rows="2" data-testid="nf-correction"></textarea></label>
          <label class="full">{{ t('ad.nw.f.note') }}<input v-model="f.note" /></label>
        </section>
      </fieldset>

      <aside class="side">
        <section class="card">
          <b>{{ t('ad.nw.checks') }}</b>
          <label v-for="k in checksOf(f.kind)" :key="k" class="chk"><input v-model="f.checks[k]" type="checkbox" :disabled="!editable" :data-check="k" /> {{ t('ad.nw.chk.' + k) }}</label>
          <label v-if="f.used_ai" class="chk"><input v-model="f.checks.ai" type="checkbox" :disabled="!editable" data-check="ai" /> {{ t('ad.nw.chk.ai') }}</label>
        </section>
        <section v-if="f.facts.length" class="card" data-testid="nf-facts">
          <b>{{ t('ad.nw.facts') }}</b><small class="muted">{{ t('ad.nw.facts_hint') }}</small>
          <label v-for="(x, i) in f.facts" :key="i" class="chk"><input v-model="x.ok" type="checkbox" :disabled="!editable" data-testid="nf-fact" /> {{ x.x }}</label>
        </section>
        <section v-if="f.kind === 'report' || f.kind === 'brief'" class="card">
          <b>{{ t('ad.nw.similar') }}</b>
          <p v-if="!similar.length" class="small ok">✓ {{ t('ad.nw.similar_none') }}</p>
          <template v-else><p class="small bad">{{ t('ad.nw.similar_some') }}</p>
            <ul class="sim" data-testid="nf-similar"><li v-for="(s, i) in similar" :key="i">{{ s }}</li></ul></template>
        </section>
        <section class="card">
          <p v-if="!missing.length" class="ok small" data-testid="nf-ready">✓ {{ t('ad.nw.ready') }}</p>
          <p v-else class="small warnc" data-testid="nf-missing">{{ t('ad.nw.not_ready', { what: missing.map(missingWord).join('、') }) }}</p>
          <p v-if="needsReview" class="small warnc">{{ t('ad.nw.needs_review') }}</p>
          <div class="acts">
            <template v-if="editable">
              <button type="button" class="btn" :disabled="state.busy" data-testid="nf-save" @click="save">{{ out ? t('ad.nw.save_changes') : t('ad.nw.save') }}</button>
              <button v-if="!a || a.status === 'draft'" type="button" class="btn primary" :disabled="state.busy" data-testid="nf-publish" @click="publish">
                {{ needsReview ? t('ad.nw.submit') : f.publish_at ? t('ad.nw.schedule') : t('ad.nw.publish') }}</button>
            </template>
            <template v-if="a?.status === 'review' && a.may_approve">
              <button type="button" class="btn primary" :disabled="state.busy" data-testid="nf-approve" @click="step('approve')">{{ t('ad.nw.approve') }}</button>
              <button type="button" class="btn" :disabled="state.busy" data-testid="nf-return" @click="sendBack">{{ t('ad.nw.return') }}</button>
            </template>
            <button v-if="a?.status === 'scheduled' && a.may_edit" type="button" class="btn" :disabled="state.busy" @click="step('unschedule')">{{ t('ad.nw.unschedule') }}</button>
            <button v-if="a && (a.status === 'published' || a.status === 'scheduled') && a.may_remove" type="button" class="btn danger" :disabled="state.busy" data-testid="nf-remove" @click="takeDown">{{ t('ad.nw.remove') }}</button>
            <button v-if="a?.status === 'draft' && a.may_edit" type="button" class="btn link" :disabled="state.busy" @click="drop">{{ t('ad.nw.delete') }}</button>
          </div>
          <small v-if="state.saved" class="ok">✓ {{ t('ad.nw.saved') }}</small>
          <small v-if="a" class="muted">{{ t('ad.nw.times', { made: fmtDateTime(a.created_at), changed: fmtDateTime(a.updated_at) }) }}</small>
          <small v-if="a?.published_at" class="muted">{{ t('ad.nw.col.time') }} {{ fmtDateTime(a.published_at) }}</small>
        </section>
      </aside>
    </div>

    <div v-if="tab === 'preview'" class="cols pv-cols" data-testid="news-preview">
      <section class="card">
        <b>{{ t('ad.nw.pv.search') }}</b>
        <div class="serp"><cite>{{ a?.link || '/news/…' }}</cite><h3>{{ searchTitle }}</h3><p>{{ f.dek }}</p></div>
        <small v-if="len(searchTitle) > 32" class="warnc">{{ t('ad.nw.title_long') }}</small>
        <b>{{ t('ad.nw.pv.share') }}</b>
        <div class="share"><img v-if="f.cover" :src="f.cover.url" alt="" /><span><small>{{ t('ad.nw.brand') }}</small><b>{{ f.title }}</b><em>{{ f.dek }}</em></span></div>
      </section>
      <section class="card phone">
        <b>{{ t('ad.nw.pv.page') }}</b>
        <article>
          <small class="sec">{{ section?.name }}</small>
          <h1>{{ f.title }}</h1><p class="dek">{{ f.dek }}</p>
          <img v-if="f.cover" :src="f.cover.url" alt="" />
          <template v-for="(b, i) in f.body" :key="i">
            <p v-if="b.t === 'p'">{{ b.x }}</p><h2 v-else-if="b.t === 'h'">{{ b.x }}</h2>
            <ul v-else-if="b.t === 'ul'"><li v-for="(it, j) in b.items" :key="j">{{ it }}</li></ul>
            <blockquote v-else-if="b.t === 'quote'">“{{ b.x }}” <cite>{{ b.by }}</cite></blockquote>
            <img v-else-if="b.t === 'img' && b.url" :src="b.url" alt="" />
            <table v-else-if="b.t === 'table'" class="tbl"><caption v-if="b.x">{{ b.x }}</caption>
              <thead><tr><th v-for="(h, j) in b.head" :key="j">{{ h }}</th></tr></thead>
              <tbody><tr v-for="(r, j) in b.rows" :key="j"><td v-for="(c, k) in r" :key="k">{{ c }}</td></tr></tbody></table>
            <div v-else-if="b.t === 'bars'" class="bars"><div v-for="(r, j) in b.rows" :key="j" class="bar">
              <span>{{ r[0] }}</span><i><s :style="{ width: Math.min(100, Number(r[1]) || 0) + '%' }"></s></i><span>{{ r[1] }}%</span></div></div>
          </template>
          <div v-if="f.impact.some(x => x.trim())" class="impact"><b>{{ t('ad.nw.f.impact') }}</b><ul><li v-for="(x, i) in f.impact.filter(x => x.trim())" :key="i">{{ x }}</li></ul></div>
        </article>
      </section>
    </div>

    <div v-if="tab === 'comments' && a" class="cmt" data-testid="news-desk-comments">
      <section class="card mbar">
        <label>{{ t('ad.nw.c.mode') }}<select v-model="mode.mode"><option v-for="m in MODES" :key="m" :value="m">{{ t('ad.nw.mode.' + m) }}</option></select></label>
        <label>{{ t('ad.nw.c.until') }}<input v-model="mode.until" type="datetime-local" /></label>
        <button type="button" class="btn sm" @click="saveMode">{{ t('ad.nw.c.set') }}</button>
        <span class="grow"></span>
        <select v-model="cfilter"><option value="">{{ t('ad.nw.c.all') }}</option><option value="pending">{{ t('ad.nw.c.waiting') }}</option>
          <option value="published">{{ t('ad.nw.c.st.published') }}</option><option value="folded">{{ t('ad.nw.c.st.folded') }}</option></select>
      </section>
      <section v-if="a.status === 'published'" class="card answer">
        <small v-if="answer.to" class="muted">{{ t('ad.nw.c.reply') }} #{{ answer.to }} <button type="button" class="btn link sm" @click="answer.to = 0">✕</button></small>
        <textarea v-model="answer.body" rows="2" maxlength="1000" :placeholder="t('ad.nw.c.reply_ph')" data-testid="nc-answer"></textarea>
        <button type="button" class="btn primary sm" :disabled="!answer.body.trim()" data-testid="nc-send" @click="sendAnswer">{{ t('ad.nw.c.send') }}</button>
      </section>
      <p v-if="comments && !comments.length" class="muted">{{ t('ad.nw.c.none') }}</p>
      <div v-for="c in comments ?? []" :key="c.id" class="card cm" data-testid="nc-row" :data-id="c.id" :data-status="c.status" :class="{ sub: c.parent_id }">
        <div class="row between"><b>{{ whoIs(c) }}</b><small class="muted">{{ fmtDateTime(c.at) }}</small></div>
        <p>{{ c.body }}</p>
        <div class="row small">
          <span class="st" :data-st="c.status">{{ t('ad.nw.c.st.' + c.status) }}</span>
          <i v-if="c.picked" class="tag gold">{{ t('ad.nw.c.pick') }}</i>
          <span v-if="c.reports" class="bad">{{ t('ad.nw.c.reports', { n: c.reports }) }}</span>
          <span class="muted">♥ {{ c.likes }}</span>
          <span class="grow"></span>
          <!-- an editor lets out what waits for the news's own review; the rest is the platform's (R24) -->
          <button v-if="info?.admin ? c.status === 'pending' || c.status === 'checking' : c.status === 'pending' && (c.sources ?? []).every(x => x === 'news_review')"
            type="button" class="btn sm" data-testid="nc-approve" @click="cAct(() => approveComment(a!.id, c.id))">{{ t('ad.nw.c.approve') }}</button>
          <small v-else-if="c.status === 'pending' || c.status === 'checking'" class="muted" data-testid="nc-platform">{{ t('ad.nw.c.platform') }}</small>
          <button v-if="c.status === 'published' && !c.parent_id" type="button" class="btn sm" data-testid="nc-pick" @click="cAct(() => pickComment(a!.id, c.id, !c.picked))">{{ c.picked ? t('ad.nw.c.unpick') : t('ad.nw.c.pick') }}</button>
          <button v-if="c.status === 'published' && a.status === 'published'" type="button" class="btn sm" @click="answer.to = c.id">{{ t('ad.nw.c.reply') }}</button>
          <button v-if="c.status !== 'removed' && c.author.kind !== 'editor'" type="button" class="btn sm danger" data-testid="nc-hide" @click="cAct(() => hideComment(a!.id, c.id))">{{ t('ad.nw.c.hide') }}</button>
        </div>
      </div>
    </div>

    <div v-if="tab === 'versions' && a" class="card">
      <p v-if="!a.versions.length" class="muted">{{ t('ad.nw.v.none') }}</p>
      <div v-for="v in a.versions" :key="v.id" class="ver"><small class="muted">{{ t('ad.nw.v.by', { by: v.by, at: fmtDateTime(v.at) }) }}</small>
        <b>{{ v.title }}</b><span v-if="v.note">{{ v.note }}</span></div>
      <template v-if="a.corrections.length"><b>{{ t('ad.nw.corrections') }}</b>
        <div v-for="(c, i) in a.corrections" :key="i" class="ver"><small class="muted">{{ fmtDateTime(c.at) }}</small><span>{{ c.note }}</span></div></template>
    </div>
  </div>
</template>

<style scoped>
.nwe { display: grid; gap: 12px; }
.row { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.between { justify-content: space-between; }
.grow { flex: 1; }
.head b { font-size: 17px; }
.tabs { display: flex; gap: 4px; width: fit-content; }
.cols { display: grid; grid-template-columns: minmax(0, 1fr) 320px; gap: 14px; align-items: start; }
@media (max-width: 1000px) { .cols { grid-template-columns: minmax(0, 1fr); } }
.left { display: grid; gap: 12px; border: 0; padding: 0; margin: 0; min-width: 0; }
.side { display: grid; gap: 12px; position: sticky; top: 12px; }
.card { display: grid; gap: 8px; }
.grid2 { display: grid; grid-template-columns: repeat(auto-fill, minmax(180px, 1fr)); gap: 10px; }
.grid2 label, label.full { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.grid2 .full, label.full { grid-column: 1 / -1; }
.grid2 select, .grid2 input, label.full input, label.full textarea { width: 100%; color: var(--ink); }
textarea { font: inherit; resize: vertical; }
input.big { font-size: 17px; font-weight: 600; }
.cnt { color: var(--muted); font-weight: 400; }
.cnt.over { color: var(--bad); font-weight: 600; }
.blocks { gap: 10px; }
.blk { display: grid; grid-template-columns: 64px minmax(0, 1fr) auto; gap: 8px; align-items: start; }
.blk > textarea, .blk > input, .blk > img { grid-column: 2; }
.blk .bt { grid-row: span 4; font-size: 12px; color: var(--muted); padding-top: 6px; }
.blk .bops { grid-column: 3; grid-row: 1; display: flex; }
.blk .h { font-weight: 700; }
.blk .pv { display: block; max-width: 240px; height: auto; border-radius: 6px; }
.adds { gap: 6px; }
.line input { min-width: 0; }
.add1 { justify-self: start; }
.src { display: grid; grid-template-columns: 140px 1fr 1.4fr 1fr 100px auto; gap: 6px; }
@media (max-width: 1200px) { .src { grid-template-columns: 1fr 1fr; } }
.cvr { display: grid; gap: 8px; }
.cv { width: 100%; max-width: 480px; aspect-ratio: 16 / 9; border-radius: 8px; overflow: hidden; background: #eee; }
.cv img { display: block; width: 100%; height: 100%; object-fit: cover; }
.chk, .grid2 label.chk { display: inline-flex; gap: 6px; align-items: center; margin-inline-end: 12px; font-size: 13px; color: var(--ink); }
.grid2 label.chk { align-self: end; min-height: 36px; }
.grid2 .chk input { width: auto; }
.side .chk { display: flex; margin: 0; }
.sim { margin: 0; padding-inline-start: 1.2em; font-size: 13px; color: var(--bad); }
.ok { color: var(--ok); }
.bad { color: var(--bad); }
.warnc { color: #9a5b00; }
.acts { display: flex; flex-wrap: wrap; gap: 6px; }
.btn.danger { color: var(--bad); border-color: var(--bad); }
.st { font-size: 12px; border-radius: 4px; padding: 1px 6px; background: #eee; }
.st[data-st=review], .st[data-st=pending], .st[data-st=checking] { background: #fbe9c8; color: #9a5b00; }
.st[data-st=scheduled] { background: #e3edfb; color: #1f4f99; }
.st[data-st=published] { background: #e6f2e6; color: #2f6b2f; }
.st[data-st=removed], .st[data-st=folded] { background: #fde2e2; color: #9b1c1c; }
.pv-cols { grid-template-columns: minmax(0, 1fr) 390px; }
.serp { border: 1px solid var(--line); border-radius: 8px; padding: 10px 12px; max-width: 600px; }
.serp cite { font-size: 12px; color: #4d5156; font-style: normal; }
.serp h3 { margin: 4px 0; color: #1a0dab; font-size: 18px; font-weight: 400; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 560px; }
.serp p { margin: 0; font-size: 13px; color: #4d5156; }
.share { display: flex; max-width: 420px; border-radius: 10px; overflow: hidden; background: #e7f6e3; }
.share img { width: 120px; aspect-ratio: 1; object-fit: cover; }
.share span { display: grid; gap: 2px; padding: 8px 10px; font-size: 13px; }
.share em { font-style: normal; color: #555; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.phone article { border: 1px solid var(--line); border-radius: 18px; padding: 14px; display: grid; gap: 10px; font-size: 16px; line-height: 1.7; max-height: 720px; overflow: auto; }
.phone h1 { margin: 0; font-size: 21px; line-height: 1.4; }
.phone .dek { margin: 0; color: #6f5a4b; font-size: 14px; }
.phone .sec { color: var(--red, #9b1c1c); }
.phone img { width: 100%; border-radius: 6px; }
.phone p, .phone ul, .phone blockquote { margin: 0; }
.phone .impact { background: #fbf1df; border-radius: 10px; padding: 10px; font-size: 14px; }
.phone .tbl { width: 100%; border-collapse: collapse; font-size: 14px; }
.phone .tbl th, .phone .tbl td { text-align: start; padding: 4px 6px; border-bottom: 1px solid var(--line); }
.phone .bars { display: grid; gap: 6px; font-size: 14px; }
.phone .bar { display: grid; grid-template-columns: 6em 1fr 3em; gap: 8px; align-items: center; }
.phone .bar i { height: 10px; border-radius: 6px; background: #efe3d0; overflow: hidden; }
.phone .bar s { display: block; height: 100%; background: var(--red, #9b1c1c); }
.cmt { display: grid; gap: 10px; }
.mbar { display: flex; flex-wrap: wrap; gap: 10px; align-items: end; }
.mbar label { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.mbar select, .mbar input { width: auto; max-width: 100%; color: var(--ink); }
.answer textarea { width: 100%; }
.answer .btn { justify-self: end; }
.cm p { margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; }
.cm.sub { margin-inline-start: 28px; }
.ai { display: grid; gap: 8px; margin-top: 8px; }
.ai .draft { display: grid; gap: 6px; padding: 10px 12px; border: 1px dashed var(--line); border-radius: 8px; background: #fbf8f2; }
.ai .draft p, .ai .draft ul { margin: 0; }
.ai .draft .dek { color: #6f5a4b; }
.ver { display: grid; gap: 2px; padding: 6px 0; border-top: 1px solid var(--line); }
</style>

<script setup lang="ts">
// 写稿页 (docs/NEWS_DESK_DESIGN.md §4–§10, 效果图 news-desk-screens/02): the
// story in the middle as readers will see it — what it is, the title, the
// lead, the cover, the text in one run, "对你有什么影响", the sources — and
// beside it the checks, the settings, the AI helper and the versions. A
// draft (or one waiting for review) saves itself 2 seconds after the editor
// stops; one that is out waits for "更新…". The bar on top says where it
// stands and holds the one next step, which opens the publishing panel.
// Each save names the save it read (rev): one that came after another's is
// refused, not written over it; what was typed stays on this device until
// it is saved. A news editor's menu folds into a drawer here (compactNav).
import { computed, nextTick, onMounted, onUnmounted, reactive, ref, toRaw, watch, type Directive } from 'vue'
import { useRouter } from 'vue-router'
import { ApiError } from '../../../api'
import { t } from '../../../i18n'
import { countryName } from '../../../coupons'
import { keepDrop, keepJSON, keepSet } from '../../../keep'
import { fmtDateTime, fmtTime } from '../util'
import type { NewsBlock, NewsSource } from '../../../news'
import {
  BODY_RUNES, bodyPicture, checksOf, copyArticle, coverFrom, CREDIT_KINDS, deleteDraft, DEK_MAX, deskArticle, deskError, deskInfo, IMPACT_MAX,
  newsLicenses, newsSources, saveArticle, SOURCE_USES, stepArticle, TITLE_MAX, titleCover, type NewsDeskArticle, type NewsDeskInfo,
  type NewsIn, type NewsLicense, type NewsSourceRow, type NewsStep, checkNews, draftNews, reportStyle, type NewsAIStyle, type NewsCheck, type NewsMark,
} from './newsAdmin'
import { bodyRunes, moveFacts, stillMissing, systemRows, type BodyEdit, type BodyMark } from './paperText'
import MarkCard from './MarkCard.vue'
import './newsWriteStrings'
import PaperEditor from './PaperEditor.vue'
import SideCheck from './SideCheck.vue'
import SideSettings from './SideSettings.vue'
import SideAi from './SideAi.vue'
import PublishSheet from './PublishSheet.vue'
import NewsPreviews from './NewsPreviews.vue'
import NewsComments from './NewsComments.vue'

const props = defineProps<{ id?: string }>()
const router = useRouter()
const info = ref<NewsDeskInfo | null>(null)
const a = ref<NewsDeskArticle | null>(null)
const library = ref<NewsSourceRow[]>([])
const licenses = ref<NewsLicense[]>([])
const view = ref<'write' | 'comments'>('write')
const side = ref<'check' | 'settings' | 'ai' | 'versions'>('check')
const sideOpen = ref(false) // a drawer under 1100 wide
const state = reactive({ error: '', uploading: false, busy: false, loaded: false })
const paper = ref<InstanceType<typeof PaperEditor> | null>(null)
const titleEl = ref<HTMLTextAreaElement | null>(null), dekEl = ref<HTMLTextAreaElement | null>(null)

const blank = (): NewsIn => ({
  kind: 'report', lang: 'zh', title: '', dek: '', body: [{ t: 'p', x: '' }], impact: ['', ''], cover: null, section_id: 0, scope: 'country', country: '',
  plaza_id: 0, weight: 'normal', pinned_until: null, sensitive: [], comment_mode: '', comment_days: 7, push: false, used_ai: false,
  sources: [{ name: '', url: '', title: '', use: 'ref' }], checks: {}, refs: '', publish_at: null, correction: '', note: '',
  topic_id: 0, license_id: 0, link_url: '', facts: [], expires_at: null, style_skip: [],
})
const f = reactive<NewsIn>(blank())
const isNew = computed(() => !props.id)
const out = computed(() => a.value?.status === 'published' || a.value?.status === 'scheduled')
const editable = computed(() => !a.value || (a.value.may_edit && a.value.status !== 'removed'))

function fill(x: NewsDeskArticle) {
  Object.assign(f, {
    kind: x.kind, lang: x.lang, title: x.title, dek: x.dek, body: x.body.length ? x.body.map(b => ({ ...b, items: b.items ? [...b.items] : undefined })) : [{ t: 'p', x: '' }],
    impact: x.impact.length ? [...x.impact] : ['', ''], cover: x.cover ? { ...x.cover } : null, section_id: x.section_id, scope: x.scope, country: x.country, plaza_id: x.plaza_id,
    weight: x.weight, pinned_until: x.pinned_until, sensitive: [...(x.sensitive ?? [])], comment_mode: x.comment_mode, comment_days: x.comment_days,
    push: x.push, used_ai: x.used_ai, sources: x.sources.length ? x.sources.map(s => ({ ...s })) : [{ name: '', url: '', title: '', use: 'ref' }],
    checks: { ...x.checks }, refs: x.refs, publish_at: x.publish_at, correction: '', note: '',
    topic_id: x.topic_id ?? 0, license_id: x.license_id ?? 0, link_url: x.link_url ?? '', facts: (x.facts ?? []).map(k => ({ ...k })),
    expires_at: x.expires_at ?? null, style_skip: [...(x.style_skip ?? [])],
  })
  a.value = x
  chk.value = null; aiStyle.value = []
  settled()
}
// a new story: the first open section and its place
function startNew() {
  Object.assign(f, blank())
  const sec = info.value?.sections.find(s => s.active)
  f.section_id = sec?.id ?? 0
  f.country = info.value?.countries[0] ?? ''
  if (sec?.scope === 'global') f.scope = 'global'
  // 写快讯 on the list (§12.1)
  if (router.currentRoute.value.query.kind === 'brief') f.kind = 'brief'
  chk.value = null; aiStyle.value = []
  settled()
}
// what is on the page is what the server has: nothing to save, and a copy
// kept on this device offered back if it says more
function settled() {
  base.value = snapNow()
  save.st = 'idle'; save.why = ''; save.at = ''
  state.loaded = true
  checkKept()
}

onMounted(async () => {
  window.addEventListener('beforeunload', onUnload)
  try {
    const [i, lib, lics] = await Promise.all([deskInfo(), newsSources().catch(() => []), newsLicenses().catch(() => [])])
    info.value = i; library.value = lib.filter(s => s.status !== 'off'); licenses.value = lics
    if (props.id) fill(await deskArticle(Number(props.id)))
    else startNew()
  } catch (e) { state.error = deskError(e) }
})
onUnmounted(() => { window.removeEventListener('beforeunload', onUnload); clearTimeout(timer); clearTimeout(keepTimer) })

// another story on this same page (写新稿, a copy): nothing of the one before stays (review 5b80f72 F07b-10)
function forget() {
  a.value = null
  chk.value = null; aiStyle.value = []; card.k = -1; view.value = 'write'; side.value = 'check'; sheet.mode = null; kept.value = null
  state.error = ''; state.loaded = false
  clearTimeout(timer)
}
watch(() => props.id, async v => {
  if (v && a.value?.id === Number(v)) return
  forget()
  if (!v) { startNew(); return }
  try { fill(await deskArticle(Number(v))) } catch (e) { state.error = deskError(e) }
})

// ---- what the story is ----
const section = computed(() => info.value?.sections.find(s => s.id === f.section_id))
const isLink = computed(() => f.kind === 'link'), isRepost = computed(() => f.kind === 'repost')
const fullLicenses = computed(() => licenses.value.filter(l => l.scope === 'full' && (l.usable || l.id === f.license_id)))
watch(() => f.section_id, (_, was) => {
  // a new section brings its comments and its place (NEWS_DESIGN §6.6)
  if (!was) return
  const s = section.value
  if (!s) return
  if (!out.value) f.comment_mode = s.comment_mode
  if (s.scope === 'global') f.scope = 'global'
})
const places = computed(() => (info.value?.places ?? []).filter(p => !f.country || p.country === f.country))
// another country: a city of the one before is not kept (review 5b80f72 F07b-8)
watch(() => f.country, () => { if (info.value && f.plaza_id && !places.value.some(p => p.id === f.plaza_id)) f.plaza_id = 0 })
const placeName = computed(() => {
  if (f.scope === 'global') return t('ad.nw.d.place.global')
  const c = f.country ? countryName(f.country) : '—'
  if (f.scope === 'city') { const p = info.value?.places.find(x => x.id === f.plaza_id); return p ? `${p.name} · ${c}` : c }
  return c
})
const len = (s: string) => [...s].length
const lim = computed(() => (BODY_RUNES[f.kind] ?? [0, 0]) as [number, number])
const runes = computed(() => bodyRunes(f.body))

// ---- what goes to the server: empty rows left out ----
const full = (b: NewsBlock) => b.t === 'img' ? !!b.url : b.t === 'store' ? !!b.id : b.t === 'ul' ? !!b.items?.some(s => s.trim())
  : b.t === 'table' || b.t === 'bars' ? !!b.rows?.length : !!b.x?.trim()
const sp = (s?: string) => (s ?? '').replace(/\u00a0/g, ' ')
function clean(): NewsIn {
  const link = f.kind === 'link'
  return {
    ...f,
    title: f.title.trim(), dek: f.dek.trim(),
    body: link ? [] : f.body.filter(full).map(b => b.t === 'store' ? { t: 'store', id: Number(b.id) }
      : b.t === 'ul' ? { ...b, items: (b.items ?? []).map(sp).filter(s => s.trim()) } : b.x !== undefined ? { ...b, x: sp(b.x) } : b),
    impact: link ? [] : f.impact.map(x => x.trim()).filter(Boolean),
    cover: link ? null : f.cover,
    link_url: link ? f.link_url.trim() : '',
    expires_at: f.kind === 'brief' ? f.expires_at ?? null : null,
    license_id: f.kind === 'repost' ? f.license_id : 0,
    sources: f.sources.filter(s => s.name.trim() || s.url.trim()).map(s => ({ ...s, name: s.name.trim(), url: s.url.trim(), title: s.title?.trim() })),
    comment_mode: f.comment_mode || section.value?.comment_mode || 'open',
    comment_days: f.comment_days ?? 7,
    plaza_id: f.scope === 'city' ? f.plaza_id : 0,
    country: f.scope === 'global' ? '' : f.country,
  }
}
// what is saved, without the words of one update
function snapNow() {
  const { correction: _c, note: _n, ...rest } = clean()
  return JSON.stringify(rest)
}
const current = computed(snapNow)
const base = ref('')
const dirty = computed(() => state.loaded && current.value !== base.value)

// ---- saving by itself (§10.3) ----
// a draft and one waiting for review save themselves; one out waits for 更新
const autoKind = computed(() => editable.value && (!a.value || a.value.status === 'draft' || a.value.status === 'review'))
const worth = computed(() => !!a.value || (!!f.section_id && (!!f.title.trim() || !!f.dek.trim() || runes.value > 0)))
const save = reactive({ st: 'idle' as 'idle' | 'waiting' | 'saving' | 'saved' | 'error' | 'offline' | 'conflict', at: '', why: '', theirs: '' })
let timer = 0
watch(current, () => {
  if (!state.loaded) return
  keepSoon()
  if (!autoKind.value || save.st === 'conflict') return
  clearTimeout(timer)
  // back to what was saved (undone): saved, as it was
  if (!dirty.value) { if (save.st === 'waiting') save.st = save.at ? 'saved' : 'idle'; return }
  if (!worth.value) return
  save.st = 'waiting'
  timer = window.setTimeout(() => void persist(), 2000)
})
let inflight: Promise<string> | null = null
let moving = false
// persist saves what is on the page now; it answers why not, or '' when saved
async function persist(): Promise<string> {
  clearTimeout(timer)
  while (inflight) await inflight
  if (!dirty.value && a.value) return ''
  if (save.st === 'conflict') return t('ad.nw.d.conflict', { time: save.theirs })
  inflight = (async () => {
    const sent = current.value, wasNew = !a.value
    save.st = 'saving'
    try {
      const x = await saveArticle(a.value?.id ?? 0, { ...clean(), rev: a.value?.rev ?? 0 })
      a.value = x
      base.value = sent
      save.st = 'saved'; save.at = new Date().toISOString(); save.why = ''
      if (wasNew) {
        keepDrop('nwdesk:new')
        moving = true
        try { await router.replace(`/admin/news/${x.id}`) } finally { moving = false }
      }
      if (!dirty.value) keepDrop(keepKey())
      else { save.st = 'waiting'; timer = window.setTimeout(() => void persist(), 2000) }
      return ''
    } catch (e) {
      if (e instanceof ApiError && e.code === 'NEWS_CHANGED') {
        save.st = 'conflict'; save.theirs = fmtDateTime(e.details?.at ?? null)
        keepNow()
        return t('ad.nw.d.conflict', { time: save.theirs })
      }
      keepNow()
      if (e instanceof ApiError && e.status === 0) {
        save.st = 'offline'
        if (autoKind.value) timer = window.setTimeout(() => void persist(), 10000)
        return t('ad.nw.d.offline')
      }
      save.st = 'error'; save.why = deskError(e)
      return save.why
    }
  })()
  try { return await inflight } finally { inflight = null }
}
// the newest the server has, after another's save came between
async function reload() {
  if (!a.value) return
  try { const x = await deskArticle(a.value.id); kept.value = null; fill(x) } catch (e) { state.error = deskError(e) }
}
const savedLine = computed(() => {
  if (!editable.value) return ''
  if (!autoKind.value) return dirty.value ? t('ad.nw.d.out_dirty') : a.value ? t('ad.nw.times', { made: fmtDateTime(a.value.created_at), changed: fmtDateTime(a.value.updated_at) }) : ''
  switch (save.st) {
    case 'waiting': return t('ad.nw.d.waiting')
    case 'saving': return t('ad.nw.d.saving')
    case 'saved': return t('ad.nw.d.saved', { time: fmtTime(save.at) })
    case 'error': return t('ad.nw.d.save_err', { why: save.why })
    case 'offline': return t('ad.nw.d.offline')
    case 'conflict': return t('ad.nw.d.conflict_short')
  }
  return a.value ? t('ad.nw.d.saved', { time: fmtTime(a.value.updated_at) }) : worth.value ? '' : t('ad.nw.d.not_yet')
})

// leaving: a draft is saved first; anything else not saved is asked about
// (a guard on the router, not the route: news/new and news/:id share this
// page, and a new story saved moves from one to the other, review 5b80f72 F07b-1)
const offLeave = router.beforeEach(async (to, from) => {
  if (moving || to.path === from.path || !dirty.value || !editable.value) return true
  if (autoKind.value && worth.value && save.st !== 'conflict' && !(await persist())) return true
  return confirm(t('ad.nw.leave_ask'))
})
onUnmounted(offLeave)
function onUnload(e: BeforeUnloadEvent) {
  if (!dirty.value || !editable.value) return
  keepNow()
  e.preventDefault()
  e.returnValue = ''
}

// ---- what was typed, kept on this device until saved ----
const keepKey = () => 'nwdesk:' + (a.value?.id ?? 'new')
interface Kept { at: string; rev: number; f: NewsIn }
const kept = ref<Kept | null>(null)
let keepTimer = 0
function keepSoon() { clearTimeout(keepTimer); keepTimer = window.setTimeout(keepNow, 600) }
function keepNow() {
  // while one kept is offered back, it is not written over
  if (!editable.value || kept.value || !state.loaded) return
  if (!dirty.value) { if (save.st !== 'conflict') keepDrop(keepKey()); return }
  if (!worth.value && !a.value) return
  keepSet(keepKey(), JSON.stringify({ at: new Date().toISOString(), rev: a.value?.rev ?? 0, f: toRaw(f) }))
}
// the words of a story, as the server would keep them
const words = (x: NewsIn) => JSON.stringify([x.title.trim(), x.dek.trim(), x.body.filter(full), x.impact.map(s => s.trim()).filter(Boolean),
  x.sources.filter(s => s.name.trim() || s.url.trim()), x.cover, x.link_url.trim(), x.refs.trim(), x.facts, x.checks])
function checkKept() {
  const k = keepJSON<Kept | null>(keepKey(), null)
  kept.value = null
  if (!k?.f || !editable.value) return
  if (words(k.f) === words(f)) { keepDrop(keepKey()); return }
  kept.value = k
}
function useKept() {
  const k = kept.value
  kept.value = null
  if (!k) return
  Object.assign(f, { ...k.f, body: k.f.body?.length ? k.f.body : [{ t: 'p', x: '' }] })
}
function dropKept() { keepDrop(keepKey()); kept.value = null }

// ---- the check on the server (§6.1, §13.4): 2 seconds after the editor stops ----
// the story as it is on the page, every block in its place (the marks name them), empty ones too
function checkIn(): NewsIn {
  const link = f.kind === 'link'
  return {
    ...clean(), title: sp(f.title), dek: sp(f.dek), impact: link ? [] : f.impact.map(sp),
    body: link ? [] : f.body.map(b => !full(b) ? { t: 'p', x: '' } : b.t === 'store' ? { t: 'store', id: Number(b.id) }
      : b.t === 'ul' ? { ...b, items: (b.items ?? []).map(sp) } : b.x !== undefined ? { ...b, x: sp(b.x) } : b),
  }
}
const chk = ref<NewsCheck | null>(null)
// the facts' words the check was of: its answers are matched to the facts by them
let chkX: string[] = []
let chkTimer = 0, chkTurn = 0
async function runCheck() {
  clearTimeout(chkTimer)
  if (!state.loaded || !info.value) return
  const mine = ++chkTurn, sent = checkIn()
  try {
    const r = await checkNews(sent)
    if (mine === chkTurn) { chkX = sent.facts.map(x => x.x); chk.value = r }
  } catch { /* the page's own check stands */ }
}
// how each fact stands now (§6.2): the last check, with what was ticked since
type FactSt = 'open' | 'bad' | 'ok' | 'gone'
const factSt = computed<FactSt[]>(() => f.facts.map(x => {
  const i = chk.value ? chkX.indexOf(x.x) : -1
  const s = i >= 0 ? chk.value!.facts[i] : null
  if (!s) return x.ok ? 'ok' : 'open'
  if (!s.found) return 'gone'
  const other = x.ok && x.how === 'other' && !!x.basis?.trim()
  return f.refs.trim() && !s.in_src && !other ? 'bad' : x.ok ? 'ok' : 'open'
}))
const factKind = { open: 'fact', bad: 'nosrc', ok: 'fact_ok', gone: 'fact' } as const
watch(() => state.loaded && JSON.stringify(checkIn()), v => {
  clearTimeout(chkTimer)
  if (v) chkTimer = window.setTimeout(runCheck, chk.value ? 2000 : 300)
})
// the model's style notes (§6.3), found again in the words as they are now
const aiStyle = ref<NewsAIStyle[]>([])
const aiBusy = ref(false)
async function askAiStyle() {
  aiBusy.value = true; state.error = ''
  try {
    const text = f.body.flatMap(b => b.t === 'ul' ? b.items ?? [] : b.t === 'p' || b.t === 'h' ? [b.x ?? ''] : []).map(sp).join('\n')
    aiStyle.value = (await draftNews({ kind: f.kind, refs: '', sources: [], part: 'style', text })).style ?? []
  } catch (e) { state.error = deskError(e) }
  aiBusy.value = false
}
// all the marks: the server's, and the model's where its words are
const marks = computed<NewsMark[]>(() => {
  const out: NewsMark[] = []
  for (const m of chk.value?.marks ?? []) {
    if (m.fact < 0) { out.push(m); continue }
    const i = f.facts.findIndex(x => x.x === chkX[m.fact])
    if (i >= 0) out.push({ ...m, fact: i, kind: factKind[factSt.value[i]] })
  }
  for (const x of aiStyle.value) {
    f.body.forEach((b, i) => {
      const texts = b.t === 'ul' ? (b.items ?? []) : b.t === 'p' || b.t === 'h' ? [b.x ?? ''] : []
      texts.forEach((tx, j) => {
        const at = sp(tx).indexOf(x.text), key = 'ai||' + x.text
        if (at >= 0 && !f.style_skip?.includes(key))
          out.push({ field: 'body', block: i, item: b.t === 'ul' ? j : -1, from: at, to: at + x.text.length, kind: 'style', text: x.text, fact: -1, rule: 'ai', fix: x.fix, hint: x.why, key })
      })
    })
  }
  return out
})
const bodyMarks = computed<BodyMark[]>(() => marks.value.flatMap((m, k) => m.field === 'body' ? [{ ...m, k }] : []))
const similar = computed(() => marks.value.filter(m => m.kind === 'similar').map(m => m.text))
// a mark of the title, the lead or "影响" is of their words as they are now
const fieldText = (m: NewsMark) => sp(m.field === 'title' ? f.title : m.field === 'dek' ? f.dek : m.field === 'impact' ? f.impact[m.block] ?? '' : '')
const bodyText = (m: NewsMark) => { const b = f.body[m.block]; return sp((m.item >= 0 ? b?.items?.[m.item] : b?.x) ?? '') }
const liveMark = (m: NewsMark) => (m.field === 'body' ? bodyText(m) : fieldText(m)).slice(m.from, m.to) === m.text
// the side lists the marks of the words as they are now
const sideMarks = computed<BodyMark[]>(() => marks.value.flatMap((m, k) => liveMark(m) ? [{ ...m, k }] : []))

// typing moved the facts' words (§6.2): a fact changed is to check again
function onEdit(e: BodyEdit) {
  const moved = moveFacts(f.facts, sp(e.before), sp(e.after))
  if (moved) f.facts = moved
}

// ---- a mark's card ----
const card = reactive({ k: -1, x: 0, y: 0, top: 0 })
const cardMark = computed(() => card.k >= 0 ? marks.value[card.k] ?? null : null)
function openCard(k: number, r: DOMRect | null) {
  if (!r) return
  card.k = k; card.x = r.left; card.y = r.bottom; card.top = r.top
}
// from the side's list: to the words, then the card
async function openMark(k: number) {
  const m = marks.value[k]
  if (!m) return
  sideOpen.value = false
  view.value = 'write'
  if (m.field === 'body') {
    paper.value?.blockEl(m.block)?.scrollIntoView({ block: 'center' })
    await nextTick()
    openCard(k, paper.value?.markRect(k) ?? null)
    return
  }
  const el = m.field === 'title' ? titleEl.value : m.field === 'dek' ? dekEl.value
    : root.value?.querySelectorAll<HTMLInputElement>('[data-testid=nf-impact] input')[m.block] ?? null
  if (!el) return
  el.scrollIntoView({ block: 'center' })
  el.focus({ preventScroll: true })
  el.setSelectionRange(m.from, m.to)
  openCard(k, el.getBoundingClientRect())
}
function setField(m: NewsMark, v: string) {
  if (m.field === 'title') f.title = v
  else if (m.field === 'dek') f.dek = v
  else if (m.field === 'impact') f.impact[m.block] = v
}
const fixing = new Set<string>()
function cardDo(what: string, arg = '') {
  const m = cardMark.value
  if (!m) return
  const fx = m.fact >= 0 ? f.facts[m.fact] : undefined
  switch (what) {
    case 'verify':
      if (fx) Object.assign(fx, { ok: true, how: fixing.has(fx.x) ? 'fixed' : 'ok', basis: '' })
      break
    case 'basis':
      if (fx) Object.assign(fx, { ok: true, how: 'other', basis: arg.trim() })
      break
    case 'unverify':
      if (fx) Object.assign(fx, { ok: false, how: '', basis: '' })
      break
    case 'select':
      if (fx) fixing.add(fx.x)
      if (m.field === 'body') void paper.value?.selectRange(m.block, m.item, m.from, m.to)
      else void openMark(card.k)
      break
    case 'sources':
      card.k = -1
      void jump('sources')
      return
    case 'quote':
    case 'fix': {
      const to = what === 'quote' ? '“' + m.text + '”' : m.fix ?? ''
      if (m.field === 'body') paper.value?.replaceRange(m.block, m.item, m.from, m.to, to)
      else { const v = fieldText(m); setField(m, v.slice(0, m.from) + to + v.slice(m.to)) }
      break
    }
    case 'skip':
      if (m.key) f.style_skip = [...(f.style_skip ?? []), m.key]
      break
    case 'report': {
      const ctx = m.field === 'body' ? sp(paper.value?.blockEl(m.block)?.textContent ?? '') : fieldText(m)
      reportStyle({ rule: m.rule === 'word' || !m.rule ? 'word' : m.rule, word_id: m.word, text: m.text, context: ctx.slice(0, 300), article_id: a.value?.id ?? 0 })
        .then(() => { save.why = t('ad.nw.d.mk.reported') }).catch(e => { state.error = deskError(e) })
      break
    }
  }
  if (what !== 'select' || m.field === 'body') card.k = -1
}
const firstSource = computed(() => f.sources.find(s => /^https?:\/\//.test(s.url.trim()))?.url.trim() ?? '')

// ---- the checks (§6.1): as far as this page can tell; the server says the rest ----
const needsReview = computed(() => !!section.value && (section.value.review || section.value.alert) || f.sensitive.length > 0 || f.push)
const missing = computed(() => chk.value?.missing ?? localMissing.value)
const localMissing = computed(() => {
  const m: string[] = []
  if (!f.title.trim() || len(f.title) > TITLE_MAX) m.push('title')
  if (len(f.dek) > DEK_MAX || isLink.value && !f.dek.trim()) m.push('dek')
  if (isLink.value) { if (!f.link_url.trim()) m.push('link') } else if (runes.value < lim.value[0] || runes.value > lim.value[1]) m.push('body')
  const imp = f.impact.filter(x => x.trim()).length
  if (f.kind === 'report' && (imp < 2 || imp > IMPACT_MAX)) m.push('impact')
  if (!f.sources.some(s => s.name.trim())) m.push('sources')
  if (isRepost.value && !fullLicenses.value.some(l => l.id === f.license_id && l.usable)) m.push('license')
  if (!f.cover && f.kind === 'report') m.push('cover')
  if (f.cover && !['own', 'title'].includes(f.cover.credit_kind) && !f.cover.credit) m.push('cover_credit')
  if (!isLink.value && f.body.some(b => b.t === 'img' && b.url && !b.credit?.trim())) m.push('img_credit')
  if ((f.kind === 'report' || f.kind === 'brief') && similar.value.length) m.push('similar')
  if (f.scope === 'country' && !f.country || f.scope === 'city' && !f.plaza_id) m.push('where')
  if (!section.value) m.push('section')
  return m
})
const rows = computed(() => systemRows({
  kind: f.kind, title: f.title, dek: f.dek, body: runes.value, lim: lim.value, impact: f.impact.filter(x => x.trim()).length,
  sources: f.sources.filter(s => s.name.trim()).length, missing: missing.value, similar: similar.value.length, refs: !!f.refs.trim(),
}))
// the facts left: to check, and not in the material without a ground (one row each)
const factsOpen = computed(() => factSt.value.filter(x => x === 'open' || x === 'bad').length)
const boxesOpen = computed(() => [...checksOf(f.kind), ...(f.used_ai ? ['ai'] : [])].filter(k => !f.checks[k]).length)
const left = computed(() => stillMissing(rows.value, factsOpen.value, boxesOpen.value))
// what the panel lists: the rows that fail, the facts and the boxes left
const badRows = computed(() => [...rows.value.filter(r => !r.ok),
  ...(factsOpen.value ? [{ k: 'facts_open', ok: false, jump: 'check', vars: { n: factsOpen.value } }] : []),
  ...(boxesOpen.value ? [{ k: 'boxes_open', ok: false, jump: 'check', vars: { n: boxesOpen.value } }] : [])])
// why another editor reviews it, in words
const why = computed(() => {
  const w: string[] = [], s = section.value
  if (s?.alert) w.push(t('ad.nw.d.why.alert'))
  else if (s?.review) w.push(t('ad.nw.d.why.section', { name: s.name }))
  if (f.sensitive.length) w.push(t('ad.nw.d.why.sens', { what: f.sensitive.map(x => t('ad.nw.sens.' + x)).join('、') }))
  if (f.push) w.push(t('ad.nw.d.why.push'))
  return w
})
const notes = computed(() => {
  const n: { k: string; sub?: string }[] = []
  if (why.value.length) n.push({ k: 'review', sub: why.value.join('；') })
  if (f.used_ai) n.push({ k: 'ai', sub: t('ad.nw.d.n.ai_sub') })
  if (a.value?.status === 'review' && !a.value.may_approve && (info.value?.can_review || info.value?.admin)) n.push({ k: 'own' })
  return n
})

// ---- the one next step (§4, §9) ----
type Mode = 'publish' | 'submit' | 'approve' | 'update' | 'reschedule'
const primary = computed<Mode | ''>(() => {
  const s = a.value?.status
  if (!s || s === 'draft') return editable.value ? (needsReview.value ? 'submit' : 'publish') : ''
  if (s === 'review') return a.value!.may_approve ? 'approve' : ''
  if (s === 'published') return editable.value ? 'update' : ''
  if (s === 'scheduled') return editable.value ? 'reschedule' : ''
  return ''
})
const what = computed(() => t(primary.value === 'submit' ? 'ad.nw.d.to_submit' : primary.value === 'update' ? 'ad.nw.d.to_update' : 'ad.nw.d.to_publish'))
const sheet = reactive({ mode: null as Mode | null, error: '' })
async function openSheet(m: Mode) {
  state.error = ''
  // what the panel checks is what the server has
  if (autoKind.value && (dirty.value || !a.value) && worth.value) await persist()
  sheet.error = ''
  sheet.mode = m
}
async function sheetGo() {
  const m = sheet.mode
  if (!m) return
  state.busy = true; sheet.error = ''
  try {
    let x: NewsDeskArticle
    if (m === 'update' || m === 'reschedule') x = await saveArticle(a.value!.id, { ...clean(), rev: a.value!.rev })
    else {
      // the time and weight chosen in the panel go with the words
      if (editable.value && (dirty.value || !a.value)) {
        const why = await persist()
        if (why) { sheet.error = why; return }
      }
      x = await stepArticle(a.value!.id, m)
    }
    sheet.mode = null
    keepDrop(keepKey())
    fill(x)
  } catch (e) {
    if (e instanceof ApiError && e.code === 'NEWS_CHANGED') { save.st = 'conflict'; save.theirs = fmtDateTime(e.details?.at ?? null); keepNow() }
    sheet.error = deskError(e)
  } finally { state.busy = false }
}
// the steps without a panel: send back, unschedule, take down
async function step(s: NewsStep, body: { note?: string; reason?: string } = {}) {
  state.busy = true; state.error = ''; more.value = false
  try {
    if (autoKind.value && dirty.value) { const why = await persist(); if (why) { state.error = why; return } }
    fill(await stepArticle(a.value!.id, s, body))
  } catch (e) { state.error = deskError(e) } finally { state.busy = false }
}
function sendBack() {
  const note = prompt(t('ad.nw.return_ask'))
  if (note !== null) void step('return', { note })
}
function takeDown() {
  const reason = prompt(t('ad.nw.remove_ask'))
  if (reason) void step('remove', { reason })
}
const more = ref(false)
async function drop() {
  more.value = false
  if (!a.value || !confirm(t('ad.nw.delete_ask'))) return
  try {
    await deleteDraft(a.value.id)
    keepDrop(keepKey())
    moving = true
    try { await router.replace('/admin/news') } finally { moving = false }
  } catch (e) { state.error = deskError(e) }
}
async function copy() {
  more.value = false
  if (!a.value) return
  try { const { id } = await copyArticle(a.value.id); await router.push(`/admin/news/${id}`) } catch (e) { state.error = deskError(e) }
}
// the comments' mode set on their page is the story's too (review 5b80f72 F07b-9)
function onMode(m: string) {
  const was = dirty.value
  f.comment_mode = m
  if (a.value) a.value.comment_mode = m
  if (!was) base.value = snapNow()
}

// ---- the paper ----
const vGrow: Directive<HTMLTextAreaElement> = {
  mounted: el => { el.style.height = 'auto'; el.style.height = el.scrollHeight + 'px' },
  updated: el => { el.style.height = 'auto'; el.style.height = el.scrollHeight + 'px' },
}
function titleKey(e: KeyboardEvent) { if (e.key === 'Enter' && !e.isComposing) { e.preventDefault(); dekEl.value?.focus() } }
function dekKey(e: KeyboardEvent) { if (e.key === 'Enter' && !e.isComposing) { e.preventDefault(); paper.value?.focusBlock(0) } }
async function upload(file: File) {
  state.uploading = true
  try { return await bodyPicture(file) } finally { state.uploading = false }
}
// the cover: uploaded (cut 16:9) or made from the title
async function pickCover(e: Event) {
  const input = e.target as HTMLInputElement, file = input.files?.[0]
  input.value = ''
  if (!file) return
  state.uploading = true; state.error = ''
  try { f.cover = await coverFrom(file, f.cover?.credit_kind && f.cover.credit_kind !== 'title' ? f.cover.credit_kind : 'own', f.cover?.credit ?? '') } catch (err) { state.error = deskError(err) }
  state.uploading = false
}
async function makeTitleCover() {
  if (!f.title.trim()) { state.error = t('ad.nw.title_first'); return }
  state.uploading = true; state.error = ''
  try { f.cover = await titleCover(f.title.trim(), section.value?.name ?? '') } catch (err) { state.error = deskError(err) }
  state.uploading = false
}
// "对你有什么影响": Enter writes the next line, Backspace on an empty one takes it out
const impactBox = ref<HTMLElement | null>(null)
async function impactKey(i: number, e: KeyboardEvent) {
  const inputs = () => [...(impactBox.value?.querySelectorAll<HTMLInputElement>('input') ?? [])]
  if (e.key === 'Enter' && !e.isComposing) {
    e.preventDefault()
    // the next line if it is empty, else a new one
    if (f.impact[i + 1] === undefined || f.impact[i + 1].trim()) {
      if (f.impact.length >= IMPACT_MAX) return
      f.impact.splice(i + 1, 0, '')
      await nextTick()
    }
    inputs()[i + 1]?.focus()
  } else if (e.key === 'Backspace' && !f.impact[i] && f.impact.length > 1) {
    e.preventDefault()
    f.impact.splice(i, 1)
    await nextTick()
    inputs()[Math.max(0, i - 1)]?.focus()
  }
}
// a source from the library: its address replaces the one it gave before (review 5b80f72 F07b-2)
function fromLibrary(s: NewsSource, id: number) {
  const x = library.value.find(l => l.id === id)
  const was = library.value.find(l => l.id === s.source_id)
  if (!x) {
    if (was) { if (s.name === was.name) s.name = ''; if (s.url === was.url) s.url = '' }
    s.source_id = undefined; return
  }
  s.source_id = x.id; s.name = x.name; s.url = !s.url || (was && s.url === was.url) ? x.url : s.url; s.lang = x.lang || undefined
}

// ---- going to what a check or the panel points at ----
const root = ref<HTMLElement | null>(null)
function tint(el: Element | null | undefined) {
  if (!el) return
  el.classList.remove('ai-flash')
  void (el as HTMLElement).offsetWidth
  el.classList.add('ai-flash')
  setTimeout(() => el.classList.remove('ai-flash'), 3000)
}
async function openSet(group: string) {
  view.value = 'write'; side.value = 'settings'; sideOpen.value = true
  await nextTick()
  const g = root.value?.querySelector(`[data-group="${group}"]`)
  g?.scrollIntoView({ block: 'start', behavior: 'smooth' })
  g?.classList.add('hl')
  setTimeout(() => g?.classList.remove('hl'), 1600)
}
async function jump(to: string) {
  sheet.mode = null
  view.value = 'write'
  if (to.startsWith('set:')) { void openSet(to.slice(4)); return }
  if (to === 'check') { side.value = 'check'; sideOpen.value = true; return }
  sideOpen.value = false
  await nextTick()
  const q = (s: string) => root.value?.querySelector<HTMLElement>(s)
  const go = (el: HTMLElement | null | undefined) => { el?.scrollIntoView({ block: 'center', behavior: 'smooth' }); el?.focus({ preventScroll: true }) }
  switch (to) {
    case 'title': go(titleEl.value); break
    case 'dek': go(dekEl.value); break
    case 'link': go(q('[data-testid=nf-link]')); break
    case 'body': paper.value?.focusBlock(f.body.length - 1, true); break
    case 'impact': go(q('[data-testid=nf-impact]')); tint(impactBox.value); break
    case 'sources': go(q('[data-testid=nf-src-name]')); break
    case 'cover': { const c = q('.cvbox'); c?.scrollIntoView({ block: 'center', behavior: 'smooth' }); tint(c); break }
    case 'img': {
      const i = f.body.findIndex(b => b.t === 'img' && b.url && !b.credit?.trim())
      go(paper.value?.blockEl(i)?.querySelector<HTMLElement>('[data-testid=nf-img-credit]'))
      break
    }
    case 'similar': {
      const k = marks.value.findIndex(m => m.kind === 'similar')
      if (k >= 0) void openMark(k)
      break
    }
    case 'facts': {
      const k = marks.value.findIndex(m => m.kind === 'nosrc' || m.kind === 'fact')
      if (k >= 0) void openMark(k)
      break
    }
  }
}
// what the AI helper put in, tinted for 3 seconds
function flash(where: string | number) {
  if (typeof where === 'number') { paper.value?.flash(where); return }
  if (where === 'title' || where === 'all') tint(titleEl.value)
  if (where === 'dek' || where === 'all') tint(dekEl.value)
  if (where === 'impact') tint(impactBox.value)
}
const lastP = computed(() => paper.value?.lastText ?? -1)

// ---- the preview ----
const pv = ref(false)
function onKey(e: KeyboardEvent) { if (e.key === 'Escape') { pv.value = false; more.value = false } }
onMounted(() => document.addEventListener('keydown', onKey))
onUnmounted(() => document.removeEventListener('keydown', onKey))
</script>

<template>
  <div ref="root" class="nwe" data-testid="news-edit" :class="{ 'side-open': sideOpen }">
    <div class="wbar">
      <router-link to="/admin/news" class="btn link sm back">{{ t('ad.nw.back') }}</router-link>
      <span v-if="a" class="st" :data-st="a.status" data-testid="news-edit-status">{{ t('ad.nw.st.' + a.status) }}</span>
      <small class="saved" :class="save.st" :data-st="save.st" data-testid="nf-saved">{{ savedLine }}</small>
      <span class="grow"></span>
      <button v-if="a && view === 'write'" type="button" class="btn sm" data-tab="comments" @click="view = 'comments'">{{ t('ad.nw.d.comments', { n: a.comments }) }}</button>
      <button v-if="view === 'comments'" type="button" class="btn sm" data-tab="write" @click="view = 'write'">{{ t('ad.nw.d.back_write') }}</button>
      <button type="button" class="btn sm" data-testid="nf-preview" @click="pv = true">{{ t('ad.nw.d.preview') }}</button>
      <span v-if="a" class="morew">
        <button type="button" class="btn sm" :aria-label="t('ad.nw.d.more')" data-testid="nf-more" @click="more = !more">···</button>
        <div v-if="more" class="moremenu" @click.self="more = false">
          <a v-if="a.link" :href="a.link" target="_blank" rel="noopener">{{ t('ad.nw.d.page') }}</a>
          <button type="button" @click="copy">{{ t('ad.nw.copy') }}</button>
          <button v-if="a.status === 'scheduled' && a.may_edit" type="button" :disabled="state.busy" @click="step('unschedule')">{{ t('ad.nw.unschedule') }}</button>
          <button v-if="(a.status === 'published' || a.status === 'scheduled') && a.may_remove" type="button" class="del" :disabled="state.busy" data-testid="nf-remove" @click="takeDown">{{ t('ad.nw.remove') }}</button>
          <button v-if="a.status === 'draft' && a.may_edit" type="button" class="del" :disabled="state.busy" @click="drop">{{ t('ad.nw.delete') }}</button>
        </div>
      </span>
      <button type="button" class="btn sm side-tg" data-testid="nf-side-toggle" @click="sideOpen = !sideOpen">{{ left ? t('ad.nw.d.side', { n: left }) : t('ad.nw.d.side_ok') }}</button>
      <template v-if="a?.status === 'review' && a.may_approve">
        <button type="button" class="btn" :disabled="state.busy" data-testid="nf-return" @click="sendBack">{{ t('ad.nw.d.return') }}</button>
        <button type="button" class="btn primary" :disabled="state.busy" data-testid="nf-approve" @click="openSheet('approve')">{{ t('ad.nw.d.approve') }}</button>
      </template>
      <small v-else-if="a?.status === 'review'" class="wait">{{ t('ad.nw.d.waits_review') }}</small>
      <button v-else-if="primary === 'publish' || primary === 'submit'" type="button" class="btn primary" :disabled="state.busy" data-testid="nf-publish" @click="openSheet(primary)">
        {{ primary === 'submit' ? t('ad.nw.d.submit') : t('ad.nw.d.publish') }}</button>
      <button v-else-if="primary === 'update'" type="button" class="btn primary" :disabled="state.busy" data-testid="nf-update" @click="openSheet('update')">{{ t('ad.nw.d.update') }}</button>
      <button v-else-if="primary === 'reschedule'" type="button" class="btn primary" :disabled="state.busy" data-testid="nf-reschedule" @click="openSheet('reschedule')">{{ t('ad.nw.d.reschedule') }}</button>
    </div>

    <div v-if="view === 'comments' && a" class="cview">
      <div v-if="state.error" class="banner bad">{{ state.error }}</div>
      <NewsComments :a="a" :info="info" @error="e => state.error = e" @mode="onMode" />
    </div>

    <div v-show="view === 'write'" class="desk">
      <div class="paper-wrap">
        <div v-if="state.error" class="banner bad" data-testid="news-edit-error">{{ state.error }}</div>
        <div v-if="save.st === 'conflict'" class="banner warn" data-testid="nf-conflict">{{ t('ad.nw.d.conflict', { time: save.theirs }) }}
          <button type="button" class="btn sm" @click="reload">{{ t('ad.nw.d.reload') }}</button></div>
        <div v-if="kept" class="banner warn" data-testid="nf-kept">{{ t('ad.nw.d.restore', { time: fmtDateTime(kept.at) }) }}
          <button type="button" class="btn sm primary" data-testid="nf-kept-use" @click="useKept">{{ t('ad.nw.d.restore_use') }}</button>
          <button type="button" class="btn sm" @click="dropKept">{{ t('ad.nw.d.restore_drop') }}</button></div>
        <div v-if="a?.review_note && a.status === 'draft'" class="banner warn">{{ t('ad.nw.returned', { note: a.review_note }) }}</div>
        <div v-if="a?.status === 'removed'" class="banner bad">{{ t('ad.nw.removed_why', { why: a.removed_reason }) }}</div>

        <article class="paper" :class="{ ro: !editable }">
          <div class="meta">
            <button type="button" class="chip" @click="openSet('where')">{{ t('ad.nw.k.' + f.kind) }}</button>
            <button type="button" class="chip" @click="openSet('where')">{{ section?.name ?? t('ad.nw.f.section') }}</button>
            <button type="button" class="chip" @click="openSet('where')">{{ placeName }}</button>
            <button v-if="why.length" type="button" class="chip warn" @click="openSet('review')">{{ t('ad.nw.d.n.review') }}</button>
            <span class="grow"></span>
            <small v-if="a" class="muted">{{ a.author.name }}<template v-if="a.reviewer"> · {{ t('ad.nw.reviewer', { name: a.reviewer }) }}</template></small>
          </div>
          <fieldset class="top" :disabled="!editable">
            <textarea ref="titleEl" v-model="f.title" v-grow class="title" rows="1" :maxlength="TITLE_MAX + 20" :placeholder="t('ad.nw.d.ph.title')"
              data-testid="nf-title" @keydown="titleKey"></textarea>
            <small class="cnt" :class="{ over: len(f.title) > TITLE_MAX }">{{ t('ad.nw.count', { n: len(f.title), max: TITLE_MAX }) }}</small>
            <textarea ref="dekEl" v-model="f.dek" v-grow class="dek" rows="1" :maxlength="DEK_MAX + 40" :placeholder="isLink ? t('ad.nw.d.ph.dek_link') : t('ad.nw.d.ph.dek')"
              data-testid="nf-dek" @keydown="dekKey"></textarea>
            <small v-if="f.dek" class="cnt" :class="{ over: len(f.dek) > DEK_MAX }">{{ t('ad.nw.count', { n: len(f.dek), max: DEK_MAX }) }}</small>
          </fieldset>

          <fieldset v-if="isLink" class="linkf" :disabled="!editable">
            <label>{{ t('ad.nw.d.link_h') }}<input v-model="f.link_url" type="url" placeholder="https://" data-testid="nf-link" /></label>
            <small class="muted">{{ t('ad.nw.f.link_hint') }}</small>
          </fieldset>
          <template v-else>
            <fieldset class="cvbox" :disabled="!editable">
              <template v-if="f.cover">
                <div class="cv"><img :src="f.cover.url" alt="" data-testid="nf-cover" /></div>
                <div class="cvs">
                  <label>{{ t('ad.nw.f.credit') }}<select v-model="f.cover.credit_kind"><option v-for="k in CREDIT_KINDS" :key="k" :value="k">{{ t('ad.nw.cr.' + k) }}</option></select></label>
                  <label>{{ t('ad.nw.f.credit_name') }}<input v-model="f.cover.credit" :class="{ need: !['own', 'title'].includes(f.cover.credit_kind) && !f.cover.credit }" /></label>
                  <span class="row">
                    <label class="btn sm">{{ t('ad.nw.d.img_change') }}<input type="file" accept="image/*" hidden data-testid="nf-cover-file" @change="pickCover" /></label>
                    <button type="button" class="btn sm" data-testid="nf-title-cover" @click="makeTitleCover">{{ t('ad.nw.cover.title') }}</button>
                    <button type="button" class="btn link sm" @click="f.cover = null">{{ t('ad.nw.cover.drop') }}</button>
                  </span>
                </div>
              </template>
              <div v-else class="cv-add">
                <label class="btn sm">{{ t('ad.nw.d.cover_add') }}<input type="file" accept="image/*" hidden data-testid="nf-cover-file" @change="pickCover" /></label>
                <button type="button" class="btn sm" data-testid="nf-title-cover" @click="makeTitleCover">{{ t('ad.nw.cover.title') }}</button>
                <small class="muted">{{ t('ad.nw.d.cover_size') }}</small>
              </div>
              <small v-if="state.uploading" class="muted">{{ t('ad.nw.uploading') }}</small>
            </fieldset>

            <PaperEditor ref="paper" :body="f.body" :editable="editable" :upload="upload" :marks="bodyMarks" @error="e => state.error = e" @mark="openCard" @edit="onEdit" />
            <small class="cnt body-cnt" :class="{ over: runes < lim[0] || runes > lim[1] }" data-testid="nf-body-count">{{ t('ad.nw.body_count', { n: runes, min: lim[0], max: lim[1] }) }}</small>

            <fieldset ref="impactBox" class="impact" :disabled="!editable">
              <b>{{ t('ad.nw.f.impact') }}</b><small class="muted">{{ t('ad.nw.f.impact_hint') }}</small>
              <div v-for="(_, i) in f.impact" :key="i" class="iline"><span>•</span><input v-model="f.impact[i]" data-testid="nf-impact" @keydown="impactKey(i, $event)" />
                <button type="button" class="btn link sm" :aria-label="t('ad.nw.b.del')" @click="f.impact.splice(i, 1)">✕</button></div>
              <button v-if="f.impact.length < IMPACT_MAX" type="button" class="btn link sm add1" @click="f.impact.push('')">{{ t('ad.nw.d.add_impact') }}</button>
            </fieldset>
          </template>

          <fieldset class="srcs" :disabled="!editable">
            <b>{{ t('ad.nw.f.sources') }}</b><small class="muted">{{ t('ad.nw.d.src_hint') }}</small>
            <div v-for="(s, i) in f.sources" :key="i" class="src">
              <select :value="s.source_id ?? 0" @change="fromLibrary(s, Number(($event.target as HTMLSelectElement).value))">
                <option :value="0">{{ t('ad.nw.src.pick') }}</option><option v-for="l in library" :key="l.id" :value="l.id">{{ l.name }}</option></select>
              <input v-model="s.name" :placeholder="t('ad.nw.src.name')" data-testid="nf-src-name" />
              <input v-model="s.url" :placeholder="t('ad.nw.src.url')" data-testid="nf-src-url" />
              <button type="button" class="btn link sm" :aria-label="t('ad.nw.b.del')" @click="f.sources.splice(i, 1)">✕</button>
              <select v-model="s.use"><option v-for="u in SOURCE_USES" :key="u" :value="u">{{ t('ad.nw.use.' + u) }}</option></select>
              <input v-model="s.title" :placeholder="t('ad.nw.src.title')" class="t2" />
            </div>
            <button type="button" class="btn link sm add1" @click="f.sources.push({ name: '', url: '', title: '', use: 'ref' })">{{ t('ad.nw.d.add_src') }}</button>
          </fieldset>
        </article>
      </div>

      <div v-if="sideOpen" class="side-mask" @click="sideOpen = false"></div>
      <aside class="side" :class="{ open: sideOpen }">
        <div class="stabs">
          <button v-for="x in (['check', 'settings', 'ai', 'versions'] as const).filter(x => x !== 'versions' || a)" :key="x" type="button" :class="{ on: side === x }" :data-side="x" @click="side = x">
            {{ t('ad.nw.d.tab.' + x) }}<i v-if="x === 'check' && left" class="n">{{ left }}</i></button>
          <button type="button" class="x" :aria-label="t('ad.nw.d.close')" @click="sideOpen = false">×</button>
        </div>
        <div class="sbody">
          <SideCheck v-if="side === 'check'" :f="f" :rows="rows" :left="left" :what="what" :editable="editable" :notes="notes" :marks="sideMarks" :chk="chk" :fact-st="factSt"
            :ai-busy="aiBusy" @jump="jump" @mark="openMark" @ai-style="askAiStyle" @drop-fact="i => f.facts.splice(i, 1)" />
          <SideSettings v-else-if="side === 'settings'" :f="f" :info="info" :a="a" :out="out" :editable="editable" :licenses="licenses" :section="section" :why="why" />
          <SideAi v-else-if="side === 'ai'" :f="f" :info="info" :editable="editable" :focus-p="lastP" @flash="flash" @error="e => state.error = e" />
          <div v-else-if="a" class="vers">
            <p v-if="!a.versions.length" class="muted">{{ t('ad.nw.v.none') }}</p>
            <div v-for="v in a.versions" :key="v.id" class="ver"><small class="muted">{{ t('ad.nw.v.by', { by: v.by, at: fmtDateTime(v.at) }) }}</small>
              <b>{{ v.title }}</b><span v-if="v.note">{{ v.note }}</span></div>
            <template v-if="a.corrections.length"><b>{{ t('ad.nw.corrections') }}</b>
              <div v-for="(c, i) in a.corrections" :key="i" class="ver"><small class="muted">{{ fmtDateTime(c.at) }}</small><span>{{ c.note }}</span></div></template>
            <small class="muted">{{ t('ad.nw.times', { made: fmtDateTime(a.created_at), changed: fmtDateTime(a.updated_at) }) }}</small>
            <small v-if="a.published_at" class="muted">{{ t('ad.nw.col.time') }} {{ fmtDateTime(a.published_at) }}</small>
          </div>
        </div>
      </aside>
    </div>

    <PublishSheet v-if="sheet.mode" :mode="sheet.mode" :f="f" :a="a" :section="section" :place="placeName" :bad="badRows" :left="left"
      :busy="state.busy" :error="sheet.error" @close="sheet.mode = null" @go="sheetGo" @jump="jump" />
    <MarkCard v-if="cardMark" :key="card.k" :mark="cardMark" :fact="cardMark.fact >= 0 ? f.facts[cardMark.fact] : undefined"
      :state="cardMark.fact >= 0 ? chk?.facts[chkX.indexOf(f.facts[cardMark.fact]?.x)] : undefined" :x="card.x" :y="card.y" :top="card.top" :editable="editable" :url="firstSource"
      @do="cardDo" @close="card.k = -1" />
    <div v-if="pv" class="pv-mask" @click.self="pv = false">
      <div class="pv-box"><div class="pv-head"><b>{{ t('ad.nw.d.preview') }}</b><button type="button" class="btn link" @click="pv = false">×</button></div>
        <NewsPreviews :f="f" :section="section?.name ?? ''" :link="a?.link" /></div>
    </div>
  </div>
</template>

<style scoped>
.nwe { background: #f5f1ea; min-height: calc(100vh - 52px); }
.wbar { position: sticky; top: 52px; z-index: 15; height: 52px; display: flex; align-items: center; gap: 8px; padding: 0 16px; background: #fffdf9; border-bottom: 1px solid var(--line); }
.wbar .grow { flex: 1; }
.wbar .back { padding-inline: 4px; }
.saved { color: #8a7767; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-width: 0; max-width: 360px; }
.saved.error, .saved.conflict { color: var(--bad); }
.saved.offline { color: #9a5b00; }
.wait { color: #9a5b00; white-space: nowrap; }
.st { font-size: 12px; border-radius: 4px; padding: 1px 6px; background: #eee; white-space: nowrap; }
.st[data-st=review] { background: #fbe9c8; color: #9a5b00; }
.st[data-st=scheduled] { background: #e3edfb; color: #1f4f99; }
.st[data-st=published] { background: #e6f2e6; color: #2f6b2f; }
.st[data-st=removed] { background: #fde2e2; color: #9b1c1c; }
.morew { position: relative; }
.moremenu { position: absolute; inset-inline-end: 0; top: calc(100% + 6px); z-index: 30; background: #fff; border: 1px solid var(--line); border-radius: 10px; box-shadow: 0 10px 30px rgba(0, 0, 0, .14); padding: 6px; display: grid; min-width: 170px; }
.moremenu a, .moremenu button { display: block; text-align: start; border: 0; background: none; padding: 7px 10px; border-radius: 7px; font: inherit; font-size: 14px; color: var(--ink); cursor: pointer; text-decoration: none; }
.moremenu a:hover, .moremenu button:hover { background: #f4efe8; }
.moremenu .del { color: var(--bad); }
.side-tg, .side-mask { display: none; }
.desk { display: grid; grid-template-columns: minmax(0, 1fr) 380px; align-items: start; }
.paper-wrap { padding: 20px 24px 80px; display: grid; gap: 10px; justify-items: center; min-width: 0; }
.paper-wrap > .banner { width: 100%; max-width: 780px; display: flex; gap: 10px; align-items: center; flex-wrap: wrap; }
.paper { width: 100%; max-width: 780px; background: #fff; border-radius: 14px; box-shadow: 0 1px 3px rgba(60, 40, 20, .08); padding: 22px 44px 36px 60px; display: grid; gap: 14px; }
fieldset { border: 0; padding: 0; margin: 0; min-width: 0; }
.meta { display: flex; gap: 6px; flex-wrap: wrap; align-items: center; }
.meta .grow { flex: 1; }
.chip { border: 1px solid #e6dccf; background: #faf6f0; border-radius: 999px; padding: 2px 10px; font-size: 12.5px; color: #6b5444; cursor: pointer; }
.chip:hover { border-color: #cdb99f; }
.chip.warn { background: #fff4e0; border-color: #f0d6a8; color: #8a5300; }
.top { display: grid; gap: 4px; }
.top textarea { border: 0; padding: 0; resize: none; overflow: hidden; outline: none; background: none; width: 100%; font-family: inherit; }
.top .title { font-size: 28px; font-weight: 700; line-height: 1.35; color: #2b211b; }
.top .dek { font-size: 17px; line-height: 1.65; color: #6f5a4b; margin-top: 6px; }
.top textarea::placeholder { color: #c4b8aa; }
.cnt { color: #b0a294; font-size: 12px; justify-self: end; }
.cnt.over { color: var(--bad); font-weight: 600; }
.cvbox { display: grid; gap: 8px; }
.cv { width: 100%; aspect-ratio: 16 / 9; border-radius: 10px; overflow: hidden; background: #eee; }
.cv img { display: block; width: 100%; height: 100%; object-fit: cover; }
.cvs { display: grid; grid-template-columns: 150px 1fr; gap: 8px; align-items: end; }
.cvs label { display: grid; gap: 3px; font-size: 12px; color: var(--muted); }
.cvs .row { grid-column: 1 / -1; display: flex; gap: 6px; flex-wrap: wrap; }
.cvs input.need { border-color: var(--bad); background: #fff6f5; }
.cv-add { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; padding: 14px; border: 1px dashed #dccdb9; border-radius: 10px; background: #fcfaf6; }
.body-cnt { margin-top: -10px; }
.impact { display: grid; gap: 6px; background: #fbf1df; border-radius: 12px; padding: 14px 16px; }
.impact b { font-size: 15px; color: #6b3f12; }
.impact small { margin-top: -4px; }
.iline { display: grid; grid-template-columns: 14px 1fr auto; gap: 6px; align-items: center; }
.iline span { color: #b07a3c; }
.iline input { border: 0; border-bottom: 1px dashed #e2c9a3; background: none; border-radius: 0; padding: 5px 2px; font: inherit; font-size: 15px; }
.iline input:focus { outline: none; border-bottom-color: #b07a3c; }
.add1 { justify-self: start; }
.srcs { display: grid; gap: 6px; padding-top: 12px; border-top: 1px solid var(--line); }
.srcs b { font-size: 14px; }
.src { display: grid; grid-template-columns: 130px 1fr 1.3fr 28px; gap: 6px; padding-bottom: 6px; border-bottom: 1px dashed #eee3d6; }
.src input, .src select { min-width: 0; font-size: 13px; }
.src .t2 { grid-column: 2 / 4; }
.src .btn { padding: 0; min-height: 0; }
.linkf { display: grid; gap: 6px; }
.linkf label { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.side { position: sticky; top: 104px; height: calc(100vh - 104px); overflow: auto; background: #fff; border-inline-start: 1px solid var(--line); display: flex; flex-direction: column; }
.stabs { display: flex; gap: 2px; padding: 8px 10px 0; border-bottom: 1px solid var(--line); position: sticky; top: 0; background: #fff; z-index: 2; }
.stabs button { border: 0; background: none; padding: 8px 10px; font: inherit; font-size: 13.5px; color: #7a6a5c; cursor: pointer; border-bottom: 2px solid transparent; display: inline-flex; gap: 4px; align-items: center; }
.stabs button.on { color: #2b211b; font-weight: 600; border-bottom-color: #9b1c1c; }
.stabs .n { font-style: normal; background: #9b1c1c; color: #fff; border-radius: 999px; font-size: 11px; padding: 0 6px; line-height: 17px; }
.stabs .x { margin-inline-start: auto; display: none; font-size: 20px; }
.sbody { padding: 14px 16px 40px; }
.vers { display: grid; gap: 8px; }
.ver { display: grid; gap: 2px; padding: 6px 0; border-top: 1px solid var(--line); }
.cview { padding: 20px 24px 60px; display: grid; gap: 10px; }
.ai-flash { animation: aiflash 3s ease-out; }
@keyframes aiflash { 0%, 60% { background-color: #efe7fb; } 100% { background-color: transparent; } }
.impact.ai-flash { animation: aiflash2 3s ease-out; }
@keyframes aiflash2 { 0%, 60% { background-color: #efe7fb; } 100% { background-color: #fbf1df; } }
.pv-mask { position: fixed; inset: 0; z-index: 60; background: rgba(30, 22, 16, .4); display: grid; place-items: center; padding: 20px; }
.pv-box { background: #f7f3ee; border-radius: 14px; padding: 14px 18px 20px; width: min(900px, 100%); max-height: 100%; overflow: auto; display: grid; gap: 10px; }
.pv-head { display: flex; justify-content: space-between; align-items: center; }
.ro .top textarea { cursor: default; }
@media (max-width: 1099px) {
  .desk { grid-template-columns: minmax(0, 1fr); }
  .side-tg { display: inline-flex; }
  .side-mask { display: block; position: fixed; inset: 0; z-index: 54; background: rgba(30, 22, 16, .3); }
  .side { position: fixed; top: 0; bottom: 0; inset-inline-end: 0; height: auto; width: 380px; max-width: 92vw; z-index: 55; transform: translateX(100%); visibility: hidden; transition: transform .18s ease; box-shadow: -10px 0 30px rgba(0, 0, 0, .18); }
  .side.open { transform: none; visibility: visible; }
  .stabs .x { display: inline-block; }
}
@media (max-width: 760px) {
  .wbar { padding: 0 8px; gap: 6px; overflow-x: auto; }
  .saved { display: none; }
  .paper-wrap { padding: 10px 8px 60px; }
  .paper { padding: 16px 16px 28px 16px; border-radius: 10px; }
  .top .title { font-size: 22px; }
  .src { grid-template-columns: 1fr 1fr 28px; }
  .src .t2 { grid-column: 1 / -1; }
}
</style>

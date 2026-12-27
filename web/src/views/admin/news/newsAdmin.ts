// 河马新闻 in the platform's back office (docs/NEWS_DESIGN.md §6): the desk's
// list, the writing page, the inbox, sources and licences, sections and
// topics, complaints and the editors. A news editor signs in here and sees
// these pages only. Texts are [zh, en]; the prefix is ad.nw.
import { reactive } from 'vue'
import { ApiError, del, get, post, put } from '../../../api'
import { extend, t } from '../../../i18n'
import { sendFile } from '../../../directUpload'
import type { NewsBlock, NewsComment, NewsCover, NewsSource } from '../../../news'

export interface NewsEditorRole { name: string; slug: string; can_review: boolean }
export interface NewsSection {
  id: number; code: string; name: string; names: Record<string, string>; sort: number; scope: 'country' | 'global'; alert: boolean
  comment_mode: 'open' | 'review' | 'off'; review: boolean; in_feed: boolean; countries: string[]; active: boolean; articles?: number
}
export interface NewsPlace { id: number; country: string; name: string; slug: string }
export interface NewsDeskInfo {
  admin: boolean; can_review: boolean; editor?: NewsEditorRole; sections: NewsSection[]; places: NewsPlace[]; countries: string[]; waiting: number
  // the second batch: the inbox, licences ending, complaints, topics, what AI does
  inbox: number; urgent: number; licenses_ending: number; complaints: number; complaints_late: number; topics: NewsTopic[]; ai_draft: boolean; translate: boolean
  // the third batch (docs/NEWS_DESK_DESIGN.md §10.1): the stories whose notes @-ed me unread, who is on the desk to @
  mentions: number; people: NewsPerson[]
  // what the operations API wrote for me, waiting (docs/OPS_API_DESIGN.md YY74, 待我复核 · 来自接口)
  ops?: number
}
export interface NewsPerson { id: number; name: string }
// a fact to check (docs/NEWS_DESK_DESIGN.md §6.2): how it was checked — as the source says (ok), written
// again as it says (fixed), on another ground (other, basis); who and when the server writes
export interface NewsFact { x: string; ok: boolean; how?: '' | 'ok' | 'fixed' | 'other'; basis?: string; by?: string; by_id?: number; at?: string }
export interface NewsTopic {
  id: number; slug: string; name: string; names: Record<string, string>; intro: string; cover: NewsCover | null; starts_on: string; ends_on: string
  active: boolean; articles: number
}
export interface NewsLicense {
  id: number; source_id: number; source: string; scope: 'full' | 'summary' | 'image'; starts_on: string; ends_on: string; may_retitle: boolean
  may_index: boolean; contact: string; note: string; has_file: boolean; usable: boolean; ending: boolean; ended: boolean; reposts: number; created_at?: string
}
// ops: pushed through the platform's operations API with this key (docs/OPS_API_DESIGN.md YY71): the inbox says 接口
export interface NewsLeadItem { id: number; source_id: number; source: string; trust: string; url: string; title: string; summary?: string; lang?: string; published_at?: string; ops?: string }
export interface NewsLead {
  id: number; title: string; note?: string; section_id: number; section?: string; country?: string; plaza_id: number; city?: string
  weight: 'normal' | 'important' | 'urgent'; status: 'new' | 'written' | 'ignored' | 'merged'; merged_into?: number; article_id?: number
  first_at: string; ai_read: boolean; items: NewsLeadItem[]
}
export interface NewsInboxPage { items: NewsLead[]; total: number; counts: Record<string, number>; ai: boolean }
export interface NewsLinkIn { item_id: number; title: string; dek: string; section_id: number; scope: string; country: string; plaza_id: number }
export interface NewsComplaint {
  id: number; article_id: number; title: string; article_status: string; reason: string; body: string; email: string; signed_in: boolean
  status: 'open' | 'rejected' | 'corrected' | 'removed'; result: string; handled_by?: string; handled_at?: string; created_at: string; overdue: boolean
}
export interface NewsDraft { titles: string[]; dek: string; body: NewsBlock[]; impact: string[]; facts: NewsFact[]; style?: NewsAIStyle[] }
// the model's style check (§6.3): the words as written, what instead, why
export interface NewsAIStyle { text: string; fix: string; why: string }
export interface NewsDeskRow {
  id: number; kind: string; status: string; title: string; section_id: number; section: string; alert: boolean; scope: string; country: string
  plaza?: string; weight: string; pinned: boolean; author_id: number; author: string; mine: boolean; publish_at?: string; published_at?: string
  removed_at?: string; updated_at: string; views: number; likes: number; comments: number; shares: number; waiting: number
  // the second batch (docs/NEWS_DESK_DESIGN.md §12.1): what a draft lacks, since when one waits for review, a brief past its time
  missing?: string[]; submitted_at?: string; expires_at?: string; expired?: boolean
  // the third batch (§10, §11): sent to review how many times, another editor writing it, a note @-ed me unread, a 修改稿 (waiting for review)
  submits: number; editing?: string; mentioned?: boolean; pending?: boolean; pending_review?: boolean
  // written through the operations API by this key (YY74, 来自接口); ops_pending: its 修改稿 is the key's
  ops?: string; ops_pending?: boolean
}
export interface NewsDeskPage { items: NewsDeskRow[]; total: number; counts: Record<string, number> }
export interface NewsIn {
  kind: string; lang: string; title: string; dek: string; body: NewsBlock[]; impact: string[]; cover: NewsCover | null; section_id: number
  scope: string; country: string; plaza_id: number; weight: string; pinned_until: string | null; sensitive: string[]; comment_mode: string
  comment_days: number | null; push: boolean; used_ai: boolean; sources: NewsSource[]; checks: Record<string, boolean>; refs: string
  publish_at: string | null; correction?: string; note?: string
  // the second batch (§4.1, §6.3): its topic, a licensed copy's licence, a link's original, the facts AI asks to check
  topic_id: number; license_id: number; link_url: string; facts: NewsFact[]
  // the save this page read (docs/NEWS_DESK_DESIGN.md §10.3): one older is refused, not written over another's
  rev?: number
  // a brief holds until (§12.3); the style marks let be (§6.3)
  expires_at?: string | null; style_skip?: string[]
}

// ---- the checks in the text (§6, §13.4) ----
// a place the check points at: field and block (a list's line: item), From and To in the page's characters;
// kind fact (to check), fact_ok, nosrc (not in the material), similar (too like it), style
export type MarkKind = 'fact' | 'fact_ok' | 'nosrc' | 'similar' | 'style'
export interface NewsMark {
  field: 'title' | 'dek' | 'body' | 'impact'; block: number; item: number; from: number; to: number; kind: MarkKind; text: string
  fact: number; rule?: string; fix?: string; hint?: string; word?: number; key?: string
}
export interface NewsFactState { found: boolean; in_src: boolean; src?: string; open: boolean; bad: boolean }
export interface NewsCheck { missing: string[]; facts: NewsFactState[]; marks: NewsMark[]; style: number; review: boolean; ai_style: boolean }
export const checkNews = (n: NewsIn) => post<NewsCheck>(D + '/check', n)
// the style rules and the word list (§6.3)
export const STYLE_RULES = ['space', 'date', 'bait', 'money', 'vague', 'twice', 'punct', 'long'] as const
export interface NewsStyleWord { id: number; word: string; suggest: string; note: string; active: boolean; by: string; updated_at: string }
export interface NewsStyleRule { rule: string; active: boolean; why: string; by?: string; at?: string; reports: number }
export interface NewsStyleReport {
  id: number; rule: string; word_id?: number; word?: string; text: string; context: string; article_id?: number; title?: string; by: string; created_at: string
}
export interface NewsStylePage { rules: NewsStyleRule[]; words: NewsStyleWord[]; reports: NewsStyleReport[] }
export const newsStyle = () => get<NewsStylePage>(D + '/style')
export const saveStyleWord = (w: { id?: number; word: string; suggest: string; note: string; active: boolean }) =>
  w.id ? put<{ id: number }>(`${D}/style-words/${w.id}`, w) : post<{ id: number }>(D + '/style-words', w)
export const deleteStyleWord = (id: number) => del(`${D}/style-words/${id}`)
export const setStyleRule = (rule: string, active: boolean, why: string) => put(`${D}/style-rules/${rule}`, { active, why })
export const reportStyle = (r: { rule: string; word_id?: number; text: string; context: string; article_id: number }) => post<{ id: number }>(D + '/style-reports', r)
export const doneStyleReport = (id: number) => post(`${D}/style-reports/${id}/done`, {})
// what a story said before an update (update), or what was sent to review (submit)
export interface NewsVersion {
  id: number; kind: 'update' | 'submit'; by: string; title: string; dek: string; body: NewsBlock[]; impact: string[]; cover?: NewsCover | null
  sources?: NewsSource[]; link_url?: string; note: string; fact_changed: boolean; at: string
}
// a published story's 修改稿 (§11.1): its words as changed, not out yet; what it was sent to review with
export interface NewsPending {
  title: string; dek: string; body: NewsBlock[]; impact: string[]; cover: NewsCover | null; sources: NewsSource[]; facts: NewsFact[]; link_url: string
  style_skip: string[]; fact_changed?: boolean; correction?: string; note?: string; by?: string
  // whether AI helped with these words, and the boxes ticked for them (review d70f746 F24-9)
  used_ai: boolean; checks: Record<string, boolean>
}
// who writes a story (§10.4): me, or another, who last saved it at
export interface NewsEditing { mine: boolean; by?: string; by_id?: number; at?: string }
export interface NewsNote {
  // ops_create, ops_edit, ops_update: the operations API wrote, changed or sent a 修改稿 (YY72–YY74); body is the key's name
  id: number; kind: 'note' | 'return' | 'approve' | 'submit' | 'takeover' | 'ops_create' | 'ops_edit' | 'ops_update'; by: string; by_id: number; body: string; quote?: string
  mentions: NewsPerson[]; at: string; unread?: boolean
}
export interface NewsDeskArticle extends Omit<NewsIn, 'comment_days'> {
  id: number; status: string; unconfirmed: boolean; comment_days: number; comments_until?: string | null; author_id: number; reviewer_id: number
  submitted_at?: string | null; published_at?: string | null; modified_at?: string | null; removed_at?: string | null; removed_reason: string
  review_note: string; likes: number; comments: number; saves: number; shares: number; views: number; created_at: string; updated_at: string
  author: { name: string; slug?: string }; reviewer?: string; versions: NewsVersion[]; corrections: { note: string; at: string }[]
  needs_review: boolean; missing: string[]; similar: string[]; may_edit: boolean; may_approve: boolean; may_remove: boolean; link?: string
  rev: number
  // the third batch: the 修改稿 and whether it waits for review, how many times sent to review, another editor writing it
  pending?: NewsPending; pending_at?: string; pending_review: boolean; submits: number; editing?: NewsEditing
  // the notes that @ me, not read yet
  unread_notes?: number
  // written through the operations API (YY72–YY75): the key, whether an editor saved it since (then it is theirs), the key of a 修改稿 waiting
  ops?: { key: string; taken: boolean; pending_key?: string }
}
export interface NewsDeskComment extends NewsComment { held: boolean; sources?: string[]; case_id?: number; reports?: number; editor?: string }
export interface NewsSourceRow {
  id: number; name: string; url: string; rss: string; kind: string; country: string; plaza_id: number; lang: string; use: string; trust: string
  every_min: number; status: string; fetched_at?: string; error?: string; articles: number; created_at?: string
  // fetched (§6.5): failing since, leads in 7 days, complaints upheld, the licence ("" none, "-" no end, else its last day)
  error_since?: string; leads_7d?: number; complaints?: number; license_until?: string; license_soon?: boolean
}
export interface NewsEditor {
  user_id: number; username: string; name: string; slug: string; bio: string; avatar: string; can_review: boolean; active: boolean; admin: boolean
  articles: number; created_at: string; last_login_at?: string; two_step?: boolean
}
export interface NewsEditorIn { username?: string; self?: boolean; name: string; slug: string; bio: string; avatar: string; can_review: boolean; active?: boolean }

const D = '/admin/news'
export const deskInfo = () => get<NewsDeskInfo>(D + '/me')
// view is a quick pick (docs/NEWS_DESK_DESIGN.md §12.1): mine (my drafts), review_me (waiting for me to review)
export const deskList = (q: { status: string; view?: string; kind: string; section: number; country: string; mine: boolean; q: string; page: number }) =>
  get<NewsDeskPage>(`${D}/articles?status=${q.status}&view=${q.view ?? ''}&kind=${q.kind}&section=${q.section || ''}&country=${encodeURIComponent(q.country)}&mine=${q.mine ? 1 : ''}&q=${encodeURIComponent(q.q)}&page=${q.page}`)
export const deskArticle = (id: number) => get<NewsDeskArticle>(`${D}/articles/${id}`)
// key: a new story's own, the same until it is made: a try whose answer was lost made it already (review d70f746 F24-19)
export const saveArticle = (id: number, n: NewsIn, key = '') => id ? put<NewsDeskArticle>(`${D}/articles/${id}`, n)
  : post<NewsDeskArticle>(D + '/articles', n, key ? { 'Idempotency-Key': key } : undefined)
export const deleteDraft = (id: number) => del(`${D}/articles/${id}`)
export type NewsStep = 'publish' | 'submit' | 'approve' | 'return' | 'unschedule' | 'remove'
// approve: the save the reviewer read (rev), and for a story not out yet how much it weighs and when it goes out (null: now)
export interface NewsStepIn { note?: string; reason?: string; rev?: number; weight?: string; publish_at?: string | null }
export const stepArticle = (id: number, step: NewsStep, body: NewsStepIn = {}) => post<NewsDeskArticle>(`${D}/articles/${id}/${step}`, body)
export const copyArticle = (id: number) => post<{ id: number }>(`${D}/articles/${id}/copy`)
// one writer at a time (§10.4): held every 30 seconds by the page, let go when it closes, taken over
export const lockArticle = (id: number, take = false) => post<NewsEditing>(`${D}/articles/${id}/${take ? 'takeover' : 'lock'}`, {})
export function unlockArticle(id: number) {
  // the page may be going: the request goes on without it
  void fetch(`/api/v1${D}/articles/${id}/lock`, { method: 'DELETE', keepalive: true, credentials: 'same-origin',
    headers: { 'X-Requested-With': 'waimai-web', 'X-Session': 'admin' } }).catch(() => null)
}
// the notes (§10.1)
export const articleNotes = (id: number) => get<{ items: NewsNote[] }>(`${D}/articles/${id}/notes`).then(r => r.items)
export const addNote = (id: number, n: { body: string; quote: string; mentions: number[] }) => post<{ items: NewsNote[] }>(`${D}/articles/${id}/notes`, n).then(r => r.items)
// 更新 (§11): the 修改稿 out, or to review when a fact changed in a story that is reviewed
export const updateArticle = (id: number, u: { fact_changed: boolean; correction: string; note: string; rev: number }) => post<NewsDeskArticle>(`${D}/articles/${id}/update`, u)
export const discardPending = (id: number) => del<NewsDeskArticle>(`${D}/articles/${id}/pending`)
// rev: the save the page read, whose 修改稿 the editor said yes to writing over
export const restoreVersion = (id: number, vid: number, rev: number) => post<NewsDeskArticle>(`${D}/articles/${id}/versions/${vid}/restore`, { rev })
// a preview link (§9): 24 hours, for someone not on the desk
export const previewLink = (id: number) => post<{ path: string; expires_at: string }>(`${D}/articles/${id}/preview-link`, {})
export const setCommentMode = (id: number, mode: string, until: string | null) => put(`${D}/articles/${id}/comment-mode`, { mode, until })
export const deskComments = (id: number, status = '') => get<{ items: NewsDeskComment[] }>(`${D}/articles/${id}/comments?status=${status}`).then(r => r.items)
export const replyComment = (id: number, body: string, replyTo = 0) => post<{ id: number }>(`${D}/articles/${id}/comments`, { body, reply_to: replyTo })
export const pickComment = (id: number, cid: number, on: boolean) => put(`${D}/articles/${id}/comments/${cid}/pick`, { on })
export const approveComment = (id: number, cid: number) => post(`${D}/articles/${id}/comments/${cid}/approve`)
export const hideComment = (id: number, cid: number) => post(`${D}/articles/${id}/comments/${cid}/hide`)
export const similarSentences = (refs: string, body: NewsBlock[]) => post<{ similar: string[] }>(D + '/similar', { refs, body }).then(r => r.similar)
export const newsSources = (q = '') => get<{ items: NewsSourceRow[] }>(`${D}/sources?q=${encodeURIComponent(q)}`).then(r => r.items)
export const saveSource = (s: NewsSourceRow) => s.id ? put<{ id: number }>(`${D}/sources/${s.id}`, s) : post<{ id: number }>(D + '/sources', s)
export const newsSections = () => get<{ items: NewsSection[] }>(D + '/sections').then(r => r.items)
export const saveSection = (s: NewsSection) => s.id ? put<{ id: number }>(`${D}/sections/${s.id}`, s) : post<{ id: number }>(D + '/sections', s)
export const newsEditors = () => get<{ items: NewsEditor[] }>(D + '/editors').then(r => r.items)
export const createEditor = (e: NewsEditorIn) => post<{ editor: NewsEditor; password: string }>(D + '/editors', e)
export const saveEditor = (uid: number, e: NewsEditorIn) => put(`${D}/editors/${uid}`, e)
export const resetEditorPassword = (uid: number) => post<{ password: string }>(`${D}/editors/${uid}/password`)
// the second batch: fetching, the inbox, licences, topics, complaints, AI drafts
export const fetchSource = (id: number) => post<{ new: number; error: string }>(`${D}/sources/${id}/fetch`)
export const newsInbox = (q: { status: string; section: number; country: string; weight: string; q: string; page: number }) =>
  get<NewsInboxPage>(`${D}/inbox?status=${q.status}&section=${q.section || ''}&country=${encodeURIComponent(q.country)}&weight=${q.weight}&q=${encodeURIComponent(q.q)}&page=${q.page}`)
export const writeLead = (id: number) => post<{ id: number }>(`${D}/leads/${id}/write`)
export const linkLead = (id: number, l: NewsLinkIn) => post<{ id: number; status: string }>(`${D}/leads/${id}/link`, l)
export const setLead = (id: number, what: 'ignore' | 'reopen' | 'merge', into = 0) => post(`${D}/leads/${id}/${what}`, { into })
export const newsLicenses = (source = 0) => get<{ items: NewsLicense[] }>(`${D}/licenses?source=${source || ''}`).then(r => r.items)
export const saveLicense = (l: NewsLicense) => l.id ? put<{ id: number }>(`${D}/licenses/${l.id}`, l) : post<{ id: number }>(D + '/licenses', l)
export const licenseFile = (id: number, file: Blob) => sendFile(`${D}/licenses/${id}/file`, 'news_doc', file)
export const licenseFileURL = (id: number) => `/api/v1${D}/licenses/${id}/file`
export const newsTopics = () => get<{ items: NewsTopic[] }>(D + '/topics').then(r => r.items)
export const saveTopic = (x: NewsTopic) => x.id ? put<{ id: number }>(`${D}/topics/${x.id}`, x) : post<{ id: number }>(D + '/topics', x)
export const newsComplaints = (status: string, page = 1) => get<{ items: NewsComplaint[]; total: number }>(`${D}/complaints?status=${status}&page=${page}`)
export const handleComplaint = (id: number, a: { action: 'reject' | 'correct' | 'remove'; result: string; correction?: string }) => post(`${D}/complaints/${id}`, a)
// part asks for one piece (docs/NEWS_DESK_DESIGN.md §8): titles, dek, impact, or shorter (text said in fewer words)
export type NewsDraftPart = '' | 'titles' | 'dek' | 'impact' | 'shorter' | 'style'
export const draftNews = (d: { kind: string; refs: string; sources: NewsSource[]; part?: NewsDraftPart; text?: string }) => post<NewsDraft>(D + '/ai-draft', d)
// 新闻数据 (§6.8): who may review sees it
export interface NewsStatDay { day: string; reads: number; done: number }
export interface NewsStatRow { name: string; code?: string; articles: number; reads: number; avg_reads?: number }
export interface NewsStatArticle {
  id: number; title: string; kind: string; section: string; published_at: string | null; status: string; reads: number; done: number
  from_search: number; from_share: number; from_push: number; likes: number; comments: number; saves: number; shares: number
  ways: Record<string, number>; signups: number
}
export interface NewsStatsPage {
  from: string; to: string; days: NewsStatDay[]; total: NewsStatArticle; sections: NewsStatRow[]; sources: NewsStatRow[]; editors: NewsStatRow[]
  ips: { country: string; month: string; ips: number }[]; articles: NewsStatArticle[]
  singapore: { this: number; last: number; limit: number; near: boolean }
  pushes: { kind: 'alert' | 'daily'; title: string; article_id: number; country: string; city: string; sent: number; at: string }[]
}
export const newsStats = (days: number) => get<NewsStatsPage>(`${D}/stats?days=${days}`)

// the counts in the menu, kept current on every page of the desk (§6.4, §6.9)
// lead: may review (the platform's admins too), who see the data page
// mentions: the stories whose notes @-ed me unread (docs/NEWS_DESK_DESIGN.md §10.1)
export const deskCounts = reactive({ inbox: 0, urgent: 0, complaints: 0, late: 0, ending: 0, lead: false, mentions: 0 })
export async function loadDeskCounts() {
  const i = await deskInfo()
  Object.assign(deskCounts, { inbox: i.inbox, urgent: i.urgent, complaints: i.complaints, late: i.complaints_late, ending: i.licenses_ending,
    lead: i.admin || i.can_review, mentions: i.mentions })
}

// ---- pictures: drawn here, a JPEG under 1 MB, then kept ----
export const COVER_W = 1200, COVER_H = 675, SMALL_W = 480, SMALL_H = 270
const blobOf = (c: HTMLCanvasElement, q = 0.85) => new Promise<Blob>((done, fail) => c.toBlob(b => b ? done(b) : fail(new Error(t('ad.nw.e_picture'))), 'image/jpeg', q))
async function imageOf(file: Blob): Promise<HTMLImageElement> {
  const img = new Image()
  img.src = URL.createObjectURL(file)
  try { await img.decode() } finally { setTimeout(() => URL.revokeObjectURL(img.src), 1000) }
  return img
}
// drawn to w×h, the middle of it kept (a cover is 16:9)
function fill(img: CanvasImageSource & { naturalWidth?: number; naturalHeight?: number; width: number; height: number }, w: number, h: number): HTMLCanvasElement {
  const c = document.createElement('canvas')
  c.width = w; c.height = h
  const iw = img.naturalWidth || img.width, ih = img.naturalHeight || img.height
  const s = Math.max(w / iw, h / ih)
  const g = c.getContext('2d')!
  g.fillStyle = '#fff'; g.fillRect(0, 0, w, h)
  g.imageSmoothingQuality = 'high'
  g.drawImage(img, (w - iw * s) / 2, (h - ih * s) / 2, iw * s, ih * s)
  return c
}
async function keep(blob: Blob, w: number, h: number) {
  return sendFile<{ url: string; w: number; h: number }>(`${D}/images?w=${w}&h=${h}`, 'news', blob)
}
// a cover from a picture: 1200×675 and the list's 480×270
export async function coverFrom(file: Blob, creditKind: string, credit: string): Promise<NewsCover> {
  const img = await imageOf(file)
  const big = fill(img, COVER_W, COVER_H)
  const [a, b] = await Promise.all([keep(await blobOf(big), COVER_W, COVER_H), keep(await blobOf(fill(big, SMALL_W, SMALL_H)), SMALL_W, SMALL_H)])
  return { url: a.url, w: COVER_W, h: COVER_H, small: b.url, credit_kind: creditKind, credit }
}
// "生成标题图" (§4.4): the title on the house red, the section and the name
export async function titleCover(title: string, section: string): Promise<NewsCover> {
  const c = document.createElement('canvas')
  c.width = COVER_W; c.height = COVER_H
  const g = c.getContext('2d')!
  const grad = g.createLinearGradient(0, 0, COVER_W, COVER_H)
  grad.addColorStop(0, '#9b1c1c'); grad.addColorStop(1, '#6e1010')
  g.fillStyle = grad; g.fillRect(0, 0, COVER_W, COVER_H)
  g.fillStyle = 'rgba(233, 185, 73, .9)'; g.fillRect(80, 96, 10, 64)
  const font = '"PingFang SC", "Noto Sans SC", "Microsoft YaHei", sans-serif'
  g.fillStyle = '#f6d27a'; g.font = `600 40px ${font}`; g.textBaseline = 'middle'
  g.fillText(section, 110, 128)
  g.fillStyle = '#fff'; g.font = `700 68px ${font}`; g.textBaseline = 'alphabetic'
  // wrapped by width, at most three lines
  const lines: string[] = []
  let line = ''
  for (const ch of [...title]) {
    if (g.measureText(line + ch).width > COVER_W - 180) { lines.push(line); line = ch } else line += ch
  }
  if (line) lines.push(line)
  if (lines.length > 3) { lines.length = 3; lines[2] = lines[2].slice(0, -1) + '…' }
  lines.forEach((l, i) => g.fillText(l, 80, 300 + i * 96))
  g.fillStyle = 'rgba(255, 255, 255, .85)'; g.font = `600 34px ${font}`
  g.fillText(t('ad.nw.brand'), 80, COVER_H - 70)
  const [a, b] = await Promise.all([keep(await blobOf(c, 0.9), COVER_W, COVER_H), keep(await blobOf(fill(c, SMALL_W, SMALL_H)), SMALL_W, SMALL_H)])
  return { url: a.url, w: COVER_W, h: COVER_H, small: b.url, credit_kind: 'title', credit: '' }
}
// a picture in the text: at most 1200 wide
export async function bodyPicture(file: Blob): Promise<{ url: string; w: number; h: number }> {
  const img = await imageOf(file)
  const s = Math.min(1, 1200 / img.naturalWidth)
  const w = Math.round(img.naturalWidth * s), h = Math.round(img.naturalHeight * s)
  const c = document.createElement('canvas')
  c.width = w; c.height = h
  const g = c.getContext('2d')!
  g.fillStyle = '#fff'; g.fillRect(0, 0, w, h)
  g.drawImage(img, 0, 0, w, h)
  return keep(await blobOf(c), w, h)
}

// an editor's picture on the author page: 240×240
export async function avatarPicture(file: Blob): Promise<string> {
  const img = await imageOf(file)
  return (await keep(await blobOf(fill(img, 240, 240)), 240, 240)).url
}

// what keeps a news from going out, in words; the errors of the desk
export const missingWord = (k: string) => t('ad.nw.miss.' + k)
export function deskError(e: unknown): string {
  if (e instanceof ApiError) {
    const d = (e as ApiError & { details?: { missing?: string[] } }).details
    if (e.code === 'NEWS_NOT_READY' && d?.missing?.length) return t('ad.nw.e_not_ready', { what: d.missing.map(missingWord).join('、') })
    const k = 'ad.nw.e.' + e.code
    if (t(k) !== k) return t(k)
  }
  return (e as Error)?.message || String(e)
}

export const KINDS = ['report', 'brief', 'repost', 'link'] as const
export const STATUSES = ['draft', 'review', 'scheduled', 'published', 'removed'] as const
export const WEIGHTS = ['normal', 'important', 'top'] as const
export const SCOPES = ['city', 'country', 'global'] as const
export const SENSITIVE = ['case', 'casualty', 'politics', 'minor'] as const
export const CREDIT_KINDS = ['own', 'licensed', 'public', 'stock', 'title'] as const
export const SOURCE_USES = ['ref', 'quote', 'image'] as const
export const MODES = ['open', 'review', 'off'] as const
// the facts are checked one by one in the text (docs/NEWS_DESK_DESIGN.md §6.2), not with a box
export const CHECKS = ['sources', 'no_names'] as const
export const SOURCE_KINDS = ['gov', 'embassy', 'local', 'chinese', 'group', 'other'] as const
export const SOURCE_RIGHTS = ['link', 'quote', 'licensed', 'public'] as const
export const SOURCE_TRUSTS = ['official', 'major', 'normal', 'watch'] as const
export const TITLE_MAX = 40, DEK_MAX = 80, IMPACT_MAX = 5
export const BODY_RUNES: Record<string, [number, number]> = { report: [150, 5000], brief: [30, 300], repost: [30, 20000] }
// the checklist of a kind (the server's newsChecksOf)
export const checksOf = (kind: string): readonly string[] => kind === 'repost' ? ['sources', 'no_names'] : kind === 'link' ? ['sources'] : CHECKS
export const LICENSE_SCOPES = ['full', 'summary', 'image'] as const
export const LEAD_WEIGHTS = ['normal', 'important', 'urgent'] as const
export const COMPLAINT_REASONS = ['copyright', 'privacy', 'false', 'other'] as const

extend({
  'ad.nw.g': ['新闻', 'News'],
  'ad.nw.brand': ['河马新闻', 'Hippo News'],
  'ad.nw.nav': ['稿件', 'Stories'], 'ad.nw.write': ['写稿', 'Write'], 'ad.nw.sources': ['来源', 'Sources'], 'ad.nw.sections': ['栏目', 'Sections'],
  'ad.nw.editors': ['新闻编辑', 'News editors'],
  'ad.nw.intro': ['编辑写的报道和快讯。普通稿子编辑自己发；安全提醒、涉及案件伤亡、政治宗教民族、未成年人和要推送的，提交给另一位“可以复核”的编辑。', 'Reports and briefs by the editors. Most go out when the editor says; safety alerts, cases, deaths, politics, religion, ethnicity, minors and pushes go to another editor who may review.'],
  // the list
  'ad.nw.st.all': ['全部', 'All'], 'ad.nw.st.draft': ['草稿', 'Drafts'], 'ad.nw.st.review': ['待复核', 'To review'], 'ad.nw.st.scheduled': ['定时', 'Scheduled'],
  'ad.nw.st.published': ['已发布', 'Published'], 'ad.nw.st.removed': ['已下架', 'Taken down'],
  'ad.nw.k.report': ['报道', 'Report'], 'ad.nw.k.brief': ['快讯', 'Brief'], 'ad.nw.k_all': ['全部种类', 'All kinds'],
  'ad.nw.k.repost': ['授权转载', 'Licensed copy'], 'ad.nw.k.link': ['外链', 'Link'],
  'ad.nw.sec_all': ['全部栏目', 'All sections'], 'ad.nw.cc_all': ['全部国家', 'All countries'], 'ad.nw.mine': ['只看我的', 'Mine only'],
  'ad.nw.search': ['搜标题', 'Search titles'], 'ad.nw.none': ['没有稿件', 'No stories'],
  'ad.nw.col.title': ['标题', 'Title'], 'ad.nw.col.kind': ['种类', 'Kind'], 'ad.nw.col.section': ['栏目', 'Section'], 'ad.nw.col.where': ['范围', 'Where'],
  'ad.nw.col.author': ['编辑', 'Editor'], 'ad.nw.col.status': ['状态', 'Status'], 'ad.nw.col.time': ['发布时间', 'Out at'],
  'ad.nw.col.views': ['阅读', 'Reads'], 'ad.nw.col.comments': ['评论', 'Comments'], 'ad.nw.col.shares': ['转发', 'Shares'],
  'ad.nw.sc.global': ['全球', 'Everywhere'], 'ad.nw.sc.country': ['国家', 'Country'], 'ad.nw.sc.city': ['城市', 'City'],
  'ad.nw.w.normal': ['普通', 'Normal'], 'ad.nw.w.important': ['重要', 'Important'], 'ad.nw.w.top': ['头条', 'Top story'],
  'ad.nw.pinned': ['置顶', 'Pinned'], 'ad.nw.waiting': ['{n} 条评论待处理', '{n} comments waiting'],
  'ad.nw.copy': ['复制成新稿', 'Copy as new'], 'ad.nw.edit_row': ['修改', 'Edit'], 'ad.nw.open_page': ['看页面', 'Open page'],
  'ad.nw.no_byline': ['你还没有署名，稿子会署“河马新闻编辑部”。想署自己的名字，到“新闻编辑”里加。', 'You have no byline: your stories are signed “Hippo News desk”. Add yours under “News editors”.'],
  // the writing page
  'ad.nw.new': ['新稿件', 'New story'], 'ad.nw.edit': ['编辑稿件', 'Edit story'], 'ad.nw.back': ['‹ 稿件', '‹ Stories'],
  'ad.nw.f.kind': ['种类', 'Kind'], 'ad.nw.f.section': ['栏目', 'Section'], 'ad.nw.f.scope': ['范围', 'Where'], 'ad.nw.f.country': ['国家', 'Country'],
  'ad.nw.f.city': ['城市', 'City'], 'ad.nw.f.weight': ['重要程度', 'Weight'], 'ad.nw.f.pin': ['置顶到', 'Pinned until'],
  'ad.nw.f.title': ['标题', 'Title'], 'ad.nw.f.dek': ['导语', 'Lead'], 'ad.nw.f.body': ['正文', 'Text'], 'ad.nw.f.impact': ['对你有什么影响', 'What it means for you'],
  'ad.nw.f.impact_hint': ['2–5 条，一条一句话；快讯可以不写', '2 to 5 lines of one sentence; briefs may leave it out'],
  'ad.nw.f.sources': ['来源', 'Sources'], 'ad.nw.f.refs': ['参考资料（只给编辑看，不公开，30 天后清空）', 'Reference text (editors only, never shown, cleared after 30 days)'],
  'ad.nw.f.refs_ph': ['把原文贴在这里：查重用它，看你的正文有没有照抄', 'Paste the original here: the likeness check compares your text with it'],
  'ad.nw.f.cover': ['封面', 'Cover'], 'ad.nw.f.credit': ['图片来源', 'Picture from'], 'ad.nw.f.credit_name': ['来源名称', 'Credit'],
  'ad.nw.f.sensitive': ['涉及', 'Touches on'], 'ad.nw.f.comments': ['评论', 'Comments'], 'ad.nw.f.comment_days': ['评论开放天数（0 是一直开放）', 'Days open for comments (0: always)'],
  'ad.nw.f.publish_at': ['定时发布（空着就是马上发）', 'Publish at (empty: now)'], 'ad.nw.f.push': ['推送给这个国家（城市稿推这个城市）打开了安全提醒的顾客，每人每天最多 2 条；要另一位编辑复核后才发', 'Push to customers of the country (of the city for a city story) with safety alerts on, 2 a day each at most; another editor reviews it first'],
  'ad.nw.f.used_ai': ['用了 AI 翻译或整理', 'AI helped translate or organize'], 'ad.nw.f.lang': ['语言', 'Language'],
  'ad.nw.f.correction': ['更正说明（改了事实就要写，会显示在文末）', 'Correction (needed when a fact changed; shown at the end)'],
  'ad.nw.f.note': ['这次改了什么（只给编辑看）', 'What changed (editors only)'],
  'ad.nw.sens.case': ['案件', 'A case'], 'ad.nw.sens.casualty': ['伤亡', 'Deaths or injuries'], 'ad.nw.sens.politics': ['政治宗教民族', 'Politics, religion, ethnicity'], 'ad.nw.sens.minor': ['未成年人', 'Minors'],
  'ad.nw.cr.own': ['河马新闻自己拍的', 'Our own'], 'ad.nw.cr.licensed': ['授权使用', 'Licensed'], 'ad.nw.cr.public': ['政府公开', 'Public (government)'],
  'ad.nw.cr.stock': ['图库', 'Stock'], 'ad.nw.cr.title': ['标题图', 'Title picture'],
  'ad.nw.use.ref': ['参考', 'Referred to'], 'ad.nw.use.quote': ['引用原话', 'Quoted'], 'ad.nw.use.image': ['图片', 'Picture'],
  'ad.nw.mode.open': ['开放', 'Open'], 'ad.nw.mode.review': ['先审后显示', 'Shown after review'], 'ad.nw.mode.off': ['关闭', 'Off'],
  'ad.nw.b.p': ['段落', 'Paragraph'], 'ad.nw.b.h': ['小标题', 'Heading'], 'ad.nw.b.ul': ['列表', 'List'], 'ad.nw.b.quote': ['引用', 'Quote'],
  'ad.nw.b.img': ['图片', 'Picture'], 'ad.nw.b.store': ['店铺卡', 'Store card'], 'ad.nw.b.table': ['表格', 'Table'], 'ad.nw.b.bars': ['占比图', 'Shares'],
  'ad.nw.b.table_ph': ['第一行是表头，每行一条，格子之间用 | 隔开', 'The first line is the head; one row a line, cells split by |'],
  'ad.nw.b.bars_ph': ['每行一项：名称 | 百分比（整数）', 'One a line: name | per cent (a whole number)'],
  'ad.nw.b.table_cap': ['表格说明（可以不填）', 'Caption (optional)'],
  'ad.nw.b.ul_ph': ['一行一条', 'One item a line'], 'ad.nw.b.by': ['谁说的', 'Who said it'], 'ad.nw.b.caption': ['图片说明', 'Caption'],
  'ad.nw.b.store_id': ['品牌编号', 'Brand number'], 'ad.nw.b.up': ['上移', 'Up'], 'ad.nw.b.down': ['下移', 'Down'], 'ad.nw.b.del': ['删除', 'Remove'],
  'ad.nw.add': ['＋ 加', '＋ Add'], 'ad.nw.src.pick': ['从来源库选', 'From the sources'], 'ad.nw.src.name': ['来源名', 'Source'],
  'ad.nw.src.url': ['原文链接', 'Link'], 'ad.nw.src.title': ['原文标题', 'Original title'], 'ad.nw.src.lang': ['原文语言', 'Language'],
  'ad.nw.cover.upload': ['上传图片', 'Upload'], 'ad.nw.cover.title': ['生成标题图', 'Make a title picture'], 'ad.nw.cover.drop': ['去掉封面', 'Remove cover'],
  'ad.nw.cover.hint': ['自动裁成 1200×675（16:9）', 'Cropped to 1200×675 (16:9)'], 'ad.nw.uploading': ['上传中…', 'Uploading…'],
  'ad.nw.count': ['{n} / {max}', '{n} / {max}'],
  'ad.nw.leave_ask': ['还有没保存的修改，确定离开？', 'Leave without saving your changes?'],
  'ad.nw.title_first': ['先写标题再生成标题图', 'Write the title first'], 'ad.nw.by_section': ['按栏目', 'by section'],
  'ad.nw.times': ['创建 {made} · 修改 {changed}', 'Made {made} · changed {changed}'], 'ad.nw.corrections': ['更正记录', 'Corrections'], 'ad.nw.body_count': ['正文 {n} 字（{min}–{max}）', 'Text: {n} characters ({min}–{max})'],
  // checks
  'ad.nw.checks': ['核对清单', 'Checklist'], 'ad.nw.chk.facts': ['数字、日期、人名、机构名都核对过', 'Numbers, dates, names and bodies checked'],
  'ad.nw.chk.sources': ['来源里至少一个是第一手的', 'At least one source is first-hand'],
  'ad.nw.chk.no_names': ['没有点名普通人（嫌疑人、受害者、未成年人）', 'No ordinary person named (suspects, victims, minors)'],
  'ad.nw.chk.ai': ['AI 写的部分逐句看过', 'What AI wrote was read line by line'],
  'ad.nw.similar': ['查重', 'Likeness'], 'ad.nw.similar_none': ['没有和参考资料一样的句子', 'No sentence the same as the reference'],
  'ad.nw.similar_some': ['这些句子和参考资料连续 20 个字以上一样，改成自己的话或者用“引用”：', 'These sentences match the reference for 20 characters or more: put them in your words or quote them:'],
  'ad.nw.ready': ['可以发布', 'Ready to go out'], 'ad.nw.not_ready': ['还差：{what}', 'Still missing: {what}'],
  'ad.nw.needs_review': ['这篇要另一位编辑复核后才能发', 'This one goes out after another editor reviews it'],
  'ad.nw.miss.title': ['标题', 'title'], 'ad.nw.miss.dek': ['导语太长', 'lead too long'], 'ad.nw.miss.body': ['正文字数', 'text length'],
  'ad.nw.miss.impact': ['“对你有什么影响”2–5 条', '2 to 5 lines of “what it means”'], 'ad.nw.miss.sources': ['来源', 'sources'],
  'ad.nw.miss.cover': ['封面', 'cover'], 'ad.nw.miss.cover_credit': ['封面图片来源', 'cover credit'], 'ad.nw.miss.img_credit': ['正文图片来源', 'picture credits'],
  'ad.nw.miss.checks': ['核对清单', 'checklist'], 'ad.nw.miss.similar': ['查重有相同句子', 'sentences like the reference'],
  'ad.nw.miss.where': ['国家或城市', 'country or city'], 'ad.nw.miss.section': ['栏目', 'section'],
  // steps
  'ad.nw.save': ['保存草稿', 'Save draft'], 'ad.nw.save_changes': ['保存修改', 'Save changes'], 'ad.nw.saved': ['已保存', 'Saved'],
  'ad.nw.publish': ['发布', 'Publish'], 'ad.nw.schedule': ['定时发布', 'Schedule'], 'ad.nw.submit': ['提交复核', 'Send for review'],
  'ad.nw.approve': ['通过并发布', 'Approve and publish'], 'ad.nw.return': ['退回修改', 'Send back'], 'ad.nw.return_ask': ['退回的原因（写稿人会看到）', 'Why (the writer sees this)'],
  'ad.nw.unschedule': ['取消定时', 'Unschedule'], 'ad.nw.remove': ['下架', 'Take down'], 'ad.nw.remove_ask': ['下架原因（页面会显示“已下架”，搜索引擎收到 410）', 'Why (the page says it was taken down; search engines get 410)'],
  'ad.nw.delete': ['删除草稿', 'Delete draft'], 'ad.nw.delete_ask': ['删除这篇草稿？', 'Delete this draft?'],
  'ad.nw.publish_ask': ['现在发布？发布后所有人都能看到。', 'Publish now? Everyone will see it.'],
  'ad.nw.returned': ['退回意见：{note}', 'Sent back: {note}'], 'ad.nw.removed_why': ['下架原因：{why}', 'Taken down: {why}'],
  'ad.nw.st_line': ['{status} · {who}', '{status} · {who}'], 'ad.nw.reviewer': ['复核：{name}', 'Reviewed by {name}'],
  // tabs on the writing page
  'ad.nw.t.write': ['写稿', 'Write'], 'ad.nw.t.preview': ['预览', 'Preview'], 'ad.nw.t.comments': ['评论', 'Comments'], 'ad.nw.t.versions': ['版本', 'Versions'],
  'ad.nw.pv.search': ['搜索结果', 'Search result'], 'ad.nw.pv.share': ['分享卡片', 'Share card'], 'ad.nw.pv.page': ['手机上', 'On a phone'],
  'ad.nw.title_long': ['搜索结果里标题可能被截断', 'The title may be cut in search results'],
  'ad.nw.v.none': ['还没有版本记录', 'No versions yet'], 'ad.nw.v.by': ['{by} · {at}', '{by} · {at}'],
  // comments
  'ad.nw.c.mode': ['评论模式', 'Comments'], 'ad.nw.c.until': ['关闭时间（空着一直开放）', 'Close at (empty: never)'], 'ad.nw.c.set': ['保存', 'Save'],
  'ad.nw.c.all': ['全部', 'All'], 'ad.nw.c.waiting': ['待处理', 'Waiting'], 'ad.nw.c.none': ['还没有评论', 'No comments yet'],
  'ad.nw.c.reply_ph': ['用“河马新闻”的身份回复…', 'Answer as Hippo News…'], 'ad.nw.c.reply': ['回复', 'Answer'], 'ad.nw.c.send': ['发送', 'Send'],
  'ad.nw.c.pick': ['精选', 'Pick'], 'ad.nw.c.unpick': ['取消精选', 'Unpick'], 'ad.nw.c.approve': ['放行', 'Approve'], 'ad.nw.c.platform': ['等平台社区审核', 'Waits for the community team'], 'ad.nw.c.hide': ['隐藏', 'Hide'],
  'ad.nw.c.reports': ['被举报 {n} 次', 'Reported {n} times'], 'ad.nw.c.by_editor': ['编辑 {name}', 'Editor {name}'],
  'ad.nw.c.st.checking': ['机器审核中', 'Being checked'], 'ad.nw.c.st.pending': ['待审核', 'Waiting'], 'ad.nw.c.st.published': ['显示中', 'Showing'],
  'ad.nw.c.st.folded': ['已折叠', 'Folded'], 'ad.nw.c.st.removed': ['已删除', 'Removed'],
  // sources
  'ad.nw.s.intro': ['写稿时选的来源。填了 RSS 的按“拉取间隔”自动拉标题进采集箱（只拉标题和摘要，不抓全文，遵守对方 robots.txt）；连续失败 24 小时标红。签了授权的在“授权”里登记，到期前 14 天提醒、到期自动下架转载稿。', 'The sources stories cite. Those with an RSS feed are read on their interval into the inbox (titles and summaries only, robots.txt obeyed); 24 hours of failures turn red. Licences are kept under “Licences”: reminded 14 days ahead, the copies taken down when they end.'],
  'ad.nw.s.every': ['拉取间隔（分钟）', 'Every (minutes)'], 'ad.nw.s.fetched': ['上次拉取', 'Last read'], 'ad.nw.s.leads': ['7 天线索', 'Leads (7 days)'],
  'ad.nw.s.complaints': ['投诉成立', 'Complaints upheld'], 'ad.nw.s.license': ['授权', 'Licence'], 'ad.nw.s.no_license': ['无', 'None'],
  'ad.nw.s.no_end': ['长期', 'No end'], 'ad.nw.s.until': ['到 {date}', 'until {date}'], 'ad.nw.s.fetch': ['立即拉取', 'Read now'],
  'ad.nw.s.fetched_n': ['拉到 {n} 条新的', '{n} new'], 'ad.nw.s.failing': ['从 {since} 起拉取失败：{error}', 'Failing since {since}: {error}'],
  'ad.nw.s.licenses': ['授权', 'Licences'],
  'ad.nw.l.intro': ['和媒体签的转载授权。授权转载稿只能选“全文”授权、在有效期内；到期后这个来源的转载稿自动下架（410），已写的报道不受影响。', 'Licences signed with publishers. A licensed copy needs a licence of the whole text, in force; when it ends, the copies of that source go down (410), the reports stay.'],
  'ad.nw.l.new': ['登记授权', 'Add a licence'], 'ad.nw.l.source': ['来源', 'Source'], 'ad.nw.l.scope': ['范围', 'Covers'],
  'ad.nw.l.sc.full': ['全文转载', 'Whole text'], 'ad.nw.l.sc.summary': ['摘要', 'Summaries'], 'ad.nw.l.sc.image': ['图片', 'Pictures'],
  'ad.nw.l.starts': ['开始', 'From'], 'ad.nw.l.ends': ['结束（空着是长期）', 'Until (empty: no end)'], 'ad.nw.l.retitle': ['可以改标题', 'May retitle'],
  'ad.nw.l.index': ['可以让搜索引擎收录（对方同意我们首发）', 'May be indexed (they agreed we publish first)'], 'ad.nw.l.contact': ['对方联系人', 'Contact'],
  'ad.nw.l.note': ['备注', 'Note'], 'ad.nw.l.file': ['授权书', 'Signed licence'], 'ad.nw.l.upload': ['上传照片', 'Upload a photo'], 'ad.nw.l.view': ['查看', 'View'],
  'ad.nw.l.reposts': ['{n} 篇转载', '{n} copies'], 'ad.nw.l.usable': ['有效', 'In force'], 'ad.nw.l.ending': ['快到期', 'Ending soon'], 'ad.nw.l.ended': ['已到期', 'Ended'],
  'ad.nw.l.waiting': ['未开始', 'Not begun'], 'ad.nw.l.none': ['还没有授权', 'No licences yet'],
  'ad.nw.s.search': ['搜名称或网址', 'Search names or addresses'], 'ad.nw.s.none': ['还没有来源', 'No sources yet'],
  'ad.nw.s.new': ['新来源', 'New source'], 'ad.nw.s.name': ['名称', 'Name'], 'ad.nw.s.url': ['网站', 'Website'], 'ad.nw.s.rss': ['RSS 地址', 'RSS feed'],
  'ad.nw.s.kind': ['种类', 'Kind'], 'ad.nw.s.country': ['国家', 'Country'], 'ad.nw.s.lang': ['语言', 'Language'], 'ad.nw.s.use': ['能怎么用', 'May be used'],
  'ad.nw.s.trust': ['可信度', 'Trust'], 'ad.nw.s.status': ['状态', 'Status'], 'ad.nw.s.articles': ['被引用', 'Cited'], 'ad.nw.s.on': ['在用', 'On'], 'ad.nw.s.off': ['停用', 'Off'],
  'ad.nw.sk.gov': ['政府', 'Government'], 'ad.nw.sk.embassy': ['使领馆', 'Embassy'], 'ad.nw.sk.local': ['当地媒体', 'Local media'],
  'ad.nw.sk.chinese': ['华文媒体', 'Chinese media'], 'ad.nw.sk.group': ['社团', 'Association'], 'ad.nw.sk.other': ['其他', 'Other'],
  'ad.nw.su.link': ['只能链接', 'Link only'], 'ad.nw.su.quote': ['可以引用', 'May quote'], 'ad.nw.su.licensed': ['已授权', 'Licensed'], 'ad.nw.su.public': ['政府公开', 'Public'],
  'ad.nw.tr.official': ['官方', 'Official'], 'ad.nw.tr.major': ['主流', 'Major'], 'ad.nw.tr.normal': ['一般', 'Normal'], 'ad.nw.tr.watch': ['要小心', 'Careful'],
  'ad.nw.ib.ops': ['接口', 'API'], 'ad.nw.ib.ops_tip': ['运营接口推来的（密钥：{key}）', 'Pushed through the operations API (key: {key})'],
  // the inbox (§6.4)
  'ad.nw.inbox': ['采集箱', 'Inbox'],
  'ad.nw.i.intro': ['来源 RSS 拉来的标题，同一件事的多条报道合成一条线索；AI 翻成中文、分好栏目、标出紧急的。挑一条“写成新闻”或“设成外链”，不用的“忽略”，48 小时内没人处理的自动收起。', 'Titles read from the sources’ feeds; reports of the same event are one lead. AI puts them in Chinese, picks a section and marks the urgent. Write a lead up, make it a link, or ignore it; leads nobody touched in 48 hours fold away.'],
  'ad.nw.i.st.new': ['待处理', 'New'], 'ad.nw.i.st.written': ['已写', 'Written'], 'ad.nw.i.st.ignored': ['已忽略', 'Ignored'], 'ad.nw.i.st.all': ['全部', 'All'],
  'ad.nw.i.w.normal': ['普通', 'Normal'], 'ad.nw.i.w.important': ['重要', 'Important'], 'ad.nw.i.w.urgent': ['紧急', 'Urgent'], 'ad.nw.i.w_all': ['全部程度', 'Any weight'],
  'ad.nw.i.urgent_n': ['{n} 条紧急', '{n} urgent'], 'ad.nw.i.none': ['采集箱是空的。在“来源”里填 RSS 地址就会自动拉。', 'Nothing here. Sources with an RSS feed fill it.'],
  'ad.nw.i.reports': ['{n} 家来源报道', '{n} sources'], 'ad.nw.i.ai_off': ['平台没配置模型：标题没翻译，栏目和紧急程度靠来源', 'No model set: titles are as read, sections and weights come from the source'],
  'ad.nw.i.ai_waiting': ['AI 还没看过', 'Not read by AI yet'],
  'ad.nw.i.write': ['写成新闻', 'Write it up'], 'ad.nw.i.link': ['设成外链', 'Make a link'], 'ad.nw.i.ignore': ['忽略', 'Ignore'], 'ad.nw.i.reopen': ['放回待处理', 'Back to new'],
  'ad.nw.i.merge': ['合并到…', 'Merge into…'], 'ad.nw.i.merge_ask': ['合并到哪条线索？输入线索编号', 'Merge into which lead? Its number'],
  'ad.nw.i.open': ['看稿子', 'Open story'], 'ad.nw.i.link_title': ['外链：标题和一句话，点了去原网站', 'A link: a title and one sentence; it opens the original'],
  'ad.nw.i.link_item': ['链到哪条报道', 'Which report it opens'], 'ad.nw.i.link_go': ['发外链', 'Post the link'], 'ad.nw.i.link_review': ['已提交复核', 'Sent for review'],
  'ad.nw.i.link_out': ['已发布', 'Published'], 'ad.nw.urgent_banner': ['采集箱有 {n} 条紧急线索', '{n} urgent leads in the inbox'], 'ad.nw.go_see': ['去看看', 'See them'],
  // topics (§6.6)
  'ad.nw.topics': ['专题', 'Topics'], 'ad.nw.style': ['写法词表', 'Style'],
  'ad.nw.tp.intro': ['把同一件事的稿子串起来，如“2026 年度报告怎么办”。在写稿页选专题；进行中的专题显示在新闻频道“专题”里，满 3 篇才让搜索引擎收录专题页。', 'Strings stories of one subject together. Pick the topic on the writing page; running topics show in the channel, and a topic page is indexed from 3 stories.'],
  'ad.nw.tp.new': ['新专题', 'New topic'], 'ad.nw.tp.name': ['名称', 'Name'], 'ad.nw.tp.slug': ['网址短名', 'Address'], 'ad.nw.tp.slug_hint': ['小写字母、数字和横线，如 annual-report-2026', 'Lower-case letters, digits and dashes, like annual-report-2026'],
  'ad.nw.tp.slug_bad': ['网址短名只能用小写字母、数字和横线，横线不放在开头和结尾、不连着两个，最多 60 个字符，如 annual-report-2026', 'The address takes lower-case letters, digits and dashes; no dash first or last, no two together; 60 at most, like annual-report-2026'],
  'ad.nw.tp.intro_f': ['简介', 'About'], 'ad.nw.tp.cover': ['封面', 'Cover'], 'ad.nw.tp.starts': ['开始', 'From'], 'ad.nw.tp.ends': ['结束', 'Until'],
  'ad.nw.tp.active': ['启用', 'On'], 'ad.nw.tp.articles': ['稿件', 'Stories'], 'ad.nw.tp.none': ['还没有专题', 'No topics yet'], 'ad.nw.tp.page': ['专题页', 'Topic page'],
  'ad.nw.f.topic': ['专题', 'Topic'], 'ad.nw.f.license': ['授权记录', 'Licence'], 'ad.nw.f.link': ['原文网址', 'Original’s address'],
  'ad.nw.f.license_none': ['没有在有效期内的全文授权：先到“来源 → 授权”登记', 'No licence of the whole text in force: add one under Sources → Licences'],
  'ad.nw.f.repost_hint': ['授权转载：正文贴原文，标题按授权能不能改；页面会写“转载自某某，已获授权”，不让搜索引擎收录（授权里写明可以的除外）', 'Licensed copy: the original text; the page says whose it is and is not indexed unless the licence allows'],
  'ad.nw.f.link_hint': ['外链：只有标题和一句话（≤ 80 字），点了在新窗口打开原文，不能评论', 'Link: a title and one sentence (80 characters at most); it opens the original, with no comments'],
  'ad.nw.miss.link': ['原文网址', 'original’s address'], 'ad.nw.miss.license': ['授权记录', 'licence'], 'ad.nw.miss.facts': ['AI 标出的事实没核对完', 'facts AI asked to check'],
  // AI drafts (§6.3)
  'ad.nw.ai.draft': ['AI 初稿', 'AI draft'], 'ad.nw.ai.hint': ['按参考资料写一版初稿：3 个标题选一个，导语、正文、“对你有什么影响”，再列出要核对的事实。初稿要你逐句改，发布前每条事实都要打勾。', 'A first draft from the reference text: three titles to pick from, the lead, the text and what it means, and the facts to check. Go through it line by line; every fact is ticked before it goes out.'],
  'ad.nw.ai.go': ['写初稿', 'Draft it'], 'ad.nw.ai.busy': ['AI 在写…', 'Drafting…'], 'ad.nw.ai.need_refs': ['先在“参考资料”里贴原文', 'Paste the reference text first'],
  'ad.nw.ai.use': ['用这版', 'Use this'], 'ad.nw.ai.titles': ['标题（选一个）', 'Titles (pick one)'], 'ad.nw.ai.replace_ask': ['用初稿替换现在的标题、导语、正文和影响？', 'Replace the title, lead, text and what it means with the draft?'],
  'ad.nw.facts': ['要核对的事实', 'Facts to check'], 'ad.nw.facts_hint': ['AI 列出来的，一条条去来源核对后打勾', 'Listed by AI: check each against the sources and tick it'],
  // complaints (§6.9)
  'ad.nw.complaints': ['投诉', 'Complaints'],
  // 新闻数据 (§6.8)
  'ad.nw.stats': ['数据', 'Data'],
  'ad.nw.da.intro': ['阅读：同一个人一天只算一次；读完：滚到正文 75%；只存每篇每天的数字和转发码的数字，不记谁看了哪篇', 'Reads: a person once a day; finished: scrolled 75% down the text. Only counts per story per day and per share code are kept, never who read what'],
  'ad.nw.da.days': ['最近 {n} 天', 'Last {n} days'],
  'ad.nw.da.reads': ['阅读', 'Reads'], 'ad.nw.da.done': ['读完率', 'Read to the end'], 'ad.nw.da.shares': ['转发', 'Shares'],
  'ad.nw.da.from_share': ['转发带来的阅读', 'Reads from shares'], 'ad.nw.da.signups': ['注册 {n}', '{n} sign-ups'],
  'ad.nw.da.from_search': ['从搜索来', 'From search'], 'ad.nw.da.from_push': ['从推送来', 'From pushes'],
  'ad.nw.da.by_day': ['每天阅读', 'Reads by day'], 'ad.nw.da.by_section': ['按栏目（阅读）', 'By section (reads)'], 'ad.nw.da.ways': ['转发渠道', 'Where shared'],
  'ad.nw.da.articles': ['每篇', 'Stories'], 'ad.nw.da.title': ['新闻', 'Story'], 'ad.nw.da.likes': ['有用', 'Useful'], 'ad.nw.da.comments': ['评论', 'Comments'],
  'ad.nw.da.saves': ['收藏', 'Saves'], 'ad.nw.da.signups_h': ['带来注册', 'Sign-ups'], 'ad.nw.da.none': ['这几天还没有数据', 'No data for these days yet'],
  'ad.nw.da.editors': ['编辑', 'Editors'], 'ad.nw.da.editor': ['编辑', 'Editor'], 'ad.nw.da.n_articles': ['稿子', 'Stories'], 'ad.nw.da.avg': ['平均阅读', 'Average reads'],
  'ad.nw.da.sources': ['来源被写成稿子', 'Sources written up'], 'ad.nw.da.source': ['来源', 'Source'], 'ad.nw.da.times': ['次数', 'Times'],
  'ad.nw.da.ips': ['按国家（每月访问 IP 数）', 'By country (addresses a month)'], 'ad.nw.da.country': ['国家', 'Country'], 'ad.nw.da.month': ['月份', 'Month'],
  'ad.nw.da.pushes': ['推送记录', 'Pushes sent'], 'ad.nw.da.push_kind.alert': ['安全提醒', 'Safety alert'], 'ad.nw.da.push_kind.daily': ['每日要闻', 'Morning news'],
  'ad.nw.da.sent': ['推送人数', 'Sent to'], 'ad.nw.da.when': ['时间', 'When'], 'ad.nw.da.where': ['地方', 'Where'],
  'ad.nw.da.sg': ['新加坡：本月 {this} 个新加坡 IP 访问，上月 {last} 个（网络新闻牌照门槛：连续两个月每月 {limit}，且每周有新加坡新闻）。到 80% 时这里变红提醒。', 'Singapore: {this} Singapore addresses this month, {last} last month (the online news licence starts at {limit} a month for two months running, with Singapore news every week). This turns red at 80%.'],
  'ad.nw.da.sg_near': ['新加坡访问量接近网络新闻牌照门槛：要么准备申请牌照，要么减少新加坡新闻', 'Singapore readers are near the online news licence threshold: prepare to apply, or publish less Singapore news'],
  'ad.nw.way.system': ['系统分享', 'Share sheet'], 'ad.nw.way.link': ['复制链接', 'Copied link'], 'ad.nw.way.plaza': ['发到广场', 'Plaza'],
  'ad.nw.way.card': ['复制卡片', 'Copied card'], 'ad.nw.way.group': ['粉丝群', 'Fan groups'], 'ad.nw.way.image': ['分享图', 'Share picture'],
  'ad.nw.way.wechat': ['微信分享图', 'WeChat picture'], 'ad.nw.way.whatsapp': ['WhatsApp', 'WhatsApp'], 'ad.nw.way.telegram': ['Telegram', 'Telegram'],
  'ad.nw.way.facebook': ['Facebook', 'Facebook'], 'ad.nw.way.line': ['LINE', 'LINE'], 'ad.nw.way.viber': ['Viber', 'Viber'], 'ad.nw.way.messenger': ['Messenger', 'Messenger'],
  'ad.nw.cp.intro': ['顾客和权利人在新闻页底部提交的投诉。2 个工作日内处理，超时标红；处理结果会写进记录，版权投诉成立的会记在来源上。', 'Complaints sent from the foot of a news. Handle them within 2 working days (late ones turn red); a copyright complaint upheld counts against the source.'],
  'ad.nw.cp.st.open': ['待处理', 'Open'], 'ad.nw.cp.st.done': ['已处理', 'Handled'], 'ad.nw.cp.st.all': ['全部', 'All'],
  'ad.nw.cp.st.rejected': ['已驳回', 'Rejected'], 'ad.nw.cp.st.corrected': ['已改稿', 'Corrected'], 'ad.nw.cp.st.removed': ['已下架', 'Taken down'],
  'ad.nw.cp.r.copyright': ['侵犯版权', 'Copyright'], 'ad.nw.cp.r.privacy': ['侵犯隐私', 'Privacy'], 'ad.nw.cp.r.false': ['内容不实', 'Not true'], 'ad.nw.cp.r.other': ['其他', 'Other'],
  'ad.nw.cp.news': ['新闻', 'News'], 'ad.nw.cp.reason': ['原因', 'Reason'], 'ad.nw.cp.body': ['说明', 'Details'], 'ad.nw.cp.email': ['投诉人邮箱', 'Email'],
  'ad.nw.cp.at': ['时间', 'At'], 'ad.nw.cp.status': ['状态', 'Status'], 'ad.nw.cp.overdue': ['超过 2 个工作日', 'Over 2 working days'], 'ad.nw.cp.signed': ['已登录顾客', 'Signed-in customer'],
  'ad.nw.cp.reject': ['驳回', 'Reject'], 'ad.nw.cp.correct': ['改稿', 'Correct'], 'ad.nw.cp.remove': ['下架', 'Take down'],
  'ad.nw.cp.result': ['处理结果（会回复给投诉人）', 'What was done (sent back to them)'], 'ad.nw.cp.correction': ['更正说明（显示在文末）', 'Correction (shown at the end)'],
  'ad.nw.cp.go': ['确定', 'Confirm'], 'ad.nw.cp.none': ['没有投诉', 'No complaints'], 'ad.nw.cp.late_n': ['{n} 条超时', '{n} late'],
  // sections
  'ad.nw.x.intro': ['顾客端新闻频道的栏目。安全提醒类栏目的稿子都要复核。', 'The sections of the news channel. Safety alert sections always need a review.'],
  'ad.nw.x.new': ['新栏目', 'New section'], 'ad.nw.x.code': ['代码', 'Code'], 'ad.nw.x.name': ['名称', 'Name'], 'ad.nw.x.sort': ['排序', 'Order'],
  'ad.nw.x.scope': ['范围', 'Scope'], 'ad.nw.x.alert': ['安全提醒', 'Alert'], 'ad.nw.x.mode': ['默认评论', 'Comments'], 'ad.nw.x.review': ['要复核', 'Review'],
  'ad.nw.x.in_feed': ['进推荐', 'In For you'], 'ad.nw.x.countries': ['只在这些国家显示（空着是全部）', 'Only in these countries (empty: all)'],
  'ad.nw.x.active': ['启用', 'On'], 'ad.nw.x.names': ['多语言', 'Languages'], 'ad.nw.x.articles': ['稿件', 'Stories'],
  // editors
  'ad.nw.e.intro': ['新闻编辑用 /admin/login 登录，只看得到“新闻”。“可以复核”的编辑能复核敏感稿、下架别人的稿、管栏目。', 'News editors sign in at /admin/login and see the news only. Those who may review approve sensitive stories, take down others’ and manage sections.'],
  'ad.nw.e.new': ['加编辑', 'Add an editor'], 'ad.nw.e.self': ['给我自己加署名', 'A byline for me'], 'ad.nw.e.username': ['登录名', 'Sign-in name'],
  'ad.nw.e.name': ['署名', 'Byline'], 'ad.nw.e.slug': ['作者页网址', 'Author page address'], 'ad.nw.e.bio': ['简介', 'About'],
  'ad.nw.e.review': ['可以复核', 'May review'], 'ad.nw.e.active': ['在用', 'Active'], 'ad.nw.e.articles': ['稿件', 'Stories'],
  'ad.nw.e.last': ['最近登录', 'Last sign-in'], 'ad.nw.e.avatar': ['头像', 'Picture'], 'ad.nw.e.slug_hint': ['小写字母、数字和横线，如 lin-xiao', 'Lower-case letters, digits and dashes, like lin-xiao'],
  'ad.nw.e.off_hint': ['停用后马上退出登录，署名和作者页保留', 'Switched off: signed out at once; the byline and page stay'], 'ad.nw.e.page': ['作者页', 'Author page'], 'ad.nw.e.admin': ['平台管理员', 'Platform admin'], 'ad.nw.e.reset': ['重置密码', 'Reset password'],
  'ad.nw.e.password': ['{name} 的初始密码：{password}（只显示这一次，请转交本人）', 'Password for {name}: {password} (shown once; hand it over)'],
  // errors
  'ad.nw.e_not_ready': ['还不能发：{what}', 'Not ready: {what}'], 'ad.nw.e_picture': ['图片处理失败', 'The picture could not be drawn'],
  'ad.nw.e.NEWS_NOT_YOURS': ['只能改自己的稿子', 'You may change only your own stories'],
  'ad.nw.e.NEWS_KEEPS_REVIEW': ['这篇发布前是要复核的：去掉“涉及”、换到不用复核的栏目，要由可以复核的编辑来改', 'This one was reviewed before it went out: only an editor who may review takes its marks off or moves it to a section without review'],
  'ad.nw.e.NEEDS_REVIEW': ['这篇要提交复核', 'This one needs a review'], 'ad.nw.e.NEWS_REVIEWER_ONLY': ['只有可以复核的编辑能这样做', 'Only an editor who may review can do this'],
  'ad.nw.e.OWN_NEWS': ['不能复核自己写的稿子', 'You cannot review your own story'], 'ad.nw.e.NEWS_STATE': ['稿件状态已经变了，刷新看看', 'The story moved on; reload'],
  'ad.nw.e.SECTION_CODE_TAKEN': ['代码被别的栏目用了', 'Another section has this code'], 'ad.nw.e.FORBIDDEN': ['没有权限', 'Not allowed'],
  'ad.nw.e.USERNAME_TAKEN': ['登录名已被使用', 'This sign-in name is taken'], 'ad.nw.e.EDITOR_EXISTS': ['这个账号已经有署名了', 'This account has a byline already'],
  'ad.nw.e.NEWS_LICENSE': ['授权转载要选一条在有效期内的全文授权', 'A licensed copy needs a licence of the whole text, in force'],
  'ad.nw.e.AI_OFF': ['平台没有配置写稿用的模型', 'No model is set for drafts'], 'ad.nw.e.AI_DRAFT_FAILED': ['AI 这次没写出来，再试一次或自己写', 'AI could not draft this time: try again or write it yourself'],
  'ad.nw.e.TOPIC_SLUG_TAKEN': ['专题网址被用了', 'This topic address is taken'],
  'ad.nw.e.LEAD_MERGED': ['这条线索已经合并到别的线索了', 'This lead was put into another'], 'ad.nw.e.LEAD_HANDLED': ['这条线索已经处理过了', 'This lead was handled already'],
  'ad.nw.e.LEAD_NOT_FOUND': ['没有这条线索', 'No such lead'], 'ad.nw.e.COMPLAINT_DONE': ['这条投诉已经处理过了', 'This complaint was handled already'],
  'ad.nw.e.PICKED_FULL': ['每篇最多精选 3 条', 'At most 3 picks a story'], 'ad.nw.e.STORE_OFF': ['这个品牌现在不能放进新闻', 'This brand cannot go in a story now'], 'ad.nw.e.SLUG_TAKEN': ['作者页网址已被使用', 'This address is taken'],
})

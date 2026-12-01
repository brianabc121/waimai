// 河马新闻 in the platform's back office (docs/NEWS_DESIGN.md §6): the desk's
// list, the writing page, sources, sections and the editors. A news editor
// signs in here and sees these pages only. Texts are [zh, en]; the prefix is
// ad.nw.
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
}
export interface NewsDeskRow {
  id: number; kind: string; status: string; title: string; section_id: number; section: string; alert: boolean; scope: string; country: string
  plaza?: string; weight: string; pinned: boolean; author_id: number; author: string; mine: boolean; publish_at?: string; published_at?: string
  removed_at?: string; updated_at: string; views: number; likes: number; comments: number; shares: number; waiting: number
}
export interface NewsDeskPage { items: NewsDeskRow[]; total: number; counts: Record<string, number> }
export interface NewsIn {
  kind: string; lang: string; title: string; dek: string; body: NewsBlock[]; impact: string[]; cover: NewsCover | null; section_id: number
  scope: string; country: string; plaza_id: number; weight: string; pinned_until: string | null; sensitive: string[]; comment_mode: string
  comment_days: number | null; push: boolean; used_ai: boolean; sources: NewsSource[]; checks: Record<string, boolean>; refs: string
  publish_at: string | null; correction?: string; note?: string
}
export interface NewsVersion { id: number; by: string; title: string; dek: string; body: NewsBlock[]; impact: string[]; note: string; at: string }
export interface NewsDeskArticle extends Omit<NewsIn, 'comment_days'> {
  id: number; status: string; unconfirmed: boolean; comment_days: number; comments_until?: string | null; author_id: number; reviewer_id: number
  submitted_at?: string | null; published_at?: string | null; modified_at?: string | null; removed_at?: string | null; removed_reason: string
  review_note: string; likes: number; comments: number; saves: number; shares: number; views: number; created_at: string; updated_at: string
  author: { name: string; slug?: string }; reviewer?: string; versions: NewsVersion[]; corrections: { note: string; at: string }[]
  needs_review: boolean; missing: string[]; similar: string[]; may_edit: boolean; may_approve: boolean; may_remove: boolean; link?: string
}
export interface NewsDeskComment extends NewsComment { held: boolean; sources?: string[]; case_id?: number; reports?: number; editor?: string }
export interface NewsSourceRow {
  id: number; name: string; url: string; rss: string; kind: string; country: string; plaza_id: number; lang: string; use: string; trust: string
  every_min: number; status: string; fetched_at?: string; error?: string; articles: number; created_at?: string
}
export interface NewsEditor {
  user_id: number; username: string; name: string; slug: string; bio: string; avatar: string; can_review: boolean; active: boolean; admin: boolean
  articles: number; created_at: string; last_login_at?: string
}
export interface NewsEditorIn { username?: string; self?: boolean; name: string; slug: string; bio: string; avatar: string; can_review: boolean; active?: boolean }

const D = '/admin/news'
export const deskInfo = () => get<NewsDeskInfo>(D + '/me')
export const deskList = (q: { status: string; kind: string; section: number; country: string; mine: boolean; q: string; page: number }) =>
  get<NewsDeskPage>(`${D}/articles?status=${q.status}&kind=${q.kind}&section=${q.section || ''}&country=${encodeURIComponent(q.country)}&mine=${q.mine ? 1 : ''}&q=${encodeURIComponent(q.q)}&page=${q.page}`)
export const deskArticle = (id: number) => get<NewsDeskArticle>(`${D}/articles/${id}`)
export const saveArticle = (id: number, n: NewsIn) => id ? put<NewsDeskArticle>(`${D}/articles/${id}`, n) : post<NewsDeskArticle>(D + '/articles', n)
export const deleteDraft = (id: number) => del(`${D}/articles/${id}`)
export type NewsStep = 'publish' | 'submit' | 'approve' | 'return' | 'unschedule' | 'remove'
export const stepArticle = (id: number, step: NewsStep, body: { note?: string; reason?: string } = {}) => post<NewsDeskArticle>(`${D}/articles/${id}/${step}`, body)
export const copyArticle = (id: number) => post<{ id: number }>(`${D}/articles/${id}/copy`)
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

export const KINDS = ['report', 'brief'] as const
export const STATUSES = ['draft', 'review', 'scheduled', 'published', 'removed'] as const
export const WEIGHTS = ['normal', 'important', 'top'] as const
export const SCOPES = ['city', 'country', 'global'] as const
export const SENSITIVE = ['case', 'casualty', 'politics', 'minor'] as const
export const CREDIT_KINDS = ['own', 'licensed', 'public', 'stock', 'title'] as const
export const SOURCE_USES = ['ref', 'quote', 'image'] as const
export const MODES = ['open', 'review', 'off'] as const
export const CHECKS = ['facts', 'sources', 'no_names'] as const
export const SOURCE_KINDS = ['gov', 'embassy', 'local', 'chinese', 'group', 'other'] as const
export const SOURCE_RIGHTS = ['link', 'quote', 'licensed', 'public'] as const
export const SOURCE_TRUSTS = ['official', 'major', 'normal', 'watch'] as const
export const TITLE_MAX = 40, DEK_MAX = 80, IMPACT_MAX = 5
export const BODY_RUNES: Record<string, [number, number]> = { report: [150, 5000], brief: [30, 300] }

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
  'ad.nw.f.publish_at': ['定时发布（空着就是马上发）', 'Publish at (empty: now)'], 'ad.nw.f.push': ['推送给这个国家的顾客（第三批开放）', 'Push to customers in the country (third batch)'],
  'ad.nw.f.used_ai': ['用了 AI 翻译或整理', 'AI helped translate or organize'], 'ad.nw.f.lang': ['语言', 'Language'],
  'ad.nw.f.correction': ['更正说明（改了事实就要写，会显示在文末）', 'Correction (needed when a fact changed; shown at the end)'],
  'ad.nw.f.note': ['这次改了什么（只给编辑看）', 'What changed (editors only)'],
  'ad.nw.sens.case': ['案件', 'A case'], 'ad.nw.sens.casualty': ['伤亡', 'Deaths or injuries'], 'ad.nw.sens.politics': ['政治宗教民族', 'Politics, religion, ethnicity'], 'ad.nw.sens.minor': ['未成年人', 'Minors'],
  'ad.nw.cr.own': ['河马新闻自己拍的', 'Our own'], 'ad.nw.cr.licensed': ['授权使用', 'Licensed'], 'ad.nw.cr.public': ['政府公开', 'Public (government)'],
  'ad.nw.cr.stock': ['图库', 'Stock'], 'ad.nw.cr.title': ['标题图', 'Title picture'],
  'ad.nw.use.ref': ['参考', 'Referred to'], 'ad.nw.use.quote': ['引用原话', 'Quoted'], 'ad.nw.use.image': ['图片', 'Picture'],
  'ad.nw.mode.open': ['开放', 'Open'], 'ad.nw.mode.review': ['先审后显示', 'Shown after review'], 'ad.nw.mode.off': ['关闭', 'Off'],
  'ad.nw.b.p': ['段落', 'Paragraph'], 'ad.nw.b.h': ['小标题', 'Heading'], 'ad.nw.b.ul': ['列表', 'List'], 'ad.nw.b.quote': ['引用', 'Quote'],
  'ad.nw.b.img': ['图片', 'Picture'], 'ad.nw.b.store': ['店铺卡', 'Store card'],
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
  'ad.nw.chk.sources': ['来源都能打开，至少一个是第一手的', 'Every source opens; at least one is first-hand'],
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
  'ad.nw.c.pick': ['精选', 'Pick'], 'ad.nw.c.unpick': ['取消精选', 'Unpick'], 'ad.nw.c.approve': ['放行', 'Approve'], 'ad.nw.c.hide': ['隐藏', 'Hide'],
  'ad.nw.c.reports': ['被举报 {n} 次', 'Reported {n} times'], 'ad.nw.c.by_editor': ['编辑 {name}', 'Editor {name}'],
  'ad.nw.c.st.checking': ['机器审核中', 'Being checked'], 'ad.nw.c.st.pending': ['待审核', 'Waiting'], 'ad.nw.c.st.published': ['显示中', 'Showing'],
  'ad.nw.c.st.folded': ['已折叠', 'Folded'], 'ad.nw.c.st.removed': ['已删除', 'Removed'],
  // sources
  'ad.nw.s.intro': ['写稿时选的来源。第一批只记来源，不自动拉取。', 'The sources stories cite. Nothing is fetched yet.'],
  'ad.nw.s.search': ['搜名称或网址', 'Search names or addresses'], 'ad.nw.s.none': ['还没有来源', 'No sources yet'],
  'ad.nw.s.new': ['新来源', 'New source'], 'ad.nw.s.name': ['名称', 'Name'], 'ad.nw.s.url': ['网站', 'Website'], 'ad.nw.s.rss': ['RSS 地址', 'RSS feed'],
  'ad.nw.s.kind': ['种类', 'Kind'], 'ad.nw.s.country': ['国家', 'Country'], 'ad.nw.s.lang': ['语言', 'Language'], 'ad.nw.s.use': ['能怎么用', 'May be used'],
  'ad.nw.s.trust': ['可信度', 'Trust'], 'ad.nw.s.status': ['状态', 'Status'], 'ad.nw.s.articles': ['被引用', 'Cited'], 'ad.nw.s.on': ['在用', 'On'], 'ad.nw.s.off': ['停用', 'Off'],
  'ad.nw.sk.gov': ['政府', 'Government'], 'ad.nw.sk.embassy': ['使领馆', 'Embassy'], 'ad.nw.sk.local': ['当地媒体', 'Local media'],
  'ad.nw.sk.chinese': ['华文媒体', 'Chinese media'], 'ad.nw.sk.group': ['社团', 'Association'], 'ad.nw.sk.other': ['其他', 'Other'],
  'ad.nw.su.link': ['只能链接', 'Link only'], 'ad.nw.su.quote': ['可以引用', 'May quote'], 'ad.nw.su.licensed': ['已授权', 'Licensed'], 'ad.nw.su.public': ['政府公开', 'Public'],
  'ad.nw.tr.official': ['官方', 'Official'], 'ad.nw.tr.major': ['主流', 'Major'], 'ad.nw.tr.normal': ['一般', 'Normal'], 'ad.nw.tr.watch': ['要小心', 'Careful'],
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
  'ad.nw.e.NEEDS_REVIEW': ['这篇要提交复核', 'This one needs a review'], 'ad.nw.e.NEWS_REVIEWER_ONLY': ['只有可以复核的编辑能这样做', 'Only an editor who may review can do this'],
  'ad.nw.e.OWN_NEWS': ['不能复核自己写的稿子', 'You cannot review your own story'], 'ad.nw.e.NEWS_STATE': ['稿件状态已经变了，刷新看看', 'The story moved on; reload'],
  'ad.nw.e.SECTION_CODE_TAKEN': ['代码被别的栏目用了', 'Another section has this code'], 'ad.nw.e.FORBIDDEN': ['没有权限', 'Not allowed'],
  'ad.nw.e.USERNAME_TAKEN': ['登录名已被使用', 'This sign-in name is taken'], 'ad.nw.e.EDITOR_EXISTS': ['这个账号已经有署名了', 'This account has a byline already'],
  'ad.nw.e.PICKED_FULL': ['每篇最多精选 3 条', 'At most 3 picks a story'], 'ad.nw.e.STORE_OFF': ['这个品牌现在不能放进新闻', 'This brand cannot go in a story now'], 'ad.nw.e.SLUG_TAKEN': ['作者页网址已被使用', 'This address is taken'],
})

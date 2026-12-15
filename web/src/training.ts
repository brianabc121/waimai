// Training manuals (docs/TRAINING_DESIGN.md): what the back office's
// "培训手册" page, its editor and the reader share: the shapes the server
// answers, the ways to its files, uploads and the texts.
import { ApiError } from './api'
import { sendFile } from './directUpload'
import { fileName } from './fileName'
import { extend, intlTag, t } from './i18n'

export type MediaKind = 'image' | 'gif' | 'video' | 'page' | 'pdf' | 'pair'
// a pair: file is the right way, wrong the wrong one; a video may show a part
// of itself, from to to in milliseconds (to 0: the end)
export interface TMedia { file: number; kind: MediaKind; wrong?: number; from?: number; to?: number }
// an ingredient table: a column a size, a row an ingredient with an amount a column
// recipe: taken over from a good's recipe (库存 Q20): the good and the
// recipe's signature then, to tell when the recipe changed since
export interface TTable { cols: string[]; rows: { name: string; qty: string[] }[]; recipe?: { item_id: number; sig: string } }
export interface TStep { id: number; title: string; body?: string; points?: string[]; timer?: number; media?: TMedia | null; table?: TTable | null }
export type TTemplate = 'none' | 'recipe' | 'goods' | 'service'
export interface TGood { item_id: number; branch_id: number; name: string }
// a must is learned within days (from when it was sent, or from joining for
// new staff), by a day (YYYY-MM-DD), or with no due (§6.3)
export interface TRule { target: string; ref?: string; must?: boolean; due_days?: number; due_date?: string; name?: string }
export interface TTarget { target: string; ref: string; name: string }
export interface TFile {
  id: number; kind: string; state: 'processing' | 'ready' | 'failed'; error?: string; name?: string; size: number
  seconds?: number; width?: number; height?: number; pages?: number; page_no?: number; poster?: number
}
export interface TManual {
  id: number; branch_id: number; lang: string; category_id: number | null; title: string; start: 'doc' | 'video' | 'steps'
  template: string; status: 'draft' | 'published' | 'off'; version: number; rev: number; steps: TStep[]; files: Record<number, TFile>
  draft_changed: boolean; published_at: string | null; all_branches: boolean; branches: number[]; see_all: boolean; rules: TRule[]
  owner_id: number | null; owner_name: string; updated_at: string; deleted_at?: string; editable: boolean
  goods: TGood[]
  // the fourth batch (§6.6–§6.8): a quiz, the trainer's check, a review every few months
  quiz: TQuiz | null; signoff: boolean; review_months: number | null; review_due: string | null; review_late: boolean
  // the writing help (§14), for those who may change it
  ai?: TAIState
}
// the writing help (§14): on when the platform switched it on; asks left
// today; the manual's PDFs it may read (big: too long for it)
export interface TAIState { on: boolean; left: number; pdf: boolean; pdfs: { id: number; name: string; pages: number; size: number; big: boolean }[] }
// a template of the platform (§15), in the store's language
export interface TPlatformTemplate { id: number; title: string; icon: string; summary: string; steps: string[] }
// a quiz (§6.6): one answer, several, or yes (0) or no (1)
export type QKind = 'one' | 'many' | 'yesno'
export interface TQuestion {
  id: number; kind: QKind; text: string; picture?: number; options?: string[]; answer: number[]
  // told after it is answered in practice, and the step of the manual that tells it (docs/TRAINING_EXAM_DESIGN.md §5.2)
  explain?: string; step?: number
}
export interface TQuiz { pass: number; questions: TQuestion[] }
export interface TQuestionRead { id: number; kind: QKind; text: string; picture?: number; options?: string[]; many?: number }
export interface TQuizRead { pass: number; questions: TQuestionRead[] }
export interface TQuizResult {
  score: number; pass: number; passed: boolean; right: Record<string, boolean>; answers: Record<string, number[]>
  progress: TProgress; missing?: number[]
}
// a version published (§6.8): changed are the steps (from 1) new or changed in it
export interface TVersion { version: number; published_at: string; by: string; major: boolean; note: string; steps: number; changed: number[]; quiz: boolean; current: boolean }
// a person waiting for the trainer's check (§6.7), with the key points to see done
export interface TCheck { key: string; step: number; title: string; text: string }
export interface TSignoff { manual_id: number; title: string; user_id: number; name: string; done_at: string; checks: TCheck[] }
export interface TTrainer { user_id: number; name?: string; posts: string[] }
export interface TListItem {
  id: number; title: string; category_id: number | null; start: string; template: string; status: TManual['status']; version: number
  steps: number; kinds: string[]; cover: number | null; video: boolean; draft_changed: boolean; see_all: boolean; all_branches: boolean
  readers: number; done: number; updated_at: string; published_at: string | null; deleted_at?: string; owner_name: string; editable: boolean
  goods: string[]; review_late: boolean
}
export interface TCategory { id: number; name: string; count: number; items: boolean }
export interface TUsage { used: number; quota: number; db?: boolean }
export interface TLibrary {
  manuals: TListItem[]; categories: TCategory[]; usage: TUsage; watermark: boolean; trash: number; targets: TTarget[]; owner: boolean
  stores: { id: number; name: string }[]
  signoffs: number // waiting for a check here; -1: the person does not check
  wrong_clear: number // right answers in a row that take a question out of the wrong book (docs/TRAINING_EXAM_DESIGN.md §8.3)
  daily: boolean // "每日 3 题" on the workbench (§6.4)
}
export interface TProgress {
  version: number; seen: number[] | null; at_step: number | null; watched: Record<string, [number, number][]> | null
  started_at: string; done_at: string | null; done: boolean
  quiz_best?: number | null; quiz_tries?: number; quiz_ok?: boolean
  signoff?: 'ok' | 'not_yet' | null; signoff_note?: string; signoff_at?: string; signoff_by?: string
  again?: number[] | null; again_note?: string
}
export interface TShelfItem {
  id: number; title: string; title_tr?: string; category_id: number | null; steps: number; kinds: string[]; cover: number | null
  video: boolean; version: number; published_at: string | null; progress: TProgress | null
  template: TTemplate; goods: string[]
  must: { since: string; due_on: string | null; overdue: boolean } | null
  signoff?: boolean; quiz?: boolean
}
export interface TShelf {
  manuals: TShelfItem[]; categories: { id: number; name: string; name_tr?: string }[]
  must_left: number; next_due: string | null; due_soon?: boolean
  // the exams to take now (docs/TRAINING_EXAM_DESIGN.md §9)
  exams_left?: number; exam_next_due?: string | null; exam_due_soon?: boolean
}
// the store's "学习进度" (§6.4)
export interface TCell {
  state: 'new' | 'at' | 'done'; seen: number; since: string; due_on: string | null; overdue: boolean; done_at: string | null; seconds: number; nudged: boolean
  check: '' | 'ok' | 'not_yet' | 'wait'; quiz_best: number | null; again: boolean
}
export interface TPerson { user_id: number; name: string; role: string; posts: string[]; cells: Record<string, TCell> }
export interface TColumn {
  id: number; title: string; steps: number; must: number; done: number; overdue: number; avg_seconds: number; nudgable: boolean
  signoff: boolean; checked: number; quiz: boolean; missed?: { text: string; misses: number; tries: number }
}
export interface TBoard { today: string; manuals: TColumn[]; people: TPerson[]; posts: TTarget[] }
export interface TDetail {
  name: string; title: string; steps: number; cell: TCell | null; started_at: string | null; watched: Record<string, number>; views: TView[]
  quiz_best: number | null; quiz_tries: number; signoff_by?: string; signoff_at?: string; signoff_note?: string; checks?: string[]
}
export interface TRead {
  id: number; title: string; lang: string; version: number; published_at: string | null; steps: TStep[]
  tr: Record<string, string>; files: Record<number, TFile>; progress: TProgress | null; watermark: string; preview?: boolean
  quiz: TQuizRead | null; signoff: boolean; trainers?: string[]
}
export interface TView { user_id: number; name: string; day: string; steps: number; seconds: number; first_at: string; last_at: string }

export const trainingBase = (bid: number) => `/merchant/branches/${bid}/training`
// Files are read with the session: the server answers the bytes or sends the
// browser on to the object store for a few minutes.
export const fileUrl = (id: number, poster = false) => `/api/v1/training/files/${id}${poster ? '?poster=1' : ''}`

// The limits the server keeps (uploads.go, training_files.go).
export const LIMITS = { image: 10 << 20, video: 500 << 20, pdf: 50 << 20, title: 60, stepTitle: 60, body: 1000, longBody: 300, point: 100, points: 6, steps: 300 }

export type UploadKind = 'image' | 'video' | 'pdf'
// kindOf tells what a chosen file is; "office" for the files to save as PDF first.
export function kindOf(f: File): UploadKind | 'office' | null {
  const n = f.name.toLowerCase()
  if (/^image\/(jpeg|png|webp|gif)$/.test(f.type) || /\.(jpe?g|png|webp|gif)$/.test(n)) return 'image'
  if (/^video\//.test(f.type) || /\.(mp4|mov|webm|m4v)$/.test(n)) return 'video'
  if (f.type === 'application/pdf' || n.endsWith('.pdf')) return 'pdf'
  if (/\.(docx?|pptx?|xlsx?|key|pages|numbers|odt|odp|ods)$/.test(n)) return 'office'
  return null
}
// tooBig answers why a file is refused before it is sent, or "".
export function refuse(f: File): string {
  const k = kindOf(f)
  if (k === 'office') return t('trn.no_office')
  if (!k) return t('trn.e.type')
  if (f.size > LIMITS[k]) return t('trn.e.too_large')
  return ''
}

const uploadKinds: Record<UploadKind, string> = { image: 'training_image', video: 'training_video', pdf: 'training_doc' }
export { fileName }

// uploadFile sends a file of a manual: straight to the object store when
// there is one. A PDF comes back with the manual, which now has its step.
export function uploadFile(bid: number, manual: number, f: File, after = 0): Promise<{ file: TFile; manual?: TManual }> {
  const kind = kindOf(f) as UploadKind
  const target = `${trainingBase(bid)}/manuals/${manual}/files?kind=${kind}&name=${encodeURIComponent(fileName(f.name))}&after=${after}`
  return sendFile(target, uploadKinds[kind], f)
}

// errText is what a refusal from the training pages says.
export function errText(e: unknown): string {
  if (!(e instanceof ApiError)) return (e as Error)?.message ?? String(e)
  const step = e.details?.step ?? ''
  switch (e.code) {
    case 'TRAINING_PROCESSING': return t('trn.e.processing', { step })
    case 'TRAINING_FILE_FAILED': return t('trn.e.file_failed', { step })
    case 'TRAINING_EMPTY_STEP': return t('trn.e.empty_step', { step })
    case 'TRAINING_FULL': return t('trn.e.full')
    case 'TRAINING_NUDGED': return t('trn.pg.nudged')
    case 'TRAINING_ALL_DONE': return t('trn.pg.all_done')
    case 'TRAINING_NOT_READ': return t('trn.e.not_read', { n: (e.details?.steps ?? []).length || 1 })
    case 'TRAINING_VIDEO': return t('trn.e.video')
    case 'TRAINING_PRIVATE': return t('trn.platform_note')
    case 'FILE_TOO_LARGE': return t('trn.e.too_large')
    case 'UNSUPPORTED_FILE': return t('trn.e.type')
    case 'NOT_FOUND': return t('trn.r.not_found')
    case 'TRAINING_QUIZ': return t('trn.q.e.first')
    case 'TRAINING_QUIZ_EMPTY': return t('trn.q.e.empty')
    case 'TRAINING_QUIZ_INCOMPLETE': return t('trn.q.e.incomplete', { n: e.details?.question ?? '' })
    case 'TRAINING_SIGNED': return t('trn.so.e.signed')
    case 'TRAINING_NOTHING_CHANGED': return t('trn.up.e.nothing')
    case 'AI_WRITE_OFF': return t('trn.ai.e.off')
    case 'AI_WRITE_LIMIT': return t('trn.ai.e.limit')
    case 'AI_WRITE_FAILED': return t('trn.ai.e.failed')
    case 'TRAINING_AI_SHORT': return t('trn.ai.e.short')
    case 'TRAINING_AI_PDF_BIG': return t('trn.ai.pdf_big')
    case 'TRAINING_AI_NO_PDF': return t('trn.ai.no_pdf_model')
  }
  return e.message
}

export function sizeText(n: number): string {
  if (n >= 1 << 30) return (n / (1 << 30)).toFixed(n >= 10 * (1 << 30) ? 0 : 1) + ' GB'
  if (n >= 1 << 20) return Math.round(n / (1 << 20)) + ' MB'
  return Math.max(1, Math.round(n / 1024)) + ' KB'
}
export const clock = (s: number) => `${Math.floor(s / 60)}:${String(Math.floor(s % 60)).padStart(2, '0')}`

// watermarkBg is the faint watermark across a page: the reader's name and
// phone, and the day (§13), as a background picture.
export function watermarkBg(who: string): string {
  if (!who) return ''
  const text = `${who} · ${new Date().toLocaleDateString(intlTag())}`
    .replace(/[<&>"']/g, c => ({ '<': '&lt;', '&': '&amp;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c]!)
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="280" height="170"><text x="16" y="100" transform="rotate(-24 140 85)" fill="rgba(60,40,30,0.10)" font-size="15" font-family="sans-serif">${text}</text></svg>`
  return `url("data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}")`
}

// A step's texts in the reader's language, or as written.
export function trText(r: TRead, key: string, orig: string | undefined, original: boolean): string {
  return (!original && r.tr?.[key]) || orig || ''
}

extend({
  'trn.nav': ['培训手册', 'Training'],
  'trn.title': ['培训手册', 'Training manuals'],
  'trn.sub': ['把做法、流程和店规做成手册给员工看：文档、视频、一步一步的图文都可以。员工在工作台“学习”里看。',
    'Turn recipes, routines and house rules into manuals for your staff: documents, videos or step-by-step pictures. Staff read them under "Learn" on the workbench.'],
  'trn.new': ['新建手册', 'New manual'],
  'trn.tab.lib': ['手册库', 'Library'],
  'trn.tab.settings': ['设置', 'Settings'],
  'trn.tab.mine': ['我的学习', 'My learning'],
  'trn.all': ['全部', 'All'],
  'trn.trash': ['回收站', 'Trash'],
  'trn.trash_hint': ['删掉的手册在这里留 30 天，之后自动清掉。', 'Deleted manuals stay here for 30 days, then they are gone.'],
  'trn.search': ['搜索手册名', 'Search manuals'],
  'trn.st.draft': ['草稿', 'Draft'],
  'trn.st.published': ['已发布', 'Published'],
  'trn.st.off': ['已停用', 'Off'],
  'trn.changed': ['有改动没发布', 'Unpublished changes'],
  'trn.col.manual': ['手册', 'Manual'],
  'trn.col.who': ['谁能看', 'Who can read'],
  'trn.col.learn': ['学习', 'Learning'],
  'trn.col.updated': ['更新', 'Updated'],
  'trn.col.status': ['状态', 'Status'],
  'trn.n_steps': ['{n} 步', '{n, plural, one {# step} other {# steps}}'],
  'trn.learn_n': ['{a} 人看过 · {b} 人学会', '{a} opened · {b} learned'],
  'trn.kind.doc': ['文档', 'Document'],
  'trn.kind.video': ['视频', 'Video'],
  'trn.kind.steps': ['图文', 'Steps'],
  'trn.who.all': ['所有员工', 'All staff'],
  'trn.who.some': ['指定的人', 'Chosen people'],
  'trn.post.packing': ['打包台', 'Packing'],
  'trn.post.rider': ['骑手', 'Riders'],
  'trn.post.warehouse': ['仓库', 'Warehouse'],
  'trn.post.pickup_point': ['自提点', 'Pickup point'],
  'trn.post.service': ['服务人员', 'Service staff'],
  'trn.op.edit': ['编辑', 'Edit'],
  'trn.op.preview': ['预览', 'Preview'],
  'trn.op.copy': ['复制', 'Copy'],
  'trn.op.off': ['停用', 'Switch off'],
  'trn.op.on': ['重新启用', 'Switch on'],
  'trn.op.delete': ['删除', 'Delete'],
  'trn.op.restore': ['恢复', 'Restore'],
  'trn.op.views': ['查看记录', 'Views'],
  'trn.empty': ['还没有手册。点“新建手册”，上传一份文档、一段视频，或者一步一步写。', 'No manuals yet. Click "New manual" to upload a document or a video, or write one step by step.'],
  'trn.none_found': ['没有符合的手册', 'No manuals match'],
  'trn.stat.manuals': ['手册', 'Manuals'],
  'trn.stat.manuals_s': ['已发布 {a} · 草稿 {b}', '{a} published · {b} drafts'],
  'trn.stat.space': ['空间', 'Space'],
  'trn.stat.space_s': ['视频和文档共用，还剩 {left}', 'Shared by videos and documents; {left} left'],
  'trn.db_note': ['还没配置对象存储：视频每个最大 50 MB，一共 1 GB。', 'No object storage yet: videos up to 50 MB each, 1 GB in all.'],
  'trn.confirm_off': ['停用后员工看不到这份手册，学习记录保留。停用吗？', 'Staff will no longer see this manual; their learning records stay. Switch it off?'],
  'trn.confirm_delete': ['删除后放进回收站，30 天内可以恢复。删除吗？', 'It goes to the trash and can be restored within 30 days. Delete it?'],
  'trn.copied': ['已复制成草稿', 'Copied as a draft'],
  'trn.platform_note': ['培训手册是店铺自己的内容，平台只能看到列表，看不到内容。', "Training manuals are the store's own: the platform sees the list, not what they say."],

  'trn.f.title': ['手册名', 'Title'],
  'trn.f.title_ph': ['比如：开店流程、珍珠奶茶做法', 'e.g. Opening routine, Bubble tea recipe'],
  'trn.f.category': ['分类', 'Category'],
  'trn.f.no_category': ['不分类', 'No category'],
  'trn.start': ['从哪里开始', 'Start from'],
  'trn.start.doc': ['上传文档', 'Upload a document'],
  'trn.start.doc_s': ['PDF 或图片。PDF 每一页变成一步，多张图片各成一步。', 'A PDF or pictures. Each PDF page or picture becomes a step.'],
  'trn.start.video': ['上传视频', 'Upload a video'],
  'trn.start.video_s': ['手机拍的示范就行，系统转成 720p 方便员工看。', 'A phone video is fine; it is turned into 720p for easy viewing.'],
  'trn.start.steps': ['一步一步写', 'Write step by step'],
  'trn.start.steps_s': ['每一步一张图、一句话，再加关键点和计时。', 'A picture and a sentence for each step, with key points and timers.'],
  'trn.pick_file': ['选文件', 'Choose a file'],
  'trn.picked': ['已选 {n} 个文件', '{n, plural, one {# file chosen} other {# files chosen}}'],
  'trn.no_office': ['Word、PowerPoint、Excel 文件请先在电脑上“另存为 PDF”再上传。', 'Save Word, PowerPoint and Excel files as PDF first, then upload them.'],
  'trn.create': ['开始做', 'Create'],
  'trn.uploading': ['正在上传 {name}…', 'Uploading {name}…'],

  'trn.ed.saving': ['正在保存…', 'Saving…'],
  'trn.ed.saved': ['已自动保存', 'Saved'],
  'trn.ed.merged': ['这份手册刚才在别处也改过，已经合在一起。', 'This manual was also changed elsewhere; the changes were combined.'],
  'trn.ed.publish': ['发布', 'Publish'],
  'trn.ed.publish_again': ['发布改动', 'Publish changes'],
  'trn.ed.published_ok': ['已发布，员工现在能看到', 'Published. Staff can read it now.'],
  'trn.ed.steps': ['步骤', 'Steps'],
  'trn.ed.add_step': ['加一步', 'Add a step'],
  'trn.ed.add_doc': ['插入文档', 'Insert a document'],
  'trn.ed.step_n': ['第 {n} 步', 'Step {n}'],
  'trn.ed.untitled': ['（没写标题）', '(no title)'],
  'trn.ed.up': ['上移', 'Move up'],
  'trn.ed.down': ['下移', 'Move down'],
  'trn.ed.dup': ['复制这一步', 'Duplicate'],
  'trn.ed.remove': ['删除这一步', 'Delete step'],
  'trn.ed.add_pic': ['上传图片', 'Upload a picture'],
  'trn.ed.add_video': ['上传视频', 'Upload a video'],
  'trn.ed.replace': ['换一个', 'Replace'],
  'trn.ed.remove_media': ['去掉', 'Remove'],
  'trn.ed.processing_video': ['视频转码中，几分钟后就好，可以先写别的。', 'The video is being converted. It takes a few minutes; carry on meanwhile.'],
  'trn.ed.processing_pdf': ['文档正在一页页转成图片，好了以后每一页变成一步。', 'The document is being turned into pages; each page will become a step.'],
  'trn.ed.failed': ['这个文件用不了，请换一个。', 'This file cannot be used. Please replace it.'],
  'trn.ed.f_title': ['标题', 'Title'],
  'trn.ed.f_title_ph': ['一句话，比如：摇杯 15 下', 'One line, e.g. Shake 15 times'],
  'trn.ed.f_body': ['说明', 'Details'],
  'trn.ed.long': ['太长了，拆成两步更好记', 'Too long: two steps are easier to remember'],
  'trn.ed.f_points': ['关键点', 'Key points'],
  'trn.ed.add_point': ['加一条', 'Add one'],
  'trn.ed.point_ph': ['比如：冰块不要超过杯子八分满', 'e.g. Ice no higher than 80% of the cup'],
  'trn.ed.f_timer': ['计时', 'Timer'],
  'trn.ed.timer_hint': ['员工看手册时可以点开始倒计时', 'Staff can start a countdown while reading'],
  'trn.ed.min': ['分', 'min'],
  'trn.ed.sec': ['秒', 'sec'],
  'trn.ed.preview': ['员工看到的样子', 'What staff see'],
  'trn.ed.settings': ['手册设置', 'Manual settings'],
  'trn.ed.who_all': ['店里所有员工', 'Everyone in the store'],
  'trn.ed.who_some': ['只给下面这些人', 'Only these people'],
  'trn.ed.who_hint': ['店主和能管理培训手册的人总能看到。', 'The owner and those who manage training can always read it.'],
  'trn.ed.t.post': ['岗位', 'Posts'],
  'trn.ed.t.role': ['后台角色', 'Back-office roles'],
  'trn.ed.t.user': ['个人', 'People'],
  'trn.ed.who_none': ['还没选，现在只有管理的人能看。', 'Nobody picked yet: only managers can read it.'],
  'trn.ed.stores': ['适用门店', 'Stores'],
  'trn.ed.all_stores': ['所有门店', 'All stores'],
  'trn.ed.owner': ['负责人', 'Person in charge'],
  'trn.ed.drop': ['把图片、视频或 PDF 拖到这里', 'Drop a picture, video or PDF here'],
  'trn.ed.readonly': ['这份手册也用在你不管理的门店，只有管理所有这些门店的人能改。', 'This manual also applies to stores you do not manage; only someone who manages all of them can change it.'],

  'trn.e.title': ['手册要有名字', 'The manual needs a title'],
  'trn.e.no_steps': ['手册还没有步骤', 'The manual has no steps yet'],
  'trn.e.processing': ['第 {step} 步的视频或文档还在处理，好了再发布。', 'The video or document of step {step} is still being processed; publish when it is ready.'],
  'trn.e.file_failed': ['第 {step} 步的文件用不了，换一个再发布。', 'The file of step {step} cannot be used; replace it before publishing.'],
  'trn.e.empty_step': ['第 {step} 步什么都没有，写个标题或放张图。', 'Step {step} is empty: give it a title or a picture.'],
  'trn.e.full': ['培训空间满了。删掉不用的视频和手册，或者联系平台加空间。', 'Training space is full. Delete videos and manuals you no longer need, or ask the platform for more.'],
  'trn.e.too_large': ['文件太大：图片最大 10 MB，视频 500 MB，PDF 50 MB。', 'The file is too large: pictures up to 10 MB, videos 500 MB, PDFs 50 MB.'],
  'trn.e.type': ['只收图片（JPG、PNG、WebP、GIF）、视频（MP4、MOV、WebM）和 PDF。', 'Only pictures (JPG, PNG, WebP, GIF), videos (MP4, MOV, WebM) and PDFs.'],
  'trn.e.not_read': ['还有 {n} 步没看', '{n, plural, one {# step} other {# steps}} not read yet'],
  'trn.e.video': ['视频要看到 90% 才算学完', 'Watch at least 90% of the video first'],

  'trn.views.sub': ['谁哪天看了几步、看了多久，按天记。', 'Who read how many steps, and for how long, day by day.'],
  'trn.views.none': ['还没有人看过', 'Nobody has read it yet'],
  'trn.views.who': ['员工', 'Staff'],
  'trn.views.day': ['日期', 'Day'],
  'trn.views.steps': ['看了几步', 'Steps'],
  'trn.views.time': ['时长', 'Time'],

  'trn.set.cats': ['分类', 'Categories'],
  'trn.set.cat_add': ['加分类', 'Add a category'],
  'trn.set.cat_ph': ['分类名', 'Category name'],
  'trn.set.cat_del': ['删掉分类“{name}”？里面的手册变成不分类。', 'Delete the category "{name}"? Its manuals become uncategorized.'],
  'trn.set.wm': ['水印', 'Watermark'],
  'trn.set.wm_on': ['看手册时整页铺一层淡水印：姓名 · 手机后 4 位 · 日期。截图拍照都带着，传出去也知道是谁。', 'A faint watermark over the page while reading: name · last 4 phone digits · date. It shows on screenshots and photos too.'],
  'trn.set.wm_owner': ['只有店主能改', 'Only the owner can change it'],
  'trn.set.space': ['空间用量', 'Space used'],
  'trn.set.space_s': ['已用 {used}，共 {quota}', '{used} of {quota} used'],
  'trn.rename': ['改名', 'Rename'],
  'trn.save': ['保存', 'Save'],
  'trn.cancel': ['取消', 'Cancel'],

  'trn.learn': ['学习', 'Learn'],
  'trn.my.empty': ['还没有给你看的手册', 'No manuals for you yet'],
  'trn.p.new': ['没看过', 'Not started'],
  'trn.p.at': ['看了 {n} / {m} 步', 'Read {n} of {m} steps'],
  'trn.p.done': ['学会了', 'Learned'],
  'trn.p.updated': ['有更新', 'Updated'],
  'trn.r.next': ['下一步', 'Next'],
  'trn.r.prev': ['上一步', 'Back'],
  'trn.r.done': ['我学会了', 'I have learned it'],
  'trn.r.done_ok': ['学完了！', 'Done!'],
  'trn.r.done_at': ['{at} 学会', 'Learned {at}'],
  'trn.r.original': ['看原文', 'Original'],
  'trn.r.timer': ['开始计时 {time}', 'Start timer {time}'],
  'trn.r.timer_stop': ['停', 'Stop'],
  'trn.r.timer_end': ['时间到', "Time's up"],
  'trn.r.preview_bar': ['预览：员工看到的样子，不记学习', 'Preview: what staff see, not recorded'],
  'trn.r.processing': ['还在处理，稍后再看', 'Still processing; look again soon'],
  'trn.r.all_steps': ['全部步骤', 'All steps'],
  'trn.r.watched': ['视频看到 {p}%', 'Watched {p}%'],
  'trn.r.not_found': ['这份手册不存在或已停用', 'This manual does not exist or was switched off'],
  'trn.r.back': ['返回', 'Back'],
})

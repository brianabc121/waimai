// The platform's "推荐规则", "推荐试算" and "查一查"
// (docs/PLAZA_RECO_DESIGN.md §12.2, §12.3, §12.5): the numbers "推荐" goes by,
// kept here as they stand on the page (saved or not) so that the try reads
// what the form shows. Texts are [zh, en].
import { computed, reactive } from 'vue'
import { ApiError, get, post, put } from '../../../api'
import { extend } from '../../../i18n'
import { qs } from '../util'
import { typedSince } from './heatForm'
import { boxWhy, ruleRange } from './recoForm'

// the rules as the server keeps them: numbers, tables of numbers by name,
// and lists of numbers
export type RecoRules = Record<string, number | number[] | Record<string, number>>
export interface RecoDiff { k: string; from: number; to: number; was: boolean; is: boolean }
export interface RecoChange { at: string; by: string; changes: RecoDiff[] }
export interface RecoRulesPage {
  // ranges: of a table's numbers under its name, of one held to more under its
  // own; whole: the names of those that are whole numbers; version: these rules
  rules: RecoRules; defaults: RecoRules; log: RecoChange[]; ranges: Record<string, [number, number]>; whole: string[]; version: string
  similar_at?: string | null; similar: number; follow_max: number
}

export interface RecoTryRow {
  id: number; body: string; author: string; store: boolean; city: string; src: string; ring: string; rule: string
  q: number; like: number; fresh: number; dist: number; soon: number; score: number; fit: number; tags: string[]; views: number; new?: boolean
}
export interface RecoTryPage { rows: RecoTryRow[]; found: number; sources: Record<string, number> }
export interface RecoTry { city: string; now: RecoTryPage; then: RecoTryPage; same: boolean; moved: number }
export interface RecoTryIn { rules: RecoRules; plaza_id: number; reader: 'new' | 'tags' | 'customer'; tags?: number[]; customer_id?: number }

export interface RecoReaderHit { id: number; nickname: string; handle: string; phone: string; ops?: boolean }
export interface RecoLookLine { kind: 'tag' | 'kw'; id: number; name: string; long: number; recent: number; now: number; strength: number; picked?: boolean; muted?: boolean; rest?: boolean }
export interface RecoLookWho { kind: 'c' | 'b'; id: number; name: string; w: number }
export interface RecoLookNo { post_id: number; body: string; kind: 'post' | 'author' | 'tag'; tag?: string; at: string }
export interface RecoReader extends RecoReaderHit {
  on: boolean; orders: boolean; mix: 'local' | 'even' | 'wide'; asked_at?: string | null; reset_at?: string | null; form: '' | 'video' | 'picture'
  tags: RecoLookLine[]; words: RecoLookLine[]; close: RecoLookWho[]; quiet: RecoLookWho[]; no: RecoLookNo[]
  plaza_id: number; city: string; page?: RecoTryPage | null
}
export interface RecoPost {
  id: number; body: string; author: string; store: boolean; city: string; country: string; at: string; in: boolean; status: string
  tags: { id: number; name: string; w: number }[]; tags_by: string; words: string[]
  travel: string; travel_by: string; life: string; life_by: string; score: number; score_by: string; tagged_at?: string | null; off: boolean
  trial: boolean; trial_seen?: number | null; trial_views: number; trial_until?: string | null
  heat: number; tier: number; q: number; views: number; people: number; reach_km: number; mode: string; quality: number
  rings: { scope: string; views: number; q: number }[]
  readers: number; no_taste: number; fans: { tag: string; people: number }[]; via: Record<string, number>; no_count: number; alike: number
}
export interface RecoPostIn { tags?: number[]; tags_auto?: boolean; travel?: string; travel_auto?: boolean; life?: string; life_auto?: boolean; off?: boolean }

const A = '/admin/community/reco'
export const recoRulesPage = () => get<RecoRulesPage>(`${A}/rules`)
// was: the version the page read; newer rules are not written over (RECO_RULES_STALE)
export const saveRecoRules = (r: RecoRules, was = '') => put<RecoRules>(`${A}/rules${qs({ was: was || undefined })}`, r)
export const tryRecoRules = (q: RecoTryIn) => post<RecoTry>(`${A}/try`, q)
export const runRecoSimilar = () => post<{ counted: number }>(`${A}/similar/run`, {})
export const recoReaders = (q: string) => get<{ items: RecoReaderHit[] }>(`${A}/readers${qs({ q })}`).then(r => r.items)
export const recoReader = (id: number, plaza = 0) => get<RecoReader>(`${A}/readers/${id}${qs({ plaza: plaza || undefined })}`)
export const recoPost = (id: number) => get<RecoPost>(`${A}/posts/${id}`)
export const saveRecoPost = (id: number, q: RecoPostIn) => put<RecoPost>(`${A}/posts/${id}`, q)

// ---- the numbers on the page ----

// every number under its name: one of a table "acts.like", of a list "books.0"
export function flatOf(r: RecoRules): Record<string, number> {
  const out: Record<string, number> = {}
  for (const [k, v] of Object.entries(r)) {
    if (typeof v === 'number') out[k] = v
    else if (Array.isArray(v)) v.forEach((x, i) => { out[`${k}.${i}`] = x })
    else if (v && typeof v === 'object') for (const [kk, x] of Object.entries(v)) out[`${k}.${kk}`] = x
  }
  return out
}
// and back, in the shape of the rules given
export function rulesOf(shape: RecoRules, flat: Record<string, number | ''>): RecoRules {
  const out: RecoRules = JSON.parse(JSON.stringify(shape))
  for (const [k, v] of Object.entries(out)) {
    if (typeof v === 'number') out[k] = Number(flat[k])
    else if (Array.isArray(v)) out[k] = v.map((_, i) => Number(flat[`${k}.${i}`]))
    else for (const kk of Object.keys(v)) (out[k] as Record<string, number>)[kk] = Number(flat[`${k}.${kk}`])
  }
  return out
}

export const rr = reactive({
  page: null as RecoRulesPage | null,
  // the form: '' is a box emptied and not filled again
  flat: {} as Record<string, number | ''>,
  saved: {} as Record<string, number>,
  // stale: another admin saved meanwhile; theirs are on the page now, with what was changed here over them
  error: '', busy: false, done: false, stale: false,
})
// what was read goes on the page; a box changed since from (the form as the
// reading was asked for) keeps what was typed (review bea0966 F30b-25)
function take(p: RecoRulesPage, from?: Record<string, number | ''>) {
  const got = flatOf(p.rules)
  rr.flat = from ? typedSince<Record<string, number | ''>>({ ...rr.flat }, from, got) : { ...got }
  rr.page = p
  // a copy: with nothing typed meanwhile the form is got itself, and a change
  // in it was a change of what is saved too (review 1184f67 F26a-1)
  rr.saved = { ...got }
}
let loading: Promise<void> | null = null
// read each time the page is come to: another admin may have saved since,
// and what they changed was put back unseen (review bea0966 F30b-5). What was
// changed here and not saved stays as it is.
export function loadRecoRules(): Promise<void> {
  if (rr.page && rrDirty.value) return Promise.resolve()
  const from = rr.page ? { ...rr.flat } : undefined
  loading ??= recoRulesPage().then(p => take(p, from)).finally(() => { loading = null })
  return loading
}
export const rangeOf = (k: string): [number, number] => ruleRange(rr.page?.ranges ?? {}, k)
// why a box cannot be saved ('': it can)
export const whyBad = (k: string) => boxWhy(rr.flat, k, rr.page?.ranges ?? {}, rr.page?.whole ?? [])
export const badBox = (k: string): boolean => whyBad(k) !== ''
export const rrBad = computed(() => Object.keys(rr.flat).filter(badBox))
export const rrChanged = computed(() => Object.keys(rr.flat).filter(k => Number(rr.flat[k]) !== rr.saved[k] || rr.flat[k] === ''))
export const rrDirty = computed(() => rrChanged.value.length > 0)
// the rules as the page has them (only where nothing is wrong with a box)
export const rrRules = computed<RecoRules | null>(() => rr.page && !rrBad.value.length ? rulesOf(rr.page.rules, rr.flat) : null)
export function rrReset() {
  if (rr.page) rr.flat = { ...flatOf(rr.page.defaults), ...Object.fromEntries(Object.keys(rr.flat).filter(k => !(k in flatOf(rr.page!.defaults))).map(k => [k, rr.saved[k]])) }
  rr.done = false
}
export function rrUndo() { rr.flat = { ...rr.saved }; rr.done = false; rr.stale = false }
export async function rrSave(): Promise<boolean> {
  const rules = rrRules.value
  if (!rules || rr.busy) return false
  rr.busy = true; rr.error = ''; rr.done = false; rr.stale = false
  const sent = { ...rr.flat }
  try {
    await saveRecoRules(rules, rr.page?.version)
    take(await recoRulesPage(), sent)
    rr.done = true
    return true
  } catch (e) {
    if (!(e instanceof ApiError && e.code === 'RECO_RULES_STALE')) throw e
    // theirs come on the page, what was changed here stays over them: to be
    // looked at once more before it is saved
    take(await recoRulesPage(), { ...rr.saved })
    rr.stale = true
    return false
  } finally { rr.busy = false }
}

// the page's cards: each a list of numbers by their names; u: the word
// after the box (cy.rr.u.*)
export interface RuleField { k: string; u?: string }
export interface RuleCard { key: string; groups: { key?: string; fields: RuleField[] }[] }
const f = (k: string, u?: string): RuleField => ({ k, u })
export const RULE_CARDS: RuleCard[] = [
  { key: 'score', groups: [
    { key: 'q', fields: [f('q_new'), f('q_content'), f('tier_by.0', 'x'), f('tier_by.1', 'x'), f('tier_by.2', 'x'), f('tier_by.3', 'x'), f('tier_by.4', 'x'), f('pass_views', 'people'), f('pass_q', 'x')] },
    { key: 'like', fields: [f('like_base'), f('like_by'), f('follow_add'), f('known_add'), f('form_add'), f('muted_by', 'x'), f('mute_days', 'days'), f('skip_run', 'posts'), f('skip_by', 'x')] },
    { key: 'fresh', fields: [f('half_hours.fast', 'hours'), f('half_hours.normal', 'hours'), f('half_hours.ever', 'hours'), f('max_days.fast', 'days'), f('max_days.normal', 'days'), f('max_days.ever', 'days')] },
    { key: 'dist', fields: [f('dist.city', 'x'), f('dist.near', 'x'), f('dist.country', 'x'), f('dist.world', 'x'), f('close_km', 'km'), f('close_by', 'x'), f('soon_by', 'x')] },
  ] },
  { key: 'local', groups: [
    { fields: [f('local_of6', 'of6'), f('local_of6_local', 'of6'), f('local_of6_wide', 'of6')] },
    { key: 'dist_local', fields: [f('dist_local.city', 'x'), f('dist_local.near', 'x'), f('dist_local.country', 'x'), f('dist_local.world', 'x')] },
    { key: 'dist_wide', fields: [f('dist_wide.city', 'x'), f('dist_wide.near', 'x'), f('dist_wide.country', 'x'), f('dist_wide.world', 'x')] },
  ] },
  { key: 'take', groups: [
    { fields: [f('take.city', 'posts'), f('take.good', 'posts'), f('take.hot', 'posts'), f('take.country', 'posts'), f('take.world', 'posts'), f('take.trial', 'posts'), f('chase_find', 'posts'), f('alike_find', 'posts')] },
  ] },
  { key: 'slots', groups: [
    { fields: [f('batch', 'posts'), f('pool_minutes', 'minutes'), f('small_city', 'posts'), f('fresh_slots', 'posts'), f('fresh_q'), f('fresh_run', 'times'), f('fresh_days', 'days'),
      f('chase_slots', 'posts'), f('chase_max', 'posts'), f('chase_pass', 'posts'), f('top_tags', 'tags'), f('author_of20', 'posts'), f('tag_run', 'posts'), f('video_run', 'posts'), f('first_stores', 'posts')] },
  ] },
  { key: 'seen', groups: [
    { fields: [f('seen_views', 'times'), f('seen_days', 'days'), f('trial_views', 'people'), f('trial_hours', 'hours'), f('trial_widen', 'hours'), f('trial_a_day', 'posts')] },
  ] },
  { key: 'taste', groups: [
    { key: 'acts', fields: ['open', 'read', 'like', 'save', 'comment', 'share', 'enter', 'follow', 'search', 'order', 'pick', 'skip', 'dislike'].map(a => f('acts.' + a, 'pts')) },
    { key: 'books', fields: [f('books.0'), f('books.1'), f('books.2'), f('long_days', 'days'), f('recent_days', 'days'), f('now_minutes', 'minutes'), f('now_by.open'), f('now_by.read'), f('now_by.act')] },
    { key: 'layers', fields: [f('layers.0'), f('layers.1'), f('layers.2'), f('tag_cap'), f('author_by', 'pts'), f('order_week', 'pts'), f('kw_max', 'words')] },
  ] },
  { key: 'alike', groups: [
    { fields: [f('alike_days', 'days'), f('alike_common', 'people'), f('alike_half', 'x'), f('alike_top', 'posts'), f('alike_recent', 'posts'), f('alike_say')] },
  ] },
]

// how a post came to its place, and which rule put it there, in words
export const SRC_KEYS = ['city', 'follow', 'hot', 'country', 'world', 'trial', 'fresh', 'like', 'alike'] as const

extend({
  'cy.rr.intro': ['“推荐”按这些数字找候选、打分、混排。没有总开关：保存以后，每个人下一次往下翻（每 10 条）就按新的来；已经为读者找好的候选最多再用 {n} 分钟。想先看效果，点“推荐试算”。',
    '“For you” finds, scores and mixes posts by these numbers. There is no master switch: once saved, everyone’s next ten posts go by the new ones; candidates already found for a reader last {n} more minutes at most. To see the effect first, use “Try For you”.'],
  'cy.rr.dirty': ['有 {n} 个数字改了还没保存', '{n} numbers changed, not saved'],
  'cy.rr.bad': ['有 {n} 个格子填得不对（标红的），改好才能保存和试算', '{n} boxes are not right (marked red); fix them to save or try'],
  'cy.rr.w.blank': ['要填一个数字', 'Fill in a number'], 'cy.rr.w.whole': ['要填整数', 'A whole number is needed'], 'cy.rr.w.range': ['超出了能填的范围', 'Out of its range'],
  'cy.rr.w.order': ['更耐看的不能比更快过期的先停：很快过期 ≤ 一般 ≤ 一直有用', 'What stays useful longer cannot stop sooner: short-lived ≤ normal ≤ long-lived'],
  'cy.rr.w.widen': ['不能比保底的时间还长', 'No longer than the hours the first readers have'], 'cy.rr.w.zero': ['这三个不能都是 0', 'These three cannot all be 0'],
  'cy.rr.stale': ['另一位管理员刚才也保存了规则，页面上已经换成最新的；你改过的 {n} 个还在（标黄的）。看一遍，再按一次保存。', 'Another admin saved the rules just now: the page has the newest, with the {n} you changed kept over them (marked). Look them over, then save again.'],
  'cy.rr.save': ['保存', 'Save'], 'cy.rr.saved': ['已保存，马上生效', 'Saved, in force now'], 'cy.rr.undo': ['撤回改动', 'Undo changes'],
  'cy.rr.reset': ['填回默认值', 'Fill in the defaults'], 'cy.rr.try': ['推荐试算', 'Try “For you”'],
  'cy.rr.range': ['{lo} – {hi}', '{lo} – {hi}'], 'cy.rr.default': ['默认 {v}', 'default {v}'],

  'cy.rr.c.score': ['推荐分 = 质量 × 喜欢 × 新鲜 × 距离', 'Score = quality × liking × freshness × distance'],
  'cy.rr.c.score_h': ['候选按这个分数从高到低排，再过混排的规矩。', 'Candidates are put in order by this score, then the mixing rules apply.'],
  'cy.rr.g.q': ['质量', 'Quality'], 'cy.rr.g.like': ['喜欢（千人千面）', 'Liking (per reader)'], 'cy.rr.g.fresh': ['新鲜', 'Freshness'], 'cy.rr.g.dist': ['距离', 'Distance'],
  'cy.rr.f.q_new': ['看的人还不够时，质量的底数', 'Quality base while too few have seen it'],
  'cy.rr.f.q_content': ['内容分（0–100）占多少', 'What the content score (0–100) adds'],
  'cy.rr.f.tier_by.0': ['到了热度第 1 档，质量乘', 'At heat tier 1, quality ×'], 'cy.rr.f.tier_by.1': ['到了热度第 2 档，质量乘', 'At heat tier 2, quality ×'],
  'cy.rr.f.tier_by.2': ['到了热度第 3 档，质量乘', 'At heat tier 3, quality ×'], 'cy.rr.f.tier_by.3': ['到了热度第 4 档，质量乘', 'At heat tier 4, quality ×'],
  'cy.rr.f.tier_by.4': ['到了热度第 5 档，质量乘', 'At heat tier 5, quality ×'],
  'cy.rr.f.pass_views': ['多少人看到以后，质量改用热度的质量系数', 'Seen by this many, quality becomes the heat’s quality factor'],
  'cy.rr.f.pass_q': ['能走远的动态要出城，质量系数至少', 'To leave its city, a post that may travel needs a quality factor of'],
  'cy.rr.f.like_base': ['喜欢的底数（完全对不上时）', 'Liking base (no fit at all)'], 'cy.rr.f.like_by': ['“对得上”（0–1）乘多少加上去', 'Fit (0–1) times this is added'],
  'cy.rr.f.follow_add': ['关注的作者或店，加', 'A writer or store followed adds'], 'cy.rr.f.known_add': ['互动过的作者、点过单的店，加', 'A writer answered or a store ordered from adds'],
  'cy.rr.f.form_add': ['是他偏爱的形式（图文 / 视频），加', 'The form they prefer (pictures / video) adds'],
  'cy.rr.f.muted_by': ['“少看这类内容”的类别，喜欢乘', 'A kind they asked to see less of: liking ×'], 'cy.rr.f.mute_days': ['“少看这类内容”管多少天', '“See less of this” lasts'],
  'cy.rr.f.skip_run': ['一次坐下来同一类连着几条没点开，就降', 'Posts of a kind passed over in a row in one sitting'], 'cy.rr.f.skip_by': ['降了以后这一类这一次乘', 'After that the kind counts × for the sitting'],
  'cy.rr.f.half_hours.fast': ['很快过期的：多少小时减一半', 'Short-lived: hours to lose half'], 'cy.rr.f.half_hours.normal': ['一般的：多少小时减一半', 'Normal: hours to lose half'],
  'cy.rr.f.half_hours.ever': ['一直有用的：多少小时减一半', 'Long-lived: hours to lose half'],
  'cy.rr.f.max_days.fast': ['很快过期的：超过多少天不再推荐', 'Short-lived: not recommended after'], 'cy.rr.f.max_days.normal': ['一般的：超过多少天不再推荐', 'Normal: not recommended after'],
  'cy.rr.f.max_days.ever': ['一直有用的：超过多少天不再推荐', 'Long-lived: not recommended after'],
  'cy.rr.f.dist.city': ['本城的', 'The city’s own'], 'cy.rr.f.dist.near': ['周边的', 'Nearby cities'], 'cy.rr.f.dist.country': ['本国其他地方的', 'Elsewhere in the country'], 'cy.rr.f.dist.world': ['国外的', 'Abroad'],
  'cy.rr.f.close_km': ['离读者多少公里内算“就在身边”', 'Within this of the reader counts as close by'], 'cy.rr.f.close_by': ['就在身边的再乘', 'Close by counts ×'],
  'cy.rr.f.soon_by': ['一天内截止的拼单、约局（本城）再乘', 'A group order or meetup of the city ending within a day ×'],

  'cy.rr.c.local': ['本城占比，和读者自己选的“多看本地 / 多看各地”', 'The city’s share, and the reader’s own “more local / more from everywhere”'],
  'cy.rr.c.local_h': ['本城还有没看过的动态时，连着 6 条里至少这么多条是本城的。读者在“推荐设置”里选了以后，用他那一档的占比和距离系数。',
    'While the city has posts the reader has not seen, this many of any six in a row are its own. A reader who chose in their settings gets that choice’s share and distance factors.'],
  'cy.rr.f.local_of6': ['默认：每 6 条里本城的', 'Default: of any six, the city’s own'], 'cy.rr.f.local_of6_local': ['选了“多看本地”：每 6 条里本城的', '“More local”: of any six, the city’s own'],
  'cy.rr.f.local_of6_wide': ['选了“多看各地”：每 6 条里本城的', '“More from everywhere”: of any six, the city’s own'],
  'cy.rr.g.dist_local': ['“多看本地”的距离系数', 'Distance factors for “more local”'], 'cy.rr.g.dist_wide': ['“多看各地”的距离系数', 'Distance factors for “more from everywhere”'],
  'cy.rr.f.dist_local.city': ['本城的', 'The city’s own'], 'cy.rr.f.dist_local.near': ['周边的', 'Nearby cities'], 'cy.rr.f.dist_local.country': ['本国其他地方的', 'Elsewhere in the country'], 'cy.rr.f.dist_local.world': ['国外的', 'Abroad'],
  'cy.rr.f.dist_wide.city': ['本城的', 'The city’s own'], 'cy.rr.f.dist_wide.near': ['周边的', 'Nearby cities'], 'cy.rr.f.dist_wide.country': ['本国其他地方的', 'Elsewhere in the country'], 'cy.rr.f.dist_wide.world': ['国外的', 'Abroad'],

  'cy.rr.c.take': ['每一路最多找多少条候选', 'How many candidates each source may bring'],
  'cy.rr.c.take_h': ['每次为一个读者找候选，各路最多取这么多条，合在一起打分。把一路调成 0，这一路就不出了（本城最新的至少 10）。',
    'Each time candidates are found for a reader, every source brings this many at most; they are scored together. Set a source to 0 and nothing comes from it (the city’s newest: 10 at least).'],
  'cy.rr.f.take.city': ['本城最新的', 'The city’s newest'], 'cy.rr.f.take.good': ['本城两周里最好的（本城动态多于上一行时才用）', 'The city’s best of two weeks (only when it has more than the line above)'],
  'cy.rr.f.take.hot': ['外地热门（热度够了传过来的）', 'Hot from elsewhere (far enough by its heat)'], 'cy.rr.f.take.country': ['本国 · 能走远的', 'The country · of use anywhere'],
  'cy.rr.f.take.world': ['各地 · 能走远的', 'Everywhere · of use anywhere'], 'cy.rr.f.take.trial': ['试水：能走远的新动态到全国试', 'Trial: new posts that may travel, tried country-wide'],
  'cy.rr.f.chase_find': ['相关追推：和刚互动的那条相似的（每条）', 'Like the post just liked (for each such post)'], 'cy.rr.f.alike_find': ['喜欢这条的人还喜欢', 'What the same people liked'],
  'cy.rr.take_follow': ['关注的人和店：最多 {n} 条，在“关注”的设置里管，不在这里改。', 'People and stores followed: {n} at most, set with the follow rules, not here.'],

  'cy.rr.c.slots': ['一批几条，各种位置和上限', 'Batch size, kept places and limits'],
  'cy.rr.c.slots_h': ['“每 6 条最多几条外地热门”在热度规则里。', '“Hot from elsewhere in any six” is among the heat rules.'],
  'cy.rr.f.batch': ['每次给读者几条（往下翻一次）', 'Posts given at a time'], 'cy.rr.f.pool_minutes': ['给读者找好的候选用多少分钟', 'Candidates found for a reader are kept'],
  'cy.rr.f.small_city': ['7 天新动态少于多少条的城市，每批留 2 个新动态位（否则 1 个）', 'A city with fewer new posts in 7 days keeps 2 places a batch for new posts (else 1)'],
  'cy.rr.f.fresh_slots': ['“换换口味”每批几条', '“Something different” places a batch'], 'cy.rr.f.fresh_q': ['“换换口味”的质量至少', '“Something different” needs a quality of'],
  'cy.rr.f.fresh_run': ['“换换口味”同一类连着几次没点开就歇', 'Times in a row unopened before a kind rests there'], 'cy.rr.f.fresh_days': ['歇多少天', 'It rests'],
  'cy.rr.f.chase_slots': ['相关追推每批最多几条', 'Posts like one just liked, a batch at most'], 'cy.rr.f.chase_max': ['一条动态最多带出几条相似的', 'One post brings at most'],
  'cy.rr.f.chase_pass': ['带出来的连着几条没点开就停', 'It stops after this many passed over in a row'],
  'cy.rr.f.top_tags': ['最喜欢的前几个标签，每 20 条里各保证 1 条', 'Each of the reader’s top tags has one in any twenty'],
  'cy.rr.f.author_of20': ['每 20 条里同一个作者最多', 'Of one writer in any twenty'], 'cy.rr.f.tag_run': ['同一个标签最多连着', 'Of one tag in a row'],
  'cy.rr.f.video_run': ['视频最多连着', 'Videos in a row'], 'cy.rr.f.first_stores': ['前 4 条里商家动态最多', 'Stores’ posts among the first four'],

  'cy.rr.c.seen': ['看过不再推，和新动态的保底', 'Not shown again, and a new post’s first readers'],
  'cy.rr.f.seen_views': ['同一条在列表里看到几次以后不再推（点开过一次就不再推）', 'Seen this often in a list it is not recommended again (opened once: not again)'],
  'cy.rr.f.seen_days': ['多少天以后可以再推', 'It may be recommended again after'],
  'cy.rr.f.trial_views': ['每条新动态保底让多少人看到', 'Readers a new post is to have'], 'cy.rr.f.trial_hours': ['在多少小时里', 'Within'],
  'cy.rr.f.trial_widen': ['多少小时本城没凑够，能走远的到全国去试', 'Hours after which one that may travel is tried country-wide'],
  'cy.rr.f.trial_a_day': ['一个人每天前几条有保底', 'A person’s first posts of a day that have it'],

  'cy.rr.c.taste': ['兴趣怎么记、怎么用', 'How interests are kept and used'],
  'cy.rr.c.taste_h': ['读者对一条动态做一件事，就把这件事的分数记到这条动态的每个标签和关键词上，同时记进长期、最近、此刻三本账。',
    'Whatever a reader does with a post adds its points to each of the post’s tags and keywords, in three ledgers at once: long, recent and now.'],
  'cy.rr.g.acts': ['每件事记多少分', 'Points for each thing done'], 'cy.rr.g.books': ['三本账', 'The three ledgers'], 'cy.rr.g.layers': ['“对得上”怎么算', 'How fit is worked out'],
  'cy.rr.f.acts.open': ['点开', 'Opened'], 'cy.rr.f.acts.read': ['认真看', 'Read with care'], 'cy.rr.f.acts.like': ['点赞', 'Liked'], 'cy.rr.f.acts.save': ['收藏', 'Kept'],
  'cy.rr.f.acts.comment': ['评论', 'Commented'], 'cy.rr.f.acts.share': ['分享', 'Shared'], 'cy.rr.f.acts.enter': ['从动态进店', 'Went to the store from it'], 'cy.rr.f.acts.follow': ['关注作者', 'Followed its writer'],
  'cy.rr.f.acts.search': ['搜索（搜的词对应的标签）', 'Searched (the tags the words say)'], 'cy.rr.f.acts.order': ['点单（只看店的大类）', 'Ordered (the kind of store only)'],
  'cy.rr.f.acts.pick': ['自己选的兴趣', 'Picked as an interest'], 'cy.rr.f.acts.skip': ['同一类连着 3 条看到没点开', 'Three of a kind met in a row, none opened'], 'cy.rr.f.acts.dislike': ['不感兴趣', 'Not interested'],
  'cy.rr.f.books.0': ['长期那本账占多少', 'Share of the long ledger'], 'cy.rr.f.books.1': ['最近那本账占多少', 'Share of the recent ledger'], 'cy.rr.f.books.2': ['此刻那本账占多少', 'Share of “now”'],
  'cy.rr.f.long_days': ['长期：多少天减一半', 'Long: halves in'], 'cy.rr.f.recent_days': ['最近：多少天减一半', 'Recent: halves in'], 'cy.rr.f.now_minutes': ['此刻：只看最近多少分钟', '“Now”: the last'],
  'cy.rr.f.now_by.open': ['此刻：点开过算多少', '“Now”: opened counts'], 'cy.rr.f.now_by.read': ['此刻：认真看过算多少', '“Now”: read with care counts'], 'cy.rr.f.now_by.act': ['此刻：互动过算多少', '“Now”: answered counts'],
  'cy.rr.f.layers.0': ['标签这一层占多少', 'Share of the tags'], 'cy.rr.f.layers.1': ['关键词这一层占多少', 'Share of the keywords'], 'cy.rr.f.layers.2': ['“喜欢这条的人还喜欢”这一层占多少', 'Share of “what the same people liked”'],
  'cy.rr.f.tag_cap': ['最强的标签最多按全部标签之和的多少算', 'The strongest tag counts as this share of all tags at most'],
  'cy.rr.f.author_by': ['关注一个作者，亲近度加', 'Following a writer adds to closeness'], 'cy.rr.f.order_week': ['点单一周最多给一类加', 'Orders add to a kind in a week at most'],
  'cy.rr.f.kw_max': ['一个人最多记多少个关键词', 'Keywords kept of one reader'],

  'cy.rr.c.alike': ['喜欢这条的人还喜欢', 'What the same people liked'],
  'cy.rr.c.alike_h': ['两条动态被同一批人喜欢（点赞、收藏、认真看）就算相似。每小时算一次，改了这里的数下一次算才用上。',
    'Two posts liked (liked, kept, read with care) by the same people are alike. Counted every hour; a change here counts from the next run.'],
  'cy.rr.f.alike_days': ['只算最近多少天的动态', 'Posts of the last'], 'cy.rr.f.alike_common': ['至少多少人都喜欢才算', 'Liked by both: at least'],
  'cy.rr.f.alike_half': ['新顾客、互相关注或同群的人，按多少个人算', 'A new customer, or one of a circle, counts as'], 'cy.rr.f.alike_top': ['每条动态留最相似的几条', 'Kept of each post, the most alike'],
  'cy.rr.f.alike_recent': ['拿读者最近互动过的几条去比', 'The reader’s last posts held against'], 'cy.rr.f.alike_say': ['相似到多少算“相似的内容”这一路', 'Alike enough to count as that source from'],
  'cy.rr.sim_now': ['上次算：{t}，现在留着 {n} 对相似的动态', 'Last counted {t}; {n} pairs kept'], 'cy.rr.sim_never': ['还没算过', 'Not counted yet'],
  'cy.rr.sim_run': ['现在重算', 'Count now'], 'cy.rr.sim_ran': ['算好了，{n} 条动态有相似的', 'Done: {n} posts have ones alike'],

  'cy.rr.c.fixed': ['不在这里改的', 'Not changed here'],
  'cy.rr.fixed_travel': ['“能走多远”的默认对照：求推荐的只在本城并且不出城；带券、活动、拼单、接龙、约局卡片的，和商家发的，留在本城（集运商家的到全国）；其余由 AI 审核判断，没开 AI 就留在本城。单条动态可以在“查一查”里改。',
    'How far a post travels by default: one asking for a recommendation stays in its city for good; one with a coupon, offer, group order or meetup, and a store’s, stays in its city (a parcel agent’s: its country); the rest is the model’s call during review, and without it the post stays in its city. One post can be changed under “Look up”.'],
  'cy.rr.fixed_border': ['跨国和语言：哪个国家的内容出不出国、收不收国外的，在“热度规则”最下面按国家设；国外的内容只给读得懂那种语言的读者。',
    'Borders and languages: whether a country’s posts leave it or it takes posts from abroad is set per country at the foot of the heat rules; posts from abroad go only to readers who read their language.'],
  'cy.rr.fixed_far': ['每 6 条最多几条外地热门、每 5 条最多 1 条平台账号的、每 6 条最多 3 条商家的：前一个在热度规则里，后两个是固定的。',
    'Hot from elsewhere in any six is among the heat rules; one of the platform’s accounts in any five and three stores’ posts in any six are fixed.'],
  'cy.rr.log': ['修改记录', 'Changes'], 'cy.rr.log_none': ['还没有改过，用的是默认值。', 'Never changed: the defaults are in force.'],
  'cy.rr.d.fromto': ['{k}：{from} → {to}', '{k}: {from} → {to}'], 'cy.rr.d.added': ['{k}：加了 {to}', '{k}: {to} added'], 'cy.rr.d.gone': ['{k}：去掉了（原来 {from}）', '{k}: removed (was {from})'],
  'cy.rr.u.x': ['倍', '×'], 'cy.rr.u.days': ['天', 'days'], 'cy.rr.u.hours': ['小时', 'hours'], 'cy.rr.u.minutes': ['分钟', 'min'], 'cy.rr.u.km': ['公里', 'km'],
  'cy.rr.u.posts': ['条', 'posts'], 'cy.rr.u.people': ['人', 'people'], 'cy.rr.u.times': ['次', 'times'], 'cy.rr.u.pts': ['分', 'pts'], 'cy.rr.u.tags': ['个', 'tags'],
  'cy.rr.u.words': ['个', 'words'], 'cy.rr.u.of6': ['条', 'of 6'],

  'cy.ry.intro': ['选一个城市和一种读者，左边是按现在保存的规则排出来的第一页，右边是按“推荐规则”页上现在的数字（没保存的也算）排出来的。只是算给你看：不记曝光，不影响任何读者。',
    'Pick a city and a reader. On the left, the first page by the rules as saved; on the right, by the numbers now on the “For-you rules” page, saved or not. Nothing is kept: no views are counted and no reader is affected.'],
  'cy.ry.city': ['城市', 'City'], 'cy.ry.reader': ['读者', 'Reader'],
  'cy.ry.r.new': ['没有兴趣的新人', 'A newcomer with no interests'], 'cy.ry.r.tags': ['选了这几个兴趣的人', 'One who picked these interests'], 'cy.ry.r.customer': ['一个真实的账号', 'A real account'],
  'cy.ry.pick_tags': ['点选 1–12 个标签', 'Pick 1 to 12 tags'], 'cy.ry.find': ['手机号、昵称或编号', 'Phone, name or id'], 'cy.ry.find_go': ['找', 'Find'],
  'cy.ry.find_none': ['没有找到这个账号', 'No such account'], 'cy.ry.picked': ['#{id} {name}', '#{id} {name}'], 'cy.ry.unpick': ['换一个', 'Change'],
  'cy.ry.real_note': ['按真实账号试算会读这个人的兴趣，会记进管理员操作记录。', 'Trying as a real account reads that person’s interests, and is written to the admin log.'],
  'cy.ry.go': ['试算', 'Try'], 'cy.ry.going': ['正在算…', 'Working…'],
  'cy.ry.now': ['现在（已保存的规则）', 'Now (the rules as saved)'], 'cy.ry.then': ['改了以后（页面上的数字）', 'After (the numbers on the page)'],
  'cy.ry.same': ['页面上的数字和保存的一样，所以两边相同。去“推荐规则”改几个数再回来看。', 'The numbers on the page are the saved ones, so both sides are the same. Change some under “For-you rules” and come back.'],
  'cy.ry.moved': ['右边 {n} 条里有 {m} 条和左边同一位置的不一样。', 'Of the {n} on the right, {m} differ from the same place on the left.'],
  'cy.ry.found': ['找到 {n} 条候选', '{n} candidates found'], 'cy.ry.none': ['这个城市现在没有可以推荐给这位读者的动态。', 'Nothing to recommend to this reader in this city now.'],
  'cy.ry.h_post': ['动态', 'Post'], 'cy.ry.h_src': ['来源', 'Source'], 'cy.ry.h_q': ['质量', 'Quality'], 'cy.ry.h_like': ['喜欢', 'Liking'], 'cy.ry.h_fresh': ['新鲜', 'Fresh'],
  'cy.ry.h_dist': ['距离', 'Distance'], 'cy.ry.h_score': ['推荐分', 'Score'], 'cy.ry.h_rule': ['位置是怎么来的', 'Why this place'],
  'cy.ry.how': ['质量 {q} × 喜欢 {l} × 新鲜 {f} × 距离 {d}', 'quality {q} × liking {l} × fresh {f} × distance {d}'],
  'cy.ry.soon': ['快截止 ×{n}', 'ending soon ×{n}'], 'cy.ry.fit': ['对得上 {n}', 'fit {n}'], 'cy.ry.views': ['{n} 人看过', 'seen by {n}'], 'cy.ry.new': ['还在保底期', 'still getting its first readers'],
  'cy.ry.s.city': ['本城', 'The city’s own'], 'cy.ry.s.follow': ['关注的', 'Followed'], 'cy.ry.s.hot': ['外地热门', 'Hot from elsewhere'], 'cy.ry.s.country': ['本国 · 能走远', 'Country · travels'],
  'cy.ry.s.world': ['各地 · 能走远', 'World · travels'], 'cy.ry.s.trial': ['新动态保底位', 'New post’s place'], 'cy.ry.s.fresh': ['换换口味', 'Something different'],
  'cy.ry.s.like': ['相关追推', 'Like one just liked'], 'cy.ry.s.alike': ['喜欢这条的人还喜欢', 'What the same people liked'],
  'cy.ry.g.city': ['本城', 'city'], 'cy.ry.g.near': ['周边', 'nearby'], 'cy.ry.g.country': ['本国', 'country'], 'cy.ry.g.world': ['国外', 'abroad'],
  'cy.ry.u.': ['按分数', 'By its score'], 'cy.ry.u.new': ['新动态的保底位', 'Place kept for a new post'], 'cy.ry.u.follow': ['关注的固定位', 'Place of the followed'],
  'cy.ry.u.like': ['相关追推的位置', 'Place for one like a post just liked'], 'cy.ry.u.fresh': ['换换口味的位置', 'Place for something different'],
  'cy.ry.u.top': ['最喜欢的标签该出了', 'A top tag was due'], 'cy.ry.u.gave1': ['按分数（同标签 / 视频连着的规矩让了）', 'By score (runs of a tag / of videos gave way)'],
  'cy.ry.u.gave2': ['按分数（同作者、商家条数的规矩也让了）', 'By score (limits on a writer and on stores gave way too)'], 'cy.ry.u.gave3': ['按分数（只剩本城占比的规矩）', 'By score (only the city’s share held)'],
  'cy.ry.u.left': ['只剩关注的了', 'Only the followed were left'],
  'cy.ry.save_hint': ['满意的话回“推荐规则”保存。', 'If it looks right, save under “For-you rules”.'],

  'cy.rl.sub_reader': ['查一个读者', 'A reader'], 'cy.rl.sub_post': ['查一条动态', 'A post'],
  'cy.rl.reader_intro': ['看一个人的兴趣档案，和他现在打开“推荐”会看到的第一页。这是在看一个人的喜好：每次查看都会记进管理员操作记录。',
    'A person’s interests, and the first page “For you” would give them now. This looks at one person’s liking: every look is written to the admin log.'],
  'cy.rl.post_intro': ['看一条动态被打了什么标签、能走多远、谁看到了它，并且可以手动改。手动改的不会被自动重新打标签覆盖，每次改都有记录。',
    'What a post is tagged as, how far it may travel and who met it; each can be set by hand. What is set by hand is not overwritten when the post is worked out again, and every change is logged.'],
  'cy.rl.post_ph': ['动态编号，比如 1024', 'Post number, e.g. 1024'], 'cy.rl.post_go': ['查', 'Look up'], 'cy.rl.gone': ['没有这条动态', 'No such post'],
  'cy.rl.set': ['他自己的设置', 'Their own settings'], 'cy.rl.on': ['按兴趣推荐：开', 'By interests: on'], 'cy.rl.off': ['按兴趣推荐：关（下面的兴趣都不用）', 'By interests: off (nothing below is used)'],
  'cy.rl.orders_on': ['点单记录参与推荐', 'Orders count'], 'cy.rl.orders_off': ['点单记录不参与', 'Orders do not count'],
  'cy.rl.mix.local': ['多看本地', 'More local'], 'cy.rl.mix.even': ['本地和各地均衡', 'Even'], 'cy.rl.mix.wide': ['多看各地', 'More from everywhere'],
  'cy.rl.form.video': ['偏爱视频', 'Prefers video'], 'cy.rl.form.picture': ['偏爱图文', 'Prefers pictures'],
  'cy.rl.asked': ['{t} 选过兴趣', 'Picked interests {t}'], 'cy.rl.not_asked': ['还没选过兴趣', 'Never picked interests'], 'cy.rl.reset': ['{t} 清空过', 'Cleared {t}'],
  'cy.rl.tags': ['兴趣标签', 'Interest tags'], 'cy.rl.words': ['关键词（最强的 {n} 个）', 'Keywords (the {n} strongest)'],
  'cy.rl.h_name': ['名字', 'Name'], 'cy.rl.h_strength': ['强度', 'Strength'], 'cy.rl.h_long': ['长期', 'Long'], 'cy.rl.h_recent': ['最近', 'Recent'], 'cy.rl.h_now': ['此刻', 'Now'],
  'cy.rl.picked': ['自己选的', 'picked'], 'cy.rl.muted': ['少看', 'see less'], 'cy.rl.rest': ['换换口味里歇着', 'resting'],
  'cy.rl.none_taste': ['还没有记到任何兴趣。', 'Nothing is kept of their interests yet.'],
  'cy.rl.close': ['亲近的作者和店', 'Writers and stores they are close to'], 'cy.rl.close_none': ['还没有。', 'None yet.'],
  'cy.rl.quiet': ['不看的作者', 'Writers they do not want'], 'cy.rl.no': ['最近的“不感兴趣”', 'Their last “not interested”'],
  'cy.rl.no.post': ['这条', 'this post'], 'cy.rl.no.author': ['不看这位作者', 'its writer'], 'cy.rl.no.tag': ['少看这类：{tag}', 'less of: {tag}'],
  'cy.rl.kind.c': ['个人', 'person'], 'cy.rl.kind.b': ['店铺', 'store'],
  'cy.rl.page': ['他现在打开“推荐”的第一页 · {city}', 'Their first page of “For you” now · {city}'], 'cy.rl.page_none': ['他还没看过任何城市的广场，选一个城市再看。', 'They have not read any city yet; pick one to see.'],
  'cy.rl.p.status': ['状态', 'State'], 'cy.rl.p.in': ['在广场里', 'In the plaza'], 'cy.rl.p.out': ['不在广场里（{s}）', 'Not in the plaza ({s})'],
  'cy.rl.p.st_out': ['已发布，没有放进广场', 'published, not put in the plaza'], 'cy.rl.p.st_part': ['已发布，不是对所有人公开的', 'published, but not for everyone'],
  'cy.rl.p.about': ['它是什么内容', 'What it is about'], 'cy.rl.p.tags': ['标签', 'Tags'], 'cy.rl.p.words': ['关键词', 'Keywords'], 'cy.rl.p.travel': ['能走多远', 'How far it travels'],
  'cy.rl.p.life': ['时效', 'Stays useful'], 'cy.rl.p.score': ['内容分', 'Content score'], 'cy.rl.p.quality': ['推荐里的质量', 'Quality in “For you”'],
  'cy.rl.by.rule': ['规则定的', 'by rule'], 'cy.rl.by.ai': ['AI 定的', 'by the model'], 'cy.rl.by.admin': ['平台改的', 'set by hand'], 'cy.rl.by.author': ['作者选的', 'the writer’s choice'],
  'cy.rl.tr.local': ['只在本城', 'Its city'], 'cy.rl.tr.local_only': ['只给附近的人看（不出城）', 'Kept near (never leaves)'], 'cy.rl.tr.country': ['全国都有用', 'The whole country'], 'cy.rl.tr.any': ['各地都有用', 'Anywhere'],
  'cy.rl.none_tags': ['还没有标签', 'No tags yet'], 'cy.rl.change': ['改', 'Change'], 'cy.rl.auto': ['交还自动判断', 'Back to automatic'],
  'cy.rl.pick3': ['点选 1–3 个，先选的更重', 'Pick 1 to 3; the first counts most'], 'cy.rl.save': ['保存', 'Save'], 'cy.rl.cancel': ['取消', 'Cancel'],
  'cy.rl.saved': ['改好了', 'Changed'], 'cy.rl.e_author': ['作者选了“只给附近的人看”，平台不能替他放出去。', 'Its writer keeps it near; the platform cannot send it further.'],
  'cy.rl.off_on': ['不进推荐：平台设了，这条不会出现在任何人的“推荐”和“更多推荐”里（附近、热门、作者主页、关注里照常）。', 'Kept out: it is in nobody’s “For you” or “More like this” (nearby, hot, its writer’s page and follows as before).'],
  'cy.rl.off_off': ['会进推荐', 'May be recommended'], 'cy.rl.off_do': ['不进推荐', 'Keep it out'], 'cy.rl.off_undo': ['放回推荐', 'Let it in again'],
  'cy.rl.trial': ['新动态保底', 'First readers'], 'cy.rl.trial_on': ['还在保底期：{n} / {want} 人看到，到 {t} 为止', 'Still getting them: {n} of {want}, until {t}'],
  'cy.rl.trial_done': ['保底期结束时 {n} / {want} 人看到', '{n} of {want} when its first day ended'], 'cy.rl.trial_none': ['没有保底期，或者已经过了', 'None, or over'],
  'cy.rl.heat': ['热度', 'Heat'], 'cy.rl.heat_line': ['热度 {heat} · 第 {tier} 档 · 质量系数 {q} · {people} 人互动', 'Heat {heat} · tier {tier} · quality {q} · {people} answered'],
  'cy.rl.heat_more': ['热度明细和手动推远在“热门动态”', 'Heat in full and pushing by hand: “Hot posts”'],
  'cy.rl.rings': ['各个范围多少人看到、反应怎么样', 'Who met it, by distance, and what they made of it'],
  'cy.rl.r.city': ['本城', 'Its city'], 'cy.rl.r.near': ['周边', 'Nearby'], 'cy.rl.r.country': ['本国其他地方', 'Rest of the country'], 'cy.rl.r.world': ['国外', 'Abroad'],
  'cy.rl.r_views': ['看到的人', 'Met it'], 'cy.rl.r_q': ['和同类比（1.00 = 平均）', 'Against its kind (1.00 = average)'],
  'cy.rl.fans': ['“推荐”把它给了什么兴趣的人', 'Whom “For you” showed it to'], 'cy.rl.fans_n': ['{n} 个登录的读者在“推荐”里看到', '{n} signed-in readers met it in “For you”'],
  'cy.rl.fans_none': ['还没有人在“推荐”里看到它。', 'Nobody has met it in “For you” yet.'], 'cy.rl.fans_blank': ['还没有兴趣的人', 'No interests known'],
  'cy.rl.fan_tag': ['最喜欢“{tag}”的', 'Mostly into “{tag}”'], 'cy.rl.no_count': ['{n} 人说了不感兴趣', '{n} said “not interested”'], 'cy.rl.alike': ['{n} 条相似的动态', '{n} posts alike'],
  'cy.rl.via': ['怎么到读者面前的', 'How it reached them'],
})

// The platform's side of the plaza's recommendations
// (docs/PLAZA_RECO_DESIGN.md §12.6): the interest tags and the keywords.
// Texts are [zh, en].
import { get, post, put } from '../../../api'
import { extend } from '../../../i18n'
import { qs } from '../util'

export interface RecoTag {
  id: number; code: string; group: string; life: 'fast' | 'normal' | 'ever'; sort: number
  names: Record<string, string>; words: string[]; off: boolean; merged_into?: number; posts: number
}
export interface RecoTagsPage {
  groups: string[]; tags: RecoTag[]
  posts: number; tagged: number; by_model: number; waiting: number; keywords: number
}
export interface RecoTagIn { code?: string; group: string; life: string; sort: number; names: Record<string, string>; words: string[]; off: boolean }
export interface RecoKeyword { id: number; word: string; shown: string; off: boolean; into?: string; posts: number; posts_30: number }
export interface RecoKeywordList { items: RecoKeyword[]; total: number; page: number; size: number }

export const RECO_LIVES = ['fast', 'normal', 'ever'] as const
// the app's languages by their own names, Chinese first
export const RECO_LANGS: [string, string][] = [
  ['zh', '中文'], ['zh-Hant', '繁體中文'], ['en', 'English'], ['th', 'ไทย'], ['vi', 'Tiếng Việt'], ['fr', 'Français'],
  ['ar', 'العربية'], ['es', 'Español'], ['ru', 'Русский'], ['ja', '日本語'], ['my', 'မြန်မာ'], ['km', 'ខ្មែរ'],
]
// the words of a tag as typed: one a line, or parted by commas
export const wordsOf = (s: string) => [...new Set(s.split(/[\n,，、;；]+/).map(x => x.trim()).filter(Boolean))]

const A = '/admin/community/reco'
export const recoTags = () => get<RecoTagsPage>(`${A}/tags`)
export const saveRecoTag = (id: number, t: RecoTagIn) => id ? put<RecoTag>(`${A}/tags/${id}`, t) : post<RecoTag>(`${A}/tags`, t)
export const mergeRecoTag = (id: number, into: number) => post(`${A}/tags/${id}/merge`, { into })
export const runRecoTags = () => post<{ tagged: number }>(`${A}/tags/run`, {})
export const recoKeywords = (q: string, state: string, page: number) => get<RecoKeywordList>(`${A}/keywords${qs({ q, state, page })}`)
export const setRecoKeyword = (id: number, off: boolean) => put(`${A}/keywords/${id}`, { off })
export const mergeRecoKeyword = (id: number, into: number) => post(`${A}/keywords/${id}/merge`, { into })

extend({
  'cy.rt.tab_tags': ['标签', 'Tags'], 'cy.rt.tab_kw': ['关键词', 'Keywords'],
  'cy.rt.intro': ['每条动态发布时自动打 1–3 个兴趣标签，“推荐”按它们找喜欢这类内容的人。作者和读者都看不到标签。不设健康、宗教、政治、性取向、收入债务这些敏感的标签。',
    'Each post gets one to three interest tags when it is published; "For you" uses them to find the readers who like such content. Neither writers nor readers see the tags. There are no tags for health, religion, politics, orientation, income or debt.'],
  'cy.rt.sum': ['最近 30 天发出 {posts} 条动态：{tagged} 条有标签，其中 {ai} 条是 AI 审核时判断的，其余按规则；{waiting} 条还没算。',
    '{posts} posts in the last 30 days: {tagged} tagged, {ai} of them by the model during review and the rest by rule; {waiting} not worked out yet.'],
  'cy.rt.ai_off_hint': ['AI 审核没开的时候按规则打：话题、店铺的大类，和下面每个标签的关键词。', 'While AI review is off, tags come from the rules: the topic, the kind of store, and each tag\'s words below.'],
  'cy.rt.run': ['现在补算', 'Work them out now'], 'cy.rt.ran': ['补算了 {n} 条', '{n} worked out'],
  'cy.rt.add': ['新增标签', 'Add a tag'], 'cy.rt.edit': ['编辑', 'Edit'], 'cy.rt.merge': ['合并到…', 'Merge into…'],
  'cy.rt.h_tag': ['标签', 'Tag'], 'cy.rt.h_life': ['时效', 'Stays useful'], 'cy.rt.h_words': ['关键词（规则用）', 'Words (for the rules)'],
  'cy.rt.h_posts': ['最近 30 天动态', 'Posts, 30 days'], 'cy.rt.h_state': ['状态', 'State'],
  'cy.rt.on': ['在用', 'In use'], 'cy.rt.off': ['已停用', 'Off'], 'cy.rt.merged': ['已合并到 {name}', 'Merged into {name}'],
  'cy.rt.g.food': ['吃喝', 'Food & drink'], 'cy.rt.g.shop': ['买东西', 'Shopping'], 'cy.rt.g.life': ['海外生活', 'Life abroad'],
  'cy.rt.g.work': ['工作和生意', 'Work & business'], 'cy.rt.g.family': ['家庭', 'Family'], 'cy.rt.g.fun': ['玩', 'Fun'],
  'cy.rt.g.people': ['人和事', 'People & stories'], 'cy.rt.g.help': ['互助', 'Helping out'],
  'cy.rt.life.fast': ['很快过期', 'Days'], 'cy.rt.life.normal': ['一般', 'Normal'], 'cy.rt.life.ever': ['一直有用', 'Months'],
  'cy.rt.f_title_new': ['新增标签', 'New tag'], 'cy.rt.f_title': ['编辑标签', 'Edit tag'],
  'cy.rt.f_code': ['代码', 'Code'], 'cy.rt.f_code_hint': ['小写字母、数字和下划线，2–24 位，建了以后不能改。', 'Small letters, digits and _, 2 to 24; it cannot be changed later.'],
  'cy.rt.f_group': ['分组', 'Group'], 'cy.rt.f_life': ['这类内容多久过期', 'How long such posts stay useful'],
  'cy.rt.f_life_hint': ['很快过期：优惠、求助，几天后不再推荐；一直有用：做法、攻略，能推荐几个月。', 'Days: offers and requests, not recommended after a few days. Months: recipes and guides.'],
  'cy.rt.f_sort': ['排序', 'Order'], 'cy.rt.f_names': ['名字', 'Names'], 'cy.rt.f_names_hint': ['中文必填，其他语言不填就显示中文。', 'Chinese is required; a language left empty shows the Chinese name.'],
  'cy.rt.f_words': ['关键词', 'Words'], 'cy.rt.f_words_hint': ['一行一个或用逗号隔开，每个 2–20 个字，最多 40 个。AI 审核没开时，正文里出现这些词就打这个标签。',
    'One a line or parted by commas, 2 to 20 characters each, 40 at most. While AI review is off, a post whose text has one of them gets this tag.'],
  'cy.rt.f_off': ['停用（已经打上的动态不变，新动态不再打这个标签）', 'Off (posts that have it keep it; new posts do not get it)'],
  'cy.rt.save': ['保存', 'Save'], 'cy.rt.cancel': ['取消', 'Cancel'], 'cy.rt.saved': ['已保存', 'Saved'],
  'cy.rt.m_title': ['把“{name}”合并到', 'Merge "{name}" into'],
  'cy.rt.m_hint': ['合并以后：带这个标签的 {n} 条动态改成新标签，它的关键词也并过去，这个标签永久停用。不能撤销。',
    'After merging, the {n} posts with this tag carry the other one, its words go there too, and this tag is off for good. This cannot be undone.'],
  'cy.rt.m_pick': ['选一个在用的标签', 'Pick a tag in use'], 'cy.rt.m_go': ['合并', 'Merge'],
  'cy.rt.e_taken': ['这个代码已经有标签在用了', 'A tag has this code already'], 'cy.rt.e_gone': ['找不到这个标签或关键词，请刷新', 'No such tag or keyword; reload the page'],
  'cy.rt.e_merge': ['不能合并到自己，也不能合并到已经停用的', 'It cannot be merged into itself or into one that is off'],

  'cy.rk.intro': ['关键词比标签细一层（“重庆火锅”“9G 签证”），AI 审核时从正文里提，自动长出来，不用一个个加。同一个意思的可以合并，不合适的停用（停用后从动态上拿掉，以后也不会再长出来）。',
    'Keywords are finer than tags ("重庆火锅", "9G 签证"). The model finds them in posts during review, so the list grows by itself. Merge the ones that mean the same; switch off the ones that do not belong (they come off the posts and are not found again).'],
  'cy.rk.search': ['搜关键词', 'Search keywords'], 'cy.rk.s_on': ['在用', 'In use'], 'cy.rk.s_off': ['已停用', 'Off'], 'cy.rk.s_all': ['全部', 'All'],
  'cy.rk.h_word': ['关键词', 'Keyword'], 'cy.rk.h_key': ['归一后的写法', 'Kept as'], 'cy.rk.h_posts': ['动态数', 'Posts'], 'cy.rk.h_30': ['最近 30 天', '30 days'],
  'cy.rk.none': ['还没有关键词。打开 AI 审核以后，新动态会自动带上关键词。', 'No keywords yet. With AI review on, new posts bring them.'],
  'cy.rk.none_q': ['没有找到', 'Nothing found'],
  'cy.rk.turn_off': ['停用', 'Switch off'], 'cy.rk.turn_on': ['恢复', 'Switch on'], 'cy.rk.merge': ['合并到…', 'Merge into…'],
  'cy.rk.off_confirm': ['停用“{word}”？带这个词的 {n} 条动态会去掉它，以后也不再收这个词。', 'Switch off "{word}"? The {n} posts with it lose it, and it is not found again.'],
  'cy.rk.into': ['已合并到 {word}', 'Merged into {word}'],
  'cy.rk.m_title': ['把“{word}”合并到', 'Merge "{word}" into'], 'cy.rk.m_ph': ['输入要并入的关键词', 'Type the keyword to merge into'],
  'cy.rk.m_hint': ['合并以后，带“{word}”的动态改成新的词，以后再出现“{word}”也记成新的词。不能撤销。',
    'After merging, posts with "{word}" carry the other word, and "{word}" found later is kept as the other. This cannot be undone.'],
  'cy.rk.total': ['共 {n} 个', '{n} in all'],
})

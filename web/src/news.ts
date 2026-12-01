// 河马新闻 (docs/NEWS_DESIGN.md §5): what the news pages read and send, and
// their texts. Texts are [zh, en]; the other languages are in locales/.
// The prefix is nw.
import { del, get, post, put } from './api'
import { extend, intlTag, locale, t } from './i18n'
import { mall } from './mall'
import { plaza } from './plaza'
import type { CardView } from './cards'
import type { PostFace } from './posts'

export interface NewsCard {
  id: number; kind: 'report' | 'brief' | 'repost' | 'link'; title: string; dek?: string; section: string; section_code: string; alert?: boolean
  scope: 'global' | 'country' | 'city'; country?: string; city?: string; pic?: string; cover?: string; at: string
  comments: number; likes: number; unconfirmed?: boolean; pinned?: boolean; weight: string; gone?: boolean
  // a link's original, opened in a new window; a link's or a licensed copy's source (§4.1)
  link?: string; source?: string
}
export interface NewsTopicRef { slug: string; name: string; intro?: string; cover?: NewsCover; pic?: string; articles: number }
export interface NewsSectionTab { code: string; name: string; alert?: boolean }
export interface NewsHome {
  on: boolean; country: string; plaza_id: number; city?: string; sections: NewsSectionTab[]
  top?: NewsCard; flash: NewsCard[]; topics: NewsTopicRef[]; items: NewsCard[]; more: boolean
}
// a list of a country, a section, a city, a topic (§7.1)
export interface NewsList {
  kind: 'country' | 'section' | 'city' | 'topic' | 'global'; country?: string; section?: NewsSectionTab; city?: string; city_slug?: string
  plaza_id?: number; topic?: NewsTopicRef; items: NewsCard[]; more: boolean; total: number
}
export interface NewsTranslation { lang: string; title: string; dek: string; body: NewsBlock[]; impact: string[] }
export interface NewsBlock { t: 'p' | 'h' | 'ul' | 'quote' | 'img' | 'store'; x?: string; by?: string; items?: string[]; url?: string; w?: number; h?: number; credit?: string; id?: number; store?: CardView }
export interface NewsCover { url: string; w: number; h: number; small?: string; credit_kind: string; credit?: string }
export interface NewsSource { source_id?: number; name: string; url: string; title?: string; lang?: string; use: 'ref' | 'quote' | 'image' }
export interface NewsByline { name: string; slug?: string; avatar?: string; bio?: string }
export interface NewsCommentState { mode: 'open' | 'review' | 'off'; open: boolean; until?: string }
export interface NewsView {
  id: number; kind: string; lang: string; title: string; dek: string; body: NewsBlock[]; impact: string[]; cover?: NewsCover
  section: NewsSectionTab; scope: string; country?: string; city?: string; city_slug?: string; unconfirmed?: boolean
  author: NewsByline; publisher: string; published_at: string; modified_at?: string; sources: NewsSource[]
  corrections: { note: string; at: string }[]; used_ai?: boolean
  likes: number; comments: number; saves: number; shares: number; liked: boolean; saved: boolean
  comment: NewsCommentState; related: NewsCard[]
  link_url?: string; repost?: NewsSource; topic?: NewsTopicRef; can_translate?: boolean; hant?: boolean
}
export interface NewsComment {
  id: number; parent_id?: number; author: Omit<PostFace, 'kind'> & { kind: 'customer' | 'editor' }; reply_to?: string; body: string; lang: string
  status: string; picked?: boolean; likes: number; liked?: boolean; at: string; mine?: boolean; replies?: NewsComment[]; reply_count?: number
}
export interface NewsComments { comment: NewsCommentState; count: number; picked: NewsComment[]; items: NewsComment[]; more: boolean }
export interface MyNewsComment { id: number; news_id: number; news_title: string; news_gone?: boolean; body: string; status: string; likes: number; replies: number; picked?: boolean; at: string }
export interface NewsAuthor { author: NewsByline; items: NewsCard[]; more: boolean }

// ---- the API ----
const lang = () => `lang=${encodeURIComponent(locale.value)}`
// where the reader is: the plaza's city, else the mall's country
export function newsWhere(): string {
  const cc = mall.loc?.region?.country_code || ''
  return `plaza=${plaza.city || 0}&cc=${encodeURIComponent(cc)}`
}
export const newsHome = (q: { section: string; kind?: string; q: string; offset: number }, plazaID = plaza.city) =>
  get<NewsHome>(`/news/home?plaza=${plazaID || 0}&cc=${encodeURIComponent(mall.loc?.region?.country_code || '')}&section=${encodeURIComponent(q.section)}`
    + `&kind=${q.kind ?? ''}&q=${encodeURIComponent(q.q)}&offset=${q.offset}&${lang()}`)
export const newsOn = (cc: string) => get<{ on: boolean }>(`/news/on?cc=${encodeURIComponent(cc)}`).then(r => r.on)
export const newsDetail = (id: number) => get<NewsView>(`/news/${id}?${newsWhere()}&${lang()}`)
export const newsComments = (id: number, sort: 'hot' | 'new', offset = 0) => get<NewsComments>(`/news/${id}/comments?sort=${sort}&offset=${offset}&${lang()}`)
export const newsReplies = (commentID: number) => get<{ replies: NewsComment[] }>(`/news-comments/${commentID}/replies?${lang()}`).then(r => r.replies)
export const addNewsComment = (id: number, body: string, replyTo = 0, anyway = false) =>
  post<{ id: number; status: string }>(`/news/${id}/comments`, { body, reply_to: replyTo, anyway, lang: locale.value })
export const deleteMyNewsComment = (id: number) => del(`/customer/news-comments/${id}`)
export const likeNewsComment = (id: number, on: boolean) => put<{ likes: number; liked: boolean }>(`/news-comments/${id}/like`, { on })
export const likeNews = (id: number, on: boolean) => put<{ likes: number; liked: boolean }>(`/news/${id}/like`, { on })
export const saveNews = (id: number, on: boolean) => put<{ saves: number; saved: boolean }>(`/news/${id}/save`, { on })
export const viewedNews = (id: number) => post(`/news/${id}/view`, {})
export const sharedNews = (id: number, way: 'link' | 'system' | 'card') => post(`/news/${id}/share`, { way })
export const myNewsSaves = (offset = 0) => get<{ items: NewsCard[]; more: boolean }>(`/customer/news/saves?offset=${offset}&${lang()}`)
export const myNewsComments = (offset = 0) => get<{ items: MyNewsComment[]; more: boolean }>(`/customer/news/comments?offset=${offset}`)
export const newsAuthor = (slug: string, offset = 0) => get<NewsAuthor>(`/news/author/${encodeURIComponent(slug)}?offset=${offset}&${lang()}`)
export const newsList = (q: { place?: string; sub?: string; topic?: string }, offset = 0) =>
  get<NewsList>(`/news/list?place=${encodeURIComponent(q.place ?? '')}&sub=${encodeURIComponent(q.sub ?? '')}&topic=${encodeURIComponent(q.topic ?? '')}&offset=${offset}&${lang()}`)
export const translateNews = (id: number) => post<NewsTranslation>(`/news/${id}/translate`, { lang: locale.value })
export const COMPLAINT_REASONS = ['copyright', 'privacy', 'false', 'other'] as const
export const complainNews = (id: number, c: { reason: string; body: string; email: string; website: string }) => post(`/news/${id}/complaints`, c)
export const newsTextPage = (which: 'about' | 'policy') => get<{ title: string; lines: string[] }>(`/news/pages/${which}?${lang()}`)

// ---- what the pages show ----
export const newsPath = (id: number) => `/news/${id}`

// newsTime: "18:30" today, "12月1日 18:30" this year, the date before
export function newsTime(iso: string, now = new Date()): string {
  const d = new Date(iso)
  const tag = intlTag()
  const clock = d.toLocaleTimeString(tag, { hour: '2-digit', minute: '2-digit' })
  if (d.toDateString() === now.toDateString()) return clock
  const opts: Intl.DateTimeFormatOptions = d.getFullYear() === now.getFullYear() ? { month: 'short', day: 'numeric' } : { year: 'numeric', month: 'short', day: 'numeric' }
  return `${d.toLocaleDateString(tag, opts)} ${clock}`
}

// newsAgo: "刚刚", "5 分钟前", "3 小时前", then the date
export function newsAgo(iso: string, now = Date.now()): string {
  const min = Math.floor((now - new Date(iso).getTime()) / 60000)
  if (min < 1) return t('nw.just_now')
  if (min < 60) return t('nw.mins_ago', { n: min })
  if (min < 24 * 60) return t('nw.hours_ago', { n: Math.floor(min / 60) })
  return newsTime(iso)
}

// the titles the reader opened before turn grey (only on this phone, §5.2)
const SEEN = 'news-seen'
export function seenNews(): Set<number> {
  try { return new Set(JSON.parse(localStorage.getItem(SEEN) || '[]') as number[]) } catch { return new Set() }
}
export function markSeen(id: number) {
  try {
    const s = [...seenNews()].filter(x => x !== id).slice(-299)
    localStorage.setItem(SEEN, JSON.stringify([...s, id]))
  } catch { /* a private window */ }
}

// the size of the text, kept on this phone (§5.3)
export const NEWS_SIZES = [15, 17, 19, 21] as const
export function newsSize(): number {
  try { const n = Number(localStorage.getItem('news-size')); return NEWS_SIZES.includes(n as never) ? n : 17 } catch { return 17 }
}
export function setNewsSize(n: number) { try { localStorage.setItem('news-size', String(n)) } catch { /* a private window */ } }

export function newsError(e: unknown): string {
  const code = (e as { code?: string })?.code ?? ''
  if (code === 'NEWS_GONE') return t('nw.gone')
  if (code === 'NEWS_NOT_FOUND' || code === 'NOT_FOUND') return t('nw.not_found')
  if (code === 'COMMENTS_CLOSED') return t('nw.c_closed')
  if (code === 'PHONE_NOT_VERIFIED') return t('nw.login')
  if (code === 'COMPLAINT_LIMIT') return t('nw.cp_limit')
  if (code === 'TRANSLATE_OFF' || code === 'TRANSLATE_FAILED') return t('nw.tr_failed')
  return (e as Error)?.message || String(e)
}

extend({
  'nw.nav': ['新闻', 'News'],
  'nw.title': ['河马新闻', 'Hippo News'],
  'nw.search_ph': ['搜新闻', 'Search news'],
  'nw.mine': ['我的新闻', 'My news'],
  'nw.rec': ['推荐', 'For you'],
  'nw.flash': ['快讯', 'Briefs'],
  'nw.flash_more': ['更多快讯', 'More briefs'],
  'nw.top': ['头条', 'Top story'],
  'nw.pinned': ['置顶', 'Pinned'],
  'nw.alert': ['提醒', 'Alert'],
  'nw.unconfirmed': ['（待证实）', ' (unconfirmed)'],
  'nw.none': ['这里还没有新闻', 'No news here yet'],
  'nw.none_q': ['没有找到相关新闻', 'No news found'],
  'nw.off': ['这个国家还没开通新闻', 'News is not available in this country yet'],
  'nw.end': ['没有更多了', 'That’s all'],
  'nw.comments_n': ['{n} 评论', '{n} comments'],
  'nw.just_now': ['刚刚', 'Just now'],
  'nw.mins_ago': ['{n} 分钟前', '{n} min ago'],
  'nw.hours_ago': ['{n} 小时前', '{n} h ago'],
  'nw.login': ['登录后才能这样做', 'Sign in to do this'],
  // a news
  'nw.share': ['转发', 'Share'],
  'nw.useful': ['有用', 'Useful'],
  'nw.save': ['收藏', 'Save'],
  'nw.saved': ['已收藏', 'Saved'],
  'nw.impact': ['对你有什么影响', 'What it means for you'],
  'nw.sources': ['信息来源', 'Sources'],
  'nw.corrections': ['更正记录', 'Corrections'],
  'nw.updated': ['{time} 更新', 'Updated {time}'],
  'nw.photo': ['图：{credit}', 'Photo: {credit}'],
  'nw.note': ['本文由河马新闻编辑参考以上来源编写。', 'Written by Hippo News editors from the sources above.'],
  'nw.note_ai': ['本文由河马新闻编辑参考以上来源编写，AI 辅助翻译和整理。', 'Written by Hippo News editors from the sources above, with AI help in translating and organizing.'],
  'nw.related': ['相关新闻', 'Related news'],
  'nw.policy': ['编辑方针', 'Editorial policy'],
  'nw.about': ['关于河马新闻', 'About Hippo News'],
  'nw.size': ['字号', 'Text size'],
  'nw.copy_link': ['复制链接', 'Copy link'],
  'nw.copied': ['链接已复制', 'Link copied'],
  'nw.gone': ['这篇新闻已下架', 'This news was taken down'],
  'nw.not_found': ['没有这篇新闻', 'No such news'],
  'nw.visit': ['进店看看', 'Visit'],
  'nw.editor_page': ['河马新闻编辑', 'Hippo News editor'],
  'nw.author_works': ['写的新闻', 'Stories'],
  // comments
  'nw.c_title': ['评论 {n}', 'Comments {n}'],
  'nw.c_picked': ['编辑精选', 'Editors’ picks'],
  'nw.c_pick': ['精选', 'Pick'],
  'nw.c_hot': ['热门', 'Top'],
  'nw.c_new': ['最新', 'Newest'],
  'nw.c_ph': ['写评论…', 'Write a comment…'],
  'nw.c_reply_ph': ['回复 {name}…', 'Reply to {name}…'],
  'nw.c_review': ['这篇新闻的评论审核后显示', 'Comments on this news show after review'],
  'nw.c_off': ['这篇新闻不开放评论', 'Comments are off for this news'],
  'nw.c_closed': ['评论已关闭', 'Comments are closed'],
  'nw.c_pending': ['审核中，只有你看得到', 'Under review. Only you can see it'],
  'nw.c_none': ['还没有评论，说说你的看法', 'No comments yet. Say what you think'],
  'nw.c_replies': ['展开 {n} 条回复', 'Show {n} replies'],
  'nw.c_send': ['发送', 'Send'],
  'nw.c_sent_review': ['已提交，审核后显示', 'Sent. It shows after review'],
  'nw.c_delete': ['删除', 'Delete'],
  'nw.c_delete_ask': ['删除这条评论？', 'Delete this comment?'],
  'nw.c_more': ['更多评论', 'More comments'],
  // forwarding
  'nw.s_title': ['转发到', 'Share to'],
  'nw.s_in': ['站内', 'In the app'],
  'nw.s_out': ['站外', 'Other apps'],
  'nw.s_plaza': ['发到广场', 'Post to plaza'],
  'nw.s_system': ['更多应用', 'More apps'],
  'nw.s_card': ['河马新闻：{title}', 'Hippo News: {title}'],
  // my news
  'nw.my_sub': ['你收藏的新闻和你的评论', 'News you saved and your comments'],
  'nw.my_saves': ['收藏', 'Saved'],
  'nw.my_comments': ['我的评论', 'My comments'],
  'nw.my_none_saves': ['还没有收藏的新闻', 'No saved news yet'],
  'nw.my_none_comments': ['还没有评论过新闻', 'You have not commented on news yet'],
  'nw.st_published': ['显示中', 'Showing'],
  'nw.st_pending': ['审核中', 'Under review'],
  'nw.st_checking': ['审核中', 'Under review'],
  'nw.st_folded': ['被折叠', 'Folded'],
  'nw.st_removed': ['已删除', 'Removed'],
  'nw.gone_tag': ['已下架', 'Taken down'],
  'nw.likes_n': ['{n} 赞', '{n} likes'],
  'nw.replies_n': ['{n} 回复', '{n} replies'],
  // the second batch: links, licensed copies, topics, lists, translation, complaints
  'nw.link': ['外链', 'Link'],
  'nw.link_note': ['原文在 {source} 的网站，点了会离开河马', 'The story is on {source}’s site: you will leave Hippo'],
  'nw.open_original': ['查看原文', 'Read the original'],
  'nw.repost': ['转载自 {source}，已获授权', 'Republished from {source} with permission'],
  'nw.topics': ['专题', 'Topics'],
  'nw.topic_n': ['{n} 篇', '{n} stories'],
  'nw.in_topic': ['专题：{name}', 'Topic: {name}'],
  'nw.list_title': ['{name}新闻', '{name} news'],
  'nw.place_sec': ['{place}{section}', '{place} {section}'],
  'nw.all_news': ['全部新闻', 'All news'],
  'nw.translate': ['查看翻译', 'See translation'],
  'nw.translating': ['翻译中…', 'Translating…'],
  'nw.show_original': ['看原文', 'Show the original'],
  'nw.machine': ['机器翻译，仅供参考', 'Machine translation, for reference only'],
  'nw.tr_failed': ['现在翻译不了，稍后再试', 'Translation is not available now: try again later'],
  'nw.complain': ['投诉', 'Report a problem'],
  'nw.cp_title': ['投诉这篇新闻', 'Report a problem with this news'],
  'nw.cp_reason': ['什么问题', 'What is wrong'],
  'nw.cp_r_copyright': ['侵犯版权', 'Copyright'],
  'nw.cp_r_privacy': ['侵犯隐私', 'Privacy'],
  'nw.cp_r_false': ['内容不实', 'Not true'],
  'nw.cp_r_other': ['其他', 'Something else'],
  'nw.cp_body': ['说明：具体哪里有问题，有证明的附上链接', 'Details: what exactly is wrong, with links to any proof'],
  'nw.cp_email': ['你的邮箱（处理结果发到这里）', 'Your email (we answer here)'],
  'nw.cp_send': ['提交', 'Send'],
  'nw.cp_sent': ['已收到，我们会在 2 个工作日内处理并回复你', 'Received. We handle it within 2 working days and write back'],
  'nw.cp_limit': ['提交太频繁了，一小时后再试', 'Too many reports from here: try again in an hour'],
})

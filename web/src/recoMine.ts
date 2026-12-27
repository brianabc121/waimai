// What a reader can do about what "推荐" shows them (docs/PLAZA_RECO_DESIGN.md
// §10.2–§10.5): the line on a card that says why it is there, "不感兴趣" in
// its three kinds with taking it back, "为什么推荐这条", being asked once
// what they like, and the page "推荐设置" (views/me/MeReco.vue, whose own
// texts are in views/me/recoStrings.ts).
import { reactive } from 'vue'
import { del, get, post, put } from './api'
import { extend, t } from './i18n'
import { here } from './plaza'
import type { FeedPost, PostFace } from './posts'

export interface RecoTagName { id: number; name: string; group?: string }
export interface RecoMineTag { id: number; name: string; w: number; picked?: boolean; new?: boolean; words?: { id: number; word: string }[]; days?: number }
export type RecoMix = 'local' | 'even' | 'wide'
export interface RecoMine {
  on: boolean; orders: boolean; mix: RecoMix; asked: boolean
  tags: RecoMineTag[]; muted: RecoMineTag[]; quiet: { id: number; face: PostFace }[]
  // all: every tag there is, for "+ 添加"; picks: those offered the first time
  all: RecoTagName[]; picks: number[]
}
export interface WhyLine { k: string; tag?: string; word?: string; city?: string; n?: number; pct?: number; km?: number }
// tag: the kind "少看这类内容" would be said of; said: what the reader said of it before
export interface PostWhy { reasons: WhyLine[]; tag?: RecoTagName; said?: FeedbackKind; on: boolean }
export type FeedbackKind = 'post' | 'author' | 'tag'

export const recoMine = () => get<RecoMine>('/customer/reco')
export const saveRecoMine = (v: Partial<Pick<RecoMine, 'on' | 'orders' | 'mix'>>) => put<RecoMine>('/customer/reco', v)
export const recoPick = (ids: number[]) => post<RecoMine>('/customer/reco/tags', { ids })
export const recoDrop = (kind: 'tag' | 'kw', id: number) => del<RecoMine>(`/customer/reco/${kind === 'tag' ? 'tags' : 'words'}/${id}`)
export const recoUnmute = (id: number) => del<RecoMine>(`/customer/reco/muted/${id}`)
export const recoUnquiet = (id: number) => del<RecoMine>(`/customer/reco/quiet/${id}`)
export const recoClear = () => post<RecoMine>('/customer/reco/clear')
// tag: the kind "少看这类内容" is said of, as PostWhy named it
export const postFeedback = (id: number, kind: FeedbackKind, tag = 0) => post(`/customer/posts/${id}/feedback`, { kind, tag })
export const postFeedbackOff = (id: number) => del(`/customer/posts/${id}/feedback`)
export function postWhy(id: number, plaza: number) {
  const p = new URLSearchParams({ plaza: String(plaza || 0) })
  const h = here()
  if (h) { p.set('lat', String(h[0])); p.set('lng', String(h[1])) }
  return get<PostWhy>(`/posts/${id}/why?${p}`)
}

// who wrote a post, as the lists know them apart
export const writerOf = (p: FeedPost) => p.author.kind === 'brand' ? `b${p.brand_id ?? p.author.slug}` : `c${p.author.handle ?? ''}`

// "推荐" does not ask a new reader to pick what they like (2026-12-27, after
// brian's "用户无感知": nothing on the page is to tell readers that they are
// being recommended to). What they like is learnt from what they do, and
// 推荐设置 → 添加 is there for those who look for it. true brings back the
// one line over the list that offers the sheet of twelve (RC48 as built).
export const ASK_TO_PICK = false

// What the cards of "推荐" share with the sheets over them (RecoDialogs.vue):
// menu, the "…" of a card that is open, with where its button is; why, the
// post "为什么推荐这条" is asked of; ask, the reader was never asked what they
// like (a line over the list offers it); pick, the sheet that asks is open;
// said, what they said of posts in this visit: such a card folds to one
// line with "撤销", and the other cards of a writer they do not want to see
// go from the list; city, the city read; again, counted up when what was
// picked should be read into the list.
export interface Said { kind: FeedbackKind; tag?: string; who: string }
export const rx = reactive({
  menu: null as null | { post: FeedPost; x: number; y: number },
  why: null as null | FeedPost,
  ask: false,
  pick: false,
  said: {} as Record<number, Said>,
  city: 0,
  again: 0,
})
// hushed: a card of a writer the reader just asked not to be shown (not the one they said it on)
export function hushed(p: FeedPost) {
  if (rx.said[p.id]) return false
  const who = writerOf(p)
  for (const id in rx.said) if (rx.said[id].kind === 'author' && rx.said[id].who === who) return true
  return false
}
// saidText: the line a folded card says
export function saidText(s: Said): string {
  return s.kind === 'author' ? t('rcm.said.author') : s.kind === 'tag' && s.tag ? t('rcm.said.tag', { tag: s.tag }) : t('rcm.said.post')
}

extend({
  'rcm.more': ['更多操作', 'More'],
  'rcm.no': ['不感兴趣', 'Not interested'],
  'rcm.no.post': ['这条', 'This post'],
  'rcm.no.author': ['不看这位作者', 'Posts by this author'],
  'rcm.no.tag': ['少看「{tag}」这类内容', 'Less about {tag}'],
  'rcm.why': ['为什么推荐这条', 'Why this post'],
  'rcm.said.post': ['好的，这条不再推荐', 'OK, we won’t recommend this post again'],
  'rcm.said.author': ['好的，不再推荐这位作者的动态', 'OK, we won’t recommend this author’s posts'],
  'rcm.said.tag': ['好的，会少推荐「{tag}」这类内容', 'OK, you’ll see less about {tag}'],
  'rcm.undo': ['撤销', 'Undo'],
  'rcm.undone': ['已撤销', 'Undone'],
  'rcm.set': ['推荐设置', 'Recommendation settings'],
  'rcm.set_sub': ['看和改系统记下的兴趣，或者关掉按兴趣推荐', 'See and change the interests we keep, or switch them off'],
  // 为什么推荐这条
  'rcm.w.of': ['{body} · {name}', '{body} · {name}'],
  'rcm.w.follow': ['你关注了这位作者', 'You follow this author'],
  'rcm.w.follow_s': ['关注的人发的动态会优先出现', 'Posts by accounts you follow come first'],
  'rcm.w.store': ['你点过这家店', 'You ordered from this store'],
  'rcm.w.store_s': ['点过单的店发的动态会多推荐一些', 'Stores you ordered from are shown a little more'],
  'rcm.w.tag': ['你常看「{tag}」', 'You read {tag}'],
  'rcm.w.tag_n': ['最近 30 天你点开过 {n} 条这类动态', 'You opened {n} posts like this in the last 30 days'],
  'rcm.w.tag_s': ['这是你选的或者常互动的类别', 'A topic you picked or often respond to'],
  'rcm.w.word': ['你常看和“{word}”有关的内容', 'You often read about “{word}”'],
  'rcm.w.word_s': ['按你最近点开、点赞的动态里常出现的词', 'From words in posts you opened or liked lately'],
  'rcm.w.liked': ['这条在{city}很受欢迎', 'Popular in {city}'],
  'rcm.w.liked0': ['这条很受欢迎', 'A popular post'],
  'rcm.w.liked_s': ['看到的人里互动的比同类平均多 {pct}%', 'People who saw it responded {pct}% more than usual for its kind'],
  'rcm.w.hot': ['{city}的热门动态', 'Hot in {city}'],
  'rcm.w.hot0': ['外地热门', 'Hot elsewhere'],
  'rcm.w.hot_s': ['热度 {n}，够高了才会推给更远的地方', 'Heat {n}: only posts this hot travel further'],
  'rcm.w.travel': ['这类内容哪里的人都能看', 'Useful wherever you are'],
  'rcm.w.travel_s': ['先在当地试过，大家喜欢才给更远的人', 'Tried locally first, shown further once people liked it'],
  'rcm.w.near': ['{city}的动态', 'A post from {city}'],
  'rcm.w.near0': ['在你附近', 'Near you'],
  'rcm.w.near_km': ['离你 {km}，本城的内容优先', '{km} away. Local posts come first'],
  'rcm.w.near_s': ['本城的内容优先', 'Local posts come first'],
  'rcm.w.new': ['新发的动态', 'A new post'],
  'rcm.w.new_s': ['新动态会先给一小部分人看看', 'New posts are shown to a few people first'],
  'rcm.w.fresh': ['换换口味：「{tag}」', 'Something different: {tag}'],
  'rcm.w.fresh_s': ['偶尔推一条你没怎么看过的类别，不喜欢可以点不感兴趣', 'Now and then, a topic you rarely read. Tap Not interested if you don’t like it'],
  'rcm.w.like_like': ['和你刚赞的那条相似', 'Like the post you just liked'],
  'rcm.w.like_save': ['和你刚收藏的那条相似', 'Like the post you just saved'],
  'rcm.w.like_read': ['和你刚看的那条相似', 'Like the post you just read'],
  'rcm.w.like_of': ['“{body}”', '“{body}”'],
  'rcm.w.like_s': ['刚互动过的动态会带出几条相似的', 'A post you respond to brings a few like it'],
  'rcm.w.alike': ['喜欢「{word}」的人也在看', 'People who like {word} read this too'],
  'rcm.w.alike0': ['和你口味相近的人也在看', 'Read by people with tastes like yours'],
  'rcm.w.alike_s': ['喜欢你最近看的动态的人，也喜欢这一条', 'People who liked what you read lately liked this one too'],
  'rcm.w.plain': ['按新旧和内容质量排到这里', 'Ranked here by freshness and quality'],
  'rcm.w.plain_s': ['没有别的特别原因', 'No other particular reason'],
  'rcm.w.less': ['少看这类内容', 'Less like this'],
  'rcm.w.to_set': ['去推荐设置', 'Recommendation settings'],
  'rcm.w.off': ['你关掉了“按我的兴趣推荐”，现在人人看到的一样。', 'Recommendations by interest are off, so everyone sees the same.'],
  // 第一次选兴趣
  'rcm.p.title': ['选几个你感兴趣的', 'Pick a few things you like'],
  'rcm.p.sub': ['推荐会更合你口味。以后可以在“我的 → 隐私设置 → 推荐设置”里改。', 'Recommendations will suit you better. Change it any time in Me → Privacy → Recommendation settings.'],
  'rcm.p.skip': ['跳过', 'Skip'],
  'rcm.p.ok': ['选好了（{n}）', 'Done ({n})'],
  'rcm.p.ok0': ['选好了', 'Done'],
  'rcm.p.bar': ['选几个你感兴趣的，推荐会更合你口味', 'Pick a few things you like for better recommendations'],
  'rcm.p.go': ['去选', 'Pick'],
  'rcm.p.later': ['不用了', 'No thanks'],
  // 电脑上“关注”右边栏
  'rcm.side': ['你的兴趣', 'Your interests'],
  'rcm.side_edit': ['调整', 'Edit'],
  'rcm.side_none': ['还没有记录。多点开、点赞几条，推荐就会跟着变。', 'Nothing yet. Open and like a few posts and recommendations will follow.'],
})

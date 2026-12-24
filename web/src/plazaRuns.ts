// 拼单发到广场 (docs/MERCHANT_GROUP_ORDER_DESIGN.md §21, GC1–GC12): a store
// posts one of its runs from the run's page on the desk; a customer passes a
// run, or the group order they started, on from its page, writing in the
// plaza (/plaza/write?go=<code>). Its card is the post; comments are the
// post's. The plaza lives on the platform's address, not on a store's own
// site: there the button is not shown.
import { ApiError, post } from './api'
import { extend, has, t } from './i18n'
import { ownSite } from './site'

// plaza: in (in the plaza), out (the store's page only: the day's room for
// posts of runs is taken, GC2), held (a new store's, looked at first)
export interface RunPlazaOut { post_id: number; plaza: string }
export const runToPlaza = (bid: number, id: number, body: string, key: string) =>
  post<RunPlazaOut>(`/merchant/branches/${bid}/group-runs/${id}/plaza`, { body }, { 'Idempotency-Key': key })

// where a customer writes the post of a group order, by its link's code
export const plazaWritePath = (code: string) => `/plaza/write?go=${encodeURIComponent(code)}`
export const canPostToPlaza = () => !ownSite()
export const postPath = (id: number) => `/p/${id}`

// the writer's post of it already (GC5): its number, or 0
export const goPostedId = (e: unknown) =>
  e instanceof ApiError && e.code === 'GO_POSTED' ? Number((e.details as { post?: number } | undefined)?.post ?? 0) : 0

export function goPlazaError(e: unknown): string {
  if (e instanceof ApiError) {
    const k = 'gc.e.' + e.code
    return has(k) ? t(k) : e.message
  }
  return (e as Error).message
}

extend({
  'gc.kind': ['拼单', 'Group order'],
  'gc.by_store': ['商家发起 · 各付各的', 'By the store · each pays their own'],
  'gc.by_customer': ['顾客发起 · 发起人结账', 'By a customer · the starter checks out'],
  'gc.by_treat': ['顾客发起 · 发起人请客', 'By a customer · the starter treats'],
  'gc.people': ['{n} 人在拼', '{n} in it'],
  'gc.closes': ['{time} 截止', 'Closes {time}'],
  'gc.join': ['加入拼单', 'Join'],
  'gc.open': ['打开拼单', 'Open'],
  'gc.link_off': ['链接已关', 'Link off'],
  'gc.over': ['这张拼单已结束', 'This group order is over'],
  'gc.to_plaza': ['发到广场', 'Post to the plaza'],
  'gc.to_plaza_h': ['附近的人在广场上能看到、评论、加入', 'People nearby see it in the plaza, comment and join'],
  'gc.w.gorder_note': ['发到广场后附近的人都能打开这张拼单，看到送到的地点名（不含门牌）、大家的拼单昵称和点了什么，也能加入；不想要了在拼单页关掉链接。', 'Once posted, people nearby can open this group order and see the name of the place it goes to (never the unit), everyone\'s names in it and what they added, and join it. To stop it, turn its link off on its page.'],
  'gc.w.topic': ['话题：拼单', 'Topic: group orders'],
  'gc.d.title': ['发到广场', 'Post to the plaza'],
  'gc.d.sub': ['发成一条店铺动态，带着这个拼单的卡片；广场上的人能评论、点卡片加入。', 'Posted as one of your store\'s posts with this group order\'s card; people in the plaza comment and join from the card.'],
  'gc.d.default': ['{title} · {closes}，一起拼！', '{title} · {closes}. Join us!'],
  'gc.d.default_fee': ['{title} · {closes} · 每人配送费 {fee}，一起拼！', '{title} · {closes} · delivery {fee} each. Join us!'],
  'gc.d.send': ['发出去', 'Post'],
  'gc.d.in': ['已发到广场，店铺动态里也有。', 'Posted to the plaza, and on your store\'s posts.'],
  'gc.d.out': ['今天进广场的拼单帖满了（每天 2 条），这条只在店铺动态里。', 'Today\'s room for group orders in the plaza is taken (2 a day): this one is on your store\'s posts only.'],
  'gc.d.held': ['新店的帖子先审，审过就进广场；店铺动态里已经有了。', 'A new store\'s posts are looked at first, then go to the plaza; it is on your store\'s posts already.'],
  'gc.d.see': ['看帖子', 'See the post'],
  'gc.e.GO_POSTED': ['这个拼单已经发过了', 'This group order is posted already'],
  'gc.e.GO_NOT_STARTER': ['只有发起人能把拼单发到广场', 'Only its starter posts a group order to the plaza'],
  'gc.e.RUN_CLOSED': ['这个拼单已经截单了', 'This group order has closed'],
  'gc.e.RUN_NOT_FOUND': ['找不到这个拼单', 'No such group order'],
  'gc.e.GORDER_CLOSED': ['这张拼单已经截止了', 'This group order has closed'],
  'gc.e.GORDER_OVER': ['这张拼单已经结束了', 'This group order is over'],
  'gc.e.GORDER_LINK_OFF': ['拼单的链接关着，先在拼单页打开链接', 'Its link is off: turn it on on its page first'],
})

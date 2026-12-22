// A fans' group's home and its own posts (docs/PROFILE_MOMENTS_DESIGN.md §7):
// what the group is, its notice, the perks running, and three tabs: 动态 (the
// store's posts to the group, its public ones and the picks of the chat,
// 精华), 照片, 晒单; the store's desk lists the same 动态 (§9). Its texts are
// gh.*; the group's own (grp.*) are reused where they say the same.
import { del, get, post, put } from './api'
import type { GiftOffer, GroupFace, GroupMsg, GroupNote, PerkView } from './groups'
import { extend } from './i18n'
import type { FeedPost } from './posts'

export interface HomePerk extends PerkView { seq: number }
export interface GroupHome {
  group: GroupFace; code: string; slug: string; cover: string; notice?: GroupNote; perks: HomePerk[]
  // the group's own posts, the brand's public ones, the picks, customers' about the brand
  counts: { group: number; public: number; picks: number; shaidan: number }
  muted?: boolean
  join_gift?: GiftOffer // the brand's joining gift a friend gets now: on the QR card shared from here
  history_days?: number // how many days before joining a new member's chat (and its photos) goes back
}
// a picture of the chat (its message's number) or of a post
export interface GroupPhoto { url: string; at: string; seq?: number; post?: number }
// a message of the chat the store keeps on the home (§7.5): who of the staff picked it, when
export interface HomePick { msg: GroupMsg; by: string; at: string }
// one of the 动态: a post (the group's own, the brand's public one) or a pick; the pinned one comes first
export interface HomeItem { kind: 'group' | 'public' | 'pick'; post?: FeedPost; pick?: HomePick; pinned?: boolean }
// a page of a tab: items the 动态, posts the 晒单, photos the 照片
export interface GroupMoments { items: HomeItem[]; posts: FeedPost[]; photos: GroupPhoto[]; more: boolean }
export type HomeTab = 'posts' | 'photos' | 'shaidan'
// what one not in the group sees on the join page (§7.8)
export interface GroupJoinPreview { posts: FeedPost[]; group_posts: number; picks: number; perks: number }

const C = '/customer/groups'
export const groupHome = (id: number) => get<GroupHome>(`${C}/${id}/home`)
export const groupMoments = (id: number, tab: HomeTab, offset = 0) => get<GroupMoments>(`${C}/${id}/moments?tab=${tab}&offset=${offset}`)
export const groupHomePath = (id: number, post = 0) => `/groups/${id}/home${post ? '?post=' + post : ''}`
// the writer's "不同意" to their message picked (§7.5)
export const refusePick = (id: number, seq: number) => post(`${C}/${id}/picks/${seq}/refuse`)

// ---- the store's desk (§9): the group's 动态 with their numbers, picks, the pin ----
export interface DeskMoments { items: HomeItem[]; more: boolean; picks: number; picks_max: number; pinned: number }
const S = (bid: number, gid: number) => `/merchant/branches/${bid}/groups/${gid}`
export const deskMoments = (bid: number, gid: number, offset = 0) => get<DeskMoments>(`${S(bid, gid)}/moments?offset=${offset}`)
export const deskPick = (bid: number, gid: number, msg: number, on: boolean) => on ? post(`${S(bid, gid)}/picks/${msg}`) : del(`${S(bid, gid)}/picks/${msg}`)
export const pinGroupPost = (bid: number, gid: number, postId: number) => put(`${S(bid, gid)}/pin`, { post_id: postId })

// photos by month, newest first: "2026年12月"
export function byMonth(list: GroupPhoto[], tag: string): { month: string; photos: GroupPhoto[] }[] {
  const out: { month: string; photos: GroupPhoto[] }[] = []
  const fmt = new Intl.DateTimeFormat(tag, { year: 'numeric', month: 'long' })
  for (const p of list) {
    const m = fmt.format(new Date(p.at))
    if (out[out.length - 1]?.month !== m) out.push({ month: m, photos: [] })
    out[out.length - 1].photos.push(p)
  }
  return out
}

extend({
  'gh.title': ['群主页', 'Group home'],
  'gh.open_chat': ['进入群聊', 'Open chat'],
  'gh.share': ['分享群', 'Share'],
  'gh.dm_store': ['私聊店铺', 'Message the store'],
  'gh.more_intro': ['展开', 'More'],
  'gh.perks': ['进行中的福利', 'Running now'],
  'gh.tab.posts': ['动态', 'Posts'],
  'gh.tab.photos': ['照片', 'Photos'],
  'gh.tab.shaidan': ['晒单', 'Shared'],
  'gh.none_posts': ['店铺还没发过动态', 'The store has posted nothing yet'],
  'gh.none_photos': ['群里还没有照片', 'No photos in the group yet'],
  'gh.none_shaidan': ['还没有人晒过这家店', 'No one has shared this store yet'],
  'gh.shaidan_note': ['大家在广场公开晒的这家店，谁都能看到', 'Posts about this store in the plaza, open to all'],
  'gh.photos_note': ['群聊里的照片和聊天记录一样：新人只看得到进群前 {n} 天起的', 'Chat photos follow the chat: newcomers see them from {n} days before they joined'],
  'gh.group_only': ['群专享', 'Members only'],
  'gh.muted': ['你在群里被禁言，暂时不能评论', 'You are muted in this group and cannot comment for now'],
  'gh.settings': ['群设置', 'Group settings'],
  'gh.perk_go': ['去群聊里看', 'See in chat'],
  // the line in the chat when the store posts to the group (§7.4)
  'gh.posted': ['{store}发了群动态', '{store} posted to the group'],
  'gh.see': ['看看', 'See'],
  'gh.kind_post': ['[群动态]', '[Group post]'],
  // the join page (§7.8)
  'gh.preview_title': ['店铺最近的动态', 'The store’s latest posts'],
  'gh.preview_public': ['公开的', 'Public'],
  'gh.preview_lock': ['进群后能看 {n} 条群专享动态', 'Join to see {n} members-only posts'],
  'gh.preview_perks': ['现在有 {n} 个福利进行中', '{n} perks running now'],
  // the store: where a post goes (§7.4, mockup 08)
  'gh.to': ['发到哪里', 'Send to'],
  'gh.to_public': ['公开', 'Public'],
  'gh.to_public_h': ['店铺页“动态”、广场（按现在的规则），这个品牌所有粉丝群的群主页都看得到', 'The store page, the plaza (as now) and every group home of this brand'],
  'gh.to_groups': ['只发到粉丝群', 'Fans’ groups only'],
  'gh.to_groups_h': ['只有勾选的群里的人看得到。不进店铺页、广场和搜索引擎，分享链接没进群的人打不开', 'Only members of the groups picked see it: not on the store page, the plaza or search engines'],
  'gh.to_brand_only': ['只列“{brand}”这个品牌的群', 'Groups of “{brand}” only'],
  'gh.no_groups': ['这个品牌还没有粉丝群', 'This brand has no group yet'],
  'gh.ping': ['在群里发一条小卡片提醒群友', 'Tell the members in the chat'],
  'gh.room': ['今天：{lines}。带券卡片的群动态算一次“发优惠”', 'Today: {lines}. A post with a coupon is one of the day’s offers'],
  'gh.room_one': ['{name}还能发 {n} 条、提醒 {p} 次', '{name}: {n} more, {p} to tell'],
  'gh.send_n': ['发到 {n} 个群', 'Send to {n} groups'],
  'gh.pick_groups': ['请选要发到的群', 'Pick the groups'],
  'gh.to_groups_tag': ['群专享', 'Members only'],
  'gh.edit_groups': ['发到：{names}', 'To: {names}'],
  'gh.e.GROUP_POSTS_DAY': ['“{group}”今天已经发了 3 条群动态，明天再发', '“{group}” has had 3 posts today; try tomorrow'],
  'gh.e.GROUP_GONE': ['有个群已经解散了，请重新选', 'A group was dissolved; pick again'],
  // picks (精华, §7.5) and the pin
  'gh.pick': ['精华', 'Pick'],
  'gh.picked_by': ['{by} 设为精华 · 来自群聊', 'Picked by {by} · from the chat'],
  'gh.in_chat': ['回到群聊', 'In the chat'],
  'gh.pinned': ['置顶', 'Pinned'],
  'gh.pick_mine': ['店铺把你的这条消息设为精华，群友都能在群主页看到', 'The store picked this message: members see it on the group home'],
  'gh.pick_no': ['不同意', 'Say no'],
  'gh.pick_no_confirm': ['不同意后，这条就不在群主页了，店铺也不能再设。确定吗？', 'It leaves the group home and the store cannot pick it again. Sure?'],
  'gh.pick_likes': ['精华的赞就是群聊里的表情回应，想说话回到群聊里回复', 'Reactions in the chat are its likes; to answer, reply in the chat'],
  'gh.home_new': ['群主页有新动态', 'New on the group home'],
  'gh.preview_lock2': ['进群后能看 {n} 条群专享动态、{m} 条精华', 'Join to see {n} members-only posts and {m} picks'],
  'gh.preview_picks_only': ['进群后能看 {m} 条精华', 'Join to see {m} picks'],
  // the store's desk: the group's 动态 (§9)
  'gh.d.tab': ['群动态', 'Posts'],
  'gh.d.new': ['发群动态', 'Post to the group'],
  'gh.d.hint': ['群友在群主页看到的就是这些：按时间排，置顶的在最前', 'What members see on the group home: newest first, the pinned one on top'],
  'gh.d.none': ['群主页还没有动态。发一条群动态，或在群聊里点一条消息“设为精华”', 'Nothing yet. Post to the group, or pick a message in the chat'],
  'gh.d.picks': ['精华 {n}/{max}', 'Picks {n}/{max}'],
  'gh.d.views': ['看过 {n}', '{n} views'],
  'gh.d.likes': ['赞 {n}', '{n} likes'],
  'gh.d.comments': ['评论 {n}', '{n} comments'],
  'gh.d.pin': ['置顶', 'Pin'],
  'gh.d.unpin': ['取消置顶', 'Unpin'],
  'gh.d.pick': ['设为精华', 'Pick'],
  'gh.d.unpick': ['取消精华', 'Unpick'],
  'gh.d.picked': ['已设为精华，群友在群主页能看到', 'Picked: members see it on the group home'],
  'grp.e.PICK_REFUSED': ['顾客本人不同意，这条不能再设为精华', 'Its writer said no: it cannot be picked again'],
  'grp.e.GROUP_PICKS_FULL': ['精华满了，先取消几条旧的', 'The group has as many picks as it may keep: take some off first'],
  'grp.e.CANT_PICK': ['这条消息不能设为精华', 'This message cannot be picked'],
  'grpd.log.pick': ['{by} 设了一条精华', '{by} picked a message'],
  'grpd.log.unpick': ['{by} 取消了一条精华', '{by} took a pick off'],
  'grpd.log.pick_no': ['{who} 不同意把自己的消息设为精华', '{who} said no to their message being picked'],
  'grpd.log.pin': ['{by} 改了群主页置顶', '{by} changed the pinned post'],
})
